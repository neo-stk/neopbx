package routeutil

import (
	"database/sql"
	"errors"
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// MayNamePromptSet refuses a record's new prompt set (was is the one it
// had) when the account may not see it: like a set that does not exist.
// The store checks whose set it is.
func MayNamePromptSet(r *http.Request, q store.Querier, set, was string) error {
	if set == "" || set == was {
		return nil
	}
	id, ok := ParseID(set)
	if !ok {
		return calling.ErrPromptSetInvalid
	}
	// The set's own department, whatever the record's is
	var owner int64
	if err := q.QueryRow(r.Context(), `SELECT department_id FROM prompt_sets WHERE id = ?`, id).Scan(&owner); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return calling.ErrPromptSetInvalid
		}
		return err
	}
	if !authn.Grants(r).HasIn("prompt.view", owner) {
		return calling.ErrPromptSetInvalid
	}
	return nil
}
