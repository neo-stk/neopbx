package identity

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/ssrfguard"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// GroupRule is one entry of a group map: people in Group get Role, in
// DepartmentID for a department role (0 for a system role).
type GroupRule struct {
	Group        string
	Role         string
	DepartmentID int64
}

// Mapping is how a directory or a provider turns a person's groups into
// roles: the rules, and the department and role of a person no rule
// matches.
type Mapping struct {
	Rules               []GroupRule
	DefaultDepartmentID int64
	DefaultRole         string
}

// Provider is an OpenID Connect provider.
type Provider struct {
	ID       int64
	Name     string
	Enabled  bool
	Position int
	// IssuerURL is the provider's issuer; discovery reads its
	// /.well-known/openid-configuration.
	IssuerURL string
	ClientID  string
	// SealedSecret is the client secret sealed with the server's secret,
	// "" for a public client.
	SealedSecret string
	// Scopes are separated by spaces; openid is always sent.
	Scopes  string
	UsePKCE bool
	// Endpoints typed by an admin; each wins over discovery.
	AuthorizationURL, TokenURL, UserinfoURL, JWKSURL, EndSessionURL string
	// AllowedNetworks are the private networks the server may reach the
	// provider in (console/ssrfguard).
	AllowedNetworks []string
	// The claims of the name, e-mail address, display name and groups.
	ClaimUsername, ClaimEmail, ClaimName, ClaimGroups string
	// AutoProvision makes an account for a person without one.
	AutoProvision bool
	// LinkByEmail links a local account whose e-mail address is the
	// person's verified one.
	LinkByEmail bool
	Mapping     Mapping
	// SignOutAtProvider sends the browser to the provider's sign-out after
	// the console's.
	SignOutAtProvider bool
	// FreshSignInDays: an account of the provider must have signed in at
	// the provider within this many days, else its passkeys, sessions,
	// app sessions and API tokens stop until it does (0: off).
	FreshSignInDays int
	// RefreshCheckHours: the server asks the provider this often whether
	// each person may still sign in, with the refresh token of their last
	// sign-in (0: never; refresh.go).
	RefreshCheckHours int
	// RefreshTokenSent says whether the last sign-in brought one:
	// RefreshTokenSent, RefreshTokenMissing or RefreshTokenUnknown.
	RefreshTokenSent string
	CreatedAt        httpx.Time
	UpdatedAt        httpx.Time
	IconSHA256       string
	// AuthTimeClaim says whether the ID token of the last sign-in through
	// the provider carried auth_time: AuthTimeSent, AuthTimeMissing, or
	// AuthTimeUnknown before the first. Nothing else of the token is kept.
	AuthTimeClaim string
}

// The values of Provider.AuthTimeClaim.
const (
	AuthTimeUnknown = "unknown"
	AuthTimeSent    = "sent"
	AuthTimeMissing = "missing"
)

const providerColumns = `id, name, enabled, position, issuer_url, client_id, client_secret, scopes, use_pkce,
	authorization_url, token_url, userinfo_url, jwks_url, end_session_url, allowed_networks,
	claim_username, claim_email, claim_name, claim_groups, auto_provision, link_by_email,
	default_department_id, default_role, group_map, sign_out_at_provider, created_at, updated_at, icon_sha256, fresh_sign_in_days, auth_time_claim,
	refresh_check_hours, refresh_token_sent`

func scanProvider(s interface{ Scan(...any) error }) (Provider, error) {
	var p Provider
	var enabled, pkce, auto, link, signOut int
	var networks, groupMap string
	var dept sql.NullInt64
	err := s.Scan(&p.ID, &p.Name, &enabled, &p.Position, &p.IssuerURL, &p.ClientID, &p.SealedSecret, &p.Scopes, &pkce,
		&p.AuthorizationURL, &p.TokenURL, &p.UserinfoURL, &p.JWKSURL, &p.EndSessionURL, &networks,
		&p.ClaimUsername, &p.ClaimEmail, &p.ClaimName, &p.ClaimGroups, &auto, &link,
		&dept, &p.Mapping.DefaultRole, &groupMap, &signOut, &p.CreatedAt, &p.UpdatedAt, &p.IconSHA256, &p.FreshSignInDays, &p.AuthTimeClaim,
		&p.RefreshCheckHours, &p.RefreshTokenSent)
	if err != nil {
		return Provider{}, err
	}
	p.Enabled, p.UsePKCE, p.AutoProvision, p.LinkByEmail, p.SignOutAtProvider = enabled == 1, pkce == 1, auto == 1, link == 1, signOut == 1
	p.AllowedNetworks = splitList(networks)
	p.Mapping.DefaultDepartmentID = dept.Int64
	p.Mapping.Rules, err = decodeRules(groupMap)
	return p, err
}

// storedRule is a rule as group_map and ldap.directory hold it.
type storedRule struct {
	Group        string `json:"group"`
	Role         string `json:"role"`
	DepartmentID int64  `json:"department_id,omitempty"`
}

func decodeRules(raw string) ([]GroupRule, error) {
	var list []storedRule
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return nil, fmt.Errorf("identity: a group map: %w", err)
	}
	out := make([]GroupRule, 0, len(list))
	for _, r := range list {
		out = append(out, GroupRule(r))
	}
	return out, nil
}

func encodeRules(rules []GroupRule) string {
	list := make([]storedRule, 0, len(rules))
	for _, r := range rules {
		list = append(list, storedRule(r))
	}
	b, _ := json.Marshal(list)
	return string(b)
}

func splitList(s string) []string {
	out := []string{}
	for _, part := range strings.Split(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func flag(b bool) int {
	if b {
		return 1
	}
	return 0
}

// ListProviders lists the providers in sign-in button order.
func ListProviders(ctx context.Context, q store.Querier, limit, offset int) ([]Provider, int, error) {
	var total int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM oidc_providers`).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := q.Query(ctx, `SELECT `+providerColumns+` FROM oidc_providers ORDER BY position, lower(name), id LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Provider{}
	for rows.Next() {
		p, err := scanProvider(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, p)
	}
	return out, total, rows.Err()
}

// GetProvider reads one provider.
func GetProvider(ctx context.Context, q store.Querier, id int64) (Provider, bool, error) {
	p, err := scanProvider(q.QueryRow(ctx, `SELECT `+providerColumns+` FROM oidc_providers WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Provider{}, false, nil
	}
	if err != nil {
		return Provider{}, false, fmt.Errorf("read provider %d: %w", id, err)
	}
	return p, true, nil
}

// The refusals of a provider's or the directory's settings. Each is a
// code of the API.
var (
	ErrName            = errors.New("provider_name_invalid")
	ErrNameTaken       = errors.New("provider_name_taken")
	ErrIssuer          = errors.New("issuer_invalid")
	ErrClientID        = errors.New("client_id_required")
	ErrEndpoint        = errors.New("endpoint_invalid")
	ErrNetworks        = errors.New("networks_invalid")
	ErrClaim           = errors.New("claim_invalid")
	ErrScopes          = errors.New("scopes_invalid")
	ErrFreshSignIn     = errors.New("fresh_sign_in_invalid")
	ErrRefreshCheck    = errors.New("refresh_check_invalid")
	ErrDefaultRole     = errors.New("default_role_invalid")
	ErrGroupMap        = errors.New("group_map_invalid")
	ErrOwnerOnly       = errors.New("only_owner_assigns")
	ErrDirectory       = errors.New("directory_settings_invalid")
	ErrCACertificate   = errors.New("ca_certificate_invalid")
	ErrSyncHours       = errors.New("directory_sync_hours_invalid")
	ErrSyncNeedsSearch = errors.New("directory_sync_needs_search")
	ErrProviderInUse   = errors.New("provider_in_use")
	ErrProviderMissing = errors.New("provider_not_found")
	// ErrBindPassword and ErrClientSecret refuse a save that would send a
	// stored password or secret to another server than it was saved for
	ErrBindPassword = errors.New("directory_password_required")
	ErrClientSecret = errors.New("client_secret_required")
	// ErrOwnerSetting refuses a change only an owner makes (signinsettings.OwnerOnly)
	ErrOwnerSetting = errors.New("owner_only_setting")
)

var claimShape = regexp.MustCompile(`^[A-Za-z0-9_.:/-]{1,100}$`)

// checkName refuses a name that is empty or longer than 80 characters.
func checkName(s string) error {
	if n := utf8.RuneCountInString(strings.TrimSpace(s)); n == 0 || n > 80 {
		return ErrName
	}
	return nil
}

// checkNetworks reads the allowed networks.
func checkNetworks(list []string) ([]string, error) {
	nets, err := ssrfguard.ParseNetworks(list)
	if err != nil || len(nets) > 50 {
		return nil, ErrNetworks
	}
	return ssrfguard.FormatNetworks(nets), nil
}

// checkURL reads an endpoint: https, or http when private networks are
// allowed (a provider in a lab), "" when empty and optional.
func checkURL(raw string, allowHTTP, required bool, err error) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		if required {
			return "", err
		}
		return "", nil
	}
	if len(raw) > 2000 {
		return "", err
	}
	if _, e := ssrfguard.CheckURL(raw, allowHTTP); e != nil {
		return "", err
	}
	return raw, nil
}

// KnownAddresses reports whether a saved provider has the addresses of p.
func KnownAddresses(ctx context.Context, q store.Querier, p Provider) (bool, error) {
	list, _, err := ListProviders(ctx, q, 1000, 0)
	return slices.ContainsFunc(list, func(s Provider) bool { return SameAddresses(s, p) }), err
}

// Checker answers what the mapping checks need from the request: whether
// the saving account may give system roles.
type Checker struct {
	// MayAssignSystem is set for the owner.
	MayAssignSystem bool
	// Owner is set for an owner, who alone changes the addresses of a provider
	// and the directory's connection (ErrOwnerSetting).
	Owner bool
}

// SameAddresses reports whether two settings of a provider send people, and the
// server, to the same addresses.
func SameAddresses(a, b Provider) bool {
	return a.IssuerURL == b.IssuerURL && a.AuthorizationURL == b.AuthorizationURL && a.TokenURL == b.TokenURL &&
		a.UserinfoURL == b.UserinfoURL && a.JWKSURL == b.JWKSURL && a.EndSessionURL == b.EndSessionURL
}

// checkMapping refuses rules with an unknown role or department, the
// owner role, a department role without a department, and system roles
// unless the saving account is the owner.
func checkMapping(ctx context.Context, q store.Querier, m Mapping, c Checker) (Mapping, error) {
	m.DefaultRole = strings.TrimSpace(m.DefaultRole)
	info, ok, err := access.FindRole(ctx, q, m.DefaultRole)
	if err != nil {
		return m, err
	}
	if !ok || info.System() {
		return m, ErrDefaultRole
	}
	if _, found, err := access.GetDepartment(ctx, q, m.DefaultDepartmentID); err != nil {
		return m, err
	} else if !found {
		return m, ErrDefaultRole
	}
	if len(m.Rules) > 200 {
		return m, ErrGroupMap
	}
	out := make([]GroupRule, 0, len(m.Rules))
	for _, r := range m.Rules {
		r.Group, r.Role = strings.TrimSpace(r.Group), strings.TrimSpace(r.Role)
		if r.Group == "" || utf8.RuneCountInString(r.Group) > 500 {
			return m, ErrGroupMap
		}
		info, ok, err := access.FindRole(ctx, q, r.Role)
		if err != nil {
			return m, err
		}
		if !ok || info.Base.Fixed {
			return m, ErrGroupMap
		}
		if info.System() {
			if !c.MayAssignSystem {
				return m, ErrOwnerOnly
			}
			r.DepartmentID = 0
		} else {
			if _, found, err := access.GetDepartment(ctx, q, r.DepartmentID); err != nil {
				return m, err
			} else if !found {
				return m, ErrGroupMap
			}
		}
		out = append(out, r)
	}
	m.Rules = out
	return m, nil
}

// systemRulesOf are the rules that give system roles, for the check that
// only the owner changes them.
func systemRulesOf(ctx context.Context, q store.Querier, rules []GroupRule) ([]GroupRule, error) {
	var out []GroupRule
	for _, r := range rules {
		info, ok, err := access.FindRole(ctx, q, r.Role)
		if err != nil {
			return nil, err
		}
		if ok && info.System() {
			out = append(out, GroupRule{Group: r.Group, Role: r.Role})
		}
	}
	return out, nil
}

// sameRules reports whether two lists hold the same rules in any order.
func sameRules(a, b []GroupRule) bool {
	if len(a) != len(b) {
		return false
	}
	seen := map[GroupRule]int{}
	for _, r := range a {
		seen[r]++
	}
	for _, r := range b {
		if seen[r] == 0 {
			return false
		}
		seen[r]--
	}
	return true
}

// checkProvider brings the fields into their stored form and refuses
// what does not read.
func checkProvider(ctx context.Context, q store.Querier, p Provider, c Checker) (Provider, error) {
	p.Name = strings.TrimSpace(p.Name)
	if err := checkName(p.Name); err != nil {
		return p, err
	}
	nets, err := checkNetworks(p.AllowedNetworks)
	if err != nil {
		return p, err
	}
	p.AllowedNetworks = nets
	allowHTTP := len(nets) > 0
	if p.IssuerURL, err = checkURL(p.IssuerURL, allowHTTP, true, ErrIssuer); err != nil {
		return p, err
	}
	p.ClientID = strings.TrimSpace(p.ClientID)
	if p.ClientID == "" || len(p.ClientID) > 500 {
		return p, ErrClientID
	}
	for _, f := range []*string{&p.AuthorizationURL, &p.TokenURL, &p.UserinfoURL, &p.JWKSURL, &p.EndSessionURL} {
		if *f, err = checkURL(*f, allowHTTP, false, ErrEndpoint); err != nil {
			return p, err
		}
	}
	scopes := strings.Fields(p.Scopes)
	if len(scopes) > 30 || len(p.Scopes) > 1000 {
		return p, ErrScopes
	}
	for _, s := range scopes {
		if !claimShape.MatchString(s) {
			return p, ErrScopes
		}
	}
	p.Scopes = strings.Join(scopes, " ")
	if p.Scopes == "" {
		p.Scopes = "openid profile email"
	}
	for _, f := range []*string{&p.ClaimUsername, &p.ClaimEmail, &p.ClaimName, &p.ClaimGroups} {
		*f = strings.TrimSpace(*f)
		if !claimShape.MatchString(*f) {
			return p, ErrClaim
		}
	}
	if p.FreshSignInDays < 0 || p.FreshSignInDays > MaxFreshSignInDays {
		return p, ErrFreshSignIn
	}
	if p.RefreshCheckHours < 0 || p.RefreshCheckHours > MaxRefreshCheckHours {
		return p, ErrRefreshCheck
	}
	if p.Mapping, err = checkMapping(ctx, q, p.Mapping, c); err != nil {
		return p, err
	}
	return p, nil
}

// MaxFreshSignInDays is the longest FreshSignInDays.
const MaxFreshSignInDays = 3650

// CreateProvider adds a provider and returns its id.
func CreateProvider(ctx context.Context, tx *store.Tx, proof signinproof.Proof, p Provider, c Checker, now time.Time) (int64, error) {
	if err := signinproof.Require(proof); err != nil {
		return 0, err
	}
	if !c.Owner {
		return 0, ErrOwnerSetting
	}
	p, err := checkProvider(ctx, tx, p, c)
	if err != nil {
		return 0, err
	}
	if err := nameFree(ctx, tx, p.Name, 0); err != nil {
		return 0, err
	}
	var pos int
	if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(position), 0) + 1 FROM oidc_providers`).Scan(&pos); err != nil {
		return 0, err
	}
	t := store.TimeValue(now)
	return tx.Insert(ctx, `INSERT INTO oidc_providers (name, enabled, position, issuer_url, client_id, client_secret, scopes, use_pkce,
		authorization_url, token_url, userinfo_url, jwks_url, end_session_url, allowed_networks,
		claim_username, claim_email, claim_name, claim_groups, auto_provision, link_by_email,
		default_department_id, default_role, group_map, sign_out_at_provider, fresh_sign_in_days, refresh_check_hours, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.Name, flag(p.Enabled), pos, p.IssuerURL, p.ClientID, p.SealedSecret, p.Scopes, flag(p.UsePKCE),
		p.AuthorizationURL, p.TokenURL, p.UserinfoURL, p.JWKSURL, p.EndSessionURL, strings.Join(p.AllowedNetworks, ","),
		p.ClaimUsername, p.ClaimEmail, p.ClaimName, p.ClaimGroups, flag(p.AutoProvision), flag(p.LinkByEmail),
		p.Mapping.DefaultDepartmentID, p.Mapping.DefaultRole, encodeRules(p.Mapping.Rules), flag(p.SignOutAtProvider), p.FreshSignInDays, p.RefreshCheckHours, t, t)
}

// UpdateProvider saves a provider. Only the owner may change the rules
// that give system roles; other rules keep any system rules as they were. A
// change of the issuer or the token address needs a new client secret
// (ErrClientSecret); p is the provider as read in tx, with the changes.
func UpdateProvider(ctx context.Context, tx *store.Tx, proof signinproof.Proof, p Provider, c Checker, now time.Time) error {
	if err := signinproof.Require(proof); err != nil {
		return err
	}
	old, found, err := GetProvider(ctx, tx, p.ID)
	if err != nil {
		return err
	}
	if !found {
		return ErrProviderMissing
	}
	if !c.MayAssignSystem {
		before, err := systemRulesOf(ctx, tx, old.Mapping.Rules)
		if err != nil {
			return err
		}
		after, err := systemRulesOf(ctx, tx, p.Mapping.Rules)
		if err != nil {
			return err
		}
		if !sameRules(before, after) {
			return ErrOwnerOnly
		}
		c.MayAssignSystem = true
	}
	p, err = checkProvider(ctx, tx, p, c)
	if err != nil {
		return err
	}
	if !c.Owner {
		mapped, err := systemRulesOf(ctx, tx, old.Mapping.Rules)
		if err != nil {
			return err
		}
		if !SameAddresses(old, p) || len(mapped) > 0 && p.ClaimGroups != old.ClaimGroups {
			return ErrOwnerSetting
		}
	}
	// The stored client secret goes to the token address, typed or found at the
	// issuer, it was saved for and to no other (decision P151b)
	if p.SealedSecret != "" && p.SealedSecret == old.SealedSecret && (p.IssuerURL != old.IssuerURL || p.TokenURL != old.TokenURL) {
		return ErrClientSecret
	}
	if err := nameFree(ctx, tx, p.Name, p.ID); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE oidc_providers SET name = ?, enabled = ?, position = ?, issuer_url = ?, client_id = ?, client_secret = ?,
		scopes = ?, use_pkce = ?, authorization_url = ?, token_url = ?, userinfo_url = ?, jwks_url = ?, end_session_url = ?,
		allowed_networks = ?, claim_username = ?, claim_email = ?, claim_name = ?, claim_groups = ?, auto_provision = ?,
		link_by_email = ?, default_department_id = ?, default_role = ?, group_map = ?, sign_out_at_provider = ?, fresh_sign_in_days = ?,
		refresh_check_hours = ?, updated_at = ? WHERE id = ?`,
		p.Name, flag(p.Enabled), p.Position, p.IssuerURL, p.ClientID, p.SealedSecret, p.Scopes, flag(p.UsePKCE),
		p.AuthorizationURL, p.TokenURL, p.UserinfoURL, p.JWKSURL, p.EndSessionURL, strings.Join(p.AllowedNetworks, ","),
		p.ClaimUsername, p.ClaimEmail, p.ClaimName, p.ClaimGroups, flag(p.AutoProvision), flag(p.LinkByEmail),
		p.Mapping.DefaultDepartmentID, p.Mapping.DefaultRole, encodeRules(p.Mapping.Rules), flag(p.SignOutAtProvider),
		p.FreshSignInDays, p.RefreshCheckHours, store.TimeValue(now), p.ID)
	if err != nil {
		return err
	}
	// A refresh token goes only to the provider and client that made it,
	// and none is kept while the server does not ask
	if !sameGranter(p, old) || p.Scopes != old.Scopes || p.ClaimGroups != old.ClaimGroups {
		if err := store.DropConfig(ctx, tx, groupsKey(p.ID)); err != nil {
			return err
		}
	}
	if p.RefreshCheckHours == 0 || !sameGranter(p, old) {
		if _, err := tx.Exec(ctx, `DELETE FROM oidc_refresh_tokens WHERE provider_id = ?`, p.ID); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE oidc_providers SET refresh_token_sent = ? WHERE id = ?`, RefreshTokenUnknown, p.ID)
	}
	return err
}

func nameFree(ctx context.Context, q store.Querier, name string, except int64) error {
	taken, err := store.NameTaken(ctx, q, "oidc_providers", name, except, "")
	if err != nil {
		return err
	}
	if taken {
		return ErrNameTaken
	}
	return nil
}

// LinkedAccounts counts the accounts that sign in through the provider.
func LinkedAccounts(ctx context.Context, q store.Querier, id int64) (int, error) {
	var n int
	err := q.QueryRow(ctx, `SELECT COUNT(*) FROM accounts WHERE identity_source = 'oidc' AND identity_provider_id = ?`, id).Scan(&n)
	return n, err
}

// AccountsStopping counts the provider's active accounts that would stop
// at once if FreshSignInDays became days (#1109): the ones whose last
// sign-in there is too old for it, but not for the value p has now.
func AccountsStopping(ctx context.Context, q store.Querier, p Provider, days int, now time.Time) (int, error) {
	rows, err := q.Query(ctx, `SELECT provider_signed_in_at FROM accounts WHERE identity_source = 'oidc' AND identity_provider_id = ?
		AND status = ?`, p.ID, access.StatusActive)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var at httpx.Time
		if err := rows.Scan(&at); err != nil {
			return 0, err
		}
		if auth.ProviderSignInStale(at.Time, now, days) && !auth.ProviderSignInStale(at.Time, now, p.FreshSignInDays) {
			n++
		}
	}
	return n, rows.Err()
}

// DeleteProvider removes a provider no account signs in through.
func DeleteProvider(ctx context.Context, tx *store.Tx, proof signinproof.Proof, id int64) error {
	if err := signinproof.Require(proof); err != nil {
		return err
	}
	n, err := LinkedAccounts(ctx, tx, id)
	if err != nil {
		return err
	}
	if n > 0 {
		return ErrProviderInUse
	}
	if _, err := tx.Exec(ctx, `UPDATE sessions SET identity_provider_id = NULL WHERE identity_provider_id = ?`, id); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `DELETE FROM oidc_providers WHERE id = ?`, id)
	return err
}
