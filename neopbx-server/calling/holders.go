package calling

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/phonebook"
)

// Own is what makes a call or a recording a person's own: the extensions
// they have and had, each with the time it was theirs (#2098). A person who
// gets another extension keeps their earlier calls, and the next person of
// the old one never sees them. The zero Own is nobody's.
type Own struct {
	AccountID int64
	Held      []Held
	// Recordings limits which recordings count as the person's own by their
	// department, nil for all: an admin signed in as them hears only what the
	// admin may hear.
	Recordings *access.Scope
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
	all, err := heldBy(ctx, q, ` WHERE account_id = ?`, accountID)
	if err != nil {
		return o, fmt.Errorf("read the extensions a person had: %w", err)
	}
	for _, h := range all {
		o.Held = append(o.Held, Held{ExtensionID: h.extension, Since: h.since, Until: h.until})
	}
	return o, nil
}

// holder is one row of the table of who had which extension when.
type holder struct {
	extension, account int64
	since, until       *time.Time
}

func heldBy(ctx context.Context, q store.Querier, where string, args ...any) ([]holder, error) {
	rows, err := q.Query(ctx, `SELECT extension_id, account_id, since, until FROM extension_holders`+where+` ORDER BY id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []holder
	for rows.Next() {
		var h holder
		var since, until httpx.Time
		if err := rows.Scan(&h.extension, &h.account, &since, &until); err != nil {
			return nil, err
		}
		if !since.IsZero() {
			h.since = &since.Time
		}
		if !until.IsZero() {
			h.until = &until.Time
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// readHolders reads the whole table by extension.
func readHolders(ctx context.Context, q store.Querier) (map[int64][]holder, error) {
	all, err := heldBy(ctx, q, "")
	if err != nil {
		return nil, fmt.Errorf("read who had the extensions: %w", err)
	}
	out := map[int64][]holder{}
	for _, h := range all {
		out[h.extension] = append(out[h.extension], h)
	}
	return out, nil
}

// handedAt is when an extension last changed hands, zero for never.
func handedAt(list []holder) time.Time {
	var at time.Time
	for _, h := range list {
		for _, t := range []*time.Time{h.since, h.until} {
			if t != nil && t.After(at) {
				at = *t
			}
		}
	}
	return at
}

// Person is the person as the call engine knows them, for their part of the
// live calls (#2777).
func (o Own) Person() engine.Person {
	p := engine.Person{}
	for _, h := range o.Held {
		p = append(p, h.engine())
	}
	return p
}

func (h Held) engine() engine.Held {
	x := engine.Held{ExtensionID: idText(h.ExtensionID)}
	if h.Since != nil {
		x.Since = *h.Since
	}
	if h.Until != nil {
		x.Until = *h.Until
	}
	return x
}

// peopleOf are the people of the table by account, as Own.Person has one.
func peopleOf(holders map[int64][]holder) map[int64]engine.Person {
	out := map[int64]engine.Person{}
	for _, list := range holders {
		for _, h := range list {
			out[h.account] = append(out[h.account], Held{ExtensionID: h.extension, Since: h.since, Until: h.until}.engine())
		}
	}
	return out
}

// None reports whether nothing is the person's own.
func (o Own) None() bool { return len(o.Held) == 0 }

// SQL is the condition that a row is the person's own: party says, for one
// extension, whether it took part, began that it did so while the extension
// was theirs, and department is the row's column. In multi-company mode what is left of an extension they had
// counts only while they belong to the company it happened in. It holds for
// no row when there is nothing.
func (o Own) SQL(began func(h Held) (string, []any), department string, party func(extensionID int64) (string, []any)) (string, []any) {
	var parts []string
	var args []any
	for _, h := range o.Held {
		cond, a := party(h.ExtensionID)
		cond = "(" + cond + ")"
		args = append(args, a...)
		if h.Since != nil || h.Until != nil {
			when, a := began(h)
			cond += " AND " + when
			args = append(args, a...)
		}
		if h.Until != nil {
			cond += " AND " + access.AccountInCompanySQL("?", department)
			args = append(args, o.AccountID)
		}
		parts = append(parts, "("+cond+")")
	}
	if len(parts) == 0 {
		return "(1 = 0)", nil
	}
	return "(" + strings.Join(parts, " OR ") + ")", args
}

// during is SQL for a time column that lies in the time an extension was the
// person's.
func (h Held) during(column string) (string, []any) {
	cond, args := "1 = 1", []any(nil)
	if h.Since != nil {
		cond, args = column+" >= ?", append(args, store.TimeValue(*h.Since))
	}
	if h.Until != nil {
		cond, args = cond+" AND "+column+" < ?", append(args, store.TimeValue(*h.Until))
	}
	return cond, args
}

// has reports whether the extension was the person's at a time.
func (h Held) has(at time.Time) bool {
	return (h.Since == nil || !at.Before(*h.Since)) && (h.Until == nil || at.Before(*h.Until))
}

// legBegan is SQL for when the part of a leg of call_legs began, as
// engine.Leg has it: a device the call rang joined when somebody answered it.
func legBegan(leg string) string {
	return `(CASE WHEN ` + leg + `.role <> 'caller' THEN COALESCE(` + leg + `.answered_at, ` + leg + `.started_at) ELSE ` + leg + `.started_at END)`
}

// callBegan is that the extension joined call c while it was the person's
// (#2777), as the call engine decides about the running call
// (engine.Person): a call that began before the extension changed hands and
// came to it afterwards is the next person's. An extension none of whose
// devices rang counts from the start of the call.
func callBegan(h Held) (string, []any) {
	x := idText(h.ExtensionID)
	leg, a := h.during(legBegan("hl"))
	start, b := h.during("c.started_at")
	const legs = `(SELECT 1 FROM call_legs hl WHERE hl.call_id = c.id AND hl.extension_id = ?`
	return `(EXISTS ` + legs + ` AND ` + leg + `) OR (NOT EXISTS ` + legs + `) AND ` + start + `))`,
		append(append(append([]any{x}, a...), x), b...)
}

// joinedSince is SQL for when an extension last joined call c, else when
// the call began. extension is a column as text.
func joinedSince(extension string) string {
	return `COALESCE((SELECT MAX(` + legBegan("jl") + `) FROM call_legs jl WHERE jl.call_id = c.id AND jl.extension_id = ` + extension + `), c.started_at)`
}

// callSQL is SQL for calls c the person called from, was called at,
// answered or talked in, such as one handed on to them (#2837).
func (o Own) callSQL() (string, []any) {
	named, args := o.SQL(callBegan, "c.department_id", func(id int64) (string, []any) {
		x := idText(id)
		return "c.from_extension_id = ? OR c.to_extension_id = ? OR c.answered_extension_id = ?", []any{x, x, x}
	})
	if o.None() {
		return named, args
	}
	talked, a := o.SQL(talkedIn, "c.department_id", func(id int64) (string, []any) { return talkedIn(Held{ExtensionID: id}) })
	return "(" + named + " OR " + talked + ")", append(args, a...)
}

// talkedLeg is SQL for a leg of call_legs whose device talked: it called or
// was answered. A page is heard, not talked in, so its phones do not count.
func talkedLeg(leg string) string {
	return `((` + leg + `.role = 'caller' OR ` + leg + `.answered_at IS NOT NULL)
		AND NOT EXISTS (SELECT 1 FROM call_segments ps WHERE ps.call_id = ` + leg + `.call_id AND ps.target_kind = '` + pagingGroupKind + `'))`
}

// pagingGroupKind is ringgroups.KindPagingGroup.
const pagingGroupKind = "paging_group"

// talkedIn is that the extension talked in call c from a time on when it was
// the person's.
func talkedIn(h Held) (string, []any) {
	leg, a := h.during(legBegan("tl"))
	return `EXISTS (SELECT 1 FROM call_legs tl WHERE tl.call_id = c.id AND tl.extension_id = ? AND ` + leg + ` AND ` + talkedLeg("tl") + `)`,
		append([]any{idText(h.ExtensionID)}, a...)
}

// RecordingJoinedSQL is when an extension joined the call of recording r, as
// SQL. A recording may start in the middle of a call: it is of the person
// who had the extension when it joined, not of the one who had it when the
// recording started. extension is a number or a column as text. A recording
// of no single call, or whose call is gone, counts from its own start.
func RecordingJoinedSQL(extension string) string {
	return `COALESCE((SELECT MAX(` + legBegan("jl") + `) FROM call_legs jl WHERE jl.call_id = r.call_id
		AND jl.extension_id = CAST(` + extension + ` AS TEXT) AND ` + legBegan("jl") + ` <= r.started_at), r.started_at)`
}

// RecordingSQL is SQL for recordings r the person took part in.
func (o Own) RecordingSQL() (string, []any) {
	mine, args := o.SQL(func(h Held) (string, []any) { return h.during(RecordingJoinedSQL(idText(h.ExtensionID))) }, "r.department_id", func(id int64) (string, []any) {
		return "EXISTS (SELECT 1 FROM recording_parties op WHERE op.recording_id = r.id AND op.extension_id = ?)", []any{id}
	})
	if o.Recordings == nil {
		return mine, args
	}
	where, a := o.Recordings.SQL("r.department_id")
	return "(" + mine + " AND " + where + ")", append(args, a...)
}

// nameOwn sets on each call the person's extension that took part in it when
// it was theirs (Call.OwnExtensionID), "" for none.
func (o Own) nameOwn(ctx context.Context, q store.Querier, calls []Call) error {
	if o.None() || len(calls) == 0 {
		return nil
	}
	ids := make([]string, 0, len(calls))
	for _, c := range calls {
		ids = append(ids, c.ID)
	}
	ph, args := inStringPlaceholders(ids)
	rows, err := q.Query(ctx, `SELECT call_id, extension_id, `+legBegan("nl")+`, CASE WHEN `+talkedLeg("nl")+` THEN 1 ELSE 0 END
		FROM call_legs nl WHERE extension_id <> '' AND call_id IN (`+ph+`) ORDER BY call_id, position`, args...)
	if err != nil {
		return fmt.Errorf("read who joined the calls: %w", err)
	}
	defer rows.Close()
	joined := map[[2]string][]time.Time{}
	talked := map[string][]talk{}
	for rows.Next() {
		var call, extension string
		var at httpx.Time
		var spoke int
		if err := rows.Scan(&call, &extension, &at, &spoke); err != nil {
			return err
		}
		joined[[2]string{call, extension}] = append(joined[[2]string{call, extension}], at.Time)
		if spoke == 1 {
			talked[call] = append(talked[call], talk{extension, at.Time})
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range calls {
		calls[i].OwnExtensionID = o.extensionOf(calls[i], joined, talked[calls[i].ID])
	}
	return nil
}

// NameByBook names the outside party of a person's own calls as the
// phonebooks they see name the number today, not as at the time of the call
// (#3379). A number in none of them keeps the name the call had.
func NameByBook(ctx context.Context, q store.Querier, v phonebook.Viewer, calls []Call) error {
	type party struct{ number, name *string }
	var outside []party
	var numbers []string
	for i := range calls {
		c := &calls[i]
		p, extension := party{&c.FromNumber, &c.FromName}, c.FromExtensionID
		if extension != "" && extension == c.OwnExtensionID {
			p, extension = party{&c.ToNumber, &c.ToName}, c.ToExtensionID
		} else if c.Anonymous {
			continue
		}
		if extension != "" || *p.number == "" {
			continue
		}
		outside = append(outside, p)
		if !slices.Contains(numbers, *p.number) {
			numbers = append(numbers, *p.number)
		}
	}
	names, err := phonebook.Names(ctx, q, v, numbers)
	if err != nil {
		return err
	}
	for _, p := range outside {
		if name := names[*p.number]; name != "" {
			*p.name = name
		}
	}
	return nil
}

// talk is an extension that talked in a call from a time on.
type talk struct {
	extension string
	at        time.Time
}

func (o Own) extensionOf(c Call, joined map[[2]string][]time.Time, talked []talk) string {
	for _, x := range []string{c.FromExtensionID, c.ToExtensionID, c.AnsweredExtensionID} {
		times := joined[[2]string{c.ID, x}]
		if len(times) == 0 {
			times = []time.Time{c.StartedAt.Time}
		}
		for _, h := range o.Held {
			if x != "" && idText(h.ExtensionID) == x && slices.ContainsFunc(times, h.has) {
				return x
			}
		}
	}
	for _, t := range talked {
		for _, h := range o.Held {
			if idText(h.ExtensionID) == t.extension && h.has(t.at) {
				return t.extension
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
