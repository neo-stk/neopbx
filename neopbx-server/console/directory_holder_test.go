package console

import (
	"context"
	"encoding/json"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"image/color"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/identity"
	"github.com/neodeskapp/neopbx/neopbx-server/console/passkeys/passkeytest"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/fakeldap"
)

// A directory account belongs to a directory entry. When an admin gives
// it another entry, or the directory no longer has its entry, the person
// who held it must not keep signing in with what they made before: a
// passkey, an API token, a session (#995).

const (
	leaStaff       = "uid=lea,ou=people,dc=fernhill,dc=test"
	leaContractors = "uid=lea,ou=contractors,dc=fernhill,dc=test"
)

// twoLeas is a directory with two entries that sign in as lea, settings
// that find people by their address, and Lea of the first entry signed in
// with a passkey and an API token.
func twoLeas(t *testing.T, s *server, owner *client) (d *fakeldap.Server, lea *client, key *passkeytest.Authenticator, token, id string) {
	t.Helper()
	d, err := fakeldap.Start("127.0.0.1",
		fakeldap.Entry{DN: dirService, Password: dirPassword},
		fakeldap.Entry{DN: leaStaff, Password: "lea-directory-pass", Attrs: map[string][]string{
			"uid": {"lea"}, "mail": {"lea.brandt@fernhill.test"}, "objectClass": {"person"}}},
		fakeldap.Entry{DN: "uid=tom,ou=people,dc=fernhill,dc=test", Password: "tom-directory-pass", Attrs: map[string][]string{
			"uid": {"tom"}, "mail": {"tom.berg@fernhill.test"}, "objectClass": {"person"}}},
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	owner.do("PATCH", "/api/settings/ldap", directorySettings(t, owner, d, map[string]any{
		"base_dn": "dc=fernhill,dc=test", "user_filter": "(&(objectClass=person)(|(mail={username})(uid={username})))", "group_map": []any{},
		"default_role": "manager",
	})).want(t, 200, "save")
	lea = secureClient(s, "192.0.2.140")
	lea.do("POST", "/api/auth/login", map[string]any{"username": "lea.brandt@fernhill.test", "password": "lea-directory-pass"}).want(t, 200, "lea")
	id = lea.do("GET", "/api/me", nil).want(t, 200, "me").data()["id"].(string)
	lea.stepUp("lea-directory-pass")
	// The second entry of the name comes later, as when the directory
	// reuses a name
	d.Put(fakeldap.Entry{DN: leaContractors, Password: "other-lea-pass", Attrs: map[string][]string{
		"uid": {"Lea"}, "mail": {"lea.other@fernhill.test"}, "objectClass": {"person"}}})
	key = passkeytest.New(pbxOrigin)
	addPasskey(t, lea, key, "Laptop").want(t, 201, "passkey")
	token = lea.do("POST", "/api/tokens", map[string]any{"name": "Wallboard", "full": true}).want(t, 201, "token").data()["token"].(string)
	return d, lea, key, token, id
}

func TestAnotherDirectoryEntryEndsEveryCredentialOfTheAccount(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		_, lea, key, token, id := twoLeas(t, s, owner)
		script := s.client("192.0.2.141")
		script.bearer = token
		script.do("GET", "/api/me", nil).want(t, 200, "the token works before")
		passkeySignIn(t, secureClient(s, "192.0.2.142"), key, "").want(t, 200, "the passkey works before")
		upload(lea, "/api/me/avatar", colourField(t, color.NRGBA{R: 200, A: 255}, 40)).want(t, 200, "the former holder's picture")

		sealer, err := auth.NewSealer("a-test-secret-of-length")
		if err != nil {
			t.Fatal(err)
		}
		ctx := context.Background()
		r, err := identity.BindEntry(ctx, db, signinproof.ForTest(), sealer, "lea", leaContractors, auditlog.Actor{Name: "root", Via: auditlog.ViaLocal}, s.clock.Now())
		if err != nil {
			t.Fatal(err)
		}
		if r.Ended.Sessions != 2 || r.Ended.Tokens != 1 || r.Ended.Passkeys != 1 || !r.Ended.SecondFactor {
			t.Errorf("ended %+v, want 2 sessions, 1 token, 1 passkey and the second factor", r.Ended)
		}
		if a := lea.do("GET", "/api/me", nil); a.status != 401 {
			t.Errorf("a session of the old entry still answers: %d", a.status)
		}
		if a := script.do("GET", "/api/me", nil); a.status != 401 {
			t.Errorf("the API token of the old entry still answers: %d", a.status)
		}
		if a := passkeySignIn(t, secureClient(s, "192.0.2.143"), key, ""); a.status == 200 {
			t.Errorf("the passkey of the old entry still signs in: %s", a.raw)
		}
		var passkeys int
		var factor string
		_ = db.QueryRow(ctx, `SELECT COUNT(*) FROM passkeys WHERE account_id = ?`, id).Scan(&passkeys)
		_ = db.QueryRow(ctx, `SELECT second_factor FROM accounts WHERE id = ?`, id).Scan(&factor)
		var pictureRows int
		_ = db.QueryRow(ctx, `SELECT COUNT(*) FROM account_pictures WHERE account_id = ?`, id).Scan(&pictureRows)
		if passkeys != 0 || factor != "" || pictureRows != 0 {
			t.Errorf("passkeys %d, second factor %q, picture rows %d after the change", passkeys, factor, pictureRows)
		}
		entries := owner.do("GET", "/api/audit-log?action=account.directory_entry_changed", nil).want(t, 200, "audit").items()
		if len(entries) != 1 {
			t.Fatalf("audit entries %v", entries)
		}
		d := entries[0].(map[string]any)["details"].(map[string]any)
		if d["api_access_revoked"] != float64(1) || d["webauthn_credentials_removed"] != float64(1) || d["second_factor_removed"] != true ||
			d["previous_dn"] != leaStaff || d["dn"] != leaContractors {
			t.Errorf("audit details %v", d)
		}
		// The person of the named entry signs in to an account with
		// nothing of the former holder's
		moved := secureClient(s, "192.0.2.144")
		moved.do("POST", "/api/auth/login", map[string]any{"username": "lea.other@fernhill.test", "password": "other-lea-pass"}).want(t, 200, "the named entry")
		if me := moved.do("GET", "/api/me", nil).want(t, 200, "me").data(); me["id"] != id || me["second_factor"] != "" {
			t.Errorf("after the change: %v", me)
		}
	})
}

// A directory account whose entry the directory no longer has: a passkey
// sign-in asks the directory and is refused at once. The job disables the
// account only on a clear answer for that entry heard twice, never on an
// answer that found less than it should, and enables it again when the
// entry is back unless an admin changed its status meanwhile.
func TestADirectoryAccountWithoutItsEntryStopsSigningIn(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		d, lea, key, token, id := twoLeas(t, s, owner)
		d.Remove(leaContractors)
		tom := s.client("192.0.2.145")
		tom.do("POST", "/api/auth/login", map[string]any{"username": "tom.berg@fernhill.test", "password": "tom-directory-pass"}).want(t, 200, "tom")
		tomID := tom.do("GET", "/api/me", nil).want(t, 200, "tom").data()["id"].(string)
		script := s.client("192.0.2.146")
		script.bearer = token
		sealer, err := auth.NewSealer("a-test-secret-of-length")
		if err != nil {
			t.Fatal(err)
		}
		ctx := context.Background()
		run := func(what string) identity.Checked {
			t.Helper()
			got, err := identity.CheckEntries(ctx, db, sealer, s.clock.Now())
			if err != nil {
				t.Fatalf("%s: %v", what, err)
			}
			// The next run, as soon as it may confirm what this one heard
			// (sessions stay within their idle time)
			s.clock.Add(identity.EntryInterval/2 + time.Second)
			return got
		}
		status := func(uid string) string {
			t.Helper()
			return owner.do("GET", "/api/users/"+uid, nil).want(t, 200, "user").data()["status"].(string)
		}
		leaEntry := fakeldap.Entry{DN: leaStaff, Password: "lea-directory-pass", Attrs: map[string][]string{
			"uid": {"lea"}, "mail": {"lea.brandt@fernhill.test"}, "objectClass": {"person"}}}
		tomEntry := fakeldap.Entry{DN: "uid=tom,ou=people,dc=fernhill,dc=test", Password: "tom-directory-pass", Attrs: map[string][]string{
			"uid": {"tom"}, "mail": {"tom.berg@fernhill.test"}, "objectClass": {"person"}}}

		// The directory cannot be asked: the passkey is refused as a
		// password would be, and the job changes nothing
		d.Close()
		if a := passkeySignIn(t, secureClient(s, "192.0.2.147"), key, ""); a.status != 503 || a.code() != "directory_unavailable" {
			t.Errorf("a passkey while the directory is down: %d %s", a.status, a.raw)
		}
		if _, err := identity.CheckEntries(ctx, db, sealer, s.clock.Now()); err == nil {
			t.Error("the job had an answer from a directory that is down")
		}
		lea.do("GET", "/api/me", nil).want(t, 200, "a directory that is down disables nobody")

		d2, err := fakeldap.Start("127.0.0.1", fakeldap.Entry{DN: dirService, Password: dirPassword}, leaEntry, tomEntry)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(d2.Close)
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/settings/ldap", directorySettings(t, owner, d2, map[string]any{
			"base_dn": "dc=fernhill,dc=test", "user_filter": "(&(objectClass=person)(|(mail={username})(uid={username})))", "group_map": []any{},
			"default_role": "manager",
		})).want(t, 200, "the directory is back")
		passkeySignIn(t, secureClient(s, "192.0.2.148"), key, "").want(t, 200, "the passkey while the entry is there")

		// Every entry gone at once reads as a fault of the directory or
		// its settings: nothing changes, the admins hear of it once
		d2.Remove(leaStaff)
		d2.Remove(tomEntry.DN)
		for i := range 3 {
			if got := run("all gone"); !got.Held || len(got.Waiting)+len(got.Disabled) != 0 {
				t.Fatalf("every entry gone, run %d: %+v", i, got)
			}
			lea.do("GET", "/api/me", nil).want(t, 200, "lea while the check holds back")
			tom.do("GET", "/api/me", nil).want(t, 200, "tom while the check holds back")
		}
		if status(id) != "active" || status(tomID) != "active" {
			t.Fatal("a check that held back disabled someone")
		}
		home := homeAttentionMap(t, owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data())
		if r := home["directory_check_held"]; r == nil || r["count"] != float64(2) {
			t.Errorf("home row of the held check: %v", r)
		}
		var held int
		_ = db.QueryRow(ctx, `SELECT COUNT(*) FROM event_log WHERE code = 'accounts.directory_check_held'`).Scan(&held)
		if held != 1 {
			t.Errorf("events of the held check: %d, want one", held)
		}

		// An entry the user filter no longer finds (a filter changed by
		// mistake looks the same) proves nothing: tom stays
		d2.Put(fakeldap.Entry{DN: tomEntry.DN, Password: "tom-directory-pass", Attrs: map[string][]string{
			"uid": {"tom"}, "mail": {"tom.berg@fernhill.test"}, "objectClass": {"device"}}})
		// Lea's entry is gone: her passkey is refused at once, the job
		// waits for a second answer, then disables her
		if a := passkeySignIn(t, secureClient(s, "192.0.2.149"), key, ""); a.status != 403 || a.code() != "account_disabled" {
			t.Errorf("a passkey of a gone entry: %d %s", a.status, a.raw)
		}
		// A step-up with the passkey asks the directory too
		token, opts := ceremonyOf(t, lea.do("POST", "/api/auth/step-up/passkey", map[string]any{}).want(t, 200, "step-up options"))
		cred, err := key.Get(opts)
		if err != nil {
			t.Fatal(err)
		}
		if a := lea.do("POST", "/api/auth/step-up", map[string]any{"passkey": map[string]any{"ceremony": token, "credential": json.RawMessage(cred)}}); a.status != 403 {
			t.Errorf("a step-up with the passkey of a gone entry: %d %s", a.status, a.raw)
		}
		if got := run("first"); got.Held || len(got.Waiting) != 1 || len(got.Disabled) != 0 {
			t.Fatalf("the first answer: %+v", got)
		}
		lea.do("GET", "/api/me", nil).want(t, 200, "one answer disables nobody")
		if got := run("second"); len(got.Disabled) != 1 || got.Disabled[0] != "lea" {
			t.Fatalf("the second answer: %+v", got)
		}
		if a := lea.do("GET", "/api/me", nil); a.status != 401 {
			t.Errorf("a session of the gone entry: %d", a.status)
		}
		if a := script.do("GET", "/api/me", nil); a.status != 401 && a.status != 403 {
			t.Errorf("the token of the gone entry: %d %s", a.status, a.raw)
		}
		if status(id) != "disabled" || status(tomID) != "active" {
			t.Errorf("after the job: lea %s, tom %s", status(id), status(tomID))
		}
		run("third")
		if status(tomID) != "active" {
			t.Error("an entry the filter does not find disabled tom")
		}
		var reason string
		_ = db.QueryRow(ctx, `SELECT details FROM audit_log WHERE action = 'account.directory_entry_gone' AND via = 'system'`).Scan(&reason)
		if !strings.Contains(reason, `"reason":"missing"`) {
			t.Errorf("audit of the gone entry: %s", reason)
		}
		home = homeAttentionMap(t, owner.do("GET", "/api/console/home", nil).data())
		if r := home["directory_accounts_disabled"]; r == nil || r["count"] != float64(1) || r["href"] != "/admin/people?flag=directory_entry_gone" {
			t.Errorf("home row of the disabled account: %v", r)
		}
		if r := home["directory_check_held"]; r != nil {
			t.Errorf("the held row stayed: %v", r)
		}
		if ids := peopleIDs(t, owner, "directory_entry_gone"); len(ids) != 1 || ids[0] != id {
			t.Errorf("People with a gone entry: %v", ids)
		}
		var disabledEvents int
		_ = db.QueryRow(ctx, `SELECT COUNT(*) FROM event_log WHERE code = 'accounts.directory_disabled' AND details LIKE '%lea%'`).Scan(&disabledEvents)
		if disabledEvents != 1 {
			t.Errorf("events of the disabled account: %d", disabledEvents)
		}

		// Lea's entry is back: the job enables her again. An entry that
		// was missing comes back as a new object, which may be another
		// person's: her token and passkey ended
		d2.Put(leaEntry)
		if got := run("back"); len(got.Enabled) != 1 {
			t.Fatalf("the entry back: %+v", got)
		}
		if status(id) != "active" {
			t.Fatalf("lea after her entry came back: %s", status(id))
		}
		if a := script.do("GET", "/api/me", nil); a.status != 401 {
			t.Errorf("the token of the former entry after it came back: %d %s", a.status, a.raw)
		}
		if a := passkeySignIn(t, secureClient(s, "192.0.2.150"), key, ""); a.status == 200 {
			t.Errorf("the passkey of the former entry after it came back: %s", a.raw)
		}
		_ = db.QueryRow(ctx, `SELECT details FROM audit_log WHERE action = 'account.directory_entry_back'`).Scan(&reason)
		if !strings.Contains(reason, `"api_access_revoked":1`) {
			t.Errorf("audit of the entry back: %s", reason)
		}
		// Lea signs in again and makes a token
		lea = s.client("192.0.2.151")
		lea.do("POST", "/api/auth/login", map[string]any{"username": "lea.brandt@fernhill.test", "password": "lea-directory-pass"}).want(t, 200, "lea again")
		lea.stepUp("lea-directory-pass")
		script.bearer = lea.do("POST", "/api/tokens", map[string]any{"name": "Wallboard", "full": true}).want(t, 201, "token").data()["token"].(string)
		if r := homeAttentionMap(t, owner.do("GET", "/api/console/home", nil).data())["directory_accounts_disabled"]; r != nil {
			t.Errorf("the row stayed: %v", r)
		}

		// An Active Directory entry marked disabled counts as gone; an
		// admin who disables the account meanwhile keeps it disabled
		d2.Put(fakeldap.Entry{DN: leaStaff, Password: "lea-directory-pass", Attrs: map[string][]string{
			"uid": {"lea"}, "mail": {"lea.brandt@fernhill.test"}, "objectClass": {"person"}, "userAccountControl": {"514"}}})
		run("disabled once")
		if got := run("disabled twice"); len(got.Disabled) != 1 {
			t.Fatalf("an entry disabled in Active Directory: %+v", got)
		}
		// Enabled in Active Directory again, it is the same object: the
		// token works again
		d2.Put(leaEntry)
		if got := run("enabled in the directory"); len(got.Enabled) != 1 {
			t.Fatalf("an entry enabled in Active Directory: %+v", got)
		}
		script.do("GET", "/api/me", nil).want(t, 200, "the token after the entry was enabled in Active Directory")
		if status(id) != "active" {
			t.Fatal("lea after her entry was enabled in Active Directory")
		}
		d2.Put(fakeldap.Entry{DN: leaStaff, Password: "lea-directory-pass", Attrs: map[string][]string{
			"uid": {"lea"}, "mail": {"lea.brandt@fernhill.test"}, "objectClass": {"person"}, "userAccountControl": {"514"}}})
		run("disabled once more")
		if got := run("disabled twice more"); len(got.Disabled) != 1 {
			t.Fatalf("an entry disabled in Active Directory again: %+v", got)
		}
		if status(id) != "disabled" {
			t.Fatal("lea after her entry was disabled in Active Directory again")
		}
		owner.do("POST", "/api/users/"+id+"/disable", nil).want(t, 200, "an admin disables lea too")
		d2.Put(leaEntry)
		if got := run("back after the admin"); len(got.Enabled) != 0 || status(id) != "disabled" {
			t.Errorf("the job enabled an account an admin disabled: %+v %s", got, status(id))
		}
	})
}

// Local and provider accounts never ask the directory: their passkeys
// sign in while the directory is down.
func TestPasskeysOfOtherAccountsDoNotAskTheDirectory(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.https = true
		owner.stepUp(ownerPassword)
		d := fakeDirectory(t)
		owner.do("PATCH", "/api/settings/ldap", directorySettings(t, owner, d, nil)).want(t, 200, "save")
		local := passkeytest.New(pbxOrigin)
		addPasskey(t, owner, local, "Laptop").want(t, 201, "the owner's passkey")

		p := idp(t, s)
		pid := addProvider(t, owner, p, nil)
		c := secureClient(s, "192.0.2.155")
		providerSignIn(t, c, p, pid, mira)
		a := c.do("GET", "/api/auth/oidc/step-up?return_to=/account", nil)
		p.Next(mira)
		back := browse(t, a.header.Get("Location"))
		c.do("GET", back.Path+"?"+back.RawQuery, nil)
		provider := passkeytest.New(pbxOrigin)
		addPasskey(t, c, provider, "Phone").want(t, 201, "mira's passkey")

		d.Close()
		passkeySignIn(t, secureClient(s, "192.0.2.156"), local, "").want(t, 200, "a local account while the directory is down")
		passkeySignIn(t, secureClient(s, "192.0.2.157"), provider, "").want(t, 200, "a provider account while the directory is down")
	})
}

// The job acts only on a clear answer for the entry it asked for. A
// directory that answers a search with a referral, a size or time limit
// or an error, for that entry or for another one, disables nobody; nor
// does a base DN that no longer holds the entry, which refuses the
// passkey as it refuses the password. An admin who disables the account
// while the job asks the directory keeps it disabled.
func TestTheDirectoryCheckActsOnlyOnAClearAnswerForTheEntry(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		d, _, key, _, id := twoLeas(t, s, owner)
		d.Remove(leaContractors)
		tom := s.client("192.0.2.160")
		tom.do("POST", "/api/auth/login", map[string]any{"username": "tom.berg@fernhill.test", "password": "tom-directory-pass"}).want(t, 200, "tom")
		sealer, err := auth.NewSealer("a-test-secret-of-length")
		if err != nil {
			t.Fatal(err)
		}
		ctx := context.Background()
		run := func() (identity.Checked, error) {
			got, err := identity.CheckEntries(ctx, db, sealer, s.clock.Now())
			s.clock.Add(identity.EntryInterval/2 + time.Second)
			return got, err
		}
		status := func() string {
			t.Helper()
			return owner.do("GET", "/api/users/"+id, nil).want(t, 200, "user").data()["status"].(string)
		}
		settings := func(base string) {
			t.Helper()
			owner.stepUp(ownerPassword)
			owner.do("PATCH", "/api/settings/ldap", directorySettings(t, owner, d, map[string]any{
				"base_dn": base, "user_filter": "(&(objectClass=person)(|(mail={username})(uid={username})))", "group_map": []any{},
				"default_role": "manager",
			})).want(t, 200, "settings")
		}

		// A base DN that no longer holds Lea's entry: her passkey is
		// refused, as her password is, and the job proves nothing by it
		settings("ou=contractors,dc=fernhill,dc=test")
		if a := passkeySignIn(t, secureClient(s, "192.0.2.161"), key, ""); a.status == 200 {
			t.Errorf("a passkey of an entry outside the base DN signed in")
		}
		d.Remove(leaStaff)
		for i := range 2 {
			if got, err := run(); err != nil || len(got.Waiting)+len(got.Disabled) != 0 {
				t.Fatalf("outside the base DN, run %d: %+v %v", i, got, err)
			}
		}
		settings("dc=fernhill,dc=test")

		// Lea's entry is gone; the first run hears it, and a run soon
		// after it does not count as the second
		if got, err := identity.CheckEntries(ctx, db, sealer, s.clock.Now()); err != nil || len(got.Waiting) != 1 {
			t.Fatalf("the first answer: %+v %v", got, err)
		}
		s.clock.Add(identity.EntryInterval/2 - time.Second)
		if got, err := run(); err != nil || len(got.Disabled) != 0 {
			t.Fatalf("a second answer too soon: %+v %v", got, err)
		}
		// Then every kind of unclear answer and refusal for her entry
		// (a refusal for another entry is TestOneEntryTheDirectoryRefusesStopsNoOtherCheck)
		for _, code := range []int64{10, 3, 4, 11, 50, 51, 52, 53, 80} {
			d.AnswerSearches(func(base string) int64 {
				if ldapSame(base, leaStaff) {
					return code
				}
				return 0
			})
			got, _ := run()
			if len(got.Disabled) != 0 || status() != "active" {
				t.Fatalf("result %d for her entry disabled lea: %+v", code, got)
			}
		}
		d.AnswerSearches(nil)

		// An admin disables Lea while the job asks the directory: when her
		// entry is back, the job leaves her disabled
		d.AnswerSearches(func(base string) int64 {
			if ldapSame(base, leaStaff) {
				d.AnswerSearches(nil)
				owner.do("POST", "/api/users/"+id+"/disable", nil)
			}
			return 0
		})
		got, err := run()
		if err != nil {
			t.Fatal(err)
		}
		if status() != "disabled" {
			t.Fatalf("lea after the admin's disable: %s, %+v", status(), got)
		}
		d.Put(fakeldap.Entry{DN: leaStaff, Password: "lea-directory-pass", Attrs: map[string][]string{
			"uid": {"lea"}, "mail": {"lea.brandt@fernhill.test"}, "objectClass": {"person"}}})
		if got, err := run(); err != nil || len(got.Enabled) != 0 || status() != "disabled" {
			t.Errorf("the job undid the admin's disable: %+v %v %s", got, err, status())
		}
	})
}

func ldapSame(a, b string) bool {
	return strings.EqualFold(strings.ReplaceAll(a, " ", ""), strings.ReplaceAll(b, " ", ""))
}
