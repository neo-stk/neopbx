package kit

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/neodeskapp/neopbx/neopbx-server/console/csrf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/console/limits"
	"github.com/neodeskapp/neopbx/neopbx-server/console/middleware"
)

// The answers of the limiters and of the body steps come before a route or
// know no request type, so they ask the kit for their texts.
func init() {
	middleware.Translate = func(r *http.Request, key string) string { return T(r, key, nil) }
	limits.Translate = middleware.Translate
}

type requestKey struct{}

// requestInfo is what the pipeline worked out for one request. The steps
// fill it in as the request moves on, so a handler sees what the steps
// before it left.
type requestInfo struct {
	trust    httpx.TrustProxy
	bundle   *i18n.Bundle
	lang     string
	identity *Identity
	// ended is the code of a session that ended on this request
	// (session_idle, session_expired, session_signed_out), "" for none.
	ended string
	// unchecked says the request came with a session that could not be
	// checked.
	unchecked bool
}

func infoOf(r *http.Request) *requestInfo {
	info, _ := r.Context().Value(requestKey{}).(*requestInfo)
	return info
}

// Begin prepares a request for the accessors of this package. The
// pipeline calls it once, before its first step; a test that calls a
// handler directly calls it to stand in for the pipeline. bundle may be
// nil.
//
// An X-Forwarded-Host that no trusted proxy sent is dropped here, so
// nothing behind reads a host the client made up.
func Begin(r *http.Request, trust httpx.TrustProxy, bundle *i18n.Bundle) *http.Request {
	if r.Header.Get("X-Forwarded-Host") != "" && !trust.TrustsSocket(r) {
		r.Header.Del("X-Forwarded-Host")
	}
	info := &requestInfo{trust: trust, bundle: bundle, lang: i18n.Fallback}
	return r.WithContext(context.WithValue(r.Context(), requestKey{}, info))
}

// Identity is who a request speaks for. The sign-in step of the pipeline
// sets it from the session cookie or the API token; without one nobody is
// signed in.
type Identity struct {
	UserID   int64
	Username string
	Role     string
	// Language is the account's language, "" for none.
	Language string
	// Token says the request came with an API token, not a session.
	Token bool
}

// SetIdentity stores who the request speaks for (the sign-in step).
func SetIdentity(r *http.Request, id *Identity) {
	if info := infoOf(r); info != nil {
		info.identity = id
	}
}

// SetSessionEnded records that the request came with a session that has
// ended, with the code the guards answer it with (session_idle,
// session_expired, session_signed_out) instead of session_required.
func SetSessionEnded(r *http.Request, code string) {
	if info := infoOf(r); info != nil {
		info.ended = code
	}
}

// SessionEnded is the code SetSessionEnded recorded, "" for none.
func SessionEnded(r *http.Request) string {
	if info := infoOf(r); info != nil {
		return info.ended
	}
	return ""
}

// SetSessionUnchecked records that the request came with a session that
// could not be checked (the store did not answer): the guards answer 503,
// not 401, which would end the session in the browser.
func SetSessionUnchecked(r *http.Request) {
	if info := infoOf(r); info != nil {
		info.unchecked = true
	}
}

// SessionUnchecked reports whether SetSessionUnchecked was called.
func SessionUnchecked(r *http.Request) bool {
	info := infoOf(r)
	return info != nil && info.unchecked
}

// Who is the request's identity, nil when nobody is signed in.
func Who(r *http.Request) *Identity {
	if info := infoOf(r); info != nil {
		return info.identity
	}
	return nil
}

// SetLanguage stores the request language (the language step).
func SetLanguage(r *http.Request, lang string) {
	if info := infoOf(r); info != nil {
		info.lang = lang
	}
}

// Lang is the request language, English before the language step.
func Lang(r *http.Request) string {
	if info := infoOf(r); info != nil {
		return info.lang
	}
	return i18n.Fallback
}

// Vars are the values of a text's placeholders.
type Vars = i18n.Vars

// T is the text of key in the request language, with English and then the
// key itself as fallbacks (i18n.Bundle.T).
func T(r *http.Request, key string, vars Vars) string {
	info := infoOf(r)
	if info == nil || info.bundle == nil {
		return key
	}
	return info.bundle.T(info.lang, key, vars)
}

// TN is T for a count text (i18n.Bundle.Plural); vars gets "count".
func TN(r *http.Request, key string, count int64, vars Vars) string {
	info := infoOf(r)
	if info == nil || info.bundle == nil {
		return key
	}
	return info.bundle.Plural(info.lang, key, count, vars)
}

// text is T for the kit's own answers, with their English text when no
// language file has the key yet.
func text(r *http.Request, key, english string) string {
	if t := T(r, key, nil); t != key {
		return t
	}
	return english
}

// ClientIP is the client's address under NEOPBX_TRUST_PROXY.
func ClientIP(r *http.Request) string {
	if info := infoOf(r); info != nil {
		return info.trust.ClientIP(r)
	}
	return httpx.SocketIP(r)
}

// Secure reports whether the request came over HTTPS, counting a trusted
// proxy.
func Secure(r *http.Request) bool {
	if info := infoOf(r); info != nil {
		return info.trust.Scheme(r) == "https"
	}
	return r.TLS != nil
}

// Host is the host the client asked for, counting a trusted proxy.
func Host(r *http.Request) string {
	if info := infoOf(r); info != nil {
		return info.trust.Host(r)
	}
	return r.Host
}

// CSRFToken is the token the web app sends back with its writes. It is set
// on GET, HEAD and OPTIONS requests.
func CSRFToken(r *http.Request) string { return csrf.Token(r) }

// JSON answers with v as JSON with the ETag, 304 and compression rules of
// every JSON answer (httpx.WriteJSON). Use a struct for a fixed key order.
func JSON(w http.ResponseWriter, r *http.Request, status int, v any) {
	httpx.WriteJSON(w, r, status, v)
}

type success struct {
	Success bool `json:"success"`
	Data    any  `json:"data,omitempty"`
}

// failure is the answer envelope of an error. Code is a stable word in
// lower case with underscores that a client may branch on; Error is a
// sentence in the request language for people.
type failure struct {
	Success bool   `json:"success"`
	Error   string `json:"error"`
	Code    string `json:"code,omitempty"`
}

// OK answers 200 {"success":true,"data":data}, and {"success":true}
// when data is nil.
func OK(w http.ResponseWriter, r *http.Request, data any) {
	httpx.WriteJSON(w, r, http.StatusOK, success{Success: true, Data: data})
}

// Created answers 201 {"success":true,"data":data}.
func Created(w http.ResponseWriter, r *http.Request, data any) {
	httpx.WriteJSON(w, r, http.StatusCreated, success{Success: true, Data: data})
}

// Fail answers {"success":false,"error":message} with the status.
func Fail(w http.ResponseWriter, r *http.Request, status int, message string) {
	httpx.WriteJSON(w, r, status, failure{Error: message})
}

// FailCode answers {"success":false,"error":message,"code":code}.
func FailCode(w http.ResponseWriter, r *http.Request, status int, message, code string) {
	httpx.WriteJSON(w, r, status, failure{Error: message, Code: code})
}

// Bind decodes the JSON body into v (middleware.Bind). On an error it
// answers 400 with the code invalid_body and returns false.
func Bind(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := middleware.Bind(r, v); err != nil {
		msg := text(r, "api_errors.invalid_body", "The request body does not have the expected fields.")
		if errors.Is(err, middleware.ErrNoBody) {
			msg = text(r, "api_errors.body_required", "The request needs a JSON body.")
		}
		FailCode(w, r, http.StatusBadRequest, msg, "invalid_body")
		return false
	}
	return true
}

// Page is a part of a list: the items, how many there are in all, and the
// limit and offset that picked them. Every list of the API answers with it
// (decision P4).
type Page[T any] struct {
	Items  []T `json:"items"`
	Total  int `json:"total"`
	Limit  int `json:"limit"`
	Offset int `json:"offset"`
}

// MarshalJSON writes Page with "items":[] for a page without items, never
// null.
func (p Page[T]) MarshalJSON() ([]byte, error) {
	items := p.Items
	if items == nil {
		items = []T{}
	}
	return httpx.Marshal(struct {
		Items  []T `json:"items"`
		Total  int `json:"total"`
		Limit  int `json:"limit"`
		Offset int `json:"offset"`
	}{items, p.Total, p.Limit, p.Offset})
}

// PageParams reads ?limit= and ?offset=: limit from 1 to max, def when it
// is missing; offset from 0. A value that is no number in range answers
// 400 with the code invalid_page and ok false.
func PageParams(w http.ResponseWriter, r *http.Request, def, max int) (limit, offset int, ok bool) {
	q := r.URL.Query()
	limit, offset = def, 0
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > max {
			FailCode(w, r, http.StatusBadRequest, text(r, "api_errors.invalid_page", "limit and offset must be whole numbers in range."), "invalid_page")
			return 0, 0, false
		}
		limit = n
	}
	if v := q.Get("offset"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			FailCode(w, r, http.StatusBadRequest, text(r, "api_errors.invalid_page", "limit and offset must be whole numbers in range."), "invalid_page")
			return 0, 0, false
		}
		offset = n
	}
	return limit, offset, true
}

// maxWholePage is the largest limit a WholePage takes.
const maxWholePage = 1000

// WholePage answers the part of all that the request's limit and offset
// pick, for a list the server has whole anyway. Without a limit the answer
// is everything from the offset on.
func WholePage[T any](w http.ResponseWriter, r *http.Request, all []T) {
	limit, offset, ok := PageParams(w, r, len(all), maxWholePage)
	if !ok {
		return
	}
	start := min(offset, len(all))
	end := start + min(limit, len(all)-start)
	OK(w, r, Page[T]{Items: all[start:end], Total: len(all), Limit: limit, Offset: offset})
}

// JSONBytes answers with a body that is JSON already, with the rules of
// JSON.
func JSONBytes(w http.ResponseWriter, r *http.Request, status int, body []byte) {
	httpx.WriteJSONBytes(w, r, status, body)
}

// BindOptional is Bind for a route whose body may be left out: no body
// leaves v as it is.
func BindOptional(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := middleware.Bind(r, v); err != nil && !errors.Is(err, middleware.ErrNoBody) {
		FailCode(w, r, http.StatusBadRequest, text(r, "api_errors.invalid_body", "The request body does not have the expected fields."), "invalid_body")
		return false
	}
	return true
}
