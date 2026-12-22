package voicemail

import (
	"context"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/lifecycle"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The store knows a box and the dial-in menu as destinations: DIDs,
// inbound rules, a trunk's default and later forwarding rules point at
// them. A box's operator is a destination too, cleared when it goes.
func init() {
	calling.RegisterExtensionReassignment(reassignExtensionBox)
	// A person who leaves the company leaves the extension's box with the
	// extension, messages and all: they are the company's (#766). The PIN
	// was the person's
	calling.RegisterCompanyLeaving(func(ctx context.Context, tx *store.Tx, extension int64, now time.Time) error {
		_, err := tx.Exec(ctx, `UPDATE voicemail_boxes SET account_id = NULL, pin_hash = '', pin_failures = 0, locked_until = NULL,
			updated_at = ? WHERE kind = 'extension' AND extension_id = ?`, store.TimeValue(now), extension)
		return err
	})
	// An extension moved to another company leaves its box behind, with the
	// messages its old company's callers left (#766). A person who stays in
	// the old company keeps the box without the extension, as an unassign
	// leaves it; a box whose person goes along or had none loses both and
	// is handled as a deleted account's box. The extension gets a new box
	// in the new company
	calling.RegisterCompanyMove(func(ctx context.Context, tx *store.Tx, extension, department int64, now time.Time) (calling.CompanyLeft, error) {
		stamp := store.TimeValue(now)
		if _, err := tx.Exec(ctx, `UPDATE voicemail_boxes SET extension_id = NULL, updated_at = ?
			WHERE kind = 'extension' AND extension_id = ? AND account_id IS NOT NULL
			AND `+access.AccountInCompanySQL("voicemail_boxes.account_id", "voicemail_boxes.department_id")+`
			AND NOT `+access.AccountInCompanySQL("voicemail_boxes.account_id", "?"), stamp, extension, department); err != nil {
			return calling.CompanyLeft{}, err
		}
		_, err := tx.Exec(ctx, `UPDATE voicemail_boxes SET extension_id = NULL, account_id = NULL, pin_hash = '', pin_failures = 0,
			locked_until = NULL, updated_at = ? WHERE kind = 'extension' AND extension_id = ?`, stamp, extension)
		return calling.CompanyLeft{}, err
	})
	calling.RegisterAccountsLeaving(func(ctx context.Context, tx *store.Tx, account int64) error {
		return releaseLeftBoxes(ctx, tx, account)
	})
	lifecycle.RegisterDeleteCleanup(func(ctx context.Context, tx *store.Tx, accountID int64) error {
		var boxID, department, messages int64
		var extension *int64
		err := tx.QueryRow(ctx, `SELECT id, department_id, extension_id, (SELECT COUNT(*) FROM voicemail_messages WHERE box_id = b.id)
			FROM voicemail_boxes b WHERE account_id = ?`, accountID).Scan(&boxID, &department, &extension, &messages)
		if isNoRows(err) {
			return nil
		}
		if err != nil {
			return err
		}
		// The box goes with the account's row, and its messages with it
		if err := dropCopies(ctx, tx, `x.box_id = ?`, boxID); err != nil {
			return err
		}
		if extension != nil {
			if err := reassignExtensionBox(ctx, tx, calling.Extension{ID: *extension, DepartmentID: department}, time.Now()); err != nil {
				return err
			}
		} else if _, err = calling.ReleaseDestination(ctx, tx, calling.Destination{Kind: KindVoicemail, ID: idText(boxID)}); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, auditlog.Actor{Via: auditlog.ViaSystem}, auditlog.Entry{Action: "voicemail.box_deleted",
			TargetType: "voicemail_box", TargetID: idText(boxID), DepartmentID: department,
			Details: map[string]any{"reason": "account_deleted", "account_id": idText(accountID), "messages": messages}})
	})
	calling.RegisterDestinationKind(calling.DestinationKind{Name: KindVoicemail, Department: func(ctx context.Context, q store.Querier, id int64) (int64, error) {
		var dept int64
		err := q.QueryRow(ctx, `SELECT department_id FROM voicemail_boxes WHERE id = ? AND (extension_id IS NOT NULL OR kind = 'shared')`, id).Scan(&dept)
		if isNoRows(err) {
			return 0, calling.ErrDestinationInvalid
		}
		return dept, err
	}, Departments: calling.DepartmentsIn("voicemail_boxes")})
	calling.RegisterNumberNameSQL(NumberKind, `(SELECT `+boxName+` FROM voicemail_boxes b LEFT JOIN extensions e ON e.id = b.extension_id WHERE b.id = n.owner_id)`)
	// The box of an extension answers on no number of its own; a shared box
	// may go without one
	calling.RegisterUnnumberedDestinations(KindVoicemail, `SELECT 'voicemail', b.id, COALESCE(x.number, ''), b.department_id
		FROM voicemail_boxes b LEFT JOIN extensions x ON x.id = b.extension_id
		WHERE (b.extension_id IS NOT NULL OR b.kind = 'shared')
			AND NOT EXISTS (SELECT 1 FROM numbers v WHERE v.kind = 'voicemail' AND v.owner_id = b.id)`)
	calling.RegisterDestinationKind(calling.DestinationKind{Name: KindMenu, Department: func(ctx context.Context, q store.Querier, id int64) (int64, error) {
		var dept int64
		err := q.QueryRow(ctx, `SELECT id FROM departments WHERE id = ?`, id).Scan(&dept)
		if isNoRows(err) {
			return 0, calling.ErrDestinationInvalid
		}
		return dept, err
	}, Departments: menuDepartments})
	calling.RegisterDestinationColumns(calling.DestinationColumns{Table: "voicemail_boxes", KindColumn: "operator_kind", IDColumn: "operator_id",
		OnRelease: calling.ReleaseClear, Department: "department_id", Owner: KindVoicemail})
}

func reassignExtensionBox(ctx context.Context, tx *store.Tx, extension calling.Extension, now time.Time) error {
	var previous, current int64
	err := tx.QueryRow(ctx, `UPDATE voicemail_boxes SET extension_id = NULL
		WHERE extension_id = ? AND account_id IS DISTINCT FROM ? RETURNING id`, extension.ID, extension.AccountID).Scan(&previous)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	settings, err := LoadSettings(ctx, tx)
	if err != nil {
		return err
	}
	stamp := store.TimeValue(now)
	if extension.AccountID != nil {
		if err := releaseLeftBoxes(ctx, tx, *extension.AccountID); err != nil {
			return err
		}
	}
	// Calling out of the menu was allowed with the rights of the old
	// extension: whoever manages the new one switches it on again
	err = tx.QueryRow(ctx, `INSERT INTO voicemail_boxes (kind, department_id, extension_id, account_id, delivery, created_at, updated_at)
		VALUES ('extension', ?, ?, ?, ?, ?, ?) ON CONFLICT (account_id) WHERE account_id IS NOT NULL DO UPDATE SET
		extension_id = excluded.extension_id, department_id = excluded.department_id, dial_out = 0, updated_at = excluded.updated_at RETURNING id`,
		extension.DepartmentID, extension.ID, extension.AccountID, settings.DefaultDelivery, stamp, stamp).Scan(&current)
	if err != nil {
		return err
	}
	return calling.RetargetDestination(ctx, tx, calling.Destination{Kind: KindVoicemail, ID: idText(previous)},
		calling.Destination{Kind: KindVoicemail, ID: idText(current)})
}

// menuDepartments lists the dial-in menus: one per department, by the
// department's id (the reach rule of multi-company mode, #368).
func menuDepartments(ctx context.Context, q store.Querier) (map[int64]int64, error) {
	rows, err := q.Query(ctx, `SELECT id FROM departments`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = id
	}
	return out, rows.Err()
}
