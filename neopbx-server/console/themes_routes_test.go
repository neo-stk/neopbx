package console

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/branding"
	"github.com/neodeskapp/neopbx/neopbx-server/console/brandmail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/extkit"
	themestore "github.com/neodeskapp/neopbx/neopbx-server/themes"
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

func repackThemeWith(t *testing.T, baseRaw []byte, replace map[string][]byte) ([]byte, *extkit.Bundle) {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(baseRaw), int64(len(baseRaw)))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	seen := map[string]bool{}
	for _, f := range zr.File {
		if f.Name == "signature.json" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		if next, ok := replace[f.Name]; ok {
			data = next
			seen[f.Name] = true
		}
		w, err := zw.Create(f.Name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	for name, data := range replace {
		if seen[name] {
			continue
		}
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	b, err := extkit.OpenZip(out.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return out.Bytes(), b
}

func manifestWithVersion(t *testing.T, b *extkit.Bundle, version string) []byte {
	return manifestWithIDAndVersion(t, b, b.Manifest.ID, version)
}

func manifestWithIDAndVersion(t *testing.T, b *extkit.Bundle, id, version string) []byte {
	t.Helper()
	m := b.Manifest
	m.ID = id
	m.Version = version
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestThemePackagesLifecycleRBACAndDepartmentIsolation(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		dept1 := defaultDepartment(t, owner)
		dept2 := owner.do("POST", "/api/departments", map[string]any{"name": "Sales"}).want(t, 201, "dept2").data()["id"].(string)

		owner.stepUp(ownerPassword)
		sysID := s.addUser(owner, "sys1", dept1, "user")
		owner.do("PUT", "/api/users/"+sysID+"/system-role", map[string]any{"role": "system_admin"}).want(t, 200, "sys1 system_admin")
		s.addUser(owner, "mgr1", dept1, "manager")
		s.addUser(owner, "user2", dept2, "user")
		sys1 := s.login("sys1", "sys1-password", "192.0.2.40")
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

		// Without an active package theme, branding.css matches branding.CSS(base),
		// theme-guard.css is empty, and console-boot.js omits theme_package_active.
		wantBaseCSS := branding.CSS(newBranding(s.srv.deps).Base())
		defaultCSS := anon.do("GET", "/css/branding.css", nil)
		if defaultCSS.status != 200 || string(defaultCSS.raw) != wantBaseCSS {
			t.Fatalf("default branding.css differs from base branding.CSS: status=%d\ngot:\n%s\nwant:\n%s", defaultCSS.status, defaultCSS.raw, wantBaseCSS)
		}
		guardCSS := anon.do("GET", "/css/theme-guard.css", nil)
		if guardCSS.status != 200 || strings.Contains(string(guardCSS.raw), "{") {
			t.Fatalf("expected no rules in /css/theme-guard.css without active package theme: status=%d body=%q", guardCSS.status, guardCSS.raw)
		}
		if boot := string(anon.do("GET", "/console-boot.js", nil).raw); strings.Contains(boot, `"theme_package_active":true`) {
			t.Fatalf("expected boot script to omit theme_package_active without active package theme")
		}

		// Inactive theme assets are visible only to theme.manage or an assigned department.
		if a := anon.do("GET", "/themes/"+demoID+"/asset?path=assets/logo-light.svg", nil); a.status != 404 {
			t.Fatalf("anon inactive asset: %d %s", a.status, a.raw)
		}
		if a := user2.do("GET", "/themes/"+demoID+"/asset?path=assets/logo-light.svg", nil); a.status != 404 {
			t.Fatalf("user2 inactive asset: %d %s", a.status, a.raw)
		}
		if a := sys1.do("GET", "/themes/"+demoID+"/asset?path=assets/logo-light.svg", nil); a.status != 200 || !strings.Contains(a.header.Get("Cache-Control"), "private") {
			t.Fatalf("sys1 inactive asset: status=%d cc=%q", a.status, a.header.Get("Cache-Control"))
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
		if a := sys1.do("POST", "/api/themes/"+demoID+"/activate", nil); a.status != 403 || a.code() != "step_up_required" {
			t.Fatalf("activate without step-up: %d %s", a.status, a.raw)
		}

		// Department manager sets dept1 theme override; sign-in (anon) and dept2 keep server default.
		mgr1.stepUp("mgr1-password")
		mgr1.do("PUT", "/api/departments/"+dept1+"/theme", map[string]any{
			"theme_package_id": demoID,
			"theme_mode":       "dark",
		}).want(t, 200, "dept1 override")
		if a := mgr1.do("PUT", "/api/departments/"+dept2+"/theme", map[string]any{"theme_package_id": demoID}); a.status != 403 {
			t.Fatalf("mgr1 touch dept2: %d %s", a.status, a.raw)
		}

		// Assigned department member can read inactive asset with private cache headers.
		if a := mgr1.do("GET", "/themes/"+demoID+"/asset?path=assets/logo-light.svg", nil); a.status != 200 || !strings.Contains(a.header.Get("Cache-Control"), "private") {
			t.Fatalf("mgr1 dept asset: status=%d cc=%q", a.status, a.header.Get("Cache-Control"))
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
		// Guard sheet and boot flag activate only for the department with an override.
		if g := mgr1.do("GET", "/css/theme-guard.css", nil); g.status != 200 || !strings.Contains(string(g.raw), ".viewing-banner") || !strings.Contains(g.header.Get("Cache-Control"), "private") || !strings.Contains(g.header.Get("Vary"), "Cookie") {
			t.Fatalf("mgr1 dept guard CSS: status=%d cc=%q vary=%q len=%d", g.status, g.header.Get("Cache-Control"), g.header.Get("Vary"), len(g.raw))
		}
		if b := string(mgr1.do("GET", "/console-boot.js", nil).raw); !strings.Contains(b, `"theme_package_active":true`) {
			t.Fatalf("mgr1 boot script missing theme_package_active")
		}
		if g := user2.do("GET", "/css/theme-guard.css", nil); g.status != 200 || strings.Contains(string(g.raw), "{") {
			t.Fatalf("user2 should get guard CSS with no rules: status=%d len=%d", g.status, len(g.raw))
		}
		if g := anon.do("GET", "/css/theme-guard.css", nil); g.status != 200 || strings.Contains(string(g.raw), "{") {
			t.Fatalf("anon should get guard CSS with no rules: status=%d len=%d", g.status, len(g.raw))
		}

		// Activate server-wide and check CSS + guard sheet + safe=1 recovery + public asset serving + export round-trip.
		owner.stepUp(ownerPassword)
		owner.do("POST", "/api/themes/"+demoID+"/activate", nil).want(t, 200, "activate")
		cssAns := anon.do("GET", "/css/branding.css", nil)
		if cssAns.status != 200 || !strings.Contains(string(cssAns.raw), "--rail-bg: #1e2328") || strings.Contains(string(cssAns.raw), "[data-theme-protected]") {
			t.Fatalf("unexpected branding CSS: status=%d len=%d", cssAns.status, len(cssAns.raw))
		}
		if g := anon.do("GET", "/css/theme-guard.css", nil); g.status != 200 || !strings.Contains(string(g.raw), ".viewing-banner") || !strings.Contains(string(g.raw), "[data-testid='emergency-only']") {
			t.Fatalf("expected active guard CSS: status=%d len=%d", g.status, len(g.raw))
		}
		if g := anon.do("GET", "/css/theme-guard.css?safe=1", nil); g.status != 200 || strings.Contains(string(g.raw), "{") {
			t.Fatalf("expected guard CSS with no rules in safe mode: status=%d len=%d", g.status, len(g.raw))
		}
		if b := string(anon.do("GET", "/console-boot.js", nil).raw); !strings.Contains(b, `"theme_package_active":true`) {
			t.Fatalf("expected theme_package_active in boot script")
		}
		if b := string(anon.do("GET", "/console-boot.js?safe_theme=1", nil).raw); strings.Contains(b, `"theme_package_active":true`) {
			t.Fatalf("expected safe_theme=1 boot script to omit theme_package_active")
		}
		safeAns := anon.do("GET", "/css/branding.css?safe=1", nil)
		if safeAns.status != 200 || strings.Contains(string(safeAns.raw), "--rail-bg: #1e2328") {
			t.Fatalf("safe mode should bypass custom theme: status=%d", safeAns.status)
		}
		assetAns := anon.do("GET", "/themes/"+demoID+"/asset?path=assets/logo-light.svg", nil)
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

		// Built-in themes cannot be deleted through the API.
		if delB := owner.do("DELETE", "/api/themes/"+demoID, nil); delB.status != 403 || delB.code() != "theme_builtin_delete_forbidden" {
			t.Fatalf("expected built-in delete refused, got %d %s", delB.status, delB.raw)
		}

		// Upload a custom theme, activate it, then delete it: resets server-wide theme back to built-in.
		baseB, baseRaw, err := extkit.SlateCyanBundle()
		if err != nil {
			t.Fatal(err)
		}
		customRaw, _ := repackThemeWith(t, baseRaw, map[string][]byte{
			"manifest.json": manifestWithIDAndVersion(t, baseB, "org.example.theme.removable", "1.0.0"),
		})
		customID := owner.uploadMultipart("/api/themes/upload", "file", "removable.neopkg", customRaw, map[string]string{"allow_unsigned": "true"}).want(t, 200, "upload removable").data()["id"].(string)
		owner.do("POST", "/api/themes/"+customID+"/activate", nil).want(t, 200, "activate removable")
		owner.do("DELETE", "/api/themes/"+customID, nil).want(t, 200, "delete active")
		if active := anon.do("GET", "/api/theme/active", nil).want(t, 200, "after delete").data(); active["source"] != "builtin" {
			t.Fatalf("expected builtin after deleting active theme: %+v", active)
		}
		if g := anon.do("GET", "/css/theme-guard.css", nil); g.status != 200 || strings.Contains(string(g.raw), "{") {
			t.Fatalf("expected guard CSS with no rules after delete: status=%d len=%d", g.status, len(g.raw))
		}

		if len(auditActions(t, owner, "theme.activated")) == 0 || len(auditActions(t, owner, "theme.deleted")) == 0 || len(auditActions(t, owner, "department.theme_changed")) == 0 {
			t.Fatal("missing expected theme audit log entries")
		}
	})
}

func TestThemeUploadSigningPinningAndOwnerPolicy(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		dept1 := defaultDepartment(t, owner)
		owner.stepUp(ownerPassword)
		sysID := s.addUser(owner, "sys1", dept1, "user")
		owner.do("PUT", "/api/users/"+sysID+"/system-role", map[string]any{"role": "system_admin"}).want(t, 200, "sys1 system_admin")
		sys1 := s.login("sys1", "sys1-password", "192.0.2.50")
		sys1.stepUp("sys1-password")

		baseB, baseRaw, err := extkit.SlateCyanBundle()
		if err != nil {
			t.Fatal(err)
		}
		raw, b := repackThemeWith(t, baseRaw, map[string][]byte{
			"manifest.json": []byte(strings.ReplaceAll(string(baseB.ManifestRaw), "org.neopbx.theme.slate-cyan", "org.example.theme.policy-test")),
		})

		// Archive with 200 entries is rejected on upload before reading payloads.
		var flood bytes.Buffer
		zw := zip.NewWriter(&flood)
		for i := 0; i < 200; i++ {
			w, _ := zw.Create(fmt.Sprintf("assets/f%03d.txt", i))
			_, _ = w.Write([]byte("x"))
		}
		_ = zw.Close()
		if a := owner.uploadMultipart("/api/themes/upload", "file", "many.neopkg", flood.Bytes(), map[string]string{"allow_unsigned": "true"}); a.status != 400 || a.code() != "theme_package_invalid" {
			t.Fatalf("200-entry upload: %d %s", a.status, a.raw)
		}

		// Unsigned upload requires explicit confirmation.
		if a := owner.uploadMultipart("/api/themes/upload", "file", "slate.neopkg", raw, nil); a.status != 422 || a.code() != "theme_unsigned_confirm_required" {
			t.Fatalf("unsigned without confirm: %d %s", a.status, a.raw)
		}
		owner.uploadMultipart("/api/themes/upload", "file", "slate.neopkg", raw, map[string]string{"allow_unsigned": "true"}).want(t, 200, "unsigned confirmed")

		// Trust policy, directory feeds, and trusted keys are owner-only.
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		pubB64 := base64.StdEncoding.EncodeToString(pub)
		if a := sys1.do("PATCH", "/api/packages/policy", map[string]any{"require_signed_packages": true}); a.status != 403 || a.code() != "owner_only_setting" {
			t.Fatalf("sys1 policy patch: %d %s", a.status, a.raw)
		}
		if a := sys1.do("POST", "/api/packages/keys", map[string]any{"key_id": "sys-key", "name": "Sys", "public_key": pubB64}); a.status != 403 || a.code() != "owner_only_setting" {
			t.Fatalf("sys1 add key: %d %s", a.status, a.raw)
		}
		if a := sys1.do("POST", "/api/packages/directories", map[string]any{"name": "Sys Feed", "url": "https://sys.example/index.json", "key_id": "sys-key", "public_key": pubB64}); a.status != 403 || a.code() != "owner_only_setting" {
			t.Fatalf("sys1 add dir: %d %s", a.status, a.raw)
		}

		// Owner turns on require_signed_packages -> unsigned upload is rejected even with allow_unsigned=true.
		owner.do("PATCH", "/api/packages/policy", map[string]any{"require_signed_packages": true}).want(t, 200, "enable require_signed")
		if a := owner.uploadMultipart("/api/themes/upload", "file", "slate.neopkg", raw, map[string]string{"allow_unsigned": "true"}); a.status != 422 || a.code() != "theme_signature_required" {
			t.Fatalf("unsigned with require_signed: %d %s", a.status, a.raw)
		}

		// Invalid key ID rejected; duplicate key rejected with 409.
		if a := owner.do("POST", "/api/packages/keys", map[string]any{"key_id": "BAD KEY!", "name": "Bad", "public_key": pubB64}); a.status != 400 || a.code() != "key_id_invalid" {
			t.Fatalf("bad key_id: %d %s", a.status, a.raw)
		}
		key := owner.do("POST", "/api/packages/keys", map[string]any{
			"key_id":     "org-release-1",
			"name":       "Org Release Key",
			"public_key": pubB64,
		}).want(t, 201, "add key").data()
		if a := owner.do("POST", "/api/packages/keys", map[string]any{"key_id": "org-release-1", "name": "Dup", "public_key": pubB64}); a.status != 409 || a.code() != "key_exists" {
			t.Fatalf("dup key: %d %s", a.status, a.raw)
		}

		// Register, duplicate-check, disable, and delete directory feed.
		dir := owner.do("POST", "/api/packages/directories", map[string]any{
			"name":       "Main Feed",
			"url":        "https://directory.example/index.json",
			"key_id":     "org-release-1",
			"public_key": pubB64,
		}).want(t, 201, "add dir").data()
		dirID := dir["id"].(string)
		if a := owner.do("POST", "/api/packages/directories", map[string]any{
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
		if a := owner.do("GET", "/api/packages/directories/"+dirID+"/catalog", nil); a.status != 409 || a.code() != "directory_disabled" {
			t.Fatalf("disabled dir catalog: %d %s", a.status, a.raw)
		}
		if a := sys1.do("DELETE", "/api/packages/directories/"+dirID, nil); a.status != 403 || a.code() != "owner_only_setting" {
			t.Fatalf("sys1 delete dir: %d %s", a.status, a.raw)
		}
		owner.do("DELETE", "/api/packages/directories/"+dirID, nil).want(t, 200, "delete dir")

		// Upload signed v2.0.0 with org-release-1.
		v2Raw, v2B := repackThemeWith(t, raw, map[string][]byte{"manifest.json": manifestWithVersion(t, b, "2.0.0")})
		v2Sig, err := extkit.SignBundle(v2B, "org-release-1", priv, time.Now().UTC())
		if err != nil {
			t.Fatal(err)
		}
		v2Signed, err := extkit.WithSignature(v2Raw, v2Sig)
		if err != nil {
			t.Fatal(err)
		}
		uploaded := owner.uploadMultipart("/api/themes/upload", "file", "slate-v2.neopkg", v2Signed, nil).want(t, 200, "signed v2 upload").data()
		if uploaded["signed"] != true || uploaded["verified"] != true || uploaded["signer_key_id"] != "org-release-1" {
			t.Fatalf("unexpected signed upload response: %+v", uploaded)
		}

		// Downgrade to v1.0.0 with the same signer requires confirmation; system_admin may confirm it.
		v1Sig, err := extkit.SignBundle(b, "org-release-1", priv, time.Now().UTC())
		if err != nil {
			t.Fatal(err)
		}
		v1Signed, err := extkit.WithSignature(raw, v1Sig)
		if err != nil {
			t.Fatal(err)
		}
		dgAns := sys1.uploadMultipart("/api/themes/upload", "file", "slate-v1.neopkg", v1Signed, nil)
		if dgAns.status != 409 || dgAns.code() != "theme_downgrade_confirm_required" {
			t.Fatalf("downgrade without confirm: %d %s", dgAns.status, dgAns.raw)
		}
		if conflict, _ := dgAns.body["conflict"].(map[string]any); conflict["requires_owner"] != false || conflict["current_version"] != "2.0.0" || conflict["next_version"] != "1.0.0" {
			t.Fatalf("unexpected downgrade conflict payload: %+v", dgAns.body)
		}
		sys1.uploadMultipart("/api/themes/upload", "file", "slate-v1.neopkg", v1Signed, map[string]string{"allow_downgrade": "true"}).want(t, 200, "sys1 downgrade confirmed")

		// Signer change is owner-only and returns both signers with short key fingerprints.
		pub2, priv2, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		owner.do("POST", "/api/packages/keys", map[string]any{
			"key_id":     "org-release-2",
			"name":       "Second Key",
			"public_key": base64.StdEncoding.EncodeToString(pub2),
		}).want(t, 201, "add key 2")
		v2Sig2, err := extkit.SignBundle(v2B, "org-release-2", priv2, time.Now().UTC())
		if err != nil {
			t.Fatal(err)
		}
		v2OtherSigner, err := extkit.WithSignature(v2Raw, v2Sig2)
		if err != nil {
			t.Fatal(err)
		}
		scAns := sys1.uploadMultipart("/api/themes/upload", "file", "slate-other.neopkg", v2OtherSigner, nil)
		if scAns.status != 409 || scAns.code() != "theme_signer_changed" {
			t.Fatalf("signer change without confirm: %d %s", scAns.status, scAns.raw)
		}
		conflict, _ := scAns.body["conflict"].(map[string]any)
		curSigner, _ := conflict["current_signer"].(map[string]any)
		nextSigner, _ := conflict["next_signer"].(map[string]any)
		if conflict["requires_owner"] != true ||
			curSigner["key_id"] != "org-release-1" || curSigner["key_fingerprint"] != extkit.ShortKeyFingerprint(pub) ||
			nextSigner["key_id"] != "org-release-2" || nextSigner["key_fingerprint"] != extkit.ShortKeyFingerprint(pub2) {
			t.Fatalf("unexpected signer conflict payload: %+v", scAns.body)
		}
		if a := sys1.uploadMultipart("/api/themes/upload", "file", "slate-other.neopkg", v2OtherSigner, map[string]string{"allow_signer_change": "true"}); a.status != 403 || a.code() != "owner_only_setting" {
			t.Fatalf("sys1 signer change confirm: %d %s", a.status, a.raw)
		}
		owner.uploadMultipart("/api/themes/upload", "file", "slate-other.neopkg", v2OtherSigner, map[string]string{"allow_signer_change": "true"}).want(t, 200, "owner signer change confirmed")

		// Replacing a signed package with an unsigned package is owner-only too.
		owner.do("PATCH", "/api/packages/policy", map[string]any{"require_signed_packages": false}).want(t, 200, "disable require_signed")
		unAns := sys1.uploadMultipart("/api/themes/upload", "file", "slate-unsigned.neopkg", raw, map[string]string{"allow_unsigned": "true"})
		if unAns.status != 409 || unAns.code() != "theme_signer_changed" {
			t.Fatalf("unsigned over signed without confirm: %d %s", unAns.status, unAns.raw)
		}
		uConflict, _ := unAns.body["conflict"].(map[string]any)
		uNext, _ := uConflict["next_signer"].(map[string]any)
		if uConflict["requires_owner"] != true || uConflict["downgrade"] != true || uNext["signed"] != false {
			t.Fatalf("unexpected unsigned-over-signed conflict payload: %+v", unAns.body)
		}
		if a := sys1.uploadMultipart("/api/themes/upload", "file", "slate-unsigned.neopkg", raw, map[string]string{"allow_unsigned": "true", "allow_signer_change": "true", "allow_downgrade": "true"}); a.status != 403 || a.code() != "owner_only_setting" {
			t.Fatalf("sys1 unsigned over signed confirm: %d %s", a.status, a.raw)
		}
		owner.uploadMultipart("/api/themes/upload", "file", "slate-unsigned.neopkg", raw, map[string]string{"allow_unsigned": "true", "allow_signer_change": "true", "allow_downgrade": "true"}).want(t, 200, "owner unsigned over signed confirmed")

		// Verify audit details recorded confirmations and previous signer/version.
		var sawDowngrade, sawSignerChange, sawUnsignedOverSigned bool
		for _, entry := range auditActions(t, owner, "theme.installed") {
			det, _ := entry["details"].(map[string]any)
			if det["confirmed_downgrade"] == true && det["previous_version"] == "2.0.0" && det["previous_signer_id"] == "org-release-1" {
				sawDowngrade = true
			}
			if det["confirmed_signer_change"] == true && det["previous_signer_id"] == "org-release-1" && det["signer_id"] == "org-release-2" {
				sawSignerChange = true
			}
			if det["confirmed_signer_change"] == true && det["confirmed_downgrade"] == true && det["previous_signer_id"] == "org-release-2" && det["signed"] == false {
				sawUnsignedOverSigned = true
			}
		}
		if !sawDowngrade || !sawSignerChange || !sawUnsignedOverSigned {
			t.Fatalf("missing audit confirmation details: downgrade=%v signer=%v unsigned=%v", sawDowngrade, sawSignerChange, sawUnsignedOverSigned)
		}

		// Concurrent installs of the same package serialize inside one transaction.
		var wg sync.WaitGroup
		results := make([]int, 2)
		wg.Add(2)
		go func() {
			defer wg.Done()
			results[0] = owner.uploadMultipart("/api/themes/upload", "file", "race-signed.neopkg", v2Signed, map[string]string{"allow_signer_change": "true"}).status
		}()
		go func() {
			defer wg.Done()
			results[1] = owner.uploadMultipart("/api/themes/upload", "file", "race-unsigned.neopkg", raw, map[string]string{"allow_unsigned": "true"}).status
		}()
		wg.Wait()
		for i, code := range results {
			if code != 200 && code != 409 {
				t.Fatalf("concurrent upload %d returned unexpected HTTP %d (results=%v)", i, code, results)
			}
		}

		// System admin cannot delete trusted key; owner can.
		if a := sys1.do("DELETE", "/api/packages/keys/"+key["id"].(string), nil); a.status != 403 || a.code() != "owner_only_setting" {
			t.Fatalf("sys1 delete key: %d %s", a.status, a.raw)
		}
		owner.do("DELETE", "/api/packages/keys/"+key["id"].(string), nil).want(t, 200, "delete key")
	})
}

func TestThemeDirectoryInstallRedirectsDigestDowngradeAndStaleIndex(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServerWith(t, db, nil, func(o *Options) {
			o.ThemeFetchOptions = extkit.FetchOptions{
				AllowedNetworks: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32"), netip.MustParsePrefix("::1/128")},
				AllowHTTP:       true,
			}
		})
		owner := s.setup()
		owner.stepUp(ownerPassword)

		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		pubB64 := base64.StdEncoding.EncodeToString(pub)

		baseB, baseRaw, err := extkit.SlateCyanBundle()
		if err != nil {
			t.Fatal(err)
		}
		dirBaseRaw, dirBaseB := repackThemeWith(t, baseRaw, map[string][]byte{
			"manifest.json": []byte(strings.ReplaceAll(string(baseB.ManifestRaw), "org.neopbx.theme.slate-cyan", "org.example.theme.dir-demo")),
		})
		v2Raw, v2B := repackThemeWith(t, dirBaseRaw, map[string][]byte{"manifest.json": manifestWithVersion(t, dirBaseB, "2.0.0")})
		v2Sig, _ := extkit.SignBundle(v2B, "dir-key-1", priv, time.Now().UTC())
		v2Signed, _ := extkit.WithSignature(v2Raw, v2Sig)
		v2Hash := sha256.Sum256(v2Signed)

		v1Sig, _ := extkit.SignBundle(dirBaseB, "dir-key-1", priv, time.Now().UTC())
		v1Signed, _ := extkit.WithSignature(dirBaseRaw, v1Sig)
		v1Hash := sha256.Sum256(v1Signed)

		var currentEnv []byte
		var pkgBytes []byte
		mux := http.NewServeMux()
		mux.HandleFunc("/index.json", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/real/index.json", http.StatusFound)
		})
		mux.HandleFunc("/real/index.json", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(currentEnv)
		})
		mux.HandleFunc("/pkg.neopkg", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/real/pkg.neopkg", http.StatusFound)
		})
		mux.HandleFunc("/real/pkg.neopkg", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/zip")
			_, _ = w.Write(pkgBytes)
		})
		srv := httptest.NewServer(mux)
		defer srv.Close()

		var dirRec themestore.DirectoryRecord
		if err := db.InTx(context.Background(), func(tx *store.Tx) error {
			var err error
			dirRec, err = themestore.AddDirectory(context.Background(), tx, "Local Dir", srv.URL+"/index.json", "dir-key-1", pubB64, time.Now().UTC())
			return err
		}); err != nil {
			t.Fatal(err)
		}
		dirID := fmt.Sprintf("%d", dirRec.ID)

		signEnv := func(updatedAt, version, sumHex string) []byte {
			idx := extkit.DirectoryIndex{
				SchemaVersion: extkit.SchemaVersion,
				Name:          "Local Dir",
				UpdatedAt:     updatedAt,
				Packages: []extkit.DirectoryEntry{{
					ID:          "org.example.theme.dir-demo",
					Kind:        extkit.KindTheme,
					Name:        "Dir Demo",
					Version:     version,
					Products:    []string{"any"},
					DownloadURL: srv.URL + "/pkg.neopkg",
					SHA256:      sumHex,
				}},
			}
			idxRaw, _ := json.Marshal(idx)
			sig, err := extkit.SignDirectoryIndex(idxRaw, "dir-key-1", priv, time.Now().UTC())
			if err != nil {
				t.Fatal(err)
			}
			env, _ := json.Marshal(extkit.DirectoryEnvelope{IndexJSON: idxRaw, Signature: sig})
			return env
		}

		// 1. Wrong digest refused after following redirects.
		currentEnv = signEnv("2026-12-20T10:00:00Z", "2.0.0", strings.Repeat("0", 64))
		pkgBytes = v2Signed
		if a := owner.do("POST", "/api/themes/install-directory", map[string]any{"directory_id": dirID, "package_id": "org.example.theme.dir-demo"}); a.status != 422 || a.code() != "theme_digest_mismatch" {
			t.Fatalf("wrong digest: %d %s", a.status, a.raw)
		}

		// 2. Valid digest succeeds through 302 redirects.
		currentEnv = signEnv("2026-12-20T10:00:00Z", "2.0.0", hex.EncodeToString(v2Hash[:]))
		pkgBytes = v2Signed
		owner.do("POST", "/api/themes/install-directory", map[string]any{"directory_id": dirID, "package_id": "org.example.theme.dir-demo"}).want(t, 200, "dir install v2")

		// 3. Older index updated_at refused.
		currentEnv = signEnv("2026-12-19T10:00:00Z", "2.0.0", hex.EncodeToString(v2Hash[:]))
		if a := owner.do("GET", "/api/packages/directories/"+dirID+"/catalog", nil); a.status != 422 || a.code() != "directory_index_stale" {
			t.Fatalf("stale index: %d %s", a.status, a.raw)
		}

		// 4. Newer index carrying older package version requires downgrade confirmation with matching digest.
		currentEnv = signEnv("2026-12-21T10:00:00Z", "1.0.0", hex.EncodeToString(v1Hash[:]))
		pkgBytes = v1Signed
		conflictAns := owner.do("POST", "/api/themes/install-directory", map[string]any{"directory_id": dirID, "package_id": "org.example.theme.dir-demo"})
		if conflictAns.status != 409 || conflictAns.code() != "theme_downgrade_confirm_required" {
			t.Fatalf("dir downgrade without confirm: %d %s", conflictAns.status, conflictAns.raw)
		}
		var conflictBody struct {
			Conflict struct {
				NextSHA256 string `json:"next_sha256"`
			} `json:"conflict"`
		}
		if err := json.Unmarshal([]byte(conflictAns.raw), &conflictBody); err != nil || conflictBody.Conflict.NextSHA256 != hex.EncodeToString(v1Hash[:]) {
			t.Fatalf("conflict missing next_sha256: %s", conflictAns.raw)
		}
		// Confirming without expected_sha256 is refused.
		if a := owner.do("POST", "/api/themes/install-directory", map[string]any{"directory_id": dirID, "package_id": "org.example.theme.dir-demo", "allow_downgrade": true}); a.status != 422 || a.code() != "theme_digest_required" {
			t.Fatalf("dir downgrade without expected_sha256: %d %s", a.status, a.raw)
		}
		// Swapping the archive between preview and confirm is refused when digest differs.
		altV1Raw, altV1B := repackThemeWith(t, dirBaseRaw, map[string][]byte{"styles/theme.css": []byte(".topbar { color: #ffffff; }\n")})
		altV1Sig, _ := extkit.SignBundle(altV1B, "dir-key-1", priv, time.Now().UTC())
		altV1Signed, _ := extkit.WithSignature(altV1Raw, altV1Sig)
		altV1Hash := sha256.Sum256(altV1Signed)
		currentEnv = signEnv("2026-12-21T10:01:00Z", "1.0.0", hex.EncodeToString(altV1Hash[:]))
		pkgBytes = altV1Signed
		if a := owner.do("POST", "/api/themes/install-directory", map[string]any{"directory_id": dirID, "package_id": "org.example.theme.dir-demo", "allow_downgrade": true, "expected_sha256": conflictBody.Conflict.NextSHA256}); a.status != 409 || a.code() != "theme_digest_mismatch" {
			t.Fatalf("dir downgrade with swapped archive: %d %s", a.status, a.raw)
		}
		// Restoring the confirmed archive and digest succeeds.
		currentEnv = signEnv("2026-12-21T10:02:00Z", "1.0.0", hex.EncodeToString(v1Hash[:]))
		pkgBytes = v1Signed
		owner.do("POST", "/api/themes/install-directory", map[string]any{"directory_id": dirID, "package_id": "org.example.theme.dir-demo", "allow_downgrade": true, "expected_sha256": conflictBody.Conflict.NextSHA256}).want(t, 200, "dir downgrade confirmed")
	})
}

func TestThemeSignerRememberedPastDeleteAndOwnerLift(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		dept1 := defaultDepartment(t, owner)
		owner.stepUp(ownerPassword)

		// Create a system admin (non-owner) with theme.manage.
		sysID := s.addUser(owner, "theme_admin_pin", dept1, "user")
		owner.do("PUT", "/api/users/"+sysID+"/system-role", map[string]any{"role": "system_admin"}).want(t, 200, "system_admin role")
		admin := s.login("theme_admin_pin", "theme_admin_pin-password", "192.0.2.55")
		admin.stepUp("theme_admin_pin-password")

		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		owner.do("POST", "/api/packages/keys", map[string]any{
			"key_id":     "pin-key-1",
			"name":       "Pinned Signer",
			"public_key": base64.StdEncoding.EncodeToString(pub),
		}).want(t, 201, "add key")

		baseB, baseRaw, err := extkit.SlateCyanBundle()
		if err != nil {
			t.Fatal(err)
		}
		// Use a custom package ID so we don't collide with the seeded built-in theme.
		customRaw, customB := repackThemeWith(t, baseRaw, map[string][]byte{
			"manifest.json": []byte(strings.ReplaceAll(string(baseB.ManifestRaw), "org.neopbx.theme.slate-cyan", "org.example.theme.pinned")),
		})
		sig, err := extkit.SignBundle(customB, "pin-key-1", priv, time.Now().UTC())
		if err != nil {
			t.Fatal(err)
		}
		signedRaw, err := extkit.WithSignature(customRaw, sig)
		if err != nil {
			t.Fatal(err)
		}

		// 1. Install signed package, then delete it as system admin.
		up := admin.uploadMultipart("/api/themes/upload", "file", "pinned.neopkg", signedRaw, nil)
		up.want(t, 200, "install signed package")
		installedID := fmt.Sprint(up.data()["id"])
		admin.do("DELETE", "/api/themes/"+installedID, nil).want(t, 200, "delete signed package")

		// 2. After delete, system admin cannot install an unsigned package under the same package ID.
		a := admin.uploadMultipart("/api/themes/upload", "file", "pinned.neopkg", customRaw, map[string]string{"allow_unsigned": "true"})
		if a.status != 409 || a.code() != "theme_signer_changed" {
			t.Fatalf("unsigned after delete without owner confirm: %d %s", a.status, a.raw)
		}
		// Non-owner cannot override the remembered signer even with allow_signer_change=true.
		a2 := admin.uploadMultipart("/api/themes/upload", "file", "pinned.neopkg", customRaw, map[string]string{"allow_unsigned": "true", "allow_signer_change": "true"})
		if a2.status != 403 {
			t.Fatalf("non-owner allow_signer_change after delete: %d %s", a2.status, a2.raw)
		}
		// Non-owner cannot lift the remembered signer.
		if a3 := admin.do("DELETE", "/api/packages/signers/org.example.theme.pinned", nil); a3.status != 403 {
			t.Fatalf("non-owner lift signer: %d %s", a3.status, a3.raw)
		}

		// Owner's API token must NOT lift remembered signer, confirm a signer change,
		// change the signed-packages policy, or add/remove trusted keys (signed-in owner only).
		tokData := owner.do("POST", "/api/tokens", map[string]any{"name": "owner-theme-tok", "permissions": []string{"theme.manage"}}).want(t, 201, "owner token").data()
		ownerTok := s.client("192.0.2.88")
		ownerTok.bearer = tokData["token"].(string)
		if at1 := ownerTok.do("DELETE", "/api/packages/signers/org.example.theme.pinned", nil); at1.status != 403 {
			t.Fatalf("owner API token must not lift remembered signer: %d %s", at1.status, at1.raw)
		}
		if at2 := ownerTok.uploadMultipart("/api/themes/upload", "file", "pinned.neopkg", customRaw, map[string]string{"allow_unsigned": "true", "allow_signer_change": "true"}); at2.status != 403 {
			t.Fatalf("owner API token must not confirm signer change: %d %s", at2.status, at2.raw)
		}
		if at3 := ownerTok.do("PATCH", "/api/packages/policy", map[string]any{"require_signed_packages": false}); at3.status != 403 {
			t.Fatalf("owner API token must not change signed-packages policy: %d %s", at3.status, at3.raw)
		}
		if at4 := ownerTok.do("POST", "/api/packages/keys", map[string]any{"key_id": "tok-key-1", "name": "Token Key", "public_key": base64.StdEncoding.EncodeToString(pub)}); at4.status != 403 {
			t.Fatalf("owner API token must not add trusted key: %d %s", at4.status, at4.raw)
		}
		keysList := owner.do("GET", "/api/packages/keys", nil).want(t, 200, "list keys").items()
		firstKeyID := keysList[0].(map[string]any)["id"].(string)
		if at5 := ownerTok.do("DELETE", "/api/packages/keys/"+firstKeyID, nil); at5.status != 403 {
			t.Fatalf("owner API token must not delete trusted key: %d %s", at5.status, at5.raw)
		}

		// Built-in theme cannot be deleted via API.
		themesList := owner.do("GET", "/api/themes", nil).want(t, 200, "list themes").items()
		var builtinID string
		for _, item := range themesList {
			m := item.(map[string]any)
			if m["source_kind"] == "builtin" {
				builtinID = m["id"].(string)
				break
			}
		}
		if builtinID == "" {
			t.Fatal("expected seeded builtin theme")
		}
		if delB := owner.do("DELETE", "/api/themes/"+builtinID, nil); delB.status != 403 || delB.code() != "theme_builtin_delete_forbidden" {
			t.Fatalf("expected 403 theme_builtin_delete_forbidden for built-in theme, got %d %s", delB.status, delB.raw)
		}

		// 3. Owner signed in interactively confirms unsigned package over remembered signed package -> old signer is forgotten.
		owner.uploadMultipart("/api/themes/upload", "file", "pinned.neopkg", customRaw, map[string]string{"allow_unsigned": "true", "allow_signer_change": "true"}).want(t, 200, "owner confirm unsigned over remembered signed")
		afterForget := owner.do("GET", "/api/packages/signers", nil).want(t, 200, "signers after unsigned confirm")
		if strings.Contains(string(afterForget.raw), "org.example.theme.pinned") {
			t.Fatalf("expected old signer forgotten after confirmed unsigned install: %s", afterForget.raw)
		}

		// 4. Re-install signed, delete, then owner lifts the remembered signer so system admin can install unsigned.
		owner.uploadMultipart("/api/themes/upload", "file", "pinned-signed.neopkg", signedRaw, nil).want(t, 200, "reinstall signed")
		curList := owner.do("GET", "/api/themes", nil).want(t, 200, "list").items()
		for _, item := range curList {
			m := item.(map[string]any)
			if m["package_id"] == "org.example.theme.pinned" {
				owner.do("DELETE", "/api/themes/"+m["id"].(string), nil).want(t, 200, "delete signed again")
			}
		}
		listAns := owner.do("GET", "/api/packages/signers", nil)
		listAns.want(t, 200, "list remembered signers")
		if !strings.Contains(string(listAns.raw), "org.example.theme.pinned") || !strings.Contains(string(listAns.raw), "pin-key-1") {
			t.Fatalf("expected remembered signer in list: %s", listAns.raw)
		}
		owner.do("DELETE", "/api/packages/signers/org.example.theme.pinned", nil).want(t, 200, "owner lift signer")

		// 5. After owner lifts the remembered signer, system admin can install the unsigned package.
		admin.uploadMultipart("/api/themes/upload", "file", "pinned.neopkg", customRaw, map[string]string{"allow_unsigned": "true"}).want(t, 200, "install unsigned after lift")
	})
}

func TestThemeURLInstallConfirmChecksDigest(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServerWith(t, db, nil, func(o *Options) {
			o.ThemeFetchOptions = extkit.FetchOptions{
				AllowedNetworks: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32"), netip.MustParsePrefix("::1/128")},
				AllowHTTP:       true,
			}
		})
		owner := s.setup()
		owner.stepUp(ownerPassword)

		baseB, baseRaw, err := extkit.SlateCyanBundle()
		if err != nil {
			t.Fatal(err)
		}
		urlBaseRaw, urlBaseB := repackThemeWith(t, baseRaw, map[string][]byte{
			"manifest.json": []byte(strings.ReplaceAll(string(baseB.ManifestRaw), "org.neopbx.theme.slate-cyan", "org.example.theme.url-demo")),
		})
		v2Raw, _ := repackThemeWith(t, urlBaseRaw, map[string][]byte{"manifest.json": manifestWithVersion(t, urlBaseB, "2.0.0")})
		v1Raw := urlBaseRaw
		altV1Raw, _ := repackThemeWith(t, urlBaseRaw, map[string][]byte{"styles/theme.css": []byte(".topbar { color: #ffffff; }\n")})

		var served []byte
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/zip")
			_, _ = w.Write(served)
		}))
		defer srv.Close()

		// Confirming allow_unsigned on a remote URL without expected_sha256 must be refused.
		served = v2Raw
		if a := owner.do("POST", "/api/themes/install-url", map[string]any{"url": srv.URL + "/theme.neopkg", "allow_unsigned": true}); a.status != 422 || a.code() != "theme_digest_required" {
			t.Fatalf("unsigned url confirm without digest: %d %s", a.status, a.raw)
		}

		// Initial unsigned URL request returns 422 theme_unsigned_confirm_required WITH next_sha256.
		unsignedAns := owner.do("POST", "/api/themes/install-url", map[string]any{"url": srv.URL + "/theme.neopkg"})
		if unsignedAns.status != 422 || unsignedAns.code() != "theme_unsigned_confirm_required" {
			t.Fatalf("expected 422 theme_unsigned_confirm_required, got %d %s", unsignedAns.status, unsignedAns.raw)
		}
		var unsignedBody struct {
			Conflict struct {
				PackageID  string `json:"package_id"`
				NextSHA256 string `json:"next_sha256"`
				Unsigned   bool   `json:"unsigned"`
			} `json:"conflict"`
		}
		if err := json.Unmarshal([]byte(unsignedAns.raw), &unsignedBody); err != nil || len(unsignedBody.Conflict.NextSHA256) != 64 || !unsignedBody.Conflict.Unsigned {
			t.Fatalf("missing unsigned confirm digest: %s", unsignedAns.raw)
		}

		// Swapping the file before confirming unsigned fails with 409 theme_digest_mismatch.
		served = altV1Raw
		if a := owner.do("POST", "/api/themes/install-url", map[string]any{
			"url":             srv.URL + "/theme.neopkg",
			"allow_unsigned":  true,
			"expected_sha256": unsignedBody.Conflict.NextSHA256,
		}); a.status != 409 || a.code() != "theme_digest_mismatch" {
			t.Fatalf("unsigned url confirm swapped archive: %d %s", a.status, a.raw)
		}

		// Install v2 with confirmed digest.
		served = v2Raw
		owner.do("POST", "/api/themes/install-url", map[string]any{
			"url":             srv.URL + "/theme.neopkg",
			"allow_unsigned":  true,
			"expected_sha256": unsignedBody.Conflict.NextSHA256,
		}).want(t, 200, "url install v2")

		// Request v1 -> 422 unsigned confirm gives v1 digest, then 409 downgrade conflict returns same next_sha256.
		served = v1Raw
		v1Sum := sha256.Sum256(v1Raw)
		v1SHA := hex.EncodeToString(v1Sum[:])
		conflictAns := owner.do("POST", "/api/themes/install-url", map[string]any{
			"url":             srv.URL + "/theme.neopkg",
			"allow_unsigned":  true,
			"expected_sha256": v1SHA,
		})
		if conflictAns.status != 409 || conflictAns.code() != "theme_downgrade_confirm_required" {
			t.Fatalf("url downgrade conflict: %d %s", conflictAns.status, conflictAns.raw)
		}
		var body struct {
			Conflict struct {
				NextSHA256 string `json:"next_sha256"`
			} `json:"conflict"`
		}
		if err := json.Unmarshal([]byte(conflictAns.raw), &body); err != nil || body.Conflict.NextSHA256 != v1SHA {
			t.Fatalf("missing next_sha256: %s", conflictAns.raw)
		}

		// Confirming downgrade without expected_sha256 is refused.
		if a := owner.do("POST", "/api/themes/install-url", map[string]any{"url": srv.URL + "/theme.neopkg", "allow_unsigned": true, "allow_downgrade": true}); a.status != 422 || a.code() != "theme_digest_required" {
			t.Fatalf("url confirm without digest: %d %s", a.status, a.raw)
		}

		// Swap payload between preview and confirm -> refused with theme_digest_mismatch.
		served = altV1Raw
		if a := owner.do("POST", "/api/themes/install-url", map[string]any{
			"url":             srv.URL + "/theme.neopkg",
			"allow_unsigned":  true,
			"allow_downgrade": true,
			"expected_sha256": body.Conflict.NextSHA256,
		}); a.status != 409 || a.code() != "theme_digest_mismatch" {
			t.Fatalf("url confirm swapped archive: %d %s", a.status, a.raw)
		}

		// Restore confirmed payload -> succeeds.
		served = v1Raw
		owner.do("POST", "/api/themes/install-url", map[string]any{
			"url":             srv.URL + "/theme.neopkg",
			"allow_unsigned":  true,
			"allow_downgrade": true,
			"expected_sha256": body.Conflict.NextSHA256,
		}).want(t, 200, "url confirm matching digest")
	})
}

func TestThemeStoreStoresRawCSSAndReSanitizesOnLoad(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		svc := themestore.New(db, nil)
		b, _, err := extkit.SlateCyanBundle()
		if err != nil {
			t.Fatal(err)
		}
		// Keep a comment in raw CSS to verify the DB retains raw input while Load serves sanitized output.
		b.RawCSS = "/* raw-comment */\n.rail {\n\tbackground-color: #1e2328;\n}\n"
		var rec themestore.Record
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			var err error
			rec, err = themestore.SaveBundle(ctx, tx, b, themestore.SourceUpload, "", extkit.VerifyResult{}, nil, time.Now().UTC())
			if err != nil {
				return err
			}
			return themestore.WriteActivePackageID(ctx, tx, rec.ID, time.Now().UTC())
		}); err != nil {
			t.Fatal(err)
		}
		stored, found, err := themestore.Get(ctx, db, rec.ID)
		if err != nil || !found || !strings.Contains(stored.CustomCSS, "/* raw-comment */") {
			t.Fatalf("expected raw CSS comment preserved in store, got found=%v css=%q err=%v", found, stored.CustomCSS, err)
		}
		if err := svc.Load(ctx); err != nil {
			t.Fatal(err)
		}
		res := svc.ResolveFor(0, false)
		if strings.Contains(res.CSS, "/* raw-comment */") || !strings.Contains(res.CSS, "background-color: #1e2328;") {
			t.Fatalf("expected sanitized CSS from Load, got:\n%s", res.CSS)
		}

		// If stored CSS later fails stricter sanitization rules, Load skips custom CSS while keeping theme tokens active.
		if _, err := db.Exec(ctx, `UPDATE theme_packages SET custom_css = ? WHERE id = ?`, `.rail { position: fixed; }`, rec.ID); err != nil {
			t.Fatal(err)
		}
		if err := svc.Load(ctx); err != nil {
			t.Fatal(err)
		}
		res2 := svc.ResolveFor(0, false)
		if strings.Contains(res2.CSS, "position: fixed") || !strings.Contains(res2.CSS, "--rail-bg: #1e2328") {
			t.Fatalf("expected invalid stored CSS omitted while tokens remain:\n%s", res2.CSS)
		}
	})
}

func TestThemeBuiltinReplaceAndOfficialPrefixProtection(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServerWith(t, db, nil, func(o *Options) {
			o.ThemeFetchOptions = extkit.FetchOptions{
				AllowedNetworks: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32"), netip.MustParsePrefix("::1/128")},
				AllowHTTP:       true,
			}
		})
		owner := s.setup()
		owner.stepUp(ownerPassword)

		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		pubB64 := base64.StdEncoding.EncodeToString(pub)
		owner.do("POST", "/api/packages/keys", map[string]any{
			"key_id":     "third-party-1",
			"name":       "Third Party",
			"public_key": pubB64,
		}).want(t, 201, "add third-party key")

		// Cannot register a trusted key colliding with the official NeoPBX key ID.
		if a := owner.do("POST", "/api/packages/keys", map[string]any{
			"key_id":     extkit.OfficialKeyID,
			"name":       "Spoofed Official",
			"public_key": pubB64,
		}); a.status != 400 || a.code() != "key_id_invalid" {
			t.Fatalf("official key id collision: %d %s", a.status, a.raw)
		}

		builtinB, builtinRaw, err := extkit.SlateCyanBundle()
		if err != nil {
			t.Fatal(err)
		}
		builtinSignedSig, _ := extkit.SignBundle(builtinB, "third-party-1", priv, time.Now().UTC())
		builtinSigned, _ := extkit.WithSignature(builtinRaw, builtinSignedSig)
		builtinSignedHash := sha256.Sum256(builtinSigned)

		reservedRaw, reservedB := repackThemeWith(t, builtinRaw, map[string][]byte{
			"manifest.json": []byte(strings.ReplaceAll(string(builtinB.ManifestRaw), "org.neopbx.theme.slate-cyan", "org.neopbx.theme.spoofed")),
		})
		reservedSig, _ := extkit.SignBundle(reservedB, "third-party-1", priv, time.Now().UTC())
		reservedSigned, _ := extkit.WithSignature(reservedRaw, reservedSig)
		reservedSignedHash := sha256.Sum256(reservedSigned)

		// 1. Upload refuses replacing built-in ID (unsigned and third-party signed) and refuses org.neopbx.* prefix.
		if a := owner.uploadMultipart("/api/themes/upload", "file", "builtin.neopkg", builtinRaw, map[string]string{"allow_unsigned": "true"}); a.status != 403 || a.code() != "theme_builtin_replace_forbidden" {
			t.Fatalf("upload unsigned builtin replace: %d %s", a.status, a.raw)
		}
		if a := owner.uploadMultipart("/api/themes/upload", "file", "builtin-signed.neopkg", builtinSigned, nil); a.status != 403 || a.code() != "theme_builtin_replace_forbidden" {
			t.Fatalf("upload signed builtin replace: %d %s", a.status, a.raw)
		}
		if a := owner.uploadMultipart("/api/themes/upload", "file", "reserved-unsigned.neopkg", reservedRaw, map[string]string{"allow_unsigned": "true"}); a.status != 403 || a.code() != "theme_official_prefix_reserved" {
			t.Fatalf("upload unsigned org.neopbx.*: %d %s", a.status, a.raw)
		}
		if a := owner.uploadMultipart("/api/themes/upload", "file", "reserved-signed.neopkg", reservedSigned, nil); a.status != 403 || a.code() != "theme_official_prefix_reserved" {
			t.Fatalf("upload third-party-signed org.neopbx.*: %d %s", a.status, a.raw)
		}

		// 2. Link and directory installs also refuse replacing built-in ID and reserved org.neopbx.* prefix.
		var servedPkg []byte
		var servedIdx []byte
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/index.json" {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write(servedIdx)
				return
			}
			w.Header().Set("Content-Type", "application/zip")
			_, _ = w.Write(servedPkg)
		}))
		defer srv.Close()

		servedPkg = builtinSigned
		if a := owner.do("POST", "/api/themes/install-url", map[string]any{"url": srv.URL + "/pkg.neopkg"}); a.status != 403 || a.code() != "theme_builtin_replace_forbidden" {
			t.Fatalf("url builtin replace: %d %s", a.status, a.raw)
		}
		servedPkg = reservedSigned
		if a := owner.do("POST", "/api/themes/install-url", map[string]any{"url": srv.URL + "/pkg.neopkg"}); a.status != 403 || a.code() != "theme_official_prefix_reserved" {
			t.Fatalf("url third-party org.neopbx.*: %d %s", a.status, a.raw)
		}

		var dirRec themestore.DirectoryRecord
		if err := db.InTx(context.Background(), func(tx *store.Tx) error {
			var err error
			dirRec, err = themestore.AddDirectory(context.Background(), tx, "Third Party Dir", srv.URL+"/index.json", "third-party-1", pubB64, time.Now().UTC())
			return err
		}); err != nil {
			t.Fatal(err)
		}
		dirID := fmt.Sprintf("%d", dirRec.ID)
		makeDirEnv := func(id, sumHex string) []byte {
			idx := extkit.DirectoryIndex{
				SchemaVersion: extkit.SchemaVersion,
				Name:          "Third Party Dir",
				UpdatedAt:     "2026-12-29T10:00:00Z",
				Packages: []extkit.DirectoryEntry{{
					ID:          id,
					Kind:        extkit.KindTheme,
					Name:        "Test",
					Version:     "1.0.0",
					Products:    []string{"any"},
					DownloadURL: srv.URL + "/pkg.neopkg",
					SHA256:      sumHex,
				}},
			}
			idxRaw, _ := json.Marshal(idx)
			sig, _ := extkit.SignDirectoryIndex(idxRaw, "third-party-1", priv, time.Now().UTC())
			env, _ := json.Marshal(extkit.DirectoryEnvelope{IndexJSON: idxRaw, Signature: sig})
			return env
		}

		servedPkg = builtinSigned
		servedIdx = makeDirEnv("org.neopbx.theme.slate-cyan", hex.EncodeToString(builtinSignedHash[:]))
		if a := owner.do("POST", "/api/themes/install-directory", map[string]any{"directory_id": dirID, "package_id": "org.neopbx.theme.slate-cyan"}); a.status != 403 || a.code() != "theme_builtin_replace_forbidden" {
			t.Fatalf("directory builtin replace: %d %s", a.status, a.raw)
		}

		servedPkg = reservedSigned
		servedIdx = makeDirEnv("org.neopbx.theme.spoofed", hex.EncodeToString(reservedSignedHash[:]))
		if a := owner.do("POST", "/api/themes/install-directory", map[string]any{"directory_id": dirID, "package_id": "org.neopbx.theme.spoofed"}); a.status != 403 || a.code() != "theme_official_prefix_reserved" {
			t.Fatalf("directory third-party org.neopbx.*: %d %s", a.status, a.raw)
		}

		// 3. Exact package ID "org.neopbx" is also reserved for official packages.
		exactReservedRaw, _ := repackThemeWith(t, builtinRaw, map[string][]byte{
			"manifest.json": []byte(strings.ReplaceAll(string(builtinB.ManifestRaw), "org.neopbx.theme.slate-cyan", "org.neopbx")),
		})
		if a := owner.uploadMultipart("/api/themes/upload", "file", "exact-reserved.neopkg", exactReservedRaw, map[string]string{"allow_unsigned": "true"}); a.status != 403 || a.code() != "theme_official_prefix_reserved" {
			t.Fatalf("upload exact org.neopbx: %d %s", a.status, a.raw)
		}

		// 4. Adding and deleting directories require a signed-in owner session, never an owner API token.
		tokBody := owner.do("POST", "/api/tokens", map[string]any{
			"name":        "owner-dir-token",
			"permissions": []string{"theme.manage"},
		}).want(t, 201, "create owner token").data()
		ownerTok := s.client("192.0.2.89")
		ownerTok.bearer = tokBody["token"].(string)
		if a := ownerTok.do("POST", "/api/packages/directories", map[string]any{
			"name":       "Token Dir",
			"url":        "https://extensions.example.com/token-index.json",
			"key_id":     "third-party-1",
			"public_key": pubB64,
		}); a.status != 403 {
			t.Fatalf("owner token should not add directory, got %d %s", a.status, a.raw)
		}
		if a := ownerTok.do("DELETE", "/api/packages/directories/"+dirID, nil); a.status != 403 {
			t.Fatalf("owner token should not delete directory, got %d %s", a.status, a.raw)
		}
		owner.do("DELETE", "/api/packages/directories/"+dirID, nil).want(t, 200, "owner session deletes directory")
	})
}

func TestThemeAppliedToOutgoingMailAndWidgetConfig(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		t.Cleanup(func() { brandmail.SetProvider(nil) })
		lc := newLiveChat(t, db)
		owner := lc.owner
		owner.stepUp(ownerPassword)

		dept1 := defaultDepartment(t, owner)
		dept2 := owner.do("POST", "/api/departments", map[string]any{"name": "Sales"}).want(t, 201, "dept2").data()["id"].(string)
		_, key1 := lc.widget(t, map[string]any{"name": "Support Chat", "department_id": dept1})
		_, key2 := lc.widget(t, map[string]any{"name": "Sales Chat", "department_id": dept2})
		visitor := lc.visitor("192.0.2.61")

		// Built-in theme keeps NeoPBX email defaults and omits widget theme.
		_, defHTML, err := brandmail.Render(brandmail.Content{Heading: "Hi", Button: "Open", URL: "https://pbx.example/"})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(defHTML, "#1b62cf") || strings.Contains(defHTML, "ZgotmplZ") {
			t.Fatalf("unexpected default email HTML")
		}
		defCfg := visitor.plain("GET", "/widget/v1/w/"+key1+"/config", nil).want(t, 200, "default widget config").data()
		if _, has := defCfg["theme"]; has {
			t.Fatalf("expected theme omitted on built-in theme, got %+v", defCfg["theme"])
		}

		// Department override applies only to widgets in that department.
		themesList := owner.do("GET", "/api/themes", nil).want(t, 200, "list themes").items()
		demoID := themesList[0].(map[string]any)["id"].(string)
		owner.do("PUT", "/api/departments/"+dept1+"/theme", map[string]any{"theme_package_id": demoID}).want(t, 200, "dept1 override")

		w1Dept := visitor.plain("GET", "/widget/v1/w/"+key1+"/config", nil).want(t, 200, "dept1 widget config").data()
		w2Dept := visitor.plain("GET", "/widget/v1/w/"+key2+"/config", nil).want(t, 200, "dept2 widget config").data()
		th1, ok := w1Dept["theme"].(map[string]any)
		if !ok || th1["accent"] != "#006a9c" || th1["surface_dark"] != "#181d21" {
			t.Fatalf("expected Slate Cyan theme on dept1 widget, got %+v", w1Dept["theme"])
		}
		if _, has := w2Dept["theme"]; has {
			t.Fatalf("expected dept2 widget to keep default theme, got %+v", w2Dept["theme"])
		}

		// Server-wide activation applies to outgoing email, its inline logo, and all widgets.
		owner.do("POST", "/api/themes/"+demoID+"/activate", nil).want(t, 200, "activate")
		_, pkgHTML, err := brandmail.Render(brandmail.Content{Heading: "Hi", Button: "Open", URL: "https://pbx.example/"})
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"#006a9c", "#38bdf8", "#181d21"} {
			if !strings.Contains(pkgHTML, want) {
				t.Fatalf("expected %s in themed email HTML", want)
			}
		}
		logo := brandmail.CurrentLogo()
		if logo.ContentID != brandmail.LogoCID || bytes.Equal(logo.Data, brandmail.Logo().Data) {
			t.Fatalf("expected active theme mail logo PNG instead of default NeoPBX logo")
		}
		w2Active := visitor.plain("GET", "/widget/v1/w/"+key2+"/config", nil).want(t, 200, "dept2 active widget config").data()
		if th2, ok := w2Active["theme"].(map[string]any); !ok || th2["accent"] != "#006a9c" {
			t.Fatalf("expected Slate Cyan theme on dept2 widget after activation, got %+v", w2Active["theme"])
		}

		// Reset restores built-in email defaults and omits widget theme again.
		owner.do("POST", "/api/themes/reset", nil).want(t, 200, "reset")
		_, resetHTML, err := brandmail.Render(brandmail.Content{Heading: "Hi", Button: "Open", URL: "https://pbx.example/"})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(resetHTML, "#1b62cf") {
			t.Fatalf("expected default email colour restored after reset")
		}
	})
}
