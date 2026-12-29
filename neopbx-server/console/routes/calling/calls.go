package calling

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/phonebook"
)

// A person's own calls need no permission: the journal and the live list
// show them their calls, and they may make and end calls of their own
// extension. call.view and call.control reach the calls of the departments
// they are granted in.
func (h *handlers) registerCalls() {
	d := h.d
	d.Router.Get("/api/calls", h.listCalls, d.RequireAuth)
	d.Router.Post("/api/calls", h.makeCall, d.RequireAuth)
	d.Router.Get("/api/calls/live", h.liveCalls, d.RequireAuth)
	d.Router.Get("/api/calls/{id}", h.getCall, d.RequireAuth)
	d.Router.Get("/api/calls/{id}/trace", h.callTrace, d.RequireAuth)
	d.Router.Post("/api/calls/{id}/hangup", h.hangUp, d.RequireAuth)
	h.registerCallerIDs()
	d.Router.Get("/api/me/history", h.history, d.RequireAuth)
}

// ownExtension is the extension of the signed-in account, "" for none.
func (h *handlers) ownExtension(r *http.Request) (calling.Extension, bool) {
	x, found, err := routeutil.OwnExtension(r, h.d.Store)
	return x, found && err == nil
}

func (h *handlers) callNameAccess(r *http.Request) (calling.CallNameAccess, error) {
	g := authn.Grants(r)
	own, hasOwn := h.ownExtension(r)
	multi, err := access.MultiCompany(r.Context(), h.d.Store)
	if err != nil {
		return calling.CallNameAccess{}, err
	}
	mine, err := routeutil.OwnCalls(r, h.d.Store)
	if err != nil {
		return calling.CallNameAccess{}, err
	}
	var ownID int64
	if hasOwn {
		ownID = own.ID
	}
	return calling.CallNameAccess{
		TrunkScope:     unionScope(g.Scope("trunk.view"), g.Scope("call.view")),
		RecordingScope: g.Scope("recording.view"),
		OwnExtensionID: ownID,
		Own:            mine,
		MaySeeQueue: func(_ int64, deptID int64, isMember bool) bool {
			if g.HasIn("queue.view", deptID) || g.HasIn("queue.edit", deptID) {
				return true
			}
			if !isMember {
				return false
			}
			if multi {
				return g.Member(deptID) || (hasOwn && own.DepartmentID == deptID)
			}
			return true
		},
		MaySeeDevice: func(extID, deptID int64) bool {
			return (hasOwn && extID == own.ID) || g.HasIn("device.view", deptID) || g.HasIn("device.edit", deptID)
		},
		MaySeeRingGroup: func(deptID int64) bool {
			return g.HasIn("ringgroup.view", deptID) || g.HasIn("ringgroup.edit", deptID)
		},
		MaySeeIVR: func(deptID int64) bool {
			return g.HasIn("ivr.view", deptID) || g.HasIn("ivr.edit", deptID)
		},
		MaySeeSchedule: func(deptID int64) bool {
			return g.HasIn("officehours.view", deptID) || g.HasIn("officehours.edit", deptID)
		},
		MaySeeVoicemail: func(_ int64, extID, deptID int64, isMember bool) bool {
			if g.HasIn("voicemail.view", deptID) || g.HasIn("voicemail.edit", deptID) {
				return true
			}
			if hasOwn && extID > 0 && extID == own.ID {
				return true
			}
			if !isMember {
				return false
			}
			if multi {
				return g.Member(deptID) || (hasOwn && own.DepartmentID == deptID)
			}
			return true
		},
	}, nil
}

func (h *handlers) queueFilterAllowed(r *http.Request, queueID string, acc calling.CallNameAccess) (bool, error) {
	if queueID == "" {
		return true, nil
	}
	id, ok := routeutil.ParseID(queueID)
	if !ok {
		return false, nil
	}
	return calling.QueueVisible(r.Context(), h.d.Store, id, acc.OwnExtensionID, acc.MaySeeQueue)
}

func parseBoolFilter(raw string) (val bool, ok bool) {
	switch raw {
	case "", "false", "0":
		return false, true
	case "true", "1":
		return true, true
	default:
		return false, false
	}
}

func (h *handlers) listCalls(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	f, ok := h.CallFilter(w, r)
	if !ok {
		return
	}
	acc, err := h.callNameAccess(r)
	if err != nil {
		routeutil.Internal(w, r, "settings", err)
		return
	}
	allowedQueue, err := h.queueFilterAllowed(r, f.QueueID, acc)
	if err != nil {
		routeutil.Internal(w, r, "queue filter", err)
		return
	}
	if !allowedQueue {
		kit.OK(w, r, page([]calling.Call{}, 0, limit, offset))
		return
	}
	items, total, err := calling.ListCalls(r.Context(), h.d.Store, authn.Grants(r).Scope("call.view"), f, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	if err := calling.ResolveCallListMeta(r.Context(), h.d.Store, items, acc); err != nil {
		routeutil.Internal(w, r, "meta", err)
		return
	}
	if f.OnlyOwn && len(items) > 0 {
		v, err := phonebook.ViewerOf(r.Context(), h.d.Store, authn.From(r).Account.ID, authn.Grants(r))
		if err == nil {
			err = calling.NameByBook(r.Context(), h.d.Store, v, items)
		}
		if err != nil {
			routeutil.Internal(w, r, "names", err)
			return
		}
	}
	kit.OK(w, r, page(items, total, limit, offset))
}

// CallFilter reads the journal's filters from the query, with the
// account's own extension: GET /api/calls and its export take the same.
// A filter that does not read answers 400.
func (h *handlers) CallFilter(w http.ResponseWriter, r *http.Request) (calling.CallFilter, bool) {
	q := r.URL.Query()
	f := calling.CallFilter{
		ExtensionID:    q.Get("extension_id"),
		Direction:      q.Get("direction"),
		Outcome:        q.Get("outcome"),
		TrunkID:        q.Get("trunk_id"),
		Number:         q.Get("number"),
		Query:          q.Get("q"),
		QueueID:        q.Get("queue_id"),
		Tag:            q.Get("tag"),
		DepartmentID:   q.Get("department_id"),
		EndedBy:        q.Get("ended_by"),
		RecordingScope: authn.Grants(r).Scope("recording.view"),
		ListenScope:    authn.Grants(r).Scope("call.listen"),
	}
	if f.DepartmentID != "" {
		if _, ok := routeutil.ParseID(f.DepartmentID); !ok {
			routeutil.BadFilter(w, r, "department_id")
			return f, false
		}
	}
	if f.QueueID != "" {
		if _, ok := routeutil.ParseID(f.QueueID); !ok {
			routeutil.BadFilter(w, r, "queue_id")
			return f, false
		}
	}
	var ok bool
	if f.Missed, ok = parseBoolFilter(q.Get("missed")); !ok {
		routeutil.BadFilter(w, r, "missed")
		return f, false
	}
	if f.Recorded, ok = parseBoolFilter(q.Get("recorded")); !ok {
		routeutil.BadFilter(w, r, "recorded")
		return f, false
	}
	for _, t := range []struct {
		name string
		to   *time.Time
	}{{"from", &f.From}, {"to", &f.To}} {
		if v := q.Get(t.name); v != "" {
			var at httpx.Time
			if err := at.UnmarshalText([]byte(v)); err != nil {
				routeutil.BadFilter(w, r, t.name)
				return f, false
			}
			*t.to = at.Time
		}
	}
	own, err := routeutil.OwnCalls(r, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "own calls", err)
		return f, false
	}
	f.Own = own
	only, ok := parseBoolFilter(q.Get("own"))
	if !ok {
		routeutil.BadFilter(w, r, "own")
		return f, false
	}
	if only {
		// The apps send their extension along for a server that does not
		// know own yet: it would leave out the calls of the one before
		f.OnlyOwn, f.ExtensionID = true, ""
	}
	return f, true
}

// mayRead reports whether the account may see a call whoever it is of:
// call.view in its department.
func (h *handlers) mayRead(r *http.Request, dept string) bool {
	id, ok := routeutil.ParseID(dept)
	return ok && authn.Grants(r).HasIn("call.view", id)
}

// getCall serves GET /api/calls/{id}. A person may read calls of their
// own extensions, the ones they had included, or of departments where they
// hold call.view; any other
// call answers 404. On a call the caller may read:
//   - trunk_name is included only for trunks visible to the caller's
//     trunk.view or call.view departments (calling.TrunkVisible);
//   - queue_name on queue segments is included only when the caller holds
//     queue.view or queue.edit in the queue's department or their own
//     extension is an agent or supervisor of that queue;
//   - device names (from_device_name, answered_device_name, leg and
//     segment device_name) are included only for devices of the caller's
//     own extension or of departments where the caller holds device.view.
func (h *handlers) getCall(w http.ResponseWriter, r *http.Request) {
	grants := authn.Grants(r)
	own, err := routeutil.OwnCalls(r, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "own calls", err)
		return
	}
	c, found, err := calling.GetVisibleCall(r.Context(), h.d.Store, r.PathValue("id"), grants.Scope("call.view"), grants.Scope("call.listen"), own)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	if !found {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.call_not_found", "call_not_found")
		return
	}
	acc, err := h.callNameAccess(r)
	if err != nil {
		routeutil.Internal(w, r, "settings", err)
		return
	}
	if err := calling.ResolveCallNames(r.Context(), h.d.Store, &c, acc); err != nil {
		routeutil.Internal(w, r, "names", err)
		return
	}
	kit.OK(w, r, c)
}

// callTrace serves GET /api/calls/{id}/trace: what the engine decided about
// the call (#537). It is for whoever may see the call through call.view in
// its department; a person's own call answers 404 without it, since the
// trace is about the rules and not about the call. Each rule, line or
// destination is named only with the permission that shows it on its own
// page, in its own department; the others are hidden.
func (h *handlers) callTrace(w http.ResponseWriter, r *http.Request) {
	g := authn.Grants(r)
	c, found, err := calling.GetVisibleCall(r.Context(), h.d.Store, r.PathValue("id"), g.Scope("call.view"), g.Scope("call.listen"), calling.Own{})
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	if !found {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.call_not_found", "call_not_found")
		return
	}
	multi, err := access.MultiCompany(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "settings", err)
		return
	}
	lines := unionScope(g.Scope("trunk.view"), g.Scope("call.view"))
	steps, err := calling.CallTrace(r.Context(), h.d.Store, c.ID, calling.TraceAccess{
		May:        g.HasIn,
		ServerWide: !g.Scope("route.view").None(),
		Trunk:      func(t calling.Trunk) bool { return calling.TrunkVisible(t, lines, multi) },
	})
	if err != nil {
		routeutil.Internal(w, r, "trace", err)
		return
	}
	kit.OK(w, r, kit.Page[calling.TraceStep]{Items: steps, Total: len(steps), Limit: len(steps)})
}

func unionScope(a, b access.Scope) access.Scope {
	if a.All || b.All {
		return access.Scope{All: true}
	}
	seen := make(map[int64]bool, len(a.IDs)+len(b.IDs))
	for _, id := range a.IDs {
		seen[id] = true
	}
	for _, id := range b.IDs {
		seen[id] = true
	}
	ids := make([]int64, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return access.Scope{IDs: ids}
}

// liveCalls answers the calls up now, from the engine's state, in the
// shape the live events carry them (package live).
func (h *handlers) liveCalls(w http.ResponseWriter, r *http.Request) {
	out := kit.Page[live.Call]{Items: []live.Call{}}
	if h.d.PBX == nil {
		kit.OK(w, r, out)
		return
	}
	calls, err := h.d.PBX.Calls(r.Context())
	if err != nil && !errors.Is(err, engine.ErrStopped) {
		routeutil.Internal(w, r, "live", err)
		return
	}
	person, err := routeutil.Person(r, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "own calls", err)
		return
	}
	names := h.trunkNames(r)
	for _, c := range calls {
		if !h.mayRead(r, c.DepartmentID) && c.PartOf(person) == "" {
			continue
		}
		if c.Monitor != nil && !h.mayReadMonitor(r, c, person) {
			continue
		}
		lc := live.CallOf(c, names)
		h.nameAnswered(r, &lc)
		out.Items = append(out.Items, lc)
	}
	out.Total, out.Limit = len(out.Items), len(out.Items)
	kit.OK(w, r, out)
}

// trunkNames names trunks from the engine's routing data.
func (h *handlers) trunkNames(r *http.Request) func(id string) string {
	routing, err := h.s.Directory().Routing(r.Context())
	grants := authn.Grants(r)
	return func(id string) string {
		if err != nil || routing == nil {
			return ""
		}
		trunk := routing.Trunks[id]
		if !live.AccessToTrunk(trunk, routing.MultiCompany).MayNameInCall(grants) {
			return ""
		}
		return trunk.Name
	}
}

// nameAnswered names the extension that answered; the engine knows only
// its id.
func (h *handlers) nameAnswered(r *http.Request, c *live.Call) {
	if c.AnsweredBy == nil || c.AnsweredBy.ExtensionID == "" {
		return
	}
	if u, err := h.s.Directory().Extension(r.Context(), c.AnsweredBy.ExtensionID); err == nil {
		c.AnsweredBy.Extension, c.AnsweredBy.Name = u.Number, u.Name
	}
}

type callStarted struct {
	ID string `json:"id"`
}

// makeCall starts a call for an extension: it rings the extension's device
// (or all of them) and dials the number from there once it answers. A
// person may do this for their own extension; for others it takes
// call.control in the extension's department. An admin who is signed in as
// somebody reaches emergency numbers only.
func (h *handlers) makeCall(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ExtensionID string `json:"extension_id"`
		DeviceID    string `json:"device_id"`
		Number      string `json:"number"`
		Anonymous   bool   `json:"anonymous"`
		// CallerID is the number to show on an outside call (#402), one
		// of GET /api/me/caller-ids; "" shows the usual one
		CallerID string `json:"caller_id"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	var x calling.Extension
	// A call for someone else's extension changes none of their
	// settings (P147a): only the person's own call, placed by them signed
	// in (never by an API token), counts as theirs.
	mine := false
	if p := authn.From(r); p != nil && p.Grants.ActsForSelf() {
		// A person's own emergency call is known from memory and waits for no
		// database (#2937)
		if own, ok := h.s.Directory().OwnEmergency(r.Context(), p.Account.ID, in.Number); ok && (in.ExtensionID == "" || in.ExtensionID == own.ID) {
			h.emergencyCall(w, r, own, engine.CallRequest{ExtensionID: own.ID, DeviceID: in.DeviceID, Number: in.Number, Anonymous: in.Anonymous,
				CallerID: in.CallerID, Own: authn.SignedIn(r), Personal: true, AnswersItself: authn.SignedIn(r)})
			return
		}
	}
	if in.ExtensionID == "" {
		own, ok := h.ownExtension(r)
		if !ok {
			if routeutil.RefuseTokenNotForSelf(w, r) {
				return
			}
			problem(w, r, calling.ErrExtensionNotFound)
			return
		}
		x, mine = own, true
	} else {
		id, ok := routeutil.ParseID(in.ExtensionID)
		if !ok {
			problem(w, r, calling.ErrExtensionNotFound)
			return
		}
		var err error
		if x, err = calling.GetExtension(r.Context(), h.d.Store, id); err != nil {
			fail(w, r, "read", err)
			return
		}
		own, isOwn := h.ownExtension(r)
		mine = isOwn && own.ID == x.ID
		if !mine && !reach(w, r, "call.view", "call.control", x.DepartmentID, calling.ErrExtensionNotFound) {
			return
		}
	}
	if in.Number == "" || !numberFits(in.Number) {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.number_invalid", "number_invalid")
		return
	}
	if routeutil.RefuseCallAs(w, r, h.s.Directory(), idText(x.ID), idText(x.DepartmentID), in.Number) {
		return
	}
	if in.CallerID != "" {
		// Only a number the extension may show, checked here and again by
		// the engine (#402)
		list, _, err := h.callerIDs(r.Context(), x)
		if err != nil {
			routeutil.Internal(w, r, "caller ids", err)
			return
		}
		if !slices.ContainsFunc(list, func(c callerID) bool { return c.Number == in.CallerID }) {
			routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.caller_id_not_allowed", "caller_id_not_allowed")
			return
		}
	}
	if h.d.PBX == nil {
		off(w, r)
		return
	}
	id, ok := h.place(w, r, engine.CallRequest{ExtensionID: idText(x.ID), DeviceID: in.DeviceID, Number: in.Number, Anonymous: in.Anonymous, CallerID: in.CallerID,
		Own: mine && authn.SignedIn(r), Personal: mine, AnswersItself: mine && authn.SignedIn(r)})
	if !ok {
		return
	}
	routeutil.AuditAfter(r, h.d, "call.started", id, func(tx *store.Tx) error {
		return audit(r, tx, auditlog.Entry{Action: "call.started", TargetType: "call", TargetID: id, DepartmentID: x.DepartmentID,
			Details: calling.AuditNumber(r.Context(), tx, startedDetails(x.Number, in.CallerID, in.DeviceID), in.Number)})
	})
	kit.Created(w, r, callStarted{ID: id})
}

// emergencyCall calls an emergency number from the person's own extension x. The
// engine picks the line and the number shown.
func (h *handlers) emergencyCall(w http.ResponseWriter, r *http.Request, x engine.Extension, req engine.CallRequest) {
	if h.d.PBX == nil {
		off(w, r)
		return
	}
	id, ok := h.place(w, r, req)
	if !ok {
		return
	}
	dept, _ := routeutil.ParseID(x.DepartmentID)
	routeutil.AuditBeside(r, h.d, "call.started", id, func(ctx context.Context, tx *store.Tx) error {
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "call.started", TargetType: "call", TargetID: id, DepartmentID: dept,
			Details: calling.AuditNumber(ctx, tx, startedDetails(x.Number, req.CallerID, req.DeviceID), req.Number)})
	})
	kit.Created(w, r, callStarted{ID: id})
}

// place has the engine place a call; ok is false when it answered the request
// already.
func (h *handlers) place(w http.ResponseWriter, r *http.Request, req engine.CallRequest) (id string, ok bool) {
	id, err := h.d.PBX.MakeCall(r.Context(), req)
	switch {
	case errors.Is(err, engine.ErrNoDevice):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.no_device_online", "no_device_online")
	case errors.Is(err, engine.ErrUnknown):
		problem(w, r, calling.ErrExtensionNotFound)
	case err != nil:
		routeutil.Fail(w, r, http.StatusServiceUnavailable, "api_errors.pbx_asterisk_not_running", "asterisk_unavailable")
	default:
		return id, true
	}
	return "", false
}

// startedDetails are the audit details of a started call: the extension,
// and the number it shows and the device it is placed from when the
// person chose them (#402).
func startedDetails(extension, callerID, deviceID string) map[string]any {
	d := map[string]any{"extension": extension}
	if callerID != "" {
		d["caller_id"] = callerID
	}
	if deviceID != "" {
		d["device_id"] = deviceID
	}
	return d
}

// hangUp ends a live call: one of the person's own, or any call of a
// department where they hold call.control, except an emergency call, which
// only the people on it end.
func (h *handlers) hangUp(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	notFound := func() { routeutil.Fail(w, r, http.StatusNotFound, "api_errors.call_not_found", "call_not_found") }
	if h.d.PBX == nil {
		notFound()
		return
	}
	calls, err := h.d.PBX.Calls(r.Context())
	if err != nil && !errors.Is(err, engine.ErrStopped) {
		routeutil.Internal(w, r, "live", err)
		return
	}
	var call *engine.CallSnapshot
	for i := range calls {
		if calls[i].ID == id {
			call = &calls[i]
		}
	}
	if call == nil {
		notFound()
		return
	}
	person, err := routeutil.Person(r, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "own calls", err)
		return
	}
	mine := call.PresentAs(person) != ""
	dept, _ := routeutil.ParseID(call.DepartmentID)
	// The person a call rings for (after a transfer, in a group or a
	// queue) declines it: their devices stop ringing, the call goes on
	if at := call.RingsForAs(person); at != "" && !mine {
		if err := h.d.PBX.Engine().HangUpRinging(r.Context(), id, at, engine.As(person)); err != nil {
			if errors.Is(err, engine.ErrCallNotFound) || errors.Is(err, engine.ErrNotParty) {
				notFound()
				return
			}
			routeutil.Internal(w, r, "decline", err)
			return
		}
		routeutil.AuditAfter(r, h.d, "call.declined", id, func(tx *store.Tx) error {
			return audit(r, tx, auditlog.Entry{Action: "call.declined", TargetType: "call", TargetID: id, DepartmentID: dept,
				Details: map[string]any{"extension": h.numberOf(r, at)}})
		})
		kit.OK(w, r, nil)
		return
	}
	var opts []engine.ControlOption
	if !mine {
		opts = append(opts, engine.ForAnother())
		if !h.mayRead(r, call.DepartmentID) {
			notFound()
			return
		}
		if !authn.Grants(r).HasIn("call.control", dept) {
			routeutil.Forbidden(w, r, "call.control")
			return
		}
	}
	if err := h.d.PBX.HangUp(r.Context(), id, opts...); err != nil {
		if errors.Is(err, engine.ErrCallNotFound) {
			notFound()
			return
		}
		if errors.Is(err, engine.ErrEmergencyCall) {
			routeutil.Fail(w, r, http.StatusConflict, "api_errors.emergency_call_not_yours", "emergency_call_not_yours")
			return
		}
		routeutil.Internal(w, r, "hangup", err)
		return
	}
	routeutil.AuditAfter(r, h.d, "call.ended", id, func(tx *store.Tx) error {
		return audit(r, tx, auditlog.Entry{Action: "call.ended", TargetType: "call", TargetID: id, DepartmentID: dept})
	})
	kit.OK(w, r, nil)
}

// mayReadMonitor decides who sees a call that listens to another call:
// the supervisor's own extension, and call.listen in the department of
// the call listened to.
func (h *handlers) mayReadMonitor(r *http.Request, c engine.CallSnapshot, person engine.Person) bool {
	if id, ok := routeutil.ParseID(c.Monitor.DepartmentID); ok && authn.Grants(r).HasIn("call.listen", id) {
		return true
	}
	return c.From.ExtensionID != "" && c.OnCallAs(person) == c.From.ExtensionID
}

// numberOf is an extension's number for the audit log, "" when it is gone.
func (h *handlers) numberOf(r *http.Request, extensionID string) string {
	id, _ := routeutil.ParseID(extensionID)
	x, err := calling.GetExtension(r.Context(), h.d.Store, id)
	if err != nil {
		return ""
	}
	return x.Number
}

// maxNumber is the most characters a call or a transfer takes as it was
// typed, separators and all: every emergency form of the number plans
// written with a space or a no-break space between all its characters
// ("3 6 5 1 + 3 3 1 7") fits, so the engine, not this check, decides about
// it (P84).
const maxNumber = 40

// numberFits reports whether a dialled string is short enough for
// POST /api/calls and a blind transfer. It counts characters, not bytes:
// a no-break space is two bytes.
func numberFits(s string) bool { return utf8.RuneCountInString(s) <= maxNumber }
