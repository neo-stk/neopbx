package routeutil

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The one shape of a request that changes several records at once
// (extensions, accounts): the ids and the change, all or nothing in one
// transaction. With check it answers what would happen to each record and
// changes nothing.
//
// A record the caller may not see answers exactly as one that does not
// exist, and the answer does not say which one it was. Every other refusal
// names its record, also the 403 of one the caller sees but may not change,
// as the route that changes one record answers it.

// MaxBulk is how many records one request changes.
const MaxBulk = 500

// ErrNotThere is returned by a change for a record that does not exist or
// that the caller may not see.
var ErrNotThere = errors.New("no such record for the caller")

// NotAllowed is Forbidden for a record of a bulk change.
func NotAllowed(permission string) *Refusal {
	return &Refusal{Status: http.StatusForbidden, Key: "api_errors.not_allowed_here_named", Code: "permission_denied", Vars: kit.Vars{"permission": permission}}
}

// Refusal is why a record or a cell is refused: a code and its text.
type Refusal struct {
	Status int
	Code   string
	Key    string
	Vars   kit.Vars
	// Name is the record's name for the answer of a bulk change.
	Name string
	// Column is the cell's field, for an import.
	Column string
}

func (e *Refusal) Error() string { return e.Code }

func (e *Refusal) text(r *http.Request) string {
	key := e.Key
	if key == "" {
		key = "api_errors." + e.Code
	}
	return kit.T(r, key, e.Vars)
}

// BulkItem is what a change did, or would do, to one record.
type BulkItem struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	OK    bool   `json:"ok"`
	Code  string `json:"code"`
	Error string `json:"error"`
}

// BulkAnswer answers a change of several records.
type BulkAnswer struct {
	Items []BulkItem `json:"items"`
	// Valid is how many could be changed, Changed how many were.
	Valid   int `json:"valid"`
	Changed int `json:"changed"`
}

// errCheckOnly rolls a check back.
var errCheckOnly = errors.New("check only")

// BulkIDs reads the ids of a bulk request, each once; it answers the
// refusal of a bad count or id itself.
func BulkIDs(w http.ResponseWriter, r *http.Request, raw []string, notFound func()) ([]int64, bool) {
	if len(raw) == 0 || len(raw) > MaxBulk {
		Fail(w, r, http.StatusBadRequest, "api_errors.bulk_size", "bulk_size")
		return nil, false
	}
	ids := make([]int64, 0, len(raw))
	for _, s := range raw {
		id, ok := ParseID(s)
		if !ok {
			notFound()
			return nil, false
		}
		ids = append(ids, id)
	}
	// In one order, so two requests never wait for each other's rows
	slices.Sort(ids)
	return slices.Compact(ids), true
}

// Bulk runs change for every id in one transaction and answers. change
// returns the record's name, and as its error ErrNotThere, a *Refusal, or
// anything else for a fault. after runs in the transaction once every
// record is changed (nil for nothing). It reports whether the change was
// made; the caller then tells the rest of the server and calls OK with the
// answer.
func Bulk(w http.ResponseWriter, r *http.Request, db *store.DB, ids []int64, check bool, notFound func(),
	change func(ctx context.Context, tx *store.Tx, id int64) (string, error), after func(ctx context.Context, tx *store.Tx) error) (BulkAnswer, bool) {
	ctx := r.Context()
	out := BulkAnswer{Items: make([]BulkItem, 0, len(ids))}
	err := db.InTx(ctx, func(tx *store.Tx) error {
		for _, id := range ids {
			name, err := change(ctx, tx, id)
			item := BulkItem{ID: IDText(id), Name: name, OK: err == nil}
			var no *Refusal
			switch {
			case err == nil:
				out.Valid++
			case errors.As(err, &no) && check:
				item.Code, item.Error = no.Code, no.text(r)
			case errors.As(err, &no):
				no.Name = name
				return no
			default:
				return err
			}
			out.Items = append(out.Items, item)
		}
		if check {
			return errCheckOnly
		}
		if after != nil {
			return after(ctx, tx)
		}
		return nil
	})
	var no *Refusal
	switch {
	case err == nil:
		out.Changed = len(out.Items)
		return out, true
	case errors.Is(err, errCheckOnly):
		kit.OK(w, r, out)
	case errors.Is(err, ErrNotThere):
		notFound()
	case errors.Is(err, ErrAnswered):
	case errors.As(err, &no):
		kit.FailCode(w, r, no.Status, kit.T(r, "api_errors.bulk_record", kit.Vars{"name": no.Name, "error": no.text(r)}), no.Code)
	default:
		Internal(w, r, "bulk", err)
	}
	return out, false
}
