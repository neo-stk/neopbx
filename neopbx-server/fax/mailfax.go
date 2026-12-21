package fax

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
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
)

// mailState is what the API shows of the last reading of the mailbox.
type mailState struct {
	mu  sync.Mutex
	at  time.Time
	err string
}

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
			if err == nil && set.Enabled {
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
func (s *Service) connect(ctx context.Context, set MailSettings, maxLiteral int) (*imap.Client, error) {
	c, err := imap.Dial(ctx, imap.Options{Host: set.Host, Port: set.Port, Security: set.Security, RootCAs: s.o.MailRootCAs,
		MaxLiteral: maxLiteral, Timeout: time.Minute})
	if err != nil {
		logging.Logf("fax", "WARN: mail to fax: connect to %s:%d: %v", set.Host, set.Port, err)
		return nil, ErrMailConnect
	}
	if err := c.Login(set.Username, set.Password); err != nil {
		c.Close()
		if errors.Is(err, imap.ErrLogin) {
			return nil, ErrMailLogin
		}
		logging.Logf("fax", "WARN: mail to fax: login: %v", err)
		return nil, ErrMailConnect
	}
	if _, err := c.Select(set.Folder); err != nil {
		c.Close()
		if errors.Is(err, imap.ErrFolder) {
			return nil, ErrMailFolder
		}
		return nil, ErrMailConnect
	}
	return c, nil
}

// CheckMailbox signs in with set and opens the folder, then leaves: the
// test of the settings page. It reads no mail.
func (s *Service) CheckMailbox(ctx context.Context, set MailSettings) error {
	c, err := s.connect(ctx, set, 1<<20)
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

// PollMail reads the new mails of the mailbox once and takes each.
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
	c, err := s.connect(ctx, set, limit+64<<10)
	if err != nil {
		return err
	}
	defer c.Close()
	uids, err := c.SearchUnseen()
	if err != nil {
		return ErrMailConnect
	}
	if len(uids) > mailPerPoll {
		uids = uids[:mailPerPoll]
	}
	sizes, err := c.Sizes(uids)
	if err != nil {
		return ErrMailConnect
	}
	var deleted []uint32
	for _, uid := range uids {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		header := sizes[uid] > limit
		raw, err := c.Fetch(uid, header)
		if err != nil {
			return ErrMailConnect
		}
		if err := s.TakeMail(ctx, set, raw, header); err != nil {
			// The mail stays new and is taken at the next reading; the
			// table of taken mails keeps it from going out twice.
			return err
		}
		flags := []string{`\Seen`}
		if set.Delete {
			flags = append(flags, `\Deleted`)
			deleted = append(deleted, uid)
		}
		if err := c.Flag(uid, flags...); err != nil {
			return ErrMailConnect
		}
	}
	if len(deleted) > 0 {
		if err := c.Expunge(deleted); err != nil {
			return ErrMailConnect
		}
	}
	_ = c.Logout()
	return nil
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
	rows, err := q.Query(ctx, `SELECT a.id, a.username, a.language, a.provider_signed_in_at, COALESCE(p.fresh_sign_in_days, 0)
		FROM accounts a LEFT JOIN oidc_providers p ON a.identity_source = 'oidc' AND p.id = a.identity_provider_id
		WHERE LOWER(a.email) = ? AND a.status = 'active' ORDER BY a.id LIMIT 2`,
		strings.ToLower(address))
	if err != nil {
		return sender{}, err
	}
	defer rows.Close()
	var found []sender
	var signedInAt httpx.Time
	var days int
	for rows.Next() {
		var a sender
		if err := rows.Scan(&a.id, &a.name, &a.language, &signedInAt, &days); err != nil {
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

// provenByServer reports whether the receiving mail server's checks prove
// that a mail comes from the domain of its From address: DMARC passed for
// that domain, or DKIM or SPF passed for exactly that domain. Only the
// top header written by the trusted server counts: the receiving server
// writes its header above every one the mail came with.
func provenByServer(servID string, m *inbound.Message) bool {
	if servID == "" {
		return false
	}
	domain := inbound.Domain(m.From)
	if domain == "" {
		return false
	}
	for _, h := range m.Auth {
		if h.ServID != servID {
			continue
		}
		for _, r := range h.Results {
			if r.Result != "pass" {
				continue
			}
			switch r.Method {
			case "dmarc":
				if r.Props["header.from"] == domain {
					return true
				}
			case "dkim":
				if r.Props["header.d"] == domain || inbound.Domain(r.Props["header.i"]) == domain {
					return true
				}
			case "spf":
				mf := r.Props["smtp.mailfrom"]
				if mf == domain || inbound.Domain(mf) == domain {
					return true
				}
			}
		}
		return false
	}
	return false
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

// MailSecret returns a person's secret, made on first use. renew makes a
// new one, which ends the old.
func (s *Service) MailSecret(ctx context.Context, q store.Querier, accountID int64, renew bool) (string, error) {
	if s.o.Sealer == nil {
		return "", ErrMailOff
	}
	if !renew {
		var sealed string
		err := q.QueryRow(ctx, `SELECT secret FROM fax_mail_secrets WHERE account_id = ?`, accountID).Scan(&sealed)
		if err == nil {
			return s.o.Sealer.Open(sealed)
		}
		if !isNoRows(err) {
			return "", err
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
	// proven and the mail is no automatic one.
	answer bool
	faxID  int64
}

// TakeMail turns one mail into a fax or refuses it. headerOnly says raw
// is only the mail's header because the mail is larger than a fax may
// be. An error means the mail could not be handled now and is tried
// again; a refusal is no error.
func (s *Service) TakeMail(ctx context.Context, set MailSettings, raw []byte, headerOnly bool) error {
	m, perr := inbound.Parse(raw, inbound.DefaultLimits)
	var addr address
	number := ""
	if m != nil {
		addr = readAddress(set, m.Recipients)
		number = addr.number
		if set.NumberIn == NumberInSubject {
			number = normalDial(m.Subject)
		}
	}
	// A mail is remembered by its bytes until its sender is proven, then
	// by its Message-ID (sentKey).
	t := taken{key: rawKey(raw)}
	sent := sentKey(m, number, raw)
	var n int
	if err := s.o.DB.QueryRow(ctx, `SELECT COUNT(*) FROM fax_mail_messages WHERE message_key IN (?, ?)`, t.key, sent).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	if perr != nil {
		t.outcome = MailMalformed
		if errors.Is(perr, inbound.ErrTooComplex) && m != nil {
			t.sender = m.From
		}
		return s.refuse(ctx, set, t)
	}
	t.sender, t.subject = m.From, m.Subject
	if m.Froms != 1 || m.From == "" {
		t.outcome = MailNoSender
		return s.refuse(ctx, set, t)
	}
	acc, err := accountByMail(ctx, s.o.DB, m.From, s.now())
	if err != nil {
		return err
	}
	t.account = acc
	proven := provenByServer(set.AuthServID, m) || (set.Secrets && acc.id != 0 && s.secretMatches(ctx, acc.id, addr.secret))
	if !proven {
		t.outcome = MailUnproven
		return s.refuse(ctx, set, t)
	}
	t.key = sent
	if m.Automatic {
		t.outcome = MailAutomatic
		return s.refuse(ctx, set, t)
	}
	t.answer = true
	if acc.id == 0 {
		t.outcome = MailUnknownSender
		return s.refuse(ctx, set, t)
	}
	box, ok, err := MailSender(ctx, s.o.DB, acc.id)
	if err != nil {
		return err
	}
	if !ok {
		t.outcome = MailNotAllowed
		return s.refuse(ctx, set, t)
	}
	ext, err := senderExtension(ctx, s.o.DB, acc.id)
	if err != nil {
		return err
	}
	if err := s.o.DB.QueryRow(ctx, `SELECT COUNT(*) FROM fax_mail_messages WHERE account_id = ? AND outcome = ? AND received_at > ?`,
		acc.id, MailQueued, store.TimeValue(s.now().Add(-time.Hour))).Scan(&n); err != nil {
		return err
	}
	if n >= set.MaxPerHour {
		t.outcome = MailTooMany
		return s.refuse(ctx, set, t)
	}
	if headerOnly {
		t.outcome = MailTooLarge
		return s.refuse(ctx, set, t)
	}
	subject := cleanLine(m.Subject, 120)
	if set.NumberIn == NumberInSubject {
		subject = ""
	}
	if !addr.matched || number == "" {
		t.outcome = MailNumberMissing
		return s.refuse(ctx, set, t)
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
		return s.refuse(ctx, set, t)
	}
	// The outbound rules, emergency numbers and the rest of the routing:
	// a refused number is answered now instead of failing in the queue.
	if _, internal, err := internalBox(ctx, s.o.DB, normalDial(number)); err == nil && !internal {
		if sb := s.sender.Load(); sb != nil {
			if c, ok := sb.s.(Checker); ok {
				if code := routeRefusal(c.CheckFax(ctx, idText(ext.ID), normalDial(number))); code != "" {
					t.outcome = code
					return s.refuse(ctx, set, t)
				}
			}
		}
	}
	in := SendInput{Box: box, AccountID: acc.id, Language: s.language(acc.language), Number: number, Subject: subject,
		Note: note, Cover: note != "", Uploads: uploads, routeChecked: true, Holder: "account:" + idText(acc.id)}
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
		if !ok {
			return err
		}
		t.outcome = submitRefusal(p)
		return s.refuse(ctx, set, t)
	}
	logging.Logf("fax", "mail to fax: fax %d from %s queued", f.ID, acc.name)
	return nil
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
// hour at most. Refusals of unproven or automatic mails go only into the
// server's log: they are what anyone can send, and answering them would
// mail strangers.
func (s *Service) refuse(ctx context.Context, set MailSettings, t taken) error {
	if !t.answer {
		logging.Logf("fax", "mail to fax: mail from %q refused: %s", t.sender, t.outcome)
		return s.o.DB.InTx(ctx, func(tx *store.Tx) error { return s.insertTaken(ctx, tx, t, false) })
	}
	var recent int
	if err := s.o.DB.QueryRow(ctx, `SELECT COUNT(*) FROM fax_mail_messages WHERE sender = ? AND replied = 1 AND received_at > ?`,
		t.sender, store.TimeValue(s.now().Add(-time.Hour))).Scan(&recent); err != nil {
		return err
	}
	reply := recent == 0 && s.ready(ctx)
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
			if err := s.o.Mail.Enqueue(ctx, tx, m); err != nil && !errors.Is(err, mail.ErrAddress) {
				return err
			}
		}
		return nil
	})
	if err == nil && reply {
		s.o.Mail.Wake()
	}
	return err
}

// MailAnswered are the refusals a proven sender hears about, with the
// codes of a number the routing refuses (engine.DecisionKind).
var MailAnswered = []string{MailUnknownSender, MailNotAllowed, MailTooMany, MailTooLarge, MailNumberMissing, MailNoDocument,
	MailUnsupported, MailTooManyPages, MailCorrupt, MailPDFOff, MailRecipient, "barred", "blocked", "refused", "no_route", "unknown_number"}

// MailErrors are the refusals of the routes of mail to fax.
var MailErrors = []*Problem{ErrMailSettingsInvalid, ErrMailProofRequired, ErrMailPasswordRequired, ErrMailOff, ErrMailConnect,
	ErrMailLogin, ErrMailFolder}

// MailReasonKey is the language key of a refusal's reason.
func MailReasonKey(code string) string {
	switch code {
	case MailUnknownSender, MailNotAllowed, MailTooMany, MailTooLarge, MailNumberMissing, MailNoDocument, MailUnsupported,
		MailTooManyPages, MailCorrupt, MailPDFOff:
		return "server.mail.fax_mail_refused.reason." + code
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
	reason := s.t(lang, MailReasonKey(t.outcome), nil)
	c := brandmail.Content{Lang: lang, RTL: rtl(lang), Heading: subject, Paragraphs: []string{lead, reason, how}, Preheader: reason,
		Footer: s.footer(context.Background(), lang)}
	text, html, err := brandmail.Render(c)
	if err != nil {
		return mail.Mail{}, err
	}
	return mail.Mail{Kind: "fax_mail_refused", AccountID: t.account.id, To: t.sender, Lang: lang, Subject: subject, Text: text, HTML: html}, nil
}

// pruneMail forgets the mails taken longer ago than mailKeepDays.
func (s *Service) pruneMail(ctx context.Context) {
	cut := s.now().Add(-mailKeepDays * 24 * time.Hour)
	if _, err := s.o.DB.Exec(ctx, `DELETE FROM fax_mail_messages WHERE received_at < ?`, store.TimeValue(cut)); err != nil {
		logging.Logf("fax", "WARN: mail to fax: %v", err)
	}
}
