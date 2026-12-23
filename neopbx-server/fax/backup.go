package fax

import (
	"path/filepath"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
)

// The files of faxes sit next to their rows in the database, so a backup
// holds them; an admin may leave them out to keep backups small. A fax
// Asterisk is receiving at that moment is in its spool and not in the
// backup.
func init() {
	backup.Register(backup.Item{
		Name: "faxes", Group: "fax", Dir: true, Optional: true, KeepNewer: true,
		Path: func(cfg *config.Config) string {
			if cfg.MediaDir == "" {
				return ""
			}
			return filepath.Join(cfg.MediaDir, Dir)
		},
	})
}
