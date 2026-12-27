package queues

import (
	"net/http"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/queues/queuestore"
)

// An agent's own queues need no permission: a person sees the queues their
// extension is an agent of, logs in and out of them and takes a break.

// own is the signed-in account's extension; without one the request is
// refused with queue_no_extension.
func (h *handlers) own(w http.ResponseWriter, r *http.Request) (calling.Extension, bool) {
	if authn.From(r) != nil {
		x, found, err := routeutil.OwnExtension(r, h.d.Store)
		if err != nil {
			routeutil.Internal(w, r, "extension", err)
			return x, false
		}
		if found {
			return x, true
		}
		if routeutil.RefuseTokenNotForSelf(w, r) {
			return x, false
		}
	}
	fail(w, r, "", queuestore.ErrNoExtension)
	return calling.Extension{}, false
}

// myQueue is one queue of the signed-in agent. state and waiting are null
// while the call engine does not run.
type myQueue struct {
	QueueID  string  `json:"queue_id"`
	Number   string  `json:"number"`
	Name     string  `json:"name"`
	Skill    int     `json:"skill"`
	LoggedIn bool    `json:"logged_in"`
	State    *string `json:"state"`
	Waiting  *int    `json:"waiting"`
}

func (h *handlers) myList(r *http.Request, ext int64, limit, offset int) ([]myQueue, int, error) {
	list, total, err := queuestore.List(r.Context(), h.d.Store, access.Scope{All: true},
		queuestore.Filter{ExtensionID: ext}, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	live, _ := h.s.Manager.AgentQueues(r.Context(), idText(ext))
	out := []myQueue{}
	for _, x := range list {
		q := myQueue{QueueID: idText(x.ID), Number: x.Number, Name: x.Name}
		for _, a := range x.Agents {
			if a.ExtensionID == ext {
				q.Skill, q.LoggedIn = a.Skill, a.LoggedIn
			}
		}
		if l, ok := live[q.QueueID]; ok {
			st, n := string(l.State), l.Waiting
			q.State, q.Waiting = &st, &n
		}
		out = append(out, q)
	}
	return out, total, nil
}

func (h *handlers) myQueues(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	x, ok := h.own(w, r)
	if !ok {
		return
	}
	items, total, err := h.myList(r, x.ID, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	kit.OK(w, r, kit.Page[myQueue]{Items: items, Total: total, Limit: limit, Offset: offset})
}

func (h *handlers) setMyQueue(w http.ResponseWriter, r *http.Request) {
	x, ok := h.own(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r, "id", queuestore.ErrNotAnAgent)
	if !ok {
		return
	}
	var in loginIn
	if !kit.Bind(w, r, &in) {
		return
	}
	if in.LoggedIn == nil {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.invalid_body", "invalid_body")
		return
	}
	if !h.login(w, r, id, x.ID, *in.LoggedIn, "self") {
		return
	}
	items, _, err := h.myList(r, x.ID, 1000, 0)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	for _, q := range items {
		if q.QueueID == idText(id) {
			kit.OK(w, r, q)
			return
		}
	}
	fail(w, r, "", queuestore.ErrNotAnAgent)
}

// agent is the signed-in agent's state across their queues.
type agent struct {
	ExtensionID    string      `json:"extension_id"`
	Queues         int         `json:"queues"`
	LoggedInQueues int         `json:"logged_in_queues"`
	OnBreak        bool        `json:"on_break"`
	BreakStartedAt *httpx.Time `json:"break_started_at"`
	BreakReason    string      `json:"break_reason"`
	BreakReasonID  *string     `json:"break_reason_id"`
}

func (h *handlers) agentOf(r *http.Request, ext int64) (agent, error) {
	out := agent{ExtensionID: idText(ext)}
	items, total, err := h.myList(r, ext, 1000, 0)
	if err != nil {
		return out, err
	}
	out.Queues = total
	for _, q := range items {
		if q.LoggedIn {
			out.LoggedInQueues++
		}
	}
	br, err := queuestore.BreakDetails(r.Context(), h.d.Store, ext)
	if err != nil {
		return out, err
	}
	out.BreakStartedAt = br.StartedAt
	out.OnBreak = br.StartedAt != nil
	out.BreakReason = br.Reason
	out.BreakReasonID = br.ReasonID
	return out, nil
}

// myAgent serves GET /api/me/agent for the signed-in account's own
// extension without extra permissions. It returns queue counts, break
// state, active break_reason and break_reason_id.
func (h *handlers) myAgent(w http.ResponseWriter, r *http.Request) {
	x, ok := h.own(w, r)
	if !ok {
		return
	}
	a, err := h.agentOf(r, x.ID)
	if err != nil {
		routeutil.Internal(w, r, "agent", err)
		return
	}
	kit.OK(w, r, a)
}

type agentChange struct {
	OnBreak  *bool   `json:"on_break"`
	LoggedIn *bool   `json:"logged_in"`
	Reason   *string `json:"reason"`
	ReasonID *string `json:"reason_id"`
}

// setMyAgent serves PATCH /api/me/agent for the signed-in account's own
// extension without extra permissions. on_break starts or ends a break,
// logged_in logs into or out of every queue, and reason or reason_id sets
// the break reason. A reason_id must refer to a server-wide break reason
// or one belonging to the extension's own department (404 otherwise).
func (h *handlers) setMyAgent(w http.ResponseWriter, r *http.Request) {
	x, ok := h.own(w, r)
	if !ok {
		return
	}
	var in agentChange
	if !kit.Bind(w, r, &in) {
		return
	}
	hasReason := in.Reason != nil || in.ReasonID != nil
	if in.OnBreak == nil && in.LoggedIn == nil && !hasReason {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.invalid_body", "invalid_body")
		return
	}
	toBreak := in.OnBreak != nil || hasReason
	if !toBreak && !h.login(w, r, 0, x.ID, *in.LoggedIn, "self") {
		return
	}
	if toBreak {
		if !h.write(w, r, "break", func(tx *store.Tx) error {
			// In one transaction: a refused break leaves the login as it was
			if in.LoggedIn != nil {
				if err := h.loginTx(r, tx, 0, x.ID, *in.LoggedIn, "self"); err != nil {
					return err
				}
			}
			cur, err := queuestore.BreakDetails(r.Context(), tx, x.ID)
			if err != nil {
				return err
			}
			// Ending a break clears any active reason.
			if in.OnBreak != nil && !*in.OnBreak {
				changed, err := h.s.Store.SetBreakWithReason(r.Context(), tx, x.ID, false, "", nil)
				if err != nil || !changed {
					return err
				}
				return audit(r, tx, auditlog.Entry{
					Action:       "queue.break_ended",
					TargetType:   "extension",
					TargetID:     idText(x.ID),
					DepartmentID: x.DepartmentID,
				})
			}
			// Updating reason without on_break requires an active break.
			if in.OnBreak == nil && cur.StartedAt == nil {
				return &calling.Problem{Status: http.StatusBadRequest, Code: "invalid_body"}
			}
			// Legacy {on_break: true} while already on break leaves the current reason intact.
			if cur.StartedAt != nil && !hasReason {
				return nil
			}
			var reason string
			var reasonID *int64
			if in.ReasonID != nil && strings.TrimSpace(*in.ReasonID) != "" {
				rid, ok := routeutil.ParseID(strings.TrimSpace(*in.ReasonID))
				if !ok {
					return &calling.Problem{Status: http.StatusNotFound, Code: "not_found"}
				}
				br, found, err := queuestore.GetBreakReason(r.Context(), tx, rid)
				if err != nil {
					return err
				}
				if !found || (br.Department != nil && *br.Department != x.DepartmentID) {
					return &calling.Problem{Status: http.StatusNotFound, Code: "not_found"}
				}
				reason = br.Name
				reasonID = &br.ID
			} else if in.Reason != nil {
				reason = strings.TrimSpace(*in.Reason)
			}
			changed, err := h.s.Store.SetBreakWithReason(r.Context(), tx, x.ID, true, reason, reasonID)
			if err != nil || !changed {
				return err
			}
			details := map[string]any{}
			if reason != "" {
				details["reason"] = reason
			}
			if reasonID != nil {
				details["reason_id"] = idText(*reasonID)
			}
			return audit(r, tx, auditlog.Entry{
				Action:       "queue.break_started",
				TargetType:   "extension",
				TargetID:     idText(x.ID),
				DepartmentID: x.DepartmentID,
				Details:      details,
			})
		}) {
			return
		}
	}
	a, err := h.agentOf(r, x.ID)
	if err != nil {
		routeutil.Internal(w, r, "agent", err)
		return
	}
	kit.OK(w, r, a)
}
