package supervision

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/chat"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/monitor"
	"github.com/neodeskapp/neopbx/neopbx-server/parking"
	"github.com/neodeskapp/neopbx/neopbx-server/presence"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
	"github.com/neodeskapp/neopbx/neopbx-server/queues/queuestore"
	"github.com/neodeskapp/neopbx/neopbx-server/ringgroups"
)

// liveSections says which parts of the unified live board the signed-in
// person holds permission to view.
type liveSections struct {
	Calls      bool `json:"calls"`
	Queues     bool `json:"queues"`
	RingGroups bool `json:"ring_groups"`
	Agents     bool `json:"agents"`
	Parking    bool `json:"parking"`
	Wallboards bool `json:"wallboards"`
	// People says the person may list the extensions presence.view shows
	// (GET /api/supervisor/live/people).
	People bool `json:"people"`
}

// liveBoardCall is one active call on the supervisor live board, with the
// actions the signed-in person may run on it.
type liveBoardCall struct {
	live.Call
	Queue      *boardQueueRef `json:"queue"`
	Recording  bool           `json:"recording"`
	MayControl bool           `json:"may_control"`
	MayListen  bool           `json:"may_listen"`
	MayPark    bool           `json:"may_park"`
	// ControlFor are the extensions on the answered call the person may
	// hold, transfer, merge and add for, their own first (controlFor).
	ControlFor []string `json:"control_extension_ids"`
}

// liveBoardQueue is one queue's live summary on the live board. Its agents
// are in the board's agents, each once with its memberships, and its
// callers in waiting (#873).
type liveBoardQueue struct {
	ID           string `json:"id"`
	Number       string `json:"number"`
	Name         string `json:"name"`
	DepartmentID string `json:"department_id"`
	SLASeconds   int    `json:"sla_seconds"`
	supervisorRights
	MayEditSupervisors  bool        `json:"may_edit_supervisors"`
	Waiting             int         `json:"waiting"`
	LongestWaitingSince *httpx.Time `json:"longest_waiting_since"`
	Answered            int         `json:"answered"`
	Abandoned           int         `json:"abandoned"`
	ServiceLevelPercent *int        `json:"service_level_percent"`
	FreeAgents          int         `json:"free_agents"`
	TotalAgents         int         `json:"total_agents"`
	// Chats are the queue's chat numbers, beside the calls' (#523).
	Chats chat.QueueChats `json:"chats"`
}

// liveBoardRingGroup is one ring group shown alongside queues on the board.
type liveBoardRingGroup struct {
	ID           string   `json:"id"`
	Number       string   `json:"number"`
	Name         string   `json:"name"`
	DepartmentID string   `json:"department_id"`
	MemberIDs    []string `json:"member_ids"`
	FreeMembers  int      `json:"free_members"`
	TotalMembers int      `json:"total_members"`
}

// liveBoardAgentQueue is one queue membership of an agent on the board.
type liveBoardAgentQueue struct {
	QueueID  string  `json:"queue_id"`
	LoggedIn bool    `json:"logged_in"`
	OnBreak  bool    `json:"on_break"`
	State    *string `json:"state"`
	// WrapUpUntil is when the agent's wrap-up after a queue call ends;
	// null outside it.
	WrapUpUntil *httpx.Time `json:"wrap_up_until"`
	Answered    int         `json:"answered"`
	// Free is isAgentFree for this queue: the one test the ribbon, the
	// queue's card and the agent's row count with.
	Free      bool `json:"free"`
	MayChange bool `json:"may_change"`
	// MayBreak: the person may start or end the agent's break through
	// this queue, which holds in every queue of the agent (#567)
	MayBreak bool `json:"may_break"`
	// ByStatus is set while the agent's status logged them out of the
	// queue (the status's queues mode, #321); they come back in when a
	// status that does not log out follows.
	ByStatus bool `json:"by_status"`
}

// liveBoardPerson is one extension the person may see through
// presence.view: the transfer targets and the people list of the board
// (GET /api/supervisor/live/people), and each agent of the board.
// Rooms, door phones and hot desks are extensions too, so they are people.
type liveBoardPerson struct {
	ExtensionID    string      `json:"extension_id"`
	Number         string      `json:"number"`
	Name           string      `json:"name"`
	DepartmentID   string      `json:"department_id"`
	DepartmentName string      `json:"department_name"`
	Status         string      `json:"status"`
	StatusMessage  string      `json:"status_message"`
	Line           string      `json:"line"`
	DevicesOnline  int         `json:"devices_online"`
	Calls          []boardCall `json:"calls"`
	MayOpenStatus  bool        `json:"may_open_status"`
	MaySetStatus   bool        `json:"may_set_status"`
}

// liveBoardAgent is one agent on the board: an extension that is a member
// of at least one queue the person may watch, with each of those
// memberships. Free is true when the agent is free in one of them.
type liveBoardAgent struct {
	liveBoardPerson
	Free   bool                  `json:"free"`
	Queues []liveBoardAgentQueue `json:"queues"`
	// CallID is the queue call the agent talks in now when the person may
	// see or listen to it; null otherwise.
	CallID *string `json:"call_id"`
}

// liveBoardWaiting is one caller waiting in a queue the person may watch,
// with the marks the queue monitor showed for each caller.
type liveBoardWaiting struct {
	waitingCall
	// Position is the caller's place in the queue, 1 for the next one.
	Position    int  `json:"position"`
	Priority    bool `json:"priority"`
	SLABreached bool `json:"sla_breached"`
	Callback    bool `json:"callback"`
}

// liveBoardParkSlot is one parking slot visible to the signed-in person.
type liveBoardParkSlot struct {
	ID           string `json:"id"`
	Number       string `json:"number"`
	Name         string `json:"name"`
	DepartmentID string `json:"department_id"`
	Capacity     int    `json:"capacity"`
	// TimeoutSeconds is how long a call stays parked before it comes back.
	TimeoutSeconds int  `json:"timeout_seconds"`
	MayRetrieve    bool `json:"may_retrieve"`
}

// liveBoardParkedCall is one call currently parked on a visible slot.
type liveBoardParkedCall struct {
	CallID       string        `json:"call_id"`
	SlotID       string        `json:"slot_id"`
	SlotNumber   string        `json:"slot_number"`
	SlotName     string        `json:"slot_name"`
	DepartmentID string        `json:"department_id"`
	Party        parking.Party `json:"party"`
	Parker       parking.Party `json:"parker"`
	ParkedAt     httpx.Time    `json:"parked_at"`
	ReturnsAt    httpx.Time    `json:"returns_at"`
	MayRetrieve  bool          `json:"may_retrieve"`
}

// liveBoardParkCodes are the dial codes that park a call and take it back
// ("" when off), what the old Parking page showed with parking.view.
type liveBoardParkCodes struct {
	ParkCode     string `json:"park_code"`
	RetrieveCode string `json:"retrieve_code"`
}

type liveBoardOut struct {
	Live           bool                  `json:"live"`
	OwnExtension   *boardParty           `json:"own_extension"`
	OwnAgent       *agentPanel           `json:"own_agent"`
	Sections       liveSections          `json:"sections"`
	MayEditParking bool                  `json:"may_edit_parking"`
	Calls          []liveBoardCall       `json:"calls"`
	Waiting        []liveBoardWaiting    `json:"waiting"`
	Parked         []liveBoardParkedCall `json:"parked"`
	ParkSlots      []liveBoardParkSlot   `json:"park_slots"`
	ParkCodes      *liveBoardParkCodes   `json:"park_codes"`
	Queues         []liveBoardQueue      `json:"queues"`
	RingGroups     []liveBoardRingGroup  `json:"ring_groups"`
	Agents         []liveBoardAgent      `json:"agents"`
	// PeopleCalls are the calls of the people (GET
	// /api/supervisor/live/people) who are in one now, by extension: the
	// board loads the people once and takes their calls from each reload.
	PeopleCalls map[string][]boardCall `json:"people_calls"`
	Sessions    []sessionOut           `json:"sessions"`
	At          httpx.Time             `json:"at"`
}

// liveBoard answers GET /api/supervisor/live: one permission-scoped
// snapshot of Supervisor > Live (active calls, waiting callers, parked
// calls, queues, ring groups, agents, listen-in sessions and the calls of
// the people). The people themselves are not in it: the board loads them
// once from GET /api/supervisor/live/people, so a reload does not grow
// with the number of extensions.
//
// Each section enforces its own permission, panel access level, department
// scope and multi-company boundary. A person with none of the live board
// permissions and no supervised queue receives 403.
func (h *handlers) liveBoard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	g := authn.Grants(r)

	own, hasOwn, err := h.own(r)
	if err != nil {
		routeutil.Internal(w, r, "extension", err)
		return
	}
	ownID := ""
	if hasOwn {
		ownID = idText(own.ID)
	}
	person, err := routeutil.Person(r, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "own calls", err)
		return
	}

	sup, err := h.supervisedBy(r)
	if err != nil {
		routeutil.Internal(w, r, "supervised", err)
		return
	}
	multi, err := access.MultiCompany(ctx, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "settings", err)
		return
	}

	hasSupRole := access.HasSupervisorRole(g)
	canCalls := g.Has("call.view")
	canQueues := g.Has("queue.view") || len(sup) > 0
	canRingGroups := g.Has("ringgroup.view")
	canPresence := g.Has("presence.view") && hasSupRole
	canAgents := canPresence || canQueues
	canParking := g.Has("parking.view")
	canWallboards := g.Has("queue.view") || len(sup) > 0

	if !canCalls && !canQueues && !canAgents && !canParking {
		routeutil.Forbidden(w, r, "")
		return
	}

	out := liveBoardOut{
		Sections: liveSections{
			Calls:      canCalls,
			Queues:     canQueues,
			RingGroups: canRingGroups,
			Agents:     canAgents,
			Parking:    canParking,
			Wallboards: canWallboards,
			People:     canPresence,
		},
		MayEditParking: g.Has("parking.edit"),
		Calls:          []liveBoardCall{},
		Waiting:        []liveBoardWaiting{},
		Parked:         []liveBoardParkedCall{},
		ParkSlots:      []liveBoardParkSlot{},
		Queues:         []liveBoardQueue{},
		RingGroups:     []liveBoardRingGroup{},
		Agents:         []liveBoardAgent{},
		PeopleCalls:    map[string][]boardCall{},
		Sessions:       []sessionOut{},
		At:             httpx.TimeOf(h.now()),
	}
	if hasOwn {
		out.OwnExtension = &boardParty{ExtensionID: ownID, Number: own.Number, Name: own.Name}
	}

	var calls []engine.CallSnapshot
	if h.d.PBX != nil {
		calls, err = h.d.PBX.Calls(ctx)
		out.Live = err == nil
	}
	callByID := make(map[string]engine.CallSnapshot, len(calls))
	for _, c := range calls {
		if c.Monitor == nil {
			callByID[c.ID] = c
		}
	}

	// 1. Presence entries (scoped by SeenBy(g), enforcing department and
	// multi-company visibility), every one: agents and ring groups need
	// theirs, whatever the number of extensions.
	var entries []presence.Entry
	presenceByExt := map[string]presence.Entry{}
	if canPresence && h.d.Presence != nil {
		entries, err = h.d.Presence.Visible(ctx, g)
		if err != nil {
			routeutil.Internal(w, r, "presence", err)
			return
		}
		for _, e := range entries {
			presenceByExt[idText(e.ExtensionID)] = e
		}
	}

	// The queues the board shows: those of queue.view and those the
	// person's extension supervises.
	var queueList []queuestore.Queue
	supervisedQueues := map[int64]bool{}
	if canQueues {
		for _, id := range sup {
			supervisedQueues[id] = true
		}
		queueList, err = h.queuesInView(ctx, g, sup, multi, own, hasOwn)
		if err != nil {
			routeutil.Internal(w, r, "queues", err)
			return
		}
	}
	// The departments of the extensions the board asks about beside
	// presence (the agents of all those queues, parties of calls), read
	// once (#888).
	extDeptCache, err := h.extensionDepartments(r, presenceByExt, queueList, calls)
	if err != nil {
		routeutil.Internal(w, r, "extensions", err)
		return
	}
	extDeptOf := func(extID string) int64 {
		if pe, ok := presenceByExt[extID]; ok {
			return pe.DepartmentID
		}
		if d, ok := extDeptCache[extID]; ok || extID == "" {
			return d
		}
		// An extension the board did not ask about up front
		id, ok := routeutil.ParseID(extID)
		var dept int64
		if ok {
			if err := h.d.Store.QueryRow(ctx, `SELECT department_id FROM extensions WHERE id = ?`, id).Scan(&dept); err != nil {
				dept = 0
			}
		}
		extDeptCache[extID] = dept
		return dept
	}
	reach := statusReach{g, ownID}

	// 2. Queues (queue.view scope + queues the person's extension supervises)
	// and callers currently waiting in those queues.
	queueByID := map[string]queuestore.Queue{}
	queueByNumber := map[string]queuestore.Queue{}
	agentQueuesByExt := map[string][]liveBoardAgentQueue{}
	// The agents of each queue in the queue's order, read once for the
	// board's agents below
	agentsOfQueue := map[string][]monitorAgent{}
	supervisedAgentsByQueueID := map[string]map[string]bool{}
	waitingInVisibleQueue := map[string]bool{}
	if canQueues {
		byStatus, err := statusLogouts(ctx, h.d.Store, queueList)
		if err != nil {
			routeutil.Internal(w, r, "status logouts", err)
			return
		}
		qList := queueList
		reads := queueReads{}
		if reads.breaks, err = queuestore.Breaks(ctx, h.d.Store); err != nil {
			routeutil.Internal(w, r, "breaks", err)
			return
		}
		reads.talking, reads.monitored = agentCallsOf(calls)
		if reads.reach, err = h.breakReachOf(r); err != nil {
			routeutil.Internal(w, r, "break reach", err)
			return
		}
		slices.SortStableFunc(qList, func(a, b queuestore.Queue) int {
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
		for _, x := range qList {
			qid := idText(x.ID)
			queueByID[qid] = x
			queueByNumber[x.Number] = x
			isSup := supervisedQueues[x.ID]
			mq, err := h.monitorQueueWith(r, x, isSup, reads)
			if err != nil {
				routeutil.Internal(w, r, "queue live", err)
				return
			}
			free := 0
			for i := range mq.Agents {
				ma := &mq.Agents[i]
				if ma.CallID != nil {
					agentDept := extDeptOf(ma.ExtensionID)
					allowedCall := agentDept != 0 && (g.HasIn("call.listen", agentDept) || g.HasIn("call.view", agentDept))
					if !allowedCall {
						if c, ok := callByID[*ma.CallID]; ok && !c.Emergency {
							for _, cqid := range c.Queues {
								if qidInt, ok := routeutil.ParseID(cqid); ok && supervisedQueues[qidInt] {
									allowedCall = true
									break
								}
							}
						}
					}
					if !allowedCall {
						ma.CallID = nil
						ma.MonitorCallID = nil
					}
				}
				if isSup {
					if supervisedAgentsByQueueID[qid] == nil {
						supervisedAgentsByQueueID[qid] = map[string]bool{}
					}
					supervisedAgentsByQueueID[qid][ma.ExtensionID] = true
				}
				isFree := isAgentFree(*ma, presenceByExt[ma.ExtensionID], mq.Live)
				if isFree {
					free++
				}
				agentQueuesByExt[ma.ExtensionID] = append(agentQueuesByExt[ma.ExtensionID], liveBoardAgentQueue{
					QueueID:     mq.ID,
					LoggedIn:    ma.LoggedIn,
					OnBreak:     ma.OnBreak,
					State:       ma.State,
					WrapUpUntil: ma.WrapUpUntil,
					Answered:    ma.Answered,
					Free:        isFree,
					MayChange:   mq.MayChangeAgents,
					MayBreak:    ma.MayBreak,
					ByStatus:    !ma.LoggedIn && byStatus[mq.ID+":"+ma.ExtensionID],
				})
			}
			if h.d.Queues != nil && h.d.Queues.Manager != nil {
				if lq, lqErr := h.d.Queues.Manager.Live(ctx, qid); lqErr == nil {
					qRef := &boardQueueRef{ID: qid, Number: x.Number, Name: x.Name}
					for _, cl := range lq.Callers {
						if cl.CallID != "" && waitingInVisibleQueue[cl.CallID] {
							continue
						}
						wc := liveBoardWaiting{
							waitingCall: waitingCall{
								CallID:       cl.CallID,
								Kind:         "queue",
								From:         boardParty{Number: cl.Number, Name: cl.Name},
								To:           boardParty{Number: x.Number, Name: x.Name},
								Queue:        qRef,
								DepartmentID: idText(x.DepartmentID),
								Since:        httpx.TimeOf(cl.Since),
							},
							Position:    cl.Position,
							Priority:    cl.Priority,
							SLABreached: cl.SLABreached,
							Callback:    cl.Callback,
						}
						if cl.CallID != "" {
							waitingInVisibleQueue[cl.CallID] = true
							if c, ok := callByID[cl.CallID]; ok {
								wc.From = partyOf(c.From)
								callDept, _ := routeutil.ParseID(c.DepartmentID)
								wc.DepartmentID = c.DepartmentID
								wc.MayDivert = g.HasIn("call.control", callDept) || c.RingsForAs(person) != ""
							}
						}
						out.Waiting = append(out.Waiting, wc)
					}
				}
			}
			out.Queues = append(out.Queues, liveBoardQueue{
				ID:                  mq.ID,
				Number:              mq.Number,
				Name:                mq.Name,
				DepartmentID:        idText(x.DepartmentID),
				SLASeconds:          mq.SLASeconds,
				supervisorRights:    mq.supervisorRights,
				MayEditSupervisors:  g.HasIn("queue.edit", x.DepartmentID),
				Waiting:             mq.Waiting,
				LongestWaitingSince: mq.LongestWaitingSince,
				Answered:            mq.Answered,
				Abandoned:           mq.Abandoned,
				ServiceLevelPercent: mq.ServiceLevelPercent,
				FreeAgents:          free,
				TotalAgents:         len(mq.Agents),
				Chats:               mq.Chats,
			})
			agentsOfQueue[mq.ID] = mq.Agents
		}
	}

	// 3. Ring groups (ringgroup.view scope; free count only uses caller-visible presence).
	if canRingGroups {
		rgList, err := allPages(func(limit, offset int) ([]ringgroups.RingGroup, int, error) {
			return ringgroups.ListRingGroups(ctx, h.d.Store, g.Scope("ringgroup.view"), ringgroups.Filter{}, limit, offset)
		})
		if err != nil {
			routeutil.Internal(w, r, "ring groups", err)
			return
		}
		for _, rg := range rgList {
			mids := make([]string, 0, len(rg.Members))
			free := 0
			for _, m := range rg.Members {
				id := idText(m.ExtensionID)
				mids = append(mids, id)
				if pe, ok := presenceByExt[id]; ok && pe.Line == live.PresenceIdle && pe.Status == "available" {
					free++
				}
			}
			out.RingGroups = append(out.RingGroups, liveBoardRingGroup{
				ID:           idText(rg.ID),
				Number:       rg.Number,
				Name:         rg.Name,
				DepartmentID: idText(rg.DepartmentID),
				MemberIDs:    mids,
				FreeMembers:  free,
				TotalMembers: len(rg.Members),
			})
		}
	}

	// 4. Parking slots and parked calls (parking.view scope).
	parkSlotDepts := map[int64]bool{}
	hasAnyParkSlot := false
	if canParking {
		slots, err := allPages(func(limit, offset int) ([]parking.Slot, int, error) {
			return parking.List(ctx, h.d.Store, g.Scope("parking.view"), limit, offset)
		})
		if err != nil {
			routeutil.Internal(w, r, "park slots", err)
			return
		}
		codes, err := parking.GetSettings(ctx, h.d.Store)
		if err != nil {
			routeutil.Internal(w, r, "park codes", err)
			return
		}
		out.ParkCodes = &liveBoardParkCodes{ParkCode: codes.ParkCode, RetrieveCode: codes.RetrieveCode}
		var parked map[string][]engine.ParkedCall
		if h.d.PBX != nil {
			if eng := h.d.PBX.Engine(); eng != nil {
				parked, _ = eng.Parked(ctx)
			}
		}
		for _, s := range slots {
			dept, _ := routeutil.ParseID(s.DepartmentID)
			parkSlotDepts[dept] = true
			hasAnyParkSlot = true
			mayRetrieve := hasOwn && (!multi || dept == own.DepartmentID)
			out.ParkSlots = append(out.ParkSlots, liveBoardParkSlot{
				ID:             s.ID,
				Number:         s.Number,
				Name:           s.Name,
				DepartmentID:   s.DepartmentID,
				Capacity:       s.Capacity,
				TimeoutSeconds: s.TimeoutSeconds,
				MayRetrieve:    mayRetrieve,
			})
			for _, pc := range parked[s.ID] {
				party := func(p engine.Party) parking.Party {
					return parking.Party{ExtensionID: p.ExtensionID, Extension: p.Extension, Name: p.Name, Number: p.Number}
				}
				out.Parked = append(out.Parked, liveBoardParkedCall{
					CallID:       pc.CallID,
					SlotID:       s.ID,
					SlotNumber:   s.Number,
					SlotName:     s.Name,
					DepartmentID: s.DepartmentID,
					Party:        party(pc.Party),
					Parker:       party(pc.Parker),
					ParkedAt:     httpx.TimeOf(pc.ParkedAt),
					ReturnsAt:    httpx.TimeOf(pc.ReturnsAt),
					MayRetrieve:  mayRetrieve,
				})
			}
		}
	}

	// 5. Active calls (talking and non-queue ringing calls) and per-extension call overlays.
	byExt := map[string][]boardCall{}
	if canCalls {
		byExt = callsByExtension(g, person, calls)
		trunkNames, err := h.visibleTrunkNames(r, g)
		if err != nil {
			routeutil.Internal(w, r, "trunks", err)
			return
		}

		for _, c := range calls {
			if !callVisible(g, person, c) {
				continue
			}
			dept, _ := routeutil.ParseID(c.DepartmentID)

			// Callers currently waiting in a visible queue appear in out.Waiting,
			// not duplicated in Active calls ("up now").
			if waitingInVisibleQueue[c.ID] {
				continue
			}

			var qRef *boardQueueRef
			for i := len(c.Queues) - 1; i >= 0; i-- {
				if q, ok := queueByID[c.Queues[i]]; ok {
					qRef = &boardQueueRef{ID: idText(q.ID), Number: q.Number, Name: q.Name}
					break
				}
			}
			if qRef == nil && c.To.ExtensionID == "" {
				if q, ok := queueByNumber[c.To.Number]; ok {
					qRef = &boardQueueRef{ID: idText(q.ID), Number: q.Number, Name: q.Name}
				}
			}

			lc := live.CallOf(c, func(id string) string { return trunkNames[id] })
			if lc.AnsweredBy != nil && lc.AnsweredBy.ExtensionID != "" && h.d.Calling != nil {
				if u, err := h.d.Calling.Directory().Extension(ctx, lc.AnsweredBy.ExtensionID); err == nil {
					lc.AnsweredBy.Extension, lc.AnsweredBy.Name = u.Number, u.Name
				}
			}

			// Only the people on an emergency call end it
			mayControl := !c.Emergency && g.HasIn("call.control", dept) || c.PartOf(person) != ""
			mayListen := false
			if part := c.PartOf(person); hasOwn && (part == "" || part == ownID) && !c.Emergency && c.State == engine.CallTalking {
				targetExt := listenTargetExtension(c, ownID)
				if targetExt != "" && targetExt != ownID {
					targetDept := extDeptOf(targetExt)
					if targetDept != 0 && g.HasIn("call.listen", targetDept) {
						mayListen = true
					} else {
						for _, qid := range c.Queues {
							if agents, ok := supervisedAgentsByQueueID[qid]; ok && agents[targetExt] {
								mayListen = true
								break
							}
						}
						if !mayListen && c.To.ExtensionID == "" {
							if q, ok := queueByNumber[c.To.Number]; ok {
								if agents, ok := supervisedAgentsByQueueID[idText(q.ID)]; ok && agents[targetExt] {
									mayListen = true
								}
							}
						}
					}
				}
			}
			mayPark := false
			if canParking && hasAnyParkSlot && mayControl && !c.Emergency && c.State == engine.CallTalking {
				if !multi {
					mayPark = true
				} else {
					for _, p := range c.Parties {
						if p.ExtensionID != "" && parkSlotDepts[extDeptOf(p.ExtensionID)] {
							mayPark = true
							break
						}
					}
				}
			}
			recordingNow := false
			if h.d.Recording != nil && h.d.PBX != nil && c.State == engine.CallTalking {
				if st, err := h.d.Recording.CallState(ctx, h.d.PBX.WithCall, c.ID, ""); err == nil && st.Recording && !st.Paused {
					recordingNow = true
				}
			}

			if c.HelpLine {
				// Nobody listens in on a call to a help line (decision P86).
				mayListen = false
				mayPark = mayPark && c.OnCallAs(person) != ""
			}
			out.Calls = append(out.Calls, liveBoardCall{
				Call:       lc,
				Queue:      qRef,
				Recording:  recordingNow,
				MayControl: mayControl,
				MayListen:  mayListen,
				MayPark:    mayPark,
				ControlFor: controlFor(g, c, person, extDeptOf),
			})
		}
	}

	// 6. People and agents. People are every extension presence.view
	// shows (rooms and door phones too): the transfer targets. An agent is
	// an extension that is a member of a queue the person may watch, the
	// same set the queue cards count, never a room or a door phone.
	personOf := func(e presence.Entry) liveBoardPerson {
		return boardPersonOf(e, byExt, reach)
	}
	for _, e := range entries {
		if calls := byExt[idText(e.ExtensionID)]; len(calls) > 0 {
			out.PeopleCalls[idText(e.ExtensionID)] = calls
		}
	}
	seenAgent := map[string]int{}
	for _, q := range out.Queues {
		for _, ma := range agentsOfQueue[q.ID] {
			if i, ok := seenAgent[ma.ExtensionID]; ok {
				if out.Agents[i].CallID == nil {
					out.Agents[i].CallID = ma.CallID
				}
				continue
			}
			seenAgent[ma.ExtensionID] = len(out.Agents)
			var person liveBoardPerson
			if pe, ok := presenceByExt[ma.ExtensionID]; ok {
				person = personOf(pe)
			} else {
				// Without presence.view (or for an agent presence does not
				// show) the queue engine's state says what the line does.
				line := live.PresenceOffline
				if ma.State != nil {
					switch *ma.State {
					case string(queues.AgentAvailable), "ready":
						line = live.PresenceIdle
					case string(queues.AgentBusy), string(queues.AgentWrapUp), "on_call":
						line = live.PresenceOnCall
					case string(queues.AgentRinging):
						line = live.PresenceRinging
					}
				}
				agentDept := extDeptOf(ma.ExtensionID)
				agentDeptStr := q.DepartmentID
				if agentDept != 0 {
					agentDeptStr = idText(agentDept)
				}
				person = liveBoardPerson{
					ExtensionID:   ma.ExtensionID,
					Number:        ma.Number,
					Name:          ma.Name,
					DepartmentID:  agentDeptStr,
					Status:        "available",
					Line:          line,
					Calls:         []boardCall{},
					MayOpenStatus: reach.mayOpen(ma.ExtensionID, agentDept),
					MaySetStatus:  reach.maySet(ma.ExtensionID, agentDept),
				}
			}
			qs := agentQueuesByExt[ma.ExtensionID]
			if qs == nil {
				qs = []liveBoardAgentQueue{}
			}
			out.Agents = append(out.Agents, liveBoardAgent{
				liveBoardPerson: person,
				Free:            slices.ContainsFunc(qs, func(m liveBoardAgentQueue) bool { return m.Free }),
				Queues:          qs,
				CallID:          ma.CallID,
			})
		}
	}
	slices.SortStableFunc(out.Agents, func(a, b liveBoardAgent) int {
		return byNumber(a.Number, b.Number)
	})

	// 7. Active monitor sessions visible to caller.
	sessList, sessOwn, err := h.visibleSessions(r)
	if err != nil && !errors.Is(err, monitor.ErrNotRunning) && !errors.Is(err, engine.ErrStopped) {
		routeutil.Internal(w, r, "sessions", err)
		return
	}
	for _, s := range sessList {
		out.Sessions = append(out.Sessions, h.sessionOut(r, s, sessOwn))
	}

	// 8. Own agent panel (for signed-in receptionists/supervisors who are
	// also queue agents themselves).
	if hasOwn {
		panel, err := h.agentPanel(r, own.ID)
		if err != nil {
			routeutil.Internal(w, r, "agent", err)
			return
		}
		out.OwnAgent = panel
	}

	kit.OK(w, r, out)
}

// controlFor lists the extensions whose part of a call the person may act
// for (POST /api/calls/{id}/hold and the other control routes, which hold
// the same rule): their own first, then the one that answered. Another
// one's part needs call.control in the call's department and in the
// extension's, and never on an emergency call or a call to a help line.
func controlFor(g *access.Grants, c engine.CallSnapshot, person engine.Person, deptOf func(extID string) int64) []string {
	out := []string{}
	if c.State != engine.CallTalking || c.Fax != nil {
		return out
	}
	ownID := c.OnCallAs(person)
	ids := []string{ownID}
	if c.AnsweredBy != nil {
		ids = append(ids, c.AnsweredBy.ExtensionID)
	}
	parties := c.OnCall()
	dept, _ := routeutil.ParseID(c.DepartmentID)
	for _, id := range append(ids, parties...) {
		if id == "" || slices.Contains(out, id) || !slices.Contains(parties, id) {
			continue
		}
		if id == ownID || !c.Emergency && !c.HelpLine && g.HasIn("call.control", dept) && g.HasIn("call.control", deptOf(id)) {
			out = append(out, id)
		}
	}
	return out
}

// statusReach says what the person may do from the board with an
// extension's status, as the status routes decide it.
type statusReach struct {
	g     *access.Grants
	ownID string
}

// mayOpen: they may open its status and forwarding: their own, or one
// where they may set statuses or see or edit extensions.
func (s statusReach) mayOpen(extID string, deptID int64) bool {
	return s.maySet(extID, deptID) || deptID != 0 && s.g.HasIn("extension.view", deptID)
}

// maySet: they may set its status.
func (s statusReach) maySet(extID string, deptID int64) bool {
	if s.ownID != "" && extID == s.ownID {
		return true
	}
	return deptID != 0 && (s.g.HasIn("status.edit", deptID) || s.g.HasIn("extension.edit", deptID))
}

// boardPersonOf is the board's row of an extension presence shows.
func boardPersonOf(e presence.Entry, byExt map[string][]boardCall, reach statusReach) liveBoardPerson {
	id := idText(e.ExtensionID)
	calls := byExt[id]
	if calls == nil {
		calls = []boardCall{}
	}
	return liveBoardPerson{
		ExtensionID:    id,
		Number:         e.Number,
		Name:           e.Name,
		DepartmentID:   idText(e.DepartmentID),
		DepartmentName: e.DepartmentName,
		Status:         e.Status,
		StatusMessage:  e.StatusMessage,
		Line:           e.Line,
		DevicesOnline:  e.DevicesOnline,
		Calls:          calls,
		MayOpenStatus:  reach.mayOpen(id, e.DepartmentID),
		MaySetStatus:   reach.maySet(id, e.DepartmentID),
	}
}

// livePeople answers GET /api/supervisor/live/people: a page of the
// extensions presence.view shows on the supervisor's board, the people
// list and the transfer targets, by number. q keeps the ones whose name or
// number holds it. The board loads them once and follows their line and
// status in the console events, and their calls in people_calls of each
// GET /api/supervisor/live, so its reloads stay small on a big system.
func (h *handlers) livePeople(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 500, 1000)
	if !ok {
		return
	}
	ctx := r.Context()
	g := authn.Grants(r)
	if !g.Has("presence.view") || !access.HasSupervisorRole(g) {
		routeutil.Forbidden(w, r, "")
		return
	}
	own, hasOwn, err := h.own(r)
	if err != nil {
		routeutil.Internal(w, r, "extension", err)
		return
	}
	ownID := ""
	if hasOwn {
		ownID = idText(own.ID)
	}
	var entries []presence.Entry
	if h.d.Presence != nil {
		if entries, err = h.d.Presence.Visible(ctx, g); err != nil {
			routeutil.Internal(w, r, "presence", err)
			return
		}
	}
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	matched := entries[:0:0]
	for _, e := range entries {
		if q == "" || strings.Contains(strings.ToLower(e.Name), q) || strings.Contains(e.Number, q) {
			matched = append(matched, e)
		}
	}
	page := kit.Page[liveBoardPerson]{Items: []liveBoardPerson{}, Total: len(matched), Limit: limit, Offset: offset}
	if offset >= len(matched) {
		kit.OK(w, r, page)
		return
	}
	person, err := routeutil.Person(r, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "own calls", err)
		return
	}
	byExt := map[string][]boardCall{}
	if g.Has("call.view") && h.d.PBX != nil {
		if calls, err := h.d.PBX.Calls(ctx); err == nil {
			byExt = callsByExtension(g, person, calls)
		}
	}
	reach := statusReach{g, ownID}
	for _, e := range matched[offset:min(offset+limit, len(matched))] {
		page.Items = append(page.Items, boardPersonOf(e, byExt, reach))
	}
	kit.OK(w, r, page)
}

// callVisible says whether the board shows a call: one the person may
// view in its department, or one of their own (engine.CallSnapshot.PartOf).
func callVisible(g *access.Grants, person engine.Person, c engine.CallSnapshot) bool {
	if c.Monitor != nil {
		return false
	}
	dept, _ := routeutil.ParseID(c.DepartmentID)
	return g.HasIn("call.view", dept) || c.PartOf(person) != ""
}

// callsByExtension are the calls the board shows on each extension's row,
// with the other side as the peer.
func callsByExtension(g *access.Grants, person engine.Person, calls []engine.CallSnapshot) map[string][]boardCall {
	byExt := map[string][]boardCall{}
	for _, c := range calls {
		if !callVisible(g, person, c) {
			continue
		}
		for _, r := range rowsOf(c) {
			byExt[r.ext] = append(byExt[r.ext], r.call)
		}
	}
	return byExt
}

// extensionRow is a call as one extension's row shows it.
type extensionRow struct {
	ext  string
	call boardCall
}

// rowsOf are the rows a call puts on the extensions in it, with the other
// side as the peer, for the people list of the live board and the
// switchboard. A fax call puts none: a sent fax is a call of the sender's
// extension (docs/fax.md) and a received one went to a box, but no phone
// of the person is in it, so they are neither ringing nor talking (#1523);
// the active calls show it as a fax.
func rowsOf(c engine.CallSnapshot) []extensionRow {
	if c.Fax != nil {
		return nil
	}
	var out []extensionRow
	add := func(ext string, peer engine.Party) {
		if ext == "" {
			return
		}
		out = append(out, extensionRow{ext: ext, call: boardCall{CallID: c.ID, State: string(c.State), Direction: string(c.Direction),
			OnHold: c.Held, Emergency: c.Emergency, HelpLine: c.HelpLine, Peer: partyOf(peer), Since: httpx.TimeOf(c.StartedAt)}})
	}
	if c.State == engine.CallTalking && len(c.Parties) > 0 {
		for i, p := range c.Parties {
			add(p.ExtensionID, c.Parties[(i+1)%len(c.Parties)])
		}
		return out
	}
	add(c.From.ExtensionID, c.To)
	if c.To.ExtensionID != c.From.ExtensionID {
		add(c.To.ExtensionID, c.From)
	}
	return out
}

// extensionDepartments reads with one query the departments of the
// extensions the board asks about that presence does not show: the agents
// of the queues and the parties of the calls. An extension that is gone
// has department 0.
func (h *handlers) extensionDepartments(r *http.Request, shown map[string]presence.Entry, queues []queuestore.Queue,
	calls []engine.CallSnapshot) (map[string]int64, error) {
	out := map[string]int64{}
	var ids []int64
	want := func(extID string) {
		if extID == "" {
			return
		}
		if _, ok := shown[extID]; ok {
			return
		}
		if _, ok := out[extID]; ok {
			return
		}
		out[extID] = 0
		if id, ok := routeutil.ParseID(extID); ok {
			ids = append(ids, id)
		}
	}
	for _, q := range queues {
		for _, a := range q.Agents {
			want(idText(a.ExtensionID))
		}
	}
	for _, c := range calls {
		want(c.From.ExtensionID)
		want(c.To.ExtensionID)
		if c.AnsweredBy != nil {
			want(c.AnsweredBy.ExtensionID)
		}
		for _, p := range c.Parties {
			want(p.ExtensionID)
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	in, args := store.In(ids)
	rows, err := h.d.Store.Query(r.Context(), `SELECT id, department_id FROM extensions WHERE id IN `+in, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, dept int64
		if err := rows.Scan(&id, &dept); err != nil {
			return nil, err
		}
		out[idText(id)] = dept
	}
	return out, rows.Err()
}

func (h *handlers) visibleTrunkNames(r *http.Request, g *access.Grants) (map[string]string, error) {
	scope := unionScopes(g.Scope("trunk.view"), g.Scope("call.view"))
	out := map[string]string{}
	if scope.None() {
		return out, nil
	}
	trunks, err := allPages(func(limit, offset int) ([]calling.Trunk, int, error) {
		return calling.ListTrunks(r.Context(), h.d.Store, scope, limit, offset)
	})
	if err != nil {
		return nil, err
	}
	for _, t := range trunks {
		out[idText(t.ID)] = t.Name
	}
	return out, nil
}

func unionScopes(a, b access.Scope) access.Scope {
	if a.All || b.All {
		return access.Scope{All: true}
	}
	seen := map[int64]bool{}
	var ids []int64
	for _, list := range [][]int64{a.IDs, b.IDs} {
		for _, id := range list {
			if !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
	}
	slices.Sort(ids)
	return access.Scope{IDs: ids}
}

// byNumber orders extension and queue numbers: shorter first, then as text.
func byNumber(a, b string) int {
	if len(a) != len(b) {
		return len(a) - len(b)
	}
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

// isAgentFree is the board's one test of a free agent in a queue: signed
// in, not on a break, the queue engine offers them calls (available) and,
// where presence shows them, their phones are idle and their status is
// available. Without the engine only presence can say so.
func isAgentFree(ma monitorAgent, pe presence.Entry, isLive bool) bool {
	if !ma.LoggedIn || ma.OnBreak {
		return false
	}
	if isLive && ma.State != nil {
		if *ma.State != string(queues.AgentAvailable) && *ma.State != "ready" {
			return false
		}
		if pe.ExtensionID != 0 {
			return pe.Line == live.PresenceIdle && pe.Status == "available"
		}
		return true
	}
	if pe.ExtensionID != 0 {
		return pe.Line == live.PresenceIdle && pe.Status == "available"
	}
	return false
}

func listenTargetExtension(c engine.CallSnapshot, ownID string) string {
	// Only someone who talks in the call itself: nobody listens to a person
	// in a conference room, whose call has no parties (engine.TargetOf)
	target := ""
	for _, p := range c.Parties {
		if p.ExtensionID == "" || p.ExtensionID == ownID {
			continue
		}
		if c.AnsweredBy != nil && c.AnsweredBy.ExtensionID == p.ExtensionID {
			return p.ExtensionID
		}
		if target == "" {
			target = p.ExtensionID
		}
	}
	return target
}

// queuesInView are the queues whose waiting callers a person sees on the
// live board: those queue.view reaches, and those their extension
// supervises (in multi-company mode only of their own company), the
// supervised ones in one read (#888). The follow-up list of abandoned
// calls (#309) starts from the same queues.
func (h *handlers) queuesInView(ctx context.Context, g *access.Grants, sup []int64, multi bool, own calling.Extension, hasOwn bool) ([]queuestore.Queue, error) {
	list, err := allPages(func(limit, offset int) ([]queuestore.Queue, int, error) {
		return queuestore.List(ctx, h.d.Store, g.Scope("queue.view"), queuestore.Filter{}, limit, offset)
	})
	if err != nil {
		return nil, err
	}
	var outside []int64
	for _, id := range sup {
		if !slices.ContainsFunc(list, func(q queuestore.Queue) bool { return q.ID == id }) {
			outside = append(outside, id)
		}
	}
	if len(outside) == 0 {
		return list, nil
	}
	more, err := allPages(func(limit, offset int) ([]queuestore.Queue, int, error) {
		return queuestore.List(ctx, h.d.Store, accessAll(), queuestore.Filter{IDs: outside}, limit, offset)
	})
	if err != nil {
		return nil, err
	}
	for _, x := range more {
		if !multi || g.Member(x.DepartmentID) || (hasOwn && own.DepartmentID == x.DepartmentID) {
			list = append(list, x)
		}
	}
	return list, nil
}

// statusLogouts are the memberships of the queues that the agent's status
// logged out (#321), keyed "queueID:extensionID", read in one statement.
func statusLogouts(ctx context.Context, db *store.DB, list []queuestore.Queue) (map[string]bool, error) {
	out := map[string]bool{}
	if len(list) == 0 {
		return out, nil
	}
	ids := make([]int64, len(list))
	for i, q := range list {
		ids[i] = q.ID
	}
	in, args := store.In(ids)
	rows, err := db.Query(ctx, `SELECT queue_id, extension_id FROM queue_agents WHERE status_out = 1 AND queue_id IN `+in, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var q, ext int64
		if err := rows.Scan(&q, &ext); err != nil {
			return nil, err
		}
		out[idText(q)+":"+idText(ext)] = true
	}
	return out, rows.Err()
}
