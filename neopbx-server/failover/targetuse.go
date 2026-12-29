package failover

import (
	"context"
	"database/sql"
	"errors"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// TargetUseCode refuses deleting the backup target a standby server reads
// the active server's backups from (#2296), with or without automatic
// take-over.
const TargetUseCode = "backup_target_used_by_standby"

func init() {
	backup.RegisterTargetUser(backup.TargetUser{Code: TargetUseCode, Uses: standbyReads})
	backup.StandbyBackup = standbyBackup
}

// standbyBackup is the backup this standby takes over with.
func standbyBackup(ctx context.Context, db *store.DB) (string, error) {
	st, err := LastSync(ctx, db)
	return st.BackupID, err
}

func standbyReads(ctx context.Context, q store.Querier, id int64) (bool, error) {
	var raw string
	err := q.QueryRow(ctx, `SELECT value FROM server_config WHERE key = ?`, SettingsKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	set := parse(raw)
	return set.Role == RoleStandby && set.TargetID == id, nil
}
