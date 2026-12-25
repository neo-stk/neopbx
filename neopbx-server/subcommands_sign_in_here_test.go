package main

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/identity"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// Root on the server lets an owner of a provider or the directory back in
// with reset-password --sign-in-here.
func TestResetPasswordLetsAnOwnerOfAProviderSignInHere(t *testing.T) {
	for _, dialect := range []string{"sqlite", "postgres"} {
		for _, source := range []string{authn.SourceOIDC, authn.SourceLDAP} {
			t.Run(dialect+" "+source, func(t *testing.T) {
				isolate(t)
				if dialect == "postgres" {
					if os.Getenv(storetest.PostgresEnv) == "" {
						t.Skipf("%s is not set", storetest.PostgresEnv)
					}
					t.Setenv("NEOPBX_DATABASE_URL", migratedPostgres(t))
				}
				signInHere(t, source)
			})
		}
	}
}

func signInHere(t *testing.T, source string) {
	db := account(t)
	ctx := context.Background()
	now := time.Now()
	person := identity.Person{Source: source, ExternalID: "uid=olivia,ou=people,dc=fernhill,dc=test", EntryID: "e-1", Username: "olivia",
		Email: "olivia@fernhill.test", EmailVerified: true}
	through := "the directory"
	err := db.InTx(ctx, func(tx *store.Tx) error {
		var provider any
		if source == authn.SourceOIDC {
			through, person.ExternalID, person.EntryID = "Fernhill Login", "sub-1", ""
			if err := tx.QueryRow(ctx, `INSERT INTO oidc_providers (name, enabled, issuer_url, client_id, created_at, updated_at)
				VALUES ('Fernhill Login', 1, 'https://login.fernhill.test', 'neopbx', ?, ?) RETURNING id`,
				store.TimeValue(now), store.TimeValue(now)).Scan(&person.ProviderID); err != nil {
				return err
			}
			provider = person.ProviderID
		}
		a, _, err := authn.FindAccount(ctx, tx, "olivia")
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE accounts SET identity_source = ?, identity_provider_id = ?, external_id = ?, directory_entry_id = ?,
			password_hash = '', email = ?, email_confirmed = 1, provider_signed_in_at = ?, provider_sign_in_due = ? WHERE id = ?`,
			source, provider, person.ExternalID, person.EntryID, person.Email, store.TimeValue(now), store.TimeValue(now), a.ID); err != nil {
			return err
		}
		if provider != nil {
			if _, err := tx.Exec(ctx, `INSERT INTO oidc_refresh_tokens (account_id, provider_id, sealed_token, checked_at) VALUES (?, ?, 'x', ?)`,
				a.ID, provider, store.TimeValue(now)); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO passkeys (account_id, credential_id, rp_id, name, record, passwordless, created_at)
			VALUES (?, 'c1', 'pbx.example.com', 'Key', '{}', 1, ?)`, a.ID, store.TimeValue(now)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO api_tokens (public_id, token_hash, account_id, name, full_access, permissions, read_only, purpose, created_at)
			VALUES ('p1', 'h1', ?, 'Script', 1, '[]', 0, '', ?)`, a.ID, store.TimeValue(now)); err != nil {
			return err
		}
		_, err = authn.CreateAccount(ctx, tx, signinproof.ForTest(), authn.NewAccount{Username: "aaron", SystemRole: auth.RoleSystemAdmin,
			IdentitySource: source, IdentityProviderID: person.ProviderID, ExternalID: "uid=aaron,ou=people,dc=fernhill,dc=test"}, now)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	find := func(name string) authn.Account {
		t.Helper()
		a, found, err := authn.FindAccount(ctx, db, name)
		if err != nil || !found {
			t.Fatalf("%s: %v %v", name, found, err)
		}
		return a
	}
	count := func(query string) (n int) {
		t.Helper()
		if err := db.QueryRow(ctx, query).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	// Without the option it names it, and changes nothing. Nobody but an
	// owner gets it.
	for _, c := range []struct {
		args []string
		says string
	}{
		{[]string{"olivia"}, "add --sign-in-here"},
		{[]string{"aaron"}, "An owner can change that"},
		{[]string{"aaron", "--sign-in-here"}, "An owner can change that"},
	} {
		var out, errOut bytes.Buffer
		if code := resetPassword(c.args, strings.NewReader(""), &out, &errOut); code != exitFailed || out.Len() != 0 ||
			!strings.Contains(errOut.String(), c.says) || !strings.Contains(errOut.String(), "through "+through) {
			t.Errorf("%v: %d %q %q", c.args, code, out.String(), errOut.String())
		}
		if a := find(c.args[0]); a.IdentitySource != source || a.PasswordHash != "" {
			t.Errorf("%v changed the account: %s", c.args, a.IdentitySource)
		}
	}
	if n := count(`SELECT COUNT(*) FROM sessions`); n != 1 {
		t.Errorf("%d sessions after the refusals, want 1", n)
	}

	var out, errOut bytes.Buffer
	if code := resetPassword([]string{"olivia", "--sign-in-here"}, strings.NewReader(""), &out, &errOut); code != exitOK {
		t.Fatalf("%d %s", code, errOut.String())
	}
	_, pw, _ := strings.Cut(out.String(), "is: ")
	pw, _, _ = strings.Cut(pw, "\n")
	if !strings.Contains(out.String(), "no longer through "+through+".\nAlso ended: 1 passkey, 1 API token.") {
		t.Errorf("output %q", out.String())
	}
	a := find("olivia")
	if a.IdentitySource != authn.SourceLocal || a.ExternalID != "" || a.IdentityProviderID != 0 || a.SystemRole != auth.RoleOwner ||
		!auth.VerifyPassword(a.PasswordHash, pw) {
		t.Errorf("the account after it: %s %q %d %s", a.IdentitySource, a.ExternalID, a.IdentityProviderID, a.SystemRole)
	}
	if a.SecondFactor != "totp" {
		t.Errorf("the second factor went without --remove-second-factor: %q", a.SecondFactor)
	}
	for what, query := range map[string]string{
		"sessions":            `SELECT COUNT(*) FROM sessions`,
		"passkeys":            `SELECT COUNT(*) FROM passkeys`,
		"working tokens":      `SELECT COUNT(*) FROM api_tokens WHERE revoked_at IS NULL`,
		"refresh tokens":      `SELECT COUNT(*) FROM oidc_refresh_tokens`,
		"marks of a provider": `SELECT COUNT(*) FROM accounts WHERE provider_sign_in_due IS NOT NULL OR provider_signed_in_at IS NOT NULL`,
	} {
		if n := count(query); n != 0 {
			t.Errorf("%d %s left", n, what)
		}
	}
	for _, action := range []string{"account.identity_unlinked", "account.password_reset_locally"} {
		if n := count(`SELECT COUNT(*) FROM audit_log WHERE via = 'local' AND action = '` + action + `'`); n != 1 {
			t.Errorf("%d audit entries %s, want 1", n, action)
		}
	}

	// The next sign-in at the source leaves the account alone, also where
	// the provider links accounts by address
	err = db.InTx(ctx, func(tx *store.Tx) error {
		_, _, err := identity.Account(ctx, tx, signinproof.ForTest(), person, identity.Rules{Create: true, LinkByEmail: true},
			auditlog.Actor{Via: auditlog.ViaSystem}, now)
		return err
	})
	if err == nil {
		t.Error("the source's person signed in after it")
	}
	if a := find("olivia"); a.IdentitySource != authn.SourceLocal || !auth.VerifyPassword(a.PasswordHash, pw) {
		t.Errorf("the source took the account back: %s", a.IdentitySource)
	}

	// With a password here already the option changes nothing about a reset
	out.Reset()
	if code := resetPassword([]string{"olivia", "--sign-in-here", "--remove-second-factor"}, strings.NewReader(""), &out, &errOut); code != exitOK ||
		strings.Contains(out.String(), "no longer") {
		t.Errorf("once more: %d %q %q", code, out.String(), errOut.String())
	}
	if a := find("olivia"); a.SecondFactor != "" {
		t.Errorf("the second factor stays with --remove-second-factor: %q", a.SecondFactor)
	}
}
