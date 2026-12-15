package console

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/passkeys/passkeytest"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/fakeoidc"
)

// An account's e-mail address links a provider's person (Link accounts by
// e-mail address) only when it was proven to be the account's: an admin
// set it, or the person opened the link mailed to it. A link ends every
// credential the account had and mails it (#962).

var confirmLinkInMail = regexp.MustCompile(`https?://[^\s"<]+/confirm-email#([0-9a-f]{64})`)

// setEmail gives an account a confirmed address straight in the store.
func setEmail(t *testing.T, db *store.DB, username, email string) {
	t.Helper()
	if _, err := db.Exec(context.Background(), `UPDATE accounts SET email = ?, email_confirmed = 1 WHERE username = ?`, email, username); err != nil {
		t.Fatal(err)
	}
}

// confirmingServer is a console with mail and a console address, the fake
// provider with Link accounts by e-mail address on, and its owner.
func confirmingServer(t *testing.T, db *store.DB, extra map[string]any) (*server, *client, *fakeoidc.Provider, string, func() []parsed) {
	t.Helper()
	s, fake := mailServer(t, db)
	owner := s.setup()
	configureMail(t, owner, fake)
	owner.do("PATCH", "/api/settings/accounts", map[string]any{"public_url": "https://pbx.fernhill-it.example"}).want(t, 200, "console address")
	p := idp(t, s)
	body := map[string]any{"auto_provision": false, "link_by_email": true}
	for k, v := range extra {
		body[k] = v
	}
	id := addProvider(t, owner, p, body)
	seen := 0
	mails := func() []parsed {
		s.deliver()
		all := fake.Mails()
		var out []parsed
		for _, m := range all[seen:] {
			out = append(out, readMail(t, m))
		}
		seen = len(all)
		return out
	}
	mails()
	return s, owner, p, id, mails
}

// The fault of #962: a local user types a colleague's address under Your
// account; the colleague's first provider sign-in must not land in the
// user's account, not with the address waiting for its link and not with
// one stored before addresses were confirmed.
func TestATypedAddressLinksNoProviderPerson(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, owner, p, id, mails := confirmingServer(t, db, nil)
		dept := defaultDepartment(t, owner)
		eve := s.addUser(owner, "eve", dept, "user")
		ec := s.login("eve", "eve-password", "192.0.2.130")
		ec.stepUp("eve-password")
		me := ec.do("PATCH", "/api/me", map[string]any{"email": mira.Email}).want(t, 200, "type mira's address").data()
		if me["email"] != "" || me["email_pending"] != mira.Email || me["email_confirmed"] != false {
			t.Fatalf("the typed address became the account's at once: %v", me)
		}
		got := mails()
		if len(got) != 1 || got[0].to != mira.Email {
			t.Fatalf("mails %+v, want one confirmation to Mira", got)
		}

		mc := s.client("192.0.2.131")
		if a := providerSignIn(t, mc, p, id, mira); a.header.Get("Location") != "/login?error=no_account" || mc.cookies["neopbx.sid"] != nil {
			t.Fatalf("an address waiting for its link linked: %d %s", a.status, a.header.Get("Location"))
		}

		// An address stored before addresses were confirmed counts as typed
		if _, err := db.Exec(context.Background(), `UPDATE accounts SET email = ?, email_confirmed = 0 WHERE id = ?`, mira.Email, eve); err != nil {
			t.Fatal(err)
		}
		if u := owner.do("GET", "/api/users/"+eve, nil).want(t, 200, "eve").data(); u["email"] != mira.Email || u["email_confirmed"] != false {
			t.Fatalf("the admin does not see the address as unconfirmed: %v", u)
		}
		mc = s.client("192.0.2.132")
		if a := providerSignIn(t, mc, p, id, mira); a.header.Get("Location") != "/login?error=no_account" || mc.cookies["neopbx.sid"] != nil {
			t.Fatalf("an unconfirmed address linked: %d %s", a.status, a.header.Get("Location"))
		}
		if u := owner.do("GET", "/api/users/"+eve, nil).data(); u["identity_source"] != "local" {
			t.Fatalf("Eve's account was linked: %v", u)
		}
		ec.do("GET", "/api/me", nil).want(t, 200, "Eve keeps her own account")
	})
}

// Changing one's own address needs a step-up and the link mailed to the
// new address; until it is opened the old address stays. The link is on
// the console address whatever Host the request named, works once, and
// the old address hears of the change.
func TestOwnAddressChangeNeedsAStepUpAndTheMailedLink(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, owner, _, _, mails := confirmingServer(t, db, nil)
		ben := s.addUser(owner, "ben", defaultDepartment(t, owner), "user")
		owner.do("PATCH", "/api/users/"+ben, map[string]any{"email": "ben@fernhill-it.example"}).want(t, 200, "admin sets the address")
		bc := s.login("ben", "ben-password", "192.0.2.140")
		bc.headers["Host"] = "pbx.attacker.example"
		if me := bc.do("GET", "/api/me", nil).data(); me["email_confirmed"] != true {
			t.Fatalf("an address the admin set is not confirmed: %v", me)
		}
		if a := bc.do("PATCH", "/api/me", map[string]any{"email": "ben.schulz@fernhill-it.example"}); a.status != 403 || a.code() != "step_up_required" {
			t.Fatalf("a change without a step-up: %d %s", a.status, a.raw)
		}
		bc.do("PATCH", "/api/me", map[string]any{"first_name": "Ben"}).want(t, 200, "names need no step-up")
		bc.stepUp("ben-password")
		me := bc.do("PATCH", "/api/me", map[string]any{"email": "ben.schulz@fernhill-it.example"}).want(t, 200, "change").data()
		if me["email"] != "ben@fernhill-it.example" || me["email_confirmed"] != true || me["email_pending"] != "ben.schulz@fernhill-it.example" ||
			me["email_pending_until"] == nil {
			t.Fatalf("before the link: %v", me)
		}
		got := mails()
		if len(got) != 1 || got[0].to != "ben.schulz@fernhill-it.example" || strings.Contains(got[0].text+got[0].html, "attacker") {
			t.Fatalf("confirmation mails %+v", got)
		}
		link := confirmLinkInMail.FindStringSubmatch(got[0].text)
		if link == nil || !strings.HasPrefix(link[0], "https://pbx.fernhill-it.example/confirm-email#") {
			t.Fatalf("no link on the console address in %q", got[0].text)
		}
		if a := bc.do("POST", "/api/me/email-confirmation", nil); a.status != 429 || a.code() != "email_confirmation_recent" {
			t.Fatalf("a second mail at once: %d %s", a.status, a.raw)
		}
		if a := bc.do("PATCH", "/api/me", map[string]any{"email": "someone.else@fernhill-it.example"}); a.status != 429 ||
			a.code() != "email_confirmation_recent" {
			t.Fatalf("a second change at once: %d %s", a.status, a.raw)
		}
		anon := s.client("198.51.100.141")
		info := anon.do("GET", "/api/auth/email-confirmations/"+link[1], nil).want(t, 200, "peek").data()
		if info["username"] != "ben" || info["email"] != "ben.schulz@fernhill-it.example" {
			t.Fatalf("peek %v", info)
		}
		if me := bc.do("GET", "/api/me", nil).data(); me["email"] != "ben@fernhill-it.example" {
			t.Fatalf("reading the link changed the address: %v", me)
		}
		anon.do("POST", "/api/auth/email-confirmations/"+link[1], nil).want(t, 200, "confirm")
		me = bc.do("GET", "/api/me", nil).data()
		if me["email"] != "ben.schulz@fernhill-it.example" || me["email_confirmed"] != true || me["email_pending"] != "" {
			t.Fatalf("after the link: %v", me)
		}
		if a := anon.do("POST", "/api/auth/email-confirmations/"+link[1], nil); a.status != 404 || a.code() != "link_invalid" {
			t.Fatalf("the link worked twice: %d %s", a.status, a.raw)
		}
		got = mails()
		if len(got) != 1 || got[0].to != "ben@fernhill-it.example" || !strings.Contains(got[0].text, "ben.schulz@fernhill-it.example") {
			t.Fatalf("notice to the old address %+v", got)
		}

		// A link ends after a day, and a cancelled change sends nothing
		s.clock.Add(10 * time.Minute)
		bc.stepUp("ben-password")
		bc.do("PATCH", "/api/me", map[string]any{"email": "b.schulz@fernhill-it.example"}).want(t, 200, "second change")
		late := confirmLinkInMail.FindStringSubmatch(mails()[0].text)
		bc.do("DELETE", "/api/me/email-confirmation", nil).want(t, 200, "cancel")
		if a := anon.do("POST", "/api/auth/email-confirmations/"+late[1], nil); a.status != 404 {
			t.Fatalf("a cancelled change was confirmed: %d %s", a.status, a.raw)
		}
		// Cancelling does not start the one-mail-a-minute limit afresh,
		// else one step-up could mail any address again and again
		if a := bc.do("PATCH", "/api/me", map[string]any{"email": "b.schulz@fernhill-it.example"}); a.status != 429 ||
			a.code() != "email_confirmation_recent" {
			t.Fatalf("a change right after a cancelled one: %d %s", a.status, a.raw)
		}
		if got := mails(); len(got) != 0 {
			t.Fatalf("mails within the minute: %+v", got)
		}
		s.clock.Add(time.Minute)
		bc.do("PATCH", "/api/me", map[string]any{"email": "b.schulz@fernhill-it.example"}).want(t, 200, "third change")
		late = confirmLinkInMail.FindStringSubmatch(mails()[0].text)
		s.clock.Add(25 * time.Hour)
		if a := anon.do("POST", "/api/auth/email-confirmations/"+late[1], nil); a.status != 404 {
			t.Fatalf("an expired link worked: %d %s", a.status, a.raw)
		}
		if me := s.login("ben", "ben-password", "192.0.2.142").do("GET", "/api/me", nil).data(); me["email"] != "ben.schulz@fernhill-it.example" {
			t.Fatalf("the address changed without its link: %v", me)
		}
	})
}

// Without mail or a console address no link can reach the new address,
// so the change is refused, and the old address stays.
func TestOwnAddressChangeNeedsMailAndTheConsoleAddress(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, fake := mailServer(t, db)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		if a := owner.do("PATCH", "/api/me", map[string]any{"email": "olivia@fernhill-it.example"}); a.status != 409 ||
			a.code() != "email_confirmation_unavailable" {
			t.Fatalf("without mail: %d %s", a.status, a.raw)
		}
		configureMail(t, owner, fake)
		if a := owner.do("PATCH", "/api/me", map[string]any{"email": "olivia@fernhill-it.example"}); a.status != 409 ||
			a.code() != "public_url_required" {
			t.Fatalf("without a console address: %d %s", a.status, a.raw)
		}
		if me := owner.do("GET", "/api/me", nil).data(); me["email"] != "" || me["email_pending"] != "" {
			t.Fatalf("a refused change was kept: %v", me)
		}
		// Taking the address away needs no mail
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"public_url": "https://pbx.fernhill-it.example"}).want(t, 200, "console address")
		owner.do("PATCH", "/api/me", map[string]any{"email": "olivia@fernhill-it.example"}).want(t, 200, "change")
		owner.do("PATCH", "/api/me", map[string]any{"email": ""}).want(t, 200, "remove")
		if me := owner.do("GET", "/api/me", nil).data(); me["email"] != "" || me["email_pending"] != "olivia@fernhill-it.example" {
			t.Fatalf("after removing: %v", me)
		}
	})
}

// An address stored unconfirmed (from before, or typed) becomes linkable
// when an admin who may manage the account confirms it, or when the person
// asks for a mail to it and opens the link.
func TestAnUnconfirmedAddressIsConfirmedByAnAdminOrByMail(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, owner, p, id, mails := confirmingServer(t, db, nil)
		dept := defaultDepartment(t, owner)
		ctx := context.Background()
		for _, name := range []string{"mira", "ben"} {
			uid := s.addUser(owner, name, dept, "user")
			email := mira.Email
			if name == "ben" {
				email = ben.Email
			}
			if _, err := db.Exec(ctx, `UPDATE accounts SET email = ?, email_confirmed = 0 WHERE id = ?`, email, uid); err != nil {
				t.Fatal(err)
			}
		}
		miraID, benID := s.userID(owner, "mira"), s.userID(owner, "ben")

		// A manager of another department may not confirm it
		other := s.department(owner, "Branch")
		s.addUser(owner, "max", other, "manager")
		mx := s.login("max", "max-password", "192.0.2.150")
		if a := mx.do("PATCH", "/api/users/"+miraID, map[string]any{"email_confirmed": true}); a.status != 404 && a.status != 403 {
			t.Fatalf("a manager of another department confirmed: %d %s", a.status, a.raw)
		}
		owner.do("PATCH", "/api/users/"+miraID, map[string]any{"email_confirmed": true}).want(t, 200, "the owner confirms")
		mc := s.client("192.0.2.151")
		providerSignIn(t, mc, p, id, mira)
		if me := mc.do("GET", "/api/me", nil).want(t, 200, "linked").data(); me["id"] != miraID || me["identity_source"] != "oidc" {
			t.Fatalf("the confirmed address did not link: %v", me)
		}

		// Ben confirms his own
		bc := s.login("ben", "ben-password", "192.0.2.152")
		mails()
		bc.do("POST", "/api/me/email-confirmation", nil).want(t, 200, "send a confirmation")
		got := mails()
		if len(got) != 1 || got[0].to != ben.Email {
			t.Fatalf("mails %+v", got)
		}
		s.client("198.51.100.153").do("POST", "/api/auth/email-confirmations/"+confirmLinkInMail.FindStringSubmatch(got[0].text)[1], nil).
			want(t, 200, "confirm")
		if a := bc.do("POST", "/api/me/email-confirmation", nil); a.status != 409 || a.code() != "email_nothing_to_confirm" {
			t.Fatalf("a confirmed address asks for a mail again: %d %s", a.status, a.raw)
		}
		bp := s.client("192.0.2.154")
		providerSignIn(t, bp, p, id, ben)
		if me := bp.do("GET", "/api/me", nil).want(t, 200, "linked").data(); me["id"] != benID {
			t.Fatalf("Ben's confirmed address did not link: %v", me)
		}
	})
}

// A link ends every credential of the account from before: console
// sessions, API tokens, passkeys, the second factor, web push, the secret
// of faxes by mail; it is audited and mailed to the account's address.
func TestALinkEndsEveryCredentialOfTheAccount(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, owner, p, id, mails := confirmingServer(t, db, nil)
		ctx := context.Background()
		miraID := s.addUser(owner, "mira", defaultDepartment(t, owner), "manager")
		owner.do("PATCH", "/api/users/"+miraID, map[string]any{"email": mira.Email}).want(t, 200, "admin sets the address")
		old := secureClient(s, "192.0.2.160")
		old.headers["Host"] = "pbx.fernhill-it.example"
		old.do("POST", "/api/auth/login", map[string]any{"username": "mira", "password": "mira-password"}).want(t, 200, "login")
		tok := old.do("POST", "/api/tokens", map[string]any{"name": "Wallboard", "full": true}).want(t, 201, "token").data()["token"].(string)
		old.stepUp("mira-password")
		secret, _ := enrol(t, s, old)
		s.clock.Add(time.Minute) // the enrolment's code is used
		old.do("POST", "/api/auth/step-up", map[string]any{"password": "mira-password", "code": totp(t, s, secret, 0)}).want(t, 200, "step-up")
		addPasskey(t, old, passkeytest.New("https://pbx.fernhill-it.example"), "Laptop").want(t, 201, "passkey")
		for _, q := range []string{
			`INSERT INTO push_subscriptions (account_id, endpoint, p256dh, auth, created_at) VALUES (?, 'https://push.fernhill.test/1', 'k', 'a', ?)`,
			`INSERT INTO fax_mail_secrets (account_id, secret, created_at) VALUES (?, 'sealed', ?)`,
		} {
			if _, err := db.Exec(ctx, q, miraID, store.TimeValue(s.clock.Now())); err != nil {
				t.Fatal(err)
			}
		}
		script := s.client("192.0.2.161")
		script.bearer = tok
		script.do("GET", "/api/me", nil).want(t, 200, "the token works before")
		mails()

		mc := s.client("192.0.2.162")
		providerSignIn(t, mc, p, id, mira)
		if me := mc.do("GET", "/api/me", nil).want(t, 200, "linked").data(); me["id"] != miraID || me["second_factor"] != "" || me["has_password"] != false {
			t.Fatalf("after the link: %v", me)
		}
		if a := old.do("GET", "/api/me", nil); a.status != http.StatusUnauthorized {
			t.Errorf("the session from before still answers: %d", a.status)
		}
		if a := script.do("GET", "/api/me", nil); a.status != http.StatusUnauthorized {
			t.Errorf("the token from before still answers: %d", a.status)
		}
		for table, want := range map[string]int{"passkeys": 0, "push_subscriptions": 0, "fax_mail_secrets": 0, "sessions": 1} {
			var n int
			if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM `+table+` WHERE account_id = ?`, miraID).Scan(&n); err != nil {
				t.Fatal(err)
			}
			if n != want {
				t.Errorf("%s: %d rows of the account, want %d", table, n, want)
			}
		}
		var totp, codes string
		if err := db.QueryRow(ctx, `SELECT totp_secret, recovery_codes FROM accounts WHERE id = ?`, miraID).Scan(&totp, &codes); err != nil {
			t.Fatal(err)
		}
		if totp != "" || codes != "" {
			t.Error("the second factor's secret or recovery codes stayed")
		}
		entries := owner.do("GET", "/api/audit-log?action=account.identity_linked", nil).want(t, 200, "audit").items()
		if len(entries) != 1 {
			t.Fatalf("audit entries %v", entries)
		}
		d := entries[0].(map[string]any)["details"].(map[string]any)
		if d["sessions_ended"] != float64(1) || d["api_access_revoked"] != float64(1) || d["webauthn_credentials_removed"] != float64(1) ||
			d["second_factor_removed"] != true {
			t.Errorf("audit details %v", d)
		}
		got := mails()
		var notice *parsed
		for i := range got {
			if got[i].subject == "Your account now signs in through Fernhill Login" {
				notice = &got[i]
			}
		}
		if notice == nil || notice.to != mira.Email || !strings.Contains(notice.text, "Fernhill Login") {
			t.Fatalf("no link notice in %+v", got)
		}
	})
}

// A provider whose discovery document lists the claims it sends without
// email_verified never says an address is verified: Link accounts by
// e-mail address refuses to switch on for it.
func TestLinkByEmailIsRefusedForAProviderThatNeverVerifiesAddresses(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		p := idp(t, s)
		p.NeverVerifiesAddresses()
		dept := defaultDepartment(t, owner)
		body := map[string]any{"name": "Entra", "enabled": true, "issuer_url": p.URL, "client_id": p.ClientID, "client_secret": clientSecret,
			"allowed_networks": []string{"127.0.0.1"}, "default_department_id": dept, "default_role": "user", "link_by_email": true}
		if a := owner.do("POST", "/api/settings/oidc/providers", body); a.status != 409 || a.code() != "link_needs_verified_addresses" {
			t.Fatalf("create with the link: %d %s", a.status, a.raw)
		}
		body["link_by_email"] = false
		id := owner.do("POST", "/api/settings/oidc/providers", body).want(t, 201, "create without the link").data()["id"].(string)
		if a := owner.do("PATCH", "/api/settings/oidc/providers/"+id, map[string]any{"link_by_email": true}); a.status != 409 ||
			a.code() != "link_needs_verified_addresses" {
			t.Fatalf("switch the link on: %d %s", a.status, a.raw)
		}
		if v := owner.do("GET", "/api/settings/oidc/providers/"+id, nil).data(); v["link_by_email"] != false {
			t.Fatalf("the refused switch was saved: %v", v)
		}
	})
}

// A click to call pairing approved before a link hands out no token
// after it: the extension would act as the account for a year.
func TestAClickToCallPairingApprovedBeforeALinkGivesNoToken(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, owner, p, id, _ := confirmingServer(t, db, nil)
		miraID := s.addUser(owner, "mira", defaultDepartment(t, owner), "user")
		owner.do("PATCH", "/api/users/"+miraID, map[string]any{"email": mira.Email}).want(t, 200, "admin sets the address")
		owner.do("POST", "/api/extensions", map[string]any{"number": "301", "name": "Mira", "account_id": miraID}).want(t, 201, "extension")
		old := s.login("mira", "mira-password", "192.0.2.170")
		ext := extensionClient(s, pollSecret)
		st := ext.do("POST", "/api/clicktocall/pairings", map[string]any{"client_name": "Firefox"}).want(t, 201, "start").data()
		pid, code := st["id"].(string), st["code"].(string)
		old.do("POST", "/api/clicktocall/pairings/approve", map[string]any{"code": code}).want(t, 200, "approve")

		providerSignIn(t, s.client("192.0.2.171"), p, id, mira)
		if u := owner.do("GET", "/api/users/"+miraID, nil).data(); u["identity_source"] != "oidc" {
			t.Fatalf("not linked: %v", u)
		}
		a := ext.do("POST", "/api/clicktocall/pairings/"+pid+"/token", nil)
		if tok, _ := a.data()["token"].(string); strings.HasPrefix(tok, "npt_") {
			t.Fatalf("a pairing approved before the link got a token after it: %s", a.raw)
		}
	})
}

// Two accounts with the same confirmed address: linking is ambiguous and
// must link neither.
func TestTwoAccountsWithOneConfirmedAddressLinkNeither(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, owner, p, id, _ := confirmingServer(t, db, nil)
		dept := defaultDepartment(t, owner)
		a1 := s.addUser(owner, "mira", dept, "user")
		a2 := s.addUser(owner, "eve", dept, "user")
		// Confirmed on both before an address could be refused as
		// confirmed elsewhere (#996)
		owner.do("PATCH", "/api/users/"+a1, map[string]any{"email": mira.Email}).want(t, 200, "a1")
		setEmail(t, db, "eve", strings.ToUpper(mira.Email))
		mc := s.client("192.0.2.180")
		providerSignIn(t, mc, p, id, mira)
		for _, x := range []string{a1, a2} {
			if u := owner.do("GET", "/api/users/"+x, nil).data(); u["identity_source"] != "local" {
				t.Fatalf("an ambiguous address linked %s: %v", x, u)
			}
		}
	})
}

// An admin cannot vouch for their own address.
func TestAnAdminCannotConfirmTheirOwnAddress(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, owner, _, _, _ := confirmingServer(t, db, nil)
		dept := defaultDepartment(t, owner)
		adm := s.addUser(owner, "ada", dept, "group_admin")
		ac := s.login("ada", "ada-password", "192.0.2.190")
		if a := ac.do("PATCH", "/api/users/"+adm, map[string]any{"email": mira.Email}); a.status == 200 {
			t.Fatalf("an admin set and confirmed their own address: %s", a.raw)
		}
		if a := ac.do("PATCH", "/api/users/"+adm, map[string]any{"email_confirmed": true}); a.status == 200 {
			t.Fatalf("an admin confirmed their own address: %s", a.raw)
		}
	})
}

// The confirmation belongs to the address, not to the account: an
// address an admin sets as not confirmed, or one the person takes away,
// does not keep the flag of the address before, and links nobody.
func TestTheFlagDoesNotOutliveItsAddress(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, owner, p, id, _ := confirmingServer(t, db, nil)
		dept := defaultDepartment(t, owner)
		eve := s.addUser(owner, "eve", dept, "user")
		owner.do("PATCH", "/api/users/"+eve, map[string]any{"email": "eve@fernhill-it.example"}).want(t, 200, "admin sets")
		u := owner.do("PATCH", "/api/users/"+eve, map[string]any{"email": mira.Email, "email_confirmed": false}).want(t, 200, "unconfirmed").data()
		if u["email"] != mira.Email || u["email_confirmed"] != false {
			t.Fatalf("a new address kept the old one's confirmation: %v", u)
		}
		if a := providerSignIn(t, s.client("192.0.2.200"), p, id, mira); a.header.Get("Location") != "/login?error=no_account" {
			t.Fatalf("the address linked: %d %s", a.status, a.header.Get("Location"))
		}

		ben := s.addUser(owner, "ben", dept, "user")
		owner.do("PATCH", "/api/users/"+ben, map[string]any{"email": "ben@fernhill-it.example"}).want(t, 200, "admin sets")
		bc := s.login("ben", "ben-password", "192.0.2.201")
		bc.stepUp("ben-password")
		if me := bc.do("PATCH", "/api/me", map[string]any{"email": ""}).want(t, 200, "take it away").data(); me["email"] != "" ||
			me["email_confirmed"] != false {
			t.Fatalf("an empty address is confirmed: %v", me)
		}
		var flag int
		if err := db.QueryRow(context.Background(), `SELECT email_confirmed FROM accounts WHERE username = 'ben'`).Scan(&flag); err != nil || flag != 0 {
			t.Fatalf("stored flag %d %v", flag, err)
		}
	})
}

// The notice to the old address never links the Host of the request that
// opened the link: whoever holds the link chooses it. Here the console
// address was taken away after the link went out.
func TestTheChangeNoticeLinksNoHostOfTheRequest(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, owner, _, _, mails := confirmingServer(t, db, nil)
		ben := s.addUser(owner, "ben", defaultDepartment(t, owner), "user")
		owner.do("PATCH", "/api/users/"+ben, map[string]any{"email": "ben@fernhill-it.example"}).want(t, 200, "admin sets")
		bc := s.login("ben", "ben-password", "192.0.2.210")
		bc.stepUp("ben-password")
		mails()
		bc.do("PATCH", "/api/me", map[string]any{"email": "ben.schulz@fernhill-it.example"}).want(t, 200, "change")
		link := confirmLinkInMail.FindStringSubmatch(mails()[0].text)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"public_url": ""}).want(t, 200, "no console address")
		anon := s.client("198.51.100.211")
		anon.headers["Host"] = "pbx.attacker.example"
		anon.do("POST", "/api/auth/email-confirmations/"+link[1], nil).want(t, 200, "confirm")
		got := mails()
		if len(got) != 1 || got[0].to != "ben@fernhill-it.example" {
			t.Fatalf("notice %+v", got)
		}
		if strings.Contains(got[0].text, "attacker") || strings.Contains(got[0].html, "attacker") {
			t.Fatalf("the notice links the request's Host:\n%s", got[0].text)
		}
	})
}
