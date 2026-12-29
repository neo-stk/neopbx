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
	dupManifest := `{
		"schema_version": 1,
		"id": "org.example.dup",
		"id": "org.example.other",
		"kind": "theme",
		"name": "Dup",
		"version": "1.0.0",
		"products": ["any"]
	}`
	if _, err := ParseManifest([]byte(dupManifest)); err == nil {
		t.Fatal("expected duplicate top-level key in manifest to fail")
	}
	dupNested := `{
		"schema_version": 1,
		"id": "org.example.dup",
		"kind": "theme",
		"name": "Dup",
		"version": "1.0.0",
		"products": ["any"],
		"theme": { "default_mode": "light", "default_mode": "dark" }
	}`
	if _, err := ParseManifest([]byte(dupNested)); err == nil {
		t.Fatal("expected duplicate nested key in manifest to fail")
	}
	dupSig := `{"algorithm":"ed25519","key_id":"k1","key_id":"k2","files":{},"signature":"AAAA","signed_at":"2026-01-01T00:00:00Z"}`
	if _, err := ParseSignature([]byte(dupSig)); err == nil {
		t.Fatal("expected duplicate key in signature to fail")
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
