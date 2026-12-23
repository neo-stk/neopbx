package media

import (
	"path/filepath"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
)

// The recordings admins uploaded for prompt sets are files next to their
// rows in the database, so every backup holds them. The sound packs and
// the music they link to come back from the packs at the next start.
func init() {
	backup.Register(backup.Item{
		Name: "prompt_recordings", Group: "prompts", Dir: true, KeepNewer: true,
		Path: func(cfg *config.Config) string {
			if cfg.MediaDir == "" {
				return ""
			}
			return filepath.Join(cfg.MediaDir, CustomDir)
		},
	})
}
