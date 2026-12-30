package meetings

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/housekeeping"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Each join makes a participant of its own. Votes and questions count persons:
// an account, or for a guest the browser's tab, which keeps a random key for as
// long as it is open and sends it with each join. A guest who wants to be
// somebody else takes another browser, so a poll among guests is no ballot.

var guestKey = regexp.MustCompile(`^[A-Za-z0-9_-]{22,64}$`)

// guestHash is what is kept of a browser's key: another value in each session,
// so that it does not say who came to an earlier one. "" for no key, or none
// this server's page makes.
func guestHash(m *Meeting, key string) string {
	if !guestKey.MatchString(key) {
		return ""
	}
	return HashKey(fmt.Sprintf("guest %d %d %s", m.id, m.session, key))
}

// selves are the participants of the session that are the same person as p, the
// first one first.
func selves(ctx context.Context, q store.Querier, p *Participant) ([]int64, error) {
	rows, err := q.Query(ctx, `SELECT o.id FROM meeting_participants o JOIN meeting_participants me ON me.meeting_id = o.meeting_id AND me.session = o.session
		WHERE me.id = ? AND (o.id = me.id OR o.account_id = me.account_id OR (me.guest_key <> '' AND o.guest_key = me.guest_key)) ORDER BY o.id`, p.id)
	if err != nil {
		return nil, fmt.Errorf("read who a participant was before: %w", err)
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	if len(out) == 0 && rows.Err() == nil {
		return nil, ErrKeyInvalid // the meeting was deleted meanwhile
	}
	return out, rows.Err()
}

// talkTables hold what people wrote in a session. Each row has the end of its
// session as ended_at, NULL while it goes on.
var talkTables = []string{"meeting_messages", "meeting_questions", "meeting_polls"}

// RetentionRules delete what was written in a meeting once its session ended
// longer ago than the chat keeps messages.
func RetentionRules(keep func(ctx context.Context) time.Duration) []housekeeping.Rule {
	out := make([]housekeeping.Rule, len(talkTables))
	for i, table := range talkTables {
		out[i] = housekeeping.Rule{Name: strings.ReplaceAll(table, "_", " "), Table: table, Column: "ended_at", Keep: keep}
	}
	return out
}
