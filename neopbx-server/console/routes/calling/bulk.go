package calling

import (
	"context"
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// refusal is a refusal of the store as the shared bulk and import answers
// carry it, with the field it is about; any other error stays as it is.
func refusal(err error, field string) error {
	p, ok := calling.AsProblem(err)
	if !ok {
		return err
	}
	vars := kit.Vars{}
	for k, v := range p.Vars {
		vars[k] = v
	}
	return &routeutil.Refusal{Status: p.Status, Code: p.Code, Vars: vars, Column: field}
}

// bulkUpdateExtensions changes several extensions at once (EXT-42, #330):
// the department, whether they are on, the outside calls, whether they
// show their number, the ring time and whether directories list them. All or nothing in one transaction,
// each extension saved and audited as PATCH /api/extensions/{id} does.
// An extension the caller may not see refuses the request as one that does
// not exist, one they see but may not change with 403.
func (h *handlers) bulkUpdateExtensions(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs             []string `json:"ids"`
		Check           bool     `json:"check"`
		DepartmentID    *string  `json:"department_id"`
		Enabled         *bool    `json:"enabled"`
		OutboundCalls   *string  `json:"outbound_calls"`
		ShowNumber      *string  `json:"show_number"`
		RingSeconds     *int     `json:"ring_seconds"`
		HideInPhonebook *bool    `json:"hide_in_phonebook"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	notFound := func() { problem(w, r, calling.ErrExtensionNotFound) }
	ids, ok := routeutil.BulkIDs(w, r, in.IDs, notFound)
	if !ok {
		return
	}
	change := extensionFields{DepartmentID: in.DepartmentID, Enabled: in.Enabled, OutboundCalls: in.OutboundCalls,
		ShowNumber: in.ShowNumber, RingSeconds: in.RingSeconds, HideInPhonebook: in.HideInPhonebook}
	if change == (extensionFields{}) {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.bulk_no_change", "bulk_no_change")
		return
	}
	g := authn.Grants(r)
	if in.DepartmentID != nil {
		if id, ok := routeutil.ParseID(*in.DepartmentID); !ok || !g.HasIn("extension.edit", id) {
			problem(w, r, calling.ErrDepartmentInvalid)
			return
		}
	}
	var keys routeutil.PhoneKeys
	var changes []extensionChange
	started := false
	answer, ok := routeutil.Bulk(w, r, h.d.Store, ids, in.Check, notFound,
		func(ctx context.Context, tx *store.Tx, id int64) (string, error) {
			if !started {
				started = true
				if err := keys.Before(ctx, tx); err != nil {
					return "", err
				}
			}
			x, err := calling.GetExtension(ctx, tx, id)
			if err == calling.ErrExtensionNotFound || err == nil && !g.HasIn("extension.view", x.DepartmentID) && !g.HasIn("extension.edit", x.DepartmentID) {
				return "", routeutil.ErrNotThere
			}
			if err != nil {
				return "", err
			}
			if !g.HasIn("extension.edit", x.DepartmentID) {
				return x.Number, routeutil.NotAllowed("extension.edit")
			}
			name, from := x.Number, x.DepartmentID
			if err := change.apply(&x); err != nil {
				return name, refusal(err, "")
			}
			c, err := h.saveExtension(r, tx, x, from, &keys, true)
			if err != nil {
				return name, refusal(err, "")
			}
			changes = append(changes, c)
			return name, nil
		},
		func(ctx context.Context, tx *store.Tx) error { return keys.After(ctx, tx) })
	if !ok {
		return
	}
	h.s.Changed()
	h.extensionsSaved(r, changes, &keys)
	kit.OK(w, r, answer)
}
