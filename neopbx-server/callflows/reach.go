package callflows

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// This file holds the one rule for the numbers a step calls when a template
// gives them (transfer, make_call): what the step may reach (the setting
// "reach") and where the number comes from (origin). A number without an
// expression is the admin's and meets no rule here.

// What a step may reach with a number from a template. A step without the
// setting is from before there was one: a number from the caller reaches
// internal numbers, any other number goes out.
const (
	ReachInternal = "internal"
	ReachOutside  = "outside"
)

var reaches = []string{ReachInternal, ReachOutside}

// origin is where a value of a flow comes from. A higher one wins when a
// value is made of several.
type origin int

const (
	// originFlow: the admin, the phone system or another system.
	originFlow origin = iota
	// originCallerNumber: the caller's own number, or made from it alone.
	originCallerNumber
	// originCaller: anything else the caller gave, and whatever the document
	// does not tell the origin of.
	originCaller
)

// origins are the origins of a flow's variables, by name. One that is
// missing is originFlow.
type origins map[string]origin

func (o origins) raise(name string, to origin) bool {
	if name == "" || to <= o[name] {
		return false
	}
	o[name] = to
	return true
}

// with is o with the higher origin of both for each variable.
func (o origins) with(more origins) origins {
	out := origins{}
	maps.Copy(out, o)
	for name, x := range more {
		out.raise(name, x)
	}
	return out
}

// of is the origin of a value made from the names. Of the built-in values
// only those the server makes itself count as the flow's.
func (o origins) of(p *Program, names []string) origin {
	top := originFlow
	for _, name := range names {
		x := originCaller
		switch _, own := p.Vars[name]; {
		case own:
			x = o[name]
		case name == "caller.number" || name == "caller.original":
			x = originCallerNumber
		case name == "call.id" || name == "flow.id" || name == "flow.version":
			x = originFlow
		}
		top = max(top, x)
	}
	return top
}

func (o origins) ofExpr(p *Program, src string) origin {
	e, err := p.Expr(src)
	if err != nil {
		return originCaller
	}
	return o.of(p, e.Names())
}

// origins works out where the flow's variables get their values from: known
// ones, and every step of the document that writes one, whatever way a call
// takes through it. So a variable that any step fills from the caller is the
// caller's everywhere in the flow.
//
// The answer of a request or a lookup is the other system's.
func (p *Program) origins(known origins) origins {
	out := known.with(nil)
	for changed := true; changed; {
		changed = false
		raise := func(name string, to origin) { changed = out.raise(name, to) || changed }
		for _, n := range p.Nodes {
			switch cfg := n.Config.(type) {
			case *MenuConfig:
				raise(cfg.Variable, originCaller)
			case *InputConfig:
				raise(cfg.Variable, originCaller)
			case *SpeechInputConfig:
				raise(cfg.Variable, originCaller)
			case *SetConfig:
				for _, as := range cfg.Assignments {
					raise(as.Variable, out.ofExpr(p, as.Value))
				}
			}
		}
	}
	return out
}

// returned are the variables the flows this one runs give back, all as the
// caller's: for a reader that does not know those flows.
func (p *Program) returned() origins {
	out := origins{}
	for _, n := range p.Nodes {
		if cfg, ok := n.Config.(*SubFlowConfig); ok {
			for _, name := range cfg.Outputs {
				out.raise(name, originCaller)
			}
		}
	}
	return out
}

// originsAcross works the origins out over flows that run one another, by
// id: what a flow hands to another one and takes back keeps its origin.
func originsAcross(programs map[string]*Program) map[string]origins {
	known, out := map[string]origins{}, map[string]origins{}
	for id, p := range programs {
		known[id], out[id] = origins{}, p.origins(nil)
	}
	for changed := true; changed; {
		changed = false
		for id, p := range programs {
			for _, n := range p.Nodes {
				cfg, ok := n.Config.(*SubFlowConfig)
				if !ok || programs[cfg.FlowID] == nil {
					continue
				}
				passed, back := false, false
				for _, name := range cfg.Inputs {
					passed = known[cfg.FlowID].raise(name, out[id][name]) || passed
				}
				if passed {
					out[cfg.FlowID] = programs[cfg.FlowID].origins(known[cfg.FlowID])
				}
				for _, name := range cfg.Outputs {
					back = known[id].raise(name, out[cfg.FlowID][name]) || back
				}
				if back {
					out[id] = p.origins(known[id])
				}
				changed = changed || passed || back
			}
		}
	}
	return out
}

// numberStep is a step that calls the number of a template: the template,
// its setting, and whether it calls the caller's own number back without one.
type numberStep struct {
	number, reach string
	callback      bool
}

func numberStepOf(n *CompiledNode) (numberStep, bool) {
	switch cfg := n.Config.(type) {
	case *TransferConfig:
		return numberStep{number: cfg.Number, reach: cfg.Reach}, cfg.Target == "number"
	case *MakeCallConfig:
		return numberStep{number: cfg.Number, reach: cfg.Reach, callback: true}, true
	}
	return numberStep{}, false
}

// span is what a step may call.
type span int

const (
	// spanAll: every number the call rules allow.
	spanAll span = iota
	// spanCallback: as spanAll, without the numbers at a special rate
	// (numbering.SpecialRate).
	spanCallback
	// spanOrdinary: as spanCallback, and in a country without a number plan
	// here (numbering.KnownCountry) only where the allowed countries name it.
	spanOrdinary
	// spanInternal: internal numbers.
	spanInternal
)

// span is the rule: what the step may call with a number of origin o.
func (s numberStep) span(o origin) span {
	switch {
	case s.reach == ReachInternal:
		return spanInternal
	case s.callback && o == originCallerNumber:
		return spanCallback
	case s.reach != ReachOutside && o > originFlow:
		return spanInternal
	case o > originFlow:
		return spanOrdinary
	}
	return spanAll
}

// unset reports whether the step works by the rule for steps without the
// setting: limited when it reaches internal numbers for that reason.
func (s numberStep) unset(p *Program, o origins) (unset, limited bool) {
	t, err := p.Template(s.number, false)
	if s.reach != "" || err != nil || len(t.Names()) == 0 {
		return false, false
	}
	from := o.of(p, t.Names())
	return !s.callback || from != originCallerNumber, s.span(from) == spanInternal
}

// limitedNumbers reports whether a step of the flow reaches internal numbers
// because nobody chose what it may reach.
func (p *Program) limitedNumbers(o origins) bool {
	for _, n := range p.Nodes {
		if s, ok := numberStepOf(n); ok {
			if _, limited := s.unset(p, o); limited {
				return true
			}
		}
	}
	return false
}

// numberReach warns at each step with a number from a template for which
// nobody chose what it may reach.
func (c *checker) numberReach() {
	var known origins
	asked := false
	for _, n := range c.doc.Nodes {
		cn := c.prog.Nodes[n.ID]
		if cn == nil || cn.Node.ID != n.ID {
			continue
		}
		s, ok := numberStepOf(cn)
		if !ok || s.reach != "" {
			continue
		}
		if t, err := c.prog.Template(s.number, false); err != nil || len(t.Names()) == 0 {
			continue
		}
		if !asked {
			// Only now: the other flows may have to be read
			asked, known = true, c.across()
		}
		if unset, limited := s.unset(c.prog, known); unset {
			code := FindReachOpen
			if limited {
				code = FindReachInternal
			}
			c.node = cn
			c.add(SeverityWarning, code, "reach", nil)
			c.node = nil
		}
	}
}

// across are the origins of the document's variables together with the
// flows it runs and those that run it.
func (c *checker) across() origins {
	if c.env.Others == nil {
		return c.prog.origins(c.prog.returned())
	}
	others, err := c.env.Others()
	if err != nil {
		return c.prog.origins(c.prog.returned())
	}
	programs := maps.Clone(others)
	if programs == nil {
		programs = map[string]*Program{}
	}
	programs[c.env.Self] = c.prog
	return originsAcross(programs)[c.env.Self]
}

// The reasons a step does not call a number, for the trace and the log.
var (
	errOutsideNotAllowed = errors.New("this step may reach internal numbers only")
	errSpecialRate       = errors.New("premium, shared-cost and personal numbers are refused")
	errCountryNotNamed   = errors.New("the allowed countries don't name this country")
)

// knows adds what is known of the origin of the variables' values from
// before: the flow that handed them over, or this flow earlier in the call.
func (a *app) knows(o origins) { a.known = a.known.with(o) }

func (a *app) origins() origins { return a.p.origins(a.known) }

// spanOf is what the step may call with the number of its template.
func (a *app) spanOf(s numberStep) (span, error) {
	t, err := a.p.Template(s.number, false)
	if err != nil {
		return spanInternal, err
	}
	if t.Fixed() {
		return spanAll, nil
	}
	return s.span(a.origins().of(a.p, t.Names())), nil
}

// takes says why a span leaves out an outside number (E.164) that goes out for
// u, nil when it holds it.
func (a *app) takes(s span, routing *engine.Routing, u engine.Extension, e164 string) error {
	switch {
	case s == spanInternal:
		return errOutsideNotAllowed
	case s >= spanCallback && numbering.SpecialRate(e164):
		return errSpecialRate
	case s == spanOrdinary && !numbering.KnownCountry(e164) && !routing.Plan.Domestic(e164) && !a.countryNamed(routing, u, e164):
		return errCountryNotNamed
	}
	return nil
}

// countryNamed reports whether the allowed countries that hold for u name the
// country of a number.
func (a *app) countryNamed(routing *engine.Routing, u engine.Extension, e164 string) bool {
	guard := routing.Guard
	if a.r.Guard != nil {
		guard = a.r.Guard()
	}
	named, ok := guard.(interface {
		CountryNamed(u engine.Extension, e164 string) bool
	})
	return ok && named.CountryNamed(u, e164)
}

// transferTakes says why a transfer to the number of a template does not go
// out, nil when it may: ref is what the number leads to. An emergency number
// goes on as it came, past this rule; package forwarding decides about it.
func (a *app) transferTakes(c *engine.Call, s numberStep, number string, ref engine.Ref) error {
	may, err := a.spanOf(s)
	if err != nil || may == spanAll || ref.Kind != engine.DestinationKind(KindExternal) {
		return err
	}
	routing, err := c.Routing()
	if err != nil || routing == nil || routing.Plan == nil {
		return errors.New("no number plan")
	}
	if emergencyRef(routing, c.Record().DepartmentID, number, ref.ID) {
		return nil
	}
	by := forwarding.SentBy(c)
	if err := a.takes(may, routing, by, ref.ID); err != nil || a.r.DryCalls {
		return err
	}
	// The call rules, asked now, so that a refusal takes the flow's way for
	// it; and the number that goes out, which a rule may have rewritten
	out, why := forwarding.OutsideNumber(c, ref.ID)
	if why != "" {
		return errors.New("the call rules refuse the number: " + why)
	}
	return a.takes(may, routing, by, out)
}

// emergencyRef reports whether a number a caller gave is an emergency number
// and nothing else, with e164 what the number plan makes of it.
func emergencyRef(r *engine.Routing, department, number, e164 string) bool {
	if numbering.EmergencyAbroad(e164) {
		return true
	}
	if _, ok := r.EmergencyNumber(number, department, engine.Device{}); !ok {
		return false
	}
	key, ok := numbering.EmergencyKey(number)
	if !ok {
		return false
	}
	made, err := r.Plan.Dialled(key, r.AreaCode)
	return err == nil && made == e164
}

// makeCallTakes says why make_call does not place its call, nil when it may.
// The number is read as the engine reads it when the extension's phone
// answered (engine.Decide), from each of its phones. An emergency number
// passes.
func (a *app) makeCallTakes(c *engine.Call, extensionID string, s numberStep, number string) error {
	may, err := a.spanOf(s)
	if err != nil || may == spanAll {
		return err
	}
	routing, err := c.Routing()
	if err != nil || routing == nil || routing.Plan == nil {
		return errors.New("no number plan")
	}
	if a.r.DryCalls {
		// A try in the designer has no extensions: only the number counts
		ref, _, _, err := a.numberRef(c, number)
		if err != nil || ref.Kind != engine.DestinationKind(KindExternal) || emergencyRef(routing, c.Record().DepartmentID, number, ref.ID) {
			return nil
		}
		return a.takes(may, routing, engine.Extension{DepartmentID: c.Record().DepartmentID}, ref.ID)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	ext, err := c.Directory().Extension(ctx, extensionID)
	if err != nil {
		return err
	}
	devices, err := c.Directory().Devices(ctx, extensionID)
	if err != nil {
		return err
	}
	var refused error
	for _, dev := range append(slices.Clone(devices), engine.Device{}) {
		d, err := engine.Decide(ctx, c.Directory(), routing, ext, dev, number, false)
		switch {
		case err != nil:
			refused = err
		case d.Kind == engine.DecideEmergency:
			return nil
		case d.Kind == engine.DecideInternal, d.Kind == engine.DecideUnknown, !strings.HasPrefix(d.Number, "+"):
			// Of the phone system, of one behind a bridge, or no number
		default:
			refused = errors.Join(refused, a.takes(may, routing, ext, d.Number))
		}
	}
	return refused
}
