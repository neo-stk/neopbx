package calling

import (
	"errors"
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/fax"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
	"github.com/neodeskapp/neopbx/neopbx-server/music"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
	"github.com/neodeskapp/neopbx/neopbx-server/supervisor"
)

// Call control: hold, resume, transfer and merge, and the call handling
// settings. A person controls the calls of their own extension without a
// permission; acting for another extension needs call.control in that
// extension's department and in the call's, and putting oneself on a
// colleague's call the right to listen in on it (#2671). A call the person cannot see
// answers 404, and an emergency call only its own people change.
func (h *handlers) registerControl() {
	d := h.d
	d.Router.Post("/api/calls/{id}/hold", h.hold, d.RequireAuth)
	d.Router.Post("/api/calls/{id}/resume", h.resume, d.RequireAuth)
	d.Router.Post("/api/calls/{id}/transfer", h.transfer, d.RequireAuth)
	d.Router.Post("/api/calls/{id}/merge", h.merge, d.RequireAuth)
	d.Router.Post("/api/calls/{id}/add", h.addParty, d.RequireAuth, routeutil.NoCallsAs)
	d.Router.Post("/api/calls/{id}/add/cancel", h.cancelAdd, d.RequireAuth)
	d.Router.Post("/api/calls/{id}/fax", h.takeAsFax, d.RequireAuth)
	d.Router.Get("/api/calling/call-handling", h.getCallHandling, d.RequirePermission("server.config"))
	d.Router.Patch("/api/calling/call-handling", h.setCallHandling, d.RequirePermission("server.config"))
}

// controlIn is the body every control request takes: the extension whose
// part of the call acts, the person's own when left out.
type controlIn struct {
	ExtensionID string `json:"extension_id"`
	// Number is the target of a blind transfer or the party to add, CallID
	// the other call of an attended transfer or a merge.
	Number string `json:"number"`
	CallID string `json:"call_id"`
}

// visibleCall finds a live call the person may see, or answers 404.
func (h *handlers) visibleCall(w http.ResponseWriter, r *http.Request, id string) (engine.CallSnapshot, bool) {
	notFound := func() { routeutil.Fail(w, r, http.StatusNotFound, "api_errors.call_not_found", "call_not_found") }
	if h.d.PBX == nil {
		notFound()
		return engine.CallSnapshot{}, false
	}
	calls, err := h.d.PBX.Calls(r.Context())
	if err != nil && !errors.Is(err, engine.ErrStopped) {
		routeutil.Internal(w, r, "live", err)
		return engine.CallSnapshot{}, false
	}
	person, err := routeutil.Person(r, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "own calls", err)
		return engine.CallSnapshot{}, false
	}
	for _, c := range calls {
		if c.ID == id && (h.mayRead(r, c.DepartmentID) || c.PartOf(person) != "") {
			return c, true
		}
	}
	notFound()
	return engine.CallSnapshot{}, false
}

// actor resolves the extension that acts on the calls and checks the person
// may act for it; own says that they act for themselves
// (routeutil.CallActor). It answers and reports false when not.
func (h *handlers) actor(w http.ResponseWriter, r *http.Request, asked string, calls []engine.CallSnapshot) (person engine.Person, x calling.Extension, own, ok bool) {
	person, x, own, err := routeutil.CallActor(r, h.d.Store, asked, calls...)
	if err != nil {
		if asked != "" || !errors.Is(err, calling.ErrExtensionNotFound) || !routeutil.RefuseTokenNotForSelf(w, r) {
			fail(w, r, "read", err)
		}
		return person, x, own, false
	}
	return person, x, own, own || reach(w, r, "call.view", "call.control", x.DepartmentID, calling.ErrExtensionNotFound)
}

// controlFailed answers an engine refusal.
func controlFailed(w http.ResponseWriter, r *http.Request, err error) {
	code := ""
	switch {
	case errors.Is(err, engine.ErrCallNotFound):
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.call_not_found", "call_not_found")
		return
	case errors.Is(err, engine.ErrNotParty):
		code = "call_party_not_found"
	case errors.Is(err, engine.ErrNotPossibleForThisCall):
		code = "not_possible_for_this_call"
	case errors.Is(err, engine.ErrFaxCall):
		code = "call_is_fax"
	case errors.Is(err, engine.ErrNotFaxable):
		code = "call_not_faxable"
	case errors.Is(err, engine.ErrNotAnswered):
		code = "call_not_answered"
	case errors.Is(err, engine.ErrNotTwoParties):
		code = "call_has_three_parties"
	case errors.Is(err, engine.ErrHeldByOther):
		code = "call_held_by_other"
	case errors.Is(err, engine.ErrHeldByPhone):
		code = "call_held_by_phone"
	case errors.Is(err, engine.ErrTransferRefused):
		code = "transfer_refused"
	case errors.Is(err, engine.ErrRecordingNotStopped):
		code = "recording_not_stopped"
	case errors.Is(err, engine.ErrNotJoinable), errors.Is(err, engine.ErrAlreadyConnected):
		code = "calls_not_joinable"
	case errors.Is(err, engine.ErrEmergencyCall):
		code = "call_is_emergency"
	case errors.Is(err, engine.ErrAddInProgress):
		code = "party_being_added"
	case errors.Is(err, engine.ErrNotAdding):
		code = "nobody_being_added"
	case errors.Is(err, engine.ErrNotAddable):
		code = "number_not_addable"
	case errors.Is(err, engine.ErrAddEmergency):
		code = "emergency_not_addable"
	case errors.Is(err, engine.ErrPartyAway):
		code = "person_not_reachable"
	case errors.Is(err, engine.ErrMoveInProgress):
		code = "move_in_progress"
	case errors.Is(err, engine.ErrStopped):
		routeutil.Fail(w, r, http.StatusServiceUnavailable, "api_errors.pbx_asterisk_not_running", "asterisk_unavailable")
		return
	case errors.Is(err, engine.ErrMayNotListen):
		routeutil.Forbidden(w, r, "call.listen")
		return
	default:
		routeutil.Internal(w, r, "call control", err)
		return
	}
	routeutil.Fail(w, r, http.StatusConflict, "api_errors."+code, code)
}

// notListening adds engine.NotListening for a person who acts for x on
// calls they are not on and may not listen in on, by the rule of listening
// in (supervisor.MayListen). It answers and reports false on an error.
func (h *handlers) notListening(w http.ResponseWriter, r *http.Request, person engine.Person, own, x calling.Extension, calls []engine.CallSnapshot,
	opts []engine.ControlOption) ([]engine.ControlOption, bool) {
	for _, c := range calls {
		if c.OnCallAs(person) != "" {
			continue
		}
		err := supervisor.MayListen(r.Context(), h.d.Store, authn.Grants(r), own.ID, engine.Target{Emergency: c.Emergency,
			Party: engine.Party{ExtensionID: idText(x.ID)}, Queues: c.Queues})
		switch {
		case err == nil:
			continue
		case !errors.Is(err, supervisor.ErrNotAllowed) && !errors.Is(err, supervisor.ErrEmergency):
			routeutil.Internal(w, r, "read", err)
			return nil, false
		}
		f, err := forwarding.GetForwarding(r.Context(), h.d.Store, own.ID)
		if err != nil {
			routeutil.Internal(w, r, "read", err)
			return nil, false
		}
		return append(opts, engine.NotListening(idText(own.ID), f.MobileNumber)), true
	}
	return opts, true
}

// control runs one request: it finds the call (and the other call the
// request names), the acting extension, runs the engine's step and writes
// the audit entry.
func (h *handlers) control(w http.ResponseWriter, r *http.Request, in controlIn, action string,
	step func(callID, extensionID string, opts ...engine.ControlOption) error, details map[string]any) {
	call, ok := h.visibleCall(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	calls := []engine.CallSnapshot{call}
	if in.CallID != "" {
		other, ok := h.visibleCall(w, r, in.CallID)
		if !ok {
			return
		}
		calls = append(calls, other)
	}
	person, x, mine, ok := h.actor(w, r, in.ExtensionID, calls)
	if !ok {
		return
	}
	var opts []engine.ControlOption
	if mine {
		opts = append(opts, engine.As(person))
	} else {
		// Someone else's part: call.control reaches every call it touches,
		// and the engine refuses an emergency call
		for _, c := range calls {
			dept, _ := routeutil.ParseID(c.DepartmentID)
			if !authn.Grants(r).HasIn("call.control", dept) {
				routeutil.Forbidden(w, r, "call.control")
				return
			}
		}
		opts = append(opts, engine.ForAnother())
		if own, isOwn := h.ownExtension(r); isOwn {
			var ok bool
			if opts, ok = h.notListening(w, r, person, own, x, calls, opts); !ok {
				return
			}
		}
	}
	if in.Number != "" && routeutil.RefuseCallAs(w, r, h.s.Directory(), idText(x.ID), idText(x.DepartmentID), in.Number) {
		return
	}
	if err := step(call.ID, idText(x.ID), opts...); err != nil {
		controlFailed(w, r, err)
		return
	}
	if details == nil {
		details = map[string]any{}
	}
	details["extension"] = x.Number
	dept, _ := routeutil.ParseID(call.DepartmentID)
	routeutil.AuditAfter(r, h.d, action, call.ID, func(tx *store.Tx) error {
		switch action {
		case "call.held":
			return audit(r, tx, auditlog.Entry{Action: "call.held", TargetType: "call", TargetID: call.ID, DepartmentID: dept, Details: details})
		case "call.resumed":
			return audit(r, tx, auditlog.Entry{Action: "call.resumed", TargetType: "call", TargetID: call.ID, DepartmentID: dept, Details: details})
		case "call.transferred":
			return audit(r, tx, auditlog.Entry{Action: "call.transferred", TargetType: "call", TargetID: call.ID, DepartmentID: dept, Details: details})
		case "call.joined":
			return audit(r, tx, auditlog.Entry{Action: "call.joined", TargetType: "call", TargetID: call.ID, DepartmentID: dept, Details: details})
		case "call.merged":
			return audit(r, tx, auditlog.Entry{Action: "call.merged", TargetType: "call", TargetID: call.ID, DepartmentID: dept, Details: details})
		case "call.party_added":
			return audit(r, tx, auditlog.Entry{Action: "call.party_added", TargetType: "call", TargetID: call.ID, DepartmentID: dept, Details: details})
		case "call.party_add_cancelled":
			return audit(r, tx, auditlog.Entry{Action: "call.party_add_cancelled", TargetType: "call", TargetID: call.ID, DepartmentID: dept, Details: details})
		}
		return nil
	})
	kit.OK(w, r, nil)
}

func (h *handlers) hold(w http.ResponseWriter, r *http.Request) {
	var in controlIn
	if !kit.BindOptional(w, r, &in) {
		return
	}
	h.control(w, r, in, "call.held", func(id, ext string, o ...engine.ControlOption) error { return h.d.PBX.Hold(r.Context(), id, ext, o...) }, nil)
}

func (h *handlers) resume(w http.ResponseWriter, r *http.Request) {
	var in controlIn
	if !kit.BindOptional(w, r, &in) {
		return
	}
	h.control(w, r, in, "call.resumed", func(id, ext string, o ...engine.ControlOption) error {
		return h.d.PBX.Resume(r.Context(), id, ext, o...)
	}, nil)
}

// transfer hands the call on: to a number (blind), or to the other party
// of another call of the same extension (attended, "connect these two
// calls").
func (h *handlers) transfer(w http.ResponseWriter, r *http.Request) {
	var in controlIn
	if !kit.BindOptional(w, r, &in) {
		return
	}
	switch {
	case (in.Number == "") == (in.CallID == ""):
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.transfer_target_missing", "transfer_target_missing")
		return
	case !numberFits(in.Number):
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.number_invalid", "number_invalid")
		return
	case in.Number != "":
		h.control(w, r, in, "call.transferred", func(id, ext string, o ...engine.ControlOption) error {
			return h.d.PBX.Transfer(r.Context(), id, ext, in.Number, o...)
		}, calling.AuditNumber(r.Context(), h.d.Store, nil, in.Number))
	default:
		h.control(w, r, in, "call.joined", func(id, ext string, o ...engine.ControlOption) error {
			return h.d.PBX.JoinCalls(r.Context(), id, in.CallID, ext, o...)
		}, map[string]any{"call_id": in.CallID})
	}
}

// merge makes a conference of three from two calls of the extension.
func (h *handlers) merge(w http.ResponseWriter, r *http.Request) {
	var in controlIn
	if !kit.BindOptional(w, r, &in) {
		return
	}
	if in.CallID == "" || in.Number != "" {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.transfer_target_missing", "transfer_target_missing")
		return
	}
	h.control(w, r, in, "call.merged", func(id, ext string, o ...engine.ControlOption) error {
		return h.d.PBX.Merge(r.Context(), id, in.CallID, ext, o...)
	}, map[string]any{"call_id": in.CallID})
}

// addParty rings a number and joins it to the call once it answers. The
// call goes on meanwhile; the live call says who rings and why nobody
// joined.
func (h *handlers) addParty(w http.ResponseWriter, r *http.Request) {
	var in controlIn
	if !kit.Bind(w, r, &in) {
		return
	}
	if in.Number == "" || in.CallID != "" || !numberFits(in.Number) {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.number_invalid", "number_invalid")
		return
	}
	h.control(w, r, in, "call.party_added", func(id, ext string, o ...engine.ControlOption) error {
		return h.d.PBX.AddParty(r.Context(), id, ext, in.Number, o...)
	}, calling.AuditNumber(r.Context(), h.d.Store, nil, in.Number))
}

// cancelAdd stops ringing the party addParty rings.
func (h *handlers) cancelAdd(w http.ResponseWriter, r *http.Request) {
	var in controlIn
	if !kit.BindOptional(w, r, &in) {
		return
	}
	h.control(w, r, controlIn{ExtensionID: in.ExtensionID}, "call.party_add_cancelled", func(id, ext string, o ...engine.ControlOption) error {
		return h.d.PBX.CancelAdd(r.Context(), id, ext, o...)
	}, nil)
}

func (h *handlers) getCallHandling(w http.ResponseWriter, r *http.Request) {
	c, err := calling.GetCallHandling(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	kit.OK(w, r, c)
}

func (h *handlers) setCallHandling(w http.ResponseWriter, r *http.Request) {
	var in struct {
		MusicClass          *string `json:"music_on_hold_class"`
		TransferRingSeconds *int    `json:"transfer_ring_seconds"`
		TransferRingBack    *bool   `json:"transfer_ring_back"`
		DialByNamePerDay    *int    `json:"dial_by_name_per_day"`
		TransferCode        *string `json:"transfer_code"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	c, err := calling.GetCallHandling(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	old := c.MusicClass
	if in.MusicClass != nil {
		c.MusicClass = *in.MusicClass
	}
	if in.TransferRingSeconds != nil {
		c.TransferRingSeconds = *in.TransferRingSeconds
	}
	if in.TransferRingBack != nil {
		c.TransferRingBack = *in.TransferRingBack
	}
	if in.DialByNamePerDay != nil {
		c.DialByNamePerDay = *in.DialByNamePerDay
	}
	if in.TransferCode != nil {
		c.TransferCode = *in.TransferCode
	}
	if !h.write(w, r, "call handling", func(tx *store.Tx) error {
		if c.MusicClass != old {
			if err := music.CheckClass(r.Context(), h.d.Store, h.d.Media, tx, c.MusicClass); err != nil {
				return err
			}
		}
		if in.TransferCode != nil {
			rec, err := recording.LoadSettings(r.Context(), tx)
			if err != nil {
				return err
			}
			if calling.CodesClash(c.TransferCode, rec.ToggleCode) || calling.CodesClash(c.TransferCode, rec.PauseCode) {
				return calling.ErrTransferCodeTaken
			}
		}
		if err := h.s.SetCallHandling(r.Context(), tx, c); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "calling.call_handling_updated", TargetType: "settings", TargetID: "call_handling",
			Details: map[string]any{"music_on_hold_class": c.MusicClass, "transfer_ring_seconds": c.TransferRingSeconds,
				"transfer_ring_back": c.TransferRingBack, "dial_by_name_per_day": c.DialByNamePerDay, "transfer_code": c.TransferCode}})
	}) {
		return
	}
	kit.OK(w, r, c)
}

// takeAsFax takes a call as a fax: the person on the call hears a fax
// machine, the other party's fax goes into the person's own fax box and
// the person's side ends (docs/fax.md, Take as fax). Only a party of the
// call does it, for themselves and their own box; there is no acting for
// another extension.
func (h *handlers) takeAsFax(w http.ResponseWriter, r *http.Request) {
	var in struct{}
	if !kit.BindOptional(w, r, &in) {
		return
	}
	call, ok := h.visibleCall(w, r, r.PathValue("id"))
	if !ok {
		return
	}
	own, isOwn := h.ownExtension(r)
	if !isOwn {
		if !routeutil.RefuseTokenNotForSelf(w, r) {
			problem(w, r, calling.ErrExtensionNotFound)
		}
		return
	}
	box := engine.Ref{}
	var err error = fax.ErrNoOwnBox
	if h.d.Fax != nil {
		box, err = h.d.Fax.OwnBox(r.Context(), own.ID)
	}
	if p, ok := fax.AsProblem(err); ok {
		routeutil.Fail(w, r, p.Status, "api_errors."+p.Code, p.Code)
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "own fax box", err)
		return
	}
	person, x, _, ok := h.actor(w, r, "", []engine.CallSnapshot{call})
	if !ok {
		return
	}
	if err := h.d.PBX.TakeAsFax(r.Context(), call.ID, idText(x.ID), box, engine.As(person)); err != nil {
		controlFailed(w, r, err)
		return
	}
	dept, _ := routeutil.ParseID(call.DepartmentID)
	routeutil.AuditAfter(r, h.d, "call.taken_as_fax", call.ID, func(tx *store.Tx) error {
		return audit(r, tx, auditlog.Entry{Action: "call.taken_as_fax", TargetType: "call", TargetID: call.ID, DepartmentID: dept,
			Details: map[string]any{"extension": x.Number, "fax_box": box.ID}})
	})
	kit.OK(w, r, nil)
}
