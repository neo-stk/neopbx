package forwarding

import (
	"context"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

func init() { calling.RegisterPersonLeaving(personLeaving) }

// personLeaving clears what a person who leaves an extension set up for
// themselves, so it does not reach the next person's calls: their mobile
// number and its ring, forwards and exceptions to their mobile or to an
// outside number, their status and message, and their status schedule (it
// is their working day). Forwards to places in the phone system (another
// extension, a queue, a voicemail box) stay: they belong to the extension's
// role.
func personLeaving(ctx context.Context, tx *store.Tx, extensionID int64, now time.Time) error {
	at := store.TimeValue(now)
	steps := []struct {
		query string
		args  []any
	}{
		{`UPDATE extension_status SET status = 'available', message = '', until_at = NULL, revert_to = '', mobile_number = '',
			mobile_confirm = 0, custom_1_name = '', custom_2_name = '', changed_at = ?, updated_at = ? WHERE extension_id = ?`,
			[]any{at, at, extensionID}},
		{`UPDATE status_profiles SET ring_mobile = 0, updated_at = ? WHERE extension_id = ?`, []any{at, extensionID}},
		{`DELETE FROM status_forwards WHERE extension_id = ? AND target_kind IN (?, ?)`, []any{extensionID, KindExternal, KindMyMobile}},
		{`DELETE FROM forward_exceptions WHERE extension_id = ? AND target_kind IN (?, ?)`, []any{extensionID, KindExternal, KindMyMobile}},
		{`DELETE FROM status_schedule WHERE extension_id = ?`, []any{extensionID}},
	}
	for _, st := range steps {
		if _, err := tx.Exec(ctx, st.query, st.args...); err != nil {
			return err
		}
	}
	return nil
}
