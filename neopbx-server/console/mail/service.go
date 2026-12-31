package mail

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/neodeskapp/neopbx/neopbx-server/console/linktext"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"net/mail"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/housekeeping"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/cleantext"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// MaxAttempts is how often a mail is tried before it is given up.
const MaxAttempts = 8

// retryAfter is the wait after the n-th failed try (1-based); the last
// value repeats.
var retryAfter = []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour, 3 * time.Hour}

// Retention is how long rows stay in the outbox.
const Retention = 30 * 24 * time.Hour

// The status of a row.
const (
	StatusPending = "pending"
	StatusSent    = "sent"
	StatusFailed  = "failed"
)

// pollEvery is how often the worker looks for due mails without a wake.
const pollEvery = 10 * time.Second

// Options are what New needs.
type Options struct {
	Store  *store.DB
	Sealer *auth.Sealer
	// Transport sends; nil is SMTP{}.
	Transport Transport
	// Inline are the images every HTML part may refer to (the logo).
	Inline []Inline
	// InlineFunc resolves inline images dynamically per message when set.
	InlineFunc func() []Inline
	// Now is the clock; nil is time.Now.
	Now func() time.Time
}

// Service is the server's mail service.
type Service struct {
	db         *store.DB
	sealer     *auth.Sealer
	transport  Transport
	inline     []Inline
	inlineFunc func() []Inline
	now        func() time.Time
	wake       chan struct{}
	sink       bool

	mu      sync.Mutex
	sources map[string]AttachmentSource
}

// AttachmentSource reads the file of an attachment's Ref, given the part
// after "<source>:". ok false is a file that is gone: its mail says it is
// attached, so the mail does not go out (ErrAttachmentGone).
type AttachmentSource func(ctx context.Context, id string) (a Attachment, ok bool, err error)

// SetAttachmentSource registers where the files of refs "<name>:..." are
// read from.
func (s *Service) SetAttachmentSource(name string, src AttachmentSource) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sources == nil {
		s.sources = map[string]AttachmentSource{}
	}
	s.sources[name] = src
}

// ErrAttachmentGone is a queued mail whose attached file was deleted
// before the mail went out: the mail is not sent, since its text says the
// file is attached (#2566).
var ErrAttachmentGone = errors.New("the attached file was deleted before the mail went out")

// resolve reads the files of the attachments that are refs.
func (s *Service) resolve(ctx context.Context, list []Attachment) ([]Attachment, error) {
	var out []Attachment
	for _, a := range list {
		if a.Ref == "" {
			out = append(out, a)
			continue
		}
		name, id, _ := strings.Cut(a.Ref, ":")
		s.mu.Lock()
		src := s.sources[name]
		s.mu.Unlock()
		if src == nil {
			return nil, fmt.Errorf("no source for the attachment %s", a.Ref)
		}
		got, ok, err := src(ctx, id)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, ErrAttachmentGone
		}
		got.Name, got.ContentType, got.Ref = a.Name, a.ContentType, ""
		out = append(out, got)
	}
	return out, nil
}

// New builds the service. It sends nothing until Run.
func New(o Options) *Service {
	s := &Service{db: o.Store, sealer: o.Sealer, transport: o.Transport, inline: o.Inline, inlineFunc: o.InlineFunc, now: o.Now, wake: make(chan struct{}, 1)}
	if s.transport == nil {
		s.transport = &SMTP{}
	}
	if s.now == nil {
		s.now = time.Now
	}
	_, s.sink = s.transport.(*Sink)
	return s
}

// SinkMode reports whether mails go to the test sink.
func (s *Service) SinkMode() bool { return s.sink }

// Settings reads the stored settings.
func (s *Service) Settings(ctx context.Context) (Settings, error) {
	return Load(ctx, s.db, s.sealer)
}

// Save stores checked settings.
func (s *Service) Save(ctx context.Context, q store.Querier, p signinproof.Proof, set Settings) error {
	return Store(ctx, q, p, s.sealer, set, s.now())
}

// Ready reports whether mails can go out now. With q set it reads in that
// transaction.
func (s *Service) Ready(ctx context.Context, q store.Querier) (Settings, bool, error) {
	if q == nil {
		q = s.db
	}
	set, err := Load(ctx, q, s.sealer)
	if err != nil {
		return Settings{}, false, err
	}
	return set, set.Configured(), nil
}

// Mail is one mail to queue.
type Mail struct {
	Kind      string
	AccountID int64
	To        string
	Lang      string
	Subject   string
	Text      string
	HTML      string
	// Attachments go along sealed with the body while the mail waits.
	Attachments []Attachment
}

type sealedBody struct {
	Text        string       `json:"text"`
	HTML        string       `json:"html"`
	Attachments []Attachment `json:"attachments,omitempty"`
}

// Enqueue writes a mail into the queue on q, usually the transaction of
// the change it tells about. Call Wake after the commit.
func (s *Service) Enqueue(ctx context.Context, q store.Querier, m Mail) error {
	if a, err := mail.ParseAddress(m.To); err != nil || a.Address != m.To {
		return ErrAddress
	}
	raw, err := json.Marshal(sealedBody{Text: m.Text, HTML: m.HTML, Attachments: m.Attachments})
	if err != nil {
		return err
	}
	body, err := s.sealer.Seal(string(raw))
	if err != nil {
		return err
	}
	var account any
	if m.AccountID != 0 {
		account = m.AccountID
	}
	now := store.TimeValue(s.now())
	_, err = q.Exec(ctx, `INSERT INTO mail_queue (kind, account_id, recipient, language, subject, body, status, next_attempt_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, 'pending', ?, ?, ?)`, m.Kind, account, m.To, m.Lang, oneLine(m.Subject), body, now, now, now)
	return err
}

// Wake makes the worker look for due mails now.
func (s *Service) Wake() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// message is the Message of a mail with the settings' sender.
func (s *Service) message(set Settings, m Mail) Message {
	inline := s.inline
	if s.inlineFunc != nil {
		inline = s.inlineFunc()
	}
	return Message{Kind: m.Kind, From: mail.Address{Name: linktext.FreeName(set.FromName, ""), Address: set.FromAddress}, To: m.To, Lang: m.Lang,
		Subject: m.Subject, Text: m.Text, HTML: m.HTML, Inline: inline, Attachments: m.Attachments}
}

// ErrNotConfigured is a send without SMTP settings.
var ErrNotConfigured = errors.New("mail: the mail settings are not set")

// SendNow sends a mail at once, outside the queue, and returns the mail
// server's refusal. The test mail uses it.
func (s *Service) SendNow(ctx context.Context, set Settings, m Mail) error {
	if !set.Configured() {
		return ErrNotConfigured
	}
	msg := s.message(set, m)
	raw, err := Build(msg, s.now())
	if err != nil {
		return err
	}
	return s.transport.Send(ctx, set, msg, raw)
}

// Run sends due mails until ctx ends.
func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(pollEvery)
	defer t.Stop()
	for {
		if _, err := s.RunOnce(ctx); err != nil && ctx.Err() == nil {
			logging.Logf("mail", "ERROR: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.wake:
		}
	}
}

type due struct {
	id       int64
	kind     string
	to, lang string
	subject  string
	body     string
	attempts int
}

// lastKind is the kind of mail that waits behind every other: an import
// queues one for each of up to a thousand people, and a password reset
// must not wait for them (#2637).
const lastKind = "welcome"

// mailsPerRun is the most mails one RunOnce tries.
const mailsPerRun = 50

// RunOnce sends the mails that are due and returns how many it tried.
// Mails of lastKind go one at a time, each after what came meanwhile.
func (s *Service) RunOnce(ctx context.Context) (int, error) {
	n, err := s.sendDue(ctx, "<>", mailsPerRun)
	for err == nil && n < mailsPerRun {
		var last, other int
		if last, err = s.sendDue(ctx, "=", 1); err != nil || last == 0 {
			return n, err
		}
		other, err = s.sendDue(ctx, "<>", mailsPerRun)
		n += last + other
	}
	return n, err
}

// sendDue sends at most limit due mails, oldest first: those of lastKind
// with is "=", the others with "<>".
func (s *Service) sendDue(ctx context.Context, is string, limit int) (int, error) {
	rows, err := s.db.Query(ctx, `SELECT id, kind, recipient, language, subject, body, attempts FROM mail_queue
		WHERE status = 'pending' AND next_attempt_at <= ? AND kind `+is+` ? ORDER BY id LIMIT ?`, store.TimeValue(s.now()), lastKind, limit)
	if err != nil {
		return 0, err
	}
	var list []due
	for rows.Next() {
		var d due
		if err := rows.Scan(&d.id, &d.kind, &d.to, &d.lang, &d.subject, &d.body, &d.attempts); err != nil {
			rows.Close()
			return 0, err
		}
		list = append(list, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if len(list) == 0 {
		return 0, nil
	}
	set, err := s.Settings(ctx)
	if err != nil {
		return 0, err
	}
	for _, d := range list {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		s.deliver(ctx, set, d)
	}
	return len(list), nil
}

func (s *Service) deliver(ctx context.Context, set Settings, d due) {
	var sendErr error
	var body sealedBody
	if plain, err := s.sealer.Open(d.body); err != nil {
		sendErr = errors.New("the mail cannot be read with this server's secret")
		d.attempts = MaxAttempts - 1
	} else if err := json.Unmarshal([]byte(plain), &body); err != nil {
		sendErr = err
		d.attempts = MaxAttempts - 1
	} else if !set.Configured() {
		sendErr = ErrNotConfigured
	} else if files, err := s.resolve(ctx, body.Attachments); err != nil {
		sendErr = err
		if errors.Is(err, ErrAttachmentGone) {
			// Trying again cannot bring the file back.
			d.attempts = MaxAttempts - 1
		}
	} else {
		sendErr = s.SendNow(ctx, set, Mail{Kind: d.kind, To: d.to, Lang: d.lang, Subject: d.subject, Text: body.Text, HTML: body.HTML, Attachments: files})
	}
	now := s.now()
	if sendErr == nil {
		_, err := s.db.Exec(ctx, `UPDATE mail_queue SET status = 'sent', body = '', attempts = attempts + 1, last_error = '', sent_at = ?, updated_at = ? WHERE id = ?`,
			store.TimeValue(now), store.TimeValue(now), d.id)
		if err != nil {
			logging.Logf("mail", "ERROR: mark mail %d sent: %v", d.id, err)
		}
		return
	}
	attempts := d.attempts + 1
	reason := errorText(sendErr)
	if attempts >= MaxAttempts {
		logging.Logf("mail", "WARN: gave up the %s mail %d after %d tries: %s", d.kind, d.id, attempts, reason)
		_, err := s.db.Exec(ctx, `UPDATE mail_queue SET status = 'failed', body = '', attempts = ?, last_error = ?, updated_at = ? WHERE id = ?`,
			attempts, reason, store.TimeValue(now), d.id)
		if err != nil {
			logging.Logf("mail", "ERROR: mark mail %d failed: %v", d.id, err)
		}
		return
	}
	wait := retryAfter[min(attempts, len(retryAfter))-1]
	logging.Logf("mail", "WARN: the %s mail %d failed (try %d), next try in %s: %s", d.kind, d.id, attempts, wait, reason)
	_, err := s.db.Exec(ctx, `UPDATE mail_queue SET attempts = ?, last_error = ?, next_attempt_at = ?, updated_at = ? WHERE id = ?`,
		attempts, reason, store.TimeValue(now.Add(wait)), store.TimeValue(now), d.id)
	if err != nil {
		logging.Logf("mail", "ERROR: note the failed try of mail %d: %v", d.id, err)
	}
}

// errorText is an error as the outbox shows it: one line, at most 300
// characters.
func errorText(err error) string {
	t := oneLine(cleantext.Cut(err.Error(), 1200))
	if utf8.RuneCountInString(t) > 300 {
		t = string([]rune(t)[:300])
	}
	return t
}

// OutboxEntry is a row of the outbox as the API lists it.
type OutboxEntry struct {
	ID            string      `json:"id"`
	Kind          string      `json:"kind"`
	Recipient     string      `json:"recipient"`
	Subject       string      `json:"subject"`
	Status        string      `json:"status"`
	Attempts      int         `json:"attempts"`
	LastError     string      `json:"last_error"`
	CreatedAt     httpx.Time  `json:"created_at"`
	NextAttemptAt *httpx.Time `json:"next_attempt_at"`
	SentAt        *httpx.Time `json:"sent_at"`
}

// Outbox lists the queue, newest first.
func (s *Service) Outbox(ctx context.Context, limit, offset int) ([]OutboxEntry, int, error) {
	var total int
	if err := s.db.QueryRow(ctx, `SELECT COUNT(*) FROM mail_queue`).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Query(ctx, `SELECT id, kind, recipient, subject, status, attempts, last_error, created_at, next_attempt_at, sent_at
		FROM mail_queue ORDER BY id DESC LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []OutboxEntry{}
	for rows.Next() {
		var e OutboxEntry
		var id int64
		var next, sent httpx.Time
		if err := rows.Scan(&id, &e.Kind, &e.Recipient, &e.Subject, &e.Status, &e.Attempts, &e.LastError, &e.CreatedAt, &next, &sent); err != nil {
			return nil, 0, err
		}
		e.ID = fmt.Sprint(id)
		if e.Status == StatusPending && !next.IsZero() {
			e.NextAttemptAt = &next
		}
		if !sent.IsZero() {
			e.SentAt = &sent
		}
		out = append(out, e)
	}
	return out, total, rows.Err()
}

// Housekeeping registers the deletion of old outbox rows and of browsers
// no account signed in from for 400 days.
func (s *Service) Housekeeping(h *housekeeping.Service) {
	h.Add(housekeeping.Rule{Name: "mail outbox", Table: "mail_queue", Column: "created_at",
		Keep: func(context.Context) time.Duration { return Retention }})
	h.Add(housekeeping.Rule{Name: "known browsers", Table: "known_browsers", Column: "last_seen_at", Key: "account_id, browser_hash",
		Keep: func(context.Context) time.Duration { return KnownBrowserLife }})
}

// KnownBrowserLife is how long a browser stays known to an account
// without a sign-in from it.
const KnownBrowserLife = 400 * 24 * time.Hour
