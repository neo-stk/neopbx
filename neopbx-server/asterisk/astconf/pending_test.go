package astconf

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// freshFolder returns a folder with the sample written before Asterisk's
// first start, so nothing is owed.
func freshFolder(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if _, err := Apply(context.Background(), dir, renderSample(t, nil), nil, Options{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, PendingFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a first write without a running Asterisk left %s: %v", PendingFile, err)
	}
	return dir
}

// TestApplyRetriesAFailedReload is the reproduction of #60: a reload that
// failed is done by the next Apply, even with the same files.
func TestApplyRetriesAFailedReload(t *testing.T) {
	dir := freshFolder(t)
	changed := renderSample(t, func(c *Config) { c.System.ARIPassword = "test-only-new-ari-password" })
	res, err := Apply(context.Background(), dir, changed, &recordingReloader{fail: map[string]bool{"res_ari.so": true}}, Options{})
	if err == nil || !reflect.DeepEqual(res.Pending, []string{"res_ari.so"}) {
		t.Fatalf("failed reload: %v, pending %v", err, res.Pending)
	}

	plan, err := Plan(dir, changed)
	if err != nil || len(plan.Changes) != 0 || !reflect.DeepEqual(plan.Reloaded, []string{"res_ari.so"}) {
		t.Errorf("Plan does not show the owed reload: %+v, %v", plan, err)
	}

	r := &recordingReloader{}
	res, err = Apply(context.Background(), dir, changed, r, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(r.calls, []string{"res_ari.so"}) || len(res.Pending) != 0 {
		t.Fatalf("second apply reloaded %v, pending %v", r.calls, res.Pending)
	}
	if _, err := os.Stat(filepath.Join(dir, PendingFile)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("%s stays when nothing is owed: %v", PendingFile, err)
	}

	r = &recordingReloader{}
	if _, err := Apply(context.Background(), dir, changed, r, Options{}); err != nil || len(r.calls) != 0 {
		t.Errorf("third apply reloaded %v, %v", r.calls, err)
	}
}

// TestApplyKeepsWhatIsOwedAcrossChanges checks that a later change does
// not drop a reload an earlier Apply still owes.
func TestApplyKeepsWhatIsOwedAcrossChanges(t *testing.T) {
	dir := freshFolder(t)
	ari := renderSample(t, func(c *Config) { c.System.ARIPassword = "test-only-new-ari-password" })
	_, _ = Apply(context.Background(), dir, ari, &recordingReloader{fail: map[string]bool{"res_ari.so": true}}, Options{})
	both := renderSample(t, func(c *Config) {
		c.System.ARIPassword = "test-only-new-ari-password"
		c.Devices[1].Password = "test-only-new-password"
	})
	r := &recordingReloader{}
	if _, err := Apply(context.Background(), dir, both, r, Options{}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"res_ari.so", "res_pjsip.so"}; !reflect.DeepEqual(r.calls, want) {
		t.Errorf("reloaded %v, want %v", r.calls, want)
	}
}

// TestApplyOwesWhatASyncFailureSkipped: when the folder cannot be synced
// after the renames, no reload runs, and the next Apply does them.
func TestApplyOwesWhatASyncFailureSkipped(t *testing.T) {
	dir := freshFolder(t)
	changed := renderSample(t, func(c *Config) { c.Devices[1].Password = "test-only-new-password" })
	r := &recordingReloader{}
	// The first sync is the state file's, the second the one after the
	// renames.
	if _, err := applyWith(context.Background(), &faultyFS{failSync: 2}, dir, changed, r, Options{}); err == nil {
		t.Fatal("a failed sync was not reported")
	}
	if len(r.calls) != 0 {
		t.Fatalf("reloaded after a failed sync: %v", r.calls)
	}
	r = &recordingReloader{}
	if _, err := Apply(context.Background(), dir, changed, r, Options{}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(r.calls, []string{"res_pjsip.so"}) {
		t.Errorf("reloaded %v after the sync failure", r.calls)
	}
}

// TestApplyOwesWhatACancelLeft: reloads a cancelled context did not reach
// stay owed.
func TestApplyOwesWhatACancelLeft(t *testing.T) {
	dir := freshFolder(t)
	changed := renderSample(t, func(c *Config) {
		c.System.ARIPassword = "test-only-new-ari-password"
		c.Devices[1].Password = "test-only-new-password"
	})
	ctx, cancel := context.WithCancel(context.Background())
	r := &cancellingReloader{after: "res_ari.so", cancel: cancel}
	res, err := Apply(ctx, dir, changed, r, Options{})
	if err == nil || !reflect.DeepEqual(res.Pending, []string{"res_pjsip.so"}) {
		t.Fatalf("cancelled apply: %v, pending %v", err, res.Pending)
	}
	p, err := ReadPending(dir)
	if err != nil || !reflect.DeepEqual(p.Reload, []string{"res_pjsip.so"}) {
		t.Fatalf("pending file: %+v, %v", p, err)
	}
}

type cancellingReloader struct {
	after  string
	cancel func()
	calls  []string
}

func (r *cancellingReloader) ReloadModule(_ context.Context, name string) error {
	r.calls = append(r.calls, name)
	if name == r.after {
		r.cancel()
	}
	return nil
}

// TestApplyOwesARestartUntilAsteriskStarted: a file read only at start
// keeps RestartNeeded on every Apply until Asterisk started after it.
func TestApplyOwesARestartUntilAsteriskStarted(t *testing.T) {
	dir := freshFolder(t)
	changed := renderSample(t, func(c *Config) { c.System.ExternalAddress = "203.0.113.11" })
	before := time.Now().Add(-time.Second)
	res, err := Apply(context.Background(), dir, changed, &recordingReloader{}, Options{})
	if err != nil || !res.RestartNeeded {
		t.Fatalf("first apply: %+v, %v", res, err)
	}
	res, err = Apply(context.Background(), dir, changed, &recordingReloader{}, Options{})
	if err != nil || !res.RestartNeeded || !reflect.DeepEqual(res.RestartFiles, []string{FilePJSIPTransport}) {
		t.Fatalf("the owed restart was forgotten: %+v, %v", res, err)
	}

	// An Asterisk that started before the files were written did not read
	// them.
	p, err := AsteriskStarted(dir, before)
	if err != nil || !reflect.DeepEqual(p.RestartFiles, []string{FilePJSIPTransport}) {
		t.Fatalf("a start before the write cleared the restart: %+v, %v", p, err)
	}
	p, err = AsteriskStarted(dir, time.Now().Add(time.Second))
	if err != nil || !p.Empty() {
		t.Fatalf("a start after the write: %+v, %v", p, err)
	}
	res, err = Apply(context.Background(), dir, changed, &recordingReloader{}, Options{})
	if err != nil || res.RestartNeeded {
		t.Fatalf("after the start: %+v, %v", res, err)
	}
}

// TestPendingFileNamesNoSecrets checks the state file's form: mode 0640,
// module and file names, a millisecond UTC time, nothing of the files.
func TestPendingFileNamesNoSecrets(t *testing.T) {
	dir := freshFolder(t)
	changed := renderSample(t, func(c *Config) { c.System.ARIPassword = "test-only-new-ari-password" })
	_, _ = Apply(context.Background(), dir, changed, &recordingReloader{fail: map[string]bool{"res_ari.so": true}}, Options{})
	fi, err := os.Stat(filepath.Join(dir, PendingFile))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != FilePerm {
		t.Errorf("mode %v", fi.Mode().Perm())
	}
	b, _ := os.ReadFile(filepath.Join(dir, PendingFile))
	if strings.Contains(string(b), "test-only") {
		t.Errorf("the state file holds content of the files: %s", b)
	}
	var raw map[string]any
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	at, _ := raw["written_at"].(string)
	if _, err := time.Parse("2006-01-02T15:04:05.000Z", at); err != nil {
		t.Errorf("written_at %q: %v", at, err)
	}
}

// TestCorruptPendingFileOwesEverything: a state file that does not read
// makes Apply reload every module and report a restart, and is replaced by
// one that reads.
func TestCorruptPendingFileOwesEverything(t *testing.T) {
	dir := freshFolder(t)
	if err := os.WriteFile(filepath.Join(dir, PendingFile), []byte("{not json"), 0o640); err != nil {
		t.Fatal(err)
	}
	r := &recordingReloader{}
	res, err := Apply(context.Background(), dir, renderSample(t, nil), r, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(r.calls, reloadOrder) || !res.RestartNeeded {
		t.Errorf("reloaded %v, restart %v", r.calls, res.RestartNeeded)
	}
	p, err := readPending(osFS{}, dir)
	if err != nil || len(p.Reload) != 0 || len(p.RestartFiles) == 0 {
		t.Errorf("state file after the apply: %+v, %v", p, err)
	}
	// Nobody knows when the files behind the corrupt list were written, so
	// only a start after this Apply clears the restart.
	if p, err := AsteriskStarted(dir, time.Now().Add(-time.Minute)); err != nil || len(p.RestartFiles) == 0 {
		t.Errorf("an earlier start cleared the restart a corrupt list owes: %+v, %v", p, err)
	}
	for _, bad := range []string{`{"reload":["rm -rf"]}`, `{"restart_files":["../x"]}`} {
		if err := os.WriteFile(filepath.Join(dir, PendingFile), []byte(bad), 0o640); err != nil {
			t.Fatal(err)
		}
		if _, err := readPending(osFS{}, dir); !errors.Is(err, errCorruptPending) {
			t.Errorf("%s was taken", bad)
		}
	}
}

// TestNilReloaderOwesNothing: files written while Asterisk does not run are
// read at its start, so an Apply without a Reloader clears what was owed.
func TestNilReloaderOwesNothing(t *testing.T) {
	dir := freshFolder(t)
	changed := renderSample(t, func(c *Config) { c.System.ARIPassword = "test-only-new-ari-password" })
	_, _ = Apply(context.Background(), dir, changed, &recordingReloader{fail: map[string]bool{"res_ari.so": true}}, Options{})
	if _, err := Apply(context.Background(), dir, changed, nil, Options{}); err != nil {
		t.Fatal(err)
	}
	if p, err := ReadPending(dir); err != nil || !p.Empty() {
		t.Errorf("owed after an apply without Asterisk: %+v, %v", p, err)
	}
}

// A change of an option Asterisk reads only at start owes a restart,
// although its file reloads (#126). Other changes of the file only reload.
func TestAStartOnlyOptionOwesARestart(t *testing.T) {
	dir := freshFolder(t)
	files := renderSample(t, nil)
	const order = "endpoint_identifier_order = username,ip"
	if !strings.Contains(string(files[FilePJSIP]), order) {
		t.Fatalf("pjsip.conf has no %q", order)
	}
	older := Files{}
	for n, b := range files {
		older[n] = b
	}
	older[FilePJSIP] = []byte(strings.Replace(string(files[FilePJSIP]), order, "endpoint_identifier_order = ip,username", 1))
	ctx := context.Background()
	if _, err := Apply(ctx, dir, older, &recordingReloader{}, Options{}); err != nil {
		t.Fatal(err)
	}
	if _, err := AsteriskStarted(dir, time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	res, err := Apply(ctx, dir, files, &recordingReloader{}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !res.RestartNeeded || !reflect.DeepEqual(res.RestartFiles, []string{FilePJSIP}) || !reflect.DeepEqual(res.Reloaded, []string{"res_pjsip.so"}) {
		t.Fatalf("result %+v, want a reload of res_pjsip.so and a restart for pjsip.conf", res)
	}
	p, err := ReadPending(dir)
	if err != nil || !reflect.DeepEqual(p.RestartFiles, []string{FilePJSIP}) {
		t.Fatalf("pending %+v, %v", p, err)
	}
	if _, err := AsteriskStarted(dir, time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	other := renderSample(t, func(c *Config) { c.System.UserAgent = "NeoPBX test" })
	res, err = Apply(ctx, dir, other, &recordingReloader{}, Options{})
	if err != nil || res.RestartNeeded || !reflect.DeepEqual(res.Reloaded, []string{"res_pjsip.so"}) {
		t.Fatalf("another pjsip.conf change: %+v, %v", res, err)
	}
}

// startDuringRename is a file system on which Asterisk starts while Apply
// renames the files into place: after the first rename of a
// configuration file, before the last.
type startDuringRename struct {
	osFS
	renames   int
	startedAt time.Time
}

func (f *startDuringRename) Rename(from, to string) error {
	err := f.osFS.Rename(from, to)
	if filepath.Base(to) != PendingFile {
		f.renames++
		if f.renames == 1 {
			time.Sleep(2 * time.Millisecond)
			f.startedAt = time.Now()
			time.Sleep(2 * time.Millisecond)
		}
	}
	return err
}

// An Asterisk that started while Apply put the files in place may have
// read old ones: its start does not end what is owed (#127).
func TestAStartWhileFilesAreRenamedEndsNothing(t *testing.T) {
	dir := freshFolder(t)
	files := renderSample(t, func(c *Config) {
		c.System.ExternalAddress = "203.0.113.11"
		c.System.RTPPortEnd = 11999
	})
	fsys := &startDuringRename{}
	if _, err := applyWith(context.Background(), fsys, dir, files, &recordingReloader{fail: map[string]bool{"res_rtp_asterisk.so": true}}, Options{}); err == nil {
		t.Fatal("the failing reload did not fail")
	}
	if fsys.renames < 2 {
		t.Fatalf("%d files renamed, want two or more", fsys.renames)
	}
	p, err := AsteriskStarted(dir, fsys.startedAt)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(p.RestartFiles, []string{FilePJSIPTransport}) || !reflect.DeepEqual(p.Reload, []string{"res_rtp_asterisk.so"}) {
		t.Errorf("a start during the renames ended what is owed: %+v", p)
	}
}

// An Apply that changes only a file that reloads, while a restart is owed,
// does not move the restart's time: a start between the two ends the
// restart (#127).
func TestAReloadOnlyApplyKeepsTheOwedRestartsTime(t *testing.T) {
	dir := freshFolder(t)
	ctx := context.Background()
	restart := renderSample(t, func(c *Config) { c.System.ExternalAddress = "203.0.113.11" })
	if res, err := Apply(ctx, dir, restart, &recordingReloader{}, Options{}); err != nil || !res.RestartNeeded {
		t.Fatalf("%+v, %v", res, err)
	}
	time.Sleep(5 * time.Millisecond)
	started := time.Now() // Asterisk restarts; the server does not hear of it yet.
	time.Sleep(5 * time.Millisecond)
	rtp := renderSample(t, func(c *Config) {
		c.System.ExternalAddress = "203.0.113.11"
		c.System.RTPPortEnd = 11999
	})
	if res, err := Apply(ctx, dir, rtp, &recordingReloader{}, Options{}); err != nil || !reflect.DeepEqual(res.Changes, []Change{{File: FileRTP, Kind: "changed"}}) {
		t.Fatalf("%+v, %v", res, err)
	}
	p, err := AsteriskStarted(dir, started)
	if err != nil || !p.Empty() {
		t.Fatalf("the restart that happened is still owed: %+v, %v", p, err)
	}
}

// holdingReloader holds back the reloads of the modules in hold.
type holdingReloader struct {
	recordingReloader
	hold map[string]bool
}

func (r *holdingReloader) ReloadModule(ctx context.Context, name string) error {
	if r.hold[name] {
		return ErrReloadHeld
	}
	return r.recordingReloader.ReloadModule(ctx, name)
}

// A reload the Reloader holds back on purpose (decision P154) is no error,
// and it stays owed on disk until a later Apply does it, so a restart of
// the server in between does not forget it.
func TestApplyOwesAHeldReloadWithoutAnError(t *testing.T) {
	dir := freshFolder(t)
	blocked := renderSample(t, func(c *Config) { c.ACL = ACL{Deny: []string{"192.0.2.66/32"}} })
	r := &holdingReloader{hold: map[string]bool{"res_pjsip.so": true}}
	res, err := Apply(context.Background(), dir, blocked, r, Options{})
	if err != nil || !reflect.DeepEqual(res.Pending, []string{"res_pjsip.so"}) {
		t.Fatalf("held reload: %v, pending %v", err, res.Pending)
	}
	if p, err := ReadPending(dir); err != nil || !reflect.DeepEqual(p.Reload, []string{"res_pjsip.so"}) {
		t.Fatalf("the held reload is not owed on disk: %+v, %v", p, err)
	}

	// Still held at the next Apply, with the same files
	if res, err := Apply(context.Background(), dir, blocked, r, Options{}); err != nil || !reflect.DeepEqual(res.Pending, []string{"res_pjsip.so"}) {
		t.Fatalf("held again: %v, pending %v", err, res.Pending)
	}

	// Let go: the next Apply does it, and nothing stays owed
	done := &recordingReloader{}
	if res, err := Apply(context.Background(), dir, blocked, done, Options{}); err != nil || len(res.Pending) != 0 {
		t.Fatalf("after the hold: %v, pending %v", err, res.Pending)
	}
	if !reflect.DeepEqual(done.calls, []string{"res_pjsip.so"}) {
		t.Errorf("the owed reload: %v", done.calls)
	}
	if p, err := ReadPending(dir); err != nil || !p.Empty() {
		t.Errorf("still owed after the reload: %+v, %v", p, err)
	}
}
