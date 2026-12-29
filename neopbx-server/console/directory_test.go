package console

import (
	"context"
	"errors"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/identity"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/fakeldap"

	ldapv3 "github.com/go-ldap/ldap/v3"
)

// Sign-in against an LDAP directory, through the real handler, with a
// fake directory on 127.0.0.1.

const (
	dirService  = "cn=svc,dc=fernhill,dc=test"
	dirPassword = "service-bind-secret"
)

func fakeDirectory(t *testing.T) *fakeldap.Server {
	t.Helper()
	d, err := fakeldap.Start("127.0.0.1",
		fakeldap.Entry{DN: dirService, Password: dirPassword},
		fakeldap.Entry{DN: "uid=lea,ou=people,dc=fernhill,dc=test", Password: "lea-directory-pass", Attrs: map[string][]string{
			"uid": {"Lea"}, "mail": {"lea.brandt@fernhill.test"}, "displayName": {"Lea Brandt"}, "objectClass": {"person"},
			"memberOf": {"cn=reception,ou=groups,dc=fernhill,dc=test"},
		}},
		fakeldap.Entry{DN: "uid=olivia,ou=people,dc=fernhill,dc=test", Password: "olivia-directory-pass", Attrs: map[string][]string{
			"uid": {"olivia"}, "objectClass": {"person"},
		}},
		fakeldap.Entry{DN: "uid=tom,ou=people,dc=fernhill,dc=test", Password: "tom-directory-pass", Attrs: map[string][]string{
			"uid": {"tom"}, "displayName": {"Tom Berg"}, "objectClass": {"person"},
		}},
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	return d
}

// directorySettings are settings for the fake directory, with its CA.
func directorySettings(t *testing.T, owner *client, d *fakeldap.Server, extra map[string]any) map[string]any {
	t.Helper()
	dept := defaultDepartment(t, owner)
	body := map[string]any{
		"enabled": true, "host": "127.0.0.1", "port": d.Port, "security": "starttls", "ca_certificate": d.CertificatePEM,
		"bind_dn": dirService, "bind_password": dirPassword, "base_dn": "ou=people,dc=fernhill,dc=test",
		"user_filter": "(&(objectClass=person)(uid={username}))", "attr_username": "uid",
		"allowed_networks": []string{"127.0.0.1"}, "auto_create": true, "default_department_id": dept, "default_role": "user",
		"group_map": []map[string]any{{"group": "reception", "role": "receptionist", "department_id": dept}},
	}
	for k, v := range extra {
		body[k] = v
	}
	return body
}

// The stored bind password stays with the server it was saved for: a save that
// names another one brings its own, or changes nothing.
func TestTheBindPasswordIsSavedForItsServerOnly(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		d := fakeDirectory(t)
		owner.do("PATCH", "/api/settings/ldap", directorySettings(t, owner, d, nil)).want(t, 200, "save")
		save := func(in map[string]any) answer { return owner.do("PATCH", "/api/settings/ldap", in) }
		for name, in := range map[string]map[string]any{
			"host":              {"host": "directory.elsewhere.example"},
			"port":              {"port": 1389},
			"connection":        {"security": "none"},
			"certificate check": {"skip_verify": true},
		} {
			if a := save(in); a.status != 400 || a.code() != "directory_password_required" {
				t.Errorf("another %s: %d %s", name, a.status, a.raw)
			}
		}
		v := owner.do("GET", "/api/settings/ldap", nil).want(t, 200, "settings").data()
		if v["host"] != "127.0.0.1" || v["port"] != float64(d.Port) || v["security"] != "starttls" || v["skip_verify"] != false {
			t.Errorf("the settings after the refusals: %v", v)
		}
		save(map[string]any{"base_dn": "dc=fernhill,dc=test", "host": "127.0.0.1", "port": d.Port}).want(t, 200, "the same server")
		save(map[string]any{"host": "directory.elsewhere.example", "bind_password": "another-one"}).want(t, 200, "with its password")
		save(map[string]any{"bind_password": ""}).want(t, 200, "no password")
		save(map[string]any{"host": "directory.fernhill-it.example"}).want(t, 200, "nothing stored")
	})
}

func TestDirectorySignInMakesTheAccountAndNeverTakesOverALocalOne(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		d := fakeDirectory(t)
		v := owner.do("PATCH", "/api/settings/ldap", directorySettings(t, owner, d, nil)).want(t, 200, "save").data()
		if _, has := v["bind_password"]; has || v["bind_password_set"] != true || v["enabled"] != true {
			t.Fatalf("view: %v", v)
		}
		if o := s.client("192.0.2.100").do("GET", "/api/auth/sign-in-options", nil).data(); o["directory"] != true {
			t.Errorf("options: %v", o)
		}

		// Lea signs in with her directory password, in any letter case
		lea := s.client("192.0.2.101")
		lea.do("POST", "/api/auth/login", map[string]any{"username": "LEA", "password": "lea-directory-pass"}).want(t, 200, "lea")
		me := lea.do("GET", "/api/me", nil).want(t, 200, "me").data()
		if me["username"] != "lea" || me["identity_source"] != "ldap" || me["email"] != "lea.brandt@fernhill.test" || me["last_name"] != "Brandt" {
			t.Errorf("account: %v", me)
		}
		if ms := me["memberships"].([]any); len(ms) != 1 || ms[0].(map[string]any)["role"] != "receptionist" {
			t.Errorf("memberships: %v", ms)
		}
		if a := s.client("192.0.2.102").do("POST", "/api/auth/login", map[string]any{"username": "lea", "password": "wrong"}); a.status != 401 || a.code() != "invalid_credentials" {
			t.Errorf("wrong directory password: %d %s", a.status, a.raw)
		}
		// A directory account has no password here to change or reset
		if a := lea.do("PUT", "/api/me/password", map[string]any{"current_password": "lea-directory-pass", "new_password": "something-new-1"}); a.status != 409 {
			t.Errorf("password change: %d", a.status)
		}

		// The local owner olivia is in the directory too: the directory's
		// password does not sign her in, her own still does
		if a := s.client("192.0.2.103").do("POST", "/api/auth/login", map[string]any{"username": "olivia", "password": "olivia-directory-pass"}); a.status != 401 {
			t.Errorf("directory password of a local account: %d %s", a.status, a.raw)
		}
		s.login("olivia", ownerPassword, "192.0.2.104")

		// Auto-create off: Tom has no account and gets none
		owner.do("PATCH", "/api/settings/ldap", map[string]any{"auto_create": false}).want(t, 200, "auto-create off")
		if a := s.client("192.0.2.105").do("POST", "/api/auth/login", map[string]any{"username": "tom", "password": "tom-directory-pass"}); a.status != 403 || a.code() != "no_account" {
			t.Errorf("no auto-create: %d %s", a.status, a.raw)
		}
		var audit int
		_ = db.QueryRow(context.Background(), `SELECT COUNT(*) FROM audit_log WHERE action = 'account.created_at_sign_in'`).Scan(&audit)
		if audit != 1 {
			t.Errorf("audit entries of made accounts: %d", audit)
		}
		// The bind password is sealed and never in the audit log
		var raw string
		_ = db.QueryRow(context.Background(), `SELECT value FROM server_config WHERE key = 'ldap.directory'`).Scan(&raw)
		if strings.Contains(raw, dirPassword) {
			t.Error("the stored settings hold the bind password")
		}
		var leaks int
		_ = db.QueryRow(context.Background(), `SELECT COUNT(*) FROM audit_log WHERE details LIKE ?`, "%"+dirPassword+"%").Scan(&leaks)
		if leaks != 0 {
			t.Error("the audit log holds the bind password")
		}
	})
}

// The managers of every department a directory account is or was in see in
// the audit log that it was made and that its roles changed.
func TestEveryDepartmentsManagerSeesTheNewDirectoryAccount(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		d := fakeDirectory(t)
		office, sales := defaultDepartment(t, owner), s.department(owner, "Sales")
		owner.do("PATCH", "/api/settings/ldap", directorySettings(t, owner, d, map[string]any{"group_map": []map[string]any{
			{"group": "reception", "role": "receptionist", "department_id": office},
			{"group": "reception", "role": "user", "department_id": sales}}})).want(t, 200, "save")
		s.addUser(owner, "mia", office, "manager")
		s.addUser(owner, "ulf", sales, "manager")
		lea := map[string]any{"username": "lea", "password": "lea-directory-pass"}
		s.client("192.0.2.101").do("POST", "/api/auth/login", lea).want(t, 200, "lea")
		// Then the rules take her out of Sales
		owner.do("PATCH", "/api/settings/ldap", map[string]any{"group_map": []map[string]any{
			{"group": "reception", "role": "receptionist", "department_id": office}}}).want(t, 200, "save the rules")
		s.client("192.0.2.101").do("POST", "/api/auth/login", lea).want(t, 200, "lea again")
		for _, name := range []string{"mia", "ulf"} {
			manager := s.login(name, name+"-password", "192.0.2.110")
			for _, action := range []string{"account.created_at_sign_in", "account.roles_synced"} {
				if n := len(manager.do("GET", "/api/audit-log?action="+action, nil).want(t, 200, "audit").items()); n != 1 {
					t.Errorf("%s sees %d entries %s, want 1", name, n, action)
				}
			}
		}
	})
}

// A group search that fails says nothing about a person's groups: roles
// stay as they are, and nobody new gets the default role.
func TestRolesStayWhileTheDirectoryCannotSayTheGroups(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		d := fakeDirectory(t)
		groups := "ou=groups,dc=fernhill,dc=test"
		reception := func(members ...string) {
			d.Put(fakeldap.Entry{DN: "cn=reception," + groups, Attrs: map[string][]string{"cn": {"reception"}, "member": members}})
		}
		const tom = "uid=tom,ou=people,dc=fernhill,dc=test"
		reception(tom)
		d.Put(fakeldap.Entry{DN: "uid=ida,ou=people,dc=fernhill,dc=test", Password: "ida-directory-pass",
			Attrs: map[string][]string{"uid": {"ida"}, "objectClass": {"person"}}})
		owner.do("PATCH", "/api/settings/ldap", directorySettings(t, owner, d, map[string]any{
			"group_base_dn": groups, "group_filter": "(member={dn})"})).want(t, 200, "save")
		tomsRole := func() string {
			t.Helper()
			tom := s.client("192.0.2.101")
			tom.do("POST", "/api/auth/login", map[string]any{"username": "tom", "password": "tom-directory-pass"}).want(t, 200, "tom")
			return roleOf(tom.do("GET", "/api/me", nil).want(t, 200, "me").data())
		}
		if got := tomsRole(); got != "receptionist" {
			t.Fatalf("tom's role from his group: %s", got)
		}
		d.AnswerSearches(func(base string) int64 {
			if base == groups {
				return ldapv3.LDAPResultBusy
			}
			return 0
		})
		if got := tomsRole(); got != "receptionist" {
			t.Errorf("tom's role after a group search that failed: %s", got)
		}
		ida := map[string]any{"username": "ida", "password": "ida-directory-pass"}
		if a := s.client("192.0.2.102").do("POST", "/api/auth/login", ida); a.status != 503 || a.code() != "directory_unavailable" {
			t.Errorf("a first sign-in without the groups: %d %s", a.status, a.raw)
		}
		if a := owner.do("POST", "/api/settings/ldap/test", map[string]any{"username": "ida"}); a.status != 502 ||
			a.code() != "directory_unreachable" || !strings.Contains(a.errText(), "Busy") {
			t.Errorf("a connection test without the groups: %d %s", a.status, a.raw)
		}
		d.AnswerSearches(nil)
		reception()
		if got := tomsRole(); got != "user" {
			t.Errorf("tom's role after he left the group: %s", got)
		}
		s.client("192.0.2.102").do("POST", "/api/auth/login", ida).want(t, 200, "ida, once the directory answers")
	})
}

func TestDirectoryVerifiesCertificatesAndItsTestSaysWhy(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		d := fakeDirectory(t)
		owner.do("PATCH", "/api/settings/ldap", directorySettings(t, owner, d, map[string]any{"ca_certificate": ""})).want(t, 200, "save")
		// StartTLS against a certificate no authority vouches for
		if a := owner.do("POST", "/api/settings/ldap/test", map[string]any{}); a.status != 502 || a.code() != "target_tls_failed" {
			t.Errorf("without the CA: %d %s", a.status, a.raw)
		}
		if a := s.client("192.0.2.110").do("POST", "/api/auth/login", map[string]any{"username": "lea", "password": "lea-directory-pass"}); a.status != 503 || a.code() != "directory_unavailable" {
			t.Errorf("sign-in without the CA: %d %s", a.status, a.raw)
		}
		// The test takes settings that are not saved yet; another
		// certificate authority is another server, so it carries the
		// password (decision P151b)
		if a := owner.do("POST", "/api/settings/ldap/test", map[string]any{"ca_certificate": d.CertificatePEM, "username": "lea"}); a.code() != "directory_password_required" {
			t.Errorf("a test with another CA and the stored password: %d %s", a.status, a.raw)
		}
		res := owner.do("POST", "/api/settings/ldap/test", map[string]any{"ca_certificate": d.CertificatePEM, "username": "lea", "bind_password": dirPassword}).
			want(t, 200, "test").data()
		if res["found"] != true || res["username"] != "lea" || len(res["groups"].([]any)) != 1 {
			t.Errorf("test: %v", res)
		}
		if a := owner.do("POST", "/api/settings/ldap/test", map[string]any{"ca_certificate": d.CertificatePEM, "bind_password": "wrong"}); a.status != 502 || a.code() != "directory_bind_failed" {
			t.Errorf("wrong bind password: %d %s", a.status, a.raw)
		}
		if a := owner.do("POST", "/api/settings/ldap/test", map[string]any{"ca_certificate": d.CertificatePEM, "allowed_networks": []string{}, "bind_password": dirPassword}); a.status != 502 || a.code() != "target_not_allowed" {
			t.Errorf("loopback not allowed: %d %s", a.status, a.raw)
		}
		if a := owner.do("POST", "/api/settings/ldap/test", map[string]any{"ca_certificate": "not a certificate"}); a.status != 400 || a.code() != "ca_certificate_invalid" {
			t.Errorf("bad CA: %d %s", a.status, a.raw)
		}
		// Nothing of the tests was saved
		if v := owner.do("GET", "/api/settings/ldap", nil).data(); v["ca_certificate"] != "" {
			t.Errorf("a test saved: %v", v["ca_certificate"])
		}
		// A user without integration.view
		dept := defaultDepartment(t, owner)
		s.addUser(owner, "ulf", dept, "manager")
		if a := s.login("ulf", "ulf-password", "192.0.2.111").do("GET", "/api/settings/ldap", nil); a.status != 403 {
			t.Errorf("a manager reads the directory: %d", a.status)
		}
	})
}

// A directory account belongs to the entry it was made for (its DN).
// Another entry whose name attribute is the same name, here found by its
// mail address, never signs into it, not even while the account has no
// entry. An admin gives the account another entry on the server, naming
// it when the directory has more than one of the name (#963).
func TestDirectorySignInOfAnotherEntryWithTheSameNameIsRefused(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		d, err := fakeldap.Start("127.0.0.1",
			fakeldap.Entry{DN: dirService, Password: dirPassword},
			fakeldap.Entry{DN: "uid=lea,ou=people,dc=fernhill,dc=test", Password: "lea-directory-pass", Attrs: map[string][]string{
				"uid": {"lea"}, "mail": {"lea.brandt@fernhill.test"}, "objectClass": {"person"},
			}},
			fakeldap.Entry{DN: "uid=lea,ou=contractors,dc=fernhill,dc=test", Password: "other-lea-pass", Attrs: map[string][]string{
				"uid": {"Lea"}, "mail": {"lea.other@fernhill.test"}, "objectClass": {"person"},
			}},
			fakeldap.Entry{DN: "uid=tom,ou=people,dc=fernhill,dc=test", Password: "tom-directory-pass", Attrs: map[string][]string{
				"uid": {"tom"}, "mail": {"tom.berg@fernhill.test"}, "objectClass": {"person"},
			}},
		)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(d.Close)
		owner.do("PATCH", "/api/settings/ldap", directorySettings(t, owner, d, map[string]any{
			"base_dn": "dc=fernhill,dc=test", "user_filter": "(&(objectClass=person)(mail={username}))", "group_map": []any{},
		})).want(t, 200, "save")

		lea := s.client("192.0.2.130")
		lea.do("POST", "/api/auth/login", map[string]any{"username": "lea.brandt@fernhill.test", "password": "lea-directory-pass"}).want(t, 200, "lea")
		leaID := lea.do("GET", "/api/me", nil).want(t, 200, "me").data()["id"]

		other := s.client("192.0.2.131")
		a := other.do("POST", "/api/auth/login", map[string]any{"username": "lea.other@fernhill.test", "password": "other-lea-pass"})
		if a.status != 409 || a.code() != "account_signs_in_otherwise" || other.cookies["neopbx.sid"] != nil {
			t.Fatalf("another entry of the same name: %d %s", a.status, a.raw)
		}
		var dn string
		_ = db.QueryRow(context.Background(), `SELECT external_id FROM accounts WHERE username = 'lea'`).Scan(&dn)
		if dn != "uid=lea,ou=people,dc=fernhill,dc=test" {
			t.Errorf("the account's entry became %q", dn)
		}
		var refused int
		_ = db.QueryRow(context.Background(), `SELECT COUNT(*) FROM audit_log WHERE action = 'auth.directory_entry_refused' AND details LIKE ?`,
			"%ou=contractors%").Scan(&refused)
		if refused != 1 {
			t.Errorf("audit entries of the refusal: %d", refused)
		}
		// Lea herself still signs in
		s.client("192.0.2.132").do("POST", "/api/auth/login", map[string]any{"username": "lea.brandt@fernhill.test", "password": "lea-directory-pass"}).
			want(t, 200, "lea again")

		// An account without an entry is never taken by a sign-in of its
		// name: whichever entry came first would get it (#963)
		ctx := context.Background()
		if _, err := db.Exec(ctx, `UPDATE accounts SET external_id = '' WHERE username = 'lea'`); err != nil {
			t.Fatal(err)
		}
		if a := s.client("192.0.2.135").do("POST", "/api/auth/login", map[string]any{"username": "lea.other@fernhill.test", "password": "other-lea-pass"}); a.status != 409 {
			t.Fatalf("an account without an entry was taken by name: %d %s", a.status, a.raw)
		}
		if _, err := db.Exec(ctx, `UPDATE accounts SET external_id = 'uid=lea,ou=people,dc=fernhill,dc=test' WHERE username = 'lea'`); err != nil {
			t.Fatal(err)
		}

		// The admin gives the account its person's entry on the server
		// (neopbx-server forget-directory-entry). Without a DN the
		// directory's two entries of the name are refused and listed
		sealer, err := auth.NewSealer("a-test-secret-of-length")
		if err != nil {
			t.Fatal(err)
		}
		local := auditlog.Actor{Name: "root", Via: auditlog.ViaLocal}
		_, err = identity.BindEntry(ctx, db, signinproof.ForTest(), sealer, "lea", "", local, s.clock.Now())
		var refusal *identity.EntryRefusal
		if !errors.As(err, &refusal) || !errors.Is(err, identity.ErrSeveralEntries) || len(refusal.DNs) != 2 {
			t.Fatalf("without a DN: %v", err)
		}
		for dn, want := range map[string]error{
			"uid=nobody,ou=people,dc=fernhill,dc=test": identity.ErrNoEntry,
			"uid=tom,ou=people,dc=fernhill,dc=test":    identity.ErrEntryOfAnotherName,
		} {
			if _, err := identity.BindEntry(ctx, db, signinproof.ForTest(), sealer, "lea", dn, local, s.clock.Now()); !errors.Is(err, want) {
				t.Errorf("%s: %v, want %v", dn, err, want)
			}
		}
		r, err := identity.BindEntry(ctx, db, signinproof.ForTest(), sealer, "LEA", "UID=Lea, OU=Contractors, DC=fernhill, DC=test", local, s.clock.Now())
		if err != nil || r.Old != "uid=lea,ou=people,dc=fernhill,dc=test" {
			t.Fatalf("with the DN: %+v %v", r, err)
		}
		if a := lea.do("GET", "/api/me", nil); a.status != 401 {
			t.Errorf("a session of the old entry still answers: %d", a.status)
		}
		moved := s.client("192.0.2.133")
		moved.do("POST", "/api/auth/login", map[string]any{"username": "lea.other@fernhill.test", "password": "other-lea-pass"}).want(t, 200, "the named entry")
		if me := moved.do("GET", "/api/me", nil).want(t, 200, "me").data(); me["id"] != leaID {
			t.Errorf("signed into %v, not the account %v", me["id"], leaID)
		}
		var changed int
		_ = db.QueryRow(ctx, `SELECT COUNT(*) FROM audit_log WHERE action = 'account.directory_entry_changed' AND via = 'local' AND details LIKE ?`,
			"%Contractors%").Scan(&changed)
		if changed != 1 {
			t.Errorf("audit entries of the change: %d", changed)
		}
		// From now on the first entry is the one refused
		if a := s.client("192.0.2.134").do("POST", "/api/auth/login", map[string]any{"username": "lea.brandt@fernhill.test", "password": "lea-directory-pass"}); a.status != 409 {
			t.Errorf("the old entry after the change: %d %s", a.status, a.raw)
		}
	})
}

// A directory account is found by its entry first: when the entry's name
// attribute changes and its DN stays, the person keeps the account, and
// the new name makes no second one.
func TestDirectoryAccountFollowsItsEntryWhenTheNameChanges(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		const dn = "cn=Lea Brandt,ou=people,dc=fernhill,dc=test"
		start := func(uid string) *fakeldap.Server {
			d, err := fakeldap.Start("127.0.0.1",
				fakeldap.Entry{DN: dirService, Password: dirPassword},
				fakeldap.Entry{DN: dn, Password: "lea-directory-pass", Attrs: map[string][]string{
					"uid": {uid}, "objectClass": {"person"},
				}},
			)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(d.Close)
			owner.do("PATCH", "/api/settings/ldap", directorySettings(t, owner, d, map[string]any{"group_map": []any{}})).want(t, 200, "save")
			return d
		}
		start("lea")
		lea := s.client("192.0.2.135")
		lea.do("POST", "/api/auth/login", map[string]any{"username": "lea", "password": "lea-directory-pass"}).want(t, 200, "lea")
		leaID := lea.do("GET", "/api/me", nil).want(t, 200, "me").data()["id"]

		// The directory renames the entry's uid; its DN stays
		start("lea.brandt")
		renamed := s.client("192.0.2.136")
		renamed.do("POST", "/api/auth/login", map[string]any{"username": "lea.brandt", "password": "lea-directory-pass"}).want(t, 200, "renamed")
		if me := renamed.do("GET", "/api/me", nil).want(t, 200, "me").data(); me["id"] != leaID {
			t.Errorf("the renamed entry signed into %v, not its account %v", me["id"], leaID)
		}
		var n int
		_ = db.QueryRow(context.Background(), `SELECT COUNT(*) FROM accounts WHERE identity_source = 'ldap'`).Scan(&n)
		if n != 1 {
			t.Errorf("directory accounts after the rename: %d", n)
		}
	})
}
