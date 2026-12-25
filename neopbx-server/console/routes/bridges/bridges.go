// Package bridges holds the routes of bridges to other phone systems
// (docs/bridges.md): the list, the bridge itself, its pairing code, a new
// password and its status. Bridges belong to the whole server: reading
// needs trunk.view, every change trunk.edit from a system role. A pairing
// code carries credentials, so a browser session shows it only after a
// step-up; an API token may read it without one (decision P26).
package bridges

import (
	"context"
	"net/http"
	"os"
	"slices"
	"strconv"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/bridges"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

type handlers struct {
	d      *kit.Deps
	a      *authn.Service
	getenv func(string) string
}

// Register adds the group's routes.
func Register(d *kit.Deps, a *authn.Service) {
	if d.Calling == nil {
		return
	}
	h := &handlers{d: d, a: a, getenv: os.Getenv}
	d.Router.Get("/api/bridges", h.list, d.RequirePermission("trunk.view"))
	d.Router.Post("/api/bridges", h.create, d.RequirePermission("trunk.edit"))
	d.Router.Post("/api/bridges/pair", h.pair, d.RequirePermission("trunk.edit"))
	d.Router.Get("/api/bridges/{id}", h.get, d.RequirePermission("trunk.view"))
	d.Router.Patch("/api/bridges/{id}", h.update, d.RequirePermission("trunk.edit"))
	d.Router.Delete("/api/bridges/{id}", h.remove, d.RequirePermission("trunk.edit"))
	d.Router.Post("/api/bridges/{id}/code", h.code, d.RequirePermission("trunk.edit"))
	d.Router.Post("/api/bridges/{id}/password", h.password, d.RequirePermission("trunk.edit"))
	d.Router.Get("/api/bridges/{id}/status", h.status, d.RequirePermission("trunk.view"))
}

// fail answers a refusal with its code, anything else as 500.
func fail(w http.ResponseWriter, r *http.Request, where string, err error) {
	if p, ok := calling.AsProblem(err); ok {
		routeutil.Fail(w, r, p.Status, "api_errors."+p.Code, p.Code)
		return
	}
	routeutil.Internal(w, r, where, err)
}

func idText(id int64) string { return strconv.FormatInt(id, 10) }

// system refuses an account whose permission does not reach every
// department: bridges belong to the whole server.
func system(w http.ResponseWriter, r *http.Request, permission string) bool {
	if !authn.Grants(r).Scope(permission).All {
		routeutil.ForbiddenServer(w, r, permission)
		return false
	}
	return true
}

func (h *handlers) bridge(w http.ResponseWriter, r *http.Request) (bridges.Bridge, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		fail(w, r, "", bridges.ErrNotFound)
		return bridges.Bridge{}, false
	}
	b, err := bridges.Get(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return b, false
	}
	if !h.visible(r, b) {
		fail(w, r, "", bridges.ErrNotFound)
		return b, false
	}
	return b, true
}

// visible: a bridge limited to a department is seen by the accounts whose
// trunk.view reaches it; the others by every account with trunk.view.
func (h *handlers) visible(r *http.Request, b bridges.Bridge) bool {
	g := authn.Grants(r)
	if g.Scope("trunk.view").All || b.DepartmentID == nil {
		return true
	}
	return g.HasIn("trunk.view", *b.DepartmentID)
}

func (h *handlers) write(w http.ResponseWriter, r *http.Request, where string, fn func(tx *store.Tx) error) bool {
	if err := h.d.Store.InTx(r.Context(), fn); err != nil {
		fail(w, r, where, err)
		return false
	}
	h.d.Calling.Changed()
	return true
}

func audit(r *http.Request, tx *store.Tx, e auditlog.Entry) error {
	return auditlog.Write(r.Context(), tx, authn.Actor(r), e)
}

func (h *handlers) list(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 100, 1000)
	if !ok {
		return
	}
	all, _, err := bridges.List(r.Context(), h.d.Store, 100000, 0)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	seen := []bridges.Bridge{}
	for _, b := range all {
		if h.visible(r, b) {
			seen = append(seen, b)
		}
	}
	total := len(seen)
	if offset > total {
		offset = total
	}
	end := min(offset+limit, total)
	kit.OK(w, r, kit.Page[bridges.Bridge]{Items: seen[offset:end], Total: total, Limit: limit, Offset: offset})
}

func (h *handlers) get(w http.ResponseWriter, r *http.Request) {
	if b, ok := h.bridge(w, r); ok {
		kit.OK(w, r, b)
	}
}

// fields are what a request may set; nil leaves a value as it is.
type fields struct {
	Name                *string   `json:"name"`
	Mode                *string   `json:"mode"`
	Prefix              *string   `json:"prefix"`
	SendPrepend         *string   `json:"send_prepend"`
	Exposed             *string   `json:"exposed"`
	Host                *string   `json:"host"`
	Port                *int      `json:"port"`
	Transport           *string   `json:"transport"`
	Codecs              *[]string `json:"codecs"`
	SRTP                *string   `json:"srtp"`
	CallLimit           *int      `json:"call_limit"`
	MaxHops             *int      `json:"max_hops"`
	DepartmentID        *string   `json:"department_id"`
	Enabled             *bool     `json:"enabled"`
	Inbound             *bool     `json:"inbound"`
	Outbound            *bool     `json:"outbound"`
	OutsideCalls        *bool     `json:"outside_calls"`
	OutsideDailyMinutes *int      `json:"outside_daily_minutes"`
	OutsideCallLimit    *int      `json:"outside_call_limit"`
	SharePresence       *bool     `json:"share_presence"`
}

func (f fields) apply(b *bridges.Bridge) error {
	set := func(dst *string, v *string) {
		if v != nil {
			*dst = *v
		}
	}
	set(&b.Name, f.Name)
	set(&b.Prefix, f.Prefix)
	set(&b.SendPrepend, f.SendPrepend)
	set(&b.Exposed, f.Exposed)
	set(&b.Host, f.Host)
	set(&b.Transport, f.Transport)
	set(&b.SRTP, f.SRTP)
	if f.Port != nil {
		b.Port = *f.Port
	}
	if f.Codecs != nil {
		b.Codecs = append([]string{}, *f.Codecs...)
		if len(b.Codecs) == 0 {
			return bridges.ErrCodecs
		}
	}
	if f.CallLimit != nil {
		b.CallLimit = *f.CallLimit
	}
	if f.MaxHops != nil {
		b.MaxHops = *f.MaxHops
	}
	if f.DepartmentID != nil {
		if *f.DepartmentID == "" {
			b.DepartmentID = nil
		} else {
			id, ok := routeutil.ParseID(*f.DepartmentID)
			if !ok {
				return bridges.ErrDepartment
			}
			b.DepartmentID = &id
		}
	}
	if f.Enabled != nil {
		b.Enabled = *f.Enabled
	}
	if f.Inbound != nil {
		b.Inbound = *f.Inbound
	}
	if f.Outbound != nil {
		b.Outbound = *f.Outbound
	}
	if f.OutsideCalls != nil {
		b.OutsideCalls = *f.OutsideCalls
	}
	if f.OutsideDailyMinutes != nil {
		b.OutsideDailyMinutes = *f.OutsideDailyMinutes
	}
	if f.OutsideCallLimit != nil {
		b.OutsideCallLimit = *f.OutsideCallLimit
	}
	if f.SharePresence != nil {
		b.SharePresence = *f.SharePresence
	}
	return nil
}

// withCode is a bridge with its pairing code, answered once after it was
// made and on request.
type withCode struct {
	bridges.Bridge
	PairingCode string `json:"pairing_code"`
}

// address is where the other server reaches this one: the public host
// name of the certificate, else the external address of the network
// settings, and the SIP ports.
func (h *handlers) address(ctx context.Context) (bridges.Address, error) {
	saved, err := h.d.Store.AllConfig(ctx)
	if err != nil {
		return bridges.Address{}, err
	}
	cfg, _ := config.Load(h.getenv, saved)
	if cfg == nil {
		return bridges.Address{}, bridges.ErrHostUnknown
	}
	host := cfg.PublicHost
	if host == "" {
		host = cfg.ExternalAddress
	}
	return bridges.Address{Host: host, SIPPort: cfg.SIPPort, TLSPort: cfg.SIPTLSPort}, nil
}

func (h *handlers) makeCode(ctx context.Context, b bridges.Bridge) (string, error) {
	at, err := h.address(ctx)
	if err != nil {
		return "", err
	}
	id, err := bridges.ServerID(ctx, h.d.Store)
	if err != nil {
		return "", err
	}
	return bridges.MakeCode(h.d.Calling, b, at, id)
}

func (h *handlers) create(w http.ResponseWriter, r *http.Request) {
	var in fields
	if !kit.Bind(w, r, &in) || !system(w, r, "trunk.edit") {
		return
	}
	b := bridges.Bridge{Mode: bridges.ModeAccept, Enabled: true, Inbound: true, Outbound: true, OutsideCallLimit: bridges.DefaultOutsideCallLimit}
	if err := in.apply(&b); err != nil {
		fail(w, r, "", err)
		return
	}
	if b.OutsideCalls && !h.stepUp(w, r) {
		return
	}
	if in.Mode != nil {
		b.Mode = *in.Mode
	}
	if b.Mode == bridges.ModeRegister {
		// A registering bridge comes from the other server's code.
		fail(w, r, "", bridges.ErrMode)
		return
	}
	if routeutil.CallLimitPastRTP(w, r, h.d, b.Enabled, b.CallLimit, 0, 0) {
		return
	}
	// The code needs this server's address; refuse before anything is
	// stored when there is none.
	if _, err := h.address(r.Context()); err != nil {
		routeutil.Internal(w, r, "address", err)
		return
	}
	var id int64
	if !h.write(w, r, "create", func(tx *store.Tx) error {
		var err error
		if id, err = bridges.Create(r.Context(), tx, h.d.Calling, b, ""); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "bridge.created", TargetType: "bridge", TargetID: idText(id),
			Details: map[string]any{"name": b.Name, "mode": b.Mode, "prefix": b.Prefix, "outside_calls": b.OutsideCalls, "share_presence": b.SharePresence}})
	}) {
		return
	}
	saved, err := bridges.Get(r.Context(), h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	out := withCode{Bridge: saved}
	// Without a public address the bridge exists and the code waits until
	// the network settings name one.
	if code, err := h.makeCode(r.Context(), saved); err == nil {
		out.PairingCode = code
	}
	kit.Created(w, r, out)
}

func (h *handlers) pair(w http.ResponseWriter, r *http.Request) {
	var in struct {
		fields
		Code string `json:"code"`
	}
	if !kit.Bind(w, r, &in) || !system(w, r, "trunk.edit") {
		return
	}
	c, err := bridges.DecodeCode(in.Code)
	if err != nil {
		fail(w, r, "", err)
		return
	}
	own, err := bridges.ServerID(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "server id", err)
		return
	}
	b, password, err := bridges.FromCode(c, own)
	if err != nil {
		fail(w, r, "", err)
		return
	}
	// The mode and the other side's address come from the code.
	in.Mode, in.Host, in.Port, in.Transport = nil, nil, nil, nil
	b.OutsideCallLimit = bridges.DefaultOutsideCallLimit
	if err := in.apply(&b); err != nil {
		fail(w, r, "", err)
		return
	}
	if b.OutsideCalls && !h.stepUp(w, r) {
		return
	}
	var id int64
	if !h.write(w, r, "pair", func(tx *store.Tx) error {
		var err error
		if id, err = bridges.Create(r.Context(), tx, h.d.Calling, b, password); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "bridge.paired", TargetType: "bridge", TargetID: idText(id),
			Details: map[string]any{"name": b.Name, "mode": b.Mode, "host": b.Host, "peer_server_id": b.PeerServerID, "outside_calls": b.OutsideCalls, "share_presence": b.SharePresence}})
	}) {
		return
	}
	saved, err := bridges.Get(r.Context(), h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	kit.Created(w, r, saved)
}

func (h *handlers) update(w http.ResponseWriter, r *http.Request) {
	var in fields
	if !kit.Bind(w, r, &in) {
		return
	}
	b, ok := h.bridge(w, r)
	if !ok || !system(w, r, "trunk.edit") {
		return
	}
	if in.Mode != nil && *in.Mode != b.Mode {
		fail(w, r, "", bridges.ErrMode)
		return
	}
	if b.Mode == bridges.ModeAccept {
		in.Host, in.Port = nil, nil
	}
	if b.Mode == bridges.ModeRegister {
		// The other server's code set where this one registers.
		in.Host, in.Port, in.Transport = nil, nil, nil
	}
	before := b
	if err := in.apply(&b); err != nil {
		fail(w, r, "", err)
		return
	}
	// Letting the other side place calls here that this server pays for
	// takes the password again (#2641)
	if opensOutside(before, b) && !h.stepUp(w, r) {
		return
	}
	// A limit already past the range stays until it changes (P96)
	if (b.CallLimit != before.CallLimit || b.Enabled != before.Enabled) &&
		routeutil.CallLimitPastRTP(w, r, h.d, b.Enabled, b.CallLimit, 0, b.ID) {
		return
	}
	if !h.write(w, r, "update", func(tx *store.Tx) error {
		if err := bridges.Update(r.Context(), tx, b); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "bridge.updated", TargetType: "bridge", TargetID: idText(b.ID),
			Details: changes(before, b)})
	}) {
		return
	}
	saved, err := bridges.Get(r.Context(), h.d.Store, b.ID)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	kit.OK(w, r, saved)
}

// opensOutside reports whether a change lets more outside calls in from the
// other side than before, or lets another server place them. A limit set for
// the first time (0 before) is none of them.
func opensOutside(before, after bridges.Bridge) bool {
	more := func(a, b int) bool { return a > 0 && (b > a || b == 0) }
	return after.OutsideCalls && (!before.OutsideCalls || more(before.OutsideDailyMinutes, after.OutsideDailyMinutes) ||
		more(before.OutsideCallLimit, after.OutsideCallLimit) || before.Host != after.Host || before.Port != after.Port)
}

// changes names the fields an update changed, for the audit entry.
func changes(a, b bridges.Bridge) map[string]any {
	out := map[string]any{}
	add := func(name string, x, y any) {
		if x != y {
			out[name] = y
		}
	}
	add("name", a.Name, b.Name)
	add("prefix", a.Prefix, b.Prefix)
	add("send_prepend", a.SendPrepend, b.SendPrepend)
	add("exposed", a.Exposed, b.Exposed)
	add("host", a.Host, b.Host)
	add("port", a.Port, b.Port)
	add("transport", a.Transport, b.Transport)
	add("srtp", a.SRTP, b.SRTP)
	add("call_limit", a.CallLimit, b.CallLimit)
	add("max_hops", a.MaxHops, b.MaxHops)
	add("enabled", a.Enabled, b.Enabled)
	add("inbound", a.Inbound, b.Inbound)
	add("outbound", a.Outbound, b.Outbound)
	add("outside_calls", a.OutsideCalls, b.OutsideCalls)
	add("outside_daily_minutes", a.OutsideDailyMinutes, b.OutsideDailyMinutes)
	add("outside_call_limit", a.OutsideCallLimit, b.OutsideCallLimit)
	add("share_presence", a.SharePresence, b.SharePresence)
	if !slices.Equal(a.Codecs, b.Codecs) {
		out["codecs"] = b.Codecs
	}
	if dept := departmentText(b); departmentText(a) != dept {
		out["department_id"] = dept
	}
	return out
}

// departmentText is the id of a bridge's department, "" for none.
func departmentText(b bridges.Bridge) string {
	if b.DepartmentID == nil {
		return ""
	}
	return idText(*b.DepartmentID)
}

func (h *handlers) remove(w http.ResponseWriter, r *http.Request) {
	b, ok := h.bridge(w, r)
	if !ok || !system(w, r, "trunk.edit") {
		return
	}
	if !h.write(w, r, "delete", func(tx *store.Tx) error {
		if err := bridges.Delete(r.Context(), tx, b.ID); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "bridge.deleted", TargetType: "bridge", TargetID: idText(b.ID),
			Details: map[string]any{"name": b.Name}})
	}) {
		return
	}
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

func (h *handlers) code(w http.ResponseWriter, r *http.Request) {
	b, ok := h.bridge(w, r)
	if !ok || !system(w, r, "trunk.edit") || !h.stepUp(w, r) {
		return
	}
	code, err := h.makeCode(r.Context(), b)
	if err != nil {
		fail(w, r, "code", err)
		return
	}
	if err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		return audit(r, tx, auditlog.Entry{Action: "bridge.code_shown", TargetType: "bridge", TargetID: idText(b.ID)})
	}); err != nil {
		routeutil.Internal(w, r, "audit", err)
		return
	}
	kit.OK(w, r, withCode{Bridge: b, PairingCode: code})
}

func (h *handlers) password(w http.ResponseWriter, r *http.Request) {
	b, ok := h.bridge(w, r)
	if !ok || !system(w, r, "trunk.edit") || !h.stepUp(w, r) {
		return
	}
	if !h.write(w, r, "password", func(tx *store.Tx) error {
		if err := bridges.NewPassword(r.Context(), tx, h.d.Calling, b); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "bridge.password_changed", TargetType: "bridge", TargetID: idText(b.ID)})
	}) {
		return
	}
	saved, err := bridges.Get(r.Context(), h.d.Store, b.ID)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	out := withCode{Bridge: saved}
	if code, err := h.makeCode(r.Context(), saved); err == nil {
		out.PairingCode = code
	}
	kit.OK(w, r, out)
}

// Status is what the status route answers: whether the link to the other
// server holds, and the calls on it.
type Status struct {
	BridgeID string `json:"bridge_id"`
	Enabled  bool   `json:"enabled"`
	// Asterisk is "connected", "disconnected" or "off".
	Asterisk string `json:"asterisk"`
	// Link is "up" (registered, or the other server registered here),
	// "down", or "unknown" (an address bridge, or Asterisk not reached).
	Link        string      `json:"link"`
	CallsUp     int         `json:"calls_up"`
	LastError   string      `json:"last_error"`
	LastErrorAt *httpx.Time `json:"last_error_at"`
}

func (h *handlers) status(w http.ResponseWriter, r *http.Request) {
	b, ok := h.bridge(w, r)
	if !ok {
		return
	}
	out := Status{BridgeID: idText(b.ID), Enabled: b.Enabled, Asterisk: "off", Link: "unknown"}
	if h.d.PBX != nil {
		out.Asterisk = "disconnected"
		if h.d.PBX.Connected() {
			out.Asterisk = "connected"
		}
		name := astconf.TrunkEndpoint(b.TrunkID())
		switch b.Mode {
		case bridges.ModeRegister:
			if regs, err := h.d.PBX.TrunkRegistrations(r.Context(), []string{name}); err == nil {
				if st := regs[name].Status; st == "Registered" {
					out.Link = "up"
				} else if st != "" {
					out.Link = "down"
				}
			}
		case bridges.ModeAccept:
			if port := h.d.PBX.Port(); port != nil && h.d.PBX.Connected() {
				if ep, err := port.Endpoint(r.Context(), "PJSIP", name); err == nil {
					out.Link = "down"
					if ep.State == asterisk.EndpointOnline {
						out.Link = "up"
					}
				}
			}
		}
		if states, err := h.d.PBX.TrunkStates(r.Context()); err == nil {
			s := states[b.TrunkID()]
			out.CallsUp, out.LastError = s.Calls, s.LastFailure
			out.LastErrorAt = routeutil.TimeOrNil(s.LastFailureAt)
		}
	}
	kit.OK(w, r, out)
}
