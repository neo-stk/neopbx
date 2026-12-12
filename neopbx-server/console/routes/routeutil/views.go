package routeutil

import (
	"context"
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/auth/oidc"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Membership is an account's place in a department.
type Membership struct {
	DepartmentID   string `json:"department_id"`
	DepartmentName string `json:"department_name"`
	Role           string `json:"role"`
	RoleLabel      string `json:"role_label"`
}

// User is an account as the API answers it. It never holds a password
// hash, a second-factor secret or recovery codes.
type User struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Email       string `json:"email"`
	// EmailConfirmed says the address was proven to be the account's
	// (authn.Account.EmailConfirmed); false for an empty one.
	EmailConfirmed bool   `json:"email_confirmed"`
	FirstName      string `json:"first_name"`
	LastName       string `json:"last_name"`
	Language       string `json:"language"`
	TimeZone       string `json:"time_zone"`
	Formats        string `json:"formats"`
	Clock          string `json:"clock"`
	Status         string `json:"status"`
	IdentitySource string `json:"identity_source"`
	// IdentityProviderID and IdentityProviderName name the OpenID Connect
	// provider of an oidc account; both "" for other accounts.
	IdentityProviderID   string `json:"identity_provider_id"`
	IdentityProviderName string `json:"identity_provider_name"`
	// IdentityProviderKind names a provider the console's help knows by
	// its issuer (oidc.ProviderKind), "" for others and other accounts.
	IdentityProviderKind string       `json:"identity_provider_kind"`
	SystemRole           string       `json:"system_role"`
	SystemRoleLabel      string       `json:"system_role_label"`
	SecondFactor         string       `json:"second_factor"`
	HasPassword          bool         `json:"has_password"`
	Memberships          []Membership `json:"memberships"`
	LastSignInAt         *httpx.Time  `json:"last_sign_in_at"`
	PasswordChangedAt    *httpx.Time  `json:"password_changed_at"`
	DisabledAt           *httpx.Time  `json:"disabled_at"`
	CreatedAt            httpx.Time   `json:"created_at"`
	UpdatedAt            httpx.Time   `json:"updated_at"`
}

// RoleLabel is a role's name for people: a built-in role's in the request
// language, a custom role's own, "" for none.
func RoleLabel(ctx context.Context, r *http.Request, q store.Querier, key string) string {
	if key == "" {
		return ""
	}
	if _, ok := auth.BuiltIn(key); ok {
		return kit.T(r, "server.roles."+key, nil)
	}
	var name string
	if err := q.QueryRow(ctx, `SELECT name FROM custom_roles WHERE key = ?`, key).Scan(&name); err != nil {
		return key
	}
	return name
}

// UserOf builds the view of an account with its memberships.
func UserOf(ctx context.Context, r *http.Request, q store.Querier, a authn.Account) (User, error) {
	list, err := UsersOf(ctx, r, q, []authn.Account{a})
	if err != nil {
		return User{}, err
	}
	return list[0], nil
}

// UsersOf builds the views of accounts with their memberships, in the
// order given, with the same few queries for one account or five hundred:
// the memberships, the names of custom roles and of the sign-in providers
// of all of them at once.
func UsersOf(ctx context.Context, r *http.Request, q store.Querier, accounts []authn.Account) ([]User, error) {
	out := make([]User, len(accounts))
	if len(accounts) == 0 {
		return out, nil
	}
	index := make(map[int64]int, len(accounts))
	ids := make([]int64, 0, len(accounts))
	var providers []int64
	for i, a := range accounts {
		out[i] = User{
			ID: IDText(a.ID), Username: a.Username, DisplayName: a.DisplayName(), Email: a.Email, EmailConfirmed: a.EmailConfirmed,
			FirstName: a.FirstName, LastName: a.LastName, Language: a.Language, TimeZone: a.TimeZone,
			Formats: a.Formats, Clock: a.Clock, Status: a.Status, IdentitySource: a.IdentitySource,
			SystemRole: a.SystemRole, SecondFactor: a.SecondFactor, HasPassword: a.PasswordHash != "",
			Memberships: []Membership{}, LastSignInAt: Pointer(a.LastSignInAt), PasswordChangedAt: Pointer(a.PasswordChangedAt),
			DisabledAt: Pointer(a.DisabledAt), CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt,
		}
		if a.IdentityProviderID > 0 {
			out[i].IdentityProviderID = IDText(a.IdentityProviderID)
			providers = append(providers, a.IdentityProviderID)
		}
		if _, seen := index[a.ID]; !seen {
			index[a.ID] = i
			ids = append(ids, a.ID)
		}
	}
	if len(providers) > 0 {
		in, args := store.In(providers)
		names, kinds := map[string]string{}, map[string]string{}
		if err := eachRow(ctx, q, `SELECT id, name, issuer_url FROM oidc_providers WHERE id IN `+in, args, func(s scanner) error {
			var id int64
			var name, issuer string
			if err := s.Scan(&id, &name, &issuer); err != nil {
				return err
			}
			names[IDText(id)] = name
			kinds[IDText(id)] = oidc.ProviderKind(issuer)
			return nil
		}); err != nil {
			return nil, err
		}
		for i := range out {
			out[i].IdentityProviderName = names[out[i].IdentityProviderID]
			out[i].IdentityProviderKind = kinds[out[i].IdentityProviderID]
		}
	}
	in, args := store.In(ids)
	if err := eachRow(ctx, q, `SELECT m.account_id, m.department_id, d.name, m.role FROM memberships m JOIN departments d ON d.id = m.department_id
		WHERE m.account_id IN `+in+` ORDER BY lower(d.name), d.id`, args, func(s scanner) error {
		var account, dept int64
		var m Membership
		if err := s.Scan(&account, &dept, &m.DepartmentName, &m.Role); err != nil {
			return err
		}
		m.DepartmentID = IDText(dept)
		i := index[account]
		out[i].Memberships = append(out[i].Memberships, m)
		return nil
	}); err != nil {
		return nil, err
	}
	labels, err := roleLabels(ctx, r, q, out)
	if err != nil {
		return nil, err
	}
	for i := range out {
		u := &out[i]
		if j := index[accounts[i].ID]; j != i {
			// The same account twice: the second copy takes the first's memberships
			u.Memberships = append([]Membership{}, out[j].Memberships...)
		}
		u.SystemRoleLabel = labels[u.SystemRole]
		for k := range u.Memberships {
			u.Memberships[k].RoleLabel = labels[u.Memberships[k].Role]
		}
	}
	return out, nil
}

// roleLabels names every role the users hold, as RoleLabel does, with at
// most one query for the custom ones.
func roleLabels(ctx context.Context, r *http.Request, q store.Querier, users []User) (map[string]string, error) {
	labels := map[string]string{"": ""}
	var custom []string
	add := func(key string) {
		if _, done := labels[key]; done {
			return
		}
		if _, ok := auth.BuiltIn(key); ok {
			labels[key] = kit.T(r, "server.roles."+key, nil)
			return
		}
		// A custom role's own name, else its key
		labels[key] = key
		custom = append(custom, key)
	}
	for _, u := range users {
		add(u.SystemRole)
		for _, m := range u.Memberships {
			add(m.Role)
		}
	}
	if len(custom) == 0 {
		return labels, nil
	}
	in, args := store.In(custom)
	err := eachRow(ctx, q, `SELECT key, name FROM custom_roles WHERE key IN `+in, args, func(s scanner) error {
		var key, name string
		if err := s.Scan(&key, &name); err != nil {
			return err
		}
		labels[key] = name
		return nil
	})
	return labels, err
}

type scanner interface{ Scan(...any) error }

// eachRow runs a query and hands each row to fn.
func eachRow(ctx context.Context, q store.Querier, query string, args []any, fn func(scanner) error) error {
	rows, err := q.Query(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := fn(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}
