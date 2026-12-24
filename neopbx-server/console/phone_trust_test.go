package console

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/certs"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/overview"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/provisioning"
)

// With a certificate the server's own authority signed, a phone's page and
// Admin Home say which phones cannot check it (#110), and a DECT base's page
// since when it has not fetched its settings (#1619).
func TestAPhonesPageSaysWhatItMissesFromTheServer(t *testing.T) {
	setHealthyDisks(t)
	eachDB(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		n := &notified{}
		m, err := certs.NewManager(certs.Options{DataDir: t.TempDir(), Load: func(context.Context) (certs.Settings, error) {
			return certs.Settings{Source: certs.SourceSelfSigned, PublicHost: "pbx.example.com", SIPTLS: true}, nil
		}})
		if err != nil {
			t.Fatal(err)
		}
		if err := m.Load(ctx); err != nil {
			t.Fatal(err)
		}
		// Phones fetch from the server's own HTTPS listener
		env := map[string]string{"NEOPBX_HTTPS": "on", "NEOPBX_PUBLIC_HOST": "pbx.example.com"}
		s := newServerWith(t, db, env, func(o *Options) { o.PhoneNotifier, o.Certs = n, m })
		owner := s.setup()
		head := defaultDepartment(t, owner)
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/provisioning/settings", map[string]any{"base_url": "https://pbx.example.com"}).want(t, 200, "settings")
		phone := func(number, mac, model string) string {
			t.Helper()
			dev, _ := storeDevice(t, owner, head, number)
			owner.stepUp(ownerPassword)
			return owner.do("POST", "/api/phones", map[string]any{"mac": mac, "model": model, "device_id": dev}).want(t, 201, model).data()["id"].(string)
		}
		svc := s.srv.Phones()
		fetch := func(id, file, ua string) {
			t.Helper()
			ph, err := svc.Store.Phone(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			w := httptest.NewRecorder()
			svc.ServePhone(w, httptest.NewRequest(http.MethodGet, "/", nil), provisioning.PhoneRequest{PhoneID: id, Token: svc.Tokens.For(id, ph.TokenGeneration),
				File: file, Address: "192.0.2.10", Secure: true, UserAgent: ua})
			if w.Code != 200 {
				t.Fatalf("%s of %s: %d", file, ph.Model, w.Code)
			}
		}
		read := func(id string) map[string]any {
			t.Helper()
			return owner.do("GET", "/api/phones/"+id, nil).want(t, 200, "phone").data()
		}
		codes := func(id string) (out []string) {
			for _, w := range asList(read(id)["warnings"]) {
				out = append(out, w.(map[string]any)["code"].(string))
			}
			return out
		}
		home := func(kind string) any {
			t.Helper()
			item := homeAttentionMap(t, owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data())[kind]
			if item == nil {
				return nil
			}
			return item["count"]
		}

		desk := phone("201", "001565aabb01", "yealink-t54w")
		off := phone("202", "00005e005302", "grandstream-gxp2130")
		base := phone("203", "000413aabb01", "snom-m900")
		if got := codes(desk); len(got) != 0 {
			t.Errorf("a phone that gets the authority warns %v", got)
		}
		if got := codes(off); len(got) != 1 || got[0] != provisioning.WarnServerUnchecked {
			t.Errorf("a phone with the check off warns %v", got)
		}
		if home(overview.AttentionPhonesUntrusting) != nil || home(overview.AttentionPhonesUnchecked) != nil {
			t.Error("Admin Home counts phones that never fetched")
		}

		fetch(desk, "001565aabb01.cfg", "Yealink SIP-T54W 96.86.0.100 00:15:65:aa:bb:01")
		fetch(off, "cfg00005e005302.xml", "Grandstream GXP2130 1.0.11.106")
		fetch(base, "snom-000413AABB01.xml", "Mozilla/69.0 (compatible; Snom M900 4.50.0005 000413AABB01)")
		if got := home(overview.AttentionPhonesUntrusting); got != float64(1) {
			t.Errorf("phones without the authority: %v, want 1", got)
		}
		if got := home(overview.AttentionPhonesUnchecked); got != float64(2) {
			t.Errorf("phones nothing hands the authority to: %v, want 2", got)
		}
		fetch(desk, provisioning.AuthorityFile, "Yealink")
		if got := home(overview.AttentionPhonesUntrusting); got != nil {
			t.Errorf("after the phone loaded the authority: %v", got)
		}

		if got := read(base)["config_waiting_since"]; got != nil {
			t.Errorf("the base waits since %v right after its fetch", got)
		}
		handset, _ := storeDevice(t, owner, head, "204")
		owner.stepUp(ownerPassword)
		owner.do("PUT", "/api/phones/"+base+"/handsets/2", map[string]any{"device_id": handset}).want(t, 200, "handset 2")
		since := read(base)["config_waiting_since"]
		if since == nil {
			t.Fatal("the base does not wait for the new handset")
		}
		// A retry tells the base again and changes nothing about the wait: only
		// the fetch ends it
		if got := owner.do("POST", "/api/phones/"+base+"/resync", nil).want(t, 200, "retry").data()["config_waiting_since"]; got != since {
			t.Errorf("after the retry it waits since %v, want %v", got, since)
		}
		fetch(base, "snom-000413AABB01.xml", "Mozilla/69.0 (compatible; Snom M900 4.50.0005 000413AABB01)")
		if got := read(base)["config_waiting_since"]; got != nil {
			t.Errorf("after the fetch the base waits since %v", got)
		}
	})
}
