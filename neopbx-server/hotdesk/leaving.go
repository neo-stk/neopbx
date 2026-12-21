package hotdesk

import (
	"context"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

func init() { calling.RegisterPersonLeaving(personLeaving) }

// personLeaving clears the hot-desk PIN of a person who leaves an extension
// and logs the extension out of the shared phones it is logged in at: the
// next person sets a PIN of their own.
func personLeaving(ctx context.Context, tx *store.Tx, extensionID int64, now time.Time) error {
	at := store.TimeValue(now)
	if _, err := tx.Exec(ctx, `UPDATE hotdesk_users SET pin_hash = '', failures = 0, locked_until = NULL, updated_at = ? WHERE extension_id = ?`,
		at, extensionID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE hotdesk_devices SET extension_id = NULL, logged_in_at = NULL, updated_at = ? WHERE extension_id = ?`,
		at, extensionID)
	return err
}

func init() { calling.RegisterCompanyMove(companyMove) }

// companyMove ends, when an extension moves to another company, its logins
// at shared phones of other departments and the logins of other
// departments' extensions at its own shared phones, which move with it
// (#2543): in multi-company mode a login holds only within one department.
// The phones fetch their files again.
func companyMove(ctx context.Context, tx *store.Tx, extension, department int64, now time.Time) (calling.CompanyLeft, error) {
	// A phone is in its home extension's department, the moving
	// extension's counts as in the new one
	const where = ` FROM hotdesk_devices h JOIN devices d ON d.id = h.device_id JOIN extensions home ON home.id = d.extension_id
		JOIN extensions x ON x.id = h.extension_id
		WHERE (h.extension_id = ? OR d.extension_id = ?)
		AND CASE WHEN d.extension_id = ? THEN ? ELSE home.department_id END <> CASE WHEN h.extension_id = ? THEN ? ELSE x.department_id END`
	args := []any{extension, extension, extension, department, extension, department}
	rows, err := tx.Query(ctx, `SELECT h.device_id, d.name, d.extension_id = ?, x.id, x.number,
		CASE WHEN d.extension_id = ? THEN ? ELSE home.department_id END`+where+` ORDER BY h.device_id`,
		append([]any{extension, extension, department}, args...)...)
	if err != nil {
		return calling.CompanyLeft{}, err
	}
	var left calling.CompanyLeft
	for rows.Next() {
		var id, who, phoneDept int64
		var name, number string
		var moves bool
		if err := rows.Scan(&id, &name, &moves, &who, &number, &phoneDept); err != nil {
			rows.Close()
			return calling.CompanyLeft{}, err
		}
		// Who was logged in, to log them in again (#2536). A shared phone
		// of the moving extension goes to the new company with it: the
		// old company's entry names the login, not the phone
		m := calling.LeftMembership{Kind: "hotdesk_login", ID: idText(id), Name: name,
			Details: map[string]any{"extension_id": idText(who), "number": number}, Device: id, DeviceDepartment: phoneDept}
		if moves {
			m.ID, m.Name = "", ""
		}
		left.Left = append(left.Left, m)
		left.Devices = append(left.Devices, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return calling.CompanyLeft{}, err
	}
	for _, id := range left.Devices {
		if _, err := tx.Exec(ctx, `UPDATE hotdesk_devices SET extension_id = NULL, logged_in_at = NULL, updated_at = ? WHERE device_id = ?`,
			store.TimeValue(now), id); err != nil {
			return calling.CompanyLeft{}, err
		}
	}
	return left, nil
}
