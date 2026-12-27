package engine

import (
	"context"
	"sort"
	"strings"
	"sync"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// FeatureCode is a dial code: dialling Code starts Feature, such as "*30"
// for "status.available". The codes are data (the feature code table in
// the store); a feature registers the handler that runs it.
type FeatureCode struct {
	Code    string
	Feature string
}

// DialCodeSource gives the current feature codes. The engine asks it for
// every dialled number that could be one, so it must answer from memory.
type DialCodeSource interface {
	FeatureCodes(ctx context.Context) ([]FeatureCode, error)
}

// StaticDialCodes is a DialCodeSource with a fixed list.
type StaticDialCodes []FeatureCode

// FeatureCodes returns the list.
func (s StaticDialCodes) FeatureCodes(context.Context) ([]FeatureCode, error) { return s, nil }

// FeatureCall is a dialled feature code: the code, what followed it, and
// who dialled it.
type FeatureCall struct {
	Code FeatureCode
	// Arg is what was dialled after the code, for a feature that takes an
	// argument (such as an extension number after a pickup code).
	Arg    string
	From   Extension
	Device Device
	// private: the record holds the code without Arg (HandlePrivate)
	private bool
}

// FeatureHandler runs a feature for a call that dialled its code. It
// returns the application the call enters, or nil when it ended the call
// itself.
type FeatureHandler func(c *Call, fc FeatureCall) Application

type feature struct {
	handler  FeatureHandler
	takesArg bool
	// private keeps the argument out of the call's record (HandlePrivate)
	private bool
}

// DialCodes is the registry of dial code features.
type DialCodes struct {
	src DialCodeSource

	mu       sync.RWMutex
	handlers map[string]feature
}

// NewDialCodes returns a registry that reads its codes from src.
func NewDialCodes(src DialCodeSource) *DialCodes {
	return &DialCodes{src: src, handlers: map[string]feature{}}
}

// Handle sets the handler of a feature. With takesArg, its code also
// matches a dialled number that starts with it, and the rest is the
// argument.
func (f *DialCodes) Handle(name string, takesArg bool, h FeatureHandler) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.handlers[name] = feature{handler: h, takesArg: takesArg}
}

// HandlePrivate is Handle with an argument that stays out of the call's record
// and its live events, which then hold the code alone: a phone number behind a
// code may be a help line's, which is kept nowhere.
func (f *DialCodes) HandlePrivate(name string, h FeatureHandler) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.handlers[name] = feature{handler: h, takesArg: true, private: true}
}

// Names lists the features that have a handler.
func (f *DialCodes) Names() []string {
	f.mu.RLock()
	defer f.mu.RUnlock()
	out := make([]string, 0, len(f.handlers))
	for k := range f.handlers {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// FeaturePickup is the dial code feature of call pickup (Pickup): its
// code, followed by an extension's number or nothing, picks up a ringing
// call. The engine runs it itself, so it has no handler.
const FeaturePickup = "pickup"

// Code returns the code of a feature that is switched on, "" and false
// when the table has none.
func (f *DialCodes) Code(ctx context.Context, feature string) (string, bool) {
	if f == nil || f.src == nil {
		return "", false
	}
	codes, err := f.src.FeatureCodes(ctx)
	if err != nil {
		return "", false
	}
	for _, c := range codes {
		if c.Feature == feature && c.Code != "" {
			return c.Code, true
		}
	}
	return "", false
}

// Lookup finds the feature a dialled number starts: a code that equals
// it, else the longest code of a feature that takes an argument and that
// the number starts with. Codes start with * or #; anything else is
// never a feature.
func (f *DialCodes) Lookup(ctx context.Context, dialled string) (FeatureCall, FeatureHandler, bool) {
	if f == nil || f.src == nil || dialled == "" || (dialled[0] != '*' && dialled[0] != '#') {
		return FeatureCall{}, nil, false
	}
	codes, err := f.src.FeatureCodes(ctx)
	if err != nil {
		return FeatureCall{}, nil, false
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	var best FeatureCall
	var bestH FeatureHandler
	found := false
	for _, code := range codes {
		h, ok := f.handlers[code.Feature]
		if !ok || code.Code == "" {
			continue
		}
		if code.Code == dialled {
			return FeatureCall{Code: code, private: h.private}, h.handler, true
		}
		if h.takesArg && strings.HasPrefix(dialled, code.Code) && len(code.Code) > len(best.Code.Code) {
			best, bestH, found = FeatureCall{Code: code, Arg: dialled[len(code.Code):], private: h.private}, h.handler, true
		}
	}
	return best, bestH, found
}

// emergencyNumber reports whether a number a caller of the department
// dialled from dev is an emergency number of the server's country or the
// device's site's (Routing.EmergencyNumber) in any of its forms, also
// after an outside line that applies to them. No dial code takes one.
func (e *Engine) emergencyNumber(ctx context.Context, number, department string, dev Device) bool {
	r, err := e.routing(ctx)
	if err != nil || r == nil || r.Plan == nil {
		return false
	}
	_, ok := r.EmergencyNumber(number, department, dev)
	return ok
}

// EmergencyNumber reports whether a number a caller of the department
// dialled from dev is an emergency number, and which: of the server's
// country, or of the own country of the device's site (P156), in any
// of its forms, also after an outside line that applies to them (P152).
// The site's reading comes first, so "+43133" from a site in Austria is
// 133; 110 from there is the server's 110.
func (r *Routing) EmergencyNumber(dialled, department string, dev Device) (string, bool) {
	if r == nil || r.Plan == nil {
		return "", false
	}
	lines := OutsideLines(r.Outbound, department)
	if dev.Country != "" && dev.Country != r.Plan.Country {
		if p, err := numbering.Get(dev.Country); err == nil {
			if n, ok := p.EmergencyVia(dialled, lines); ok {
				return n, true
			}
		}
	}
	return r.Plan.EmergencyVia(dialled, lines)
}

// featureCall runs a dialled feature code. It reports false when the
// number is no feature code: an emergency number or a number after a code
// that hides or shows the caller's number never is.
func (e *Engine) featureCall(c *Call, dev Device, from Extension, number string) bool {
	if e.cfg.DialCodes == nil {
		return false
	}
	ctx, cancel := e.command()
	defer cancel()
	if e.emergencyNumber(ctx, number, from.DepartmentID, dev) {
		return false
	}
	if r, err := e.routing(ctx); err == nil && r != nil && r.Plan != nil {
		if _, _, ok := r.Plan.StripPresentation(number); ok {
			return false
		}
	}
	fc, h, ok := e.cfg.DialCodes.Lookup(ctx, number)
	if !ok {
		return false
	}
	shown := number
	if fc.private {
		shown = fc.Code.Code
	}
	if c.HandedOn() {
		// Someone else put the call here (a call placed for the
		// extension, a voicemail call-back on a transferred call): no
		// dial code acts for the extension then (P147a).
		c.rec.To = Party{Number: shown}
		c.RefuseNotFromThisCall()
		return true
	}
	fc.From, fc.Device = from, dev
	c.rec.Direction = DirectionInternal
	c.rec.To = Party{Number: shown}
	c.save()
	app := h(c, fc)
	if c.ended {
		return true
	}
	if app == nil {
		c.End(OutcomeFeature, EndedBySystem, asterisk.CauseNormal)
		return true
	}
	c.Enter(app)
	return true
}
