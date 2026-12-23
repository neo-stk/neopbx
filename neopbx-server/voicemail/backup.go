package voicemail

import (
	"path/filepath"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
)

// Messages and greetings are files next to their rows, so a backup holds
// them. The group can be left out to keep backups small; a restore
// without it keeps rows whose files are gone, and the housekeeping does
// not touch them.
func init() {
	backup.Register(backup.Item{
		Name: "voicemail", Group: "voicemail", Dir: true, Optional: true, KeepNewer: true,
		Path: func(cfg *config.Config) string {
			if cfg.MediaDir == "" {
				return ""
			}
			return filepath.Join(cfg.MediaDir, Folder)
		},
	})
}
