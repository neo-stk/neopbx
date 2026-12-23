package calling

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// MissedCallsSummary is the unseen missed-call state for one signed-in
// account's extension.
type MissedCallsSummary struct {
	Unseen int         `json:"unseen"`
	SeenAt *httpx.Time `json:"seen_at"`
}

// readMissedSeen returns the account's saved seen_at watermark, or nil when
// missed calls have never been marked seen.
func readMissedSeen(ctx context.Context, q store.Querier, accountID int64) (*httpx.Time, error) {
	var seen httpx.Time
	err := q.QueryRow(ctx, `SELECT seen_at FROM missed_calls_seen WHERE account_id = ?`, accountID).Scan(&seen)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read missed calls seen: %w", err)
	}
	if seen.IsZero() {
		return nil, nil
	}
	return &seen, nil
}

// missedCallWhere keeps the missed calls of calls c: ended unanswered
// calls, without non-call journal rows (feature codes and directed pickup
// attempts that never rang the target extension), and calls fax detection
// took from ringing phones that brought no page (MissedAsFaxCond).
const missedCallWhere = `((c.answered_at IS NULL AND c.ended_at IS NOT NULL
	AND c.outcome NOT IN ('', 'feature', 'nothing_to_pick_up', 'pickup_refused', 'self_call')) OR ` + MissedAsFaxCond + `)`

// sinceHeld keeps the calls the extension's person had while they held it:
// it joined none before they got it (Extension.AccountSince). Its argument
// is the extension's id.
var sinceHeld = ` AND NOT EXISTS (SELECT 1 FROM extensions sx WHERE sx.id = ? AND sx.account_since IS NOT NULL
	AND sx.account_since > ` + joinedSince("CAST(sx.id AS TEXT)") + `)`

// CountUnseenMissedCalls counts ended unanswered calls directed to extID
// (not originated by extID) after the account's missed_calls_seen watermark.
// When extID is empty, Unseen is 0.
func CountUnseenMissedCalls(ctx context.Context, q store.Querier, accountID int64, extID string) (MissedCallsSummary, error) {
	seen, err := readMissedSeen(ctx, q, accountID)
	if err != nil {
		return MissedCallsSummary{}, err
	}
	out := MissedCallsSummary{SeenAt: seen}
	if extID == "" {
		return out, nil
	}
	var n int
	if seen == nil {
		err = q.QueryRow(ctx, `
			SELECT COUNT(*) FROM calls c
			WHERE c.to_extension_id = ? AND c.from_extension_id <> ?
			  AND `+missedCallWhere+sinceHeld,
			extID, extID, extInt(extID)).Scan(&n)
	} else {
		err = q.QueryRow(ctx, `
			SELECT COUNT(*) FROM calls c
			WHERE c.to_extension_id = ? AND c.from_extension_id <> ?
			  AND `+missedCallWhere+sinceHeld+`
			  AND c.ended_at > ?`,
			extID, extID, extInt(extID), store.TimeValue(seen.Time)).Scan(&n)
	}
	if err != nil {
		return MissedCallsSummary{}, fmt.Errorf("count unseen missed calls: %w", err)
	}
	out.Unseen = n
	return out, nil
}

// LatestMissedCallTime returns the latest ended_at of a missed call for
// extID, or zero when there are none.
func LatestMissedCallTime(ctx context.Context, q store.Querier, extID string) (time.Time, error) {
	if extID == "" {
		return time.Time{}, nil
	}
	var latest httpx.Time
	err := q.QueryRow(ctx, `
		SELECT MAX(c.ended_at) FROM calls c
		WHERE c.to_extension_id = ? AND c.from_extension_id <> ?
		  AND `+missedCallWhere+sinceHeld,
		extID, extID, extInt(extID)).Scan(&latest)
	if err != nil {
		return time.Time{}, fmt.Errorf("latest missed call: %w", err)
	}
	if latest.IsZero() {
		return time.Time{}, nil
	}
	return latest.Time, nil
}

// MarkMissedCallsSeen advances the account's seen_at watermark to at least
// target (never moving it backwards) and returns the updated unseen summary.
func MarkMissedCallsSeen(ctx context.Context, tx *store.Tx, accountID int64, extID string, target, now time.Time) (MissedCallsSummary, error) {
	existing, err := readMissedSeen(ctx, tx, accountID)
	if err != nil {
		return MissedCallsSummary{}, err
	}
	seenAt := target.UTC().Truncate(time.Millisecond)
	if existing != nil && existing.Time.After(seenAt) {
		seenAt = existing.Time
	}
	_, err = tx.Exec(ctx, tx.Pick(
		`INSERT INTO missed_calls_seen (account_id, seen_at, updated_at) VALUES (?, ?, ?)
		 ON CONFLICT (account_id) DO UPDATE SET seen_at = excluded.seen_at, updated_at = excluded.updated_at`,
		`INSERT INTO missed_calls_seen (account_id, seen_at, updated_at) VALUES (?, ?, ?)
		 ON CONFLICT (account_id) DO UPDATE SET seen_at = EXCLUDED.seen_at, updated_at = EXCLUDED.updated_at`,
	), accountID, store.TimeValue(seenAt), store.TimeValue(now))
	if err != nil {
		return MissedCallsSummary{}, fmt.Errorf("save missed calls seen: %w", err)
	}
	return CountUnseenMissedCalls(ctx, tx, accountID, extID)
}

// extInt is an extension's id as the extensions table keeps it.
func extInt(id string) int64 {
	n, _ := parseID(id)
	return n
}
