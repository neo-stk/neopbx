package supervision

import (
	"context"
	"errors"
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/monitor"
	"github.com/neodeskapp/neopbx/neopbx-server/supervisor"
)

type monitorIn struct {
	Mode string `json:"mode"`
	// ExtensionID is the party listened to; empty for the one that
	// answered. DeviceID is the supervisor's device that rings; empty for
	// every device of their extension.
	ExtensionID string `json:"extension_id"`
	DeviceID    string `json:"device_id"`
}

type monitorStarted struct {
	CallID string `json:"call_id"`
}

func (h *handlers) visibleMonitorTarget(r *http.Request) bool {
	calls, err := h.d.PBX.Calls(r.Context())
	if err != nil {
		return false
	}
	person, err := routeutil.Person(r, h.d.Store)
	if err != nil {
		return false
	}
	for _, call := range calls {
		if call.ID == r.PathValue("id") {
			return callVisible(authn.Grants(r), person, call)
		}
	}
	return false
}

func (h *handlers) monitorTargetFailed(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, supervisor.ErrNotAllowed), errors.Is(err, supervisor.ErrEmergency),
		errors.Is(err, engine.ErrMonitorRefused), errors.Is(err, engine.ErrNotAnswered), errors.Is(err, engine.ErrNotParty),
		errors.Is(err, engine.ErrNotPossibleForThisCall), errors.Is(err, engine.ErrFaxCall):
		if !h.visibleMonitorTarget(r) {
			callNotFound(w, r)
			return
		}
	}
	engineFailed(w, r, err)
}

// startMonitor rings the person's device; once it answers it listens,
// whispers or barges into the call.
func (h *handlers) startMonitor(w http.ResponseWriter, r *http.Request) {
	var in monitorIn
	if !kit.Bind(w, r, &in) {
		return
	}
	mode := monitor.Mode(in.Mode)
	if !mode.Valid() {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.monitor_mode_invalid", "monitor_mode_invalid")
		return
	}
	x, found, err := h.own(r)
	if err != nil {
		routeutil.Internal(w, r, "extension", err)
		return
	}
	if !found {
		if !routeutil.RefuseTokenNotForSelf(w, r) {
			fail(w, r, "", supervisor.ErrNoExtension)
		}
		return
	}
	own := idText(x.ID)
	t, err := h.s.Monitor.Target(r.Context(), r.PathValue("id"), in.ExtensionID, own)
	g := authn.Grants(r)
	switch {
	case errors.Is(err, engine.ErrMonitorRefused) && t.Emergency:
		err = supervisor.ErrEmergency
	case err == nil:
		err = supervisor.MayListen(r.Context(), h.d.Store, g, x.ID, t)
	}
	if err != nil {
		h.monitorTargetFailed(w, r, err)
		return
	}
	id, err := h.s.Monitor.Start(r.Context(), monitor.StartRequest{SupervisorExtensionID: own, DeviceID: in.DeviceID, Mode: mode,
		CallID: t.CallID, ExtensionID: t.Party.ExtensionID})
	if err != nil {
		engineFailed(w, r, err)
		return
	}
	dept, _ := routeutil.ParseID(t.DepartmentID)
	if err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		return audit(r, tx, auditlog.Entry{Action: "call.monitor_requested", TargetType: "call", TargetID: t.CallID, DepartmentID: dept,
			Details: map[string]any{"mode": in.Mode, "extension_id": t.Party.ExtensionID, "supervisor_extension_id": own, "monitor_call_id": id}})
	}); err != nil {
		routeutil.Internal(w, r, "audit", err)
		return
	}
	kit.OK(w, r, monitorStarted{CallID: id})
}

// sessionParty names an extension of a session.
type sessionParty struct {
	ExtensionID string `json:"extension_id"`
	Number      string `json:"number"`
	Name        string `json:"name"`
}

type sessionOut struct {
	CallID       string       `json:"call_id"`
	Mode         string       `json:"mode"`
	Supervisor   sessionParty `json:"supervisor"`
	TargetCallID string       `json:"target_call_id"`
	Party        sessionParty `json:"party"`
	DepartmentID string       `json:"department_id"`
	StartedAt    httpx.Time   `json:"started_at"`
	// Own is true for a session the person started: only those can be
	// switched or ended.
	Own bool `json:"own"`
}

func (h *handlers) party(ctx context.Context, id string) sessionParty {
	p := sessionParty{ExtensionID: id}
	if h.d.Calling == nil || id == "" {
		return p
	}
	if x, err := h.d.Calling.Directory().Extension(ctx, id); err == nil {
		p.Number, p.Name = x.Number, x.Name
	}
	return p
}

// maySee reports whether the person sees a session: their own, or
// call.listen in the department of the call listened to.
func maySee(r *http.Request, s monitor.Session, person engine.Person) bool {
	if mayManage(s, person) {
		return true
	}
	dept, ok := routeutil.ParseID(s.DepartmentID)
	return ok && authn.Grants(r).HasIn("call.listen", dept)
}

// mayManage reports whether the person may change or end a session: only
// the supervisor who started it. Another supervisor who sees it may not
// switch it to barge, which would make them audible to the caller (#564),
// nor may whoever has the supervisor's extension by now (#2777).
func mayManage(s monitor.Session, person engine.Person) bool {
	return person.Had(s.SupervisorExtensionID, s.Began)
}

// visibleSessions lists the sessions the person may see, and who they are.
func (h *handlers) visibleSessions(r *http.Request) ([]monitor.Session, engine.Person, error) {
	list, err := h.s.Monitor.Sessions(r.Context())
	if err != nil {
		return nil, nil, err
	}
	own, err := routeutil.Person(r, h.d.Store)
	if err != nil {
		return nil, nil, err
	}
	var out []monitor.Session
	for _, s := range list {
		if maySee(r, s, own) {
			out = append(out, s)
		}
	}
	return out, own, nil
}

func (h *handlers) sessionOut(r *http.Request, s monitor.Session, own engine.Person) sessionOut {
	ctx := r.Context()
	return sessionOut{CallID: s.CallID, Mode: string(s.Mode), Supervisor: h.party(ctx, s.SupervisorExtensionID),
		TargetCallID: s.TargetCallID, Party: h.party(ctx, s.TargetExtensionID), DepartmentID: s.DepartmentID,
		StartedAt: httpx.TimeOf(s.StartedAt), Own: mayManage(s, own)}
}

func (h *handlers) sessions(w http.ResponseWriter, r *http.Request) {
	out := kit.Page[sessionOut]{Items: []sessionOut{}}
	list, own, err := h.visibleSessions(r)
	if errors.Is(err, monitor.ErrNotRunning) || errors.Is(err, engine.ErrStopped) {
		kit.OK(w, r, out)
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "sessions", err)
		return
	}
	for _, s := range list {
		out.Items = append(out.Items, h.sessionOut(r, s, own))
	}
	out.Total, out.Limit = len(out.Items), len(out.Items)
	kit.OK(w, r, out)
}

// session finds a session the person may change: one they see answers
// 403 monitor_not_own unless they started it.
func (h *handlers) session(w http.ResponseWriter, r *http.Request) (monitor.Session, engine.Person, bool) {
	list, own, err := h.visibleSessions(r)
	if errors.Is(err, monitor.ErrNotRunning) || errors.Is(err, engine.ErrStopped) {
		off(w, r)
		return monitor.Session{}, nil, false
	}
	if err != nil {
		routeutil.Internal(w, r, "sessions", err)
		return monitor.Session{}, nil, false
	}
	for _, s := range list {
		if s.CallID != r.PathValue("id") {
			continue
		}
		if !mayManage(s, own) {
			routeutil.Fail(w, r, http.StatusForbidden, "api_errors.monitor_not_own", "monitor_not_own")
			return s, own, false
		}
		return s, own, true
	}
	callNotFound(w, r)
	return monitor.Session{}, nil, false
}

type modeIn struct {
	Mode string `json:"mode"`
}

func (h *handlers) setSessionMode(w http.ResponseWriter, r *http.Request) {
	var in modeIn
	if !kit.Bind(w, r, &in) {
		return
	}
	mode := monitor.Mode(in.Mode)
	if !mode.Valid() {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.monitor_mode_invalid", "monitor_mode_invalid")
		return
	}
	s, own, ok := h.session(w, r)
	if !ok {
		return
	}
	if err := h.s.Monitor.SetMode(r.Context(), s.CallID, mode); err != nil {
		engineFailed(w, r, err)
		return
	}
	dept, _ := routeutil.ParseID(s.DepartmentID)
	if err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		return audit(r, tx, auditlog.Entry{Action: "call.monitor_mode_set", TargetType: "call", TargetID: s.TargetCallID, DepartmentID: dept,
			Details: map[string]any{"mode": in.Mode, "from": string(s.Mode), "monitor_call_id": s.CallID, "supervisor_extension_id": s.SupervisorExtensionID}})
	}); err != nil {
		routeutil.Internal(w, r, "audit", err)
		return
	}
	s.Mode = mode
	kit.OK(w, r, h.sessionOut(r, s, own))
}

func (h *handlers) endSession(w http.ResponseWriter, r *http.Request) {
	s, _, ok := h.session(w, r)
	if !ok {
		return
	}
	if err := h.d.PBX.HangUp(r.Context(), s.CallID); err != nil {
		engineFailed(w, r, err)
		return
	}
	dept, _ := routeutil.ParseID(s.DepartmentID)
	if err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		return audit(r, tx, auditlog.Entry{Action: "call.monitor_stopped", TargetType: "call", TargetID: s.TargetCallID, DepartmentID: dept,
			Details: map[string]any{"monitor_call_id": s.CallID, "supervisor_extension_id": s.SupervisorExtensionID}})
	}); err != nil {
		routeutil.Internal(w, r, "audit", err)
		return
	}
	kit.OK(w, r, nil)
}

// Settings.

func (h *handlers) getSettings(w http.ResponseWriter, r *http.Request) {
	s, err := supervisor.LoadSettings(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "settings", err)
		return
	}
	kit.OK(w, r, s)
}

type settingsIn struct {
	Tone *bool `json:"tone"`
}

func (h *handlers) setSettings(w http.ResponseWriter, r *http.Request) {
	var in settingsIn
	if !kit.Bind(w, r, &in) {
		return
	}
	if in.Tone == nil {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.invalid_body", "invalid_body")
		return
	}
	before, err := supervisor.LoadSettings(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "settings", err)
		return
	}
	if before.Tone != *in.Tone {
		v := "off"
		if *in.Tone {
			v = "on"
		}
		if err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
			if err := store.PutConfig(r.Context(), tx, supervisor.SettingTone, v, h.now()); err != nil {
				return err
			}
			return audit(r, tx, auditlog.Entry{Action: "settings.monitor_updated", TargetType: "settings", TargetID: "monitor",
				Details: map[string]any{"tone": *in.Tone}})
		}); err != nil {
			routeutil.Internal(w, r, "settings", err)
			return
		}
		h.s.SetTone(*in.Tone)
	}
	kit.OK(w, r, supervisor.Settings{Tone: *in.Tone})
}

// Divert.

type divertIn struct {
	Number string `json:"number"`
	// ExtensionID is the extension whose rights the number is resolved
	// with: the person's own when left out.
	ExtensionID string `json:"extension_id"`
}

// divert sends a call that waits to be answered to a number. A person
// may divert a call that rings at their own extension; any other needs
// call.control in the call's department. A divert to the person's own
// number picks the call up.
func (h *handlers) divert(w http.ResponseWriter, r *http.Request) {
	var in divertIn
	if !kit.Bind(w, r, &in) {
		return
	}
	if in.Number == "" || len(in.Number) > 40 {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.invalid_body", "invalid_body")
		return
	}
	if h.d.PBX == nil {
		callNotFound(w, r)
		return
	}
	calls, err := h.d.PBX.Calls(r.Context())
	if err != nil && !errors.Is(err, engine.ErrStopped) {
		routeutil.Internal(w, r, "live", err)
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
	person, err := routeutil.Person(r, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "own calls", err)
		return
	}
	g := authn.Grants(r)
	var call *engine.CallSnapshot
	for i := range calls {
		if calls[i].ID == r.PathValue("id") && calls[i].Monitor == nil {
			call = &calls[i]
		}
	}
	if call == nil {
		callNotFound(w, r)
		return
	}
	dept, _ := routeutil.ParseID(call.DepartmentID)
	// The shared rule (decision P144): the call is seen by its audience,
	// and the person it rings for now sends it on as their own; whoever
	// handed it on has no part in it any more
	ringing := call.RingsForAs(person)
	mine := ringing != ""
	if !g.HasIn("call.view", dept) && call.PartOf(person) == "" {
		callNotFound(w, r)
		return
	}
	if !mine && !g.HasIn("call.control", dept) {
		routeutil.Forbidden(w, r, "call.control")
		return
	}
	by, byDept := ownID, call.DepartmentID
	if mine {
		by = ringing
	}
	if by == ownID && hasOwn {
		byDept = idText(own.DepartmentID)
	}
	var opts []engine.ControlOption
	if in.ExtensionID != "" && in.ExtensionID != by {
		id, ok := routeutil.ParseID(in.ExtensionID)
		if !ok {
			fail(w, r, "", calling.ErrExtensionNotFound)
			return
		}
		var xdept int64
		if err := h.d.Store.QueryRow(r.Context(), `SELECT department_id FROM extensions WHERE id = ?`, id).Scan(&xdept); err != nil || !g.HasIn("call.control", xdept) {
			fail(w, r, "", calling.ErrExtensionNotFound)
			return
		}
		by, byDept, opts = in.ExtensionID, idText(xdept), append(opts, engine.ForAnother())
	}
	if by == "" {
		fail(w, r, "", calling.ErrExtensionNotFound)
		return
	}
	var dir *calling.Directory
	if h.d.Calling != nil {
		dir = h.d.Calling.Directory()
	}
	if routeutil.RefuseCallAs(w, r, dir, by, byDept, in.Number) {
		return
	}
	if err := h.d.PBX.Engine().Divert(r.Context(), call.ID, in.Number, by, opts...); err != nil {
		engineFailed(w, r, err)
		return
	}
	if err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		return audit(r, tx, auditlog.Entry{Action: "call.diverted", TargetType: "call", TargetID: call.ID, DepartmentID: dept,
			Details: calling.AuditNumber(r.Context(), tx, map[string]any{"extension_id": by}, in.Number)})
	}); err != nil {
		routeutil.Internal(w, r, "audit", err)
		return
	}
	kit.OK(w, r, nil)
}
