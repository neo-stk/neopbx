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
	"github.com/neodeskapp/neopbx/neopbx-server/ringgroups"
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
	// IPUI is the handset's DECT hardware ID on a base that takes handsets
	// in by it, "" for none.
	IPUI string `json:"ipui,omitempty"`
}

// A handset whose device left the base's department (its extension
// moved) rings for nobody, and the base's admins see nothing of the
// other department through it: only its slot, so they can give it an
// extension again or remove it.
func handsetViews(ph prov.Phone) []handsetView {
	out := []handsetView{}
	for _, h := range ph.Handsets {
		if h.DepartmentID != ph.DepartmentID {
			out = append(out, handsetView{Slot: h.Slot, IPUI: h.IPUI})
			continue
		}
		out = append(out, handsetView{Slot: h.Slot, DeviceID: h.DeviceID, DeviceName: h.DeviceName,
			ExtensionNumber: h.ExtensionNumber, ExtensionName: h.ExtensionName, IPUI: h.IPUI})
	}
	return out
}

// handsetInput is the body of PUT /api/phones/{id}/handsets/{slot}: an
// existing device, or a new desk phone device on an extension, and on a
// base that takes handsets in by it the handset's IPUI. The IPUI alone
// changes it and keeps the device, also for handset 1.
type handsetInput struct {
	IPUI      *string         `json:"ipui"`
	DeviceID  *string         `json:"device_id"`
	NewDevice *newDeviceInput `json:"new_device"`
}

// handsetSlot reads the slot of the path: a handset past the first of a
// DECT model.
func (h *handlers) handsetSlot(w http.ResponseWriter, r *http.Request, ph prov.Phone, first int) (int, bool) {
	m := h.svc.Catalog.Model(ph.Model)
	slot, err := strconv.Atoi(r.PathValue("slot"))
	if err != nil || m == nil || slot < first || slot > m.DECTHandsets || strconv.Itoa(slot) != r.PathValue("slot") {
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
	slot, ok := h.handsetSlot(w, r, ph, 1)
	if !ok {
		return
	}
	var in handsetInput
	if !kit.Bind(w, r, &in) {
		return
	}
	if in.IPUI != nil {
		// As printed on the handset's label, with or without spaces
		id := strings.ToUpper(strings.Join(strings.Fields(*in.IPUI), ""))
		in.IPUI = &id
		if in.DeviceID == nil && in.NewDevice == nil {
			h.setIPUI(w, r, ph, slot, id)
			return
		}
	}
	if slot == 1 {
		// Handset 1 rings for the base's own device
		fail(w, r, http.StatusNotFound, "api_errors.phone_handset_not_found", "handset_not_found", nil)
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
	replaced, ipui := "", ""
	ph.Handsets = slices.DeleteFunc(slices.Clone(ph.Handsets), func(x prov.Handset) bool {
		if x.Slot == slot {
			replaced, ipui = x.DeviceID, x.IPUI
			return true
		}
		return false
	})
	details := map[string]any{"slot": slot, "device_id_before": replaced}
	if in.IPUI != nil && *in.IPUI != ipui {
		details["ipui_before"], details["ipui"] = ipui, *in.IPUI
		ipui = *in.IPUI
	}
	var deviceID string
	assign := func(id string) error {
		deviceID = id
		ph.Handsets = append(ph.Handsets, prov.Handset{Slot: slot, DeviceID: id, IPUI: ipui})
		slices.SortFunc(ph.Handsets, func(left, right prov.Handset) int { return left.Slot - right.Slot })
		if replaced != "" && replaced != id {
			ph.TokenGeneration++
		}
		ph.UpdatedAt = h.now().UTC()
		details["device_id"] = id
		details["url_rotated"] = ph.TokenGeneration != before.TokenGeneration
		return h.svc.CheckPhone(ph)
	}
	var create func(*store.Tx) error
	if in.NewDevice != nil {
		name := strings.TrimSpace(in.NewDevice.Name)
		if name == "" {
			name = "Handset " + strconv.Itoa(slot)
		}
		// A handset registers the way its base does
		transport, err := h.baseTransport(r, ph)
		if err != nil {
			engineError(w, r, "set handset", err)
			return
		}
		create = func(tx *store.Tx) error {
			id, err := h.makeDeviceInTx(r, tx, ext, name, transport)
			if err != nil {
				return err
			}
			return assign(strconv.FormatInt(id, 10))
		}
	} else if err := assign(*in.DeviceID); err != nil {
		engineError(w, r, "set handset", err)
		return
	}
	if err := h.changeAssignment(r, before, &ph, "phone.handset_set", details, create); err != nil {
		engineError(w, r, "set handset", err)
		return
	}
	updated, err := h.svc.Store.Phone(r.Context(), ph.ID)
	if err != nil {
		routeutil.Internal(w, r, "phone", err)
		return
	}
	h.logins.Added(r, deviceID)
	h.answerHandsetChange(w, r, updated, slot)
}

// setIPUI changes a handset's IPUI and keeps its device. The base's file
// gets no other login by it, so a browser session needs no step-up.
func (h *handlers) setIPUI(w http.ResponseWriter, r *http.Request, ph prov.Phone, slot int, ipui string) {
	before := ph
	was, device := ph.IPUI, ph.DeviceID
	if slot == 1 {
		ph.IPUI = ipui
	} else {
		ph.Handsets = slices.Clone(ph.Handsets)
		i := slices.IndexFunc(ph.Handsets, func(x prov.Handset) bool { return x.Slot == slot })
		if i < 0 {
			fail(w, r, http.StatusNotFound, "api_errors.phone_handset_not_found", "handset_not_found", nil)
			return
		}
		was, device = ph.Handsets[i].IPUI, ph.Handsets[i].DeviceID
		ph.Handsets[i].IPUI = ipui
	}
	if was == ipui {
		kit.OK(w, r, h.viewOf(r, ph))
		return
	}
	// Another handset calls as the slot's extension from now on
	if ipui != "" && !h.mayHandOut(w, r, device) {
		return
	}
	if err := h.svc.CheckPhone(ph); err != nil {
		engineError(w, r, "handset ipui", err)
		return
	}
	ph.UpdatedAt = h.now().UTC()
	if err := h.changeAssignment(r, before, &ph, "phone.handset_set", map[string]any{"slot": slot, "ipui_before": was, "ipui": ipui}, nil); err != nil {
		engineError(w, r, "handset ipui", err)
		return
	}
	updated, err := h.svc.Store.Phone(r.Context(), ph.ID)
	if err != nil {
		routeutil.Internal(w, r, "phone", err)
		return
	}
	h.answerHandsetChange(w, r, updated, slot)
}

func (h *handlers) answerHandsetChange(w http.ResponseWriter, r *http.Request, updated prov.Phone, slot int) {
	told, code := h.tellBase(r, updated)
	h.audit(r, "phone.handset_resync", told, map[string]any{"slot": slot, "resync": resyncResult(code)})
	v := h.viewOf(r, told)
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
		return ph, untold(ph, err)
	}
	ph.WindowUntil, ph.WindowAddress = res.WindowUntil, res.WindowAddress
	return ph, nil
}

// untold is the resync_error of a phone that could not be told, nil
// without an error.
func untold(ph prov.Phone, err error) *string {
	if err == nil {
		return nil
	}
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
	return &code
}

type assignmentStore interface {
	ChangePhoneInTx(context.Context, *store.Tx, prov.Phone, bool) error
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

func (h *handlers) changeAssignment(r *http.Request, before prov.Phone, after *prov.Phone, action string, details map[string]any, create func(*store.Tx) error) error {
	ctx := r.Context()
	write := &before
	if after != nil {
		write = after
	}
	phones, ok := h.svc.Store.(assignmentStore)
	if !ok {
		memory, ok := h.svc.Store.(interface {
			DeletePhoneVersion(context.Context, prov.Phone) error
		})
		if !ok || create != nil {
			return errors.New("phone store cannot change assignments")
		}
		var err error
		if after == nil {
			err = memory.DeletePhoneVersion(ctx, before)
		} else {
			err = h.svc.Store.UpdatePhone(ctx, *after)
		}
		if err == nil {
			h.audit(r, action, *write, details)
		}
		return err
	}
	var released []releasedLogin
	// A base with one SIP setting for all its handsets takes their devices
	// along to its transport, and refuses one that encrypts otherwise
	// (#2574, #2616)
	shared := false
	if after != nil && len(after.Handsets) > 0 && h.d.Calling != nil {
		m := h.svc.Catalog.Model(after.Model)
		shared = m != nil && m.SharesSIPSettings()
	}
	endpoints := routeutil.PhoneEndpointsOf(h.d)
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if shared {
			if err := endpoints.Before(ctx, tx); err != nil {
				return err
			}
		}
		if create != nil {
			if err := create(tx); err != nil {
				return err
			}
		}
		if err := phones.ChangePhoneInTx(ctx, tx, *write, after == nil); err != nil {
			return err
		}
		if shared {
			reason := "handset_set"
			if action == "phone.updated" {
				reason = "base_changed"
			}
			if err := routeutil.HandsetsFollow(r, tx, h.d, reason, func(phone, _ int64) bool { return routeutil.IDText(phone) == before.ID }); err != nil {
				return err
			}
			if err := endpoints.After(ctx, tx); err != nil {
				return err
			}
		}
		released = releasedLogins(before, after)
		for _, login := range released {
			if err := h.retireLogin(r, tx, before.ID, login); err != nil {
				return err
			}
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: action, TargetType: "phone",
			TargetID: write.ID, DepartmentID: write.DepartmentID, Details: details})
	})
	if err == nil && (create != nil || shared || len(released) > 0) {
		h.d.Calling.Changed()
	} else if err == nil {
		h.phonesChanged()
	}
	return err
}

// phonesChanged has the engine read again which phone uses a device: its
// maker decides how the phone is asked to answer by itself.
func (h *handlers) phonesChanged() {
	if h.d.Calling != nil {
		ringgroups.For(h.d.Calling).Invalidate()
	}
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
	return h.mayHandOut(w, r, id)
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
	slot, ok := h.handsetSlot(w, r, ph, 2)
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
	details := map[string]any{"slot": slot, "device_id": removed}
	if err := h.changeAssignment(r, before, &ph, "phone.handset_removed", details, nil); err != nil {
		engineError(w, r, "remove handset", err)
		return
	}
	updated, err := h.svc.Store.Phone(r.Context(), ph.ID)
	if err != nil {
		routeutil.Internal(w, r, "phone", err)
		return
	}
	h.answerHandsetChange(w, r, updated, slot)
}

// resyncPhones sends each phone the check-sync NOTIFY after a change of
// the keys its file holds made outside the phone routes
// (kit.Deps.ResyncPhones): a move between companies or the switch of
// multi-company mode (#766). A phone that cannot be told takes the change
// at its next own fetch.
func (h *handlers) resyncPhones(r *http.Request, phones []string, reason string) {
	for _, id := range phones {
		ph, err := h.svc.Store.Phone(r.Context(), id)
		if err != nil {
			logging.Logf("provisioning", "WARN: phone %s: resync skipped: %v", id, err)
			continue
		}
		told, code := h.tellBase(r, ph)
		h.audit(r, "phone.resynced", told, map[string]any{"mac": prov.FormatMAC(ph.MAC), "reason": reason, "resync": resyncResult(code)})
	}
}

// keysChanged tells the phone whose own device got other keys to fetch
// its files (kit.Deps.KeysChanged). A DECT base has no keys, so it is not
// told: the change is one person's, the base everybody's. No window opens for the address the device is
// registered from: the person may change their keys without device.edit,
// and the files of a base hold every handset's login. The phone is
// answered at the addresses it fetched from before, else it takes the
// keys at its next own fetch.
//
// A shared phone the device's person is logged in at shows their keys too
// (#454), so it is told with it.
func (h *handlers) keysChanged(r *http.Request, device int64) {
	rows, err := h.d.Store.Query(r.Context(), `SELECT p.id FROM phones p WHERE p.device_id = ? OR p.device_id IN
		(SELECT h.device_id FROM hotdesk_devices h JOIN devices d ON d.extension_id = h.extension_id WHERE d.id = ?) ORDER BY p.id`, device, device)
	var phones []int64
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var id int64
			if err = rows.Scan(&id); err != nil {
				break
			}
			phones = append(phones, id)
		}
		if err == nil {
			err = rows.Err()
		}
		rows.Close()
	}
	if err != nil {
		logging.Logf("provisioning", "WARN: device %d: its phone is not told of its keys: %v", device, err)
		return
	}
	for _, id := range phones {
		h.tellKeys(r, id)
	}
}

func (h *handlers) tellKeys(r *http.Request, id int64) {
	ph, err := h.svc.Store.Phone(r.Context(), strconv.FormatInt(id, 10))
	if err != nil {
		logging.Logf("provisioning", "WARN: phone %d is not told of its keys: %v", id, err)
		return
	}
	if m := h.svc.Catalog.Model(ph.Model); m == nil || m.KeyCapacity() == 0 {
		return
	}
	code := untold(ph, h.svc.Resync(r.Context(), ph, false))
	h.audit(r, "phone.resynced", ph, map[string]any{"mac": prov.FormatMAC(ph.MAC), "reason": "keys_changed", "resync": resyncResult(code)})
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

// baseTransport is the transport of a DECT base's own device, which its
// handsets share; the phones' transport when the base has none.
func (h *handlers) baseTransport(r *http.Request, ph prov.Phone) (string, error) {
	if n, err := strconv.ParseInt(ph.DeviceID, 10, 64); err == nil {
		d, err := calling.GetDevice(r.Context(), h.d.Store, n)
		if err == nil {
			return d.Transport, nil
		}
		if !errors.Is(err, calling.ErrDeviceNotFound) {
			return "", err
		}
	}
	set, err := h.svc.Settings(r.Context())
	return set.Transport, err
}
