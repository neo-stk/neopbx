package security

import (
	"context"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/appsession"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/limits"
	"github.com/neodeskapp/neopbx/neopbx-server/console/session"
	"github.com/neodeskapp/neopbx/neopbx-server/security"
)

// Middleware is the pipeline's step "address list": a request from a
// blocked address gets 403 address_blocked under /api and a plain 403
// elsewhere, before any sign-in, body or route is looked at. A block after
// failed SIP requests holds for SIP alone. After failed sign-ins, a request
// that names a sign-in goes on to SignedIn, which refuses it unless that
// sign-in holds, and so does one of a phone app that a push woke (wokenApp);
// at any other blocked address so does one that an emergency call needs
// (callsEmergency) or that answers a call. The app a call back of the
// emergency service woke reads that call (readsCallBack). Loopback addresses
// always pass, so a command on the server still reaches the API.
func Middleware(s *security.Service, woken CallBacks) kit.Middleware {
	failed := limits.New(limits.Config{Name: "woken_apps", WindowMs: time.Minute.Milliseconds(), Max: wokenAppFailures, KeyKind: "address",
		Key: func(r *http.Request) string { return limits.AddressKey(kit.ClientIP(r)) }})
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if s != nil {
				ip := kit.ClientIP(r)
				v := s.CheckConsole(ip)
				if v.Blocked() && v.Reach == security.ReachSignIn && wokenApp(r, woken, failed) {
					next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), wokenAppKey{}, true)))
					return
				}
				goesOn := renews(r) || namesSignIn(r) && (v.Reach == security.ReachSignIn || callsEmergency(r) || answeredCall(r) != "") ||
					v.Blocked() && readsCallBack(r, woken)
				if v.Blocked() && !(goesOn && (v.Reach == security.ReachSignIn || s.EmergencyOnly(ip))) {
					Refuse(w, r)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// SignedIn is the pipeline's step after the sign-in: at an address that is
// blocked after failed sign-ins it lets through who is signed in there with
// a session of the console or an app, an app that renews its sign-in, and one
// that a push woke, so their phones go on working. Everybody else is refused,
// and so is everything that signs in or proves a password, whoever sends it,
// except a session's step-up: an admin who is signed in there removes the block with
// it, and authn's lockout counts wrong passwords there as elsewhere. At an
// address an admin or a feed blocked, whoever is signed in gets what an
// emergency call needs, their app that a call back of the emergency service woke
// answers that call, and nothing else.
func SignedIn(s *security.Service, woken CallBacks) kit.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if app, _ := r.Context().Value(wokenAppKey{}).(bool); s != nil && !renews(r) && !app {
				ip := kit.ClientIP(r)
				v := s.CheckConsole(ip)
				if v.Blocked() && v.Reach == security.ReachAll && signedIn(r) {
					s.Tried(strconv.FormatInt(authn.From(r).Account.ID, 10), ip)
				}
				if v.Blocked() && readsCallBack(r, woken) && (v.Reach == security.ReachSignIn || s.EmergencyOnly(ip)) {
					next.ServeHTTP(w, r)
					return
				}
				if v.Blocked() && (!signedIn(r) || provesPassword(r) || v.Reach == security.ReachAll && !(s.EmergencyOnly(ip) && (callsEmergency(r) || answersCallBack(r, woken)))) {
					Refuse(w, r)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// namesSignIn reports whether a request carries a session cookie or an
// app's access token, valid or not. One with a bearer token does not,
// whatever else it carries.
func namesSignIn(r *http.Request) bool {
	if scheme, _, _ := strings.Cut(r.Header.Get("Authorization"), " "); strings.EqualFold(scheme, "bearer") {
		return false
	}
	_, app := appsession.AccessToken(r)
	return app || session.FromRequest(r) != ""
}

func signedIn(r *http.Request) bool {
	p := authn.From(r)
	return p != nil && p.Token == nil && (p.Session != nil || p.App != nil)
}

// renews reports whether an app asks for a new access token. The route
// does nothing without a refresh token that holds.
func renews(r *http.Request) bool {
	return r.Method == http.MethodPost && r.URL.Path == "/api/app/refresh"
}

// callsEmergency reports whether a request is one of those that lead to an
// emergency call: the web caller's page with what it starts with, the SIP
// login of the web caller and the apps, the relay their sound may need, and the
// question whether what somebody dials is an emergency number. The call itself goes over the SIP
// socket (sipws.Path), where the call engine lets no other call through.
func callsEmergency(r *http.Request) bool {
	p := path.Clean(r.URL.Path)
	switch r.Method {
	case http.MethodPost:
		return p == "/api/webcaller/credentials" || p == "/api/app/sip-credentials" || p == "/api/emergency/check"
	case http.MethodGet, http.MethodHead:
		switch p {
		case "/phone", "/console-boot.js", "/css/branding.css", "/api/console/bootstrap", "/api/webcaller/me", "/api/media/ice-servers", "/api/emergency/numbers":
			return true
		}
		return slices.ContainsFunc([]string{"/_ui/", "/fonts/", "/img/", "/branding/", "/api/console/strings/"}, func(dir string) bool {
			return strings.HasPrefix(p, dir)
		})
	}
	return false
}

// wokenAppFailures is how many requests of woken apps with a credential that
// does not hold an address may send in a minute: many phones share an office's.
const wokenAppFailures = 120

// wokenAppKey is the context key of a request Middleware let on for wokenApp.
type wokenAppKey struct{}

// wokenApp reports whether a phone app that is signed in reads what a push woke
// it for, or declines that call. It has no session at hand then and sends the
// device credential of its push registration, which ends with the sign-in. It is
// checked here, so that nobody else at the address gets past the block. Past
// wokenAppFailures wrong credentials in a minute the address waits for the next
// one, and the store is not asked.
func wokenApp(r *http.Request, woken CallBacks, failed *limits.Limiter) bool {
	credential, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Device ")
	if !ok {
		return false
	}
	var device int64
	if r.Method != http.MethodGet || r.URL.Path != "/api/me/push/pending" {
		id, reads := between(r.URL.Path, "/api/me/devices/", "/push/pending")
		if r.Method != http.MethodGet {
			id, reads = between(r.URL.Path, "/api/me/devices/", "/push/decline")
			reads = reads && r.Method == http.MethodPost
		}
		var err error
		if device, err = strconv.ParseInt(id, 10, 64); !reads || err != nil || device <= 0 {
			return false
		}
	}
	if failed.Over(r) {
		return false
	}
	if woken.SignedInApp(r.Context(), device, credential) {
		return true
	}
	failed.Count(r)
	return false
}

// CallBacks knows the phone apps with a push registration, and which were woken
// because the emergency service may be calling back (mobilepush.Service).
type CallBacks interface {
	SignedInApp(ctx context.Context, device int64, credential string) bool
	ForCallBack(device int64, handle string) bool
	WokenByCallBack(call string, session int64, appSession string) bool
}

// readsCallBack reports whether a woken app reads the call that woke it, and
// that is the emergency service calling back. It sends its device credential,
// which the route checks, and no sign-in.
func readsCallBack(r *http.Request, woken CallBacks) bool {
	id, ok := between(r.URL.Path, "/api/me/devices/", "/push/pending")
	if !ok || r.Method != http.MethodGet || !strings.HasPrefix(r.Header.Get("Authorization"), "Device ") {
		return false
	}
	device, err := strconv.ParseInt(id, 10, 64)
	return err == nil && woken.ForCallBack(device, r.URL.Query().Get("handle"))
}

// answeredCall is the call a request takes on a phone of the person, "" for
// any other request.
func answeredCall(r *http.Request) string {
	id, ok := between(r.URL.Path, "/api/me/calls/", "/answer")
	if !ok || r.Method != http.MethodPost {
		return ""
	}
	return id
}

// answersCallBack reports whether a woken app takes the call that woke it, and
// that is the emergency service calling back.
func answersCallBack(r *http.Request, woken CallBacks) bool {
	call, p := answeredCall(r), authn.From(r)
	switch {
	case call == "" || p == nil || p.Impersonator != nil:
		return false
	case p.App != nil:
		return woken.WokenByCallBack(call, 0, p.App.ID)
	case p.Session != nil:
		return woken.WokenByCallBack(call, p.Session.ID, "")
	}
	return false
}

// between is the one part of a path between its start and its end.
func between(p, start, end string) (string, bool) {
	rest, ok := strings.CutPrefix(p, start)
	part, ends := strings.CutSuffix(rest, end)
	return part, ok && ends && part != "" && !strings.Contains(part, "/")
}

// provesPassword reports whether a request signs in or proves a password, a
// code or a link, other than a session's own step-up. A step-up through a
// provider counts, since it comes back over the route that signs in.
func provesPassword(r *http.Request) bool {
	switch p := path.Clean(r.URL.Path); p {
	case "/api/auth/state", "/api/auth/verify", "/api/auth/logout", "/api/auth/logout-everywhere",
		"/api/auth/step-up", "/api/auth/step-up/passkey",
		"/api/app/discovery", "/api/app/sip-credentials":
		return false
	case "/api/setup", "/api/me/password":
		return true
	default:
		return strings.HasPrefix(p, "/api/auth/") || strings.HasPrefix(p, "/api/app/")
	}
}

// Refuse answers a request from a blocked address.
func Refuse(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
		kit.FailCode(w, r, http.StatusForbidden, kit.T(r, "api_errors.address_blocked", nil), "address_blocked")
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusForbidden)
	_, _ = w.Write([]byte("Forbidden\n"))
}
