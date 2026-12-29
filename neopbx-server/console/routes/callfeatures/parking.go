package callfeatures

import (
	"encoding/json"
	"net/http"
	"slices"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/music"
	"github.com/neodeskapp/neopbx/neopbx-server/parking"
)

func (h *handlers) registerParking() {
	d := h.d
	d.Router.Get("/api/park-slots", h.listSlots, d.RequirePermission("parking.view"))
	d.Router.Post("/api/park-slots", h.createSlot, d.RequirePermission("parking.edit"))
	d.Router.Get("/api/park-slots/{id}", h.getSlot, d.RequirePermission("parking.view"))
	d.Router.Patch("/api/park-slots/{id}", h.updateSlot, d.RequirePermission("parking.edit"))
	d.Router.Delete("/api/park-slots/{id}", h.deleteSlot, d.RequirePermission("parking.edit"))
	d.Router.Post("/api/park-slots/{id}/retrieve", h.retrieve, d.RequireAuth, routeutil.NoCallsAs)
	d.Router.Get("/api/parking/settings", h.getParkingSettings, d.RequirePermission("parking.view"))
	d.Router.Patch("/api/parking/settings", h.setParkingSettings, d.RequirePermission("server.config"), h.a.StepUpForSessions)
	d.Router.Post("/api/calls/{id}/park", h.park, d.RequireAuth)
	d.Router.Get("/api/me/parked", h.myParked, d.RequireAuth)
}

// myParkedCall is a parked call the signed-in person may take back, with
// the slot it waits on. Its parties carry no extension ids: the list
// reaches everyone with an extension, and Take back needs only the call
// and the slot.
type myParkedCall struct {
	CallID     string        `json:"call_id"`
	SlotID     string        `json:"slot_id"`
	SlotNumber string        `json:"slot_number"`
	SlotName   string        `json:"slot_name"`
	Party      myParkedParty `json:"party"`
	Parker     myParkedParty `json:"parker"`
	ParkedAt   httpx.Time    `json:"parked_at"`
	ReturnsAt  httpx.Time    `json:"returns_at"`
}

// myParkedParty is who waits or who parked, as the caller shows them.
type myParkedParty struct {
	Extension string `json:"extension"`
	Name      string `json:"name"`
	Number    string `json:"number"`
}

func myParked(pc engine.ParkedCall, s engine.ParkSlot) myParkedCall {
	party := func(p engine.Party) myParkedParty {
		return myParkedParty{Extension: p.Extension, Name: p.Name, Number: p.Number}
	}
	return myParkedCall{CallID: pc.CallID, SlotID: pc.SlotID, SlotNumber: s.Number, SlotName: s.Name,
		Party: party(pc.Party), Parker: party(pc.Parker), ParkedAt: httpx.TimeOf(pc.ParkedAt), ReturnsAt: httpx.TimeOf(pc.ReturnsAt)}
}

// myParked lists the calls parked now that the signed-in person's
// extension may take back (parking.Reaches, the rule of the retrieve
// route and code), oldest first: the web caller's Parked list. Needs no
// permission beyond an extension (decision of #932). Without Asterisk
// nothing can be parked, so the list is empty, not a refusal: the caller
// reads it on every page.
func (h *handlers) myParked(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	_, x, _, ok := h.actor(w, r, "")
	if !ok {
		return
	}
	eng := h.engineOf()
	if eng == nil {
		kit.OK(w, r, page([]myParkedCall{}, 0, limit, offset))
		return
	}
	multi, err := access.MultiCompany(r.Context(), h.d.Store)
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	slots, err := h.parking.ParkSlots(r.Context())
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	parked, err := eng.Parked(r.Context())
	if err != nil {
		engineFailed(w, r, err)
		return
	}
	all := []myParkedCall{}
	for _, s := range slots {
		if !parking.Reaches(multi, idText(x.DepartmentID), s.DepartmentID) {
			continue
		}
		for _, pc := range parked[s.ID] {
			all = append(all, myParked(pc, s))
		}
	}
	slices.SortStableFunc(all, func(a, b myParkedCall) int { return a.ParkedAt.Time.Compare(b.ParkedAt.Time) })
	items := []myParkedCall{}
	if offset < len(all) {
		items = all[offset:min(len(all), offset+limit)]
	}
	kit.OK(w, r, page(items, len(all), limit, offset))
}

// withCalls fills in the calls parked on the slots now.
func (h *handlers) withCalls(r *http.Request, slots []parking.Slot) {
	eng := h.engineOf()
	if eng == nil {
		return
	}
	parked, err := eng.Parked(r.Context())
	if err != nil {
		return
	}
	for i := range slots {
		for _, pc := range parked[slots[i].ID] {
			slots[i].Calls = append(slots[i].Calls, parkedView(pc))
		}
	}
}

func parkedView(pc engine.ParkedCall) parking.ParkedCall {
	party := func(p engine.Party) parking.Party {
		return parking.Party{ExtensionID: p.ExtensionID, Extension: p.Extension, Name: p.Name, Number: p.Number}
	}
	return parking.ParkedCall{CallID: pc.CallID, SlotID: pc.SlotID, Party: party(pc.Party), Parker: party(pc.Parker),
		ParkedAt: httpx.TimeOf(pc.ParkedAt), ReturnsAt: httpx.TimeOf(pc.ReturnsAt)}
}

func (h *handlers) listSlots(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	items, total, err := parking.List(r.Context(), h.d.Store, authn.Grants(r).Scope("parking.view"), limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	h.withCalls(r, items)
	kit.OK(w, r, page(items, total, limit, offset))
}

// slot reads a slot the view permission reaches.
func (h *handlers) slot(w http.ResponseWriter, r *http.Request) (parking.Slot, bool) {
	id, ok := pathID(w, r, "id", parking.ErrSlotNotFound)
	if !ok {
		return parking.Slot{}, false
	}
	x, err := parking.Get(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return x, false
	}
	if !authn.Grants(r).HasIn("parking.view", parseID(x.DepartmentID)) && !authn.Grants(r).HasIn("parking.edit", parseID(x.DepartmentID)) {
		fail(w, r, "", parking.ErrSlotNotFound)
		return x, false
	}
	return x, true
}

func (h *handlers) getSlot(w http.ResponseWriter, r *http.Request) {
	x, ok := h.slot(w, r)
	if !ok {
		return
	}
	list := []parking.Slot{x}
	h.withCalls(r, list)
	kit.OK(w, r, list[0])
}

type slotFields struct {
	DepartmentID      *string         `json:"department_id"`
	Number            *string         `json:"number"`
	Name              *string         `json:"name"`
	TimeoutSeconds    *int            `json:"timeout_seconds"`
	Capacity          *int            `json:"capacity"`
	MusicClass        *string         `json:"music_class"`
	ReturnDestination json.RawMessage `json:"return_destination"`
}

func (f slotFields) apply(x *parking.Slot) error {
	if f.DepartmentID != nil {
		x.DepartmentID = *f.DepartmentID
	}
	if f.Number != nil {
		x.Number = *f.Number
	}
	if f.Name != nil {
		x.Name = *f.Name
	}
	if f.TimeoutSeconds != nil {
		x.TimeoutSeconds = *f.TimeoutSeconds
	}
	if f.Capacity != nil {
		x.Capacity = *f.Capacity
	}
	if f.MusicClass != nil {
		x.MusicClass = *f.MusicClass
	}
	// Missing keeps the destination; null removes it.
	if len(f.ReturnDestination) > 0 {
		x.ReturnDestination = nil
		if string(f.ReturnDestination) != "null" {
			var d calling.Destination
			if err := json.Unmarshal(f.ReturnDestination, &d); err != nil || d.IsZero() {
				return calling.ErrDestinationInvalid
			}
			x.ReturnDestination = &d
		}
	}
	return nil
}

func (h *handlers) createSlot(w http.ResponseWriter, r *http.Request) {
	var in slotFields
	if !kit.Bind(w, r, &in) {
		return
	}
	x := parking.Slot{TimeoutSeconds: parking.DefaultTimeout, Capacity: 1}
	if in.DepartmentID == nil || *in.DepartmentID == "" {
		dept, err := access.DefaultDepartment(r.Context(), h.d.Store)
		if err != nil {
			routeutil.Internal(w, r, "department", err)
			return
		}
		x.DepartmentID = idText(dept)
		in.DepartmentID = nil
	}
	if err := in.apply(&x); err != nil {
		fail(w, r, "", err)
		return
	}
	if !authn.Grants(r).HasIn("parking.edit", parseID(x.DepartmentID)) {
		routeutil.Forbidden(w, r, "parking.edit")
		return
	}
	var id int64
	if !h.write(w, r, "create", func(tx *store.Tx) error {
		if err := music.CheckClass(r.Context(), h.d.Store, h.d.Media, tx, x.MusicClass); err != nil {
			return err
		}
		var err error
		if id, err = h.parking.Create(r.Context(), tx, x); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "park_slot.created", TargetType: "park_slot", TargetID: idText(id),
			DepartmentID: parseID(x.DepartmentID), Details: map[string]any{"number": x.Number, "name": x.Name}})
	}) {
		return
	}
	x, err := parking.Get(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	kit.Created(w, r, x)
}

func (h *handlers) updateSlot(w http.ResponseWriter, r *http.Request) {
	x, ok := h.slot(w, r)
	if !ok {
		return
	}
	if !reach(w, r, "parking.view", "parking.edit", parseID(x.DepartmentID), parking.ErrSlotNotFound) {
		return
	}
	var in slotFields
	if !kit.Bind(w, r, &in) {
		return
	}
	before := x
	if err := in.apply(&x); err != nil {
		fail(w, r, "", err)
		return
	}
	if !authn.Grants(r).HasIn("parking.edit", parseID(x.DepartmentID)) {
		routeutil.Forbidden(w, r, "parking.edit")
		return
	}
	if !h.write(w, r, "update", func(tx *store.Tx) error {
		if x.MusicClass != before.MusicClass {
			if err := music.CheckClass(r.Context(), h.d.Store, h.d.Media, tx, x.MusicClass); err != nil {
				return err
			}
		}
		if err := h.parking.Update(r.Context(), tx, x); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "park_slot.updated", TargetType: "park_slot", TargetID: x.ID,
			DepartmentID: parseID(x.DepartmentID), Details: map[string]any{"number": x.Number, "number_before": before.Number, "name": x.Name}})
	}) {
		return
	}
	h.getSlotByID(w, r, parseID(x.ID))
}

func (h *handlers) getSlotByID(w http.ResponseWriter, r *http.Request, id int64) {
	x, err := parking.Get(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	list := []parking.Slot{x}
	h.withCalls(r, list)
	kit.OK(w, r, list[0])
}

func (h *handlers) deleteSlot(w http.ResponseWriter, r *http.Request) {
	x, ok := h.slot(w, r)
	if !ok {
		return
	}
	if !reach(w, r, "parking.view", "parking.edit", parseID(x.DepartmentID), parking.ErrSlotNotFound) {
		return
	}
	if !h.write(w, r, "delete", func(tx *store.Tx) error {
		if err := h.parking.Delete(r.Context(), tx, parseID(x.ID)); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "park_slot.deleted", TargetType: "park_slot", TargetID: x.ID,
			DepartmentID: parseID(x.DepartmentID), Details: map[string]any{"number": x.Number, "name": x.Name}})
	}) {
		return
	}
	kit.OK(w, r, nil)
}

func (h *handlers) getParkingSettings(w http.ResponseWriter, r *http.Request) {
	s, err := parking.GetSettings(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	kit.OK(w, r, s)
}

func (h *handlers) setParkingSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ParkCode       *string `json:"park_code"`
		RetrieveCode   *string `json:"retrieve_code"`
		MaxParkedCalls *int    `json:"max_parked_calls"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	s, err := parking.GetSettings(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	before := s
	if in.ParkCode != nil {
		s.ParkCode = *in.ParkCode
	}
	if in.RetrieveCode != nil {
		s.RetrieveCode = *in.RetrieveCode
	}
	if in.MaxParkedCalls != nil {
		s.MaxParkedCalls = *in.MaxParkedCalls
	}
	if !h.write(w, r, "save", func(tx *store.Tx) error {
		if err := h.parking.SaveSettings(r.Context(), tx, s); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "parking.settings_updated", TargetType: "settings", TargetID: "parking",
			Details: map[string]any{"park_dial": s.ParkCode, "retrieve_dial": s.RetrieveCode, "max_parked_calls": s.MaxParkedCalls,
				"max_parked_calls_before": before.MaxParkedCalls}})
	}) {
		return
	}
	kit.OK(w, r, s)
}

// usableSlot reads a slot the extension may park on and retrieve from. In
// multi-company mode a slot of another company answers exactly like one
// that does not exist, so slot ids cannot be probed (decision P23).
func (h *handlers) usableSlot(w http.ResponseWriter, r *http.Request, id int64, x calling.Extension) (parking.Slot, bool) {
	s, err := parking.Get(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return parking.Slot{}, false
	}
	multi, err := access.MultiCompany(r.Context(), h.d.Store)
	if err != nil {
		fail(w, r, "read", err)
		return parking.Slot{}, false
	}
	if !parking.Reaches(multi, idText(x.DepartmentID), s.DepartmentID) {
		fail(w, r, "read", parking.ErrSlotNotFound)
		return parking.Slot{}, false
	}
	return s, true
}

// park parks the other party of a call of the person's own extension (or
// of another with call.control in its department and in the call's) on a
// slot, or the first free one.
func (h *handlers) park(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ExtensionID string `json:"extension_id"`
		SlotID      string `json:"slot_id"`
	}
	if !kit.BindOptional(w, r, &in) {
		return
	}
	eng := h.engineOf()
	if eng == nil {
		off(w, r)
		return
	}
	callID := r.PathValue("id")
	calls, err := h.d.PBX.Calls(r.Context())
	if err != nil {
		engineFailed(w, r, err)
		return
	}
	calls = slices.DeleteFunc(calls, func(c engine.CallSnapshot) bool { return c.ID != callID })
	person, x, own, ok := h.actor(w, r, in.ExtensionID, calls...)
	if !ok {
		return
	}
	if in.SlotID != "" {
		s, ok := h.usableSlot(w, r, parseID(in.SlotID), x)
		if !ok {
			return
		}
		in.SlotID = s.ID
	}
	var opts []engine.ControlOption
	if own {
		opts = append(opts, engine.As(person))
	} else {
		if !h.mayControlCall(w, r, calls, person) {
			return
		}
		opts = append(opts, engine.ForAnother())
	}
	pc, err := eng.Park(r.Context(), callID, idText(x.ID), in.SlotID, opts...)
	if err != nil {
		engineFailed(w, r, err)
		return
	}
	routeutil.AuditAfter(r, h.d, "call.parked", callID, func(tx *store.Tx) error {
		return audit(r, tx, auditlog.Entry{Action: "call.parked", TargetType: "call", TargetID: callID, DepartmentID: x.DepartmentID,
			Details: map[string]any{"extension": x.Number, "slot_id": pc.SlotID}})
	})
	kit.OK(w, r, parkedView(pc))
}

// mayControlCall checks that the person may act on someone else's part of a
// live call: a call they cannot see answers 404, one without call.control
// in its department 403.
func (h *handlers) mayControlCall(w http.ResponseWriter, r *http.Request, calls []engine.CallSnapshot, person engine.Person) bool {
	g := authn.Grants(r)
	for _, c := range calls {
		dept := parseID(c.DepartmentID)
		if !g.HasIn("call.view", dept) && c.PartOf(person) == "" {
			break
		}
		if !g.HasIn("call.control", dept) {
			routeutil.Forbidden(w, r, "call.control")
			return false
		}
		return true
	}
	engineFailed(w, r, engine.ErrCallNotFound)
	return false
}

// retrieve rings the person's extension (or another with call.control)
// with a call parked on the slot: the one named, or the one that waited
// longest.
func (h *handlers) retrieve(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ExtensionID string `json:"extension_id"`
		CallID      string `json:"call_id"`
	}
	if !kit.BindOptional(w, r, &in) {
		return
	}
	id, ok := pathID(w, r, "id", parking.ErrSlotNotFound)
	if !ok {
		return
	}
	eng := h.engineOf()
	if eng == nil {
		off(w, r)
		return
	}
	_, x, _, ok := h.actor(w, r, in.ExtensionID)
	if !ok {
		return
	}
	slot, ok := h.usableSlot(w, r, id, x)
	if !ok {
		return
	}
	parked, err := eng.Parked(r.Context())
	if err != nil {
		engineFailed(w, r, err)
		return
	}
	callID := in.CallID
	found := false
	for _, pc := range parked[slot.ID] {
		if callID == "" || pc.CallID == callID {
			callID, found = pc.CallID, true
			break
		}
	}
	if !found {
		engineFailed(w, r, engine.ErrNotParked)
		return
	}
	if err := eng.RetrieveParked(r.Context(), idText(x.ID), callID); err != nil {
		engineFailed(w, r, err)
		return
	}
	routeutil.AuditAfter(r, h.d, "call.retrieved", callID, func(tx *store.Tx) error {
		return audit(r, tx, auditlog.Entry{Action: "call.retrieved", TargetType: "call", TargetID: callID, DepartmentID: x.DepartmentID,
			Details: map[string]any{"extension": x.Number, "slot_id": slot.ID}})
	})
	kit.OK(w, r, map[string]string{"call_id": callID})
}
