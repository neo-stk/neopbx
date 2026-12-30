// Package owndevices holds the routes of a person's own devices and of
// their live calls on them (docs/own-devices.md): the devices list
// (Your devices), renaming and removing a device a client of the person
// made, the person's live calls with the device each is on, and moving a
// live call to another device of theirs or to their mobile ("Move this
// call", "Take it here").
//
// Every route acts on the signed-in person's own extension and needs no
// permission. Nobody acts for someone else here: an admin sees a person's
// devices on the extension's page and cannot move their calls (P43), and
// the writes are refused while an admin is signed in as someone else.
package owndevices

import (
	"context"
	"database/sql"
	"errors"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinsettings"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/chat"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/sipws"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/doors"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/voicemail"
)

// Sockets closes the web caller socket of a device that was removed
// (sipws.Proxy.Drop).
type Sockets interface {
	Drop(deviceID string)
}

type callGate struct {
	mu   sync.Mutex
	refs int
}

type handlers struct {
	d        *kit.Deps
	a        *authn.Service
	sockets  Sockets
	chat     *chat.Service
	doors    *doors.Store
	callMu   sync.Mutex
	inFlight map[string]*callGate
}

// Register adds the routes. sockets and chatSvc may be nil.
func Register(d *kit.Deps, a *authn.Service, sockets Sockets, chatSvc *chat.Service) {
	if d.Store == nil || d.Calling == nil {
		return
	}
	h := &handlers{d: d, a: a, sockets: sockets, chat: chatSvc, doors: doors.For(d.Calling)}
	d.Router.Get("/api/me/devices", h.list, d.RequireAuth)
	d.Router.Patch("/api/me/devices/{id}", h.rename, d.RequireAuth, ownOnly)
	d.Router.Delete("/api/me/devices/{id}", h.remove, d.RequireAuth, ownOnly)
	d.Router.Get("/api/me/calls", h.calls, d.RequireAuth)
	d.Router.Post("/api/me/calls/{id}/move", h.move, d.RequireAuth, ownOnly)
	d.Router.Post("/api/me/calls/{id}/take", h.take, d.RequireAuth, ownOnly)
	d.Router.Post("/api/me/calls/{id}/answer", h.answerPending, d.RequireAuth, ownOnly)
	d.Router.Post("/api/me/calls/{id}/voicemail", h.sendVoicemail, d.RequireAuth, ownOnly)
	d.Router.Post("/api/me/calls/{id}/reply", h.replyCall, d.RequireAuth, ownOnly)
}

// ownOnly refuses a request while an admin is signed in as someone else:
// these are the person's own devices and calls.
func ownOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p := authn.From(r); p != nil && p.Impersonator != nil {
			routeutil.Fail(w, r, http.StatusForbidden, "api_errors.not_while_impersonating", "not_while_impersonating")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// errStepUp undoes a removal the phone app may make only after its step-up.
var errStepUp = errors.New("step-up required")

// accountOf is the account whose devices and calls the request reaches:
// none for a scoped API token, which does not act for its account's own
// extension (#354).
func accountOf(r *http.Request) int64 {
	if p := authn.From(r); p != nil && p.Grants.ActsForSelf() {
		return p.Account.ID
	}
	return 0
}

// ownDevice is a device as Your devices lists it.
type ownDevice struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Kind is the device's kind (desk_phone, web, app, ...), ClientKind
	// the kind of client that made it ("" for a device an admin made).
	Kind       string `json:"kind"`
	ClientKind string `json:"client_kind"`
	// Own: one of the person's clients made it; the person renames and
	// removes it. Devices an admin made are the admin's.
	Own        bool        `json:"own"`
	Enabled    bool        `json:"enabled"`
	Registered *bool       `json:"registered"`
	LastSeenAt *httpx.Time `json:"last_seen_at"`
	CreatedAt  httpx.Time  `json:"created_at"`
}

func (h *handlers) view(d calling.Device) ownDevice {
	v := ownDevice{ID: routeutil.IDText(d.ID), Name: d.Name, Kind: d.Kind, ClientKind: d.ClientKind, Own: d.IsOwn(),
		Enabled: d.Enabled, LastSeenAt: d.LastSeenAt, CreatedAt: d.CreatedAt}
	if h.d.Live != nil && h.d.PBX != nil {
		on := h.d.Live.Registered(v.ID)
		v.Registered = &on
	}
	return v
}

func noExtension(w http.ResponseWriter, r *http.Request) {
	if routeutil.RefuseTokenNotForSelf(w, r) {
		return
	}
	routeutil.Fail(w, r, http.StatusConflict, "api_errors.webcaller_no_extension", "no_extension")
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	devices, _, found, err := calling.OwnDevices(r.Context(), h.d.Store, accountOf(r))
	if err != nil {
		routeutil.Internal(w, r, "own devices", err)
		return
	}
	if !found {
		noExtension(w, r)
		return
	}
	items := []ownDevice{}
	for i, d := range devices {
		if i >= offset && len(items) < limit {
			items = append(items, h.view(d))
		}
	}
	kit.OK(w, r, kit.Page[ownDevice]{Items: items, Total: len(devices), Limit: limit, Offset: offset})
}

type renameIn struct {
	Name *string `json:"name"`
}

func problem(w http.ResponseWriter, r *http.Request, where string, err error) {
	if p, ok := calling.AsProblem(err); ok {
		routeutil.Fail(w, r, p.Status, "api_errors."+p.Code, p.Code)
		return
	}
	routeutil.Internal(w, r, where, err)
}

func (h *handlers) rename(w http.ResponseWriter, r *http.Request) {
	id, ok := routeutil.ID(w, r, "id", "api_errors.device_not_found", "device_not_found")
	if !ok {
		return
	}
	var in renameIn
	if !kit.BindOptional(w, r, &in) {
		return
	}
	if in.Name == nil {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.name_invalid", "name_invalid")
		return
	}
	name := strings.TrimSpace(*in.Name)
	var d calling.Device
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		before, err := calling.OwnDevice(r.Context(), tx, accountOf(r), id)
		if err != nil {
			return err
		}
		if d, err = h.d.Calling.RenameOwnDevice(r.Context(), tx, accountOf(r), id, name); err != nil {
			return err
		}
		return auditlog.Write(r.Context(), tx, authn.Actor(r), auditlog.Entry{Action: "device.renamed", TargetType: "device",
			TargetID: routeutil.IDText(id), DepartmentID: d.DepartmentID, Details: map[string]any{"from": before.Name, "to": d.Name}})
	})
	if err != nil {
		problem(w, r, "rename", err)
		return
	}
	h.d.Calling.Changed()
	kit.OK(w, r, h.view(d))
}

func (h *handlers) remove(w http.ResponseWriter, r *http.Request) {
	id, ok := routeutil.ID(w, r, "id", "api_errors.device_not_found", "device_not_found")
	if !ok {
		return
	}
	// An app's device ends the app's sign-in: for an account with a system
	// role that needs the person's own proof (P151d); another install's
	// needs the app's step-up below, as before
	proof := signinsettings.Own(r, h.a, true)
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		d, err := h.d.Calling.DeleteOwnDevice(r.Context(), tx, proof, accountOf(r), id)
		if err != nil {
			return err
		}
		// Removing another install's device ends that install: from the
		// phone app only after its step-up, as on Sessions (#1026)
		if p := authn.From(r); p.App != nil && d.AppSessionID() != "" && d.AppSessionID() != p.App.ID && !h.a.SessionSteppedUp(r) {
			return errStepUp
		}
		if d.AppSessionID() != "" {
			if err := auditlog.Write(r.Context(), tx, authn.Actor(r), auditlog.Entry{Action: "app_session.removed",
				TargetType: "app_session", TargetID: d.AppSessionID(), DepartmentID: d.DepartmentID,
				Details: map[string]any{"reason": "device_removed"}}); err != nil {
				return err
			}
		}
		return auditlog.Write(r.Context(), tx, authn.Actor(r), auditlog.Entry{Action: "device.removed", TargetType: "device",
			TargetID: routeutil.IDText(id), DepartmentID: d.DepartmentID, Details: map[string]any{"name": d.Name, "client_kind": d.ClientKind}})
	})
	if errors.Is(err, errStepUp) {
		routeutil.Fail(w, r, http.StatusForbidden, "api_errors.step_up_required", "step_up_required")
		return
	}
	if errors.Is(err, signinproof.ErrNoProof) {
		routeutil.Refused(w, r)
		return
	}
	if err != nil {
		problem(w, r, "remove", err)
		return
	}
	// The registration ends at once: the socket closes, and the endpoint
	// leaves Asterisk's configuration.
	if h.sockets != nil {
		h.sockets.Drop(routeutil.IDText(id))
	}
	h.d.Calling.Changed()
	kit.OK(w, r, nil)
}

// ownCall is a live call of the person as the apps show it.
type ownCall struct {
	ID        string `json:"id"`
	State     string `json:"state"`
	Direction string `json:"direction"`
	// DeviceID is the person's device the call is on, "" while it rings
	// at their devices; DeviceName its name.
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	// SIPCallID is the Call-ID of the INVITE the person's device sent for
	// the call, for a call it made (#761).
	SIPCallID        string     `json:"sip_call_id"`
	RingingDeviceIDs []string   `json:"ringing_device_ids"`
	Remote           live.Party `json:"remote"`
	// Called is the line, queue or ring group a call to the person was
	// dialled to ("Incoming on the Support line"), or the extension they had
	// when they called the emergency service, for a call to it that rings
	// where they are now; null for a call to their own extension and for
	// calls they placed.
	Called    *live.Party `json:"called"`
	OnHold    bool        `json:"on_hold"`
	Emergency bool        `json:"emergency"`
	// HelpLine marks a call to a help line: Remote has no number.
	HelpLine bool `json:"help_line"`
	// MayBeCallback: the emergency service may be calling back, so people
	// may hand the call to a colleague in do not disturb.
	MayBeCallback bool `json:"may_be_callback"`
	// OutlivesSession: the call goes on when the person's session ends (an
	// emergency call, or the emergency service calling back their device).
	OutlivesSession bool `json:"outlives_session,omitempty"`
	// ShownNumber is the number an outside call the person placed shows,
	// as the line it went out on sends it ("anonymous" for a hidden one),
	// once a line took it (#402); "" otherwise.
	ShownNumber string `json:"shown_number"`
	// Video: the call may carry video now (#396), so the web caller offers
	// the camera; when it clears, the web caller drops to audio.
	Video bool `json:"video"`
	// Movable: the person may move it now.
	Movable    bool        `json:"movable"`
	Move       *live.Move  `json:"move"`
	StartedAt  httpx.Time  `json:"started_at"`
	AnsweredAt *httpx.Time `json:"answered_at"`
	// Kind is "fax" for a fax call and "voice" for every other; Fax says
	// which box, which way and how far the fax got (docs/fax.md).
	Kind string        `json:"kind"`
	Fax  *live.CallFax `json:"fax"`
	// Door is the door station on the call when the person may open it,
	// also while the call rings; null otherwise.
	Door *ownDoor `json:"door"`
}

// ownDoor is a door station on a person's call.
type ownDoor struct {
	ExtensionID string `json:"extension_id"`
	Name        string `json:"name"`
	// CanOpen: the call is answered and the door has a code
	// (POST /api/calls/{id}/door/open).
	CanOpen bool `json:"can_open"`
	// Camera: GET /api/calls/{id}/door/picture answers its picture.
	Camera bool `json:"camera"`
}

// calledOf is the line, queue or ring group a call to the person's
// extension went to, as the journal names it later; nil when it was
// dialled to an extension or the person placed it.
func calledOf(c engine.CallSnapshot, ext string) *live.Party {
	lc := live.CallOf(c, nil)
	if lc.HelpLine || lc.From.ExtensionID == ext || lc.To.ExtensionID != "" || (lc.To.Name == "" && lc.To.Number == "") {
		return nil
	}
	to := lc.To
	return &to
}

// remoteOf is the other side of a call for the person's extension.
func remoteOf(c engine.CallSnapshot, ext string) live.Party {
	lc := live.CallOf(c, nil)
	for _, p := range lc.Parties {
		if p.ExtensionID != ext {
			return p
		}
	}
	if lc.From.ExtensionID == ext {
		return lc.To
	}
	return lc.From
}

func (h *handlers) calls(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	devices, _, found, err := calling.OwnDevices(r.Context(), h.d.Store, accountOf(r))
	if err != nil {
		routeutil.Internal(w, r, "own calls", err)
		return
	}
	person, err := routeutil.Person(r, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "own calls", err)
		return
	}
	names := map[string]string{}
	for _, d := range devices {
		names[routeutil.IDText(d.ID)] = d.Name
	}
	var list []engine.OwnCall
	if h.d.Moves != nil {
		list, err = h.d.Moves.OwnCalls(r.Context(), person)
		if err != nil {
			// Never an empty list for calls that are not known: an app takes
			// a call that is gone from it as over (#3346)
			moveFailed(w, r, err)
			return
		}
	}
	if !found && len(list) == 0 {
		// A call of the extension they had stays theirs until it ends
		noExtension(w, r)
		return
	}
	items := []ownCall{}
	for i, oc := range list {
		if i < offset || len(items) >= limit {
			continue
		}
		c, ext := oc.Call, oc.ExtensionID
		v := ownCall{ID: c.ID, State: string(c.State), Direction: string(c.Direction), DeviceID: oc.DeviceID,
			DeviceName: names[oc.DeviceID], SIPCallID: oc.SIPCallID, RingingDeviceIDs: oc.RingingDeviceIDs, Remote: remoteOf(c, ext), Called: calledOf(c, ext), OnHold: c.Held,
			Emergency: c.Emergency, HelpLine: c.HelpLine, MayBeCallback: c.CallBack, OutlivesSession: oc.Kept, Movable: oc.Movable, StartedAt: httpx.TimeOf(c.StartedAt), AnsweredAt: routeutil.TimeOrNil(c.AnsweredAt),
			Kind: live.KindOf(c.Fax), Fax: live.CallFaxOf(c.Fax)}
		if c.From.ExtensionID == ext {
			v.ShownNumber = c.CallerIDPresented
		}
		if oc.CalledFor != "" {
			v.Called = &live.Party{Number: oc.CalledFor, Extension: oc.CalledFor}
		}
		v.Video = c.Video
		if v.RingingDeviceIDs == nil {
			v.RingingDeviceIDs = []string{}
		}
		if oc.DoorID != "" {
			if name, camera, ok := h.doors.On(oc.DoorID); ok {
				v.Door = &ownDoor{ExtensionID: oc.DoorID, Name: name, CanOpen: oc.DoorOpens, Camera: camera}
			}
		}
		if oc.Move != nil {
			m := live.MoveOf(*oc.Move)
			v.Move = &m
		}
		items = append(items, v)
	}
	kit.OK(w, r, kit.Page[ownCall]{Items: items, Total: len(list), Limit: limit, Offset: offset})
}

type moveIn struct {
	// DeviceID is the device the call goes to; To "mobile" sends it to
	// the mobile number of the person's forwarding settings instead.
	DeviceID string `json:"device_id"`
	To       string `json:"to"`
	// Back, for a take: the page that had the call on this device went.
	Back bool `json:"back"`
}

func (h *handlers) move(w http.ResponseWriter, r *http.Request) { h.start(w, r, false) }
func (h *handlers) take(w http.ResponseWriter, r *http.Request) { h.start(w, r, true) }

type answerPendingIn struct {
	DeviceID string `json:"device_id"`
}

type answerPendingView struct {
	CallID    string     `json:"call_id"`
	DeviceID  string     `json:"device_id"`
	State     string     `json:"state"`
	StartedAt httpx.Time `json:"started_at"`
}

// answerPending dials one registered device of the signed-in person so it can
// take the exact pending ringing call shown on a waking phone app.
func (h *handlers) answerPending(w http.ResponseWriter, r *http.Request) {
	var in answerPendingIn
	if !kit.BindOptional(w, r, &in) {
		return
	}
	if in.DeviceID == "" {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.move_target_missing", "move_target_missing")
		return
	}
	if h.d.Moves != nil && h.d.Moves.KeptBy(in.DeviceID, sipws.OwnerOf(authn.From(r))) && h.answerKept(w, r, in.DeviceID) {
		return
	}
	x, found, err := routeutil.OwnExtension(r, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "answer", err)
		return
	}
	if !found {
		noExtension(w, r)
		return
	}
	id, ok := routeutil.ParseID(in.DeviceID)
	if !ok {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.device_not_found", "device_not_found")
		return
	}
	d, err := calling.OwnDevice(r.Context(), h.d.Store, accountOf(r), id)
	if err != nil {
		problem(w, r, "answer", err)
		return
	}
	if !d.Enabled {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.move_device_offline", "device_offline")
		return
	}
	if h.d.Moves == nil {
		moveFailed(w, r, pbx.ErrOff)
		return
	}
	person, err := routeutil.Person(r, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "answer", err)
		return
	}
	unlock := h.lockCall(r.PathValue("id"))
	defer unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	st, err := h.d.Moves.AnswerPending(ctx, engine.AnswerPendingRequest{
		CallID:      r.PathValue("id"),
		ExtensionID: routeutil.IDText(x.ID),
		DeviceID:    routeutil.IDText(d.ID),
		Person:      person,
	})
	h.answerStarted(w, r, st, err, x.DepartmentID)
}

// answerKept has the phone app take the call back of the emergency service
// that woke it, on the device it called from, which was taken away since. It
// reports false when the call woke no such device: the request is then as any
// other.
func (h *handlers) answerKept(w http.ResponseWriter, r *http.Request, deviceID string) bool {
	unlock := h.lockCall(r.PathValue("id"))
	defer unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	st, err := h.d.Moves.AnswerPending(ctx, engine.AnswerPendingRequest{CallID: r.PathValue("id"), DeviceID: deviceID, Kept: true})
	if errors.Is(err, engine.ErrNotParty) {
		return false
	}
	h.answerStarted(w, r, st, err, 0)
	return true
}

func (h *handlers) answerStarted(w http.ResponseWriter, r *http.Request, st engine.AnswerPendingState, err error, department int64) {
	if err != nil {
		moveFailed(w, r, err)
		return
	}
	dept, _ := routeutil.ParseID(st.DepartmentID)
	if dept == 0 {
		dept = department
	}
	if err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		return auditlog.Write(r.Context(), tx, authn.Actor(r), auditlog.Entry{
			Action: "call.answer_started", TargetType: "call", TargetID: st.CallID, DepartmentID: dept,
			Details: map[string]any{"device_id": st.DeviceID},
		})
	}); err != nil {
		routeutil.Internal(w, r, "answer", err)
		return
	}
	kit.OK(w, r, answerPendingView{
		CallID:    st.CallID,
		DeviceID:  st.DeviceID,
		State:     st.State,
		StartedAt: httpx.TimeOf(st.StartedAt),
	})
}

// start runs a move or a take of the person's own call.
func (h *handlers) start(w http.ResponseWriter, r *http.Request, take bool) {
	var in moveIn
	if !kit.BindOptional(w, r, &in) {
		return
	}
	mobile := in.To == "mobile"
	switch {
	case in.To != "" && !mobile, mobile && (in.DeviceID != "" || take), !mobile && in.DeviceID == "":
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.move_target_missing", "move_target_missing")
		return
	}
	x, found, err := routeutil.OwnExtension(r, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "move", err)
		return
	}
	if !found {
		noExtension(w, r)
		return
	}
	person, err := routeutil.Person(r, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "move", err)
		return
	}
	req := engine.MoveRequest{CallID: r.PathValue("id"), ExtensionID: routeutil.IDText(x.ID), Person: person, Take: take, Back: take && in.Back}
	if mobile {
		f, err := forwarding.GetForwarding(r.Context(), h.d.Store, x.ID)
		if err != nil {
			routeutil.Internal(w, r, "move", err)
			return
		}
		if f.MobileNumber == "" {
			routeutil.Fail(w, r, http.StatusConflict, "api_errors.move_no_mobile", "no_mobile")
			return
		}
		req.Number, req.Confirm = f.MobileNumber, f.MobileConfirm
	} else {
		id, ok := routeutil.ParseID(in.DeviceID)
		if !ok {
			routeutil.Fail(w, r, http.StatusNotFound, "api_errors.device_not_found", "device_not_found")
			return
		}
		d, err := calling.OwnDevice(r.Context(), h.d.Store, accountOf(r), id)
		if err != nil {
			problem(w, r, "move", err)
			return
		}
		if !d.Enabled {
			routeutil.Fail(w, r, http.StatusConflict, "api_errors.move_device_offline", "device_offline")
			return
		}
		req.DeviceID = routeutil.IDText(d.ID)
	}
	if h.d.Moves == nil {
		moveFailed(w, r, pbx.ErrOff)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	st, err := h.d.Moves.MoveCall(ctx, req)
	if err != nil {
		moveFailed(w, r, err)
		return
	}
	action := "call.move_started"
	if take {
		action = "call.take_started"
	}
	details := map[string]any{"from_device_id": st.FromDeviceID, "to_device_id": st.ToDeviceID, "to_mobile": mobile}
	if st.FromDeviceID == st.ToDeviceID {
		details["back"] = true
	}
	dept, _ := routeutil.ParseID(st.DepartmentID)
	if err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		switch action {
		case "call.take_started":
			return auditlog.Write(r.Context(), tx, authn.Actor(r), auditlog.Entry{Action: "call.take_started", TargetType: "call",
				TargetID: st.CallID, DepartmentID: dept, Details: details})
		default:
			return auditlog.Write(r.Context(), tx, authn.Actor(r), auditlog.Entry{Action: "call.move_started", TargetType: "call",
				TargetID: st.CallID, DepartmentID: dept, Details: details})
		}
	}); err != nil {
		routeutil.Internal(w, r, "move", err)
		return
	}
	m := live.MoveOf(st)
	kit.OK(w, r, m)
}

// moveFailed answers an engine refusal of a move.
func moveFailed(w http.ResponseWriter, r *http.Request, err error) {
	var refused *engine.MoveRefused
	switch {
	case errors.Is(err, pbx.ErrOff), errors.Is(err, engine.ErrStopped), errors.Is(err, engine.ErrCallsUnknown):
		routeutil.Fail(w, r, http.StatusServiceUnavailable, "api_errors.pbx_asterisk_not_running", "asterisk_unavailable")
	case errors.Is(err, engine.ErrCallNotFound):
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.call_not_found", "call_not_found")
	case errors.Is(err, engine.ErrNotParty):
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.call_not_found", "call_not_found")
	case errors.Is(err, engine.ErrNotOnDevice):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.move_not_on_device", "call_not_on_device")
	case errors.Is(err, engine.ErrNotPossibleForThisCall):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.not_possible_for_this_call", "not_possible_for_this_call")
	case errors.Is(err, engine.ErrNotAnswered):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.move_not_answered", "call_not_answered")
	case errors.Is(err, engine.ErrCallNotRinging):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.call_not_ringing", "call_not_ringing")
	case errors.Is(err, engine.ErrAnswerInProgress):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.answer_in_progress", "answer_in_progress")
	case errors.Is(err, engine.ErrNotMovable):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.move_not_movable", "call_not_movable")
	case errors.Is(err, engine.ErrMoveHeld):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.move_on_hold", "call_on_hold")
	case errors.Is(err, engine.ErrMoveInProgress):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.move_in_progress", "move_in_progress")
	case errors.Is(err, engine.ErrMoveSameDevice):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.move_same_device", "same_device")
	case errors.Is(err, engine.ErrDeviceNotMine):
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.device_not_found", "device_not_found")
	case errors.Is(err, engine.ErrDeviceOffline):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.move_device_offline", "device_offline")
	case errors.As(err, &refused):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.move_number_refused", "number_refused")
	case errors.Is(err, context.DeadlineExceeded):
		routeutil.Fail(w, r, http.StatusServiceUnavailable, "api_errors.pbx_asterisk_not_running", "asterisk_unavailable")
	default:
		routeutil.Internal(w, r, "move", err)
	}
}

// lockCall serializes concurrent answer, voicemail or reply requests on one
// call id so two devices acting at once cannot send two replies or race the
// engine.
func (h *handlers) lockCall(callID string) func() {
	h.callMu.Lock()
	if h.inFlight == nil {
		h.inFlight = make(map[string]*callGate)
	}
	g, ok := h.inFlight[callID]
	if !ok {
		g = &callGate{}
		h.inFlight[callID] = g
	}
	g.refs++
	h.callMu.Unlock()
	g.mu.Lock()
	return func() {
		g.mu.Unlock()
		h.callMu.Lock()
		g.refs--
		if g.refs == 0 {
			delete(h.inFlight, callID)
		}
		h.callMu.Unlock()
	}
}

// ownRingingCall finds a call currently ringing at the signed-in person's
// extension. It answers false after writing the HTTP error.
func (h *handlers) ownRingingCall(w http.ResponseWriter, r *http.Request) (engine.OwnCall, bool) {
	if h.d.PBX == nil || h.d.Moves == nil {
		moveFailed(w, r, pbx.ErrOff)
		return engine.OwnCall{}, false
	}
	person, err := routeutil.Person(r, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "own calls", err)
		return engine.OwnCall{}, false
	}
	list, err := h.d.Moves.OwnCalls(r.Context(), person)
	if err != nil {
		moveFailed(w, r, err)
		return engine.OwnCall{}, false
	}
	callID := r.PathValue("id")
	for _, oc := range list {
		if oc.Call.ID != callID {
			continue
		}
		ringing := oc.DeviceID == "" && !oc.Call.Emergency &&
			(oc.Call.State == engine.CallRinging || (oc.Call.State == engine.CallRouting && len(oc.RingingDeviceIDs) > 0))
		if !ringing {
			routeutil.Fail(w, r, http.StatusConflict, "api_errors.call_not_waiting", "call_not_waiting")
			return engine.OwnCall{}, false
		}
		return oc, true
	}
	routeutil.Fail(w, r, http.StatusNotFound, "api_errors.call_not_found", "call_not_found")
	return engine.OwnCall{}, false
}

// screenReplyNumber normalizes an outside caller's number to E.164 and checks
// that ext is allowed to contact it (not an emergency, barred, blocked or
// refused number).
func (h *handlers) screenReplyNumber(ctx context.Context, raw, ext string) (string, bool, error) {
	dir := h.d.Calling.Directory()
	routing, err := dir.Routing(ctx)
	if err != nil {
		return "", false, err
	}
	if routing == nil || routing.Plan == nil {
		return "", false, nil
	}
	if _, ok := routing.Plan.Emergency(raw); ok {
		return "", false, nil
	}
	em, err := calling.GetEmergency(ctx, h.d.Store)
	if err != nil {
		return "", false, err
	}
	e164, err := routing.Plan.Dialled(raw, em.AreaCode)
	if err != nil {
		return "", false, nil
	}
	if _, ok := routing.Plan.Emergency(routing.Plan.Format(e164, numbering.FormatNational)); ok {
		return "", false, nil
	}
	u, err := dir.Extension(ctx, ext)
	if err != nil {
		return "", false, nil
	}
	if routing.Screen(e164, u) != "" {
		return "", false, nil
	}
	return e164, true, nil
}

// sendVoicemail diverts a call ringing at the person's own extension to
// their own enabled voicemail box.
func (h *handlers) sendVoicemail(w http.ResponseWriter, r *http.Request) {
	x, found, err := routeutil.OwnExtension(r, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "voicemail", err)
		return
	}
	if !found {
		noExtension(w, r)
		return
	}
	box, err := voicemail.BoxOfExtension(r.Context(), h.d.Store, x.ID)
	if errors.Is(err, voicemail.ErrNoBox) || errors.Is(err, voicemail.ErrBoxNotFound) || (err == nil && !box.Enabled) {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.voicemail_off", "voicemail_off")
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "voicemail", err)
		return
	}
	unlock := h.lockCall(r.PathValue("id"))
	defer unlock()
	oc, ok := h.ownRingingCall(w, r)
	if !ok {
		return
	}
	ext := oc.ExtensionID
	dest := engine.Destination{
		Kind: engine.DestinationKind(voicemail.KindVoicemail),
		ID:   routeutil.IDText(box.ID),
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	if err := h.d.PBX.Engine().DivertTo(ctx, oc.Call.ID, dest, ext); err != nil {
		switch {
		case errors.Is(err, engine.ErrCallNotFound), errors.Is(err, engine.ErrNotParty):
			routeutil.Fail(w, r, http.StatusNotFound, "api_errors.call_not_found", "call_not_found")
		case errors.Is(err, engine.ErrNotWaiting):
			routeutil.Fail(w, r, http.StatusConflict, "api_errors.call_not_waiting", "call_not_waiting")
		case errors.Is(err, engine.ErrTransferRefused):
			routeutil.Fail(w, r, http.StatusConflict, "api_errors.transfer_refused", "transfer_refused")
		case errors.Is(err, engine.ErrStopped), errors.Is(err, context.DeadlineExceeded):
			moveFailed(w, r, pbx.ErrOff)
		default:
			routeutil.Internal(w, r, "voicemail", err)
		}
		return
	}
	dept, _ := routeutil.ParseID(oc.Call.DepartmentID)
	if dept == 0 {
		dept = x.DepartmentID
	}
	if err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		return auditlog.Write(r.Context(), tx, authn.Actor(r), auditlog.Entry{
			Action: "call.sent_to_voicemail", TargetType: "call", TargetID: oc.Call.ID, DepartmentID: dept,
			Details: map[string]any{"box_id": routeutil.IDText(box.ID)},
		})
	}); err != nil {
		routeutil.Internal(w, r, "voicemail", err)
		return
	}
	kit.OK(w, r, nil)
}

type replyIn struct {
	Body string `json:"body"`
}

type replyAnswer struct {
	Channel        string `json:"channel"`
	ConversationID string `json:"conversation_id"`
}

// maxReplyRunes caps the short message sent when declining a ringing call.
const maxReplyRunes = 500

// replyCall sends a short message to the caller of a ringing call (direct
// team chat for a colleague with an account, SMS for an outside caller when
// an enabled SMS number is available) and declines the ringing call.
func (h *handlers) replyCall(w http.ResponseWriter, r *http.Request) {
	var in replyIn
	if !kit.Bind(w, r, &in) {
		return
	}
	body := strings.TrimSpace(in.Body)
	if body == "" || utf8.RuneCountInString(body) > maxReplyRunes {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.reply_body_invalid", "reply_body_invalid")
		return
	}
	x, found, err := routeutil.OwnExtension(r, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "reply", err)
		return
	}
	if !found {
		noExtension(w, r)
		return
	}
	unlock := h.lockCall(r.PathValue("id"))
	defer unlock()
	oc, ok := h.ownRingingCall(w, r)
	if !ok {
		return
	}
	ext := oc.ExtensionID
	if h.chat == nil {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.reply_unavailable", "reply_unavailable")
		return
	}
	viewer, err := chat.ViewerOf(r.Context(), h.d.Store, accountOf(r), authn.Grants(r))
	if err != nil {
		routeutil.Internal(w, r, "reply", err)
		return
	}
	remote := remoteOf(oc.Call, ext)
	var channelName, convID string
	switch {
	case remote.ExtensionID != "":
		otherExt, ok := routeutil.ParseID(remote.ExtensionID)
		if !ok {
			routeutil.Fail(w, r, http.StatusConflict, "api_errors.reply_unavailable", "reply_unavailable")
			return
		}
		var acc sql.NullInt64
		err := h.d.Store.QueryRow(r.Context(), `SELECT account_id FROM extensions WHERE id = ?`, otherExt).Scan(&acc)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && !acc.Valid) {
			routeutil.Fail(w, r, http.StatusConflict, "api_errors.reply_unavailable", "reply_unavailable")
			return
		}
		if err != nil {
			routeutil.Internal(w, r, "reply", err)
			return
		}
		conv, _, err := h.chat.Create(r.Context(), viewer, authn.Actor(r), chat.CreateInput{
			Kind:      chat.KindDirect,
			AccountID: routeutil.IDText(acc.Int64),
		})
		if err != nil {
			if _, ok := chat.AsProblem(err); ok {
				routeutil.Fail(w, r, http.StatusConflict, "api_errors.reply_unavailable", "reply_unavailable")
				return
			}
			routeutil.Internal(w, r, "reply", err)
			return
		}
		convIDNum, ok := routeutil.ParseID(conv.ID)
		if !ok {
			routeutil.Internal(w, r, "reply", errors.New("invalid conversation id"))
			return
		}
		if _, err := h.chat.Send(r.Context(), viewer, authn.Actor(r), convIDNum, chat.SendInput{Body: body}); err != nil {
			if _, ok := chat.AsProblem(err); ok {
				routeutil.Fail(w, r, http.StatusConflict, "api_errors.reply_unavailable", "reply_unavailable")
				return
			}
			routeutil.Internal(w, r, "reply", err)
			return
		}
		channelName, convID = "chat", conv.ID
	case remote.Number != "" && !strings.EqualFold(remote.Number, "anonymous"):
		ch, ok := h.chat.Channels().Get(chat.ChannelSMS)
		if !ok || !ch.Ready(r.Context()) {
			routeutil.Fail(w, r, http.StatusConflict, "api_errors.reply_unavailable", "reply_unavailable")
			return
		}
		e164, allowed, err := h.screenReplyNumber(r.Context(), remote.Number, ext)
		if err != nil {
			routeutil.Internal(w, r, "reply", err)
			return
		}
		if !allowed {
			routeutil.Fail(w, r, http.StatusConflict, "api_errors.reply_unavailable", "reply_unavailable")
			return
		}
		nums, _, err := h.chat.SMSNumbers(r.Context(), viewer, 50, 0)
		if err != nil {
			routeutil.Internal(w, r, "reply", err)
			return
		}
		var picked *chat.SMSNumber
		ownDept := routeutil.IDText(x.DepartmentID)
		for i := range nums {
			if !nums[i].Enabled {
				continue
			}
			if picked == nil || nums[i].DepartmentID == ownDept {
				picked = &nums[i]
				if nums[i].DepartmentID == ownDept {
					break
				}
			}
		}
		if picked == nil {
			routeutil.Fail(w, r, http.StatusConflict, "api_errors.reply_unavailable", "reply_unavailable")
			return
		}
		conv, _, err := h.chat.Create(r.Context(), viewer, authn.Actor(r), chat.CreateInput{
			Kind:     chat.KindExternal,
			Channel:  chat.ChannelSMS,
			NumberID: picked.ID,
			To:       e164,
			Body:     body,
		})
		if err != nil {
			if _, ok := chat.AsProblem(err); ok {
				routeutil.Fail(w, r, http.StatusConflict, "api_errors.reply_unavailable", "reply_unavailable")
				return
			}
			routeutil.Internal(w, r, "reply", err)
			return
		}
		channelName, convID = "sms", conv.ID
	default:
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.reply_unavailable", "reply_unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	if err := h.d.PBX.Engine().DeclineRinging(ctx, oc.Call.ID, ext); err != nil &&
		!errors.Is(err, engine.ErrCallNotFound) && !errors.Is(err, engine.ErrNotWaiting) && !errors.Is(err, engine.ErrNotParty) {
		routeutil.Internal(w, r, "reply decline", err)
		return
	}
	dept, _ := routeutil.ParseID(oc.Call.DepartmentID)
	if dept == 0 {
		dept = x.DepartmentID
	}
	if err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		return auditlog.Write(r.Context(), tx, authn.Actor(r), auditlog.Entry{
			Action: "call.replied", TargetType: "call", TargetID: oc.Call.ID, DepartmentID: dept,
			Details: map[string]any{"channel": channelName, "conversation_id": convID},
		})
	}); err != nil {
		routeutil.Internal(w, r, "reply", err)
		return
	}
	kit.OK(w, r, replyAnswer{Channel: channelName, ConversationID: convID})
}
