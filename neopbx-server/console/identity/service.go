// Package identity signs people in through an OpenID Connect provider or
// an LDAP directory, and keeps the settings of both: the providers in
// oidc_providers, the directory in server_config (DirectoryKey).
//
// Accounts: a person a provider or the directory signed in gets the
// account of that source (identity_source oidc or ldap, external_id the
// provider's sub or the entry's DN). Account says when one is linked or
// made. A group map, when it has rules, decides the person's roles at
// each sign-in; without rules a new account gets the default department
// and role and an existing one keeps what an admin gave it.
//
// Secrets (a provider's client secret, the directory's bind password) are
// sealed with the server's secret and never leave the server.
//
// Every request to a provider or the directory goes through
// console/ssrfguard: public addresses, and private ones only inside the
// networks an admin allowed for that target.
package identity

import (
	"context"
	"strconv"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/auth/oidc"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/housekeeping"
	"github.com/neodeskapp/neopbx/neopbx-server/console/jobs"
	"github.com/neodeskapp/neopbx/neopbx-server/console/lifecycle"
	"github.com/neodeskapp/neopbx/neopbx-server/console/pictures"
	"github.com/neodeskapp/neopbx/neopbx-server/console/ssrfguard"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// Service holds the clients of the providers and plugs the directory into
// the sign-in.
type Service struct {
	db     *store.DB
	sealer *auth.Sealer
	now    func() time.Time

	mu      sync.Mutex
	clients map[int64]cachedClient
	// reading holds one lock per provider: one request at a time reads its
	// discovery, the others wait for that answer
	reading map[int64]*sync.Mutex
	// syncing lets one directory sync run at a time
	syncing sync.Mutex

	// taking is a test hook: it runs in take between reading a sign-in
	// and removing it
	taking func()

	// linked tells an account that a provider's person took it over
	// (Rules.Linked); set by the routes, which have the mail
	linked func(ctx context.Context, tx *store.Tx, a authn.Account, provider string, ended lifecycle.Ended) error

	// onAccounts runs after a check turned accounts off or on (OnAccounts)
	onAccounts func()

	// pictures takes the picture of a sign-in beside it
	pictures *pictures.Service

	// promoted tells the owners that a group mapping gave an account its
	// first system role (Rules.Promoted); set by the routes, which have
	// the mail
	promoted func(ctx context.Context, tx *store.Tx, a authn.Account, source, provider string) error
	// moved runs in the transaction of a sign-in whose group mapping
	// changed the account's roles (Rules.Moved), and accessChanged after
	// its commit; set by the routes, which have calling (#766)
	moved         func(ctx context.Context, tx *store.Tx, account int64, actor auditlog.Actor) error
	accessChanged func()
	// endedApps runs after the commit of what ended app sign-ins, and
	// calling lets their devices go: a sign-in whose group mapping gave the
	// account its first system role, and a provider's sign-out
	endedApps func()
}

// SetEndedApps sets what runs after a sign-in's first system role or a
// provider's sign-out ended app sign-ins.
func (s *Service) SetEndedApps(fn func()) { s.endedApps = fn }

func (s *Service) appsEnded(out Outcome) {
	if out.Promoted && s.endedApps != nil {
		s.endedApps()
	}
	if out.RolesChanged && s.accessChanged != nil {
		s.accessChanged()
	}
}

// SetMoved sets what a sign-in whose group mapping changed the account's
// roles does in its transaction (Rules.Moved), and what runs after its
// commit.
func (s *Service) SetMoved(moved func(ctx context.Context, tx *store.Tx, account int64, actor auditlog.Actor) error, after func()) {
	s.moved, s.accessChanged = moved, after
}

// SetPromoted sets what tells the owners that a group mapping gave an
// account its first system role.
func (s *Service) SetPromoted(fn func(ctx context.Context, tx *store.Tx, a authn.Account, source, provider string) error) {
	s.promoted = fn
}

// SetPictures sets what takes the provider's and the directory's
// pictures; nil takes none.
func (s *Service) SetPictures(p *pictures.Service) { s.pictures = p }

// takePicture takes the person's picture beside the sign-in: the
// provider's claim through ssrfguard with the provider's allowed
// networks, or the directory's photo. A provider's picture goes when the
// provider no longer names one (#1147).
func (s *Service) takePicture(a authn.Account, p Person, networks []string, providerURLs ...string) {
	if s.pictures == nil || a.ID == 0 {
		return
	}
	switch {
	case p.Source == authn.SourceOIDC && p.NoPicture:
		s.pictures.Drop(a.ID, pictures.SourceProvider)
	case p.Source == authn.SourceOIDC && p.Picture != "":
		nets, _ := ssrfguard.ParseNetworks(networks)
		f := pictures.Fetcher{Policy: ssrfguard.Policy{Allowed: nets}}
		for _, endpoint := range providerURLs {
			if address, err := ssrfguard.CheckURL(endpoint, true); err == nil {
				f.ProviderHosts = append(f.ProviderHosts, address.Hostname())
			}
		}
		claim := p.Picture
		s.pictures.Take(a.ID, pictures.SourceProvider, pictures.Ref(pictures.SourceProvider, []byte(claim)),
			func(ctx context.Context) ([]byte, error) { return f.Fetch(ctx, claim) })
	case p.Source == authn.SourceLDAP && len(p.Photo) > 0:
		photo := p.Photo
		s.pictures.Take(a.ID, pictures.SourceDirectory, pictures.Ref(pictures.SourceDirectory, photo),
			func(context.Context) ([]byte, error) { return photo, nil })
	}
}

// SetLinked sets what tells an account that a provider's person took it
// over, in the transaction of the link.
func (s *Service) SetLinked(fn func(ctx context.Context, tx *store.Tx, a authn.Account, provider string, ended lifecycle.Ended) error) {
	s.linked = fn
}

// cachedClient is a provider's client, or why there is none.
type cachedClient struct {
	updated string
	client  *oidc.Client
	err     error
	at      time.Time
}

// clientLife is how long a provider's discovery is kept, and clientRetry
// how long a failed one is: anyone can call the logout address, which must
// not make the server ask a provider more often.
const (
	clientLife  = time.Hour
	clientRetry = 5 * time.Second
)

// New builds the service and plugs the directory into a's password
// sign-in.
func New(a *authn.Service) *Service {
	s := &Service{db: a.Store(), sealer: a.Sealer(), now: a.Now, clients: map[int64]cachedClient{}, reading: map[int64]*sync.Mutex{}}
	a.SetDirectory(directory{s: s})
	return s
}

// Sealer seals the secrets of the settings.
func (s *Service) Sealer() *auth.Sealer { return s.sealer }

// Now is the service's clock.
func (s *Service) Now() time.Time { return s.now() }

// Housekeeping deletes sign-ins that did not come back, and logout tokens
// that would be refused by their age.
func (s *Service) Housekeeping(h *housekeeping.Service) {
	h.Add(housekeeping.Rule{Name: "provider sign-ins", Table: "oidc_sign_ins", Column: "expires_at",
		Keep: func(context.Context) time.Duration { return time.Millisecond }})
	h.Add(housekeeping.Rule{Name: "provider logouts", Table: "oidc_logouts", Key: "token_hash", Column: "expires_at",
		Keep: func(context.Context) time.Duration { return time.Millisecond }})
}

// OnAccounts sets what runs after RunEntryChecks turned accounts off or on:
// what holds the state of people, such as the doors they may open, reads it
// again. Set it before the job runs.
func (s *Service) OnAccounts(fn func()) { s.onAccounts = fn }

// RunEntryChecks asks the directory for the entries of the directory
// accounts every EntryInterval (CheckEntries), and for their photos every
// PhotoInterval (RefreshPhotos).
func (s *Service) RunEntryChecks(ctx context.Context) {
	t := time.NewTicker(EntryInterval)
	defer t.Stop()
	var photos time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			got, err := CheckEntries(ctx, s.db, s.sealer, s.now())
			if err == nil && s.now().Sub(photos) >= PhotoInterval {
				photos = s.now()
				if perr := RefreshPhotos(ctx, s.db, s.sealer, s.pictures, got); perr != nil {
					s.log("WARN: directory photos: %v", perr)
				}
			}
			jobs.Ran(ctx, err)
			switch {
			case err != nil:
				s.log("WARN: directory entries: %v", err)
			case got.Held:
				s.log("WARN: the directory says too many of the %d entries of the directory accounts are gone; nothing was disabled", got.Accounts)
			}
			if s.onAccounts != nil && len(got.Disabled)+len(got.Enabled) > 0 {
				s.onAccounts()
			}
			if len(got.Disabled) > 0 {
				s.log("Disabled %d directory accounts whose entry is gone: %v", len(got.Disabled), got.Disabled)
			}
			if len(got.Enabled) > 0 {
				s.log("Enabled %d directory accounts whose entry is back: %v", len(got.Enabled), got.Enabled)
			}
		}
	}
}

// Forget drops a provider's client, after its settings changed.
func (s *Service) Forget(id int64) {
	s.mu.Lock()
	delete(s.clients, id)
	s.mu.Unlock()
}

func (s *Service) log(format string, args ...any) {
	logging.Logf("identity", format, args...)
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
