package calling

import (
	"errors"
	"net"
	"net/http"
	"net/url"
	"strconv"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// The routes the console's extension pages need on top of the core:
// a check of a bulk request without making anything, the registration
// state of devices, and a department's number space with its free runs.

func (h *handlers) registerPages() {
	d := h.d
	d.Router.Post("/api/extensions/bulk/check", h.checkBulk, d.RequirePermission("extension.edit"))
	d.Router.Get("/api/devices/registrations", h.deviceRegistrations, d.RequirePermission("device.view"))
	d.Router.Get("/api/numbers/space", h.numberSpace, d.RequirePermission("extension.view"))
}

// extensionFilter reads the filters of GET /api/extensions; ok is false
// for one that does not read.
func extensionFilter(r *http.Request) (calling.ExtensionFilter, bool) {
	q := r.URL.Query()
	f := calling.ExtensionFilter{Search: q.Get("q")}
	for name, into := range map[string]*int64{"department_id": &f.DepartmentID, "account_id": &f.AccountID} {
		if v := q.Get(name); v != "" {
			id, ok := routeutil.ParseID(v)
			if !ok {
				return f, false
			}
			*into = id
		}
	}
	for name, into := range map[string]**bool{"enabled": &f.Enabled, "linked": &f.Linked} {
		if v := q.Get(name); v != "" {
			b, err := strconv.ParseBool(v)
			if err != nil {
				return f, false
			}
			*into = &b
		}
	}
	return f, true
}

// numberFilter reads the filters of GET /api/numbers.
func numberFilter(r *http.Request) (calling.NumberFilter, bool) {
	q := r.URL.Query()
	f := calling.NumberFilter{Search: q.Get("q"), Kind: q.Get("kind")}
	if v := q.Get("department_id"); v != "" {
		id, ok := routeutil.ParseID(v)
		if !ok {
			return f, false
		}
		f.DepartmentID = id
	}
	return f, true
}

// didDestinationFilter reads destination_kind and destination_id of
// GET /api/dids: ok says both were given, valid is false when only one
// was or the kind is unknown.
func didDestinationFilter(r *http.Request) (dest calling.Destination, ok, valid bool) {
	q := r.URL.Query()
	dest = calling.Destination{Kind: q.Get("destination_kind"), ID: q.Get("destination_id")}
	if dest.IsZero() {
		return dest, false, true
	}
	if dest.Kind == "" || dest.ID == "" {
		return dest, false, false
	}
	for _, k := range calling.DestinationKinds() {
		if k == dest.Kind {
			return dest, true, true
		}
	}
	return dest, false, false
}

func (h *handlers) listDIDsTo(w http.ResponseWriter, r *http.Request, dest calling.Destination, limit, offset int) {
	items, total, err := calling.ListDIDsTo(r.Context(), h.d.Store, authn.Grants(r).Scope("number.view"), dest, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	h.answerDIDs(w, r, items, total, limit, offset)
}

// bulkVerdict is what a bulk request would do with one item.
type bulkVerdict struct {
	Index  int    `json:"index"`
	Number string `json:"number"`
	OK     bool   `json:"ok"`
	Code   string `json:"code"`
	Error  string `json:"error"`
}

type bulkCheck struct {
	Items []bulkVerdict `json:"items"`
	Valid int           `json:"valid"`
}

// errCheckOnly ends the transaction of a check, so nothing it made stays.
var errCheckOnly = errors.New("check only")

// checkBulk answers, for every item of a bulk request, whether
// POST /api/extensions/bulk would make it and why not. It makes the items
// one after the other in a transaction it then rolls back, so an item
// that repeats an earlier one's number is refused like in the real
// request. It changes nothing and writes no audit entry.
func (h *handlers) checkBulk(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Items []extensionFields `json:"items"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	if len(in.Items) == 0 || len(in.Items) > maxBulk {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.bulk_size", "bulk_size")
		return
	}
	g := authn.Grants(r)
	out := bulkCheck{Items: make([]bulkVerdict, 0, len(in.Items))}
	refuse := func(v *bulkVerdict, code, key string) {
		v.Code, v.Error = code, kit.T(r, key, nil)
	}
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		for i, f := range in.Items {
			v := bulkVerdict{Index: i}
			if f.Number != nil {
				v.Number = *f.Number
			}
			x, err := h.newExtension(r, f)
			switch {
			case err != nil:
			case !g.HasIn("extension.edit", x.DepartmentID):
				refuse(&v, "permission_denied", "api_errors.not_allowed_here")
				out.Items = append(out.Items, v)
				continue
			default:
				_, err = h.s.CreateExtension(r.Context(), tx, x)
			}
			if err != nil {
				p, ok := calling.AsProblem(err)
				if !ok {
					return err
				}
				refuse(&v, p.Code, "api_errors."+p.Code)
			} else {
				v.OK = true
				out.Valid++
			}
			out.Items = append(out.Items, v)
		}
		return errCheckOnly
	})
	if err != nil && !errors.Is(err, errCheckOnly) {
		routeutil.Internal(w, r, "check", err)
		return
	}
	kit.OK(w, r, out)
}

// registration is a device's registration as the engine knows it.
type registration struct {
	DeviceID string `json:"device_id"`
	// State is online (registered), offline, or unknown while the server
	// has no connection to Asterisk.
	State string `json:"state"`
}

type registrations struct {
	// Asterisk is off (the server runs without it), connected or
	// disconnected.
	Asterisk string         `json:"asterisk"`
	Items    []registration `json:"items"`
}

// deviceRegistrations answers whether the devices in scope, of one
// extension with extension_id, are registered. It reads the link's state,
// which follows Asterisk's endpoint events, so a page can ask every few
// seconds.
func (h *handlers) deviceRegistrations(w http.ResponseWriter, r *http.Request) {
	var ext int64
	if v := r.URL.Query().Get("extension_id"); v != "" {
		var ok bool
		if ext, ok = routeutil.ParseID(v); !ok {
			routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.filter_invalid", "filter_invalid")
			return
		}
	}
	devices, _, err := calling.ListDevices(r.Context(), h.d.Store, authn.Grants(r).Scope("device.view"), ext, 100000, 0)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	names := make([]string, len(devices))
	for i, d := range devices {
		names[i] = d.Username
	}
	out := registrations{Asterisk: "off", Items: make([]registration, 0, len(devices))}
	online, connected, err := h.d.PBX.Registered(names)
	switch {
	case errors.Is(err, pbx.ErrOff):
	case err != nil:
		routeutil.Internal(w, r, "registrations", err)
		return
	case connected:
		out.Asterisk = "connected"
	default:
		out.Asterisk = "disconnected"
	}
	for _, d := range devices {
		state := "unknown"
		if out.Asterisk == "connected" {
			state = "offline"
			if online[d.Username] {
				state = "online"
			}
		}
		out.Items = append(out.Items, registration{DeviceID: idText(d.ID), State: state})
	}
	kit.OK(w, r, out)
}

func (h *handlers) numberSpace(w http.ResponseWriter, r *http.Request) {
	dept, err := h.departmentFor(r, r.URL.Query().Get("department_id"))
	if err != nil {
		problem(w, r, err)
		return
	}
	// The runs of free numbers are paged within the answer (#373): the
	// answer is a record, so its paging has names of its own.
	limit, offset := 100, 0
	q := r.URL.Query()
	badPage := func() {
		kit.FailCode(w, r, http.StatusBadRequest, kit.T(r, "api_errors.invalid_page", nil), "invalid_page")
	}
	if v := q.Get("runs_limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 1000 {
			badPage()
			return
		}
		limit = n
	}
	if v := q.Get("runs_offset"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			badPage()
			return
		}
		offset = n
	}
	// A department the permission does not reach is not there (P23), as
	// one that does not exist.
	notFound := func() {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.department_not_found", "department_not_found")
	}
	if !authn.Grants(r).HasIn("extension.view", dept) {
		notFound()
		return
	}
	sp, err := calling.FreeSpace(r.Context(), h.d.Store, dept, limit, offset)
	if errors.Is(err, calling.ErrDepartmentInvalid) {
		notFound()
		return
	}
	if err != nil {
		fail(w, r, "space", err)
		return
	}
	kit.OK(w, r, sp)
}

// deviceSecret is a device with its SIP password, answered only by the
// create, regenerate and reveal routes, and where a device that is set up
// by hand registers: the server's name and the port of its transport (0
// for WebSocket, which goes through the console's own address).
type deviceSecret struct {
	calling.Device
	Password string `json:"sip_password"`
	Server   string `json:"sip_server"`
	Port     int    `json:"sip_port"`
}

func (h *handlers) secret(r *http.Request, dev calling.Device, password string) deviceSecret {
	s := deviceSecret{Device: dev, Password: password, Server: h.sipServer(r)}
	if cfg := h.d.Config; cfg != nil {
		switch astconf.Transport(dev.Transport) {
		case astconf.TransportUDP, astconf.TransportTCP:
			s.Port = cfg.SIPPort
		case astconf.TransportTLS:
			s.Port = cfg.SIPTLSPort
		}
	}
	return s
}

// sipServer is the name devices register at: the host of the console's
// public address, else the external address of the NAT settings, else
// the host this request came to.
func (h *handlers) sipServer(r *http.Request) string {
	if set, err := h.a.Settings(r.Context()); err == nil && set.PublicURL != "" {
		if u, err := url.Parse(set.PublicURL); err == nil && u.Hostname() != "" {
			return u.Hostname()
		}
	}
	if cfg := h.d.Config; cfg != nil && cfg.ExternalAddress != "" {
		return cfg.ExternalAddress
	}
	host := kit.Host(r)
	if hn, _, err := net.SplitHostPort(host); err == nil {
		return hn
	}
	return host
}
