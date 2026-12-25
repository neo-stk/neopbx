// Package limits holds the server's rate limiters: who may ask how often.
//
// A Limiter counts requests per key in fixed windows and answers 429 with
// the RateLimit headers once a key is over its maximum (see Limiter).
// Counts live in memory: they are per process and gone after a restart.
//
// Set is the server's limiters, with their maximums from the config
// (NEOPBX_RATE_LIMIT_*):
//
//	API     /api requests without a sign-in, per address, per minute
//	Read    GET and HEAD of a signed-in person, per person, per minute
//	Write   other methods of a signed-in person, per person, per minute
//	Login   sign-in attempts, per address, per 15 minutes; on the sign-in,
//	        setup and password link routes with Login.Middleware
//	SecondFactor
//	        second-factor codes and step-ups, 10 per address per 5 minutes
//	PasswordChange
//	        password changes, 3 per person (else address) per 5 minutes
//	MailTest
//	        tests of the mail settings and of the mail to fax mailbox,
//	        10 per person per 5 minutes
//	Invitation
//	        uses of an app invitation, 10 per account per 15 minutes, on
//	        top of Login per address (ForAccount names the account)
//	Picture profile picture uploads, 10 per person per minute, their own and
//	        those an admin sets together: decoding one can take seconds of a
//	        core, and only two are decoded at once
//	ConfirmMailTo, ConfirmMailFrom
//	        mails that confirm an address, 3 per recipient address
//	        (ForRecipient names it) and 10 per address of the asker, per
//	        hour, on top of one a minute per account
//
// Set.AppLevel puts API, Read and Write in front of every route.
//
// "Per address" is per IPv4 address and per IPv6 /64 (AddressKey): an
// IPv6 client usually holds a whole /64 and can send every request from
// another address in it.
package limits

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"
)

// refusal is the answer envelope of a 429.
type refusal struct {
	Success bool   `json:"success"`
	Error   string `json:"error"`
	Code    string `json:"code"`
	// LimitedBy says whose requests a limit counts, "address" or "person",
	// for the limits that every request meets: a text for a shared address
	// reads differently from one for a person's own account (#893).
	LimitedBy string `json:"limited_by,omitempty"`
}

// Translate makes the text of a language key in the request's language.
// The kit sets it to kit.T (the kit imports this package, so it cannot be
// called from here). Without it, and for a key no language file has, a
// refusal has its English text.
var Translate func(r *http.Request, key string) string

// newRefusal is the 429 answer with the code, in the request's language:
// the text of api_errors.<key>, else english.
func newRefusal(r *http.Request, code, english string) refusal {
	return refusalText(r, code, code, english)
}

// refusalText is newRefusal for a text whose key differs from the code.
func refusalText(r *http.Request, code, key, english string) refusal {
	text := english
	if Translate != nil {
		if t := Translate(r, "api_errors."+key); t != "" && t != "api_errors."+key {
			text = t
		}
	}
	return refusal{Error: text, Code: code}
}

// Options are what the limiters need from the rest of the server.
type Options struct {
	// ClientIP is the client's address under NEOPBX_TRUST_PROXY.
	ClientIP func(r *http.Request) string
	// UserKey is the signed-in person as text, "" for nobody. nil: nobody
	// is ever signed in.
	UserKey func(r *http.Request) string
	// Maximums of the limiters. SecondFactor counts second factor codes
	// and step-ups together; 0 means 10.
	API, Read, Write, Login, SecondFactor int64
	// Now is the clock. nil means time.Now.
	Now func() time.Time
	// OnRefused is told of every request a limiter refused, with the
	// limiter's name (the metric neopbx_rate_limit_refusals_total).
	OnRefused func(limit string)
}

// Set is the server's limiters.
type Set struct {
	API, Read, Write, Login *Limiter
	// Setup limits the first-run setup like Login, but the installer's own
	// request, from the loopback address without a proxy's forwarding
	// header, has a bucket of its own: behind a reverse proxy on the same
	// host every visitor comes from loopback too, and their tries must not
	// lock the installer out (#135)
	Setup                        *Limiter
	SecondFactor, PasswordChange *Limiter
	MailTest                     *Limiter
	Invitation                   *Limiter
	Picture                      *Limiter
	// BackupPassphrase counts wrong passphrases of backups to restore
	BackupPassphrase *Limiter
	ConfirmMailTo    *Limiter
	ConfirmMailFrom  *Limiter
	userKey          func(r *http.Request) string
}

// NewSet builds the limiters.
func NewSet(o Options) *Set {
	userKey := o.UserKey
	if userKey == nil {
		userKey = func(*http.Request) string { return "" }
	}
	ip := func(r *http.Request) string {
		if a := o.ClientIP(r); a != "" {
			return AddressKey(a)
		}
		return "unknown"
	}
	minute := time.Minute.Milliseconds()
	if o.SecondFactor <= 0 {
		o.SecondFactor = 10
	}
	return &Set{
		userKey: userKey,
		API: New(Config{Name: "api", WindowMs: minute, Max: o.API, Key: ip, Now: o.Now, KeyKind: "address", OnRefused: o.OnRefused,
			MessageFor: func(r *http.Request) any {
				a := refusalText(r, "rate_limited", "address_rate_limited", "Too many requests came from your network address, which other people may share. Wait a moment and try again.")
				a.LimitedBy = "address"
				return a
			}}),
		Read:  New(Config{Name: "read", WindowMs: minute, Max: o.Read, Key: userKey, Now: o.Now, KeyKind: "person", OnRefused: o.OnRefused, MessageFor: personRefusal}),
		Write: New(Config{Name: "write", WindowMs: minute, Max: o.Write, Key: userKey, Now: o.Now, KeyKind: "person", OnRefused: o.OnRefused, MessageFor: personRefusal}),
		Login: New(Config{Name: "login", WindowMs: (15 * time.Minute).Milliseconds(), Max: o.Login, Key: ip, Now: o.Now, KeyKind: "address", OnRefused: o.OnRefused,
			MessageFor: loginRefusal}),
		Setup: New(Config{Name: "setup", WindowMs: (15 * time.Minute).Milliseconds(), Max: o.Login, Now: o.Now, KeyKind: "address", OnRefused: o.OnRefused,
			Key: func(r *http.Request) string {
				if directLoopback(r) {
					return "loopback-direct"
				}
				return ip(r)
			},
			MessageFor: loginRefusal}),
		SecondFactor: New(Config{Name: "second_factor", WindowMs: (5 * time.Minute).Milliseconds(), Max: o.SecondFactor, Key: ip, Now: o.Now, KeyKind: "address", OnRefused: o.OnRefused,
			MessageFor: func(r *http.Request) any {
				return newRefusal(r, "second_factor_rate_limited", "Too many codes. Wait 5 minutes and try again.")
			}}),
		PasswordChange: New(Config{Name: "password_change", WindowMs: (5 * time.Minute).Milliseconds(), Max: 3, Now: o.Now, OnRefused: o.OnRefused,
			Key: func(r *http.Request) string {
				if u := userKey(r); u != "" {
					return "user:" + u
				}
				return ip(r)
			},
			MessageFor: func(r *http.Request) any {
				return newRefusal(r, "password_change_rate_limited", "Too many password changes. Wait 5 minutes and try again.")
			}}),
		MailTest: New(Config{Name: "mail_test", WindowMs: (5 * time.Minute).Milliseconds(), Max: 10, Key: userKey, Now: o.Now,
			KeyKind: "person", OnRefused: o.OnRefused,
			MessageFor: func(r *http.Request) any {
				return newRefusal(r, "mail_test_rate_limited", "Too many mail tests. Wait 5 minutes and try again.")
			}}),
		Invitation: New(Config{Name: "invitation", WindowMs: (15 * time.Minute).Milliseconds(), Max: 10, Now: o.Now, OnRefused: o.OnRefused,
			Key: func(r *http.Request) string {
				if a, ok := r.Context().Value(accountKey{}).(string); ok {
					return "account:" + a
				}
				return "account:"
			},
			MessageFor: loginRefusal}),
		Picture: New(Config{Name: "picture", WindowMs: minute, Max: 10, Key: userKey, Now: o.Now, KeyKind: "person", OnRefused: o.OnRefused,
			MessageFor: func(r *http.Request) any {
				return newRefusal(r, "avatar_rate_limited", "Too many pictures. Wait a minute and try again.")
			}}),
		BackupPassphrase: New(Config{Name: "backup_passphrase", WindowMs: (15 * time.Minute).Milliseconds(), Max: 5, Key: userKey, Now: o.Now,
			KeyKind: "person", OnRefused: o.OnRefused,
			MessageFor: func(r *http.Request) any {
				return newRefusal(r, "backup_passphrase_limited", "Too many wrong passphrases. Wait 15 minutes and try again.")
			}}),
		ConfirmMailTo: New(Config{Name: "confirm_mail_to", WindowMs: time.Hour.Milliseconds(), Max: 3, Now: o.Now, OnRefused: o.OnRefused,
			Key: func(r *http.Request) string {
				a, _ := r.Context().Value(recipientKey{}).(string)
				return "to:" + a
			},
			MessageFor: confirmMailRefusal}),
		ConfirmMailFrom: New(Config{Name: "confirm_mail_from", WindowMs: time.Hour.Milliseconds(), Max: 10, Key: ip, Now: o.Now,
			KeyKind: "address", OnRefused: o.OnRefused, MessageFor: confirmMailRefusal}),
	}
}

// confirmMailRefusal answers a confirmation mail over a limit with the
// code of the one-a-minute limit per account.
func confirmMailRefusal(r *http.Request) any {
	return refusalText(r, "email_confirmation_recent", "confirm_mail_limited", "Too many confirmation mails. Wait an hour and try again.")
}

// personRefusal answers a signed-in person who sent too many requests.
func personRefusal(r *http.Request) any {
	a := newRefusal(r, "rate_limited", "Too many requests came from your account. Wait a moment and try again.")
	a.LimitedBy = "person"
	return a
}

// loginRefusal answers too many sign-in attempts from an address.
func loginRefusal(r *http.Request) any {
	return newRefusal(r, "login_rate_limited", "Too many sign-in attempts. Wait 15 minutes and try again.")
}

type recipientKey struct{}

// ForRecipient names the address a mail goes to, for ConfirmMailTo. One
// address in any letter case counts once.
func ForRecipient(r *http.Request, address string) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), recipientKey{}, strings.ToLower(strings.TrimSpace(address))))
}

type accountKey struct{}

// ForAccount names the account a request counts against for a limiter that
// counts per account (Invitation).
func ForAccount(r *http.Request, id int64) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), accountKey{}, strconv.FormatInt(id, 10)))
}

func isRead(method string) bool { return method == http.MethodGet || method == http.MethodHead }

// AppLevel counts every /api request: a signed-in person's against Read
// or Write, anyone else's against API.
func (s *Set) AppLevel(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The phone apps' association files are public and read the
		// database, so they count against the address like signed-out API
		// calls; other files under /.well-known (ACME) do not
		association := r.URL.Path == "/.well-known/apple-app-site-association" || r.URL.Path == "/.well-known/assetlinks.json"
		if !association && r.URL.Path != "/api" && !strings.HasPrefix(r.URL.Path, "/api/") {
			next.ServeHTTP(w, r)
			return
		}
		var l *Limiter
		switch {
		case association || s.userKey(r) == "":
			l = s.API
		case isRead(r.Method):
			l = s.Read
		default:
			l = s.Write
		}
		r = countOnce(r)
		if l.allow(w, r) {
			next.ServeHTTP(w, r)
		}
	})
}

// directLoopback reports a request from the loopback address that names no
// other client: no proxy passed it on.
func directLoopback(r *http.Request) bool {
	for _, h := range []string{"X-Forwarded-For", "Forwarded", "X-Real-Ip"} {
		if r.Header.Get(h) != "" {
			return false
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.Unmap().IsLoopback()
}

// AddressKey is what the address limiters count a client address under:
// an IPv4 address as it is (an IPv4-mapped IPv6 address as its IPv4
// address), an IPv6 address as its /64, written "2001:db8:1:2::/64". Text
// that is no address is its own key.
func AddressKey(addr string) string {
	ip, err := netip.ParseAddr(addr)
	if err != nil {
		return addr
	}
	ip = ip.WithZone("").Unmap()
	if ip.Is4() {
		return ip.String()
	}
	return netip.PrefixFrom(ip, 64).Masked().String()
}
