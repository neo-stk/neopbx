package calling

import (
	"errors"
	"net/http"
	"slices"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// The routes the console pages of trunks, numbers and call rules need
// besides the records themselves: the destinations to pick from, DIDs by
// range, the order of the outbound rules, a new REGISTER for a trunk and
// the countries with a number plan.
func (h *handlers) registerTrunkPages() {
	d := h.d
	d.Router.Get("/api/destinations", h.listDestinations, d.RequireAuth)
	d.Router.Post("/api/dids/range", h.createDIDRange, d.RequirePermission("number.edit"))
	d.Router.Post("/api/dids/import", h.importDIDs, d.RequirePermission("number.edit"), routeutil.ImportUpload())
	d.Router.Put("/api/outbound-rules/order", h.orderOutbound, d.RequirePermission("route.edit"))
	d.Router.Post("/api/trunks/{id}/register", h.registerTrunk, d.RequirePermission("trunk.edit"))
	d.Router.Get("/api/calling/countries", h.listCountries, d.RequirePermission("server.config"))
}

// destinationViews are the permissions whose pages point calls at
// destinations: DIDs, inbound rules and a trunk's default destination.
var destinationViews = []string{"number.view", "route.view", "trunk.view", "extension.view"}

// kindViews are the permissions whose pages list the destinations of one kind.
// Whoever has one may pick that kind too when the picker asks for it by name.
var kindViews = map[string]string{
	"ring_group": "ringgroup.view",
	"queue":      "queue.view",
	"ivr_menu":   "ivr.view",
	"call_flow":  "callflow.view",
	"voicemail":  "voicemail.view",
}

// listDestinations lists what a call can be sent to, for the pickers of
// the console. It reads the number space, so the destination kinds a
// later feature adds appear without a change here. A person sees the
// destinations of the departments any of destinationViews reaches, and of
// a kind it asks for by name those of the kind's own page (kindViews).
func (h *handlers) listDestinations(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	g := authn.Grants(r)
	scope := access.Scope{}
	for _, p := range destinationViews {
		s := g.Scope(p)
		if s.All {
			scope = s
			break
		}
		for _, id := range s.IDs {
			if !slices.Contains(scope.IDs, id) {
				scope.IDs = append(scope.IDs, id)
			}
		}
	}
	f, ok := routeutil.DestinationQuery(w, r)
	if !ok {
		return
	}
	reached := !scope.None()
	for _, k := range f.Kinds {
		if p := kindViews[k]; p != "" && !g.Scope(p).None() {
			own, ok := routeutil.ForDepartment(w, r, h.d.Store, g.Scope(p))
			if !ok {
				return
			}
			f.Also = append(f.Also, calling.Reach{Kind: k, Scope: own})
			reached = true
		}
	}
	if !reached {
		routeutil.Forbidden(w, r, "")
		return
	}
	if scope, ok = routeutil.ForDepartment(w, r, h.d.Store, scope); !ok {
		return
	}
	if v := r.URL.Query().Get("department_id"); v != "" {
		if f.DepartmentID, ok = routeutil.ParseID(v); !ok {
			routeutil.BadFilter(w, r, "department_id")
			return
		}
	}
	items, total, err := calling.ListDestinations(r.Context(), h.d.Store, scope, f, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	kit.OK(w, r, page(items, total, limit, offset))
}

// createDIDRange adds every number from first to last as a DID on one
// trunk, all or none.
func (h *handlers) createDIDRange(w http.ResponseWriter, r *http.Request) {
	var in struct {
		First        string               `json:"first"`
		Last         string               `json:"last"`
		TrunkID      string               `json:"trunk_id"`
		DepartmentID string               `json:"department_id"`
		Name         string               `json:"name"`
		ShowName     string               `json:"show_name"`
		Destination  *calling.Destination `json:"destination"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	numbers, err := calling.DIDRange(in.First, in.Last)
	if err != nil {
		problem(w, r, err)
		return
	}
	dept, err := h.departmentFor(r, in.DepartmentID)
	if err != nil {
		problem(w, r, err)
		return
	}
	trunk, ok := routeutil.ParseID(in.TrunkID)
	if !ok {
		problem(w, r, calling.ErrTrunkNotFound)
		return
	}
	if !authn.Grants(r).HasIn("number.edit", dept) {
		routeutil.Forbidden(w, r, "number.edit")
		return
	}
	if !h.trunkUsable(w, r, "number.edit", trunk, dept) {
		return
	}
	var ids []int64
	if !h.write(w, r, "create", func(tx *store.Tx) error {
		var err error
		if ids, err = h.s.CreateDIDs(r.Context(), tx, numbers, calling.DID{TrunkID: trunk, DepartmentID: dept, Name: in.Name, ShowName: in.ShowName, Destination: in.Destination}); err != nil {
			return takenNumbers(r, err)
		}
		return audit(r, tx, auditlog.Entry{Action: "did.range_created", TargetType: "trunk", TargetID: idText(trunk),
			DepartmentID: dept, Details: map[string]any{"first": numbers[0], "last": numbers[len(numbers)-1], "count": len(numbers)}})
	}) {
		return
	}
	out := make([]calling.DID, 0, len(ids))
	for _, id := range ids {
		d, err := calling.GetDID(r.Context(), h.d.Store, id)
		if err != nil {
			routeutil.Internal(w, r, "read", err)
			return
		}
		out = append(out, d)
	}
	items, err := h.withFax(r, out)
	if err != nil {
		routeutil.Internal(w, r, "fax detection", err)
		return
	}
	kit.Created(w, r, didItems{Items: items})
}

// takenNumbers is the error of adding DIDs as r may read it: which numbers
// are taken is told only to who sees them all, as they may be another
// department's or company's.
func takenNumbers(r *http.Request, err error) error {
	var p *calling.Problem
	if errors.As(err, &p) && p.Code == "did_taken" && !authn.Grants(r).Scope("number.view").All {
		return calling.ErrDIDTaken
	}
	return err
}

type didItems struct {
	Items []didAnswer `json:"items"`
}

// orderOutbound puts the outbound rules a person sees into a new order.
// ids names every one of them once; the positions of the rules that move
// change, and each of those needs route.edit where it applies (a rule of
// the server needs it from a system role).
func (h *handlers) orderOutbound(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs []string `json:"ids"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	g := authn.Grants(r)
	list, _, err := calling.ListOutboundRules(r.Context(), h.d.Store, g.Scope("route.view"), 100000, 0)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	moves, err := calling.RuleOrder(list, in.IDs)
	if err != nil {
		problem(w, r, err)
		return
	}
	// The audit entry belongs to the department when every moved rule is
	// one of its rules, so the department's own audit log shows it.
	var dept int64
	oneDepartment := true
	for _, x := range list {
		if _, moved := moves[x.ID]; !moved {
			continue
		}
		if x.DepartmentID == nil && !g.Scope("route.edit").All {
			routeutil.ForbiddenServer(w, r, "route.edit")
			return
		}
		if x.DepartmentID != nil && !g.HasIn("route.edit", *x.DepartmentID) {
			routeutil.Forbidden(w, r, "route.edit")
			return
		}
		switch {
		case x.DepartmentID == nil || dept != 0 && dept != *x.DepartmentID:
			oneDepartment = false
		case dept == 0:
			dept = *x.DepartmentID
		}
	}
	if !oneDepartment {
		dept = 0
	}
	if len(moves) > 0 && !h.write(w, r, "order", func(tx *store.Tx) error {
		if err := h.s.SetRulePositions(r.Context(), tx, moves); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "outbound_rule.reordered", TargetType: "outbound_rule",
			DepartmentID: dept, Details: map[string]any{"order": in.IDs, "moved": len(moves)}})
	}) {
		return
	}
	items, total, err := calling.ListOutboundRules(r.Context(), h.d.Store, g.Scope("route.view"), 500, 0)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	kit.OK(w, r, page(items, total, 500, 0))
}

// registerTrunk has Asterisk send the trunk's REGISTER again now. The
// answer comes before the provider's; GET /api/trunks/{id}/status shows
// it once Asterisk has it. The server watches the sign-in meanwhile and
// sends it again when Asterisk drops it (pbx.Service.WatchRegistration).
// While the last sign-in still waits for its answer it sends none and
// answers 409 trunk_sign_in_under_way (signInUnderWay).
func (h *handlers) registerTrunk(w http.ResponseWriter, r *http.Request) {
	t, ok := h.trunk(w, r, "trunk.edit")
	if !ok {
		return
	}
	if h.d.PBX == nil {
		off(w, r)
		return
	}
	err := h.d.PBX.RefreshRegistration(r.Context(), "trk-"+idText(t.ID))
	if signInUnderWay(w, r, err) {
		return
	}
	switch {
	case errors.Is(err, pbx.ErrNoRegistration):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.trunk_not_registering", "trunk_not_registering")
		return
	case errors.Is(err, pbx.ErrNotRunning):
		routeutil.Fail(w, r, http.StatusServiceUnavailable, "api_errors.pbx_asterisk_not_running", "asterisk_not_running")
		return
	case err != nil:
		routeutil.Internal(w, r, "register", err)
		return
	}
	h.d.PBX.WatchRegistration("trk-" + idText(t.ID))
	if err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		return audit(r, tx, auditlog.Entry{Action: "trunk.registration_sent", TargetType: "trunk", TargetID: idText(t.ID),
			Details: map[string]any{"name": t.Name}})
	}); err != nil {
		routeutil.Internal(w, r, "audit", err)
		return
	}
	kit.OK(w, r, nil)
}

type countryPlan struct {
	Country          string   `json:"country"`
	CountryCode      string   `json:"country_code"`
	NationalPrefix   string   `json:"national_prefix"`
	EmergencyNumbers []string `json:"emergency_numbers"`
}

// listCountries lists the countries with a number plan, for the calling
// settings.
func (h *handlers) listCountries(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 100, 500)
	if !ok {
		return
	}
	out := []countryPlan{}
	for _, c := range numbering.Countries() {
		p, err := numbering.Get(c)
		if err != nil {
			routeutil.Internal(w, r, "plan", err)
			return
		}
		out = append(out, countryPlan{Country: p.Country, CountryCode: p.CountryCode, NationalPrefix: p.NationalPrefix,
			EmergencyNumbers: slices.Clone(p.EmergencyPlan.Numbers)})
	}
	total := len(out)
	out = out[min(offset, total):min(offset+limit, total)]
	kit.OK(w, r, page(out, total, limit, offset))
}
