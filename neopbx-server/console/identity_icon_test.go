package console

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

func TestProviderIconRoutes(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		id := addProvider(t, owner, idp(t, s), nil)
		settings := "/api/settings/oidc/providers/" + id
		public := "/api/auth/oidc/" + id + "/icon"
		anon := s.client("192.0.2.39")
		ready := func(path string) map[string]any {
			return owner.do("GET", path, nil).want(t, 200, "provider").data()
		}
		if v := ready(settings); v["icon_set"] != false || v["icon_url"] != "" {
			t.Fatalf("provider without icon: %v", v)
		}
		plainOwner := s.login("olivia", ownerPassword, "192.0.2.40")
		readOnly := s.client("192.0.2.41")
		readOnly.bearer = owner.do("POST", "/api/tokens", map[string]any{
			"name": "Icon reader", "permissions": []string{"integration.view"},
		}).want(t, 201, "reader token").data()["token"].(string)
		svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script type="text/plain">example</script></svg>`)
		for _, method := range []string{"PUT", "DELETE"} {
			var body any
			if method == "PUT" {
				body = svg
			}
			anon.do(method, settings+"/icon", body).want(t, 401, "signed out")
			readOnly.do(method, settings+"/icon", body).want(t, 403, "read-only token")
			if a := plainOwner.do(method, settings+"/icon", body); a.status != 403 || a.code() != "step_up_required" {
				t.Fatalf("%s without step-up: %d %s", method, a.status, a.raw)
			}
		}
		anon.do("GET", settings+"/icon", nil).want(t, 401, "private preview")
		for _, tc := range []struct {
			body   []byte
			status int
			code   string
		}{
			{[]byte(`<!DOCTYPE svg><svg xmlns="http://www.w3.org/2000/svg"/>`), 400, "icon_invalid"},
			{[]byte(`<svg xmlns="http://www.w3.org/2000/svg"><title>&unknown;</title></svg>`), 400, "icon_invalid"},
			{[]byte("GIF89a"), 400, "icon_invalid"},
			{make([]byte, (128<<10)+1), 413, "icon_too_large"},
		} {
			a := owner.do("PUT", settings+"/icon", tc.body).want(t, tc.status, tc.code)
			if a.code() != tc.code {
				t.Errorf("error code: %s, want %s", a.code(), tc.code)
			}
		}
		owner.headers["Content-Type"] = "application/json"
		owner.do("PUT", settings+"/icon", svg).want(t, 200, "upload SVG")
		v := ready(settings)
		previewURL, _ := v["icon_url"].(string)
		if v["icon_set"] != true || !strings.HasPrefix(previewURL, settings+"/icon?v=") {
			t.Fatalf("icon metadata: %v", v)
		}
		opts := anon.do("GET", "/api/auth/sign-in-options", nil).want(t, 200, "sign-in options").data()
		publicURL, _ := opts["providers"].([]any)[0].(map[string]any)["icon_url"].(string)
		if !strings.HasPrefix(publicURL, public+"?v=") || strings.Split(publicURL, "?")[1] != strings.Split(previewURL, "?")[1] {
			t.Fatalf("public icon URL: %q, preview: %q", publicURL, previewURL)
		}
		checkImage := func(got answer, body []byte, kind, name string) {
			t.Helper()
			got.want(t, 200, "get icon")
			for key, want := range map[string]string{
				"Content-Type":            kind,
				"X-Content-Type-Options":  "nosniff",
				"Content-Security-Policy": "default-src 'none'; style-src 'unsafe-inline'; sandbox",
				"Content-Disposition":     `inline; filename="` + name + `"`,
			} {
				if got.header.Get(key) != want {
					t.Errorf("%s: %q, want %q", key, got.header.Get(key), want)
				}
			}
			if !bytes.Equal(got.raw, body) {
				t.Errorf("icon bytes: %q, want %q", got.raw, body)
			}
		}
		preview := readOnly.do("GET", previewURL, nil)
		checkImage(preview, svg, "image/svg+xml", "provider-icon.svg")
		served := anon.do("GET", publicURL, nil)
		checkImage(served, svg, "image/svg+xml", "provider-icon.svg")
		if preview.header.Get("Cache-Control") != "no-store" || !strings.Contains(served.header.Get("Cache-Control"), "immutable") {
			t.Errorf("cache headers: preview %q, public %q", preview.header.Get("Cache-Control"), served.header.Get("Cache-Control"))
		}
		owner.headers["Content-Type"] = "image/svg+xml"
		owner.headers["Content-Disposition"] = `attachment; filename="renamed.svg"`
		var pngFile bytes.Buffer
		if err := png.Encode(&pngFile, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
			t.Fatal(err)
		}
		png := pngFile.Bytes()
		owner.do("PUT", settings+"/icon", png).want(t, 200, "upload mislabeled PNG")
		delete(owner.headers, "Content-Type")
		delete(owner.headers, "Content-Disposition")
		checkImage(owner.do("GET", settings+"/icon", nil), png, "image/png", "provider-icon.png")
		anon.do("GET", publicURL, nil).want(t, 404, "old version")
		owner.do("PATCH", settings, map[string]any{"enabled": false}).want(t, 200, "disable")
		disabled := anon.do("GET", public, nil).want(t, 404, "disabled")
		missing := anon.do("GET", "/api/auth/oidc/999999999/icon", nil).want(t, 404, "unknown")
		if !bytes.Equal(disabled.raw, missing.raw) || disabled.code() != "icon_not_found" {
			t.Fatalf("disabled: %s, unknown: %s", disabled.raw, missing.raw)
		}
		checkImage(owner.do("GET", settings+"/icon", nil), png, "image/png", "provider-icon.png")
		owner.do("DELETE", settings+"/icon", nil).want(t, 200, "remove icon")
		if v := ready(settings); v["icon_set"] != false || v["icon_url"] != "" {
			t.Fatalf("provider after removing icon: %v", v)
		}
		owner.do("GET", settings+"/icon", nil).want(t, 404, "removed icon")
		webp := binary.LittleEndian.AppendUint32([]byte("RIFF"), 22)
		webp = binary.LittleEndian.AppendUint32(append(webp, "WEBPVP8L"...), 10)
		webp = append(webp, 0x2f, 0, 0, 0, 0, 0, 0, 0, 0, 0)
		owner.do("PUT", settings+"/icon", webp).want(t, 200, "upload WebP")
		checkImage(owner.do("GET", settings+"/icon", nil), webp, "image/webp", "provider-icon.webp")
		owner.do("DELETE", settings, nil).want(t, 200, "remove provider")
		owner.do("GET", settings+"/icon", nil).want(t, 404, "removed provider")
		for action, want := range map[string]int{"oidc_provider.icon_set": 3, "oidc_provider.icon_removed": 1} {
			var n int
			err := db.QueryRow(context.Background(), `SELECT COUNT(*) FROM audit_log
				WHERE action = ? AND target_type = 'oidc_provider' AND target_id = ? AND details = '{}'`, action, id).Scan(&n)
			if err != nil || n != want {
				t.Errorf("audit entries for %s: %d, want %d (%v)", action, n, want, err)
			}
		}
	})
}
