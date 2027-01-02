package console

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/neo-stk/neopbx/neopbx-server/auth"
	"github.com/neo-stk/neopbx/neopbx-server/console/routes/webcaller"
	"github.com/neo-stk/neopbx/neopbx-server/console/store"
	"github.com/neo-stk/neopbx/neopbx-server/console/store/storetest"
	"github.com/neo-stk/neopbx/neopbx-server/webpush"
)

// The web caller app's routes: what it may offer, push subscriptions and
// the push settings, through the whole pipeline.

// The app offers a control only when the server has the route it calls
// (features in GET /api/webcaller/me): each of them is a route of a server
// with every part on, so none stays hidden for good. Record calls the
// recording part's control route (#399).
func TestTheWebCallersControlsAreRoutesOfTheServer(t *testing.T) {
	s := newServer(t, storetest.Migrated(t), nil)
	have := map[string]bool{}
	for _, rt := range s.srv.Deps().Router.Routes() {
		have[rt.Method+" "+rt.Path] = true
	}
	for _, route := range []string{webcaller.RouteStatus, webcaller.RouteRecord, webcaller.RouteMerge, webcaller.RouteTransfer, webcaller.RouteMove, webcaller.RouteVoicemail, webcaller.RouteReply} {
		if !have[route] {
			t.Errorf("the web caller looks for %s, which the server does not have", route)
		}
	}
}

func browserSubscription(endpoint string) map[string]any {
	priv, _ := ecdh.P256().GenerateKey(rand.Reader)
	a := make([]byte, 16)
	_, _ = rand.Read(a)
	return map[string]any{"endpoint": endpoint, "expirationTime": nil, "label": "Firefox on Linux",
		"keys": map[string]any{"p256dh": base64.RawURLEncoding.EncodeToString(priv.PublicKey().Bytes()), "auth": base64.RawURLEncoding.EncodeToString(a)}}
}

func TestWebCallerProfileNamesTheExtensionAndOnlyControlsTheServerHas(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		ben := s.addUser(owner, "ben", main, "user")
		b := s.login("ben", "ben-password", "192.0.2.191")
		me := b.do("GET", "/api/webcaller/me", nil).want(t, 200, "without an extension").data()
		if me["extension"] != nil || me["web_device_id"] != nil {
			t.Errorf("ben has no extension yet: %v", me)
		}
		f := me["features"].(map[string]any)
		// No engine runs in this test: neither merge nor recording; the
		// statuses part is on the server: its GET /api/me/status is there.
		if f["merge"] != false || f["transfer"] != false || f["move"] != false || f["voicemail"] != false || f["reply"] != false || f["record"] != false || f["status"] != true || f["pickup_code"] != "*20*" {
			t.Errorf("features %v", f)
		}
		if p := me["push"].(map[string]any); p["enabled"] != true || len(p["public_key"].(string)) != 87 {
			t.Errorf("push %v", p)
		}
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Ben Kohl", "account_id": ben}).want(t, 201, "extension").data()["id"].(string)
		owner.stepUp(ownerPassword) // adding a device hands out a SIP login (#372)
		web := owner.do("POST", "/api/devices", map[string]any{"extension_id": ext, "name": "Web caller", "kind": "web"}).want(t, 201, "web device").data()["id"].(string)
		me = b.do("GET", "/api/webcaller/me", nil).want(t, 200, "with an extension").data()
		if x := me["extension"].(map[string]any); x["id"] != ext || x["number"] != "201" || me["web_device_id"] != web {
			t.Errorf("me %v", me)
		}
	})
}

func TestPushSubscriptionsBelongToTheirPersonAndFollowTheSettings(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		var pushes atomic.Int32
		svc := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !strings.HasPrefix(r.Header.Get("Authorization"), "vapid t=") || r.Header.Get("Content-Encoding") != "aes128gcm" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			pushes.Add(1)
			w.WriteHeader(http.StatusCreated)
		}))
		t.Cleanup(svc.Close)
		s := newServerWith(t, db, nil, func(o *Options) {
			sealer, err := auth.NewSealerFor("a-test-secret-of-length", "neopbx web push key")
			if err != nil {
				t.Fatal(err)
			}
			o.Push = webpush.New(webpush.Options{DB: db, Sealer: sealer, Client: svc.Client(), Now: o.Now,
				AllowEndpoint: func(u string) bool { return strings.HasPrefix(u, svc.URL+"/") }})
		})
		owner := s.setup()
		main := defaultDepartment(t, owner)
		s.addUser(owner, "ben", main, "user")
		b := s.login("ben", "ben-password", "192.0.2.192")

		if a := b.do("POST", "/api/webcaller/push/subscriptions", browserSubscription("https://evil.example/x")); a.status != 400 || a.code() != "push_endpoint_refused" {
			t.Errorf("a made-up endpoint: %d %s", a.status, a.raw)
		}
		sub := b.do("POST", "/api/webcaller/push/subscriptions", browserSubscription(svc.URL+"/ben")).want(t, 201, "subscribe").data()
		if sub["label"] != "Firefox on Linux" || sub["last_sent_at"] != nil {
			t.Errorf("subscription %v", sub)
		}
		if strings.Contains(string(b.do("GET", "/api/webcaller/push/subscriptions", nil).raw), svc.URL) {
			t.Error("the list answers the push service's address")
		}
		test := b.do("POST", "/api/webcaller/push/test", nil).want(t, 200, "test push").data()
		if test["sent"] != float64(1) || pushes.Load() != 1 {
			t.Errorf("test push %v, the service got %d", test, pushes.Load())
		}
		// The owner neither sees nor removes Ben's browser.
		if got := owner.do("GET", "/api/webcaller/push/subscriptions", nil).want(t, 200, "owner's list").items(); len(got) != 0 {
			t.Errorf("the owner sees %d subscriptions", len(got))
		}
		if a := owner.do("DELETE", "/api/webcaller/push/subscriptions/"+sub["id"].(string), nil); a.status != 404 {
			t.Errorf("the owner removes ben's browser: %d", a.status)
		}
		// Only server.config changes the settings; switched off, nothing
		// subscribes or sends.
		if a := b.do("PATCH", "/api/webcaller/settings", map[string]any{"enabled": false}); a.status != 403 {
			t.Errorf("ben changes the settings: %d", a.status)
		}
		// A browser session proves the password first (decision P26).
		if a := owner.do("PATCH", "/api/webcaller/settings", map[string]any{"enabled": false}); a.status != 403 || a.code() != "step_up_required" {
			t.Errorf("the owner changes the settings without a step-up: %d %s", a.status, a.raw)
		}
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/webcaller/settings", map[string]any{"enabled": false}).want(t, 200, "push off")
		if a := b.do("POST", "/api/webcaller/push/test", nil); a.status != 409 || a.code() != "push_off" {
			t.Errorf("a test push while off: %d %s", a.status, a.raw)
		}
		if p := b.do("GET", "/api/webcaller/push", nil).want(t, 200, "push info").data(); p["enabled"] != false || p["public_key"] != "" {
			t.Errorf("push info while off %v", p)
		}
		b.do("DELETE", "/api/webcaller/push/subscriptions/"+sub["id"].(string), nil).want(t, 200, "unsubscribe")
		var n int
		if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM audit_log WHERE action IN ('webcaller.push_subscribed', 'webcaller.push_unsubscribed', 'webcaller.settings_updated')`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 3 {
			t.Errorf("%d audit entries for three changes", n)
		}
	})
}
