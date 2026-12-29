package provisioning

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/siplogins"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/doors"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	prov "github.com/neodeskapp/neopbx/neopbx-server/provisioning"
	"github.com/neodeskapp/neopbx/neopbx-server/provisioning/dbstore"
)

// phoneView is a phone as the API answers it.
type phoneView struct {
	ID           string  `json:"id"`
	MAC          string  `json:"mac"`
	Model        string  `json:"model"`
	Vendor       string  `json:"vendor"`
	DeviceID     *string `json:"device_id"`
	DepartmentID *string `json:"department_id"`
	// DeviceName, ExtensionNumber and ExtensionName describe the device;
	// empty without one.
	DeviceName      string `json:"device_name"`
	ExtensionNumber string `json:"extension_number"`
	ExtensionName   string `json:"extension_name"`
	// Handsets are a DECT base's handsets past the first, by slot.
	Handsets []handsetView `json:"handsets"`
	// IPUI is handset 1's on a base that takes handsets in by it.
	IPUI        string             `json:"ipui,omitempty"`
	Keys        []prov.Key         `json:"keys"`
	Settings    prov.PhoneSettings `json:"settings"`
	Redirect    string             `json:"redirect"`
	WindowUntil *httpx.Time        `json:"window_until"`
	LastFetch   *lastFetchView     `json:"last_fetch"`
	// WindowAddress is the address a short window is bound to, null for
	// a window open to any address or none.
	WindowAddress       *string `json:"window_address"`
	CertificateBound    bool    `json:"certificate_bound,omitempty"`
	CanEdit             bool    `json:"can_edit"`
	CanResetCertificate bool    `json:"can_reset_certificate"`
	// RedirectError is set on an update the redirect service could not
	// follow; null otherwise.
	RedirectError *string `json:"redirect_error"`
	// ResyncError is set on a handset change (#1120) or another device of
	// a base with handsets (#2628) the base could not be told of: it takes
	// the change at its next fetch. Absent otherwise.
	ResyncError *string `json:"resync_error,omitempty"`
	// FirmwareNeeded is the oldest firmware the phone needs when its
	// newest request named an older one; null otherwise, and always in
	// lists.
	FirmwareNeeded *string `json:"firmware_needed"`
	// HandsetsOverSets are the slots of a DECT base's handsets that get
	// the base's transport, encryption and codecs, because the base takes
	// no further set of them (#2616); only on one phone's own answer.
	HandsetsOverSets []int `json:"handsets_over_sets,omitempty"`
	// ConfigWaitingSince is since when a DECT base has not fetched its
	// configuration of now; null when it has, and for every other phone.
	ConfigWaitingSince *httpx.Time `json:"config_waiting_since"`
	// Warnings are what an admin should act on (ListWarnings); only on one
	// phone's own answer.
	Warnings  []phoneWarning `json:"warnings,omitempty"`
	CreatedAt httpx.Time     `json:"created_at"`
	UpdatedAt httpx.Time     `json:"updated_at"`
}

type lastFetchView struct {
	At        httpx.Time `json:"at"`
	Address   string     `json:"address"`
	UserAgent string     `json:"user_agent"`
	Firmware  string     `json:"firmware"`
}

// keyHider reports the blf and intercom keys the reader may not see: those
// to an extension outside the departments the reader sees in presence
// (#1052). Without presence it hides nothing.
func (h *handlers) keyHider(r *http.Request) (func(number string) bool, error) {
	if h.d.Presence == nil {
		return func(string) bool { return false }, nil
	}
	world, err := h.d.Presence.World(r.Context())
	if err != nil {
		return nil, err
	}
	seen := world.DirectoryOf(authn.Grants(r))
	return func(number string) bool {
		id, ok := world.ByNumber[number]
		return ok && !seen.Contains(world.Extensions[id].DepartmentID)
	}, nil
}

// hiddenKey reports whether a phone's key names an extension the reader
// may not see (keyHider).
func hiddenKey(k prov.Key, hidden func(string) bool) bool {
	return (k.Kind == prov.KeyBLF || k.Kind == prov.KeyIntercom) && k.Value != "" && hidden(k.Value)
}

// readerKeys are the phone's keys as the reader may see them: a key to an
// extension they may not see keeps its place and kind without its number
// and label, as the device key list answers it (#2544). When presence
// cannot be read every blf and intercom key is answered so.
func (h *handlers) readerKeys(r *http.Request, keys []prov.Key) []prov.Key {
	hidden, err := h.keyHider(r)
	if err != nil {
		hidden = func(string) bool { return true }
	}
	out := slices.Clone(keys)
	for i, k := range out {
		if hiddenKey(k, hidden) {
			out[i].Value, out[i].Label = "", ""
		}
	}
	return out
}

func (h *handlers) viewOf(r *http.Request, ph prov.Phone) phoneView {
	v := h.listed(r, ph)
	v.ConfigWaitingSince = h.waitingSince(r, ph)
	return v
}

// listed is a phone in a list: whether a base waits is as of the last look
// (runWaiting).
func (h *handlers) listed(r *http.Request, ph prov.Phone) phoneView {
	canEdit := reaches(r, "device.edit", ph)
	v := phoneView{ID: ph.ID, MAC: prov.FormatMAC(ph.MAC), Model: ph.Model, Keys: h.readerKeys(r, ph.Keys), Settings: ph.Settings,
		CertificateBound:    ph.CertificateBound(),
		CanEdit:             canEdit,
		CanResetCertificate: canEdit && ph.CertificateBound() && authn.Grants(r).Has("server.config"),
		DeviceName:          ph.DeviceName, ExtensionNumber: ph.ExtensionNumber, ExtensionName: ph.ExtensionName,
		Redirect: ph.Redirect, WindowUntil: routeutil.TimeOrNil(ph.WindowUntil), Handsets: handsetViews(ph), IPUI: ph.IPUI,
		ConfigWaitingSince: routeutil.TimeOrNil(ph.WaitingSince),
		CreatedAt:          httpx.TimeOf(ph.CreatedAt), UpdatedAt: httpx.TimeOf(ph.UpdatedAt)}
	if m := h.svc.Catalog.Model(ph.Model); m != nil {
		v.Vendor = m.VendorID
	}
	if ph.DeviceID != "" {
		id := ph.DeviceID
		v.DeviceID = &id
	}
	if ph.DepartmentID != 0 {
		id := routeutil.IDText(ph.DepartmentID)
		v.DepartmentID = &id
	}
	if v.Keys == nil {
		v.Keys = []prov.Key{}
	}
	s := &v.Settings
	if s.NTPServers == nil {
		s.NTPServers = []string{}
	}
	if s.Paging == nil {
		s.Paging = []prov.PagingSet{}
	}
	if ph.WindowAddress != "" && v.WindowUntil != nil {
		a := ph.WindowAddress
		v.WindowAddress = &a
	}
	if lf := ph.LastFetch; lf != nil {
		v.LastFetch = &lastFetchView{At: httpx.TimeOf(lf.At), Address: lf.Address, UserAgent: lf.UserAgent, Firmware: lf.Firmware}
	}
	return v
}

// reaches reports whether the request's permission reaches the phone: a
// phone without a device only from a system role.
func reaches(r *http.Request, permission string, ph prov.Phone) bool {
	scope := authn.Grants(r).Scope(permission)
	if scope.All {
		return true
	}
	return ph.DepartmentID != 0 && scope.Contains(ph.DepartmentID)
}

// phone reads the phone of the path and checks that the permission
// reaches it; a phone it does not reach is not found.
func (h *handlers) phone(w http.ResponseWriter, r *http.Request, permission string) (prov.Phone, bool) {
	ph, err := h.svc.Store.Phone(r.Context(), r.PathValue("id"))
	if err != nil && !errors.Is(err, prov.ErrNotFound) {
		routeutil.Internal(w, r, "phone", err)
		return prov.Phone{}, false
	}
	if err != nil || !reaches(r, permission, ph) {
		fail(w, r, http.StatusNotFound, "api_errors.phone_not_found", "phone_not_found", nil)
		return prov.Phone{}, false
	}
	return ph, true
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	q := r.URL.Query()
	f := prov.PhoneFilter{Vendor: q.Get("vendor"), Model: q.Get("model"), Search: macSearch(q.Get("search"))}
	scope := authn.Grants(r).Scope("device.view")
	if scope.All {
		f.AllDepartments = true
	} else {
		f.Departments = append([]int64{}, scope.IDs...)
	}
	items, total, err := h.svc.Store.Phones(r.Context(), f, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "phones", err)
		return
	}
	out := make([]phoneView, 0, len(items))
	for _, ph := range items {
		out = append(out, h.listed(r, ph))
	}
	kit.OK(w, r, kit.Page[phoneView]{Items: out, Total: total, Limit: limit, Offset: offset})
}

// macSearch reads a search for a MAC address in any of its forms.
func macSearch(s string) string {
	return strings.ToLower(strings.NewReplacer(":", "", "-", "", ".", "", " ", "").Replace(s))
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	ph, ok := h.phone(w, r, "device.view")
	if !ok {
		return
	}
	v := h.viewOf(r, ph)
	need, err := h.svc.FirmwareNeeded(r.Context(), ph)
	if err != nil {
		routeutil.Internal(w, r, "phone firmware", err)
		return
	}
	if need != "" {
		v.FirmwareNeeded = &need
	}
	if v.HandsetsOverSets, err = h.handsetsOverSets(r, ph); err != nil {
		routeutil.Internal(w, r, "phone handsets", err)
		return
	}
	set, err := h.svc.Settings(r.Context())
	if err != nil {
		routeutil.Internal(w, r, "provisioning settings", err)
		return
	}
	v.Warnings = h.warnings(r, set, ph)
	waits, err := h.svc.WaitsForWindow(r.Context(), ph)
	if err != nil {
		routeutil.Internal(w, r, "phone fetches", err)
		return
	}
	if waits {
		v.Warnings = append(v.Warnings, phoneWarning{Code: prov.ReasonWindowClosed, Message: kit.T(r, "phones.reason_window_closed", nil)})
	}
	kit.OK(w, r, v)
}

// handsetsOverSets asks the engine which handsets of the base get the
// base's settings; none while the base has no file to write.
func (h *handlers) handsetsOverSets(r *http.Request, ph prov.Phone) ([]int, error) {
	if len(ph.Handsets) == 0 {
		return nil, nil
	}
	set, err := h.svc.Settings(r.Context())
	if err != nil {
		return nil, err
	}
	slots, err := h.svc.HandsetsOverSets(r.Context(), set, ph)
	var field *prov.FieldError
	switch {
	case errors.Is(err, prov.ErrNoDevice), errors.Is(err, prov.ErrDeviceDisabled), errors.Is(err, prov.ErrNoServerAddress),
		errors.Is(err, prov.ErrUnknownModel), errors.As(err, &field):
		return nil, nil
	}
	return slots, err
}

// phoneInput is the body of create and update.
type phoneInput struct {
	MAC      *string             `json:"mac"`
	Model    *string             `json:"model"`
	DeviceID *string             `json:"device_id"`
	Keys     *[]prov.Key         `json:"keys"`
	Settings *prov.PhoneSettings `json:"settings"`
	// NewDevice makes a desk phone device on an extension for the phone,
	// in place of device_id (create only, #469).
	NewDevice *newDeviceInput `json:"new_device"`
	// newDeviceDept is the department of the extension of NewDevice once
	// it was checked.
	newDeviceDept int64
}

// newDeviceInput names the extension and the name of a new device.
type newDeviceInput struct {
	ExtensionID string `json:"extension_id"`
	Name        string `json:"name"`
}

// steppedUp asks a browser session for a step-up where only some
// requests of a route need one, and answers the refusal itself. An API
// token passes (decision P26).
func (h *handlers) steppedUp(w http.ResponseWriter, r *http.Request) bool {
	ok := false
	h.a.StepUpForSessions(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { ok = true })).ServeHTTP(w, r)
	return ok
}

// phoneKinds are the kinds of device a phone may use. A web caller or app
// device has credentials the web caller issues, which end after 12 hours
// (decision P42), and a second endpoint on one SIP identity (#468).
var phoneKinds = map[string]bool{"desk_phone": true, "adapter": true, "sip": true}

// apply puts the input on the phone and checks the device: it must exist,
// be of a kind a phone may use and the permission must reach its
// department.
func (h *handlers) apply(w http.ResponseWriter, r *http.Request, in phoneInput, ph *prov.Phone) bool {
	// kept are the keys that came back without their hidden number
	var kept map[int]bool
	if in.MAC != nil {
		mac, ok := prov.NormalizeMAC(*in.MAC)
		if !ok {
			fail(w, r, http.StatusBadRequest, "api_errors.phone_mac_invalid", "mac_invalid", nil)
			return false
		}
		ph.MAC = mac
	}
	if in.Model != nil {
		if h.svc.Catalog.Model(*in.Model) == nil {
			fail(w, r, http.StatusBadRequest, "api_errors.phone_model_unknown", "model_unknown", nil)
			return false
		}
		ph.Model = *in.Model
	}
	if in.Keys != nil {
		// A key answered without its number (readerKeys) comes back empty
		// and keeps the number and label it has. A key the reader saw and
		// sends back as it is stays too, so a key whose extension went does
		// not stop other changes (#2557).
		hidden, err := h.keyHider(r)
		if err != nil {
			routeutil.Internal(w, r, "read", err)
			return false
		}
		keys := slices.Clone(*in.Keys)
		kept = map[int]bool{}
		for i, k := range keys {
			if k.Kind != prov.KeyBLF && k.Kind != prov.KeyIntercom {
				continue
			}
			for _, old := range ph.Keys {
				if old.Index != k.Index || old.Kind != k.Kind {
					continue
				}
				switch {
				case k.Value == "" && hiddenKey(old, hidden):
					keys[i].Value = old.Value
					if strings.TrimSpace(k.Label) == "" {
						keys[i].Label = old.Label
					}
					kept[i] = true
				case k.Value != "" && k.Value == old.Value && !hiddenKey(old, hidden):
					kept[i] = true
				}
			}
		}
		ph.Keys = keys
	}
	if in.Settings != nil && !h.applySettings(w, r, *in.Settings, ph) {
		return false
	}
	if in.DeviceID != nil {
		ph.DeviceID = *in.DeviceID
		ph.DepartmentID = 0
		if ph.DeviceID != "" {
			dev, err := h.svc.Store.Device(r.Context(), ph.DeviceID)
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
			ph.DepartmentID = dev.DepartmentID
		}
	}
	// A phone without a device belongs to no department: only a system
	// role may keep one
	if ph.DeviceID == "" && in.newDeviceDept == 0 && !authn.Grants(r).Scope("device.edit").All {
		fail(w, r, http.StatusBadRequest, "api_errors.phone_device_not_found", "device_not_found", nil)
		return false
	}
	if in.Keys != nil {
		department := ph.DepartmentID
		if department == 0 {
			department = in.newDeviceDept
		}
		if ok, err := h.keyTargetsReach(r, ph.Keys, kept, department); err != nil {
			routeutil.Internal(w, r, "read", err)
			return false
		} else if !ok {
			fail(w, r, http.StatusBadRequest, "api_errors.key_target_hidden", "key_target_hidden", nil)
			return false
		}
	}
	if err := h.svc.CheckPhone(*ph); err != nil {
		engineError(w, r, "check phone", err)
		return false
	}
	return true
}

// applySettings puts the phone's own settings on it. A new firmware
// address and a new log server are checked against the server's rules
// (prov.Service.CheckTargets); one the phone has already
// stays, so another change of an old phone is not refused, and its file
// leaves it out while the rules do not allow it.
func (h *handlers) applySettings(w http.ResponseWriter, r *http.Request, in prov.PhoneSettings, ph *prov.Phone) bool {
	set, err := h.svc.Settings(r.Context())
	if err != nil {
		routeutil.Internal(w, r, "provisioning settings", err)
		return false
	}
	fw, sl := in.Firmware, in.Syslog
	if old := ph.Settings.Firmware; fw != nil && old != nil && old.URL == fw.URL {
		fw = nil
	}
	if old := ph.Settings.Syslog; sl != nil && old != nil && old.Host == sl.Host {
		sl = nil
	}
	if fw == nil && sl == nil {
		ph.Settings = in
		return true
	}
	if err := h.svc.CheckTargets(r.Context(), set, ph.Model, fw, sl); err != nil {
		engineError(w, r, "phone settings", err)
		return false
	}
	ph.Settings = in
	return true
}

// settingsDetails adds to an audit entry which of the phone's own settings
// changed, and where a phone now loads its firmware from and sends its
// log to.
func settingsDetails(details map[string]any, before, after prov.PhoneSettings) {
	fields := func(s prov.PhoneSettings) map[string]string {
		raw, _ := json.Marshal(s)
		var m map[string]json.RawMessage
		_ = json.Unmarshal(raw, &m)
		out := map[string]string{}
		for k, v := range m {
			if t := string(v); t != "[]" {
				out[k] = t
			} else {
				out[k] = "null"
			}
		}
		return out
	}
	b, a := fields(before), fields(after)
	changed := []string{}
	for k, v := range a {
		if b[k] != v {
			changed = append(changed, k)
		}
	}
	if len(changed) == 0 {
		return
	}
	slices.Sort(changed)
	details["settings_changed"] = changed
	firmware := func(s prov.PhoneSettings) string {
		if s.Firmware == nil {
			return ""
		}
		u, err := url.Parse(s.Firmware.URL)
		if err != nil {
			return ""
		}
		u.RawQuery = ""
		return u.Redacted()
	}
	syslog := func(s prov.PhoneSettings) string {
		if s.Syslog == nil {
			return ""
		}
		return s.Syslog.Host
	}
	if slices.Contains(changed, "firmware") {
		details["firmware_url_before"], details["firmware_url"] = firmware(before), firmware(after)
	}
	if slices.Contains(changed, "syslog") {
		details["syslog_host_before"], details["syslog_host"] = syslog(before), syslog(after)
	}
}

// keyTargetsReach reports whether every blf and intercom key names an
// extension the reader sees, of the company of the phone's department.
// An unknown number, a hidden extension and one of another company get
// the same answer, so a refusal does not tell them apart (#2557). The
// kept keys came back without the number the reader may not see and keep
// it, and so do the keys the reader saw and sent back unchanged. Without
// presence every number passes, as keyHider hides none.
func (h *handlers) keyTargetsReach(r *http.Request, keys []prov.Key, kept map[int]bool, department int64) (bool, error) {
	if h.d.Presence == nil {
		return true, nil
	}
	var numbers []string
	for i, k := range keys {
		if (k.Kind == prov.KeyBLF || k.Kind == prov.KeyIntercom) && k.Value != "" && !kept[i] {
			numbers = append(numbers, k.Value)
		}
	}
	if len(numbers) == 0 {
		return true, nil
	}
	world, err := h.d.Presence.World(r.Context())
	if err != nil {
		return false, err
	}
	seen := world.DirectoryOf(authn.Grants(r))
	for _, n := range numbers {
		id, ok := world.ByNumber[n]
		if !ok || !seen.Contains(world.Extensions[id].DepartmentID) {
			return false, nil
		}
	}
	if c, ok := h.svc.Store.(prov.Companies); ok && department != 0 {
		other, err := c.OtherCompany(r.Context(), department, numbers)
		if err != nil {
			return false, err
		}
		if len(other) > 0 {
			return false, nil
		}
	}
	return true, nil
}

// changedKeys are the positions whose key differs between two lists of a
// phone's keys, for the audit entry: positions only, as a reader of the
// log may not see every key's target (#2557).
func changedKeys(before, after []prov.Key) []int {
	at := func(keys []prov.Key) map[int]prov.Key {
		m := make(map[int]prov.Key, len(keys))
		for _, k := range keys {
			m[k.Index] = k
		}
		return m
	}
	b, a := at(before), at(after)
	out := []int{}
	for i, k := range a {
		if old, ok := b[i]; !ok || old != k {
			out = append(out, i)
		}
	}
	for i := range b {
		if _, ok := a[i]; !ok {
			out = append(out, i)
		}
	}
	slices.Sort(out)
	return out
}

func (h *handlers) create(w http.ResponseWriter, r *http.Request) {
	var in phoneInput
	if !kit.Bind(w, r, &in) {
		return
	}
	if in.MAC == nil || in.Model == nil {
		fail(w, r, http.StatusBadRequest, "api_errors.phone_mac_invalid", "mac_invalid", nil)
		return
	}
	// A new phone with a device opens its window, and the MAC path then
	// hands out the files with the SIP password: a browser session proves
	// the password first, as for a new device (#372, #579).
	if (in.NewDevice != nil || (in.DeviceID != nil && *in.DeviceID != "")) && !h.steppedUp(w, r) {
		return
	}
	ctx := r.Context()
	set, err := h.svc.Settings(ctx)
	if err != nil {
		routeutil.Internal(w, r, "provisioning settings", err)
		return
	}
	var ext calling.Extension
	if in.NewDevice != nil {
		if in.DeviceID != nil && *in.DeviceID != "" {
			fail(w, r, http.StatusBadRequest, "api_errors.phone_device_choice", "device_choice", nil)
			return
		}
		var ok bool
		if ext, ok = h.newDeviceExtension(w, r, *in.NewDevice); !ok {
			return
		}
		in.DeviceID, in.newDeviceDept = nil, ext.DepartmentID
	}
	ph := prov.Phone{}
	if !h.apply(w, r, in, &ph) || !h.mayHandOut(w, r, ph.DeviceID) {
		return
	}
	if ph.AdminPassword, err = prov.NewAdminPassword(); err != nil {
		routeutil.Internal(w, r, "admin password", err)
		return
	}
	now := h.now().UTC()
	ph.CreatedAt, ph.UpdatedAt = now, now
	// The new phone's window is open from the start: its login counts
	// like a window opened later (decision P98)
	lines := 0
	if in.NewDevice != nil || (ph.DeviceID != "" && !h.logins.Created(r, ph.DeviceID)) {
		lines = 1
		if !h.logins.Logins(w, r, siplogins.PhoneWindow, lines) {
			h.audit(r, "phone.secrets_refused", ph, map[string]any{"mac": prov.FormatMAC(ph.MAC), "what": string(siplogins.PhoneWindow),
				"lines": lines, "per_hour": siplogins.LoginsPerHour})
			return
		}
	}
	h.svc.OpenWindow(set, &ph)
	var newDevice int64
	if in.NewDevice != nil {
		name := strings.TrimSpace(in.NewDevice.Name)
		if m := h.svc.Catalog.Model(ph.Model); name == "" && m != nil {
			// Without a name the device is named by the phone's model.
			name = m.Name
		}
		if newDevice, err = h.makeDevice(r, ext, name); err != nil {
			routeutil.Internal(w, r, "new device", err)
			return
		}
		ph.DeviceID, ph.DepartmentID = strconv.FormatInt(newDevice, 10), ext.DepartmentID
	}
	created, err := h.svc.Store.CreatePhone(ctx, ph)
	if err != nil {
		// The device was made for this phone only: it goes again, so a
		// refused phone leaves no SIP login behind (#469).
		if newDevice != 0 {
			h.dropDevice(r, ext, newDevice)
		}
		engineError(w, r, "create phone", err)
		return
	}
	if newDevice != 0 && h.d.Calling != nil {
		h.d.Calling.Changed()
	} else {
		h.phonesChanged()
	}
	if lines > 0 {
		h.logins.Added(r, created.DeviceID)
	}
	details := map[string]any{"mac": prov.FormatMAC(created.MAC), "model": created.Model, "device_id": created.DeviceID, "lines": lines}
	settingsDetails(details, prov.PhoneSettings{}, created.Settings)
	h.audit(r, "phone.created", created, details)
	kit.Created(w, r, h.viewOf(r, created))
}

func (h *handlers) update(w http.ResponseWriter, r *http.Request) {
	ph, ok := h.phone(w, r, "device.edit")
	if !ok {
		return
	}
	// A form loaded before another change is refused (If-Match, #1383)
	if !routeutil.Unchanged(w, r, httpx.TimeOf(ph.UpdatedAt)) {
		return
	}
	var in phoneInput
	if !kit.Bind(w, r, &in) {
		return
	}
	// Another device puts its SIP password into the phone's files (#579)
	added := ""
	if in.DeviceID != nil && *in.DeviceID != "" && *in.DeviceID != ph.DeviceID {
		if !h.steppedUp(w, r) {
			return
		}
		added = *in.DeviceID
	}
	before := ph
	if !h.apply(w, r, in, &ph) {
		return
	}
	// Another device puts its login on this phone, another MAC address all
	// of them on another phone
	if ph.MAC != before.MAC && !h.mayHandOut(w, r, ph.Devices()...) || ph.DeviceID != before.DeviceID && !h.mayHandOut(w, r, ph.DeviceID) {
		return
	}
	// A redirected phone's new MAC address goes to the service
	// (syncRedirect), with the checks of POST .../redirect
	redirected := ph.MAC != before.MAC && ph.Redirect != ""
	if redirected && !h.steppedUp(w, r) {
		return
	}
	// A DECT base's handsets share its department: the base cannot move
	// to a device of another department, or to none, while it has any. A
	// handset whose own extension moved away does not stop other changes
	if ph.DepartmentID != before.DepartmentID {
		for _, hs := range ph.Handsets {
			if hs.DepartmentID != ph.DepartmentID {
				fail(w, r, http.StatusBadRequest, "api_errors.phone_handset_department", "handset_department", nil)
				return
			}
		}
	}
	// The stored keys were checked for the phone as it was: those to an
	// extension of another company than the new device's go empty (#2576)
	var emptied []int
	if ph.DeviceID != before.DeviceID || ph.DepartmentID != before.DepartmentID {
		var err error
		if emptied, err = h.svc.EmptyCompanyKeys(r.Context(), &ph); err != nil {
			routeutil.Internal(w, r, "phone keys", err)
			return
		}
	}
	// One count for the whole change, once nothing else refuses it
	if redirected {
		if _, ok := h.countChange(w, r, ph, siplogins.PhoneWindow, added); !ok {
			return
		}
	} else if added != "" && !h.countLine(w, r, ph) {
		return
	}
	ph.UpdatedAt = h.now().UTC()
	// A phone that moves to another device gets a new URL: the old one
	// carried the old device's password
	if ph.DeviceID != before.DeviceID && before.DeviceID != "" {
		ph.TokenGeneration++
	}
	details := map[string]any{"mac": prov.FormatMAC(ph.MAC), "model": ph.Model,
		"device_id": ph.DeviceID, "model_before": before.Model, "device_id_before": before.DeviceID}
	settingsDetails(details, before.Settings, ph.Settings)
	if in.Keys != nil {
		details["positions_changed"] = changedKeys(before.Keys, ph.Keys)
	}
	if len(emptied) > 0 {
		details["positions_emptied"] = emptied
	}
	if err := h.changeAssignment(r, before, &ph, "phone.updated", details, nil); err != nil {
		engineError(w, r, "update phone", err)
		return
	}
	updated, err := h.svc.Store.Phone(r.Context(), ph.ID)
	if err != nil {
		routeutil.Internal(w, r, "phone", err)
		return
	}
	if added != "" {
		h.logins.Added(r, added)
	}
	// The handsets of a base that got another device are on its transport
	// at once, so the base fetches its file now too (#2628). It is still
	// registered as the device it had, which the NOTIFY goes to
	var notTold *string
	if updated.DeviceID != before.DeviceID && len(updated.Handsets) > 0 {
		device := before.DeviceID
		if device == "" {
			device = updated.DeviceID
		}
		notTold = untold(updated, h.svc.ResyncMoved(r.Context(), updated, device))
		h.audit(r, "phone.resynced", updated, map[string]any{"mac": prov.FormatMAC(updated.MAC), "reason": "device_changed", "resync": resyncResult(notTold)})
	} else if len(emptied) > 0 {
		h.resyncPhones(r, []string{updated.ID}, "keys_emptied")
	}
	code := h.syncRedirect(r, before, updated)
	if again, err := h.svc.Store.Phone(r.Context(), ph.ID); err == nil {
		updated = again
	}
	v := h.viewOf(r, updated)
	v.RedirectError, v.ResyncError = code, notTold
	kit.OK(w, r, v)
}

func (h *handlers) remove(w http.ResponseWriter, r *http.Request) {
	ph, ok := h.phone(w, r, "device.edit")
	if !ok || !routeutil.Unchanged(w, r, httpx.TimeOf(ph.UpdatedAt)) {
		return
	}
	// A deleted phone must not stay at its vendor's redirect service,
	// which would send it to a URL that answers 404 after a factory reset.
	// keep_redirect=true deletes it anyway, for a service that is gone
	kept, unredirected := false, false
	if ph.Redirect != "" {
		if err := h.svc.Unredirect(r.Context(), ph); err != nil {
			if r.URL.Query().Get("keep_redirect") != "true" {
				redirectError(w, r, err)
				return
			}
			kept = true
		} else {
			unredirected = true
			h.audit(r, "phone.redirect_removed", ph, map[string]any{"mac": prov.FormatMAC(ph.MAC), "service": ph.Redirect, "why": "deleted"})
		}
	}
	details := map[string]any{"mac": prov.FormatMAC(ph.MAC), "model": ph.Model, "redirect_kept": kept}
	if err := h.changeAssignment(r, ph, nil, "phone.deleted", details, nil); err != nil {
		if unredirected {
			h.redirectLost(w, r, ph, err)
			return
		}
		engineError(w, r, "delete phone", err)
		return
	}
	kit.OK(w, r, nil)
}

// redirectLost answers a delete that failed after the vendor's redirect
// service already let the phone go (#1675, #1667): the phone stays, and
// is written down as no longer redirected, so its page offers to assign
// the redirect again (POST /api/phones/{id}/redirect) instead of showing
// one that is gone. The answer and the audit entry name the service,
// never the phone's provisioning URL.
func (h *handlers) redirectLost(w http.ResponseWriter, r *http.Request, ph prov.Phone, cause error) {
	logging.Logf("provisioning", "WARN: %s left its redirect service, but its delete failed: %v", ph, cause)
	ctx := r.Context()
	if cur, err := h.svc.Store.Phone(ctx, ph.ID); err == nil && cur.Redirect != "" {
		cur.Redirect = ""
		cur.UpdatedAt = h.now().UTC()
		if err := h.svc.Store.UpdatePhone(ctx, cur); err != nil {
			logging.Logf("provisioning", "WARN: %s: write down the lost redirect: %v", ph, err)
		}
	}
	h.audit(r, "phone.delete_failed", ph, map[string]any{"mac": prov.FormatMAC(ph.MAC), "service": ph.Redirect, "redirect_removed": true})
	fail(w, r, http.StatusConflict, "api_errors.phone_delete_redirect_removed", "phone_delete_redirect_removed", nil)
}

// redirectError answers a redirect service that could not be told: the
// engine's errors for a service that is not set up or not built, 502 for
// the rest (the service refused, or could not be reached).
func redirectError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, prov.ErrRedirectNotSetUp) || errors.Is(err, prov.ErrRedirectNotBuilt) {
		engineError(w, r, "redirect", err)
		return
	}
	logging.Logf("provisioning", "WARN: redirect: %v", err)
	fail(w, r, http.StatusBadGateway, "api_errors.redirect_failed", "redirect_failed", nil)
}

// syncRedirect keeps the vendor's redirect service in step after a change
// of a redirected phone (#247): a new URL is handed over again, a new MAC
// address replaces the old one, and a phone that moved to a vendor with
// another service leaves the old one. It returns nil when the service is
// in step, or the error code when it could not be told; the phone's change
// stands either way and the audit log says what happened.
func (h *handlers) syncRedirect(r *http.Request, before, after prov.Phone) *string {
	if before.Redirect == "" {
		return nil
	}
	ctx := context.WithoutCancel(r.Context())
	m := h.svc.Catalog.Model(after.Model)
	sameService := m != nil && h.svc.Catalog.Vendor(m.VendorID).Redirect == before.Redirect
	if before.MAC == after.MAC && sameService && before.TokenGeneration == after.TokenGeneration {
		return nil
	}
	failed := func(err error) *string {
		logging.Logf("provisioning", "WARN: the redirect service of %s is not in step: %v", after, err)
		h.audit(r, "phone.redirect_failed", after, map[string]any{"mac": prov.FormatMAC(after.MAC), "service": before.Redirect, "error": err.Error()})
		code := "redirect_failed"
		return &code
	}
	if before.MAC != after.MAC || !sameService {
		if err := h.svc.Unredirect(ctx, before); err != nil {
			return failed(err)
		}
		h.audit(r, "phone.redirect_removed", after, map[string]any{"mac": prov.FormatMAC(before.MAC), "service": before.Redirect, "why": "changed"})
		if !sameService {
			// A fresh copy: the change before this one moved updated_at
			cur, err := h.svc.Store.Phone(ctx, after.ID)
			if err != nil {
				return failed(err)
			}
			cur.Redirect = ""
			cur.UpdatedAt = h.now().UTC()
			if err := h.svc.Store.UpdatePhone(ctx, cur); err != nil {
				return failed(err)
			}
			return nil
		}
	}
	set, err := h.svc.Settings(ctx)
	if err != nil {
		return failed(err)
	}
	service, err := h.svc.Redirect(ctx, set, after)
	if err != nil {
		return failed(err)
	}
	h.audit(r, "phone.redirect_set", after, map[string]any{"mac": prov.FormatMAC(after.MAC), "service": service, "why": "url_changed"})
	return nil
}

// audit writes a change of a phone.
func (h *handlers) audit(r *http.Request, action string, ph prov.Phone, details map[string]any) {
	if h.d.Store == nil {
		return
	}
	if err := auditlog.Write(r.Context(), h.d.Store, authn.Actor(r), auditlog.Entry{Action: action, TargetType: "phone",
		TargetID: ph.ID, DepartmentID: ph.DepartmentID, Details: named(ph, details)}); err != nil {
		logging.Logf("provisioning", "ERROR: %v", err)
	}
}

// named adds to an audit entry's details whose phone it is ("Clara Fernhill
// (200)"), else the name of its device, for the lists that name what an
// entry is about.
func named(ph prov.Phone, details map[string]any) map[string]any {
	name := ph.DeviceName
	if ph.ExtensionName != "" && ph.ExtensionNumber != "" {
		name = ph.ExtensionName + " (" + ph.ExtensionNumber + ")"
	}
	if _, there := details["name"]; there || name == "" {
		return details
	}
	out := map[string]any{"name": name}
	maps.Copy(out, details)
	return out
}

// provisioningView is how a phone finds its files.
type provisioningView struct {
	// URL is what the phone is given: by hand, as a QR code, through a
	// redirect service.
	URL string `json:"url"`
	// MACURL is the URL for DHCP option 66 and SIP PnP.
	MACURL         string      `json:"mac_url"`
	WindowUntil    *httpx.Time `json:"window_until"`
	KnownAddresses []string    `json:"known_addresses"`
	// AdminUser and AdminPassword open the phone's own web interface.
	AdminUser     string `json:"admin_user"`
	AdminPassword string `json:"admin_password"`
	// Manual is what a phone needs that is set up by hand.
	Manual manualView `json:"manual"`
	// RedirectError is the code of a redirect service that could not be
	// told about a new URL, null when it was or the phone has none.
	RedirectError *string `json:"redirect_error"`
}

// manualView is what a phone set up by hand needs, without any password:
// a SIP password leaves the server only when a person asks for that one
// password (POST /api/devices/{id}/password/reveal, decision P91), so the
// view names the device whose password to ask for.
type manualView struct {
	SIPServer string `json:"sip_server"`
	SIPPort   int    `json:"sip_port"`
	Transport string `json:"transport"`
	User      string `json:"user"`
	// DeviceID is the device whose password the phone uses; "" while the
	// phone has none.
	DeviceID string `json:"device_id"`
	// Handsets are the logins of a DECT base's handsets past the first,
	// for a base set up by hand (#1121): the ones the base's file would
	// carry, so a handset whose device is off or in another department
	// has none. Empty on a desk phone.
	Handsets []manualHandset `json:"handsets"`
}

type manualHandset struct {
	Slot            int    `json:"slot"`
	ExtensionNumber string `json:"extension_number"`
	User            string `json:"user"`
	DeviceID        string `json:"device_id"`
	// SIPPort and Transport are the handset's own: its device's endpoint
	// may be on another transport than the base's (#2611)
	SIPPort   int    `json:"sip_port"`
	Transport string `json:"transport"`
}

func (h *handlers) provisioningOf(w http.ResponseWriter, r *http.Request, ph prov.Phone) (provisioningView, bool) {
	ctx := r.Context()
	set, err := h.svc.Settings(ctx)
	if err != nil {
		routeutil.Internal(w, r, "provisioning settings", err)
		return provisioningView{}, false
	}
	url, err := h.svc.PhoneURL(set, ph)
	if err != nil {
		engineError(w, r, "phone url", err)
		return provisioningView{}, false
	}
	mac, _ := h.svc.MACURL(set)
	v := provisioningView{URL: url, MACURL: mac, WindowUntil: routeutil.TimeOrNil(ph.WindowUntil),
		KnownAddresses: append([]string{}, ph.KnownAddresses...), AdminUser: "admin", AdminPassword: ph.AdminPasswordOn(h.svc.Catalog.Model(ph.Model))}
	v.Manual.Handsets = []manualHandset{}
	if p, err := h.svc.Profile(ctx, set, ph); err == nil {
		v.Manual = manualView{SIPServer: p.Server.Host, SIPPort: p.Server.Port, Transport: p.Server.Transport,
			User: p.Lines[0].User, DeviceID: lineDevice(p.Lines[0]), Handsets: []manualHandset{}}
		for _, l := range p.Lines {
			if l.Handset > 1 {
				own := p.ForLine(l).Server
				v.Manual.Handsets = append(v.Manual.Handsets, manualHandset{Slot: l.Handset, ExtensionNumber: l.Extension,
					User: l.User, DeviceID: lineDevice(l), SIPPort: own.Port, Transport: own.Transport})
			}
		}
	}
	return v, true
}

func (h *handlers) provisioning(w http.ResponseWriter, r *http.Request) {
	ph, ok := h.phone(w, r, "device.edit")
	if !ok || !h.mayHandOut(w, r, ph.Devices()...) {
		return
	}
	lines, ok := h.countLogins(w, r, ph, siplogins.PhoneURL)
	if !ok {
		return
	}
	v, ok := h.provisioningOf(w, r, ph)
	if !ok {
		return
	}
	// The phone's URL and admin password; SIP passwords are asked for one
	// at a time and audited there (decision P91)
	h.audit(r, "phone.secrets_viewed", ph, map[string]any{"mac": prov.FormatMAC(ph.MAC), "lines": lines})
	kit.OK(w, r, v)
}

func (h *handlers) qr(w http.ResponseWriter, r *http.Request) {
	ph, ok := h.phone(w, r, "device.edit")
	if !ok || !h.mayHandOut(w, r, ph.Devices()...) {
		return
	}
	set, err := h.svc.Settings(r.Context())
	if err != nil {
		routeutil.Internal(w, r, "provisioning settings", err)
		return
	}
	url, err := h.svc.PhoneURL(set, ph)
	if err != nil {
		engineError(w, r, "phone url", err)
		return
	}
	lines, ok := h.countLogins(w, r, ph, siplogins.PhoneURL)
	if !ok {
		return
	}
	svg, err := QRCode(url)
	if err != nil {
		routeutil.Internal(w, r, "qr", err)
		return
	}
	h.audit(r, "phone.secrets_viewed", ph, map[string]any{"mac": prov.FormatMAC(ph.MAC), "as": "qr", "lines": lines})
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Length", strconv.Itoa(len(svg)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(svg)
	}
}

func (h *handlers) rotate(w http.ResponseWriter, r *http.Request) {
	ph, ok := h.phone(w, r, "device.edit")
	if !ok || !h.mayHandOut(w, r, ph.Devices()...) {
		return
	}
	// Without the server's address there is no new URL to answer: refuse
	// before the old one stops working, so nothing changes unaudited
	set, err := h.svc.Settings(r.Context())
	if err != nil {
		routeutil.Internal(w, r, "provisioning settings", err)
		return
	}
	if _, err := h.svc.PhoneURL(set, ph); err != nil {
		engineError(w, r, "phone url", err)
		return
	}
	before := ph
	ph.TokenGeneration++
	ph.UpdatedAt = h.now().UTC()
	if err := h.svc.Store.UpdatePhone(r.Context(), ph); err != nil {
		engineError(w, r, "rotate", err)
		return
	}
	// The old URL stops working whatever the limit says: a URL that leaked
	// must be closed at once. The new one is answered within the limit
	h.audit(r, "phone.url_rotated", ph, map[string]any{"mac": prov.FormatMAC(ph.MAC)})
	lines, ok := h.countLogins(w, r, ph, siplogins.PhoneURL)
	if !ok {
		h.syncRedirect(r, before, ph)
		return
	}
	v, ok := h.provisioningOf(w, r, ph)
	if !ok {
		return
	}
	if lines > 0 {
		h.audit(r, "phone.secrets_viewed", ph, map[string]any{"mac": prov.FormatMAC(ph.MAC), "as": "rotation", "lines": lines})
	}
	// The rotation stands even when the redirect service is down: a URL
	// that leaked must stop working now
	v.RedirectError = h.syncRedirect(r, before, ph)
	kit.OK(w, r, v)
}

func (h *handlers) resetCertificate(w http.ResponseWriter, r *http.Request) {
	phone, ok := h.phone(w, r, "device.edit")
	if !ok || !routeutil.Unchanged(w, r, httpx.TimeOf(phone.UpdatedAt)) {
		return
	}
	if phone.CertificateBound() {
		ctx := r.Context()
		err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
			if err := dbstore.ResetCertificate(ctx, tx, &phone, h.now()); err != nil {
				return err
			}
			return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "phone.certificate_reset", TargetType: "phone",
				TargetID: phone.ID, DepartmentID: phone.DepartmentID, Details: map[string]any{"mac": prov.FormatMAC(phone.MAC)}})
		})
		if err != nil {
			engineError(w, r, "reset phone certificate", err)
			return
		}
	}
	kit.OK(w, r, h.viewOf(r, phone))
}

func (h *handlers) window(w http.ResponseWriter, r *http.Request) {
	ph, ok := h.phone(w, r, "device.edit")
	if !ok || !h.mayHandOut(w, r, ph.Devices()...) {
		return
	}
	set, err := h.svc.Settings(r.Context())
	if err != nil {
		routeutil.Internal(w, r, "provisioning settings", err)
		return
	}
	lines, ok := h.countLogins(w, r, ph, siplogins.PhoneWindow)
	if !ok {
		return
	}
	h.svc.OpenWindow(set, &ph)
	ph.UpdatedAt = prov.NextPhoneVersion(ph.Version, h.now().UTC())
	if err := h.svc.Store.UpdatePhone(r.Context(), ph); err != nil {
		engineError(w, r, "window", err)
		return
	}
	h.audit(r, "phone.window_opened", ph, map[string]any{"until": ph.WindowUntil.UTC().Format(time.RFC3339), "lines": lines})
	kit.OK(w, r, h.viewOf(r, ph))
}

// configAnswer is the preview of a phone's files.
type configAnswer struct {
	Files []prov.RenderedFile `json:"files"`
}

func (h *handlers) config(w http.ResponseWriter, r *http.Request) {
	ph, ok := h.phone(w, r, "device.edit")
	if !ok {
		return
	}
	set, err := h.svc.Settings(r.Context())
	if err != nil {
		routeutil.Internal(w, r, "provisioning settings", err)
		return
	}
	// Keys show only the extensions the reader may see (#1052)
	hidden, err := h.keyHider(r)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	grants := authn.Grants(r)
	files, err := h.svc.PreviewFor(r.Context(), set, ph, &prov.Reader{Hidden: hidden,
		Devices: func(department int64) bool { return grants.HasIn("device.view", department) }})
	if err != nil {
		engineError(w, r, "preview", err)
		return
	}
	for _, f := range files {
		for i, text := range f.Warnings {
			if warning, ok := f.Coded[text]; ok {
				f.Warnings[i] = warningMessage(r, warning)
			}
		}
	}
	kit.OK(w, r, configAnswer{Files: files})
}

func (h *handlers) resync(w http.ResponseWriter, r *http.Request) { h.notify(w, r, false) }
func (h *handlers) reboot(w http.ResponseWriter, r *http.Request) { h.notify(w, r, true) }

func (h *handlers) notify(w http.ResponseWriter, r *http.Request, reboot bool) {
	ph, ok := h.phone(w, r, "device.edit")
	if !ok {
		return
	}
	ctx := r.Context()
	// The engine opens a short window bound to the phone's address before
	// the NOTIFY, and closes it again when the NOTIFY fails (#246)
	res, err := h.svc.ResyncPhone(ctx, ph, reboot)
	if err != nil {
		engineError(w, r, "notify", err)
		return
	}
	ph.WindowUntil, ph.WindowAddress = res.WindowUntil, res.WindowAddress
	details := map[string]any{"mac": prov.FormatMAC(ph.MAC), "window_opened": res.WindowOpened}
	if res.WindowOpened {
		details["window_until"] = res.WindowUntil.UTC().Format(time.RFC3339)
		details["window_address"] = res.WindowAddress
	}
	if reboot {
		h.audit(r, "phone.rebooted", ph, details)
	} else {
		h.audit(r, "phone.resynced", ph, details)
	}
	kit.OK(w, r, h.viewOf(r, ph))
}

func (h *handlers) redirect(w http.ResponseWriter, r *http.Request) {
	ph, ok := h.phone(w, r, "device.edit")
	if !ok || !h.mayHandOut(w, r, ph.Devices()...) {
		return
	}
	ctx := r.Context()
	set, err := h.svc.Settings(ctx)
	if err != nil {
		routeutil.Internal(w, r, "provisioning settings", err)
		return
	}
	// Counted before the service has the URL: a refused request sends nothing
	if _, ok := h.countLogins(w, r, ph, siplogins.PhoneWindow); !ok {
		return
	}
	// The service and the phone's row agree also when the browser is gone
	ctx = context.WithoutCancel(ctx)
	service, err := h.svc.Redirect(ctx, set, ph)
	if err != nil {
		if service != "" && prov.RedirectUnclear(err) {
			ph.Redirect = service
			h.takeRedirectBack(ctx, ph)
		}
		engineError(w, r, "redirect", err)
		return
	}
	ph.Redirect = service
	h.svc.OpenWindow(set, &ph)
	ph.UpdatedAt = prov.NextPhoneVersion(ph.Version, h.now().UTC())
	if err := h.svc.Store.UpdatePhone(ctx, ph); err != nil {
		h.takeRedirectBack(ctx, ph)
		engineError(w, r, "redirect", err)
		return
	}
	h.audit(r, "phone.redirect_set", ph, map[string]any{"mac": prov.FormatMAC(ph.MAC), "service": service})
	kit.OK(w, r, h.viewOf(r, ph))
}

// takeRedirectBack removes a phone from the redirect service that was told
// about it when the redirect is not written down, since a later
// delete would not know of it. One that is written down stays: another
// request saved it.
func (h *handlers) takeRedirectBack(ctx context.Context, ph prov.Phone) {
	cur, err := h.svc.Store.Phone(ctx, ph.ID)
	if err == nil && cur.Redirect == ph.Redirect && cur.MAC == ph.MAC {
		return
	}
	if err == nil || errors.Is(err, prov.ErrNotFound) {
		err = h.svc.Unredirect(ctx, ph)
	}
	if err != nil {
		logging.Logf("provisioning", "WARN: %s may still be at its redirect service: %v", ph, err)
	}
}

func (h *handlers) unredirect(w http.ResponseWriter, r *http.Request) {
	ph, ok := h.phone(w, r, "device.edit")
	if !ok {
		return
	}
	if err := h.svc.Unredirect(r.Context(), ph); err != nil {
		engineError(w, r, "redirect", err)
		return
	}
	service := ph.Redirect
	ph.Redirect = ""
	ph.UpdatedAt = prov.NextPhoneVersion(ph.Version, h.now().UTC())
	if err := h.svc.Store.UpdatePhone(r.Context(), ph); err != nil {
		engineError(w, r, "redirect", err)
		return
	}
	h.audit(r, "phone.redirect_removed", ph, map[string]any{"mac": prov.FormatMAC(ph.MAC), "service": service})
	kit.OK(w, r, h.viewOf(r, ph))
}

// fetchView is a line of the fetch log.
type fetchView struct {
	ID           string     `json:"id"`
	At           httpx.Time `json:"at"`
	PhoneID      *string    `json:"phone_id"`
	DepartmentID *string    `json:"department_id"`
	MAC          string     `json:"mac"`
	Address      string     `json:"address"`
	UserAgent    string     `json:"user_agent"`
	File         string     `json:"file"`
	Status       int        `json:"status"`
	Result       string     `json:"result"`
	Reason       string     `json:"reason"`
	Secure       bool       `json:"secure"`
	Certificate  string     `json:"certificate"`
	// IdentityChanged marks a fetch whose identification differs from the
	// phone's last one (decision P98)
	IdentityChanged bool `json:"identity_changed"`
}

func fetchViewOf(f prov.Fetch) fetchView {
	v := fetchView{ID: f.ID, At: httpx.TimeOf(f.At), Address: f.Address, UserAgent: f.UserAgent,
		File: f.File, Status: f.Status, Result: f.Result, Reason: f.Reason, Secure: f.Secure, Certificate: f.Certificate,
		IdentityChanged: f.IdentityChanged}
	if f.MAC != "" {
		v.MAC = prov.FormatMAC(f.MAC)
	}
	if f.PhoneID != "" {
		id := f.PhoneID
		v.PhoneID = &id
	}
	if f.DepartmentID != 0 {
		id := routeutil.IDText(f.DepartmentID)
		v.DepartmentID = &id
	}
	return v
}

func (h *handlers) fetchPage(w http.ResponseWriter, r *http.Request, f prov.FetchFilter) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	scope := authn.Grants(r).Scope("device.view")
	f.AllDepartments, f.Departments = scope.All, scope.IDs
	items, total, err := h.svc.Store.Fetches(r.Context(), f, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "fetches", err)
		return
	}
	out := make([]fetchView, 0, len(items))
	for _, x := range items {
		out = append(out, fetchViewOf(x))
	}
	kit.OK(w, r, kit.Page[fetchView]{Items: out, Total: total, Limit: limit, Offset: offset})
}

func (h *handlers) fetches(w http.ResponseWriter, r *http.Request) {
	ph, ok := h.phone(w, r, "device.view")
	if !ok {
		return
	}
	h.fetchPage(w, r, prov.FetchFilter{PhoneID: ph.ID})
}

// allFetches is the whole fetch log: lines of unknown phones only for a
// system role, the rest by department.
func (h *handlers) allFetches(w http.ResponseWriter, r *http.Request) {
	f := prov.FetchFilter{}
	if v := r.URL.Query().Get("since"); v != "" {
		at, err := time.Parse(time.RFC3339Nano, v)
		if err != nil {
			routeutil.BadFilter(w, r, "since")
			return
		}
		f.Since = at
	}
	h.fetchPage(w, r, f)
}

// discoveredView is a phone that asked over SIP PnP.
type discoveredView struct {
	MAC      string     `json:"mac"`
	Vendor   string     `json:"vendor"`
	Model    string     `json:"model"`
	Firmware string     `json:"firmware"`
	Address  string     `json:"address"`
	At       httpx.Time `json:"at"`
	// ModelID is the catalog model the phone says it is, null when it
	// names none NeoPBX knows.
	ModelID *string `json:"model_id"`
	// PhoneID is the phone with this MAC address, null for none yet.
	PhoneID *string `json:"phone_id"`
}

// discovered lists the phones that asked over SIP PnP. They belong to no
// department until an admin adds them, so only a system role sees them.
func (h *handlers) discovered(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	if !authn.Grants(r).Scope("device.view").All {
		routeutil.ForbiddenServer(w, r, "device.view")
		return
	}
	var all []discoveredView
	for _, p := range h.svc.PnP.Seen() {
		v := discoveredView{MAC: prov.FormatMAC(p.MAC), Vendor: p.Vendor, Model: p.Model, Firmware: p.Firmware, Address: p.Address, At: httpx.TimeOf(p.At)}
		if m := h.svc.Catalog.DiscoveredModel(p.Vendor, p.Model); m != nil {
			v.ModelID = &m.ID
		}
		if ph, err := h.svc.Store.PhoneByMAC(r.Context(), p.MAC); err == nil {
			id := ph.ID
			v.PhoneID = &id
		}
		all = append(all, v)
	}
	kit.OK(w, r, kit.Page[discoveredView]{Items: pageOf(all, limit, offset), Total: len(all), Limit: limit, Offset: offset})
}

// newDeviceExtension reads the extension a new device is made on: it
// must exist and device.edit must reach its department.
func (h *handlers) newDeviceExtension(w http.ResponseWriter, r *http.Request, in newDeviceInput) (calling.Extension, bool) {
	var x calling.Extension
	id, err := strconv.ParseInt(in.ExtensionID, 10, 64)
	if err != nil {
		// No id of an extension: the same answer as an unknown one.
		err = calling.ErrExtensionNotFound
	} else if h.d.Store != nil {
		x, err = calling.GetExtension(r.Context(), h.d.Store, id)
	}
	if err != nil && !errors.Is(err, calling.ErrExtensionNotFound) {
		routeutil.Internal(w, r, "extension", err)
		return x, false
	}
	if err != nil || h.d.Calling == nil || !authn.Grants(r).HasIn("device.edit", x.DepartmentID) {
		fail(w, r, http.StatusBadRequest, "api_errors.phone_device_not_found", "device_not_found", nil)
		return x, false
	}
	if err := doors.MayActFor(r.Context(), h.d.Store, x.ID); err != nil {
		engineError(w, r, "doors", err)
		return x, false
	}
	return x, true
}

// mayHandOut refuses to put the logins of these devices on a phone, or to
// show them, while one of their extensions opens a door the account may not
// set up (doors.MayActFor).
func (h *handlers) mayHandOut(w http.ResponseWriter, r *http.Request, devices ...string) bool {
	if h.d.Store == nil {
		return true
	}
	for _, device := range devices {
		id, err := strconv.ParseInt(device, 10, 64)
		if err != nil {
			continue
		}
		dev, err := calling.GetDevice(r.Context(), h.d.Store, id)
		if errors.Is(err, calling.ErrDeviceNotFound) {
			continue
		}
		if err == nil {
			err = doors.MayActFor(r.Context(), h.d.Store, dev.ExtensionID)
		}
		if err != nil {
			engineError(w, r, "doors", err)
			return false
		}
	}
	return true
}

// makeDevice makes the desk phone device of a new phone. Its SIP
// password goes to the phone by provisioning and is never answered.
func (h *handlers) makeDevice(r *http.Request, x calling.Extension, name string) (int64, error) {
	// The device gets the phones' transport; the phone's files then
	// follow the device (#436)
	set, err := h.svc.Settings(r.Context())
	if err != nil {
		return 0, err
	}
	var id int64
	err = h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		var err error
		id, err = h.makeDeviceInTx(r, tx, x, name, set.Transport)
		return err
	})
	return id, err
}

func (h *handlers) makeDeviceInTx(r *http.Request, tx *store.Tx, ext calling.Extension, name, transport string) (int64, error) {
	var department int64
	err := tx.QueryRow(r.Context(), `SELECT department_id FROM extensions WHERE id = ?`+tx.Pick("", " FOR UPDATE"), ext.ID).Scan(&department)
	if err != nil {
		return 0, err
	}
	if department != ext.DepartmentID {
		return 0, prov.ErrPhoneChanged
	}
	id, _, err := h.d.Calling.CreateDevice(r.Context(), tx, calling.Device{ExtensionID: ext.ID, Name: name, Enabled: true,
		Kind: calling.DeviceDeskPhone, Transport: transport})
	if err != nil {
		return 0, err
	}
	return id, auditlog.Write(r.Context(), tx, authn.Actor(r), auditlog.Entry{Action: "device.created", TargetType: "device",
		TargetID: strconv.FormatInt(id, 10), DepartmentID: department,
		Details: map[string]any{"extension": ext.Number, "name": name, "kind": calling.DeviceDeskPhone, "for_phone": true}})
}

// dropDevice removes the device a refused phone was to use.
func (h *handlers) dropDevice(r *http.Request, x calling.Extension, id int64) {
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		if err := h.d.Calling.DeleteDevice(r.Context(), tx, signinproof.Proof{}, id); err != nil {
			return err
		}
		return auditlog.Write(r.Context(), tx, authn.Actor(r), auditlog.Entry{Action: "device.deleted", TargetType: "device",
			TargetID: strconv.FormatInt(id, 10), DepartmentID: x.DepartmentID, Details: map[string]any{"reason": "phone_refused"}})
	})
	if err != nil {
		logging.Logf("provisioning", "ERROR: the device %d of a refused phone stays: %v", id, err)
	}
}

// lineDevice is the device a line's login belongs to: its SIP user is the
// device's endpoint, dev-<id> (decision P8).
func lineDevice(l prov.Line) string {
	return strings.TrimPrefix(l.User, "dev-")
}

// countLine counts one login a change puts into the phone's file: a
// handset on a base, another device on the phone. The caller notes the
// device with logins.Added once the change stands. Past the limit it
// answers 429, writes the refusal to the audit log and returns false.
func (h *handlers) countLine(w http.ResponseWriter, r *http.Request, ph prov.Phone) bool {
	if !h.logins.Logins(w, r, siplogins.PhoneLine, 1) {
		h.audit(r, "phone.secrets_refused", ph, map[string]any{"mac": prov.FormatMAC(ph.MAC), "what": string(siplogins.PhoneLine),
			"lines": 1, "per_hour": siplogins.LoginsPerHour})
		return false
	}
	return true
}

// countLogins counts the SIP logins of the phone's file for the account
// that acts, once per device the file can hold, when the request hands out
// a way to the file: its URL, its QR code or its window (decision P98).
// The devices are the phone's own and its handsets', also one that is
// switched off or that the file leaves out for now, since the file writes
// it as soon as that changes. lines is how many it counted, 0 for a phone
// whose devices the account got this hour or that has none. Past the limit
// it answers 429, writes the refusal to the audit log and returns false.
func (h *handlers) countLogins(w http.ResponseWriter, r *http.Request, ph prov.Phone, a siplogins.Action) (int, bool) {
	return h.countChange(w, r, ph, a, "")
}

// countChange is countLogins for a change that also puts the device added on
// the phone, which counts once as in countLine.
func (h *handlers) countChange(w http.ResponseWriter, r *http.Request, ph prov.Phone, a siplogins.Action, added string) (int, bool) {
	devices := ph.Devices()
	ok, counted := h.logins.Change(w, r, a, added, devices)
	if !ok {
		h.audit(r, "phone.secrets_refused", ph, map[string]any{"mac": prov.FormatMAC(ph.MAC), "what": string(a), "lines": len(devices),
			"per_hour": siplogins.LoginsPerHour})
	}
	return counted, ok
}
