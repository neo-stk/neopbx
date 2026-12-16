package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// The administrator's raised update step takes a package only when the
// list it came with is signed with the release key, is for the desktop app
// and that version, and names the package with its size and SHA-256
// (P155).
func TestCheckUpdateTakesOnlyThePackageTheSignedListNames(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	_, other, _ := ed25519.GenerateKey(nil)
	pkg := []byte("the msi of 1.1.0")
	sum := sha256.Sum256(pkg)
	write := func(t *testing.T, list map[string]any, key ed25519.PrivateKey, body []byte) string {
		dir := t.TempDir()
		manifest, _ := json.Marshal(list)
		for name, b := range map[string][]byte{
			"manifest.json":                        manifest,
			"manifest.json.sig":                    ed25519.Sign(key, manifest),
			"neopbx-desktop-1.1.0-windows-x64.msi": body,
		} {
			if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}
	list := func(product, version string) map[string]any {
		return map[string]any{"schema_version": 1, "product": product, "version": version, "prerelease": false,
			"files": []map[string]any{{"name": "neopbx-desktop-1.1.0-windows-x64.msi", "os": "windows", "arch": "x64",
				"size_bytes": len(pkg), "sha256": hex.EncodeToString(sum[:])}}}
	}
	const name = "neopbx-desktop-1.1.0-windows-x64.msi"
	keys := []ed25519.PublicKey{pub}
	if err := checkUpdate(write(t, list("neopbx-desktop", "1.1.0"), priv, pkg), name, "1.1.0", keys); err != nil {
		t.Fatalf("the signed package: %v", err)
	}
	for _, c := range []struct {
		why  string
		dir  string
		name string
		ver  string
	}{
		{"another key", write(t, list("neopbx-desktop", "1.1.0"), other, pkg), name, "1.1.0"},
		{"another product", write(t, list("neopbx-server", "1.1.0"), priv, pkg), name, "1.1.0"},
		{"another version", write(t, list("neopbx-desktop", "1.0.9"), priv, pkg), name, "1.1.0"},
		{"a changed package", write(t, list("neopbx-desktop", "1.1.0"), priv, []byte("the msi of 1.1.1")), name, "1.1.0"},
		{"a longer package", write(t, list("neopbx-desktop", "1.1.0"), priv, append(append([]byte{}, pkg...), 'x')), name, "1.1.0"},
		{"a name the list does not have", write(t, list("neopbx-desktop", "1.1.0"), priv, pkg), "other.msi", "1.1.0"},
		{"a path", write(t, list("neopbx-desktop", "1.1.0"), priv, pkg), `..\` + name, "1.1.0"},
	} {
		if err := checkUpdate(c.dir, c.name, c.ver, keys); err == nil {
			t.Errorf("%s: taken", c.why)
		}
	}
}

// The program's copy of the release key is the server's, and it reads.
func TestTheReleaseKeyIsTheServers(t *testing.T) {
	server, err := os.ReadFile(filepath.Join("..", "..", "updater", "release-key.pub"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(server, releaseKeyPEM) {
		t.Fatal("copy neopbx-server/updater/release-key.pub into cmd/neopbx-fax-printer/release-key.pub")
	}
	if len(releaseKeys(releaseKeyPEM)) == 0 {
		t.Fatal("the release key does not read")
	}
}
