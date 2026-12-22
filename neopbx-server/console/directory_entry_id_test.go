package console

import (
	"context"
	"fmt"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/identity"
	"github.com/neodeskapp/neopbx/neopbx-server/console/passkeys/passkeytest"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/fakeldap"
)

// A directory entry is followed by its unique id (entryUUID, objectGUID):
// an entry renamed or moved with its OU is the same person (#1040), and
// an entry made again at a DN is another one (#1042). A directory without
// such an id keeps the DN rule, with the hold-back as its net.

const peopleFilter = "(&(objectClass=person)(uid={username}))"

// entryJob runs the job "directory entries" at the server's clock and
// moves the clock on to the next run.
func entryJob(t *testing.T, s *server, db *store.DB) func(what string) identity.Checked {
	t.Helper()
	sealer, err := auth.NewSealer("a-test-secret-of-length")
	if err != nil {
		t.Fatal(err)
	}
	return func(what string) identity.Checked {
		t.Helper()
		got, err := identity.CheckEntries(context.Background(), db, sealer, s.clock.Now())
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		s.clock.Add(identity.EntryInterval/2 + time.Second)
		return got
	}
}

// person is a directory entry that signs in as uid, with an id attribute
// when attr is set.
func person(dn, uid, password, attr, id string) fakeldap.Entry {
	attrs := map[string][]string{"uid": {uid}, "mail": {uid + "@fernhill.test"}, "objectClass": {"person"}}
	if attr != "" {
		attrs[attr] = []string{id}
	}
	return fakeldap.Entry{DN: dn, Password: password, Attrs: attrs}
}

// directoryAccounts makes n directory accounts u0000… of the entries
// uid=u0000,<ou>…, as earlier sign-ins would have, without their ids.
func directoryAccounts(t *testing.T, db *store.DB, now time.Time, n int, ou func(i int) string) {
	t.Helper()
	err := db.InTx(context.Background(), func(tx *store.Tx) error {
		for i := range n {
			name := fmt.Sprintf("u%04d", i)
			if _, err := authn.CreateAccount(context.Background(), tx, signinproof.ForTest(), authn.NewAccount{Username: name, IdentitySource: authn.SourceLDAP,
				ExternalID: "uid=" + name + "," + ou(i)}, now); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := identity.FillDNKeys(context.Background(), db, now, nil); err != nil {
		t.Fatal(err)
	}
}

func uuidOf(i int) string { return fmt.Sprintf("%08x-0000-4000-8000-%012x", i, i) }

func TestARenamedOUDisablesNobodyWhenEntriesHaveAnID(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		const (
			n     = 1800
			sales = "ou=sales,dc=fernhill,dc=test"
			staff = "ou=staff,dc=fernhill,dc=test"
		)
		ouOf := func(i int) string {
			if i < n/3 {
				return sales
			}
			return staff
		}
		entries := []fakeldap.Entry{{DN: dirService, Password: dirPassword}}
		for i := range n {
			name := fmt.Sprintf("u%04d", i)
			entries = append(entries, person("uid="+name+","+ouOf(i), name, name+"-pass", "entryUUID", uuidOf(i)))
		}
		entries = append(entries, person("uid=lea,"+sales, "lea", "lea-directory-pass", "entryUUID", uuidOf(n)))
		d, err := fakeldap.Start("127.0.0.1", entries...)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(d.Close)
		owner.do("PATCH", "/api/settings/ldap", directorySettings(t, owner, d, map[string]any{
			"base_dn": "dc=fernhill,dc=test", "user_filter": peopleFilter, "group_map": []any{}, "default_role": "manager"})).want(t, 200, "save")
		directoryAccounts(t, db, s.clock.Now(), n, ouOf)
		// Lea signed in herself: her sign-in keeps her entry's id
		lea := s.client("192.0.2.170")
		lea.do("POST", "/api/auth/login", map[string]any{"username": "lea", "password": "lea-directory-pass"}).want(t, 200, "lea")
		lea.stepUp("lea-directory-pass")
		script := s.client("192.0.2.171")
		script.bearer = lea.do("POST", "/api/tokens", map[string]any{"name": "Wallboard", "full": true}).want(t, 201, "token").data()["token"].(string)
		run := entryJob(t, s, db)
		ctx := context.Background()
		entryID := func(name string) (dn, id string) {
			t.Helper()
			if err := db.QueryRow(ctx, `SELECT external_id, directory_entry_id FROM accounts WHERE username = ?`, name).Scan(&dn, &id); err != nil {
				t.Fatal(err)
			}
			return dn, id
		}
		if _, id := entryID("lea"); id != "entryuuid:"+uuidOf(n) {
			t.Fatalf("lea's id after her sign-in: %q", id)
		}

		// The first run finds every entry at its DN and keeps its id
		if got := run("first"); got.Accounts != n+1 || len(got.Moved)+len(got.Waiting)+got.Unchecked != 0 {
			t.Fatalf("the first run: %d accounts, %d moved, %d waiting, %d unchecked", got.Accounts, len(got.Moved), len(got.Waiting), got.Unchecked)
		}
		if _, id := entryID("u0007"); id != "entryuuid:"+uuidOf(7) {
			t.Fatalf("u0007's id after the first run: %q", id)
		}

		// Sales is renamed: 601 entries get a new DN, more than one page
		if moved := d.Rename(sales, "ou=sales-team,dc=fernhill,dc=test"); moved != n/3+1 {
			t.Fatalf("renamed %d entries", moved)
		}
		got := run("after the rename")
		if len(got.Moved) != n/3+1 || len(got.Waiting)+len(got.Disabled) != 0 || got.Held || got.Unchecked != 0 {
			t.Fatalf("after the rename: %d moved, %d waiting, %d disabled, held %v, %d unchecked",
				len(got.Moved), len(got.Waiting), len(got.Disabled), got.Held, got.Unchecked)
		}
		for i := range 2 {
			if got := run("later"); len(got.Moved)+len(got.Waiting)+len(got.Disabled) != 0 {
				t.Fatalf("run %d after the rename: %+v", i, got)
			}
		}
		if dn, _ := entryID("u0007"); dn != "uid=u0007,ou=sales-team,dc=fernhill,dc=test" {
			t.Errorf("u0007's DN: %s", dn)
		}
		if dn, _ := entryID("u1700"); dn != "uid=u1700,"+staff {
			t.Errorf("u1700's DN: %s", dn)
		}
		var disabled, moves int
		_ = db.QueryRow(ctx, `SELECT COUNT(*) FROM accounts WHERE status <> 'active'`).Scan(&disabled)
		_ = db.QueryRow(ctx, `SELECT COUNT(*) FROM audit_log WHERE action = 'account.directory_entry_moved' AND via = ?`,
			auditlog.ViaSystem).Scan(&moves)
		if disabled != 0 || moves != n/3+1 {
			t.Errorf("%d accounts disabled, %d moves audited", disabled, moves)
		}
		// Lea keeps what she had, and signs in at her new DN
		script.do("GET", "/api/me", nil).want(t, 200, "lea's token after the rename")
		s.client("192.0.2.172").do("POST", "/api/auth/login", map[string]any{"username": "lea", "password": "lea-directory-pass"}).
			want(t, 200, "lea at her new DN")

		// A sign-in also follows a move the job has not seen yet
		d.Rename("uid=lea,ou=sales-team,dc=fernhill,dc=test", "uid=lea,"+staff)
		s.client("192.0.2.173").do("POST", "/api/auth/login", map[string]any{"username": "lea", "password": "lea-directory-pass"}).
			want(t, 200, "lea moved again")
		if dn, _ := entryID("lea"); dn != "uid=lea,"+staff {
			t.Errorf("lea's DN after her sign-in: %s", dn)
		}
		_ = db.QueryRow(ctx, `SELECT COUNT(*) FROM audit_log WHERE action = 'account.directory_entry_moved' AND via <> ?`,
			auditlog.ViaSystem).Scan(&moves)
		if moves != 1 {
			t.Errorf("moves audited at sign-in: %d", moves)
		}
	})
}

// Without an id the DN decides: a renamed OU looks gone, and only the
// hold-back, which an admin sets, keeps the job from disabling it.
func TestARenamedOUWithoutIDsIsHeldOnlyByTheShare(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		const (
			n     = 30
			sales = "ou=sales,dc=fernhill,dc=test"
			staff = "ou=staff,dc=fernhill,dc=test"
		)
		ouOf := func(i int) string {
			if i < n/5 {
				return sales
			}
			return staff
		}
		entries := []fakeldap.Entry{{DN: dirService, Password: dirPassword}}
		for i := range n {
			name := fmt.Sprintf("u%04d", i)
			entries = append(entries, person("uid="+name+","+ouOf(i), name, name+"-pass", "", ""))
		}
		d, err := fakeldap.Start("127.0.0.1", entries...)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(d.Close)
		settings := func(extra map[string]any) answer {
			t.Helper()
			owner.stepUp(ownerPassword)
			body := map[string]any{"base_dn": "dc=fernhill,dc=test", "user_filter": peopleFilter, "group_map": []any{}, "default_role": "manager"}
			for k, v := range extra {
				body[k] = v
			}
			return owner.do("PATCH", "/api/settings/ldap", directorySettings(t, owner, d, body))
		}
		if v := settings(nil).want(t, 200, "save").data(); v["hold_back_percent"] != float64(50) || v["unchecked_alert_hours"] != float64(24) ||
			v["attr_entry_id"] != "" {
			t.Fatalf("the defaults: %v", v)
		}
		for _, bad := range []map[string]any{{"hold_back_percent": 101}, {"hold_back_percent": -1}, {"unchecked_alert_hours": 721},
			{"attr_entry_id": "entry UUID"}, {"attr_entry_id": "(uid=*)"}} {
			if a := settings(bad); a.status != 400 && a.status != 422 {
				t.Errorf("settings %v: %d %s", bad, a.status, a.raw)
			}
		}
		directoryAccounts(t, db, s.clock.Now(), n, ouOf)
		run := entryJob(t, s, db)
		run("first")
		var id string
		_ = db.QueryRow(context.Background(), `SELECT directory_entry_id FROM accounts WHERE username = 'u0001'`).Scan(&id)
		if id != "" {
			t.Fatalf("an id from a directory without one: %q", id)
		}
		// A fifth renamed, under the default half: the DN rule disables them
		d.Rename(sales, "ou=sales-team,dc=fernhill,dc=test")
		if got := run("rename seen"); got.Held || len(got.Waiting) != n/5 {
			t.Fatalf("rename seen: %+v", got)
		}
		// With the share at a tenth, the second answer holds back
		settings(map[string]any{"hold_back_percent": 10}).want(t, 200, "hold back at a tenth")
		if got := run("rename confirmed"); !got.Held || len(got.Disabled) != 0 {
			t.Fatalf("held at a tenth: %+v", got)
		}
		// Back at half, the same answer disables them
		settings(map[string]any{"hold_back_percent": 50}).want(t, 200, "hold back at half")
		if got := run("rename again"); got.Held || len(got.Disabled) != n/5 {
			t.Fatalf("at half: %+v", got)
		}
	})
}

// An entry deleted and made again at the same DN between two runs is
// another person: the account is disabled with everything of its holder
// ended, and gets the new entry only by an admin's action (#1042).
func TestAnEntryMadeAgainAtItsDNIsAnotherPerson(t *testing.T) {
	for _, c := range []struct {
		name, attr, setting, first, second string
	}{
		{"entryUUID", "entryUUID", "", "6f1c9a2e-0d4b-4c7e-9a51-2b8e7f3d4c10", "0a9b8c7d-6e5f-4a3b-8c2d-1e0f9a8b7c6d"},
		{"objectGUID", "objectGUID", "", "\x10\x32\x54\x76\x98\xba\xdc\xfe\x01\x23\x45\x67\x89\xab\xcd\xef",
			"\x10\x32\x54\x76\x98\xba\xdc\xfe\x01\x23\x45\x67\x89\xab\xcd\xee"},
		{"set by the admin", "nsUniqueId", "nsUniqueId", "8a1f2b3c-11e0aa01-80f3d2c1-5e6f7a8b", "8a1f2b3c-11e0aa01-80f3d2c1-5e6f7a8c"},
	} {
		t.Run(c.name, func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) { entryMadeAgain(t, db, c.attr, c.setting, c.first, c.second) })
		})
	}
}

func entryMadeAgain(t *testing.T, db *store.DB, attr, setting, first, second string) {
	s := newServer(t, db, nil)
	owner := s.setup()
	owner.stepUp(ownerPassword)
	const tomDN = "uid=tom,ou=people,dc=fernhill,dc=test"
	d, err := fakeldap.Start("127.0.0.1", fakeldap.Entry{DN: dirService, Password: dirPassword},
		person(leaStaff, "lea", "lea-directory-pass", attr, first),
		person(tomDN, "tom", "tom-directory-pass", attr, "a"+first[1:]),
		// Bea's entry and her colleagues' keep the run under the hold-back
		person("uid=bea,ou=people,dc=fernhill,dc=test", "bea", "bea-directory-pass", attr, "b"+first[1:]),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	owner.do("PATCH", "/api/settings/ldap", directorySettings(t, owner, d, map[string]any{
		"base_dn": "dc=fernhill,dc=test", "user_filter": peopleFilter, "group_map": []any{}, "attr_entry_id": setting, "default_role": "manager"})).want(t, 200, "save")
	for i, name := range []string{"tom", "bea"} {
		s.client(fmt.Sprintf("192.0.2.%d", 180+i)).do("POST", "/api/auth/login", map[string]any{"username": name,
			"password": name + "-directory-pass"}).want(t, 200, name)
	}
	lea := secureClient(s, "192.0.2.185")
	lea.do("POST", "/api/auth/login", map[string]any{"username": "lea", "password": "lea-directory-pass"}).want(t, 200, "lea")
	id := lea.do("GET", "/api/me", nil).want(t, 200, "me").data()["id"].(string)
	lea.stepUp("lea-directory-pass")
	key := passkeytest.New(pbxOrigin)
	addPasskey(t, lea, key, "Laptop").want(t, 201, "passkey")
	script := s.client("192.0.2.186")
	script.bearer = lea.do("POST", "/api/tokens", map[string]any{"name": "Wallboard", "full": true}).want(t, 201, "token").data()["token"].(string)
	run := entryJob(t, s, db)
	run("first")
	status := func() string {
		t.Helper()
		return owner.do("GET", "/api/users/"+id, nil).want(t, 200, "user").data()["status"].(string)
	}

	// Lea's entry is deleted and made again, for another person, before
	// the next run
	d.Remove(leaStaff)
	d.Put(person(leaStaff, "lea", "new-lea-pass", attr, second))
	if a := passkeySignIn(t, secureClient(s, "192.0.2.187"), key, ""); a.status != 403 {
		t.Errorf("the former holder's passkey: %d %s", a.status, a.raw)
	}
	if a := s.client("192.0.2.188").do("POST", "/api/auth/login", map[string]any{"username": "lea", "password": "new-lea-pass"}); a.status == 200 ||
		a.code() != "account_signs_in_otherwise" {
		t.Errorf("the new entry's password on the former holder's account: %d %s", a.status, a.raw)
	}
	if got := run("replaced once"); len(got.Waiting) != 1 || len(got.Disabled) != 0 {
		t.Fatalf("the first answer: %+v", got)
	}
	if got := run("replaced twice"); len(got.Disabled) != 1 {
		t.Fatalf("the second answer: %+v", got)
	}
	if status() != "disabled" {
		t.Fatal("the account of a replaced entry is active")
	}
	if a := script.do("GET", "/api/me", nil); a.status != 401 {
		t.Errorf("the former holder's token: %d %s", a.status, a.raw)
	}
	var details string
	_ = db.QueryRow(context.Background(), `SELECT details FROM audit_log WHERE action = 'account.directory_entry_gone'`).Scan(&details)
	if !strings.Contains(details, `"reason":"replaced"`) || !strings.Contains(details, `"webauthn_credentials_removed":1`) ||
		!strings.Contains(details, `"api_access_revoked":1`) {
		t.Errorf("audit of the replaced entry: %s", details)
	}
	// The job never gives the account to the new entry
	for i := range 2 {
		if got := run("later"); len(got.Enabled) != 0 || status() != "disabled" {
			t.Fatalf("run %d enabled the account of a replaced entry: %+v", i, got)
		}
	}
	// An admin gives it the new entry: the next run enables it, and the
	// new person signs in
	sealer, _ := auth.NewSealer("a-test-secret-of-length")
	rb, err := identity.BindEntry(context.Background(), db, signinproof.ForTest(), sealer, "lea", "", auditlog.Actor{Via: auditlog.ViaLocal}, s.clock.Now())
	if err != nil || rb.Unchanged {
		t.Fatalf("forget-directory-entry: %+v %v", rb, err)
	}
	if got := run("after the admin"); len(got.Enabled) != 1 {
		t.Fatalf("after the admin: %+v", got)
	}
	s.client("192.0.2.189").do("POST", "/api/auth/login", map[string]any{"username": "lea", "password": "new-lea-pass"}).
		want(t, 200, "the new person after the admin's action")
}

// An entry the service account may not read is that entry's alone: the
// job checks the others, counts it, and tells the admins who may change
// that account when it could not check it for longer than the set time,
// in their departments or companies (#1041).
func TestOneEntryTheDirectoryRefusesStopsNoOtherCheck(t *testing.T) {
	for _, multi := range []bool{false, true} {
		name := "departments"
		if multi {
			name = "companies"
		}
		t.Run(name, func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) { refusedEntry(t, db, multi) })
		})
	}
}

func refusedEntry(t *testing.T, db *store.DB, multi bool) {
	s := newServer(t, db, nil)
	owner := s.setup()
	owner.stepUp(ownerPassword)
	ctx := context.Background()
	if multi {
		if err := db.SetConfig(ctx, access.MultiCompanyKey, "1"); err != nil {
			t.Fatal(err)
		}
	}
	head := defaultDepartment(t, owner)
	branch := s.department(owner, "Branch")
	s.addUser(owner, "gina", head, "group_admin")
	s.addUser(owner, "gabi", branch, "group_admin")
	s.addUser(owner, "rita", branch, "receptionist")
	const tomDN = "uid=tom,ou=people,dc=fernhill,dc=test"
	d, err := fakeldap.Start("127.0.0.1", fakeldap.Entry{DN: dirService, Password: dirPassword},
		person(leaStaff, "lea", "lea-directory-pass", "entryUUID", uuidOf(1)),
		person(tomDN, "tom", "tom-directory-pass", "entryUUID", uuidOf(2)),
		person("uid=bea,ou=people,dc=fernhill,dc=test", "bea", "bea-directory-pass", "entryUUID", uuidOf(3)),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	settings := func(dept string) {
		t.Helper()
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/settings/ldap", directorySettings(t, owner, d, map[string]any{
			"base_dn": "dc=fernhill,dc=test", "user_filter": peopleFilter, "group_map": []any{}, "default_department_id": dept,
			"unchecked_alert_hours": 1})).want(t, 200, "save")
	}
	// Lea and Bea of Head office, Tom of Branch
	settings(head)
	for i, name := range []string{"lea", "bea"} {
		s.client(fmt.Sprintf("192.0.2.%d", 190+i)).do("POST", "/api/auth/login", map[string]any{"username": name,
			"password": name + "-directory-pass"}).want(t, 200, name)
	}
	settings(branch)
	tom := s.client("192.0.2.192")
	tom.do("POST", "/api/auth/login", map[string]any{"username": "tom", "password": "tom-directory-pass"}).want(t, 200, "tom")
	tomID := tom.do("GET", "/api/me", nil).want(t, 200, "tom").data()["id"].(string)
	sealer, _ := auth.NewSealer("a-test-secret-of-length")
	run := func() (identity.Checked, error) {
		t.Helper()
		got, err := identity.CheckEntries(ctx, db, sealer, s.clock.Now())
		s.clock.Add(identity.EntryInterval/2 + time.Second)
		owner.do("GET", "/api/me", nil).want(t, 200, "the owner stays")
		return got, err
	}
	row := func(c *client) map[string]any {
		t.Helper()
		return homeAttentionMap(t, c.do("GET", "/api/console/home", nil).want(t, 200, "home").data())["directory_accounts_unchecked"]
	}
	events := func() int {
		var n int
		_ = db.QueryRow(ctx, `SELECT COUNT(*) FROM event_log WHERE code = 'accounts.directory_unchecked'`).Scan(&n)
		return n
	}

	// The service account may not read Tom's entry, and Lea left
	d.AnswerSearches(func(base string) int64 {
		if ldapSame(base, tomDN) {
			return 50 // insufficientAccessRights
		}
		return 0
	})
	d.Remove(leaStaff)
	got, err := run()
	if err != nil || got.Unchecked != 1 || len(got.Waiting) != 1 {
		t.Fatalf("the first run: %+v %v", got, err)
	}
	if got, err = run(); err != nil || len(got.Disabled) != 1 || got.Disabled[0] != "lea" {
		t.Fatalf("the second run did not go on past Tom's entry: %+v %v", got, err)
	}
	if r := row(owner); r != nil {
		t.Fatalf("a row before the hour: %v", r)
	}
	// An hour later Tom's entry is still unchecked: the admins hear of it
	start := s.clock.Now()
	for events() == 0 {
		if r := row(owner); r != nil {
			t.Fatalf("a row before the notice: %v", r)
		}
		if _, err := run(); err != nil {
			t.Fatal(err)
		}
		if s.clock.Now().Sub(start) > 3*time.Hour {
			t.Fatal("no notice after three hours")
		}
	}
	if s.clock.Now().Sub(start) < time.Hour-identity.EntryInterval {
		t.Fatalf("a notice after %s", s.clock.Now().Sub(start))
	}
	if r := row(owner); r == nil || r["count"] != float64(1) || r["href"] != "/admin/people?flag=directory_unchecked" ||
		r["details"].(map[string]any)["hours"] != "1" {
		t.Fatalf("the owner's row: %v", r)
	}
	gabi := s.login("gabi", "gabi-password", "192.0.2.193")
	gina := s.login("gina", "gina-password", "192.0.2.194")
	rita := s.login("rita", "rita-password", "192.0.2.195")
	if r := row(gabi); r == nil || r["count"] != float64(1) {
		t.Errorf("Branch's admin: %v", r)
	}
	if r := row(gina); r != nil {
		t.Errorf("Head office's admin sees Branch's account: %v", r)
	}
	if r := row(rita); r != nil {
		t.Errorf("a receptionist, who may not change accounts, sees %v", r)
	}
	if ids := peopleIDs(t, gabi, "directory_unchecked"); len(ids) != 1 || ids[0] != tomID {
		t.Errorf("Branch's People: %v", ids)
	}
	if ids := peopleIDs(t, gina, "directory_unchecked"); len(ids) != 0 {
		t.Errorf("Head office's People: %v", ids)
	}
	for range 3 {
		if _, err := run(); err != nil {
			t.Fatal(err)
		}
	}
	if n := events(); n != 1 {
		t.Errorf("notices while it lasts: %d, want one", n)
	}

	// The directory answers for Tom again: the row goes
	d.AnswerSearches(nil)
	if got, err := run(); err != nil || got.Unchecked != 0 {
		t.Fatalf("Tom's entry answered: %+v %v", got, err)
	}
	if r := row(owner); r != nil {
		t.Errorf("the row stayed: %v", r)
	}
	if ids := peopleIDs(t, owner, "directory_unchecked"); len(ids) != 0 {
		t.Errorf("People after the answer: %v", ids)
	}

	// A directory that cannot be reached for longer than the hour: every
	// active directory account is late, and the admins hear it once more
	d.Close()
	for range 10 {
		if _, err := run(); err == nil {
			t.Fatal("an answer from a directory that is down")
		}
	}
	if r := row(owner); r == nil || r["count"] != float64(2) {
		t.Errorf("the owner's row while the directory is down: %v", r)
	}
	if n := events(); n != 2 {
		t.Errorf("notices: %d, want two", n)
	}
}

// An admin may name an id attribute that people can write themselves. A
// person who copies a colleague's value into their own entry signs in to
// neither account, and the job does not move the colleague's account to
// that entry when the colleague leaves.
func TestAnIDOfAnotherNameElsewhereIsNotTheAccounts(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		const malDN = "uid=mal,ou=people,dc=fernhill,dc=test"
		d, err := fakeldap.Start("127.0.0.1", fakeldap.Entry{DN: dirService, Password: dirPassword},
			person(leaStaff, "lea", "lea-directory-pass", "employeeNumber", "E1"),
			person(malDN, "mal", "mal-directory-pass", "employeeNumber", "E2"),
			person("uid=bea,ou=people,dc=fernhill,dc=test", "bea", "bea-directory-pass", "employeeNumber", "E3"),
			person("uid=ben,ou=people,dc=fernhill,dc=test", "ben", "ben-directory-pass", "employeeNumber", "E4"),
		)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(d.Close)
		owner.do("PATCH", "/api/settings/ldap", directorySettings(t, owner, d, map[string]any{
			"base_dn": "dc=fernhill,dc=test", "user_filter": peopleFilter, "group_map": []any{}, "attr_entry_id": "employeeNumber",
			"default_role": "manager"})).want(t, 200, "save")
		for i, name := range []string{"lea", "mal", "bea", "ben"} {
			s.client(fmt.Sprintf("192.0.2.%d", 200+i)).do("POST", "/api/auth/login", map[string]any{"username": name,
				"password": name + "-directory-pass"}).want(t, 200, name)
		}
		lea := secureClient(s, "192.0.2.205")
		lea.do("POST", "/api/auth/login", map[string]any{"username": "lea", "password": "lea-directory-pass"}).want(t, 200, "lea")
		lea.stepUp("lea-directory-pass")
		key := passkeytest.New(pbxOrigin)
		addPasskey(t, lea, key, "Laptop").want(t, 201, "passkey")
		run := entryJob(t, s, db)
		run("first")

		// Mal writes Lea's value into her own entry
		d.Put(person(malDN, "mal", "mal-directory-pass", "employeeNumber", "E1"))
		if a := s.client("192.0.2.206").do("POST", "/api/auth/login", map[string]any{"username": "mal", "password": "mal-directory-pass"}); a.status == 200 ||
			a.code() != "account_signs_in_otherwise" {
			t.Fatalf("mal with lea's id while lea is there: %d %s", a.status, a.raw)
		}
		// Lea leaves: her account is not moved to Mal's entry, and her
		// passkey no longer signs in
		d.Remove(leaStaff)
		for i := range 3 {
			if got := run("after lea left"); len(got.Moved) != 0 {
				t.Fatalf("run %d moved %v", i, got.Moved)
			}
		}
		var dn string
		_ = db.QueryRow(context.Background(), `SELECT external_id FROM accounts WHERE username = 'lea'`).Scan(&dn)
		if dn != leaStaff {
			t.Errorf("lea's account follows mal's entry: %s", dn)
		}
		if a := s.client("192.0.2.207").do("POST", "/api/auth/login", map[string]any{"username": "mal", "password": "mal-directory-pass"}); a.status == 200 ||
			a.code() != "account_signs_in_otherwise" {
			t.Errorf("mal with lea's id after lea left: %d %s", a.status, a.raw)
		}
		if a := passkeySignIn(t, secureClient(s, "192.0.2.208"), key, ""); a.status != 403 {
			t.Errorf("lea's passkey after she left: %d %s", a.status, a.raw)
		}
	})
}

// An id attribute that is not unique (several people share a value)
// still signs each person in to their own account, and the job disables
// nobody for it.
func TestAnIDAttributeThatIsNotUniqueSignsEveryoneInToTheirOwn(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		names := []string{"lea", "tom", "bea"}
		entries := []fakeldap.Entry{{DN: dirService, Password: dirPassword}}
		for _, n := range names {
			entries = append(entries, person("uid="+n+",ou=people,dc=fernhill,dc=test", n, n+"-directory-pass", "departmentNumber", "42"))
		}
		d, err := fakeldap.Start("127.0.0.1", entries...)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(d.Close)
		owner.do("PATCH", "/api/settings/ldap", directorySettings(t, owner, d, map[string]any{
			"base_dn": "dc=fernhill,dc=test", "user_filter": peopleFilter, "group_map": []any{}, "attr_entry_id": "departmentNumber",
			"default_role": "manager"})).want(t, 200, "save")
		run := entryJob(t, s, db)
		for round := range 2 {
			for i, n := range names {
				c := s.client(fmt.Sprintf("192.0.2.%d", 210+i))
				c.do("POST", "/api/auth/login", map[string]any{"username": n, "password": n + "-directory-pass"}).want(t, 200, n)
				if me := c.do("GET", "/api/me", nil).want(t, 200, "me").data(); me["username"] != n {
					t.Errorf("round %d: %s signed in as %v", round, n, me["username"])
				}
			}
			if got := run("job"); len(got.Waiting)+len(got.Disabled)+len(got.Moved) != 0 {
				t.Errorf("round %d: the job acted on a shared value: %+v", round, got)
			}
		}
	})
}
