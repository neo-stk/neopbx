package calling

import (
	"context"
	"net/http"
	"slices"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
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
