package access

import (
	"context"
	"database/sql"
	"errors"
	"strconv"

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
// but the record could not be saved with it. The server runs it as it starts.
func RepairPromptSets(ctx context.Context, db *store.DB) error {
	multi, err := MultiCompany(ctx, db)
	if err != nil || !multi {
		return err
	}
	return db.InTx(ctx, func(tx *store.Tx) error { return forgetOthersPromptSets(ctx, tx) })
}

// forgetOthersPromptSets clears every choice of another department's
// prompt set: with several companies each speaks with its own sets only.
func forgetOthersPromptSets(ctx context.Context, tx *store.Tx) error {
	for table, department := range map[string]string{"departments": "id", "extensions": "department_id", "queues": "department_id", "ivr_menus": "department_id"} {
		if _, err := tx.Exec(ctx, `UPDATE `+table+` SET prompt_set_id = NULL WHERE prompt_set_id IS NOT NULL
			AND NOT EXISTS (SELECT 1 FROM prompt_sets p WHERE p.id = `+table+`.prompt_set_id AND p.department_id = `+table+`.`+department+`)`); err != nil {
			return err
		}
	}
	return nil
}
