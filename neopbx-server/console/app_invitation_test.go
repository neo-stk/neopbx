package console

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/appsession"
	"github.com/neodeskapp/neopbx/neopbx-server/console/passkeys/passkeytest"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// newcomer adds an account without a password, as "Add a person" does, and
// returns its id.
func newcomer(t *testing.T, owner *client, username string) string {
	t.Helper()
	a := owner.do("POST", "/api/users", map[string]any{"username": username, "first_name": "Nora", "last_name": "Lindqvist",
		"email": username + "@fernhill-it.example"}).want(t, 201, "add "+username)
	return a.data()["user"].(map[string]any)["id"].(string)
}

var inviteLink = regexp.MustCompile(`^https://pbx\.example/invite#secret=([0-9a-f]{64})&v=1$`)

// invite makes an invitation for the account and returns its answer and
// secret. The owner has stepped up.
func invite(t *testing.T, owner *client, id string, body map[string]any) (map[string]any, string) {
	t.Helper()
	a := owner.do("POST", "/api/users/"+id+"/app-invitations", body).want(t, 201, "invite")
	d := a.data()
	m := inviteLink.FindStringSubmatch(d["link"].(string))
	if m == nil || d["server"] != pbxOrigin {
		t.Fatalf("invitation link %v", d)
	}
	return d, m[1]
}

func (a *phoneApp) peekInvitation(secret string) answer {
	return a.request("POST", "/api/app/invitation", "", "", map[string]any{"secret": secret})
}

func (a *phoneApp) redeemInvitation(secret string) answer {
	return a.request("POST", "/api/app/sign-in/invitation", "", "", map[string]any{"secret": secret, "install": appInstall})
}

func invitationStates(t *testing.T, owner *client, id string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, it := range owner.do("GET", "/api/users/"+id+"/app-invitations", nil).want(t, 200, "list invitations").items() {
		out = append(out, it.(map[string]any))
	}
	return out
}

func TestAppInvitationSignsInOnceAndWaitsForTheOwnSignIn(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, fake := mailServer(t, db)
		owner := s.setup()
		owner.https = true
		id := newcomer(t, owner, "nora")
		owner.do("POST", "/api/users/"+id+"/app-invitations", nil).want(t, 403, "an invitation needs a step-up")
		configureMail(t, owner, fake)
		owner.do("POST", "/api/users/"+id+"/app-invitations", map[string]any{"hours": 5}).want(t, 400, "hours off the list")
		owner.do("POST", "/api/users/"+id+"/app-invitations", map[string]any{"hours": 169}).want(t, 400, "more than 7 days")
		first, firstSecret := invite(t, owner, id, nil)
		inv := first["invitation"].(map[string]any)
		if inv["expires_at"] != "2026-12-06T09:00:00.000Z" || inv["state"] != "open" || inv["created_by"] != "olivia" {
			t.Fatalf("default invitation %v", inv)
		}
		// The store keeps only the hash
		var hash string
		if err := db.QueryRow(context.Background(), `SELECT secret_hash FROM app_invitations WHERE id = ?`, inv["id"]).Scan(&hash); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256([]byte(firstSecret))
		if hash != hex.EncodeToString(sum[:]) {
			t.Fatal("the store keeps something other than the secret's hash")
		}
		var details string
		if err := db.QueryRow(context.Background(), `SELECT details FROM audit_log WHERE action = 'app_invitation.created'`).Scan(&details); err != nil ||
			strings.Contains(details, firstSecret) {
			t.Fatalf("audit entry %q, %v", details, err)
		}

		// A second invitation ends the first
		_, secret := invite(t, owner, id, map[string]any{"hours": 72})
		a := newPhoneApp(s)
		a.peekInvitation(firstSecret).want(t, 404, "the replaced invitation")
		peek := a.peekInvitation(secret).want(t, 200, "whose invitation").data()
		if peek["username"] != "nora" || peek["display_name"] != "Nora Lindqvist" || peek["password"] != true {
			t.Fatalf("peek %v", peek)
		}

		p := phoneTokens(t, a.redeemInvitation(secret).want(t, 200, "redeem").data())
		if p.RefreshExpiresAt.Time != s.clock.Now().Add(appsession.SetupLifetime) {
			t.Fatalf("setup session ends %v", p.RefreshExpiresAt)
		}
		newPhoneApp(s).redeemInvitation(secret).want(t, 404, "an invitation works once")
		browser := secureClient(s, "203.0.113.9")
		browser.do("POST", "/api/auth/invitation", map[string]any{"secret": secret}).want(t, 404, "and not in a browser after that")

		// Nothing but the setup until the person has their own sign-in
		for _, path := range []string{"/api/me", "/api/console/bootstrap"} {
			if got := a.request("GET", path, p.AccessToken, "", nil); got.status != 403 || got.code() != "sign_in_setup_required" {
				t.Fatalf("%s before the setup: %d %s", path, got.status, got.raw)
			}
		}
		a.request("POST", "/api/app/sip-credentials", p.AccessToken, "", nil).want(t, 403, "no calling device before the setup")
		a.request("POST", "/api/app/step-up", p.AccessToken, "", map[string]any{"password": "x"}).want(t, 403, "no step-up before the setup")
		state := a.request("GET", "/api/app/setup", p.AccessToken, "", nil).want(t, 200, "setup state").data()
		if state["required"] != true || state["username"] != "nora" {
			t.Fatalf("setup state %v", state)
		}
		// The session is listed like any other, and the admin sees the use
		sessions := owner.do("GET", "/api/users/"+id+"/app-sessions", nil).want(t, 200, "sessions").items()
		if len(sessions) != 1 || sessions[0].(map[string]any)["id"] != p.SessionID {
			t.Fatalf("app sessions %v", sessions)
		}
		list := invitationStates(t, owner, id)
		if list[0]["state"] != "used" || list[0]["used_via"] != "app" || list[0]["used_ip"] != "198.51.100.74" ||
			list[0]["used_install"] != "NeoPBX on Pixel 9" || list[1]["state"] != "replaced" {
			t.Fatalf("invitations after the use %v", list)
		}
		// A refresh does not stretch the time for the setup
		s.clock.Add(5 * time.Minute)
		p = phoneTokens(t, a.refresh(p.RefreshToken).want(t, 200, "refresh in setup").data())
		if p.RefreshExpiresAt.Time != s.clock.Now().Add(appsession.SetupLifetime-5*time.Minute) {
			t.Fatalf("refresh moved the setup's end to %v", p.RefreshExpiresAt)
		}

		a.request("POST", "/api/app/setup/password", p.AccessToken, "", map[string]any{"password": "short"}).want(t, 400, "password rules")
		done := a.request("POST", "/api/app/setup/password", p.AccessToken, "", map[string]any{"password": "nora-own-password-7"}).
			want(t, 200, "own password").data()
		if done["required"] != false {
			t.Fatalf("setup answer %v", done)
		}
		a.request("POST", "/api/app/setup/password", p.AccessToken, "", map[string]any{"password": "nora-own-password-8"}).
			want(t, 409, "the setup happens once")
		a.request("GET", "/api/me", p.AccessToken, "", nil).want(t, 200, "the session works after the setup")
		p = phoneTokens(t, a.refresh(p.RefreshToken).want(t, 200, "refresh after setup").data())
		if p.RefreshExpiresAt.Time != s.clock.Now().Add(appsession.RefreshLifetime) {
			t.Fatalf("session after the setup ends %v", p.RefreshExpiresAt)
		}
		s.login("nora", "nora-own-password-7", "192.0.2.77")
		owner.do("POST", "/api/users/"+id+"/app-invitations", nil).want(t, 409, "no invitation for an account that signed in")
		if auditCount(t, db, "app_invitation.used") != 1 || auditCount(t, db, "app_invitation.setup_finished") != 1 {
			t.Fatal("use and setup are not in the audit log")
		}
		var actor, ip string
		if err := db.QueryRow(context.Background(), `SELECT actor_name, ip FROM audit_log WHERE action = 'app_invitation.used'`).Scan(&actor, &ip); err != nil ||
			actor != "nora" || ip != "198.51.100.74" {
			t.Fatalf("used by %q from %q, %v", actor, ip, err)
		}

		// The person hears about the setup
		s.deliver()
		found := false
		for _, mail := range fake.Mails() {
			m := readMail(t, mail)
			if m.subject != "Your account was set up" {
				continue
			}
			found = true
			if m.to != "nora@fernhill-it.example" || !strings.Contains(m.text, "NeoPBX on Pixel 9") || !strings.Contains(m.text, "198.51.100.74") {
				t.Fatalf("setup mail %+v", m)
			}
		}
		if !found {
			t.Fatal("no mail about the setup")
		}
	})
}

func TestAppInvitationExpiresIsWithdrawnAndEndsAnOpenSetup(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.https = true
		owner.stepUp(ownerPassword)
		id := newcomer(t, owner, "nora")
		a := newPhoneApp(s)

		_, secret := invite(t, owner, id, map[string]any{"hours": 1})
		s.clock.Add(time.Hour)
		owner = s.login("olivia", ownerPassword, "192.0.2.10")
		owner.https = true
		a.peekInvitation(secret).want(t, 404, "expired")
		a.redeemInvitation(secret).want(t, 404, "expired")
		for range 2 {
			if list := invitationStates(t, owner, id); list[0]["state"] != "expired" || list[0]["ended_at"] != list[0]["expires_at"] {
				t.Fatalf("expired invitation %v", list[0])
			}
		}
		if n := auditCount(t, db, "app_invitation.expired"); n != 1 {
			t.Fatalf("%d audit entries for one expiry", n)
		}

		owner.stepUp(ownerPassword)
		d, secret := invite(t, owner, id, nil)
		invID := d["invitation"].(map[string]any)["id"].(string)
		owner.do("DELETE", "/api/users/"+id+"/app-invitations/"+invID, nil).want(t, 200, "withdraw")
		a.peekInvitation(secret).want(t, 404, "withdrawn")
		owner.do("DELETE", "/api/users/"+id+"/app-invitations/"+invID, nil).want(t, 404, "withdrawn already")
		if list := invitationStates(t, owner, id); list[0]["state"] != "withdrawn" || auditCount(t, db, "app_invitation.withdrawn") != 1 {
			t.Fatalf("withdrawn invitation %v", list[0])
		}

		// A setup left open ends with the next invitation, and on its own
		// after an hour
		_, secret = invite(t, owner, id, nil)
		p := phoneTokens(t, a.redeemInvitation(secret).want(t, 200, "redeem").data())
		if list := owner.do("GET", "/api/users/"+id+"/app-invitations", nil).data(); list["possible"] != true {
			t.Fatalf("an unfinished setup is no sign-in: %v", list)
		}
		_, secret = invite(t, owner, id, nil)
		a.request("GET", "/api/app/setup", p.AccessToken, "", nil).want(t, 401, "the next invitation ends the open setup")
		b := newPhoneApp(s)
		p = phoneTokens(t, b.redeemInvitation(secret).want(t, 200, "redeem the next one").data())
		s.clock.Add(appsession.SetupLifetime)
		b.request("GET", "/api/app/setup", p.AccessToken, "", nil).want(t, 401, "the setup ends after an hour")
		b.refresh(p.RefreshToken).want(t, 401, "and cannot be refreshed")
	})
}

func TestAppInvitationOnlyForAccountsThatNeverSignedIn(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.https = true
		owner.stepUp(ownerPassword)
		withPassword := s.addUser(owner, "ben", "", "user")
		if a := owner.do("POST", "/api/users/"+withPassword+"/app-invitations", nil); a.status != 409 || a.code() != "invitation_not_possible" {
			t.Fatalf("an account with a password: %d %s", a.status, a.raw)
		}
		if list := owner.do("GET", "/api/users/"+withPassword+"/app-invitations", nil).data(); list["possible"] != false {
			t.Fatalf("possible for an account with a password: %v", list)
		}
		ben := s.login("ben", "ben-password", "192.0.2.31")
		id := newcomer(t, owner, "nora")
		ben.do("POST", "/api/users/"+id+"/app-invitations", nil).want(t, 403, "a user may not invite")
		ben.do("GET", "/api/users/"+id+"/app-invitations", nil).want(t, 403, "nor see invitations")

		// An invitation ends when the account gets a password another way
		_, secret := invite(t, owner, id, nil)
		link := owner.do("POST", "/api/users/"+id+"/password-link", nil).want(t, 201, "password link").data()["url"].(string)
		token := link[strings.Index(link, "#")+1:]
		browser := secureClient(s, "203.0.113.9")
		browser.do("POST", "/api/auth/password-links/"+token, map[string]any{"password": "nora-link-password-1"}).want(t, 200, "use the link")
		newPhoneApp(s).peekInvitation(secret).want(t, 404, "the account has a password now")
		newPhoneApp(s).redeemInvitation(secret).want(t, 404, "the account has a password now")

		// and when the account is disabled
		other := newcomer(t, owner, "lena")
		_, secret = invite(t, owner, other, nil)
		owner.do("POST", "/api/users/"+other+"/disable", nil).want(t, 200, "disable")
		newPhoneApp(s).redeemInvitation(secret).want(t, 404, "disabled account")
		owner.do("POST", "/api/users/"+other+"/app-invitations", nil).want(t, 409, "no invitation for a disabled account")
	})
}

func TestAppInvitationInABrowserSetsThePassword(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.https = true
		owner.stepUp(ownerPassword)
		id := newcomer(t, owner, "nora")
		_, secret := invite(t, owner, id, nil)
		browser := secureClient(s, "203.0.113.9")
		info := browser.do("POST", "/api/auth/invitation", map[string]any{"secret": secret}).want(t, 200, "whose invitation").data()
		if info["username"] != "nora" || info["display_name"] != "Nora Lindqvist" {
			t.Fatalf("peek %v", info)
		}
		browser.do("POST", "/api/auth/invitation/password", map[string]any{"secret": secret, "password": "short"}).want(t, 400, "password rules")
		browser.do("POST", "/api/auth/invitation/password", map[string]any{"secret": secret, "password": "nora-own-password-7"}).
			want(t, 200, "set the password")
		browser.do("POST", "/api/auth/invitation/password", map[string]any{"secret": secret, "password": "nora-own-password-8"}).
			want(t, 404, "once")
		newPhoneApp(s).redeemInvitation(secret).want(t, 404, "dead for the app too")
		s.login("nora", "nora-own-password-7", "192.0.2.77")
		if list := invitationStates(t, owner, id); list[0]["state"] != "used" || list[0]["used_via"] != "browser" || list[0]["used_ip"] != "203.0.113.9" {
			t.Fatalf("browser use %v", list[0])
		}
	})
}

func TestAppInvitationRefusalsSayNothingAndAreLimited(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_RATE_LIMIT_LOGIN": "100000"})
		owner := s.setup()
		owner.https = true
		owner.stepUp(ownerPassword)
		used, withdrawn := newcomer(t, owner, "nora"), newcomer(t, owner, "lena")
		_, usedSecret := invite(t, owner, used, nil)
		phoneTokens(t, newPhoneApp(s).redeemInvitation(usedSecret).want(t, 200, "redeem").data())
		d, withdrawnSecret := invite(t, owner, withdrawn, nil)
		owner.do("DELETE", "/api/users/"+withdrawn+"/app-invitations/"+d["invitation"].(map[string]any)["id"].(string), nil).want(t, 200, "withdraw")
		var first string
		for _, secret := range []string{strings.Repeat("a", 64), "short", usedSecret, withdrawnSecret} {
			for _, a := range []answer{newPhoneApp(s).peekInvitation(secret), newPhoneApp(s).redeemInvitation(secret),
				secureClient(s, "203.0.113.9").do("POST", "/api/auth/invitation", map[string]any{"secret": secret})} {
				body := fmt.Sprintf("%d %s", a.status, a.raw)
				if first == "" {
					first = body
				}
				if body != first || a.status != 404 || a.code() != "invitation_invalid" {
					t.Fatalf("refusal %s, first %s", body, first)
				}
			}
		}

		// Ten uses of one account's invitation in 15 minutes, from any address
		fresh := newcomer(t, owner, "mila")
		_, secret := invite(t, owner, fresh, nil)
		for i := range 10 {
			app := newPhoneApp(s)
			app.client.ip = fmt.Sprintf("198.51.100.%d", 10+i)
			app.peekInvitation(secret).want(t, 200, "peek")
		}
		limited := newPhoneApp(s).redeemInvitation(secret)
		if limited.status != 429 || limited.code() != "login_rate_limited" {
			t.Fatalf("eleventh use: %d %s", limited.status, limited.raw)
		}
	})
}

func TestAppInvitationLimitPerAddress(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_RATE_LIMIT_LOGIN": "3"})
		a := newPhoneApp(s)
		for range 3 {
			a.peekInvitation(strings.Repeat("b", 64)).want(t, 404, "wrong code")
		}
		if got := a.redeemInvitation(strings.Repeat("b", 64)); got.status != 429 {
			t.Fatalf("fourth try from one address: %d %s", got.status, got.raw)
		}
	})
}

func TestAppInvitationMailCarriesTheLink(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, fake := mailServer(t, db)
		owner := s.setup()
		owner.https = true
		id := newcomer(t, owner, "nora")
		configureMail(t, owner, fake)
		if response := owner.do("POST", "/api/users/"+id+"/app-invitations", map[string]any{"send_mail": true}); response.status != 409 || response.code() != "public_url_required" {
			t.Error("mailing an app invitation must require the console address")
		}
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"public_url": pbxOrigin}).want(t, 200, "set console address")
		d, _ := invite(t, owner, id, nil)
		if d["mail_queued"] != false {
			t.Fatalf("mailed without send_mail: %v", d)
		}
		d, secret := invite(t, owner, id, map[string]any{"send_mail": true, "hours": 168})
		if d["mail_queued"] != true || d["invitation"].(map[string]any)["mailed"] != true {
			t.Fatalf("not mailed: %v", d)
		}
		s.deliver()
		mails := fake.Mails()
		if len(mails) != 1 {
			t.Fatalf("%d mails", len(mails))
		}
		m := readMail(t, mails[0])
		if m.to != "nora@fernhill-it.example" || m.subject != "Set up NeoPBX" || !strings.Contains(m.text, d["link"].(string)) ||
			!strings.Contains(m.text, "Olivia invited you") || !strings.Contains(m.text, "nora") {
			t.Fatalf("invitation mail %+v", m)
		}
		var n int
		if err := db.QueryRow(context.Background(), `SELECT COUNT(*) FROM audit_log WHERE details LIKE ?`, "%"+secret+"%").Scan(&n); err != nil || n != 0 {
			t.Fatalf("the secret is in %d audit entries, %v", n, err)
		}
		var details string
		if err := db.QueryRow(context.Background(), `SELECT details FROM audit_log WHERE action = 'app_invitation.created' ORDER BY id DESC LIMIT 1`).
			Scan(&details); err != nil || !strings.Contains(details, `"mailed":true`) {
			t.Fatalf("audit entry of a mailed invitation %q, %v", details, err)
		}
	})
}

func TestAppInvitationSetupWithAPasskey(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.https = true
		owner.stepUp(ownerPassword)
		cert := sha256.Sum256([]byte("test Android certificate"))
		owner.do("PATCH", "/api/settings/apps", map[string]any{"android_sha256_fingerprints": []string{fmt.Sprintf("%X", cert)}}).
			want(t, 200, "configure association")
		id := newcomer(t, owner, "nora")
		_, secret := invite(t, owner, id, nil)
		a := newPhoneApp(s)
		peek := a.peekInvitation(secret).want(t, 200, "peek").data()
		if platforms, _ := json.Marshal(peek["passkey_platforms"]); !strings.Contains(string(platforms), "android") {
			t.Fatalf("passkey platforms %s", platforms)
		}
		p := phoneTokens(t, a.redeemInvitation(secret).want(t, 200, "redeem").data())
		origin := "android:apk-key-hash:" + base64.RawURLEncoding.EncodeToString(cert[:])
		key := passkeytest.New(origin)
		token, opts := ceremonyOf(t, a.request("POST", "/api/app/setup/passkey/options", p.AccessToken, "", nil).want(t, 200, "options"))
		cred, err := key.Create(opts)
		if err != nil {
			t.Fatal(err)
		}
		weak := passkeytest.New(origin)
		weak.NoResidentKey = true
		weakCred, err := weak.Create(opts)
		if err != nil {
			t.Fatal(err)
		}
		a.request("POST", "/api/app/setup/passkey", p.AccessToken, "", map[string]any{"ceremony": token, "name": "Pixel 9",
			"credential": json.RawMessage(weakCred)}).want(t, 400, "a passkey that cannot sign in alone")
		token, opts = ceremonyOf(t, a.request("POST", "/api/app/setup/passkey/options", p.AccessToken, "", nil).want(t, 200, "options again"))
		if cred, err = key.Create(opts); err != nil {
			t.Fatal(err)
		}
		other := newPhoneApp(s)
		other.request("POST", "/api/app/setup/passkey", p.AccessToken, "", map[string]any{"ceremony": token, "name": "Pixel 9",
			"credential": json.RawMessage(cred)}).want(t, 401, "another install's proof")
		done := a.request("POST", "/api/app/setup/passkey", p.AccessToken, "", map[string]any{"ceremony": token, "name": "Pixel 9",
			"credential": json.RawMessage(cred)}).want(t, 200, "own passkey").data()
		if codes, _ := done["recovery_codes"].([]any); done["required"] != false || len(codes) == 0 {
			t.Fatalf("setup with a passkey %v", done)
		}
		a.request("GET", "/api/me", p.AccessToken, "", nil).want(t, 200, "the session works")
		// The passkey signs the person in
		b := newPhoneApp(s)
		token, opts = ceremonyOf(t, b.request("POST", "/api/app/sign-in/passkey/options", "", "", map[string]any{"install": appInstall}).
			want(t, 200, "sign-in options"))
		assertion, err := key.Sign(optsChallenge(t, opts), "pbx.example", origin)
		if err != nil {
			t.Fatal(err)
		}
		b.request("POST", "/api/app/sign-in/passkey", "", "", map[string]any{"install": appInstall, "ceremony": token,
			"credential": json.RawMessage(assertion)}).want(t, 200, "passkey sign-in")
	})
}

func TestAppInvitationPasswordNeedsTheBrowserWhenASecondFactorIsRequired(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.https = true
		owner.stepUp(ownerPassword)
		id := newcomer(t, owner, "nora")
		_, secret := invite(t, owner, id, nil)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"require_second_factor": true}).want(t, 200, "require 2fa")
		a := newPhoneApp(s)
		if peek := a.peekInvitation(secret).want(t, 200, "peek").data(); peek["password"] != false {
			t.Fatalf("a password is offered while a second factor is required: %v", peek)
		}
		p := phoneTokens(t, a.redeemInvitation(secret).want(t, 200, "redeem").data())
		if got := a.request("POST", "/api/app/setup/password", p.AccessToken, "", map[string]any{"password": "nora-own-password-7"}); got.status != 403 ||
			got.code() != "second_factor_enrolment_required" {
			t.Fatalf("password while a second factor is required: %d %s", got.status, got.raw)
		}
	})
}

// Making an invitation needs account.edit on the account and a rank above
// it, and the code stops working when the maker no longer reaches the
// account: whoever holds it becomes that account.
func TestAppInvitationFollowsTheMakersReach(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.https = true
		owner.stepUp(ownerPassword)
		d2 := s.department(owner, "Sales")
		d3 := s.department(owner, "Support")
		s.addUser(owner, "mia", d2, "manager")
		mia := s.login("mia", "mia-password", "192.0.2.161")
		mia.https = true
		mia.stepUp("mia-password")
		newIn := func(username, department, role string) string {
			t.Helper()
			a := owner.do("POST", "/api/users", map[string]any{"username": username, "department_id": department, "role": role})
			return a.want(t, 201, "add "+username).data()["user"].(map[string]any)["id"].(string)
		}
		outside := newIn("bert", d3, "user")
		peer := newIn("max", d2, "manager")
		boss := newIn("sam", d2, "user")
		owner.do("PUT", "/api/users/"+boss+"/system-role", map[string]any{"role": "system_admin"}).want(t, 200, "system admin")
		nora := newIn("nora", d2, "user")

		if a := mia.do("POST", "/api/users/"+outside+"/app-invitations", nil); a.status != 404 {
			t.Errorf("a manager invites someone of another department: %d %s", a.status, a.raw)
		}
		for _, id := range []string{peer, boss} {
			if a := mia.do("POST", "/api/users/"+id+"/app-invitations", nil); a.status != 403 || a.code() != "permission_denied" {
				t.Errorf("a manager invites an account of the same or a higher rank: %d %s", a.status, a.raw)
			}
		}

		_, secret := invite(t, mia, nora, nil)
		app := newPhoneApp(s)
		app.peekInvitation(secret).want(t, 200, "the manager's invitation works")
		// The list says what the code does now (#836).
		listed := func(want, what string) {
			t.Helper()
			list := invitationStates(t, owner, nora)
			if len(list) == 0 || list[0]["state"] != want {
				t.Fatalf("%s: listed %v, want state %s", what, list, want)
			}
		}
		listed("open", "the manager's invitation")
		// The owner makes the newcomer a system admin before they ever
		// signed in: the manager's code must not hand over that account.
		owner.do("PUT", "/api/users/"+nora+"/system-role", map[string]any{"role": "system_admin"}).want(t, 200, "promote")
		app.peekInvitation(secret).want(t, 404, "an invitation for an account above its maker")
		// The promotion ended it for good (P151e)
		listed("withdrawn", "an invitation for an account that got a system role")
		app.redeemInvitation(secret).want(t, 404, "no session for an account above the maker")
		secureClient(s, "203.0.113.10").do("POST", "/api/auth/invitation/password",
			map[string]any{"secret": secret, "password": "a-new-password-1"}).want(t, 404, "and no password in a browser")
		owner.do("PUT", "/api/users/"+nora+"/system-role", map[string]any{"role": ""}).want(t, 200, "demote")
		app.peekInvitation(secret).want(t, 404, "an invitation the promotion ended, also once the role is gone")
		_, secret = invite(t, mia, nora, nil)
		app.peekInvitation(secret).want(t, 200, "a new invitation back in the manager's reach")
		listed("open", "back in the manager's reach")

		// A maker who is disabled no longer reaches anyone
		mid := mia.do("GET", "/api/me", nil).want(t, 200, "me").data()["id"]
		if mid == nil {
			mid = mia.do("GET", "/api/me", nil).data()["user"].(map[string]any)["id"]
		}
		owner.do("POST", fmt.Sprintf("/api/users/%v/disable", mid), nil).want(t, 200, "disable the maker")
		app.peekInvitation(secret).want(t, 404, "an invitation of a disabled maker")
		listed("unusable", "an invitation of a disabled maker")
		// It is still open underneath, so it can be withdrawn for good.
		id := invitationStates(t, owner, nora)[0]["id"].(string)
		owner.do("DELETE", "/api/users/"+nora+"/app-invitations/"+id, nil).want(t, 200, "withdraw an unusable invitation")
		listed("withdrawn", "a withdrawn unusable invitation")

		// An account that got a password since cannot take its invitation:
		// the list says so too.
		_, again := invite(t, owner, nora, nil)
		app.peekInvitation(again).want(t, 200, "the owner's invitation works")
		link := owner.do("POST", "/api/users/"+nora+"/password-link", nil).want(t, 201, "password link").data()["url"].(string)
		secureClient(s, "203.0.113.11").do("POST", "/api/auth/password-links/"+link[strings.Index(link, "#")+1:],
			map[string]any{"password": "nora-link-password-1"}).want(t, 200, "nora sets a password with the link")
		app.peekInvitation(again).want(t, 404, "an invitation of an account with a password")
		if list := invitationStates(t, owner, nora); list[0]["state"] != "unusable" {
			t.Fatalf("an account with a password: listed %v", list[0])
		}
	})
}

// A session an invitation made answers 403 sign_in_setup_required on every
// route of the table but the setup and signing the install out, public
// routes included.
func TestAppInvitationSetupSessionReachesOnlyTheSetup(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.https = true
		owner.stepUp(ownerPassword)
		id := newcomer(t, owner, "nora")
		_, secret := invite(t, owner, id, nil)
		a := newPhoneApp(s)
		p := phoneTokens(t, a.redeemInvitation(secret).want(t, 200, "redeem").data())
		allowed := map[string]bool{
			"GET /api/app/setup":                       true,
			"POST /api/app/setup/password":             true,
			"POST /api/app/setup/passkey/options":      true,
			"POST /api/app/setup/passkey":              true,
			"DELETE /api/me/app-sessions/{session_id}": true,
		}
		seen := 0
		for _, rt := range s.srv.Deps().Router.Routes() {
			key := rt.Method + " " + rt.Path
			if allowed[key] {
				seen++
				continue
			}
			path := regexp.MustCompile(`\{[^}]+\}`).ReplaceAllString(rt.Path, "1")
			path = strings.TrimSuffix(path, "...")
			var body any
			if rt.Method != "GET" && rt.Method != "HEAD" && rt.Method != "DELETE" {
				body = map[string]any{}
			}
			if got := a.request(rt.Method, path, p.AccessToken, "", body); got.status != 403 || got.code() != "sign_in_setup_required" {
				t.Errorf("%s with a setup session: %d %s", key, got.status, got.raw)
			}
		}
		if seen != len(allowed) {
			t.Fatalf("the setup routes in the table: %d of %d", seen, len(allowed))
		}
		state := a.request("GET", "/api/app/setup", p.AccessToken, "", nil).want(t, 200, "the setup itself")
		if state.data()["required"] != true {
			t.Fatalf("setup state %s", state.raw)
		}
	})
}
