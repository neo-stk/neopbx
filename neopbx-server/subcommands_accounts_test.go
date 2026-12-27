package main

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/allowfrom"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/firstowner"
	"github.com/neodeskapp/neopbx/neopbx-server/console/identity"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/fakeldap"
)

// account makes an account with a password, a session, a second factor
// and failed sign-ins in the isolated data folder's database.
func account(t *testing.T) *store.DB {
	t.Helper()
	startFromMigrated(t)
	ctx := context.Background()
	cfg, err := config.Load(os.Getenv, nil)
	if err != nil {
		t.Fatal(err)
	}
	db, err := openStore(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	hash, _ := auth.HashPasswordFrom(strings.NewReader(strings.Repeat("s", 16)), 1000, "old-password")
	err = db.InTx(ctx, func(tx *store.Tx) error {
		id, err := authn.CreateAccount(ctx, tx, signinproof.ForTest(), authn.NewAccount{Username: "olivia", SystemRole: "owner", PasswordHash: hash}, time.Now())
		if err != nil {
			return err
		}
		now := store.TimeValue(time.Now())
		for _, stmt := range []string{
			`INSERT INTO sessions (token_hash, account_id, created_at, last_seen_at, expires_at) VALUES ('x', ?, ?, ?, ?)`,
		} {
			if _, err := tx.Exec(ctx, stmt, id, now, now, now); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE accounts SET second_factor = 'totp', totp_secret = 'v1:x' WHERE id = ?`, id); err != nil {
			return err
		}
		// A wrong password and a wrong code of the second factor
		_, err = tx.Exec(ctx, `INSERT INTO sign_in_attempts (username, ip, success, at) VALUES ('olivia', '192.0.2.1', 0, ?), ('olivia', '', 2, ?)`, now, now)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func TestResetPasswordSetsANewOneAndEndsSessions(t *testing.T) {
	isolate(t)
	db := account(t)
	ctx := context.Background()
	var out, errOut bytes.Buffer
	if code := resetPassword([]string{"Olivia", "--remove-second-factor"}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("%d %s", code, errOut.String())
	}
	_, pw, ok := strings.Cut(strings.SplitN(out.String(), "\n", 2)[0], "is: ")
	if !ok || len(pw) != 20 {
		t.Fatalf("output %q", out.String())
	}
	a, _, _ := authn.FindAccount(ctx, db, "olivia")
	if !auth.VerifyPassword(a.PasswordHash, pw) || a.SecondFactor != "" {
		t.Errorf("account after the reset: factor %q", a.SecondFactor)
	}
	var sessions, failures, audit int
	_ = db.QueryRow(ctx, `SELECT COUNT(*) FROM sessions`).Scan(&sessions)
	_ = db.QueryRow(ctx, `SELECT COUNT(*) FROM sign_in_attempts`).Scan(&failures)
	_ = db.QueryRow(ctx, `SELECT COUNT(*) FROM audit_log WHERE action = 'account.password_reset_locally' AND via = 'local'`).Scan(&audit)
	if sessions != 0 || failures != 0 || audit != 1 {
		t.Errorf("sessions %d, failures %d, audit %d", sessions, failures, audit)
	}

	out.Reset()
	if code := resetPassword([]string{"olivia", "--password-stdin"}, strings.NewReader("short\n"), &out, &errOut); code != 1 {
		t.Errorf("a short password from stdin: %d", code)
	}
	if code := resetPassword([]string{"olivia", "--password-stdin"}, strings.NewReader("chosen-by-hand\n"), &out, &errOut); code != 0 {
		t.Fatalf("stdin: %d %s", code, errOut.String())
	}
	a, _, _ = authn.FindAccount(ctx, db, "olivia")
	if !auth.VerifyPassword(a.PasswordHash, "chosen-by-hand") || strings.Contains(out.String(), "chosen-by-hand") {
		t.Errorf("the password from stdin: %q", out.String())
	}
	if code := resetPassword([]string{"nobody"}, strings.NewReader(""), &out, &errOut); code != 1 {
		t.Errorf("an unknown account: %d", code)
	}
	if code := resetPassword(nil, strings.NewReader(""), &out, &errOut); code != 2 {
		t.Errorf("no username: %d", code)
	}
}

func TestConsoleAllowFromClear(t *testing.T) {
	isolate(t)
	db := account(t)
	ctx := context.Background()
	if err := db.SetConfig(ctx, allowfrom.Key, "192.0.2.0/24"); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if code := run([]string{"console-allow-from", "show"}, &out, &errOut); code != 0 || !strings.Contains(out.String(), "192.0.2.0/24") {
		t.Errorf("show: %d %q", code, out.String())
	}
	if code := run([]string{"console-allow-from", "clear"}, &out, &errOut); code != 0 {
		t.Fatalf("clear: %d %s", code, errOut.String())
	}
	if v, ok, _ := db.GetConfig(ctx, allowfrom.Key); ok || v != "" {
		t.Errorf("the list after clear: %q", v)
	}
	if code := run([]string{"console-allow-from"}, &out, &errOut); code != 2 {
		t.Errorf("no argument: %d", code)
	}
}

// forget-directory-entry gives a directory account its person's entry:
// the one --dn names, or the one the directory has for the name. With
// two entries of the name it refuses and lists them, so no sign-in takes
// the account by its name (#963).
func TestForgetDirectoryEntryNamesTheEntry(t *testing.T) {
	isolate(t)
	db := account(t)
	ctx := context.Background()
	d, err := fakeldap.Start("127.0.0.1",
		fakeldap.Entry{DN: "cn=svc,dc=fernhill,dc=test", Password: "service-bind-secret"},
		fakeldap.Entry{DN: "uid=lea,ou=people,dc=fernhill,dc=test", Password: "a", Attrs: map[string][]string{
			"uid": {"lea"}, "mail": {"lea.brandt@fernhill.test"}, "objectClass": {"person"}}},
		fakeldap.Entry{DN: "uid=lea,ou=contractors,dc=fernhill,dc=test", Password: "b", Attrs: map[string][]string{
			"uid": {"Lea"}, "mail": {"lea.other@fernhill.test"}, "objectClass": {"person"}}},
		fakeldap.Entry{DN: "uid=max,ou=people,dc=fernhill,dc=test", Password: "c", Attrs: map[string][]string{
			"uid": {"max"}, "mail": {"max@fernhill.test"}, "objectClass": {"person"}}},
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	var out, errOut bytes.Buffer
	runIt := func(args ...string) int {
		out.Reset()
		errOut.Reset()
		return run(append([]string{"forget-directory-entry"}, args...), &out, &errOut)
	}
	var leaID int64
	err = db.InTx(ctx, func(tx *store.Tx) error {
		if leaID, err = authn.CreateAccount(ctx, tx, signinproof.ForTest(), authn.NewAccount{Username: "lea", IdentitySource: authn.SourceLDAP,
			ExternalID: "uid=lea,ou=staff,dc=fernhill,dc=test"}, time.Now()); err != nil {
			return err
		}
		_, err := authn.CreateAccount(ctx, tx, signinproof.ForTest(), authn.NewAccount{Username: "max", IdentitySource: authn.SourceLDAP,
			ExternalID: "uid=max,ou=people,dc=fernhill,dc=test"}, time.Now())
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if code := runIt("lea"); code != 1 || !strings.Contains(errOut.String(), "no directory") {
		t.Fatalf("without a directory: %d %s", code, errOut.String())
	}

	cfg, err := config.Load(os.Getenv, nil)
	if err != nil {
		t.Fatal(err)
	}
	secret, err := cfg.LoadSecret()
	if err != nil {
		t.Fatal(err)
	}
	sealer, err := auth.NewSealer(secret)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := sealer.Seal("service-bind-secret")
	if err != nil {
		t.Fatal(err)
	}
	set, err := json.Marshal(identity.Directory{Enabled: true, Host: "127.0.0.1", Port: d.Port, Security: "starttls",
		CACertificate: d.CertificatePEM, BindDN: "cn=svc,dc=fernhill,dc=test", SealedBindPassword: sealed, BaseDN: "dc=fernhill,dc=test",
		UserFilter: "(&(objectClass=person)(mail={username}))", AttrUsername: "uid", TimeoutSeconds: 10, AllowedNetworks: []string{"127.0.0.1"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO server_config (key, value, updated_at) VALUES (?, ?, ?)`, identity.DirectoryKey, string(set),
		store.TimeValue(time.Now())); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO sessions (token_hash, account_id, created_at, last_seen_at, expires_at) VALUES ('lea', ?, ?, ?, ?)`,
		leaID, store.TimeValue(time.Now()), store.TimeValue(time.Now()), store.TimeValue(time.Now().Add(time.Hour))); err != nil {
		t.Fatal(err)
	}
	dnOf := func() string {
		a, _, _ := authn.FindAccount(ctx, db, "lea")
		return a.ExternalID
	}

	// Two entries of the name: refused and listed, nothing changes
	if code := runIt("lea"); code != 1 || !strings.Contains(errOut.String(), "ou=people") || !strings.Contains(errOut.String(), "ou=contractors") ||
		!strings.Contains(errOut.String(), "--dn") {
		t.Fatalf("two entries: %d %s", code, errOut.String())
	}
	if dnOf() != "uid=lea,ou=staff,dc=fernhill,dc=test" {
		t.Fatalf("a refusal changed the entry: %s", dnOf())
	}
	for _, c := range []struct {
		dn, says string
	}{
		{"uid=nobody,ou=people,dc=fernhill,dc=test", "no entry"},
		{"uid=max,ou=people,dc=fernhill,dc=test", "signs in as max"},
	} {
		if code := runIt("lea", "--dn", c.dn); code != 1 || !strings.Contains(errOut.String(), c.says) {
			t.Errorf("--dn %s: %d %s", c.dn, code, errOut.String())
		}
	}
	if code := runIt("lea", "--dn", "uid=lea,ou=contractors,dc=fernhill,dc=test"); code != 0 {
		t.Fatalf("--dn: %d %s", code, errOut.String())
	}
	// The entry may be another person's: the command says what ended
	if !strings.Contains(out.String(), "Ended, as the entry may be another person's: 1 session, 0 app sessions, 0 API tokens, 0 passkeys") {
		t.Errorf("the output does not say what ended: %s", out.String())
	}
	if dnOf() != "uid=lea,ou=contractors,dc=fernhill,dc=test" {
		t.Errorf("after --dn: %s", dnOf())
	}
	var sessions, audit int
	_ = db.QueryRow(ctx, `SELECT COUNT(*) FROM sessions WHERE account_id = ?`, leaID).Scan(&sessions)
	_ = db.QueryRow(ctx, `SELECT COUNT(*) FROM audit_log WHERE action = 'account.directory_entry_changed' AND via = 'local' AND details LIKE ?`,
		"%ou=staff%").Scan(&audit)
	if sessions != 0 || audit != 1 {
		t.Errorf("sessions %d, audit entries %d", sessions, audit)
	}
	if code := runIt("lea", "--dn", "uid=lea,ou=contractors,dc=fernhill,dc=test"); code != 0 || !strings.Contains(out.String(), "already") {
		t.Errorf("the same entry again: %d %s", code, out.String())
	}

	// With one entry of the name the plain form takes it
	if _, err := db.Exec(ctx, `UPDATE accounts SET external_id = 'uid=max,ou=old,dc=fernhill,dc=test' WHERE username = 'max'`); err != nil {
		t.Fatal(err)
	}
	if code := runIt("max"); code != 0 {
		t.Fatalf("one entry: %d %s", code, errOut.String())
	}
	if a, _, _ := authn.FindAccount(ctx, db, "max"); a.ExternalID != "uid=max,ou=people,dc=fernhill,dc=test" {
		t.Errorf("max: %s", a.ExternalID)
	}
	// Another account's entry is refused
	if code := runIt("lea", "--dn", "uid=max,ou=people,dc=fernhill,dc=test"); code != 1 {
		t.Errorf("another account's entry: %d %s", code, errOut.String())
	}

	if code := runIt("olivia"); code != 1 {
		t.Errorf("a local account: %d", code)
	}
	if code := runIt("nobody"); code != 1 {
		t.Errorf("an unknown account: %d", code)
	}
	if code := runIt(); code != 2 {
		t.Errorf("no username: %d", code)
	}
	if code := runIt("lea", "extra"); code != 2 {
		t.Errorf("an extra argument: %d", code)
	}
}

// A local password reset shows in the log of each of the person's
// departments (#1714).
func TestLocalPasswordResetShowsInEachDepartment(t *testing.T) {
	isolate(t)
	db := account(t)
	ctx := context.Background()
	err := db.InTx(ctx, func(tx *store.Tx) error {
		a, _, err := authn.FindAccount(ctx, tx, "olivia")
		if err != nil {
			return err
		}
		for _, name := range []string{"Sales", "Support"} {
			dept, err := access.CreateDepartment(ctx, tx, access.Department{Name: name})
			if err != nil {
				return err
			}
			if err := access.SetMembership(ctx, tx, signinproof.ForTest(), a.ID, dept, auth.RoleUser); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if code := resetPassword([]string{"olivia"}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("%d %s", code, errOut.String())
	}
	var entries, departments int
	if err := db.QueryRow(ctx, `SELECT COUNT(*), COUNT(DISTINCT department_id) FROM audit_log WHERE action = 'account.password_reset_locally'`).
		Scan(&entries, &departments); err != nil {
		t.Fatal(err)
	}
	if entries != 2 || departments != 2 {
		t.Errorf("%d entries in %d departments, want one in each of two", entries, departments)
	}
}

// forget-directory-entry --release lets a disabled directory account's
// entry go; an active one keeps it.
func TestForgetDirectoryEntryReleasesADisabledAccountsEntry(t *testing.T) {
	isolate(t)
	db := account(t)
	ctx := context.Background()
	err := db.InTx(ctx, func(tx *store.Tx) error {
		for _, name := range []string{"lea", "max"} {
			if _, err := authn.CreateAccount(ctx, tx, signinproof.ForTest(), authn.NewAccount{Username: name, IdentitySource: authn.SourceLDAP,
				ExternalID: "uid=" + name + ",ou=people,dc=fernhill,dc=test"}, time.Now()); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `UPDATE accounts SET status = 'disabled' WHERE username = 'lea'`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if code := run([]string{"forget-directory-entry", "max", "--release"}, &out, &errOut); code != 1 || !strings.Contains(errOut.String(), "not disabled") {
		t.Errorf("an active account: %d %s", code, errOut.String())
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"forget-directory-entry", "lea", "--release"}, &out, &errOut); code != 0 || !strings.Contains(out.String(), "let go of uid=lea") {
		t.Fatalf("a disabled account: %d %s %s", code, out.String(), errOut.String())
	}
	var dn, maxDN string
	var audit int
	_ = db.QueryRow(ctx, `SELECT external_id FROM accounts WHERE username = 'lea'`).Scan(&dn)
	_ = db.QueryRow(ctx, `SELECT external_id FROM accounts WHERE username = 'max'`).Scan(&maxDN)
	_ = db.QueryRow(ctx, `SELECT COUNT(*) FROM audit_log WHERE action = 'account.directory_entry_released' AND via = 'local'`).Scan(&audit)
	if dn != "" || maxDN == "" || audit != 1 {
		t.Errorf("after the release: lea %q, max %q, %d audit entries", dn, maxDN, audit)
	}
}

// reset-password of the account the installer's file names deletes the
// file and writes the audit entry.
func TestResetPasswordDeletesTheFirstOwnerPasswordFile(t *testing.T) {
	dir := isolate(t)
	db := account(t)
	path := filepath.Join(dir, firstowner.File)
	if err := os.WriteFile(path, []byte("User name: olivia\nPassword:  "+strings.Repeat("p", 20)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if code := resetPassword([]string{"olivia", "--password-stdin"}, strings.NewReader("chosen-by-hand\n"), &out, &errOut); code != 0 {
		t.Fatalf("%d %s", code, errOut.String())
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the file stays after the reset: %v", err)
	}
	var n int
	_ = db.QueryRow(context.Background(), `SELECT COUNT(*) FROM audit_log WHERE action = ?`, firstowner.Action).Scan(&n)
	if n != 1 {
		t.Errorf("%d audit entries, want 1", n)
	}
}
