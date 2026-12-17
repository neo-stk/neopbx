package backup

import (
	"context"
	"fmt"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Change is one kind of record the server keeps, and how many of it the
// database holds from after a moment.
type Change struct {
	// Key names the kind: calls, voicemails, faxes, recordings,
	// chat_messages.
	Key   string
	Count int
}

// changeQueries count, per kind, the records made after a moment: what a
// restore of a backup made at that moment takes out of the database.
var changeQueries = []struct{ key, query string }{
	{"calls", `SELECT COUNT(*) FROM calls WHERE started_at > ?`},
	{"voicemails", `SELECT COUNT(*) FROM voicemail_messages WHERE received_at > ?`},
	{"faxes", `SELECT COUNT(*) FROM faxes WHERE created_at > ?`},
	{"recordings", `SELECT COUNT(*) FROM recordings WHERE created_at > ?`},
	{"chat_messages", `SELECT COUNT(*) FROM chat_messages WHERE created_at > ?`},
}

// ChangesSince counts what the database holds from after since: the calls
// in the journal, voicemail, faxes, recordings and chat messages.
func ChangesSince(ctx context.Context, db *store.DB, since time.Time) ([]Change, error) {
	out := make([]Change, 0, len(changeQueries))
	at := store.TimeValue(since.UTC())
	for _, q := range changeQueries {
		var n int
		if err := db.QueryRow(ctx, q.query, at).Scan(&n); err != nil {
			return nil, fmt.Errorf("count the %s: %w", q.key, err)
		}
		out = append(out, Change{Key: q.key, Count: n})
	}
	return out, nil
}
