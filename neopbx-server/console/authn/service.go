// Package authn signs people in and says who a request speaks for.
//
// # Sign-in
//
// A local account signs in with its username and password
// (auth.VerifyPassword, PBKDF2-SHA256). Before the password is checked,
// the lockout is: Settings.MaxFailures failures for one account from one
// address since its last success there lock that account for that address
// for Settings.Lockout; Settings.AddressMaxFailures failures from one
// address within Settings.Lockout block the address for any account. An
// IPv6 address counts as its /64. The Login rate limiter of console/limits
// counts attempts per address on top.
//
// An account with a second factor gets a challenge after the right
// password: a token that, with a code from the factor or a recovery code,
// gives the session. While the setting "second factor required" is on, an
// account without one gets a session that may only enrol one. Wrong codes
// count per account over all addresses too (CheckCode).
//
// # Who a request speaks for
//
// Identify (the pipeline's sign-in step) reads the bearer token or the
// session cookie and puts a Principal into the request; Access (after the
// CSRF token) loads its grants and refuses what the account may not do at
// all. Permitted answers the permission guards from the grants. Routes ask
// From(r) for the principal and its grants.
package authn

import (
	"context"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/admintoken"
	"github.com/neodeskapp/neopbx/neopbx-server/console/allowfrom"
	"github.com/neodeskapp/neopbx/neopbx-server/console/appsession"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/emailconfirm"
	"github.com/neodeskapp/neopbx/neopbx-server/console/housekeeping"
	"github.com/neodeskapp/neopbx/neopbx-server/console/session"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/metrics"
)

// Options are what New needs.
type Options struct {
	Store  *store.DB
	Config *config.Config
	// Secret is the server's secret; it seals the second-factor secrets.
	Secret string
	// Now is the clock; nil is time.Now.
	Now func() time.Time
	// Metrics counts the sign-ins; nil is fine.
	Metrics *metrics.AuthMetrics
}

// Service is the sign-in part.
type Service struct {
	db       *store.DB
	cfg      *config.Config
	now      func() time.Time
	sessions *session.Store
	tokens   *admintoken.Store
	apps     *appsession.Store
	sealer   *auth.Sealer
	factors  map[string]Factor
	metrics  *metrics.AuthMetrics
	// directory checks the passwords of directory accounts, nil when no
	// directory is plugged in
	directory Directory
	// providerSignOut names a provider's sign-out address, nil without
	// providers
	providerSignOut func(r *http.Request, sessionID int64) string
	// onEmergency names the device of a sign-in that is on an emergency call,
	// nil without the phone socket
	onEmergency func(ctx context.Context, p *Principal) (string, bool)
	// observe and observePassword are the attack protection's hooks
	// (SetObservers), nil without one
	observe         func(ctx context.Context, username, address string, ok bool)
	observePassword func(ctx context.Context, a Account, password string)

	// keeping is held by one change of how long something is kept at a time
	keeping sync.Mutex

	// codes is held by one check of a second-factor code at a time, and
	// onCodesLocked hears of an account whose codes are refused (codes.go)
	codes         sync.Mutex
	onCodesLocked func(ctx context.Context, l CodesLocked)

	mu       sync.Mutex
	cached   Settings
	cachedAt time.Time
}

// SetObservers plugs in the attack protection (package security):
// attempt sees every sign-in attempt that is recorded, with the address
// it counts under (an IPv6 address as its /64); password sees the
// password of each successful sign-in with a local password, so it can
// be checked against the password rules. Set them before the server
// serves.
func (s *Service) SetObservers(attempt func(ctx context.Context, username, address string, ok bool),
	password func(ctx context.Context, a Account, password string)) {
	s.observe, s.observePassword = attempt, password
}

// SetOnEmergency plugs in who knows the emergency calls of the sign-ins
// (package sipws). Set it before the server serves.
func (s *Service) SetOnEmergency(fn func(ctx context.Context, p *Principal) (device string, ok bool)) {
	s.onEmergency = fn
}

// OnEmergency is the device of the request's browser session that is on an
// emergency call now; ok is false for none.
func (s *Service) OnEmergency(ctx context.Context, p *Principal) (device string, ok bool) {
	if s.onEmergency == nil || p == nil || p.Session == nil {
		return "", false
	}
	return s.onEmergency(ctx, p)
}

// New builds the service.
func New(o Options) (*Service, error) {
	now := o.Now
	if now == nil {
		now = time.Now
	}
	sealer, err := auth.NewSealer(o.Secret)
	if err != nil {
		return nil, err
	}
	s := &Service{
		db: o.Store, cfg: o.Config, now: now,
		sessions: session.NewStore(o.Store, now),
		tokens:   admintoken.NewStore(o.Store, now),
		apps:     appsession.New(o.Store, now),
		sealer:   sealer,
		metrics:  o.Metrics,
	}
	s.apps.SetOnSignIn(func() { s.metrics.Login(metrics.LoginSuccess) })
	s.factors = map[string]Factor{auth.MethodTOTP: totpFactor{s: s}}
	return s, nil
}

// Store is the database.
func (s *Service) Store() *store.DB { return s.db }

// Sessions is the session store.
func (s *Service) Sessions() *session.Store { return s.sessions }

// Tokens is the API token store.
func (s *Service) Tokens() *admintoken.Store { return s.tokens }

// AppSessions is the app session store.
func (s *Service) AppSessions() *appsession.Store { return s.apps }

// Sealer seals second-factor secrets.
func (s *Service) Sealer() *auth.Sealer { return s.sealer }

// Now is the service's clock.
func (s *Service) Now() time.Time { return s.now() }

// Settings are the sign-in settings in force. Each is a saved setting
// (the key in its comment) over the environment's value.
type Settings struct {
	// Session is the session policy (session.idle_seconds,
	// session.max_age_seconds, session.remember_seconds,
	// session.max_per_account).
	Session session.Policy
	// MaxFailures locks an account for an address (login.max_failures).
	MaxFailures int
	// Lockout is how long, and the window failures count in
	// (login.lockout_seconds).
	Lockout time.Duration
	// AddressMaxFailures blocks an address (login.address_max_failures).
	AddressMaxFailures int
	// RequireSecondFactor makes a second factor mandatory for local
	// accounts (auth.require_second_factor).
	RequireSecondFactor bool
	// AllowFrom is the console's network allow list (console.allow_from).
	AllowFrom []netip.Prefix
	// PublicURL is the console's address as people reach it
	// (server.public_url over NEOPBX_PUBLIC_URL); "" is each request's.
	PublicURL string
	// PasskeySignIn lets a passkey sign in without a password
	// (auth.passkey_sign_in, on unless saved as "0").
	PasskeySignIn bool
	// TokensChangeSignIn lets API tokens change the settings that decide
	// where a sign-in or a reset goes: single sign-on providers, the
	// directory connection and the mail relay (auth.tokens_change_sign_in,
	// off unless saved as "1"; decision P148).
	TokensChangeSignIn bool
}

// The saved settings' keys.
const (
	KeySessionIdle        = "session.idle_seconds"
	KeySessionMaxAge      = "session.max_age_seconds"
	KeySessionRemember    = "session.remember_seconds"
	KeySessionMax         = "session.max_per_account"
	KeyLoginMaxFailures   = "login.max_failures"
	KeyLoginLockout       = "login.lockout_seconds"
	KeyAddressMaxFailures = "login.address_max_failures"
	KeyRequireSecond      = "auth.require_second_factor"
	KeyPublicURL          = "server.public_url"
	// KeyPublicHost is the certificate's host name, which the console
	// address follows with HTTPS on when no address of its own is set.
	KeyPublicHost    = "server.public_host"
	KeyPasskeySignIn = "auth.passkey_sign_in"
	// KeyTokensChangeSignIn is Settings.TokensChangeSignIn.
	KeyTokensChangeSignIn = "auth.tokens_change_sign_in"
)

// settingsTTL is how long the settings are read from memory.
const settingsTTL = 3 * time.Second

// Settings reads the settings in force.
func (s *Service) Settings(ctx context.Context) (Settings, error) {
	s.mu.Lock()
	if !s.cachedAt.IsZero() && time.Since(s.cachedAt) < settingsTTL {
		c := s.cached
		s.mu.Unlock()
		return c, nil
	}
	s.mu.Unlock()
	saved, err := s.db.AllConfig(ctx)
	if err != nil {
		return Settings{}, err
	}
	num := func(key string, def int64) int64 {
		if v, ok := saved[key]; ok {
			if n, err := strconv.ParseInt(v, 10, 64); err == nil && n >= 0 {
				return n
			}
		}
		return def
	}
	c := s.cfg
	out := Settings{
		Session: session.Policy{
			Idle:           time.Duration(config.SessionLimit(num(KeySessionIdle, c.SessionIdleSeconds), config.MinIdleSeconds)) * time.Second,
			MaxAge:         time.Duration(config.SessionLimit(num(KeySessionMaxAge, c.SessionMaxAgeSeconds), config.MinSessionAgeSeconds)) * time.Second,
			RememberMaxAge: time.Duration(num(KeySessionRemember, c.SessionRememberSeconds)) * time.Second,
			MaxPerAccount:  int(num(KeySessionMax, c.SessionMaxPerAccount)),
		},
		MaxFailures:         int(num(KeyLoginMaxFailures, c.LoginMaxFailures)),
		Lockout:             time.Duration(num(KeyLoginLockout, c.LoginLockoutSeconds)) * time.Second,
		AddressMaxFailures:  int(num(KeyAddressMaxFailures, c.LoginAddressMaxFailures)),
		RequireSecondFactor: c.RequireSecondFactor,
		PublicURL:           PublicURLOf(saved, c),
		PasskeySignIn:       saved[KeyPasskeySignIn] != "0",
		TokensChangeSignIn:  saved[KeyTokensChangeSignIn] == "1",
	}
	// A saved value, on or off, wins over NEOPBX_REQUIRE_SECOND_FACTOR.
	if v, ok := saved[KeyRequireSecond]; ok {
		out.RequireSecondFactor = v == "1"
	}
	if list, err := allowfrom.Parse(saved[allowfrom.Key]); err == nil {
		out.AllowFrom = list
	}
	s.mu.Lock()
	s.cached, s.cachedAt = out, time.Now()
	s.mu.Unlock()
	return out, nil
}

// PublicURLOf resolves the console's public URL from saved settings over c.
func PublicURLOf(saved map[string]string, c *config.Config) string {
	out := ""
	if c != nil {
		out = c.PublicURL
	}
	if v, ok := saved[KeyPublicURL]; ok && strings.TrimSpace(v) != "" {
		if u, err := config.ParsePublicURL(v); err == nil {
			return u
		}
	} else if v, ok := saved[KeyPublicHost]; ok && c != nil && c.HTTPS && (c.PublicURL == "" || c.PublicURLDerived) {
		// No console address of its own: with HTTPS on it follows the
		// certificate's host name, as config.Load makes it at the start
		if h, err := config.CheckPublicHost(v); err == nil {
			if h != "" {
				return config.HTTPSURL(h, c.HTTPSPort)
			}
			return ""
		}
	}
	return out
}

// PublicURL reads the console's public URL from db over c.
func PublicURL(ctx context.Context, db *store.DB, c *config.Config) string {
	if db != nil {
		if saved, err := db.AllConfig(ctx); err == nil {
			return PublicURLOf(saved, c)
		}
	}
	if c != nil {
		return c.PublicURL
	}
	return ""
}

func (s *Service) MailURL(ctx context.Context) string {
	settings, _ := s.Settings(ctx)
	return settings.PublicURL
}

// SettingsChanged drops the settings read into memory, so the next
// request reads the saved ones.
func (s *Service) SettingsChanged() {
	s.mu.Lock()
	s.cachedAt = time.Time{}
	s.mu.Unlock()
}

// Housekeeping registers the deletion of the part's old rows: ended
// sessions, challenges and password links, sign-in attempts after a day
// (or the lockout window when it is longer), audit entries after
// auditlog.RetentionDays.
func (s *Service) Housekeeping(h *housekeeping.Service) {
	s.apps.Housekeeping(h)
	gone := func(context.Context) time.Duration { return time.Millisecond }
	h.Add(housekeeping.Rule{Name: "ended sessions", Table: "sessions", Column: "expires_at", Keep: gone})
	h.Add(housekeeping.Rule{Name: "sign-in challenges", Table: "sign_in_challenges", Column: "expires_at", Keep: gone})
	h.Add(housekeeping.Rule{Name: "passkey ceremonies", Table: "passkey_ceremonies", Column: "expires_at", Keep: gone})
	// An ended link's row stays a minute, so cancelling a change does not
	// start emailconfirm.Cooldown afresh
	h.Add(housekeeping.Rule{Name: "e-mail confirmations", Table: "email_confirmations", Column: "expires_at",
		Keep: func(context.Context) time.Duration { return emailconfirm.Cooldown }})
	h.Add(housekeeping.Rule{Name: "password links", Table: "password_links", Column: "expires_at",
		Keep: func(context.Context) time.Duration { return 30 * 24 * time.Hour }})
	h.Add(housekeeping.Rule{Name: "sign-in attempts", Table: "sign_in_attempts", Column: "at", Keep: func(ctx context.Context) time.Duration {
		set, err := s.Settings(ctx)
		if err != nil || set.Lockout < 24*time.Hour {
			return 24 * time.Hour
		}
		return set.Lockout
	}, Unless: s.codesCounted})
	h.Add(housekeeping.Rule{Name: "audit log", Table: "audit_log", Column: "at",
		Keep: func(context.Context) time.Duration { return auditlog.RetentionDays * 24 * time.Hour }})
}
