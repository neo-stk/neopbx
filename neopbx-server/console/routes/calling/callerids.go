package calling

import (
	"context"
	"net/http"
	"slices"

	"github.com/neodeskapp/neopbx/neopbx-server/bridges"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// callerID is a number a person may show on an outside call (#402), with
// the name of the line it belongs to.
type callerID struct {
	Number string `json:"number"`
	Line   string `json:"line"`
}

// myCallerIDs is GET /api/me/caller-ids: the numbers the person's outside
// calls may show, their own first, and the one shown without a choice.
type myCallerIDs struct {
	Items   []callerID `json:"items"`
	Default string     `json:"default"`
}

func (h *handlers) registerCallerIDs() {
	h.d.Router.Get("/api/me/caller-ids", h.getMyCallerIDs, h.d.RequireAuth)
	h.d.Router.Post("/api/me/caller-ids/shown", h.shownCallerID, h.d.RequireAuth)
}

func (h *handlers) getMyCallerIDs(w http.ResponseWriter, r *http.Request) {
	x, ok := h.ownExtension(r)
	if !ok {
		if !routeutil.RefuseTokenNotForSelf(w, r) {
			problem(w, r, calling.ErrExtensionNotFound)
		}
		return
	}
	list, def, err := h.callerIDs(r.Context(), x)
	if err != nil {
		routeutil.Internal(w, r, "caller ids", err)
		return
	}
	kit.OK(w, r, myCallerIDs{Items: list, Default: def})
}

// callerIDs lists the numbers an outside call of x may show, as the
// engine checks them (engine.Routing.CallerIDs), and the default one.
func (h *handlers) callerIDs(ctx context.Context, x calling.Extension) ([]callerID, string, error) {
	dir, err := h.s.Directory().Fresh(ctx)
	if err != nil {
		return nil, "", err
	}
	routing, err := dir.Routing(ctx)
	if err != nil {
		return nil, "", err
	}
	u, err := dir.Extension(ctx, idText(x.ID))
	if err != nil {
		return nil, "", err
	}
	out := []callerID{}
	for _, n := range routing.CallerIDs(u) {
		line := ""
		for _, t := range routing.Trunks {
			if t.MainNumber == n || slices.Contains(t.Numbers, n) {
				if line == "" || t.Name < line {
					line = t.Name
				}
			}
		}
		out = append(out, callerID{Number: n, Line: line})
	}
	def := ""
	if len(out) > 0 {
		def = out[0].Number
	}
	return out, def, nil
}

// shownNumber is what an outside call to a number would show.
type shownNumber struct {
	// Number is E.164, "" when the call shows none of the person's or
	// nothing can be said: an internal number, an emergency number, a help
	// line, a hidden call, one over a bridge or one that is refused.
	Number string `json:"number"`
	// SetByRule is true when the outbound rule of the dialled number says
	// what is shown, so a choice changes nothing.
	SetByRule bool `json:"set_by_rule"`
}

// shownCallerID answers which number the person's own call to a number
// would show, decided as the engine decides it, so the dial pad can say so
// before the call. It is a POST so the dialled number stays out of
// addresses and logs, and it keeps the number nowhere.
func (h *handlers) shownCallerID(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Number   string `json:"number"`
		CallerID string `json:"caller_id"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	x, ok := h.ownExtension(r)
	if !ok {
		if !routeutil.RefuseTokenNotForSelf(w, r) {
			problem(w, r, calling.ErrExtensionNotFound)
		}
		return
	}
	if in.Number == "" || !numberFits(in.Number) {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.number_invalid", "number_invalid")
		return
	}
	out, err := h.shown(r.Context(), x, in.Number, in.CallerID)
	if err != nil {
		routeutil.Internal(w, r, "shown number", err)
		return
	}
	kit.OK(w, r, out)
}

func (h *handlers) shown(ctx context.Context, x calling.Extension, number, chosen string) (shownNumber, error) {
	var out shownNumber
	dir, err := h.s.Directory().Fresh(ctx)
	if err != nil {
		return out, err
	}
	routing, err := dir.Routing(ctx)
	if err != nil {
		return out, err
	}
	if routing, err = bridges.AddTo(ctx, h.d.Store, routing); err != nil {
		return out, err
	}
	u, err := dir.Extension(ctx, idText(x.ID))
	if err != nil {
		return out, err
	}
	u, _ = routing.ShowingChosen(u, chosen)
	d, err := engine.DecideOwn(ctx, dir, routing, u, engine.Device{}, number, false)
	if err != nil || d.Kind != engine.DecideOutbound || d.Anonymous || d.HelpLine {
		return out, err
	}
	for _, t := range d.Trunks {
		if t.Skipped != "" {
			continue
		}
		if routing.Trunks[t.TrunkID].Bridge == nil {
			out = shownNumber{Number: t.CallerIDE164, SetByRule: routing.SetsNumber(d.RuleID)}
		}
		break
	}
	return out, nil
}
