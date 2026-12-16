package hotdesk

import (
	"context"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

func init() { calling.RegisterPersonLeaving(personLeaving) }

// personLeaving clears the hot-desk PIN of a person who leaves an extension
// and logs the extension out of the shared phones it is logged in at: the
// next person sets a PIN of their own.
func personLeaving(ctx context.Context, tx *store.Tx, extensionID int64, now time.Time) error {
	at := store.TimeValue(now)
	if _, err := tx.Exec(ctx, `UPDATE hotdesk_users SET pin_hash = '', failures = 0, locked_until = NULL, updated_at = ? WHERE extension_id = ?`,
		at, extensionID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE hotdesk_devices SET extension_id = NULL, logged_in_at = NULL, updated_at = ? WHERE extension_id = ?`,
		at, extensionID)
	return err
}
