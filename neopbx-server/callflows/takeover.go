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
// the snapshot, which is an Asterisk global any dialplan could read. The
// row is written beside the engine loop, and the snapshot names its
// version only once the write came back; a row that is missing, cannot
// be opened or has another version at the takeover ends the flow as a
// failed read (the fallback, or the notice). A flow that holds only its
// defaults needs no row.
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
	// Kept: the variables are in Runtime.Vars, not here, in the row of
	// version VarsSeq.
	Kept      bool           `json:"kept,omitempty"`
	VarsSeq   int            `json:"vars_seq,omitempty"`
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
		// In the server's database; the snapshot names no variable,
		// only the version of the row, once it is written
		seq, ok := a.keepVars(c)
		if !ok {
			return engine.Ref{}, nil, nil, false
		}
		st.Kept, st.VarsSeq = seq > 0, seq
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
	a.call, a.step, a.stepAgain = c, -1, -1
	var st takeoverState
	if json.Unmarshal(state, &st) != nil {
		c.End(engine.OutcomeAnswered, engine.EndedBySystem, asterisk.CauseNormal)
		return
	}
	var row varsRow
	rowFound := false
	if st.Kept && a.r.Vars != nil {
		// The row read at the start; whatever becomes of the call, it
		// goes when the call leaves the flow or ends
		row, rowFound = a.r.takeVars(c.ID)
		a.varsRow = true
		a.removeOnEnd(c)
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
		// A row that is missing, cannot be opened or is from another
		// step is a failed read: the flow does not go on with defaults
		switch {
		case a.r.Vars == nil || !rowFound:
			a.stop(c, ResultError, "restart: the variables are missing")
			return
		case row.err != nil:
			c.Logger().Warn("the flow's kept variables cannot be read", "err", row.err)
			a.stop(c, ResultError, "restart: the variables cannot be read")
			return
		case row.kept.Seq != st.VarsSeq:
			a.stop(c, ResultError, "restart: the variables are from another step")
			return
		}
		raws = nil
		if json.Unmarshal(row.kept.Vars, &raws) != nil {
			a.stop(c, ResultError, "restart: the variables cannot be read")
			return
		}
		a.varsSeq, a.varsDurable = row.kept.Seq, row.kept.Seq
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
	if st.Kept {
		// The row holds these variables unless an edit changed them
		if b, err := json.Marshal(a.vars); err == nil && string(b) == string(row.kept.Vars) {
			a.varsDurableJSON, a.varsQueued = string(b), string(b)
		}
	}
	// The snapshot does not say where a value another flow gave back came from
	a.knows(a.p.returned())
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
	a.stepAgain = a.openStepOf(c, st.Node)
	a.trace(c, "entered", "restart", "")
	a.goTo(c, st.Node)
}

// keepVars keeps the flow's variables in Runtime.Vars for a restart. It
// answers the version of the row a snapshot may name: 0 when the flow
// holds only its defaults (no row is needed), and false while the row
// for the variables as they are is not written yet (the write runs
// beside the loop, and the snapshot names it once it came back) or the
// variables are too large to keep.
func (a *app) keepVars(c *engine.Call) (int, bool) {
	b, err := json.Marshal(a.vars)
	if err != nil || len(b) > takeoverMaxStored {
		return 0, false
	}
	if a.onlyDefaults(b) {
		a.dropVars(c)
		return 0, true
	}
	if string(b) == a.varsDurableJSON {
		return a.varsDurable, true
	}
	if string(b) == a.varsQueued {
		return 0, false
	}
	a.varsSeq++
	seq := a.varsSeq
	row, err := json.Marshal(keptVars{Seq: seq, Vars: b})
	if err != nil {
		return 0, false
	}
	a.varsQueued = string(b)
	a.varsRow = true
	a.removeOnEnd(c)
	a.r.queueVars(c.Engine(), c.ID, row, func(err error) {
		// Only the latest write, while the row is still wanted
		if c.Ended() || a.call != c || a.varsSeq != seq || !a.varsRow || a.varsQueued != string(b) {
			return
		}
		if err != nil {
			c.Logger().Warn("could not keep the flow's variables for a restart", "err", err)
			a.varsQueued = ""
			return
		}
		a.varsDurable, a.varsDurableJSON = seq, string(b)
		// The snapshot may name the row now
		c.SnapshotChanged()
	})
	return 0, false
}

// onlyDefaults reports whether b, the variables' JSON, is the flow's
// defaults: a restart gives those back without a row.
func (a *app) onlyDefaults(b []byte) bool {
	if a.p == nil {
		return false
	}
	d, err := json.Marshal(a.p.Defaults)
	return err == nil && string(d) == string(b)
}

// removeOnEnd removes the call's row when the call ends.
func (a *app) removeOnEnd(c *engine.Call) {
	if !a.varsOnEnd {
		a.varsOnEnd = true
		c.OnEnd(func(c *engine.Call) { a.dropVars(c) })
	}
}

// dropVars removes the variables Runtime.Vars keeps for the call, beside
// the loop. The version goes on counting, so a row written later is
// never taken for one an older snapshot names.
func (a *app) dropVars(c *engine.Call) {
	if a.r.Vars == nil || !a.varsRow {
		return
	}
	a.varsRow = false
	a.varsQueued, a.varsDurableJSON, a.varsDurable = "", "", 0
	a.r.queueVars(c.Engine(), c.ID, nil, func(err error) {
		if err != nil {
			c.Logger().Warn("could not remove the flow's variables; the sweep after the next start does", "err", err)
		}
	})
}

var _ engine.AppTakeover = (*app)(nil)
