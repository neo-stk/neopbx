package identity

import (
	"context"
	"errors"
	"fmt"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinsettings"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth/ldap"
	"github.com/neodeskapp/neopbx/neopbx-server/auth/oidc"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/identity"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/lifecycle"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/ssrfguard"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// groupRule is a rule of a group map as the API carries it.
// department_id is "" for a system role.
type groupRule struct {
	Group        string `json:"group"`
	Role         string `json:"role"`
	DepartmentID string `json:"department_id"`
}

func rulesOut(m identity.Mapping) []groupRule {
	out := []groupRule{}
	for _, r := range m.Rules {
		d := ""
		if r.DepartmentID > 0 {
			d = routeutil.IDText(r.DepartmentID)
		}
		out = append(out, groupRule{Group: r.Group, Role: r.Role, DepartmentID: d})
	}
	return out
}

// rulesIn reads a group map; a department id that does not read is 0,
// which the check refuses for a department role.
func rulesIn(list []groupRule) []identity.GroupRule {
	out := make([]identity.GroupRule, 0, len(list))
	for _, r := range list {
		id, _ := routeutil.ParseID(r.DepartmentID)
		out = append(out, identity.GroupRule{Group: r.Group, Role: r.Role, DepartmentID: id})
	}
	return out
}

// settingError answers the refusals of the settings checks.
func settingError(w http.ResponseWriter, r *http.Request, err error) bool {
	if errors.Is(err, lifecycle.ErrLastOwner) {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.last_owner", "last_owner")
		return true
	}
	keys := map[error]string{
		identity.ErrName:            "api_errors.provider_name_invalid",
		identity.ErrNameTaken:       "api_errors.provider_name_taken",
		identity.ErrIssuer:          "api_errors.issuer_invalid",
		identity.ErrClientID:        "api_errors.client_id_required",
		identity.ErrEndpoint:        "api_errors.endpoint_invalid",
		identity.ErrNetworks:        "api_errors.networks_invalid",
		identity.ErrClaim:           "api_errors.claim_invalid",
		identity.ErrScopes:          "api_errors.scopes_invalid",
		identity.ErrFreshSignIn:     "api_errors.fresh_sign_in_invalid",
		identity.ErrRefreshCheck:    "api_errors.refresh_check_invalid",
		identity.ErrDefaultRole:     "api_errors.default_role_invalid",
		identity.ErrGroupMap:        "api_errors.group_map_invalid",
		identity.ErrOwnerOnly:       "api_errors.only_owner_assigns",
		identity.ErrDirectory:       "api_errors.directory_settings_invalid",
		identity.ErrCACertificate:   "api_errors.ca_certificate_invalid",
		identity.ErrSyncHours:       "api_errors.refresh_check_invalid",
		identity.ErrSyncNeedsSearch: "api_errors.directory_sync_needs_search",
		identity.ErrProviderInUse:   "api_errors.provider_in_use",
		identity.ErrProviderMissing: "api_errors.provider_not_found",
		identity.ErrBindPassword:    "api_errors.directory_password_required",
		identity.ErrClientSecret:    "api_errors.client_secret_required",
		identity.ErrOwnerSetting:    "api_errors.owner_only_setting",
		identity.ErrIconInvalid:     "api_errors.icon_invalid",
		identity.ErrIconTooLarge:    "api_errors.icon_too_large",
	}
	for e, key := range keys {
		if errors.Is(err, e) {
			status := http.StatusBadRequest
			switch e {
			case identity.ErrNameTaken, identity.ErrProviderInUse:
				status = http.StatusConflict
			case identity.ErrOwnerOnly, identity.ErrOwnerSetting:
				status = http.StatusForbidden
			case identity.ErrProviderMissing:
				status = http.StatusNotFound
			case identity.ErrIconTooLarge:
				status = http.StatusRequestEntityTooLarge
			}
			routeutil.Fail(w, r, status, key, e.Error())
			return true
		}
	}
	return false
}

// checker is what the saving account may map: system roles only for the
// owner.
func checker(r *http.Request) identity.Checker {
	return identity.Checker{MayAssignSystem: authn.Grants(r).CanAssignSystemRole(), Owner: signinsettings.IsOwner(r)}
}

// providerView is a provider as the API answers it. The client secret is
// never in it, only whether one is set.
type providerView struct {
	providerIconView
	ID                  string      `json:"id"`
	Name                string      `json:"name"`
	Enabled             bool        `json:"enabled"`
	Position            int         `json:"position"`
	IssuerURL           string      `json:"issuer_url"`
	ClientID            string      `json:"client_id"`
	ClientSecretSet     bool        `json:"client_secret_set"`
	Scopes              string      `json:"scopes"`
	UsePKCE             bool        `json:"use_pkce"`
	AuthorizationURL    string      `json:"authorization_url"`
	TokenURL            string      `json:"token_url"`
	UserinfoURL         string      `json:"userinfo_url"`
	JWKSURL             string      `json:"jwks_url"`
	EndSessionURL       string      `json:"end_session_url"`
	AllowedNetworks     []string    `json:"allowed_networks"`
	ClaimUsername       string      `json:"claim_username"`
	ClaimEmail          string      `json:"claim_email"`
	ClaimName           string      `json:"claim_name"`
	ClaimGroups         string      `json:"claim_groups"`
	AutoProvision       bool        `json:"auto_provision"`
	LinkByEmail         bool        `json:"link_by_email"`
	DefaultDepartmentID string      `json:"default_department_id"`
	DefaultRole         string      `json:"default_role"`
	GroupMap            []groupRule `json:"group_map"`
	SignOutAtProvider   bool        `json:"sign_out_at_provider"`
	FreshSignInDays     int         `json:"fresh_sign_in_days"`
	RefreshCheckHours   int         `json:"refresh_check_hours"`
	LinkedAccounts      int         `json:"linked_accounts"`
	// AccountsStopping: how many accounts the value of
	// if_fresh_sign_in_days would stop, only in the answer to a read that
	// asks
	AccountsStopping *int   `json:"accounts_stopping,omitempty"`
	RedirectURL      string `json:"redirect_url"`
	// BackchannelLogoutURL is the address to register at the provider for
	// its sign-outs
	BackchannelLogoutURL string     `json:"backchannel_logout_url"`
	CreatedAt            httpx.Time `json:"created_at"`
	UpdatedAt            httpx.Time `json:"updated_at"`
	// AuthTimeClaim: whether the last sign-in's ID token carried auth_time
	// (sent, missing, unknown); confirmations need it
	AuthTimeClaim string `json:"auth_time_claim"`
	// RefreshTokenSent: whether the last sign-in brought a refresh token
	// (sent, missing, unknown); refresh_check_hours needs it
	RefreshTokenSent string `json:"refresh_token_sent"`
	// Kind names a provider the help knows by its issuer
	// (oidc.ProviderKind), "" for others
	Kind string `json:"kind"`
}

func (h *handlers) view(ctx context.Context, r *http.Request, p identity.Provider) (providerView, error) {
	n, err := identity.LinkedAccounts(ctx, h.d.Store, p.ID)
	if err != nil {
		return providerView{}, err
	}
	return providerView{
		providerIconView: iconView(p.ID, p.IconSHA256),
		ID:               routeutil.IDText(p.ID), Name: p.Name, Enabled: p.Enabled, Position: p.Position, IssuerURL: p.IssuerURL,
		ClientID: p.ClientID, ClientSecretSet: p.SealedSecret != "", Scopes: p.Scopes, UsePKCE: p.UsePKCE,
		AuthorizationURL: p.AuthorizationURL, TokenURL: p.TokenURL, UserinfoURL: p.UserinfoURL, JWKSURL: p.JWKSURL,
		EndSessionURL: p.EndSessionURL, AllowedNetworks: p.AllowedNetworks, ClaimUsername: p.ClaimUsername,
		ClaimEmail: p.ClaimEmail, ClaimName: p.ClaimName, ClaimGroups: p.ClaimGroups, AutoProvision: p.AutoProvision,
		LinkByEmail: p.LinkByEmail, DefaultDepartmentID: routeutil.IDText(p.Mapping.DefaultDepartmentID),
		DefaultRole: p.Mapping.DefaultRole, GroupMap: rulesOut(p.Mapping), SignOutAtProvider: p.SignOutAtProvider,
		FreshSignInDays: p.FreshSignInDays, LinkedAccounts: n, RedirectURL: h.registeredRedirectURL(r), CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
		RefreshCheckHours: p.RefreshCheckHours, RefreshTokenSent: p.RefreshTokenSent,
		BackchannelLogoutURL: strings.TrimSuffix(h.registeredRedirectURL(r), CallbackPath) + BackchannelLogoutPath(p.ID),
		AuthTimeClaim:        p.AuthTimeClaim, Kind: oidc.ProviderKind(p.IssuerURL),
	}, nil
}

func (h *handlers) listProviders(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 100)
	if !ok {
		return
	}
	ctx := r.Context()
	list, total, err := identity.ListProviders(ctx, h.d.Store, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "providers", err)
		return
	}
	out := make([]providerView, 0, len(list))
	for _, p := range list {
		v, err := h.view(ctx, r, p)
		if err != nil {
			routeutil.Internal(w, r, "providers", err)
			return
		}
		out = append(out, v)
	}
	kit.OK(w, r, kit.Page[providerView]{Items: out, Total: total, Limit: limit, Offset: offset})
}

// providerInput is the body of a create or a change: every member is
// optional on a change. client_secret is write-only: left out keeps the
// secret, "" removes it.
type providerInput struct {
	Name                *string      `json:"name"`
	Enabled             *bool        `json:"enabled"`
	Position            *int         `json:"position"`
	IssuerURL           *string      `json:"issuer_url"`
	ClientID            *string      `json:"client_id"`
	ClientSecret        *string      `json:"client_secret"`
	Scopes              *string      `json:"scopes"`
	UsePKCE             *bool        `json:"use_pkce"`
	AuthorizationURL    *string      `json:"authorization_url"`
	TokenURL            *string      `json:"token_url"`
	UserinfoURL         *string      `json:"userinfo_url"`
	JWKSURL             *string      `json:"jwks_url"`
	EndSessionURL       *string      `json:"end_session_url"`
	AllowedNetworks     *[]string    `json:"allowed_networks"`
	ClaimUsername       *string      `json:"claim_username"`
	ClaimEmail          *string      `json:"claim_email"`
	ClaimName           *string      `json:"claim_name"`
	ClaimGroups         *string      `json:"claim_groups"`
	AutoProvision       *bool        `json:"auto_provision"`
	LinkByEmail         *bool        `json:"link_by_email"`
	DefaultDepartmentID *string      `json:"default_department_id"`
	DefaultRole         *string      `json:"default_role"`
	GroupMap            *[]groupRule `json:"group_map"`
	SignOutAtProvider   *bool        `json:"sign_out_at_provider"`
	FreshSignInDays     *int         `json:"fresh_sign_in_days"`
	RefreshCheckHours   *int         `json:"refresh_check_hours"`
}

// apply puts the members that were sent onto p and names them.
func (in providerInput) apply(p *identity.Provider, sealer func(string) (string, error)) ([]string, error) {
	var changed []string
	str := func(name string, src *string, dst *string) {
		if src != nil && *src != *dst {
			*dst = *src
			changed = append(changed, name)
		}
	}
	boolean := func(name string, src *bool, dst *bool) {
		if src != nil && *src != *dst {
			*dst = *src
			changed = append(changed, name)
		}
	}
	str("name", in.Name, &p.Name)
	boolean("enabled", in.Enabled, &p.Enabled)
	if in.Position != nil && *in.Position != p.Position {
		p.Position = max(0, min(*in.Position, 1000))
		changed = append(changed, "position")
	}
	str("issuer_url", in.IssuerURL, &p.IssuerURL)
	str("client_id", in.ClientID, &p.ClientID)
	if in.ClientSecret != nil {
		if *in.ClientSecret == "" {
			p.SealedSecret = ""
		} else {
			if len(*in.ClientSecret) > 2000 {
				return nil, identity.ErrClientID
			}
			sealed, err := sealer(*in.ClientSecret)
			if err != nil {
				return nil, err
			}
			p.SealedSecret = sealed
		}
		changed = append(changed, "client_secret")
	}
	str("scopes", in.Scopes, &p.Scopes)
	boolean("use_pkce", in.UsePKCE, &p.UsePKCE)
	str("authorization_url", in.AuthorizationURL, &p.AuthorizationURL)
	str("token_url", in.TokenURL, &p.TokenURL)
	str("userinfo_url", in.UserinfoURL, &p.UserinfoURL)
	str("jwks_url", in.JWKSURL, &p.JWKSURL)
	str("end_session_url", in.EndSessionURL, &p.EndSessionURL)
	if in.AllowedNetworks != nil {
		p.AllowedNetworks = *in.AllowedNetworks
		changed = append(changed, "allowed_networks")
	}
	str("claim_username", in.ClaimUsername, &p.ClaimUsername)
	str("claim_email", in.ClaimEmail, &p.ClaimEmail)
	str("claim_name", in.ClaimName, &p.ClaimName)
	str("claim_groups", in.ClaimGroups, &p.ClaimGroups)
	boolean("auto_provision", in.AutoProvision, &p.AutoProvision)
	boolean("link_by_email", in.LinkByEmail, &p.LinkByEmail)
	if in.DefaultDepartmentID != nil {
		id, _ := routeutil.ParseID(*in.DefaultDepartmentID)
		if id != p.Mapping.DefaultDepartmentID {
			p.Mapping.DefaultDepartmentID = id
			changed = append(changed, "default_department_id")
		}
	}
	str("default_role", in.DefaultRole, &p.Mapping.DefaultRole)
	if in.GroupMap != nil {
		p.Mapping.Rules = rulesIn(*in.GroupMap)
		changed = append(changed, "group_map")
	}
	boolean("sign_out_at_provider", in.SignOutAtProvider, &p.SignOutAtProvider)
	if in.FreshSignInDays != nil && *in.FreshSignInDays != p.FreshSignInDays {
		p.FreshSignInDays = *in.FreshSignInDays
		changed = append(changed, "fresh_sign_in_days")
	}
	if in.RefreshCheckHours != nil && *in.RefreshCheckHours != p.RefreshCheckHours {
		p.RefreshCheckHours = *in.RefreshCheckHours
		changed = append(changed, "refresh_check_hours")
	}
	return changed, nil
}

func (h *handlers) answerProvider(w http.ResponseWriter, r *http.Request, id int64, status int) {
	ctx := r.Context()
	p, found, err := identity.GetProvider(ctx, h.d.Store, id)
	if err != nil || !found {
		routeutil.Internal(w, r, "provider", err)
		return
	}
	v, err := h.view(ctx, r, p)
	if err != nil {
		routeutil.Internal(w, r, "provider", err)
		return
	}
	kit.JSON(w, r, status, struct {
		Success bool         `json:"success"`
		Data    providerView `json:"data"`
	}{true, v})
}

func (h *handlers) createProvider(w http.ResponseWriter, r *http.Request) {
	if !signinsettings.OwnerOnly(w, r) {
		return
	}
	var in providerInput
	if !kit.Bind(w, r, &in) {
		return
	}
	ctx := r.Context()
	dept, err := defaultDepartment(ctx, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "department", err)
		return
	}
	p := identity.Provider{
		UsePKCE: true, Scopes: "openid profile email", ClaimUsername: "preferred_username", ClaimEmail: "email",
		ClaimName: "name", ClaimGroups: "groups", AllowedNetworks: []string{},
		Mapping: identity.Mapping{DefaultDepartmentID: dept, DefaultRole: "user"},
	}
	changed, err := in.apply(&p, h.id.Sealer().Seal)
	if err != nil && !settingError(w, r, err) {
		routeutil.Internal(w, r, "seal", err)
		return
	} else if err != nil {
		return
	}
	if p.LinkByEmail && !h.linkAllowed(w, r, p) {
		return
	}
	var id int64
	err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		var err error
		if id, err = identity.CreateProvider(ctx, tx, signinsettings.ProofOf(r), p, checker(r), h.id.Now()); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "oidc_provider.created", TargetType: "oidc_provider",
			TargetID: routeutil.IDText(id), Details: map[string]any{"name": strings.TrimSpace(p.Name), "changed": changed}})
	})
	if err != nil {
		if !settingError(w, r, err) {
			routeutil.Internal(w, r, "create", err)
		}
		return
	}
	h.answerProvider(w, r, id, http.StatusCreated)
}

// linkAllowed refuses Link accounts by e-mail address for a provider that
// never says an address is verified (its discovery document lists the
// claims it sends, without email_verified, as Microsoft Entra ID's does):
// with it the setting would link no one, and its addresses are ones
// people can change. A provider whose document cannot be read now, or
// lists no claims, passes; each sign-in still links only a verified
// address. It answers the refusal itself.
func (h *handlers) linkAllowed(w http.ResponseWriter, r *http.Request, p identity.Provider) bool {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	m, err := oidc.Discover(ctx, identity.HTTPClient(p.AllowedNetworks), strings.TrimSpace(p.IssuerURL))
	if err != nil || !m.NeverVerifiesAddresses() {
		return true
	}
	routeutil.Fail(w, r, http.StatusConflict, "api_errors.link_needs_verified_addresses", "link_needs_verified_addresses")
	return false
}

func defaultDepartment(ctx context.Context, q store.Querier) (int64, error) {
	var id int64
	err := q.QueryRow(ctx, `SELECT id FROM departments WHERE is_default = 1`).Scan(&id)
	return id, err
}

// provider reads the provider of the path, answering 404 when there is
// none.
func (h *handlers) provider(w http.ResponseWriter, r *http.Request) (identity.Provider, bool) {
	id, ok := routeutil.ID(w, r, "id", "api_errors.provider_not_found", "provider_not_found")
	if !ok {
		return identity.Provider{}, false
	}
	p, found, err := identity.GetProvider(r.Context(), h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "provider", err)
		return p, false
	}
	if !found {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.provider_not_found", "provider_not_found")
		return p, false
	}
	return p, true
}

func (h *handlers) getProvider(w http.ResponseWriter, r *http.Request) {
	p, ok := h.provider(w, r)
	if !ok {
		return
	}
	raw := r.URL.Query().Get("if_fresh_sign_in_days")
	if raw == "" {
		h.answerProvider(w, r, p.ID, http.StatusOK)
		return
	}
	days, err := strconv.Atoi(raw)
	if err != nil || days < 0 || days > identity.MaxFreshSignInDays {
		settingError(w, r, identity.ErrFreshSignIn)
		return
	}
	n, err := identity.AccountsStopping(r.Context(), h.d.Store, p, days, h.a.Now())
	if err != nil {
		routeutil.Internal(w, r, "provider", err)
		return
	}
	v, err := h.view(r.Context(), r, p)
	if err != nil {
		routeutil.Internal(w, r, "provider", err)
		return
	}
	v.AccountsStopping = &n
	kit.OK(w, r, v)
}

func (h *handlers) updateProvider(w http.ResponseWriter, r *http.Request) {
	var in providerInput
	if !kit.Bind(w, r, &in) {
		return
	}
	p, ok := h.provider(w, r)
	if !ok {
		return
	}
	saved := p
	changed, err := in.apply(&p, h.id.Sealer().Seal)
	if err != nil {
		if !settingError(w, r, err) {
			routeutil.Internal(w, r, "seal", err)
		}
		return
	}
	// Before linkAllowed asks the issuer. UpdateProvider holds the checked
	// addresses against the ones that are saved by then
	if !identity.SameAddresses(saved, p) && !signinsettings.OwnerOnly(w, r) {
		return
	}
	if p.LinkByEmail && (slices.Contains(changed, "link_by_email") || slices.Contains(changed, "issuer_url")) && !h.linkAllowed(w, r, p) {
		return
	}
	ctx := r.Context()
	err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		// As it is now: the stored secret and the address it is for belong
		// together
		var found bool
		var err error
		if p, found, err = identity.GetProvider(ctx, tx, p.ID); err != nil {
			return err
		}
		if !found {
			return identity.ErrProviderMissing
		}
		if changed, err = in.apply(&p, h.id.Sealer().Seal); err != nil {
			return err
		}
		if err := lifecycle.KeepOwner(ctx, tx, func() error {
			return identity.UpdateProvider(ctx, tx, signinsettings.ProofOf(r), p, checker(r), h.id.Now())
		}); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "oidc_provider.updated", TargetType: "oidc_provider",
			TargetID: routeutil.IDText(p.ID), Details: map[string]any{"name": p.Name, "changed": changed}})
	})
	if err != nil {
		if !settingError(w, r, err) {
			routeutil.Internal(w, r, "update", err)
		}
		return
	}
	h.id.Forget(p.ID)
	h.answerProvider(w, r, p.ID, http.StatusOK)
}

func (h *handlers) deleteProvider(w http.ResponseWriter, r *http.Request) {
	p, ok := h.provider(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := identity.DeleteProvider(ctx, tx, signinsettings.ProofOf(r), p.ID); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "oidc_provider.deleted", TargetType: "oidc_provider",
			TargetID: routeutil.IDText(p.ID), Details: map[string]any{"name": p.Name}})
	})
	if err != nil {
		if !settingError(w, r, err) {
			routeutil.Internal(w, r, "delete", err)
		}
		return
	}
	h.id.Forget(p.ID)
	kit.OK(w, r, nil)
}

// discovered is what a discovery test found.
type discovered struct {
	// Kind names a provider the help knows (oidc.ProviderKind)
	Kind string `json:"kind"`
	// AsksAuthTime: the provider takes the claims parameter, and each
	// sign-in asks it for auth_time as an essential claim
	AsksAuthTime          bool   `json:"asks_auth_time"`
	Issuer                string `json:"issuer"`
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
	UserinfoEndpoint      string `json:"userinfo_endpoint"`
	JWKSURI               string `json:"jwks_uri"`
	EndSessionEndpoint    string `json:"end_session_endpoint"`
	SigningKeys           int    `json:"signing_keys"`
}

// reachError answers why a provider or the directory could not be
// reached, in words an admin can act on.
func reachError(w http.ResponseWriter, r *http.Request, err error, fallbackKey, fallbackCode string) {
	switch {
	case errors.Is(err, ssrfguard.ErrBlocked):
		routeutil.Fail(w, r, http.StatusBadGateway, "api_errors.target_not_allowed", "target_not_allowed")
	case errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "timeout"):
		routeutil.Fail(w, r, http.StatusGatewayTimeout, "api_errors.target_timeout", "target_timeout")
	case strings.Contains(err.Error(), "x509") || strings.Contains(err.Error(), "tls:") || strings.Contains(err.Error(), "TLS"):
		routeutil.Fail(w, r, http.StatusBadGateway, "api_errors.target_tls_failed", "target_tls_failed")
	default:
		routeutil.Fail(w, r, http.StatusBadGateway, fallbackKey, fallbackCode)
	}
}

// discover reads a provider's discovery document and keys, saved or not:
// issuer_url, allowed_networks and the endpoints typed, from the body.
func (h *handlers) discover(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IssuerURL        string   `json:"issuer_url"`
		AllowedNetworks  []string `json:"allowed_networks"`
		AuthorizationURL string   `json:"authorization_url"`
		TokenURL         string   `json:"token_url"`
		UserinfoURL      string   `json:"userinfo_url"`
		JWKSURL          string   `json:"jwks_url"`
		EndSessionURL    string   `json:"end_session_url"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	// Whoever does not change a provider's addresses asks the saved ones only
	if !signinsettings.IsOwner(r) {
		known, err := identity.KnownAddresses(r.Context(), h.d.Store, identity.Provider{IssuerURL: strings.TrimSpace(in.IssuerURL),
			AuthorizationURL: strings.TrimSpace(in.AuthorizationURL), TokenURL: strings.TrimSpace(in.TokenURL),
			UserinfoURL: strings.TrimSpace(in.UserinfoURL), JWKSURL: strings.TrimSpace(in.JWKSURL), EndSessionURL: strings.TrimSpace(in.EndSessionURL)})
		if err != nil {
			routeutil.Internal(w, r, "providers", err)
			return
		}
		if !known && !signinsettings.OwnerOnly(w, r) {
			return
		}
	}
	nets, err := ssrfguard.ParseNetworks(in.AllowedNetworks)
	if err != nil {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.networks_invalid", "networks_invalid")
		return
	}
	if _, err := ssrfguard.CheckURL(in.IssuerURL, len(nets) > 0); err != nil {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.issuer_invalid", "issuer_invalid")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	client := identity.HTTPClient(in.AllowedNetworks)
	c, err := oidc.New(ctx, oidc.Config{Issuer: strings.TrimSpace(in.IssuerURL), AuthorizationURL: in.AuthorizationURL,
		TokenURL: in.TokenURL, UserinfoURL: in.UserinfoURL, JWKSURL: in.JWKSURL, EndSessionURL: in.EndSessionURL}, client, h.id.Now)
	if err != nil {
		reachError(w, r, err, "api_errors.discovery_failed", "discovery_failed")
		return
	}
	m := c.Metadata()
	keys, err := oidc.SigningKeys(ctx, client, m.JWKSURI)
	if err != nil {
		reachError(w, r, err, "api_errors.discovery_failed", "discovery_failed")
		return
	}
	kit.OK(w, r, discovered{Kind: oidc.ProviderKind(m.Issuer), AsksAuthTime: m.ClaimsParameterSupported, Issuer: m.Issuer, AuthorizationEndpoint: m.AuthorizationEndpoint, TokenEndpoint: m.TokenEndpoint,
		UserinfoEndpoint: m.UserinfoEndpoint, JWKSURI: m.JWKSURI, EndSessionEndpoint: m.EndSessionEndpoint, SigningKeys: keys})
}

// directoryView is the directory's settings as the API answers them. The
// bind password is never in it, only whether one is set.
type directoryView struct {
	Enabled             bool        `json:"enabled"`
	Host                string      `json:"host"`
	Port                int         `json:"port"`
	Security            string      `json:"security"`
	SkipVerify          bool        `json:"skip_verify"`
	CACertificate       string      `json:"ca_certificate"`
	BindDN              string      `json:"bind_dn"`
	BindPasswordSet     bool        `json:"bind_password_set"`
	BaseDN              string      `json:"base_dn"`
	UserFilter          string      `json:"user_filter"`
	DirectBindDN        string      `json:"direct_bind_dn"`
	AttrUsername        string      `json:"attr_username"`
	AttrEmail           string      `json:"attr_email"`
	AttrName            string      `json:"attr_name"`
	GroupBaseDN         string      `json:"group_base_dn"`
	GroupFilter         string      `json:"group_filter"`
	AttrGroupName       string      `json:"attr_group_name"`
	AttrEntryID         string      `json:"attr_entry_id"`
	HoldBackPercent     int         `json:"hold_back_percent"`
	UncheckedAlertHours int         `json:"unchecked_alert_hours"`
	SyncHours           int         `json:"sync_hours"`
	SyncCreate          bool        `json:"sync_create"`
	TimeoutSeconds      int         `json:"timeout_seconds"`
	AllowedNetworks     []string    `json:"allowed_networks"`
	AutoCreate          bool        `json:"auto_create"`
	DefaultDepartmentID string      `json:"default_department_id"`
	DefaultRole         string      `json:"default_role"`
	GroupMap            []groupRule `json:"group_map"`
	LinkedAccounts      int         `json:"linked_accounts"`
	// ReleasedAccounts are the accounts whose entry the server let go
	// last, and why (identity.FillDNKeys, identity.ReleaseEntry).
	ReleasedAccounts []identity.Released `json:"released_accounts"`
	// LastSync is what the last directory sync did, null before the first.
	LastSync *identity.SyncState `json:"last_sync"`
}

func directoryOut(d identity.Directory, linked int) directoryView {
	return directoryView{
		Enabled: d.Enabled, Host: d.Host, Port: d.Port, Security: d.Security, SkipVerify: d.SkipVerify,
		CACertificate: d.CACertificate, BindDN: d.BindDN, BindPasswordSet: d.SealedBindPassword != "", BaseDN: d.BaseDN,
		UserFilter: d.UserFilter, DirectBindDN: d.DirectBindDN, AttrUsername: d.AttrUsername, AttrEmail: d.AttrEmail,
		AttrName: d.AttrName, GroupBaseDN: d.GroupBaseDN, GroupFilter: d.GroupFilter, AttrGroupName: d.AttrGroupName,
		AttrEntryID: d.AttrEntryID, HoldBackPercent: d.HoldBackPercent, UncheckedAlertHours: d.UncheckedAlertHours,
		SyncHours: d.SyncHours, SyncCreate: d.SyncCreate, TimeoutSeconds: d.TimeoutSeconds, AllowedNetworks: d.AllowedNetworks, AutoCreate: d.AutoCreate,
		DefaultDepartmentID: routeutil.IDText(d.DefaultDepartment), DefaultRole: d.DefaultRole,
		GroupMap: rulesOut(d.Mapping()), LinkedAccounts: linked,
	}
}

func (h *handlers) answerDirectory(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	d, err := identity.LoadDirectory(ctx, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "directory", err)
		return
	}
	var n int
	if err := h.d.Store.QueryRow(ctx, `SELECT COUNT(*) FROM accounts WHERE identity_source = 'ldap'`).Scan(&n); err != nil {
		routeutil.Internal(w, r, "directory", err)
		return
	}
	out := directoryOut(d, n)
	if out.ReleasedAccounts, err = identity.ReleasedEntries(ctx, h.d.Store); err != nil {
		routeutil.Internal(w, r, "directory", err)
		return
	}
	last, ran, err := identity.ReadSyncState(ctx, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "directory", err)
		return
	}
	if ran {
		out.LastSync = &last
	}
	kit.OK(w, r, out)
}

// syncDirectory runs a directory sync now (identity.SyncDirectory), or with
// dry_run says what one would do. An admin who saw how many accounts'
// roles change sends accept_role_changes to let it.
func (h *handlers) syncDirectory(w http.ResponseWriter, r *http.Request) {
	var in struct {
		DryRun            bool `json:"dry_run"`
		AcceptRoleChanges bool `json:"accept_role_changes"`
	}
	if !kit.BindOptional(w, r, &in) {
		return
	}
	ctx := r.Context()
	if !in.DryRun {
		// Who asked for it; what it changes names the sync as its actor
		if err := auditlog.Write(ctx, h.d.Store, authn.Actor(r), auditlog.Entry{Action: "settings.ldap_sync_started", TargetType: "settings",
			TargetID: "ldap", Details: map[string]any{"accept_role_changes": in.AcceptRoleChanges}}); err != nil {
			routeutil.Internal(w, r, "directory sync", err)
			return
		}
	}
	got, err := h.id.SyncDirectory(ctx, identity.SyncRun{Dry: in.DryRun, AcceptRoles: in.AcceptRoleChanges})
	switch {
	case errors.Is(err, identity.ErrSyncOff):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.directory_sync_off", "directory_sync_off")
	case errors.Is(err, authn.ErrDirectoryDown):
		logging.Logf("identity", "directory sync: %v", err)
		routeutil.Fail(w, r, http.StatusServiceUnavailable, "api_errors.directory_unavailable", "directory_unavailable")
	case err != nil:
		routeutil.Internal(w, r, "directory sync", err)
	default:
		kit.OK(w, r, got)
	}
}

func (h *handlers) getDirectory(w http.ResponseWriter, r *http.Request) { h.answerDirectory(w, r) }

// directoryInput is the body of a change and of a test: every member is
// optional. bind_password is write-only: left out keeps it, "" removes
// it.
type directoryInput struct {
	Enabled             *bool        `json:"enabled"`
	Host                *string      `json:"host"`
	Port                *int         `json:"port"`
	Security            *string      `json:"security"`
	SkipVerify          *bool        `json:"skip_verify"`
	CACertificate       *string      `json:"ca_certificate"`
	BindDN              *string      `json:"bind_dn"`
	BindPassword        *string      `json:"bind_password"`
	BaseDN              *string      `json:"base_dn"`
	UserFilter          *string      `json:"user_filter"`
	DirectBindDN        *string      `json:"direct_bind_dn"`
	AttrUsername        *string      `json:"attr_username"`
	AttrEmail           *string      `json:"attr_email"`
	AttrName            *string      `json:"attr_name"`
	GroupBaseDN         *string      `json:"group_base_dn"`
	GroupFilter         *string      `json:"group_filter"`
	AttrGroupName       *string      `json:"attr_group_name"`
	AttrEntryID         *string      `json:"attr_entry_id"`
	HoldBackPercent     *int         `json:"hold_back_percent"`
	UncheckedAlertHours *int         `json:"unchecked_alert_hours"`
	SyncHours           *int         `json:"sync_hours"`
	SyncCreate          *bool        `json:"sync_create"`
	TimeoutSeconds      *int         `json:"timeout_seconds"`
	AllowedNetworks     *[]string    `json:"allowed_networks"`
	AutoCreate          *bool        `json:"auto_create"`
	DefaultDepartmentID *string      `json:"default_department_id"`
	DefaultRole         *string      `json:"default_role"`
	GroupMap            *[]groupRule `json:"group_map"`
	// Username is the person a test looks for (test only).
	Username string `json:"username"`
}

func (in directoryInput) apply(d *identity.Directory, sealer func(string) (string, error)) ([]string, error) {
	var changed []string
	str := func(name string, src *string, dst *string) {
		if src != nil && *src != *dst {
			*dst = *src
			changed = append(changed, name)
		}
	}
	boolean := func(name string, src *bool, dst *bool) {
		if src != nil && *src != *dst {
			*dst = *src
			changed = append(changed, name)
		}
	}
	num := func(name string, src *int, dst *int) {
		if src != nil && *src != *dst {
			*dst = *src
			changed = append(changed, name)
		}
	}
	boolean("enabled", in.Enabled, &d.Enabled)
	str("host", in.Host, &d.Host)
	num("port", in.Port, &d.Port)
	str("security", in.Security, &d.Security)
	boolean("skip_verify", in.SkipVerify, &d.SkipVerify)
	str("ca_certificate", in.CACertificate, &d.CACertificate)
	str("bind_dn", in.BindDN, &d.BindDN)
	if in.BindPassword != nil {
		if *in.BindPassword == "" {
			d.SealedBindPassword = ""
		} else {
			if len(*in.BindPassword) > 1000 {
				return nil, identity.ErrDirectory
			}
			sealed, err := sealer(*in.BindPassword)
			if err != nil {
				return nil, err
			}
			d.SealedBindPassword = sealed
		}
		changed = append(changed, "bind_password")
	}
	str("base_dn", in.BaseDN, &d.BaseDN)
	str("user_filter", in.UserFilter, &d.UserFilter)
	str("direct_bind_dn", in.DirectBindDN, &d.DirectBindDN)
	str("attr_username", in.AttrUsername, &d.AttrUsername)
	str("attr_email", in.AttrEmail, &d.AttrEmail)
	str("attr_name", in.AttrName, &d.AttrName)
	str("group_base_dn", in.GroupBaseDN, &d.GroupBaseDN)
	str("group_filter", in.GroupFilter, &d.GroupFilter)
	str("attr_group_name", in.AttrGroupName, &d.AttrGroupName)
	str("attr_entry_id", in.AttrEntryID, &d.AttrEntryID)
	num("hold_back_percent", in.HoldBackPercent, &d.HoldBackPercent)
	num("unchecked_alert_hours", in.UncheckedAlertHours, &d.UncheckedAlertHours)
	num("sync_hours", in.SyncHours, &d.SyncHours)
	boolean("sync_create", in.SyncCreate, &d.SyncCreate)
	num("timeout_seconds", in.TimeoutSeconds, &d.TimeoutSeconds)
	if in.AllowedNetworks != nil {
		d.AllowedNetworks = *in.AllowedNetworks
		changed = append(changed, "allowed_networks")
	}
	boolean("auto_create", in.AutoCreate, &d.AutoCreate)
	m := d.Mapping()
	mapChanged := false
	if in.DefaultDepartmentID != nil {
		id, _ := routeutil.ParseID(*in.DefaultDepartmentID)
		if id != m.DefaultDepartmentID {
			m.DefaultDepartmentID = id
			changed, mapChanged = append(changed, "default_department_id"), true
		}
	}
	if in.DefaultRole != nil && *in.DefaultRole != m.DefaultRole {
		m.DefaultRole = *in.DefaultRole
		changed, mapChanged = append(changed, "default_role"), true
	}
	if in.GroupMap != nil {
		m.Rules = rulesIn(*in.GroupMap)
		changed, mapChanged = append(changed, "group_map"), true
	}
	if mapChanged {
		d.SetMapping(m)
	}
	return changed, nil
}

func (h *handlers) saveDirectory(w http.ResponseWriter, r *http.Request) {
	var in directoryInput
	if !kit.Bind(w, r, &in) {
		return
	}
	ctx := r.Context()
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		d, err := identity.LoadDirectory(ctx, tx)
		if err != nil {
			return err
		}
		changed, err := in.apply(&d, h.id.Sealer().Seal)
		if err != nil {
			return err
		}
		if err := lifecycle.KeepOwner(ctx, tx, func() error {
			_, err := identity.SaveDirectory(ctx, tx, signinsettings.ProofOf(r), d, checker(r), h.id.Now())
			return err
		}); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "settings.ldap_changed", TargetType: "settings",
			TargetID: "ldap", Details: map[string]any{"changed": changed}})
	})
	if err != nil {
		if !settingError(w, r, err) {
			routeutil.Internal(w, r, "directory", err)
		}
		return
	}
	h.answerDirectory(w, r)
}

// testResult is what a directory test found.
type testResult struct {
	Found       bool     `json:"found"`
	Username    string   `json:"username"`
	DisplayName string   `json:"display_name"`
	Email       string   `json:"email"`
	DN          string   `json:"dn"`
	Groups      []string `json:"groups"`
	// EntryIDAttribute is the attribute of the person's entry id
	// (entryUUID, objectGUID), "" when the directory gave none: then
	// accounts follow their entry by its DN alone.
	EntryIDAttribute string `json:"entry_id_attribute"`
}

// testDirectory connects with the settings in the body over the saved
// ones, binds the service account and, with a username, finds that
// person and their groups. Nothing is saved.
func (h *handlers) testDirectory(w http.ResponseWriter, r *http.Request) {
	var in directoryInput
	if !kit.Bind(w, r, &in) {
		return
	}
	ctx := r.Context()
	d, err := identity.LoadDirectory(ctx, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "directory", err)
		return
	}
	saved := d
	if _, err := in.apply(&d, h.id.Sealer().Seal); err != nil {
		if !settingError(w, r, err) {
			routeutil.Internal(w, r, "directory", err)
		}
		return
	}
	d.Enabled = true
	err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		var err error
		d, err = identity.CheckDirectory(ctx, tx, d)
		return err
	})
	if err != nil {
		if !settingError(w, r, err) {
			routeutil.Internal(w, r, "directory", err)
		}
		return
	}
	// Whoever does not change the connection tests the saved one only
	if !identity.SameConnection(saved, d) && !signinsettings.OwnerOnly(w, r) {
		return
	}
	// A test of another server than the saved one carries its own bind
	// password: the stored one goes only to the server it was saved for,
	// for every caller (decision P151b)
	if saved.SealedBindPassword != "" && in.BindPassword == nil && !identity.SameServer(saved, d) {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.directory_password_required", "directory_password_required")
		return
	}
	cfg, err := h.id.LDAPConfig(d)
	if err != nil {
		routeutil.Internal(w, r, "directory", err)
		return
	}
	tctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	res, err := ldap.Test(tctx, cfg, identity.Dialer(d), in.Username)
	if errors.Is(err, ldap.ErrGroups) {
		// The directory answers, but not this search: the settings it is
		// made of and the directory's own words
		_, words, _ := strings.Cut(err.Error(), ldap.ErrGroups.Error()+": ")
		kit.FailCode(w, r, http.StatusBadGateway, fmt.Sprintf("%s, %s: %s", kit.T(r, "identity.group_base_dn", nil),
			kit.T(r, "identity.group_filter", nil), strings.Join(strings.Fields(strings.ReplaceAll(words, "\x00", " ")), " ")), "directory_unreachable")
		return
	}
	if err != nil {
		key, code := "api_errors.directory_unreachable", "directory_unreachable"
		if strings.Contains(err.Error(), "bind") {
			key, code = "api_errors.directory_bind_failed", "directory_bind_failed"
		}
		reachError(w, r, err, key, code)
		return
	}
	out := testResult{Found: res.Found, Groups: []string{}}
	if res.Found {
		p := res.Person
		out.Username, out.DisplayName, out.Email, out.DN = p.Username, p.DisplayName, p.Email, p.DN
		attr := ldap.IDAttribute(p.EntryID)
		for _, name := range append([]string{d.AttrEntryID}, ldap.DetectedIDAttrs...) {
			if attr != "" && strings.EqualFold(name, attr) {
				out.EntryIDAttribute = name
				break
			}
		}
		out.Groups = append(out.Groups, p.GroupNames...)
		for _, g := range p.Groups {
			if len(p.GroupNames) == 0 {
				out.Groups = append(out.Groups, g)
			}
		}
	}
	kit.OK(w, r, out)
}
