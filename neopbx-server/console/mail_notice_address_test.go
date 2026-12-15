package console

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/passkeys/passkeytest"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Every account notice takes its button and footer from the console
// address alone. Without one it goes out with neither, whatever address
// the request that caused it came in on.
func TestAccountNoticesTakeNoAddressFromTheRequest(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, fake := mailServer(t, db)
		owner := s.setup()
		owner.https = true
		configureMail(t, owner, fake)
		cert := sha256.Sum256([]byte("test Android certificate"))
		owner.do("PATCH", "/api/settings/apps", map[string]any{"android_sha256_fingerprints": []string{fmt.Sprintf("%X", cert)}}).
			want(t, 200, "app association")
		person := func(username string, password bool) string {
			t.Helper()
			body := map[string]any{"username": username, "email": username + "@fernhill-it.example", "send_mail": false}
			if password {
				body["password"] = username + "-password"
			}
			return owner.do("POST", "/api/users", body).want(t, 201, "add "+username).data()["user"].(map[string]any)["id"].(string)
		}

		// Second factors of one's own: TOTP and a passkey, each added and removed
		benID := person("ben", true)
		ben := secureClient(s, "192.0.2.80")
		ben.do("POST", "/api/auth/login", map[string]any{"username": "ben", "password": "ben-password"}).want(t, 200, "ben signs in")
		ben.stepUp("ben-password")
		totpSecret, _ := enrol(t, s, ben)
		s.clock.Add(31 * time.Second)
		ben.do("POST", "/api/auth/step-up", map[string]any{"password": "ben-password", "code": totp(t, s, totpSecret, 0)}).want(t, 200, "step-up with TOTP")
		ben.do("DELETE", "/api/me/second-factor", nil).want(t, 200, "remove TOTP")
		key := passkeytest.New(pbxOrigin)
		addPasskey(t, ben, key, "Security key").want(t, 201, "add a passkey")
		passkey := ben.do("GET", "/api/me/passkeys", nil).want(t, 200, "passkeys").items()[0].(map[string]any)["id"].(string)
		ben.do("DELETE", "/api/me/passkeys/"+passkey, nil).want(t, 200, "remove the passkey")
		// An admin removes the second factor
		enrol(t, s, ben)
		owner.stepUp(ownerPassword)
		owner.do("DELETE", "/api/users/"+benID+"/second-factor", nil).want(t, 200, "admin removes the second factor")
		// A password changed through a password link
		link := owner.do("POST", "/api/users/"+benID+"/password-link", map[string]any{"send_mail": false}).want(t, 201, "link").data()
		_, token, _ := strings.Cut(link["url"].(string), "#")
		secureClient(s, "192.0.2.81").do("POST", "/api/auth/password-links/"+token, map[string]any{"password": "ben-new-password-1"}).
			want(t, 200, "use the link")

		// App invitations: used in the app with a passkey set up there, and in a browser
		_, secret := invite(t, owner, person("nora", false), nil)
		app := newPhoneApp(s)
		pair := phoneTokens(t, app.redeemInvitation(secret).want(t, 200, "redeem in the app").data())
		appKey := passkeytest.New("android:apk-key-hash:" + base64.RawURLEncoding.EncodeToString(cert[:]))
		ceremony, opts := ceremonyOf(t, app.request("POST", "/api/app/setup/passkey/options", pair.AccessToken, "", nil).want(t, 200, "options"))
		cred, err := appKey.Create(opts)
		if err != nil {
			t.Fatal(err)
		}
		app.request("POST", "/api/app/setup/passkey", pair.AccessToken, "", map[string]any{"ceremony": ceremony, "name": "Pixel 9",
			"credential": json.RawMessage(cred)}).want(t, 200, "passkey in the app")
		_, secret = invite(t, owner, person("lena", false), nil)
		secureClient(s, "192.0.2.82").do("POST", "/api/auth/invitation/password", map[string]any{"secret": secret, "password": "lena-own-password-7"}).
			want(t, 200, "invitation in a browser")

		s.deliver()
		subjects := map[string][]string{}
		for _, message := range fake.Mails() {
			m := readMail(t, message)
			subjects[m.to] = append(subjects[m.to], m.subject)
			if strings.Contains(m.text+m.html, "pbx.example") || strings.Contains(m.text, "Open NeoPBX") || strings.Contains(m.text, "Sent by NeoPBX at") {
				t.Errorf("%q to %s carries a console link or address without a console address", m.subject, m.to)
			}
		}
		want := map[string]int{"ben@fernhill-it.example": 7, "nora@fernhill-it.example": 2, "lena@fernhill-it.example": 1}
		for to, n := range want {
			if len(subjects[to]) != n {
				t.Errorf("%s got %d notices, want %d: %v", to, len(subjects[to]), n, subjects[to])
			}
		}
		if t.Failed() {
			keys := slices.Sorted(func(yield func(string) bool) {
				for k := range subjects {
					if !yield(k) {
						return
					}
				}
			})
			t.Logf("notices: %v %v", keys, subjects)
		}
	})
}
