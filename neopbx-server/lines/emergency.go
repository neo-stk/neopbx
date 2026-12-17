package lines

import (
	"context"
	"errors"
	"slices"
	"sort"
	"strconv"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"

	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// The gaps of an emergency route, as EmergencyGap and Plan name them.
const (
	// EmergencyNoLine: no line is on, so an emergency call goes nowhere.
	EmergencyNoLine = "none"
	// EmergencyNotChosen: no line is chosen for emergency calls; they go
	// out on the lines that are on, in the engine's order.
	EmergencyNotChosen = "no_trunk_set"
	// EmergencyChosenOff: the chosen line is off or gone; the other lines
	// that are on take emergency calls.
	EmergencyChosenOff = "trunk_off"
)

// EmergencyGap says what is missing from the server's emergency route, ""
// when the chosen line is the first an emergency call tries. It reads
// the engine's own order (engine.Routing.EmergencyOrder), so it says what
// a call does.
func EmergencyGap(r *engine.Routing) string {
	order := r.EmergencyOrder("")
	switch {
	case len(order) == 0:
		return EmergencyNoLine
	case r.Emergency.TrunkID == "":
		return EmergencyNotChosen
	case order[0] != r.Emergency.TrunkID:
		return EmergencyChosenOff
	}
	return ""
}

// DepartmentGap says what is missing from a department's own emergency
// route: none when no line is on, trunk_off when its chosen line is not
// the first its calls try, "" when it chose no line of its own (its calls
// follow the server's route, whose gap EmergencyGap names) or nothing is
// missing.
func DepartmentGap(r *engine.Routing, department string) string {
	order := r.EmergencyOrder(department)
	own := r.DepartmentEmergency[department].TrunkID
	switch {
	case len(order) == 0:
		return EmergencyNoLine
	case own != "" && order[0] != own:
		return EmergencyChosenOff
	}
	return ""
}

// EmergencyHop is one line an emergency call tries.
type EmergencyHop struct {
	// TrunkID is "" for a line the person may not see.
	TrunkID string `json:"trunk_id"`
	// CallerID is the number (E.164) the call shows on this line; "" on
	// a line the person may not see when the route has no number of its
	// own (it would be that line's main number).
	CallerID string `json:"caller_id"`
	// LastResort marks, in multi-company mode, a line only other companies
	// may use: the call takes it after every line its company may use, and
	// the emergency service may then see that line's number (decision
	// P71). Lines the person may not see carry it too.
	LastResort bool `json:"last_resort"`
	// OutgoingOff marks a line whose outgoing calls are off and that
	// nobody chose for emergency calls: the call takes it only when every
	// line with outgoing calls on failed (#1997). Lines the person may not
	// see carry it too. Left out when false.
	OutgoingOff bool `json:"outgoing_off,omitempty"`
	// HidesCallerID marks a line that cannot send the emergency caller ID
	// (a line chosen before the check of #921): its calls show the line's
	// own number, whatever CallerID says (P42a (3)). Left out when false.
	HidesCallerID bool `json:"hides_caller_id,omitempty"`
	// SecondServer says what the call does with the line's second server
	// (#213, #2359): SecondAfter tries it right after the line,
	// SecondFirst first (the line runs on it), and the line's first
	// right after. Left out for a line without one, and for a line the
	// person may not see.
	SecondServer string `json:"second_server,omitempty"`
}

// EmergencyRoute is what an emergency call of one kind of caller does:
// the lines it tries in order and the number it shows.
type EmergencyRoute struct {
	// DepartmentID is "" for the calls that have no route of their own:
	// those of every department that set neither a line nor a number.
	DepartmentID string         `json:"department_id"`
	Lines        []EmergencyHop `json:"lines"`
	// HiddenLines counts the lines in Lines the person may not see.
	HiddenLines int `json:"hidden_lines"`
	// CallerID is the number (E.164) the call shows on every line; ""
	// when each line shows its own main number.
	CallerID string `json:"caller_id"`
	// Gap is what is missing (EmergencyGap, DepartmentGap), "" for
	// nothing.
	Gap string `json:"gap"`
}

// EmergencyCaller is an extension, or one of its devices, whose emergency
// calls show a number of their own. Its calls take the lines of its
// department's route.
type EmergencyCaller struct {
	ExtensionID  string `json:"extension_id"`
	Extension    string `json:"extension"`
	Name         string `json:"name"`
	DepartmentID string `json:"department_id"`
	// DeviceID and DeviceName are set when only this device of the
	// extension shows the number.
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	CallerID   string `json:"caller_id"`
}

// EmergencySite is the number an emergency call from a phone at a site
// shows, and where it comes from (#1859): for a phone of the site's
// department without a number of its own or of its extension.
type EmergencySite struct {
	SiteID       string `json:"site_id"`
	Name         string `json:"name"`
	DepartmentID string `json:"department_id"`
	// CallerID is "" when each line shows its own number.
	CallerID string `json:"caller_id"`
	// Source is site, department or server; "" with no CallerID.
	Source string `json:"source"`
}

// SiteSource is a site as the engine sees a phone there.
type SiteSource struct {
	ID, Name, DepartmentID string
	// Device is a phone at the site: AtSite, its EmergencyDepartment,
	// Country and SiteEmergencyCallerID as the directory gives them.
	Device engine.Device
}

// PlanInput is what Plan works an emergency plan out from.
type PlanInput struct {
	Routing *engine.Routing
	// SeesLine says whether the person may see a line (GET /api/trunks
	// lists it); SeesDepartment whether they may see a department's
	// emergency route (route.view in it).
	SeesLine       func(trunkID string) bool
	SeesDepartment func(departmentID string) bool
	// Callers are the extensions the person may see, with their devices,
	// that have an emergency caller ID of their own (on the extension or
	// a device). Plan asks the engine what each shows.
	Callers []CallerSource
	// Sites are the sites the person may see.
	Sites []SiteSource
	// OnSecond reports a line that runs on its second server; nil for
	// none.
	OnSecond func(trunkID string) bool
}

// What an emergency call does with a line's second server
// (EmergencyHop.SecondServer).
const (
	SecondAfter = "after"
	SecondFirst = "first"
)

// SecondServerOf says what an emergency call does with a line's second
// server: "" for a line without one, SecondFirst while the line runs on
// it (onSecond, nil for none), else SecondAfter. The engine tries them so
// (engine.OutboundDial).
func SecondServerOf(r *engine.Routing, trunkID string, onSecond func(string) bool) string {
	if r == nil || !r.Trunks[trunkID].Second {
		return ""
	}
	if onSecond != nil && onSecond(trunkID) {
		return SecondFirst
	}
	return SecondAfter
}

// CallerSource is an extension, and its devices, as the engine knows
// them.
type CallerSource struct {
	Extension engine.Extension
	Devices   []engine.Device
}

// EmergencyPlanAnswer is what an emergency call does on the system, for
// one person: the route of calls without one of their own first, then
// each department the person sees that has its own line or number, and
// the callers with a number of their own.
type EmergencyPlanAnswer struct {
	Routes  []EmergencyRoute  `json:"routes"`
	Callers []EmergencyCaller `json:"callers"`
	// SiteCallerIDs are the sites the person may see, with the number a
	// phone there shows and why (#1859).
	SiteCallerIDs []EmergencySite `json:"site_caller_ids"`
}

// Plan works out what an emergency call does with the engine's own
// decision (engine.Routing.EmergencyTrunks), so it says what Decide and
// the emergency dry run do: for calls without a route of their own, for
// each department the person sees that set its own line or number, and
// for each extension or device with its own number. Lines the person may
// not see are kept in their place without their id and counted.
func Plan(in PlanInput) EmergencyPlanAnswer {
	r := in.Routing
	out := EmergencyPlanAnswer{Routes: []EmergencyRoute{}, Callers: []EmergencyCaller{}, SiteCallerIDs: []EmergencySite{}}
	route := func(department string) EmergencyRoute {
		// A department with its own country takes it for its devices at
		// no site too (P156a).
		u, dev := engine.Extension{DepartmentID: department}, r.DepartmentDevice(department)
		er := EmergencyRoute{DepartmentID: department, Lines: []EmergencyHop{}, CallerID: r.EmergencyCallerID(u, dev)}
		for _, c := range r.EmergencyTrunks(u, dev, "") {
			if in.SeesLine(c.TrunkID) {
				er.Lines = append(er.Lines, EmergencyHop{TrunkID: c.TrunkID, CallerID: c.CallerIDE164, LastResort: c.LastResort,
					SecondServer: SecondServerOf(r, c.TrunkID, in.OnSecond),
					OutgoingOff:  c.OutgoingOff, HidesCallerID: r.Trunks[c.TrunkID].HidesCallerID})
				continue
			}
			er.HiddenLines++
			hop := EmergencyHop{LastResort: c.LastResort, OutgoingOff: c.OutgoingOff}
			if er.CallerID != "" {
				hop.CallerID = er.CallerID
			}
			er.Lines = append(er.Lines, hop)
		}
		if department == "" {
			er.Gap = EmergencyGap(r)
		} else {
			er.Gap = DepartmentGap(r, department)
		}
		return er
	}
	// Department "" has no entry of its own, so it takes the server's
	// route: the route of every department that set nothing (in
	// multi-company mode, and that no line is assigned to).
	server := route("")
	out.Routes = append(out.Routes, server)
	depts := make([]string, 0, len(r.DepartmentEmergency))
	for d, own := range r.DepartmentEmergency {
		if (own.TrunkID != "" || own.CallerID != "") && in.SeesDepartment(d) {
			depts = append(depts, d)
		}
	}
	sort.Slice(depts, func(i, j int) bool { return idLess(depts[i], depts[j]) })
	for _, d := range depts {
		out.Routes = append(out.Routes, route(d))
	}
	// In multi-company mode a company with lines of its own tries them
	// first, so its calls take another route than the server's even when
	// it set nothing.
	for _, d := range companiesWithLines(r) {
		if slices.Contains(depts, d) || !in.SeesDepartment(d) {
			continue
		}
		if own := route(d); !sameLines(own, server) {
			out.Routes = append(out.Routes, own)
		}
	}
	if len(out.Routes) > 2 {
		rest := out.Routes[1:]
		sort.SliceStable(rest, func(i, j int) bool { return idLess(rest[i].DepartmentID, rest[j].DepartmentID) })
	}
	for _, c := range in.Callers {
		u := c.Extension
		if !in.SeesDepartment(u.DepartmentID) {
			continue
		}
		dept := r.DepartmentDevice(u.DepartmentID)
		base := r.EmergencyCallerID(engine.Extension{DepartmentID: u.DepartmentID}, dept)
		// Only numbers that differ from what the department's calls show
		// are named.
		if cid := r.EmergencyCallerID(u, dept); cid != base {
			out.Callers = append(out.Callers, EmergencyCaller{ExtensionID: u.ID, Extension: u.Number, Name: u.Name,
				DepartmentID: u.DepartmentID, CallerID: cid})
			base = cid
		}
		for _, d := range c.Devices {
			if cid := r.EmergencyCallerID(u, d); cid != base {
				out.Callers = append(out.Callers, EmergencyCaller{ExtensionID: u.ID, Extension: u.Number, Name: u.Name,
					DepartmentID: u.DepartmentID, DeviceID: d.ID, DeviceName: d.Name, CallerID: cid})
			}
		}
	}
	for _, s := range in.Sites {
		cid, source := r.EmergencyCallerIDSource(engine.Extension{DepartmentID: s.DepartmentID}, s.Device)
		out.SiteCallerIDs = append(out.SiteCallerIDs, EmergencySite{SiteID: s.ID, Name: s.Name, DepartmentID: s.DepartmentID, CallerID: cid, Source: source})
	}
	return out
}

// companiesWithLines are, in multi-company mode, the departments some
// line is assigned to.
func companiesWithLines(r *engine.Routing) []string {
	if !r.MultiCompany {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, t := range r.Trunks {
		for d := range t.Departments {
			if !seen[d] {
				seen[d] = true
				out = append(out, d)
			}
		}
	}
	return out
}

// sameLines reports whether two routes try the same lines in the same
// order with the same flags.
func sameLines(a, b EmergencyRoute) bool {
	return slices.Equal(a.Lines, b.Lines) && a.CallerID == b.CallerID
}

// idLess orders ids the way the database numbers them: shorter first,
// then by text.
func idLess(a, b string) bool {
	if len(a) != len(b) {
		return len(a) < len(b)
	}
	return a < b
}

// A department's own emergency line is off: the gap the warnings name
// for departments (EmergencyWarning.Departments says which).
const EmergencyDepartmentLineOff = "department_trunk_off"

// EmergencyWarning is what the warning about emergency calls says to one
// person.
type EmergencyWarning struct {
	// Gap is EmergencyNoLine, EmergencyNotChosen, EmergencyChosenOff or
	// EmergencyDepartmentLineOff.
	Gap string
	// Departments are the departments whose own line is off, for
	// EmergencyDepartmentLineOff, in id order.
	Departments []string
}

// Warning says what the warnings about emergency calls tell a person,
// from the engine's own order, and false when there is nothing for them:
// that no line is on (to everyone, as no emergency call goes out), a gap
// of the server's route only to someone who can change it (serverRoute:
// trunk.edit of a system role), and that a department's own line is off
// only to someone who can change that department's route (editsDepartment:
// route.edit in it).
func Warning(r *engine.Routing, serverRoute bool, editsDepartment func(department string) bool) (EmergencyWarning, bool) {
	if len(r.EmergencyOrder("")) == 0 {
		return EmergencyWarning{Gap: EmergencyNoLine}, true
	}
	if gap := EmergencyGap(r); gap != "" && serverRoute {
		return EmergencyWarning{Gap: gap}, true
	}
	var depts []string
	for d := range r.DepartmentEmergency {
		if DepartmentGap(r, d) == EmergencyChosenOff && editsDepartment(d) {
			depts = append(depts, d)
		}
	}
	if len(depts) == 0 {
		return EmergencyWarning{}, false
	}
	sort.Slice(depts, func(i, j int) bool { return idLess(depts[i], depts[j]) })
	return EmergencyWarning{Gap: EmergencyDepartmentLineOff, Departments: depts}, true
}

// SiteLines says for each site with its own country whether its
// department's emergency line carries its emergency calls (P156a): none
// when the department has no line of its own, off when the line is off,
// down when its sign-in fails or the provider does not answer. A chosen
// line with outgoing calls off still takes emergency calls first (#1997),
// so it is not off.
func (rd Reader) SiteLines(ctx context.Context, q store.Querier, sites []calling.SiteEmergency) error {
	for i := range sites {
		s := &sites[i]
		if s.TrunkID == "" {
			s.Line = calling.SiteLineNone
			continue
		}
		id, err := strconv.ParseInt(s.TrunkID, 10, 64)
		if err != nil {
			s.Line = calling.SiteLineNone
			continue
		}
		t, err := calling.GetTrunk(ctx, q, id)
		switch {
		case errors.Is(err, calling.ErrTrunkNotFound):
			s.Line = calling.SiteLineNone
		case err != nil:
			return err
		case !t.Enabled:
			s.Line = calling.SiteLineOff
		case rd.Of(t).State == StateDown:
			s.Line = calling.SiteLineDown
		default:
			s.Line = calling.SiteLineOK
		}
	}
	return nil
}
