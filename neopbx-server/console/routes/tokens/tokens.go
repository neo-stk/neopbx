// Package tokens holds the routes of API tokens and of the audit log.
package tokens

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/admintoken"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/securitymail"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

type handlers struct {
	d *kit.Deps
	a *authn.Service
}

// Register adds the group's routes.
func Register(d *kit.Deps, a *authn.Service) {
	h := &handlers{d: d, a: a}
	// Listing and revoking one's own tokens needs no permission: an
	// account that lost token.create can still end the tokens it made.
	// A token sees and ends only itself without token.create, and so does
	// "sign in as" (mayHandleOwn)
	d.Router.Get("/api/tokens", h.list, d.RequireAuth)
	d.Router.Get("/api/tokens/current", h.current, d.RequireAuth)
	d.Router.Post("/api/tokens", h.create, d.RequirePermission("token.create"), a.SessionOnly)
	d.Router.Delete("/api/tokens/{id}", h.revoke, d.RequireAuth)
	d.Router.Get("/api/audit-log", h.audit, d.RequirePermission("audit.view"))
}

// mayHandleOwn reports whether the request may list and revoke every
// token of its account, not just the one it is signed with: a browser
// session or the phone app of the person themselves, or a token that
// carries token.create. "Sign in as" needs token.create in the viewed
// account too, the rule from before #89: the admin may not reach the
// person's tokens through it unless the person could make tokens (#118).
func mayHandleOwn(p *authn.Principal) bool {
	if p.Token == nil && p.Impersonator == nil {
		return true
	}
	return p.Grants.Has("token.create")
}

// list lists the person's own tokens; with ?all=1 (or true) and
// token.manage, everyone's. A token without token.create lists only
// itself (#118).
func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 200)
	if !ok {
		return
	}
	p := authn.From(r)
	g := p.Grants
	account := g.AccountID
	if all := r.URL.Query().Get("all"); all == "1" || all == "true" {
		if !g.HasSystem("token.manage") {
			routeutil.Forbidden(w, r)
			return
		}
		account = 0
	} else if !mayHandleOwn(p) {
		if p.Token == nil {
			routeutil.Forbidden(w, r)
			return
		}
		h.listSelf(w, r, p.Token.ID, limit, offset)
		return
	}
	items, total, err := h.a.Tokens().List(r.Context(), account, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "tokens", err)
		return
	}
	kit.OK(w, r, kit.Page[admintoken.Token]{Items: items, Total: total, Limit: limit, Offset: offset})
}

// listSelf answers a page that holds only the request's own token.
func (h *handlers) listSelf(w http.ResponseWriter, r *http.Request, id string, limit, offset int) {
	t, found, err := h.a.Tokens().Get(r.Context(), id)
	if err != nil {
		routeutil.Internal(w, r, "tokens", err)
		return
	}
	items := []admintoken.Token{}
	total := 0
	if found {
		total = 1
		if offset == 0 {
			items = append(items, t)
		}
	}
	kit.OK(w, r, kit.Page[admintoken.Token]{Items: items, Total: total, Limit: limit, Offset: offset})
}

// currentAnswer describes the token a request is signed with.
type currentAnswer struct {
	APIToken admintoken.Token `json:"api_token"`
	Account  routeutil.User   `json:"account"`
	// Permissions are what the request may use now: the account's
	// permissions, cut to the token's set and the panel access.
	Permissions []string `json:"permissions"`
}

// current answers the token the request is signed with, the account it
// acts as and what it may do now. A browser session has no token: 404.
func (h *handlers) current(w http.ResponseWriter, r *http.Request) {
	p := authn.From(r)
	if p.Token == nil {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.no_token", "no_token")
		return
	}
	ctx := r.Context()
	u, err := routeutil.UserOf(ctx, r, h.d.Store, p.Account)
	if err != nil {
		routeutil.Internal(w, r, "account", err)
		return
	}
	perms := p.Grants.Permissions()
	if perms == nil {
		perms = []string{}
	}
	kit.OK(w, r, currentAnswer{APIToken: *p.Token, Account: u, Permissions: perms})
}

type created struct {
	Token string           `json:"token"`
	Item  admintoken.Token `json:"item"`
}

func (h *handlers) create(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name        string      `json:"name"`
		Full        bool        `json:"full"`
		Permissions []string    `json:"permissions"`
		ReadOnly    bool        `json:"read_only"`
		ExpiresAt   *httpx.Time `json:"expires_at"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	p := authn.From(r)
	var expires time.Time
	if in.ExpiresAt != nil {
		expires = in.ExpiresAt.Time
	}
	ctx := r.Context()
	full, tok, err := h.a.Tokens().Create(ctx, admintoken.New{
		AccountID: p.Account.ID, Name: in.Name, Full: in.Full, Permissions: in.Permissions,
		ReadOnly: in.ReadOnly, ExpiresAt: expires, Holds: p.Grants.Permissions(),
	})
	switch {
	case errors.Is(err, admintoken.ErrName):
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.token_name_invalid", "token_name_invalid")
		return
	case errors.Is(err, admintoken.ErrNameLink):
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.name_has_link", "name_has_link")
		return
	case errors.Is(err, admintoken.ErrExpiry):
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.token_expiry_invalid", "token_expiry_invalid")
		return
	case errors.Is(err, admintoken.ErrTooMany):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.token_too_many", "token_too_many")
		return
	case errors.Is(err, admintoken.ErrPermission):
		routeutil.Fail(w, r, http.StatusForbidden, "api_errors.token_permission", "permission_denied")
		return
	case errors.Is(err, admintoken.ErrNoPerms):
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.token_no_permissions", "token_no_permissions")
		return
	case err != nil:
		routeutil.Internal(w, r, "token", err)
		return
	}
	_ = auditlog.Write(ctx, h.d.Store, authn.Actor(r), auditlog.Entry{Action: "token.created", TargetType: "token", TargetID: tok.ID,
		Details: map[string]any{"name": tok.Name, "full": tok.Full, "read_only": tok.ReadOnly, "permissions": tok.Permissions}})
	sender := securitymail.New(h.d)
	if _, err := sender.Queue(ctx, h.d.Store, securitymail.Notice{Kind: securitymail.KindTokenCreated, Account: p.Account, Name: tok.Name,
		BaseURL: h.a.MailURL(ctx), At: h.a.Now()}); err != nil {
		logging.Logf("api", "WARN: queue the token notice: %v", err)
	}
	sender.Wake()
	kit.Created(w, r, created{Token: full, Item: tok})
}

// revoke ends a token: one's own, or anyone's with token.manage. An API
// token may always revoke itself, even a read-only one; another token of
// its account only when it carries token.create, so a token given to one
// script cannot cut off the others. "Sign in as" ends the viewed
// account's tokens only when that account holds token.create (#118).
func (h *handlers) revoke(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")
	t, found, err := h.a.Tokens().Get(ctx, id)
	if err != nil {
		routeutil.Internal(w, r, "token", err)
		return
	}
	p := authn.From(r)
	g := p.Grants
	own := t.UserID == g.AccountID && ((p.Token != nil && p.Token.ID == t.ID) || mayHandleOwn(p))
	if !found || (!own && !g.HasSystem("token.manage")) {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.token_not_found", "token_not_found")
		return
	}
	if err := h.a.Tokens().Revoke(ctx, id); err != nil {
		if errors.Is(err, admintoken.ErrNotFound) {
			routeutil.Fail(w, r, http.StatusNotFound, "api_errors.token_not_found", "token_not_found")
			return
		}
		routeutil.Internal(w, r, "revoke", err)
		return
	}
	_ = auditlog.Write(ctx, h.d.Store, authn.Actor(r), auditlog.Entry{Action: "token.revoked", TargetType: "token", TargetID: id,
		Details: map[string]any{"account_id": routeutil.IDText(t.UserID)}})
	kit.OK(w, r, nil)
}

// audit lists the audit log: everything with audit.view from a system
// role, else the entries of the departments audit.view reaches.
func (h *handlers) audit(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	q := r.URL.Query()
	f := auditlog.Filter{Action: strings.TrimSpace(q.Get("action")), TargetType: q.Get("target_type"), TargetID: q.Get("target_id")}
	if v := q.Get("actor_id"); v != "" {
		id, ok := routeutil.ParseID(v)
		if !ok {
			routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.filter_invalid", "filter_invalid")
			return
		}
		f.ActorID = id
	}
	for _, t := range []struct {
		name string
		dst  *time.Time
	}{{"from", &f.From}, {"to", &f.To}} {
		if v := q.Get(t.name); v != "" {
			at, err := time.Parse(time.RFC3339Nano, v)
			if err != nil {
				routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.filter_invalid", "filter_invalid")
				return
			}
			*t.dst = at
		}
	}
	scope := authn.Grants(r).Scope("audit.view")
	if !scope.All {
		f.ScopeSQL, f.ScopeArgs = scope.SQL("department_id")
	}
	items, total, err := auditlog.List(r.Context(), h.d.Store, f, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "audit", err)
		return
	}
	for i := range items {
		items[i] = auditlog.ForViewer(items[i], scope.All)
	}
	kit.OK(w, r, kit.Page[auditlog.Row]{Items: items, Total: total, Limit: limit, Offset: offset})
}
