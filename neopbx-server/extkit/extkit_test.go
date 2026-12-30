package extkit

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/branding"
	"github.com/neodeskapp/neopbx/neopbx-server/console/ssrfguard"
)

func TestExampleAndBuiltinThemesValidateAndMatch(t *testing.T) {
	for _, name := range []string{"slate-cyan", "minimal"} {
		dir := filepath.Join("..", "..", "examples", "themes", name)
		raw, err := PackDir(dir)
		if err != nil {
			t.Fatalf("%s: PackDir: %v", name, err)
		}
		b, err := OpenZip(raw)
		if err != nil {
			t.Fatalf("%s: OpenZip: %v", name, err)
		}
		if b.Manifest.Kind != KindTheme {
			t.Fatalf("%s: got kind %q", name, b.Manifest.Kind)
		}
		if problems := branding.CheckBoth(b.Manifest.Theme.Palettes()); len(problems) > 0 {
			t.Fatalf("%s: contrast problems: %v", name, problems)
		}
		css := RenderCSS(*b.Manifest.Theme, func(rel string) string { return "/themes/1/assets/" + rel }, b.SanitizedCSS, true)
		if strings.Contains(css, "[data-theme-protected]") {
			t.Fatalf("%s: rendered theme stylesheet should stay separate from guard stylesheet", name)
		}
	}

	b, raw, err := SlateCyanBundle()
	if err != nil {
		t.Fatalf("SlateCyanBundle: %v", err)
	}
	if b.Manifest.ID != "org.neopbx.theme.slate-cyan" {
		t.Fatalf("unexpected builtin id %q", b.Manifest.ID)
	}
	exDir := filepath.Join("..", "..", "examples", "themes", "slate-cyan")
	exRaw, err := PackDir(exDir)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(raw, exRaw) {
		err = filepath.WalkDir(exDir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			rel, _ := filepath.Rel(exDir, p)
			want, _ := os.ReadFile(p)
			got, _ := fs.ReadFile(builtinSlateCyanFS, filepath.ToSlash(filepath.Join("builtin/slate-cyan", rel)))
			if !bytes.Equal(want, got) {
				t.Errorf("builtin/slate-cyan/%s differs from examples/themes/slate-cyan/%s", rel, rel)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Fatal("embedded Slate Cyan archive differs from examples/themes/slate-cyan")
	}
}

func TestPolicyBlocksImmutablePermissionsAndFlagsSensitive(t *testing.T) {
	for _, blocked := range []string{
		"emergency.override",
		"emergency.dial",
		"secret.read",
		"secrets.export",
		"audit.write",
		"audit.delete",
		"auth.bypass",
		"account.impersonate",
		"role.edit",
		"role.assign",
		"security.firewall",
		"security.addresses",
		"sip.raw",
		"asterisk.raw",
		"server.ssh",
		"backup.restore",
		"token.manage",
		"plugin.manage",
	} {
		_, _, err := ValidatePluginPermissions([]string{blocked})
		if !errors.Is(err, ErrPermissionBlocked) {
			t.Errorf("permission %q: got err %v, want ErrPermissionBlocked", blocked, err)
		}
	}
	if _, _, err := ValidatePluginPermissions([]string{"madeup.perm"}); !errors.Is(err, ErrPermissionUnknown) {
		t.Errorf("unknown perm: got %v, want ErrPermissionUnknown", err)
	}
	std, sens, err := ValidatePluginPermissions([]string{"call.view", "storage.kv", "call.dial", "recording.view", "call.view"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(std, ",") != "call.view,storage.kv" {
		t.Errorf("standard=%v", std)
	}
	if strings.Join(sens, ",") != "call.dial,recording.view" {
		t.Errorf("sensitive=%v", sens)
	}
	if !RequiresStepUp(sens) || RequiresStepUp(std) {
		t.Error("RequiresStepUp mismatch")
	}
}

func TestSignVerifyAndTamperDetection(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	b, raw, err := SlateCyanBundle()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	sig, err := SignBundle(b, "publisher-1", priv, now)
	if err != nil {
		t.Fatal(err)
	}
	signedZip, err := WithSignature(raw, sig)
	if err != nil {
		t.Fatal(err)
	}
	keys := []TrustedKey{{KeyID: "publisher-1", Name: "NeoPBX", PublicKey: pub}}
	res, err := VerifyBundleRaw(signedZip, keys)
	if err != nil || !res.Signed || !res.Verified || res.SignerName != "NeoPBX" {
		t.Fatalf("verify signed: res=%+v err=%v", res, err)
	}

	otherRes, err := VerifyBundleRaw(signedZip, nil)
	if err != nil || otherRes.Verified || otherRes.Reason != "unknown_key" {
		t.Fatalf("unknown key: res=%+v err=%v", otherRes, err)
	}

	tampered := tamperZipEntry(t, signedZip, "styles/theme.css", []byte(".rail { color: #123456; }\n"))
	badRes, err := VerifyBundleRaw(tampered, keys)
	if err != nil || badRes.Verified || badRes.Reason != "digest_mismatch" {
		t.Fatalf("tampered: res=%+v err=%v", badRes, err)
	}

	idx := DirectoryIndex{
		SchemaVersion: SchemaVersion,
		Name:          "Test Directory",
		UpdatedAt:     now.Format(time.RFC3339),
		Packages: []DirectoryEntry{{
			ID:          "org.neopbx.theme.slate-cyan",
			Kind:        KindTheme,
			Name:        "Slate Cyan",
			Version:     "1.0.0",
			Products:    []string{"any"},
			DownloadURL: "https://directory.example/slate-cyan.neopkg",
			SHA256:      hex.EncodeToString(sha256Sum(signedZip)),
		}},
	}
	idxRaw, _ := json.Marshal(idx)
	dirSig, err := SignDirectoryIndex(idxRaw, "publisher-1", priv, now)
	if err != nil {
		t.Fatal(err)
	}
	if vr := VerifyDirectoryIndex(idxRaw, dirSig, keys); !vr.Verified {
		t.Fatalf("directory verify failed: %+v", vr)
	}
	if vr := VerifyDirectoryIndex(append(idxRaw, ' '), dirSig, keys); vr.Verified {
		t.Fatal("tampered directory index verified")
	}
}

func TestCompareSemver(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.0.0", "1.0.0", 0},
		{"1.0.1", "1.0.0", 1},
		{"1.0.0", "1.1.0", -1},
		{"2.0.0", "1.9.9", 1},
		{"1.0.0-alpha", "1.0.0", -1},
		{"1.0.0-alpha.2", "1.0.0-alpha.1", 1},
		{"1.0.0-alpha.1", "1.0.0-beta", -1},
		{"1.0.0+build.1", "1.0.0+build.2", 0},
		{"1.10.0", "1.2.0", 1},
	}
	for _, tc := range cases {
		if got := CompareSemver(tc.a, tc.b); got != tc.want {
			t.Errorf("CompareSemver(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestDuplicateJSONKeysRejected(t *testing.T) {
	b, _, err := SlateCyanBundle()
	if err != nil {
		t.Fatal(err)
	}
	// Baseline valid manifest parses cleanly.
	if _, err := ParseManifest(b.ManifestRaw); err != nil {
		t.Fatalf("baseline manifest failed: %v", err)
	}
	injectAfterOpen := func(raw []byte, pair string) []byte {
		i := bytes.IndexByte(raw, '{')
		if i < 0 {
			t.Fatal("missing opening brace")
		}
		out := make([]byte, 0, len(raw)+len(pair)+2)
		out = append(out, raw[:i+1]...)
		out = append(out, pair...)
		out = append(out, ',')
		out = append(out, raw[i+1:]...)
		return out
	}
	for _, tc := range []struct {
		name string
		raw  []byte
	}{
		{"manifest-exact-name", injectAfterOpen(b.ManifestRaw, `"name": "Slate Cyan"`)},
		{"manifest-case-name", injectAfterOpen(b.ManifestRaw, `"Name": "Slate Cyan"`)},
		{"manifest-nested-exact", bytes.Replace(b.ManifestRaw, []byte(`"default_mode": "light",`), []byte(`"default_mode": "light", "default_mode": "light",`), 1)},
		{"manifest-nested-case", bytes.Replace(b.ManifestRaw, []byte(`"bgPrimary": "#ffffff",`), []byte(`"bgPrimary": "#ffffff", "bgprimary": "#ffffff",`), 1)},
	} {
		_, err := ParseManifest(tc.raw)
		if err == nil || !strings.Contains(err.Error(), "duplicate JSON key") {
			t.Errorf("%s: expected duplicate JSON key error, got %v", tc.name, err)
		}
	}

	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	sig, err := SignBundle(b, "publisher-1", priv, now)
	if err != nil {
		t.Fatal(err)
	}
	sigRaw, err := json.Marshal(sig)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParseSignature(sigRaw); err != nil {
		t.Fatalf("baseline signature failed: %v", err)
	}
	for _, tc := range []struct {
		name string
		raw  []byte
	}{
		{"sig-exact-key-id", injectAfterOpen(sigRaw, `"key_id":"publisher-1"`)},
		{"sig-case-key-id", injectAfterOpen(sigRaw, `"Key_ID":"publisher-1"`)},
	} {
		_, err := ParseSignature(tc.raw)
		if err == nil || !strings.Contains(err.Error(), "duplicate JSON key") {
			t.Errorf("%s: expected duplicate JSON key error, got %v", tc.name, err)
		}
	}

	idx := DirectoryIndex{
		SchemaVersion: SchemaVersion,
		Name:          "Test Directory",
		UpdatedAt:     now.Format(time.RFC3339),
		Packages: []DirectoryEntry{{
			ID:          "org.neopbx.theme.slate-cyan",
			Kind:        KindTheme,
			Name:        "Slate Cyan",
			Version:     "1.0.0",
			Products:    []string{"any"},
			DownloadURL: "https://directory.example/slate-cyan.neopkg",
			SHA256:      strings.Repeat("a", 64),
		}},
	}
	idxRaw, err := json.Marshal(idx)
	if err != nil {
		t.Fatal(err)
	}
	if err := checkNoDuplicateJSONKeys(idxRaw); err != nil {
		t.Fatalf("baseline directory index failed: %v", err)
	}
	for _, tc := range []struct {
		name string
		raw  []byte
	}{
		{"dir-exact-name", injectAfterOpen(idxRaw, `"name":"Test Directory"`)},
		{"dir-case-name", injectAfterOpen(idxRaw, `"NAME":"Test Directory"`)},
	} {
		err := checkNoDuplicateJSONKeys(tc.raw)
		if err == nil || !strings.Contains(err.Error(), "duplicate JSON key") {
			t.Errorf("%s: expected duplicate JSON key error, got %v", tc.name, err)
		}
	}
}

func TestExtendedContrastChecksRejected(t *testing.T) {
	b, _, err := SlateCyanBundle()
	if err != nil {
		t.Fatal(err)
	}
	cloneTheme := func() ThemeSpec {
		raw, err := json.Marshal(b.Manifest.Theme)
		if err != nil {
			t.Fatal(err)
		}
		var cp ThemeSpec
		if err := json.Unmarshal(raw, &cp); err != nil {
			t.Fatal(err)
		}
		return cp
	}

	cases := []struct {
		name string
		edit func(*ThemeSpec)
	}{
		{"login-box-bg-low-contrast", func(s *ThemeSpec) { s.Login.Light.BoxBg = "#202020" }},
		{"login-backdrop-low-contrast", func(s *ThemeSpec) { s.Login.Light.Backdrop = "#1e2328" }},
		{"login-backdrop-no-box-low-contrast", func(s *ThemeSpec) {
			s.Login.Light.BoxBg = ""
			s.Login.Light.Backdrop = "#777777"
		}},
		{"caller-ink-2", func(s *ThemeSpec) { s.Caller.Light.Ink2 = "#d0d0d0" }},
		{"caller-ink-3", func(s *ThemeSpec) { s.Caller.Light.Ink3 = "#d0d0d0" }},
		{"caller-lime-ink", func(s *ThemeSpec) { s.Caller.Light.LimeInk = "#b0e0b0" }},
		{"caller-red-ink", func(s *ThemeSpec) { s.Caller.Light.RedInk = "#f0b0b0" }},
		{"caller-amber", func(s *ThemeSpec) { s.Caller.Light.Amber = "#f0d090" }},
		{"caller-focus", func(s *ThemeSpec) { s.Caller.Light.Focus = "#efefef" }},
		{"caller-line-strong", func(s *ThemeSpec) { s.Caller.Light.LineStrong = "#d6dde4" }},
		{"caller-line-invisible", func(s *ThemeSpec) { s.Caller.Light.Line = "#fefefe" }},
		{"caller-partial-bg-only", func(s *ThemeSpec) {
			s.Caller.Light = CallerTokens{Bg: "#111111"}
		}},
		{"series-low-contrast", func(s *ThemeSpec) { s.Tokens.Light.Series = &[3]string{"#eeeeee", "#b85c1b", "#147a74"} }},
		{"chrome-rail-active-bar", func(s *ThemeSpec) { s.Tokens.Light.Chrome.RailActiveBar = "#2b3238" }},
		{"chrome-search-line", func(s *ThemeSpec) { s.Tokens.Light.Chrome.SearchLine = s.Tokens.Light.Chrome.SearchBg }},
		{"chrome-topbar-line", func(s *ThemeSpec) { s.Tokens.Light.Chrome.TopbarLine = s.Tokens.Light.Chrome.TopbarBg }},
		{"chrome-single-sided-rail-bg", func(s *ThemeSpec) {
			s.Tokens.Light.Chrome.RailBg = "#111111"
			s.Tokens.Light.Chrome.RailText = ""
		}},
	}
	for _, tc := range cases {
		spec := cloneTheme()
		tc.edit(&spec)
		if err := spec.Validate(nil); err == nil {
			t.Errorf("%s: expected contrast validation error", tc.name)
		}
	}
}

func TestReadZipFilesRejects200Entries(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for i := 0; i < 200; i++ {
		w, err := zw.Create(fmt.Sprintf("assets/f%03d.txt", i))
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte("x"))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	raw := buf.Bytes()
	if _, err := OpenZip(raw); err == nil {
		t.Fatal("OpenZip accepted 200-entry archive")
	}
	if _, err := VerifyBundleRaw(raw, nil); err == nil {
		t.Fatal("VerifyBundleRaw accepted 200-entry archive")
	}
}

func TestOpenZipRejectsZipSlip(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("../evil.txt")
	_, _ = w.Write([]byte("nope"))
	_ = zw.Close()
	if _, err := OpenZip(buf.Bytes()); err == nil {
		t.Fatal("expected zip-slip archive to fail")
	}
}

func TestFetchPackageBlocksPrivateAddresses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("secret"))
	}))
	defer srv.Close()
	_, err := FetchPackage(t.Context(), srv.URL, FetchOptions{AllowHTTP: true})
	if !errors.Is(err, ssrfguard.ErrBlocked) {
		t.Fatalf("expected ssrfguard.ErrBlocked, got %v", err)
	}
	_, err = FetchPackage(t.Context(), "http://example.com/theme.neopkg", FetchOptions{})
	if !errors.Is(err, ssrfguard.ErrURL) {
		t.Fatalf("expected ssrfguard.ErrURL, got %v", err)
	}
}

func TestCallerLayoutValidation(t *testing.T) {
	b, _, err := SlateCyanBundle()
	if err != nil {
		t.Fatal(err)
	}
	for _, okLayout := range []string{"", "quiet", "operator"} {
		spec := *b.Manifest.Theme
		cp := *spec.Caller
		cp.Layout = okLayout
		spec.Caller = &cp
		if err := spec.Validate(nil); err != nil {
			t.Errorf("caller.layout %q rejected: %v", okLayout, err)
		}
	}
	spec := *b.Manifest.Theme
	cp := *spec.Caller
	cp.Layout = "fullscreen"
	spec.Caller = &cp
	if err := spec.Validate(nil); err == nil {
		t.Fatal("expected unsupported caller.layout to be rejected")
	}
}

func TestMailAndWidgetTokenContrastRejected(t *testing.T) {
	b, _, err := SlateCyanBundle()
	if err != nil {
		t.Fatalf("SlateCyanBundle: %v", err)
	}
	pals := b.Manifest.Theme.Palettes()

	// Every single colour field in mail.light tested alone against the merged
	// light palette, plus paired violations.
	badMailLight := []struct {
		name string
		tok  MailTokens
	}{
		{"page_bg alone", MailTokens{PageBg: "#111111"}},
		{"ink alone", MailTokens{Ink: "#e0e0e0"}},
		{"muted alone", MailTokens{Muted: "#d0d0d0"}},
		{"rule alone", MailTokens{Rule: "#fcfcfc"}},
		{"accent alone low vs page_bg", MailTokens{Accent: "#d0e8f5"}},
		{"accent alone low vs button_text", MailTokens{Accent: "#7e7e7e"}},
		{"button_text alone", MailTokens{ButtonText: "#005a86"}},
		{"paired ink on page_bg", MailTokens{PageBg: "#ffffff", Ink: "#cccccc"}},
		{"paired muted on page_bg", MailTokens{PageBg: "#ffffff", Muted: "#d0d0d0"}},
		{"paired button_text on accent", MailTokens{Accent: "#ffeb3b", ButtonText: "#ffffff"}},
	}
	for _, tc := range badMailLight {
		if err := tc.tok.validate("mail.light", pals.Light); err == nil {
			t.Errorf("mail.light %s: expected contrast error", tc.name)
		}
	}

	// Every single colour field in mail.dark tested alone against the merged
	// dark palette.
	badMailDark := []struct {
		name string
		tok  MailTokens
	}{
		{"page_bg alone", MailTokens{PageBg: "#f5f5f5"}},
		{"ink alone", MailTokens{Ink: "#22282d"}},
		{"muted alone", MailTokens{Muted: "#2b3238"}},
		{"rule alone", MailTokens{Rule: "#1a2024"}},
		{"accent alone low vs page_bg", MailTokens{Accent: "#1f2a33"}},
		{"accent alone low vs button_text", MailTokens{Accent: "#7e7e7e"}},
		{"button_text alone", MailTokens{ButtonText: "#55c8fa"}},
	}
	for _, tc := range badMailDark {
		if err := tc.tok.validate("mail.dark", pals.Dark); err == nil {
			t.Errorf("mail.dark %s: expected contrast error", tc.name)
		}
	}

	okMailLight := MailTokens{
		PageBg: "#ffffff", Ink: "#171c20", Muted: "#46525c", Rule: "#d8dfe5",
		Accent: "#006a9c", ButtonText: "#ffffff", Font: "'IBM Plex Sans', sans-serif", Radius: "4px",
	}
	if err := okMailLight.validate("mail.light", pals.Light); err != nil {
		t.Fatalf("valid mail.light tokens rejected: %v", err)
	}
	okMailDark := MailTokens{
		PageBg: "#181d21", Ink: "#e8edf1", Muted: "#a2b0bb", Rule: "#303840",
		Accent: "#38bdf8", ButtonText: "#0f172a", Font: "'IBM Plex Sans', sans-serif", Radius: "4px",
	}
	if err := okMailDark.validate("mail.dark", pals.Dark); err != nil {
		t.Fatalf("valid mail.dark tokens rejected: %v", err)
	}

	// Every single colour field in widget tested alone against the merged
	// light/dark palettes, plus paired violations.
	badWidget := []struct {
		name string
		tok  WidgetTokens
	}{
		{"accent alone", WidgetTokens{Accent: "#d0e8f5"}},
		{"surface_light alone", WidgetTokens{SurfaceLight: "#111111"}},
		{"surface_dark alone", WidgetTokens{SurfaceDark: "#f5f5f5"}},
		{"text_light alone", WidgetTokens{TextLight: "#e0e0e0"}},
		{"text_dark alone", WidgetTokens{TextDark: "#22282d"}},
		{"paired light", WidgetTokens{SurfaceLight: "#ffffff", TextLight: "#c8c8c8"}},
		{"paired dark", WidgetTokens{SurfaceDark: "#181d21", TextDark: "#2d353d"}},
	}
	for _, tc := range badWidget {
		if err := tc.tok.validate(pals); err == nil {
			t.Errorf("widget %s: expected contrast error", tc.name)
		}
	}
	okWidget := WidgetTokens{
		Accent: "#006a9c", SurfaceLight: "#ffffff", SurfaceDark: "#181d21",
		TextLight: "#171c20", TextDark: "#e8edf1", Radius: "4px",
	}
	if err := okWidget.validate(pals); err != nil {
		t.Fatalf("valid widget tokens rejected: %v", err)
	}
}

func tamperZipEntry(t *testing.T, raw []byte, name string, data []byte) []byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		var b bytes.Buffer
		_, _ = b.ReadFrom(rc)
		_ = rc.Close()
		w, err := zw.Create(f.Name)
		if err != nil {
			t.Fatal(err)
		}
		if f.Name == name {
			_, _ = w.Write(data)
		} else {
			_, _ = w.Write(b.Bytes())
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func sha256Sum(b []byte) []byte {
	s := sha256.Sum256(b)
	return s[:]
}

func TestOfficialKeysAndDualUIFrameTokens(t *testing.T) {
	keys := OfficialTrustedKeys()
	if len(keys) == 0 || !keys[0].Official || keys[0].KeyID != OfficialKeyID {
		t.Fatalf("unexpected OfficialTrustedKeys: %+v", keys)
	}
	if !IsBuiltinPackageID("org.neopbx.theme.slate-cyan") || IsBuiltinPackageID("org.example.theme.custom") {
		t.Fatalf("IsBuiltinPackageID mismatch")
	}
	if !IsOfficialPackageID("org.neopbx.plugin.foo") || IsOfficialPackageID("org.example.plugin.foo") {
		t.Fatalf("IsOfficialPackageID mismatch")
	}

	b, raw, err := SlateCyanBundle()
	if err != nil {
		t.Fatal(err)
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sig, err := SignBundle(b, "pub-1", priv, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	signed, err := WithSignature(raw, sig)
	if err != nil {
		t.Fatal(err)
	}
	// Non-official key verifies with Official=false; Official=true key sets Official=true.
	vrNonOff, err := VerifyBundleRaw(signed, []TrustedKey{{KeyID: "pub-1", Name: "Third Party", PublicKey: pub, Official: false}})
	if err != nil || !vrNonOff.Verified || vrNonOff.Official {
		t.Fatalf("non-official verify = %+v err=%v", vrNonOff, err)
	}
	vrOff, err := VerifyBundleRaw(signed, []TrustedKey{{KeyID: "pub-1", Name: "NeoPBX", PublicKey: pub, Official: true}})
	if err != nil || !vrOff.Verified || !vrOff.Official {
		t.Fatalf("official verify = %+v err=%v", vrOff, err)
	}

	// RenderCSS and GuardCSS emit both --np-* and --ui-* for frame tokens.
	css := RenderCSS(*b.Manifest.Theme, nil, "", false)
	guard := GuardCSS(b.Manifest.Theme.Palettes())
	for _, token := range []string{"bg", "raised", "fill", "hover", "pressed", "ink", "ink-2", "ink-3", "line", "line-strong", "red-ink", "amber"} {
		if !strings.Contains(css, "--np-"+token+":") || !strings.Contains(css, "--ui-"+token+":") {
			t.Errorf("RenderCSS missing dual token for %s", token)
		}
		if !strings.Contains(guard, "--np-"+token+":") || !strings.Contains(guard, "--ui-"+token+":") {
			t.Errorf("GuardCSS missing dual token for %s", token)
		}
	}
	if !strings.Contains(guard, "--np-inverse:") || !strings.Contains(guard, "--ui-inverse:") {
		t.Errorf("GuardCSS missing dual inverse token")
	}
	if !strings.Contains(css, "--np-font-text:") || !strings.Contains(css, "--ui-font-text:") {
		t.Errorf("RenderCSS missing dual font-text token")
	}
	// Package custom CSS must still reject --ui-* variables.
	if _, err := SanitizeThemeCSS(":root { --ui-bg: #000000; }"); err == nil {
		t.Errorf("SanitizeThemeCSS must reject --ui-bg")
	}
}
