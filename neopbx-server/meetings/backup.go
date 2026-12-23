package meetings

import (
	"path/filepath"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
)

// BackupGroup is the content group of the meeting recordings in a backup.
// Admins may leave it out to keep backups small.
const BackupGroup = "meeting_recordings"

// settledAfter is how long nothing wrote to a recording that counts as whole:
// Egress writes one while the meeting goes on.
const settledAfter = time.Minute

// Recordings of meetings are files next to their rows, so a backup holds them
// unless an admin leaves the group out (#2916).
func init() {
	// The waiting ones first: one that moves to its drive while a backup runs is
	// there before it is gone here, so the backup has it once at least
	backup.Register(backup.Item{
		Name: "meeting_recordings_waiting", Group: BackupGroup, Dir: true, Optional: true, KeepNewer: true, Settled: settledAfter,
		Path: func(cfg *config.Config) string { return filepath.Join(cfg.DataDir, WaitingDir) },
	})
	backup.Register(backup.Item{
		Name: "meeting_recordings", Group: BackupGroup, Dir: true, Optional: true, KeepNewer: true, Settled: settledAfter,
		Path: func(cfg *config.Config) string { return cfg.Meetings.RecordingsDir },
	})
}
