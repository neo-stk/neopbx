package forwarding

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

func init() { calling.RegisterPersonLeaving(personLeaving) }

// personLeaving clears what a person who leaves an extension set up for
// themselves, so it does not reach the next person's calls: their mobile
// number and its ring, forwards and exceptions to their mobile or to an
// outside number, their call forwards, their status and message, and their status schedule (it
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
			mobile_confirm = 0, custom_1_name = '', custom_2_name = '', hours_follow = 0, hours_applied = '', changed_at = ?, updated_at = ? WHERE extension_id = ?`,
			[]any{at, at, extensionID}},
		{`UPDATE status_profiles SET ring_mobile = 0, updated_at = ? WHERE extension_id = ?`, []any{at, extensionID}},
		{`DELETE FROM status_forwards WHERE extension_id = ? AND target_kind IN (?, ?)`, []any{extensionID, KindExternal, KindMyMobile}},
		{`DELETE FROM forward_exceptions WHERE extension_id = ? AND target_kind IN (?, ?)`, []any{extensionID, KindExternal, KindMyMobile}},
		{`DELETE FROM call_forwards WHERE extension_id = ?`, []any{extensionID}},
		{`DELETE FROM status_schedule WHERE extension_id = ?`, []any{extensionID}},
	}
	for _, st := range steps {
		if _, err := tx.Exec(ctx, st.query, st.args...); err != nil {
			return err
		}
	}
	return nil
}

func init() { calling.RegisterCompanyMove(companyMove) }

// companyMove removes, when an extension moves to another company, its
// forwards and exceptions to places of the phone system outside the
// department it moves to (#2543): they would send its calls into the old
// company, and its next save of forwarding refuses them (checkTarget).
// Forwards to outside numbers, its mobile and busy stay, except those its phone set
// where only the extension's own choice allowed them (nobodysphone.go): that was the
// old company's.
func companyMove(ctx context.Context, tx *store.Tx, extension, department int64, now time.Time) (calling.CompanyLeft, error) {
	// elsewhere reports whether a target lies outside the department or
	// is gone (the box the extension leaves behind, #766)
	elsewhere := func(kind, id string) (bool, error) {
		dept, err := calling.DestinationDepartment(ctx, tx, calling.Destination{Kind: kind, ID: id})
		if errors.Is(err, calling.ErrDestinationInvalid) {
			return true, nil
		}
		return dept != department, err
	}
	type rule struct{ status, condition, caller, kind, id string }
	var rules []rule
	type exception struct {
		id                                                        int64
		name, kind, to, caller, did, days, fromTime, toTime, when string
	}
	var exceptions []exception
	inside := []any{extension, KindExternal, KindMyMobile, KindBusy}
	rows, err := tx.Query(ctx, `SELECT status, condition, caller, target_kind, target_id FROM status_forwards
		WHERE extension_id = ? AND target_kind NOT IN (?, ?, ?) ORDER BY status, condition, caller`, inside...)
	if err != nil {
		return calling.CompanyLeft{}, err
	}
	for rows.Next() {
		var r rule
		if err := rows.Scan(&r.status, &r.condition, &r.caller, &r.kind, &r.id); err != nil {
			rows.Close()
			return calling.CompanyLeft{}, err
		}
		rules = append(rules, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return calling.CompanyLeft{}, err
	}
	if rows, err = tx.Query(ctx, `SELECT id, name, target_kind, target_id, caller_pattern, did, days, from_time, to_time, hours_when FROM forward_exceptions
		WHERE extension_id = ? AND target_kind NOT IN (?, ?, ?) ORDER BY position, id`, inside...); err != nil {
		return calling.CompanyLeft{}, err
	}
	for rows.Next() {
		var e exception
		if err := rows.Scan(&e.id, &e.name, &e.kind, &e.to, &e.caller, &e.did, &e.days, &e.fromTime, &e.toTime, &e.when); err != nil {
			rows.Close()
			return calling.CompanyLeft{}, err
		}
		exceptions = append(exceptions, e)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return calling.CompanyLeft{}, err
	}
	var left calling.CompanyLeft
	for _, r := range rules {
		if away, err := elsewhere(r.kind, r.id); err != nil {
			return calling.CompanyLeft{}, err
		} else if !away {
			continue
		}
		if _, err := tx.Exec(ctx, `DELETE FROM status_forwards WHERE extension_id = ? AND status = ? AND condition = ? AND caller = ?`,
			extension, r.status, r.condition, r.caller); err != nil {
			return calling.CompanyLeft{}, err
		}
		left.Left = append(left.Left, calling.LeftMembership{Kind: "status_forward",
			Name: strings.TrimSpace(r.status + " " + r.condition + " " + r.caller),
			Details: map[string]any{"status": r.status, "condition": r.condition, "caller": r.caller,
				"target_kind": r.kind, "target_id": r.id}})
	}
	for _, e := range exceptions {
		if away, err := elsewhere(e.kind, e.to); err != nil {
			return calling.CompanyLeft{}, err
		} else if !away {
			continue
		}
		if _, err := tx.Exec(ctx, `DELETE FROM forward_exceptions WHERE id = ?`, e.id); err != nil {
			return calling.CompanyLeft{}, err
		}
		left.Left = append(left.Left, calling.LeftMembership{Kind: "forward_exception", ID: idText(e.id), Name: e.name,
			Details: map[string]any{"caller_pattern": e.caller, "did": e.did, "days": e.days, "from_time": e.fromTime,
				"to_time": e.toTime, "hours_when": e.when, "target_kind": e.kind, "target_id": e.to}})
	}
	// The call forwards (#3187) to an extension that stays behind
	var gone []string
	if rows, err = tx.Query(ctx, `SELECT forward_case, target_id FROM call_forwards WHERE extension_id = ? AND target_kind = ? ORDER BY forward_case`,
		extension, calling.KindExtension); err != nil {
		return calling.CompanyLeft{}, err
	}
	targets := map[string]string{}
	for rows.Next() {
		var name, id string
		if err := rows.Scan(&name, &id); err != nil {
			rows.Close()
			return calling.CompanyLeft{}, err
		}
		gone, targets[name] = append(gone, name), id
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return calling.CompanyLeft{}, err
	}
	for _, name := range gone {
		if away, err := elsewhere(calling.KindExtension, targets[name]); err != nil {
			return calling.CompanyLeft{}, err
		} else if !away {
			continue
		}
		if _, err := tx.Exec(ctx, `DELETE FROM call_forwards WHERE extension_id = ? AND forward_case = ?`, extension, name); err != nil {
			return calling.CompanyLeft{}, err
		}
		left.Left = append(left.Left, calling.LeftMembership{Kind: "call_forward", Name: name,
			Details: map[string]any{"case": name, "target_kind": calling.KindExtension, "target_id": targets[name]}})
	}
	if err := forgetPhoneChoice(ctx, tx, extension); err != nil {
		return calling.CompanyLeft{}, err
	}
	ended, err := endPhoneForwards(ctx, tx, extension, now)
	if err != nil {
		return calling.CompanyLeft{}, err
	}
	for _, e := range ended {
		left.Left = append(left.Left, calling.LeftMembership{Kind: "call_forward", Name: e.Case,
			Details: map[string]any{"case": e.Case, "target_kind": KindExternal, "target_id": e.Forward.Number}})
	}
	return left, nil
}
