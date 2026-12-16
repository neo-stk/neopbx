package updater_test

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/updater"
	"github.com/neodeskapp/neopbx/neopbx-server/updater/updatertest"
)

// stage is the files of a bundle, as appliance/bundle.sh lays them out.
func stage(t *testing.T, version string) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"install/neopbx.sh": "#!/bin/bash\necho manager\n",
		"dist/neopbx-server-" + version + "-linux-amd64": "server " + version,
		"dist/sounds/en-cori-a437e7969329.tar.gz":        "sounds",
		"appliance/apply.sh":                             "#!/bin/bash\n",
	}
	for name, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func makeBundle(t *testing.T, version string, key ed25519.PrivateKey) []byte {
	t.Helper()
	var b bytes.Buffer
	m := updater.BundleManifestData{Version: version, Commit: "abc", Arch: "amd64", CreatedAt: time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)}
	if err := updater.WriteBundle(&b, stage(t, version), m, key); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func writeFile(t *testing.T, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "bundle.tar")
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func keys() []ed25519.PublicKey {
	return []ed25519.PublicKey{updatertest.TestKey().Public().(ed25519.PublicKey)}
}

func TestABundleChecksAndUnpacksItsFiles(t *testing.T) {
	file := writeFile(t, makeBundle(t, "1.2.0", updatertest.TestKey()))
	dir := filepath.Join(t.TempDir(), "files")
	m, err := updater.ExtractBundle(file, dir, keys(), "amd64")
	if err != nil {
		t.Fatal(err)
	}
	if m.Version != "1.2.0" || len(m.Files) != 4 {
		t.Errorf("manifest %+v", m)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "dist", "neopbx-server-1.2.0-linux-amd64")); err != nil || string(b) != "server 1.2.0" {
		t.Errorf("server binary %q, %v", b, err)
	}
}

func TestABundleThatDoesNotCheckIsRefusedAndLeavesNothing(t *testing.T) {
	good := makeBundle(t, "1.2.0", updatertest.TestKey())
	_, other, _ := ed25519.GenerateKey(nil)
	changed := bytes.Replace(good, []byte("server 1.2.0"), []byte("server 6.6.6"), 1)
	cases := map[string]struct {
		data []byte
		arch string
		want error
	}{
		"another key":        {makeBundle(t, "1.2.0", other), "amd64", updater.ErrBadSignature},
		"a changed file":     {changed, "amd64", updater.ErrBadBundle},
		"another processor":  {good, "arm64", updater.ErrBadBundle},
		"a file not listed":  {appendMember(t, good, "extra", "x"), "amd64", updater.ErrBadBundle},
		"a path out of it":   {handMade(t, "../escape", "x"), "amd64", updater.ErrBadBundle},
		"a listed file gone": {handMadeMissing(t), "amd64", updater.ErrBadBundle},
		"no manifest first":  {plainTar(t, "install/neopbx.sh", "x"), "amd64", updater.ErrBadBundle},
		"cut short":          {good[:len(good)/2], "amd64", updater.ErrBadBundle},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "files")
			if _, err := updater.ExtractBundle(writeFile(t, c.data), dir, keys(), c.arch); !errors.Is(err, c.want) {
				t.Fatalf("got %v, want %v", err, c.want)
			}
			if _, err := os.Stat(dir); !os.IsNotExist(err) {
				t.Errorf("the folder stayed: %v", err)
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "escape")); !os.IsNotExist(err) {
				t.Errorf("a file landed outside the folder")
			}
		})
	}
}

func appendMember(t *testing.T, bundle []byte, name, body string) []byte {
	t.Helper()
	var b bytes.Buffer
	tr := tar.NewReader(bytes.NewReader(bundle))
	tw := tar.NewWriter(&b)
	for {
		h, err := tr.Next()
		if err != nil {
			break
		}
		data := new(bytes.Buffer)
		_, _ = data.ReadFrom(tr)
		_ = tw.WriteHeader(h)
		_, _ = tw.Write(data.Bytes())
	}
	_ = tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg})
	_, _ = tw.Write([]byte(body))
	_ = tw.Close()
	return b.Bytes()
}

// handMade is a bundle signed with the test key whose list names a path
// WriteBundle never writes.
func handMade(t *testing.T, name, body string) []byte {
	t.Helper()
	sum := sha256.Sum256([]byte(body))
	m := updater.BundleManifestData{SchemaVersion: 1, Product: updater.BundleProduct, Version: "1.2.0", Arch: "amd64",
		Files: []updater.BundleFile{{Name: name, SizeBytes: int64(len(body)), SHA256: hex.EncodeToString(sum[:])}}}
	data, _ := json.Marshal(m)
	return tarOf(t, []string{updater.BundleManifest, updater.BundleSignature, name},
		[][]byte{data, ed25519.Sign(updatertest.TestKey(), data), []byte(body)})
}

func handMadeMissing(t *testing.T) []byte {
	t.Helper()
	m := updater.BundleManifestData{SchemaVersion: 1, Product: updater.BundleProduct, Version: "1.2.0", Arch: "amd64",
		Files: []updater.BundleFile{{Name: "install/neopbx.sh", SizeBytes: 1, SHA256: strings.Repeat("0", 64)}}}
	data, _ := json.Marshal(m)
	return tarOf(t, []string{updater.BundleManifest, updater.BundleSignature}, [][]byte{data, ed25519.Sign(updatertest.TestKey(), data)})
}

func plainTar(t *testing.T, name, body string) []byte {
	return tarOf(t, []string{name}, [][]byte{[]byte(body)})
}

func tarOf(t *testing.T, names []string, bodies [][]byte) []byte {
	t.Helper()
	var b bytes.Buffer
	tw := tar.NewWriter(&b)
	for i, n := range names {
		if err := tw.WriteHeader(&tar.Header{Name: n, Mode: 0o644, Size: int64(len(bodies[i])), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		_, _ = tw.Write(bodies[i])
	}
	_ = tw.Close()
	return b.Bytes()
}

// run is an ApplianceRun on version from, whose install ends with the
// server saying it is installed. It records the order of the steps.
type fakeAppliance struct {
	updater.ApplianceRun
	steps     []string
	installed string
}

func newAppliance(t *testing.T, src updater.Source, from string, installs string) *fakeAppliance {
	t.Helper()
	f := &fakeAppliance{installed: from}
	data := t.TempDir()
	f.ApplianceRun = updater.ApplianceRun{Source: src, DataDir: data, WorkDir: filepath.Join(t.TempDir(), "update"),
		Version: from, Arch: "amd64",
		Backup: func(ctx context.Context, v string) error { f.steps = append(f.steps, "backup "+v); return nil },
		Install: func(ctx context.Context, dir string) error {
			p := updater.ReadProgress(data)
			if p == nil || p.Step != updater.StepInstall {
				t.Errorf("progress during the install: %+v", p)
			}
			if _, err := os.Stat(filepath.Join(dir, "install", "neopbx.sh")); err != nil {
				t.Errorf("the bundle's files: %v", err)
			}
			f.steps = append(f.steps, "install")
			f.installed = installs
			return nil
		},
		GoBack: func(ctx context.Context) error {
			f.steps = append(f.steps, "go back")
			f.installed = "1.0.0"
			return nil
		},
		Installed: func(ctx context.Context) string { return f.installed },
		// A disk with room, one file system for both folders
		Free: func(string) (int64, uint64, error) { return 64 << 30, 1, nil },
	}
	return f
}

func TestTheApplianceInstallsTheReleasesBundleAfterABackup(t *testing.T) {
	src := updatertest.New(t)
	src.Add("1.2.0", "", false, updatertest.Script("1.2.0", "", 0))
	src.AddAsset("1.2.0", updater.BundleName("1.2.0", "amd64"), makeBundle(t, "1.2.0", src.Key))
	a := newAppliance(t, src.Source(), "1.0.0", "1.2.0")
	res, err := a.Run(context.Background(), updater.Request{Version: "1.2.0", By: "ada"})
	if err != nil || res.Outcome != updater.OutcomeInstalled || res.From != "1.0.0" || res.To != "1.2.0" {
		t.Fatalf("result %+v, %v", res, err)
	}
	if strings.Join(a.steps, ", ") != "backup 1.0.0, install" {
		t.Errorf("steps %v", a.steps)
	}
	if last := updater.LastResult(a.DataDir); last == nil || last.Outcome != updater.OutcomeInstalled {
		t.Errorf("result.json %+v", last)
	}
	if p := updater.ReadProgress(a.DataDir); p != nil {
		t.Errorf("progress stayed: %+v", p)
	}
	if _, err := os.Stat(a.WorkDir); !os.IsNotExist(err) {
		t.Errorf("the work folder stayed: %v", err)
	}
}

func TestTheApplianceRecordsARollbackWhenTheNewVersionDoesNotStay(t *testing.T) {
	src := updatertest.New(t)
	src.Add("1.2.0", "", false, updatertest.Script("1.2.0", "", 0))
	src.AddAsset("1.2.0", updater.BundleName("1.2.0", "amd64"), makeBundle(t, "1.2.0", src.Key))
	a := newAppliance(t, src.Source(), "1.0.0", "1.0.0")
	res, err := a.Run(context.Background(), updater.Request{Version: "1.2.0"})
	if err == nil || res.Outcome != updater.OutcomeRolledBack {
		t.Fatalf("result %+v, %v", res, err)
	}
}

func TestTheApplianceRefusesABundleThatDoesNotCheckBeforeItsBackup(t *testing.T) {
	src := updatertest.New(t)
	src.Add("1.2.0", "", false, updatertest.Script("1.2.0", "", 0))
	_, other, _ := ed25519.GenerateKey(nil)
	src.AddAsset("1.2.0", updater.BundleName("1.2.0", "amd64"), makeBundle(t, "1.2.0", other))
	a := newAppliance(t, src.Source(), "1.0.0", "1.2.0")
	res, err := a.Run(context.Background(), updater.Request{Version: "1.2.0"})
	if !errors.Is(err, updater.ErrBadSignature) || res.Outcome != updater.OutcomeFailed || len(a.steps) != 0 {
		t.Fatalf("result %+v, %v, steps %v", res, err, a.steps)
	}
}

func TestTheApplianceInstallsAnUploadWithoutTheSource(t *testing.T) {
	a := newAppliance(t, updater.Source{Base: "https://unreachable.invalid", Keys: keys()}, "1.0.0", "1.2.0")
	if _, _, err := updater.WriteUpload(a.DataDir, bytes.NewReader([]byte("no tar")), keys(), "amd64"); !errors.Is(err, updater.ErrBadBundle) {
		t.Fatalf("a file that is no bundle: %v", err)
	}
	m, name, err := updater.WriteUpload(a.DataDir, bytes.NewReader(makeBundle(t, "1.2.0", updatertest.TestKey())), keys(), "amd64")
	if err != nil || m.Version != "1.2.0" {
		t.Fatalf("upload %+v, %v", m, err)
	}
	res, err := a.Run(context.Background(), updater.Request{Version: "1.2.0", File: name})
	if err != nil || res.Outcome != updater.OutcomeInstalled {
		t.Fatalf("result %+v, %v", res, err)
	}
	if _, err := os.Stat(updater.UploadDir(a.DataDir)); !os.IsNotExist(err) {
		t.Errorf("the upload stayed: %v", err)
	}
}

// A bundle is large: its download may take longer than a request to the
// release source's API, as long as the source keeps sending.
func TestTheApplianceDownloadsABundleSlowerThanAnAPIRequest(t *testing.T) {
	updater.SetAPITimeout(t, 200*time.Millisecond)
	src := updatertest.New(t)
	src.Add("1.2.0", "", false, updatertest.Script("1.2.0", "", 0))
	name := updater.BundleName("1.2.0", "amd64")
	src.AddAsset("1.2.0", name, makeBundle(t, "1.2.0", src.Key))
	src.SlowDownload("1.2.0", name, 600*time.Millisecond)
	a := newAppliance(t, src.Source(), "1.0.0", "1.2.0")
	res, err := a.Run(context.Background(), updater.Request{Version: "1.2.0"})
	if err != nil || res.Outcome != updater.OutcomeInstalled {
		t.Fatalf("result %+v, %v", res, err)
	}
}

// A bundle larger than the limit is refused on upload, before the server
// keeps it, and by the root unit when it finds one in the upload folder.
func TestABundleOverTheSizeLimitIsRefused(t *testing.T) {
	bundle := makeBundle(t, "1.2.0", updatertest.TestKey())
	updater.SetBundleFileLimit(t, int64(len(bundle))-512)
	a := newAppliance(t, updater.Source{Keys: keys()}, "1.0.0", "1.2.0")
	if _, _, err := updater.WriteUpload(a.DataDir, bytes.NewReader(bundle), keys(), "amd64"); !errors.Is(err, updater.ErrBadBundle) || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("upload over the limit: %v", err)
	}
	if _, err := os.Stat(updater.UploadDir(a.DataDir)); !os.IsNotExist(err) {
		t.Fatalf("the server kept the file: %v", err)
	}
	name := updater.BundleName("1.2.0", "amd64")
	if err := os.MkdirAll(updater.UploadDir(a.DataDir), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(updater.UploadDir(a.DataDir), name), bundle, 0o640); err != nil {
		t.Fatal(err)
	}
	res, err := a.Run(context.Background(), updater.Request{Version: "1.2.0", File: name})
	if !errors.Is(err, updater.ErrBadBundle) || res.Outcome != updater.OutcomeFailed || len(a.steps) != 0 {
		t.Fatalf("root unit with a file over the limit: %+v, %v, steps %v", res, err, a.steps)
	}
}

// A step that a run left behind when it was killed or lost its power
// blocks the next request only for as long as a run can take.
func TestAStepLeftBehindStopsBlockingAfterARunsTime(t *testing.T) {
	data := t.TempDir()
	s := updater.New(updater.Options{Kind: updater.KindAppliance, DataDir: data, Version: "1.2.0"})
	_ = updater.WriteResult(data, updater.Result{From: "1.0.0", To: "1.2.0", Outcome: updater.OutcomeInstalled, At: time.Now()})
	if err := updater.WriteProgress(data, updater.Progress{Action: "install", Version: "1.3.0", Step: updater.StepInstall, StartedAt: time.Now().Add(-10 * time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if err := s.RequestGoBack("ada"); !errors.Is(err, updater.ErrBusy) {
		t.Fatalf("while a run goes on: %v", err)
	}
	if err := updater.WriteProgress(data, updater.Progress{Action: "install", Version: "1.3.0", Step: updater.StepInstall, StartedAt: time.Now().Add(-2 * updater.ApplianceRunLimit)}); err != nil {
		t.Fatal(err)
	}
	if st := s.Status(); st.Progress != nil || st.State != updater.StateIdle {
		t.Fatalf("status with an old step: %+v", st)
	}
	if err := s.RequestGoBack("ada"); err != nil {
		t.Fatalf("after a run's time: %v", err)
	}
}

func TestTheApplianceRefusesAVersionThatIsNotNewer(t *testing.T) {
	a := newAppliance(t, updater.Source{Keys: keys()}, "1.2.0", "1.2.0")
	if _, err := a.Run(context.Background(), updater.Request{Version: "1.2.0"}); !errors.Is(err, updater.ErrNotNewer) {
		t.Fatalf("got %v", err)
	}
}

func TestTheApplianceGoesBackToTheVersionBefore(t *testing.T) {
	a := newAppliance(t, updater.Source{Keys: keys()}, "1.2.0", "1.2.0")
	a.installed = "1.2.0"
	res, err := a.Run(context.Background(), updater.Request{Action: updater.ActionGoBack, Version: "1.0.0"})
	if err != nil || res.Outcome != updater.OutcomeWentBack || res.To != "1.0.0" {
		t.Fatalf("result %+v, %v", res, err)
	}
}

// The console asks for Go back only right after an install of the running
// version, and only on the VM image.
func TestGoBackIsAskedOnlyAfterAnInstallOnTheImage(t *testing.T) {
	data := t.TempDir()
	s := updater.New(updater.Options{Kind: updater.KindAppliance, DataDir: data, Version: "1.2.0"})
	if err := s.RequestGoBack("ada"); !errors.Is(err, updater.ErrNoPrevious) {
		t.Fatalf("without an install: %v", err)
	}
	_ = updater.WriteResult(data, updater.Result{From: "1.0.0", To: "1.2.0", Outcome: updater.OutcomeInstalled, At: time.Now()})
	if s.Previous() != "1.0.0" {
		t.Errorf("previous %q", s.Previous())
	}
	if err := s.RequestGoBack("ada"); err != nil {
		t.Fatal(err)
	}
	if r, err := updater.ReadRequest(data); err != nil || r.Action != updater.ActionGoBack || r.Version != "1.0.0" {
		t.Errorf("request %+v, %v", r, err)
	}
	native := updater.New(updater.Options{Kind: updater.KindNative, DataDir: t.TempDir(), Version: "1.2.0"})
	if err := native.RequestGoBack("ada"); !errors.Is(err, updater.ErrByManager) {
		t.Errorf("native: %v", err)
	}
}

// An install whose new server runs but whose later step failed is
// installed with the reason and its error; one whose Asterisk build waits
// for calls says so (#841).
func TestTheApplianceSaysWhatAnInstallLeftUndone(t *testing.T) {
	for _, c := range []struct {
		name   string
		err    error
		notes  string
		reason string
	}{
		{"all of it", nil, "", ""},
		{"the Asterisk step failed", errors.New("exit status 1"), "", updater.ReasonIncomplete},
		{"Asterisk waits for calls", nil, "asterisk_waits\n", updater.ReasonAsteriskWaits},
	} {
		t.Run(c.name, func(t *testing.T) {
			src := updatertest.New(t)
			src.Add("1.2.0", "", false, updatertest.Script("1.2.0", "", 0))
			src.AddAsset("1.2.0", updater.BundleName("1.2.0", "amd64"), makeBundle(t, "1.2.0", src.Key))
			a := newAppliance(t, src.Source(), "1.0.0", "1.2.0")
			install := a.Install
			a.Install = func(ctx context.Context, dir string) error {
				if err := install(ctx, dir); err != nil {
					return err
				}
				if c.notes != "" {
					if err := os.WriteFile(updater.NotesPath(a.WorkDir), []byte(c.notes), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				return c.err
			}
			res, err := a.Run(context.Background(), updater.Request{Version: "1.2.0"})
			if res.Outcome != updater.OutcomeInstalled || res.Reason != c.reason || (err != nil) != (c.err != nil) {
				t.Fatalf("result %+v, %v; want installed with reason %q", res, err, c.reason)
			}
			last := updater.LastResult(a.DataDir)
			if last == nil || last.Reason != c.reason || (c.err != nil && last.Error == "") {
				t.Errorf("result.json %+v", last)
			}
		})
	}
}
