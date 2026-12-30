// Package callcontrol holds the parts of the call control API that came
// with phase 9 (docs/call-control.md): route points and their waiting
// calls, DTMF into a call, and the state of the calls, devices and
// extensions a person or token may see. The earlier parts (making,
// ending, holding, transferring and merging calls) are in
// console/routes/calling.
//
// The permission model is the one of every call route: a person, or a
// token acting as them, controls the calls of their own extension without
// a permission; another extension's calls need call.control in its
// department. A token holds only the permissions it was made with, so a
// token made for an application that answers a hotline carries
// call.control in that hotline's department and nothing else.
package callcontrol

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/livepush"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/routepoints"
)

type handlers struct {
	d  *kit.Deps
	rt *routepoints.Runtime
}

// Register adds the routes. rt runs the route points in the engine; nil
// (a server without Asterisk) still keeps them in the store.
func Register(d *kit.Deps, rt *routepoints.Runtime) {
	h := &handlers{d: d, rt: rt}
	d.Router.Get("/api/route-points", h.list, d.RequirePermission("route.view"))
	d.Router.Post("/api/route-points", h.create, d.RequirePermission("route.edit"))
	d.Router.Get("/api/route-points/{id}", h.get, d.RequirePermission("route.view"))
	d.Router.Patch("/api/route-points/{id}", h.update, d.RequirePermission("route.edit"))
	d.Router.Delete("/api/route-points/{id}", h.remove, d.RequirePermission("route.edit"))
	d.Router.Get("/api/route-points/{id}/calls", h.waiting, d.RequirePermission("call.view"))
	d.Router.Post("/api/route-points/{id}/calls/{call_id}/route", h.route, d.RequirePermission("call.control"))
	d.Router.Post("/api/route-points/{id}/calls/{call_id}/reject", h.reject, d.RequirePermission("call.control"))
	d.Router.Post("/api/calls/{id}/dtmf", h.dtmf, d.RequireAuth)
	d.Router.Post("/api/calls/pickup", h.pickUp, d.RequireAuth, routeutil.NoCallsAs)
	d.Router.Get("/api/call-control/state", h.state, d.RequireAuth)
}

func audit(r *http.Request, tx *store.Tx, e auditlog.Entry) error {
	return auditlog.Write(r.Context(), tx, authn.Actor(r), e)
}

// problem answers a refusal of the stores.
func problem(w http.ResponseWriter, r *http.Request, where string, err error) {
	if p, ok := calling.AsProblem(err); ok {
		routeutil.Fail(w, r, p.Status, "api_errors."+p.Code, p.Code)
		return
	}
	for _, c := range []struct {
		err    error
		status int
	}{
		{routepoints.ErrNotFound, http.StatusNotFound},
		{routepoints.ErrTimeout, http.StatusBadRequest},
		{routepoints.ErrTarget, http.StatusBadRequest},
		{routepoints.ErrNotWaiting, http.StatusConflict},
	} {
		if errors.Is(err, c.err) {
			routeutil.Fail(w, r, c.status, "api_errors."+c.err.Error(), c.err.Error())
			return
		}
	}
	if errors.Is(err, routepoints.ErrOff) || errors.Is(err, engine.ErrStopped) {
		routeutil.Fail(w, r, http.StatusServiceUnavailable, "api_errors.pbx_asterisk_not_running", "asterisk_unavailable")
		return
	}
	routeutil.Internal(w, r, where, err)
}

// point reads the route point in the path when the permission reaches its
// department; one it does not reach answers 404.
func (h *handlers) point(w http.ResponseWriter, r *http.Request, permission string) (routepoints.RoutePoint, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		problem(w, r, "", routepoints.ErrNotFound)
		return routepoints.RoutePoint{}, false
	}
	p, err := routepoints.Get(r.Context(), h.d.Store, id)
	if err == nil && !authn.Grants(r).HasIn(permission, p.Department()) {
		err = routepoints.ErrNotFound
	}
	if err != nil {
		problem(w, r, "read route point", err)
		return p, false
	}
	return p, true
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	items, total, err := routepoints.List(r.Context(), h.d.Store, authn.Grants(r).Scope("route.view"), limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list route points", err)
		return
	}
	kit.OK(w, r, kit.Page[routepoints.RoutePoint]{Items: items, Total: total, Limit: limit, Offset: offset})
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	if p, ok := h.point(w, r, "route.view"); ok {
		kit.OK(w, r, p)
	}
}

// pointIn is the body of create and update; every member is optional on
// update.
type pointIn struct {
	DepartmentID   *string              `json:"department_id"`
	Number         *string              `json:"number"`
	Name           *string              `json:"name"`
	TimeoutSeconds *int                 `json:"timeout_seconds"`
	Fallback       *calling.Destination `json:"fallback"`
	// fallbackSet says the body named fallback, also as null
	fallbackSet bool
}

func (in *pointIn) apply(base routepoints.Input) (routepoints.Input, error) {
	if in.DepartmentID != nil {
		id, err := strconv.ParseInt(*in.DepartmentID, 10, 64)
		if err != nil || id <= 0 {
			return base, calling.ErrDepartmentInvalid
		}
		base.DepartmentID = id
	}
	if in.Number != nil {
		base.Number = *in.Number
	}
	if in.Name != nil {
		base.Name = *in.Name
	}
	if in.TimeoutSeconds != nil {
		base.TimeoutSeconds = *in.TimeoutSeconds
		if base.TimeoutSeconds == 0 {
			return base, routepoints.ErrTimeout
		}
	}
	if in.Fallback != nil || in.fallbackSet {
		base.Fallback = in.Fallback
	}
	return base, nil
}

// bind reads the body and notes whether it named the fallback.
func bindPoint(w http.ResponseWriter, r *http.Request) (*pointIn, bool) {
	var raw json.RawMessage
	if !kit.Bind(w, r, &raw) {
		return nil, false
	}
	in := &pointIn{}
	var names map[string]json.RawMessage
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if json.Unmarshal(raw, &names) != nil || dec.Decode(in) != nil {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.invalid_body", "invalid_body")
		return nil, false
	}
	_, in.fallbackSet = names["fallback"]
	return in, true
}

func details(p routepoints.RoutePoint) map[string]any {
	out := map[string]any{"number": p.Number, "name": p.Name, "timeout_seconds": p.TimeoutSeconds}
	if p.Fallback != nil {
		out["fallback"] = p.Fallback.Kind + ":" + p.Fallback.ID
	}
	return out
}

func (h *handlers) create(w http.ResponseWriter, r *http.Request) {
	in, ok := bindPoint(w, r)
	if !ok {
		return
	}
	base := routepoints.Input{}
	if in.DepartmentID == nil {
		dept, err := defaultDepartment(r.Context(), h.d.Store)
		if err != nil {
			routeutil.Internal(w, r, "default department", err)
			return
		}
		base.DepartmentID = dept
	}
	input, err := in.apply(base)
	if err != nil {
		problem(w, r, "", err)
		return
	}
	if !authn.Grants(r).HasIn("route.edit", input.DepartmentID) {
		problem(w, r, "", calling.ErrDepartmentInvalid)
		return
	}
	var out routepoints.RoutePoint
	err = h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		var err error
		if out, err = routepoints.Create(r.Context(), tx, input, time.Now()); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "route_point.created", TargetType: "route_point", TargetID: out.ID,
			DepartmentID: out.Department(), Details: details(out)})
	})
	if err != nil {
		problem(w, r, "create route point", err)
		return
	}
	h.changed()
	kit.Created(w, r, out)
}

func (h *handlers) update(w http.ResponseWriter, r *http.Request) {
	old, ok := h.point(w, r, "route.edit")
	if !ok {
		return
	}
	in, ok := bindPoint(w, r)
	if !ok {
		return
	}
	input, err := in.apply(routepoints.Input{DepartmentID: old.Department(), Number: old.Number, Name: old.Name,
		TimeoutSeconds: old.TimeoutSeconds, Fallback: old.Fallback})
	if err != nil {
		problem(w, r, "", err)
		return
	}
	if !authn.Grants(r).HasIn("route.edit", input.DepartmentID) {
		problem(w, r, "", calling.ErrDepartmentInvalid)
		return
	}
	var out routepoints.RoutePoint
	err = h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		var err error
		if out, err = routepoints.Update(r.Context(), tx, old.Key(), input, time.Now()); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "route_point.updated", TargetType: "route_point", TargetID: out.ID,
			DepartmentID: out.Department(), Details: details(out)})
	})
	if err != nil {
		problem(w, r, "update route point", err)
		return
	}
	h.changed()
	kit.OK(w, r, out)
}

func (h *handlers) remove(w http.ResponseWriter, r *http.Request) {
	old, ok := h.point(w, r, "route.edit")
	if !ok {
		return
	}
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		if _, err := routepoints.Delete(r.Context(), tx, old.Key()); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "route_point.deleted", TargetType: "route_point", TargetID: old.ID,
			DepartmentID: old.Department(), Details: details(old)})
	})
	if err != nil {
		problem(w, r, "delete route point", err)
		return
	}
	h.changed()
	kit.OK(w, r, nil)
}

// changed tells core calling, the directory and Asterisk that the number
// space changed.
func (h *handlers) changed() {
	if h.d.Calling != nil {
		h.d.Calling.Changed()
	}
}

func (h *handlers) waiting(w http.ResponseWriter, r *http.Request) {
	p, ok := h.point(w, r, "call.view")
	if !ok {
		return
	}
	items := h.rt.Waiting(p.ID)
	kit.OK(w, r, kit.Page[routepoints.Waiting]{Items: items, Total: len(items), Limit: len(items)})
}

// routeIn is where an application sends a waiting call: a destination or
// a number, one of the two.
type routeIn struct {
	Destination *calling.Destination `json:"destination"`
	Number      string               `json:"number"`
}

func (h *handlers) route(w http.ResponseWriter, r *http.Request) {
	p, ok := h.point(w, r, "call.control")
	if !ok {
		return
	}
	var in routeIn
	if !kit.Bind(w, r, &in) {
		return
	}
	callID := r.PathValue("call_id")
	if _, waiting := h.rt.WaitingCall(callID); !waiting {
		problem(w, r, "", routepoints.ErrNotWaiting)
		return
	}
	var t routepoints.Target
	switch {
	case (in.Destination == nil) == (in.Number == ""), len(in.Number) > 40:
		problem(w, r, "", routepoints.ErrTarget)
		return
	case in.Destination != nil:
		// nothing crosses companies: the destination lies in the route
		// point's department in multi-company mode
		if err := calling.CheckDestination(r.Context(), h.d.Store, in.Destination, p.Department()); err != nil {
			problem(w, r, "", err)
			return
		}
		t.Destination = &engine.Ref{Kind: engine.DestinationKind(in.Destination.Kind), ID: in.Destination.ID}
	default:
		if e, taken, err := calling.Lookup(r.Context(), h.d.Store, in.Number); err == nil && taken {
			if err := calling.CheckDestination(r.Context(), h.d.Store, &calling.Destination{Kind: e.Kind, ID: e.OwnerID}, p.Department()); err != nil {
				problem(w, r, "", err)
				return
			}
		}
		t.Number = in.Number
	}
	if err := h.rt.Route(r.Context(), p.ID, callID, t); err != nil {
		problem(w, r, "route", err)
		return
	}
	target := in.Number
	if in.Destination != nil {
		target = in.Destination.Kind + ":" + in.Destination.ID
	}
	routeutil.AuditAfter(r, h.d, "route_point.call_routed", callID, func(tx *store.Tx) error {
		return audit(r, tx, auditlog.Entry{Action: "route_point.call_routed", TargetType: "call", TargetID: callID,
			DepartmentID: p.Department(), Details: map[string]any{"route_point": p.Number, "target": target}})
	})
	kit.OK(w, r, nil)
}

func (h *handlers) reject(w http.ResponseWriter, r *http.Request) {
	p, ok := h.point(w, r, "call.control")
	if !ok {
		return
	}
	callID := r.PathValue("call_id")
	if err := h.rt.Reject(r.Context(), p.ID, callID); err != nil {
		problem(w, r, "reject", err)
		return
	}
	routeutil.AuditAfter(r, h.d, "route_point.call_rejected", callID, func(tx *store.Tx) error {
		return audit(r, tx, auditlog.Entry{Action: "route_point.call_rejected", TargetType: "call", TargetID: callID,
			DepartmentID: p.Department(), Details: map[string]any{"route_point": p.Number}})
	})
	kit.OK(w, r, nil)
}

// ownExtension is the id of the account's extension, "" for none.
func (h *handlers) ownExtension(r *http.Request) (calling.Extension, bool) {
	x, found, err := routeutil.OwnExtension(r, h.d.Store)
	return x, found && err == nil
}

// dtmf plays digits into a call for an extension's party, as the hold
// route acts: one's own extension, or another with call.control in its
// department and in the call's.
func (h *handlers) dtmf(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Digits      string `json:"digits"`
		ExtensionID string `json:"extension_id"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	call, ok := h.visibleCall(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	person, x, own, ok := h.actor(w, r, in.ExtensionID, call)
	if !ok {
		return
	}
	dept, _ := strconv.ParseInt(call.DepartmentID, 10, 64)
	var opts []engine.ControlOption
	if own {
		opts = append(opts, engine.As(person))
	} else {
		if !authn.Grants(r).HasIn("call.control", dept) {
			routeutil.Forbidden(w, r, "call.control")
			return
		}
		opts = append(opts, engine.ForAnother())
	}
	err := h.d.PBX.SendDTMF(r.Context(), call.ID, strconv.FormatInt(x.ID, 10), in.Digits, opts...)
	switch {
	case errors.Is(err, engine.ErrEmergencyCall):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.call_is_emergency", "call_is_emergency")
		return
	case errors.Is(err, engine.ErrDigits):
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.dtmf_invalid", "dtmf_invalid")
		return
	case errors.Is(err, engine.ErrAddInProgress):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.party_being_added", "party_being_added")
		return
	case errors.Is(err, engine.ErrNotParty):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.call_party_not_found", "call_party_not_found")
		return
	case errors.Is(err, engine.ErrNotPossibleForThisCall):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.not_possible_for_this_call", "not_possible_for_this_call")
		return
	case errors.Is(err, engine.ErrNotAnswered):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.call_not_answered", "call_not_answered")
		return
	case errors.Is(err, engine.ErrCallNotFound):
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.call_not_found", "call_not_found")
		return
	case err != nil:
		problem(w, r, "dtmf", err)
		return
	}
	routeutil.AuditAfter(r, h.d, "call.dtmf_sent", call.ID, func(tx *store.Tx) error {
		return audit(r, tx, auditlog.Entry{Action: "call.dtmf_sent", TargetType: "call", TargetID: call.ID, DepartmentID: dept,
			Details: map[string]any{"extension": x.Number, "digits": len(in.Digits)}})
	})
	kit.OK(w, r, nil)
}

// Picked is what POST /api/calls/pickup answers.
type Picked struct {
	// ID is the call that rings the person's own devices, CallID the
	// ringing call the device that answers takes.
	ID     string `json:"id"`
	CallID string `json:"call_id"`
}

// pickUp rings the person's own devices for a call that rings at a
// colleague; the one that answers takes it. Who may pick up what is the
// rule of the pickup code (docs/presence.md), for the account's own
// extension only: nobody picks up for someone else through the API.
func (h *handlers) pickUp(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CallID             string `json:"call_id"`
		RingingExtensionID string `json:"ringing_extension_id"`
		DeviceID           string `json:"device_id"`
	}
	if !kit.BindOptional(w, r, &in) {
		return
	}
	own, ok := h.ownExtension(r)
	if !ok {
		if !routeutil.RefuseTokenNotForSelf(w, r) {
			problem(w, r, "", calling.ErrExtensionNotFound)
		}
		return
	}
	p, err := h.d.PBX.PickUp(r.Context(), engine.PickupRequest{ExtensionID: strconv.FormatInt(own.ID, 10), DeviceID: in.DeviceID,
		CallID: in.CallID, TargetID: in.RingingExtensionID})
	if errors.Is(err, engine.ErrPickupRefused) && in.CallID != "" && !h.sees(r, in.CallID) {
		// A call the person does not see is not told from none
		err = engine.ErrNothingToPickUp
	}
	switch {
	case errors.Is(err, engine.ErrPickupRefused):
		routeutil.Fail(w, r, http.StatusForbidden, "api_errors.pickup_refused", "pickup_refused")
		return
	case errors.Is(err, engine.ErrNothingToPickUp):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.nothing_to_pick_up", "nothing_to_pick_up")
		return
	case errors.Is(err, engine.ErrNoDevice):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.no_device_online", "no_device_online")
		return
	case err != nil:
		routeutil.Fail(w, r, http.StatusServiceUnavailable, "api_errors.pbx_asterisk_not_running", "asterisk_unavailable")
		return
	}
	dept, _ := strconv.ParseInt(p.DepartmentID, 10, 64)
	routeutil.AuditAfter(r, h.d, "call.pickup_started", p.CallID, func(tx *store.Tx) error {
		return audit(r, tx, auditlog.Entry{Action: "call.pickup_started", TargetType: "call", TargetID: p.CallID, DepartmentID: dept,
			Details: map[string]any{"extension": own.Number, "ringing_call": p.ID}})
	})
	kit.Created(w, r, Picked{ID: p.ID, CallID: p.CallID})
}

// sees reports whether the person may see a live call.
func (h *handlers) sees(r *http.Request, id string) bool {
	calls, err := h.d.PBX.Calls(r.Context())
	if err != nil {
		return false
	}
	person, err := routeutil.Person(r, h.d.Store)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(calls, func(c engine.CallSnapshot) bool { return c.ID == id && seen(r, c, person) })
}

// seen reports whether the person may see a call: with call.view in its
// department, or as one of its own people, those on it now and those it
// rings for (decision P144), as in every other view.
func seen(r *http.Request, c engine.CallSnapshot, person engine.Person) bool {
	dept, _ := strconv.ParseInt(c.DepartmentID, 10, 64)
	return authn.Grants(r).HasIn("call.view", dept) || c.PartOf(person) != ""
}

// visibleCall finds a live call the person may see, or answers 404.
func (h *handlers) visibleCall(w http.ResponseWriter, r *http.Request, id string) (engine.CallSnapshot, bool) {
	notFound := func() { routeutil.Fail(w, r, http.StatusNotFound, "api_errors.call_not_found", "call_not_found") }
	calls, err := h.d.PBX.Calls(r.Context())
	if err != nil {
		notFound()
		return engine.CallSnapshot{}, false
	}
	person, err := routeutil.Person(r, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "own calls", err)
		return engine.CallSnapshot{}, false
	}
	for _, c := range calls {
		if c.ID == id && seen(r, c, person) {
			return c, true
		}
	}
	notFound()
	return engine.CallSnapshot{}, false
}

// actor is the extension that acts on the call: one's own when none is
// asked for, else one the person holds call.control for. own says that the
// person acts for themselves (routeutil.CallActor).
func (h *handlers) actor(w http.ResponseWriter, r *http.Request, asked string, call engine.CallSnapshot) (person engine.Person, x calling.Extension, own, ok bool) {
	person, x, own, err := routeutil.CallActor(r, h.d.Store, asked, call)
	switch {
	case errors.Is(err, calling.ErrExtensionNotFound):
		if asked != "" || !routeutil.RefuseTokenNotForSelf(w, r) {
			problem(w, r, "", err)
		}
		return person, x, own, false
	case err != nil:
		problem(w, r, "read extension", err)
		return person, x, own, false
	case own:
		return person, x, own, true
	}
	g := authn.Grants(r)
	switch {
	case !g.HasIn("call.view", x.DepartmentID) && !g.HasIn("call.control", x.DepartmentID):
		problem(w, r, "", calling.ErrExtensionNotFound)
		return person, x, own, false
	case !g.HasIn("call.control", x.DepartmentID):
		routeutil.Forbidden(w, r, "call.control")
		return person, x, own, false
	}
	return person, x, own, true
}

// State is what GET /api/call-control/state answers: the calls, devices
// and extensions the person or token may see, as the events socket sends
// them.
type State struct {
	Connected  bool            `json:"connected"`
	Calls      []live.Call     `json:"calls"`
	Devices    []live.Device   `json:"devices"`
	Extensions []live.Presence `json:"extensions"`
}

func (h *handlers) state(w http.ResponseWriter, r *http.Request) {
	snap := h.d.Live.Snapshot()
	g := authn.Grants(r)
	ext := ""
	if x, ok := h.ownExtension(r); ok {
		ext = strconv.FormatInt(x.ID, 10)
	}
	out := State{Connected: snap.Connected != nil && *snap.Connected, Calls: []live.Call{}, Devices: []live.Device{}, Extensions: []live.Presence{}}
	for _, c := range snap.Calls {
		if livepush.Sees(live.Audience{Permission: "call.view", Department: c.Department(), Accounts: c.Accounts()}, g, ext) {
			out.Calls = append(out.Calls, c)
		}
	}
	for _, d := range snap.Devices {
		dept, _ := strconv.ParseInt(d.DepartmentID, 10, 64)
		if livepush.Sees(live.Audience{Permission: "device.view", Department: dept, Extensions: []string{d.ExtensionID}}, g, ext) {
			out.Devices = append(out.Devices, d)
		}
	}
	if h.d.Presence != nil {
		var err error
		if out.Extensions, err = h.d.Presence.LiveSeenBy(r.Context(), g, ext); err != nil {
			routeutil.Internal(w, r, "presence", err)
			return
		}
	}
	kit.OK(w, r, out)
}

// defaultDepartment is the department a route point goes into when the
// request names none.
func defaultDepartment(ctx context.Context, q store.Querier) (int64, error) {
	var id int64
	err := q.QueryRow(ctx, `SELECT id FROM departments WHERE is_default = 1 ORDER BY id LIMIT 1`).Scan(&id)
	return id, err
}
