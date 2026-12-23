package calling

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Own is what makes a call or a recording a person's own: the extensions
// they have and had, each with the time it was theirs (#2098). A person who
// gets another extension keeps their earlier calls, and the next person of
// the old one never sees them. The zero Own is nobody's.
type Own struct {
	AccountID int64
	Held      []Held
}

// Held is a time an extension was a person's: from Since (nil when they had
// it before the server kept that) until before Until (nil while they have
// it).
type Held struct {
	ExtensionID  int64
	Since, Until *time.Time
}

// OwnOf reads the extensions an account has and had.
func OwnOf(ctx context.Context, q store.Querier, accountID int64) (Own, error) {
	o := Own{AccountID: accountID}
	rows, err := q.Query(ctx, `SELECT extension_id, since, until FROM extension_holders WHERE account_id = ? ORDER BY id`, accountID)
	if err != nil {
		return o, fmt.Errorf("read the extensions a person had: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var h Held
		var since, until httpx.Time
		if err := rows.Scan(&h.ExtensionID, &since, &until); err != nil {
			return o, err
		}
		if !since.IsZero() {
			h.Since = &since.Time
		}
		if !until.IsZero() {
			h.Until = &until.Time
		}
		o.Held = append(o.Held, h)
	}
	return o, rows.Err()
}

// None reports whether nothing is the person's own.
func (o Own) None() bool { return len(o.Held) == 0 }

// SQL is the condition that a row is the person's own: party says, for one
// extension, whether it took part, started since when, and department is the
// row's column. In multi-company mode what is left of an extension they had
// counts only while they belong to the company it happened in. It holds for
// no row when there is nothing.
func (o Own) SQL(started func(extensionID int64) string, department string, party func(extensionID int64) (string, []any)) (string, []any) {
	var parts []string
	var args []any
	for _, h := range o.Held {
		cond, a := party(h.ExtensionID)
		cond = "(" + cond + ")"
		args = append(args, a...)
		if h.Since != nil {
			cond += " AND " + started(h.ExtensionID) + " >= ?"
			args = append(args, store.TimeValue(*h.Since))
		}
		if h.Until != nil {
			cond += " AND " + started(h.ExtensionID) + " < ? AND " + access.AccountInCompanySQL("?", department)
			args = append(args, store.TimeValue(*h.Until), o.AccountID)
		}
		parts = append(parts, "("+cond+")")
	}
	if len(parts) == 0 {
		return "(1 = 0)", nil
	}
	return "(" + strings.Join(parts, " OR ") + ")", args
}

func callStarted(int64) string { return "c.started_at" }

// callSQL is SQL for calls c the person called from, was called at or
// answered.
func (o Own) callSQL() (string, []any) {
	return o.SQL(callStarted, "c.department_id", func(id int64) (string, []any) {
		x := idText(id)
		return "c.from_extension_id = ? OR c.to_extension_id = ? OR c.answered_extension_id = ?", []any{x, x, x}
	})
}

// RecordingJoinedSQL is when an extension joined the call of recording r, as
// SQL. A recording may start in the middle of a call: it is of the person
// who had the extension when it joined, not of the one who had it when the
// recording started. extension is a number or a column as text. A recording
// of no single call, or whose call is gone, counts from its own start.
func RecordingJoinedSQL(extension string) string {
	return `COALESCE((SELECT MAX(jl.started_at) FROM call_legs jl WHERE jl.call_id = r.call_id
		AND jl.extension_id = CAST(` + extension + ` AS TEXT) AND jl.started_at <= r.started_at), r.started_at)`
}

// RecordingSQL is SQL for recordings r the person took part in.
func (o Own) RecordingSQL() (string, []any) {
	return o.SQL(func(id int64) string { return RecordingJoinedSQL(idText(id)) }, "r.department_id", func(id int64) (string, []any) {
		return "EXISTS (SELECT 1 FROM recording_parties op WHERE op.recording_id = r.id AND op.extension_id = ?)", []any{id}
	})
}

// extensionOf is the person's extension that took part in the call when it
// was theirs, "" for none.
func (o Own) extensionOf(c Call) string {
	at := c.StartedAt.Time
	for _, x := range []string{c.FromExtensionID, c.ToExtensionID, c.AnsweredExtensionID} {
		for _, h := range o.Held {
			if x != "" && idText(h.ExtensionID) == x && (h.Since == nil || !at.Before(*h.Since)) && (h.Until == nil || at.Before(*h.Until)) {
				return x
			}
		}
	}
	return ""
}

// ownsCall reports whether a call of the journal is the person's own.
func (o Own) ownsCall(ctx context.Context, q store.Querier, callID string) (bool, error) {
	if o.None() {
		return false, nil
	}
	cond, args := o.callSQL()
	n, err := count(ctx, q, `SELECT COUNT(*) FROM calls c WHERE c.id = ? AND `+cond, append([]any{callID}, args...)...)
	return n > 0, err
}

// holdExtension writes down that the extension is the account's from since
// on (nil for one that is new, whose calls are all theirs) and no longer the
// person's before it; account nil only ends that.
func holdExtension(ctx context.Context, tx *store.Tx, extensionID int64, account *int64, since *time.Time, now time.Time) error {
	if _, err := tx.Exec(ctx, `UPDATE extension_holders SET until = ? WHERE extension_id = ? AND until IS NULL`,
		store.TimeValue(now), extensionID); err != nil {
		return fmt.Errorf("end who had an extension: %w", err)
	}
	if account == nil {
		return nil
	}
	var from any
	if since != nil {
		from = store.TimeValue(*since)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO extension_holders (extension_id, account_id, since) VALUES (?, ?, ?)`, extensionID, *account, from); err != nil {
		return fmt.Errorf("write who has an extension: %w", err)
	}
	return nil
}
