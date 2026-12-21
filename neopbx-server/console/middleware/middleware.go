// Package middleware holds the request plumbing every request passes
// before its route: the security headers, CORS, the JSON body, the cache
// rule of API answers and the content-type rule of writes.
//
// The pipeline (console/pipeline.go) puts them in this order:
//
//	BodyDeadline      a request body must arrive within a fixed time
//	SecurityHeaders   every answer, also errors and files
//	CORS              /api/ only; answers OPTIONS /api/... itself
//	NoStore           /api/ answers are not cached unless a route says so
//	RequireJSON       a write to /api/ with a body must be JSON
//	BodiesWhen        reads a JSON body of a write once, up to the limit,
//	                  for a request the route table has
//
// Errors end the request with the answer envelope:
//
//	400 {"success":false,"error":"...","code":"invalid_json"}
//	413 {"success":false,"error":"...","code":"body_too_large"}
//	415 {"success":false,"error":"...","code":"json_required"}
package middleware

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
)

// Middleware wraps a handler.
type Middleware = func(http.Handler) http.Handler

type failure struct {
	Success bool   `json:"success"`
	Error   string `json:"error"`
	Code    string `json:"code"`
}

// Translate makes the text of a language key in the request's language. The
// kit sets it to kit.T (the kit imports this package, so it cannot be
// called from here). Without it, and for a key no language file has, the
// answers use their English text.
var Translate func(r *http.Request, key string) string

// fail ends the request with the answer envelope. key is the language key
// of the sentence (api_errors.<code>), english its text when there is none.
func fail(w http.ResponseWriter, r *http.Request, status int, key, english, code string) {
	message := english
	if Translate != nil {
		if t := Translate(r, key); t != "" && t != key {
			message = t
		}
	}
	httpx.WriteJSON(w, r, status, failure{Error: message, Code: code})
}

// SecurityOptions say how the server runs.
type SecurityOptions struct {
	// HSTS sends Strict-Transport-Security on answers to requests that
	// came over HTTPS (Secure says which did).
	HSTS bool
	// Secure reports whether a request came over HTTPS, counting a trusted
	// proxy. nil: the connection's own TLS.
	Secure func(r *http.Request) bool
}

// apiPolicy is the Content-Security-Policy of everything the server
// answers itself; the web app's page replaces it with its build's.
const apiPolicy = "default-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'"

// permissionsPolicy lets the server's own pages use the microphone and
// the camera (the web caller) and nothing else of the kind.
const permissionsPolicy = "geolocation=(), microphone=(self), camera=(self), payment=(), usb=(), accelerometer=(), gyroscope=(), magnetometer=()"

// SecurityHeaders sets the headers every answer carries: a strict policy,
// the framing, sniffing and referrer rules, and HSTS when it is on and the
// request came over HTTPS.
func SecurityHeaders(opts SecurityOptions) Middleware {
	secure := opts.Secure
	if secure == nil {
		secure = func(r *http.Request) bool { return r.TLS != nil }
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("Content-Security-Policy", apiPolicy)
			h.Set("Cross-Origin-Opener-Policy", "same-origin")
			h.Set("Cross-Origin-Resource-Policy", "same-origin")
			h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("X-Frame-Options", "DENY")
			h.Set("Permissions-Policy", permissionsPolicy)
			if opts.HSTS && secure(r) {
				h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
			}
			next.ServeHTTP(w, r)
		})
	}
}

// isAPI reports a path under /api/.
func isAPI(p string) bool { return p == "/api" || strings.HasPrefix(p, "/api/") }

// CORS lets the origins listed call /api from another site, without
// credentials: such a caller sends an API token, never the cookies. An
// OPTIONS request under /api/ ends here with 204, whatever its origin.
func CORS(origins []string) Middleware {
	allowed := map[string]bool{}
	for _, o := range origins {
		allowed[strings.TrimRight(o, "/")] = true
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !isAPI(r.URL.Path) {
				next.ServeHTTP(w, r)
				return
			}
			h := w.Header()
			if origin := r.Header.Get("Origin"); origin != "" && allowed[origin] {
				h.Set("Access-Control-Allow-Origin", origin)
				h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
				h.Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
				h.Set("Access-Control-Max-Age", "86400")
				httpx.AddVary(h, "Origin")
			}
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

type bodyKey struct{}

// body is what Bodies read: the bytes of a JSON body, nil for none.
type body struct{ raw []byte }

// isWrite reports a method that may carry a body the server reads.
func isWrite(method string) bool {
	return method == http.MethodPost || method == http.MethodPut || method == http.MethodPatch || method == http.MethodDelete
}

// isJSON reports a Content-Type of JSON (application/json, or a +json
// type).
func isJSON(contentType string) bool {
	mt, _, err := mime.ParseMediaType(contentType)
	return err == nil && (mt == "application/json" || strings.HasSuffix(mt, "+json"))
}

// BodyDeadline gives a request with a body d to arrive: the connection's
// read deadline is set to now plus d, so a client that sends its body
// slowly gets the read failed and the connection closed. net/http clears
// the deadline itself once the body is read, so a route that runs longer
// is not cut off. A request without a body gets no deadline: its headers
// are bounded by the server's ReadHeaderTimeout. A route that takes large
// uploads sets a later deadline with http.NewResponseController.
func BodyDeadline(d time.Duration) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Body != nil && r.Body != http.NoBody {
				// httptest's recorder has no connection; the error is
				// ErrNotSupported there and nothing to act on
				_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(d))
			}
			next.ServeHTTP(w, r)
		})
	}
}

// Bodies reads the JSON body of a write once, up to limit bytes, and
// checks that it is JSON; handlers get it with Bind. A body over the
// limit is 413, one that is not JSON 400. Bodies of other types are left
// for the route to read (an upload sets its own limit with UploadLimit).
func Bodies(limit int64) Middleware { return BodiesWhen(limit, nil) }

// BodiesWhen is Bodies for the requests when accepts; nil accepts every
// request. The pipeline reads only the bodies of requests a route takes,
// so a path without a route never has its body read.
func BodiesWhen(limit int64, when func(r *http.Request) bool) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !isWrite(r.Method) || !isJSON(r.Header.Get("Content-Type")) || r.Body == nil || r.Body == http.NoBody ||
				(when != nil && !when(r)) {
				next.ServeHTTP(w, r)
				return
			}
			raw, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
			if err != nil {
				fail(w, r, http.StatusBadRequest, "api_errors.body_unreadable", "The request body could not be read. Send the request again.", "invalid_body")
				return
			}
			if int64(len(raw)) > limit {
				fail(w, r, http.StatusRequestEntityTooLarge, "api_errors.body_too_large", "The request body is too large. Send less data in one request.", "body_too_large")
				return
			}
			if len(bytes.TrimSpace(raw)) > 0 && !json.Valid(raw) {
				fail(w, r, http.StatusBadRequest, "api_errors.invalid_json", "The request body is not valid JSON. Check it and send the request again.", "invalid_json")
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(raw))
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), bodyKey{}, &body{raw: raw})))
		})
	}
}

// Body is the JSON body Bodies read, nil when the request had none.
func Body(r *http.Request) []byte {
	if b, ok := r.Context().Value(bodyKey{}).(*body); ok {
		return b.raw
	}
	return nil
}

// ErrNoBody is what Bind reports for a request without a JSON body.
var ErrNoBody = errors.New("the request has no JSON body")

// Bind decodes the JSON body into v. Fields v does not have are an error,
// so a misspelled field is not ignored.
func Bind(r *http.Request, v any) error {
	raw := Body(r)
	if len(bytes.TrimSpace(raw)) == 0 {
		return ErrNoBody
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if dec.More() {
		return errors.New("the body holds more than one JSON value")
	}
	return nil
}

// UploadLimit caps the body of one route at limit bytes (a file upload
// that is not JSON). Reading past it fails, and the route answers 413.
func UploadLimit(limit int64) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.ContentLength > limit {
				fail(w, r, http.StatusRequestEntityTooLarge, "api_errors.upload_too_large", "The upload is too large.", "body_too_large")
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit)
			next.ServeHTTP(w, r)
		})
	}
}

// NoStore marks every /api/ answer Cache-Control: no-store unless the
// route sets its own. The rule is set before the route runs, so a route
// overrides it by setting the header.
func NoStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isAPI(r.URL.Path) && w.Header().Get("Cache-Control") == "" {
			w.Header().Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

// RequireJSON refuses a write to /api/ whose body is not JSON: 415. A
// write without a body passes, and so does a request with a type that
// allowed names (an upload route's multipart/form-data) when allowed says
// so for its path.
func RequireJSON(allowed func(r *http.Request) bool) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hasBody := r.ContentLength > 0 || len(r.TransferEncoding) > 0
			if isAPI(r.URL.Path) && isWrite(r.Method) && hasBody && !isJSON(r.Header.Get("Content-Type")) &&
				(allowed == nil || !allowed(r)) {
				fail(w, r, http.StatusUnsupportedMediaType, "api_errors.json_required", "The request body must be JSON. Send it with the header Content-Type: application/json.", "json_required")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
