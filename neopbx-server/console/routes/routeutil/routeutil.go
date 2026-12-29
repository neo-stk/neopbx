// Package routeutil holds what the account route groups share: reading
// ids, answering the common errors, and the views of accounts the API
// answers with.
package routeutil

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/passkeys"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// ConsoleAddressAgrees reports whether the saved settings with changes
// (an empty value removes a key) keep the console address and the
// certificate's host name on one host, as the next start demands
// (config.ErrConsoleAddress). When it is false, the change is refused
// with ConsoleAddressRefusal.
func ConsoleAddressAgrees(ctx context.Context, d *kit.Deps, changes map[string]string) (bool, error) {
	if d.Config == nil || d.Store == nil {
		return true, nil
	}
	saved, err := d.Store.AllConfig(ctx)
	if err != nil {
		return false, err
	}
	for k, v := range changes {
		if v == "" {
			delete(saved, k)
		} else {
			saved[k] = v
		}
	}
	return d.Config.CheckConsoleAddress(saved) == nil, nil
}

// ConsoleAddressRefusal answers a change that would put the console
// address and the certificate's host name on two hosts.
func ConsoleAddressRefusal(w http.ResponseWriter, r *http.Request) {
	Fail(w, r, http.StatusConflict, "api_errors.console_address_mismatch", "console_address_mismatch")
}

// RequireMailAddress answers 409 public_url_required and false when no
// console address is set, for a request that would send a link by mail.
// Who may change the setting is told where; anyone else is told to ask an
// administrator.
func RequireMailAddress(w http.ResponseWriter, r *http.Request, publicURL string) bool {
	if publicURL != "" {
		return true
	}
	Fail(w, r, http.StatusConflict, mailAddressKey(r), "public_url_required")
	return false
}

// MailAddressWarning is RequireMailAddress's refusal as the warning of an
// import's check.
func MailAddressWarning(r *http.Request) ImportWarning {
	return ImportWarning{Code: "public_url_required", Error: kit.T(r, mailAddressKey(r), nil)}
}

func mailAddressKey(r *http.Request) string {
	if g := authn.Grants(r); g != nil && g.Has("server.config") {
		return "api_errors.public_url_required"
	}
	return "api_errors.public_url_required_ask"
}

// ID reads a path value as an id: digits, more than 0. A bad one answers
// 404 with notFound's code and ok is false.
func ID(w http.ResponseWriter, r *http.Request, name, notFoundKey, code string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil || id <= 0 {
		Fail(w, r, http.StatusNotFound, notFoundKey, code)
		return 0, false
	}
	return id, true
}

// Fail answers an error with the text of key.
func Fail(w http.ResponseWriter, r *http.Request, status int, key, code string) {
	kit.FailCode(w, r, status, kit.T(r, key, nil), code)
}

// Internal logs err and answers 500. A write refused for want of the
// sign-in settings' proof is no server error: it answers as Refused, and
// ErrChangedMeanwhile answers 412 changed_meanwhile.
func Internal(w http.ResponseWriter, r *http.Request, where string, err error) {
	if errors.Is(err, signinproof.ErrNoProof) {
		Refused(w, r)
		return
	}
	if errors.Is(err, ErrChangedMeanwhile) {
		Fail(w, r, http.StatusPreconditionFailed, "api_errors.changed_meanwhile", "changed_meanwhile")
		return
	}
	logging.Logf("api", "ERROR: %s %s: %s: %v", r.Method, r.URL.Path, where, err)
	kit.FailCode(w, r, http.StatusInternalServerError, kit.T(r, "api_errors.internal", nil), "internal")
}

// Refused answers a write that its writer refused for want of the sign-in
// settings' proof (decision P151e), by who asked: an API token is told
// that tokens may not change sign-in settings or accounts with a system
// role, "sign in as" that it cannot, a browser session that it needs the
// step-up.
func Refused(w http.ResponseWriter, r *http.Request) {
	p := authn.From(r)
	switch {
	case p != nil && p.Token != nil:
		Fail(w, r, http.StatusForbidden, "api_errors.token_sign_in_settings_off", "token_sign_in_settings_off")
	case p != nil && p.Impersonator != nil:
		Fail(w, r, http.StatusForbidden, "api_errors.not_while_impersonating", "not_while_impersonating")
	default:
		Fail(w, r, http.StatusForbidden, "api_errors.step_up_required", "step_up_required")
	}
}

// AuditAfter writes the audit entry of an action that already happened
// outside the database (a call held, a webhook sent), in a transaction of
// its own. The action stands, so a failed write does not change the
// answer; it goes to the server's log with the action and its target, so
// a missing entry can be found.
func AuditAfter(r *http.Request, d *kit.Deps, action, target string, write func(tx *store.Tx) error) {
	if err := d.Store.InTx(r.Context(), write); err != nil {
		logging.Logf("api", "ERROR: %s %s: audit %s for %s: %v", r.Method, r.URL.Path, action, target, err)
	}
}

// auditWait is how long an answer waits for AuditBeside.
const auditWait = time.Second

// AuditBeside is AuditAfter for an action whose answer must not wait for the
// database, an emergency call: the entry is written beside the answer when that
// takes longer than auditWait, also once the request is over.
func AuditBeside(r *http.Request, d *kit.Deps, action, target string, write func(ctx context.Context, tx *store.Tx) error) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Minute)
		defer cancel()
		AuditAfter(r.WithContext(ctx), d, action, target, func(tx *store.Tx) error { return write(ctx, tx) })
	}()
	select {
	case <-done:
	case <-time.After(auditWait):
	}
}

// Forbidden answers 403 permission_denied for a record the permission
// does not reach, and names the permission; "" when no single one would do.
func Forbidden(w http.ResponseWriter, r *http.Request, permission string) {
	if permission == "" {
		Fail(w, r, http.StatusForbidden, "api_errors.not_allowed_here", "permission_denied")
		return
	}
	kit.FailCode(w, r, http.StatusForbidden, kit.T(r, "api_errors.not_allowed_here_named", kit.Vars{"permission": permission}), "permission_denied")
}

// ForbiddenServer is Forbidden for what belongs to the whole server: the
// permission must reach every department.
func ForbiddenServer(w http.ResponseWriter, r *http.Request, permission string) {
	kit.FailCode(w, r, http.StatusForbidden, kit.T(r, "api_errors.not_allowed_server_named", kit.Vars{"permission": permission}), "permission_denied")
}

// BadFilter answers 400 filter_invalid and names the query parameter whose
// value does not read.
func BadFilter(w http.ResponseWriter, r *http.Request, filter string) {
	key := "api_errors.filter_invalid_named"
	switch filter {
	case "from", "to", "since":
		key = "api_errors.filter_invalid_time"
	}
	kit.FailCode(w, r, http.StatusBadRequest, kit.T(r, key, kit.Vars{"filter": filter}), "filter_invalid")
}

// IDText writes an id for the API.
func IDText(id int64) string { return strconv.FormatInt(id, 10) }

// ParseID reads an id from a request body; ok is false for anything but
// digits above 0.
func ParseID(s string) (int64, bool) {
	id, err := strconv.ParseInt(s, 10, 64)
	return id, err == nil && id > 0
}

// TimeOrNil is t as an API time, nil when zero.
func TimeOrNil(t time.Time) *httpx.Time {
	if t.IsZero() {
		return nil
	}
	v := httpx.TimeOf(t)
	return &v
}

// Pointer is t as a pointer, nil when zero.
func Pointer(t httpx.Time) *httpx.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// BaseURL is the console's address for links in mails: the public URL
// when one is set (NEOPBX_PUBLIC_URL or the saved setting), else the
// request's scheme and host as the trusted proxy rules read them.
func BaseURL(r *http.Request, publicURL string) string {
	if publicURL != "" {
		return publicURL
	}
	scheme := "http"
	if kit.Secure(r) {
		scheme = "https"
	}
	return scheme + "://" + kit.Host(r)
}

// PasskeyRP is the relying party of passkeys for the request's page: its
// scheme and host as the trusted proxy rules read them, bound to the
// public URL's host when one is set.
func PasskeyRP(r *http.Request, publicURL string) (passkeys.RP, error) {
	scheme := "http"
	if kit.Secure(r) {
		scheme = "https"
	}
	return passkeys.RelyingParty(scheme+"://"+kit.Host(r), publicURL, "NeoPBX")
}

// ErrChangedMeanwhile is returned from a write transaction when the record
// changed after the copy the request's If-Match names. Internal answers it
// with 412 changed_meanwhile.
var ErrChangedMeanwhile = errors.New("the record changed after the copy the change was made on")

// Unchanged checks a change made on a copy the client loaded earlier: the
// If-Match header carries the updated_at of that copy, as its answer had
// it ("2026-12-05T14:03:05.123Z", with or without quotes). When the record
// changed since, the change answers 412 changed_meanwhile and the client
// loads it again. A request without the header goes through, as before.
//
// Unchanged refuses early, before the request does any work. Two saves
// that arrive together both pass it, so the write transaction checks again
// with StillUnchanged.
func Unchanged(w http.ResponseWriter, r *http.Request, updatedAt httpx.Time) bool {
	if Matches(r, updatedAt) {
		return true
	}
	Fail(w, r, http.StatusPreconditionFailed, "api_errors.changed_meanwhile", "changed_meanwhile")
	return false
}

// Matches reports whether the request's If-Match header names updatedAt,
// or the request has none.
func Matches(r *http.Request, updatedAt httpx.Time) bool {
	version := ""
	if !updatedAt.IsZero() {
		version = httpx.ISOTime(updatedAt.Time)
	}
	return MatchesVersion(r, version)
}

// MatchesVersion is Matches for a record whose version is no time. The
// version "" matches no header.
func MatchesVersion(r *http.Request, version string) bool {
	if !hasIfMatch(r) {
		return true
	}
	h := strings.TrimPrefix(strings.TrimSpace(r.Header.Get("If-Match")), "W/")
	return version != "" && strings.Trim(h, `"`) == version
}

// StillUnchanged repeats Unchanged inside the write transaction, on the
// row with the id in table and its updated_at column. On PostgreSQL the
// row stays locked until the commit, so of two saves on the same copy the
// second waits and then sees the first one's updated_at; SQLite has one
// writer. It returns ErrChangedMeanwhile when the row changed or is gone.
// Call it before the transaction's first write.
func StillUnchanged(ctx context.Context, tx *store.Tx, r *http.Request, table string, id int64) error {
	if !hasIfMatch(r) {
		return nil
	}
	var at httpx.Time
	err := tx.QueryRow(ctx, `SELECT updated_at FROM `+table+` WHERE id = ?`+tx.Pick("", " FOR UPDATE"), id).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrChangedMeanwhile
	}
	if err != nil {
		return err
	}
	if !Matches(r, at) {
		return ErrChangedMeanwhile
	}
	return nil
}

// LockRow holds the row with the id in table until the transaction ends
// (FOR UPDATE on PostgreSQL; SQLite has one writer), for a record whose
// updated_at lives elsewhere: lock, read it through the transaction, and
// compare with Matches.
func LockRow(ctx context.Context, tx *store.Tx, table string, id int64) error {
	var got int64
	err := tx.QueryRow(ctx, `SELECT id FROM `+table+` WHERE id = ?`+tx.Pick("", " FOR UPDATE"), id).Scan(&got)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrChangedMeanwhile
	}
	return err
}

func hasIfMatch(r *http.Request) bool {
	h := strings.TrimSpace(r.Header.Get("If-Match"))
	return h != "" && h != "*"
}

// BlockedPage is a page of a list that counts the missed chats of blocked
// addresses apart (widget.BlockedMissed), so the console shows them as one
// row.
type BlockedPage[T any] struct {
	Items  []T `json:"items"`
	Total  int `json:"total"`
	Limit  int `json:"limit"`
	Offset int `json:"offset"`
	// BlockedMissed is how many of them fit the list's other filters,
	// whether the list holds them or not
	BlockedMissed int `json:"blocked_missed"`
}
