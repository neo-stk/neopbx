package calling

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/lines"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/providers"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
)

func (h *handlers) registerTrunks() {
	d := h.d
	d.Router.Get("/api/providers", h.listProviders, d.RequirePermission("trunk.view"))
	d.Router.Get("/api/providers/{id}", h.getProvider, d.RequirePermission("trunk.view"))

	d.Router.Get("/api/trunks", h.listTrunks, d.RequirePermission("trunk.view"))
	d.Router.Post("/api/trunks", h.createTrunk, d.RequirePermission("trunk.edit"))
	d.Router.Get("/api/trunks/{id}", h.getTrunk, d.RequirePermission("trunk.view"))
	d.Router.Patch("/api/trunks/{id}", h.updateTrunk, d.RequirePermission("trunk.edit"))
	d.Router.Delete("/api/trunks/{id}", h.deleteTrunk, d.RequirePermission("trunk.edit"))
	d.Router.Get("/api/trunks/{id}/status", h.trunkStatus, d.RequirePermission("trunk.view"))
	d.Router.Put("/api/trunks/{id}/departments", h.setTrunkDepartments, d.RequirePermission("trunk.edit"))

	d.Router.Get("/api/dids", h.listDIDs, d.RequirePermission("number.view"))
	d.Router.Post("/api/dids", h.createDID, d.RequirePermission("number.edit"))
	d.Router.Get("/api/dids/{id}", h.getDID, d.RequirePermission("number.view"))
	d.Router.Patch("/api/dids/{id}", h.updateDID, d.RequirePermission("number.edit"))
	d.Router.Delete("/api/dids/{id}", h.deleteDID, d.RequirePermission("number.edit"))
}

// Provider templates.

type providerField struct {
	ID        string `json:"id"`
	LabelKey  string `json:"label_key"`
	Required  bool   `json:"required"`
	PerNumber bool   `json:"per_number"`
}

type providerVariant struct {
	ID                   string             `json:"id"`
	LabelKey             string             `json:"label_key"`
	Mode                 string             `json:"mode"`
	LoginPerNumber       bool               `json:"login_per_number"`
	LoginPerBlock        bool               `json:"login_per_block"`
	Transports           []string           `json:"transports"`
	SRTPTransports       []string           `json:"srtp_transports"`
	RecommendedTransport string             `json:"recommended_transport"`
	Fields               []providerField    `json:"fields"`
	Profile              *providers.Profile `json:"profile,omitempty"`
}

type provider struct {
	ID       string            `json:"id"`
	Country  string            `json:"country"`
	Provider string            `json:"provider"`
	Product  string            `json:"product"`
	Aliases  []string          `json:"aliases"`
	Sources  []string          `json:"sources"`
	Variants []providerVariant `json:"variants"`
}

// providerPage is the catalogue's page with the server's country, whose
// templates come first.
type providerPage struct {
	Items   []provider `json:"items"`
	Total   int        `json:"total"`
	Limit   int        `json:"limit"`
	Offset  int        `json:"offset"`
	Country string     `json:"country"`
}

// providerOf shows a template. With r it carries each variant's profile, whose
// notes are the template's hints in the reader's language.
func providerOf(t providers.Template, r *http.Request) provider {
	p := provider{ID: t.ID, Country: t.Country, Provider: t.Provider, Product: t.Product,
		Aliases: append([]string{}, t.Aliases...), Sources: []string{}, Variants: []providerVariant{}}
	for _, s := range t.Sources {
		p.Sources = append(p.Sources, s.URL)
	}
	for _, v := range t.Variants {
		pv := providerVariant{ID: v.ID, LabelKey: v.LabelKey, Mode: v.Mode, LoginPerNumber: v.LoginPerNumber, LoginPerBlock: v.LoginPerBlock,
			RecommendedTransport: v.RecommendedTransport, Transports: []string{}, SRTPTransports: []string{}, Fields: []providerField{}}
		for _, tr := range v.Transports {
			pv.Transports = append(pv.Transports, tr.Protocol)
			if tr.SRTP != nil && tr.SRTP.Mode != "none" {
				pv.SRTPTransports = append(pv.SRTPTransports, tr.Protocol)
			}
		}
		for _, f := range v.Fields {
			pv.Fields = append(pv.Fields, providerField{ID: f.ID, LabelKey: f.LabelKey, Required: f.Required, PerNumber: f.PerNumber})
		}
		if r != nil {
			if prof, err := t.Profile(v.ID); err == nil {
				for _, h := range prof.Hints {
					vars := kit.Vars{}
					for name, value := range h.Values {
						vars[name] = value
					}
					prof.Notes = append(prof.Notes, kit.T(r, h.TextKey(), vars))
				}
				pv.Profile = &prof
			}
		}
		p.Variants = append(p.Variants, pv)
	}
	return p
}

func (h *handlers) listProviders(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 100, 500)
	if !ok {
		return
	}
	list, err := providers.List(r.URL.Query().Get("country"))
	if err != nil {
		routeutil.Internal(w, r, "providers", err)
		return
	}
	plan, err := calling.Plan(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "providers", err)
		return
	}
	homeFirst(list, plan.Country)
	items := []provider{}
	for i, t := range list {
		if i >= offset && len(items) < limit {
			items = append(items, providerOf(t, nil))
		}
	}
	kit.OK(w, r, providerPage{Items: items, Total: len(list), Limit: limit, Offset: offset, Country: plan.Country})
}

func (h *handlers) getProvider(w http.ResponseWriter, r *http.Request) {
	t, err := providers.Get(r.PathValue("id"))
	if errors.Is(err, fs.ErrNotExist) {
		problem(w, r, calling.ErrTemplateNotFound)
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "provider", err)
		return
	}
	kit.OK(w, r, providerOf(t, r))
}

// Trunks.

func (h *handlers) listTrunks(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	items, total, err := calling.ListTrunks(r.Context(), h.d.Store, authn.Grants(r).Scope("trunk.view"), limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	for i := range items {
		hideLogin(r, &items[i])
	}
	kit.OK(w, r, page(items, total, limit, offset))
}

// hideLogin empties the provider account of a trunk (the template's
// inputs, the generic settings' user names) for an account that may not
// change the trunk. The account name is half of the provider's
// credentials; a department role sees the trunk without it.
func hideLogin(r *http.Request, t *calling.Trunk) {
	if authn.Grants(r).Scope("trunk.edit").All {
		return
	}
	t.Inputs = calling.TrunkInputs{}
	t.Settings.Username, t.Settings.AuthUsername, t.Settings.FromUser = "", "", ""
}

type trunkFields struct {
	Name               *string                  `json:"name"`
	TemplateID         *string                  `json:"template_id"`
	Variant            *string                  `json:"variant"`
	Transport          *string                  `json:"transport"`
	Inputs             *calling.TrunkInputs     `json:"inputs"`
	Password           *string                  `json:"password"`
	Settings           *calling.GenericSettings `json:"settings"`
	MainNumber         *string                  `json:"main_number"`
	CallLimit          *int                     `json:"call_limit"`
	Inbound            *bool                    `json:"inbound"`
	Outbound           *bool                    `json:"outbound"`
	ForeignNumbers     *bool                    `json:"foreign_numbers"`
	Enabled            *bool                    `json:"enabled"`
	DefaultDestination calling.DestPatch        `json:"default_destination"`
	EmergencyLocation  *bool                    `json:"emergency_location"`
	// Numbers and DepartmentID are for a new trunk: its DIDs, owned by
	// the department (the default one when none is given).
	Numbers      []string `json:"numbers"`
	DepartmentID *string  `json:"department_id"`
}

func (f trunkFields) apply(t *calling.Trunk) {
	// Only migration 0106 sets the registration user of a saved line. It
	// stays while the line keeps its variant, and no request sets it.
	variant, registers, block := t.Variant, t.Inputs.RegistrationUser, t.Inputs.BulkRegistration
	if f.Name != nil {
		t.Name = *f.Name
	}
	if f.Variant != nil {
		t.Variant = *f.Variant
	}
	if f.Transport != nil {
		t.Transport = *f.Transport
	}
	// Whether the line signs in for its whole block stays too, unless the
	// request says it; another variant starts with its own default.
	if t.Variant != variant {
		block = nil
	}
	t.Inputs.BulkRegistration = block
	if f.Inputs != nil {
		t.Inputs = *f.Inputs
		if t.Inputs.BulkRegistration == nil {
			t.Inputs.BulkRegistration = block
		}
	}
	if t.Inputs.RegistrationUser = registers; t.Variant != variant {
		t.Inputs.RegistrationUser = ""
	}
	if f.Settings != nil {
		t.Settings = *f.Settings
	}
	if f.MainNumber != nil {
		t.MainNumber = *f.MainNumber
	}
	if f.CallLimit != nil {
		t.CallLimit = *f.CallLimit
	}
	if f.Inbound != nil {
		t.Inbound = *f.Inbound
	}
	if f.Outbound != nil {
		t.Outbound = *f.Outbound
	}
	if f.ForeignNumbers != nil {
		t.ForeignNumbers = *f.ForeignNumbers
	}
	if f.Enabled != nil {
		t.Enabled = *f.Enabled
	}
	f.DefaultDestination.Apply(&t.DefaultDestination)
	if f.EmergencyLocation != nil {
		t.EmergencyLocation = *f.EmergencyLocation
	} else if t.EmergencyLocation && !t.TakesLocation() {
		// A line that goes back to UDP loses the setting
		t.EmergencyLocation = false
	}
}

func (h *handlers) createTrunk(w http.ResponseWriter, r *http.Request) {
	var in trunkFields
	if !kit.Bind(w, r, &in) {
		return
	}
	if !authn.Grants(r).Scope("trunk.edit").All {
		routeutil.ForbiddenServer(w, r, "trunk.edit")
		return
	}
	t := calling.Trunk{TemplateID: calling.GenericTemplate, Enabled: true, Inbound: true, Outbound: true}
	if in.TemplateID != nil {
		t.TemplateID = *in.TemplateID
	}
	in.apply(&t)
	if in.ForeignNumbers == nil {
		t.ForeignNumbers = calling.ForeignNumbersAlways(t)
	}
	password := ""
	if in.Password != nil {
		password = *in.Password
	}
	if len(in.Numbers) > calling.MaxDIDRange {
		problem(w, r, calling.ErrTooManyDIDs)
		return
	}
	dept := int64(0)
	if len(in.Numbers) > 0 {
		asked := ""
		if in.DepartmentID != nil {
			asked = *in.DepartmentID
		}
		var err error
		if dept, err = h.departmentFor(r, asked); err != nil {
			problem(w, r, err)
			return
		}
	}
	if routeutil.CallLimitPastRTP(w, r, h.d, t.Enabled, t.CallLimit, 0, 0) {
		return
	}
	if err := h.s.CheckTrunkHosts(r.Context(), t); err != nil {
		problem(w, r, err)
		return
	}
	if !h.ipv6Ready(w, r, t, "") {
		return
	}
	var id int64
	if !h.write(w, r, "create", func(tx *store.Tx) error {
		var err error
		if id, err = h.s.CreateTrunk(r.Context(), tx, t, password); err != nil {
			return err
		}
		if err := h.s.LookUpHosts(r.Context(), tx, nil, id); err != nil {
			return err
		}
		if _, err := h.s.CreateDIDs(r.Context(), tx, in.Numbers, calling.DID{TrunkID: id, DepartmentID: dept}); err != nil {
			return takenNumbers(r, err)
		}
		return audit(r, tx, auditlog.Entry{Action: "trunk.created", TargetType: "trunk", TargetID: idText(id),
			Details: map[string]any{"name": t.Name, "template": t.TemplateID, "numbers": len(in.Numbers)}})
	}) {
		return
	}
	h.s.HostsSaved()
	h.answerTrunk(w, r, id, http.StatusCreated)
}

func (h *handlers) answerTrunk(w http.ResponseWriter, r *http.Request, id int64, status int) {
	t, err := calling.GetTrunk(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	if status == http.StatusCreated {
		kit.Created(w, r, t)
		return
	}
	kit.OK(w, r, t)
}

func (h *handlers) trunk(w http.ResponseWriter, r *http.Request, need string) (calling.Trunk, bool) {
	id, ok := pathID(w, r, "id", calling.ErrTrunkNotFound)
	if !ok {
		return calling.Trunk{}, false
	}
	t, err := calling.GetTrunk(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return t, false
	}
	g := authn.Grants(r)
	multi, err := access.MultiCompany(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return t, false
	}
	if !calling.TrunkVisible(t, g.Scope("trunk.view"), multi) && !g.Scope(need).All {
		problem(w, r, calling.ErrTrunkNotFound)
		return t, false
	}
	if need != "trunk.view" && !g.Scope(need).All {
		routeutil.ForbiddenServer(w, r, need)
		return t, false
	}
	return t, true
}

func (h *handlers) getTrunk(w http.ResponseWriter, r *http.Request) {
	if t, ok := h.trunk(w, r, "trunk.view"); ok {
		hideLogin(r, &t)
		kit.OK(w, r, t)
	}
}

func (h *handlers) updateTrunk(w http.ResponseWriter, r *http.Request) {
	t, ok := h.trunk(w, r, "trunk.edit")
	if !ok {
		return
	}
	var in trunkFields
	if !kit.Bind(w, r, &in) {
		return
	}
	if in.TemplateID != nil && *in.TemplateID != t.TemplateID || len(in.Numbers) > 0 || in.DepartmentID != nil {
		// The template of a trunk stays; its numbers are DIDs.
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.trunk_fixed", "trunk_fixed")
		return
	}
	before := t
	in.apply(&t)
	// A limit already past the range stays until it changes (P96)
	if (t.CallLimit != before.CallLimit || t.Enabled != before.Enabled) &&
		routeutil.CallLimitPastRTP(w, r, h.d, t.Enabled, t.CallLimit, t.ID, 0) {
		return
	}
	if err := h.s.CheckTrunkHosts(r.Context(), t); err != nil {
		problem(w, r, err)
		return
	}
	if !h.ipv6Ready(w, r, t, before.IPVersion()) {
		return
	}
	if !h.write(w, r, "update", func(tx *store.Tx) error {
		if err := routeutil.StillUnchanged(r.Context(), tx, r, "trunks", t.ID); err != nil {
			return err
		}
		if err := h.s.UpdateTrunk(r.Context(), tx, t, in.Password); err != nil {
			return err
		}
		if err := h.s.LookUpHosts(r.Context(), tx, &before, t.ID); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "trunk.updated", TargetType: "trunk", TargetID: idText(t.ID),
			Details: map[string]any{"name": t.Name, "password_changed": in.Password != nil}})
	}) {
		return
	}
	h.s.HostsSaved()
	h.answerTrunk(w, r, t.ID, http.StatusOK)
}

func (h *handlers) deleteTrunk(w http.ResponseWriter, r *http.Request) {
	t, ok := h.trunk(w, r, "trunk.edit")
	if !ok {
		return
	}
	if !h.write(w, r, "delete", func(tx *store.Tx) error {
		if err := h.s.DeleteTrunk(r.Context(), tx, t.ID); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "trunk.deleted", TargetType: "trunk", TargetID: idText(t.ID),
			Details: map[string]any{"name": t.Name}})
	}) {
		return
	}
	if rd := h.d.PBX; rd != nil {
		if eng := rd.Engine(); eng != nil {
			eng.ForgetCalledPlaces(idText(t.ID))
		}
	}
	kit.OK(w, r, nil)
}

type trunkStatus struct {
	TrunkID      string      `json:"trunk_id"`
	Enabled      bool        `json:"enabled"`
	Asterisk     string      `json:"asterisk"`
	Registered   *bool       `json:"registered"`
	Registration string      `json:"registration"`
	Reachable    *bool       `json:"reachable"`
	CallsUp      int         `json:"calls_up"`
	LastError    string      `json:"last_error"`
	LastErrorAt  *httpx.Time `json:"last_error_at"`
	// State, Reason, Since and SinceAtLeast are the line's state in the
	// console's words (package lines), as GET /api/trunks/states and the
	// admin home say it.
	State        string      `json:"state"`
	Reason       string      `json:"reason"`
	Since        *httpx.Time `json:"since"`
	SinceAtLeast bool        `json:"since_at_least"`
	// Server and ServerSince say which server a line with a second
	// server is on, as lines.State does (#213).
	Server      string      `json:"server"`
	ServerSince *httpx.Time `json:"server_since"`
	// NamesUnanswered is, in multi-company mode, whether the resolver gave
	// no answer for a name of the line's servers.
	NamesUnanswered bool `json:"names_unanswered"`
	// Host, Port and Transport are the provider's address the line uses.
	Host      string `json:"host"`
	Port      int    `json:"port"`
	Transport string `json:"transport"`
	// Registers is whether the line signs in at the provider, so that
	// Test connection signs it in again.
	Registers bool `json:"registers"`
	// SameProvider are the other lines at the line's provider the reader
	// may see, in multi-company mode.
	SameProvider []providerMate `json:"same_provider"`
	// FromUserHint is set on a line set up by hand whose provider asks for a
	// From user it does not have, for who may read the line's sign-in name.
	FromUserHint *calling.FromUserHint `json:"from_user_hint"`
}

type providerMate struct {
	TrunkID string `json:"trunk_id"`
	Name    string `json:"name"`
	// Agrees is false for a line that no longer counts as the same
	// provider, Since when the server saw that; nil when it was so as the
	// server started.
	Agrees bool        `json:"agrees"`
	Since  *httpx.Time `json:"since"`
}

// providerMates are the lines at the provider of t. A line the reader does
// not see is not named, nor that there is one.
func (h *handlers) providerMates(r *http.Request, t calling.Trunk) ([]providerMate, error) {
	out := []providerMate{}
	mates, err := h.s.Directory().ProviderMates(r.Context(), idText(t.ID))
	if err != nil || len(mates) == 0 {
		return out, err
	}
	for _, m := range mates {
		id, err := strconv.ParseInt(m.TrunkID, 10, 64)
		if err != nil {
			return out, err
		}
		o, err := calling.GetTrunk(r.Context(), h.d.Store, id)
		if errors.Is(err, calling.ErrTrunkNotFound) {
			continue
		}
		if err != nil {
			return out, err
		}
		if calling.TrunkVisible(o, authn.Grants(r).Scope("trunk.view"), true) {
			out = append(out, providerMate{TrunkID: m.TrunkID, Name: o.Name, Agrees: m.Agrees, Since: routeutil.TimeOrNil(m.Since)})
		}
	}
	return out, nil
}

// trunkStatus answers what Asterisk and the engine know of a trunk:
// whether its registration holds, whether Asterisk reaches the provider,
// how many calls are up and why it last failed.
func (h *handlers) trunkStatus(w http.ResponseWriter, r *http.Request) {
	t, ok := h.trunk(w, r, "trunk.view")
	if !ok {
		return
	}
	out := trunkStatus{TrunkID: idText(t.ID), Enabled: t.Enabled, Asterisk: "off"}
	var err error
	if out.SameProvider, err = h.providerMates(r, t); err != nil {
		routeutil.Internal(w, r, "read the lines of the provider", err)
		return
	}
	if authn.Grants(r).Scope("trunk.edit").All {
		out.FromUserHint = calling.FromUserHintFor(t)
	}
	// A template builds the address from the account's fields, which only
	// trunk.edit of a system role reads (hideLogin)
	if at, err := lineAddress(t); err == nil {
		out.Registers = at.Mode != astconf.TrunkAddress
		if t.TemplateID == calling.GenericTemplate || authn.Grants(r).Scope("trunk.edit").All {
			out.Host, out.Port, out.Transport = at.Host, at.Port, string(at.Transport)
		}
	}
	if h.d.PBX != nil {
		out.Asterisk = "disconnected"
		if h.d.PBX.Connected() {
			out.Asterisk = "connected"
		}
		name := "trk-" + idText(t.ID)
		if regs, err := h.d.PBX.TrunkRegistrations(r.Context(), []string{name}); err == nil {
			reg := regs[name]
			out.Reachable = reg.Reachable
			out.Registration = reg.Status
			if reg.Status != "" {
				up := reg.Status == "Registered"
				out.Registered = &up
			}
			// The live state takes the same answer, so the state below does not
			// contradict it
			if h.d.Live != nil {
				ctx, cancel := context.WithTimeout(r.Context(), time.Second)
				_ = h.d.Live.Sync(ctx)
				cancel()
			}
		}
		if states, err := h.d.PBX.TrunkStates(r.Context()); err == nil {
			s := states[idText(t.ID)]
			out.CallsUp, out.LastError = s.Calls, s.LastFailure
			out.LastErrorAt = routeutil.TimeOrNil(s.LastFailureAt)
		}
	}
	st := lines.Reader{PBX: h.d.PBX, Live: h.d.Live}.Of(t)
	out.State, out.Reason, out.Since, out.SinceAtLeast = st.State, st.Reason, st.Since, st.SinceAtLeast
	out.Server, out.ServerSince = st.Server, st.ServerSince
	if out.NamesUnanswered, err = h.s.Directory().NamesUnanswered(r.Context(), t); err != nil {
		routeutil.Internal(w, r, "read the line's names", err)
		return
	}
	kit.OK(w, r, out)
}

func (h *handlers) setTrunkDepartments(w http.ResponseWriter, r *http.Request) {
	t, ok := h.trunk(w, r, "trunk.edit")
	if !ok {
		return
	}
	var in struct {
		Departments []calling.TrunkDepartment `json:"departments"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	if !h.write(w, r, "departments", func(tx *store.Tx) error {
		if err := h.s.SetTrunkDepartments(r.Context(), tx, t.ID, in.Departments); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "trunk.departments_set", TargetType: "trunk", TargetID: idText(t.ID),
			Details: map[string]any{"departments": len(in.Departments)}})
	}) {
		return
	}
	h.answerTrunk(w, r, t.ID, http.StatusOK)
}

// trunkUsable checks, for an account whose permission does not reach every
// department, that the department may use the trunk: a department admin
// cannot put numbers or emergency calls on another department's trunk. A
// system role may, so it can set a trunk up before assigning it.
func (h *handlers) trunkUsable(w http.ResponseWriter, r *http.Request, permission string, trunkID, department int64) bool {
	if authn.Grants(r).Scope(permission).All {
		return true
	}
	if err := calling.TrunkUsableBy(r.Context(), h.d.Store, trunkID, department); err != nil {
		problem(w, r, err)
		return false
	}
	return true
}

// DIDs.

func (h *handlers) listDIDs(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	q := r.URL.Query()
	f := calling.DIDFilter{Search: q.Get("q")}
	for name, into := range map[string]*int64{"trunk_id": &f.TrunkID, "department_id": &f.DepartmentID} {
		if v := q.Get(name); v != "" {
			if *into, ok = routeutil.ParseID(v); !ok {
				routeutil.BadFilter(w, r, name)
				return
			}
		}
	}
	if dest, ok, valid := didDestinationFilter(r); !valid {
		routeutil.BadFilter(w, r, "destination_kind")
		return
	} else if ok {
		h.listDIDsTo(w, r, dest, limit, offset)
		return
	}
	items, total, err := calling.ListDIDsBy(r.Context(), h.d.Store, authn.Grants(r).Scope("number.view"), f, limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	h.answerDIDs(w, r, items, total, limit, offset)
}

type didFields struct {
	Number       *string           `json:"number"`
	TrunkID      *string           `json:"trunk_id"`
	DepartmentID *string           `json:"department_id"`
	Name         *string           `json:"name"`
	ShowName     *string           `json:"show_name"`
	Destination  calling.DestPatch `json:"destination"`
	calling.HoursPatch
}

func (f didFields) apply(d *calling.DID) error {
	f.HoursPatch.Apply(&d.OfficeHours)
	if f.Number != nil {
		d.Number = *f.Number
	}
	if f.TrunkID != nil {
		id, ok := routeutil.ParseID(*f.TrunkID)
		if !ok {
			return calling.ErrTrunkNotFound
		}
		d.TrunkID = id
	}
	if f.DepartmentID != nil {
		id, ok := routeutil.ParseID(*f.DepartmentID)
		if !ok {
			return calling.ErrDepartmentInvalid
		}
		d.DepartmentID = id
	}
	if f.Name != nil {
		d.Name = *f.Name
	}
	if f.ShowName != nil {
		d.ShowName = *f.ShowName
	}
	f.Destination.Apply(&d.Destination)
	return nil
}

func (h *handlers) createDID(w http.ResponseWriter, r *http.Request) {
	var in didFields
	if !kit.Bind(w, r, &in) {
		return
	}
	asked := ""
	if in.DepartmentID != nil {
		asked = *in.DepartmentID
	}
	dept, err := h.departmentFor(r, asked)
	if err != nil {
		problem(w, r, err)
		return
	}
	in.DepartmentID = nil
	d := calling.DID{DepartmentID: dept}
	if err := in.apply(&d); err != nil {
		problem(w, r, err)
		return
	}
	if !authn.Grants(r).HasIn("number.edit", d.DepartmentID) {
		routeutil.Forbidden(w, r, "number.edit")
		return
	}
	if !h.trunkUsable(w, r, "number.edit", d.TrunkID, d.DepartmentID) {
		return
	}
	var id int64
	if !h.write(w, r, "create", func(tx *store.Tx) error {
		var err error
		if id, err = h.s.CreateDID(r.Context(), tx, d); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "did.created", TargetType: "did", TargetID: idText(id),
			DepartmentID: d.DepartmentID, Details: map[string]any{"number": d.Number}})
	}) {
		return
	}
	created, err := calling.GetDID(r.Context(), h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	h.answerDID(w, r, created, http.StatusCreated)
}

func (h *handlers) did(w http.ResponseWriter, r *http.Request, need string) (calling.DID, bool) {
	id, ok := pathID(w, r, "id", calling.ErrDIDNotFound)
	if !ok {
		return calling.DID{}, false
	}
	d, err := calling.GetDID(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return d, false
	}
	return d, reach(w, r, "number.view", need, d.DepartmentID, calling.ErrDIDNotFound)
}

func (h *handlers) getDID(w http.ResponseWriter, r *http.Request) {
	if d, ok := h.did(w, r, "number.view"); ok {
		h.answerDID(w, r, d, http.StatusOK)
	}
}

func (h *handlers) updateDID(w http.ResponseWriter, r *http.Request) {
	d, ok := h.did(w, r, "number.edit")
	if !ok {
		return
	}
	var in didFields
	if !kit.Bind(w, r, &in) {
		return
	}
	from, fromTrunk := d.DepartmentID, d.TrunkID
	if err := in.apply(&d); err != nil {
		problem(w, r, err)
		return
	}
	if d.DepartmentID != from && !authn.Grants(r).HasIn("number.edit", d.DepartmentID) {
		routeutil.Forbidden(w, r, "number.edit")
		return
	}
	if !h.trunkUsable(w, r, "number.edit", d.TrunkID, d.DepartmentID) {
		return
	}
	keeping := h.a.Keeping()
	defer keeping.Done()
	if !h.write(w, r, "update", func(tx *store.Tx) error {
		if err := routeutil.StillUnchanged(r.Context(), tx, r, "dids", d.ID); err != nil {
			return err
		}
		rules, err := routeutil.BeforeMove(r.Context(), tx)
		if err != nil {
			return err
		}
		if err := h.s.UpdateDID(r.Context(), tx, d); err != nil {
			return err
		}
		details := map[string]any{"number": d.Number}
		if d.DepartmentID != from || d.TrunkID != fromTrunk {
			keep, err := rules.Keep(r.Context(), tx, recording.Moved{TrunkID: idText(fromTrunk), ToTrunkID: idText(d.TrunkID),
				From: idText(from), To: idText(d.DepartmentID)})
			if err != nil {
				return err
			}
			if !keeping.MayKeepLess(w, r, authn.RetentionToken, keep...) {
				return routeutil.ErrAnswered
			}
			authn.KeepAudit(details, keep...)
		}
		return audit(r, tx, auditlog.Entry{Action: "did.updated", TargetType: "did", TargetID: idText(d.ID),
			DepartmentID: d.DepartmentID, Details: details})
	}) {
		return
	}
	d, err := calling.GetDID(r.Context(), h.d.Store, d.ID)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	h.answerDID(w, r, d, http.StatusOK)
}

func (h *handlers) deleteDID(w http.ResponseWriter, r *http.Request) {
	d, ok := h.did(w, r, "number.edit")
	if !ok {
		return
	}
	if !h.write(w, r, "delete", func(tx *store.Tx) error {
		if err := h.s.DeleteDID(r.Context(), tx, d.ID); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "did.deleted", TargetType: "did", TargetID: idText(d.ID),
			DepartmentID: d.DepartmentID, Details: map[string]any{"number": d.Number}})
	}) {
		return
	}
	kit.OK(w, r, nil)
}

// homeFirst puts the templates of the server's country first and keeps the
// catalogue's order otherwise.
func homeFirst(list []providers.Template, country string) {
	slices.SortStableFunc(list, func(a, b providers.Template) int {
		return cmp.Compare(btoi(a.Country != country), btoi(b.Country != country))
	})
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// ipv6Ready refuses a line newly set to reach its provider over IPv6 while
// the server has SIP over IPv6 off: Asterisk would not get the line at all
// (calling.Part).
func (h *handlers) ipv6Ready(w http.ResponseWriter, r *http.Request, t calling.Trunk, was string) bool {
	if t.IPVersion() != string(astconf.IPv6) || was == string(astconf.IPv6) || h.d.Config == nil {
		return true
	}
	saved, err := h.d.Store.AllConfig(r.Context())
	if err != nil {
		routeutil.Internal(w, r, "network settings", err)
		return false
	}
	cfg, _ := h.d.Config.Reload(saved)
	if cfg == nil || pbx.SystemConfig(cfg, "", nil).System.ReachesIPv6(astconf.Transport(t.Transport)) {
		return true
	}
	problem(w, r, calling.ErrTrunkIPv6Off)
	return false
}
