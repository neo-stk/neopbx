package provisioning

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	link "github.com/neodeskapp/neopbx/neopbx-server/pbx"
	prov "github.com/neodeskapp/neopbx/neopbx-server/provisioning"
)

// A DECT base is one phone with several handsets (docs/provisioning.md,
// "DECT bases"). Handset 1 uses the base's own device; every further
// handset gets its own device, so it rings for its own extension. The
// rules:
//
//   - a handset's device is in the base's department, of a kind a phone
//     may use, and on no other phone or handset;
//   - putting a device on a handset puts its SIP password into the base's
//     files, so a browser session steps up first (#579);
//   - a handset that gets another device in place of its old one gives the
//     base a new URL, as a phone that moves to another device does.

// handsetView is a handset as the API answers it.
type handsetView struct {
	Slot            int    `json:"slot"`
	DeviceID        string `json:"device_id"`
	DeviceName      string `json:"device_name"`
	ExtensionNumber string `json:"extension_number"`
	ExtensionName   string `json:"extension_name"`
}

// A handset whose device left the base's department (its extension
// moved) rings for nobody, and the base's admins see nothing of the
// other department through it: only its slot, so they can give it an
// extension again or remove it.
func handsetViews(ph prov.Phone) []handsetView {
	out := []handsetView{}
	for _, h := range ph.Handsets {
		if h.DepartmentID != ph.DepartmentID {
			out = append(out, handsetView{Slot: h.Slot})
			continue
		}
		out = append(out, handsetView{Slot: h.Slot, DeviceID: h.DeviceID, DeviceName: h.DeviceName,
			ExtensionNumber: h.ExtensionNumber, ExtensionName: h.ExtensionName})
	}
	return out
}

// handsetInput is the body of PUT /api/phones/{id}/handsets/{slot}: an
// existing device, or a new desk phone device on an extension.
type handsetInput struct {
	DeviceID  *string         `json:"device_id"`
	NewDevice *newDeviceInput `json:"new_device"`
}

// handsetSlot reads the slot of the path: a handset past the first of a
// DECT model.
func (h *handlers) handsetSlot(w http.ResponseWriter, r *http.Request, ph prov.Phone) (int, bool) {
	m := h.svc.Catalog.Model(ph.Model)
	slot, err := strconv.Atoi(r.PathValue("slot"))
	if err != nil || m == nil || slot < 2 || slot > m.DECTHandsets || strconv.Itoa(slot) != r.PathValue("slot") {
		fail(w, r, http.StatusNotFound, "api_errors.phone_handset_not_found", "handset_not_found", nil)
		return 0, false
	}
	return slot, true
}

func (h *handlers) setHandset(w http.ResponseWriter, r *http.Request) {
	ph, ok := h.phone(w, r, "device.edit")
	if !ok {
		return
	}
	// A form loaded before another change is refused (If-Match, #1383)
	if !routeutil.Unchanged(w, r, httpx.TimeOf(ph.UpdatedAt)) {
		return
	}
	slot, ok := h.handsetSlot(w, r, ph)
	if !ok {
		return
	}
	var in handsetInput
	if !kit.Bind(w, r, &in) {
		return
	}
	if (in.DeviceID == nil || *in.DeviceID == "") == (in.NewDevice == nil) {
		fail(w, r, http.StatusBadRequest, "api_errors.phone_device_choice", "device_choice", nil)
		return
	}
	if ph.DepartmentID == 0 {
		// A base without a device belongs to no department: its handsets
		// would have no department to share
		fail(w, r, http.StatusConflict, "api_errors.phone_not_ready", "phone_not_ready", nil)
		return
	}
	var ext calling.Extension
	if in.NewDevice != nil {
		if ext, ok = h.newDeviceExtension(w, r, *in.NewDevice); !ok {
			return
		}
		if ext.DepartmentID != ph.DepartmentID {
			fail(w, r, http.StatusBadRequest, "api_errors.phone_handset_department", "handset_department", nil)
			return
		}
	} else if !h.handsetDevice(w, r, ph, *in.DeviceID) {
		return
	}
	if !h.steppedUp(w, r) || !h.countLine(w, r, ph) {
		return
	}
	before := ph
	var newDevice int64
	var err error
	if in.NewDevice != nil {
		name := strings.TrimSpace(in.NewDevice.Name)
		if name == "" {
			name = "Handset " + strconv.Itoa(slot)
		}
		if newDevice, err = h.makeDevice(r, ext, name); err != nil {
			routeutil.Internal(w, r, "new device", err)
			return
		}
		id := strconv.FormatInt(newDevice, 10)
		in.DeviceID = &id
	}
	replaced := ""
	ph.Handsets = slices.DeleteFunc(slices.Clone(ph.Handsets), func(x prov.Handset) bool {
		if x.Slot == slot {
			replaced = x.DeviceID
			return true
		}
		return false
	})
	ph.Handsets = append(ph.Handsets, prov.Handset{Slot: slot, DeviceID: *in.DeviceID})
	slices.SortFunc(ph.Handsets, func(a, b prov.Handset) int { return a.Slot - b.Slot })
	if replaced != "" && replaced != *in.DeviceID {
		// The old URL may be known to whoever had the slot before
		ph.TokenGeneration++
	}
	ph.UpdatedAt = h.now().UTC()
	err = h.svc.CheckPhone(ph)
	if err == nil {
		err = h.changeAssignment(r, before, &ph, newDevice != 0)
	}
	if err != nil {
		// The device was made for this handset only (#469)
		if newDevice != 0 {
			h.dropDevice(r, ext, newDevice)
		}
		engineError(w, r, "set handset", err)
		return
	}
	updated, err := h.svc.Store.Phone(r.Context(), ph.ID)
	if err != nil {
		routeutil.Internal(w, r, "phone", err)
		return
	}
	h.logins.Added(r, *in.DeviceID)
	told, code := h.tellBase(r, updated)
	h.audit(r, "phone.handset_set", told, map[string]any{"slot": slot, "device_id": *in.DeviceID,
		"device_id_before": replaced, "url_rotated": updated.TokenGeneration != before.TokenGeneration, "resync": resyncResult(code)})
	v := h.viewOf(told)
	v.ResyncError = code
	kit.OK(w, r, v)
}

// tellBase sends the base the check-sync NOTIFY after a handset change, as
// POST /api/phones/{id}/resync does, so a removed or replaced handset's
// login stops working on the base at once (#1120). When the base cannot be
// told, the change stands and the base takes it at its next fetch; the
// code says why.
func (h *handlers) tellBase(r *http.Request, ph prov.Phone) (prov.Phone, *string) {
	res, err := h.svc.ResyncPhone(r.Context(), ph, false)
	if err != nil {
		code := "resync_failed"
		switch {
		case errors.Is(err, prov.ErrNoNotifier):
			code = "asterisk_off"
		case errors.Is(err, link.ErrNoContact):
			code = "phone_unreachable"
		case errors.Is(err, link.ErrNotRunning):
			code = "asterisk_not_running"
		default:
			logging.Logf("provisioning", "WARN: phone %s: resync_failed", ph.ID)
		}
		return ph, &code
	}
	ph.WindowUntil, ph.WindowAddress = res.WindowUntil, res.WindowAddress
	return ph, nil
}

type assignmentStore interface {
	ChangePhone(context.Context, prov.Phone, bool, func(*store.Tx) error) error
}

type releasedLogin struct {
	deviceID string
	slot     int
	reason   string
}

func releasedLogins(before prov.Phone, after *prov.Phone) []releasedLogin {
	kept := make(map[string]bool)
	if after != nil {
		kept[after.DeviceID] = true
		for _, handset := range after.Handsets {
			kept[handset.DeviceID] = true
		}
	}
	var released []releasedLogin
	if before.DeviceID != "" && !kept[before.DeviceID] {
		released = append(released, releasedLogin{deviceID: before.DeviceID, reason: "phone_device_changed"})
	}
	for _, handset := range before.Handsets {
		if !kept[handset.DeviceID] {
			released = append(released, releasedLogin{deviceID: handset.DeviceID, slot: handset.Slot, reason: "handset_left"})
		}
	}
	if after == nil {
		for index := range released {
			released[index].reason = "phone_deleted"
		}
	}
	return released
}

func (h *handlers) retireLogin(r *http.Request, tx *store.Tx, phoneID string, login releasedLogin) error {
	ctx := r.Context()
	id, err := strconv.ParseInt(login.deviceID, 10, 64)
	if err != nil || h.d.Calling == nil {
		return errors.New("cannot change the device password")
	}
	if _, err := h.d.Calling.RegeneratePassword(ctx, tx, id); err != nil {
		if errors.Is(err, calling.ErrDeviceNotFound) {
			return nil
		}
		return errors.New("device password change failed")
	}
	device, err := calling.GetDevice(ctx, tx, id)
	if err != nil {
		return errors.New("device department not confirmed")
	}
	details := map[string]any{"reason": login.reason, "phone_id": phoneID}
	if login.slot != 0 {
		details["slot"] = login.slot
	}
	return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "device.password_regenerated", TargetType: "device",
		TargetID: login.deviceID, DepartmentID: device.DepartmentID, Details: details})
}

func (h *handlers) changeAssignment(r *http.Request, before prov.Phone, after *prov.Phone, newDevice bool) error {
	ctx := r.Context()
	phones, ok := h.svc.Store.(assignmentStore)
	if !ok {
		memory, ok := h.svc.Store.(interface {
			DeletePhoneVersion(context.Context, prov.Phone) error
		})
		if !ok {
			return errors.New("phone store cannot change assignments")
		}
		if after == nil {
			return memory.DeletePhoneVersion(ctx, before)
		}
		return h.svc.Store.UpdatePhone(ctx, *after)
	}
	write := before
	if after != nil {
		write = *after
	}
	released := releasedLogins(before, after)
	err := phones.ChangePhone(ctx, write, after == nil, func(tx *store.Tx) error {
		for _, login := range released {
			if err := h.retireLogin(r, tx, before.ID, login); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil && (newDevice || len(released) > 0) {
		h.d.Calling.Changed()
	}
	return err
}

func resyncResult(code *string) string {
	if code == nil {
		return "sent"
	}
	return *code
}

// handsetDevice checks an existing device for a handset: it exists, the
// permission reaches it, it is of a phone's kind and in the base's
// department.
func (h *handlers) handsetDevice(w http.ResponseWriter, r *http.Request, ph prov.Phone, id string) bool {
	dev, err := h.svc.Store.Device(r.Context(), id)
	if err != nil && !errors.Is(err, prov.ErrNotFound) {
		routeutil.Internal(w, r, "device", err)
		return false
	}
	if err != nil || !authn.Grants(r).HasIn("device.edit", dev.DepartmentID) {
		fail(w, r, http.StatusBadRequest, "api_errors.phone_device_not_found", "device_not_found", nil)
		return false
	}
	if dev.Kind != "" && !phoneKinds[dev.Kind] {
		fail(w, r, http.StatusBadRequest, "api_errors.phone_device_kind", "device_kind", nil)
		return false
	}
	if dev.DepartmentID != ph.DepartmentID {
		fail(w, r, http.StatusBadRequest, "api_errors.phone_handset_department", "handset_department", nil)
		return false
	}
	return true
}

func (h *handlers) removeHandset(w http.ResponseWriter, r *http.Request) {
	ph, ok := h.phone(w, r, "device.edit")
	if !ok {
		return
	}
	// A form loaded before another change is refused (If-Match, #1383)
	if !routeutil.Unchanged(w, r, httpx.TimeOf(ph.UpdatedAt)) {
		return
	}
	slot, ok := h.handsetSlot(w, r, ph)
	if !ok {
		return
	}
	before := ph
	removed := ""
	ph.Handsets = slices.DeleteFunc(slices.Clone(ph.Handsets), func(x prov.Handset) bool {
		if x.Slot == slot {
			removed = x.DeviceID
			return true
		}
		return false
	})
	if removed == "" {
		fail(w, r, http.StatusNotFound, "api_errors.phone_handset_not_found", "handset_not_found", nil)
		return
	}
	ph.UpdatedAt = h.now().UTC()
	if err := h.changeAssignment(r, before, &ph, false); err != nil {
		engineError(w, r, "remove handset", err)
		return
	}
	updated, err := h.svc.Store.Phone(r.Context(), ph.ID)
	if err != nil {
		routeutil.Internal(w, r, "phone", err)
		return
	}
	told, code := h.tellBase(r, updated)
	h.audit(r, "phone.handset_removed", told, map[string]any{"slot": slot, "device_id": removed, "resync": resyncResult(code)})
	v := h.viewOf(told)
	v.ResyncError = code
	kit.OK(w, r, v)
}

// tellPhones sends each phone the check-sync NOTIFY, for a change made
// outside the phone routes (kit.Deps.TellPhones): an extension move that
// took handsets off a base (#1382). A phone that cannot be told takes the
// change at its next own fetch.
func (h *handlers) tellPhones(r *http.Request, phones []calling.MovedPhone) {
	for _, phone := range phones {
		ph, err := h.svc.Store.Phone(r.Context(), phone.ID)
		if err != nil || ph.DeviceID != phone.DeviceID || !ph.Version.Equal(phone.Version) {
			logging.Logf("provisioning", "WARN: phone %s: resync skipped, assignment not confirmed", phone.ID)
			continue
		}
		told, code := h.tellBase(r, ph)
		h.audit(r, "phone.handset_removed", told, map[string]any{"reason": "extension_moved", "resync": resyncResult(code)})
	}
}
