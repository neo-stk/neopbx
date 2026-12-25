package console

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/certs"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/overview"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/provisioning"
)

// A certificate of another authority waits for the desk phones: the page
// names those that are not ready and why, Admin Home counts them, and an
// admin can go ahead (#2986).
func TestANewCertificateWaitsForDeskPhones(t *testing.T) {
	setHealthyDisks(t)
	eachDB(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		schema := newSchemaCheck(t)
		n := &notified{}
		s := newServerWith(t, db, map[string]string{"NEOPBX_HTTPS": "on", "NEOPBX_PUBLIC_HOST": "pbx.example.com"}, func(o *Options) { o.PhoneNotifier = n })
		owner := s.setup()
		head := defaultDepartment(t, owner)
		owner.stepUp(ownerPassword)
		owner.do("PATCH", "/api/provisioning/settings", map[string]any{"base_url": "https://pbx.example.com"}).want(t, 200, "settings")
		svc := s.srv.Phones()
		phone := func(number, mac, model, file, ua string, more ...string) string {
			t.Helper()
			dev, _ := storeDevice(t, owner, head, number)
			owner.stepUp(ownerPassword)
			id := owner.do("POST", "/api/phones", map[string]any{"mac": mac, "model": model, "device_id": dev}).want(t, 201, model).data()["id"].(string)
			for _, f := range append([]string{file}, more...) {
				fetchFile(t, svc, id, f, ua)
			}
			return id
		}
		const yealink = "Yealink SIP-T54W 96.86.0.100 00:15:65:aa:bb:01"
		desk := phone("201", "001565aabb01", "yealink-t54w", "001565aabb01.cfg", yealink, provisioning.AuthorityFile)
		phone("202", "00005e005302", "grandstream-gac2570", "cfg00005e005302.xml", "Grandstream GAC2570 1.0.3.38")
		phone("203", "000413aabb01", "snom-m900", "snom-000413AABB01.xml", "Mozilla/69.0 (compatible; Snom M900 4.50.0005 000413AABB01)")

		status := func(who *client) map[string]any {
			t.Helper()
			got := who.do("GET", "/api/certificates", nil).want(t, 200, "status").data()
			schema.want(got, "CertificateStatus")
			return got
		}
		reasons := func(st map[string]any) map[string]string {
			out := map[string]string{}
			for _, p := range asList(st["waits"].(map[string]any)["phones"]) {
				p := p.(map[string]any)
				out[p["extension_number"].(string)] = p["reason"].(string)
			}
			return out
		}
		if st := status(owner); st["waits"] != nil {
			t.Fatalf("one waits already: %v", st["waits"])
		}
		if got := owner.do("POST", "/api/certificates/use-now", nil).want(t, 409, "nothing waits").code(); got != "certificate_nothing_waits" {
			t.Errorf("code %q", got)
		}

		other, err := certs.SelfSigned("pbx.example.com", time.Now())
		if err != nil {
			t.Fatal(err)
		}
		owner.do("POST", "/api/certificates/upload", map[string]any{"certificate_pem": string(other.CertPEM), "private_key_pem": string(other.KeyPEM)}).want(t, 200, "upload")
		st := status(owner)
		if st["source"] != "uploaded" || st["active_source"] != "self_signed" || st["warning"] != "waits_for_phones" || st["warning_text"] == "" {
			t.Fatalf("after the upload: source %v, in use %v, warning %v", st["source"], st["active_source"], st["warning"])
		}
		waits := st["waits"].(map[string]any)
		if waits["phones_total"] != float64(3) || waits["certificate"].(map[string]any)["fingerprint_sha256"] != other.Info.Fingerprint {
			t.Errorf("waits: %v", waits)
		}
		if old := st["active"].(map[string]any)["not_after"].(string); waits["latest_at"] != isoBefore(t, old, time.Hour) {
			t.Errorf("in use at the latest %v, the one in use ends %v", waits["latest_at"], old)
		}
		if got := reasons(st); got["201"] != "waits" || got["202"] != "one_place" || got["203"] != "never" {
			t.Errorf("why phones are not ready: %v", got)
		}
		home := homeAttentionMap(t, owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data())
		if item := home[overview.AttentionCertificateWaits]; item == nil || item["count"] != float64(3) {
			t.Errorf("Admin Home: %v", item)
		}
		// The phone's own page says it before the change
		var gac map[string]any
		for _, p := range asList(owner.do("GET", "/api/desk-phones", nil).want(t, 200, "list").data()["items"]) {
			if p := p.(map[string]any); p["extension_number"] == "202" {
				gac = p
			}
		}
		if w := asList(gac["warnings"]); len(w) != 1 || w[0].(map[string]any)["code"] != provisioning.WarnAuthorityOnePlace {
			t.Errorf("the GAC2570 warns %v", w)
		}

		// Who may not see phones learns how many there are, not which
		made := owner.do("POST", "/api/tokens", map[string]any{"name": "certbot", "permissions": []string{"server.config"}}).want(t, 201, "token").data()
		script := s.client("192.0.2.95")
		script.bearer = made["token"].(string)
		if got := status(script)["waits"].(map[string]any); got["phones_total"] != float64(3) || len(asList(got["phones"])) != 0 {
			t.Errorf("a token without device.view: %v", got)
		}

		// The phone that fetches is ready, the others never are by themselves
		fetchFile(t, svc, desk, provisioning.AuthorityFile, "Yealink")
		if got := reasons(status(owner)); len(got) != 2 || got["201"] != "" {
			t.Errorf("after the fetch: %v", got)
		}
		s.clock.Add(6 * time.Minute)
		if got := owner.do("POST", "/api/certificates/use-now", nil).want(t, 403, "no step-up").code(); got != "step_up_required" {
			t.Errorf("code %q", got)
		}
		owner.stepUp(ownerPassword)
		owner.do("POST", "/api/certificates/use-now", nil).want(t, 200, "go ahead")
		if st := status(owner); st["waits"] != nil || st["active_source"] != "uploaded" {
			t.Errorf("after going ahead: in use %v, waits %v", st["active_source"], st["waits"])
		}
		var details string
		if err := db.QueryRow(ctx, `SELECT details FROM audit_log WHERE action = 'certificate.used_before_phones'`).Scan(&details); err != nil || !strings.Contains(strings.ReplaceAll(details, " ", ""), `"phones":2`) {
			t.Errorf("audit entry: %s, %v", details, err)
		}
	})
}

func fetchFile(t *testing.T, svc *provisioning.Service, id, file, ua string) {
	t.Helper()
	ph, err := svc.Store.Phone(context.Background(), id)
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

// isoBefore is a time of an answer less d, as answers write it.
func isoBefore(t *testing.T, at string, d time.Duration) string {
	t.Helper()
	end, err := time.Parse(time.RFC3339Nano, at)
	if err != nil {
		t.Fatal(err)
	}
	return httpx.ISOTime(end.Add(-d))
}
