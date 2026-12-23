package recording

import (
	"path/filepath"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
)

// BackupGroup is the content group of the recordings in a backup. Admins
// may leave it out to keep backups small.
const BackupGroup = "recordings"

// Recordings are files next to their rows, so a backup holds them unless
// an admin leaves the group out. Encrypted recordings open only with the
// server secret, which is in a backup with a passphrase.
func init() {
	backup.Register(backup.Item{
		Name: "call_recordings", Group: BackupGroup, Dir: true, Optional: true, KeepNewer: true,
		Path: func(cfg *config.Config) string {
			if cfg.MediaDir == "" {
				return ""
			}
			return filepath.Join(cfg.MediaDir, Dir)
		},
	})
	backup.Register(backup.Item{
		Name: "call_recordings_waiting", Group: BackupGroup, Dir: true, Optional: true, KeepNewer: true,
		Path: func(cfg *config.Config) string { return filepath.Join(cfg.DataDir, WaitingDir) },
	})
}
