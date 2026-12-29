package backup

import (
	"context"
	"errors"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/serverzone"
)

func TestScheduleNextRun(t *testing.T) {
	t.Parallel()
	berlin, _ := time.LoadLocation("Europe/Berlin")
	at := time.Date(2026, 12, 5, 14, 10, 0, 0, time.UTC) // a Saturday, 15:10 in Berlin
	cases := []struct {
		s    Schedule
		want time.Time
	}{
		{Schedule{Frequency: Daily, Time: "02:30"}, time.Date(2026, 12, 6, 1, 30, 0, 0, time.UTC)},
		{Schedule{Frequency: Daily, Time: "15:30"}, time.Date(2026, 12, 5, 14, 30, 0, 0, time.UTC)},
		{Schedule{Frequency: Hourly, Time: "00:05"}, time.Date(2026, 12, 5, 15, 5, 0, 0, time.UTC)},
		{Schedule{Frequency: Hourly, Time: "00:45"}, time.Date(2026, 12, 5, 14, 45, 0, 0, time.UTC)},
		{Schedule{Frequency: Weekly, Time: "03:00", Weekday: 1}, time.Date(2026, 12, 7, 2, 0, 0, 0, time.UTC)},
		{Schedule{Frequency: Weekly, Time: "16:00", Weekday: 6}, time.Date(2026, 12, 5, 15, 0, 0, 0, time.UTC)},
	}
	for _, c := range cases {
		if got := c.s.Next(at, berlin); !got.Equal(c.want) {
			t.Errorf("%+v: next %s, want %s", c.s, got.UTC(), c.want)
		}
	}
	// Summer time starts on 2027-03-28 at 02:00 in Berlin: a 02:30 run
	// that day moves to 03:30 local time.
	got := Schedule{Frequency: Daily, Time: "02:30"}.Next(time.Date(2027, 3, 27, 12, 0, 0, 0, time.UTC), berlin)
	if want := time.Date(2027, 3, 28, 1, 30, 0, 0, time.UTC); !got.Equal(want) {
		t.Errorf("next over the change to summer time: %s, want %s", got.UTC(), want)
	}
	bad := []Schedule{
		{Frequency: "monthly", Time: "02:30", KeepCount: 1},
		{Frequency: Daily, Time: "24:00", KeepCount: 1},
		{Frequency: Daily, Time: "02:30"},
		{Frequency: Weekly, Time: "02:30", Weekday: 7, KeepCount: 1},
	}
	for _, s := range bad {
		if err := s.Check(); err == nil {
			t.Errorf("%+v was taken", s)
		}
	}
}

// How far back the kept backups go decides whether a change of the schedule
// keeps less (#2821).
func TestHowFarBackAScheduleReaches(t *testing.T) {
	t.Parallel()
	const day = 24 * time.Hour
	for _, c := range []struct {
		s    Schedule
		want time.Duration
	}{
		{Schedule{Frequency: Hourly, KeepCount: 7, KeepDays: 30}, 7 * time.Hour},
		{Schedule{Frequency: Daily, KeepCount: 7, KeepDays: 30}, 7 * day},
		{Schedule{Frequency: Weekly, KeepCount: 7, KeepDays: 30}, 30 * day},
		{Schedule{Frequency: Weekly, KeepCount: 7}, 49 * day},
		{Schedule{Frequency: Hourly, KeepDays: 30}, 30 * day},
	} {
		if got := c.s.Reach(); got != c.want {
			t.Errorf("%+v reaches %s back, want %s", c.s, got, c.want)
		}
	}
}

func TestExpiredNamesKeepTheNewestScheduledBackups(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 10, 3, 0, 0, 0, time.UTC)
	names := []string{
		"neopbx-20261209-023000-scheduled-aaaaaa.tar",
		"neopbx-20261208-023000-scheduled-bbbbbb.tar",
		"neopbx-20261207-023000-scheduled-cccccc.tar",
		"neopbx-20261101-023000-manual-dddddd.tar",
		"notes.txt",
	}
	got := expiredNames(names, nil, 2, 0, now)
	if len(got) != 1 || got[0] != names[2] {
		t.Errorf("keep two: %v", got)
	}
	got = expiredNames(names, nil, 10, 60*time.Hour, now)
	if len(got) != 1 || got[0] != names[2] {
		t.Errorf("keep 60 hours: %v", got)
	}
}

type notes struct {
	mu  sync.Mutex
	ops []Operation
}

func (n *notes) add(op Operation) {
	n.mu.Lock()
	n.ops = append(n.ops, op)
	n.mu.Unlock()
}

func newService(t *testing.T, in *install, c clock.Clock, n *notes) *Service {
	t.Helper()
	secret, _ := in.cfg().LoadSecret()
	sealer, err := auth.NewSealer(secret)
	if err != nil {
		t.Fatal(err)
	}
	s := NewService(Options{Env: in.env, Sealer: sealer, Clock: c, Notify: n.add})
	t.Cleanup(s.Stop)
	return s
}

func TestTheScheduleRunsBackupsCopiesThemAndKeepsOnlyTheNewest(t *testing.T) {
	t.Parallel()
	defer serverzone.Swap(time.UTC)()
	ctx := context.Background()
	in := newInstall(t, "sqlite")
	mc := clock.NewManual(time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC))
	n := &notes{}
	s := newService(t, in, mc, n)

	offsite := t.TempDir()
	good, err := s.CreateTarget(ctx, "NAS", true, target.Settings{Kind: target.KindFolder, Path: offsite})
	if err != nil {
		t.Fatal(err)
	}
	// A file where the folder should be: every upload there fails
	blocked := filepath.Join(t.TempDir(), "file")
	writeFile(t, blocked, "x")
	broken, err := s.CreateTarget(ctx, "Broken", true, target.Settings{Kind: target.KindFolder, Path: filepath.Join(blocked, "sub")})
	if err != nil {
		t.Fatal(err)
	}
	pass := testPassphrase
	sch := Schedule{Enabled: true, Frequency: Daily, Time: "02:30", KeepCount: 2, TargetIDs: []int64{good.ID}}
	if _, err := s.SetSchedule(ctx, sch, &pass); err != nil {
		t.Fatal(err)
	}
	s.Start(ctx)
	if _, _, next := s.Status(); !next.Equal(time.Date(2026, 12, 6, 2, 30, 0, 0, time.UTC)) {
		t.Fatalf("next run %s", next)
	}
	mc.Advance(3 * 24 * time.Hour)

	list, err := List(in.cfg().BackupDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("%d backups are kept, want 2", len(list))
	}
	for _, b := range list {
		if b.Manifest.Kind != KindScheduled || !b.Manifest.Encrypted || !b.Manifest.Has(ContentKeys) || !b.Manifest.OverdueAt.Equal(b.Manifest.CreatedAt.Add(26*time.Hour)) {
			t.Errorf("backup %+v", b.Manifest)
		}
	}
	if list[0].Manifest.CreatedAt.Format(time.RFC3339) != "2026-12-08T02:30:00Z" {
		t.Errorf("the newest backup is from %s", list[0].Manifest.CreatedAt)
	}
	copies, _ := filepath.Glob(filepath.Join(offsite, "*.tar"))
	if len(copies) != 2 {
		t.Errorf("the target holds %d copies, want 2", len(copies))
	}
	if len(n.ops) != 0 {
		t.Errorf("notified of %d failures", len(n.ops))
	}
	_, last, next := s.Status()
	if last == nil || last.State != "succeeded" || last.Trigger != "schedule" || len(last.Uploads) != 1 || !last.Uploads[0].OK {
		t.Errorf("last operation %+v", last)
	}
	if !next.Equal(time.Date(2026, 12, 9, 2, 30, 0, 0, time.UTC)) {
		t.Errorf("next run %s", next)
	}

	// A target that fails: the backup is made, the failure notified and
	// written to the audit log and the target.
	sch.TargetIDs = []int64{good.ID, broken.ID}
	if _, err := s.SetSchedule(ctx, sch, nil); err != nil {
		t.Fatal(err)
	}
	mc.Advance(24 * time.Hour)
	if len(n.ops) != 1 || n.ops[0].State != "succeeded" || n.ops[0].Uploads[1].OK {
		t.Fatalf("notifications %+v", n.ops)
	}
	row, _ := s.Target(ctx, broken.ID)
	if row.LastError == "" {
		t.Errorf("the target does not show its error")
	}
	rows, total, err := auditlog.List(ctx, in.env.Store, auditlog.Filter{}, 50, 0)
	if err != nil {
		t.Fatal(err)
	}
	actions := map[string]int{}
	for _, r := range rows {
		actions[r.Action]++
	}
	if actions["backup.created"] != 4 || actions["backup.upload_failed"] != 1 {
		t.Errorf("audit log (%d): %v", total, actions)
	}

	// A schedule turned off makes no more backups
	sch.Enabled = false
	if _, err := s.SetSchedule(ctx, sch, nil); err != nil {
		t.Fatal(err)
	}
	mc.Advance(3 * 24 * time.Hour)
	list, _ = List(in.cfg().BackupDir)
	if len(list) != 2 || list[0].Manifest.CreatedAt.Day() != 9 {
		t.Errorf("after turning it off: %d backups, newest %s", len(list), list[0].Manifest.CreatedAt)
	}
	if err := s.DeleteTarget(ctx, signinproof.ForTest(), broken.ID); err == nil {
		t.Errorf("a target the schedule uses was deleted")
	}
}

func TestAScheduledRunWhileAnotherRunsIsReported(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	in := newInstall(t, "sqlite")
	n := &notes{}
	s := newService(t, in, clock.NewManual(time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)), n)
	if _, err := s.begin("backup", "manual", auditlog.Actor{}); err != nil {
		t.Fatal(err)
	}
	s.RunScheduled(ctx)
	if len(n.ops) != 1 || n.ops[0].ErrorCode != "backup_busy" {
		t.Errorf("notifications %+v", n.ops)
	}
}

// A schedule that cannot be read when its run is due is reported, and is
// armed again once it can be read.
func TestAScheduleThatCannotBeReadIsReportedAndArmedAgain(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	in := newInstall(t, "sqlite")
	n := &notes{}
	mc := clock.NewManual(time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC))
	s := newService(t, in, mc, n)
	if _, err := s.SetSchedule(ctx, Schedule{Enabled: true, Frequency: Daily, Time: "02:30", KeepCount: 2}, nil); err != nil {
		t.Fatal(err)
	}
	_, _, due := s.Status()
	rename := func(from, to string) {
		t.Helper()
		if _, err := in.env.Store.Exec(ctx, "ALTER TABLE "+from+" RENAME TO "+to); err != nil {
			t.Fatal(err)
		}
	}
	rename("server_config", "server_config_away")
	mc.Set(due)
	if len(n.ops) != 1 || n.ops[0].State != "failed" || n.ops[0].Trigger != "schedule" {
		t.Errorf("notifications %+v, want one failed run", n.ops)
	}
	mc.Advance(rearmRetry)
	rename("server_config_away", "server_config")
	mc.Advance(rearmRetry)
	if _, _, next := s.Status(); !next.Equal(due.Add(24 * time.Hour)) {
		t.Errorf("the next run is at %s, want a day after %s", next, due)
	}
	if len(n.ops) != 1 {
		t.Errorf("notifications %+v, want one", n.ops)
	}
}

func TestTargetSecretsAreSealedAndKeptWhenLeftEmpty(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	in := newInstall(t, "sqlite")
	s := newService(t, in, clock.Real(), &notes{})
	st := target.Settings{Kind: target.KindS3, Endpoint: "https://s3.example.net", Bucket: "pbx-backups", AccessKeyID: "AKID", SecretAccessKey: "very secret"}
	row, err := s.CreateTarget(ctx, "Offsite", true, st)
	if err != nil {
		t.Fatal(err)
	}
	var raw string
	if err := in.env.Store.QueryRow(ctx, `SELECT settings || secrets FROM backup_targets WHERE id = ?`, row.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(raw, "very secret") {
		t.Errorf("the secret key is stored in the open: %s", raw)
	}
	st.SecretAccessKey = ""
	st.Bucket = "pbx-backups-2"
	row, err = s.UpdateTarget(ctx, signinproof.ForTest(), row.ID, "Offsite", true, st)
	if err != nil {
		t.Fatal(err)
	}
	if row.Settings.SecretAccessKey != "very secret" || row.Settings.Bucket != "pbx-backups-2" {
		t.Errorf("after the update: %+v", row.Settings)
	}
	if _, err := s.CreateTarget(ctx, "offsite", true, st); err == nil {
		t.Errorf("a second target with the same name was taken")
	}
	// Another endpoint does not get the stored secret
	st.Endpoint = "https://s3.attacker.example"
	var se *target.SettingsError
	if _, err := s.UpdateTarget(ctx, signinproof.ForTest(), row.ID, "Offsite", true, st); !errors.As(err, &se) || se.Field != "secret_access_key" {
		t.Errorf("the stored secret key went along to another endpoint: %v", err)
	}
}

func TestAnSFTPPasswordStaysOnlyWithItsServer(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	in := newInstall(t, "sqlite")
	s := newService(t, in, clock.Real(), &notes{})
	st := target.Settings{Kind: target.KindSFTP, Host: "nas.fernhill.example", User: "backup", Password: "nas password", Folder: "pbx"}
	row, err := s.CreateTarget(ctx, "NAS", true, st)
	if err != nil {
		t.Fatal(err)
	}
	st.Password = ""
	st.Folder = "pbx-2"
	row, err = s.UpdateTarget(ctx, signinproof.ForTest(), row.ID, "NAS", true, st)
	if err != nil || row.Settings.Password != "nas password" {
		t.Fatalf("another folder on the same server: %v %+v", err, row.Settings)
	}
	for name, change := range map[string]func(*target.Settings){
		"host": func(s *target.Settings) { s.Host = "ssh.attacker.example" },
		"port": func(s *target.Settings) { s.Port = 2222 },
		"user": func(s *target.Settings) { s.User = "someone" },
	} {
		next := st
		change(&next)
		var se *target.SettingsError
		if _, err := s.UpdateTarget(ctx, signinproof.ForTest(), row.ID, "NAS", true, next); !errors.As(err, &se) || se.Field != "password" {
			t.Errorf("another %s kept the password: %v", name, err)
		}
	}
	if got, _ := s.Target(ctx, row.ID); got.Settings.Host != "nas.fernhill.example" || got.Settings.Password != "nas password" {
		t.Errorf("a refused change was stored: %+v", got.Settings)
	}
}

// With NEOPBX_BACKUP_SCHEDULE=off the schedule keeps its next run, for the
// page, but its times pass without a backup.
func TestAScheduleThatIsOffMakesNoBackup(t *testing.T) {
	t.Parallel()
	defer serverzone.Swap(time.UTC)()
	ctx := context.Background()
	in := newInstall(t, "sqlite")
	in.cfg().BackupScheduleOff = true
	mc := clock.NewManual(time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC))
	s := newService(t, in, mc, &notes{})
	if _, err := s.SetSchedule(ctx, Schedule{Enabled: true, Frequency: Daily, Time: "02:30", KeepCount: 2}, nil); err != nil {
		t.Fatal(err)
	}
	s.Start(ctx)
	if _, _, next := s.Status(); !next.Equal(time.Date(2026, 12, 6, 2, 30, 0, 0, time.UTC)) {
		t.Fatalf("next run %s", next)
	}
	mc.Advance(3 * 24 * time.Hour)
	list, err := List(in.cfg().BackupDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 0 {
		t.Fatalf("%d backups made by a schedule that is off", len(list))
	}
	if _, _, next := s.Status(); !next.Equal(time.Date(2026, 12, 9, 2, 30, 0, 0, time.UTC)) {
		t.Fatalf("next run after three days %s", next)
	}
}

// The chat archive asks the schedule's passphrase every run and writes
// plain files when there is none: a passphrase sealed with another
// server's secret is an error, never "", so the archive stops instead.
func TestASchedulePassphraseThatDoesNotOpenIsAnError(t *testing.T) {
	ctx := context.Background()
	in := newInstall(t, "sqlite")
	s := newService(t, in, clock.NewManual(time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)), &notes{})
	if got, err := s.SchedulePassphrase(ctx); got != "" || err != nil {
		t.Errorf("without a passphrase: %q %v", got, err)
	}
	pass := testPassphrase
	if _, err := s.SetSchedule(ctx, Schedule{Frequency: Daily, Time: "02:30", KeepCount: 2}, &pass); err != nil {
		t.Fatal(err)
	}
	if got, err := s.SchedulePassphrase(ctx); got != testPassphrase || err != nil {
		t.Errorf("the passphrase: %q %v", got, err)
	}
	other, err := auth.NewSealer(strings.Repeat("b", 64))
	if err != nil {
		t.Fatal(err)
	}
	restored := NewService(Options{Env: in.env, Sealer: other, Clock: clock.NewManual(time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC))})
	t.Cleanup(restored.Stop)
	if got, err := restored.SchedulePassphrase(ctx); err == nil || got != "" {
		t.Errorf("a passphrase sealed with another secret: %q %v, want an error", got, err)
	}
}

// A scheduled run that cannot read the schedule's passphrase fails and
// makes no backup.
func TestAScheduledRunWithoutItsPassphraseReadMakesNoBackup(t *testing.T) {
	ctx := context.Background()
	in := newInstall(t, "sqlite")
	n := &notes{}
	s := newService(t, in, clock.NewManual(time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)), n)
	pass := testPassphrase
	if _, err := s.SetSchedule(ctx, Schedule{Frequency: Daily, Time: "02:30", KeepCount: 2}, &pass); err != nil {
		t.Fatal(err)
	}
	// The settings cannot be read for one statement, the second read: the
	// first is the schedule itself
	db, reads, inside := in.env.Store, 0, false
	rename := func(from, to string) {
		inside = true
		defer func() { inside = false }()
		if _, err := db.Exec(ctx, "ALTER TABLE "+from+" RENAME TO "+to); err != nil {
			t.Error(err)
		}
	}
	away := false
	defer db.SetQueryHook(func(_ context.Context, query string) {
		switch {
		case inside:
		case away:
			rename("server_config_away", "server_config")
			away = false
		case strings.Contains(query, "FROM server_config"):
			if reads++; reads == 2 {
				rename("server_config", "server_config_away")
				away = true
			}
		}
	})()
	s.RunScheduled(ctx)
	if len(n.ops) != 1 || n.ops[0].State != "failed" {
		t.Errorf("notifications %+v, want one failed run", n.ops)
	}
	if list, err := List(in.cfg().BackupDir); err != nil || len(list) != 0 {
		t.Errorf("backups %+v %v, want none", list, err)
	}
}

// An operation is over only once it is saved: whoever reads that a restore
// ended and stops the server finds it again at the next start (#2647). The
// store is slow here because another transaction holds the same setting.
func TestAnOperationIsOverOnlyOnceItIsSaved(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	in := newInstall(t, "sqlite")
	s := newService(t, in, clock.NewManual(time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)), &notes{})
	op, err := s.begin("restore", "manual", auditlog.Actor{})
	if err != nil {
		t.Fatal(err)
	}
	finished := make(chan struct{})
	if err := in.env.Store.InTx(ctx, func(tx *store.Tx) error {
		go func() { defer close(finished); s.finish(ctx, op, nil) }()
		for end := time.Now().Add(300 * time.Millisecond); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			if running, last, _ := s.Status(); running == nil || last != nil {
				t.Errorf("over before it is saved: running %+v, last %+v", running, last)
				break
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	<-finished
	if running, last, _ := s.Status(); running != nil || last == nil || last.State != "succeeded" {
		t.Errorf("after the save: running %+v, last %+v", running, last)
	}
	if raw, ok, err := in.env.Store.GetConfig(ctx, keyLastOperation); err != nil || !ok || !strings.Contains(raw, op.ID) {
		t.Errorf("saved: %q %v %v", raw, ok, err)
	}
}

// Two targets at one place share their files, so a second one is refused
// (#2833). Two that were saved before stay as they are and can be changed.
func TestASecondTargetAtTheSamePlaceIsRefused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	in := newInstall(t, "sqlite")
	s := newService(t, in, clock.Real(), &notes{})
	proof := signinproof.ForTest()
	folder := func(path string) target.Settings { return target.Settings{Kind: target.KindFolder, Path: path} }
	first, err := s.CreateTarget(ctx, "NAS", false, folder("/mnt/nas"))
	if err != nil {
		t.Fatal(err)
	}
	refused := func(what string, err error) {
		t.Helper()
		var same *SamePlaceError
		if !errors.As(err, &same) || same.Target != "NAS" {
			t.Errorf("%s: %v", what, err)
		}
	}
	_, err = s.CreateTarget(ctx, "NAS again", true, folder("/mnt/nas/"))
	refused("a second one", err)
	second, err := s.CreateTarget(ctx, "Office", true, folder("/mnt/office"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.UpdateTarget(ctx, proof, second.ID, "Office", true, folder("/mnt//nas"))
	refused("one pointed there", err)
	if _, err := s.UpdateTarget(ctx, proof, first.ID, "NAS", true, folder("/mnt/nas/")); err != nil {
		t.Errorf("the first one: %v", err)
	}
	if _, err := in.env.Store.Exec(ctx, `UPDATE backup_targets SET settings = '{"path":"/mnt/nas"}' WHERE id = ?`, second.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateTarget(ctx, proof, second.ID, "Renamed", false, folder("/mnt/nas")); err != nil {
		t.Errorf("one that was there before: %v", err)
	}
}

// A standby goes on waiting for the schedule's next backup after one made by
// hand, but only on a target the schedule sends to.
func TestABackupByHandSaysWhetherTheScheduleHasANextOne(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	in := newInstall(t, "sqlite")
	s := newService(t, in, clock.NewManual(time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)), &notes{})
	var ids []int64
	for _, name := range []string{"NAS", "Other"} {
		row, err := s.CreateTarget(ctx, name, true, target.Settings{Kind: target.KindFolder, Path: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, row.ID)
	}
	for _, c := range []struct {
		what    string
		on, off bool
		to      []int64
		want    time.Duration
	}{
		{"to the schedule's target", true, false, ids[:1], 8 * 24 * time.Hour},
		{"to another one too", true, false, ids, 0},
		{"with the schedule off", false, false, ids[:1], 0},
		{"with all schedules off in the settings", true, true, ids[:1], 0},
	} {
		if _, err := s.SetSchedule(ctx, Schedule{Enabled: c.on, Frequency: Weekly, Time: "02:30", KeepCount: 2, TargetIDs: ids[:1]}, nil); err != nil {
			t.Fatal(err)
		}
		in.cfg().BackupScheduleOff = c.off
		if _, err := s.StartBackup(ctx, BackupRequest{TargetIDs: c.to}, auditlog.Actor{}); err != nil {
			t.Fatal(err)
		}
		s.wg.Wait()
		_, last, _ := s.Status()
		info, err := Get(in.cfg().BackupDir, last.BackupID)
		if err != nil {
			t.Fatal(err)
		}
		var got time.Duration
		if m := info.Manifest; !m.OverdueAt.IsZero() {
			got = m.OverdueAt.Sub(m.CreatedAt)
		}
		if got != c.want {
			t.Errorf("%s: %v, want %v", c.what, got, c.want)
		}
	}
}

// While another server has taken over, the schedule makes no backups: a third
// one that waits for them would take the old data. It goes on afterwards.
func TestAPausedScheduleMakesNoBackups(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	in := newInstall(t, "sqlite")
	mc := clock.NewManual(time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC))
	secret, _ := in.cfg().LoadSecret()
	sealer, err := auth.NewSealer(secret)
	if err != nil {
		t.Fatal(err)
	}
	var paused atomic.Bool
	paused.Store(true)
	s := NewService(Options{Env: in.env, Sealer: sealer, Clock: mc, Paused: paused.Load})
	t.Cleanup(s.Stop)
	if _, err := s.SetSchedule(ctx, Schedule{Enabled: true, Frequency: Hourly, Time: "00:30", KeepCount: 9}, nil); err != nil {
		t.Fatal(err)
	}
	s.Start(ctx)
	count := func() int {
		list, err := List(in.cfg().BackupDir)
		if err != nil {
			t.Fatal(err)
		}
		return len(list)
	}
	mc.Advance(3 * time.Hour)
	if n := count(); n != 0 {
		t.Errorf("%d backups while paused", n)
	}
	paused.Store(false)
	mc.Advance(2 * time.Hour)
	if n := count(); n != 2 {
		t.Errorf("%d backups in the two hours after, want 2", n)
	}
}
