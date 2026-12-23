package music

import (
	"path/filepath"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	consolemedia "github.com/neodeskapp/neopbx/neopbx-server/console/media"
)

// Uploaded music on hold is files next to its rows, so every backup holds it
// (#2916). The folder's link to the default music pack is not in it: the server
// makes that at its start.
func init() {
	backup.Register(backup.Item{
		Name: "music_on_hold", Group: "music", Dir: true, KeepNewer: true,
		Path: func(cfg *config.Config) string {
			if cfg.MediaDir == "" {
				return ""
			}
			return filepath.Join(cfg.MediaDir, consolemedia.MOHDir)
		},
	})
}
