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
	// The waiting ones first: one that moves to its drive while a backup runs is
	// there before it is gone here, so the backup has it once at least
	backup.Register(backup.Item{
		Name: "voicemail_waiting", Group: "voicemail", Dir: true, Optional: true, KeepNewer: true,
		Path: func(cfg *config.Config) string { return filepath.Join(cfg.DataDir, WaitingDir) },
	})
	backup.Register(backup.Item{
		Name: "voicemail_greetings_waiting", Group: "voicemail", Dir: true, Optional: true, KeepNewer: true,
		Path: func(cfg *config.Config) string { return filepath.Join(cfg.DataDir, GreetingsWaitingDir) },
	})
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
