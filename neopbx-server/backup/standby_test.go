package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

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
