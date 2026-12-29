package callfeatures

import (
	"net/http"
	"slices"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/conferences"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
)

func (h *handlers) registerConferences() {
	d := h.d
	d.Router.Get("/api/conference-rooms", h.listRooms, d.RequirePermission("conference.view"))
	d.Router.Post("/api/conference-rooms", h.createRoom, d.RequirePermission("conference.edit"))
	d.Router.Get("/api/conference-rooms/settings", h.getConferenceSettings, d.RequirePermission("conference.view"))
	d.Router.Patch("/api/conference-rooms/settings", h.setConferenceSettings, d.RequirePermission("server.config"), h.a.StepUpForSessions)
	d.Router.Get("/api/conference-rooms/{id}", h.getRoom, d.RequirePermission("conference.view"))
	d.Router.Patch("/api/conference-rooms/{id}", h.updateRoom, d.RequirePermission("conference.edit"))
	d.Router.Delete("/api/conference-rooms/{id}", h.deleteRoom, d.RequirePermission("conference.edit"))
	d.Router.Get("/api/me/conference-rooms", h.myRooms, d.RequireAuth)
	// A room's moderators (its moderator extensions) control it without the
	// permission, so these routes check it themselves.
	d.Router.Get("/api/conference-rooms/{id}/participants", h.participants, d.RequireAuth)
	d.Router.Post("/api/conference-rooms/{id}/participants", h.invite, d.RequireAuth, routeutil.NoCallsAs)
	d.Router.Patch("/api/conference-rooms/{id}/participants/{call_id}", h.muteOne, d.RequireAuth)
	d.Router.Delete("/api/conference-rooms/{id}/participants/{call_id}", h.kick, d.RequireAuth)
	d.Router.Post("/api/conference-rooms/{id}/lock", h.lockRoom, d.RequireAuth)
	d.Router.Post("/api/conference-rooms/{id}/mute", h.muteAll, d.RequireAuth)
	d.Router.Post("/api/conference-rooms/{id}/end", h.endRoom, d.RequireAuth)
	d.Router.Post("/api/conference-rooms/{id}/recording", h.recordRoom, d.RequireAuth)
}

// Participant is a person in a room as the API answers it.
type Participant struct {
	CallID      string     `json:"call_id"`
	Name        string     `json:"name"`
	Number      string     `json:"number"`
	ExtensionID string     `json:"extension_id"`
	Extension   string     `json:"extension"`
	Role        string     `json:"role"`
	Muted       bool       `json:"muted"`
	Talking     bool       `json:"talking"`
	JoinedAt    httpx.Time `json:"joined_at"`
}

// Callee is a person called into the room who is not in it: they ring, did
// not come in, or left.
type Callee struct {
	CallID      string `json:"call_id"`
	Name        string `json:"name"`
	Number      string `json:"number"`
	ExtensionID string `json:"extension_id"`
	Role        string `json:"role"`
	State       string `json:"state"`
}

// LiveRecording says how the room is recorded now and what a moderator can
// do about it.
type LiveRecording struct {
	Recording  bool `json:"recording"`
	Announcing bool `json:"announcing"`
	MayStart   bool `json:"may_start"`
	MayStop    bool `json:"may_stop"`
	Halted     bool `json:"halted"`
	// LeftOut are the calls of the people in the room who are not recorded.
	LeftOut []string `json:"left_out"`
	// Cut says where and why the last recording that ended early ends.
	Cut *recording.CutView `json:"cut"`
}

func liveRecording(s engine.ConferenceRecording) LiveRecording {
	return LiveRecording{Recording: s.Recording, Announcing: s.Announcing, MayStart: s.MayStart, MayStop: s.MayStop, Halted: s.Halted,
		LeftOut: append([]string{}, s.LeftOut...),
		Cut:     recording.CutViewOf(recording.Cut{Reason: s.Cut.Reason, From: s.Cut.From, To: s.Cut.To, LeftOut: s.Cut.LeftOut})}
}

// Live is a room's people now.
type Live struct {
	RoomID       string        `json:"room_id"`
	Locked       bool          `json:"locked"`
	StartedAt    *httpx.Time   `json:"started_at"`
	Participants []Participant `json:"participants"`
	Calling      []Callee      `json:"calling"`
	Recording    LiveRecording `json:"recording"`
	// CanModerate says whether the person asking may control the room.
	CanModerate bool `json:"can_moderate"`
}

func liveView(s engine.ConferenceState) Live {
	out := Live{RoomID: s.RoomID, Locked: s.Locked, Participants: []Participant{}, Calling: []Callee{}, Recording: liveRecording(s.Recording)}
	for _, c := range s.Calling {
		out.Calling = append(out.Calling, Callee{CallID: c.CallID, Name: c.Party.Name, Number: c.Party.Number, ExtensionID: c.Party.ExtensionID,
			Role: string(c.Role), State: string(c.State)})
	}
	if !s.StartedAt.IsZero() {
		t := httpx.TimeOf(s.StartedAt)
		out.StartedAt = &t
	}
	for _, m := range s.Members {
		number := m.Party.Number
		if m.Party.Extension != "" {
			number = m.Party.Extension
		}
		out.Participants = append(out.Participants, Participant{CallID: m.CallID, Name: m.Party.Name, Number: number,
			ExtensionID: m.Party.ExtensionID, Extension: m.Party.Extension, Role: string(m.Role), Muted: m.Muted,
			Talking: m.Talking, JoinedAt: httpx.TimeOf(m.JoinedAt)})
	}
	return out
}

// withLive fills in how many people are in each room and whether it is
// locked.
func (h *handlers) withLive(r *http.Request, rooms []conferences.Room) {
	eng := h.engineOf()
	if eng == nil {
		return
	}
	live, err := eng.Conferences(r.Context())
	if err != nil {
		return
	}
	for i := range rooms {
		for _, s := range live {
			if s.RoomID == rooms[i].ID {
				rooms[i].Participants, rooms[i].Locked = len(s.Members), s.Locked
			}
		}
	}
}

func (h *handlers) listRooms(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	items, total, err := conferences.List(r.Context(), h.d.Store, authn.Grants(r).Scope("conference.view"), limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	h.withLive(r, items)
	kit.OK(w, r, page(items, total, limit, offset))
}

// myRoom is a room the signed-in person moderates: what an app needs to
// offer it. It names no PIN, no one else and none of the room's settings.
type myRoom struct {
	ID           string      `json:"id"`
	Number       string      `json:"number"`
	Name         string      `json:"name"`
	OpensAt      *httpx.Time `json:"opens_at"`
	ClosesAt     *httpx.Time `json:"closes_at"`
	Participants int         `json:"participants"`
	Locked       bool        `json:"locked"`
}

// myRooms lists the rooms the signed-in person's extension moderates,
// which they join without a PIN. It needs no permission beyond an
// extension (#940).
func (h *handlers) myRooms(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	_, x, _, ok := h.actor(w, r, "")
	if !ok {
		return
	}
	rooms, total, err := conferences.Moderated(r.Context(), h.d.Store, x.ID, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list own", err)
		return
	}
	h.withLive(r, rooms)
	items := make([]myRoom, 0, len(rooms))
	for _, c := range rooms {
		items = append(items, myRoom{ID: c.ID, Number: c.Number, Name: c.Name, OpensAt: c.OpensAt, ClosesAt: c.ClosesAt,
			Participants: c.Participants, Locked: c.Locked})
	}
	kit.OK(w, r, page(items, total, limit, offset))
}

// room reads a room the person may see: with conference.view or
// conference.edit in its department, or as one of its moderators.
func (h *handlers) room(w http.ResponseWriter, r *http.Request) (conferences.Room, bool) {
	id, ok := pathID(w, r, "id", conferences.ErrRoomNotFound)
	if !ok {
		return conferences.Room{}, false
	}
	x, err := conferences.Get(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return x, false
	}
	g := authn.Grants(r)
	dept := parseID(x.DepartmentID)
	if !g.HasIn("conference.view", dept) && !g.HasIn("conference.edit", dept) && !h.isModerator(r, x) {
		fail(w, r, "", conferences.ErrRoomNotFound)
		return x, false
	}
	return x, true
}

// isModerator reports whether the person's own extension moderates the
// room.
func (h *handlers) isModerator(r *http.Request, x conferences.Room) bool {
	own, ok := h.ownExtension(r)
	return ok && slices.Contains(x.ModeratorExtensionIDs, idText(own.ID))
}

func (h *handlers) mayModerate(r *http.Request, x conferences.Room) bool {
	return authn.Grants(r).HasIn("conference.moderate", parseID(x.DepartmentID)) || h.isModerator(r, x)
}

func (h *handlers) getRoom(w http.ResponseWriter, r *http.Request) {
	x, ok := h.room(w, r)
	if !ok {
		return
	}
	list := []conferences.Room{x}
	h.withLive(r, list)
	kit.OK(w, r, list[0])
}

func (h *handlers) createRoom(w http.ResponseWriter, r *http.Request) {
	var in conferences.Input
	if !kit.Bind(w, r, &in) {
		return
	}
	x := conferences.NewRoom()
	if in.DepartmentID == nil || *in.DepartmentID == "" {
		dept, err := access.DefaultDepartment(r.Context(), h.d.Store)
		if err != nil {
			routeutil.Internal(w, r, "department", err)
			return
		}
		x.DepartmentID = idText(dept)
		in.DepartmentID = nil
	}
	pc, err := conferences.Apply(&x, in)
	if err != nil {
		fail(w, r, "", err)
		return
	}
	if !authn.Grants(r).HasIn("conference.edit", parseID(x.DepartmentID)) {
		routeutil.Forbidden(w, r, "conference.edit")
		return
	}
	if err := h.plan(r, nil, &x); err != nil {
		fail(w, r, "", err)
		return
	}
	var id int64
	if !h.write(w, r, "create", func(tx *store.Tx) error {
		var err error
		if id, err = h.rooms.Create(r.Context(), tx, x, pc); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "conference_room.created", TargetType: "conference_room", TargetID: idText(id),
			DepartmentID: parseID(x.DepartmentID), Details: map[string]any{"number": x.Number, "name": x.Name,
				"call_list": len(x.CallList), "participant_pin_set": in.ParticipantPIN != nil && *in.ParticipantPIN != "",
				"moderator_pin_set": in.ModeratorPIN != nil && *in.ModeratorPIN != ""}})
	}) {
		return
	}
	x, err = conferences.Get(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	kit.Created(w, r, x)
}

func (h *handlers) updateRoom(w http.ResponseWriter, r *http.Request) {
	x, ok := h.room(w, r)
	if !ok {
		return
	}
	if !reach(w, r, "conference.view", "conference.edit", parseID(x.DepartmentID), conferences.ErrRoomNotFound) {
		return
	}
	var in conferences.Input
	if !kit.Bind(w, r, &in) {
		return
	}
	before := x
	pc, err := conferences.Apply(&x, in)
	if err != nil {
		fail(w, r, "", err)
		return
	}
	if !authn.Grants(r).HasIn("conference.edit", parseID(x.DepartmentID)) {
		routeutil.Forbidden(w, r, "conference.edit")
		return
	}
	if err := h.plan(r, &before, &x); err != nil {
		fail(w, r, "", err)
		return
	}
	if !h.write(w, r, "update", func(tx *store.Tx) error {
		if err := h.rooms.Update(r.Context(), tx, x, pc); err != nil {
			return err
		}
		details := map[string]any{"number": x.Number, "number_before": before.Number, "name": x.Name}
		if in.CallList != nil {
			details["call_list"] = len(x.CallList)
		}
		if in.ParticipantPIN != nil {
			details["participant_pin_changed"] = true
		}
		if in.ModeratorPIN != nil {
			details["moderator_pin_changed"] = true
		}
		return audit(r, tx, auditlog.Entry{Action: "conference_room.updated", TargetType: "conference_room", TargetID: x.ID,
			DepartmentID: parseID(x.DepartmentID), Details: details})
	}) {
		return
	}
	x, err = conferences.Get(r.Context(), h.d.Store, parseID(x.ID))
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	list := []conferences.Room{x}
	h.withLive(r, list)
	kit.OK(w, r, list[0])
}

func (h *handlers) deleteRoom(w http.ResponseWriter, r *http.Request) {
	x, ok := h.room(w, r)
	if !ok {
		return
	}
	if !reach(w, r, "conference.view", "conference.edit", parseID(x.DepartmentID), conferences.ErrRoomNotFound) {
		return
	}
	var released calling.Released
	if !h.write(w, r, "delete", func(tx *store.Tx) error {
		var err error
		if released, err = h.rooms.Delete(r.Context(), tx, parseID(x.ID)); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "conference_room.deleted", TargetType: "conference_room", TargetID: x.ID,
			DepartmentID: parseID(x.DepartmentID), Details: map[string]any{"number": x.Number, "name": x.Name,
				"references_cleared": released.Cleared, "references_deleted": released.Deleted}})
	}) {
		return
	}
	if eng := h.engineOf(); eng != nil {
		_ = eng.ConferenceEnd(r.Context(), x.ID)
	}
	kit.OK(w, r, nil)
}

func (h *handlers) participants(w http.ResponseWriter, r *http.Request) {
	x, ok := h.room(w, r)
	if !ok {
		return
	}
	out := Live{RoomID: x.ID, Participants: []Participant{}, Calling: []Callee{}, Recording: LiveRecording{LeftOut: []string{}}}
	if eng := h.engineOf(); eng != nil {
		s, err := eng.Conference(r.Context(), x.ID)
		if err != nil {
			engineFailed(w, r, err)
			return
		}
		out = liveView(s)
		out.RoomID = x.ID
	}
	out.CanModerate = h.mayModerate(r, x)
	kit.OK(w, r, out)
}

// moderated reads the room for a moderator's request and the engine; it
// answers and reports false when either is missing.
func (h *handlers) moderated(w http.ResponseWriter, r *http.Request) (conferences.Room, *engine.Engine, bool) {
	x, ok := h.room(w, r)
	if !ok {
		return x, nil, false
	}
	if !h.mayModerate(r, x) {
		routeutil.Forbidden(w, r, "conference.moderate")
		return x, nil, false
	}
	eng := h.engineOf()
	if eng == nil {
		off(w, r)
		return x, nil, false
	}
	return x, eng, true
}

func (h *handlers) moderatorAudit(r *http.Request, x conferences.Room, action string, details map[string]any) {
	routeutil.AuditAfter(r, h.d, "conference "+action, x.ID, func(tx *store.Tx) error {
		e := auditlog.Entry{TargetType: "conference_room", TargetID: x.ID, DepartmentID: parseID(x.DepartmentID), Details: details}
		switch action {
		case "invited":
			e.Action = "conference.invited"
		case "muted":
			e.Action = "conference.participant_muted"
		case "removed":
			e.Action = "conference.participant_removed"
		case "locked":
			e.Action = "conference.locked"
		case "muted_all":
			e.Action = "conference.muted_all"
		case "ended":
			e.Action = "conference.ended"
		case "recording_started":
			e.Action = "conference.recording_started"
		case "recording_stopped":
			e.Action = "conference.recording_stopped"
		default:
			return nil
		}
		return audit(r, tx, e)
	})
}

func (h *handlers) invite(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ExtensionID string `json:"extension_id"`
		// Number is called instead, with the rights of the person's own
		// extension; Name is what the room shows for it.
		Number string `json:"number"`
		Name   string `json:"name"`
		Role   string `json:"role"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	x, eng, ok := h.moderated(w, r)
	if !ok {
		return
	}
	role := engine.ConferenceRole(in.Role)
	if role == "" {
		role = engine.ConferenceParticipant
	}
	if role != engine.ConferenceParticipant && role != engine.ConferenceModerator {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.conference_role_invalid", "conference_role_invalid")
		return
	}
	if in.Number != "" {
		h.inviteNumber(w, r, x, eng, in.Number, in.Name, role)
		return
	}
	ext, err := calling.GetExtension(r.Context(), h.d.Store, parseID(in.ExtensionID))
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	multi, err := access.MultiCompany(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	if multi && idText(ext.DepartmentID) != x.DepartmentID {
		fail(w, r, "", calling.ErrExtensionNotFound)
		return
	}
	id, err := eng.ConferenceInvite(r.Context(), x.ID, idText(ext.ID), role)
	if err != nil {
		engineFailed(w, r, err)
		return
	}
	h.moderatorAudit(r, x, "invited", map[string]any{"extension": ext.Number, "role": string(role), "call_id": id})
	kit.OK(w, r, map[string]string{"call_id": id})
}

// inviteNumber calls a number into the room as a call of the person who
// asks: their extension's outbound rules, caller ID and limits.
func (h *handlers) inviteNumber(w http.ResponseWriter, r *http.Request, x conferences.Room, eng *engine.Engine, number, name string, role engine.ConferenceRole) {
	number, name = strings.TrimSpace(number), strings.TrimSpace(name)
	own, ok := h.ownExtension(r)
	if !ok {
		if !routeutil.RefuseTokenNotForSelf(w, r) {
			fail(w, r, "", conferences.ErrCallOutExtension)
		}
		return
	}
	if len([]rune(name)) > 100 {
		fail(w, r, "", conferences.ErrCallListInvalid)
		return
	}
	if err := conferences.CheckNumber(r.Context(), h.d.Store, number, own.DepartmentID); err != nil {
		fail(w, r, "check number", err)
		return
	}
	if multi, err := access.MultiCompany(r.Context(), h.d.Store); err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	} else if multi && idText(own.DepartmentID) != x.DepartmentID {
		// A room of another company: neither its people nor numbers
		fail(w, r, "", conferences.ErrCallOutExtension)
		return
	}
	id, err := eng.ConferenceCallIn(r.Context(), x.ID, engine.ConferenceCall{Number: number, AsExtensionID: idText(own.ID), Name: name, Role: role})
	if err != nil {
		engineFailed(w, r, err)
		return
	}
	h.moderatorAudit(r, x, "invited", calling.AuditNumber(r.Context(), h.d.Store,
		map[string]any{"as_extension": own.Number, "role": string(role), "call_id": id}, number))
	kit.OK(w, r, map[string]string{"call_id": id})
}

// planner is who sets up a room's calls: the person and their extension.
func (h *handlers) planner(r *http.Request) conferences.Planner {
	p := conferences.Planner{}
	if who := authn.From(r); who != nil {
		p.AccountID, p.SignedInAs = who.Account.ID, who.Impersonator != nil
	}
	if own, ok := h.ownExtension(r); ok {
		p.ExtensionID = idText(own.ID)
	}
	return p
}

// plan makes the person responsible for the room's calls when they change
// who is called or when. In multi-company mode an extension of another
// company calls nobody for the room, as for inviteNumber.
func (h *handlers) plan(r *http.Request, before, x *conferences.Room) error {
	by := h.planner(r)
	if own, ok := h.ownExtension(r); ok && idText(own.DepartmentID) != x.DepartmentID {
		multi, err := access.MultiCompany(r.Context(), h.d.Store)
		if err != nil {
			return err
		}
		if multi {
			by.ExtensionID = ""
		}
	}
	return conferences.Plan(before, x, by)
}

func (h *handlers) getConferenceSettings(w http.ResponseWriter, r *http.Request) {
	s, err := conferences.GetSettings(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	kit.OK(w, r, s)
}

func (h *handlers) setConferenceSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		MaxParticipants   *int `json:"max_participants"`
		MaxScheduledCalls *int `json:"max_scheduled_calls_per_day"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	s, err := conferences.GetSettings(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	before := s
	if in.MaxParticipants != nil {
		s.MaxParticipants = *in.MaxParticipants
	}
	if in.MaxScheduledCalls != nil {
		s.MaxScheduledCalls = *in.MaxScheduledCalls
	}
	if !h.write(w, r, "save", func(tx *store.Tx) error {
		if err := h.rooms.SaveSettings(r.Context(), tx, s); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "conference.settings_updated", TargetType: "settings", TargetID: "conferences",
			Details: map[string]any{"max_participants": s.MaxParticipants, "max_participants_before": before.MaxParticipants,
				"max_scheduled_calls_per_day": s.MaxScheduledCalls, "max_scheduled_calls_per_day_before": before.MaxScheduledCalls}})
	}) {
		return
	}
	kit.OK(w, r, s)
}

// recordRoom starts or stops the recording of a room for a moderator, as
// the room's recording rule allows. Hearing the recording is another
// matter: that takes recording.view in the room's department.
func (h *handlers) recordRoom(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Action string `json:"action"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	if in.Action != recording.ActionStart && in.Action != recording.ActionStop {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.conference_recording_action", "conference_recording_action")
		return
	}
	x, eng, ok := h.moderated(w, r)
	if !ok {
		return
	}
	if h.d.Recording == nil {
		engineFailed(w, r, recording.ErrNotAllowed)
		return
	}
	p := h.planner(r)
	if err := h.d.Recording.ControlRoom(r.Context(), eng, x.ID, in.Action, p.ExtensionID, p.AccountID); err != nil {
		engineFailed(w, r, err)
		return
	}
	action := "recording_started"
	if in.Action == recording.ActionStop {
		action = "recording_stopped"
	}
	h.moderatorAudit(r, x, action, nil)
	h.answerLive(w, r, x)
}

func (h *handlers) muteOne(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Muted *bool `json:"muted"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	if in.Muted == nil {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.field_required", "field_required")
		return
	}
	x, eng, ok := h.moderated(w, r)
	if !ok {
		return
	}
	callID := r.PathValue("call_id")
	if err := eng.ConferenceMute(r.Context(), x.ID, callID, *in.Muted); err != nil {
		engineFailed(w, r, err)
		return
	}
	h.moderatorAudit(r, x, "muted", map[string]any{"call_id": callID, "muted": *in.Muted})
	h.answerLive(w, r, x)
}

func (h *handlers) kick(w http.ResponseWriter, r *http.Request) {
	x, eng, ok := h.moderated(w, r)
	if !ok {
		return
	}
	callID := r.PathValue("call_id")
	if err := eng.ConferenceKick(r.Context(), x.ID, callID); err != nil {
		engineFailed(w, r, err)
		return
	}
	h.moderatorAudit(r, x, "removed", map[string]any{"call_id": callID})
	h.answerLive(w, r, x)
}

func (h *handlers) lockRoom(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Locked *bool `json:"locked"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	if in.Locked == nil {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.field_required", "field_required")
		return
	}
	x, eng, ok := h.moderated(w, r)
	if !ok {
		return
	}
	if err := eng.ConferenceLock(r.Context(), x.ID, *in.Locked); err != nil {
		engineFailed(w, r, err)
		return
	}
	h.moderatorAudit(r, x, "locked", map[string]any{"locked": *in.Locked})
	h.answerLive(w, r, x)
}

func (h *handlers) muteAll(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Muted *bool `json:"muted"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	if in.Muted == nil {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.field_required", "field_required")
		return
	}
	x, eng, ok := h.moderated(w, r)
	if !ok {
		return
	}
	if err := eng.ConferenceMuteAll(r.Context(), x.ID, *in.Muted); err != nil {
		engineFailed(w, r, err)
		return
	}
	h.moderatorAudit(r, x, "muted_all", map[string]any{"muted": *in.Muted})
	h.answerLive(w, r, x)
}

func (h *handlers) endRoom(w http.ResponseWriter, r *http.Request) {
	x, eng, ok := h.moderated(w, r)
	if !ok {
		return
	}
	if err := eng.ConferenceEnd(r.Context(), x.ID); err != nil {
		engineFailed(w, r, err)
		return
	}
	h.moderatorAudit(r, x, "ended", nil)
	kit.OK(w, r, nil)
}

// answerLive answers the room's people after a moderator's change.
func (h *handlers) answerLive(w http.ResponseWriter, r *http.Request, x conferences.Room) {
	out := Live{RoomID: x.ID, Participants: []Participant{}, Calling: []Callee{}, Recording: LiveRecording{LeftOut: []string{}}, CanModerate: true}
	if eng := h.engineOf(); eng != nil {
		if s, err := eng.Conference(r.Context(), x.ID); err == nil {
			out = liveView(s)
			out.RoomID, out.CanModerate = x.ID, true
		}
	}
	kit.OK(w, r, out)
}
