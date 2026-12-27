package calling

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/bridges"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
	"github.com/neodeskapp/neopbx/neopbx-server/lines"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/sites"
)

func (h *handlers) registerRules() {
	d := h.d
	d.Router.Get("/api/inbound-rules", h.listInbound, d.RequirePermission("route.view"))
	d.Router.Post("/api/inbound-rules", h.createInbound, d.RequirePermission("route.edit"))
	d.Router.Get("/api/inbound-rules/{id}", h.getInbound, d.RequirePermission("route.view"))
	d.Router.Patch("/api/inbound-rules/{id}", h.updateInbound, d.RequirePermission("route.edit"))
	d.Router.Delete("/api/inbound-rules/{id}", h.deleteInbound, d.RequirePermission("route.edit"))

	d.Router.Get("/api/outbound-rules", h.listOutbound, d.RequirePermission("route.view"))
	d.Router.Post("/api/outbound-rules", h.createOutbound, d.RequirePermission("route.edit"))
	d.Router.Post("/api/outbound-rules/dry-run", h.dryRun, d.RequirePermission("route.view"))
	d.Router.Get("/api/outbound-rules/{id}", h.getOutbound, d.RequirePermission("route.view"))
	d.Router.Patch("/api/outbound-rules/{id}", h.updateOutbound, d.RequirePermission("route.edit"))
	d.Router.Delete("/api/outbound-rules/{id}", h.deleteOutbound, d.RequirePermission("route.edit"))

	d.Router.Get("/api/blocked-numbers", h.listBlocked, d.RequirePermission("route.view"))
	d.Router.Post("/api/blocked-numbers", h.createBlocked, d.RequirePermission("route.edit"))
	d.Router.Delete("/api/blocked-numbers/{id}", h.deleteBlocked, d.RequirePermission("route.edit"))

	d.Router.Get("/api/refused-ranges", h.listRanges, d.RequirePermission("route.view"))
	d.Router.Post("/api/refused-ranges", h.createRange, d.RequirePermission("route.edit"))
	d.Router.Delete("/api/refused-ranges/{id}", h.deleteRange, d.RequirePermission("route.edit"))

	d.Router.Get("/api/emergency", h.getEmergency, d.RequirePermission("route.view"))
	// The numbers are no secret, the routes behind them are (#1258).
	d.Router.Get("/api/emergency/numbers", h.getEmergencyNumbers, d.RequireAuth)
	d.Router.Put("/api/emergency", h.setEmergency, d.RequirePermission("trunk.edit"))
	d.Router.Put("/api/emergency/departments/{id}", h.setDepartmentEmergency, d.RequirePermission("route.edit"))
	h.registerPlaces()
	d.Router.Post("/api/emergency/dry-run", h.emergencyDryRun, d.RequirePermission("route.view"))

	d.Router.Get("/api/calling/settings", h.getSettings, d.RequirePermission("server.config"))
	d.Router.Patch("/api/calling/settings", h.setSettings, d.RequirePermission("server.config"))
}

// Inbound rules.

func (h *handlers) listInbound(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	var did int64
	if v := r.URL.Query().Get("did_id"); v != "" {
		if did, ok = routeutil.ParseID(v); !ok {
			routeutil.BadFilter(w, r, "did_id")
			return
		}
	}
	items, total, err := calling.ListInboundRules(r.Context(), h.d.Store, authn.Grants(r).Scope("route.view"), did, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	kit.OK(w, r, page(items, total, limit, offset))
}

type inboundFields struct {
	DIDID         *string              `json:"did_id"`
	Position      *int                 `json:"position"`
	Name          *string              `json:"name"`
	CallerPattern *string              `json:"caller_pattern"`
	Destination   *calling.Destination `json:"destination"`
	calling.HoursPatch
}

func (f inboundFields) apply(x *calling.InboundRule) error {
	f.HoursPatch.Apply(&x.OfficeHours)
	if f.DIDID != nil {
		id, ok := routeutil.ParseID(*f.DIDID)
		if !ok {
			return calling.ErrDIDNotFound
		}
		x.DIDID = id
	}
	if f.Position != nil {
		x.Position = *f.Position
	}
	if f.Name != nil {
		x.Name = *f.Name
	}
	if f.CallerPattern != nil {
		x.CallerPattern = *f.CallerPattern
	}
	if f.Destination != nil {
		x.Destination = *f.Destination
	}
	return nil
}

// didOf reads the DID a rule is for and checks route.edit in its
// department.
func (h *handlers) didOf(w http.ResponseWriter, r *http.Request, id int64) (calling.DID, bool) {
	d, err := calling.GetDID(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return d, false
	}
	return d, reach(w, r, "route.view", "route.edit", d.DepartmentID, calling.ErrDIDNotFound)
}

func (h *handlers) createInbound(w http.ResponseWriter, r *http.Request) {
	var in inboundFields
	if !kit.Bind(w, r, &in) {
		return
	}
	var x calling.InboundRule
	if err := in.apply(&x); err != nil {
		problem(w, r, err)
		return
	}
	did, ok := h.didOf(w, r, x.DIDID)
	if !ok {
		return
	}
	var id int64
	if !h.write(w, r, "create", func(tx *store.Tx) error {
		var err error
		if id, err = h.s.CreateInboundRule(r.Context(), tx, x); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "inbound_rule.created", TargetType: "inbound_rule", TargetID: idText(id),
			DepartmentID: did.DepartmentID, Details: map[string]any{"did": did.Number, "caller_pattern": x.CallerPattern}})
	}) {
		return
	}
	got, err := calling.GetInboundRule(r.Context(), h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	kit.Created(w, r, got)
}

func (h *handlers) inbound(w http.ResponseWriter, r *http.Request, need string) (calling.InboundRule, bool) {
	id, ok := pathID(w, r, "id", calling.ErrRuleNotFound)
	if !ok {
		return calling.InboundRule{}, false
	}
	x, err := calling.GetInboundRule(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return x, false
	}
	return x, reach(w, r, "route.view", need, x.DepartmentID, calling.ErrRuleNotFound)
}

func (h *handlers) getInbound(w http.ResponseWriter, r *http.Request) {
	if x, ok := h.inbound(w, r, "route.view"); ok {
		kit.OK(w, r, x)
	}
}

func (h *handlers) updateInbound(w http.ResponseWriter, r *http.Request) {
	x, ok := h.inbound(w, r, "route.edit")
	if !ok {
		return
	}
	var in inboundFields
	if !kit.Bind(w, r, &in) {
		return
	}
	if err := in.apply(&x); err != nil {
		problem(w, r, err)
		return
	}
	if _, ok := h.didOf(w, r, x.DIDID); !ok {
		return
	}
	if !h.write(w, r, "update", func(tx *store.Tx) error {
		if err := h.s.UpdateInboundRule(r.Context(), tx, x); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "inbound_rule.updated", TargetType: "inbound_rule", TargetID: idText(x.ID),
			DepartmentID: x.DepartmentID})
	}) {
		return
	}
	x, err := calling.GetInboundRule(r.Context(), h.d.Store, x.ID)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	kit.OK(w, r, x)
}

func (h *handlers) deleteInbound(w http.ResponseWriter, r *http.Request) {
	x, ok := h.inbound(w, r, "route.edit")
	if !ok {
		return
	}
	if !h.write(w, r, "delete", func(tx *store.Tx) error {
		if err := h.s.DeleteInboundRule(r.Context(), tx, x.ID); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "inbound_rule.deleted", TargetType: "inbound_rule", TargetID: idText(x.ID),
			DepartmentID: x.DepartmentID})
	}) {
		return
	}
	kit.OK(w, r, nil)
}

// Outbound rules.

func (h *handlers) listOutbound(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	items, total, err := calling.ListOutboundRules(r.Context(), h.d.Store, authn.Grants(r).Scope("route.view"), limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	kit.OK(w, r, page(items, total, limit, offset))
}

type outboundFields struct {
	DepartmentID *string   `json:"department_id"`
	Position     *int      `json:"position"`
	Name         *string   `json:"name"`
	Prefix       *string   `json:"prefix"`
	MinLength    *int      `json:"min_length"`
	MaxLength    *int      `json:"max_length"`
	Extensions   *string   `json:"extensions"`
	StripDigits  *int      `json:"strip_digits"`
	Prepend      *string   `json:"prepend"`
	TrunkIDs     *[]string `json:"trunk_ids"`
	Shows        *string   `json:"shows"`
	CallerID     *string   `json:"caller_id"`
}

// apply puts the fields onto x; an empty department_id makes the rule the
// server's.
func (f outboundFields) apply(x *calling.OutboundRule) error {
	if f.DepartmentID != nil {
		if *f.DepartmentID == "" {
			x.DepartmentID = nil
		} else {
			id, ok := routeutil.ParseID(*f.DepartmentID)
			if !ok {
				return calling.ErrDepartmentInvalid
			}
			x.DepartmentID = &id
		}
	}
	if f.Position != nil {
		x.Position = *f.Position
	}
	if f.Name != nil {
		x.Name = *f.Name
	}
	if f.Prefix != nil {
		x.Prefix = *f.Prefix
	}
	if f.MinLength != nil {
		x.MinLength = *f.MinLength
	}
	if f.MaxLength != nil {
		x.MaxLength = *f.MaxLength
	}
	if f.Extensions != nil {
		x.Extensions = *f.Extensions
	}
	if f.StripDigits != nil {
		x.StripDigits = *f.StripDigits
	}
	if f.Prepend != nil {
		x.Prepend = *f.Prepend
	}
	if f.TrunkIDs != nil {
		x.TrunkIDs = *f.TrunkIDs
	}
	if f.Shows != nil {
		x.Shows = *f.Shows
		if x.Shows != calling.ShowsNumber && f.CallerID == nil {
			x.CallerID = ""
		}
	}
	if f.CallerID != nil {
		x.CallerID = *f.CallerID
	}
	return nil
}

func deptOf(id *int64) int64 {
	if id == nil {
		return 0
	}
	return *id
}

func (h *handlers) createOutbound(w http.ResponseWriter, r *http.Request) {
	var in outboundFields
	if !kit.Bind(w, r, &in) {
		return
	}
	x := calling.OutboundRule{TrunkIDs: []string{}, Shows: calling.ShowsExtension}
	if err := in.apply(&x); err != nil {
		problem(w, r, err)
		return
	}
	if !reachServer(w, r, "route.edit", "route.edit", x.DepartmentID, calling.ErrDepartmentInvalid) {
		return
	}
	var id int64
	if !h.write(w, r, "create", func(tx *store.Tx) error {
		var err error
		if id, err = h.s.CreateOutboundRule(r.Context(), tx, x); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "outbound_rule.created", TargetType: "outbound_rule", TargetID: idText(id),
			DepartmentID: deptOf(x.DepartmentID), Details: map[string]any{"name": x.Name}})
	}) {
		return
	}
	got, err := calling.GetOutboundRule(r.Context(), h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	kit.Created(w, r, got)
}

func (h *handlers) outbound(w http.ResponseWriter, r *http.Request, need string) (calling.OutboundRule, bool) {
	id, ok := pathID(w, r, "id", calling.ErrRuleNotFound)
	if !ok {
		return calling.OutboundRule{}, false
	}
	x, err := calling.GetOutboundRule(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return x, false
	}
	return x, reachServer(w, r, "route.view", need, x.DepartmentID, calling.ErrRuleNotFound)
}

func (h *handlers) getOutbound(w http.ResponseWriter, r *http.Request) {
	if x, ok := h.outbound(w, r, "route.view"); ok {
		kit.OK(w, r, x)
	}
}

func (h *handlers) updateOutbound(w http.ResponseWriter, r *http.Request) {
	x, ok := h.outbound(w, r, "route.edit")
	if !ok {
		return
	}
	var in outboundFields
	if !kit.Bind(w, r, &in) {
		return
	}
	if err := in.apply(&x); err != nil {
		problem(w, r, err)
		return
	}
	if !reachServer(w, r, "route.edit", "route.edit", x.DepartmentID, calling.ErrDepartmentInvalid) {
		return
	}
	if !h.write(w, r, "update", func(tx *store.Tx) error {
		if err := h.s.UpdateOutboundRule(r.Context(), tx, x); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "outbound_rule.updated", TargetType: "outbound_rule", TargetID: idText(x.ID),
			DepartmentID: deptOf(x.DepartmentID), Details: map[string]any{"name": x.Name}})
	}) {
		return
	}
	x, err := calling.GetOutboundRule(r.Context(), h.d.Store, x.ID)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	kit.OK(w, r, x)
}

func (h *handlers) deleteOutbound(w http.ResponseWriter, r *http.Request) {
	x, ok := h.outbound(w, r, "route.edit")
	if !ok {
		return
	}
	if !h.write(w, r, "delete", func(tx *store.Tx) error {
		if err := h.s.DeleteOutboundRule(r.Context(), tx, x.ID); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "outbound_rule.deleted", TargetType: "outbound_rule", TargetID: idText(x.ID),
			DepartmentID: deptOf(x.DepartmentID), Details: map[string]any{"name": x.Name}})
	}) {
		return
	}
	kit.OK(w, r, nil)
}

// The dry run.

type dryRunIn struct {
	ExtensionID string `json:"extension_id"`
	DeviceID    string `json:"device_id"`
	Number      string `json:"number"`
	Anonymous   bool   `json:"anonymous"`
}

type dryRunTrunk struct {
	TrunkID      string `json:"trunk_id"`
	TrunkName    string `json:"trunk_name"`
	Number       string `json:"number"`
	CallerID     string `json:"caller_id"`
	CallerIDE164 string `json:"caller_id_e164"`
	Skipped      string `json:"skipped"`
	// CarriesCallerID is false for a trunk that sends its own number
	// whatever the call asks for (from_user without send_pai).
	CarriesCallerID bool `json:"carries_caller_id"`
	// LastResort marks an emergency call's trunk that only other companies
	// may use (multi-company mode, decision P71).
	LastResort bool `json:"last_resort"`
	// OutgoingOff marks an emergency call's trunk whose outgoing calls are
	// off: tried only after every trunk with outgoing calls on (#1997).
	OutgoingOff bool `json:"outgoing_off,omitempty"`
	// SecondServer says what the call does with the line's second server,
	// as lines.EmergencyHop says it: "after", "first" (emergency calls,
	// while the line runs on it) or left out for a line without one.
	SecondServer string `json:"second_server,omitempty"`
	// Bridge marks a bridge: the other phone system places the call and
	// shows a number of its own.
	Bridge bool `json:"bridge,omitempty"`
}

// onSecond reports a line that runs on its second server, from the phone
// engine; nil when the engine is off.
func (h *handlers) onSecond() func(string) bool {
	if h.d.PBX == nil {
		return nil
	}
	return func(id string) bool {
		server, _ := h.d.PBX.ServerOf(id)
		return server == pbx.ServerSecond
	}
}

type dryRunDestination struct {
	Kind   string `json:"kind"`
	ID     string `json:"id"`
	Number string `json:"number"`
	Name   string `json:"name"`
}

type dryRunAnswer struct {
	Kind        string             `json:"kind"`
	Dialled     string             `json:"dialled"`
	Number      string             `json:"number"`
	Emergency   bool               `json:"emergency"`
	Anonymous   bool               `json:"anonymous"`
	RuleID      string             `json:"rule_id"`
	Destination *dryRunDestination `json:"destination"`
	Trunks      []dryRunTrunk      `json:"trunks"`
	// PassedRules are the rules that matched before RuleID but could use
	// none of their trunks, each with the reason for every trunk.
	PassedRules []dryRunPassedRule `json:"passed_rules"`
	// CallerIDWarning is true for an emergency call whose first trunk
	// cannot carry the emergency caller ID (decision P42).
	CallerIDWarning bool `json:"caller_id_warning"`
	// CallerIDSource says where an emergency call's caller ID comes from:
	// device, extension, site, department or server; "" when each trunk
	// shows its own number, and for other calls (#1859).
	CallerIDSource string `json:"caller_id_source"`
	// Bridge is true when the number goes across a bridge to another
	// phone system: its prefix and one of the other side's numbers.
	Bridge bool `json:"bridge"`
}

type dryRunPassedRule struct {
	RuleID string        `json:"rule_id"`
	Trunks []dryRunTrunk `json:"trunks"`
}

// decide answers what a number dialled by an extension would do, with
// the same code the engine routes calls with.
func (h *handlers) decide(w http.ResponseWriter, r *http.Request, emergencyOnly bool) {
	var in dryRunIn
	if !kit.Bind(w, r, &in) {
		return
	}
	extID, ok := routeutil.ParseID(in.ExtensionID)
	if !ok {
		problem(w, r, calling.ErrExtensionNotFound)
		return
	}
	x, err := calling.GetExtension(r.Context(), h.d.Store, extID)
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	if !authn.Grants(r).HasIn("route.view", x.DepartmentID) {
		problem(w, r, calling.ErrExtensionNotFound)
		return
	}
	ctx := r.Context()
	// A reading that includes every change made before this request.
	dir, err := h.s.Directory().Fresh(ctx)
	if err != nil {
		routeutil.Internal(w, r, "directory", err)
		return
	}
	u, err := dir.Extension(ctx, idText(x.ID))
	if err != nil {
		// A disabled extension calls nobody; the dry run shows what its
		// settings would do.
		u = engine.Extension{ID: idText(x.ID), Number: x.Number, Name: x.Name, DepartmentID: idText(x.DepartmentID),
			OutboundCallerID: x.OutboundCallerID, EmergencyCallerID: x.EmergencyCallerID, OutboundCalls: x.OutboundCalls}
	}
	var dev engine.Device
	if in.DeviceID != "" {
		if dev, err = dir.DeviceByResource(ctx, engine.EndpointPrefix+in.DeviceID); err != nil || dev.ExtensionID != u.ID {
			problem(w, r, calling.ErrDeviceNotFound)
			return
		}
	}
	routing, err := dir.Routing(ctx)
	if err == nil {
		// The engine routes with the bridges too (#444).
		routing, err = bridges.AddTo(ctx, h.d.Store, routing)
	}
	if err != nil {
		routeutil.Internal(w, r, "routing", err)
		return
	}
	d, err := engine.DecideOwn(ctx, dir, routing, u, dev, in.Number, in.Anonymous)
	if err != nil {
		routeutil.Internal(w, r, "decide", err)
		return
	}
	if emergencyOnly && d.Kind != engine.DecideEmergency {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.not_emergency_number", "not_emergency_number")
		return
	}
	out := dryRunAnswer{Kind: string(d.Kind), Dialled: d.Dialled, Number: d.Number, Emergency: d.Kind == engine.DecideEmergency,
		Anonymous: d.Anonymous, RuleID: d.RuleID, Trunks: []dryRunTrunk{}, PassedRules: []dryRunPassedRule{}}
	// A bridge among the trunks without a rule means the number went to
	// the bridge by its prefix.
	for _, candidate := range d.Trunks {
		if t, ok := routing.Trunks[candidate.TrunkID]; ok && t.Bridge != nil && d.RuleID == "" {
			out.Bridge = true
		}
	}
	if out.Emergency {
		_, out.CallerIDSource = routing.EmergencyCallerIDSource(u, dev)
	}
	if d.Kind == engine.DecideInternal {
		out.Destination = &dryRunDestination{Kind: string(d.Destination.Kind), ID: d.Destination.ID,
			Number: d.Destination.Number, Name: d.Destination.Extension.Name}
	}
	for _, candidate := range d.Trunks {
		if candidate.Skipped == "" {
			out.CallerIDWarning = out.Emergency && routing.Trunks[candidate.TrunkID].HidesCallerID
			break
		}
	}
	grants := authn.Grants(r)
	onSecond := h.onSecond()
	emergency := out.Emergency
	rows := func(choices []engine.TrunkChoice) []dryRunTrunk {
		out := []dryRunTrunk{}
		for _, candidate := range choices {
			row := dryRunTrunk{Skipped: candidate.Skipped, LastResort: candidate.LastResort, OutgoingOff: candidate.OutgoingOff}
			if trunk, found := routing.Trunks[candidate.TrunkID]; found && live.AccessToTrunk(trunk, routing.MultiCompany).VisibleTo(grants, "trunk.view") {
				row.TrunkID, row.TrunkName, row.Number = candidate.TrunkID, trunk.Name, candidate.Number
				row.CallerID, row.CallerIDE164 = candidate.CallerID, candidate.CallerIDE164
				row.CarriesCallerID, row.Bridge = !trunk.HidesCallerID, trunk.Bridge != nil
				// An outside call tries the second server after the line;
				// an emergency call first while the line runs on it
				var on func(string) bool
				if emergency {
					on = onSecond
				}
				row.SecondServer = lines.SecondServerOf(routing, candidate.TrunkID, on)
			}
			out = append(out, row)
		}
		return out
	}
	out.Trunks = rows(d.Trunks)
	for _, p := range d.PassedRules {
		out.PassedRules = append(out.PassedRules, dryRunPassedRule{RuleID: p.RuleID, Trunks: rows(p.Trunks)})
	}
	kit.OK(w, r, out)
}

func (h *handlers) dryRun(w http.ResponseWriter, r *http.Request)          { h.decide(w, r, false) }
func (h *handlers) emergencyDryRun(w http.ResponseWriter, r *http.Request) { h.decide(w, r, true) }

// Blocked numbers.

func (h *handlers) listBlocked(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	items, total, err := calling.ListBlockedNumbers(r.Context(), h.d.Store, authn.Grants(r).Scope("route.view"), limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	kit.OK(w, r, page(items, total, limit, offset))
}

func (h *handlers) createBlocked(w http.ResponseWriter, r *http.Request) {
	var in struct {
		DepartmentID string `json:"department_id"`
		Pattern      string `json:"pattern"`
		Direction    string `json:"direction"`
		Note         string `json:"note"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	b := calling.BlockedNumber{Pattern: in.Pattern, Direction: in.Direction, Note: in.Note}
	if b.Direction == "" {
		b.Direction = calling.BlockBoth
	}
	if in.DepartmentID != "" {
		id, ok := routeutil.ParseID(in.DepartmentID)
		if !ok {
			problem(w, r, calling.ErrDepartmentInvalid)
			return
		}
		b.DepartmentID = &id
	}
	if !reachServer(w, r, "route.edit", "route.edit", b.DepartmentID, calling.ErrDepartmentInvalid) {
		return
	}
	var id int64
	if !h.write(w, r, "create", func(tx *store.Tx) error {
		var err error
		if id, err = h.s.CreateBlockedNumber(r.Context(), tx, b); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "blocked_number.created", TargetType: "blocked_number", TargetID: idText(id),
			DepartmentID: deptOf(b.DepartmentID), Details: map[string]any{"pattern": b.Pattern, "direction": b.Direction}})
	}) {
		return
	}
	got, err := calling.GetBlockedNumber(r.Context(), h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	kit.Created(w, r, got)
}

func (h *handlers) deleteBlocked(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id", calling.ErrBlockNotFound)
	if !ok {
		return
	}
	b, err := calling.GetBlockedNumber(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	if !reachServer(w, r, "route.view", "route.edit", b.DepartmentID, calling.ErrBlockNotFound) {
		return
	}
	if !h.write(w, r, "delete", func(tx *store.Tx) error {
		if err := h.s.DeleteBlockedNumber(r.Context(), tx, id); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "blocked_number.deleted", TargetType: "blocked_number", TargetID: idText(id),
			DepartmentID: deptOf(b.DepartmentID), Details: map[string]any{"pattern": b.Pattern}})
	}) {
		return
	}
	kit.OK(w, r, nil)
}

// Refused ranges belong to the server: every route.view sees them,
// changing them needs route.edit from a system role.

func (h *handlers) listRanges(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 100, 500)
	if !ok {
		return
	}
	items, total, err := calling.ListRefusedRanges(r.Context(), h.d.Store, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	kit.OK(w, r, page(items, total, limit, offset))
}

func (h *handlers) createRange(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Prefix  string `json:"prefix"`
		Allowed bool   `json:"allowed"`
		Note    string `json:"note"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	if !authn.Grants(r).Scope("route.edit").All {
		routeutil.ForbiddenServer(w, r, "route.edit")
		return
	}
	var id int64
	if !h.write(w, r, "create", func(tx *store.Tx) error {
		var err error
		if id, err = h.s.CreateRefusedRange(r.Context(), tx, calling.RefusedRange{Prefix: in.Prefix, Allowed: in.Allowed, Note: in.Note}); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "refused_range.created", TargetType: "refused_range", TargetID: idText(id),
			Details: map[string]any{"prefix": strings.ToLower(in.Prefix), "allowed": in.Allowed}})
	}) {
		return
	}
	rr, err := calling.GetRefusedRange(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	kit.Created(w, r, rr)
}

func (h *handlers) deleteRange(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id", calling.ErrRangeNotFound)
	if !ok {
		return
	}
	if !authn.Grants(r).Scope("route.edit").All {
		routeutil.ForbiddenServer(w, r, "route.edit")
		return
	}
	if !h.write(w, r, "delete", func(tx *store.Tx) error {
		rr, err := calling.GetRefusedRange(r.Context(), tx, id)
		if err != nil {
			return err
		}
		if err := h.s.DeleteRefusedRange(r.Context(), tx, id); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "refused_range.deleted", TargetType: "refused_range", TargetID: idText(id),
			Details: map[string]any{"prefix": rr.Prefix, "allowed": rr.Allowed}})
	}) {
		return
	}
	kit.OK(w, r, nil)
}

// The emergency route.

func (h *handlers) getEmergency(w http.ResponseWriter, r *http.Request) {
	e, err := calling.GetEmergency(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	// A department role sees its own departments' settings only.
	scope := authn.Grants(r).Scope("route.view")
	kept := []calling.DepartmentEmergency{}
	for _, d := range e.Departments {
		if scope.Contains(d.DepartmentID) {
			kept = append(kept, d)
		}
	}
	e.Departments = kept
	plan, err := h.emergencyPlan(r)
	if err != nil {
		routeutil.Internal(w, r, "emergency plan", err)
		return
	}
	// Internal numbers that call the emergency services, in the
	// departments the person sees (P153)
	all, err := calling.NumberClashes(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "number clashes", err)
		return
	}
	clashes := []calling.NumberClash{}
	for _, c := range all {
		if scope.Contains(c.DepartmentID) {
			clashes = append(clashes, c)
		}
	}
	numbers, err := calling.Plan(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "number plan", err)
		return
	}
	codes, err := calling.FeatureCodeClashes(r.Context(), h.d.Store, numbers)
	if err != nil {
		routeutil.Internal(w, r, "dial code clashes", err)
		return
	}
	allSites, err := calling.SiteEmergencies(r.Context(), h.d.Store)
	if err == nil {
		err = lines.Reader{PBX: h.d.PBX, Live: h.d.Live}.SiteLines(r.Context(), h.d.Store, allSites)
	}
	if err != nil {
		routeutil.Internal(w, r, "site countries", err)
		return
	}
	siteList := []calling.SiteEmergency{}
	for _, s := range allSites {
		if s.DepartmentID == nil || scope.Contains(*s.DepartmentID) {
			siteList = append(siteList, s)
		}
	}
	kit.OK(w, r, emergencyAnswer{EmergencySettings: e, EmergencyPlanAnswer: plan.Answer, CallersTotal: plan.CallersTotal,
		NumberClashes: clashes, DialCodeClashes: codes, Sites: siteList})
}

// emergencyNumbers is what every signed-in person learns of the server's
// emergency calls: its country, the emergency numbers of the country's
// plan and every form in which the server takes one, mapped to the number
// it sends (numbering.Plan.EmergencyForms, keys without separators).
type emergencyNumbers struct {
	Country string            `json:"country"`
	Numbers []string          `json:"numbers"`
	Forms   map[string]string `json:"forms"`
}

// getEmergencyNumbers tells the apps which numbers the server places as
// emergency calls, so that they place such a call with the microphone
// off and say so on a link (P84, P90). The trunks, caller IDs and routes
// stay behind route.view (GET /api/emergency).
func (h *handlers) getEmergencyNumbers(w http.ResponseWriter, r *http.Request) {
	plan, err := calling.Plan(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	kit.OK(w, r, emergencyNumbers{
		Country: plan.Country,
		Numbers: slices.Clone(plan.EmergencyPlan.Numbers),
		Forms:   plan.EmergencyForms(),
	})
}

// emergencyCallersShown is how many callers with a number of their own
// GET /api/emergency names; callers_total counts them all.
const emergencyCallersShown = 200

// emergencyAnswer is the emergency settings with what an emergency call
// does (lines.Plan): the route of calls without one of their own, each
// department's own the person sees, and the callers with a number of
// their own.
type emergencyAnswer struct {
	calling.EmergencySettings
	lines.EmergencyPlanAnswer
	CallersTotal int `json:"callers_total"`
	// NumberClashes are internal numbers that call the emergency services
	// when dialled, so nobody reaches what they belong to.
	NumberClashes []calling.NumberClash `json:"number_clashes"`
	// DialCodeClashes are saved dial codes that call the emergency
	// services when dialled, so their feature never runs.
	DialCodeClashes []calling.DialCodeClash `json:"dial_code_clashes"`
	// Sites are the sites with their own country (P156): their emergency
	// numbers leave through their department's own line.
	Sites []calling.SiteEmergency `json:"sites"`
}

// emergencyPlanned is lines.Plan's answer for one person, with the number
// of callers before it was cut to emergencyCallersShown.
type emergencyPlanned struct {
	Answer       lines.EmergencyPlanAnswer
	Routing      *engine.Routing
	CallersTotal int
}

// emergencyPlan works out what an emergency call does, as the person may
// see it: lines they may not see (GET /api/trunks does not list them)
// are counted, departments and callers outside their route.view are left
// out.
func (h *handlers) emergencyPlan(r *http.Request) (emergencyPlanned, error) {
	ctx := r.Context()
	dir, err := h.s.Directory().Fresh(ctx)
	if err != nil {
		return emergencyPlanned{}, err
	}
	routing, err := dir.Routing(ctx)
	if err != nil {
		return emergencyPlanned{}, err
	}
	g := authn.Grants(r)
	seen, _, err := calling.ListTrunks(ctx, h.d.Store, g.Scope("trunk.view"), 10000, 0)
	if err != nil {
		return emergencyPlanned{}, err
	}
	visible := map[string]bool{}
	for _, t := range seen {
		visible[idText(t.ID)] = true
	}
	scope := g.Scope("route.view")
	// The callers name extensions and phones: only those the person may
	// also see in the lists of extensions and phones.
	extScope := bothScopes(scope, g.Scope("extension.view"))
	callers, err := emergencyCallers(ctx, h.d.Store, extScope, bothScopes(extScope, g.Scope("device.view")))
	if err != nil {
		return emergencyPlanned{}, err
	}
	// The sites as the Sites page shows them: only to someone with
	// trunk.view, whose sites of no department are listed for any scope
	siteList := []lines.SiteSource{}
	if g.Has("trunk.view") {
		if siteList, err = emergencySites(ctx, h.d.Store, bothScopes(scope, g.Scope("trunk.view")), routing); err != nil {
			return emergencyPlanned{}, err
		}
	}
	plan := lines.Plan(lines.PlanInput{
		Routing:  routing,
		SeesLine: func(id string) bool { return visible[id] },
		SeesDepartment: func(id string) bool {
			n, ok := routeutil.ParseID(id)
			return ok && scope.Contains(n)
		},
		Callers:  callers,
		Sites:    siteList,
		OnSecond: h.onSecond(),
	})
	out := emergencyPlanned{Answer: plan, Routing: routing, CallersTotal: len(plan.Callers)}
	if len(out.Answer.Callers) > emergencyCallersShown {
		out.Answer.Callers = out.Answer.Callers[:emergencyCallersShown]
	}
	return out, nil
}

// emergencySites are the sites a scope reaches (the sites page's
// trunk.view and the plan's route.view), each with a phone there as the
// directory gives it to the engine: at the site, with the site's
// department, its own country when that differs from the server's, and
// the site's emergency caller ID (#1859).
func emergencySites(ctx context.Context, q store.Querier, scope access.Scope, r *engine.Routing) ([]lines.SiteSource, error) {
	list, err := sites.List(ctx, q, scope)
	if err != nil {
		return nil, err
	}
	server := ""
	if r.Plan != nil {
		server = r.Plan.Country
	}
	out := []lines.SiteSource{}
	for _, s := range list {
		dept := ""
		if s.DepartmentID != nil {
			dept = idText(*s.DepartmentID)
		}
		dev := engine.Device{AtSite: true, EmergencyDepartment: dept, SiteEmergencyCallerID: s.EmergencyCallerID}
		if s.Country != "" && s.Country != server && dept != "" {
			dev.Country = s.Country
		}
		out = append(out, lines.SiteSource{ID: idText(s.ID), Name: s.Name, DepartmentID: dept, Device: dev})
	}
	return out, nil
}

// emergencyCallers are the extensions that are on in a scope, with their
// devices that are on in devScope, where the extension or a device has an
// emergency caller ID of its own: the callers whose emergency calls may
// show another number than their department's.
func emergencyCallers(ctx context.Context, q store.Querier, scope, devScope access.Scope) ([]lines.CallerSource, error) {
	exts, _, err := calling.ListExtensions(ctx, q, scope, calling.ExtensionFilter{}, 1000000, 0)
	if err != nil {
		return nil, err
	}
	devs, _, err := calling.ListDevices(ctx, q, devScope, 0, 1000000, 0)
	if err != nil {
		return nil, err
	}
	byExt := map[int64][]engine.Device{}
	for _, d := range devs {
		if d.Enabled && d.EmergencyCallerID != "" {
			byExt[d.ExtensionID] = append(byExt[d.ExtensionID], engine.Device{ID: idText(d.ID), ExtensionID: idText(d.ExtensionID),
				Name: d.Name, EmergencyCallerID: d.EmergencyCallerID})
		}
	}
	var out []lines.CallerSource
	for _, x := range exts {
		if !x.Enabled || (x.EmergencyCallerID == "" && len(byExt[x.ID]) == 0) {
			continue
		}
		out = append(out, lines.CallerSource{
			Extension: engine.Extension{ID: idText(x.ID), Number: x.Number, Name: x.Name, DepartmentID: idText(x.DepartmentID),
				EmergencyCallerID: x.EmergencyCallerID},
			Devices: byExt[x.ID],
		})
	}
	return out, nil
}

func (h *handlers) setEmergency(w http.ResponseWriter, r *http.Request) {
	var in struct {
		TrunkID     *string `json:"trunk_id"`
		CallerID    *string `json:"caller_id"`
		RingSeconds *int    `json:"ring_seconds"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	if !authn.Grants(r).Scope("trunk.edit").All {
		routeutil.ForbiddenServer(w, r, "trunk.edit")
		return
	}
	e, err := calling.GetEmergency(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	if in.TrunkID != nil {
		e.TrunkID = *in.TrunkID
	}
	if in.CallerID != nil {
		e.CallerID = *in.CallerID
	}
	if !h.write(w, r, "emergency", func(tx *store.Tx) error {
		if err := h.s.SetServerEmergency(r.Context(), tx, e.Country, e.AreaCode, e.TrunkID, e.CallerID); err != nil {
			return err
		}
		details := map[string]any{"trunk_id": e.TrunkID, "caller_id": e.CallerID}
		if in.RingSeconds != nil {
			if err := h.s.SetEmergencyRing(r.Context(), tx, *in.RingSeconds); err != nil {
				return err
			}
			details["ring_seconds"] = *in.RingSeconds
		}
		return audit(r, tx, auditlog.Entry{Action: "emergency.updated", TargetType: "emergency", Details: details})
	}) {
		return
	}
	h.getEmergency(w, r)
}

func (h *handlers) setDepartmentEmergency(w http.ResponseWriter, r *http.Request) {
	dept, ok := pathID(w, r, "id", calling.ErrDepartmentNotFound)
	if !ok {
		return
	}
	if !reach(w, r, "route.view", "route.edit", dept, calling.ErrDepartmentNotFound) {
		return
	}
	if _, found, err := access.GetDepartment(r.Context(), h.d.Store, dept); err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	} else if !found {
		problem(w, r, calling.ErrDepartmentNotFound)
		return
	}
	var in struct {
		TrunkID  string `json:"trunk_id"`
		CallerID string `json:"caller_id"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	if in.TrunkID != "" {
		trunk, ok := routeutil.ParseID(in.TrunkID)
		if !ok {
			problem(w, r, calling.ErrTrunkNotFound)
			return
		}
		if !h.trunkUsable(w, r, "trunk.edit", trunk, dept) {
			return
		}
	}
	if !h.write(w, r, "emergency", func(tx *store.Tx) error {
		if err := h.s.SetDepartmentEmergency(r.Context(), tx, calling.DepartmentEmergency{DepartmentID: dept, TrunkID: in.TrunkID, CallerID: in.CallerID}); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "emergency.department_updated", TargetType: "department", TargetID: idText(dept),
			DepartmentID: dept, Details: map[string]any{"trunk_id": in.TrunkID, "caller_id": in.CallerID}})
	}) {
		return
	}
	h.getEmergency(w, r)
}

// Calling settings.

type settingsAnswer struct {
	Country                    string `json:"country"`
	AreaCode                   string `json:"area_code"`
	JournalRetentionDays       int    `json:"journal_retention_days"`
	InboundFallbackExtensionID string `json:"inbound_fallback_extension_id"`
	// ForwardedCaller is what a forwarded call shows: own or caller (#3188)
	ForwardedCaller string `json:"forwarded_caller"`
	// PhonesOutside: the phones of extensions without a person may forward to
	// outside numbers by dial code (#3260)
	PhonesOutside bool `json:"phones_forward_outside"`
}

func (h *handlers) readSettings(r *http.Request) (settingsAnswer, error) {
	e, err := calling.GetEmergency(r.Context(), h.d.Store)
	if err != nil {
		return settingsAnswer{}, err
	}
	fb, _, err := h.d.Store.GetConfig(r.Context(), calling.KeyFallbackExtension)
	if err != nil {
		return settingsAnswer{}, err
	}
	days, err := calling.RetentionDays(r.Context(), h.d.Store)
	if errors.Is(err, calling.ErrRetentionSetting) {
		// Shown as the default, so a new number can be saved over it
		days, err = calling.DefaultRetentionDays, nil
	}
	if err != nil {
		return settingsAnswer{}, err
	}
	shown, _, err := h.d.Store.GetConfig(r.Context(), calling.KeyForwardedCaller)
	if err != nil {
		return settingsAnswer{}, err
	}
	outside, err := forwarding.PhonesOutside(r.Context(), h.d.Store)
	if err != nil {
		return settingsAnswer{}, err
	}
	return settingsAnswer{PhonesOutside: outside, ForwardedCaller: cmp.Or(shown, calling.ForwardedOwn), Country: e.Country, AreaCode: e.AreaCode, JournalRetentionDays: days,
		InboundFallbackExtensionID: fb}, nil
}

func (h *handlers) getSettings(w http.ResponseWriter, r *http.Request) {
	s, err := h.readSettings(r)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	kit.OK(w, r, s)
}

func (h *handlers) setSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Country                    *string `json:"country"`
		AreaCode                   *string `json:"area_code"`
		JournalRetentionDays       *int    `json:"journal_retention_days"`
		InboundFallbackExtensionID *string `json:"inbound_fallback_extension_id"`
		ForwardedCaller            *string `json:"forwarded_caller"`
		PhonesOutside              *bool   `json:"phones_forward_outside"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	keeping := h.a.Keeping()
	defer keeping.Done()
	cur, err := h.readSettings(r)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	e, err := calling.GetEmergency(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	countryChanged := in.Country != nil && *in.Country != cur.Country
	if in.Country != nil {
		cur.Country = *in.Country
	}
	if in.AreaCode != nil {
		cur.AreaCode = *in.AreaCode
	}
	if in.ForwardedCaller != nil {
		if cur.ForwardedCaller = *in.ForwardedCaller; cur.ForwardedCaller != calling.ForwardedOwn && cur.ForwardedCaller != calling.ForwardedCaller {
			problem(w, r, calling.ErrForwardedCallerInvalid)
			return
		}
	}
	p := authn.From(r)
	proved := p == nil || p.Session == nil && p.App == nil || h.a.SessionSteppedUp(r)
	var keep authn.Keep
	if in.JournalRetentionDays != nil {
		if *in.JournalRetentionDays < 0 || *in.JournalRetentionDays > 3650 {
			routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.setting_out_of_range", "setting_out_of_range")
			return
		}
		before, err := calling.RetentionDays(r.Context(), h.d.Store)
		if errors.Is(err, calling.ErrRetentionSetting) {
			before, err = 0, nil // the journal deletes nothing then
		}
		if err != nil {
			routeutil.Internal(w, r, "read", err)
			return
		}
		keep = authn.KeepDays("journal_retention_days", before, *in.JournalRetentionDays)
		if !keeping.MayKeepLess(w, r, authn.RetentionToken, keep) {
			return
		}
		cur.JournalRetentionDays = *in.JournalRetentionDays
	}
	if in.InboundFallbackExtensionID != nil {
		cur.InboundFallbackExtensionID = *in.InboundFallbackExtensionID
		if v := cur.InboundFallbackExtensionID; v != "" {
			id, ok := routeutil.ParseID(v)
			if !ok {
				problem(w, r, calling.ErrExtensionNotFound)
				return
			}
			if _, err := calling.GetExtension(r.Context(), h.d.Store, id); err != nil {
				fail(w, r, "read", err)
				return
			}
		}
	}
	var ended []forwarding.EndedForward
	if !h.write(w, r, "settings", func(tx *store.Tx) error {
		added, err := h.s.ChangeServerCountry(r.Context(), tx, cur.Country, cur.AreaCode, e.TrunkID, e.CallerID)
		if err != nil {
			return err
		}
		if in.JournalRetentionDays != nil {
			if err := h.s.SetConfig(r.Context(), tx, calling.KeyRetentionDays, strconv.Itoa(cur.JournalRetentionDays)); err != nil {
				return err
			}
		}
		if err := h.s.SetConfig(r.Context(), tx, calling.KeyFallbackExtension, cur.InboundFallbackExtensionID); err != nil {
			return err
		}
		if err := h.s.SetConfig(r.Context(), tx, calling.KeyForwardedCaller, cur.ForwardedCaller); err != nil {
			return err
		}
		details := map[string]any{"country": cur.Country, "area_code": cur.AreaCode, "forwarded_caller": cur.ForwardedCaller, "journal_retention_days": cur.JournalRetentionDays}
		if in.JournalRetentionDays != nil {
			authn.KeepAudit(details, keep)
		}
		if in.PhonesOutside != nil {
			was, err := forwarding.HoldPhonesOutside(r.Context(), tx)
			if err != nil {
				return err
			}
			if *in.PhonesOutside && !was && !proved {
				// Whoever stands at such a phone can spend the company's money then
				routeutil.Fail(w, r, http.StatusForbidden, "api_errors.step_up_required", "step_up_required")
				return routeutil.ErrAnswered
			}
			details["phones_forward_outside"] = *in.PhonesOutside
			if err := forwarding.SetPhonesOutside(r.Context(), tx, h.s, *in.PhonesOutside); err != nil {
				return err
			}
			if !*in.PhonesOutside && h.d.Forwarding != nil {
				if ended, err = h.d.Forwarding.EndPhoneForwards(r.Context(), tx, 0); err != nil {
					return err
				}
				for _, e := range ended {
					if err := audit(r, tx, e.Audit()); err != nil {
						return err
					}
				}
			}
		}
		if len(added.Refused) > 0 {
			details["refused_ranges_added"] = added.Refused
		}
		if len(added.Allowed) > 0 {
			details["always_allowed_added"] = added.Allowed
		}
		return audit(r, tx, auditlog.Entry{Action: "calling.settings_updated", TargetType: "settings", TargetID: "calling", Details: details})
	}) {
		return
	}
	if h.d.Forwarding != nil {
		h.d.Forwarding.PhoneForwardsEnded(ended)
	}
	if countryChanged && h.d.Bus != nil {
		// Another country, other emergency numbers: every signed-in app
		// reads them again (#1362).
		h.d.Bus.Publish(events.Event{Type: live.BusType, Payload: &live.Message{
			Type: live.TypeEmergencyChanged, At: httpx.TimeOf(time.Now()),
		}})
	}
	h.getSettings(w, r)
}

// bothScopes is the departments both scopes reach.
func bothScopes(a, b access.Scope) access.Scope {
	switch {
	case a.All:
		return b
	case b.All:
		return a
	}
	out := access.Scope{IDs: []int64{}}
	for _, id := range a.IDs {
		if b.Contains(id) {
			out.IDs = append(out.IDs, id)
		}
	}
	return out
}
