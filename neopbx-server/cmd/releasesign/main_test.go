package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/neo-stk/neopbx/neopbx-server/updater"
)

func signedRelease(t *testing.T) (dir, pub string) {
	t.Helper()
	keys := t.TempDir()
	var out, errOut bytes.Buffer
	if code := run([]string{"keygen", "-out", keys}, os.Getenv, &out, &errOut); code != 0 {
		t.Fatalf("keygen: %s", errOut.String())
	}
	priv, err := os.ReadFile(filepath.Join(keys, "release-signing-key.pem"))
	if err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(filepath.Join(keys, "release-signing-key.pem")); info.Mode().Perm() != 0o600 {
		t.Errorf("the signing key is %v", info.Mode().Perm())
	}
	dir = t.TempDir()
	for name, body := range map[string]string{"neopbx-server-linux-amd64": "amd64 binary", "neopbx-server-linux-arm64": "arm64 binary", "compose.yml": "services: {}\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	env := func(k string) string {
		if k == "RELEASE_SIGNING_KEY" {
			return string(priv)
		}
		return ""
	}
	if code := run([]string{"sign", "-dir", dir, "-version", "1.4.0", "-commit", "abcdef0"}, env, &out, &errOut); code != 0 {
		t.Fatalf("sign: %s", errOut.String())
	}
	return dir, filepath.Join(keys, "release-key.pub")
}

func TestSignWritesAManifestAndSumsTheServerAndInstallersAccept(t *testing.T) {
	dir, pub := signedRelease(t)
	var out, errOut bytes.Buffer
	if code := run([]string{"verify", "-dir", dir, "-key", pub}, os.Getenv, &out, &errOut); code != 0 {
		t.Fatalf("verify: %s", errOut.String())
	}
	data, _ := os.ReadFile(filepath.Join(dir, updater.ManifestName))
	m, err := updater.ParseManifest(data)
	if err != nil || len(m.Files) != 2 || m.Version != "1.4.0" {
		t.Fatalf("manifest %+v, %v", m, err)
	}
	sums, _ := os.ReadFile(filepath.Join(dir, updater.SumsName))
	if !strings.Contains(string(sums), "  compose.yml\n") {
		t.Errorf("SHA256SUMS lacks the other files: %s", sums)
	}
	// A changed file fails the check
	if err := os.WriteFile(filepath.Join(dir, "compose.yml"), []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := run([]string{"verify", "-dir", dir, "-key", pub}, os.Getenv, &out, &errOut); code == 0 {
		t.Fatal("verify passed a changed file")
	}
}

// The installers check SHA256SUMS.sig with openssl, so the signature
// must be what openssl's ed25519 verify takes.
func TestOpenSSLAcceptsTheSumsSignature(t *testing.T) {
	if _, err := exec.LookPath("openssl"); err != nil {
		t.Skip("no openssl")
	}
	dir, pub := signedRelease(t)
	cmd := exec.Command("openssl", "pkeyutl", "-verify", "-pubin", "-inkey", pub, "-rawin",
		"-in", filepath.Join(dir, updater.SumsName), "-sigfile", filepath.Join(dir, updater.SumsSigName))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("openssl: %v: %s", err, out)
	}
	if err := os.WriteFile(filepath.Join(dir, updater.SumsName), []byte("changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd = exec.Command("openssl", "pkeyutl", "-verify", "-pubin", "-inkey", pub, "-rawin",
		"-in", filepath.Join(dir, updater.SumsName), "-sigfile", filepath.Join(dir, updater.SumsSigName))
	if err := cmd.Run(); err == nil {
		t.Fatal("openssl accepted a changed SHA256SUMS")
	}
}

func TestSignRefusesWithoutAKey(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"sign", "-dir", t.TempDir(), "-version", "1.0.0"}, func(string) string { return "" }, &out, &errOut); code == 0 {
		t.Fatal("signed without a key")
	}
	if !strings.Contains(errOut.String(), "never published unsigned") {
		t.Errorf("message: %s", errOut.String())
	}
}
