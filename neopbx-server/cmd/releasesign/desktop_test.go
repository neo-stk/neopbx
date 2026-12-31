package main

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/updater"
)

// The package scripts' names (apps/mobile/tool/package_*.sh) with the
// system and processor the desktop app's updater matches them by.
var desktopTestPackages = map[string][2]string{
	"neopbx-desktop-1.2.0-windows-x64.exe":       {"windows", "x64"},
	"neopbx-desktop-1.2.0-windows-x64.msi":       {"windows", "x64"},
	"neopbx-desktop-1.2.0-windows-arm64.exe":     {"windows", "arm64"},
	"neopbx-desktop-1.2.0-windows-arm64.msi":     {"windows", "arm64"},
	"neopbx-desktop-1.2.0-linux-amd64.deb":       {"linux", "amd64"},
	"neopbx-desktop-1.2.0-linux-x86_64.rpm":      {"linux", "x86_64"},
	"neopbx-desktop-1.2.0-macos-universal.dmg":   {"macos", "universal"},
	"neopbx-desktop-1.2.0-linux-x86_64.AppImage": {"linux", "x86_64"},
}

const testCommit = "0123456789abcdef0123456789abcdef01234567"

// desktopRelease signs a desktop release of [desktopPackages] and returns its
// folder, the public key and the private key's environment.
func desktopRelease(t *testing.T, extra ...string) (dir, pub string, env func(string) string, code int, errText string) {
	t.Helper()
	keys := t.TempDir()
	var out, errOut bytes.Buffer
	if c := run([]string{"keygen", "-out", keys}, os.Getenv, &out, &errOut); c != 0 {
		t.Fatalf("keygen: %s", errOut.String())
	}
	priv, err := os.ReadFile(filepath.Join(keys, "release-signing-key.pem"))
	if err != nil {
		t.Fatal(err)
	}
	env = func(k string) string {
		if k == "RELEASE_SIGNING_KEY" {
			return string(priv)
		}
		return ""
	}
	dir = t.TempDir()
	for name := range desktopTestPackages {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("package "+name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range extra {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("other"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	errOut.Reset()
	code = run([]string{"desktop", "-dir", dir, "-version", "1.2.0", "-commit", testCommit, "-prerelease"}, env, &out, &errOut)
	return dir, filepath.Join(keys, "release-key.pub"), env, code, errOut.String()
}

func verifyDesktop(dir, pub, version string) (int, string) {
	var out, errOut bytes.Buffer
	code := run([]string{"desktop-verify", "-dir", dir, "-key", pub, "-version", version}, os.Getenv, &out, &errOut)
	return code, errOut.String()
}

// The manifest has what the desktop app's updater reads: the product, schema
// 1, the version, prerelease, and per package its name, system, processor,
// size and sum (desktop_updater.dart, _parseManifest).
func TestDesktopWritesTheManifestTheAppsUpdaterReads(t *testing.T) {
	dir, pub, _, code, errText := desktopRelease(t)
	if code != 0 {
		t.Fatalf("desktop: %s", errText)
	}
	if code, errText := verifyDesktop(dir, pub, "1.2.0"); code != 0 {
		t.Fatalf("desktop-verify: %s", errText)
	}
	data, err := os.ReadFile(filepath.Join(dir, updater.ManifestName))
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Product       string `json:"product"`
		SchemaVersion int    `json:"schema_version"`
		Version       string `json:"version"`
		Prerelease    *bool  `json:"prerelease"`
		Files         []map[string]any
	}
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	if m.Product != "neopbx-desktop" || m.SchemaVersion != 1 || m.Version != "1.2.0" || m.Prerelease == nil || !*m.Prerelease {
		t.Fatalf("manifest %s", data)
	}
	if len(m.Files) != len(desktopTestPackages) {
		t.Fatalf("%d files, want %d: %s", len(m.Files), len(desktopTestPackages), data)
	}
	for _, f := range m.Files {
		want := desktopTestPackages[f["name"].(string)]
		if f["os"] != want[0] || f["arch"] != want[1] {
			t.Errorf("%v: want %v", f, want)
		}
		if size, ok := f["size_bytes"].(float64); !ok || size <= 0 {
			t.Errorf("%v: no size", f)
		}
		if sum, ok := f["sha256"].(string); !ok || len(sum) != 64 {
			t.Errorf("%v: no sum", f)
		}
	}
}

func TestDesktopVerifyRefusesWhatTheUpdaterWouldRefuse(t *testing.T) {
	dir, pub, _, code, errText := desktopRelease(t)
	if code != 0 {
		t.Fatalf("desktop: %s", errText)
	}
	if code, _ := verifyDesktop(dir, pub, "1.2.1"); code == 0 {
		t.Error("verify took another version")
	}
	_, otherPub, _, _, _ := desktopRelease(t)
	if code, _ := verifyDesktop(dir, otherPub, "1.2.0"); code == 0 {
		t.Error("verify took the signature of another key")
	}
	if err := os.WriteFile(filepath.Join(dir, "neopbx-desktop-1.2.0-windows-x64.exe"), []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _ := verifyDesktop(dir, pub, "1.2.0"); code == 0 {
		t.Error("verify took a changed package")
	}
}

func TestDesktopRefusesOtherFilesAndAMissingKey(t *testing.T) {
	if _, _, _, code, errText := desktopRelease(t, "notes.txt"); code == 0 || !strings.Contains(errText, "no package") {
		t.Errorf("a stray file was signed: %d %s", code, errText)
	}
	if _, _, _, code, _ := desktopRelease(t, "neopbx-desktop-1.1.0-windows-x64.exe"); code == 0 {
		t.Error("a package of another version was signed")
	}
	var out, errOut bytes.Buffer
	if code := run([]string{"desktop", "-dir", t.TempDir(), "-version", "1.2.0"}, func(string) string { return "" }, &out, &errOut); code == 0 ||
		!strings.Contains(errOut.String(), "never published unsigned") {
		t.Errorf("signed without a key: %s", errOut.String())
	}
}

// The full set from one list: a missing package, a kind the system has no package of, and a name with
// something after its kind are refused, and desktop-names prints the set the workflow checks against.
func TestDesktopNeedsTheFullSetOfKnownPackages(t *testing.T) {
	dir, _, env, code, errText := desktopRelease(t)
	if code != 0 {
		t.Fatalf("desktop: %s", errText)
	}
	if err := os.Remove(filepath.Join(dir, "neopbx-desktop-1.2.0-windows-x64.msi")); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if code := run([]string{"desktop", "-dir", dir, "-version", "1.2.0", "-commit", testCommit}, env, &out, &errOut); code == 0 ||
		!strings.Contains(errOut.String(), "neopbx-desktop-1.2.0-windows-x64.msi") {
		t.Errorf("signed without the MSI: %d %s", code, errOut.String())
	}
	// macOS is built, not shipped yet: its disk image is no package of the release
	for _, extra := range []string{"neopbx-desktop-1.2.0-linux-amd64.exe", "neopbx-desktop-1.2.0-windows-x64.exe.sig", "neopbx-desktop-1.2.0-macos-x64.dmg"} {
		if _, _, _, code, _ := desktopRelease(t, extra); code == 0 {
			t.Errorf("%s was signed", extra)
		}
	}
	out.Reset()
	if code := run([]string{"desktop-names", "-version", "1.2.0", "-os", "linux"}, os.Getenv, &out, &errOut); code != 0 ||
		out.String() != "neopbx-desktop-1.2.0-linux-amd64.deb\nneopbx-desktop-1.2.0-linux-x86_64.AppImage\nneopbx-desktop-1.2.0-linux-x86_64.rpm\n" {
		t.Errorf("desktop-names -os linux: %d %q", code, out.String())
	}
	out.Reset()
	if code := run([]string{"desktop-names", "-version", "1.2.0"}, os.Getenv, &out, &errOut); code != 0 ||
		strings.Count(out.String(), "\n") != len(desktopTestPackages) {
		t.Errorf("desktop-names: %d %q", code, out.String())
	}
	// What the macOS build job makes is still named, for its check
	out.Reset()
	if code := run([]string{"desktop-names", "-version", "1.2.0", "-os", "macos"}, os.Getenv, &out, &errOut); code != 0 ||
		out.String() != "neopbx-desktop-1.2.0-macos-universal.dmg\n" {
		t.Errorf("desktop-names -os macos: %d %q", code, out.String())
	}
}

// Only plain files are signed: a link or a folder with a package's name is refused.
func TestDesktopRefusesLinksAndFolders(t *testing.T) {
	_, _, env, code, errText := desktopRelease(t)
	if code != 0 {
		t.Fatalf("desktop: %s", errText)
	}
	for _, kind := range []string{"link", "folder"} {
		dir := t.TempDir()
		for name := range desktopTestPackages {
			if err := os.WriteFile(filepath.Join(dir, name), []byte("package "+name), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		msi := filepath.Join(dir, "neopbx-desktop-1.2.0-windows-x64.msi")
		if err := os.Remove(msi); err != nil {
			t.Fatal(err)
		}
		if kind == "link" {
			target := filepath.Join(t.TempDir(), "elsewhere.msi")
			if err := os.WriteFile(target, []byte("elsewhere"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, msi); err != nil {
				t.Fatal(err)
			}
		} else if err := os.Mkdir(msi, 0o755); err != nil {
			t.Fatal(err)
		}
		var out, errOut bytes.Buffer
		if code := run([]string{"desktop", "-dir", dir, "-version", "1.2.0", "-commit", testCommit}, env, &out, &errOut); code == 0 {
			t.Errorf("a %s was signed", kind)
		}
	}
}

// A manifest whose entry gives another system than its name is refused, even when it is signed.
func TestDesktopVerifyRefusesASystemOtherThanTheName(t *testing.T) {
	dir, pub, env, code, errText := desktopRelease(t)
	if code != 0 {
		t.Fatalf("desktop: %s", errText)
	}
	data, err := os.ReadFile(filepath.Join(dir, updater.ManifestName))
	if err != nil {
		t.Fatal(err)
	}
	var m updater.Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	for i := range m.Files {
		if strings.Contains(m.Files[i].Name, "-windows-") {
			m.Files[i].OS = "macos"
		}
	}
	data, err = json.MarshalIndent(m, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	key, err := updater.ParsePrivateKey([]byte(env("RELEASE_SIGNING_KEY")))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, updater.ManifestName), data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, updater.ManifestSigName), ed25519.Sign(key, data), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, errText := verifyDesktop(dir, pub, "1.2.0"); code == 0 || !strings.Contains(errText, "system or processor") {
		t.Errorf("verify took a Windows package named as macOS: %d %s", code, errText)
	}
}

// The commit is a full SHA: an empty or short one is refused.
func TestDesktopNeedsTheFullCommit(t *testing.T) {
	_, _, env, code, errText := desktopRelease(t)
	if code != 0 {
		t.Fatalf("desktop: %s", errText)
	}
	for _, commit := range []string{"", "abcdef0", strings.ToUpper(testCommit)} {
		var out, errOut bytes.Buffer
		if code := run([]string{"desktop", "-dir", t.TempDir(), "-version", "1.2.0", "-commit", commit}, env, &out, &errOut); code == 0 ||
			!strings.Contains(errOut.String(), "40 hex") {
			t.Errorf("commit %q: %d %s", commit, code, errOut.String())
		}
	}
}
