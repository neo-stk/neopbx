package provisioning

import (
	"cmp"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/people"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	prov "github.com/neodeskapp/neopbx/neopbx-server/provisioning"

	"golang.org/x/text/language"
	"golang.org/x/text/language/display"
)

// The ways a desk phone is set up.
const (
	// SetupAutomatic: NeoPBX provisions the phone by its MAC address (a
	// row of phones).
	SetupAutomatic = "automatic"
	// SetupManual: somebody typed the SIP login into the phone; a desk
	// phone or adapter device of an extension that no phone row uses.
	SetupManual = "manual"
)

// manualKinds are the device kinds that are a desk phone set up by hand
// when no provisioned phone uses the device: what "Add a device" on a
// person's page makes by default, and an analogue adapter. A softphone
// ("sip"), the web caller and the apps are not desk phones.
var manualKinds = []string{"desk_phone", "adapter"}

// deskPhoneView is one desk phone in the list, set up either way.
type deskPhoneView struct {
	Setup string `json:"setup"`
	// PhoneID is the provisioned phone, null for one set up by hand.
	PhoneID *string `json:"phone_id"`
	// DeviceID is the SIP device the phone registers as; null only for a
	// provisioned phone that has none yet.
	DeviceID        *string `json:"device_id"`
	DeviceName      string  `json:"device_name"`
	Model           string  `json:"model"`
	Vendor          string  `json:"vendor"`
	MAC             string  `json:"mac"`
	ExtensionNumber string  `json:"extension_number"`
	ExtensionName   string  `json:"extension_name"`
	DepartmentID    *string `json:"department_id"`
	// Registration is online, offline or unknown (no link to Asterisk),
	// as on a person's page; unknown for a phone without a device.
	Registration       string      `json:"registration"`
	LoginChangePending bool        `json:"login_change_pending,omitempty"`
	LastFetchAt        *httpx.Time `json:"last_fetch_at"`
	// Warnings are what an admin should change for the phone to sound
	// right, left out without any.
	Warnings []phoneWarning `json:"warnings,omitempty"`

	phone *prov.Phone
}

// phoneWarning is a prov.Warning in the reader's language.
type phoneWarning struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// warnings are what an admin should act on for a phone (ListWarnings).
func (h *handlers) warnings(r *http.Request, set prov.Settings, ph prov.Phone) (out []phoneWarning) {
	for _, w := range h.svc.ListWarnings(r.Context(), set, ph) {
		out = append(out, phoneWarning{Code: w.Code, Message: warningMessage(r, w)})
	}
	return out
}

func warningMessage(r *http.Request, w prov.Warning) string {
	vars := kit.Vars{}
	for k, v := range w.Vars {
		if k == "country" {
			v = countryName(kit.Lang(r), v)
		}
		vars[k] = v
	}
	return kit.T(r, "server.provisioning.warning."+w.Code, vars)
}

// countryName is a country's name in a language of the console, its code
// where there is none.
func countryName(lang, code string) string {
	region, err := language.ParseRegion(code)
	if err != nil {
		return code
	}
	if lang == "nb" {
		// The package has Norwegian as "no" and gives Danish names for "nb"
		lang = "no"
	}
	for _, l := range []string{lang, "en"} {
		if names := display.Regions(language.Make(l)); names != nil {
			if name := names.Name(region); name != "" {
				return name
			}
		}
	}
	return code
}

// deskPhones lists every desk phone the permission reaches: the
// provisioned phones and the desk phone and adapter devices no phone uses,
// in one list ordered by extension number. The filters are setup
// (automatic, manual), vendor (a catalog vendor; manual phones have none)
// and search (MAC in any form, extension number and name, device name,
// model).
func (h *handlers) deskPhones(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	q := r.URL.Query()
	setup, vendor := q.Get("setup"), q.Get("vendor")
	if setup != "" && setup != SetupAutomatic && setup != SetupManual {
		routeutil.BadFilter(w, r, "setup")
		return
	}
	if vendor != "" && h.svc.Catalog.Vendor(vendor) == nil {
		routeutil.BadFilter(w, r, "vendor")
		return
	}
	scope := authn.Grants(r).Scope("device.view")
	f := prov.PhoneFilter{Vendor: vendor}
	if scope.All {
		f.AllDepartments = true
	} else {
		f.Departments = append([]int64{}, scope.IDs...)
	}
	phones, _, err := h.svc.Store.Phones(r.Context(), f, 1<<20, 0)
	if err != nil {
		routeutil.Internal(w, r, "phones", err)
		return
	}
	engine, online, err := people.EngineState(h.d.PBX)
	if err != nil {
		routeutil.Internal(w, r, "registrations", err)
		return
	}
	registration := func(deviceID string) string {
		switch {
		case deviceID == "" || engine != "connected":
			return "unknown"
		case online[astconf.DeviceEndpoint(deviceID)]:
			return "online"
		}
		return "offline"
	}

	pending := map[string]bool{}
	if h.d.Store != nil {
		cond, args := scope.SQL("e.department_id")
		rows, err := h.d.Store.Query(r.Context(), `SELECT d.id FROM devices d JOIN extensions e ON e.id = d.extension_id
			WHERE d.login_change <> '' AND `+cond, args...)
		if err != nil {
			routeutil.Internal(w, r, "phone login changes", err)
			return
		}
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				routeutil.Internal(w, r, "phone login changes", err)
				return
			}
			pending[routeutil.IDText(id)] = true
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			routeutil.Internal(w, r, "phone login changes", err)
			return
		}
	}
	var all []deskPhoneView
	used := map[string]bool{}
	for _, ph := range phones {
		// A DECT base's handsets use their own devices: they are part of the
		// base, not desk phones set up by hand
		waiting := false
		for _, device := range ph.Devices() {
			used[device] = true
			waiting = waiting || pending[device]
		}
		if setup == SetupManual {
			continue
		}
		v := deskPhoneView{Setup: SetupAutomatic, PhoneID: &ph.ID, DeviceName: ph.DeviceName, Model: ph.Model,
			MAC: prov.FormatMAC(ph.MAC), ExtensionNumber: ph.ExtensionNumber, ExtensionName: ph.ExtensionName,
			Registration: registration(ph.DeviceID), LoginChangePending: waiting, phone: &ph}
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
		if ph.LastFetch != nil {
			at := httpx.TimeOf(ph.LastFetch.At)
			v.LastFetchAt = &at
		}
		all = append(all, v)
	}
	if setup != SetupAutomatic && vendor == "" {
		manual, err := h.manualDeskPhones(r, scope)
		if err != nil {
			routeutil.Internal(w, r, "desk phone devices", err)
			return
		}
		for _, v := range manual {
			if used[*v.DeviceID] {
				continue
			}
			v.Registration = registration(*v.DeviceID)
			v.LoginChangePending = pending[*v.DeviceID]
			all = append(all, v)
		}
	}
	if s := strings.ToLower(strings.TrimSpace(q.Get("search"))); s != "" {
		mac := macSearch(s)
		all = slices.DeleteFunc(all, func(v deskPhoneView) bool {
			model := ""
			if m := h.svc.Catalog.Model(v.Model); m != nil {
				model = strings.ToLower(m.Name)
			}
			return !(mac != "" && v.MAC != "" && strings.Contains(macSearch(v.MAC), mac) ||
				strings.Contains(strings.ToLower(v.ExtensionNumber), s) ||
				strings.Contains(strings.ToLower(v.ExtensionName), s) ||
				strings.Contains(strings.ToLower(v.DeviceName), s) ||
				model != "" && strings.Contains(model, s))
		})
	}
	slices.SortStableFunc(all, compareDeskPhones)
	page := []deskPhoneView{}
	if offset < len(all) {
		page = all[offset:min(offset+limit, len(all))]
	}
	set, err := h.svc.Settings(r.Context())
	if err != nil {
		routeutil.Internal(w, r, "provisioning settings", err)
		return
	}
	for i := range page {
		if page[i].phone == nil {
			continue
		}
		page[i].Warnings = h.warnings(r, set, *page[i].phone)
	}
	kit.OK(w, r, kit.Page[deskPhoneView]{Items: page, Total: len(all), Limit: limit, Offset: offset})
}

// compareDeskPhones orders by extension number (as a number where both
// are digits), phones without an extension last, then by setup and id.
func compareDeskPhones(a, b deskPhoneView) int {
	if (a.ExtensionNumber == "") != (b.ExtensionNumber == "") {
		if a.ExtensionNumber == "" {
			return 1
		}
		return -1
	}
	if c := cmp.Compare(len(a.ExtensionNumber), len(b.ExtensionNumber)); c != 0 && allDigits(a.ExtensionNumber) && allDigits(b.ExtensionNumber) {
		return c
	}
	if c := strings.Compare(a.ExtensionNumber, b.ExtensionNumber); c != 0 {
		return c
	}
	if c := strings.Compare(a.Setup, b.Setup); c != 0 {
		return c
	}
	return cmp.Compare(idNumber(a), idNumber(b))
}

func allDigits(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}

func idNumber(v deskPhoneView) int64 {
	id := v.DeviceID
	if v.PhoneID != nil {
		id = v.PhoneID
	}
	if id == nil {
		return 0
	}
	n, _ := strconv.ParseInt(*id, 10, 64)
	return n
}

// manualDeskPhones reads the desk phone and adapter devices in scope.
func (h *handlers) manualDeskPhones(r *http.Request, scope interface {
	SQL(string) (string, []any)
}) ([]deskPhoneView, error) {
	cond, args := scope.SQL("e.department_id")
	args = append(args, manualKinds[0], manualKinds[1])
	rows, err := h.d.Store.Query(r.Context(), `SELECT d.id, d.name, e.number, e.name, e.department_id
		FROM devices d JOIN extensions e ON e.id = d.extension_id
		WHERE `+cond+` AND d.kind IN (?, ?) ORDER BY d.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []deskPhoneView
	for rows.Next() {
		var id, dept int64
		v := deskPhoneView{Setup: SetupManual}
		if err := rows.Scan(&id, &v.DeviceName, &v.ExtensionNumber, &v.ExtensionName, &dept); err != nil {
			return nil, err
		}
		devID, deptID := routeutil.IDText(id), routeutil.IDText(dept)
		v.DeviceID, v.DepartmentID = &devID, &deptID
		out = append(out, v)
	}
	return out, rows.Err()
}
