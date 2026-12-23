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
	// The waiting ones first: one that moves to its drive while a backup runs is
	// there before it is gone here, so the backup has it once at least
	backup.Register(backup.Item{
		Name: "faxes_waiting", Group: "fax", Dir: true, Optional: true, KeepNewer: true,
		Path: func(cfg *config.Config) string { return filepath.Join(cfg.DataDir, WaitingDir) },
	})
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
