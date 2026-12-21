package recording

import (
	"context"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

func init() { calling.RegisterCompanyMove(companyMove) }

// companyMove deletes, when an extension moves to another company, the
// rules of other departments that apply to it (#2543): from then on only
// the new company's rules decide whether its calls are recorded and
// announced. Recordings the rules made keep their rule's id emptied, as
// DeleteRule leaves them.
func companyMove(ctx context.Context, tx *store.Tx, extension, department int64, _ time.Time) (calling.CompanyLeft, error) {
	const where = ` WHERE applies_to = 'extension' AND extension_id = ? AND (department_id IS NULL OR department_id <> ?)`
	rows, err := tx.Query(ctx, `SELECT id, name, department_id, enabled, direction, mode, announcement, objection_key, allow_control,
		protect, retention_days FROM recording_rules`+where+` ORDER BY id`, extension, department)
	if err != nil {
		return calling.CompanyLeft{}, err
	}
	var left []calling.LeftMembership
	for rows.Next() {
		var id, retention int64
		var dept *int64
		var enabled, control, protect int
		var name, direction, mode, announcement, objection string
		if err := rows.Scan(&id, &name, &dept, &enabled, &direction, &mode, &announcement, &objection, &control, &protect,
			&retention); err != nil {
			rows.Close()
			return calling.CompanyLeft{}, err
		}
		// What it takes to make the rule again (#2536)
		left = append(left, calling.LeftMembership{Kind: "recording_rule", ID: idText(id), Name: name, ServerWide: dept == nil,
			Details: map[string]any{"enabled": enabled == 1, "direction": direction, "mode": mode, "announcement": announcement,
				"objection_key": objection, "allow_control": control == 1, "protect": protect == 1, "retention_days": retention}})
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(left) == 0 {
		return calling.CompanyLeft{}, err
	}
	_, err = tx.Exec(ctx, `DELETE FROM recording_rules`+where, extension, department)
	return calling.CompanyLeft{Left: left}, err
}
