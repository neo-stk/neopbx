package copies

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// A folder that was marked once and lost its marker has to hold every file
// of the sample, as one a restore puts back does: half of them are a drive
// that is being filled again.
func TestAMarkedFolderWithoutItsMarkerHoldsEveryFile(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		dir := t.TempDir()
		files := []string{filepath.Join(dir, "1"), filepath.Join(dir, "2"), filepath.Join(dir, "3")}
		write := func(f string) {
			t.Helper()
			if err := os.WriteFile(f, nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		remove := func(f string) {
			t.Helper()
			if err := os.Remove(f); err != nil {
				t.Fatal(err)
			}
		}
		here := func(what string, want bool) {
			t.Helper()
			is, err := Here(t.Context(), db, "test.files_marked", dir, true, time.Now(), func() ([]string, error) { return files, nil })
			if err != nil || is != want {
				t.Errorf("%s: %v, %v, want %v", what, is, err, want)
			}
		}
		write(files[0])
		write(files[1])
		here("the oldest and most files are there", true)
		remove(filepath.Join(dir, Marker))
		here("the marker and a file are gone", false)
		write(files[2])
		here("every file is there again", true)
		remove(files[0])
		here("a file is gone, the marker is there", true)
	})
}
