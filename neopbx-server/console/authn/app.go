package authn

import (
	"errors"
	"net/http"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/console/allowfrom"
	"github.com/neodeskapp/neopbx/neopbx-server/console/appsession"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

func (s *Service) appPrincipal(r *http.Request, token string, secure bool, host string) (*Principal, error) {
	scheme := "http"
	if secure {
		scheme = "https"
	}
	if _, ok := appsession.SecureOrigin(scheme + "://" + host); !ok {
		return nil, appsession.ErrInvalid
	}
	ctx := r.Context()
	sess, err := s.apps.Verify(ctx, token, r.Header.Get("DPoP"), r.Method, appsession.Target(r, scheme, host))
	if err != nil {
		return nil, err
	}
	a, found, err := GetAccount(ctx, s.db, sess.AccountID)
	if err != nil {
		return nil, err
	}
	if !found || a.Status != "active" {
		return nil, appsession.ErrInvalid
	}
	stale, err := s.ProviderStale(ctx, a)
	if err != nil {
		return nil, err
	}
	if stale {
		return nil, ErrProviderSignInNeeded
	}
	return &Principal{Account: a, App: &sess}, nil
}

func (s *Service) openAppSocket(r *http.Request, token, ip string) (*Principal, string) {
	set, err := s.Settings(r.Context())
	if err != nil {
		return nil, SocketRefusedNoAnswer
	}
	if !allowfrom.Allowed(set.AllowFrom, ip) {
		return nil, SocketRefusedAddress
	}
	secure, host := r.TLS != nil, r.Host
	if s.cfg != nil {
		secure, host = s.cfg.TrustProxy.Scheme(r) == "https", s.cfg.TrustProxy.Host(r)
	}
	p, err := s.appPrincipal(r, token, secure, host)
	if errors.Is(err, appsession.ErrInvalid) || errors.Is(err, ErrProviderSignInNeeded) {
		return nil, SocketRefusedSignedOut
	}
	if err != nil {
		logging.Logf("authn", "ERROR: check an app session: %v", err)
		return nil, SocketRefusedNoAnswer
	}
	if p.App.SetupRequired {
		// A session an invitation made opens no socket before the person
		// set their own password or passkey.
		return nil, SocketMustEnrol
	}
	return p, ""
}

// setupRoutes are the routes a session an invitation made may use before
// the person set their own password or passkey: the setup itself and
// signing the install out. Everything else answers 403
// sign_in_setup_required.
var setupRoutes = []struct{ method, path string }{
	{http.MethodGet, "/api/app/setup"},
	{http.MethodPost, "/api/app/setup/password"},
	{http.MethodPost, "/api/app/setup/passkey/options"},
	{http.MethodPost, "/api/app/setup/passkey"},
}

// SetupRoute reports whether a session waiting for its setup may send r.
func SetupRoute(r *http.Request) bool {
	for _, route := range setupRoutes {
		if r.Method == route.method && r.URL.Path == route.path {
			return true
		}
	}
	if r.Method == http.MethodDelete {
		id, ok := strings.CutPrefix(r.URL.Path, "/api/me/app-sessions/")
		return ok && id != "" && !strings.Contains(id, "/")
	}
	return false
}
