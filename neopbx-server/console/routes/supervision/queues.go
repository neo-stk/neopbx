package supervision

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/chat"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
	"github.com/neodeskapp/neopbx/neopbx-server/queues/queuestore"
	"github.com/neodeskapp/neopbx/neopbx-server/supervisor"
)

func (h *handlers) now() time.Time { return time.Now().UTC() }

// queueOf reads a queue for a route with a permission guard: a queue
// outside the departments view reaches answers 404, one view reaches but
// need does not 403.
func (h *handlers) queueOf(w http.ResponseWriter, r *http.Request, view, need string) (queuestore.Queue, bool) {
	id, ok := routeutil.ParseID(r.PathValue("id"))
	if !ok {
		fail(w, r, "", queuestore.ErrQueueNotFound)
		return queuestore.Queue{}, false
	}
	x, err := queuestore.Get(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return x, false
	}
	g := authn.Grants(r)
	if !g.HasIn(view, x.DepartmentID) && !g.HasIn(need, x.DepartmentID) {
		fail(w, r, "", queuestore.ErrQueueNotFound)
		return x, false
	}
	if !g.HasIn(need, x.DepartmentID) {
		routeutil.Forbidden(w, r, need)
		return x, false
	}
	return x, true
}

// Supervisors of a queue.

func (h *handlers) supervisors(w http.ResponseWriter, r *http.Request) {
	x, ok := h.queueOf(w, r, "queue.view", "queue.view")
	if !ok {
		return
	}
	list, err := supervisor.Supervisors(r.Context(), h.d.Store, x.ID)
	if err != nil {
		routeutil.Internal(w, r, "supervisors", err)
		return
	}
	kit.OK(w, r, kit.Page[supervisor.Supervisor]{Items: list, Total: len(list), Limit: len(list)})
}

type supervisorsIn struct {
	ExtensionIDs []string `json:"extension_ids"`
}

func (h *handlers) setSupervisors(w http.ResponseWriter, r *http.Request) {
	var in supervisorsIn
	if !kit.Bind(w, r, &in) {
		return
	}
	if in.ExtensionIDs == nil || len(in.ExtensionIDs) > 50 {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.invalid_body", "invalid_body")
		return
	}
	x, ok := h.queueOf(w, r, "queue.view", "queue.edit")
	if !ok {
		return
	}
	ids := make([]int64, 0, len(in.ExtensionIDs))
	for _, s := range in.ExtensionIDs {
		id, ok := routeutil.ParseID(s)
		if !ok {
			fail(w, r, "", supervisor.ErrSupervisorInvalid)
			return
		}
		ids = append(ids, id)
	}
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		changed, err := supervisor.SetSupervisors(r.Context(), tx, x.ID, x.DepartmentID, ids)
		if err != nil || !changed {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "queue.supervisors_updated", TargetType: "queue", TargetID: idText(x.ID),
			DepartmentID: x.DepartmentID, Details: map[string]any{"extension_ids": in.ExtensionIDs}})
	})
	if err != nil {
		fail(w, r, "supervisors", err)
		return
	}
	h.supervisors(w, r)
}

// The live queue monitor.

// supervisorRights are what the person may do in a queue.
type supervisorRights struct {
	Supervised      bool `json:"supervised"`
	MayChangeAgents bool `json:"may_change_agents"`
	MayListen       bool `json:"may_listen"`
}

func (h *handlers) rights(r *http.Request, x queuestore.Queue, supervised bool) supervisorRights {
	g := authn.Grants(r)
	return supervisorRights{
		Supervised:      supervised,
		MayChangeAgents: supervised || g.HasIn("queue.agents", x.DepartmentID),
		MayListen:       supervised || g.HasIn("call.listen", x.DepartmentID),
	}
}

type monitorQueueItem struct {
	ID           string `json:"id"`
	Number       string `json:"number"`
	Name         string `json:"name"`
	DepartmentID string `json:"department_id"`
	supervisorRights
	Waiting *int `json:"waiting"`
}

// supervisedBy lists the queues the person's extension supervises.
func (h *handlers) supervisedBy(r *http.Request) ([]int64, error) {
	x, found, err := h.own(r)
	if err != nil || !found {
		return nil, err
	}
	return supervisor.SupervisedQueues(r.Context(), h.d.Store, x.ID)
}

// monitorQueues lists the queues the person may watch: those queue.view
// reaches and those their extension supervises.
func (h *handlers) monitorQueues(w http.ResponseWriter, r *http.Request) {
	g := authn.Grants(r)
	list, err := allPages(func(limit, offset int) ([]queuestore.Queue, int, error) {
		return queuestore.List(r.Context(), h.d.Store, g.Scope("queue.view"), queuestore.Filter{}, limit, offset)
	})
	if err != nil {
		routeutil.Internal(w, r, "queues", err)
		return
	}
	sup, err := h.supervisedBy(r)
	if err != nil {
		routeutil.Internal(w, r, "supervised", err)
		return
	}
	for _, id := range sup {
		if !slices.ContainsFunc(list, func(q queuestore.Queue) bool { return q.ID == id }) {
			x, err := queuestore.Get(r.Context(), h.d.Store, id)
			if err == nil {
				list = append(list, x)
			}
		}
	}
	live, _ := h.d.Queues.Manager.Summaries(r.Context())
	out := kit.Page[monitorQueueItem]{Items: []monitorQueueItem{}}
	for _, x := range list {
		it := monitorQueueItem{ID: idText(x.ID), Number: x.Number, Name: x.Name, DepartmentID: idText(x.DepartmentID),
			supervisorRights: h.rights(r, x, slices.Contains(sup, x.ID))}
		if s, ok := live[it.ID]; ok {
			n := s.Waiting
			it.Waiting = &n
		}
		out.Items = append(out.Items, it)
	}
	slices.SortStableFunc(out.Items, func(a, b monitorQueueItem) int {
		if len(a.Number) != len(b.Number) {
			return len(a.Number) - len(b.Number)
		}
		if a.Number < b.Number {
			return -1
		}
		if a.Number > b.Number {
			return 1
		}
		return 0
	})
	out.Total, out.Limit = len(out.Items), len(out.Items)
	kit.OK(w, r, out)
}

// watchable reads a queue the person may watch: queue.view in its
// department, or their extension supervises it. Others answer 404.
func (h *handlers) watchable(w http.ResponseWriter, r *http.Request) (queuestore.Queue, bool, bool) {
	id, ok := routeutil.ParseID(r.PathValue("id"))
	if !ok {
		fail(w, r, "", queuestore.ErrQueueNotFound)
		return queuestore.Queue{}, false, false
	}
	x, err := queuestore.Get(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return x, false, false
	}
	supervised := false
	if own, found, err := h.own(r); err == nil && found {
		supervised, err = supervisor.Supervises(r.Context(), h.d.Store, own.ID, x.ID)
		if err != nil {
			routeutil.Internal(w, r, "supervised", err)
			return x, false, false
		}
	}
	if !supervised && !authn.Grants(r).HasIn("queue.view", x.DepartmentID) {
		fail(w, r, "", queuestore.ErrQueueNotFound)
		return x, false, false
	}
	return x, supervised, true
}

type monitorCaller struct {
	Position     int        `json:"position"`
	Number       string     `json:"number"`
	Name         string     `json:"name"`
	WaitingSince httpx.Time `json:"waiting_since"`
	Priority     bool       `json:"priority"`
	SLABreached  bool       `json:"sla_breached"`
	Callback     bool       `json:"callback"`
}

type monitorAgent struct {
	ExtensionID string      `json:"extension_id"`
	Number      string      `json:"number"`
	Name        string      `json:"name"`
	LoggedIn    bool        `json:"logged_in"`
	OnBreak     bool        `json:"on_break"`
	State       *string     `json:"state"`
	WrapUpUntil *httpx.Time `json:"wrap_up_until"`
	Answered    int         `json:"answered"`
	// CallID is the answered call the agent talks in now, MonitorCallID
	// the session listening to it.
	CallID        *string `json:"call_id"`
	MonitorCallID *string `json:"monitor_call_id"`
	// MayBreak says the person may start or end the agent's break here:
	// it holds in every queue of the agent (#567)
	MayBreak bool `json:"may_break"`
}

type monitorQueueOut struct {
	ID         string `json:"id"`
	Number     string `json:"number"`
	Name       string `json:"name"`
	SLASeconds int    `json:"sla_seconds"`
	supervisorRights
	// Live is false while the call engine does not run: callers and the
	// numbers are then empty, the agents come from the store.
	Live                bool            `json:"live"`
	Waiting             int             `json:"waiting"`
	LongestWaitingSince *httpx.Time     `json:"longest_waiting_since"`
	Answered            int             `json:"answered"`
	Abandoned           int             `json:"abandoned"`
	ServiceLevelPercent *int            `json:"service_level_percent"`
	Callers             []monitorCaller `json:"callers"`
	Agents              []monitorAgent  `json:"agents"`
	// Chats are the queue's chat numbers, beside the calls' (#523).
	Chats chat.QueueChats `json:"chats"`
}

func (h *handlers) monitorQueue(w http.ResponseWriter, r *http.Request) {
	x, supervised, ok := h.watchable(w, r)
	if !ok {
		return
	}
	out, err := h.monitorQueueOf(r, x, supervised)
	if err != nil {
		routeutil.Internal(w, r, "live", err)
		return
	}
	kit.OK(w, r, out)
}

func (h *handlers) monitorQueueOf(r *http.Request, x queuestore.Queue, supervised bool) (monitorQueueOut, error) {
	breaks, err := queuestore.Breaks(r.Context(), h.d.Store)
	if err != nil {
		return monitorQueueOut{}, err
	}
	talking, monitored := h.agentCalls(r)
	reach, err := h.breakReachOf(r)
	if err != nil {
		return monitorQueueOut{}, err
	}
	return h.monitorQueueWith(r, x, supervised, queueReads{breaks: breaks, talking: talking, monitored: monitored, reach: reach})
}

// queueReads is what monitorQueueWith needs beside the queue, read once
// for every queue of an answer: who is on a break, who talks in which
// call and which calls someone listens to.
type queueReads struct {
	breaks             map[int64]httpx.Time
	talking, monitored map[string]string
	reach              breakReach
}

func (h *handlers) monitorQueueWith(r *http.Request, x queuestore.Queue, supervised bool, reads queueReads) (monitorQueueOut, error) {
	out := monitorQueueOut{ID: idText(x.ID), Number: x.Number, Name: x.Name, SLASeconds: x.SLASeconds,
		supervisorRights: h.rights(r, x, supervised), Callers: []monitorCaller{}, Agents: []monitorAgent{}}
	live, err := h.d.Queues.Manager.Live(r.Context(), out.ID)
	out.Live = err == nil
	if err != nil && !errors.Is(err, queues.ErrNotRunning) && !errors.Is(err, queues.ErrUnknownQueue) {
		return out, err
	}
	states := map[string]queues.LiveAgent{}
	if out.Live {
		out.Waiting = live.Waiting
		if !live.LongestSince.IsZero() {
			t := httpx.TimeOf(live.LongestSince)
			out.LongestWaitingSince = &t
		}
		c := live.Counters
		out.Answered, out.Abandoned = c.Answered, c.Abandoned
		if c.Answered > 0 && x.SLASeconds > 0 {
			p := c.AnsweredInSLA * 100 / c.Answered
			out.ServiceLevelPercent = &p
		}
		for _, cl := range live.Callers {
			out.Callers = append(out.Callers, monitorCaller{Position: cl.Position, Number: cl.Number, Name: cl.Name,
				WaitingSince: httpx.TimeOf(cl.Since), Priority: cl.Priority, SLABreached: cl.SLABreached, Callback: cl.Callback})
		}
		for _, m := range live.Members {
			states[m.ExtensionID] = m
		}
		chats, err := chat.QueueChatNumbers(r.Context(), h.d.Store, map[string]chat.QueueWindow{
			out.ID: {Since: c.Since, SLASeconds: x.SLASeconds}})
		if err != nil {
			return out, err
		}
		out.Chats = chats[out.ID]
	}
	talking, monitored := reads.talking, reads.monitored
	for _, a := range x.Agents {
		id := idText(a.ExtensionID)
		ma := monitorAgent{ExtensionID: id, Number: a.Number, Name: a.Name, LoggedIn: a.LoggedIn}
		_, ma.OnBreak = reads.breaks[a.ExtensionID]
		ma.MayBreak = a.LoggedIn && reads.reach.may(a.ExtensionID, x)
		if m, ok := states[id]; ok {
			st := string(m.State)
			ma.State, ma.Answered = &st, m.Answered
			if !m.WrapUpUntil.IsZero() {
				t := httpx.TimeOf(m.WrapUpUntil)
				ma.WrapUpUntil = &t
			}
		}
		if c, ok := talking[id]; ok {
			ma.CallID = &c
			if m, ok := monitored[c]; ok {
				ma.MonitorCallID = &m
			}
		}
		out.Agents = append(out.Agents, ma)
	}
	return out, nil
}

// agentCalls maps each extension that talks in an answered call to that
// call, and each call listened to to the session's call.
func (h *handlers) agentCalls(r *http.Request) (map[string]string, map[string]string) {
	if h.d.PBX == nil {
		return agentCallsOf(nil)
	}
	calls, err := h.d.PBX.Calls(r.Context())
	if err != nil {
		return agentCallsOf(nil)
	}
	return agentCallsOf(calls)
}

// agentCallsOf is agentCalls on calls read already.
func agentCallsOf(calls []engine.CallSnapshot) (map[string]string, map[string]string) {
	talking, monitored := map[string]string{}, map[string]string{}
	for _, c := range calls {
		if c.Monitor != nil {
			monitored[c.Monitor.CallID] = c.ID
			continue
		}
		if c.State != engine.CallTalking || c.Emergency {
			continue
		}
		for _, p := range c.Parties {
			if p.ExtensionID != "" {
				talking[p.ExtensionID] = c.ID
			}
		}
	}
	return talking, monitored
}

type agentIn struct {
	LoggedIn *bool `json:"logged_in"`
	OnBreak  *bool `json:"on_break"`
}

// setAgent logs an agent of a queue in or out of it, or starts or ends
// their break, on their behalf: with queue.agents in the queue's
// department, or as the queue's supervisor. A break only for an agent
// signed in to the queue.
func (h *handlers) setAgent(w http.ResponseWriter, r *http.Request) {
	var in agentIn
	if !kit.Bind(w, r, &in) {
		return
	}
	if in.LoggedIn == nil && in.OnBreak == nil {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.invalid_body", "invalid_body")
		return
	}
	x, supervised, ok := h.watchable(w, r)
	if !ok {
		return
	}
	if !h.rights(r, x, supervised).MayChangeAgents {
		routeutil.Forbidden(w, r, "queue.agents")
		return
	}
	ext, ok := routeutil.ParseID(r.PathValue("extension_id"))
	i := slices.IndexFunc(x.Agents, func(a queuestore.Agent) bool { return a.ExtensionID == ext })
	if !ok || i < 0 {
		fail(w, r, "", queuestore.ErrNotAnAgent)
		return
	}
	// A break holds in every queue of the agent, so it is started or ended
	// only through a queue the agent is signed in to, never through one
	// they take no calls from.
	if in.OnBreak != nil {
		loggedIn := x.Agents[i].LoggedIn
		if in.LoggedIn != nil {
			loggedIn = *in.LoggedIn
		}
		if !loggedIn {
			fail(w, r, "", queuestore.ErrAgentSignedOut)
			return
		}
		reach, err := h.breakReachOf(r)
		if err != nil {
			routeutil.Internal(w, r, "break reach", err)
			return
		}
		if !reach.may(ext, x) {
			fail(w, r, "", queuestore.ErrBreakOtherQueues)
			return
		}
	}
	reason := "supervisor"
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		if in.LoggedIn != nil {
			changed, err := h.d.Queues.Store.SetLogin(r.Context(), tx, x.ID, ext, *in.LoggedIn)
			if err != nil {
				return err
			}
			if len(changed) > 0 {
				e := auditlog.Entry{TargetType: "queue", TargetID: idText(x.ID), DepartmentID: x.DepartmentID,
					Details: map[string]any{"extension_id": idText(ext), "reason": reason}}
				if *in.LoggedIn {
					e.Action = "queue.agent_logged_in"
				} else {
					e.Action = "queue.agent_logged_out"
				}
				if err := audit(r, tx, e); err != nil {
					return err
				}
			}
		}
		if in.OnBreak != nil {
			changed, err := h.d.Queues.Store.SetBreak(r.Context(), tx, ext, *in.OnBreak)
			if err != nil || !changed {
				return err
			}
			e := auditlog.Entry{TargetType: "extension", TargetID: idText(ext), DepartmentID: x.DepartmentID,
				Details: map[string]any{"queue_id": idText(x.ID), "reason": reason}}
			if *in.OnBreak {
				e.Action = "queue.break_started"
			} else {
				e.Action = "queue.break_ended"
			}
			return audit(r, tx, e)
		}
		return nil
	})
	if err != nil {
		fail(w, r, "agent", err)
		return
	}
	h.d.Queues.Store.Changed()
	x, err = queuestore.Get(r.Context(), h.d.Store, x.ID)
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	out, err := h.monitorQueueOf(r, x, supervised)
	if err != nil {
		routeutil.Internal(w, r, "live", err)
		return
	}
	for _, a := range out.Agents {
		if a.ExtensionID == strconv.FormatInt(ext, 10) {
			kit.OK(w, r, a)
			return
		}
	}
	fail(w, r, "", queuestore.ErrNotAnAgent)
}

func accessAll() access.Scope { return access.Scope{All: true} }
