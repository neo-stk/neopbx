package backup

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target/targettest"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
)

// The schedules of two servers with one id sign alike, so neither removes an
// old backup on a target both use until an admin says which goes on, also on an
// object storage (#2924).
func TestSchedulesOfTwoServersWithOneIDRemoveNoBackup(t *testing.T) {
	for kind, set := range map[string]target.Settings{
		"folder": {Kind: target.KindFolder, Path: t.TempDir()},
		"sftp":   targettest.SFTP(t, t.TempDir()),
		"s3":     targettest.NewS3(t, "backups").Settings,
	} {
		t.Run(kind, func(t *testing.T) {
			in := newInstall(t, "sqlite")
			mc := clock.NewManual(time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC))
			first := newService(t, in, mc, &notes{})
			row, err := first.CreateTarget(t.Context(), "NAS", true, set)
			if err != nil {
				t.Fatal(err)
			}
			// The second has the first one's database and secret, and a data
			// folder without the marks
			second, cfg := newService(t, in, mc, &notes{}), *in.env.Config
			cfg.DataDir = t.TempDir()
			secret, err := in.cfg().LoadSecret()
			if err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(cfg.DataDir, "secret"), secret+"\n")
			second.env.Config = &cfg
			run := func(when string, s *Service, want int) {
				t.Helper()
				mc.Advance(time.Minute)
				env := s.env
				env.Now = mc.Now
				info, err := Create(t.Context(), env, CreateOptions{Kind: KindScheduled, Dir: t.TempDir()})
				if err != nil {
					t.Fatal(err)
				}
				if err := s.upload(t.Context(), row, info, true, 1, 0); err != nil {
					t.Fatalf("%s: %v", when, err)
				}
				tg, err := target.Open(t.Context(), set, target.Options{})
				if err != nil {
					t.Fatal(err)
				}
				defer tg.Close()
				if list, err := tg.List(t.Context()); err != nil || len(list) != want {
					t.Errorf("%s: the target holds %d backups, %v, want %d", when, len(list), err, want)
				}
			}
			run("alone", first, 1)
			run("alone again", first, 1)
			run("the second one", second, 2)
			run("the first one beside it", first, 3)
			if _, err := second.TakeOverTarget(t.Context(), row.ID); err != nil {
				t.Fatal(err)
			}
			run("the first one after the word for the second", first, 4)
			run("the second one after the word", second, 1)
		})
	}
}
