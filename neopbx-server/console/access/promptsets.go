package access

import (
	"context"
	"database/sql"
	"errors"
	"strconv"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// ErrPromptSet refuses a prompt set that does not exist, that is another
// company's, or that the account may not see.
var ErrPromptSet = errors.New("access: no such prompt set to speak with")

// CheckPromptSet refuses the prompt set a record of a department names:
// one that does not exist and, in multi-company mode, another company's.
// "" names none. It returns the set's department, 0 for none.
func CheckPromptSet(ctx context.Context, q store.Querier, set string, department int64) (int64, error) {
	if set == "" {
		return 0, nil
	}
	id, err := strconv.ParseInt(set, 10, 64)
	if err != nil || id <= 0 {
		return 0, ErrPromptSet
	}
	var owner int64
	err = q.QueryRow(ctx, `SELECT department_id FROM prompt_sets WHERE id = ?`, id).Scan(&owner)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrPromptSet
	}
	if err != nil {
		return 0, err
	}
	multi, err := MultiCompany(ctx, q)
	if err != nil {
		return 0, err
	}
	if multi && owner != department {
		return 0, ErrPromptSet
	}
	return owner, nil
}

// PromptSetValue is a prompt set as a column of prompt_set_id takes it,
// checked before: NULL for none.
func PromptSetValue(set string) any {
	id, err := strconv.ParseInt(set, 10, 64)
	if err != nil {
		return nil
	}
	return id
}

// PromptSetText is a prompt set's id as the API shows it, "" for 0.
func PromptSetText(set int64) string {
	if set == 0 {
		return ""
	}
	return strconv.FormatInt(set, 10)
}

// RepairPromptSets clears the choices of another company's prompt set that
// were made before the choice was checked: callers never heard such a set,
// but the record could not be saved with it. The server runs it as it starts;
// the audit log names each record.
func RepairPromptSets(ctx context.Context, db *store.DB) error {
	multi, err := MultiCompany(ctx, db)
	if err != nil || !multi {
		return err
	}
	return db.InTx(ctx, func(tx *store.Tx) error {
		for _, u := range promptSetUsers {
			if err := noteOthersPromptSets(ctx, tx, u); err != nil {
				return err
			}
		}
		return forgetOthersPromptSets(ctx, tx)
	})
}

// promptSetUsers are the tables whose records choose a prompt set: the column
// of their department, and what the audit log calls them.
var promptSetUsers = []struct{ table, department, target string }{
	{"departments", "id", "department"},
	{"extensions", "department_id", "extension"},
	{"queues", "department_id", "queue"},
	{"ivr_menus", "department_id", "ivr_menu"},
}

// othersPromptSet is the condition for a record of table that chooses another
// department's prompt set.
func othersPromptSet(table, department string) string {
	return `prompt_set_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM prompt_sets p
		WHERE p.id = ` + table + `.prompt_set_id AND p.department_id = ` + table + `.` + department + `)`
}

// noteOthersPromptSets writes an audit entry for each choice that is about to
// be cleared.
func noteOthersPromptSets(ctx context.Context, tx *store.Tx, u struct{ table, department, target string }) error {
	rows, err := tx.Query(ctx, `SELECT id, `+u.department+`, prompt_set_id FROM `+u.table+` WHERE `+othersPromptSet(u.table, u.department)+` ORDER BY id`)
	if err != nil {
		return err
	}
	var entries []auditlog.Entry
	for rows.Next() {
		var id, department, set int64
		if err := rows.Scan(&id, &department, &set); err != nil {
			rows.Close()
			return err
		}
		entries = append(entries, auditlog.Entry{Action: "prompt_set.choice_cleared", TargetType: u.target, TargetID: strconv.FormatInt(id, 10),
			DepartmentID: department, Details: map[string]any{"prompt_set_id": PromptSetText(set)}})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, e := range entries {
		if err := auditlog.Write(ctx, tx, auditlog.Actor{Via: auditlog.ViaSystem}, e); err != nil {
			return err
		}
	}
	return nil
}

// forgetOthersPromptSets clears every choice of another department's
// prompt set: with several companies each speaks with its own sets only.
func forgetOthersPromptSets(ctx context.Context, tx *store.Tx) error {
	for _, u := range promptSetUsers {
		if _, err := tx.Exec(ctx, `UPDATE `+u.table+` SET prompt_set_id = NULL WHERE `+othersPromptSet(u.table, u.department)); err != nil {
			return err
		}
	}
	return nil
}
