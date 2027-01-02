package console

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/csrf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/middleware"
	secroutes "github.com/neodeskapp/neopbx/neopbx-server/console/routes/security"
)

// step is one step of the request pipeline.
type step struct {
	name string
	use  kit.Middleware
}

// steps lists the pipeline in the order a request passes it, in NeoDesk's
// order without the steps NeoPBX has no use for:
//
//	body deadline      a body must arrive within bodyTimeout
//	security headers   every answer carries them, errors and files too
//	address list       a blocked address gets 403 (docs/security.md)
//	CORS               /api only; OPTIONS /api/... ends here
//	sign-in            seam: Seams.Identify sets kit.Who
//	signed in          an address blocked after failed sign-ins: 403 for
//	                   everybody who is not signed in there already
//	CSRF token         GET, HEAD and OPTIONS get the token and its cookie
//	access             seam: Seams.Access loads and checks what the identity may do
//	request language   account, cookie, Accept-Language, default
//	rate limits        /api, per address or per person (refusals in the language)
//	no-store           /api answers are not cached unless the route says so
//	CSRF gate          writes need the token, unless a bearer token signs them
//	                   or they come without cookies to a route another
//	                   server calls (kit.MachineCall)
//	JSON bodies        writes to /api with a body must be JSON, but the
//	                   file of a route that takes uploads (kit.TakesUpload,
//	                   kit.Upload for multipart/form-data)
//	routes             the route table reads JSON after the route guards
//	web app            the build's files and pages
//
// What no step answers ends in end: 404 in the answer envelope under /api,
// plain text elsewhere.
func (s *Server) steps(o Options, protector *csrf.Protector) []step {
	cfg := o.Config
	seam := func(m kit.Middleware) kit.Middleware {
		if m == nil {
			return func(next http.Handler) http.Handler { return next }
		}
		return m
	}
	return []step{
		{"body deadline", middleware.BodyDeadline(bodyTimeout)},
		{"security headers", middleware.SecurityHeaders(middleware.SecurityOptions{HSTS: cfg.HSTS, Secure: kit.Secure})},
		{"address list", secroutes.Middleware(s.security, o.MobilePush)},
		{"CORS", middleware.CORS(cfg.CORSOrigins)},
		{"sign-in", seam(o.Seams.Identify)},
		{"signed in", secroutes.SignedIn(s.security, o.MobilePush)},
		{"CSRF token", s.csrfProvider(protector)},
		{"access", seam(o.Seams.Access)},
		{"request language", s.language},
		{"rate limits", s.deps.Limits.AppLevel},
		{"no-store", middleware.NoStore},
		{"CSRF gate", s.csrfGate(protector)},
		{"JSON bodies", middleware.RequireJSON(s.deps.Router.TakesUploadOf)},
		{"routes", s.routes},
		{"web app", s.webApp(o)},
	}
}

func (s *Server) csrfProvider(protector *csrf.Protector) kit.Middleware {
	return func(next http.Handler) http.Handler {
		provided := protector.Provider(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// A new token would not fit the session once it can be checked
			// again, and the page's own would be gone
			if p := authn.From(r); p != nil && p.App != nil || kit.SessionUnchecked(r) {
				next.ServeHTTP(w, r)
				return
			}
			provided.ServeHTTP(w, r)
		})
	}
}

// csrfGate is the CSRF gate, which lets a write without cookies to a
// route another server calls (kit.MachineCall) through. When a write's
// session cookie just ended, its token was bound to that session and
// answering 401 with the session's end reason tells the browser why
// instead of hiding it behind 403 csrf_invalid; so does 503 for a session
// that could not be checked.
func (s *Server) csrfGate(protector *csrf.Protector) kit.Middleware {
	return func(next http.Handler) http.Handler {
		gated := protector.Gate(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p := authn.From(r)
			if p != nil && p.App != nil || noSignInCookie(r) && s.deps.Router.MachineCallOf(r) {
				next.ServeHTTP(w, r)
				return
			}
			if protector.Check(r) != nil && protector.DoubleSubmitted(r) && (kit.SessionEnded(r) != "" || kit.SessionUnchecked(r)) {
				kit.SignInRequired(w, r)
				return
			}
			gated.ServeHTTP(w, r)
		})
	}
}

// noSignInCookie reports whether a request carries no cookie but the CSRF
// token's own, which names nobody: a phone keeps the one it got with a file.
func noSignInCookie(r *http.Request) bool {
	return !slices.ContainsFunc(r.Cookies(), func(c *http.Cookie) bool { return c.Name != csrf.CookieName })
}

// bodyTimeout is how long a request body may take to arrive
// (middleware.BodyDeadline).
var bodyTimeout = 30 * time.Second

// buildPipeline chains the steps in front of end.
func (s *Server) buildPipeline(o Options, protector *csrf.Protector) http.Handler {
	var h http.Handler = http.HandlerFunc(end)
	steps := s.steps(o, protector)
	for i := len(steps) - 1; i >= 0; i-- {
		h = steps[i].use(h)
	}
	trust, bundle := o.Config.TrustProxy, o.I18n
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, kit.Begin(r, trust, bundle))
	})
}

// language picks the request language: the identity's, the cookie's,
// Accept-Language's, else the default.
func (s *Server) language(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		account := ""
		if who := kit.Who(r); who != nil {
			account = who.Language
		}
		kit.SetLanguage(r, s.deps.I18n.Pick(r, account, s.deps.DefaultLanguage()))
		next.ServeHTTP(w, r)
	})
}

// routes answers from the route table and goes on when no route has the
// path.
func (s *Server) routes(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.deps.Router.Serve(w, r) {
			next.ServeHTTP(w, r)
		}
	})
}

// webApp answers with the web app's files and pages.
func (s *Server) webApp(o Options) kit.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !o.WebUI.Handle(w, r) {
				next.ServeHTTP(w, r)
			}
		})
	}
}

// end answers what nothing else answered.
func end(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
		msg := kit.T(r, "api_errors.not_found", nil)
		if msg == "api_errors.not_found" {
			msg = "This address does not exist."
		}
		kit.FailCode(w, r, http.StatusNotFound, msg, "not_found")
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusNotFound)
	_, _ = w.Write([]byte("Not found\n"))
}
