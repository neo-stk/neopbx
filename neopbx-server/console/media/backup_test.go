package media

import (
	"path/filepath"
	"testing"

	"github.com/neo-stk/neopbx/neopbx-server/backup"
	"github.com/neo-stk/neopbx/neopbx-server/console/config"
)

// A backup holds the uploaded recordings of the media folder, wherever
// NEOPBX_MEDIA_DIR puts it, and always: they are configuration, not an
// optional group.
func TestBackupsHoldTheUploadedRecordings(t *testing.T) {
	cfg := &config.Config{DataDir: "/srv/neopbx", MediaDir: "/srv/media"}
	want := filepath.Join(cfg.MediaDir, CustomDir)
	for _, it := range backup.Items() {
		if it.Path(cfg) != want {
			continue
		}
		if !it.Dir || it.Optional || it.Key {
			t.Errorf("the recordings are an item %+v, want an always included folder", it)
		}
		return
	}
	t.Errorf("no backup item holds %s", want)
}
