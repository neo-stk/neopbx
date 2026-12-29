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
		if !strings.Contains(css, "[data-theme-protected]:not([hidden])") {
			t.Fatalf("%s: missing protected safety trailer", name)
		}
		if strings.Contains(strings.ToLower(string(b.ManifestRaw)), "3cx") || strings.Contains(strings.ToLower(css), "3cx") {
			t.Fatalf("%s: contains forbidden vendor name", name)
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
		// Check file-by-file for clearer error message.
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

func TestCSSSanitizerRejectsDangerousConstructs(t *testing.T) {
	cases := []struct {
		name string
		css  string
	}{
		{"import", `@import "https://evil.example/a.css";`},
		{"font-face", `@font-face { font-family: X; src: url("x.woff2"); }`},
		{"url-bg", `.rail { background: url("https://evil.example/x.png"); }`},
		{"url-relative", `.rail { background: url("assets/bg.png"); }`},
		{"url-data", `.rail { background: url(data:image/png;base64,AAAA); }`},
		{"backslash-escape", `.rail { background: \75 rl(https://evil.example/x); }`},
		{"attr-value-keylog", `input[value^="a"] { background: #fff; }`},
		{"attr-arbitrary", `div[data-secret="x"] { color: red; }`},
		{"input-selector", `input { color: red; }`},
		{"textarea-selector", `textarea { color: red; }`},
		{"select-selector", `select { color: red; }`},
		{"form-selector", `form { color: red; }`},
		{"has-pseudo", `.card:has(.x) { color: red; }`},
		{"position-fixed", `.rail { position: fixed; }`},
		{"z-index", `.rail { z-index: 9999; }`},
		{"display-none", `.rail { display: none; }`},
		{"visibility-hidden", `.rail { visibility: hidden; }`},
		{"opacity", `.rail { opacity: 0; }`},
		{"pointer-events", `.rail { pointer-events: none; }`},
		{"content-inject", `.rail { content: "fake"; }`},
		{"important", `.rail { color: #fff !important; }`},
		{"expression", `.rail { color: expression(alert(1)); }`},
		{"attr-func", `.rail { color: attr(data-x); }`},
		{"universal", `* { color: red; }`},
		{"protect-emergency", `.emergency-banner { color: #000; }`},
		{"protect-viewing-as", `.viewing-as { color: #000; }`},
		{"protect-impersonate", `.impersonation { color: #000; }`},
		{"protect-recording", `.recording-note { color: #000; }`},
		{"protect-step-up", `.step-up { color: #000; }`},
		{"protect-dialog", `.dialog { color: #000; }`},
		{"protect-a11y", `.a11y-panel { color: #000; }`},
		{"protect-theme-reset", `.theme-reset { color: #000; }`},
		{"protect-hangup", `.hangup { color: #000; }`},
		{"protect-custom-layer", `:root { --layer-dialog: 0; }`},
		{"zero-font-size", `.rail { font-size: 0px; }`},
		{"html-delimiter", `.rail { color: #fff; } </style><script>alert(1)</script>`},
		{"media-evil", `@media (min-color: 1) { .rail { color: #fff; } }`},
		{"before-pseudo", `.rail::before { color: #fff; }`},
		{"unclosed-comment", `/* oops .rail { color: #fff; }`},
	}
	for _, tc := range cases {
		if out, err := SanitizeThemeCSS(tc.css); err == nil {
			t.Errorf("%s: expected rejection, got %q", tc.name, out)
		}
	}

	okCSS := `
		/* safe theme rule */
		.rail .rail-item[aria-current="true"] {
			background-color: #0077a8;
			border-radius: 5px;
		}
		@media (prefers-contrast: more) {
			.topbar .search-trigger {
				outline: 2px solid #ffffff;
			}
		}
	`
	out, err := SanitizeThemeCSS(okCSS)
	if err != nil {
		t.Fatalf("expected valid CSS to pass, got %v", err)
	}
	if !strings.Contains(out, "[aria-current='true']") || !strings.Contains(out, "@media (prefers-contrast: more)") {
		t.Fatalf("unexpected sanitized output: %s", out)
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

	// Unknown key fails.
	otherRes, err := VerifyBundleRaw(signedZip, nil)
	if err != nil || otherRes.Verified || otherRes.Reason != "unknown_key" {
		t.Fatalf("unknown key: res=%+v err=%v", otherRes, err)
	}

	// Tampering any file breaks verification.
	tampered := tamperZipEntry(t, signedZip, "styles/theme.css", []byte(".rail { color: #123456; }\n"))
	badRes, err := VerifyBundleRaw(tampered, keys)
	if err != nil || badRes.Verified || badRes.Reason != "digest_mismatch" {
		t.Fatalf("tampered: res=%+v err=%v", badRes, err)
	}

	// Directory index signing & verification.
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
	// HTTP blocked by default.
	_, err = FetchPackage(t.Context(), "http://example.com/theme.neopkg", FetchOptions{})
	if !errors.Is(err, ssrfguard.ErrURL) {
		t.Fatalf("expected ssrfguard.ErrURL, got %v", err)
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
