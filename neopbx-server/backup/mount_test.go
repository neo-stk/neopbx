package backup

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
)

// A folder where a drive is mounted cannot be renamed, so a restore moves the
// backup's files into it: over damaged ones, beside those made since, and only
// once the restore is committed. One that is rolled back leaves the drive as it
// was, and one that stops in between goes on (#2916). The half of a file that
// is still written is in no backup.
func TestARestoreIntoAFolderWhereADriveIsMounted(t *testing.T) {
	ctx := context.Background()
	Register(Item{Name: "drive_test", Group: "drive", Dir: true, Optional: true, KeepNewer: true, Settled: time.Minute,
		Path: func(cfg *config.Config) string { return filepath.Join(cfg.DataDir, "drive") }})
	defer unregister("drive_test")
	defer func(f func(string) bool) { mountPoint = f }(mountPoint)
	mountPoint = func(dir string) bool { return filepath.Base(dir) == "drive" }

	in := newInstall(t, "sqlite")
	drive := filepath.Join(in.dir, "data/drive")
	write := func(name, content string, age time.Duration) {
		t.Helper()
		path := filepath.Join(drive, name)
		writeFile(t, path, content)
		if err := os.Chtimes(path, time.Now().Add(-age), time.Now().Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	write("1/lost.mp4", "backup", time.Hour)
	write("1/damaged.mp4", "backup", time.Hour)
	write("running.mp4", "half", 0)
	info, err := Create(ctx, in.env, CreateOptions{Passphrase: testPassphrase})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(drive, "1/lost.mp4")); err != nil {
		t.Fatal(err)
	}
	write("1/damaged.mp4", "damaged", 0)
	write("running.mp4", "whole", 0)
	write("since.mp4", "since", 0)
	before, err := os.Stat(drive)
	if err != nil {
		t.Fatal(err)
	}
	holds := func(when, lost, damaged string) {
		t.Helper()
		for name, want := range map[string]string{"1/lost.mp4": lost, "1/damaged.mp4": damaged, "running.mp4": "whole", "since.mp4": "since"} {
			if raw, _ := os.ReadFile(filepath.Join(drive, name)); string(raw) != want {
				t.Errorf("%s: %s says %q, want %q", when, name, raw, want)
			}
		}
		if now, err := os.Stat(drive); err != nil || !os.SameFile(before, now) {
			t.Errorf("%s: the drive's folder was replaced: %v", when, err)
		}
		if list, _ := filepath.Glob(filepath.Join(in.dir, "data/drive*")); len(list) != 1 {
			t.Errorf("%s: beside the drive are %v", when, list)
		}
	}
	prepare := func() {
		t.Helper()
		s, err := Stage(ctx, in.env, info.Path, StageOptions{Passphrase: testPassphrase})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Prepare(ctx, in.env, s, "", Request{}); err != nil {
			t.Fatal(err)
		}
		in.close()
	}
	stop := func(at string, how func() error) {
		failpoint = func(step string) error {
			if strings.HasPrefix(step, at) {
				return how()
			}
			return nil
		}
		defer func() { failpoint = nil; _ = recover() }()
		_, _ = Apply(ctx, in.env)
	}

	prepare()
	stop("swap database", func() error { return os.ErrInvalid })
	holds("rolled back", "", "damaged")
	if _, err := os.Stat(filepath.Join(drive, stagedInside)); !os.IsNotExist(err) {
		t.Errorf("the staged files stay on the drive: %v", err)
	}
	in.open()

	prepare()
	stop("inside drive_test", func() error { panic("crash") })
	holds("stopped in between", "", "damaged")
	if res, err := Apply(ctx, in.env); err != nil || res == nil {
		t.Fatalf("the start after the crash: %v, %v", res, err)
	}
	in.open()
	holds("restored", "backup", "backup")
	if _, err := os.Stat(filepath.Join(drive, stagedInside)); !os.IsNotExist(err) {
		t.Errorf("the staged files stay on the drive: %v", err)
	}
}
