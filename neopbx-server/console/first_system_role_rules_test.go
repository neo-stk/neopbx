package console

import (
	"context"
	"fmt"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/fakeoidc"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/lifecycle"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The list before a first system role holds everything another party did
// to how one signs in as the account since it was made, found in the query,
// one row per kind and party with how often, so no run of entries hides
// another kind; the holder's own changes stay out (decision P151f).
func TestTheSignInChangesListEveryWayInSinceTheAccountWasMade(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		var carl, olga int64
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			var err error
			if carl, err = authn.CreateAccount(ctx, tx, signinproof.Proof{}, authn.NewAccount{Username: "carl"}, time.Now()); err != nil {
				return err
			}
			olga, err = authn.CreateAccount(ctx, tx, signinproof.ForTest(), authn.NewAccount{Username: "olga", SystemRole: "owner"}, time.Now())
			return err
		}); err != nil {
			t.Fatal(err)
		}
		target := strconv.FormatInt(carl, 10)
		other := auditlog.Actor{ID: olga, Name: "olga", Via: auditlog.ViaToken}
		self := auditlog.Actor{ID: carl, Name: "carl", Via: auditlog.ViaSession}
		write := func(a auditlog.Actor, action, targetType, id string, details map[string]any) {
			t.Helper()
			if err := auditlog.Write(ctx, db, a, auditlog.Entry{Action: action, TargetType: targetType, TargetID: id, Details: details}); err != nil {
				t.Fatal(err)
			}
		}
		// An app session of carl's, whose set-up from an invitation finished
		now := store.TimeValue(time.Now())
		if _, err := db.Exec(ctx, `INSERT INTO app_sessions (id, account_id, name, kind, thumbprint, access_hash, created_at, last_used_at,
			access_expires_at, expires_at) VALUES ('app-1', ?, 'Phone', 'phone', 'tp', 'ah', ?, ?, ?, ?)`, carl, now, now, now, now); err != nil {
			t.Fatal(err)
		}
		// Oldest first, each a way in
		write(other, "account.created", "account", target, map[string]any{"username": "carl", "maker_set_sign_in": true})
		write(other, "account.password_link_created", "account", target, nil)
		write(self, "account.password_set_by_link", "account", target, nil)
		write(auditlog.Actor{Name: "root", Via: auditlog.ViaSystem}, "account.password_reset_locally", "account", target, nil)
		write(other, "account.updated", "account", target, map[string]any{"email_changed": true, "email_confirmed": true})
		write(other, "account.updated", "account", target, map[string]any{"email_changed": false, "email_confirmed": true})
		write(other, "app_invitation.created", "account", target, nil)
		write(self, "app_invitation.used", "account", target, nil)
		write(self, "app_invitation.setup_finished", "app_session", "app-1", map[string]any{"method": "password", "account_id": target})
		write(self, "account.identity_linked", "account", target, map[string]any{"identity_source": "oidc"})
		write(other, "account.second_factor_removed", "account", target, nil)
		write(other, "account.passkey_removed", "account", target, map[string]any{"name": "Phone"})
		// Not ways in: the holder's own address, others' changes of the
		// name, and another account's link
		write(self, "account.updated", "account", target, map[string]any{"email_changed": true, "email_confirmed": true})
		for i := range 60 {
			write(other, "account.updated", "account", target, map[string]any{"first_name": fmt.Sprint("Carl", i)})
		}
		write(other, "account.password_link_created", "account", strconv.FormatInt(olga, 10), nil)
		// An account made without a password is no way in
		write(other, "account.created", "account", strconv.FormatInt(olga, 10), map[string]any{"maker_set_sign_in": false})
		// A first system role ended the app sign-in the set-up was made
		// through: the set-up still counts
		if _, err := db.Exec(ctx, `DELETE FROM app_sessions WHERE id = 'app-1'`); err != nil {
			t.Fatal(err)
		}
		// The oldest entries are older than any window
		if _, err := db.Exec(ctx, `UPDATE audit_log SET at = ? WHERE action IN ('account.created', 'account.password_link_created') AND target_id = ?`,
			store.TimeValue(time.Now().AddDate(-1, 0, 0)), target); err != nil {
			t.Fatal(err)
		}

		list := func() string {
			t.Helper()
			changes, err := lifecycle.SignInChanges(ctx, db, carl)
			if err != nil {
				t.Fatal(err)
			}
			var whats []string
			for _, c := range changes {
				whats = append(whats, fmt.Sprintf("%s %d", c.What, c.Count))
			}
			return strings.Join(whats, ",")
		}
		want := "passkey_removed 1,second_factor_removed 1,identity_linked 1,app_setup_finished 1,app_invitation_used 1,app_invitation 1,email_confirmed 1,email 1," +
			"password_reset 1,password_set 1,password_link 1,account_created 1"
		if got := list(); got != want {
			t.Errorf("changes %s, want %s", got, want)
		}

		// A run of one kind is one row with its count: no other kind goes
		for range 60 {
			write(other, "account.updated", "account", target, map[string]any{"email_changed": true, "email_confirmed": false})
		}
		want = "email 61,passkey_removed 1,second_factor_removed 1,identity_linked 1,app_setup_finished 1,app_invitation_used 1,app_invitation 1,email_confirmed 1," +
			"password_reset 1,password_set 1,password_link 1,account_created 1"
		if got := list(); got != want {
			t.Errorf("after a run of address changes: %s, want %s", got, want)
		}
	})
}

// A run of other changes cannot hide what a token did before an account
// gets its first system role: the dialog and the other owners' notice still
// name the link and the address (decision P151f).
func TestNoRunOfOtherChangesHidesTheWaysInFromTheDialogAndTheNotice(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, relay := mailServer(t, db)
		owner := s.setup()
		configureMail(t, owner, relay)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"public_url": "https://pbx.fernhill-it.example"}).want(t, 200, "console address")
		dept := defaultDepartment(t, owner)
		owner.stepUp(ownerPassword)
		clara := owner.do("POST", "/api/users", map[string]any{"username": "clara", "email": "clara@fernhill-it.example",
			"password": "clara-password-1", "department_id": dept, "role": "user"}).want(t, 201, "clara").data()["user"].(map[string]any)["id"].(string)
		owner.do("PUT", "/api/users/"+clara+"/system-role", map[string]any{"role": "owner"}).want(t, 200, "clara owner")
		carl := owner.do("POST", "/api/users", map[string]any{"username": "carl", "email": "carl@fernhill-it.example",
			"department_id": dept, "role": "user"}).want(t, 201, "carl").data()["user"].(map[string]any)["id"].(string)
		script := s.client("192.0.2.210")
		script.bearer = owner.do("POST", "/api/tokens", map[string]any{"name": "setup script", "full": true}).want(t, 201, "token").data()["token"].(string)
		script.do("POST", "/api/users/"+carl+"/password-link", nil).want(t, 201, "a token's link")
		script.do("PATCH", "/api/users/"+carl, map[string]any{"email": "it-help@elsewhere.example"}).want(t, 200, "a token's address")
		for i := range 50 {
			script.do("PATCH", "/api/users/"+carl, map[string]any{"first_name": fmt.Sprint("Carl", i)}).want(t, 200, "a name")
		}
		got := owner.do("GET", "/api/users/"+carl+"/sign-in-changes", nil).want(t, 200, "changes").data()
		var whats []string
		for _, c := range got["changes"].([]any) {
			whats = append(whats, c.(map[string]any)["what"].(string))
		}
		if strings.Join(whats, ",") != "email,password_link" {
			t.Errorf("the dialog lists %v, want the address and the link", whats)
		}
		s.deliver()
		before := len(relay.Mails())
		owner.do("PUT", "/api/users/"+carl+"/system-role", map[string]any{"role": "system_admin"}).want(t, 200, "carl system admin")
		s.deliver()
		told := false
		for _, m := range relay.Mails()[before:] {
			if p := readMail(t, m); p.to == "clara@fernhill-it.example" {
				told = true
				for _, want := range []string{"made a password link", "changed the address"} {
					if !strings.Contains(p.text, want) {
						t.Errorf("the notice lacks %q:\n%s", want, p.text)
					}
				}
			}
		}
		if !told {
			t.Error("the other owner was not told")
		}
	})
}

// A first system role ends the account's browser sessions, its app
// sign-ins and its address change waiting for its link (decision P151f).
func TestAFirstSystemRoleEndsSignInsAndAnAddressChangeWaitingForItsLink(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, relay := mailServer(t, db)
		owner := s.setup()
		configureMail(t, owner, relay)
		owner.https = true
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"public_url": pbxOrigin}).want(t, 200, "console address")
		dept := defaultDepartment(t, owner)
		owner.stepUp(ownerPassword)
		count := func(q string, args ...any) int {
			t.Helper()
			var n int
			if err := db.QueryRow(t.Context(), q, args...).Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n
		}

		// A browser session, and an address change waiting for its link
		carl := s.addUser(owner, "carl", dept, "user")
		cc := s.login("carl", "carl-password", "192.0.2.140")
		cc.stepUp("carl-password")
		cc.do("PATCH", "/api/me", map[string]any{"email": "carl.new@fernhill-it.example"}).want(t, 200, "a new address")
		if count(`SELECT COUNT(*) FROM email_confirmations WHERE account_id = ?`, carl) != 1 {
			t.Fatal("no address change waits")
		}
		// An app sign-in from an invitation
		nora := newcomer(t, owner, "nora")
		_, secret := invite(t, owner, nora, nil)
		newPhoneApp(s).redeemInvitation(secret).want(t, 200, "redeem")
		if count(`SELECT COUNT(*) FROM app_sessions WHERE account_id = ?`, nora) != 1 {
			t.Fatal("no app sign-in")
		}

		// Calling hears of it, so Asterisk lets the app's devices go
		var changed atomic.Int32
		s.srv.Deps().Calling.OnChange(func() { changed.Add(1) })
		for _, id := range []string{carl, nora} {
			owner.do("PUT", "/api/users/"+id+"/system-role", map[string]any{"role": "system_admin"}).want(t, 200, "promote")
		}
		if changed.Load() < 2 {
			t.Errorf("calling heard of %d of the two first system roles", changed.Load())
		}
		if n := count(`SELECT COUNT(*) FROM sessions WHERE account_id = ?`, carl); n != 0 {
			t.Errorf("%d browser sessions of carl after his first system role", n)
		}
		if a := cc.do("GET", "/api/me", nil); a.status != 401 {
			t.Errorf("carl's session from before answers %d", a.status)
		}
		if n := count(`SELECT COUNT(*) FROM email_confirmations WHERE account_id = ?`, carl); n != 0 {
			t.Errorf("%d address changes of carl still wait", n)
		}
		if n := count(`SELECT COUNT(*) FROM app_sessions WHERE account_id = ?`, nora); n != 0 {
			t.Errorf("%d app sign-ins of nora after her first system role", n)
		}

		// Nobody but the holder marks the address of an account with a
		// system role confirmed
		if a := owner.do("PATCH", "/api/users/"+carl, map[string]any{"email_confirmed": true}); a.status != 409 ||
			a.code() != "email_confirmed_by_holder_only" {
			t.Errorf("an owner confirms a system admin's address: %d %s", a.status, a.raw)
		}
	})
}

// SetEmail stores a confirmation for an account with a system role only
// when it is the holder's own (the mailed link): no other proof counts as
// the holder's word (decisions P151e, P151f).
func TestOnlyTheHoldersConfirmationConfirmsTheAddressOfASystemRole(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		var bea int64
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			var err error
			bea, err = authn.CreateAccount(ctx, tx, signinproof.ForTest(), authn.NewAccount{Username: "bea", SystemRole: "system_admin"}, time.Now())
			return err
		}); err != nil {
			t.Fatal(err)
		}
		for _, c := range []struct {
			name  string
			proof signinproof.Proof
			want  bool
		}{
			{"an owner's proof", signinproof.ForTest(), false},
			{"the directory", signinproof.Server(signinproof.DirectorySync), false},
			{"a provider's sign-in", signinproof.Server(signinproof.ProviderSignIn), false},
			{"the command line", signinproof.Server(signinproof.CommandLine), false},
			{"the holder's link", signinproof.Server(signinproof.EmailConfirmation), true},
		} {
			if err := db.InTx(ctx, func(tx *store.Tx) error {
				return authn.SetEmail(ctx, tx, c.proof, bea, "bea@fernhill-it.example", true, time.Now())
			}); err != nil {
				t.Fatal(err)
			}
			var confirmed, byHolder bool
			if err := db.QueryRow(ctx, `SELECT email_confirmed, email_confirmed_by_holder FROM accounts WHERE id = ?`, bea).
				Scan(&confirmed, &byHolder); err != nil {
				t.Fatal(err)
			}
			if confirmed != c.want || byHolder != c.want {
				t.Errorf("%s: confirmed %v by the holder %v, want %v", c.name, confirmed, byHolder, c.want)
			}
		}
	})
}

// A first system role that a provider's group mapping gives ends what the
// account had before as the console's does, keeps the sign-in that brought
// it, tells the owners with the mapping as the cause, and the event log
// names the sync, not the account. Later sign-ins leave the account as it
// is (decision P151f).
func TestAGroupMappingsFirstSystemRoleEndsSignInsAndTellsTheOwners(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, owner, p, id, mails := confirmingServer(t, db, map[string]any{"auto_provision": true, "link_by_email": false,
			"group_map": []map[string]any{{"group": "it", "role": "system_admin"}}})
		if _, err := db.Exec(t.Context(), `UPDATE accounts SET email = 'olivia@fernhill-it.example', email_confirmed = 1,
			email_confirmed_by_holder = 1 WHERE username = 'olivia'`); err != nil {
			t.Fatal(err)
		}
		staff := ben
		staff.Groups = []string{"staff"}
		first := s.client("192.0.2.150")
		providerSignIn(t, first, p, id, staff)
		var acct int64
		var role string
		if err := db.QueryRow(t.Context(), `SELECT id, system_role FROM accounts WHERE username = ?`, ben.Username).Scan(&acct, &role); err != nil {
			t.Fatal(err)
		}
		if role != "" {
			t.Fatalf("the first sign-in gave %q", role)
		}
		// Whoever gives a role in the console sees where it signs in
		got := owner.do("GET", fmt.Sprintf("/api/users/%d/sign-in-changes", acct), nil).want(t, 200, "changes").data()
		if got["source"] != "oidc" || got["provider"] != "Fernhill Login" {
			t.Errorf("the dialog's source %v %v", got["source"], got["provider"])
		}
		mails()

		it := ben
		it.Groups = []string{"it"}
		second := s.client("192.0.2.151")
		providerSignIn(t, second, p, id, it)
		if err := db.QueryRow(t.Context(), `SELECT system_role FROM accounts WHERE id = ?`, acct).Scan(&role); err != nil || role != "system_admin" {
			t.Fatalf("the mapping gave %q (%v)", role, err)
		}
		if a := first.do("GET", "/api/me", nil); a.status != 401 {
			t.Errorf("the sign-in from before the role answers %d", a.status)
		}
		second.do("GET", "/api/me", nil).want(t, 200, "the sign-in that brought the role")
		told := false
		for _, m := range mails() {
			if m.to == "olivia@fernhill-it.example" && m.subject == "A group mapping gave an account a system role" {
				told = true
				for _, want := range []string{"Fernhill Login", ben.Username} {
					if !strings.Contains(m.text, want) {
						t.Errorf("the notice lacks %q:\n%s", want, m.text)
					}
				}
			}
		}
		if !told {
			t.Error("the owner was not told of the mapping's system role")
		}
		var actorName string
		var actorID *int64
		if err := db.QueryRow(t.Context(), `SELECT actor_id, actor_name FROM audit_log WHERE action = 'account.roles_synced' AND target_id = ?
			ORDER BY id DESC LIMIT 1`, strconv.FormatInt(acct, 10)).Scan(&actorID, &actorName); err != nil {
			t.Fatal(err)
		}
		if actorID != nil || actorName != "Fernhill Login" {
			t.Errorf("the event log names %v %q as the one that changed the roles", actorID, actorName)
		}

		// A later sign-in writes nothing of the account again
		var before string
		if err := db.QueryRow(t.Context(), `SELECT updated_at FROM accounts WHERE id = ?`, acct).Scan(&before); err != nil {
			t.Fatal(err)
		}
		s.clock.Add(time.Hour)
		providerSignIn(t, s.client("192.0.2.152"), p, id, it)
		var after string
		if err := db.QueryRow(t.Context(), `SELECT updated_at FROM accounts WHERE id = ?`, acct).Scan(&after); err != nil {
			t.Fatal(err)
		}
		if after != before {
			t.Errorf("a later sign-in wrote the account again: %s, then %s", before, after)
		}

		// An account the mapping makes with the role: the owners are told,
		// and the event log names the sync
		lea := fakeoidc.Person{Subject: "sub-lea", Username: "lea.wolf", Email: "lea.wolf@fernhill.test", EmailVerified: true,
			Name: "Lea Wolf", Groups: []string{"it"}}
		mails()
		providerSignIn(t, s.client("192.0.2.153"), p, id, lea)
		var made int64
		if err := db.QueryRow(t.Context(), `SELECT id, system_role FROM accounts WHERE username = ?`, lea.Username).Scan(&made, &role); err != nil || role != "system_admin" {
			t.Fatalf("the new account holds %q (%v)", role, err)
		}
		told = false
		for _, m := range mails() {
			if m.to == "olivia@fernhill-it.example" && m.subject == "A group mapping gave an account a system role" && strings.Contains(m.text, lea.Username) {
				told = true
			}
		}
		if !told {
			t.Error("the owner was not told of the account the mapping made with a system role")
		}
		if err := db.QueryRow(t.Context(), `SELECT actor_id, actor_name FROM audit_log WHERE action = 'account.roles_synced' AND target_id = ?
			ORDER BY id DESC LIMIT 1`, strconv.FormatInt(made, 10)).Scan(&actorID, &actorName); err != nil {
			t.Fatalf("no roles_synced for the account made with the role: %v", err)
		}
		if actorID != nil || actorName != "Fernhill Login" {
			t.Errorf("the event log names %v %q as the one that gave the new account its role", actorID, actorName)
		}
	})
}

// Your account says when a password reset waits for the address to be
// confirmed by its holder: an account with a system role that signs in
// with a password, at an address someone else confirmed or nobody did
// (decision P151e). Nobody else is asked.
func TestYourAccountSaysWhenAPasswordResetWaitsForTheAddress(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		department := defaultDepartment(t, owner)
		s.addUser(owner, "bea", department, "user")
		set := func(query string) {
			t.Helper()
			if _, err := db.Exec(t.Context(), `UPDATE accounts SET `+query+` WHERE username = 'bea'`); err != nil {
				t.Fatal(err)
			}
		}
		asks := func(what string) bool {
			t.Helper()
			bea := s.login("bea", "bea-password", "192.0.2.160")
			return bea.do("GET", "/api/me", nil).want(t, 200, what).data()["email_confirm_for_reset"] == true
		}
		set(`email = 'bea@fernhill-it.example', email_confirmed = 1, email_confirmed_by_holder = 0`)
		if asks("an account without a system role") {
			t.Error("an account without a system role is asked to confirm for a reset")
		}
		set(`system_role = 'system_admin'`)
		if !asks("a system admin whose address someone else confirmed") {
			t.Error("a system admin whose address someone else confirmed is not asked")
		}
		set(`email_confirmed = 0`)
		if !asks("a system admin whose address nobody confirmed") {
			t.Error("a system admin whose address nobody confirmed is not asked")
		}
		set(`email_confirmed = 1, email_confirmed_by_holder = 1`)
		if asks("a system admin who confirmed the address") {
			t.Error("a system admin who confirmed the address is still asked")
		}
		set(`email_confirmed_by_holder = 0, email = ''`)
		if asks("a system admin without an address") {
			t.Error("a system admin without an address is asked to confirm one")
		}
		// One who signs in through single sign-on gets no reset mail at all
		set(`email = 'bea@fernhill-it.example'`)
		bea := s.login("bea", "bea-password", "192.0.2.161")
		set(`identity_source = 'oidc'`)
		if bea.do("GET", "/api/me", nil).want(t, 200, "single sign-on").data()["email_confirm_for_reset"] == true {
			t.Error("a system admin who signs in through single sign-on is asked to confirm for a reset")
		}
	})
}
