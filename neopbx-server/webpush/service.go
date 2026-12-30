package webpush

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/session"
	"github.com/neodeskapp/neopbx/neopbx-server/console/ssrfguard"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/cleantext"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// Settings of the web caller's push, rows of server_config.
const (
	// SettingPush switches push for incoming calls on or off ("on" by
	// default).
	SettingPush = "webcaller.push"
	// SettingShowCaller puts the caller's name and number into the push
	// message ("off" by default): the message then passes the browser
	// maker's push service, encrypted, but with the caller in it.
	SettingShowCaller = "webcaller.push_show_caller"
)

// MaxSubscriptions is how many browsers one account may subscribe; a new
// one beyond it replaces the oldest.
const MaxSubscriptions = 10

// pushHosts are the push services of the browsers people use. A
// subscription whose endpoint is elsewhere is refused, so the server
// never posts to an address a browser made up.
var pushHosts = []string{
	"fcm.googleapis.com",                // Chrome, Opera, Samsung Internet, Edge on Android
	"updates.push.services.mozilla.com", // Firefox
	".push.apple.com",                   // Safari on macOS 13+, Home Screen web apps on iOS 16.4+
	".notify.windows.com",               // Edge on Windows (WNS)
	"push.services.mozilla.com",
}

// AllowedEndpoint reports whether a subscription's endpoint is an https
// address of a known push service, on the default port, without
// credentials.
func AllowedEndpoint(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || len(raw) > 1024 {
		return false
	}
	h := strings.ToLower(u.Hostname())
	for _, p := range pushHosts {
		if strings.HasPrefix(p, ".") && strings.HasSuffix(h, p) && len(h) > len(p) {
			return true
		}
		if h == p {
			return true
		}
	}
	return false
}

// Subscription is a browser's push subscription.
type Subscription struct {
	ID           int64       `json:"id,string"`
	AccountID    int64       `json:"-"`
	Endpoint     string      `json:"-"`
	Service      string      `json:"service"`
	Label        string      `json:"label"`
	CreatedAt    httpx.Time  `json:"created_at"`
	LastSentAt   *httpx.Time `json:"last_sent_at"`
	LastError    string      `json:"last_error"`
	p256dh, auth []byte
}

// Problem is a refusal with its HTTP status and code; each code has the
// text api_errors.<code> in every language file.
type Problem struct {
	Status int
	Code   string
}

func (p *Problem) Error() string { return "webpush: " + p.Code }

// AsProblem returns the Problem in err, if there is one.
func AsProblem(err error) (*Problem, bool) {
	var p *Problem
	ok := errors.As(err, &p)
	return p, ok
}

// The refusals of the package.
var (
	ErrEndpoint     = &Problem{Status: http.StatusBadRequest, Code: "push_endpoint_refused"}
	ErrKeys         = &Problem{Status: http.StatusBadRequest, Code: "push_keys_invalid"}
	ErrNotFound     = &Problem{Status: http.StatusNotFound, Code: "push_subscription_not_found"}
	ErrPushOff      = &Problem{Status: http.StatusConflict, Code: "push_off"}
	ErrLabelTooLong = &Problem{Status: http.StatusBadRequest, Code: "push_label_invalid"}
)

// serviceName names the push service of an endpoint for people.
func serviceName(endpoint string) string {
	u, err := url.Parse(endpoint)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// Options are what a Service is made of.
type Options struct {
	DB     *store.DB
	Sealer Sealer
	// Subject is the contact push services see in the VAPID token: the
	// console's https address or a mailto. Empty is the product's address.
	Subject func() string
	// AllowEndpoint overrides AllowedEndpoint, for tests with a fake push
	// service.
	AllowEndpoint func(string) bool
	// Client sends the pushes. Nil is a client that connects only to
	// public addresses (ssrfguard).
	Client *http.Client
	// Now is the clock; nil is time.Now.
	Now func() time.Time
}

// Service holds the keys and the subscriptions and sends pushes.
type Service struct {
	o             Options
	sessionPolicy func(context.Context) (session.Policy, error)

	mu   sync.Mutex
	keys *Keys
}

// New returns a service. Its keys are made on first use.
func New(o Options) *Service {
	if o.AllowEndpoint == nil {
		o.AllowEndpoint = AllowedEndpoint
	}
	if o.Client == nil {
		o.Client = ssrfguard.Policy{}.HTTPClient(15 * time.Second)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Subject == nil {
		o.Subject = func() string { return "" }
	}
	return &Service{o: o}
}

func (s *Service) SetSessionPolicy(policy func(context.Context) (session.Policy, error)) {
	s.sessionPolicy = policy
}

// Keys returns the VAPID keys, made and stored on first use. When the
// stored key could not be opened, a new one is made and every
// subscription is dropped, since none of them works with the new key.
func (s *Service) Keys(ctx context.Context) (*Keys, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.keys != nil {
		return s.keys, nil
	}
	k, replaced, err := LoadKeys(ctx, s.o.DB, s.o.Sealer)
	if err != nil {
		return nil, err
	}
	if replaced {
		if _, err := s.o.DB.Exec(ctx, `DELETE FROM push_subscriptions`); err != nil {
			return nil, err
		}
	}
	s.keys = k
	return k, nil
}

// Settings are the push settings.
type Settings struct {
	Enabled    bool `json:"enabled"`
	ShowCaller bool `json:"show_caller"`
}

// ReadSettings reads the settings.
func ReadSettings(ctx context.Context, q store.Querier) (Settings, error) {
	st := Settings{Enabled: true}
	rows, err := q.Query(ctx, `SELECT key, value FROM server_config WHERE key IN (?, ?)`, SettingPush, SettingShowCaller)
	if err != nil {
		return st, err
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return st, err
		}
		switch k {
		case SettingPush:
			st.Enabled = v != "off"
		case SettingShowCaller:
			st.ShowCaller = v == "on"
		}
	}
	return st, rows.Err()
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

// WriteSettings saves the settings in tx.
func WriteSettings(ctx context.Context, tx *store.Tx, st Settings, now time.Time) error {
	for k, v := range map[string]string{SettingPush: onOff(st.Enabled), SettingShowCaller: onOff(st.ShowCaller)} {
		if err := store.PutConfig(ctx, tx, k, v, now); err != nil {
			return err
		}
	}
	return nil
}

// Input is a subscription as the browser's PushSubscription.toJSON()
// gives it, with a label for people.
type Input struct {
	Endpoint string `json:"endpoint"`
	Keys     struct {
		P256DH string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
	Label string `json:"label"`
	// ExpirationTime is what toJSON() writes; push services in use leave
	// it null, and the server does not use it.
	ExpirationTime *float64 `json:"expirationTime"`
}

// Check reads a subscription: an endpoint of a known push service and
// keys that work.
func (s *Service) Check(in Input) (Subscription, error) {
	var sub Subscription
	if !s.o.AllowEndpoint(in.Endpoint) {
		return sub, ErrEndpoint
	}
	p, err1 := b64.DecodeString(strings.TrimRight(in.Keys.P256DH, "="))
	a, err2 := b64.DecodeString(strings.TrimRight(in.Keys.Auth, "="))
	if err1 != nil || err2 != nil || len(a) != 16 {
		return sub, ErrKeys
	}
	if _, err := ecdh.P256().NewPublicKey(p); err != nil {
		return sub, ErrKeys
	}
	label := strings.TrimSpace(in.Label)
	if len([]rune(label)) > 80 || strings.ContainsFunc(label, func(r rune) bool { return r < 0x20 }) {
		return sub, ErrLabelTooLong
	}
	return Subscription{Endpoint: in.Endpoint, Label: label, Service: serviceName(in.Endpoint), p256dh: p, auth: a}, nil
}

const subColumns = `push_subscriptions.id, push_subscriptions.account_id, endpoint, p256dh, auth, label, push_subscriptions.created_at, last_sent_at, last_error`

func scanSub(sc interface{ Scan(...any) error }, extra ...any) (Subscription, error) {
	var sub Subscription
	var p, a string
	var last sql.Null[httpx.Time]
	fields := []any{&sub.ID, &sub.AccountID, &sub.Endpoint, &p, &a, &sub.Label, &sub.CreatedAt, &last, &sub.LastError}
	err := sc.Scan(append(fields, extra...)...)
	if err != nil {
		return sub, err
	}
	if last.Valid {
		t := last.V
		sub.LastSentAt = &t
	}
	sub.p256dh, _ = b64.DecodeString(p)
	sub.auth, _ = b64.DecodeString(a)
	sub.Service = serviceName(sub.Endpoint)
	return sub, nil
}

// Save stores a checked subscription for an account and the session that
// made it; the subscription goes with that session (a sign-out, the end
// of the session), so a browser never shows the calls of someone who left
// it (#464). An endpoint that is known already moves to the account and
// session with its new keys (a browser that another person signs in to).
// Beyond MaxSubscriptions the oldest go.
func (s *Service) Save(ctx context.Context, tx *store.Tx, accountID, sessionID int64, sub Subscription) (Subscription, bool, error) {
	now := s.o.Now()
	var id int64
	err := tx.QueryRow(ctx, `SELECT id FROM push_subscriptions WHERE endpoint = ?`, sub.Endpoint).Scan(&id)
	created := false
	switch {
	case errors.Is(err, sql.ErrNoRows):
		id, err = tx.Insert(ctx, `INSERT INTO push_subscriptions (account_id, session_id, endpoint, p256dh, auth, label, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			accountID, sessionID, sub.Endpoint, b64.EncodeToString(sub.p256dh), b64.EncodeToString(sub.auth), sub.Label, store.TimeValue(now))
		if err != nil {
			return sub, false, err
		}
		created = true
	case err != nil:
		return sub, false, err
	default:
		if _, err := tx.Exec(ctx, `UPDATE push_subscriptions SET account_id = ?, session_id = ?, p256dh = ?, auth = ?, label = ?, last_error = '' WHERE id = ?`,
			accountID, sessionID, b64.EncodeToString(sub.p256dh), b64.EncodeToString(sub.auth), sub.Label, id); err != nil {
			return sub, false, err
		}
	}
	// Keep the newest MaxSubscriptions of the account.
	if _, err := tx.Exec(ctx, `DELETE FROM push_subscriptions WHERE account_id = ? AND id NOT IN
		(SELECT id FROM (SELECT id FROM push_subscriptions WHERE account_id = ? ORDER BY created_at DESC, id DESC LIMIT ?) AS keep)`,
		accountID, accountID, MaxSubscriptions); err != nil {
		return sub, false, err
	}
	saved, err := scanSub(tx.QueryRow(ctx, `SELECT `+subColumns+` FROM push_subscriptions WHERE id = ?`, id))
	return saved, created, err
}

// List lists an account's subscriptions, newest first.
func (s *Service) List(ctx context.Context, q store.Querier, accountID int64, limit, offset int) ([]Subscription, int, error) {
	var total int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM push_subscriptions WHERE account_id = ?`, accountID).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := q.Query(ctx, `SELECT `+subColumns+` FROM push_subscriptions WHERE account_id = ? ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`,
		accountID, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Subscription{}
	for rows.Next() {
		sub, err := scanSub(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, sub)
	}
	return out, total, rows.Err()
}

// Get reads one subscription of an account, else ErrNotFound.
func (s *Service) Get(ctx context.Context, q store.Querier, accountID, id int64) (Subscription, error) {
	sub, err := scanSub(q.QueryRow(ctx, `SELECT `+subColumns+` FROM push_subscriptions WHERE id = ? AND account_id = ?`, id, accountID))
	if errors.Is(err, sql.ErrNoRows) {
		return sub, ErrNotFound
	}
	return sub, err
}

// Delete removes a subscription.
func (s *Service) Delete(ctx context.Context, tx *store.Tx, id int64) error {
	_, err := tx.Exec(ctx, `DELETE FROM push_subscriptions WHERE id = ?`, id)
	return err
}

// Message is what the server pushes. Without the setting that allows it,
// a message names no caller.
type Message struct {
	// Type is "call" (a call rings), "missed" (it stopped ringing and
	// nobody took it), "chat" (a conversation has a new message; package
	// chat), "fax" (a fax arrived; package fax), "voicemail" (a new
	// message in a voicemail box), "knock" (somebody waits to be let into
	// a meeting; package meetings) or "test".
	Type   string `json:"type"`
	CallID string `json:"call_id,omitempty"`
	// ConversationID is the chat conversation of a "chat" message. Such a
	// message names no sender and no text.
	ConversationID string `json:"conversation_id,omitempty"`
	At             string `json:"at"`
	// FromName and FromNumber are set only with SettingShowCaller on.
	FromName   string `json:"from_name,omitempty"`
	FromNumber string `json:"from_number,omitempty"`
	// FaxID names the fax of a "fax" message (a fax arrived in a box the
	// person reads). Such a message names no sender, number or subject.
	FaxID string `json:"fax_id,omitempty"`
	// MessageID names the message of a "voicemail" message (a new
	// message in a box the person reads). Such a message names no caller.
	MessageID string `json:"message_id,omitempty"`
	// AsFax marks a "missed" message of a call fax detection took from the
	// ringing phones and that brought no page: the notification says it
	// sounded like a fax machine.
	AsFax bool `json:"as_fax,omitempty"`
	// MeetingLink is the link of the meeting of a "knock" message, which
	// names neither the meeting nor who waits.
	MeetingLink string `json:"meeting_link,omitempty"`
}

// Urgency and lifetime of a message: a call is worth something only while
// it rings.
const (
	callTTLSeconds   = 45
	missedTTLSeconds = 3600
	knockTTLSeconds  = 300
)

// Result is what a push service said about one push.
type Result struct {
	Status int
	// Gone: the subscription no longer exists (404 or 410) and was
	// deleted.
	Gone bool
	Err  error
}

// DB is the service's store.
func (s *Service) DB() *store.DB { return s.o.DB }

// On reports whether pushes to browsers are on for the server
// (webcaller.push, "Push incoming calls to browsers without an open tab");
// a setting that cannot be read counts as off.
func (s *Service) On(ctx context.Context) bool {
	st, err := ReadSettings(ctx, s.o.DB)
	return err == nil && st.Enabled
}

// SendTo sends a message to every subscription of the accounts and
// records each result. It returns how many pushes the push services took.
func (s *Service) SendTo(ctx context.Context, accounts []int64, m Message) (sent int, failed int, err error) {
	if len(accounts) == 0 {
		return 0, 0, nil
	}
	keys, err := s.Keys(ctx)
	if err != nil {
		return 0, 0, err
	}
	args := make([]any, len(accounts))
	for i, a := range accounts {
		args[i] = a
	}
	// Only subscriptions whose session has not ended: a session past its
	// end stays in the table until the housekeeping removes it.
	var policy session.Policy
	if s.sessionPolicy != nil {
		policy, err = s.sessionPolicy(ctx)
		if err != nil {
			return 0, 0, err
		}
	}
	now := s.o.Now()
	rows, err := s.o.DB.Query(ctx, `SELECT `+subColumns+`, se.created_at, se.last_seen_at, se.expires_at, se.remember
		FROM push_subscriptions JOIN sessions se ON se.id = push_subscriptions.session_id AND se.ending_at IS NULL
		WHERE push_subscriptions.account_id IN (`+strings.TrimSuffix(strings.Repeat("?,", len(accounts)), ",")+`)
		ORDER BY push_subscriptions.id`, args...)
	if err != nil {
		return 0, 0, err
	}
	var subs []Subscription
	for rows.Next() {
		var created, seen, expires httpx.Time
		var remember int
		sub, err := scanSub(rows, &created, &seen, &expires, &remember)
		if err != nil {
			rows.Close()
			return 0, 0, err
		}
		sess := session.Session{CreatedAt: created.Time, LastSeenAt: seen.Time, ExpiresAt: expires.Time, Remember: remember == 1}
		if sess.State(now, policy) == session.Active {
			subs = append(subs, sub)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, 0, err
	}
	body, err := json.Marshal(m)
	if err != nil {
		return 0, 0, err
	}
	for _, sub := range subs {
		r := s.send(ctx, keys, sub, body, m)
		if r.Err == nil {
			sent++
		} else {
			failed++
		}
		s.record(ctx, sub, r)
	}
	return sent, failed, nil
}

// send posts one encrypted message to a subscription's push service.
func (s *Service) send(ctx context.Context, keys *Keys, sub Subscription, payload []byte, m Message) Result {
	// The endpoint was checked when it was saved; check again, so a
	// changed rule applies to old rows too.
	if !s.o.AllowEndpoint(sub.Endpoint) {
		return Result{Err: errors.New("endpoint refused")}
	}
	body, err := Encrypt(payload, sub.p256dh, sub.auth)
	if err != nil {
		return Result{Err: err}
	}
	auth, err := keys.Authorization(sub.Endpoint, s.subject(), s.o.Now())
	if err != nil {
		return Result{Err: err}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sub.Endpoint, bytes.NewReader(body))
	if err != nil {
		return Result{Err: err}
	}
	ttl, urgency := callTTLSeconds, "high"
	if m.Type != "call" {
		ttl, urgency = missedTTLSeconds, "normal"
	}
	if m.Type == "knock" {
		// Somebody waits in front of the door now
		ttl, urgency = knockTTLSeconds, "high"
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("TTL", strconv.Itoa(ttl))
	req.Header.Set("Urgency", urgency)
	if m.CallID != "" {
		// A newer message about the same call replaces one still waiting
		// at the push service.
		req.Header.Set("Topic", topic(m.CallID))
	} else if m.ConversationID != "" {
		// One waiting message per conversation is enough.
		req.Header.Set("Topic", topic("chat"+m.ConversationID))
	} else if m.MeetingLink != "" {
		req.Header.Set("Topic", topic("knock"+m.MeetingLink))
	}
	req.Header.Set("Authorization", auth)
	resp, err := s.o.Client.Do(req)
	if err != nil {
		return Result{Err: err}
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return Result{Status: resp.StatusCode}
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
		return Result{Status: resp.StatusCode, Gone: true, Err: fmt.Errorf("the push service says the subscription is gone (%d)", resp.StatusCode)}
	}
	return Result{Status: resp.StatusCode, Err: fmt.Errorf("the push service answered %d", resp.StatusCode)}
}

// topic is a Topic header for a call: up to 32 base64url characters.
func topic(callID string) string {
	var b strings.Builder
	for _, r := range callID {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
		if b.Len() == 32 {
			break
		}
	}
	return b.String()
}

func (s *Service) subject() string {
	if v := s.o.Subject(); strings.HasPrefix(v, "https://") || strings.HasPrefix(v, "mailto:") {
		return v
	}
	return "https://neopbx.org"
}

// record keeps a push's result on its subscription; a subscription the
// push service no longer knows is deleted.
func (s *Service) record(ctx context.Context, sub Subscription, r Result) {
	var err error
	switch {
	case r.Gone:
		_, err = s.o.DB.Exec(ctx, `DELETE FROM push_subscriptions WHERE id = ?`, sub.ID)
	case r.Err != nil:
		msg := cleantext.Cut(r.Err.Error(), 200)
		_, err = s.o.DB.Exec(ctx, `UPDATE push_subscriptions SET last_error = ? WHERE id = ?`, msg, sub.ID)
		logging.Logf("push", "push to subscription %d (%s): %v", sub.ID, sub.Service, r.Err)
	default:
		_, err = s.o.DB.Exec(ctx, `UPDATE push_subscriptions SET last_sent_at = ?, last_error = '' WHERE id = ?`, store.TimeValue(s.o.Now()), sub.ID)
	}
	if err != nil {
		logging.Logf("push", "record the push to subscription %d: %v", sub.ID, err)
	}
}
