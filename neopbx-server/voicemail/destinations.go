package voicemail

import (
	"context"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/lifecycle"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The store knows a box and the dial-in menu as destinations: DIDs,
// inbound rules, a trunk's default and later forwarding rules point at
// them. A box's operator is a destination too, cleared when it goes.
func init() {
	calling.RegisterExtensionReassignment(reassignExtensionBox)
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
	err = tx.QueryRow(ctx, `INSERT INTO voicemail_boxes (kind, department_id, extension_id, account_id, delivery, created_at, updated_at)
		VALUES ('extension', ?, ?, ?, ?, ?, ?) ON CONFLICT (account_id) WHERE account_id IS NOT NULL DO UPDATE SET
		extension_id = excluded.extension_id, department_id = excluded.department_id, updated_at = excluded.updated_at RETURNING id`,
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
