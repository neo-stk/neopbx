package recording

import (
	"context"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The codes that refuse deleting a backup target the recordings need
// (#2296): the archive setting names it, or recordings moved to the
// archive are kept only there and would no longer play. Recordings copied
// there are still on the server, so they do not keep the target.
const (
	TargetUseArchiveCode = "backup_target_used_by_recordings_archive"
	TargetUseHeldCode    = "backup_target_holds_recordings"
)

func init() {
	backup.RegisterTargetUser(backup.TargetUser{Code: TargetUseArchiveCode, Uses: backup.SettingNamesTarget(KeyArchiveTarget)})
	backup.RegisterTargetUser(backup.TargetUser{Code: TargetUseHeldCode, Uses: heldOn})
}

// heldOn reports whether recordings are kept only on the target.
func heldOn(ctx context.Context, q store.Querier, id int64) (bool, error) {
	var n int
	err := q.QueryRow(ctx, `SELECT COUNT(*) FROM recordings WHERE archive_target_id = ? AND location = ?`, id, LocationArchive).Scan(&n)
	return n > 0, err
}
