package fax

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/lifecycle"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Fax works without setup (docs/fax.md#fax-boxes): every person with an
// extension and every department has a box of their own, made by the
// server the first time it needs it, and a number can take faxes with
// one switch that picks the box itself. A person's box belongs to the
// person, not to the extension (decision P108).

func init() {
	// A department that is deleted takes its automatic box with it, and
	// the automatic boxes of people that are gone. While its own box
	// holds faxes the department is not empty: deleting a department
	// needs no fax permission, so it never deletes faxes.
	access.RegisterDepartmentCleanup(func(ctx context.Context, tx *store.Tx, department int64) error {
		var faxes int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM faxes f JOIN fax_boxes b ON b.id = f.box_id
			WHERE b.department_id = ? AND b.automatic = 1 AND b.kind = 'department'`, department).Scan(&faxes); err != nil {
			return err
		}
		if faxes > 0 {
			return access.ErrDepartmentHasFaxes
		}
		ids, err := boxIDs(ctx, tx, `SELECT id FROM fax_boxes WHERE department_id = ? AND automatic = 1
			AND (kind = 'department' OR account_id IS NULL) ORDER BY id`, department)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if _, _, err := DeleteBox(ctx, tx, id); err != nil {
				return err
			}
		}
		return nil
	})
	// A person who is deleted takes their boxes and faxes with them.
	lifecycle.RegisterDeleteCleanup(DeletePersonBoxes)
	lifecycle.RegisterDeleteCleanup(leaveComputers)
}

func boxIDs(ctx context.Context, q store.Querier, query string, args ...any) ([]int64, error) {
	rows, err := q.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// missingBoxes finds whether EnsureBoxes has anything to do, with reads
// only, so the routes that call it on every request write nothing while
// every box is there.
const missingBoxes = `SELECT 1 FROM extensions e WHERE e.account_id IS NOT NULL
		AND NOT EXISTS (SELECT 1 FROM fax_boxes b WHERE b.kind = 'user' AND b.account_id = e.account_id)
	UNION ALL SELECT 1 FROM departments d
		WHERE NOT EXISTS (SELECT 1 FROM fax_boxes b WHERE b.kind = 'department' AND b.department_id = d.id)
	UNION ALL SELECT 1 FROM fax_boxes b JOIN extensions e ON e.account_id = b.account_id
		WHERE b.automatic = 1 AND b.kind = 'user' AND b.department_id <> e.department_id`

// EnsureBoxes makes the box of every person with an extension who has no
// box of the kind user, and of every department without a box of the
// kind department, and keeps a person's automatic box in their
// extension's department (with its faxes). A person who has a box keeps
// it, also with another extension or none. It never changes another box.
// It reports whether it changed anything.
func EnsureBoxes(ctx context.Context, q store.Querier, now time.Time) (bool, error) {
	var one int
	err := q.QueryRow(ctx, `SELECT COUNT(*) FROM (`+missingBoxes+` LIMIT 1) m`).Scan(&one)
	if err != nil || one == 0 {
		return false, err
	}
	ts := store.TimeValue(now)
	changed := int64(0)
	for _, stmt := range []string{
		`INSERT INTO fax_boxes (department_id, name, kind, extension_id, account_id, automatic, mail_members, created_at, updated_at)
			SELECT e.department_id, '', 'user', e.id, e.account_id, 1, 1, ?, ? FROM extensions e
			WHERE e.account_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM fax_boxes b WHERE b.kind = 'user' AND b.account_id = e.account_id)
			ORDER BY e.id ON CONFLICT DO NOTHING`,
		`INSERT INTO fax_boxes (department_id, name, kind, automatic, mail_members, created_at, updated_at)
			SELECT d.id, '', 'department', 1, 1, ?, ? FROM departments d
			WHERE NOT EXISTS (SELECT 1 FROM fax_boxes b WHERE b.kind = 'department' AND b.department_id = d.id)
			ORDER BY d.id ON CONFLICT DO NOTHING`,
	} {
		res, err := q.Exec(ctx, stmt, ts, ts)
		if err != nil {
			return false, err
		}
		n, _ := res.RowsAffected()
		changed += n
	}
	// A person who moved to another department takes their box along;
	// the faxes follow it, so the department scope stays right.
	moved, err := boxIDs(ctx, q, `SELECT b.id FROM fax_boxes b JOIN extensions e ON e.account_id = b.account_id
		WHERE b.automatic = 1 AND b.kind = 'user' AND b.department_id <> e.department_id ORDER BY b.id`)
	if err != nil {
		return false, err
	}
	for _, id := range moved {
		var from int64
		if err := q.QueryRow(ctx, `SELECT department_id FROM fax_boxes WHERE id = ?`, id).Scan(&from); err != nil {
			return false, err
		}
		if _, err := q.Exec(ctx, `UPDATE fax_boxes SET department_id = (SELECT e.department_id FROM extensions e WHERE e.account_id = fax_boxes.account_id),
			updated_at = ? WHERE id = ?`, ts, id); err != nil {
			return false, err
		}
		if _, err := q.Exec(ctx, `UPDATE faxes SET department_id = (SELECT b.department_id FROM fax_boxes b WHERE b.id = faxes.box_id)
			WHERE box_id = ?`, id); err != nil {
			return false, err
		}
		// The printer may be the one of the company they left
		if err := clearPrinter(ctx, q, id, from, now); err != nil {
			return false, err
		}
		changed++
	}
	return changed > 0, nil
}

// OwnBox is the person's own box: their box of the kind user, the
// automatic one first. A person keeps theirs without an extension; one
// who never had an extension has none (ErrNoExtension). Call EnsureBoxes
// before it.
func OwnBox(ctx context.Context, q store.Querier, accountID int64) (Box, error) {
	var id int64
	err := q.QueryRow(ctx, `SELECT id FROM fax_boxes WHERE kind = 'user' AND account_id = ? ORDER BY automatic DESC, id LIMIT 1`,
		accountID).Scan(&id)
	if isNoRows(err) {
		if _, err := senderExtension(ctx, q, accountID); err != nil {
			return Box{}, err
		}
		return Box{}, ErrBoxNotFound
	}
	if err != nil {
		return Box{}, err
	}
	return GetBox(ctx, q, id)
}

// extensionBox is the own box of the person an extension has now, the
// automatic one first; found is false for an extension without a person
// or a person without a box.
func extensionBox(ctx context.Context, q store.Querier, extensionID int64) (Box, bool, error) {
	var id int64
	err := q.QueryRow(ctx, `SELECT b.id FROM fax_boxes b JOIN extensions e ON e.account_id = b.account_id
		WHERE b.kind = 'user' AND e.id = ? ORDER BY b.automatic DESC, b.id LIMIT 1`, extensionID).Scan(&id)
	if isNoRows(err) {
		return Box{}, false, nil
	}
	if err != nil {
		return Box{}, false, err
	}
	b, err := GetBox(ctx, q, id)
	return b, err == nil, err
}

// departmentBox is a department's box of the kind department, the
// automatic one first.
func departmentBox(ctx context.Context, q store.Querier, department int64) (Box, error) {
	var id int64
	err := q.QueryRow(ctx, `SELECT id FROM fax_boxes WHERE kind = 'department' AND department_id = ?
		ORDER BY automatic DESC, id LIMIT 1`, department).Scan(&id)
	if isNoRows(err) {
		return Box{}, ErrBoxNotFound
	}
	if err != nil {
		return Box{}, err
	}
	return GetBox(ctx, q, id)
}

// DirectExtension is the extension a number leads straight to: its
// destination is an extension with a person. found is false otherwise.
func DirectExtension(ctx context.Context, q store.Querier, d calling.DID) (int64, bool, error) {
	if d.Destination == nil || d.Destination.Kind != calling.KindExtension {
		return 0, false, nil
	}
	id, ok := parseID(d.Destination.ID)
	if !ok {
		return 0, false, nil
	}
	var n int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM extensions WHERE id = ? AND account_id IS NOT NULL`, id).Scan(&n); err != nil {
		return 0, false, err
	}
	return id, n > 0, nil
}

// DetectionBox is the box a number's fax machines go to when nobody chose
// one: the own box of the person the number leads straight to, else the
// box of the number's department. Call EnsureBoxes before it.
func DetectionBox(ctx context.Context, q store.Querier, d calling.DID) (Box, error) {
	ext, direct, err := DirectExtension(ctx, q, d)
	if err != nil {
		return Box{}, err
	}
	if direct {
		b, found, err := extensionBox(ctx, q, ext)
		if err != nil || found {
			return b, err
		}
	}
	return departmentBox(ctx, q, d.DepartmentID)
}

// NewNumbers is calling.Store's hook for numbers just entered
// (Store.OnDIDsCreated, one number or a range): with the setting
// detect_new_numbers each listens for fax machines from the start, into
// the box DetectionBox picks, and follows the number from then on
// (FollowNumbers). A range is done in a few statements (#1495): the boxes
// are looked up once per extension and department, the detection is
// written many numbers at a time, and the audit log names the server once
// per box.
func NewNumbers(ctx context.Context, tx *store.Tx, dids []calling.DID, now time.Time) error {
	set, err := LoadSettings(ctx, tx)
	if err != nil {
		return err
	}
	if set.DetectNewNumbers != DetectAll && set.DetectNewNumbers != DetectDirect {
		return nil
	}
	if _, err := EnsureBoxes(ctx, tx, now); err != nil {
		return err
	}
	multi, err := access.MultiCompany(ctx, tx)
	if err != nil {
		return err
	}
	type direct struct {
		ext   int64
		found bool
	}
	directs := map[string]direct{}
	personBoxes := map[int64]*Box{}
	deptBoxes := map[int64]*Box{}
	var picked []calling.DID
	var boxes []Box
	for _, d := range dids {
		key := ""
		if d.Destination != nil {
			key = d.Destination.Kind + "/" + d.Destination.ID
		}
		dr, ok := directs[key]
		if !ok {
			ext, found, err := DirectExtension(ctx, tx, d)
			if err != nil {
				return err
			}
			dr = direct{ext, found}
			directs[key] = dr
		}
		if set.DetectNewNumbers == DetectDirect && !dr.found {
			continue
		}
		var b *Box
		if dr.found {
			pb, ok := personBoxes[dr.ext]
			if !ok {
				got, found, err := extensionBox(ctx, tx, dr.ext)
				if err != nil {
					return err
				}
				if found {
					pb = &got
				}
				personBoxes[dr.ext] = pb
			}
			b = pb
		}
		if b == nil {
			db, ok := deptBoxes[d.DepartmentID]
			if !ok {
				got, err := departmentBox(ctx, tx, d.DepartmentID)
				if err != nil && !errors.Is(err, ErrBoxNotFound) {
					return err
				}
				if err == nil {
					db = &got
				}
				deptBoxes[d.DepartmentID] = db
			}
			b = db
		}
		// No box, or another company's: the number does not listen
		// rather than fail.
		if b == nil || (multi && b.DepartmentID != d.DepartmentID) {
			continue
		}
		picked = append(picked, d)
		boxes = append(boxes, *b)
	}
	const chunk = 200
	for start := 0; start < len(picked); start += chunk {
		end := min(start+chunk, len(picked))
		var args []any
		for i := start; i < end; i++ {
			args = append(args, picked[i].ID, boxes[i].ID, 1, store.TimeValue(now))
		}
		if _, err := tx.Exec(ctx, `INSERT INTO fax_detection (did_id, box_id, follows, updated_at) VALUES `+
			strings.TrimSuffix(strings.Repeat("(?, ?, ?, ?),", end-start), ",")+`
			ON CONFLICT (did_id) DO UPDATE SET box_id = excluded.box_id, follows = excluded.follows, updated_at = excluded.updated_at`, args...); err != nil {
			return err
		}
	}
	// One audit entry per box: the number for one, the first, the last and
	// how many for a range.
	byBox := map[int64][]int{}
	var order []int64
	for i, b := range boxes {
		if _, ok := byBox[b.ID]; !ok {
			order = append(order, b.ID)
		}
		byBox[b.ID] = append(byBox[b.ID], i)
	}
	for _, id := range order {
		idx := byBox[id]
		first, last, b := picked[idx[0]], picked[idx[len(idx)-1]], boxes[idx[0]]
		details := map[string]any{"did": first.Number, "box": b.Name, "new_number": true}
		if len(idx) > 1 {
			details = map[string]any{"first": first.Number, "last": last.Number, "dids": len(idx), "box": b.Name, "new_number": true}
		}
		if err := auditlog.Write(ctx, tx, systemActor, auditlog.Entry{Action: "fax_detection.set", TargetType: "did", TargetID: idText(first.ID),
			DepartmentID: first.DepartmentID, Details: details}); err != nil {
			return err
		}
	}
	return nil
}

// FollowNumbers points every number whose box the server picked at the
// box it would pick now (DetectionBox): when an extension changes hands,
// its direct numbers take faxes into the new person's own box from then
// on, and a number that leads to nobody any more into its department's.
// A box an admin chose stays. A fax being received keeps the box it
// started in. It returns how many numbers it moved.
func FollowNumbers(ctx context.Context, tx *store.Tx, now time.Time) (int, error) {
	var following int
	if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM (SELECT 1 FROM fax_detection WHERE follows = 1 LIMIT 1) x`).Scan(&following); err != nil || following == 0 {
		return 0, err
	}
	if _, err := EnsureBoxes(ctx, tx, now); err != nil {
		return 0, err
	}
	// It runs on every save of an extension or a number, so one query
	// finds the numbers whose box is not the one DetectionBox would pick
	// and only those are looked at one by one.
	dids, err := boxIDs(ctx, tx, `WITH own AS MATERIALIZED (
			SELECT CAST(e.id AS TEXT) AS ext, (SELECT b.id FROM fax_boxes b WHERE b.kind = 'user' AND b.account_id = e.account_id
				ORDER BY b.automatic DESC, b.id LIMIT 1) AS box
			FROM extensions e WHERE e.account_id IS NOT NULL),
		dept AS MATERIALIZED (
			SELECT p.id AS department_id, (SELECT b.id FROM fax_boxes b WHERE b.kind = 'department' AND b.department_id = p.id
				ORDER BY b.automatic DESC, b.id LIMIT 1) AS box
			FROM departments p)
		SELECT x.did_id FROM fax_detection x JOIN dids d ON d.id = x.did_id
			LEFT JOIN own o ON d.destination_kind = 'extension' AND o.ext = d.destination_id
			LEFT JOIN dept p ON p.department_id = d.department_id
		WHERE x.follows = 1 AND x.box_id <> COALESCE(o.box, p.box, x.box_id)
		ORDER BY x.did_id`)
	if err != nil || len(dids) == 0 {
		return 0, err
	}
	multi, err := access.MultiCompany(ctx, tx)
	if err != nil {
		return 0, err
	}
	moved := 0
	for _, id := range dids {
		var current int64
		if err := tx.QueryRow(ctx, `SELECT box_id FROM fax_detection WHERE did_id = ?`, id).Scan(&current); err != nil {
			return moved, err
		}
		d, err := calling.GetDID(ctx, tx, id)
		if err != nil {
			return moved, err
		}
		b, err := DetectionBox(ctx, tx, d)
		if errors.Is(err, ErrBoxNotFound) {
			continue
		}
		if err != nil {
			return moved, err
		}
		if b.ID == current || (multi && b.DepartmentID != d.DepartmentID) {
			continue
		}
		if _, err := tx.Exec(ctx, `UPDATE fax_detection SET box_id = ?, updated_at = ? WHERE did_id = ?`, b.ID, store.TimeValue(now), id); err != nil {
			return moved, err
		}
		if err := auditlog.Write(ctx, tx, systemActor, auditlog.Entry{Action: "fax_detection.set", TargetType: "did", TargetID: idText(d.ID),
			DepartmentID: d.DepartmentID, Details: map[string]any{"did": d.Number, "box": b.Name, "follows": true}}); err != nil {
			return moved, err
		}
		moved++
	}
	return moved, nil
}

// DeletePersonBoxes deletes a person's boxes with their faxes before the
// account goes (lifecycle.RegisterDeleteCleanup). The numbers that took
// faxes into them because they led to the person go on into their
// department's box; numbers an admin pointed at one of the boxes stop
// listening. The hourly sweep removes the folders of the faxes.
func DeletePersonBoxes(ctx context.Context, tx *store.Tx, accountID int64) error {
	ids, err := boxIDs(ctx, tx, `SELECT id FROM fax_boxes WHERE kind = 'user' AND account_id = ? ORDER BY id`, accountID)
	if err != nil || len(ids) == 0 {
		return err
	}
	for _, id := range ids {
		follow, err := boxIDs(ctx, tx, `SELECT did_id FROM fax_detection WHERE box_id = ? AND follows = 1`, id)
		if err != nil {
			return err
		}
		for _, did := range follow {
			d, err := calling.GetDID(ctx, tx, did)
			if err != nil {
				return err
			}
			dept, err := departmentBox(ctx, tx, d.DepartmentID)
			if errors.Is(err, ErrBoxNotFound) {
				continue
			}
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE fax_detection SET box_id = ? WHERE did_id = ?`, dept.ID, did); err != nil {
				return err
			}
		}
		b, err := GetBox(ctx, tx, id)
		if err != nil {
			return err
		}
		f, _, err := DeleteBox(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := auditlog.Write(ctx, tx, systemActor, auditlog.Entry{Action: "fax_box.deleted", TargetType: "fax_box", TargetID: idText(id),
			DepartmentID: b.DepartmentID, Details: map[string]any{"faxes": len(f), "reason": "account_deleted"}}); err != nil {
			return err
		}
	}
	return nil
}

// WatchNumbers lets numbers entered through cs listen for fax machines
// as the setting detect_new_numbers says (NewNumbers), and keeps the
// numbers whose box the server picked following who they lead to after
// every change of an extension or a number (FollowNumbers).
func WatchNumbers(cs *calling.Store) {
	cs.OnDIDsCreated(NewNumbers)
	cs.OnDirectoryWritten(func(ctx context.Context, tx *store.Tx, now time.Time) error {
		_, err := FollowNumbers(ctx, tx, now)
		return err
	})
}

// removeOrphanBoxes deletes the automatic boxes of people whose account
// went without the cleanup (DeletePersonBoxes), with their faxes. It
// returns the folders to remove.
func (s *Service) removeOrphanBoxes(ctx context.Context) ([]string, int, error) {
	ids, err := boxIDs(ctx, s.o.DB, `SELECT id FROM fax_boxes WHERE automatic = 1 AND kind = 'user' AND account_id IS NULL ORDER BY id`)
	if err != nil {
		return nil, 0, err
	}
	var files []string
	n := 0
	for _, id := range ids {
		err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
			b, err := GetBox(ctx, tx, id)
			if err != nil {
				return err
			}
			f, _, err := DeleteBox(ctx, tx, id)
			if err != nil {
				return err
			}
			files = append(files, f...)
			return auditlog.Write(ctx, tx, systemActor, auditlog.Entry{Action: "fax_box.deleted", TargetType: "fax_box", TargetID: idText(id),
				DepartmentID: b.DepartmentID, Details: map[string]any{"faxes": len(f), "reason": "account_deleted"}})
		})
		switch {
		case errors.Is(err, ErrBoxNotFound), errors.Is(err, ErrBoxInUse):
			continue
		case err != nil:
			return files, n, err
		}
		n++
	}
	return files, n, nil
}
