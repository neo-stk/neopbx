// Package lookup holds the routes of the lookup providers (docs/lookup.md):
// the providers an admin sets up, their test with a number or an e-mail address, their order,
// the shipped templates, and for every signed-in person the search of the
// providers and making a contact at one.
//
// The providers are settings of the whole server: integration.view reads
// them, integration.edit changes them, and a browser session needs a
// step-up for a change (decisions P26, P43). Secrets are write-only.
// Every change writes an audit entry. Sending a provider the mood scores of
// calls also needs recording.view in its departments (mayChangeScores).
package lookup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/lookup"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

type handlers struct {
	d   *kit.Deps
	a   *authn.Service
	now func() time.Time
}

// Register adds the group's routes.
func Register(d *kit.Deps, a *authn.Service) {
	if d.Store == nil || d.Lookup == nil {
		return
	}
	h := &handlers{d: d, a: a, now: time.Now}
	view, edit := d.RequirePermission("integration.view"), d.RequirePermission("integration.edit")
	d.Router.Get("/api/lookup/templates", h.templates, view)
	d.Router.Get("/api/lookup/providers", h.list, view)
	d.Router.Post("/api/lookup/providers", h.create, edit, a.StepUpForSessions)
	d.Router.Put("/api/lookup/providers/order", h.order, edit, a.StepUpForSessions)
	d.Router.Get("/api/lookup/providers/{id}", h.get, view)
	d.Router.Patch("/api/lookup/providers/{id}", h.update, edit, a.StepUpForSessions)
	d.Router.Delete("/api/lookup/providers/{id}", h.remove, edit, a.StepUpForSessions)
	d.Router.Post("/api/lookup/providers/{id}/test", h.test, edit)
	d.Router.Post("/api/lookup/providers/{id}/sign-in", h.signIn, edit, a.RequireStepUp)
	d.Router.Delete("/api/lookup/providers/{id}/sign-in", h.signOut, edit, a.StepUpForSessions)
	d.Router.Get("/api/lookup/redirect-url", h.redirectURL, view)
	d.Router.Get(CallbackPath+"/{key}", h.callback)
	search := d.RequirePermission("lookup.search")
	d.Router.Get("/api/lookup/search", h.search, search)
	d.Router.Get("/api/lookup/search/providers", h.searchProviders, search)
	d.Router.Post("/api/lookup/providers/{id}/contacts", h.createContact, search)
}

// The refusals of the checks, each with its code and text
// api_errors.<code>.
var problems = []struct {
	err    error
	code   string
	status int
}{
	{lookup.ErrName, "lookup_name_invalid", http.StatusBadRequest},
	{lookup.ErrNameTaken, "lookup_name_taken", http.StatusConflict},
	{lookup.ErrBaseURL, "lookup_url_invalid", http.StatusBadRequest},
	{lookup.ErrAuth, "lookup_auth_invalid", http.StatusBadRequest},
	{lookup.ErrOAuthClient, "lookup_oauth_client_invalid", http.StatusBadRequest},
	{lookup.ErrOAuthURL, "lookup_oauth_url_invalid", http.StatusBadRequest},
	{lookup.ErrOAuthScopes, "lookup_oauth_scopes_invalid", http.StatusBadRequest},
	{lookup.ErrOAuthRevoke, "lookup_oauth_revoke_url_invalid", http.StatusBadRequest},
	{lookup.ErrRedirect, "lookup_oauth_redirect_invalid", http.StatusBadRequest},
	{lookup.ErrNoSignIn, "lookup_no_sign_in", http.StatusConflict},
	{lookup.ErrNetworks, "lookup_networks_invalid", http.StatusBadRequest},
	{lookup.ErrLimits, "lookup_limits_invalid", http.StatusBadRequest},
	{lookup.ErrSearches, "lookup_search_limit_invalid", http.StatusBadRequest},
	{lookup.ErrScoreUnmapped, "lookup_sentiment_unmapped", http.StatusBadRequest},
	{errScoresNotAllowed, "sentiment_send_denied", http.StatusForbidden},
	{lookup.ErrTemplate, "lookup_template_unknown", http.StatusBadRequest},
	{lookup.ErrSecretHost, "lookup_secret_host", http.StatusBadRequest},
	{lookup.ErrDepartments, "lookup_departments_invalid", http.StatusBadRequest},
	{lookup.ErrOrder, "lookup_order_invalid", http.StatusBadRequest},
	{lookup.ErrMethod, "lookup_method_invalid", http.StatusBadRequest},
	{lookup.ErrRequestPath, "lookup_request_path_invalid", http.StatusBadRequest},
	{lookup.ErrHeader, "lookup_header_invalid", http.StatusBadRequest},
	{lookup.ErrBody, "lookup_body_invalid", http.StatusBadRequest},
	{lookup.ErrAnswer, "lookup_answer_invalid", http.StatusBadRequest},
	{lookup.ErrNumberFormats, "lookup_number_formats_invalid", http.StatusBadRequest},
	{lookup.ErrContactMap, "lookup_contact_invalid", http.StatusBadRequest},
	{lookup.ErrFieldMap, "lookup_field_invalid", http.StatusBadRequest},
	{lookup.ErrEmailUnmapped, "lookup_email_unmapped", http.StatusBadRequest},
	{lookup.ErrNoEmailLookup, "lookup_no_email", http.StatusConflict},
	{lookup.ErrAddress, "email_invalid", http.StatusBadRequest},
	{lookup.ErrPlaceholder, "lookup_placeholder_unknown", http.StatusBadRequest},
	{lookup.ErrPath, "lookup_path_invalid", http.StatusBadRequest},
	{lookup.ErrNotFound, "lookup_provider_not_found", http.StatusNotFound},
	{lookup.ErrNoCreate, "lookup_no_create", http.StatusConflict},
}

// fail answers a known refusal, else 500.
func fail(w http.ResponseWriter, r *http.Request, where string, err error) {
	for _, p := range problems {
		if errors.Is(err, p.err) {
			routeutil.Fail(w, r, p.status, "api_errors."+p.code, p.code)
			return
		}
	}
	routeutil.Internal(w, r, where, err)
}

// statusView is what a provider did lately.
type statusView struct {
	LastLookupAt       *httpx.Time `json:"last_lookup_at"`
	LastError          string      `json:"last_error"`
	LastErrorAt        *httpx.Time `json:"last_error_at"`
	LastJournalAt      *httpx.Time `json:"last_journal_at"`
	LastJournalError   string      `json:"last_journal_error"`
	LastJournalErrorAt *httpx.Time `json:"last_journal_error_at"`
}

func ptr(t httpx.Time) *httpx.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// oauthView is the OAuth 2 sign-in of a provider: never a token.
type oauthView struct {
	Grant        string      `json:"grant"`
	ClientID     string      `json:"client_id"`
	AuthorizeURL string      `json:"authorize_url"`
	TokenURL     string      `json:"token_url"`
	Scopes       string      `json:"scopes"`
	ClientAuth   string      `json:"client_auth"`
	Issuer       string      `json:"issuer"`
	RevokeURL    string      `json:"revoke_url"`
	RedirectURL  string      `json:"redirect_url"`
	State        string      `json:"state"`
	SignedInAt   *httpx.Time `json:"signed_in_at"`
	SignedInBy   string      `json:"signed_in_by"`
	Error        string      `json:"error"`
	ErrorAt      *httpx.Time `json:"error_at"`
}

func oauthOf(o *lookup.OAuth, server string) *oauthView {
	if o == nil {
		return nil
	}
	return &oauthView{Grant: o.Grant, ClientID: o.ClientID, AuthorizeURL: o.AuthorizeURL, TokenURL: o.TokenURL, Scopes: o.Scopes,
		ClientAuth: o.ClientAuth, Issuer: o.Issuer, RevokeURL: o.RevokeURL, RedirectURL: callbackURL(server, o.RedirectKey),
		State: o.State(), SignedInAt: ptr(o.SignedInAt), SignedInBy: o.SignedInBy, Error: o.Error, ErrorAt: ptr(o.ErrorAt)}
}

// providerView is a provider as the API answers it: never its secret.
type providerView struct {
	ID              string         `json:"id"`
	Name            string         `json:"name"`
	Template        string         `json:"template"`
	Enabled         bool           `json:"enabled"`
	Position        int            `json:"position"`
	BaseURL         string         `json:"base_url"`
	AuthKind        string         `json:"auth_kind"`
	AuthHeader      string         `json:"auth_header"`
	AuthQuery       string         `json:"auth_query"`
	AuthUsername    string         `json:"auth_username"`
	SecretSet       bool           `json:"secret_set"`
	OAuth           *oauthView     `json:"oauth"`
	AllowedNetworks []string       `json:"allowed_networks"`
	DepartmentIDs   []string       `json:"department_ids"`
	TimeoutMS       int            `json:"timeout_ms"`
	CacheSeconds    int            `json:"cache_seconds"`
	SearchLimit     int            `json:"search_limit"`
	LogCalls        bool           `json:"log_calls"`
	SendSentiment   bool           `json:"send_sentiment"`
	Mapping         lookup.Mapping `json:"mapping"`
	Status          statusView     `json:"status"`
	CreatedAt       httpx.Time     `json:"created_at"`
	UpdatedAt       httpx.Time     `json:"updated_at"`
}

// view is p as the API answers it to a request that reached this server at
// the address server.
func (h *handlers) view(p lookup.Provider, server string) providerView {
	depts := make([]string, 0, len(p.Departments))
	for _, d := range p.Departments {
		depts = append(depts, routeutil.IDText(d))
	}
	st := h.d.Lookup.StatusOf(p.ID)
	return providerView{
		ID: routeutil.IDText(p.ID), Name: p.Name, Template: p.Template, Enabled: p.Enabled, Position: p.Position, BaseURL: p.BaseURL,
		AuthKind: p.AuthKind, AuthHeader: p.AuthHeader, AuthQuery: p.AuthQuery, AuthUsername: p.AuthUsername,
		SecretSet: p.SealedSecret != "", OAuth: oauthOf(p.OAuth, server), AllowedNetworks: p.AllowedNetworks, DepartmentIDs: depts, TimeoutMS: p.TimeoutMS,
		CacheSeconds: p.CacheSeconds, SearchLimit: p.SearchLimit, LogCalls: p.LogCalls, SendSentiment: p.SendSentiment, Mapping: normalized(p.Mapping),
		Status: statusView{
			LastLookupAt: ptr(st.LastLookupAt), LastError: st.LastError, LastErrorAt: ptr(st.LastErrorAt),
			LastJournalAt: ptr(st.LastJournalAt), LastJournalError: st.LastJournalError, LastJournalErrorAt: ptr(st.LastJournalFailAt),
		},
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}
}

// normalized answers empty lists as [] rather than null.
func normalized(m lookup.Mapping) lookup.Mapping {
	fix := func(r *lookup.Request) {
		if r != nil && r.Headers == nil {
			r.Headers = []lookup.Header{}
		}
	}
	if m.NumberFormats == nil {
		m.NumberFormats = []string{}
	}
	fix(&m.Lookup)
	for _, r := range []**lookup.Request{&m.LookupEmail, &m.Search, &m.Create, &m.Journal} {
		if *r != nil {
			c := **r
			fix(&c)
			*r = &c
		}
	}
	if m.Contact.Numbers == nil {
		m.Contact.Numbers = []string{}
	}
	if m.Contact.Fields == nil {
		m.Contact.Fields = []lookup.FieldMap{}
	}
	return m
}

type templateView struct {
	ID         string         `json:"id"`
	AuthKind   string         `json:"auth_kind"`
	AuthHeader string         `json:"auth_header"`
	Mapping    lookup.Mapping `json:"mapping"`
}

func (h *handlers) templates(w http.ResponseWriter, r *http.Request) {
	list := lookup.Templates()
	out := make([]templateView, 0, len(list))
	for _, t := range list {
		out = append(out, templateView{ID: t.ID, AuthKind: t.AuthKind, AuthHeader: t.AuthHeader, Mapping: normalized(t.Mapping)})
	}
	kit.OK(w, r, kit.Page[templateView]{Items: out, Total: len(out), Limit: len(out), Offset: 0})
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 200)
	if !ok {
		return
	}
	list, total, err := lookup.List(r.Context(), h.d.Store, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	server, err := h.serverURL(r)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	out := make([]providerView, 0, len(list))
	for _, p := range list {
		out = append(out, h.view(p, server))
	}
	kit.OK(w, r, kit.Page[providerView]{Items: out, Total: total, Limit: limit, Offset: offset})
}

// provider reads the provider of the path, answering 404 when there is
// none.
func (h *handlers) provider(w http.ResponseWriter, r *http.Request) (lookup.Provider, bool) {
	id, ok := routeutil.ID(w, r, "id", "api_errors.lookup_provider_not_found", "lookup_provider_not_found")
	if !ok {
		return lookup.Provider{}, false
	}
	p, err := lookup.Get(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "provider", err)
		return p, false
	}
	return p, true
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	if p, ok := h.provider(w, r); ok {
		server, err := h.serverURL(r)
		if err != nil {
			routeutil.Internal(w, r, "provider", err)
			return
		}
		kit.OK(w, r, h.view(p, server))
	}
}

// providerInput is the body of a create or a change: every member is
// optional on a change. secret is write-only: left out keeps it, ""
// removes it. A change of the host the secret goes to needs it again.
type providerInput struct {
	Name            *string         `json:"name"`
	Template        *string         `json:"template"`
	Enabled         *bool           `json:"enabled"`
	BaseURL         *string         `json:"base_url"`
	AuthKind        *string         `json:"auth_kind"`
	AuthHeader      *string         `json:"auth_header"`
	AuthQuery       *string         `json:"auth_query"`
	AuthUsername    *string         `json:"auth_username"`
	Secret          *string         `json:"secret"`
	OAuth           *oauthInput     `json:"oauth"`
	AllowedNetworks *[]string       `json:"allowed_networks"`
	DepartmentIDs   *[]string       `json:"department_ids"`
	TimeoutMS       *int            `json:"timeout_ms"`
	CacheSeconds    *int            `json:"cache_seconds"`
	SearchLimit     *int            `json:"search_limit"`
	LogCalls        *bool           `json:"log_calls"`
	SendSentiment   *bool           `json:"send_sentiment"`
	Mapping         *lookup.Mapping `json:"mapping"`
}

// oauthInput is the OAuth 2 part of a create or a change.
type oauthInput struct {
	Grant        *string `json:"grant"`
	ClientID     *string `json:"client_id"`
	AuthorizeURL *string `json:"authorize_url"`
	TokenURL     *string `json:"token_url"`
	Scopes       *string `json:"scopes"`
	ClientAuth   *string `json:"client_auth"`
	Issuer       *string `json:"issuer"`
	RevokeURL    *string `json:"revoke_url"`
	// RedirectKey is one GET /api/lookup/redirect-url made, for a provider
	// that comes to OAuth 2.
	RedirectKey *string `json:"redirect_key"`
}

// apply puts what was sent onto p and names what changed. The audit entry
// names the fields, never the secret's value.
func (h *handlers) apply(in providerInput, p *lookup.Provider) ([]string, error) {
	var changed []string
	str := func(name string, src *string, dst *string) {
		if src != nil && strings.TrimSpace(*src) != *dst {
			*dst = strings.TrimSpace(*src)
			changed = append(changed, name)
		}
	}
	oldURL, oldBase, wasOAuth := p.SecretURL(), p.BaseURL, p.AuthKind == lookup.AuthOAuth2
	str("name", in.Name, &p.Name)
	str("template", in.Template, &p.Template)
	if in.Enabled != nil && *in.Enabled != p.Enabled {
		p.Enabled = *in.Enabled
		changed = append(changed, "enabled")
	}
	str("base_url", in.BaseURL, &p.BaseURL)
	str("auth_kind", in.AuthKind, &p.AuthKind)
	str("auth_header", in.AuthHeader, &p.AuthHeader)
	str("auth_query", in.AuthQuery, &p.AuthQuery)
	str("auth_username", in.AuthUsername, &p.AuthUsername)
	isOAuth := p.AuthKind == lookup.AuthOAuth2
	if !isOAuth {
		p.OAuth = nil
	} else {
		o := lookup.OAuth{Grant: lookup.GrantAuthorizationCode, ClientAuth: lookup.ClientAuthBasic}
		if p.OAuth != nil {
			o = *p.OAuth
		}
		p.OAuth = &o
		if in.OAuth != nil {
			str("oauth.grant", in.OAuth.Grant, &o.Grant)
			str("oauth.client_id", in.OAuth.ClientID, &o.ClientID)
			str("oauth.authorize_url", in.OAuth.AuthorizeURL, &o.AuthorizeURL)
			str("oauth.token_url", in.OAuth.TokenURL, &o.TokenURL)
			str("oauth.client_auth", in.OAuth.ClientAuth, &o.ClientAuth)
			str("oauth.issuer", in.OAuth.Issuer, &o.Issuer)
			str("oauth.revoke_url", in.OAuth.RevokeURL, &o.RevokeURL)
			str("oauth.redirect_key", in.OAuth.RedirectKey, &o.RedirectKey)
			if in.OAuth.Scopes != nil {
				scopes := strings.Join(strings.Fields(*in.OAuth.Scopes), " ")
				str("oauth.scopes", &scopes, &o.Scopes)
			}
		}
	}
	if wasOAuth != isOAuth && p.SealedSecret != "" && in.Secret == nil {
		// A key is no client secret, nor the other way round
		p.SealedSecret = ""
		changed = append(changed, "secret")
	}
	if in.AllowedNetworks != nil {
		p.AllowedNetworks = []string{}
		for _, n := range *in.AllowedNetworks {
			if n = strings.TrimSpace(n); n != "" {
				p.AllowedNetworks = append(p.AllowedNetworks, n)
			}
		}
		changed = append(changed, "allowed_networks")
	}
	if in.DepartmentIDs != nil {
		p.Departments = []int64{}
		for _, s := range *in.DepartmentIDs {
			id, ok := routeutil.ParseID(s)
			if !ok {
				return nil, lookup.ErrDepartments
			}
			p.Departments = append(p.Departments, id)
		}
		changed = append(changed, "department_ids")
	}
	if in.TimeoutMS != nil && *in.TimeoutMS != p.TimeoutMS {
		p.TimeoutMS = *in.TimeoutMS
		changed = append(changed, "timeout_ms")
	}
	if in.CacheSeconds != nil && *in.CacheSeconds != p.CacheSeconds {
		p.CacheSeconds = *in.CacheSeconds
		changed = append(changed, "cache_seconds")
	}
	if in.SearchLimit != nil && *in.SearchLimit != p.SearchLimit {
		p.SearchLimit = *in.SearchLimit
		changed = append(changed, "search_limit")
	}
	if in.LogCalls != nil && *in.LogCalls != p.LogCalls {
		p.LogCalls = *in.LogCalls
		changed = append(changed, "log_calls")
	}
	if in.SendSentiment != nil && *in.SendSentiment != p.SendSentiment {
		p.SendSentiment = *in.SendSentiment
		changed = append(changed, "send_sentiment")
	}
	if in.Mapping != nil {
		p.Mapping = *in.Mapping
		changed = append(changed, "mapping")
	}
	target := p.SecretURL()
	switch {
	case in.Secret != nil && *in.Secret == "":
		p.SealedSecret = ""
		changed = append(changed, "secret")
	case in.Secret != nil:
		if len(*in.Secret) > 4000 || strings.ContainsAny(*in.Secret, "\r\n") {
			return nil, lookup.ErrAuth
		}
		sealed, err := h.d.Lookup.SealSecret(*in.Secret, target)
		if err != nil {
			return nil, err
		}
		p.SealedSecret = sealed
		changed = append(changed, "secret")
	}
	if err := p.Check(); err != nil {
		return nil, err
	}
	// The stored secret was given for the old host, or for https. With
	// OAuth 2 that holds for the provider's address too, which gets the
	// token the secret buys.
	moved := func(from, to string) bool {
		return lookup.Host(to) != lookup.Host(from) || isHTTPS(from) && !isHTTPS(to)
	}
	if in.Secret == nil && p.SealedSecret != "" && (moved(oldURL, target) || moved(oldBase, p.BaseURL)) {
		return nil, lookup.ErrSecretHost
	}
	if p.AuthKind == lookup.AuthNone && p.SealedSecret != "" {
		p.SealedSecret = ""
		changed = append(changed, "secret")
	}
	return changed, nil
}

// errScoresNotAllowed is the refusal of a change that sends the mood scores
// of calls the person may not read (#2844).
var errScoresNotAllowed = errors.New("lookup: the mood scores are not the person's to see")

// mayReadScores reports whether g may read the mood scores of the calls of
// a provider's departments, none for every department: they are made of a
// recording's transcript and go by recording.view.
func mayReadScores(g *access.Grants, departments []int64) bool {
	if len(departments) == 0 {
		return g.Scope("recording.view").All
	}
	for _, d := range departments {
		if !g.HasIn("recording.view", d) {
			return false
		}
	}
	return true
}

// mayChangeScores refuses a change that turns the scores on, or that may send
// them somewhere else, in another form or of other departments, to whoever
// may not read them where the provider had them and where it gets them.
// Turning them off needs nothing more.
func mayChangeScores(g *access.Grants, old, p lookup.Provider) error {
	other := sendsOtherwise(old, p)
	if other && old.SendSentiment && !mayReadScores(g, old.Departments) ||
		p.SendSentiment && (other || !old.SendSentiment) && !mayReadScores(g, p.Departments) {
		return errScoresNotAllowed
	}
	return nil
}

// sendsOtherwise reports whether a change may alter what the logged call
// carries, to whom or of which calls. The mapping names the request, and the
// sign-in the account at the provider that gets it, so both count, also on
// the same host. Only the settings listed here cannot; one added later
// counts until it stands here too.
func sendsOtherwise(old, p lookup.Provider) bool {
	if p.Enabled && !old.Enabled || p.LogCalls && !old.LogCalls || !sameDepartments(p.Departments, old.Departments) || !sameSignIn(old.OAuth, p.OAuth) {
		return true
	}
	a, errA := json.Marshal(normalized(old.Mapping))
	b, errB := json.Marshal(normalized(p.Mapping))
	if errA != nil || errB != nil || !bytes.Equal(a, b) {
		return true
	}
	for _, x := range []*lookup.Provider{&old, &p} {
		x.Name, x.Position, x.TimeoutMS, x.CacheSeconds, x.SearchLimit = "", 0, 0, 0, 0
		x.Enabled, x.LogCalls, x.SendSentiment = false, false, false
		x.CreatedAt, x.UpdatedAt = httpx.Time{}, httpx.Time{}
		x.Departments, x.OAuth, x.Mapping = nil, nil, lookup.Mapping{}
		if len(x.AllowedNetworks) == 0 {
			x.AllowedNetworks = nil
		}
	}
	return !reflect.DeepEqual(old, p)
}

// sameSignIn compares the settings of two sign-ins, not where they stand.
func sameSignIn(a, b *lookup.OAuth) bool {
	if a == nil || b == nil {
		return a == b
	}
	x, y := *a, *b
	for _, o := range []*lookup.OAuth{&x, &y} {
		o.Revision, o.SealedTokens, o.SignedInAt, o.SignedInBy, o.Error, o.ErrorAt = 0, "", httpx.Time{}, "", "", httpx.Time{}
	}
	return x == y
}

func sameDepartments(a, b []int64) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(slices.Compact(a), slices.Compact(b))
}

func isHTTPS(raw string) bool { return strings.HasPrefix(strings.ToLower(raw), "https:") }

func (h *handlers) create(w http.ResponseWriter, r *http.Request) {
	var in providerInput
	if !kit.Bind(w, r, &in) {
		return
	}
	tplID := lookup.TemplateCustom
	if in.Template != nil {
		tplID = strings.TrimSpace(*in.Template)
	}
	p := lookup.Provider{Template: tplID, Enabled: true, AuthKind: lookup.AuthNone, TimeoutMS: lookup.DefaultTimeoutMS,
		CacheSeconds: lookup.DefaultCacheSeconds, SearchLimit: lookup.DefaultSearchLimit, AllowedNetworks: []string{}, Departments: []int64{}}
	if tpl, ok := lookup.Shipped(tplID); ok {
		p.AuthKind, p.AuthHeader, p.Mapping = tpl.AuthKind, tpl.AuthHeader, tpl.Mapping
	} else if tplID != lookup.TemplateCustom {
		fail(w, r, "template", lookup.ErrTemplate)
		return
	}
	changed, err := h.apply(in, &p)
	if err == nil && p.SendSentiment && !mayReadScores(authn.Grants(r), p.Departments) {
		err = errScoresNotAllowed
	}
	if err != nil {
		fail(w, r, "check", err)
		return
	}
	ctx := r.Context()
	var id int64
	err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		var err error
		if id, err = lookup.Create(ctx, tx, p, h.now()); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "lookup_provider.created", TargetType: "lookup_provider",
			TargetID: routeutil.IDText(id), Details: map[string]any{"name": p.Name, "template": p.Template, "changed": changed}})
	})
	if err != nil {
		fail(w, r, "create", err)
		return
	}
	h.d.Lookup.Invalidate()
	h.answer(w, r, id, http.StatusCreated)
}

func (h *handlers) answer(w http.ResponseWriter, r *http.Request, id int64, status int) {
	if v, ok := h.read(w, r, id); ok {
		kit.JSON(w, r, status, struct {
			Success bool         `json:"success"`
			Data    providerView `json:"data"`
		}{true, v})
	}
}

// read is the view of a provider, answering itself when there is none.
func (h *handlers) read(w http.ResponseWriter, r *http.Request, id int64) (providerView, bool) {
	p, err := lookup.Get(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "provider", err)
		return providerView{}, false
	}
	server, err := h.serverURL(r)
	if err != nil {
		routeutil.Internal(w, r, "provider", err)
		return providerView{}, false
	}
	return h.view(p, server), true
}

// revoke tells the provider p that a sign-in there is over. What became of
// it goes into the audit log, because an admin may have to take the access
// away at the provider.
func (h *handlers) revoke(r *http.Request, p lookup.Provider, ended lookup.Ended) string {
	revocation := h.d.Lookup.Revoke(r.Context(), ended)
	if revocation == lookup.RevokeNone {
		return revocation
	}
	// The sign-in is over by now, also for a browser that did not wait
	ctx := context.WithoutCancel(r.Context())
	if err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "lookup_provider.sign_in_ended", TargetType: "lookup_provider",
			TargetID: routeutil.IDText(p.ID), Details: map[string]any{"name": p.Name, "revocation": revocation}})
	}); err != nil {
		h.d.Lookup.LogEnd(p.ID, err)
	}
	return revocation
}

// answerEnded answers a provider after a change that may have ended its
// sign-in, which the provider is told first.
func (h *handlers) answerEnded(w http.ResponseWriter, r *http.Request, p lookup.Provider, ended lookup.Ended) {
	revocation := h.revoke(r, p, ended)
	if v, ok := h.read(w, r, p.ID); ok {
		kit.OK(w, r, struct {
			providerView
			Revocation string `json:"revocation"`
		}{v, revocation})
	}
}

func (h *handlers) update(w http.ResponseWriter, r *http.Request) {
	var in providerInput
	if !kit.Bind(w, r, &in) {
		return
	}
	p, ok := h.provider(w, r)
	if !ok {
		return
	}
	if in.Template != nil && strings.TrimSpace(*in.Template) != p.Template {
		// A provider keeps the template it started from; its mapping
		// changes instead.
		fail(w, r, "template", lookup.ErrTemplate)
		return
	}
	changed, err := h.apply(in, &p)
	if err != nil {
		fail(w, r, "check", err)
		return
	}
	ctx := r.Context()
	var ended lookup.Ended
	err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		old, err := lookup.Get(ctx, tx, p.ID)
		if err != nil {
			return err
		}
		if in.SendSentiment == nil {
			// Another request may have switched it since p was read
			p.SendSentiment = old.SendSentiment
		}
		if err := mayChangeScores(authn.Grants(r), old, p); err != nil {
			return err
		}
		if ended, err = lookup.Update(ctx, tx, p, h.now()); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "lookup_provider.updated", TargetType: "lookup_provider",
			TargetID: routeutil.IDText(p.ID), Details: map[string]any{"name": p.Name, "changed": changed}})
	})
	if err != nil {
		fail(w, r, "update", err)
		return
	}
	h.d.Lookup.Invalidate()
	h.answerEnded(w, r, p, ended)
}

func (h *handlers) remove(w http.ResponseWriter, r *http.Request) {
	p, ok := h.provider(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	var ended lookup.Ended
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		var err error
		if ended, err = lookup.Delete(ctx, tx, p.ID); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "lookup_provider.deleted", TargetType: "lookup_provider",
			TargetID: routeutil.IDText(p.ID), Details: map[string]any{"name": p.Name}})
	})
	if err != nil {
		fail(w, r, "delete", err)
		return
	}
	h.d.Lookup.Invalidate()
	kit.OK(w, r, map[string]any{"deleted": true, "revocation": h.revoke(r, p, ended)})
}

func (h *handlers) order(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs []string `json:"ids"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	ids := make([]int64, 0, len(in.IDs))
	for _, s := range in.IDs {
		id, ok := routeutil.ParseID(s)
		if !ok || slices.Contains(ids, id) {
			fail(w, r, "order", lookup.ErrOrder)
			return
		}
		ids = append(ids, id)
	}
	ctx := r.Context()
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := lookup.SetOrder(ctx, tx, ids, h.now()); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "lookup_provider.reordered", TargetType: "lookup_provider",
			Details: map[string]any{"ids": in.IDs}})
	})
	if err != nil {
		fail(w, r, "order", err)
		return
	}
	h.d.Lookup.Invalidate()
	h.list(w, r)
}

// e164 reads a number as people type it into E.164.
func (h *handlers) e164(r *http.Request, raw string) (string, *numbering.Plan, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 40 {
		return "", nil, false
	}
	plan, err := calling.Plan(r.Context(), h.d.Store)
	if err != nil {
		return "", nil, false
	}
	e, err := calling.GetEmergency(r.Context(), h.d.Store)
	if err != nil {
		return "", nil, false
	}
	n, err := plan.Dialled(raw, e.AreaCode)
	if err != nil || !strings.HasPrefix(n, "+") {
		return "", nil, false
	}
	return n, plan, true
}

// ContactView is a provider's contact as the API answers it.
type ContactView struct {
	ProviderID   string          `json:"provider_id"`
	ProviderName string          `json:"provider_name"`
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	Company      string          `json:"company"`
	Email        string          `json:"email"`
	OpenURL      string          `json:"open_url"`
	Numbers      []string        `json:"numbers"`
	Fields       []lookup.Field  `json:"fields"`
	Devices      []lookup.Device `json:"devices"`
}

// ContactOf is the view of a contact, nil for none.
func ContactOf(c *lookup.Contact) *ContactView {
	if c == nil {
		return nil
	}
	v := &ContactView{ProviderID: routeutil.IDText(c.ProviderID), ProviderName: c.ProviderName, ID: c.ID, Name: c.Name,
		Company: c.Company, Email: c.Email, OpenURL: c.OpenURL, Numbers: c.Numbers, Fields: c.Fields, Devices: c.Devices}
	if v.Numbers == nil {
		v.Numbers = []string{}
	}
	if v.Fields == nil {
		v.Fields = []lookup.Field{}
	}
	if v.Devices == nil {
		v.Devices = []lookup.Device{}
	}
	return v
}

func (h *handlers) test(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Number string `json:"number"`
		Email  string `json:"email"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	p, ok := h.provider(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	var n string
	var res lookup.TestResult
	if in.Number == "" && in.Email != "" {
		var err error
		if res, err = h.d.Lookup.TestEmail(ctx, p, in.Email); err != nil {
			fail(w, r, "test", err)
			return
		}
	} else {
		if n, _, ok = h.e164(r, in.Number); !ok {
			routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.lookup_number_invalid", "lookup_number_invalid")
			return
		}
		in.Email = ""
		res = h.d.Lookup.Test(ctx, p, n)
	}
	kit.OK(w, r, map[string]any{
		"number": n, "email": strings.TrimSpace(in.Email), "found": res.Contact != nil, "contact": ContactOf(res.Contact), "requests": res.Requests,
		"duration_ms": res.DurationMS, "error": res.Error,
	})
}

func (h *handlers) search(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if letters(q) < 2 || len(q) > 100 {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.lookup_query_invalid", "lookup_query_invalid")
		return
	}
	limit, _, ok := kit.PageParams(w, r, 10, 25)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	found, err := h.d.Lookup.SearchScope(ctx, searcher(r), searchScope(r), q, limit)
	if err != nil {
		routeutil.Internal(w, r, "search", err)
		return
	}
	limited, ok := h.limited(w, r, found)
	if !ok {
		return
	}
	out := []ContactView{}
	for i := range found.Contacts {
		out = append(out, *ContactOf(&found.Contacts[i]))
	}
	bad := make([]string, 0, len(found.Failed))
	for _, id := range found.Failed {
		bad = append(bad, routeutil.IDText(id))
	}
	kit.OK(w, r, struct {
		Items  []ContactView `json:"items"`
		Total  int           `json:"total"`
		Limit  int           `json:"limit"`
		Offset int           `json:"offset"`
		Failed []string      `json:"failed_provider_ids"`
		// Limited were left out, because the person searched them too often.
		Limited []limitedView `json:"limited_providers"`
	}{out, len(out), limit, 0, bad, limited})
}

// letters counts the letters and digits of a search: a provider may take
// other characters for "anything".
func letters(q string) int {
	n := 0
	for _, c := range q {
		if unicode.IsLetter(c) || unicode.IsDigit(c) {
			n++
		}
	}
	return n
}

// searcher is who a search counts against: the person behind the request,
// whichever session or token it comes with.
func searcher(r *http.Request) int64 {
	who := authn.From(r)
	if who.Impersonator != nil {
		return who.Impersonator.ID
	}
	return who.Account.ID
}

// limitedView is a provider a search left out.
type limitedView struct {
	ID         string `json:"id"`
	RetryAfter int64  `json:"retry_after_seconds"`
}

// limited reads what a search left out for the limit per person. When that
// is every provider it answers 429 itself. Somebody who goes on searching
// gets an audit entry, one an hour and provider.
func (h *handlers) limited(w http.ResponseWriter, r *http.Request, found lookup.Found) ([]limitedView, bool) {
	out := []limitedView{}
	var first int64
	for _, l := range found.Limited {
		if l.Tell {
			if err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
				return auditlog.Write(r.Context(), tx, authn.Actor(r), auditlog.Entry{Action: "lookup_provider.search_limited", TargetType: "lookup_provider",
					TargetID: routeutil.IDText(l.Provider.ID), Details: map[string]any{"name": l.Provider.Name, "search_limit": l.Provider.SearchLimit}})
			}); err != nil {
				routeutil.Internal(w, r, "audit", err)
				return nil, false
			}
		}
		wait := int64((l.Retry + time.Second - 1) / time.Second)
		out = append(out, limitedView{ID: routeutil.IDText(l.Provider.ID), RetryAfter: wait})
		if first == 0 || wait < first {
			first = wait
		}
	}
	if found.Asked > 0 || len(out) == 0 {
		return out, true
	}
	w.Header().Set("Retry-After", strconv.FormatInt(first, 10))
	kit.FailCode(w, r, http.StatusTooManyRequests, kit.T(r, "api_errors.lookup_search_limited", kit.Vars{"minutes": strconv.FormatInt((first+59)/60, 10)}),
		"lookup_search_limited")
	return nil, false
}

// searchScope is the departments whose providers a person may search and
// add contacts at: those where they may search providers and see the
// phonebook.
func searchScope(r *http.Request) access.Scope {
	g := authn.Grants(r)
	return both(g.Scope("lookup.search"), g.Scope("phonebook.view"))
}

// both is the departments in a and b.
func both(a, b access.Scope) access.Scope {
	switch {
	case a.All:
		return b
	case b.All:
		return a
	}
	var out access.Scope
	for _, id := range a.IDs {
		if slices.Contains(b.IDs, id) {
			out.IDs = append(out.IDs, id)
		}
	}
	return out
}

// searchProvider is a provider as someone who searches it sees it: its
// name and what it can do, none of its settings.
type searchProvider struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	CanSearch     bool   `json:"can_search"`
	CanAddContact bool   `json:"can_add_contact"`
}

// searchProviders lists the providers the web caller offers a person to
// search, and where they can add a contact.
func (h *handlers) searchProviders(w http.ResponseWriter, r *http.Request) {
	list, err := h.d.Lookup.ForScope(r.Context(), searchScope(r))
	if err != nil {
		routeutil.Internal(w, r, "providers", err)
		return
	}
	out := []searchProvider{}
	for _, p := range list {
		if p.Mapping.Search != nil || p.Mapping.Create != nil {
			out = append(out, searchProvider{ID: routeutil.IDText(p.ID), Name: p.Name, CanSearch: p.Mapping.Search != nil,
				CanAddContact: p.Mapping.Create != nil})
		}
	}
	kit.OK(w, r, kit.Page[searchProvider]{Items: out, Total: len(out), Limit: len(out), Offset: 0})
}

// createContact makes a contact at a provider of one of the person's
// departments, for a caller nobody knows.
func (h *handlers) createContact(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Number    string `json:"number"`
		FirstName string `json:"first_name"`
		LastName  string `json:"last_name"`
		Company   string `json:"company"`
		Email     string `json:"email"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	p, ok := h.provider(w, r)
	if !ok {
		return
	}
	served, err := h.d.Lookup.ForScope(r.Context(), searchScope(r))
	if err != nil {
		routeutil.Internal(w, r, "providers", err)
		return
	}
	if !slices.ContainsFunc(served, func(x lookup.Provider) bool { return x.ID == p.ID }) {
		// A provider of another department is not there for this person.
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.lookup_provider_not_found", "lookup_provider_not_found")
		return
	}
	n, _, ok := h.e164(r, in.Number)
	help := false
	if ok {
		if help, err = calling.CheckHelpLine(r.Context(), h.d.Store, n); err != nil {
			routeutil.Internal(w, r, "countries", err)
			return
		}
	}
	if !ok || help {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.lookup_number_invalid", "lookup_number_invalid")
		return
	}
	nc := lookup.NewContact{E164: n, FirstName: strings.TrimSpace(in.FirstName), LastName: strings.TrimSpace(in.LastName),
		Company: strings.TrimSpace(in.Company), Email: strings.TrimSpace(in.Email)}
	if nc.FirstName == "" && nc.LastName == "" && nc.Company == "" {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.lookup_contact_name_required", "lookup_contact_name_required")
		return
	}
	for _, s := range []string{nc.FirstName, nc.LastName, nc.Company, nc.Email} {
		if len([]rune(s)) > 120 || strings.ContainsAny(s, "\r\n\t") {
			routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.lookup_contact_name_required", "lookup_contact_name_required")
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Duration(p.TimeoutMS)*time.Millisecond+time.Second)
	defer cancel()
	c, err := h.d.Lookup.Create(ctx, p, nc)
	if errors.Is(err, lookup.ErrNoCreate) {
		fail(w, r, "create", err)
		return
	}
	if err != nil {
		kit.FailCode(w, r, http.StatusBadGateway, kit.T(r, "api_errors.lookup_provider_failed", kit.Vars{"reason": failureText(r, err)}), "lookup_provider_failed")
		return
	}
	if err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		return auditlog.Write(r.Context(), tx, authn.Actor(r), auditlog.Entry{Action: "lookup_provider.contact_created", TargetType: "lookup_provider",
			TargetID: routeutil.IDText(p.ID), Details: map[string]any{"provider": p.Name, "number": n, "contact_id": c.ID}})
	}); err != nil {
		routeutil.Internal(w, r, "audit", err)
		return
	}
	kit.Created(w, r, ContactOf(c))
}

// failureText is a failure's code in words.
func failureText(r *http.Request, err error) string {
	code := lookup.FailureCode(err)
	if code == lookup.FailStatus {
		var f *lookup.Failure
		if errors.As(err, &f) {
			return kit.T(r, "lookup.failure.bad_status", kit.Vars{"status": strconv.Itoa(f.Status)})
		}
	}
	return kit.T(r, failureKeys[code], nil)
}

// failureKeys are the texts of the failure codes.
var failureKeys = map[string]string{
	lookup.FailTimeout:     "lookup.failure.timeout",
	lookup.FailBlocked:     "lookup.failure.address_refused",
	lookup.FailUnreachable: "lookup.failure.unreachable",
	lookup.FailStatus:      "lookup.failure.bad_status",
	lookup.FailAnswer:      "lookup.failure.answer_invalid",
	lookup.FailTooLarge:    "lookup.failure.answer_too_large",
	lookup.FailSecret:      "lookup.failure.secret_host",
	lookup.FailRedirect:    "lookup.failure.redirect_refused",

	lookup.FailSignInNeeded:  "lookup.failure.sign_in_needed",
	lookup.FailSignInRefused: "lookup.failure.sign_in_refused",
}
