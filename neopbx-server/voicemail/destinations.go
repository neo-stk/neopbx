package voicemail

import (
	"context"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/lifecycle"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The store knows a box and the dial-in menu as destinations: DIDs,
// inbound rules, a trunk's default and later forwarding rules point at
// them. A box's operator is a destination too, cleared when it goes.
func init() {
	lifecycle.RegisterDeleteCleanup(func(ctx context.Context, tx *store.Tx, accountID int64) error {
		var boxID int64
		err := tx.QueryRow(ctx, `SELECT id FROM voicemail_boxes WHERE account_id = ?`, accountID).Scan(&boxID)
		if isNoRows(err) {
			return nil
		}
		if err != nil {
			return err
		}
		_, err = calling.ReleaseDestination(ctx, tx, calling.Destination{Kind: KindVoicemail, ID: idText(boxID)})
		return err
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
