package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
)

// A restore that brings another server's keys keeps the secret it replaces, as
// one without keys does: the backups without keys from before restore later.
func TestARestoreWithKeysKeepsTheSecretItReplaces(t *testing.T) {
	ctx := t.Context()
	a, b := newInstall(t, "sqlite"), newInstall(t, "sqlite")
	b.setConfig("timezone", "Europe/Berlin")
	before, err := Create(ctx, b.env, CreateOptions{Kind: KindManual})
	if err != nil {
		t.Fatal(err)
	}
	secret := b.read("data/secret")
	if _, err := b.restore(a.made(testPassphrase).Path, StageOptions{Passphrase: testPassphrase}); err != nil {
		t.Fatal(err)
	}
	if b.read("data/secret") != a.read("data/secret") {
		t.Fatal("the backup's secret is not in place")
	}
	if _, err := b.restore(before.Path, StageOptions{}); err != nil {
		t.Fatalf("a backup from before: %v", err)
	}
	if b.read("data/secret") != secret || b.config("timezone") != "Europe/Berlin" {
		t.Error("the server is not as it was before")
	}
}

// A copy that stops half way, as on a full disk, leaves nothing beside the
// folder it was for.
func TestARestoreThatStopsWhileItCopiesLeavesNothing(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads every file")
	}
	ctx := t.Context()
	in := newInstall(t, "sqlite")
	for _, n := range []string{"a.conf", "b.conf"} {
		writeFile(t, filepath.Join(in.dir, "etc/custom", n), "; "+n)
	}
	s, err := Stage(ctx, in.env, in.made("").Path, StageOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(s.Dir, "files/asterisk_custom/b.conf"), 0); err != nil {
		t.Fatal(err)
	}
	if _, err := Prepare(ctx, in.env, s, "", Request{}); err == nil {
		t.Fatal("the copy did not stop")
	}
	if left, _ := filepath.Glob(filepath.Join(in.dir, "*", "*"+stagedSuffix)); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

// The backup a standby server takes over with stays: nobody deletes it, and
// the standby's own schedule neither removes nor counts it.
func TestTheBackupAStandbyTakesOverWithStays(t *testing.T) {
	ctx := t.Context()
	in, active := newInstall(t, "sqlite"), newInstall(t, "sqlite")
	mc := clock.NewManual(time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC))
	active.env.Now = mc.Now
	kept, err := Create(ctx, active.env, CreateOptions{Kind: KindScheduled, Dir: in.cfg().BackupDir})
	if err != nil {
		t.Fatal(err)
	}
	id, was := kept.Manifest.ID, StandbyBackup
	StandbyBackup = func(_ context.Context, db *store.DB) (string, error) {
		if db != in.env.Store {
			return "", nil
		}
		return id, nil
	}
	t.Cleanup(func() { StandbyBackup = was })
	s := newService(t, in, mc, &notes{})
	if _, err := s.SetSchedule(ctx, Schedule{Enabled: true, Frequency: Daily, Time: "02:30", KeepCount: 2}, nil); err != nil {
		t.Fatal(err)
	}
	s.Start(ctx)
	mc.Advance(4 * 24 * time.Hour)
	list, err := List(in.cfg().BackupDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 || list[2].Manifest.ID != id {
		t.Errorf("%d backups stay, want the standby's and two of the schedule", len(list))
	}
	if err := s.DeleteBackup(ctx, id); !errors.Is(err, ErrUsedByStandby) {
		t.Errorf("deleting it: %v", err)
	}
	if err := s.DeleteBackup(ctx, list[0].Manifest.ID); err != nil {
		t.Errorf("deleting another one: %v", err)
	}
	id = ""
	if err := s.DeleteBackup(ctx, kept.Manifest.ID); err != nil {
		t.Errorf("deleting it once it is not used: %v", err)
	}
}

// What the swap or its copies would stop at is found before: a disk without
// room, and a folder that is a mounted drive. The check leaves nothing behind.
func TestTheCheckBeforeATakeoverFindsAFullDiskAndAMountedFolder(t *testing.T) {
	ctx := t.Context()
	in := newInstall(t, "sqlite")
	custom := filepath.Join(in.dir, "etc/custom")
	writeFile(t, filepath.Join(custom, "a.conf"), "; a")
	s, err := Stage(ctx, in.env, in.made("").Path, StageOptions{})
	if err != nil {
		t.Fatal(err)
	}
	wasDisk, wasMount := diskOf, mountPoint
	t.Cleanup(func() { diskOf, mountPoint = wasDisk, wasMount })
	for _, c := range []struct {
		what    string
		free    int64
		mounted string
		ok      bool
	}{
		{"as it is", 1 << 40, "", true},
		{"a full disk", 1000, "", false},
		{"a mounted folder", 1 << 40, custom, false},
	} {
		diskOf = func(string) *disk { return &disk{dev: 1, free: c.free} }
		mountPoint = func(dir string) bool { return dir == c.mounted }
		err := CheckPrepare(in.env, s)
		if (err == nil) != c.ok || c.free == 1000 && !errors.Is(err, ErrNoSpace) {
			t.Errorf("%s: %v", c.what, err)
		}
	}
	for _, dir := range []string{"data", "etc"} {
		if left, _ := filepath.Glob(filepath.Join(in.dir, dir, ".neopbx-check-*")); len(left) != 0 {
			t.Errorf("left behind: %v", left)
		}
	}
}

// The other server of a takeover has the same secret. Its backups on a target
// go once enough of this server's are newer, and push none of them out.
func TestTheOtherServersBackupsPushNoneOut(t *testing.T) {
	ctx := t.Context()
	in := newInstall(t, "sqlite")
	mc := clock.NewManual(time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC))
	s := newService(t, in, mc, &notes{})
	other, cfg := in.env, *in.cfg()
	cfg.DataDir = t.TempDir()
	writeFile(t, filepath.Join(cfg.DataDir, "secret"), in.read("data/secret"))
	other.Config = &cfg
	set := target.Settings{Kind: target.KindFolder, Path: t.TempDir()}
	made := func(env Env) string {
		t.Helper()
		mc.Advance(time.Hour)
		env.Now = mc.Now
		info, err := Create(ctx, env, CreateOptions{Kind: KindScheduled, Dir: set.Path})
		if err != nil {
			t.Fatal(err)
		}
		return FileName(info.Manifest.ID)
	}
	old := made(other)
	made(in.env)
	made(in.env)
	made(other)
	made(other)
	tg, err := target.Open(ctx, set, target.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer tg.Close()
	if got, err := s.expiredOn(ctx, tg, 2, 0); err != nil || !slices.Equal(got, []string{old}) {
		t.Errorf("%v go, %v, want only %s", got, err, old)
	}
}

// A disk that is full while a backup is unpacked is no damaged backup: a
// standby would leave it out for an older one, and the admin look at the file.
func TestAFullDiskIsNoDamagedBackup(t *testing.T) {
	in := newInstall(t, "sqlite")
	path := in.made("").Path
	was := stagedFile
	t.Cleanup(func() { stagedFile = was })
	stagedFile = func(string) (*os.File, error) { return os.OpenFile("/dev/full", os.O_WRONLY, 0) }
	if _, err := Stage(t.Context(), in.env, path, StageOptions{}); !errors.Is(err, ErrNoSpace) || errors.Is(err, ErrCorrupt) {
		t.Errorf("a full disk: %v", err)
	}
	stagedFile = was
	if _, err := Stage(t.Context(), in.env, path, StageOptions{}); err != nil {
		t.Errorf("with room again: %v", err)
	}
}
