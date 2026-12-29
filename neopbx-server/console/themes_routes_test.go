package console

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/extkit"
)

func (c *client) uploadMultipart(path, field, filename string, data []byte, extra map[string]string) answer {
	c.t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile(field, filename)
	if err != nil {
		c.t.Fatal(err)
	}
	if _, err := fw.Write(data); err != nil {
		c.t.Fatal(err)
	}
	for k, v := range extra {
		if err := mw.WriteField(k, v); err != nil {
			c.t.Fatal(err)
		}
	}
	_ = mw.Close()

	tok := ""
	if c.bearer == "" && !c.noCSRF {
		tok = c.token()
	}
	req := httptest.NewRequest(http.MethodPost, path, &body)
	req.RemoteAddr = c.ip + ":12345"
	req.Header.Set("Content-Type", mw.FormDataContentType())
	for _, ck := range c.cookies {
		req.AddCookie(ck)
	}
	if tok != "" {
		req.Header.Set("X-CSRF-Token", tok)
	}
	if c.bearer != "" {
		req.Header.Set("Authorization", "Bearer "+c.bearer)
	}
	rec := httptest.NewRecorder()
	c.s.srv.ServeHTTP(rec, req)
	res := rec.Result()
	for _, ck := range res.Cookies() {
		if ck.MaxAge < 0 || ck.Value == "" {
			delete(c.cookies, ck.Name)
		} else {
			c.cookies[ck.Name] = ck
		}
	}
	raw, _ := io.ReadAll(res.Body)
	out := answer{status: res.StatusCode, header: res.Header, raw: raw}
	_ = json.Unmarshal(raw, &out.body)
	return out
}

func TestThemePackagesLifecycleRBACAndDepartmentIsolation(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		dept1 := defaultDepartment(t, owner)
		dept2 := owner.do("POST", "/api/departments", map[string]any{"name": "Sales"}).want(t, 201, "dept2").data()["id"].(string)

		s.addUser(owner, "mgr1", dept1, "manager")
		s.addUser(owner, "user2", dept2, "user")
		mgr1 := s.login("mgr1", "mgr1-password", "192.0.2.41")
		user2 := s.login("user2", "user2-password", "192.0.2.42")
		anon := s.client("192.0.2.43")

		// Bundled Slate Cyan demo theme is seeded, inactive by default.
		listAns := owner.do("GET", "/api/themes", nil).want(t, 200, "list")
		list := listAns.items()
		if len(list) != 1 || listAns.data()["total"] != float64(1) {
			t.Fatalf("expected 1 seeded demo theme, got %+v", listAns.data())
		}
		demo := list[0].(map[string]any)
		if demo["package_id"] != "org.neopbx.theme.slate-cyan" || demo["active"] != false {
			t.Fatalf("unexpected seeded demo: %+v", demo)
		}
		demoID := demo["id"].(string)

		// Default branding CSS stays untouched when no theme package or override is active.
		defaultCSS := anon.do("GET", "/css/branding.css", nil)
		if defaultCSS.status != 200 || strings.Contains(string(defaultCSS.raw), "data-theme-protected") {
			t.Fatalf("default branding.css should not include package safety trailer: %s", defaultCSS.raw)
		}

		// Ordinary user cannot list or install themes; manager can list but not manage server themes.
		if a := user2.do("GET", "/api/themes", nil); a.status != 403 {
			t.Fatalf("user2 list themes: %d %s", a.status, a.raw)
		}
		if a := mgr1.do("POST", "/api/themes/"+demoID+"/activate", nil); a.status != 403 {
			t.Fatalf("mgr1 activate server theme: %d %s", a.status, a.raw)
		}
		mgr1.do("GET", "/api/themes", nil).want(t, 200, "mgr1 list")

		// Writes from a browser session require step-up.
		if a := owner.do("POST", "/api/themes/"+demoID+"/activate", nil); a.status != 403 || a.code() != "step_up_required" {
			t.Fatalf("activate without step-up: %d %s", a.status, a.raw)
		}

		// Department manager sets dept1 theme override; sign-in (anon) and dept2 keep server default.
		mgr1.stepUp("mgr1-password")
		mgr1.do("PUT", "/api/departments/"+dept1+"/theme", map[string]any{
			"theme_package_id": demoID,
			"theme_mode":       "dark",
		}).want(t, 200, "dept1 override")
		// mgr1 cannot touch dept2.
		if a := mgr1.do("PUT", "/api/departments/"+dept2+"/theme", map[string]any{"theme_package_id": demoID}); a.status != 403 {
			t.Fatalf("mgr1 touch dept2: %d %s", a.status, a.raw)
		}

		anonActive := anon.do("GET", "/api/theme/active", nil).want(t, 200, "anon active").data()
		if anonActive["source"] != "builtin" || anonActive["scope"] != "server" {
			t.Fatalf("sign-in must stay server-wide: %+v", anonActive)
		}
		mgrActive := mgr1.do("GET", "/api/theme/active", nil).want(t, 200, "mgr1 active").data()
		if mgrActive["source"] != "package" || mgrActive["scope"] != "department" || mgrActive["package_id"] != "org.neopbx.theme.slate-cyan" {
			t.Fatalf("mgr1 should get department override: %+v", mgrActive)
		}
		user2Active := user2.do("GET", "/api/theme/active", nil).want(t, 200, "user2 active").data()
		if user2Active["source"] != "builtin" {
			t.Fatalf("user2 should keep server default: %+v", user2Active)
		}

		// Activate server-wide and check CSS + safe=1 recovery + asset serving + export round-trip.
		owner.stepUp(ownerPassword)
		owner.do("POST", "/api/themes/"+demoID+"/activate", nil).want(t, 200, "activate")
		cssAns := anon.do("GET", "/css/branding.css", nil)
		if cssAns.status != 200 || !strings.Contains(string(cssAns.raw), "--rail-bg: #232629") || !strings.Contains(string(cssAns.raw), "[data-theme-protected]:not([hidden])") {
			t.Fatalf("unexpected branding CSS: status=%d len=%d", cssAns.status, len(cssAns.raw))
		}
		safeAns := anon.do("GET", "/css/branding.css?safe=1", nil)
		if safeAns.status != 200 || strings.Contains(string(safeAns.raw), "--rail-bg: #232629") {
			t.Fatalf("safe mode should bypass custom theme: status=%d", safeAns.status)
		}
		assetAns := anon.do("GET", "/themes/"+demoID+"/assets/assets/logo-light.svg", nil)
		if assetAns.status != 200 || !strings.Contains(assetAns.header.Get("Content-Security-Policy"), "default-src 'none'") {
			t.Fatalf("asset headers wrong: status=%d csp=%q", assetAns.status, assetAns.header.Get("Content-Security-Policy"))
		}
		exported := owner.do("GET", "/api/themes/"+demoID+"/export", nil)
		if exported.status != 200 || exported.header.Get("Content-Type") != "application/zip" {
			t.Fatalf("export failed: %d %v", exported.status, exported.header)
		}
		if _, err := extkit.OpenZip(exported.raw); err != nil {
			t.Fatalf("exported archive invalid: %v", err)
		}

		// Deleting the active theme resets server-wide theme back to built-in.
		owner.do("DELETE", "/api/themes/"+demoID, nil).want(t, 200, "delete active")
		if active := anon.do("GET", "/api/theme/active", nil).want(t, 200, "after delete").data(); active["source"] != "builtin" {
			t.Fatalf("expected builtin after deleting active theme: %+v", active)
		}

		// Audit entries exist for activate/delete/department change.
		if len(auditActions(t, owner, "theme.activated")) == 0 || len(auditActions(t, owner, "theme.deleted")) == 0 || len(auditActions(t, owner, "department.theme_changed")) == 0 {
			t.Fatal("missing expected theme audit log entries")
		}
	})
}

func TestThemeUploadSigningAndPolicyEnforcement(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)

		b, raw, err := extkit.SlateCyanBundle()
		if err != nil {
			t.Fatal(err)
		}

		// Unsigned upload requires explicit confirmation.
		if a := owner.uploadMultipart("/api/themes/upload", "file", "slate.neopkg", raw, nil); a.status != 422 || a.code() != "theme_unsigned_confirm_required" {
			t.Fatalf("unsigned without confirm: %d %s", a.status, a.raw)
		}
		// Confirmed unsigned upload succeeds while policy allows it.
		owner.uploadMultipart("/api/themes/upload", "file", "slate.neopkg", raw, map[string]string{"allow_unsigned": "true"}).want(t, 200, "unsigned confirmed")

		// Turn on require_signed_packages -> unsigned upload is rejected even with allow_unsigned=true.
		owner.do("PATCH", "/api/extensions/policy", map[string]any{"require_signed_packages": true}).want(t, 200, "enable require_signed")
		if a := owner.uploadMultipart("/api/themes/upload", "file", "slate.neopkg", raw, map[string]string{"allow_unsigned": "true"}); a.status != 422 || a.code() != "theme_signature_required" {
			t.Fatalf("unsigned with require_signed: %d %s", a.status, a.raw)
		}

		// Invalid key ID rejected; duplicate key rejected with 409.
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		pubB64 := base64.StdEncoding.EncodeToString(pub)
		if a := owner.do("POST", "/api/extensions/keys", map[string]any{"key_id": "BAD KEY!", "name": "Bad", "public_key": pubB64}); a.status != 400 || a.code() != "key_id_invalid" {
			t.Fatalf("bad key_id: %d %s", a.status, a.raw)
		}
		key := owner.do("POST", "/api/extensions/keys", map[string]any{
			"key_id":     "org-release-1",
			"name":       "Org Release Key",
			"public_key": pubB64,
		}).want(t, 201, "add key").data()
		if a := owner.do("POST", "/api/extensions/keys", map[string]any{"key_id": "org-release-1", "name": "Dup", "public_key": pubB64}); a.status != 409 || a.code() != "key_exists" {
			t.Fatalf("dup key: %d %s", a.status, a.raw)
		}

		// Register, duplicate-check, disable, and delete directory feed.
		dir := owner.do("POST", "/api/extensions/directories", map[string]any{
			"name":       "Main Feed",
			"url":        "https://directory.example/index.json",
			"key_id":     "org-release-1",
			"public_key": pubB64,
		}).want(t, 201, "add dir").data()
		dirID := dir["id"].(string)
		if a := owner.do("POST", "/api/extensions/directories", map[string]any{
			"name":       "Dup Feed",
			"url":        "https://directory.example/index.json",
			"key_id":     "org-release-1",
			"public_key": pubB64,
		}); a.status != 409 || a.code() != "directory_exists" {
			t.Fatalf("dup dir: %d %s", a.status, a.raw)
		}
		if _, err := db.Exec(context.Background(), `UPDATE extension_directories SET enabled = 0 WHERE id = ?`, dirID); err != nil {
			t.Fatal(err)
		}
		if a := owner.do("GET", "/api/extensions/directories/"+dirID+"/catalog", nil); a.status != 409 || a.code() != "directory_disabled" {
			t.Fatalf("disabled dir catalog: %d %s", a.status, a.raw)
		}
		owner.do("DELETE", "/api/extensions/directories/"+dirID, nil).want(t, 200, "delete dir")

		// Upload signed package -> succeeds!
		sig, err := extkit.SignBundle(b, "org-release-1", priv, time.Now().UTC())
		if err != nil {
			t.Fatal(err)
		}
		signedRaw, err := extkit.WithSignature(raw, sig)
		if err != nil {
			t.Fatal(err)
		}
		uploaded := owner.uploadMultipart("/api/themes/upload", "file", "slate-signed.neopkg", signedRaw, nil).want(t, 200, "signed upload").data()
		if uploaded["signed"] != true || uploaded["verified"] != true || uploaded["signer_key_id"] != "org-release-1" {
			t.Fatalf("unexpected signed upload response: %+v", uploaded)
		}

		// Delete trusted key cleanly.
		owner.do("DELETE", "/api/extensions/keys/"+key["id"].(string), nil).want(t, 200, "delete key")
	})
}
