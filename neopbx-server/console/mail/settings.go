// Package mail sends the server's mails: where the SMTP settings are kept,
// how a message is built, how it reaches the mail server, and the queue
// that keeps a mail until it went out.
//
// # Settings
//
// The SMTP settings are one row of server_config (key "mail.smtp", JSON).
// The password is sealed with the server secret (auth.Sealer) before it is
// stored, and no answer of the API ever carries it. The connection is
// STARTTLS on port 587 by default, or TLS from the first byte (port 465).
// The mail server's certificate is always checked. "none" is only for a
// relay on the same machine or network and refuses a user name: a
// password never goes over a connection without TLS.
//
// # Queue
//
// A mail is a row of mail_queue, written in the same transaction as the
// change it tells about, so a mail is neither lost nor sent for a change
// that was rolled back. The worker (Run) sends due rows and retries a
// failed one after 1, 5, 15 and 60 minutes, then every 3 hours, up to
// MaxAttempts tries. A row keeps its subject and status for the outbox
// list; its body is sealed while it waits and emptied once the mail is
// sent or given up on.
//
// # Tests
//
// With NEOPBX_MAIL_SINK_DIR set, the transport is the Sink: each mail is
// written into that folder as a JSON file and nothing is sent. The test
// stack reads the mails from there. Go tests use mailtest, an SMTP server
// in the test process.
package mail

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/neodeskapp/neopbx/neopbx-server/console/linktext"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"net"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// SettingsKey is the server_config row of the SMTP settings.
const SettingsKey = "mail.smtp"

// The connection's security.
const (
	SecurityStartTLS = "starttls"
	SecurityTLS      = "tls"
	SecurityNone     = "none"
)

// The notices an admin can switch off; each is on unless switched off.
const (
	NoticeNewSignIn       = "new_sign_in"
	NoticePasswordChanged = "password_changed"
	NoticeFactorChanged   = "second_factor_changed"
	NoticeTokenCreated    = "token_created"
)

// Notices lists the notices in the order the settings page shows them.
var Notices = []string{NoticeNewSignIn, NoticePasswordChanged, NoticeFactorChanged, NoticeTokenCreated}

// Settings are the SMTP settings.
type Settings struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Security string `json:"security"`
	Username string `json:"username"`
	// Password is the plain password in memory and sealed in the store.
	Password string `json:"password"`
	// FromAddress and FromName are the sender.
	FromAddress string `json:"from_address"`
	FromName    string `json:"from_name"`
	// Off lists the notices an admin switched off.
	Off []string `json:"notices_off"`
	// RelaySaved is set once a relay was saved on this server and stays
	// set when mail is switched off. A token may set the first relay of a
	// server without it, and only that one, with the owners told through
	// it afterwards (decision P151b).
	RelaySaved bool `json:"relay_saved"`
}

// Configured reports whether mails can be sent with these settings: a
// host and a sender.
func (s Settings) Configured() bool { return s.Host != "" && s.FromAddress != "" }

// NoticeOn reports whether a notice is switched on.
func (s Settings) NoticeOn(notice string) bool {
	for _, n := range s.Off {
		if n == notice {
			return false
		}
	}
	return true
}

// The refusals of Check.
var (
	ErrHost     = errors.New("mail: the host is not a host name or address")
	ErrPort     = errors.New("mail: the port is not from 1 to 65535")
	ErrSecurity = errors.New("mail: the security is starttls, tls or none")
	ErrPlainPW  = errors.New("mail: a user name needs STARTTLS or TLS")
	ErrFrom     = errors.New("mail: the sender is not an email address")
	ErrFromName = errors.New("mail: the sender's name is at most 100 characters without line breaks")
	// ErrFromNameLink refuses a sender's name that holds a link: it is in
	// the From of every mail, sign-in mails too (decision P151a).
	ErrFromNameLink = errors.New("mail: the sender's name may not hold a web address")
	ErrUsername     = errors.New("mail: the user name is at most 200 characters without line breaks")
	ErrNotice       = errors.New("mail: not a notice")
)

// DefaultPort is the port of a security.
func DefaultPort(security string) int {
	switch security {
	case SecurityTLS:
		return 465
	case SecurityNone:
		return 25
	}
	return 587
}

// Check cleans the settings and refuses what cannot work. Empty settings
// (no host) are fine: they turn mail off.
func Check(s Settings) (Settings, error) {
	s.Host = strings.ToLower(strings.TrimSpace(s.Host))
	s.Username = strings.TrimSpace(s.Username)
	s.FromAddress = strings.TrimSpace(s.FromAddress)
	s.FromName = strings.TrimSpace(s.FromName)
	if s.Security == "" {
		s.Security = SecurityStartTLS
	}
	if s.Host == "" {
		return Settings{Off: s.Off, Security: s.Security, RelaySaved: s.RelaySaved}, checkNotices(s.Off)
	}
	if !validHost(s.Host) {
		return s, ErrHost
	}
	switch s.Security {
	case SecurityStartTLS, SecurityTLS, SecurityNone:
	default:
		return s, ErrSecurity
	}
	if s.Port == 0 {
		s.Port = DefaultPort(s.Security)
	}
	if s.Port < 1 || s.Port > 65535 {
		return s, ErrPort
	}
	if s.Security == SecurityNone && s.Username != "" {
		return s, ErrPlainPW
	}
	if s.Username == "" {
		s.Password = ""
	}
	if utf8.RuneCountInString(s.Username) > 200 || strings.ContainsAny(s.Username, "\r\n") {
		return s, ErrUsername
	}
	if a, err := mail.ParseAddress(s.FromAddress); err != nil || a.Address != s.FromAddress || a.Name != "" {
		return s, ErrFrom
	}
	if utf8.RuneCountInString(s.FromName) > 100 || strings.ContainsAny(s.FromName, "\r\n") {
		return s, ErrFromName
	}
	if linktext.InName(s.FromName) {
		return s, ErrFromNameLink
	}
	return s, checkNotices(s.Off)
}

func checkNotices(off []string) error {
	for _, n := range off {
		known := false
		for _, k := range Notices {
			known = known || k == n
		}
		if !known {
			return ErrNotice
		}
	}
	return nil
}

// validHost reports a host name or an IP address.
func validHost(h string) bool {
	if net.ParseIP(h) != nil {
		return true
	}
	if len(h) > 253 {
		return false
	}
	for _, label := range strings.Split(h, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
				return false
			}
		}
	}
	return true
}

// Load reads the stored settings; empty settings when none are stored.
func Load(ctx context.Context, q store.Querier, sealer *auth.Sealer) (Settings, error) {
	var raw string
	err := q.QueryRow(ctx, `SELECT value FROM server_config WHERE key = ?`, SettingsKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return Settings{Security: SecurityStartTLS}, nil
	}
	if err != nil {
		return Settings{}, err
	}
	var s Settings
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		return Settings{}, err
	}
	// Settings stored before the mark may have had a relay: they count as
	// having had one
	var mark struct {
		RelaySaved *bool `json:"relay_saved"`
	}
	if json.Unmarshal([]byte(raw), &mark) == nil && mark.RelaySaved == nil {
		s.RelaySaved = true
	}
	if s.Password != "" {
		if s.Password, err = sealer.Open(s.Password); err != nil {
			return Settings{}, err
		}
	}
	return s, nil
}

// RelayChanged reports whether a save changes where mail goes or how the
// server signs in there: the host, port, connection type, user name or
// password. Those are a sign-in setting (P148); the sender and the notice
// switches share the row and are not.
func RelayChanged(old, set Settings) bool {
	return set.Host != old.Host || set.Port != old.Port || set.Security != old.Security || set.Username != old.Username ||
		set.Password != old.Password
}

// Store saves checked settings, the password sealed. A change of the relay
// (RelayChanged) needs p, the proof of the sign-in settings check; a save
// that keeps it changes only the sender or the notices (decision P151d).
func Store(ctx context.Context, q store.Querier, p signinproof.Proof, sealer *auth.Sealer, s Settings, now time.Time) error {
	old, err := Load(ctx, q, sealer)
	if err != nil {
		return err
	}
	if !RelayChanged(old, s) {
		p = signinproof.Server(signinproof.MailSender)
	} else if err := signinproof.Require(p); err != nil {
		return err
	}
	if s.Password != "" {
		sealed, err := sealer.Seal(s.Password)
		if err != nil {
			return err
		}
		s.Password = sealed
	}
	if s.Off == nil {
		s.Off = []string{}
	}
	s.RelaySaved = s.RelaySaved || s.Host != ""
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	err = store.PutConfigProved(ctx, q, p, SettingsKey, string(raw), now)
	return err
}
