// Package sites holds the routes of remote sites and their gateways
// (docs/sbc.md): the sites, a site's pairing code, its devices, the phones
// seen there and the tunnel's state, the route a gateway redeems its code
// at, and the tunnel's WebSocket. Sites belong to the whole server like
// bridges: reading needs trunk.view, every change trunk.edit from a system
// role; giving a site a device also needs device.edit in the device's
// department. A pairing code lets a machine into the server, so a browser
// session gets one only after a step-up; an API token without (decision
// P26).
package sites

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net"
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
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/ws"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/productversion"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
	"github.com/neodeskapp/neopbx/neopbx-server/sbc"
	"github.com/neodeskapp/neopbx/neopbx-server/sites"
)

type handlers struct {
	d   *kit.Deps
	a   *authn.Service
	svc *sites.Service
}

// Register adds the group's routes and the tunnel's socket.
func Register(d *kit.Deps, a *authn.Service) {
	if d.Store == nil {
		return
	}
	if d.Sites == nil {
		d.Sites = sites.New(sites.Options{DB: d.Store, Pins: func() []string { return Pins(d) }})
	}
	h := &handlers{d: d, a: a, svc: d.Sites}
	d.Router.Get("/api/sites", h.list, d.RequirePermission("trunk.view"))
	d.Router.Post("/api/sites", h.create, d.RequirePermission("trunk.edit"))
	d.Router.Post(sbc.PairPath, h.pair, d.Limits.Login.Middleware)
	d.Router.Get("/api/sites/countries", h.countries, d.RequirePermission("trunk.view"))
	d.Router.Get("/api/sites/{id}", h.get, d.RequirePermission("trunk.view"))
	d.Router.Patch("/api/sites/{id}", h.update, d.RequirePermission("trunk.edit"))
	d.Router.Delete("/api/sites/{id}", h.remove, d.RequirePermission("trunk.edit"))
	d.Router.Post("/api/sites/{id}/code", h.code, d.RequirePermission("trunk.edit"))
	d.Router.Post("/api/sites/{id}/unpair", h.unpair, d.RequirePermission("trunk.edit"))
	d.Router.Put("/api/sites/{id}/emergency-line", h.setLine, d.RequirePermission("trunk.edit"))
	d.Router.Delete("/api/sites/{id}/emergency-line", h.removeLine, d.RequirePermission("trunk.edit"))
	d.Router.Post("/api/sites/{id}/emergency-line/test", h.testLine, d.RequirePermission("trunk.edit"))
	d.Router.Get("/api/sites/{id}/status", h.status, d.RequirePermission("trunk.view"))
	d.Router.Get("/api/sites/{id}/devices", h.devices, d.RequirePermission("trunk.view"))
	d.Router.Put("/api/sites/{id}/devices", h.setDevices, d.RequirePermission("trunk.edit"))
	d.Router.Get("/api/sites/{id}/phones", h.phones, d.RequirePermission("trunk.view"))
	d.Router.Get("/api/sites/{id}/discovered", h.discovered, d.RequirePermission("trunk.view"))
	if d.Sockets != nil {
		d.Sockets.HandleLate(sbc.SocketPath, h.socket)
	}
}

// Pins are the pins of the server's current certificate.
func Pins(d *kit.Deps) []string {
	if d.Certs == nil {
		return []string{}
	}
	b, _ := d.Certs.Active()
	if b == nil {
		return []string{}
	}
	return PinsOfPEM(b.CertPEM)
}

// PinsOfPEM is the pin of the first certificate of a PEM chain.
func PinsOfPEM(chain []byte) []string {
	block, _ := pem.Decode(chain)
	if block == nil {
		return []string{}
	}
	c, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return []string{}
	}
	return []string{sbc.PinOf(c)}
}

func fail(w http.ResponseWriter, r *http.Request, where string, err error) {
	if p, ok := calling.AsProblem(err); ok {
		routeutil.Fail(w, r, p.Status, "api_errors."+p.Code, p.Code)
		return
	}
	routeutil.Internal(w, r, where, err)
}

func idText(id int64) string { return strconv.FormatInt(id, 10) }

func system(w http.ResponseWriter, r *http.Request, permission string) bool {
	if !authn.Grants(r).Scope(permission).All {
		routeutil.ForbiddenServer(w, r, permission)
		return false
	}
	return true
}

func dept(s sites.Site) int64 {
	if s.DepartmentID == nil {
		return 0
	}
	return *s.DepartmentID
}

func audit(r *http.Request, tx *store.Tx, e auditlog.Entry) error {
	return auditlog.Write(r.Context(), tx, authn.Actor(r), e)
}

// visible: a site of a department is seen by the accounts whose
// trunk.view reaches it; one without by every account with trunk.view.
func visible(r *http.Request, s sites.Site) bool {
	g := authn.Grants(r)
	return g.Scope("trunk.view").All || s.DepartmentID == nil || g.HasIn("trunk.view", *s.DepartmentID)
}

func (h *handlers) site(w http.ResponseWriter, r *http.Request) (sites.Site, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		fail(w, r, "", sites.ErrNotFound)
		return sites.Site{}, false
	}
	s, err := sites.Get(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return s, false
	}
	if !visible(r, s) {
		fail(w, r, "", sites.ErrNotFound)
		return s, false
	}
	h.svc.Fill(&s)
	return s, true
}

func (h *handlers) reread(w http.ResponseWriter, r *http.Request, id int64) (sites.Site, bool) {
	s, err := sites.Get(r.Context(), h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return s, false
	}
	h.svc.Fill(&s)
	return s, true
}

func (h *handlers) write(w http.ResponseWriter, r *http.Request, where string, fn func(tx *store.Tx) error) bool {
	if err := h.d.Store.InTx(r.Context(), fn); err != nil {
		fail(w, r, where, err)
		return false
	}
	return true
}

// changed tells the relay and Asterisk that the sites' devices changed.
func (h *handlers) changed() {
	h.svc.Invalidate()
	if h.d.Calling != nil {
		h.d.Calling.Changed()
	}
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 100, 1000)
	if !ok {
		return
	}
	all, err := sites.List(r.Context(), h.d.Store, authn.Grants(r).Scope("trunk.view"))
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	total := len(all)
	offset = min(offset, total)
	end := min(offset+limit, total)
	page := all[offset:end]
	for i := range page {
		h.svc.Fill(&page[i])
	}
	kit.OK(w, r, kit.Page[sites.Site]{Items: page, Total: total, Limit: limit, Offset: offset})
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	if s, ok := h.site(w, r); ok {
		kit.OK(w, r, s)
	}
}

// fields are what a request may set; nil leaves a value as it is.
type fields struct {
	Name         *string `json:"name"`
	DepartmentID *string `json:"department_id"`
	Country      *string `json:"country"`
	// EmergencyCallerID is the site's emergency caller ID (#1859); ""
	// clears it.
	EmergencyCallerID *string       `json:"emergency_caller_id"`
	Enabled           *bool         `json:"enabled"`
	Settings          *sbc.Settings `json:"settings"`
}

func (f fields) apply(s *sites.Site) error {
	if f.Name != nil {
		s.Name = *f.Name
	}
	if f.DepartmentID != nil {
		if *f.DepartmentID == "" {
			s.DepartmentID = nil
		} else {
			id, ok := routeutil.ParseID(*f.DepartmentID)
			if !ok {
				return sites.ErrDepartment
			}
			s.DepartmentID = &id
		}
	}
	if f.Country != nil {
		s.Country = *f.Country
	}
	if f.EmergencyCallerID != nil {
		s.EmergencyCallerID = *f.EmergencyCallerID
	}
	if f.Enabled != nil {
		s.Enabled = *f.Enabled
	}
	if f.Settings != nil {
		s.Settings = f.Settings.WithDefaults()
	}
	return nil
}

func (h *handlers) create(w http.ResponseWriter, r *http.Request) {
	var in fields
	if !kit.Bind(w, r, &in) || !system(w, r, "trunk.edit") {
		return
	}
	s := sites.Site{Enabled: true, Settings: sbc.Settings{ProvisioningPort: sbc.DefaultProvisioningPort}.WithDefaults()}
	if err := in.apply(&s); err != nil {
		fail(w, r, "", err)
		return
	}
	var id int64
	if !h.write(w, r, "create", func(tx *store.Tx) error {
		var err error
		if id, err = sites.Create(r.Context(), tx, s); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "site.created", TargetType: "site", TargetID: idText(id), DepartmentID: dept(s),
			Details: map[string]any{"name": strings.TrimSpace(s.Name)}})
	}) {
		return
	}
	h.svc.SiteMade(r.Context())
	if saved, ok := h.reread(w, r, id); ok {
		if saved.Country != "" {
			// The failsafe reads the site's emergency numbers too
			h.changed()
		}
		kit.Created(w, r, saved)
	}
}

func (h *handlers) update(w http.ResponseWriter, r *http.Request) {
	var in fields
	if !kit.Bind(w, r, &in) {
		return
	}
	s, ok := h.site(w, r)
	if !ok || !system(w, r, "trunk.edit") {
		return
	}
	before := s
	if err := in.apply(&s); err != nil {
		fail(w, r, "", err)
		return
	}
	if !h.write(w, r, "update", func(tx *store.Tx) error {
		others, err := sites.Update(r.Context(), tx, s)
		if err != nil {
			return err
		}
		saved, err := sites.Get(r.Context(), tx, s.ID)
		if err != nil {
			return err
		}
		details := changes(before, saved)
		if before.Country != saved.Country {
			if details["emergency_numbers_lost"], err = calling.EmergencyNumbersLost(r.Context(), tx, before.Country, saved.Country); err != nil {
				return err
			}
		}
		if err := audit(r, tx, auditlog.Entry{Action: "site.updated", TargetType: "site", TargetID: idText(s.ID), DepartmentID: dept(saved),
			Details: details}); err != nil {
			return err
		}
		// Every other site of the department whose country changed with
		// it, with the numbers its phones no longer have (P156b).
		for _, o := range others {
			lost, err := calling.EmergencyNumbersLost(r.Context(), tx, o.From, o.To)
			if err != nil {
				return err
			}
			if err := audit(r, tx, auditlog.Entry{Action: "site.updated", TargetType: "site", TargetID: idText(o.SiteID), DepartmentID: dept(sites.Site{DepartmentID: o.DepartmentID}),
				Details: map[string]any{"country": o.To, "emergency_numbers_lost": lost, "changed_with": idText(s.ID)}}); err != nil {
				return err
			}
		}
		return nil
	}) {
		return
	}
	if before.Enabled && !s.Enabled {
		h.svc.Drop(s.ID)
	} else {
		h.svc.Push(r.Context(), s.ID)
	}
	h.changed()
	if saved, ok := h.reread(w, r, s.ID); ok {
		kit.OK(w, r, saved)
	}
}

func changes(a, b sites.Site) map[string]any {
	out := map[string]any{}
	if a.Name != strings.TrimSpace(b.Name) {
		out["name"] = strings.TrimSpace(b.Name)
	}
	if dept(a) != dept(b) {
		out["department_id"] = idText(dept(b))
	}
	if a.Country != strings.ToUpper(strings.TrimSpace(b.Country)) {
		out["country"] = strings.ToUpper(strings.TrimSpace(b.Country))
	}
	if a.EmergencyCallerID != strings.TrimSpace(b.EmergencyCallerID) {
		out["emergency_caller_id"] = strings.TrimSpace(b.EmergencyCallerID)
	}
	if a.Enabled != b.Enabled {
		out["enabled"] = b.Enabled
	}
	if a.Settings != b.Settings {
		out["settings"] = b.Settings
	}
	return out
}

func (h *handlers) remove(w http.ResponseWriter, r *http.Request) {
	s, ok := h.site(w, r)
	if !ok || !system(w, r, "trunk.edit") {
		return
	}
	if !h.write(w, r, "delete", func(tx *store.Tx) error {
		if err := sites.Delete(r.Context(), tx, s.ID); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "site.deleted", TargetType: "site", TargetID: idText(s.ID), DepartmentID: dept(s),
			Details: map[string]any{"name": s.Name}})
	}) {
		return
	}
	h.svc.Forget(s)
	h.changed()
	kit.OK(w, r, nil)
}

// stepUp refuses a browser or app session whose password was not proved
// again lately; an API token passes.
func (h *handlers) stepUp(w http.ResponseWriter, r *http.Request) bool {
	if p := authn.From(r); p != nil && (p.Session != nil || p.App != nil) && !h.a.SessionSteppedUp(r) {
		routeutil.Fail(w, r, http.StatusForbidden, "api_errors.step_up_required", "step_up_required")
		return false
	}
	return true
}

// CodeAnswer is a new pairing code with what the gateway's admin types.
type CodeAnswer struct {
	SiteID    string     `json:"site_id"`
	Code      string     `json:"code"`
	ExpiresAt httpx.Time `json:"expires_at"`
	// Server is the console's address the gateway pairs with.
	Server string `json:"server"`
	// Pin is the pin of the server's certificate, "sha256:<hex>".
	Pin string `json:"pin"`
	// PairCommand pairs an installed gateway; InstallCommand installs and
	// pairs it on Debian, Ubuntu or Raspberry Pi OS.
	PairCommand    string `json:"pair_command"`
	InstallCommand string `json:"install_command"`
}

// InstallScript is where the one-line install fetches the script.
const InstallScript = "https://raw.githubusercontent.com/neo-stk/neopbx/main/install/sbc/install.sh"

// server is the console's address: the public address of the settings,
// else the address the person reached the console at.
func (h *handlers) server(r *http.Request) string {
	if h.d.Config != nil && h.d.Config.PublicURL != "" {
		if u, err := url.Parse(h.d.Config.PublicURL); err == nil && u.Host != "" {
			return "https://" + u.Host
		}
	}
	return "https://" + kit.Host(r)
}

func (h *handlers) code(w http.ResponseWriter, r *http.Request) {
	s, ok := h.site(w, r)
	if !ok || !system(w, r, "trunk.edit") || !h.stepUp(w, r) {
		return
	}
	var code string
	var expires time.Time
	if !h.write(w, r, "code", func(tx *store.Tx) error {
		var err error
		if code, expires, err = sites.NewCode(r.Context(), tx, s.ID, time.Now()); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "site.code_made", TargetType: "site", TargetID: idText(s.ID), DepartmentID: dept(s),
			Details: map[string]any{"expires_at": httpx.TimeOf(expires)}})
	}) {
		return
	}
	out := CodeAnswer{SiteID: idText(s.ID), Code: code, ExpiresAt: httpx.TimeOf(expires), Server: h.server(r)}
	args := "--server " + out.Server + " --code " + code
	if pins := Pins(h.d); len(pins) > 0 {
		out.Pin = "sha256:" + pins[0]
		args += " --pin " + out.Pin
	}
	out.PairCommand = "sudo neopbx-sbc pair " + args + " && sudo systemctl restart neopbx-sbc"
	// The gateway of the server's own version, from the registry the
	// publish workflow puts it in (install/sbc/install.sh)
	out.InstallCommand = "curl -fsSL " + InstallScript + " | sudo sh -s -- --version " + productversion.Product() + " " + args
	kit.OK(w, r, out)
}

func (h *handlers) unpair(w http.ResponseWriter, r *http.Request) {
	s, ok := h.site(w, r)
	if !ok || !system(w, r, "trunk.edit") {
		return
	}
	if !h.write(w, r, "unpair", func(tx *store.Tx) error {
		if err := sites.Unpair(r.Context(), tx, s.ID); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "site.unpaired", TargetType: "site", TargetID: idText(s.ID), DepartmentID: dept(s),
			Details: map[string]any{"gateway_host": s.GatewayHost}})
	}) {
		return
	}
	h.svc.Forget(s)
	if saved, ok := h.reread(w, r, s.ID); ok {
		kit.OK(w, r, saved)
	}
}

// setLine sets the emergency line of the site's own (#2868).
func (h *handlers) setLine(w http.ResponseWriter, r *http.Request) {
	var in sites.LineInput
	if !kit.Bind(w, r, &in) {
		return
	}
	s, ok := h.site(w, r)
	if !ok || !system(w, r, "trunk.edit") || !h.stepUp(w, r) {
		return
	}
	h.saveLine(w, r, s, "site.emergency_line_set", func(tx *store.Tx) error {
		return sites.SaveLine(r.Context(), tx, h.d.Calling, s, in)
	})
}

func (h *handlers) removeLine(w http.ResponseWriter, r *http.Request) {
	s, ok := h.site(w, r)
	if !ok || !system(w, r, "trunk.edit") || !h.stepUp(w, r) {
		return
	}
	h.saveLine(w, r, s, "site.emergency_line_removed", func(tx *store.Tx) error { return sites.DeleteLine(r.Context(), tx, s) })
}

func (h *handlers) saveLine(w http.ResponseWriter, r *http.Request, s sites.Site, action string, save func(*store.Tx) error) {
	if !h.write(w, r, "emergency line", func(tx *store.Tx) error {
		if err := save(tx); err != nil {
			return err
		}
		saved, err := sites.Get(r.Context(), tx, s.ID)
		if err != nil {
			return err
		}
		details := map[string]any{"name": s.Name}
		if l := saved.EmergencyLine; l != nil {
			// Never the password, only that there is one
			details["address"], details["port"], details["user"], details["signs_in"], details["calls"] = l.Address, l.Port, l.User, l.HasPassword, l.Calls
		}
		return audit(r, tx, auditlog.Entry{Action: action, TargetType: "site", TargetID: idText(s.ID), DepartmentID: dept(s), Details: details})
	}) {
		return
	}
	h.svc.Push(r.Context(), s.ID)
	if saved, ok := h.reread(w, r, s.ID); ok {
		kit.OK(w, r, saved)
	}
}

// testLine has the gateway call an ordinary number over the site's own line; how it
// went is in the site's status.
func (h *handlers) testLine(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Number string `json:"number"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	s, ok := h.site(w, r)
	if !ok || !system(w, r, "trunk.edit") || !h.stepUp(w, r) {
		return
	}
	var number string
	if !h.write(w, r, "test the emergency line", func(tx *store.Tx) error {
		var err error
		if number, err = h.svc.CheckLineTest(r.Context(), tx, s, in.Number); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: sites.ActionLineTested, TargetType: "site", TargetID: idText(s.ID), DepartmentID: dept(s),
			Details: map[string]any{"name": s.Name, "number": number}})
	}) {
		return
	}
	if err := h.svc.StartLineTest(s.ID, number); err != nil {
		fail(w, r, "test the emergency line", err)
		return
	}
	kit.OK(w, r, h.svc.LineStatus(s.ID))
}

// Status is the tunnel's state of a site.
type Status struct {
	SiteID         string         `json:"site_id"`
	State          string         `json:"state"`
	Connected      bool           `json:"connected"`
	Transport      string         `json:"transport"`
	ConnectedSince *httpx.Time    `json:"connected_since"`
	RemoteAddress  string         `json:"remote_address"`
	RTTMs          int64          `json:"rtt_ms"`
	Phones         int            `json:"phones"`
	MediaSessions  int            `json:"media_sessions"`
	PacketsIn      uint64         `json:"packets_in"`
	PacketsOut     uint64         `json:"packets_out"`
	BytesIn        uint64         `json:"bytes_in"`
	BytesOut       uint64         `json:"bytes_out"`
	Refusals       int            `json:"refusals"`
	LastRefusal    *RefusalStatus `json:"last_refusal"`
	// EmergencyLine is how the site's own emergency line is, nil without one.
	EmergencyLine *sites.LineStatus `json:"emergency_line"`
	// PortProblem is why the UDP port of the tunnel is not open, nil while it is. Which
	// program has it is only for those who manage every site.
	PortProblem *sites.PortProblem `json:"port_problem"`
}

// RefusalStatus is the last request the trust rule refused.
type RefusalStatus struct {
	At      httpx.Time `json:"at"`
	Address string     `json:"address"`
	User    string     `json:"user"`
	Reason  string     `json:"reason"`
}

func (h *handlers) status(w http.ResponseWriter, r *http.Request) {
	s, ok := h.site(w, r)
	if !ok {
		return
	}
	l := h.svc.State(s.ID)
	out := Status{SiteID: idText(s.ID), State: s.State, Connected: l.Connected, Transport: l.Transport, RemoteAddress: l.RemoteAddress,
		RTTMs: l.RTTMs, Phones: l.Stats.Phones, MediaSessions: l.MediaSessions, PacketsIn: l.Stats.PacketsIn, PacketsOut: l.Stats.PacketsOut,
		BytesIn: l.Stats.BytesIn, BytesOut: l.Stats.BytesOut, Refusals: l.Refusals}
	if l.Connected {
		out.ConnectedSince = routeutil.TimeOrNil(l.ConnectedSince)
	}
	if l.LastRefusal != nil {
		out.LastRefusal = &RefusalStatus{At: httpx.TimeOf(l.LastRefusal.At), Address: l.LastRefusal.Flow, User: l.LastRefusal.User,
			Reason: l.LastRefusal.Reason}
	}
	if s.EmergencyLine != nil {
		line := h.svc.LineStatus(s.ID)
		out.EmergencyLine = &line
	}
	if p := h.svc.PortProblem(); p != nil {
		x := *p
		if !authn.Grants(r).Scope("trunk.edit").All {
			x.By = ""
		}
		out.PortProblem = &x
	}
	kit.OK(w, r, out)
}

func page[T any](w http.ResponseWriter, r *http.Request, all []T) {
	limit, offset, ok := kit.PageParams(w, r, 100, 1000)
	if !ok {
		return
	}
	total := len(all)
	offset = min(offset, total)
	kit.OK(w, r, kit.Page[T]{Items: all[offset:min(offset+limit, total)], Total: total, Limit: limit, Offset: offset})
}

func (h *handlers) devices(w http.ResponseWriter, r *http.Request) {
	s, ok := h.site(w, r)
	if !ok {
		return
	}
	list, err := sites.Devices(r.Context(), h.d.Store, s.ID)
	if err != nil {
		routeutil.Internal(w, r, "devices", err)
		return
	}
	page(w, r, list)
}

func (h *handlers) setDevices(w http.ResponseWriter, r *http.Request) {
	var in struct {
		DeviceIDs []string `json:"device_ids"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	s, ok := h.site(w, r)
	if !ok || !system(w, r, "trunk.edit") {
		return
	}
	g := authn.Grants(r)
	ids := []int64{}
	for _, v := range in.DeviceIDs {
		id, ok := routeutil.ParseID(v)
		if !ok {
			fail(w, r, "", sites.ErrDevice)
			return
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	var added, removed []int64
	if !h.write(w, r, "devices", func(tx *store.Tx) error {
		// Each device that comes or goes needs device.edit in its
		// department; a device the permission does not reach is unknown.
		check := func(id int64) error {
			dv, err := calling.GetDevice(r.Context(), tx, id)
			if err != nil {
				if _, ok := calling.AsProblem(err); ok {
					return sites.ErrDevice
				}
				return err
			}
			if !g.HasIn("device.edit", dv.DepartmentID) {
				return sites.ErrDevice
			}
			return nil
		}
		var err error
		if added, removed, err = sites.SetDevices(r.Context(), tx, s, ids); err != nil {
			return err
		}
		for _, id := range append(append([]int64{}, added...), removed...) {
			if err := check(id); err != nil {
				return err
			}
		}
		if len(added)+len(removed) == 0 {
			return nil
		}
		return audit(r, tx, auditlog.Entry{Action: "site.devices_changed", TargetType: "site", TargetID: idText(s.ID), DepartmentID: dept(s),
			Details: map[string]any{"added": idList(added), "removed": idList(removed)}})
	}) {
		return
	}
	h.changed()
	list, err := sites.Devices(r.Context(), h.d.Store, s.ID)
	if err != nil {
		routeutil.Internal(w, r, "devices", err)
		return
	}
	page(w, r, list)
}

func idList(ids []int64) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = idText(id)
	}
	return out
}

func (h *handlers) phones(w http.ResponseWriter, r *http.Request) {
	s, ok := h.site(w, r)
	if !ok {
		return
	}
	list, _, err := sites.Phones(r.Context(), h.d.Store, s.ID)
	if err != nil {
		routeutil.Internal(w, r, "phones", err)
		return
	}
	page(w, r, list)
}

func (h *handlers) discovered(w http.ResponseWriter, r *http.Request) {
	s, ok := h.site(w, r)
	if !ok {
		return
	}
	_, list, err := sites.Phones(r.Context(), h.d.Store, s.ID)
	if err != nil {
		routeutil.Internal(w, r, "discovered", err)
		return
	}
	page(w, r, list)
}

// pair is where a gateway redeems its code. It needs no sign-in: the code
// is the proof. Wrong codes count against the address.
func (h *handlers) pair(w http.ResponseWriter, r *http.Request) {
	var in sbc.PairRequest
	if !kit.Bind(w, r, &in) {
		return
	}
	addr := kit.ClientIP(r)
	ans, site, err := h.svc.Pair(r.Context(), in, addr)
	if err != nil {
		fail(w, r, "pair", err)
		return
	}
	if err := auditlog.Write(r.Context(), h.d.Store, auditlog.Actor{Name: "gateway " + site.GatewayHost}, auditlog.Entry{
		Action: "site.paired", TargetType: "site", TargetID: idText(site.ID), DepartmentID: dept(site),
		Details: map[string]any{"gateway_host": site.GatewayHost, "gateway_version": site.GatewayVersion, "address": addr},
	}); err != nil {
		routeutil.Internal(w, r, "audit", err)
		return
	}
	kit.OK(w, r, ans)
}

// socket takes a gateway's tunnel over the WebSocket. The gateway proves
// who it is in its first frame, as on QUIC.
func (h *handlers) socket(u *ws.Upgrade) {
	if !u.CheckOrigin() {
		return
	}
	c, ok := u.Accept(ws.AcceptOptions{Kind: "site", MaxPayload: sbc.MaxFrame + 4})
	if !ok {
		return
	}
	defer c.Wait()
	h.svc.Serve(context.Background(), sbc.AcceptWSLink(&socketConn{c: c, remote: h.clientAddress(u.R)}))
}

// clientAddress is the gateway's address behind a trusted proxy, so the
// count of failed hellos and the address the console shows are the
// gateway's and not the proxy's. Sockets bypass the pipeline, which reads
// it for the other routes.
func (h *handlers) clientAddress(r *http.Request) string {
	if h.d.Config != nil {
		return h.d.Config.TrustProxy.ClientIP(r)
	}
	return httpx.SocketIP(r)
}

// socketConn is the console's accepted socket as the link's MessageConn.
type socketConn struct {
	c      *ws.Conn
	remote string
}

func (s *socketConn) ReadMessage(limit int64) ([]byte, error) {
	for {
		binary, b, err := s.c.ReadLimit(limit)
		if err != nil {
			return nil, err
		}
		if binary {
			return b, nil
		}
	}
}

func (s *socketConn) WriteMessage(b []byte) error {
	if !s.c.SendWait(true, b) {
		return errClosed
	}
	return nil
}

func (s *socketConn) Close() error {
	s.c.Close(1000, "")
	return nil
}

func (s *socketConn) RemoteAddr() net.Addr { return remoteAddr(s.remote) }

var errClosed = errors.New("sites: the socket is closed")

type textAddr string

func (a textAddr) Network() string { return "tcp" }
func (a textAddr) String() string  { return string(a) }

func remoteAddr(s string) net.Addr { return textAddr(s) }

// siteCountry is a country a site can take, with its emergency numbers.
type siteCountry struct {
	Country          string   `json:"country"`
	EmergencyNumbers []string `json:"emergency_numbers"`
}

// siteCountries is what the site form offers: the server's country and
// every country with a number plan (P156).
type siteCountries struct {
	ServerCountry          string        `json:"server_country"`
	ServerEmergencyNumbers []string      `json:"server_emergency_numbers"`
	Items                  []siteCountry `json:"items"`
}

func (h *handlers) countries(w http.ResponseWriter, r *http.Request) {
	plan, err := calling.Plan(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "plan", err)
		return
	}
	out := siteCountries{ServerCountry: plan.Country, ServerEmergencyNumbers: slices.Clone(plan.EmergencyPlan.Numbers), Items: []siteCountry{}}
	for _, c := range numbering.Countries() {
		p, err := numbering.Get(c)
		if err != nil {
			routeutil.Internal(w, r, "plan", err)
			return
		}
		out.Items = append(out.Items, siteCountry{Country: p.Country, EmergencyNumbers: slices.Clone(p.EmergencyPlan.Numbers)})
	}
	kit.OK(w, r, out)
}
