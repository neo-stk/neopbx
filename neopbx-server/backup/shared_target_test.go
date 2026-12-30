package backup

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target/targettest"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/serverzone"
)

// The schedules of two servers on one target each count and remove only the
// backups that server made (#2915): not the other's, also when those are newer,
// and none that does not read. One the server made before backups were signed
// goes too, but does not count as one of those to keep.
func TestServersOnOneTargetRemoveOnlyTheirOwnBackups(t *testing.T) {
	defer serverzone.Swap(time.UTC)()
	for kind, make := range map[string]func(t *testing.T) (set target.Settings, put func(path string), names func() []string){
		"folder": func(t *testing.T) (target.Settings, func(string), func() []string) {
			dir := t.TempDir()
			return target.Settings{Kind: target.KindFolder, Path: dir}, func(path string) { put(t, dir, path) }, func() []string { return tarsIn(dir) }
		},
		"sftp": func(t *testing.T) (target.Settings, func(string), func() []string) {
			dir := t.TempDir()
			return targettest.SFTP(t, dir), func(path string) { put(t, dir, path) }, func() []string { return tarsIn(dir) }
		},
		"ftp": func(t *testing.T) (target.Settings, func(string), func() []string) {
			dir := t.TempDir()
			return targettest.FTP(t, dir, target.TLSExplicit).Settings, func(path string) { put(t, dir, path) }, func() []string { return tarsIn(dir) }
		},
		"s3": func(t *testing.T) (target.Settings, func(string), func() []string) {
			s3 := targettest.NewS3(t, "backups")
			on := func() target.Target {
				tg, err := target.Open(t.Context(), s3.Settings, target.Options{})
				if err != nil {
					t.Fatal(err)
				}
				return tg
			}
			return s3.Settings, func(path string) {
					if err := on().Put(t.Context(), filepath.Base(path), path); err != nil {
						t.Fatal(err)
					}
				}, func() (out []string) {
					list, err := on().List(t.Context())
					if err != nil {
						t.Fatal(err)
					}
					for _, o := range list {
						out = append(out, o.Name)
					}
					return out
				}
		},
	} {
		t.Run(kind, func(t *testing.T) {
			set, put, names := make(t)
			// The second makes its backups an hour after the first
			var servers [2]*install
			var clocks [2]*clock.Manual
			for i := range servers {
				servers[i], clocks[i] = newInstall(t, "sqlite"), clock.NewManual(time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC))
				s := newService(t, servers[i], clocks[i], &notes{})
				row, err := s.CreateTarget(t.Context(), "NAS", true, set)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := s.SetSchedule(t.Context(), Schedule{Enabled: true, Frequency: Daily, Time: []string{"02:30", "03:30"}[i], KeepCount: 2,
					TargetIDs: []int64{row.ID}}, nil); err != nil {
					t.Fatal(err)
				}
				s.Start(t.Context())
			}
			old := func(in *install, day int, random string) string {
				t.Helper()
				info, err := Create(context.Background(), in.env, CreateOptions{Kind: KindScheduled, Dir: t.TempDir()})
				if err != nil {
					t.Fatal(err)
				}
				path := rewriteManifest(t, info.Path, func(m *Manifest) {
					m.CreatedAt, m.Signature = time.Date(2026, 12, day, 2, 30, 0, 0, time.UTC), ""
					m.ID = newID(KindScheduled, m.CreatedAt, random)
				})
				put(path)
				return filepath.Base(path)
			}
			old(servers[0], 1, "aaaaaa")
			broken := filepath.Join(t.TempDir(), FileName(newID(KindScheduled, time.Date(2026, 12, 2, 2, 30, 0, 0, time.UTC), "bbbbbb")))
			writeFile(t, broken, "no backup")
			put(broken)

			at := func(day int, clock string) string {
				return "neopbx-202612" + []string{"06", "07", "08", "09"}[day-6] + "-" + clock
			}
			holds := func(when string, want ...string) {
				t.Helper()
				var got []string
				for _, n := range names() {
					got = append(got, strings.TrimSuffix(n, n[len("neopbx-20261206-023000"):]))
				}
				slices.Sort(got)
				slices.Sort(want)
				if !slices.Equal(got, want) {
					t.Errorf("%s the target holds %v, want %v", when, got, want)
				}
			}
			unread := "neopbx-20261202-023000"
			clocks[0].Advance(awayDay)
			clocks[1].Advance(awayDay)
			holds("after a day", "neopbx-20261201-023000", unread, at(6, "023000"), at(6, "033000"))
			clocks[1].Advance(2 * awayDay)
			holds("with three more of the second", "neopbx-20261201-023000", unread, at(6, "023000"), at(7, "033000"), at(8, "033000"))
			clocks[0].Advance(2 * awayDay)
			holds("at the end", unread, at(7, "023000"), at(8, "023000"), at(7, "033000"), at(8, "033000"))
		})
	}
}

func tarsIn(dir string) (out []string) {
	paths, _ := filepath.Glob(filepath.Join(dir, "*.tar"))
	for _, p := range paths {
		out = append(out, filepath.Base(p))
	}
	return out
}
