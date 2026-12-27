package security

import (
	"context"
	"database/sql"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/housekeeping"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/cleantext"
)

// The kinds of security event.
const (
	// EventKindBlocked: the automatic protection blocked an address.
	EventKindBlocked = "blocked"
	// EventKindSpared: a known address reached a limit and was not
	// blocked (Settings.TrustKnownAddresses).
	EventKindSpared = "spared"
	// EventKindUnproven: failed SIP requests over UDP reached a limit.
	// Nothing proves the address they name, so it was not blocked.
	EventKindUnproven = "unproven"
	// EventKindExpired: an entry's time ran out.
	EventKindExpired = "expired"
	// EventKindFeedFetched and EventKindFeedFailed: a feed was fetched,
	// or could not be.
	EventKindFeedFetched = "feed_fetched"
	EventKindFeedFailed  = "feed_failed"
	// EventKindLimited: an address or a phone sent more SIP requests than
	// allowed; attempts are the requests left out, detail says which limit
	// (LimitAddress, LimitPhone).
	EventKindLimited = "limited"
)

// EventKinds lists the kinds in the order the console shows them.
var EventKinds = []string{EventKindBlocked, EventKindSpared, EventKindUnproven, EventKindLimited, EventKindExpired, EventKindFeedFetched, EventKindFeedFailed}

// Event is one row of the security events.
type Event struct {
	ID       string     `json:"id"`
	At       httpx.Time `json:"at"`
	Kind     string     `json:"kind"`
	Service  string     `json:"service"`
	Address  string     `json:"address"`
	Username string     `json:"username"`
	Attempts int        `json:"attempts"`
	EntryID  *string    `json:"entry_id"`
	FeedID   *string    `json:"feed_id"`
	// Detail is the source of a block, the action of an expired entry or
	// the error of a feed.
	Detail string `json:"detail"`
}

// EventRetentionDays is how long events are kept.
const EventRetentionDays = 90

func optionalID(s string) any {
	if s == "" {
		return nil
	}
	return idNumber(s)
}

// writeEvent stores an event.
func writeEvent(ctx context.Context, q store.Querier, now time.Time, e eventIn) error {
	_, err := q.Exec(ctx, `INSERT INTO security_events (at, kind, service, address, username, attempts, entry_id, feed_id, detail)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, store.TimeValue(now), e.Kind, e.Service, e.Address, cleantext.Cut(e.Username, 200),
		e.Attempts, optionalID(e.EntryID), optionalID(e.FeedID), cleantext.Cut(e.Detail, 500))
	return err
}

// eventIn is what writeEvent stores.
type eventIn = struct {
	Kind, Service, Address, Username string
	Attempts                         int
	EntryID, FeedID, Detail          string
}

// EventFilter narrows ListEvents. Empty fields do not filter.
type EventFilter struct {
	Kind    string
	Address string
}

// ListEvents lists events, newest first.
func ListEvents(ctx context.Context, q store.Querier, f EventFilter, limit, offset int) ([]Event, int, error) {
	conds := []string{"1 = 1"}
	var args []any
	if f.Kind != "" {
		conds = append(conds, "kind = ?")
		args = append(args, f.Kind)
	}
	if f.Address != "" {
		conds = append(conds, "address = ?")
		args = append(args, f.Address)
	}
	where := " WHERE " + strings.Join(conds, " AND ")
	var total int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM security_events`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := q.Query(ctx, `SELECT id, at, kind, service, address, username, attempts, entry_id, feed_id, detail
		FROM security_events`+where+` ORDER BY at DESC, id DESC LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Event{}
	for rows.Next() {
		var e Event
		var id int64
		var entry, feed sql.NullInt64
		if err := rows.Scan(&id, &e.At, &e.Kind, &e.Service, &e.Address, &e.Username, &e.Attempts, &entry, &feed, &e.Detail); err != nil {
			return nil, 0, err
		}
		e.ID = strconv.FormatInt(id, 10)
		if entry.Valid {
			s := strconv.FormatInt(entry.Int64, 10)
			e.EntryID = &s
		}
		if feed.Valid {
			s := strconv.FormatInt(feed.Int64, 10)
			e.FeedID = &s
		}
		out = append(out, e)
	}
	return out, total, rows.Err()
}

// HousekeepingRule deletes events older than EventRetentionDays.
func HousekeepingRule() housekeeping.Rule {
	return housekeeping.Rule{Name: "security events", Table: "security_events", Column: "at",
		Keep: func(context.Context) time.Duration { return EventRetentionDays * 24 * time.Hour }}
}
