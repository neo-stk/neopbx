package astconf

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

type recordingReloader struct {
	calls []string
	fail  map[string]bool
}

func (r *recordingReloader) ReloadModule(_ context.Context, name string) error {
	r.calls = append(r.calls, name)
	if r.fail[name] {
		return errors.New("refused")
	}
	return nil
}

func renderSample(t *testing.T, edit func(*Config)) Files {
	t.Helper()
	cfg := sampleConfig()
	if edit != nil {
		edit(&cfg)
	}
	files, err := Render(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// snapshot reads every file under dir, so a test can tell whether anything
// changed.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		if d.IsDir() {
			out[rel+"/"] = ""
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		out[rel] = string(b)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestEveryRenderedFileHasAnOwner(t *testing.T) {
	files := renderSample(t, nil)
	for _, name := range files.Names() {
		o, ok := fileOwners[name]
		if !ok {
			t.Errorf("%s has no owner", name)
			continue
		}
		if !o.restart {
			found := false
			for _, m := range reloadOrder {
				found = found || m == o.module
			}
			if !found {
				t.Errorf("%s: module %s is not in the reload order", name, o.module)
			}
		}
	}
	if len(fileOwners) != len(files) {
		t.Errorf("%d owners for %d files", len(fileOwners), len(files))
	}
}

func TestApplyFirstWriteAddsEverything(t *testing.T) {
	dir := t.TempDir()
	files := renderSample(t, nil)
	r := &recordingReloader{}
	res, err := Apply(context.Background(), dir, files, r, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Changes) != len(files) {
		t.Fatalf("changes: %v", res.Changes)
	}
	for _, c := range res.Changes {
		if c.Kind != "added" {
			t.Errorf("%s: %s", c.File, c.Kind)
		}
	}
	if !reflect.DeepEqual(r.calls, reloadOrder) {
		t.Errorf("reloaded %v, want every module once in order %v", r.calls, reloadOrder)
	}
	wantRestart := []string{FileAsterisk, FileModules}
	for name := range staticFiles {
		wantRestart = append(wantRestart, name)
	}
	sort.Strings(wantRestart)
	// pjsip.conf reloads, but its endpoint_identifier_order takes effect
	// only at a start (#126).
	wantApply := append([]string{FilePJSIP}, wantRestart...)
	sort.Strings(wantApply)
	if !res.RestartNeeded || !reflect.DeepEqual(res.RestartFiles, wantApply) {
		t.Errorf("restart: %v %v", res.RestartNeeded, res.RestartFiles)
	}
	var restartOnly []string
	for _, name := range append(files.Names(), "custom/pjsip_x.conf", "other.conf") {
		if NeedsRestart(name) {
			restartOnly = append(restartOnly, name)
		}
	}
	if !reflect.DeepEqual(restartOnly, wantRestart) {
		t.Errorf("NeedsRestart says %v, Apply %v", restartOnly, wantRestart)
	}
	if !res.CustomCreated {
		t.Error("custom/ not reported as created")
	}
	for _, name := range files.Names() {
		fi, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != FilePerm {
			t.Errorf("%s has mode %v", name, fi.Mode().Perm())
		}
		b, _ := os.ReadFile(filepath.Join(dir, name))
		if string(b) != string(files[name]) {
			t.Errorf("%s was not written as rendered", name)
		}
	}
	if b, err := os.ReadFile(filepath.Join(dir, CustomDir, "README")); err != nil || !strings.Contains(string(b), "pjsip*.conf") {
		t.Errorf("custom/README: %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".*"+tmpSuffix)); len(left) != 0 {
		t.Errorf("temporary files left: %v", left)
	}
}

func TestApplyUnchangedDoesNothing(t *testing.T) {
	dir := t.TempDir()
	files := renderSample(t, nil)
	// Written before Asterisk's first start: nothing is owed.
	if _, err := Apply(context.Background(), dir, files, nil, Options{}); err != nil {
		t.Fatal(err)
	}
	r := &recordingReloader{}
	res, err := Apply(context.Background(), dir, files, r, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Changes) != 0 || len(r.calls) != 0 || res.RestartNeeded || res.CustomCreated {
		t.Fatalf("second apply: %+v, reloads %v", res, r.calls)
	}
	if res.Summary() != "no changes" {
		t.Errorf("summary: %q", res.Summary())
	}
}

// TestApplyReloadsOnlyWhatChanged changes one part of the model at a time
// and checks the files and modules that follow.
func TestApplyReloadsOnlyWhatChanged(t *testing.T) {
	for _, tc := range []struct {
		name    string
		edit    func(*Config)
		files   []string
		reload  []string
		restart bool
	}{
		{"a device password", func(c *Config) { c.Devices[1].Password = "test-only-new-password" },
			[]string{FilePJSIPDevices}, []string{"res_pjsip.so"}, false},
		{"a trunk host", func(c *Config) { c.Trunks[0].Host = "198.51.100.8" },
			[]string{FilePJSIPTrunks}, []string{"res_pjsip.so"}, false},
		{"a hint", func(c *Config) { c.Hints[0].Presence = true },
			[]string{FileExtensions}, []string{"pbx_config.so"}, false},
		{"the fallback", func(c *Config) { c.InboundFallback.RingSeconds = 20 },
			[]string{FileExtensions}, []string{"pbx_config.so"}, false},
		{"the ARI password", func(c *Config) { c.System.ARIPassword = "test-only-new-ari-password" },
			[]string{FileARI}, []string{"res_ari.so"}, false},
		{"the RTP range", func(c *Config) { c.System.RTPPortEnd = 11999 },
			[]string{FileRTP}, []string{"res_rtp_asterisk.so"}, false},
		{"a hold music class", func(c *Config) { c.MusicOnHold[0].Sort = "random" },
			[]string{FileMusicOnHold}, []string{"res_musiconhold.so"}, false},
		{"the HTTP port", func(c *Config) { c.System.HTTP.Port = 8089 },
			[]string{FileHTTP}, []string{"http"}, false},
		// The devices' From carries the external address too (#277).
		{"the NAT address", func(c *Config) { c.System.ExternalAddress = "203.0.113.11" },
			[]string{FilePJSIPDevices, FilePJSIPTransport, FilePJSIPTrunks}, []string{"res_pjsip.so"}, false},
		{"the local networks", func(c *Config) { c.System.LocalNetworks = []string{"10.9.0.0/16"} },
			[]string{FilePJSIPTransport}, []string{"res_pjsip.so"}, false},
		// A reload starts a new transport, but keeps the options of one that
		// runs, and one that is gone keeps listening, until a restart; a new
		// certificate under the same file takes a reload (#2587).
		{"the TLS port", func(c *Config) { c.System.TLS.Port = 5062 },
			[]string{FilePJSIPTransport}, []string{"res_pjsip.so"}, true},
		{"TCP turned off", func(c *Config) {
			c.System.TCP.Enabled = false
			for i := range c.Trunks {
				if c.Trunks[i].Transport == TransportTCP {
					c.Trunks[i].Transport = TransportUDP
				}
			}
		}, []string{FilePJSIPTransport, FilePJSIPTrunks}, []string{"res_pjsip.so"}, true},
		{"a certificate under the same file", func(c *Config) { c.System.TLSCertID = strings.Repeat("ab", 32) },
			[]string{FilePJSIP}, []string{"res_pjsip.so"}, false},
		{"a module", func(c *Config) { c.Modules = append(c.Modules, "codec_gsm") },
			[]string{FileModules}, []string{}, true},
		{"a device and the dialplan", func(c *Config) {
			c.Devices = append(c.Devices, Device{ID: "d4", Extension: "104", Password: "test-only-device-password-4",
				Transport: TransportUDP, Codecs: []string{"alaw"}})
			c.Hints = append(c.Hints, Hint{Extension: "104", DeviceIDs: []string{"d4"}})
		}, []string{FileExtensions, FilePJSIPDevices}, []string{"res_pjsip.so", "pbx_config.so"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if _, err := Apply(context.Background(), dir, renderSample(t, nil), nil, Options{}); err != nil {
				t.Fatal(err)
			}
			r := &recordingReloader{}
			res, err := Apply(context.Background(), dir, renderSample(t, tc.edit), r, Options{})
			if err != nil {
				t.Fatal(err)
			}
			var changed []string
			for _, c := range res.Changes {
				changed = append(changed, c.File)
				if c.Kind != "changed" {
					t.Errorf("%s: %s", c.File, c.Kind)
				}
			}
			sort.Strings(changed)
			if !reflect.DeepEqual(changed, tc.files) {
				t.Errorf("changed %v, want %v", changed, tc.files)
			}
			if !reflect.DeepEqual(r.calls, tc.reload) && !(len(r.calls) == 0 && len(tc.reload) == 0) {
				t.Errorf("reloaded %v, want %v", r.calls, tc.reload)
			}
			if res.RestartNeeded != tc.restart {
				t.Errorf("restart needed: %v", res.RestartNeeded)
			}
		})
	}
}

// A transport new in the file takes a reload; a changed or removed one
// needs a restart, and a changed comment needs nothing (#2587).
func TestTransportsNeedRestart(t *testing.T) {
	udp := "; head\n[transport-udp]\ntype = transport\nbind = 0.0.0.0:5060\n"
	tls := "[transport-tls]\ntype = transport\nprotocol = tls\nbind = 0.0.0.0:5061\n"
	for _, tc := range []struct {
		name      string
		old, data string
		want      bool
	}{
		{"unchanged", udp, udp, false},
		{"a comment", udp, strings.Replace(udp, "head", "other head", 1), false},
		{"a transport added", udp, udp + tls, false},
		{"the first file", "", udp + tls, false},
		{"a transport removed", udp + tls, udp, true},
		{"a port changed", udp + tls, udp + strings.Replace(tls, "5061", "5062", 1), true},
	} {
		if got := transportsNeedRestart([]byte(tc.old), []byte(tc.data)); got != tc.want {
			t.Errorf("%s: restart %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestApplyDryRunWritesNothing(t *testing.T) {
	dir := t.TempDir()
	if _, err := Apply(context.Background(), dir, renderSample(t, nil), &recordingReloader{}, Options{}); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(dir, CustomDir)); err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, dir)
	r := &recordingReloader{}
	files := renderSample(t, func(c *Config) { c.Devices[1].DisplayName = "Anna B. Example" })
	res, err := Apply(context.Background(), dir, files, r, Options{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(res.Changes, []Change{{File: FilePJSIPDevices, Kind: "changed"}}) ||
		!reflect.DeepEqual(res.Reloaded, []string{"res_pjsip.so"}) || !res.CustomCreated || !res.DryRun {
		t.Errorf("dry run result: %+v", res)
	}
	if len(r.calls) != 0 {
		t.Errorf("dry run reloaded %v", r.calls)
	}
	if !reflect.DeepEqual(snapshot(t, dir), before) {
		t.Error("dry run changed the folder")
	}
	plan, err := Plan(dir, files)
	if err != nil || !reflect.DeepEqual(plan, res) {
		t.Errorf("Plan: %+v, %v", plan, err)
	}
	if s := res.Summary(); strings.Contains(s, "Anna") || !strings.Contains(s, FilePJSIPDevices) {
		t.Errorf("summary shows content or misses the file: %q", s)
	}
}

func TestApplyNeverTouchesCustom(t *testing.T) {
	dir := t.TempDir()
	custom := filepath.Join(dir, CustomDir)
	if err := os.Mkdir(custom, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"README":            "mine\n",
		"pjsip_extra.conf":  "[x]\ntype = aor\n",
		"extensions.conf":   "[my-context]\n",
		"pjsip.conf.backup": "old\n",
	} {
		if err := os.WriteFile(filepath.Join(custom, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	before := snapshot(t, custom)
	res, err := Apply(context.Background(), dir, renderSample(t, nil), &recordingReloader{}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if res.CustomCreated {
		t.Error("custom/ reported as created")
	}
	if !reflect.DeepEqual(snapshot(t, custom), before) {
		t.Error("Apply changed custom/")
	}
}

func TestApplyLeavesOtherFilesAlone(t *testing.T) {
	dir := t.TempDir()
	other := filepath.Join(dir, "confbridge.conf")
	if err := os.WriteFile(other, []byte("[x]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(context.Background(), dir, renderSample(t, nil), &recordingReloader{}, Options{}); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(other); err != nil || string(b) != "[x]\n" {
		t.Errorf("a file NeoPBX does not write changed: %q %v", b, err)
	}
}

func TestApplyRefusesForeignFiles(t *testing.T) {
	files := renderSample(t, nil)
	files["../passwd"] = []byte("x")
	if _, err := Apply(context.Background(), t.TempDir(), files, &recordingReloader{}, Options{}); err == nil {
		t.Fatal("a file outside the set was taken")
	}
}

// faultyFS fails the n-th call of one operation.
type faultyFS struct {
	osFS
	failWrite  int
	failRename int
	failSync   int
	writes     int
	renames    int
	syncs      int
}

func (f *faultyFS) SyncDir(dir string) error {
	f.syncs++
	if f.syncs == f.failSync {
		return errors.New("sync failed")
	}
	return f.osFS.SyncDir(dir)
}

func (f *faultyFS) WriteFileSync(name string, data []byte, perm fs.FileMode) error {
	f.writes++
	if f.writes == f.failWrite {
		return errors.New("disk full")
	}
	return f.osFS.WriteFileSync(name, data, perm)
}

func (f *faultyFS) Rename(from, to string) error {
	f.renames++
	if f.renames == f.failRename {
		return errors.New("rename failed")
	}
	return f.osFS.Rename(from, to)
}

// prepared returns a folder with the sample applied, the files of a changed
// model that touches several files, and a snapshot of the folder.
func prepared(t *testing.T) (string, Files, map[string]string) {
	t.Helper()
	dir := t.TempDir()
	if _, err := Apply(context.Background(), dir, renderSample(t, nil), &recordingReloader{}, Options{}); err != nil {
		t.Fatal(err)
	}
	// Removing a file makes the next apply add it, so the rollback of an
	// added file is covered too.
	if err := os.Remove(filepath.Join(dir, FileCEL)); err != nil {
		t.Fatal(err)
	}
	files := renderSample(t, func(c *Config) {
		c.Devices[1].Password = "test-only-new-password"
		c.System.ARIPassword = "test-only-new-ari-password"
		c.Hints[0].Presence = true
		c.System.RTPPortEnd = 11999
	})
	return dir, files, snapshot(t, dir)
}

func TestApplyFailedWriteKeepsTheOldSet(t *testing.T) {
	for n := 1; n <= 5; n++ {
		dir, files, before := prepared(t)
		r := &recordingReloader{}
		_, err := applyWith(context.Background(), &faultyFS{failWrite: n}, dir, files, r, Options{})
		if err == nil {
			t.Fatalf("write %d: no error", n)
		}
		if !reflect.DeepEqual(snapshot(t, dir), before) {
			t.Fatalf("write %d failed and the folder changed", n)
		}
		if len(r.calls) != 0 {
			t.Fatalf("write %d failed and modules reloaded: %v", n, r.calls)
		}
	}
}

func TestApplyFailedRenamePutsTheOldSetBack(t *testing.T) {
	for n := 1; n <= 5; n++ {
		dir, files, before := prepared(t)
		r := &recordingReloader{}
		_, err := applyWith(context.Background(), &faultyFS{failRename: n}, dir, files, r, Options{})
		if err == nil {
			t.Fatalf("rename %d: no error", n)
		}
		if after := snapshot(t, dir); !reflect.DeepEqual(after, before) {
			for k := range after {
				if after[k] != before[k] {
					t.Errorf("rename %d failed and %s differs", n, k)
				}
			}
			t.Fatalf("rename %d failed and the folder changed", n)
		}
		if len(r.calls) != 0 {
			t.Fatalf("rename %d failed and modules reloaded: %v", n, r.calls)
		}
	}
}

func TestApplyCleansUpAnEarlierStop(t *testing.T) {
	dir := t.TempDir()
	stale := filepath.Join(dir, "."+FilePJSIP+tmpSuffix)
	if err := os.WriteFile(stale, []byte("half"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(context.Background(), dir, renderSample(t, nil), &recordingReloader{}, Options{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("stale temporary file: %v", err)
	}
}

func TestApplyReportsReloadErrorsAndGoesOn(t *testing.T) {
	dir := t.TempDir()
	r := &recordingReloader{fail: map[string]bool{"res_ari.so": true}}
	_, err := Apply(context.Background(), dir, renderSample(t, nil), r, Options{})
	if err == nil || !strings.Contains(err.Error(), "res_ari.so") {
		t.Fatalf("error: %v", err)
	}
	if !reflect.DeepEqual(r.calls, reloadOrder) {
		t.Errorf("a failed reload stopped the others: %v", r.calls)
	}
	b, _ := os.ReadFile(filepath.Join(dir, FileARI))
	if len(b) == 0 {
		t.Error("files not written")
	}
}

func TestApplyNeedsAFolder(t *testing.T) {
	if _, err := Apply(context.Background(), filepath.Join(t.TempDir(), "missing"), renderSample(t, nil), &recordingReloader{}, Options{}); err == nil {
		t.Fatal("a missing folder was taken")
	}
}

func TestApplyWithoutReloaderOnlyWrites(t *testing.T) {
	dir := t.TempDir()
	res, err := Apply(context.Background(), dir, renderSample(t, nil), nil, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(res.Reloaded, reloadOrder) {
		t.Errorf("Reloaded should list what a running Asterisk would reload: %v", res.Reloaded)
	}
}

func TestReloadOrderFollowsApply(t *testing.T) {
	got := ReloadOrder([]string{"pbx_config.so", "zz_other.so", "res_ari.so", "logger", "res_pjsip.so", "res_ari.so", "aa_other.so"})
	want := []string{"logger", "res_ari.so", "res_pjsip.so", "pbx_config.so", "aa_other.so", "zz_other.so"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
}
