package kit

import (
	"fmt"
	"mime"
	"net/http"
	"slices"
	"sort"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/console/middleware"
	"github.com/neodeskapp/neopbx/neopbx-server/metrics"
)

// Middleware wraps a handler.
type Middleware = func(http.Handler) http.Handler

// Route is one entry of the route table.
type Route struct {
	// Method is GET, POST, PUT, PATCH or DELETE. A GET route also answers
	// HEAD.
	Method string
	// Path is the pattern as written: /api/extensions/{id}.
	Path string
	// Permissions are what the route's permission guards ask for, in
	// their order.
	Permissions []string
	// Uploads are the media types of a body that is not JSON the route
	// takes (TakesUpload, and multipart/form-data for Upload); the
	// pipeline lets them past its JSON rule.
	Uploads []string
	// Machine marks a route another server calls without a browser (a
	// provider's webhook, MachineCall): the pipeline's CSRF gate lets a
	// request without cookies through.
	Machine bool
	// SignInSetting is the area of sign-in settings the route writes or
	// tests, and SignInKind how (signinsettings.Changes, ChangesPart,
	// Tests); empty for a route that touches none (decision P151b).
	SignInSetting, SignInKind string
}

// signInDeclaration is a middleware's handler that declares a route of
// sign-in settings (package signinsettings).
type signInDeclaration interface {
	SignInSetting() (area, kind string)
}

// Router is the server's route table, on http.ServeMux: patterns match
// as ServeMux matches them ({name} is one segment, {name...} the rest),
// the most specific pattern wins, and letter case and a slash at the end
// count. A path that has routes for other methods only is answered 405
// with Allow.
type Router struct {
	mux    *http.ServeMux
	routes []Route
	bodies Middleware
}

// NewRouter returns an empty route table.
func NewRouter() *Router {
	return &Router{mux: http.NewServeMux()}
}

// ReadJSONBodies makes every write route read its JSON body, up to limit,
// before the handler: after the route's sign-in and permission guards
// when it has any, so a refused request is answered unread. It is called
// before the first route is added.
func (rt *Router) ReadJSONBodies(limit int64) {
	if len(rt.routes) > 0 {
		panic("kit: ReadJSONBodies after routes were added")
	}
	rt.bodies = middleware.BodiesWhen(limit, func(r *http.Request) bool { return !rt.TakesUploadOf(r) })
}

// Get adds a GET route (it answers HEAD too). The middleware runs in the
// order given, before h: guards first, then limiters.
func (rt *Router) Get(pattern string, h http.HandlerFunc, mw ...Middleware) {
	rt.Handle(http.MethodGet, pattern, h, mw...)
}

// Post adds a POST route.
func (rt *Router) Post(pattern string, h http.HandlerFunc, mw ...Middleware) {
	rt.Handle(http.MethodPost, pattern, h, mw...)
}

// Put adds a PUT route.
func (rt *Router) Put(pattern string, h http.HandlerFunc, mw ...Middleware) {
	rt.Handle(http.MethodPut, pattern, h, mw...)
}

// Patch adds a PATCH route.
func (rt *Router) Patch(pattern string, h http.HandlerFunc, mw ...Middleware) {
	rt.Handle(http.MethodPatch, pattern, h, mw...)
}

// Delete adds a DELETE route.
func (rt *Router) Delete(pattern string, h http.HandlerFunc, mw ...Middleware) {
	rt.Handle(http.MethodDelete, pattern, h, mw...)
}

// Handle adds a route. It panics on a pattern ServeMux refuses, one that
// is there already, or a method that is not one of the five.
func (rt *Router) Handle(method, pattern string, h http.Handler, mw ...Middleware) {
	switch method {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
	default:
		panic(fmt.Sprintf("kit: route %s %s: the method must be GET, POST, PUT, PATCH or DELETE", method, pattern))
	}
	if !strings.HasPrefix(pattern, "/") {
		panic(fmt.Sprintf("kit: route %q must start with /", pattern))
	}
	var needs, uploads []string
	var area, kind string
	machine := false
	guarded := false
	endpoint := &struct{ http.Handler }{h}
	h = endpoint
	for i := len(mw) - 1; i >= 0; i-- {
		h = mw[i](h)
		switch g := h.(type) {
		case *authGuard:
			guarded = true
		case *permissionGuard:
			guarded = true
			needs = append([]string{g.need}, needs...)
		case *uploadMark:
			uploads = append(uploads, g.types...)
		case *uploadGuard:
			uploads = append(uploads, "multipart/form-data")
		case *machineMark:
			machine = true
		case signInDeclaration:
			area, kind = g.SignInSetting()
		}
	}
	if rt.bodies != nil && method != http.MethodGet {
		if guarded {
			endpoint.Handler = rt.bodies(endpoint.Handler)
		} else {
			h = rt.bodies(h)
		}
	}
	full := method + " " + pattern
	rt.mux.Handle(full, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		metrics.SetRoute(r.Context(), pattern)
		h.ServeHTTP(w, r)
	}))
	rt.routes = append(rt.routes, Route{Method: method, Path: pattern, Permissions: needs, Uploads: uploads, Machine: machine,
		SignInSetting: area, SignInKind: kind})
}

// Routes lists the routes, sorted by path and method.
func (rt *Router) Routes() []Route {
	out := append([]Route(nil), rt.routes...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		return out[i].Method < out[j].Method
	})
	return out
}

// Find is the route that answers r, ok false for none.
func (rt *Router) Find(r *http.Request) (Route, bool) {
	_, pattern := rt.mux.Handler(r)
	if pattern == "" {
		return Route{}, false
	}
	method, path, _ := strings.Cut(pattern, " ")
	for _, route := range rt.routes {
		if route.Method == method && route.Path == path {
			return route, true
		}
	}
	return Route{}, false
}

// routeMethods are the methods a route may have.
var routeMethods = []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete}

// Serve answers r from the table and reports whether it did: with the
// route that fits, or 405 when only other methods have the path. A path
// the table does not have is left to the caller.
func (rt *Router) Serve(w http.ResponseWriter, r *http.Request) bool {
	if _, pattern := rt.mux.Handler(r); pattern != "" {
		rt.mux.ServeHTTP(w, r)
		return true
	}
	// The methods whose routes would take the path, each with the pattern
	// that would answer it
	var allow []string
	path := ""
	probe := *r
	for _, m := range routeMethods {
		probe.Method = m
		if _, pattern := rt.mux.Handler(&probe); pattern != "" {
			allow = append(allow, m)
			if m == http.MethodGet {
				allow = append(allow, http.MethodHead)
			}
			if path == "" {
				_, path, _ = strings.Cut(pattern, " ")
			}
		}
	}
	if len(allow) == 0 {
		return false
	}
	sort.Strings(allow)
	w.Header().Set("Allow", strings.Join(allow, ", "))
	metrics.SetRoute(r.Context(), path)
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return true
	}
	allowed := strings.Join(allow, ", ")
	message := T(r, "api_errors.method_not_allowed", Vars{"method": r.Method, "allowed": allowed})
	if message == "api_errors.method_not_allowed" {
		message = "This address does not take " + r.Method + ". It takes " + allowed + "."
	}
	FailCode(w, r, http.StatusMethodNotAllowed, message, "method_not_allowed")
	return true
}

// uploadMark is what TakesUpload puts in front of a route.
type uploadMark struct {
	http.Handler
	types []string
}

// TakesUpload marks a route that takes a file as its body in one of the
// media types (application/x-tar), which the pipeline's JSON rule then
// lets through. Use "*/*" when the route checks the content itself. The
// route reads the body under its own limit.
func TakesUpload(mediaTypes ...string) Middleware {
	return func(next http.Handler) http.Handler {
		return &uploadMark{Handler: next, types: mediaTypes}
	}
}

// machineMark is what MachineCall puts in front of a route.
type machineMark struct{ http.Handler }

// MachineCall marks a route that another server calls with a write and
// no browser: an SMS provider's webhook. Such a request carries no
// cookies, so a forged request from a browser could do nothing a server
// could not do anyway; the route proves its caller by itself (a token in
// the address, a signature). A request with cookies, other than the CSRF
// token's own, still needs the CSRF token.
func MachineCall(next http.Handler) http.Handler { return &machineMark{Handler: next} }

// MachineCallOf reports whether the route that answers r is a
// MachineCall.
func (rt *Router) MachineCallOf(r *http.Request) bool {
	route, ok := rt.Find(r)
	return ok && route.Machine
}

// TakesUploadOf reports whether the route that answers r takes a body of
// r's media type as an upload.
func (rt *Router) TakesUploadOf(r *http.Request) bool {
	route, ok := rt.Find(r)
	if !ok || len(route.Uploads) == 0 {
		return false
	}
	if slices.Contains(route.Uploads, "*/*") {
		return true
	}
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil {
		return false
	}
	return slices.Contains(route.Uploads, mt)
}
