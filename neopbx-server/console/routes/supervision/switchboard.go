package supervision

import (
	"net/http"
	"slices"

	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/presence"
	"github.com/neodeskapp/neopbx/neopbx-server/queues/queuestore"
)

// boardParty is one side of a call on the switchboard.
type boardParty struct {
	ExtensionID string `json:"extension_id"`
	Number      string `json:"number"`
	Name        string `json:"name"`
}

type boardCall struct {
	CallID    string `json:"call_id"`
	State     string `json:"state"`
	Direction string `json:"direction"`
	OnHold    bool   `json:"on_hold"`
	Emergency bool   `json:"emergency"`
	// HelpLine marks a call to a help line: Peer has no number.
	HelpLine bool       `json:"help_line"`
	Peer     boardParty `json:"peer"`
	Since    httpx.Time `json:"since"`
}

type boardExtension struct {
	ExtensionID   string      `json:"extension_id"`
	Number        string      `json:"number"`
	Name          string      `json:"name"`
	DepartmentID  string      `json:"department_id"`
	Status        string      `json:"status"`
	StatusMessage string      `json:"status_message"`
	Line          string      `json:"line"`
	DevicesOnline int         `json:"devices_online"`
	Calls         []boardCall `json:"calls"`
}

type boardQueueRef struct {
	ID     string `json:"id"`
	Number string `json:"number"`
	Name   string `json:"name"`
}

type waitingCall struct {
	CallID       string         `json:"call_id"`
	Kind         string         `json:"kind"`
	From         boardParty     `json:"from"`
	To           boardParty     `json:"to"`
	Queue        *boardQueueRef `json:"queue"`
	DepartmentID string         `json:"department_id"`
	Since        httpx.Time     `json:"since"`
	// MayDivert says whether the person may send the call elsewhere or
	// pick it up.
	MayDivert bool `json:"may_divert"`
}

type offeredCall struct {
	Number string     `json:"number"`
	Name   string     `json:"name"`
	Since  httpx.Time `json:"since"`
}

type agentQueue struct {
	QueueID  string        `json:"queue_id"`
	Number   string        `json:"number"`
	Name     string        `json:"name"`
	LoggedIn bool          `json:"logged_in"`
	State    *string       `json:"state"`
	Waiting  *int          `json:"waiting"`
	Offered  []offeredCall `json:"offered"`
}

type agentPanel struct {
	ExtensionID string       `json:"extension_id"`
	OnBreak     bool         `json:"on_break"`
	Queues      []agentQueue `json:"queues"`
}

type switchboardOut struct {
	OwnExtension *boardParty      `json:"own_extension"`
	Live         bool             `json:"live"`
	Extensions   []boardExtension `json:"extensions"`
	Waiting      []waitingCall    `json:"waiting"`
	Agent        *agentPanel      `json:"agent"`
	At           httpx.Time       `json:"at"`
}

func partyOf(p engine.Party) boardParty {
	n := p.Extension
	if n == "" {
		n = p.Number
	}
	return boardParty{ExtensionID: p.ExtensionID, Number: n, Name: p.Name}
}

// switchboard answers the receptionist's view: every extension the person
// may see with its presence and calls (all of them: no cap leaves any
// out), the calls that wait to be taken, and the person's own queues as
// an agent.
func (h *handlers) switchboard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	g := authn.Grants(r)
	if !g.Has("presence.view") {
		routeutil.Forbidden(w, r, "presence.view")
		return
	}
	out := switchboardOut{Extensions: []boardExtension{}, Waiting: []waitingCall{}, At: httpx.TimeOf(h.now())}
	own, hasOwn, err := h.own(r)
	if err != nil {
		routeutil.Internal(w, r, "extension", err)
		return
	}
	ownID := ""
	if hasOwn {
		ownID = idText(own.ID)
		out.OwnExtension = &boardParty{ExtensionID: ownID, Number: own.Number, Name: own.Name}
	}
	person, err := routeutil.Person(r, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "own calls", err)
		return
	}
	var entries []presence.Entry
	if h.d.Presence != nil {
		entries, err = h.d.Presence.Visible(ctx, g)
		if err != nil {
			routeutil.Internal(w, r, "presence", err)
			return
		}
	}
	var calls []engine.CallSnapshot
	if h.d.PBX != nil {
		calls, err = h.d.PBX.Calls(ctx)
		out.Live = err == nil
	}
	queueList, err := allPages(func(limit, offset int) ([]queuestore.Queue, int, error) {
		return queuestore.List(ctx, h.d.Store, g.Scope("queue.view"), queuestore.Filter{}, limit, offset)
	})
	if err != nil {
		routeutil.Internal(w, r, "queues", err)
		return
	}
	queueByNumber := map[string]queuestore.Queue{}
	for _, q := range queueList {
		queueByNumber[q.Number] = q
	}
	seen := func(c engine.CallSnapshot) bool {
		if c.Monitor != nil {
			return false
		}
		if id, ok := routeutil.ParseID(c.DepartmentID); ok && g.HasIn("call.view", id) {
			return true
		}
		return c.PartOf(person) != ""
	}
	byExt := map[string][]boardCall{}
	for _, c := range calls {
		if !seen(c) {
			continue
		}
		dept, _ := routeutil.ParseID(c.DepartmentID)
		// A fax call waits for no one: it goes to its box or its number
		if (c.State == engine.CallRinging || c.State == engine.CallRouting) && !c.Emergency && c.Fax == nil {
			wc := waitingCall{CallID: c.ID, Kind: "ringing", From: partyOf(c.From), To: partyOf(c.To), DepartmentID: c.DepartmentID,
				Since: httpx.TimeOf(c.StartedAt), MayDivert: g.HasIn("call.control", dept) || c.RingsForAs(person) != ""}
			if q, ok := queueByNumber[c.To.Number]; ok && c.To.ExtensionID == "" {
				wc.Kind = "queue"
				wc.Queue = &boardQueueRef{ID: idText(q.ID), Number: q.Number, Name: q.Name}
			}
			// A call an extension makes itself waits for its callee, not
			// for the receptionist.
			if c.Direction != engine.DirectionOutbound {
				out.Waiting = append(out.Waiting, wc)
			}
		}
		for _, row := range rowsOf(c) {
			byExt[row.ext] = append(byExt[row.ext], row.call)
		}
	}
	for _, e := range entries {
		id := idText(e.ExtensionID)
		be := boardExtension{ExtensionID: id, Number: e.Number, Name: e.Name, DepartmentID: idText(e.DepartmentID),
			Status: e.Status, StatusMessage: e.StatusMessage, Line: e.Line, DevicesOnline: e.DevicesOnline, Calls: byExt[id]}
		if be.Calls == nil {
			be.Calls = []boardCall{}
		}
		out.Extensions = append(out.Extensions, be)
	}
	if hasOwn {
		panel, err := h.agentPanel(r, own.ID)
		if err != nil {
			routeutil.Internal(w, r, "agent", err)
			return
		}
		out.Agent = panel
	}
	kit.OK(w, r, out)
}

// agentPanel is the person's own queues: login, state, who waits and the
// calls offered to them now. nil when they are no agent.
func (h *handlers) agentPanel(r *http.Request, ext int64) (*agentPanel, error) {
	ctx := r.Context()
	list, err := allPages(func(limit, offset int) ([]queuestore.Queue, int, error) {
		return queuestore.List(ctx, h.d.Store, accessAll(), queuestore.Filter{ExtensionID: ext}, limit, offset)
	})
	if err != nil || len(list) == 0 {
		return nil, err
	}
	br, err := queuestore.Break(ctx, h.d.Store, ext)
	if err != nil {
		return nil, err
	}
	id := idText(ext)
	p := &agentPanel{ExtensionID: id, OnBreak: br != nil, Queues: []agentQueue{}}
	states, _ := h.d.Queues.Manager.AgentQueues(ctx, id)
	for _, q := range list {
		aq := agentQueue{QueueID: idText(q.ID), Number: q.Number, Name: q.Name, Offered: []offeredCall{}}
		for _, a := range q.Agents {
			if a.ExtensionID == ext {
				aq.LoggedIn = a.LoggedIn
			}
		}
		if s, ok := states[aq.QueueID]; ok {
			st, n := string(s.State), s.Waiting
			aq.State, aq.Waiting = &st, &n
			if live, err := h.d.Queues.Manager.Live(ctx, aq.QueueID); err == nil {
				for _, c := range live.Callers {
					if slices.Contains(c.Ringing, id) {
						aq.Offered = append(aq.Offered, offeredCall{Number: c.Number, Name: c.Name, Since: httpx.TimeOf(c.Since)})
					}
				}
			}
		}
		p.Queues = append(p.Queues, aq)
	}
	return p, nil
}
