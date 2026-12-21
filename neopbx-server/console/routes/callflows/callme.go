package callflows

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/callflows"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// CallMe is the answer of POST /api/call-flows/{id}/call-me: the call that
// rings the person's phones.
type CallMe struct {
	CallID string `json:"call_id"`
}

// callMe rings the person's own extension and, when they answer, runs the
// flow's draft: a real call through the phone system that tries the draft
// before it is published (#954). Everyone else's calls keep running the
// published version. Needs callflow.edit for the flow and an extension of
// one's own with a device online. A person has one trial at a time
// (P137): while it rings or runs, another one is refused with
// call_flow_trial_running.
func (h *handlers) callMe(w http.ResponseWriter, r *http.Request) {
	f, ok := h.flow(w, r, "callflow.edit")
	if !ok {
		return
	}
	p := authn.From(r)
	if p == nil {
		routeutil.Forbidden(w, r)
		return
	}
	// A scoped token has no extension of its own to ring (#1051)
	if routeutil.RefuseTokenNotForSelf(w, r) {
		return
	}
	x, found, err := routeutil.OwnExtension(r, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "extension", err)
		return
	}
	if !found {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.no_extension", "no_extension")
		return
	}
	if h.d.PBX == nil || h.s.Runtime == nil {
		kit.FailCode(w, r, http.StatusConflict, kit.T(r, "api_errors.pbx_asterisk_off", nil), "asterisk_off")
		return
	}
	if _, err := h.s.DraftRunning(r.Context(), f.ID); err != nil {
		fail(w, r, "draft", err)
		return
	}
	account := p.Account.ID
	if !h.trials.reserve(account, func(callID string) bool { return h.callLive(r.Context(), callID) }) {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.call_flow_trial_running", "call_flow_trial_running")
		return
	}
	// The trial belongs to the call, not to this request: a browser that
	// goes away while the call is placed does not free the person while
	// their phone rings (the engine places the call anyway). The limit
	// only guards against an engine that stopped answering.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), placeTimeout)
	defer cancel()
	id, err := h.d.PBX.MakeCall(ctx, engine.CallRequest{ExtensionID: routeutil.IDText(x.ID), Number: f.Number, Own: authn.SignedIn(r),
		Then: h.s.Runtime.Draft(f.ID)})
	if err != nil {
		h.trials.failed(account)
	} else {
		h.trials.placed(account, id)
	}
	switch {
	case errors.Is(err, engine.ErrNoDevice):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.no_device_online", "no_device_online")
		return
	case err != nil:
		routeutil.Internal(w, r, "call", err)
		return
	}
	if !h.write(w, r, "call_me", func(tx *store.Tx) error {
		return audit(r, tx, f, "call_flow.tested", map[string]any{"source": "draft", "call_id": id})
	}) {
		return
	}
	kit.OK(w, r, CallMe{CallID: id})
}

// placeTimeout is the longest "Call my phone" waits for the engine to
// place the trial call.
const placeTimeout = 30 * time.Second

// callLive reports whether a call still rings or runs. When the engine
// cannot say, the call counts as live, so no second trial starts beside
// one that may still run.
func (h *handlers) callLive(ctx context.Context, id string) bool {
	calls, err := h.d.PBX.Calls(ctx)
	if err != nil {
		return true
	}
	for _, c := range calls {
		if c.ID == id {
			return true
		}
	}
	return false
}

// figures answers how a flow's real calls went in the last 7 or 30 days
// (?days=, 7 by default): per step, per way and how its visits ended.
func (h *handlers) figures(w http.ResponseWriter, r *http.Request) {
	f, ok := h.flow(w, r, "callflow.view")
	if !ok {
		return
	}
	days := 7
	if d := r.URL.Query().Get("days"); d != "" {
		n, err := strconv.Atoi(d)
		if err != nil || !slices.Contains(callflows.FigureDays, n) {
			routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.filter_invalid", "filter_invalid")
			return
		}
		days = n
	}
	out, err := callflows.CountFigures(r.Context(), h.d.Store, f.ID, days, time.Now())
	if err != nil {
		routeutil.Internal(w, r, "figures", err)
		return
	}
	kit.OK(w, r, out)
}
