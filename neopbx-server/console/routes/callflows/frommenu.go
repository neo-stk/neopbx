package callflows

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/callflows"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/ivr"
)

type fromMenuBody struct {
	fields
	// MenuID is the voice menu the flow is made from.
	MenuID string `json:"menu_id"`
	// MoveNumbers moves the numbers that send calls to the menu to the
	// flow, once it is published. When the flow leaves something of the
	// menu out, AcceptLeft must name exactly what (P100): numbers move
	// only once the person saw it.
	MoveNumbers bool     `json:"move_numbers"`
	AcceptLeft  []string `json:"accept_left"`
	// DryRun makes nothing and answers what the flow would leave out.
	DryRun bool `json:"dry_run"`
}

// FromMenu is the answer of POST /api/call-flows/from-menu.
type FromMenu struct {
	// ID is the new flow's.
	ID string `json:"id"`
	// Published is true when the flow checked clean and calls run it.
	Published bool `json:"published"`
	// Left lists what the menu has that the flow leaves out
	// (callflows.Left*).
	Left []string `json:"left"`
	// Moved counts the numbers that send calls to the flow now.
	Moved   int `json:"moved"`
	Skipped int `json:"skipped,omitempty"`
}

// fromMenu makes a flow from a voice menu (#956): it does what the menu
// does on a number of its own, is published when it checks clean, and with
// move_numbers takes over the numbers that sent calls to the menu, those
// the person may change. The menu stays.
func (h *handlers) fromMenu(w http.ResponseWriter, r *http.Request) {
	var in fromMenuBody
	if !kit.Bind(w, r, &in) {
		return
	}
	menuID, err := strconv.ParseInt(in.MenuID, 10, 64)
	if err != nil {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.ivr_menu_not_found", "ivr_menu_not_found")
		return
	}
	g := authn.Grants(r)
	m, err := ivr.Get(r.Context(), h.d.Store, menuID)
	if errors.Is(err, ivr.ErrNotFound) || (err == nil && !g.HasIn("ivr.view", m.DepartmentID)) {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.ivr_menu_not_found", "ivr_menu_not_found")
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "menu", err)
		return
	}
	var f callflows.Flow
	if in.Name == nil || *in.Name == "" {
		name := m.Name
		in.Name = &name
	}
	if err := in.apply(&f); err != nil {
		fail(w, r, "", err)
		return
	}
	if f.DepartmentID == 0 {
		f.DepartmentID = m.DepartmentID
	}
	if !g.HasIn("callflow.edit", f.DepartmentID) {
		routeutil.Forbidden(w, r, "callflow.edit")
		return
	}
	doc, left := callflows.FromMenu(m)
	env, err := h.env(r.Context(), 0, f.DepartmentID)
	if err != nil {
		routeutil.Internal(w, r, "check", err)
		return
	}
	_, fs := callflows.Check(doc, env)
	out := FromMenu{Published: !callflows.HasErrors(fs), Left: left}
	if out.Left == nil {
		out.Left = []string{}
	}
	if in.DryRun {
		kit.OK(w, r, out)
		return
	}
	if in.MoveNumbers && !sameSet(in.AcceptLeft, out.Left) {
		fail(w, r, "", callflows.ErrMenuLeftOut)
		return
	}
	if !h.write(w, r, "from_menu", func(tx *store.Tx) error {
		ctx := r.Context()
		id, err := h.s.Create(ctx, tx, f, doc, authn.Actor(r).Name)
		if err != nil {
			return err
		}
		f.ID = id
		out.ID = routeutil.IDText(id)
		if err := audit(r, tx, f, "call_flow.created", map[string]any{"from_menu": in.MenuID, "left": out.Left}); err != nil {
			return err
		}
		if !out.Published {
			return nil
		}
		// Checked again where it is saved: what the menu pointed at may
		// be gone since (#1763). The flow then stays a draft.
		if err := h.publishable(ctx, tx, f, doc); errors.Is(err, callflows.ErrNotPublishable) {
			out.Published = false
			return nil
		} else if err != nil {
			return err
		}
		version, err := h.s.Publish(ctx, tx, id, doc, "Made from the voice menu "+m.Name, authn.Actor(r).Name)
		if err != nil {
			return err
		}
		if err := audit(r, tx, f, "call_flow.published", map[string]any{"version": version, "note": "from_menu"}); err != nil {
			return err
		}
		if in.MoveNumbers {
			err = moveNumbers(ctx, r, tx, menuID, time.Now(), &out)
		}
		return err
	}) {
		return
	}
	kit.Created(w, r, out)
}

// sameSet reports whether two lists hold the same words.
func sameSet(a, b []string) bool {
	a, b = slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b))
	return slices.Equal(slices.Compact(a), slices.Compact(b))
}

// moveNumbers sends the numbers that sent calls to the menu to the flow,
// those the person may change (number.edit in their department).
func moveNumbers(ctx context.Context, r *http.Request, tx *store.Tx, menu int64, now time.Time, out *FromMenu) error {
	rows, err := tx.Query(ctx, `SELECT id, number, department_id FROM dids WHERE destination_kind = ? AND destination_id = ? ORDER BY number`,
		ivr.Kind, strconv.FormatInt(menu, 10))
	if err != nil {
		return err
	}
	type did struct {
		id, dept int64
		number   string
	}
	var list []did
	for rows.Next() {
		var d did
		if err := rows.Scan(&d.id, &d.number, &d.dept); err != nil {
			rows.Close()
			return err
		}
		list = append(list, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	g := authn.Grants(r)
	destination := calling.Destination{Kind: callflows.Kind, ID: out.ID}
	for _, d := range list {
		if !g.HasIn("number.edit", d.dept) {
			out.Skipped++
			continue
		}
		if err := calling.CheckDestination(ctx, tx, &destination, d.dept); err != nil {
			if !errors.Is(err, calling.ErrDestinationInvalid) {
				return err
			}
			out.Skipped++
			continue
		}
		if _, err := tx.Exec(ctx, `UPDATE dids SET destination_kind = ?, destination_id = ?, updated_at = ? WHERE id = ?`,
			destination.Kind, destination.ID, store.TimeValue(now), d.id); err != nil {
			return err
		}
		if err := auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "did.updated", TargetType: "did",
			TargetID: routeutil.IDText(d.id), DepartmentID: d.dept,
			Details: map[string]any{"number": d.number, "destination": destination}}); err != nil {
			return err
		}
		out.Moved++
	}
	return nil
}
