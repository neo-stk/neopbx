package presence

import (
	"context"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

func init() {
	calling.RegisterCompanyMove(companyMove)
	calling.RegisterFavouriteTargets(favouriteTargets)
}

// companyMove deletes, when an extension moves to another company, the
// favourites of it held by people who do not belong to that company
// (#2543): the extension is no longer theirs to see.
func companyMove(ctx context.Context, tx *store.Tx, extension, department int64, _ time.Time) (calling.CompanyLeft, error) {
	cond := ` WHERE f.extension_id = ? AND NOT ` + access.AccountInCompanySQL("f.account_id", "?")
	rows, err := tx.Query(ctx, `SELECT f.account_id, a.username FROM account_favourites f JOIN accounts a ON a.id = f.account_id`+cond+
		` ORDER BY f.account_id`, extension, department)
	if err != nil {
		return calling.CompanyLeft{}, err
	}
	var left []calling.LeftMembership
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			rows.Close()
			return calling.CompanyLeft{}, err
		}
		left = append(left, calling.LeftMembership{Kind: "favourite", ID: strconv.FormatInt(id, 10), Name: name})
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(left) == 0 {
		return calling.CompanyLeft{}, err
	}
	_, err = tx.Exec(ctx, `DELETE FROM account_favourites WHERE extension_id = ? AND account_id IN (SELECT f.account_id FROM account_favourites f`+
		cond+`)`, extension, extension, department)
	return calling.CompanyLeft{Left: left}, err
}

// favouriteTargets is what the person of an extension may have as a key
// of a new web device: the extensions they see (SeenFrom), as the
// favourites list shows them.
func favouriteTargets(ctx context.Context, q store.Querier, extension int64) (func(target int64) bool, error) {
	w, err := Load(ctx, q)
	if err != nil {
		return nil, err
	}
	seen := w.SeenFrom(extension)
	return func(target int64) bool {
		x, ok := w.Extensions[target]
		return ok && seen.Contains(x.DepartmentID)
	}, nil
}
