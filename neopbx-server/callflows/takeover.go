package callflows

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/callflows/expr"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// A caller in a call flow goes on across a server restart (#2016) while
// the flow plays to them or waits for their keys: a play, menu, input or
// disconnect step. The new engine gives the call back to the same flow
// (engine.AppTakeover) with its variables, rounds and path, and the step
// starts again: its prompts play from their start, and its keys are asked
// for anew. A step that does something only once (a request, a lookup, a
// mail, a recording, speech recognition), a flow run by another one or
// one going on after a call it put through is not handed over. The
// variables live in the server's database (Runtime.Vars, sealed), never in
// the snapshot, which is an Asterisk global any dialplan could read.
// Without that store the snapshot carries them, and a flow that holds
// anything the caller entered or that came from outside (app.outside) is
// not handed over. A test call of a draft is not handed over either.

// takeoverMaxVars is the most the variables may take in a snapshot: a
// flow that keeps more (a long answer of a request) is not handed over.
const takeoverMaxVars = 8 << 10

// takeoverState is what a call in a flow needs to go on.
type takeoverState struct {
	Node     string                     `json:"node"`
	Playback string                     `json:"playback,omitempty"`
	Vars     map[string]json.RawMessage `json:"vars,omitempty"`
	// Kept: the variables are in Runtime.Vars, not here.
	Kept      bool           `json:"kept,omitempty"`
	Loops     map[string]int `json:"loops,omitempty"`
	Path      []string       `json:"path,omitempty"`
	Steps     int            `json:"steps"`
	Languages []string       `json:"languages,omitempty"`
	Entered   time.Time      `json:"entered"`
	Duration  time.Duration  `json:"duration"`
	Used      time.Duration  `json:"used,omitempty"`
	Limit     time.Duration  `json:"limit,omitempty"`
	// Visits, CallSteps, Draft and Language are the call's values of the
	// flows.
	Visits    string `json:"visits,omitempty"`
	CallSteps string `json:"call_steps,omitempty"`
	Language  string `json:"language,omitempty"`
}

// takeoverSafe reports whether the step may start again after a restart:
// it only plays and waits for keys.
func (a *app) takeoverSafe() bool {
	if a.node == nil || a.cancel != nil || a.question {
		return false
	}
	switch a.st {
	case stPlaying, stPrompting, stWaiting:
	default:
		return false
	}
	switch a.node.Config.(type) {
	case *PlayConfig, *MenuConfig, *InputConfig, *DisconnectConfig:
		return true
	}
	return false
}

// TakeoverSnapshot hands a call that plays or waits for keys in a flow
// over a restart.
func (a *app) TakeoverSnapshot() (engine.Ref, []byte, []*engine.Leg, bool) {
	c := a.call
	if c == nil || c.Ended() || a.afterCall != "" || a.p == nil || (a.outside && a.r.Vars == nil) || !a.takeoverSafe() ||
		len(stackOf(c)) > 0 || c.Value(valueInputs) != nil || c.Value(valueResume) != nil || c.Value(valueDraft) != nil {
		return engine.Ref{}, nil, nil, false
	}
	st := takeoverState{Node: a.node.ID, Playback: string(a.playback), Loops: a.loops, Path: a.path, Steps: a.steps,
		Languages: a.languages, Entered: a.entered, Duration: a.duration, Used: a.budget.used, Limit: a.budget.limit,
		Visits: c.StringValue(valueVisits), CallSteps: c.StringValue(valueCallSteps), Language: c.StringValue(engine.ValueLanguage)}
	if a.r.Vars != nil {
		// In the server's database; the snapshot names no variable
		if !a.keepVars(c) {
			return engine.Ref{}, nil, nil, false
		}
		st.Kept = true
	} else {
		size := 0
		for name, v := range a.vars {
			b, err := json.Marshal(v)
			if err != nil {
				return engine.Ref{}, nil, nil, false
			}
			size += len(name) + len(b)
			if size > takeoverMaxVars {
				return engine.Ref{}, nil, nil, false
			}
			if st.Vars == nil {
				st.Vars = map[string]json.RawMessage{}
			}
			st.Vars[name] = b
		}
	}
	b, err := json.Marshal(st)
	if err != nil {
		return engine.Ref{}, nil, nil, false
	}
	return a.ref, b, nil, true
}

// Resume goes on with a call that was in this flow when the server
// restarted: the step it was at starts again.
func (a *app) Resume(c *engine.Call, state []byte, _ []*engine.Leg) {
	a.call = c
	var st takeoverState
	if json.Unmarshal(state, &st) != nil {
		c.End(engine.OutcomeAnswered, engine.EndedBySystem, asterisk.CauseNormal)
		return
	}
	if c.SegmentKind() != SegmentCallFlow {
		c.OpenSegment(SegmentCallFlow, a.ref)
	}
	a.segment = c.SegmentIndex()
	// The prompt plays on in Asterisk, but its end would reach nobody
	if id := asterisk.PlaybackID(st.Playback); strings.HasPrefix(string(id), c.ID+"-") {
		_ = c.Do("stop playback", func(ctx context.Context, p asterisk.Port) error { return p.StopPlayback(ctx, id) })
	}
	a.languages = st.Languages
	if a.run == nil || a.run.Program == nil {
		// The flow was deleted or switched off meanwhile: the caller
		// hears that it is not available, at once
		a.stop(c, ResultNotPublished, "restart")
		return
	}
	a.p = a.run.Program
	if a.p.Nodes[st.Node] == nil {
		// An edit removed the step: the flow's fallback, or the notice
		a.stop(c, ResultError, "restart: step "+st.Node+" is gone")
		return
	}
	for key, v := range map[string]string{valueVisits: st.Visits, valueCallSteps: st.CallSteps, engine.ValueLanguage: st.Language} {
		if v != "" {
			c.SetValue(key, v)
		}
	}
	a.vars = map[string]expr.Value{}
	for k, v := range a.p.Defaults {
		a.vars[k] = v
	}
	raws := st.Vars
	if st.Kept {
		var ok bool
		if raws, ok = a.loadVars(c); !ok {
			a.stop(c, ResultError, "restart: the variables cannot be read")
			return
		}
	}
	for name, raw := range raws {
		var x any
		if json.Unmarshal(raw, &x) != nil {
			continue
		}
		// A variable an edit removed or gave another type keeps the
		// flow's default
		t, ok := a.p.Vars[name]
		if !ok || expr.FromJSON(x).Type() != t {
			continue
		}
		a.vars[name] = expr.FromJSON(x)
	}
	a.loops = st.Loops
	if a.loops == nil {
		a.loops = map[string]int{}
	}
	a.path, a.steps = st.Path, st.Steps
	if len(a.languages) == 0 {
		a.languages = a.chooseLanguages(c)
	}
	a.entered, a.duration = st.Entered, st.Duration
	a.budget = flowTime{used: st.Used, limit: st.Limit}
	if a.expire(c) {
		return
	}
	c.After("limit", a.duration-c.Now().Sub(a.entered))
	// The step starts again; goTo counts it and puts it on the path once
	// more, which it already is
	a.steps--
	if n := len(a.path); n > 0 && a.path[n-1] == st.Node {
		a.path = a.path[:n-1]
	}
	if total, err := strconv.Atoi(st.CallSteps); err == nil && total > 0 {
		c.SetValue(valueCallSteps, strconv.Itoa(total-1))
	}
	a.trace(c, "entered", "restart", "")
	a.goTo(c, st.Node)
}

// keepVars writes the flow's variables to Runtime.Vars when they changed
// since the last write, and once that the call leaves the flow they go.
// It reports false when they could not be written: the call is not handed
// over then.
func (a *app) keepVars(c *engine.Call) bool {
	b, err := json.Marshal(a.vars)
	if err != nil {
		return false
	}
	if string(b) == a.varsKept {
		return true
	}
	ctx, cancel := context.WithTimeout(context.Background(), varsTimeout)
	defer cancel()
	if err := a.r.Vars.SaveVars(ctx, c.ID, b); err != nil {
		c.Logger().Warn("could not keep the flow's variables for a restart", "err", err)
		return false
	}
	if a.varsKept == "" {
		c.OnEnd(func(c *engine.Call) { a.dropVars(c) })
	}
	a.varsKept = string(b)
	return true
}

// dropVars removes the variables Runtime.Vars keeps for the call.
func (a *app) dropVars(c *engine.Call) {
	if a.r.Vars == nil || a.varsKept == "" {
		return
	}
	a.varsKept = ""
	ctx, cancel := context.WithTimeout(context.Background(), varsTimeout)
	defer cancel()
	if err := a.r.Vars.DeleteVars(ctx, c.ID); err != nil {
		c.Logger().Warn("could not remove the flow's variables; the sweep after the next start does", "err", err)
	}
}

// loadVars reads the variables Runtime.Vars kept for the call.
func (a *app) loadVars(c *engine.Call) (map[string]json.RawMessage, bool) {
	if a.r.Vars == nil {
		return nil, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), varsTimeout)
	defer cancel()
	b, ok, err := a.r.Vars.LoadVars(ctx, c.ID)
	if err != nil {
		c.Logger().Warn("could not read the flow's variables after a restart", "err", err)
		return nil, false
	}
	out := map[string]json.RawMessage{}
	if ok && json.Unmarshal(b, &out) != nil {
		return nil, false
	}
	a.varsKept = string(b)
	c.OnEnd(func(c *engine.Call) { a.dropVars(c) })
	return out, true
}

var _ engine.AppTakeover = (*app)(nil)
