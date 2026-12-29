package backup

import (
	"context"
	"errors"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// ErrUsedByStandby refuses deleting the backup this standby server takes over
// with.
var ErrUsedByStandby = errors.New("the standby server takes over with this backup")

// StandbyBackup is the id of the backup a standby server takes over with, ""
// for none and on an active server. Package failover sets it when it is
// loaded.
var StandbyBackup = func(context.Context, *store.DB) (string, error) { return "", nil }

// DeleteBackup removes a backup from the backup folder, but not the one a
// standby server takes over with.
func (s *Service) DeleteBackup(ctx context.Context, id string) error {
	kept, err := StandbyBackup(ctx, s.env.Store)
	if err != nil {
		return err
	}
	if id == kept && kept != "" {
		if _, err := Get(s.env.Config.BackupDir, id); err != nil {
			return err
		}
		return ErrUsedByStandby
	}
	return Delete(s.env.Config.BackupDir, id)
}
