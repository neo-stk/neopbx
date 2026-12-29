package fax

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/brandmail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/console/lifecycle"
	"github.com/neodeskapp/neopbx/neopbx-server/console/mail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/mail/imap"
	"github.com/neodeskapp/neopbx/neopbx-server/console/mail/inbound"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// Mail to fax (docs/fax.md, Mail to fax): the server reads a mailbox,
// and a mail from a person it knows, proven to come from their address,
// becomes a fax from their box.

// mailPerPoll is the most mails one reading of the mailbox takes; the
// rest wait for the next.
const mailPerPoll = 50

// mailKeepDays is how long the server remembers a mail it took.
const mailKeepDays = 30

// Checker runs a fax's routing without dialling (pbx.Service.CheckFax):
// the sender sees a forbidden number at once instead of a failed fax.
type Checker interface {
	CheckFax(ctx context.Context, extensionID, number string) error
}

// The outcomes of a mail: "queued", or why it was refused. The refusals
// that may be answered have the text server.mail.fax_mail_refused.reason.<code>
// or fax.error.<code>.
const (
	MailQueued        = "queued"
	MailMalformed     = "malformed"
	MailNoSender      = "no_sender"
	MailUnproven      = "unproven"
	MailDMARCOnly     = "dmarc_only"
	MailAutomatic     = "automatic"
	MailUnknownSender = "unknown_sender"
	MailNotAllowed    = "not_allowed"
	MailTooMany       = "too_many"
	MailTooLarge      = "too_large"
	MailNumberMissing = "number_missing"
	MailNoDocument    = "no_document"
	MailUnsupported   = "unsupported"
	MailTooManyPages  = "too_many_pages"
	MailCorrupt       = "corrupt"
	MailPDFOff        = "pdf_unsupported"
	MailRecipient     = "recipient_invalid"
	MailBusy          = "fax_busy"
	// MailFailed is a mail set aside after a fault of the server: a reason for
	// its sender, no outcome.
	MailFailed = "failed"
)

// mailState is what the API shows of the last reading of the mailbox.
type mailState struct {
	mu  sync.Mutex
	at  time.Time
	err string
	// fails are the mails that failed, by mailbox, UIDVALIDITY and UID.
	fails map[string]mailFail
}

// mailFail is a mail that failed n times since a time, last with cause, and
// is not tried before next. person is whose it is, once that was proven.
type mailFail struct {
	n           int
	since, next time.Time
	cause       error
	person      taken
}

// mailWait is a mail of an account that waits for a converter since a
// time.
type mailWait struct {
	account int64
	since   time.Time
	// key is what the mail is remembered by once taken (sentKey).
	key string
}

// mailWaits is how long a mail waits for a converter: after it the mail is
// tried once more, and refused with an answer when none is free.
const mailWaits = time.Hour

// mailNextWait is how long the mails after one that waited in vain wait
// for a converter in the same reading.
const mailNextWait = 100 * time.Millisecond

// errNoMailReply says a mail that waited for a converter is refused and no
// answer can go out: it is set aside instead.
var errNoMailReply = errors.New("it is refused and no answer can go out")

// MailStatus is the last reading of the mailbox.
type MailStatus struct {
	LastPollAt httpx.Time `json:"last_poll_at"`
	// LastError is the code of what went wrong, "" when it worked.
	LastError string `json:"last_error"`
}

// SetSealer gives the service the sealer of the mailbox's password and
// the persons' secrets. Without one, mail to fax stays off.
func (s *Service) SetSealer(sl *auth.Sealer) { s.o.Sealer = sl }

// Sealer returns the sealer, nil for none.
func (s *Service) Sealer() *auth.Sealer { return s.o.Sealer }

// MailStatus returns the last reading of the mailbox.
func (s *Service) MailStatus() MailStatus {
	s.mail.mu.Lock()
	defer s.mail.mu.Unlock()
	return MailStatus{LastPollAt: httpx.TimeOf(s.mail.at), LastError: s.mail.err}
}

// WakeMail makes RunMail read the mailbox now (after a change of the
// settings).
func (s *Service) WakeMail() {
	select {
	case s.mailWake <- struct{}{}:
	default:
	}
}

// RunMail reads the mailbox every PollSeconds while mail to fax is on,
// until ctx ends.
func (s *Service) RunMail(ctx context.Context) {
	for {
		wait := time.Minute
		if s.o.Sealer != nil {
			set, err := LoadMailSettings(ctx, s.o.DB, s.o.Sealer)
			if err != nil && !errors.Is(err, ErrMailPasswordRequired) && ctx.Err() == nil {
				logging.Logf("fax", "WARN: mail to fax: read the settings: %v", err)
			}
			if set.Enabled {
				wait = time.Duration(set.PollSeconds) * time.Second
				if err := s.PollMail(ctx); err != nil && ctx.Err() == nil {
					logging.Logf("fax", "WARN: mail to fax: %v", err)
				}
			}
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-s.mailWake:
			t.Stop()
		case <-t.C:
		}
	}
}

// connect signs in to the mailbox and opens the folder.
func (s *Service) connect(ctx context.Context, set MailSettings, maxLiteral int) (*imap.Client, imap.Mailbox, error) {
	c, err := imap.Dial(ctx, imap.Options{Host: set.Host, Port: set.Port, Security: set.Security, RootCAs: s.o.MailRootCAs,
		MaxLiteral: maxLiteral, Timeout: time.Minute})
	if err != nil {
		logging.Logf("fax", "WARN: mail to fax: connect to %s:%d: %v", set.Host, set.Port, err)
		return nil, imap.Mailbox{}, ErrMailConnect
	}
	if err := c.Login(set.Username, set.Password); err != nil {
		c.Close()
		if errors.Is(err, imap.ErrLogin) {
			return nil, imap.Mailbox{}, ErrMailLogin
		}
		logging.Logf("fax", "WARN: mail to fax: login: %v", err)
		return nil, imap.Mailbox{}, ErrMailConnect
	}
	box, err := c.Select(set.Folder)
	if err != nil {
		c.Close()
		if errors.Is(err, imap.ErrFolder) {
			return nil, imap.Mailbox{}, ErrMailFolder
		}
		return nil, imap.Mailbox{}, ErrMailConnect
	}
	return c, box, nil
}

// CheckMailbox signs in with set and opens the folder, then leaves: the
// test of the settings page. It reads no mail.
func (s *Service) CheckMailbox(ctx context.Context, set MailSettings) error {
	c, _, err := s.connect(ctx, set, 1<<20)
	if err != nil {
		return err
	}
	_ = c.Logout()
	return nil
}

func (s *Service) noteMail(err error) {
	s.mail.mu.Lock()
	defer s.mail.mu.Unlock()
	s.mail.at = s.now()
	s.mail.err = ""
	if p, ok := AsProblem(err); ok {
		s.mail.err = p.Code
	} else if err != nil {
		s.mail.err = "fax_mail_connect_failed"
	}
}

// maxMailBytes is the largest mail taken whole: the largest upload in
// base64 and room for the rest of the mail.
func maxMailBytes(set Settings) int { return set.MaxUploadBytes/3*4 + 2<<20 }

// PollMail reads the new mails of the mailbox once and takes each. It
// looks at the headers first: a mail whose sender is not proven is
// refused on its header alone, so a flood of them costs little and does
// not hold up a person's mail, which is fetched whole after the look.
func (s *Service) PollMail(ctx context.Context) (err error) {
	defer func() { s.noteMail(err) }()
	if s.o.Sealer == nil {
		return ErrMailOff
	}
	set, err := LoadMailSettings(ctx, s.o.DB, s.o.Sealer)
	if err != nil {
		return err
	}
	if !set.Enabled {
		return ErrMailOff
	}
	// A person new since the last reading sends from their own box.
	if err := s.Ensure(ctx); err != nil {
		return err
	}
	limit := maxMailBytes(s.Settings())
	c, box, err := s.connect(ctx, set, limit+64<<10)
	if err != nil {
		return err
	}
	defer c.Close()
	uids, err := c.SearchUnseen()
	if err != nil {
		return ErrMailConnect
	}
	r := reading{s: s, c: c, set: set, validity: box.UIDValidity, wait: s.o.ConvertWait, busy: map[int64]bool{}}
	r.mailbox = rawKey([]byte(fmt.Sprintf("%q %d %q %q", strings.ToLower(set.Host), set.Port, set.Username, set.Folder)))
	if err := r.keepWaits(ctx, uids); err != nil {
		return err
	}
	r.keepFails(uids)
	start := time.Now()
	var due, pending, waiting []newMail
	for _, uid := range uids {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if f, ok := r.fail(uid); ok && s.now().Before(f.next) {
			if r.err == nil {
				r.err = f.cause
			}
			continue
		}
		if w, ok := r.waits[uid]; ok {
			m := newMail{uid: uid, account: w.account, key: w.key, waited: true, last: s.now().Sub(w.since) >= mailWaits}
			if m.last {
				due = append(due, m)
			} else {
				waiting = append(waiting, m)
			}
			continue
		}
		if time.Since(start) > mailLookBudget {
			continue
		}
		head, cut, err := c.FetchHeader(uid, limit)
		if err != nil {
			return ErrMailConnect
		}
		if cut {
			// A header larger than a fax may be is no fax: the mail is
			// set aside at once, and the reading goes on (#2566).
			if err := r.setAside(ctx, uid, fmt.Errorf("its header is larger than %d bytes", limit), taken{}, false); err != nil {
				return err
			}
			continue
		}
		try := mailTry{header: true, screen: true}
		account, keep, err := r.take(ctx, head, &try)
		if err != nil {
			if err := r.failed(ctx, uid, err, try.person); err != nil {
				return err
			}
			continue
		}
		if !keep {
			if err := r.done(ctx, uid); err != nil {
				return err
			}
			continue
		}
		if len(pending) < mailPerPoll {
			pending = append(pending, newMail{uid: uid, account: account, key: try.key})
		}
	}
	if err := r.takeAll(ctx, limit, slices.Concat(due, pending, waiting)); err != nil {
		return err
	}
	if r.err == nil && len(r.waits) > 0 {
		// Mails still wait, though this reading did not get to them
		r.err = ErrBusy
	}
	if len(r.deleted) > 0 {
		if err := c.Expunge(r.deleted); err != nil {
			return ErrMailConnect
		}
	}
	_ = c.Logout()
	if r.skipped {
		return ErrMailSkipped
	}
	return r.err
}

// mailLookBudget is how long one reading looks at the headers of new
// mails; the rest wait for the next reading.
const mailLookBudget = 30 * time.Second

// mailFails is how long a mail that fails is tried again before it is set
// aside: a fault of the server may take a while to end. Between two tries it
// waits a minute, then twice as long each time.
const mailFails = time.Hour

// reading is one reading of the mailbox.
type reading struct {
	s   *Service
	c   *imap.Client
	set MailSettings
	// mailbox tells this mailbox from another one with the same UIDs, waits
	// are its mails that wait for a converter.
	mailbox  string
	waits    map[uint32]mailWait
	validity uint32
	deleted  []uint32
	// err is the first failure of a mail that is tried again; skipped
	// says a mail was set aside.
	err     error
	skipped bool
	// wait is how long the next mail waits for a converter: once one
	// waited in vain, the others take one that is free or wait too. busy
	// are the accounts of those that did.
	wait time.Duration
	busy map[int64]bool
}

// newMail is a mail of the mailbox that is to be taken, and the account it
// comes from, 0 for none. waited says it waited for a converter at an
// earlier reading, last that it does not wait again.
type newMail struct {
	uid     uint32
	account int64
	// key is the mail's sentKey, "" until it is known: a mail without a
	// Message-ID must be fetched whole for it.
	key          string
	waited, last bool
}

// takeAll fetches mails whole and takes them, mailPerPoll at most. One that
// has no chance of a converter in this reading waits without being fetched.
func (r *reading) takeAll(ctx context.Context, limit int, mails []newMail) error {
	// A mail delivered twice waits once: its copies take neither its turn nor
	// a place in the hourly limit, and end as it does. reserved is the mail
	// that waits by its key, settled what became of a mail in this reading.
	reserved := map[string]uint32{}
	copies := map[uint32][]uint32{}
	settled := map[uint32]func(ctx context.Context, uid uint32) error{}
	uids := make([]uint32, len(mails))
	for i, m := range mails {
		uids[i] = m.uid
		if m.waited {
			reserved[m.key] = m.uid
		}
	}
	duplicate := func(m newMail) bool {
		if uid, ok := reserved[m.key]; ok && uid != m.uid {
			copies[uid] = append(copies[uid], m.uid)
			return true
		}
		return false
	}
	sizes, err := r.c.Sizes(uids)
	if err != nil {
		return ErrMailConnect
	}
	fetched := 0
	for _, m := range mails {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if fetched == mailPerPoll {
			break
		}
		if duplicate(m) {
			continue
		}
		if m.key != "" && !m.last && r.noConverter(m.account) {
			n := 0
			if !m.waited {
				if n, err = r.mailsOfHour(ctx, m.account); err != nil {
					return err
				}
			}
			if n < r.set.MaxPerHour {
				if err := r.waitOn(ctx, m); err != nil {
					return err
				}
				reserved[m.key] = m.uid
				continue
			}
		}
		header := sizes[m.uid] > limit
		raw, err := r.c.Fetch(m.uid, header)
		if err != nil {
			return ErrMailConnect
		}
		fetched++
		if m.key == "" && !header {
			// Without a Message-ID only the whole mail identifies a copy.
			m.key = rawKey(raw)
			if duplicate(m) {
				continue
			}
		}
		try := mailTry{header: header, wait: max(r.wait, mailNextWait), waited: m.waited, last: m.last}
		_, _, err = r.take(ctx, raw, &try)
		if try.busy {
			r.wait, r.busy[m.account] = 0, true
		}
		switch {
		case errors.Is(err, ErrBusy):
			if err := r.waitOn(ctx, m); err != nil {
				return err
			}
			reserved[m.key] = m.uid
		case errors.Is(err, errNoMailReply):
			aside := func(ctx context.Context, uid uint32) error { return r.setAside(ctx, uid, err, try.person, false) }
			if err := aside(ctx, m.uid); err != nil {
				return err
			}
			settled[m.uid] = aside
		case err != nil:
			if err := r.failed(ctx, m.uid, err, try.person); err != nil {
				return err
			}
		default:
			if err := r.done(ctx, m.uid); err != nil {
				return err
			}
			settled[m.uid] = r.done
		}
	}
	for uid, end := range settled {
		for _, c := range copies[uid] {
			if err := end(ctx, c); err != nil {
				return err
			}
		}
	}
	return nil
}

// noConverter reports whether an account's mail would find none free: the
// account's turn is taken, or a mail waited in vain and every one still is.
func (r *reading) noConverter(account int64) bool {
	return account != 0 && (r.busy[account] || r.wait == 0 && len(r.s.converting) == cap(r.s.converting))
}

// waitOn leaves a mail new for the next reading. Nothing is wrong with it:
// this is no failed try, and the last reading's error says what it waits
// for.
func (r *reading) waitOn(ctx context.Context, m newMail) error {
	if r.err == nil {
		r.err = ErrBusy
	}
	if _, ok := r.waits[m.uid]; ok {
		return nil
	}
	w := mailWait{account: m.account, since: r.s.now(), key: m.key}
	if _, err := r.s.o.DB.Exec(ctx, `INSERT INTO fax_mail_waits (mailbox, uid_validity, mail_uid, message_key, account_id, since)
		VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`, r.mailbox, r.validity, m.uid, w.key, w.account, store.TimeValue(w.since)); err != nil {
		return err
	}
	r.waits[m.uid] = w
	logging.Logf("fax", "mail to fax: mail %s waits, the server is busy turning other files into faxes", r.key(m.uid))
	return nil
}

// keepWaits reads this mailbox's waiting mails, which are kept over a
// restart, and forgets those that are no longer among uids and those already
// taken (the server stopped before it marked them read).
func (r *reading) keepWaits(ctx context.Context, uids []uint32) error {
	there := make(map[uint32]bool, len(uids))
	for _, uid := range uids {
		there[uid] = true
	}
	rows, err := r.s.o.DB.Query(ctx, `SELECT w.uid_validity, w.mail_uid, w.account_id, w.message_key, w.since, m.id IS NOT NULL
		FROM fax_mail_waits w LEFT JOIN fax_mail_messages m ON m.message_key = w.message_key WHERE w.mailbox = ?`, r.mailbox)
	if err != nil {
		return err
	}
	defer rows.Close()
	r.waits = map[uint32]mailWait{}
	type key struct{ validity, uid uint32 }
	var stale []key
	for rows.Next() {
		var k key
		var w mailWait
		var since httpx.Time
		var done bool
		if err := rows.Scan(&k.validity, &k.uid, &w.account, &w.key, &since, &done); err != nil {
			return err
		}
		if done || k.validity != r.validity || !there[k.uid] {
			stale = append(stale, k)
			continue
		}
		w.since = since.Time
		r.waits[k.uid] = w
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, k := range stale {
		if err := r.removeWait(ctx, k.validity, k.uid); err != nil {
			return err
		}
	}
	return nil
}

// removeWait forgets the wait of a mail of this mailbox.
func (r *reading) removeWait(ctx context.Context, validity, uid uint32) error {
	_, err := r.s.o.DB.Exec(ctx, `DELETE FROM fax_mail_waits WHERE mailbox = ? AND uid_validity = ? AND mail_uid = ?`, r.mailbox, validity, uid)
	return err
}

// mailsOfHour is how many mails of an account count towards MaxPerHour:
// every proven mail taken in the last hour, refused ones too, since each may
// have cost a conversion, and those that wait for a converter. Unproven
// mails do not count, or anyone could use up a person's limit with their
// address in From, and nor do automatic ones, which anyone can have the
// person's mail server send (an out-of-office reply to the fax address).
func (r *reading) mailsOfHour(ctx context.Context, account int64) (int, error) {
	s := r.s
	var n int
	err := s.o.DB.QueryRow(ctx, `SELECT COUNT(*) FROM fax_mail_messages WHERE account_id = ? AND received_at > ?
		AND outcome NOT IN (?, ?, ?, ?, ?, ?)`, account, store.TimeValue(s.now().Add(-time.Hour)),
		MailUnproven, MailDMARCOnly, MailMalformed, MailNoSender, MailTooMany, MailAutomatic).Scan(&n)
	for _, w := range r.waits {
		if w.account == account {
			n++
		}
	}
	return n, err
}

// done marks a handled mail read and, with delete on, deleted.
func (r *reading) done(ctx context.Context, uid uint32) error {
	flags := []string{`\Seen`}
	if r.set.Delete {
		flags = append(flags, `\Deleted`)
		r.deleted = append(r.deleted, uid)
	}
	return r.finish(ctx, uid, flags...)
}

// finish flags a mail nothing more is to be done with and forgets what was
// kept of it.
func (r *reading) finish(ctx context.Context, uid uint32, flags ...string) error {
	if err := r.c.Flag(uid, flags...); err != nil {
		return ErrMailConnect
	}
	r.s.mail.mu.Lock()
	delete(r.s.mail.fails, r.mailbox+r.key(uid))
	r.s.mail.mu.Unlock()
	if _, ok := r.waits[uid]; ok {
		delete(r.waits, uid)
		if err := r.removeWait(ctx, r.validity, uid); err != nil {
			// The next reading removes the row: the mail is read
			logging.Logf("fax", "WARN: mail to fax: mail %s no longer waits: %v", r.key(uid), err)
		}
	}
	return nil
}

func (r *reading) key(uid uint32) string { return idText(int64(r.validity)) + "/" + idText(int64(uid)) }

// fail is what is known of a mail that failed before.
func (r *reading) fail(uid uint32) (mailFail, bool) {
	r.s.mail.mu.Lock()
	defer r.s.mail.mu.Unlock()
	f, ok := r.s.mail.fails[r.mailbox+r.key(uid)]
	return f, ok
}

// keepFails forgets the failures of this mailbox's mails that are no longer
// among uids: one that is marked unread later has its hour again.
func (r *reading) keepFails(uids []uint32) {
	there := make(map[string]bool, len(uids))
	for _, uid := range uids {
		there[r.mailbox+r.key(uid)] = true
	}
	r.s.mail.mu.Lock()
	defer r.s.mail.mu.Unlock()
	for k := range r.s.mail.fails {
		if strings.HasPrefix(k, r.mailbox) && !there[k] {
			delete(r.s.mail.fails, k)
		}
	}
}

// failed notes a mail that could not be handled. It stays new and is
// tried again later (the table of taken mails keeps it from going out
// twice), and the reading goes on with the next mail. Once it failed for
// mailFails it is set aside and its sender is told.
func (r *reading) failed(ctx context.Context, uid uint32, cause error, person taken) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	k := r.mailbox + r.key(uid)
	r.s.mail.mu.Lock()
	if r.s.mail.fails == nil {
		r.s.mail.fails = map[string]mailFail{}
	}
	now := r.s.now()
	f, again := r.s.mail.fails[k]
	if !again {
		f.since = now
	}
	f.n, f.cause = f.n+1, cause
	f.next = now.Add(min(time.Minute<<min(f.n-1, 6), mailFails))
	if person.account.id != 0 {
		f.person = person
	}
	r.s.mail.fails[k] = f
	r.s.mail.mu.Unlock()
	if now.Sub(f.since) < mailFails {
		logging.Logf("fax", "WARN: mail to fax: mail %s failed (try %d): %v", r.key(uid), f.n, cause)
		if r.err == nil {
			r.err = cause
		}
		return nil
	}
	return r.setAside(ctx, uid, fmt.Errorf("failed %d times: %w", f.n, cause), f.person, true)
}

// setAside marks a mail that cannot be taken read, without deleting it, so it
// no longer holds up the mails after it and an admin can still look at it.
// The audit log keeps whose it is, and with tell its sender gets a mail.
func (r *reading) setAside(ctx context.Context, uid uint32, cause error, person taken, tell bool) error {
	if err := r.s.noteAside(ctx, r.set, cause, person, tell); err != nil {
		return err
	}
	logging.Logf("fax", "WARN: mail to fax: mail %s is set aside, marked read: %v", r.key(uid), cause)
	r.skipped = true
	return r.finish(ctx, uid, `\Seen`)
}

// noteAside writes the audit entry of a mail that is set aside and tells its
// sender, whom person names once the sender was proven.
func (s *Service) noteAside(ctx context.Context, set MailSettings, cause error, person taken, tell bool) error {
	tell = tell && person.account.id != 0 && s.ready(ctx)
	person.outcome = MailFailed
	var m mail.Mail
	if tell {
		var err error
		if m, err = s.refusalMail(set, person); err != nil {
			return err
		}
	}
	err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		if tell {
			if err := s.o.Mail.Enqueue(ctx, tx, m); errors.Is(err, mail.ErrAddress) {
				tell = false
			} else if err != nil {
				return err
			}
		}
		return auditlog.Write(ctx, tx, systemActor, auditlog.Entry{Action: "fax.mail_set_aside", TargetType: "fax",
			Details: map[string]any{"from": person.sender, "reason": cutText(cause.Error(), 300), "answered": tell}})
	})
	if err == nil && tell {
		s.o.Mail.Wake()
	}
	return err
}

// rawKey identifies a mail by its bytes: the same mail fetched again.
func rawKey(raw []byte) string {
	h := sha256.New()
	h.Write([]byte("raw:"))
	h.Write(raw)
	return hex.EncodeToString(h.Sum(nil))
}

// sentKey identifies a mail of a proven sender: its Message-ID with the
// sender and the number, so the same mail delivered twice is sent once,
// while a stranger who reuses the Message-ID of someone's mail cannot
// keep it from going out. A mail without a Message-ID is its bytes.
func sentKey(m *inbound.Message, number string, raw []byte) string {
	if m == nil || m.MessageID == "" || m.From == "" {
		return rawKey(raw)
	}
	h := sha256.New()
	h.Write([]byte("id:" + strings.ToLower(m.MessageID) + "\n" + m.From + "\n" + number))
	return hex.EncodeToString(h.Sum(nil))
}

// sender is the account a mail's address belongs to.
type sender struct {
	id       int64
	name     string
	language string
}

// accountByMail finds the one active account with an address; none when
// no account or several have it.
func accountByMail(ctx context.Context, q store.Querier, address string, now time.Time) (sender, error) {
	rows, err := q.Query(ctx, `SELECT a.id, a.username, a.language, a.provider_signed_in_at, COALESCE(p.fresh_sign_in_days, 0),
		CASE WHEN a.identity_source = 'oidc' THEN a.provider_sign_in_due END
		FROM accounts a LEFT JOIN oidc_providers p ON a.identity_source = 'oidc' AND p.id = a.identity_provider_id
		WHERE LOWER(a.email) = ? AND a.status = 'active' ORDER BY a.id LIMIT 2`,
		strings.ToLower(address))
	if err != nil {
		return sender{}, err
	}
	defer rows.Close()
	var found []sender
	var signedInAt, due httpx.Time
	var days int
	for rows.Next() {
		var a sender
		if err := rows.Scan(&a.id, &a.name, &a.language, &signedInAt, &days, &due); err != nil {
			return sender{}, err
		}
		found = append(found, a)
	}
	if err := rows.Err(); err != nil {
		return sender{}, err
	}
	if len(found) != 1 || auth.ProviderSignInStale(signedInAt.Time, now, days) {
		return sender{}, nil
	}
	if auth.ProviderSignInDue(due.Time, now) {
		if last, err := lifecycle.LastOwner(ctx, q, found[0].id, now); err != nil || !last {
			return sender{}, err
		}
	}
	return found[0], nil
}

// sendingBox is the box a person's faxes by mail go out from: their own
// box (the automatic one first), else the first box by id they read.
func sendingBox(ctx context.Context, q store.Querier, accountID int64) (Box, bool, error) {
	cond, args := readable(accountID)
	var id int64
	err := q.QueryRow(ctx, `SELECT b.id FROM fax_boxes b WHERE `+cond+` ORDER BY CASE WHEN b.kind = 'user' THEN 0 ELSE 1 END, b.automatic DESC, b.id LIMIT 1`, args...).Scan(&id)
	if isNoRows(err) {
		return Box{}, false, nil
	}
	if err != nil {
		return Box{}, false, err
	}
	b, err := GetBox(ctx, q, id)
	return b, err == nil, err
}

// MailSender is the box a person's faxes by mail go out from, and
// whether they may send by mail at all: they read a fax box and have an
// extension, as for sending from the console.
func MailSender(ctx context.Context, q store.Querier, accountID int64) (Box, bool, error) {
	b, ok, err := sendingBox(ctx, q, accountID)
	if err != nil || !ok {
		return b, false, err
	}
	if _, err := senderExtension(ctx, q, accountID); errors.Is(err, ErrNoExtension) {
		return b, false, nil
	} else if err != nil {
		return b, false, err
	}
	return b, true, nil
}

// address is what the address a mail went to says: the number in the
// address form, and a person's secret.
type address struct {
	matched bool
	number  string
	secret  string
}

func digits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// readAddress finds the mailbox's address among a mail's recipients and
// reads it. The forms are, with the mailbox fax@example.com:
//
//	number in the address:  fax+<number>[+<secret>]@example.com, or
//	                        <number>[+<secret>]@example.com when every
//	                        address of the domain reaches the mailbox
//	number in the subject:  fax[+<secret>]@example.com
func readAddress(set MailSettings, recipients []string) address {
	name, domain := set.mailbox()
	for _, r := range recipients {
		if inbound.Domain(r) != domain {
			continue
		}
		local := r[:strings.LastIndexByte(r, '@')]
		segs := strings.Split(local, "+")
		if set.NumberIn == NumberInSubject {
			if segs[0] != name || len(segs) > 2 {
				continue
			}
			a := address{matched: true}
			if len(segs) == 2 {
				a.secret = segs[1]
			}
			return a
		}
		if !digits(segs[0]) {
			if segs[0] != name {
				continue
			}
			segs = segs[1:]
		}
		if len(segs) == 0 || len(segs) > 2 || !digits(segs[0]) {
			continue
		}
		a := address{matched: true, number: segs[0]}
		if len(segs) == 2 {
			a.secret = segs[1]
		}
		return a
	}
	return address{}
}

// proof is what proves that a mail comes from its sender.
type proof int

const (
	unproven proof = iota
	// bySecret: the person's secret in the address.
	bySecret
	// byConnection: SPF passed for the From domain, so the server that
	// handed the mail over may send for it, envelope included.
	byConnection
	// bySignature: DKIM passed for the From domain. A signature stays valid
	// when the mail is sent again to another address, so it proves only the
	// header lines it covers.
	bySignature
	// dmarcOnly proves nothing here (#2567): DMARC passed, but neither of the
	// checks it rests on is named, so nobody can say what it proved.
	dmarcOnly
)

// serverProof reads what the receiving mail server's checks prove of the
// domain of a mail's From address: SPF for exactly that domain, else DKIM
// for it. DKIM of a domain inside it, or of one it is inside, counts when
// DMARC passed too: DMARC is what says that the two belong together. A
// DMARC pass without either is dmarcOnly. Only the top header written by
// the trusted server counts: the receiving server writes its headers above
// every one the mail came with.
//
// With all (NEOPBX_FAX_MAIL_ALL_AUTH_HEADERS, #2566) the trusted server's
// headers below that one count too, one per filter, up to the first
// header of another server. That relies on the server removing every
// header with its own name that a mail arrives with, whatever checks the
// header reports. A check that two of these headers report counts only
// when every one of them passed it. why says what was missing when the
// checks prove nothing, for the log.
func serverProof(servID string, all bool, m *inbound.Message) (how proof, why string) {
	if servID == "" {
		return unproven, "no trusted server is set (authserv_id)"
	}
	domain := inbound.Domain(m.From)
	if domain == "" {
		return unproven, "the From address has no domain"
	}
	// By check (dmarc, dkim, spf): how many of the server's headers
	// report it, and how many of them passed it for the From domain.
	reported, passed := map[string]int{}, map[string]int{}
	related := 0 // headers with a DKIM pass of a related domain
	seen := false
	for _, h := range m.Auth {
		if h.ServID != servID {
			if seen {
				break
			}
			continue
		}
		seen = true
		here, ok := map[string]bool{}, map[string]bool{}
		relatedHere := false
		for _, r := range h.Results {
			here[r.Method] = true
			if r.Result != "pass" {
				continue
			}
			switch r.Method {
			case "dmarc":
				ok["dmarc"] = ok["dmarc"] || r.Props["header.from"] == domain
			case "dkim":
				// Some servers (Google) name the signer only in header.i, which
				// may be a domain inside the one that signed
				signer := r.Props["header.d"]
				if signer == "" {
					signer = inbound.Domain(r.Props["header.i"])
				}
				ok["dkim"] = ok["dkim"] || signer == domain
				relatedHere = relatedHere || sameOrganisation(signer, domain)
			case "spf":
				mf := r.Props["smtp.mailfrom"]
				ok["spf"] = ok["spf"] || mf == domain || inbound.Domain(mf) == domain
			}
		}
		for method := range here {
			reported[method]++
			if ok[method] {
				passed[method]++
			}
		}
		if ok["dkim"] || relatedHere {
			related++
		}
		if !all {
			break
		}
	}
	if !seen {
		return unproven, "no Authentication-Results header of the trusted server"
	}
	for _, method := range []string{"spf", "dkim", "dmarc"} {
		if passed[method] > 0 && passed[method] < reported[method] {
			return unproven, "the trusted server's headers disagree on " + method
		}
	}
	switch {
	case passed["spf"] > 0:
		return byConnection, ""
	case passed["dkim"] > 0, passed["dmarc"] > 0 && related > 0 && related == reported["dkim"]:
		return bySignature, ""
	case passed["dmarc"] > 0:
		return dmarcOnly, "the trusted server reports a DMARC pass, but neither an SPF nor a DKIM pass for the From domain"
	}
	return unproven, "the trusted server's checks passed neither SPF nor DKIM for the From domain"
}

// signedMailAge is how old the Date of a mail proven by its signature may
// be. Together with the 30 days the server remembers a mail it took, the
// same signed mail goes out once: a copy sent again later is too old.
const signedMailAge = (mailKeepDays - 1) * 24 * time.Hour

// sameOrganisation reports whether a signing domain may speak for the
// From domain: the same, or one inside the other (DMARC's relaxed
// alignment without the public suffix list, so stricter).
func sameOrganisation(signer, from string) bool {
	return signer == from || strings.HasSuffix(signer, "."+from) || strings.HasSuffix(from, "."+signer)
}

// signedAddress reads the fax address of a mail that only a signature
// proves (#788). What the signature does not cover, the person did not
// write: whoever has a signed mail of a person can send it again to any
// address. So:
//
//   - every signature of the From domain covers the Date and Message-ID
//     lines and the line the address is in (To or Cc), and the Subject
//     when the number is there, each of them once in the mail, and none
//     signs only part of the body (l=);
//   - the Date is at most signedMailAge old and at most a day ahead;
//   - the fax address the receiving server delivered to (Delivered-To,
//     X-Original-To) is one the person wrote in To or Cc, and without
//     such a line the first fax address in them is taken. A mail with the
//     fax address only in Bcc is not taken.
//
// why says which part was missing when the mail is not taken, for the log.
func signedAddress(set MailSettings, m *inbound.Message, now time.Time) (a address, ok bool, why string) {
	from := inbound.Domain(m.From)
	var sigs []inbound.Signature
	for _, sg := range m.Signatures {
		if sameOrganisation(sg.Domain, from) {
			sigs = append(sigs, sg)
		}
	}
	if len(sigs) == 0 {
		return address{}, false, "no DKIM signature of the From domain"
	}
	covered := func(field string) bool {
		if m.Lines[field] != 1 {
			return false
		}
		for _, sg := range sigs {
			if sg.BodyLength || !slices.Contains(sg.Fields, field) {
				return false
			}
		}
		return true
	}
	if !covered("date") {
		return address{}, false, "the signatures do not cover one Date line"
	}
	if m.Date.IsZero() || m.Date.Before(now.Add(-signedMailAge)) || m.Date.After(now.Add(24*time.Hour)) {
		return address{}, false, "the Date is too old or too far ahead"
	}
	// The Message-ID is what the server remembers a taken mail by: signed
	// and once, a copy sent again is the same mail.
	if m.MessageID == "" || !covered("message-id") {
		return address{}, false, "the signatures do not cover one Message-ID line"
	}
	if set.NumberIn == NumberInSubject && !covered("subject") {
		return address{}, false, "the signatures do not cover one Subject line"
	}
	var signed []string
	if covered("to") {
		signed = append(signed, m.To...)
	}
	if covered("cc") {
		signed = append(signed, m.Cc...)
	}
	for _, r := range m.Envelope {
		if a := readAddress(set, []string{r}); a.matched {
			if slices.Contains(signed, r) {
				return a, true, ""
			}
			return address{}, false, "the address the server delivered to is not in a signed To or Cc line"
		}
	}
	if a := readAddress(set, signed); a.matched {
		return a, true, ""
	}
	// A mail the person wrote to the mailbox without a number is theirs
	// and is answered; one they wrote to someone else is not.
	name, domain := set.mailbox()
	for _, r := range signed {
		if inbound.Domain(r) == domain && strings.Split(r[:strings.LastIndexByte(r, '@')], "+")[0] == name {
			return address{}, true, ""
		}
	}
	return address{}, false, "no fax address in a signed To or Cc line"
}

// faxNumber is the number a mail goes to: from its address, or from its
// subject.
func faxNumber(set MailSettings, m *inbound.Message, addr address) string {
	if set.NumberIn == NumberInSubject {
		return normalDial(m.Subject)
	}
	return addr.number
}

// readableChars leaves out letters and digits that look alike.
const readableChars = "abcdefghijkmnpqrstuvwxyz23456789"

func newSecret() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = readableChars[int(b[i])%len(readableChars)]
	}
	return string(b)
}

// MailSecret returns a person's secret, made on first use and again when
// the server's secret does not open the stored one any more. renew makes a
// new one, which ends the old.
func (s *Service) MailSecret(ctx context.Context, q store.Querier, accountID int64, renew bool) (string, error) {
	if s.o.Sealer == nil {
		return "", ErrMailOff
	}
	if !renew {
		var sealed string
		err := q.QueryRow(ctx, `SELECT secret FROM fax_mail_secrets WHERE account_id = ?`, accountID).Scan(&sealed)
		if err != nil && !isNoRows(err) {
			return "", err
		}
		if err == nil {
			secret, err := s.o.Sealer.Open(sealed)
			if err == nil {
				return secret, nil
			}
			logging.Logf("fax", "WARN: mail to fax: the secret of account %d does not open, it gets a new one: %v", accountID, err)
		}
	}
	secret := newSecret()
	sealed, err := s.o.Sealer.Seal(secret)
	if err != nil {
		return "", err
	}
	_, err = q.Exec(ctx, `INSERT INTO fax_mail_secrets (account_id, secret, created_at) VALUES (?, ?, ?)
		ON CONFLICT (account_id) DO UPDATE SET secret = excluded.secret, created_at = excluded.created_at`,
		accountID, sealed, store.TimeValue(s.now()))
	return secret, err
}

// secretMatches compares a secret from an address with the person's.
func (s *Service) secretMatches(ctx context.Context, accountID int64, got string) bool {
	if got == "" || s.o.Sealer == nil {
		return false
	}
	var sealed string
	if err := s.o.DB.QueryRow(ctx, `SELECT secret FROM fax_mail_secrets WHERE account_id = ?`, accountID).Scan(&sealed); err != nil {
		return false
	}
	want, err := s.o.Sealer.Open(sealed)
	if err != nil {
		logging.Logf("fax", "WARN: mail to fax: the secret of account %d does not open: %v", accountID, err)
		return false
	}
	return subtle.ConstantTimeCompare([]byte(strings.ToLower(got)), []byte(want)) == 1
}

// PersonalAddress is the address a person writes to, with their secret
// when secrets prove mails.
func PersonalAddress(set MailSettings, secret string) string {
	name, domain := set.mailbox()
	local := name
	if set.NumberIn == NumberInAddress {
		local += "+<number>"
	}
	if set.Secrets && secret != "" {
		local += "+" + secret
	}
	return local + "@" + domain
}

// taken is a mail on its way through the checks.
type taken struct {
	key     string
	sender  string
	account sender
	subject string
	outcome string
	// answer says a refusal may go back to the sender: the sender is
	// proven, or known and MailDMARCOnly, and the mail is no automatic one.
	answer bool
	// waited says the mail waited for a converter: its refusal is
	// answered whatever else was answered within the hour.
	waited bool
	faxID  int64
	// why says which part of the proof was missing (MailUnproven,
	// MailDMARCOnly), for the log only.
	why string
}

// mailTry is how take looks at a mail.
type mailTry struct {
	// header says raw is only the mail's header, because the mail is
	// larger than a fax may be or for screen.
	header bool
	// screen stops once the sender is proven and returns the message key
	// in key when the header alone identifies it.
	screen bool
	key    string
	// person is the mail with whose it is, once that is proven.
	person taken
	// busy reports a converter timeout even when a final refusal went out.
	busy bool
	// wait is how long the mail waits for a converter, waited says it did
	// at an earlier reading, and last that it does not wait again.
	wait         time.Duration
	waited, last bool
}

// take turns one mail into a fax or refuses it. An error means the mail
// could not be handled now and is tried again, ErrBusy that it waits for a
// converter; a refusal is no error. With try.screen, pending says the mail
// is to be fetched whole and taken, and account whose it is.
func (r *reading) take(ctx context.Context, raw []byte, try *mailTry) (account int64, pending bool, err error) {
	s, set := r.s, r.set
	m, perr := inbound.Parse(raw, inbound.DefaultLimits)
	var addr address
	number := ""
	if m != nil {
		addr = readAddress(set, m.Recipients)
		number = faxNumber(set, m, addr)
	}
	// A mail is remembered by its bytes until its sender is proven, then
	// by its Message-ID (sentKey).
	t := taken{key: rawKey(raw), waited: try.waited}
	sent := sentKey(m, number, raw)
	if done, err := s.takenBefore(ctx, t.key, sent); err != nil || done {
		return 0, false, err
	}
	if perr != nil {
		t.outcome = MailMalformed
		if errors.Is(perr, inbound.ErrTooComplex) && m != nil {
			t.sender = m.From
		}
		return 0, false, s.refuse(ctx, set, t)
	}
	t.sender, t.subject = m.From, m.Subject
	if m.Froms != 1 || m.From == "" {
		t.outcome = MailNoSender
		return 0, false, s.refuse(ctx, set, t)
	}
	acc, err := accountByMail(ctx, s.o.DB, m.From, s.now())
	if err != nil {
		return 0, false, err
	}
	t.account = acc
	how := unproven
	if set.Secrets && acc.id != 0 && s.secretMatches(ctx, acc.id, addr.secret) {
		how = bySecret
	} else {
		how, t.why = serverProof(set.AuthServID, s.o.MailAllAuthHeaders, m)
		if set.Secrets && (how == unproven || how == dmarcOnly) {
			t.why += "; no matching secret"
		}
	}
	if how == bySignature {
		signed, ok, why := signedAddress(set, m, s.now())
		if !ok {
			how, t.why = unproven, "the trusted server passed DKIM, but "+why
		} else if signed != addr {
			addr = signed
			number = faxNumber(set, m, addr)
			sent = sentKey(m, number, raw)
			if done, err := s.takenBefore(ctx, sent); err != nil || done {
				return 0, false, err
			}
		}
	}
	if how == unproven {
		t.outcome = MailUnproven
		return 0, false, s.refuse(ctx, set, t)
	}
	if how == dmarcOnly {
		t.outcome = MailDMARCOnly
		// A person whose mails were taken until now hears why they no longer
		// are. The answer goes only where one went before: to a mail that DMARC
		// passed and that the person signed for the fax address, once per mail.
		if signed, ok, _ := signedAddress(set, m, s.now()); ok && acc.id != 0 && !m.Automatic {
			t.key, t.answer = sentKey(m, faxNumber(set, m, signed), raw), true
			if done, err := s.takenBefore(ctx, t.key); err != nil || done {
				return 0, false, err
			}
		}
		return 0, false, s.refuse(ctx, set, t)
	}
	if !m.Automatic {
		try.person = t
	}
	// Automatic mail never reserves a converter or a place in the hourly
	// allowance. Fetch it whole only when its key needs the body.
	if try.screen && (!m.Automatic || m.MessageID == "") {
		if m.MessageID != "" {
			try.key = sent
		}
		return acc.id, true, nil
	}
	t.key = sent
	if m.Automatic {
		t.outcome = MailAutomatic
		return 0, false, s.refuse(ctx, set, t)
	}
	t.answer = true
	if acc.id == 0 {
		t.outcome = MailUnknownSender
		return 0, false, s.refuse(ctx, set, t)
	}
	box, ok, err := MailSender(ctx, s.o.DB, acc.id)
	if err != nil {
		return 0, false, err
	}
	if !ok {
		t.outcome = MailNotAllowed
		return 0, false, s.refuse(ctx, set, t)
	}
	ext, err := senderExtension(ctx, s.o.DB, acc.id)
	if err != nil {
		return 0, false, err
	}
	// A mail that waited was counted when it came
	if !try.waited {
		n, err := r.mailsOfHour(ctx, acc.id)
		if err != nil {
			return 0, false, err
		}
		if n >= set.MaxPerHour {
			t.outcome = MailTooMany
			return 0, false, s.refuse(ctx, set, t)
		}
	}
	if try.header {
		t.outcome = MailTooLarge
		return 0, false, s.refuse(ctx, set, t)
	}
	subject := cleanLine(m.Subject, 120)
	if set.NumberIn == NumberInSubject {
		subject = ""
	}
	if !addr.matched || number == "" {
		t.outcome = MailNumberMissing
		return 0, false, s.refuse(ctx, set, t)
	}
	// Every attachment must be a file the console takes (Submit refuses
	// the rest): a mail is sent whole or not at all.
	var uploads [][]byte
	for _, a := range m.Attachments {
		uploads = append(uploads, a.Data)
	}
	note := ""
	if set.Cover {
		note = cutText(strings.TrimSpace(m.Text), 2000)
	}
	if len(uploads) == 0 && note == "" {
		t.outcome = MailNoDocument
		return 0, false, s.refuse(ctx, set, t)
	}
	// The outbound rules, emergency numbers and the rest of the routing:
	// a refused number is answered now instead of failing in the queue.
	if _, internal, err := internalBox(ctx, s.o.DB, normalDial(number)); err == nil && !internal {
		if sb := s.sender.Load(); sb != nil {
			if c, ok := sb.s.(Checker); ok {
				if code := routeRefusal(c.CheckFax(ctx, idText(ext.ID), normalDial(number))); code != "" {
					t.outcome = code
					return 0, false, s.refuse(ctx, set, t)
				}
			}
		}
	}
	in := SendInput{Box: box, AccountID: acc.id, Language: s.language(acc.language), Number: number, Subject: subject,
		Note: note, Cover: note != "", Uploads: uploads, routeChecked: true, Holder: "account:" + idText(acc.id), Wait: try.wait}
	actor := auditlog.Actor{ID: acc.id, Name: acc.name, Via: auditlog.ViaSystem}
	f, err := s.Submit(ctx, in, func(tx *store.Tx, f Fax) error {
		t.outcome, t.faxID = MailQueued, f.ID
		if err := s.insertTaken(ctx, tx, t, false); err != nil {
			return err
		}
		action := "fax.queued"
		if f.Status == StatusSent {
			action = "fax.sent_internal"
		}
		return auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: action, TargetType: "fax", TargetID: idText(f.ID), DepartmentID: f.DepartmentID,
			Details: map[string]any{"box": box.Name, "to": f.RemoteNumber, "pages": f.Pages, "cover": f.Cover, "mail": true}})
	})
	if err != nil {
		t.faxID = 0
		p, ok := AsProblem(err)
		try.busy = p == ErrBusy
		if !ok || try.busy && !try.last {
			return 0, false, err
		}
		t.outcome = submitRefusal(p)
		return 0, false, s.refuse(ctx, set, t)
	}
	logging.Logf("fax", "mail to fax: fax %d from %s queued", f.ID, acc.name)
	return 0, false, nil
}

// takenBefore reports whether a mail with one of keys was taken before.
func (s *Service) takenBefore(ctx context.Context, keys ...string) (bool, error) {
	var n int
	err := s.o.DB.QueryRow(ctx, `SELECT COUNT(*) FROM fax_mail_messages WHERE message_key IN (?`+strings.Repeat(", ?", len(keys)-1)+`)`,
		anys(keys)...).Scan(&n)
	return n > 0, err
}

func anys(keys []string) []any {
	out := make([]any, len(keys))
	for i, k := range keys {
		out[i] = k
	}
	return out
}

// routeRefusal is the outcome of a refused route, "" for none (or a check
// that could not run: the queue checks again).
func routeRefusal(err error) string {
	var refused *engine.FaxRefusedError
	switch {
	case err == nil:
		return ""
	case errors.Is(err, engine.ErrFaxEmergency), errors.Is(err, engine.ErrFaxInternal):
		return MailRecipient
	case errors.As(err, &refused):
		return string(refused.Kind)
	}
	return ""
}

func submitRefusal(p *Problem) string {
	switch p {
	case ErrUploadTooLarge:
		return MailTooLarge
	case ErrUploadTooManyPage:
		return MailTooManyPages
	case ErrUploadUnsupported:
		return MailUnsupported
	case ErrUploadCorrupt:
		return MailCorrupt
	case ErrPDFUnsupported:
		return MailPDFOff
	case ErrUploadMissing:
		return MailNoDocument
	case ErrNoExtension:
		return MailNotAllowed
	case ErrBusy:
		return MailBusy
	}
	return MailRecipient
}

// cleanLine makes a subject a plain line of at most max characters.
func cleanLine(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > max {
		s = strings.TrimSpace(string([]rune(s)[:max]))
	}
	return s
}

// cutText keeps at most max bytes of a text, whole characters only.
func cutText(s string, max int) string {
	if len(s) <= max {
		return s
	}
	s = s[:max]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return strings.TrimSpace(s)
}

func (s *Service) insertTaken(ctx context.Context, q store.Querier, t taken, replied bool) error {
	var account, faxID any
	if t.account.id != 0 {
		account = t.account.id
	}
	if t.faxID != 0 {
		faxID = t.faxID
	}
	_, err := q.Exec(ctx, `INSERT INTO fax_mail_messages (message_key, sender, account_id, fax_id, outcome, replied, received_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, t.key, cutText(t.sender, 320), account, faxID, t.outcome, boolInt(replied), store.TimeValue(s.now()))
	return err
}

// refuse records a refused mail and, for a proven sender, answers once an
// hour at most, and always for a mail that waited: when no answer can go to
// that one, it records nothing and says errNoMailReply. Other refusals of
// unproven or automatic mails go only into the server's log: they are what
// anyone can send, and answering them would mail strangers.
func (s *Service) refuse(ctx context.Context, set MailSettings, t taken) error {
	if t.why != "" {
		logging.Logf("fax", "mail to fax: mail from %q refused: %s (%s)", t.sender, t.outcome, t.why)
	} else if !t.answer {
		logging.Logf("fax", "mail to fax: mail from %q refused: %s", t.sender, t.outcome)
	}
	// Without a row in fax_mail_messages the mail is tried again once an
	// admin marks it unread
	unanswered := fmt.Errorf("%w (%s)", errNoMailReply, t.outcome)
	if !t.answer {
		if t.waited {
			// Its sender was proven when it came
			return unanswered
		}
		return s.o.DB.InTx(ctx, func(tx *store.Tx) error { return s.insertTaken(ctx, tx, t, false) })
	}
	var recent int
	if err := s.o.DB.QueryRow(ctx, `SELECT COUNT(*) FROM fax_mail_messages WHERE sender = ? AND replied = 1 AND received_at > ?`,
		t.sender, store.TimeValue(s.now().Add(-time.Hour))).Scan(&recent); err != nil {
		return err
	}
	reply := (recent == 0 || t.waited) && s.ready(ctx)
	if t.waited && !reply {
		return unanswered
	}
	var m mail.Mail
	if reply {
		var err error
		if m, err = s.refusalMail(set, t); err != nil {
			return err
		}
	}
	err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		if err := s.insertTaken(ctx, tx, t, reply); err != nil {
			return err
		}
		actor := systemActor
		if t.account.id != 0 {
			actor = auditlog.Actor{ID: t.account.id, Name: t.account.name, Via: auditlog.ViaSystem}
		}
		if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "fax.mail_refused", TargetType: "fax",
			Details: map[string]any{"from": t.sender, "reason": t.outcome, "answered": reply}}); err != nil {
			return err
		}
		if reply {
			if err := s.o.Mail.Enqueue(ctx, tx, m); err != nil {
				if !errors.Is(err, mail.ErrAddress) {
					return err
				}
				if t.waited {
					return unanswered
				}
			}
		}
		return nil
	})
	if err == nil && reply {
		s.o.Mail.Wake()
	}
	return err
}

// MailAnswered are the refusals a sender hears about, with the codes of a
// number the routing refuses (engine.DecisionKind).
var MailAnswered = []string{MailDMARCOnly, MailUnknownSender, MailNotAllowed, MailTooMany, MailTooLarge, MailNumberMissing, MailNoDocument,
	MailUnsupported, MailTooManyPages, MailCorrupt, MailPDFOff, MailRecipient, MailBusy, MailFailed, "barred", "blocked", "refused", "no_route", "unknown_number"}

// MailErrors are the refusals of the routes of mail to fax and the errors
// of the last reading.
var MailErrors = []*Problem{ErrMailSettingsInvalid, ErrMailProofRequired, ErrMailPasswordRequired, ErrMailOff, ErrMailConnect,
	ErrMailLogin, ErrMailFolder, ErrMailSkipped, ErrBusy}

// MailReasonKey is the language key of a refusal's reason.
func MailReasonKey(code string) string {
	switch code {
	case MailDMARCOnly, MailUnknownSender, MailNotAllowed, MailTooMany, MailTooLarge, MailNumberMissing, MailNoDocument, MailUnsupported,
		MailTooManyPages, MailCorrupt, MailPDFOff, MailFailed:
		return "server.mail.fax_mail_refused.reason." + code
	case MailBusy:
		return "api_errors." + code
	}
	return ErrorKey(code)
}

func (s *Service) refusalMail(set MailSettings, t taken) (mail.Mail, error) {
	lang := s.language(t.account.language)
	subject := s.t(lang, "server.mail.fax_mail_refused.subject", nil)
	lead := s.t(lang, "server.mail.fax_mail_refused.lead", nil)
	if t.subject != "" {
		lead = s.t(lang, "server.mail.fax_mail_refused.lead_named", i18n.Vars{"subject": cleanLine(t.subject, 120)})
	}
	how := s.t(lang, "server.mail.fax_mail_refused.how_address", i18n.Vars{"address": PersonalAddress(set, "")})
	if set.NumberIn == NumberInSubject {
		how = s.t(lang, "server.mail.fax_mail_refused.how_subject", i18n.Vars{"address": PersonalAddress(set, "")})
	}
	if t.outcome == MailDMARCOnly {
		// How to write the number does not help here: what proves the mail does
		how = s.t(lang, "server.mail.fax_mail_refused.dmarc_only_admin", nil)
		if set.Secrets {
			how = s.t(lang, "server.mail.fax_mail_refused.dmarc_only_secret", nil)
		}
	}
	reason := s.t(lang, MailReasonKey(t.outcome), nil)
	paragraphs := []string{lead, reason, how}
	if t.outcome == MailFailed {
		// Nothing was wrong with what the person wrote
		paragraphs = paragraphs[:2]
	}
	c := brandmail.Content{Lang: lang, RTL: rtl(lang), Heading: subject, Paragraphs: paragraphs, Preheader: reason,
		Footer: s.footer(context.Background(), lang)}
	text, html, err := brandmail.Render(c)
	if err != nil {
		return mail.Mail{}, err
	}
	return mail.Mail{Kind: "fax_mail_refused", AccountID: t.account.id, To: t.sender, Lang: lang, Subject: subject, Text: text, HTML: html}, nil
}

// pruneMail forgets the mails taken longer ago than mailKeepDays, and the
// waits left behind in a mailbox that is no longer read.
func (s *Service) pruneMail(ctx context.Context) {
	cut := s.now().Add(-mailKeepDays * 24 * time.Hour)
	for _, q := range []string{`DELETE FROM fax_mail_messages WHERE received_at < ?`, `DELETE FROM fax_mail_waits WHERE since < ?`} {
		if _, err := s.o.DB.Exec(ctx, q, store.TimeValue(cut)); err != nil {
			logging.Logf("fax", "WARN: mail to fax: %v", err)
		}
	}
}
