package calling

import (
	"net/http"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
)

// Missed-call seen state belongs strictly to the signed-in account and its
// own extension:
//
//   - GET /api/me/missed-calls: any signed-in account, no extra permission.
//     Counts ended unanswered calls directed to the signed-in account's own
//     extension after its seen_at watermark (unseen: 0 without an extension).
//   - POST /api/me/missed-calls/seen: any signed-in account, no extra
//     permission. Advances only the signed-in account's seen_at watermark
//     (never backwards). A call_id that does not belong to the signed-in
//     account's own extension answers 404. Publishes calls.missed_seen on
//     /ws/console-events only to the signed-in account's sockets.
func (h *handlers) registerMissed() {
	d := h.d
	d.Router.Get("/api/me/missed-calls", h.getMissedCalls, d.RequireAuth)
	d.Router.Post("/api/me/missed-calls/seen", h.markMissedCallsSeen, d.RequireAuth)
}

func (h *handlers) getMissedCalls(w http.ResponseWriter, r *http.Request) {
	p := authn.From(r)
	if p == nil {
		routeutil.Fail(w, r, http.StatusUnauthorized, "api_errors.unauthorized", "unauthorized")
		return
	}
	extID := ""
	if x, ok := h.ownExtension(r); ok {
		extID = idText(x.ID)
	}
	summary, err := calling.CountUnseenMissedCalls(r.Context(), h.d.Store, p.Account.ID, extID)
	if err != nil {
		routeutil.Internal(w, r, "missed calls", err)
		return
	}
	kit.OK(w, r, summary)
}

func (h *handlers) markMissedCallsSeen(w http.ResponseWriter, r *http.Request) {
	p := authn.From(r)
	if p == nil {
		routeutil.Fail(w, r, http.StatusUnauthorized, "api_errors.unauthorized", "unauthorized")
		return
	}
	var in struct {
		SeenAt *httpx.Time `json:"seen_at"`
		CallID string      `json:"call_id"`
	}
	if !kit.BindOptional(w, r, &in) {
		return
	}
	extID := ""
	if x, ok := h.ownExtension(r); ok {
		extID = idText(x.ID)
	}
	now := time.Now().UTC()
	var target time.Time
	callID := strings.TrimSpace(in.CallID)
	if callID != "" {
		own, err := routeutil.OwnCalls(r, h.d.Store)
		if err != nil {
			routeutil.Internal(w, r, "own calls", err)
			return
		}
		c, found, err := calling.GetVisibleCall(r.Context(), h.d.Store, callID, access.Scope{}, access.Scope{}, own)
		if err != nil {
			routeutil.Internal(w, r, "read call", err)
			return
		}
		if !found {
			routeutil.Fail(w, r, http.StatusNotFound, "api_errors.call_not_found", "call_not_found")
			return
		}
		if c.EndedAt != nil {
			target = c.EndedAt.Time
		} else {
			target = c.StartedAt.Time
		}
	}
	if in.SeenAt != nil {
		if target.IsZero() || in.SeenAt.Time.After(target) {
			target = in.SeenAt.Time
		}
	}
	if target.IsZero() {
		target = now
		latest, err := calling.LatestMissedCallTime(r.Context(), h.d.Store, extID)
		if err != nil {
			routeutil.Internal(w, r, "latest missed call", err)
			return
		}
		if latest.After(target) {
			target = latest
		}
	}
	var summary calling.MissedCallsSummary
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		var err error
		summary, err = calling.MarkMissedCallsSeen(r.Context(), tx, p.Account.ID, extID, target, now)
		return err
	})
	if err != nil {
		routeutil.Internal(w, r, "mark missed calls seen", err)
		return
	}
	live.PublishMissedCallsSeen(h.d.Bus, p.Account.ID, live.MissedCalls{
		Unseen: summary.Unseen,
		SeenAt: summary.SeenAt,
	})
	kit.OK(w, r, summary)
}
