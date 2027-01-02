package updater_test

import (
	"context"
	"crypto/ed25519"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/updater"
	"github.com/neodeskapp/neopbx/neopbx-server/updater/updatertest"
)

func skipWithoutShell(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the test binaries are shell scripts")
	}
}

// installBinary writes a running "binary" (a script) into a folder of
// its own and answers its path.
func installBinary(t *testing.T, version string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "neopbx-server")
	if err := os.WriteFile(path, updatertest.Script(version, "", 0), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestTheEmbeddedKeyFileReads(t *testing.T) {
	data, err := os.ReadFile("release-key.pub")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := updater.ParseKeys(data); err != nil {
		t.Fatalf("release-key.pub: %v", err)
	}
	if len(updater.ReleaseKeys()) == 0 {
		t.Fatal("the server has no release key")
	}
}

func TestKeysRoundTripThroughPEM(t *testing.T) {
	key := updatertest.TestKey()
	pub, err := updater.PublicKeyPEM(key.Public().(ed25519.PublicKey))
	if err != nil {
		t.Fatal(err)
	}
	keys, err := updater.ParseKeys(append([]byte("# a comment\n"), pub...))
	if err != nil || len(keys) != 1 || !keys[0].Equal(key.Public()) {
		t.Fatalf("ParseKeys = %v, %v", keys, err)
	}
	priv, err := updater.PrivateKeyPEM(key)
	if err != nil {
		t.Fatal(err)
	}
	back, err := updater.ParsePrivateKey(priv)
	if err != nil || !back.Equal(key) {
		t.Fatalf("ParsePrivateKey: %v", err)
	}
}

func TestAManifestNeedsAValidSignatureFromAKnownKey(t *testing.T) {
	src := updatertest.New(t)
	data := src.Add("1.2.0", "", false, updatertest.Script("1.2.0", "", 0))
	key := updatertest.TestKey()
	sig := ed25519.Sign(key, data)
	keys := []ed25519.PublicKey{key.Public().(ed25519.PublicKey)}
	if m, err := updater.Verify(data, sig, keys); err != nil || m.Version != "1.2.0" {
		t.Fatalf("Verify = %v, %v", m, err)
	}
	if _, err := updater.Verify(data, sig, nil); !errors.Is(err, updater.ErrNoKey) {
		t.Errorf("without a key: %v, want ErrNoKey", err)
	}
	changed := []byte(strings.Replace(string(data), "1.2.0", "1.2.1", 1))
	if _, err := updater.Verify(changed, sig, keys); !errors.Is(err, updater.ErrBadSignature) {
		t.Errorf("changed manifest: %v, want ErrBadSignature", err)
	}
	_, other, _ := ed25519.GenerateKey(nil)
	if _, err := updater.Verify(data, ed25519.Sign(other, data), keys); !errors.Is(err, updater.ErrBadSignature) {
		t.Errorf("another key's signature: %v, want ErrBadSignature", err)
	}
}

func TestManifestsThatDoNotCheckAreRefused(t *testing.T) {
	for name, text := range map[string]string{
		"unknown field": `{"schema_version":1,"product":"neopbx-server","version":"1.0.0","files":[],"extra":1}`,
		"other product": `{"schema_version":1,"product":"neodesk-server","version":"1.0.0","files":[{"name":"neopbx-server-linux-amd64","os":"linux","arch":"amd64","size_bytes":1,"sha256":"` + strings.Repeat("a", 64) + `"}]}`,
		"no files":      `{"schema_version":1,"product":"neopbx-server","version":"1.0.0","files":[]}`,
		"path in name":  `{"schema_version":1,"product":"neopbx-server","version":"1.0.0","files":[{"name":"../neopbx-server-linux-amd64","os":"linux","arch":"amd64","size_bytes":1,"sha256":"` + strings.Repeat("a", 64) + `"}]}`,
		"bad version":   `{"schema_version":1,"product":"neopbx-server","version":"1.0","files":[{"name":"neopbx-server-linux-amd64","os":"linux","arch":"amd64","size_bytes":1,"sha256":"` + strings.Repeat("a", 64) + `"}]}`,
	} {
		if _, err := updater.ParseManifest([]byte(text)); !errors.Is(err, updater.ErrBadManifest) {
			t.Errorf("%s: %v, want ErrBadManifest", name, err)
		}
	}
}

func TestCompareOrdersVersionsAndPrereleases(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"1.0.0", "1.0.1", -1}, {"1.10.0", "1.9.9", 1}, {"2.0.0", "2.0.0", 0},
		{"2.0.0-rc.1", "2.0.0", -1}, {"2.0.0-rc.2", "2.0.0-rc.1", 1},
		// Pre-releases by SemVer's identifiers: numbers as numbers, a
		// number before a word, the shorter first when the rest is equal
		{"2.0.0-rc.10", "2.0.0-rc.9", 1}, {"2.0.0-rc.1.dev.10", "2.0.0-rc.1.dev.2", 1},
		{"2.0.1-dev.10", "2.0.1-dev.9", 1}, {"2.0.0-rc.1", "2.0.0-rc.1.dev.1", -1},
		{"2.0.0-rc.1.dev.3", "2.0.0-rc.2", -1}, {"2.0.0-1", "2.0.0-alpha", -1},
		{"2.0.0-alpha", "2.0.0-beta", -1}, {"2.0.0-rc.1.dev.2", "2.0.0-rc.1.dev.2", 0},
	} {
		if got, ok := updater.Compare(c.a, c.b); !ok || got != c.want {
			t.Errorf("Compare(%s, %s) = %d, %v; want %d", c.a, c.b, got, ok, c.want)
		}
	}
	if _, ok := updater.Compare("dev", "1.0.0"); ok {
		t.Error("dev compared")
	}
}

func TestNewestPicksTheChannelsNewestSignedRelease(t *testing.T) {
	src := updatertest.New(t)
	src.Add("1.1.0", "", false, updatertest.Script("1.1.0", "", 0))
	src.Add("1.3.0-rc.1", "", true, updatertest.Script("1.3.0-rc.1", "", 0))
	src.Add("1.2.0", "", false, updatertest.Script("1.2.0", "", 0))
	ctx := context.Background()
	rel, err := src.Source().Newest(ctx, updater.ChannelStable, "1.0.0")
	if err != nil || rel == nil || rel.Version != "1.2.0" {
		t.Fatalf("stable: %+v, %v", rel, err)
	}
	rel, err = src.Source().Newest(ctx, updater.ChannelPrerelease, "1.0.0")
	if err != nil || rel == nil || rel.Version != "1.3.0-rc.1" {
		t.Fatalf("prerelease: %+v, %v", rel, err)
	}
	if rel, err := src.Source().Newest(ctx, updater.ChannelStable, "1.2.0"); err != nil || rel != nil {
		t.Fatalf("up to date: %+v, %v", rel, err)
	}
	// A replaced manifest is an error, never "no update"
	src.Replace("1.2.0", updater.ManifestName, []byte(`{"schema_version":1}`))
	if _, err := src.Source().Newest(ctx, updater.ChannelStable, "1.0.0"); !errors.Is(err, updater.ErrBadSignature) {
		t.Fatalf("replaced manifest: %v, want ErrBadSignature", err)
	}
}

// GitHub's API refuses questions at its limits. The downloads of its page have none, and
// what they bring is checked as always.
func TestAReleaseIsFoundWhenTheAPIRefuses(t *testing.T) {
	src := updatertest.New(t)
	src.Add("1.1.0", "", false, updatertest.Script("1.1.0", "", 0))
	src.Add("1.2.0", "", false, updatertest.Script("1.2.0", "", 0))
	src.Add("1.3.0-rc.1", "", true, updatertest.Script("1.3.0-rc.1", "", 0))
	src.RefuseTheAPI()
	ctx := t.Context()
	for _, channel := range []string{updater.ChannelStable, updater.ChannelPrerelease} {
		rel, err := src.Source().Newest(ctx, channel, "1.1.0")
		if err != nil || rel == nil || rel.Version != "1.2.0" || rel.Tag != "v1.2.0" || !strings.HasSuffix(rel.PageURL, "/releases/tag/v1.2.0") {
			t.Fatalf("%s: %+v, %v", channel, rel, err)
		}
		if at, ok := rel.Asset(updatertest.BinaryName()); !ok || !strings.HasSuffix(at, "/releases/download/v1.2.0/"+updatertest.BinaryName()) {
			t.Errorf("the binary is at %q", at)
		}
	}
	if rel, err := src.Source().Newest(ctx, updater.ChannelStable, "1.2.0"); err != nil || rel != nil {
		t.Errorf("up to date: %+v, %v", rel, err)
	}
	// The page names no pre-release, so nobody can say there is none
	if rel, err := src.Source().Newest(ctx, updater.ChannelPrerelease, "1.2.0"); !errors.Is(err, updater.ErrSource) || rel != nil || !strings.Contains(err.Error(), "HTTP 403: API rate limit exceeded") {
		t.Errorf("pre-releases: %+v, %v", rel, err)
	}
	if rel, err := src.Source().Exact(ctx, "1.1.0"); err != nil || rel.Version != "1.1.0" {
		t.Errorf("one version: %+v, %v", rel, err)
	}
	if _, err := src.Source().Exact(ctx, "1.0.0"); !errors.Is(err, updater.ErrSource) {
		t.Errorf("a version there is none of: %v", err)
	}
	src.Replace("1.2.0", updater.ManifestName, []byte(`{"schema_version":1,"version":"1.2.0"}`))
	if _, err := src.Source().Newest(ctx, updater.ChannelStable, "1.1.0"); !errors.Is(err, updater.ErrBadSignature) {
		t.Errorf("a replaced manifest: %v, want ErrBadSignature", err)
	}
}

func TestTheStableChannelTakesWhatTheSignedManifestCallsARelease(t *testing.T) {
	src := updatertest.New(t)
	src.Add("1.2.0", "", false, updatertest.Script("1.2.0", "", 0))
	ctx := context.Background()
	// A candidate GitHub lists as a release is still a pre-release by its name
	src.Add("1.3.0-rc.1", "", true, updatertest.Script("1.3.0-rc.1", "", 0))
	src.List("1.3.0-rc.1", false)
	if rel, err := src.Source().Newest(ctx, updater.ChannelStable, "1.0.0"); err != nil || rel == nil || rel.Version != "1.2.0" {
		t.Fatalf("a candidate listed as a release: %+v, %v", rel, err)
	}
	// A release whose signed manifest says pre-release is not offered as one
	src.Add("1.4.0", "", true, updatertest.Script("1.4.0", "", 0))
	src.List("1.4.0", false)
	if rel, err := src.Source().Newest(ctx, updater.ChannelStable, "1.0.0"); !errors.Is(err, updater.ErrBadManifest) {
		t.Fatalf("signed as a pre-release, listed as a release: %+v, %v", rel, err)
	}
	if rel, err := src.Source().Newest(ctx, updater.ChannelPrerelease, "1.0.0"); err != nil || rel == nil || rel.Version != "1.4.0" {
		t.Fatalf("prerelease channel: %+v, %v", rel, err)
	}
}

func TestDownloadChecksSizeSumAndVersion(t *testing.T) {
	skipWithoutShell(t)
	src := updatertest.New(t)
	src.Add("1.2.0", "abcdef0123", false, updatertest.Script("1.2.0", "abcdef0", 0))
	ctx := context.Background()
	rel, err := src.Source().Exact(ctx, "1.2.0")
	if err != nil {
		t.Fatal(err)
	}
	data := t.TempDir()
	path, err := src.Source().Download(ctx, rel, data, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Fatalf("Download: %v", err)
	}
	if path != filepath.Join(data, "neopbx-server") {
		t.Errorf("path %s", path)
	}
	// Another binary in the release's place
	src.Replace("1.2.0", updatertest.BinaryName(), updatertest.Script("6.6.6", "", 0))
	if _, err := src.Source().Download(ctx, rel, t.TempDir(), runtime.GOOS, runtime.GOARCH); !errors.Is(err, updater.ErrBadBinary) {
		t.Errorf("replaced binary: %v, want ErrBadBinary", err)
	}
	// Bytes of the same size that answer the same version but are not the
	// signed ones: only the SHA-256 tells them apart
	good := updatertest.Script("1.2.0", "abcdef0", 0)
	if !strings.HasSuffix(string(good), "exit 0\n") {
		t.Fatalf("the script changed: %q", good)
	}
	src.Replace("1.2.0", updatertest.BinaryName(), append(good[:len(good)-2:len(good)-2], "1\n"...))
	if _, err := src.Source().Download(ctx, rel, t.TempDir(), runtime.GOOS, runtime.GOARCH); !errors.Is(err, updater.ErrBadBinary) {
		t.Errorf("same size and version, other bytes: %v, want ErrBadBinary", err)
	}
	// The right bytes that name another version
	src2 := updatertest.New(t)
	src2.Add("1.2.0", "", false, updatertest.Script("1.1.9", "", 0))
	rel2, err := src2.Source().Exact(ctx, "1.2.0")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := src2.Source().Download(ctx, rel2, t.TempDir(), runtime.GOOS, runtime.GOARCH); !errors.Is(err, updater.ErrBadBinary) {
		t.Errorf("wrong version inside: %v, want ErrBadBinary", err)
	}
}

func TestInstallSwapsKeepsThePreviousBinaryAndAsksForARestart(t *testing.T) {
	skipWithoutShell(t)
	src := updatertest.New(t)
	src.Add("1.2.0", "", false, updatertest.Script("1.2.0", "", 0))
	exe := installBinary(t, "1.0.0")
	data := t.TempDir()
	restarted := 0
	s := updater.New(updater.Options{Source: src.Source(), Kind: updater.KindBinary, DataDir: data, Version: "1.0.0",
		Exe: func() (string, error) { return exe, nil }, Restart: func() { restarted++ }})
	rel, err := s.Install(context.Background(), "ada")
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	if rel.Version != "1.2.0" || restarted != 1 {
		t.Fatalf("release %s, restarts %d", rel.Version, restarted)
	}
	now, _ := os.ReadFile(exe)
	prev, _ := os.ReadFile(exe + ".prev")
	if !strings.Contains(string(now), "1.2.0") || !strings.Contains(string(prev), "1.0.0") {
		t.Fatalf("binary %q, prev %q", now, prev)
	}
	p, _ := updater.PathsOf(exe)
	m, err := updater.ReadMarker(p)
	if err != nil || m.To != "1.2.0" || m.From != "1.0.0" {
		t.Fatalf("marker %+v, %v", m, err)
	}
	if st := s.Status(); st.State != updater.StateRestarting {
		t.Errorf("state %s", st.State)
	}
	if _, err := os.Stat(filepath.Join(data, "updates", "1.2.0")); err == nil {
		t.Error("the download stays in the data folder")
	}
}

// Whoever left the page while an update downloaded reads on the next visit
// that it failed and why, whichever way the install takes.
func TestAnUpdateThatFailsWhileItDownloadsSaysWhyAfterwards(t *testing.T) {
	skipWithoutShell(t)
	ways := map[string]func(src updater.Source, data, exe string) error{
		"the server itself": func(src updater.Source, data, exe string) error {
			s := updater.New(updater.Options{Source: src, Kind: updater.KindBinary, DataDir: data, Version: "1.0.0",
				Exe: func() (string, error) { return exe, nil }})
			_, err := s.Install(t.Context(), "ada")
			return err
		},
		"the update service": func(src updater.Source, data, exe string) error {
			_, err := updater.Apply{Source: src, DataDir: data, Binary: exe, Version: "1.0.0", GOOS: runtime.GOOS, GOARCH: runtime.GOARCH}.
				Run(t.Context(), updater.ChannelStable, "1.2.0")
			return err
		},
	}
	for name, install := range ways {
		for reason, spoil := range map[string]func(*updatertest.Server){
			updater.ReasonBadRelease: func(src *updatertest.Server) {
				src.Replace("1.2.0", updatertest.BinaryName(), []byte("#!/bin/sh\nexit 1\n"))
			},
			updater.ReasonSourceFailed: func(src *updatertest.Server) { src.Remove("1.2.0", updatertest.BinaryName()) },
		} {
			t.Run(name+", "+reason, func(t *testing.T) {
				src := updatertest.New(t)
				src.Add("1.2.0", "", false, updatertest.Script("1.2.0", "", 0))
				spoil(src)
				data := t.TempDir()
				if err := install(src.Source(), data, installBinary(t, "1.0.0")); err == nil {
					t.Fatal("the update went through")
				}
				res := updater.LastResult(data)
				if res == nil || res.Outcome != updater.OutcomeFailed || res.Reason != reason || res.From != "1.0.0" || res.To != "1.2.0" || res.At.IsZero() || res.Error == "" {
					t.Errorf("result.json %+v, want a failed update with the reason %s", res, reason)
				}
			})
		}
	}
}

// The look for the newest release an install begins with counts like any
// other: when it fails, the page says so on the next visit.
func TestAnInstallThatCannotLookForTheReleaseSaysSoAfterwards(t *testing.T) {
	src := updatertest.New(t)
	source := src.Source()
	src.Close()
	s := updater.New(updater.Options{Source: source, Kind: updater.KindBinary, DataDir: t.TempDir(), Version: "1.0.0"})
	if _, err := s.Install(t.Context(), "ada"); !errors.Is(err, updater.ErrSource) {
		t.Fatalf("Install: %v", err)
	}
	if st := s.Status(); !errors.Is(st.CheckErr, updater.ErrSource) || st.CheckedAt.IsZero() || st.State != updater.StateIdle {
		t.Errorf("status %+v", st)
	}
}

func TestInstallRefusesWithoutAKeyAndOnDocker(t *testing.T) {
	src := updatertest.New(t)
	src.Add("1.2.0", "", false, updatertest.Script("1.2.0", "", 0))
	noKey := src.Source()
	noKey.Keys = nil
	s := updater.New(updater.Options{Source: noKey, Kind: updater.KindBinary, DataDir: t.TempDir(), Version: "1.0.0"})
	if _, err := s.Install(context.Background(), "ada"); !errors.Is(err, updater.ErrNoKey) {
		t.Errorf("no key: %v", err)
	}
	d := updater.New(updater.Options{Source: src.Source(), Kind: updater.KindDocker, DataDir: t.TempDir(), Version: "1.0.0"})
	if _, err := d.Install(context.Background(), "ada"); !errors.Is(err, updater.ErrByManager) {
		t.Errorf("docker: %v", err)
	}
}

func TestANativeInstallWritesARequestOnce(t *testing.T) {
	for _, kind := range []string{updater.KindNative, updater.KindAppliance} {
		t.Run(kind, func(t *testing.T) { testARequestOnce(t, kind) })
	}
}

func TestUpdateRequestsStayInTheirOwnFolder(t *testing.T) {
	for _, linked := range []string{"file", "folder"} {
		t.Run(linked, func(t *testing.T) {
			data, other := t.TempDir(), t.TempDir()
			if err := updater.WriteRequest(other, updater.Request{Version: "1.2.0"}); err != nil {
				t.Fatal(err)
			}
			from, to := updater.UpdatesDir(other), updater.UpdatesDir(data)
			if linked == "file" {
				if err := os.Mkdir(to, 0o700); err != nil {
					t.Fatal(err)
				}
				from, to = updater.RequestPath(other), updater.RequestPath(data)
			}
			if err := os.Symlink(from, to); err != nil {
				t.Fatal(err)
			}
			if _, err := updater.ReadRequest(data); err == nil {
				t.Error("the update service accepted a linked request")
			}
			_ = updater.CancelRequest(data)
			if request, err := updater.ReadRequest(other); err != nil || request.Version != "1.2.0" {
				t.Error("cancelling an update changed another folder")
			}
			if linked == "folder" {
				if err := updater.WriteResult(data, updater.Result{To: "1.2.0"}); err == nil || updater.LastResult(other) != nil {
					t.Error("an update result was written into another folder")
				}
				if err := updater.CancelRequest(other); err != nil {
					t.Fatal(err)
				}
				if err := updater.WriteRequest(data, updater.Request{Version: "1.2.1"}); err == nil {
					t.Error("a new request was written into another folder")
				}
			}
		})
	}
}

// testARequestOnce: an install a root unit carries out (native, the VM
// image) writes the request and leaves the binary alone.
func testARequestOnce(t *testing.T, kind string) {
	src := updatertest.New(t)
	src.Add("1.2.0", "", false, updatertest.Script("1.2.0", "", 0))
	data := t.TempDir()
	exe := installBinary(t, "1.0.0")
	s := updater.New(updater.Options{Source: src.Source(), Kind: kind, DataDir: data, Version: "1.0.0",
		Exe: func() (string, error) { return exe, nil }})
	if _, err := s.Install(context.Background(), "ada"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(exe + ".prev"); err == nil {
		t.Errorf("the server swapped its binary itself")
	}
	r, err := updater.ReadRequest(data)
	if err != nil || r.Version != "1.2.0" || r.By != "ada" {
		t.Fatalf("request %+v, %v", r, err)
	}
	if st := s.Status(); st.State != updater.StateRequested || st.Requested != "1.2.0" {
		t.Errorf("status %+v", st)
	}
	if _, err := s.Install(context.Background(), "ada"); !errors.Is(err, updater.ErrRequestExists) {
		t.Errorf("second install: %v", err)
	}
}

func TestStartupRollsBackAfterThreeFailedStarts(t *testing.T) {
	skipWithoutShell(t)
	src := updatertest.New(t)
	src.Add("1.2.0", "", false, updatertest.Script("1.2.0", "", 0))
	exe := installBinary(t, "1.0.0")
	data := t.TempDir()
	s := updater.New(updater.Options{Source: src.Source(), Kind: updater.KindBinary, DataDir: data, Version: "1.0.0",
		Exe: func() (string, error) { return exe, nil }})
	if _, err := s.Install(context.Background(), "ada"); err != nil {
		t.Fatal(err)
	}
	logf := func(string, ...any) {}
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	for i := 1; i <= updater.MaxStarts; i++ {
		st := updater.StartupCheck(exe, logf, now, nil)
		if st.RolledBack || st.Pending == nil || st.Pending.Starts != i {
			t.Fatalf("start %d: %+v", i, st)
		}
	}
	st := updater.StartupCheck(exe, logf, now, nil)
	if !st.RolledBack {
		t.Fatal("the fourth start did not roll back")
	}
	back, _ := os.ReadFile(exe)
	if !strings.Contains(string(back), "1.0.0") {
		t.Fatalf("binary after the rollback: %q", back)
	}
	if r := updater.LastResult(data); r == nil || r.Outcome != updater.OutcomeRolledBack || r.To != "1.2.0" {
		t.Fatalf("result %+v", r)
	}
	if st := updater.StartupCheck(exe, logf, now, nil); st.Pending != nil || st.RolledBack {
		t.Fatalf("the marker stayed: %+v", st)
	}
}

func TestReadyEndsThePendingUpdate(t *testing.T) {
	skipWithoutShell(t)
	src := updatertest.New(t)
	src.Add("1.2.0", "", false, updatertest.Script("1.2.0", "", 0))
	exe := installBinary(t, "1.0.0")
	data := t.TempDir()
	s := updater.New(updater.Options{Source: src.Source(), Kind: updater.KindBinary, DataDir: data, Version: "1.0.0",
		Exe: func() (string, error) { return exe, nil }})
	if _, err := s.Install(context.Background(), "ada"); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	st := updater.StartupCheck(exe, func(string, ...any) {}, now, nil)
	if m := st.Ready(now); m == nil || m.To != "1.2.0" {
		t.Fatalf("Ready = %+v", m)
	}
	if r := updater.LastResult(data); r == nil || r.Outcome != updater.OutcomeInstalled {
		t.Fatalf("result %+v", r)
	}
	if st := updater.StartupCheck(exe, func(string, ...any) {}, now, nil); st.Pending != nil {
		t.Fatal("the marker stayed after Ready")
	}
}

func TestApplyPutsTheOldBinaryBackWhenTheNewOneDoesNotAnswer(t *testing.T) {
	skipWithoutShell(t)
	src := updatertest.New(t)
	src.Add("1.2.0", "", false, updatertest.Script("1.2.0", "", 0))
	ctx := context.Background()
	for _, answers := range []bool{true, false} {
		exe := installBinary(t, "1.0.0")
		data := t.TempDir()
		restarts := 0
		clock := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
		a := updater.Apply{Source: src.Source(), DataDir: data, Binary: exe, Version: "1.0.0",
			Restart: func(context.Context) error { restarts++; return nil },
			Running: func(context.Context) string {
				if answers {
					return "1.2.0"
				}
				return ""
			},
			Wait: 3 * time.Second,
			Now:  func() time.Time { clock = clock.Add(2 * time.Second); return clock },
			GOOS: runtime.GOOS, GOARCH: runtime.GOARCH}
		res, err := a.Run(ctx, updater.ChannelStable, "")
		body, _ := os.ReadFile(exe)
		if answers {
			if err != nil || res.Outcome != updater.OutcomeInstalled || !strings.Contains(string(body), "1.2.0") || restarts != 1 {
				t.Fatalf("answering: %+v, %v, restarts %d", res, err, restarts)
			}
			continue
		}
		if err == nil || res.Outcome != updater.OutcomeRolledBack || !strings.Contains(string(body), "1.0.0") || restarts != 2 {
			t.Fatalf("silent: %+v, %v, binary %q, restarts %d", res, err, body, restarts)
		}
	}
}

// An update that fails leaves what lay beside the binary before it: the
// version whose database an earlier update kept (#3101).
func TestAFailedUpdateKeepsTheBinaryFromBefore(t *testing.T) {
	skipWithoutShell(t)
	src := updatertest.New(t)
	src.Add("1.2.0", "", false, updatertest.Script("1.2.0", "", 0))
	for _, comes := range []bool{true, false} {
		exe := installBinary(t, "1.1.0")
		if err := os.WriteFile(exe+".prev", updatertest.Script("1.0.0", "", 0), 0o755); err != nil {
			t.Fatal(err)
		}
		_, err := updater.Apply{Source: src.Source(), DataDir: t.TempDir(), Binary: exe, Version: "1.1.0", Wait: time.Second,
			Restart: func(context.Context) error { return nil },
			Running: func(context.Context) string {
				if comes {
					return "1.2.0"
				}
				return ""
			},
			GOOS: runtime.GOOS, GOARCH: runtime.GOARCH}.Run(t.Context(), updater.ChannelStable, "")
		now, _ := os.ReadFile(exe)
		prev, _ := os.ReadFile(exe + ".prev")
		wantNow, wantPrev := "1.1.0", "1.0.0"
		if comes {
			wantNow, wantPrev = "1.2.0", "1.1.0"
		}
		if (err == nil) != comes || !strings.Contains(string(now), wantNow) || !strings.Contains(string(prev), wantPrev) {
			t.Errorf("comes up %v: %v, binary %q beside %q", comes, err, now, prev)
		}
		if _, err := os.Stat(exe + ".older"); err == nil {
			t.Error("the binary before that is left")
		}
	}
}

// The update service of a native install runs as root, and the data
// folder belongs to the server's account: the download must not pass
// through it, and a link the server's account put there is never followed.
func TestApplyKeepsItsFilesOutOfReachOfTheServersAccount(t *testing.T) {
	skipWithoutShell(t)
	src := updatertest.New(t)
	src.Add("1.2.0", "", false, updatertest.Script("1.2.0", "", 0))
	exe := installBinary(t, "1.0.0")
	data := t.TempDir()
	if err := os.MkdirAll(filepath.Join(data, "updates"), 0o750); err != nil {
		t.Fatal(err)
	}
	victim := filepath.Join(t.TempDir(), "victim")
	if err := os.WriteFile(victim, []byte("untouched"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, filepath.Join(data, "updates", "result.json.tmp")); err != nil {
		t.Fatal(err)
	}
	a := updater.Apply{Source: src.Source(), DataDir: data, Binary: exe, Version: "1.0.0",
		Restart: func(context.Context) error { return nil },
		Running: func(context.Context) string { return "1.2.0" },
		GOOS:    runtime.GOOS, GOARCH: runtime.GOARCH}
	if _, err := a.Run(context.Background(), updater.ChannelStable, ""); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if body, _ := os.ReadFile(victim); string(body) != "untouched" {
		t.Errorf("the link in the data folder was followed: %q", body)
	}
	if r := updater.LastResult(data); r == nil || r.Outcome != updater.OutcomeInstalled {
		t.Errorf("result %+v", r)
	}
	entries, _ := os.ReadDir(filepath.Join(data, "updates"))
	for _, e := range entries {
		if e.Name() != "result.json" {
			t.Errorf("the data folder holds %s", e.Name())
		}
	}
	beside, _ := os.ReadDir(filepath.Dir(exe))
	for _, e := range beside {
		if e.Name() != "neopbx-server" && e.Name() != "neopbx-server.prev" {
			t.Errorf("left beside the binary: %s", e.Name())
		}
	}
}

func TestApplyRefusesAnOlderRelease(t *testing.T) {
	src := updatertest.New(t)
	src.Add("1.2.0", "", false, updatertest.Script("1.2.0", "", 0))
	a := updater.Apply{Source: src.Source(), DataDir: t.TempDir(), Binary: installBinary(t, "1.3.0"), Version: "1.3.0"}
	if _, err := a.Run(context.Background(), updater.ChannelStable, "1.2.0"); !errors.Is(err, updater.ErrNotNewer) {
		t.Fatalf("older: %v", err)
	}
}

func TestSumsRoundTrip(t *testing.T) {
	text := updater.Sums(map[string]string{"b": strings.Repeat("b", 64), "a": strings.Repeat("a", 64)})
	if !strings.HasPrefix(string(text), strings.Repeat("a", 64)+"  a\n") {
		t.Fatalf("order: %q", text)
	}
	m, err := updater.ParseSums(text)
	if err != nil || len(m) != 2 || m["b"] != strings.Repeat("b", 64) {
		t.Fatalf("ParseSums = %v, %v", m, err)
	}
	if _, err := updater.ParseSums([]byte("xyz  ../a\n")); err == nil {
		t.Fatal("a bad line read")
	}
}

func TestDockerHelperStatusValidatesFileAndRejectsSymlinksAndOversized(t *testing.T) {
	data := t.TempDir()
	if enabled, prev := updater.DockerHelperStatus(data); enabled || prev != "" {
		t.Fatalf("missing file: %v %q", enabled, prev)
	}
	udir := updater.UpdatesDir(data)
	if err := os.MkdirAll(udir, 0o750); err != nil {
		t.Fatal(err)
	}
	helperPath := filepath.Join(udir, "docker-updater.json")

	// Valid helper file with previous version
	if err := os.WriteFile(helperPath, []byte(`{"enabled":true,"previous_version":"1.0.0"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if enabled, prev := updater.DockerHelperStatus(data); !enabled || prev != "1.0.0" {
		t.Fatalf("valid helper: %v %q", enabled, prev)
	}

	// Invalid previous_version is stripped while keeping enabled=true
	if err := os.WriteFile(helperPath, []byte(`{"enabled":true,"previous_version":"../evil"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if enabled, prev := updater.DockerHelperStatus(data); !enabled || prev != "" {
		t.Fatalf("bad previous_version: %v %q", enabled, prev)
	}

	// Disabled helper
	if err := os.WriteFile(helperPath, []byte(`{"enabled":false,"previous_version":"1.0.0"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if enabled, prev := updater.DockerHelperStatus(data); enabled || prev != "" {
		t.Fatalf("disabled helper: %v %q", enabled, prev)
	}

	// Oversized file (>4096 bytes) is rejected
	oversized := `{"enabled":true,"previous_version":"1.0.0","pad":"` + strings.Repeat("a", 5000) + `"}`
	if err := os.WriteFile(helperPath, []byte(oversized), 0o644); err != nil {
		t.Fatal(err)
	}
	if enabled, prev := updater.DockerHelperStatus(data); enabled || prev != "" {
		t.Fatalf("oversized helper: %v %q", enabled, prev)
	}

	// Symlinked file is rejected
	target := filepath.Join(t.TempDir(), "real.json")
	if err := os.WriteFile(target, []byte(`{"enabled":true,"previous_version":"1.0.0"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(helperPath)
	if err := os.Symlink(target, helperPath); err != nil {
		t.Fatal(err)
	}
	if enabled, prev := updater.DockerHelperStatus(data); enabled || prev != "" {
		t.Fatalf("symlinked file: %v %q", enabled, prev)
	}

	// Symlinked updates directory is rejected
	data2 := t.TempDir()
	otherDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(otherDir, "docker-updater.json"), []byte(`{"enabled":true,"previous_version":"1.0.0"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(otherDir, updater.UpdatesDir(data2)); err != nil {
		t.Fatal(err)
	}
	if enabled, prev := updater.DockerHelperStatus(data2); enabled || prev != "" {
		t.Fatalf("symlinked folder: %v %q", enabled, prev)
	}
}

func TestDockerServiceWithHostHelperWritesRequestsAndTracksProgress(t *testing.T) {
	src := updatertest.New(t)
	src.Add("1.2.0", "", false, updatertest.Script("1.2.0", "", 0))
	data := t.TempDir()
	if err := os.MkdirAll(updater.UpdatesDir(data), 0o750); err != nil {
		t.Fatal(err)
	}
	helperPath := filepath.Join(updater.UpdatesDir(data), "docker-updater.json")
	if err := os.WriteFile(helperPath, []byte(`{"enabled":true,"previous_version":""}`), 0o644); err != nil {
		t.Fatal(err)
	}
	s := updater.New(updater.Options{Source: src.Source(), Kind: updater.KindDocker, DataDir: data, Version: "1.0.0"})
	if st := s.Status(); !st.DockerHelper || st.State != updater.StateIdle {
		t.Fatalf("initial status: %+v", st)
	}
	if err := s.RequestGoBack("ada"); !errors.Is(err, updater.ErrNoPrevious) {
		t.Fatalf("go back without previous: %v, want ErrNoPrevious", err)
	}

	rel, err := s.Install(context.Background(), "ada")
	if err != nil || rel == nil || rel.Version != "1.2.0" {
		t.Fatalf("Install: %+v, %v", rel, err)
	}
	req, err := updater.ReadRequest(data)
	if err != nil || req.Action != updater.ActionInstall || req.Version != "1.2.0" || req.By != "ada" {
		t.Fatalf("install request: %+v, %v", req, err)
	}
	if st := s.Status(); st.State != updater.StateRequested || st.Requested != "1.2.0" {
		t.Fatalf("requested status: %+v", st)
	}
	if err := updater.CancelRequest(data); err != nil {
		t.Fatal(err)
	}

	// Progress puts Docker helper install in installing state and blocks concurrent requests
	if err := updater.WriteProgress(data, updater.Progress{Action: updater.ActionInstall, Version: "1.2.0", Step: updater.StepDownload, StartedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if st := s.Status(); st.State != updater.StateInstalling || st.Progress == nil || st.Progress.Step != updater.StepDownload {
		t.Fatalf("progress status: %+v", st)
	}
	if _, err := s.Install(context.Background(), "ada"); !errors.Is(err, updater.ErrBusy) {
		t.Fatalf("install while busy: %v, want ErrBusy", err)
	}
	_ = os.Remove(filepath.Join(updater.UpdatesDir(data), "progress.json"))

	// With previous_version set, RequestGoBack writes a go_back request
	if err := os.WriteFile(helperPath, []byte(`{"enabled":true,"previous_version":"0.9.0"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := s.Previous(); got != "0.9.0" {
		t.Fatalf("Previous = %q, want 0.9.0", got)
	}
	if err := s.RequestGoBack("ada"); err != nil {
		t.Fatalf("RequestGoBack: %v", err)
	}
	req, err = updater.ReadRequest(data)
	if err != nil || req.Action != updater.ActionGoBack || req.Version != "0.9.0" || req.By != "ada" {
		t.Fatalf("go_back request: %+v, %v", req, err)
	}
}

// The time of the whole install ends while the new version starts: the old
// binary goes back all the same.
func TestAnInstallThatRunsOutOfTimePutsTheOldBinaryBack(t *testing.T) {
	skipWithoutShell(t)
	src := updatertest.New(t)
	src.Add("1.2.0", "", false, updatertest.Script("1.2.0", "", 0))
	exe, data := installBinary(t, "1.0.0"), t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var ended []bool
	res, err := updater.Apply{Source: src.Source(), DataDir: data, Binary: exe, Version: "1.0.0", Wait: time.Hour,
		Restart: func(ctx context.Context) error {
			cancel()
			ended = append(ended, len(ended) > 0 && ctx.Err() != nil)
			return nil
		},
		Running: func(context.Context) string { return "" },
		GOOS:    runtime.GOOS, GOARCH: runtime.GOARCH}.Run(ctx, updater.ChannelStable, "")
	body, _ := os.ReadFile(exe)
	if err == nil || res.Outcome != updater.OutcomeRolledBack || !strings.Contains(string(body), "1.0.0") {
		t.Fatalf("%+v, %v, binary %q", res, err, body)
	}
	if len(ended) != 2 || ended[1] {
		t.Errorf("the restart of the old version: %v", ended)
	}
	if r := updater.LastResult(data); r == nil || r.Outcome != updater.OutcomeRolledBack {
		t.Errorf("the kept result is %+v", r)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// An answer that comes after the channel was changed is of the old one.
func TestALateAnswerOfTheChannelBeforeIsDropped(t *testing.T) {
	src := updatertest.New(t)
	src.Add("1.2.0-rc.1", "", true, updatertest.Script("1.2.0-rc.1", "", 0))
	source := src.Source()
	var s *updater.Service
	source.Client = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		s.SetChannel(updater.ChannelStable)
		return http.DefaultTransport.RoundTrip(r)
	})}
	s = updater.New(updater.Options{Source: source, Kind: updater.KindBinary, DataDir: t.TempDir(), Version: "1.0.0", Channel: updater.ChannelPrerelease})
	if st := s.Check(t.Context()); st.Available != nil {
		t.Errorf("the stable channel offers %s", st.Available.Version)
	}
}
