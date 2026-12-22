package updater_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/updater"
	"github.com/neodeskapp/neopbx/neopbx-server/updater/updatertest"
)

func managerScript(version string) []byte {
	return []byte("#!/bin/bash\nset -e\nVERSION=\"" + version + "\"\n")
}

// addManager attaches neopbx.sh and the signed SHA256SUMS to a release.
func addManager(src *updatertest.Server, version string, manifest, script []byte) {
	sum := func(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }
	sums := updater.Sums(map[string]string{updater.ManifestName: sum(manifest), updater.ManagerName: sum(script)})
	src.AddAsset(version, updater.ManagerName, script)
	src.AddAsset(version, updater.SumsName, sums)
	src.AddAsset(version, updater.SumsSigName, ed25519.Sign(src.Key, sums))
}

// nativeInstall is /opt/neopbx in a scratch folder: a binary and the
// manager script of managerVersion.
func nativeInstall(t *testing.T, manager string) (exe, script string) {
	t.Helper()
	opt := t.TempDir()
	exe, script = filepath.Join(opt, "bin", "neopbx-server"), filepath.Join(opt, "neopbx.sh")
	if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(script, managerScript(manager), 0o755); err != nil {
		t.Fatal(err)
	}
	return exe, script
}

func TestAnUpdatedServerAsksForItsReleasesManagerScript(t *testing.T) {
	src := updatertest.New(t)
	for _, c := range []struct {
		kind, version, manager string
		asks                   bool
	}{
		{updater.KindNative, "1.0.1", "1.0.0", true},
		{updater.KindNative, "1.0.1", "1.0.1", false},
		{updater.KindNative, "1.0.0", "1.0.1", false},
		{updater.KindNative, "1.0.2-dev.3", "1.0.0", false},
		{updater.KindAppliance, "1.0.1", "1.0.0", false},
	} {
		exe, _ := nativeInstall(t, c.manager)
		data := t.TempDir()
		s := updater.New(updater.Options{Source: src.Source(), Kind: c.kind, DataDir: data, Version: c.version,
			Exe: func() (string, error) { return exe, nil }})
		have, err := s.RequestManager()
		if err != nil || (have != "") != c.asks {
			t.Errorf("%+v: asked over %q, %v", c, have, err)
		}
		req, err := updater.ReadRequest(data)
		if (err == nil) != c.asks || c.asks && req.Action != updater.ActionManager {
			t.Errorf("%+v: request %+v, %v", c, req, err)
		}
	}
}

// The server's own request never stands in the way of an admin's.
func TestAnAdminsRequestReplacesTheOneForTheManagerScript(t *testing.T) {
	src := updatertest.New(t)
	src.Add("1.2.0", "", false, updatertest.Script("1.2.0", "", 0))
	exe, _ := nativeInstall(t, "1.0.0")
	data := t.TempDir()
	s := updater.New(updater.Options{Source: src.Source(), Kind: updater.KindNative, DataDir: data, Version: "1.0.1",
		Exe: func() (string, error) { return exe, nil }})
	if _, err := s.RequestManager(); err != nil {
		t.Fatal(err)
	}
	if st := s.Status(); st.State != updater.StateIdle || st.Requested != "" {
		t.Errorf("the page shows the server's own request: %+v", st)
	}
	if _, err := s.Install(context.Background(), "ada"); err != nil {
		t.Fatal(err)
	}
	if req, err := updater.ReadRequest(data); err != nil || req.Version != "1.2.0" || req.Action != "" {
		t.Errorf("request %+v, %v", req, err)
	}
}

func TestTheManagerScriptIsReplacedOnlyByTheReleasesSignedCopy(t *testing.T) {
	const version = "1.0.1"
	good := managerScript(version)
	for name, c := range map[string]struct {
		breaks func(*updatertest.Server)
		want   error
	}{
		"signed": {func(*updatertest.Server) {}, nil},
		"changed script": {func(s *updatertest.Server) {
			s.Replace(version, updater.ManagerName, append([]byte("# more\n"), good...))
		}, updater.ErrBadManifest},
		"changed sums": {func(s *updatertest.Server) {
			s.Replace(version, updater.SumsName, []byte{})
		}, updater.ErrBadSignature},
		"sums of another release": {func(s *updatertest.Server) {
			old := managerScript("0.9.0")
			sum := sha256.Sum256(old)
			sums := updater.Sums(map[string]string{updater.ManagerName: hex.EncodeToString(sum[:]), updater.ManifestName: hex.EncodeToString(sum[:])})
			s.Replace(version, updater.ManagerName, old)
			s.Replace(version, updater.SumsName, sums)
			s.Replace(version, updater.SumsSigName, ed25519.Sign(s.Key, sums))
		}, updater.ErrBadManifest},
		// Signed sums and their script count only with this release's own
		// manifest among them, whatever version the script names
		"sums without the release's manifest": {func(s *updatertest.Server) {
			other := append([]byte(nil), good...)
			other = append(other, "# more\n"...)
			sum := sha256.Sum256(other)
			sums := updater.Sums(map[string]string{updater.ManagerName: hex.EncodeToString(sum[:]), updater.ManifestName: hex.EncodeToString(sum[:])})
			s.Replace(version, updater.ManagerName, other)
			s.Replace(version, updater.SumsName, sums)
			s.Replace(version, updater.SumsSigName, ed25519.Sign(s.Key, sums))
		}, updater.ErrBadManifest},
	} {
		t.Run(name, func(t *testing.T) {
			src := updatertest.New(t)
			addManager(src, version, src.Add(version, "", false, []byte("binary")), good)
			c.breaks(src)
			exe, script := nativeInstall(t, "1.0.0")
			err := updater.Apply{Source: src.Source(), Binary: exe, Version: version}.RenewManager(context.Background())
			if !errors.Is(err, c.want) {
				t.Fatalf("got %v, want %v", err, c.want)
			}
			want := good
			if c.want != nil {
				want = managerScript("1.0.0")
			}
			got, err := os.ReadFile(script)
			if err != nil || !bytes.Equal(got, want) {
				t.Errorf("the script is %q, %v", got, err)
			}
			if info, err := os.Stat(script); err != nil || info.Mode().Perm() != 0o755 {
				t.Errorf("mode %v, %v", info.Mode(), err)
			}
			if left, _ := os.ReadDir(filepath.Dir(script)); len(left) != 2 {
				t.Errorf("files left behind: %v", left)
			}
		})
	}
}
