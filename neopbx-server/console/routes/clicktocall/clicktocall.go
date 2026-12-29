// Package clicktocall holds the routes of the browser extension: its
// pairing with the server (package clicktocall), and the three routes
// its token reaches: who it calls as, the last calls, and placing a call
// from the account's own extension. docs/apps.md describes them.
//
// The pairing routes the extension calls take no sign-in. The extension
// sends its poll secret as a bearer value instead; it is no API token, so
// it signs nobody in, and a request with a bearer value and without a
// session cookie passes the CSRF gate.
package clicktocall

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	ctc "github.com/neodeskapp/neopbx/neopbx-server/clicktocall"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/admintoken"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/housekeeping"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/limits"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

type handlers struct {
	d *kit.Deps
	s *ctc.Store
}

// Register adds the group's routes. now nil is the clock of the server's
// token store.
func Register(d *kit.Deps, a *authn.Service, now func() time.Time) {
	if d.Store == nil || a == nil {
		return
	}
	if now == nil {
		// The token store's clock: a token's end is reckoned and checked on
		// one clock
		now = a.Tokens().Now
	}
	h := &handlers{d: d, s: ctc.NewStore(d.Store, a.Tokens(), now)}
	ip := func(r *http.Request) string { return limits.AddressKey(kit.ClientIP(r)) }
	account := func(r *http.Request) string {
		if p := authn.From(r); p != nil {
			return routeutil.IDText(p.Account.ID)
		}
		return ip(r)
	}
	// Starting a pairing and typing a code count like sign-in attempts:
	// NEOPBX_RATE_LIMIT_LOGIN per address (starts) and per person (codes)
	// in 15 minutes, so a code cannot be guessed. Polls count against the
	// API limit of every request without a sign-in.
	attempts := int64(10)
	if d.Config != nil && d.Config.RateLimitLogin > 0 {
		attempts = int64(d.Config.RateLimitLogin)
	}
	window := (15 * time.Minute).Milliseconds()
	starts := limits.New(limits.Config{Name: "click_to_call_start", WindowMs: window, Max: attempts, Key: ip, Now: now})
	codes := limits.New(limits.Config{Name: "click_to_call_code", WindowMs: window, Max: 2 * attempts, Key: account, Now: now})

	d.Router.Post("/api/clicktocall/pairings", h.start, starts.Middleware)
	d.Router.Post("/api/clicktocall/pairings/{id}/token", h.poll)
	d.Router.Post("/api/clicktocall/pairings/check", h.check, d.RequireAuth, a.SessionOnly, codes.Middleware)
	d.Router.Post("/api/clicktocall/pairings/approve", h.approve, d.RequireAuth, a.SessionOnly, codes.Middleware)
	d.Router.Post("/api/clicktocall/pairings/deny", h.deny, d.RequireAuth, a.SessionOnly, codes.Middleware)
	// A person's own extension needs no permission (as POST /api/calls)
	d.Router.Get("/api/clicktocall/me", h.me, d.RequireAuth)
	d.Router.Get("/api/clicktocall/calls", h.calls, d.RequireAuth)
	d.Router.Post("/api/clicktocall/call", h.call, d.RequireAuth)

	if d.Housekeeping != nil {
		d.Housekeeping.Add(housekeeping.Rule{Name: "click to call pairings", Table: "click_to_call_pairings", Column: "expires_at",
			Keep: func(context.Context) time.Duration { return 24 * time.Hour }})
	}
}

// secretOf is the poll secret the extension sends as a bearer value.
func secretOf(r *http.Request) string {
	scheme, value, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "bearer") {
		return ""
	}
	return strings.TrimSpace(value)
}

func fail(w http.ResponseWriter, r *http.Request, where string, err error) {
	switch {
	case errors.Is(err, ctc.ErrSecret):
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.pairing_secret_invalid", "pairing_secret_invalid")
	case errors.Is(err, ctc.ErrClientName):
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.pairing_client_name_invalid", "pairing_client_name_invalid")
	case errors.Is(err, ctc.ErrCode):
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.pairing_code_invalid", "pairing_code_invalid")
	case errors.Is(err, ctc.ErrNotFound), errors.Is(err, ctc.ErrUnknown):
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.pairing_not_found", "pairing_not_found")
	default:
		routeutil.Internal(w, r, where, err)
	}
}

type startAnswer struct {
	ID               string     `json:"id"`
	Code             string     `json:"code"`
	VerificationPath string     `json:"verification_path"`
	ExpiresAt        httpx.Time `json:"expires_at"`
	IntervalSeconds  int        `json:"interval_seconds"`
}

func (h *handlers) start(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ClientName string `json:"client_name"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	st, err := h.s.Start(r.Context(), secretOf(r), in.ClientName, kit.ClientIP(r))
	if err != nil {
		fail(w, r, "start", err)
		return
	}
	kit.Created(w, r, startAnswer{ID: st.Pairing.ID, Code: st.Code, VerificationPath: ctc.VerificationPath,
		ExpiresAt: st.Pairing.ExpiresAt, IntervalSeconds: ctc.PollInterval})
}

type pairedAccount struct {
	Username string `json:"username"`
	Name     string `json:"name"`
}

type pollAnswer struct {
	Status string `json:"status"`
	// Token is there once, in the answer whose status is delivered.
	Token     *string        `json:"token"`
	TokenID   *string        `json:"token_id"`
	ExpiresAt *httpx.Time    `json:"expires_at"`
	Account   *pairedAccount `json:"account"`
}

func (h *handlers) poll(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	res, err := h.s.Poll(ctx, r.PathValue("id"), secretOf(r))
	if err != nil {
		fail(w, r, "poll", err)
		return
	}
	ans := pollAnswer{Status: res.Status}
	if res.Status == ctc.StatusDelivered {
		a, found, err := authn.GetAccount(ctx, h.d.Store, res.Pairing.AccountID)
		if err != nil || !found {
			routeutil.Internal(w, r, "account", errors.Join(err, errors.New("the account went away")))
			return
		}
		ans.Token, ans.TokenID, ans.ExpiresAt = &res.Token, &res.TokenInfo.ID, res.TokenInfo.ExpiresAt
		ans.Account = &pairedAccount{Username: a.Username, Name: displayName(a)}
		err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
			return auditlog.Write(ctx, tx, auditlog.Actor{ID: a.ID, Name: a.Username, Via: auditlog.ViaSystem, IP: kit.ClientIP(r)},
				auditlog.Entry{Action: "clicktocall.token_issued", TargetType: "token", TargetID: res.TokenInfo.ID,
					Details: map[string]any{"pairing_id": res.Pairing.ID, "client": res.Pairing.ClientName}})
		})
		if err != nil {
			routeutil.Internal(w, r, "audit", err)
			return
		}
	}
	kit.OK(w, r, ans)
}

func displayName(a authn.Account) string {
	if n := strings.TrimSpace(a.FirstName + " " + a.LastName); n != "" {
		return n
	}
	return a.Username
}

type codeBody struct {
	Code string `json:"code"`
}

func (h *handlers) check(w http.ResponseWriter, r *http.Request) {
	var in codeBody
	if !kit.Bind(w, r, &in) {
		return
	}
	p, err := h.s.Find(r.Context(), in.Code)
	if err != nil {
		fail(w, r, "check", err)
		return
	}
	kit.OK(w, r, p)
}

func (h *handlers) approve(w http.ResponseWriter, r *http.Request) { h.decide(w, r, true) }
func (h *handlers) deny(w http.ResponseWriter, r *http.Request)    { h.decide(w, r, false) }

// decide approves or denies the pairing of a code for the signed-in
// account. Approving needs an extension: the token calls from it.
func (h *handlers) decide(w http.ResponseWriter, r *http.Request, approve bool) {
	var in codeBody
	if !kit.Bind(w, r, &in) {
		return
	}
	ctx := r.Context()
	p := authn.From(r)
	x, hasExt, err := calling.ExtensionOfAccount(ctx, h.d.Store, p.Account.ID)
	if err != nil {
		routeutil.Internal(w, r, "extension", err)
		return
	}
	if approve && !hasExt {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.no_extension", "no_extension")
		return
	}
	var out ctc.Pairing
	err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		var err error
		if out, err = h.s.Decide(ctx, tx, in.Code, p.Account.ID, approve); err != nil {
			return err
		}
		e := auditlog.Entry{Action: "clicktocall.pairing_denied", TargetType: "click_to_call_pairing", TargetID: out.ID,
			Details: map[string]any{"client": out.ClientName, "client_ip": out.ClientIP}}
		if approve {
			e = auditlog.Entry{Action: "clicktocall.pairing_approved", TargetType: "click_to_call_pairing", TargetID: out.ID,
				DepartmentID: x.DepartmentID, Details: map[string]any{"client": out.ClientName, "client_ip": out.ClientIP, "extension": x.Number}}
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), e)
	})
	if err != nil {
		fail(w, r, "decide", err)
		return
	}
	kit.OK(w, r, out)
}

type extensionView struct {
	ID     string `json:"id"`
	Number string `json:"number"`
	Name   string `json:"name"`
}

type deviceView struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Enabled    bool   `json:"enabled"`
	Registered bool   `json:"registered"`
}

type meAnswer struct {
	Account   pairedAccount  `json:"account"`
	Extension *extensionView `json:"extension"`
	Devices   []deviceView   `json:"devices"`
	// Calling: the server drives Asterisk, so calls can be placed.
	Calling bool `json:"calling"`
}

func (h *handlers) me(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p := authn.From(r)
	ans := meAnswer{Account: pairedAccount{Username: p.Account.Username, Name: displayName(p.Account)},
		Devices: []deviceView{}, Calling: h.d.PBX != nil}
	x, found, err := ownExtension(r, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "extension", err)
		return
	}
	if !found && refuseScopedToken(w, r) {
		return
	}
	if found {
		ans.Extension = &extensionView{ID: routeutil.IDText(x.ID), Number: x.Number, Name: x.Name}
		if ans.Devices, err = h.devices(ctx, x.ID); err != nil {
			routeutil.Internal(w, r, "devices", err)
			return
		}
	}
	kit.OK(w, r, ans)
}

// devices lists the extension's devices with their registration.
func (h *handlers) devices(ctx context.Context, extension int64) ([]deviceView, error) {
	rows, err := h.d.Store.Query(ctx, `SELECT id, name, kind, enabled FROM devices WHERE extension_id = ? ORDER BY id`, extension)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []deviceView{}
	for rows.Next() {
		var id int64
		var v deviceView
		var enabled int
		if err := rows.Scan(&id, &v.Name, &v.Kind, &enabled); err != nil {
			return nil, err
		}
		v.ID, v.Enabled = routeutil.IDText(id), enabled == 1
		v.Registered = v.Enabled && h.d.Live.Registered(v.ID)
		out = append(out, v)
	}
	return out, rows.Err()
}

// recentCall is one call of the extension as the extension's popup
// lists it: the other party from the extension's side.
type recentCall struct {
	ID        string     `json:"id"`
	Direction string     `json:"direction"`
	Number    string     `json:"number"`
	Name      string     `json:"name"`
	Outcome   string     `json:"outcome"`
	StartedAt httpx.Time `json:"started_at"`
	TalkMS    int64      `json:"talk_ms"`
}

func (h *handlers) calls(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 10, 50)
	if !ok {
		return
	}
	ctx := r.Context()
	x, found, err := ownExtension(r, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "extension", err)
		return
	}
	out := kit.Page[recentCall]{Items: []recentCall{}, Limit: limit, Offset: offset}
	if !found {
		kit.OK(w, r, out)
		return
	}
	// Only the person's own calls, whatever else the account may see
	own, err := calling.OwnOf(ctx, h.d.Store, *x.AccountID)
	if err != nil {
		routeutil.Internal(w, r, "own calls", err)
		return
	}
	items, total, err := calling.ListCalls(ctx, h.d.Store, nothing, calling.CallFilter{Own: own}, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "calls", err)
		return
	}
	for _, c := range items {
		rc := recentCall{ID: c.ID, Direction: "incoming", Number: c.FromNumber, Name: c.FromName, Outcome: c.Outcome,
			StartedAt: c.StartedAt, TalkMS: c.TalkMS}
		if c.OwnExtensionID != "" && c.FromExtensionID == c.OwnExtensionID {
			rc.Direction, rc.Number, rc.Name = "outgoing", c.ToNumber, c.ToName
		}
		out.Items = append(out.Items, rc)
	}
	out.Total = total
	kit.OK(w, r, out)
}

// nothing is the scope of no department: the calls route lists only the
// extension's own calls through CallFilter.Own.
var nothing = access.Scope{}

// dialable is a number as the extension sends it after cleaning: digits,
// * and #, with a plus in front or right after a code that hides the
// caller's number ("#31#+49112", France's "3651+3317"), which the number
// plans take for an emergency number too (numbering.PlusPrefixes).
var dialable = sync.OnceValue(func() *regexp.Regexp {
	alt := []string{`\+`}
	for _, p := range numbering.PlusPrefixes() {
		alt = append(alt, regexp.QuoteMeta(p)+`\+`)
	}
	return regexp.MustCompile(`^(?:` + strings.Join(alt, "|") + `)?[0-9*#]{1,32}$`)
})

// DialCode reports whether a cleaned number is a dial code rather than a
// phone number: it begins with * or #, after the code that hides or shows
// the caller's number if it starts with one ("#31#+49112" and "112#" are
// numbers, "*32*7", "*63" and "#31#*30" dial codes). Tones after the
// number may hold * and # ("030 23125 100,,1234#"). Click to call places
// phone numbers only, so a link or a token never runs a dial code (P147a,
// P152); an emergency number is placed before this is asked.
func DialCode(number string) bool {
	rest := number
	for _, p := range numbering.PlusPrefixes() {
		if r, ok := strings.CutPrefix(number, p); ok && r != "" {
			rest = r
			break
		}
	}
	return strings.HasPrefix(rest, "*") || strings.HasPrefix(rest, "#")
}

// CleanNumber takes away what people write numbers with (spaces,
// dashes, dots, slashes, parentheses, and the typographic dashes and
// spaces of numbering.TypographicSeparators, first, as the engine drops
// them before it finds the end of the number), a tel: in front and URI parameters
// after a semicolon, and keeps tones after the number as commas and digits
// ("tel:+49 30 23125 100;ext=5" gives "+493023125100", "030 23125 100,,5"
// gives "03023125100,,5"), as the engine reads them
// (numbering.SplitDialled). A # at the end stays: it can belong to a dial
// code. "" when what is left is no number to dial.
func CleanNumber(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 4 && strings.EqualFold(s[:4], "tel:") {
		s = s[4:]
	}
	for _, sep := range numbering.TypographicSeparators {
		s = strings.ReplaceAll(s, sep, "")
	}
	_, tones, ok := numbering.SplitDialled(s)
	if !ok {
		return ""
	}
	if i := numbering.NumberEnd(s); i >= 0 {
		s = s[:i]
	}
	s = strings.Map(func(r rune) rune {
		switch r {
		case ' ', '-', '.', '/', '(', ')', ' ':
			return -1
		}
		return r
	}, s)
	if !dialable().MatchString(s) {
		return ""
	}
	return s + tones
}

type callStarted struct {
	ID string `json:"id"`
}

// call places a call from the account's own extension: its devices ring
// (or the one named), and once one answers it dials the number.
func (h *handlers) call(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Number   string `json:"number"`
		DeviceID string `json:"device_id"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	number := CleanNumber(in.Number)
	if number == "" {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.dial_number_invalid", "dial_number_invalid")
		return
	}
	ctx := r.Context()
	// Whatever the caller's plan and outside lines read as an emergency
	// number is placed as one, before any other check can refuse it
	// (P152): "*9112" with an outside line *9 is 112, not a dial code. It is
	// read from memory, as the engine does, and waits for no database (#2937).
	if p := authn.From(r); actsForSelf(p) && h.d.Calling != nil {
		if x, ok := h.d.Calling.Directory().OwnEmergency(ctx, p.Account.ID, number); ok {
			if id, ok := h.place(w, r, x.ID, in.DeviceID, number); ok {
				dept, _ := routeutil.ParseID(x.DepartmentID)
				routeutil.AuditBeside(r, h.d, "call.started", id, func(ctx context.Context, tx *store.Tx) error {
					return auditlog.Write(ctx, tx, authn.Actor(r), started(ctx, tx, id, dept, x.Number, number))
				})
				kit.Created(w, r, callStarted{ID: id})
			}
			return
		}
	}
	x, found, err := ownExtension(r, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "extension", err)
		return
	}
	if !found {
		if !refuseScopedToken(w, r) {
			routeutil.Fail(w, r, http.StatusConflict, "api_errors.no_extension", "no_extension")
		}
		return
	}
	var dir *calling.Directory
	if h.d.Calling != nil {
		dir = h.d.Calling.Directory()
	}
	if routeutil.RefuseCallAs(w, r, dir, routeutil.IDText(x.ID), routeutil.IDText(x.DepartmentID), number) {
		return
	}
	if DialCode(number) && !h.emergencyNumber(ctx, x, number) {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.click_to_call_dial_code", "click_to_call_dial_code")
		return
	}
	if in.DeviceID != "" {
		id, ok := routeutil.ParseID(in.DeviceID)
		var ext int64
		if ok {
			err = h.d.Store.QueryRow(ctx, `SELECT extension_id FROM devices WHERE id = ?`, id).Scan(&ext)
		}
		if !ok || errors.Is(err, sql.ErrNoRows) || ext != x.ID {
			routeutil.Fail(w, r, http.StatusNotFound, "api_errors.device_not_found", "device_not_found")
			return
		}
		if err != nil {
			routeutil.Internal(w, r, "device", err)
			return
		}
	}
	id, ok := h.place(w, r, routeutil.IDText(x.ID), in.DeviceID, number)
	if !ok {
		return
	}
	err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		return auditlog.Write(ctx, tx, authn.Actor(r), started(ctx, tx, id, x.DepartmentID, x.Number, number))
	})
	if err != nil {
		routeutil.Internal(w, r, "audit", err)
		return
	}
	kit.Created(w, r, callStarted{ID: id})
}

// emergencyNumber reports whether a number reads as an emergency number from an
// extension the directory does not have as the account's yet. When it cannot say,
// the number counts as one: the call is placed and the engine decides.
func (h *handlers) emergencyNumber(ctx context.Context, x calling.Extension, number string) bool {
	if h.d.Calling == nil {
		return true
	}
	ok, err := h.d.Calling.Directory().EmergencyNumber(ctx, routeutil.IDText(x.ID), routeutil.IDText(x.DepartmentID), number)
	return ok || err != nil
}

// started is the audit entry of a call that was placed.
func started(ctx context.Context, tx *store.Tx, id string, department int64, extension, number string) auditlog.Entry {
	return auditlog.Entry{Action: "call.started", TargetType: "call", TargetID: id, DepartmentID: department,
		Details: calling.AuditNumber(ctx, tx, map[string]any{"extension": extension, "via": "click_to_call"}, number)}
}

// place has the engine ring the extension's devices, or the one named, and dial
// the number from there. ok is false when it answered the request already.
func (h *handlers) place(w http.ResponseWriter, r *http.Request, extension, device, number string) (id string, ok bool) {
	if h.d.PBX == nil {
		kit.FailCode(w, r, http.StatusConflict, kit.T(r, "api_errors.pbx_asterisk_off", nil), "asterisk_off")
		return "", false
	}
	id, err := h.d.PBX.MakeCall(r.Context(), engine.CallRequest{ExtensionID: extension, DeviceID: device, Number: number,
		Own: authn.SignedIn(r), Personal: true, AnswersItself: authn.SignedIn(r) || pairedBrowser(r)})
	switch {
	case errors.Is(err, engine.ErrNoDevice):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.no_device_online", "no_device_online")
	case errors.Is(err, engine.ErrUnknown):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.no_extension", "no_extension")
	case err != nil:
		routeutil.Fail(w, r, http.StatusServiceUnavailable, "api_errors.pbx_asterisk_not_running", "asterisk_unavailable")
	default:
		return id, true
	}
	return "", false
}

// refuseScopedToken answers token_not_for_self to a scoped token (#1051).
// The browser extension's own token holds no permissions either, but it
// calls from the account's extension: when the account has none it is
// told so, as a browser session is.
func refuseScopedToken(w http.ResponseWriter, r *http.Request) bool {
	if pairedBrowser(r) {
		return false
	}
	return routeutil.RefuseTokenNotForSelf(w, r)
}

// pairedBrowser reports whether the token of a browser extension the person
// paired made the request.
func pairedBrowser(r *http.Request) bool {
	p := authn.From(r)
	return p != nil && p.Token != nil && p.Token.Purpose == admintoken.PurposeClickToCall
}

// ownExtension is the account's extension for the routes of the paired
// browser: the click-to-call token calls from it, and so do a browser
// session, the phone app and a full token. A scoped token has no own
// extension here, as everywhere else (#354).
func ownExtension(r *http.Request, q store.Querier) (calling.Extension, bool, error) {
	p := authn.From(r)
	if !actsForSelf(p) {
		return calling.Extension{}, false, nil
	}
	return calling.ExtensionOfAccount(r.Context(), q, p.Account.ID)
}

func actsForSelf(p *authn.Principal) bool {
	return p != nil && (p.Token != nil && p.Token.Purpose == admintoken.PurposeClickToCall || p.Grants.ActsForSelf())
}
