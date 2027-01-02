package callflows

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/audio"
	"github.com/neodeskapp/neopbx/neopbx-server/callflows/expr"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
)

// The states of a call in a flow.
type state int

const (
	stIdle      state = iota // between steps
	stPlaying                // a play or disconnect plays; then the node goes on
	stPrompting              // a menu, input, record or speech input plays its prompts
	stWaiting                // waiting for keys
	stRecording              // a recording runs
	stAsync                  // a request, lookup, mail or synthesis is out
	stNotice                 // a short notice plays, then next runs
	stDone                   // the flow is over
)

type flowTime struct {
	used, limit time.Duration
}

// app is one call in one flow.
type app struct {
	entered  time.Time
	duration time.Duration
	budget   flowTime
	r        *Runtime
	run      *Running
	ref      engine.Ref
	p        *Program

	vars      map[string]expr.Value
	languages []string
	path      []string
	steps     int
	quick     int
	loops     map[string]int

	node          *CompiledNode
	st            state
	playback      asterisk.PlaybackID
	recording     string
	digits        string
	typeahead     string
	question      bool
	questionEnded time.Time
	yesKey        string
	noInput       int
	invalid       int
	next          func(c *engine.Call)
	token         int
	cancel        context.CancelFunc
	recorded      int
	// recordStart is when the running recording started.
	recordStart time.Time
	// messageID is the id the running recording gets when it is kept
	// (Runtime.Recorder), plan what the rules say about it.
	messageID string
	// kept is the recording the step that ends now made.
	kept string
	plan recording.MessagePlan
	// announcing is set while the notice before a message plays.
	announcing bool
	// objection is set when the caller of the step that ends now did not want
	// to be recorded.
	objection bool
	// pending is set when the message of the step that ends now is not
	// saved yet.
	pending bool
	// agreed goes on after the key a rule asks the caller to agree with.
	agreed func(c *engine.Call)
	// segment is the position of the flow's segment in the call's journal
	// record, for the path of steps that ran after the call ended.
	segment   int
	afterCall string
	// step is the position of the open step's segment in the record, -1
	// for none; stepAgain is the one a restart left open, which its step
	// goes on with.
	step, stepAgain int
	// outside is set once the flow holds anything the caller entered or
	// that came from outside (an input, a request, a lookup, speech), or
	// anything computed from it: such a flow is not handed over a restart
	// (#2016).
	outside bool
	// known is what is known of the origin of the variables' values from
	// before the call entered this flow (reach.go).
	known origins
	// back is where a flow goes on that sent the call into a Discord
	// channel, nil otherwise.
	back *comeBack
	// call is the call in the flow, for its takeover snapshot.
	call *engine.Call
	// The variables' row in Runtime.Vars (#2016): varsSeq is the version
	// last queued (varsQueued its JSON), varsDurable the version whose
	// write came back (varsDurableJSON its JSON); only that one may be
	// named by a snapshot. varsRow: a row may exist. varsOnEnd: the call's
	// end removes it.
	varsSeq         int
	varsQueued      string
	varsDurable     int
	varsDurableJSON string
	varsRow         bool
	varsOnEnd       bool
}

func (a *app) Name() string { return "call_flow" }

func (a *app) trace(c *engine.Call, event, port, detail string) {
	if a.r.Trace == nil {
		return
	}
	ev := TraceEvent{At: httpx.TimeOf(c.Now()), Event: event, Port: port, Detail: detail}
	if a.node != nil {
		ev.NodeID, ev.Type = a.node.ID, a.node.Type
	}
	a.r.Trace(c.ID, ev)
}

func (a *app) Enter(c *engine.Call) {
	a.call, a.step, a.stepAgain = c, -1, -1
	if a.back != nil {
		// Back from a Discord channel: the step ends here, also when the
		// flow may not go on
		a.step = a.back.step
	}
	visits, _ := strconv.Atoi(c.StringValue(valueVisits))
	visits++
	c.SetValue(valueVisits, strconv.Itoa(visits))
	c.OpenSegment(SegmentCallFlow, a.ref)
	a.segment = c.SegmentIndex()
	a.budget, _ = c.Value(valueFlowTime).(flowTime)
	if a.run != nil && a.run.Program != nil {
		own := time.Duration(a.run.Program.Limits.MaxSeconds) * time.Second
		a.budget.limit = max(a.budget.limit, own)
		left := a.budget.limit - a.budget.used
		a.duration = min(own, left)
	}
	if visits > MaxVisits {
		a.closeStep(c, ResultLoopLimit)
		c.CloseSegmentWith(ResultLoopLimit, "")
		// Flows that send the call round end at the fallback (#1013), once
		// per call and never in a call flow: two flows whose fallbacks are
		// each other would send the call between them without end
		if a.duration > 0 && c.StringValue(valueLimitFallback) == "" {
			if fb, ok := a.fallback(c); ok && fb.Kind != Kind {
				c.SetValue(valueLimitFallback, "1")
				c.SendTo(fb)
				return
			}
		}
		a.notAvailable(c)
		return
	}
	if err := c.AnswerAsService(); err != nil {
		c.CloseSegmentWith(ResultError, "answer")
		c.End(engine.OutcomeFailed, engine.EndedBySystem, asterisk.CauseFailure)
		return
	}
	if a.run == nil || a.run.Program == nil || a.run.Program.Start == "" {
		a.st = stDone
		a.trace(c, "end", "", ResultNotPublished)
		c.CloseSegmentWith(ResultNotPublished, "")
		a.sayThenEnd(c, "flow.not_available")
		return
	}
	a.p = a.run.Program
	a.vars = map[string]expr.Value{}
	for k, v := range a.p.Defaults {
		a.vars[k] = v
	}
	a.loops = map[string]int{}
	a.languages = a.chooseLanguages(c)
	a.entered = c.Now()
	if a.expire(c) {
		return
	}
	c.After("limit", a.duration)
	if b := a.back; b != nil {
		// Back from a Discord channel: on at the step's way, with the
		// variables the flow had
		a.back, a.steps = nil, b.steps
		maps.Copy(a.vars, b.vars)
		maps.Copy(a.loops, b.loops)
		a.path = append(a.path, b.path...)
		a.knows(b.origins)
		a.node = a.p.Nodes[b.node]
		a.discordWay(c, b.end, b.reason)
		return
	}
	// Back from a flow this one ran: go on at the step's "done" way with
	// the values it took back
	if st := stackOf(c); len(st) > 0 && st[len(st)-1].flow == a.ref.ID && st[len(st)-1].back != nil {
		f := st[len(st)-1]
		c.SetValue(valueStack, st[:len(st)-1])
		maps.Copy(a.vars, f.vars)
		maps.Copy(a.loops, f.loops)
		a.path = append(a.path, f.path...)
		a.knows(f.origins)
		a.knows(f.gave)
		for _, name := range f.outputs {
			if v, ok := f.back[name]; ok {
				_ = a.set(c, name, v)
			}
		}
		if n := a.p.Nodes[f.node]; n != nil {
			a.node = n
			a.leave(c, "done", f.ran)
			return
		}
	}
	// Run by another flow: start with the values it passed
	if in, ok := c.Value(valueInputs).(*inputs); ok && in.flow == a.ref.ID {
		c.SetValue(valueInputs, nil)
		for name, v := range in.vars {
			if t, ok := a.p.Vars[name]; ok {
				if cv, err := expr.Convert(v, t); err == nil {
					a.vars[name] = cv
				}
			}
		}
		a.knows(in.origins)
	}
	// Back after a call this flow put through: go on at the transfer's
	// "after_call" way with the variables it had
	if rs, ok := c.Value(valueResume).(*resumeState); ok && rs.flow == a.ref.ID {
		c.SetValue(valueResume, nil)
		if a.p.Nodes[rs.node] != nil {
			maps.Copy(a.vars, rs.vars)
			maps.Copy(a.loops, rs.loops)
			a.path = append(a.path, rs.path...)
			a.knows(rs.origins)
			a.trace(c, "entered", "after_call", "")
			a.goTo(c, rs.node)
			return
		}
	}
	a.goTo(c, a.p.Start)
}

func (a *app) chooseLanguages(c *engine.Call) []string {
	dept := ""
	if a.r.DefaultLanguage != nil {
		dept = a.r.DefaultLanguage(a.run.Flow.DepartmentID)
	}
	var out []string
	seen := map[string]bool{}
	for _, l := range []string{c.StringValue(engine.ValueLanguage), a.p.Doc.Language, dept, "en"} {
		if i := strings.IndexAny(l, "-_"); i > 0 {
			l = l[:i]
		}
		if l != "" && !seen[l] {
			seen[l] = true
			out = append(out, l)
		}
	}
	return out
}

// env is what expressions read: the flow's variables, the call's and the
// time in the flow's zone.
type env struct {
	a *app
	c *engine.Call
}

func (e env) Lookup(name string) (expr.Value, bool) {
	if v, ok := e.a.vars[name]; ok {
		return v, true
	}
	rec := e.c.Record()
	switch name {
	case "caller.number":
		// The person on the line now, also after a transfer (P147)
		return expr.Str(e.c.LineCaller().Number), true
	case "caller.name":
		return expr.Str(e.c.LineCaller().Name), true
	case "caller.original":
		// Whoever started the call
		return expr.Str(e.c.CallerNumber()), true
	case "call.id":
		return expr.Str(e.c.ID), true
	case "call.did":
		return expr.Str(rec.DID), true
	case "call.language":
		if len(e.a.languages) > 0 {
			return expr.Str(e.a.languages[0]), true
		}
		return expr.Str(""), true
	case "call.seconds":
		// How long the call has been going, waiting included
		if rec.StartedAt.IsZero() {
			return expr.Num(0), true
		}
		return expr.Num(float64(int(e.c.Now().Sub(rec.StartedAt) / time.Second))), true
	case "flow.id":
		return expr.Str(e.a.ref.ID), true
	case "flow.version":
		return expr.Num(float64(e.a.run.Flow.PublishedVersion)), true
	}
	return expr.Value{}, false
}

func (e env) Now() time.Time { return e.c.Now().In(e.a.p.Location) }

func (a *app) env(c *engine.Call) env { return env{a: a, c: c} }

func (a *app) eval(c *engine.Call, src string) (expr.Value, error) {
	e, err := a.p.Expr(src)
	if err != nil {
		return expr.Value{}, err
	}
	return e.Eval(a.env(c))
}

func (a *app) render(c *engine.Call, src string) (string, error) {
	t, err := a.p.Template(src, false)
	if err != nil {
		return "", err
	}
	return t.Render(a.env(c), nil, nil)
}

func (a *app) set(c *engine.Call, name string, v expr.Value) error {
	if name == "" {
		return nil
	}
	t, ok := a.p.Vars[name]
	if !ok {
		return &expr.Error{Code: expr.CodeUnknownName, Pos: -1, Arg: name}
	}
	cv, err := expr.Convert(v, t)
	if err != nil {
		return err
	}
	a.vars[name] = cv
	a.trace(c, "set", "", name+" = "+clip(cv.Text()))
	return nil
}

// goTo runs a node.
func (a *app) goTo(c *engine.Call, id string) {
	if a.gone(c) || a.st == stDone || a.expire(c) {
		return
	}
	n := a.p.Nodes[id]
	if n == nil || n.Component == nil || n.Config == nil {
		a.fail(c, fmt.Errorf("node %q cannot run", id))
		return
	}
	a.steps++
	a.quick++
	total, _ := strconv.Atoi(c.StringValue(valueCallSteps))
	c.SetValue(valueCallSteps, strconv.Itoa(total+1))
	if total+1 > maxCallSteps {
		// The call's own budget over all its flows: no fallback, which
		// could be another flow
		c.Logger().Warn("call flow reached a limit", "flow", a.ref.ID, "limit", "call_steps")
		a.st = stDone
		a.trace(c, "end", "", ResultLimit+": call_steps")
		a.closeSegment(c, ResultLimit)
		if a.afterCall == "" {
			a.sayThenEnd(c, "flow.not_available")
		}
		return
	}
	if a.steps > a.p.Limits.MaxSteps {
		a.limit(c, "max_steps")
		return
	}
	if a.quick > MaxQuickSteps {
		a.limit(c, "quick_steps")
		return
	}
	if a.afterCall != "" && needsCaller(n) {
		a.st = stDone
		a.trace(c, "end", "", a.afterCall)
		a.closeSegment(c, a.afterCall)
		return
	}
	a.node, a.st, a.noInput, a.invalid, a.digits = n, stIdle, 0, 0, ""
	a.path = append(a.path, id)
	a.openStep(c)
	a.trace(c, "entered", "", "")
	if n.invalidQuestion {
		a.st = stDone
		c.SetValue(engine.ValueRecording, "no")
		a.consent(c, "failed")
		a.trace(c, "end", "", FindConsentQuestion)
		a.closeSegment(c, ResultError)
		a.notAvailable(c)
		return
	}
	switch cfg := n.Config.(type) {
	case *StartConfig:
		a.leave(c, "next", "")
	case *PlayConfig:
		a.say(c, cfg.Prompts, stPlaying, func(c *engine.Call) { a.leave(c, "next", "") })
	case *MenuConfig:
		a.prompt(c, cfg.Prompts)
	case *InputConfig:
		a.prompt(c, cfg.Prompts)
	case *RecordConfig:
		prompts := cfg.Prompts
		if cfg.Beep {
			// The beep is the catalogue's: Asterisk's own sounds are not
			// in NeoPBX's image (#1021)
			prompts = append(slices.Clone(prompts), Item{Prompt: "tone.beep"})
		}
		a.recordMessage(c, prompts)
	case *SpeechInputConfig:
		if !a.r.canRecognize() {
			a.leave(c, "error", "no speech engine")
			return
		}
		a.prompt(c, cfg.Prompts)
	case *DisconnectConfig:
		a.say(c, cfg.Prompts, stPlaying, func(c *engine.Call) { a.end(c, ResultDisconnect) })
	case *TransferConfig:
		a.transfer(c, cfg)
	case *DiscordConfig:
		a.discord(c, cfg)
	case *ConditionConfig:
		for _, b := range cfg.Branches {
			v, err := a.eval(c, b.When)
			if err != nil {
				a.fail(c, err)
				return
			}
			if v.Truthy() {
				a.leave(c, b.ID, b.When)
				return
			}
		}
		a.leave(c, "else", "")
	case *DateTimeConfig:
		now := c.Now().In(a.p.Location)
		if MatchDateTime(cfg, now, c.Record().DID) {
			a.leave(c, "match", now.Format("2006-01-02 15:04"))
		} else {
			a.leave(c, "no_match", now.Format("2006-01-02 15:04"))
		}
	case *OfficeHoursConfig:
		if !a.allowed(c, engine.Ref{Kind: engine.DestinationSchedule, ID: cfg.ScheduleID}) {
			a.fail(c, engine.ErrUnreachable)
			return
		}
		st, _ := c.Hours(engine.Hours{Schedule: cfg.ScheduleID})
		a.leave(c, string(st), "")
	case *SetConfig:
		for _, as := range cfg.Assignments {
			v, err := a.eval(c, as.Value)
			if err == nil {
				err = a.set(c, as.Variable, v)
			}
			if err != nil {
				a.fail(c, err)
				return
			}
		}
		a.leave(c, "next", "")
	case *LoopConfig:
		a.loops[n.ID]++
		round := a.loops[n.ID]
		if round > cfg.Count {
			a.loops[n.ID] = 0
			a.leave(c, "done", strconv.Itoa(cfg.Count))
			return
		}
		if err := a.set(c, cfg.Variable, expr.Num(float64(round))); err != nil {
			a.fail(c, err)
			return
		}
		a.leave(c, "repeat", strconv.Itoa(round))
	case *LogConfig:
		msg, err := a.render(c, cfg.Message)
		if err != nil {
			a.fail(c, err)
			return
		}
		c.Logger().Info("call flow", "flow", a.ref.ID, "node", n.ID, "message", msg)
		a.trace(c, "log", "", clip(msg))
		a.leave(c, "next", "")
	case *HTTPConfig:
		a.http(c, cfg)
	case *LookupConfig:
		a.lookup(c, cfg)
	case *EmailConfig:
		a.email(c, cfg)
	case *SendSMSConfig:
		a.text(c, cfg)
	case *ChatPostConfig:
		a.post(c, cfg)
	case *WebhookConfig:
		a.webhook(c, cfg)
	case *SubFlowConfig:
		a.subFlow(c, cfg)
	case *GoBackConfig:
		a.goBack(c)
	case *TagCallConfig:
		tag := strings.TrimSpace(cfg.Tag)
		if !slices.ContainsFunc(c.Record().Segments, func(s engine.Segment) bool { return s.Kind == SegmentTag && s.Detail == tag }) {
			now := c.Now()
			c.AppendSegment(engine.Segment{Kind: SegmentTag, StartedAt: now, EndedAt: now, Target: a.ref, Detail: tag})
		}
		a.leave(c, "next", tag)
	case *ShowCallerAsConfig:
		name, err := a.render(c, cfg.Name)
		if err != nil {
			a.fail(c, err)
			return
		}
		// Whitespace folds to one space; other control characters, from a
		// caller's name or speech, go as in a tag (#1390)
		name = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
			if unicode.IsControl(r) && !unicode.IsSpace(r) {
				return -1
			}
			return r
		}, name)), " ")
		if r := []rune(name); len(r) > 80 {
			name = string(r[:80])
		}
		c.ShowCallerAs(name)
		a.leave(c, "next", name)
	case *MakeCallConfig:
		a.makeCall(c, cfg)
	case *QueueStatusConfig:
		a.queueStatus(c, cfg)
	case *AgentLoginConfig:
		a.agentLogin(c, cfg)
	case *RecordCallConfig:
		if cfg.Record == "no" || c.StringValue(engine.ValueRecording) != "no" || c.StringValue(valueConsent) == "yes" {
			c.SetValue(engine.ValueRecording, cfg.Record)
		}
		c.SetValue(valueConsent, nil)
		a.leave(c, "next", c.StringValue(engine.ValueRecording))
	case *SetLanguageConfig:
		// The call speaks this language from here: this flow's prompts, and
		// the menus and queues it goes on to.
		c.SetValue(engine.ValueLanguage, cfg.Language)
		a.languages = a.chooseLanguages(c)
		a.leave(c, "next", cfg.Language)
	case *ExtensionStatusConfig:
		if !a.allowed(c, engine.Ref{Kind: engine.DestinationExtension, ID: cfg.ExtensionID}) {
			a.fail(c, engine.ErrUnreachable)
			return
		}
		state := ""
		if a.r.ExtensionState != nil {
			state = a.r.ExtensionState(cfg.ExtensionID)
		} else if c.Engine().BusyExtensions()[cfg.ExtensionID] {
			state = "on_call"
		} else {
			state = "idle"
		}
		if err := a.set(c, cfg.Variable, expr.Str(state)); err != nil {
			a.fail(c, err)
			return
		}
		a.leave(c, "next", state)
	default:
		a.fail(c, fmt.Errorf("node %q has no runner", id))
	}
}

// leave follows a port of the current node.
func (a *app) leave(c *engine.Call, port, detail string) {
	if a.gone(c) || a.st == stDone {
		return
	}
	if a.question {
		switch port {
		case "timeout":
			a.consent(c, "no_answer")
		case a.yesKey:
			a.consent(c, "yes")
		default:
			a.consent(c, "no")
		}
	}
	a.trace(c, "port", port, detail)
	next, ok := a.node.Next[port]
	if !ok {
		a.fail(c, fmt.Errorf("node %q has no edge from %q", a.node.ID, port))
		return
	}
	result := port
	if m, ok := a.node.Config.(*MenuConfig); ok && m.HideKey && slices.Contains(m.Options, port) {
		result = ResultKeyHidden
	}
	a.closeStep(c, result)
	if _, ok := a.node.Config.(*RecordConfig); ok {
		none := ""
		switch {
		case a.objection:
			none = noMessageObjected
		case port != "recorded" || a.pending:
			none = "1"
		}
		c.SetValue(valueNoMessage, none)
		a.pending, a.objection = false, false
	}
	a.st = stIdle
	a.goTo(c, next)
}

// waited marks that the call waited for something: a playback, a key, a
// timer or a request. Quick steps count again from zero.
func (a *app) waited() { a.quick = 0 }

// items turns a component's prompts into what the speaker says. Text items
// need the speech engine and are resolved by sayAsync.
func (a *app) items(c *engine.Call, list []Item) ([]SayItem, error) {
	var out []SayItem
	for _, it := range list {
		switch {
		case it.Prompt != "":
			values := map[string]expr.Value{}
			for k, src := range it.Vars {
				v, err := a.eval(c, src)
				if err != nil {
					return nil, err
				}
				values[k] = v
			}
			dept := a.dept()
			out = append(out, SayItem{Prompt: it.Prompt, Values: values, Department: dept, Company: c.CompanyOf(dept)})
		case it.Recording != "":
			v, err := a.eval(c, it.Recording)
			if err != nil {
				return nil, err
			}
			if name := v.Text(); a.ownRecording(name) {
				out = append(out, SayItem{Media: "recording:" + name})
			}
		case it.Text != "":
			text, err := a.render(c, it.Text)
			if err != nil {
				return nil, err
			}
			out = append(out, SayItem{Prompt: "", Media: "", Values: map[string]expr.Value{"text": expr.Str(text)}})
		}
	}
	return out, nil
}

// say plays a list of items and runs then when it finished (or at once
// when there is nothing to play).
func (a *app) say(c *engine.Call, list []Item, st state, then func(c *engine.Call)) {
	a.preparePrompts(c, list, func(items []SayItem) {
		a.playItems(c, items, st, then)
	})
}

func (a *app) preparePrompts(c *engine.Call, list []Item, ready func([]SayItem)) {
	items, err := a.items(c, list)
	if err != nil {
		if a.question {
			a.questionFailed(c)
			return
		}
		a.fail(c, err)
		return
	}
	texts := 0
	for _, it := range items {
		if it.Prompt == "" && it.Media == "" {
			texts++
		}
	}
	if texts > 0 && a.r.speech() != nil {
		a.synthesize(c, items, ready)
		return
	}
	ready(items)
}

func (a *app) playItems(c *engine.Call, items []SayItem, st state, then func(c *engine.Call)) {
	failed := then
	if a.question {
		failed = a.questionFailed
	}
	var keep []SayItem
	for _, it := range withoutThanks(c, items) {
		if it.Prompt != "" || it.Media != "" {
			keep = append(keep, it)
		}
	}
	if len(keep) == 0 || a.r.Speaker == nil {
		failed(c)
		return
	}
	var media []string
	var err error
	if a.question {
		for _, item := range keep {
			part, resolveErr := a.r.Speaker.Media(a.languages, []SayItem{item}, c.Now())
			if item.Prompt == "recording.ask_key" {
				key := item.Values["key"].Text()
				if resolveErr != nil || len(part) == 0 || a.yesKey != "" || !slices.Contains(a.node.Config.(*MenuConfig).Options, key) {
					a.questionFailed(c)
					return
				}
				a.yesKey = key
			}
			media = append(media, part...)
		}
	} else {
		media, err = a.r.Speaker.Media(a.languages, keep, c.Now())
	}
	if err != nil || len(media) == 0 {
		if err != nil {
			c.Logger().Warn("the flow's prompts do not resolve", "flow", a.ref.ID, "err", err)
		}
		failed(c)
		return
	}
	id, err := c.Play(c.Caller(), media...)
	if err != nil {
		c.Logger().Warn("the flow's prompts did not play", "flow", a.ref.ID, "err", err)
		failed(c)
		return
	}
	a.playback, a.st, a.next = id, st, then
	a.trace(c, "said", "", strings.Join(promptNames(keep), ", "))
}

func promptNames(items []SayItem) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		if it.Prompt != "" {
			out = append(out, it.Prompt)
		} else {
			out = append(out, it.Media)
		}
	}
	return out
}

// synthesize asks the speech engine for the text items, then plays.
func (a *app) synthesize(c *engine.Call, items []SayItem, ready func([]SayItem)) {
	lang, sp := a.languages[0], a.r.speech()
	a.async(c, func(ctx context.Context) any {
		out := make([]SayItem, len(items))
		copy(out, items)
		for i, it := range out {
			if it.Prompt == "" && it.Media == "" {
				media, err := sp.Synthesize(ctx, lang, it.Values["text"].Text())
				if err != nil {
					out[i] = SayItem{}
					continue
				}
				out[i] = SayItem{Media: media}
			}
		}
		return out
	}, func(c *engine.Call, res any) {
		ready(res.([]SayItem))
	})
}

func (a *app) consent(c *engine.Call, outcome string) {
	now := c.Now()
	c.AppendSegment(engine.Segment{Kind: "call_flow_consent", Target: a.ref, Result: outcome, StartedAt: now, EndedAt: now})
	if outcome != "asked" {
		a.question = false
		c.SetValue(valueConsent, outcome)
		if outcome == "yes" {
			c.SetValue(valueRefused, nil)
		} else {
			c.SetValue(valueRefused, "1")
		}
	}
}

func (a *app) questionFailed(c *engine.Call) {
	a.consent(c, "failed")
	a.leave(c, "timeout", "")
}

// prompt plays the prompts of a menu, input, record or speech input; a key
// stops them (except for record and speech input), then the component
// waits.
func (a *app) prompt(c *engine.Call, list []Item) {
	if _, menu := a.node.Config.(*MenuConfig); menu && slices.ContainsFunc(list, func(item Item) bool { return item.Prompt == "recording.ask_key" }) {
		a.question, a.yesKey, a.typeahead = true, "", ""
		a.questionEnded = time.Time{}
		c.SetValue(valueConsent, nil)
		c.SetValue(engine.ValueRecording, "no")
	}
	if a.typeahead != "" {
		if _, ok := a.node.Config.(*MenuConfig); ok {
			k := a.typeahead
			a.typeahead = ""
			a.st = stWaiting
			a.key(c, k)
			return
		}
		if _, ok := a.node.Config.(*InputConfig); ok {
			k := a.typeahead
			a.typeahead = ""
			a.st = stWaiting
			a.key(c, k)
			return
		}
	}
	a.typeahead = ""
	a.say(c, list, stPrompting, a.afterPrompt)
}

// afterPrompt starts what the component waits for.
func (a *app) afterPrompt(c *engine.Call) {
	a.playback = ""
	switch cfg := a.node.Config.(type) {
	case *MenuConfig:
		a.st = stWaiting
		c.After("input", seconds(cfg.TimeoutSeconds, 5))
		a.waiting(c)
	case *InputConfig:
		a.st = stWaiting
		if a.digits == "" {
			c.After("input", seconds(cfg.TimeoutSeconds, 5))
		} else {
			c.After("digit", seconds(cfg.DigitTimeoutSeconds, 3))
		}
		a.waiting(c)
	case *RecordConfig:
		terminate := "none"
		if cfg.StopKey != "" {
			terminate = cfg.StopKey
		}
		a.startRecording(c, asterisk.RecordRequest{Format: "wav", MaxDuration: seconds(cfg.MaxSeconds, 120),
			MaxSilence: time.Duration(cfg.SilenceSeconds) * time.Second, TerminateOn: terminate})
	case *SpeechInputConfig:
		a.startRecording(c, asterisk.RecordRequest{Format: "wav", MaxDuration: seconds(cfg.TimeoutSeconds, 5) + 10*time.Second,
			MaxSilence: 2 * time.Second, Beep: false, TerminateOn: "none"})
	default:
		a.st = stIdle
	}
}

func seconds(v, def int) time.Duration {
	if v <= 0 {
		v = def
	}
	return time.Duration(v) * time.Second
}

// recordingPrefix is how the names of this flow's recordings start.
func (a *app) recordingPrefix() string {
	prefix := a.r.RecordingPrefix
	if prefix == "" {
		prefix = "callflows"
	}
	return prefix + "/" + a.ref.ID + "-"
}

// HeardMark begins the name of a speech input step's recording after its
// flow: "7-heard-<call>-1". What the server left of one is nobody's message.
const HeardMark = "heard-"

// ownRecording reports whether a name is one of this flow's recordings.
// A flow plays back nothing else from Asterisk's recording folder: not
// voicemail, not call recordings, not another flow's.
func (a *app) ownRecording(name string) bool {
	rest, ok := strings.CutPrefix(name, a.recordingPrefix())
	return ok && rest != "" && safeName(rest) == rest
}

func (a *app) startRecording(c *engine.Call, req asterisk.RecordRequest) {
	a.recorded++
	req.Name = fmt.Sprintf("%s%s-%d", a.recordingPrefix(), safeName(c.ID), a.recorded)
	a.messageID = ""
	if _, ok := a.node.Config.(*SpeechInputConfig); ok {
		req.Name = fmt.Sprintf("%s%s%s-%d", a.recordingPrefix(), HeardMark, safeName(c.ID), a.recorded)
	}
	if _, ok := a.node.Config.(*RecordConfig); ok && a.r.Recorder != nil {
		// The name holds the id of the recording it becomes, so later
		// steps, also after a restart, know which one it is (messageIn)
		a.messageID = recording.NewMessageID()
		req.Name = a.recordingPrefix() + a.messageID
	}
	req.IfExists = "overwrite"
	if err := c.StartRecording(c.Caller(), req); err != nil {
		c.Logger().Warn("the flow could not record", "flow", a.ref.ID, "err", err)
		a.recordingFailed(c)
		return
	}
	a.recording, a.st, a.recordStart = req.Name, stRecording, c.Now()
	a.waited()
	if _, ok := a.node.Config.(*RecordConfig); ok {
		a.waiting(c)
	}
}

func safeName(s string) string {
	return strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, s)
}

func (a *app) Event(c *engine.Call, leg *engine.Leg, ev asterisk.Event) {
	// Where the call is in the flow holds across a restart (#2016)
	defer c.SnapshotChanged()
	if (a.st == stDone && a.next == nil) || a.expire(c) {
		return
	}
	switch ev := ev.(type) {
	case asterisk.PlaybackFinished:
		if ev.Playback.ID != a.playback || a.playback == "" {
			return
		}
		a.playback = ""
		a.waited()
		if a.question && a.st == stPrompting {
			if ev.Playback.State != asterisk.PlaybackDone {
				a.next = nil
				a.questionFailed(c)
				return
			}
			a.questionEnded = ev.Time()
			a.consent(c, "asked")
		}
		if a.announcing {
			a.announcing = false
			if ev.Playback.State != asterisk.PlaybackDone {
				// Nobody heard it to the end: nothing is recorded
				a.next = nil
				a.lostIfHere(c, recording.MessageNoNotice)
				a.notRecorded(c, recording.MessageNoNotice)
				return
			}
		}
		if next := a.next; next != nil {
			a.next = nil
			next(c)
		}
	case asterisk.ChannelDTMF:
		if leg != c.Caller() {
			return
		}
		if a.question && (a.questionEnded.IsZero() || ev.Duration <= 0 || ev.Time().Add(-ev.Duration).Before(a.questionEnded)) {
			return
		}
		a.dtmf(c, ev.Digit)
	case asterisk.RecordingFinished:
		if ev.Recording.Name != a.recording {
			return
		}
		a.recordingDone(c, ev.Recording.Name, ev.Recording.Duration)
	case asterisk.RecordingFailed:
		if ev.Recording.Name != a.recording {
			return
		}
		a.recordingFailed(c)
	}
}

func (a *app) dtmf(c *engine.Call, digit string) {
	a.trace(c, "heard", "", digit)
	switch a.st {
	case stPlaying:
		if cfg, ok := a.node.Config.(*PlayConfig); ok && cfg.Interruptible {
			a.stopPlayback(c)
			a.typeahead = digit
			a.next = nil
			a.waited()
			a.leave(c, "next", "key "+digit)
		}
	case stPrompting:
		if a.question {
			return
		}
		switch a.node.Config.(type) {
		case *MenuConfig, *InputConfig:
			a.stopPlayback(c)
			a.next = nil
			a.st = stWaiting
			a.key(c, digit)
		}
	case stWaiting:
		a.key(c, digit)
	case stNotice:
		a.noticeKey(c, digit)
	case stRecording:
		if cfg, ok := a.node.Config.(*RecordConfig); ok && cfg.StopKey == digit {
			name := a.recording
			_ = c.Do("stop recording", func(ctx context.Context, p asterisk.Port) error { return p.StopRecording(ctx, name) })
		}
	}
}

// key takes one key in a menu or an input.
func (a *app) key(c *engine.Call, k string) {
	a.waited()
	c.Cancel("input")
	c.Cancel("digit")
	switch cfg := a.node.Config.(type) {
	case *MenuConfig:
		if slices.Contains(cfg.Options, k) {
			if err := a.set(c, cfg.Variable, expr.Str(k)); err != nil {
				a.fail(c, err)
				return
			}
			a.leave(c, k, "key "+k)
			return
		}
		a.invalid++
		if a.invalid >= intOr(cfg.MaxInvalid, 3) {
			a.leave(c, "invalid", "key "+k)
			return
		}
		if a.question {
			a.consent(c, "no")
		}
		a.notice(c, "general.invalid_choice", func(c *engine.Call) { a.prompt(c, cfg.Prompts) })
	case *InputConfig:
		if k == cfg.StopKey && cfg.StopKey != "" {
			a.finishInput(c, cfg)
			return
		}
		a.digits += k
		if len(a.digits) >= intOr(cfg.MaxDigits, 10) {
			a.finishInput(c, cfg)
			return
		}
		c.After("digit", seconds(cfg.DigitTimeoutSeconds, 3))
	}
}

func intOr(v, def int) int {
	if v <= 0 {
		return def
	}
	return v
}

func (a *app) finishInput(c *engine.Call, cfg *InputConfig) {
	digits := a.digits
	a.digits = ""
	if digits == "" {
		a.inputTimeout(c, cfg)
		return
	}
	if len(digits) < intOr(cfg.MinDigits, 1) {
		a.leave(c, "invalid", digits)
		return
	}
	a.outside = true
	if err := a.set(c, cfg.Variable, expr.Str(digits)); err != nil {
		// A number variable that cannot take the digits (too many for a
		// number) counts as an invalid entry.
		a.leave(c, "invalid", digits)
		return
	}
	if cfg.Valid != "" {
		v, err := a.eval(c, cfg.Valid)
		if err != nil {
			a.fail(c, err)
			return
		}
		if !v.Truthy() {
			a.leave(c, "invalid", digits)
			return
		}
	}
	a.leave(c, "valid", digits)
}

func (a *app) inputTimeout(c *engine.Call, cfg *InputConfig) {
	a.noInput++
	if a.noInput > cfg.Repeats {
		a.leave(c, "timeout", "")
		return
	}
	a.prompt(c, cfg.Prompts)
}

// dept is the flow's department, whose prompt set speaks; "" for a flow
// that is not there.
func (a *app) dept() string {
	if a.run == nil {
		return ""
	}
	return strconv.FormatInt(a.run.Flow.DepartmentID, 10)
}

// notice plays one prompt, then runs next.
func (a *app) notice(c *engine.Call, prompt string, next func(c *engine.Call)) {
	if a.r.Speaker != nil {
		if media, err := a.r.Speaker.Media(a.languages, []SayItem{{Prompt: prompt, Department: a.dept()}}, c.Now()); err == nil && len(media) > 0 {
			if id, err := c.Play(c.Caller(), media...); err == nil {
				a.playback, a.st, a.next = id, stNotice, next
				return
			}
		}
	}
	next(c)
}

func (a *app) expire(c *engine.Call) bool {
	if a.st == stDone || a.afterCall != "" || c.Now().Sub(a.entered) < a.duration {
		return false
	}
	if name, duration := a.stopRecording(c, true); name != "" {
		message := *a
		message.afterCall = ResultLimit
		message.recordingDone(c, name, duration)
	}
	a.limit(c, "call_seconds")
	return true
}

func (a *app) Timer(c *engine.Call, name string) {
	defer c.SnapshotChanged()
	if a.st == stDone || a.expire(c) {
		return
	}
	switch name {
	case "input":
		a.waited()
		switch cfg := a.node.Config.(type) {
		case *MenuConfig:
			a.noInput++
			if a.noInput > cfg.Repeats {
				a.leave(c, "timeout", "")
				return
			}
			if a.question {
				a.consent(c, "no_answer")
			}
			a.prompt(c, cfg.Prompts)
		case *InputConfig:
			a.inputTimeout(c, cfg)
		}
	case "digit":
		a.waited()
		if cfg, ok := a.node.Config.(*InputConfig); ok {
			a.finishInput(c, cfg)
		}
	case "async":
		// The request did not come back in time.
		a.token++
		if a.cancel != nil {
			a.cancel()
			a.cancel = nil
		}
		a.joinPlayback(c, func(call *engine.Call) { a.asyncFailed(call, "timeout") })
	}
}

func (a *app) stopPlayback(c *engine.Call) {
	if a.playback == "" {
		return
	}
	id := a.playback
	a.playback = ""
	_ = c.Do("stop playback", func(ctx context.Context, p asterisk.Port) error { return p.StopPlayback(ctx, id) })
}

func (a *app) stopRecording(c *engine.Call, keep bool) (string, time.Duration) {
	if a.st != stRecording || a.recording == "" {
		return "", 0
	}
	name, duration := a.recording, c.Now().Sub(a.recordStart)
	a.recording = ""
	if _, message := a.node.Config.(*RecordConfig); !message || !keep || c.FaxCall() || duration < time.Second {
		c.DiscardRecording(name)
		return "", 0
	}
	_ = c.Do("stop recording", func(ctx context.Context, port asterisk.Port) error { return port.StopRecording(ctx, name) })
	return name, duration
}

func (a *app) Leave(c *engine.Call) {
	// The variables kept for a restart go with the flow (#2016)
	a.dropVars(c)
	if a.question {
		a.consent(c, "no_answer")
	}
	if a.p != nil {
		a.budget.used += c.Now().Sub(a.entered)
		c.SetValue(valueFlowTime, a.budget)
	}
	a.stopPlayback(c)
	kept, duration := a.stopRecording(c, c.Caller() != nil && c.Caller().Gone)
	a.token++
	if a.cancel != nil {
		a.cancel()
		a.cancel = nil
	}
	if kept != "" && a.st != stDone {
		a.afterCall = "left"
		a.recordingDone(c, kept, duration)
		if a.st == stAsync {
			// The flow goes on after the call ends: the segment ends as
			// "left" now, and gets the rest of the path when the flow stops
			a.closeSegment(c, "left")
			return
		}
	}
	if a.st != stDone && a.p != nil {
		// The caller hung up, or something else took the call.
		a.st = stDone
		a.trace(c, "end", "", "left")
		a.closeSegment(c, "left")
	}
}

// gone reports whether the call ended under the flow; a flow that runs on
// after the caller hung up during a recording is not gone.
func (a *app) gone(c *engine.Call) bool { return c.Ended() && a.afterCall == "" }

func (a *app) closeSegment(c *engine.Call, result string) {
	if a.st == stDone {
		a.closeStep(c, result)
	}
	detail := strings.Join(a.path, ",")
	if len(detail) > 1000 {
		detail = detail[:1000]
	}
	if a.afterCall == ResultLimit {
		c.OnEnd(func(call *engine.Call) { call.AmendEndedSegment(a.segment, ResultLimit, detail) })
		return
	}
	if c.Ended() {
		// After the call: the segment ended as "left" with the call, and
		// takes the path the flow ran since
		c.AmendEndedSegment(a.segment, result, detail)
		return
	}
	if a.r.Finished != nil && a.vars != nil {
		out := make(map[string]expr.Value, len(a.vars))
		for k, v := range a.vars {
			out[k] = v
		}
		a.r.Finished(c.ID, result, out)
	}
	c.CloseSegmentWith(result, detail)
}

// end ends the call after a disconnect.
func (a *app) end(c *engine.Call, result string) {
	a.st = stDone
	a.trace(c, "end", "", result)
	a.closeSegment(c, result)
	c.End(engine.OutcomeAnswered, engine.EndedBySystem, asterisk.CauseNormal)
}

// fail ends the flow after a mistake that only shows while it runs: the
// call goes to the fallback, or hears that the service is not available.
func (a *app) fail(c *engine.Call, err error) {
	if a.expire(c) {
		return
	}
	c.Logger().Warn("call flow failed", "flow", a.ref.ID, "node", nodeID(a.node), "err", err)
	a.stop(c, ResultError, errorText(err))
}

func errorText(err error) string {
	if e, ok := expr.AsError(err); ok {
		return e.Code
	}
	return clip(err.Error())
}

func nodeID(n *CompiledNode) string {
	if n == nil {
		return ""
	}
	return n.ID
}

// limit ends the flow at a limit.
func (a *app) limit(c *engine.Call, which string) {
	c.Logger().Warn("call flow reached a limit", "flow", a.ref.ID, "limit", which)
	a.stop(c, ResultLimit, which)
}

func (a *app) stop(c *engine.Call, result, detail string) {
	if a.st == stDone {
		return
	}
	a.stopPlayback(c)
	a.token++
	if a.cancel != nil {
		a.cancel()
		a.cancel = nil
	}
	a.st = stDone
	a.trace(c, "end", "", result+": "+detail)
	a.closeSegment(c, result)
	if a.afterCall != "" {
		// The caller is gone: nobody to send to the fallback or to tell
		return
	}
	if result == ResultLimit && detail == "call_seconds" {
		a.sayThenEnd(c, "flow.not_available")
		return
	}
	if f, ok := a.fallback(c); ok {
		c.SendTo(f)
		return
	}
	a.sayThenEnd(c, "flow.not_available")
}

// fallback is where the flow sends a call it cannot finish. It is checked
// like a transfer (allowed): a fallback of another company, for the call
// or for the flow, is no fallback, and the caller hears that the service
// is not available instead.
func (a *app) fallback(c *engine.Call) (engine.Ref, bool) {
	var doc *Document
	switch {
	case a.p != nil:
		doc = &a.p.Doc
	case a.run != nil && a.run.Program != nil:
		doc = &a.run.Program.Doc
	}
	if doc == nil || doc.Fallback == nil {
		return engine.Ref{}, false
	}
	ref := engine.Ref{Kind: engine.DestinationKind(doc.Fallback.Kind), ID: doc.Fallback.ID}
	if a.run == nil || !a.allowed(c, ref) {
		c.Logger().Warn("the call flow's fallback lies in another company", "flow", a.ref.ID, "kind", ref.Kind, "id", ref.ID)
		return engine.Ref{}, false
	}
	return ref, true
}

// notAvailable answers a call the flow does not run and tells the caller
// the service is not available.
func (a *app) notAvailable(c *engine.Call) {
	a.st = stDone
	if err := c.AnswerAsService(); err != nil {
		c.End(engine.OutcomeFailed, engine.EndedBySystem, asterisk.CauseFailure)
		return
	}
	a.sayThenEnd(c, "flow.not_available")
}

func (a *app) sayThenEnd(c *engine.Call, prompt string) {
	a.next = nil
	if a.r.Speaker != nil {
		if media, err := a.r.Speaker.Media(a.languagesOr(c), []SayItem{{Prompt: prompt, Department: a.dept()}}, c.Now()); err == nil && len(media) > 0 {
			if id, err := c.Play(c.Caller(), media...); err == nil {
				a.playback = id
				a.next = func(c *engine.Call) { c.End(engine.OutcomeAnswered, engine.EndedBySystem, asterisk.CauseNormal) }
				return
			}
		}
	}
	c.End(engine.OutcomeAnswered, engine.EndedBySystem, asterisk.CauseNormal)
}

func (a *app) languagesOr(c *engine.Call) []string {
	if len(a.languages) > 0 {
		return a.languages
	}
	l := c.StringValue(engine.ValueLanguage)
	if l == "" {
		return []string{"en"}
	}
	return []string{l, "en"}
}

// transfer sends the call on: to a destination, or to a number, which is
// an internal number when the number space knows it and an outside
// number otherwise.
func (a *app) transfer(c *engine.Call, cfg *TransferConfig) {
	var ref, reach engine.Ref
	switch cfg.Target {
	case "destination":
		if cfg.Destination == nil {
			a.fail(c, errors.New("transfer without a destination"))
			return
		}
		ref = engine.Ref{Kind: engine.DestinationKind(cfg.Destination.Kind), ID: cfg.Destination.ID}
	default:
		number, err := a.render(c, cfg.Number)
		if err != nil {
			a.fail(c, err)
			return
		}
		number = strings.TrimSpace(number)
		var ext, extDept string
		ref, ext, extDept, err = a.numberRef(c, number)
		if err != nil {
			a.fail(c, err)
			return
		}
		if ext != "" {
			reach = engine.Ref{Kind: engine.DestinationExtension, ID: ext}
		}
		// A number the caller chose on the way (a template with names in
		// it, such as the digits of an input step) reaches over a bridge
		// only what the bridge reaches, as in a menu's direct dialling
		// (#2559). A number the admin wrote into the step stays theirs.
		if t, err := a.p.Template(cfg.Number, false); err == nil && len(t.Names()) > 0 && !a.bridgeReaches(c, ref, reach, number, extDept) {
			a.fail(c, errors.New("the number lies beyond the bridge the caller came over"))
			return
		}
		step, _ := numberStepOf(a.node)
		if err := a.transferTakes(c, step, number, ref); err != nil {
			a.fail(c, err)
			return
		}
	}
	if reach.IsZero() {
		reach = ref
	}
	if !a.allowed(c, reach) {
		a.fail(c, errors.New("the destination is in another company"))
		return
	}
	if a.expire(c) {
		return
	}
	if after, ok := a.node.Next["after_call"]; ok {
		// When the other side hangs up first, the caller comes back here
		c.SetValue(valueResume, &resumeState{flow: a.ref.ID, node: after, vars: maps.Clone(a.vars),
			loops: maps.Clone(a.loops), path: slices.Clone(a.path), origins: a.origins()})
		c.SetValue(engine.ValueAfterCall, engine.Ref{Kind: Kind, ID: a.ref.ID})
	}
	a.st = stDone
	a.trace(c, "end", "", ResultTransfer+": "+string(ref.Kind)+" "+ref.ID)
	a.closeSegment(c, ResultTransfer)
	c.SendTo(ref)
}

// comeBack is where a flow goes on after a Discord channel: at the way of
// its step for how the caller's time there ended.
type comeBack struct {
	resumeState
	end engine.DiscordEnd
	// reason says why, for the trace: not_allowed, busy, lost, ...
	reason string
	// step is the step's segment in the journal, which lasts as long as the
	// caller is in the channel.
	step int
	// steps is how many steps the flow ran, for its own limit.
	steps int
}

// discord sends the call into a Discord channel, by the channel's own rules
// for who may enter. When the caller's time there is over the flow goes on
// at the step's way for it, in the version the call was in; the time in the
// channel does not count against the flow's.
func (a *app) discord(c *engine.Call, cfg *DiscordConfig) {
	if !a.allowed(c, engine.Ref{Kind: engine.DestinationDiscordChannel, ID: cfg.ChannelID}) {
		a.leave(c, string(engine.DiscordUnavailable), "out of reach")
		return
	}
	if a.r.Discord != nil {
		a.waited()
		a.discordWay(c, a.r.Discord(a.node.ID), "")
		return
	}
	at := comeBack{resumeState: resumeState{flow: a.ref.ID, node: a.node.ID, vars: maps.Clone(a.vars), loops: maps.Clone(a.loops),
		path: slices.Clone(a.path), origins: a.origins()}, step: a.step, steps: a.steps}
	back := app{r: a.r, run: a.run, ref: a.ref, outside: a.outside, recorded: a.recorded}
	next, err := c.DiscordFlow(cfg.ChannelID, engine.DiscordStep{
		Alone: time.Duration(cfg.AloneSeconds) * time.Second, MaxDuration: time.Duration(cfg.MaxMinutes) * time.Minute,
		Hears: func(h engine.DiscordHears) engine.DiscordHears { return discordHears(cfg, h) },
		Change: func(ch *engine.DiscordChannel) {
			ch.Sounds.Set(cfg.SoundJoin, cfg.SoundLeave, cfg.SoundRing)
			switch {
			case cfg.Enter == DiscordRing:
				ch.Ring, ch.Message = time.Duration(cfg.RingSeconds)*time.Second, true
				if cfg.Waiting == "" {
					// A call that rings sounds like one, whatever a caller of
					// the channel hears otherwise
					ch.Hears.Waiting = engine.DiscordRinging
				}
			case cfg.ChatMessage != "":
				ch.Message = cfg.ChatMessage == "on"
			}
		},
		Ways: a.discordWays(),
		Next: func(c *engine.Call, end engine.DiscordEnd, reason string) {
			at.end, at.reason = end, reason
			back.back = &at
			c.Enter(&back)
		},
		Left: func(c *engine.Call, result string) {
			c.UpdateSpan(at.step, func(s *engine.Segment) { s.EndedAt, s.Result = c.Now(), result })
		},
	})
	if err != nil {
		a.leave(c, string(engine.DiscordUnavailable), errorText(err))
		return
	}
	a.trace(c, "end", "", ResultTransfer+": "+string(engine.DestinationDiscordChannel)+" "+cfg.ChannelID)
	a.step = -1 // goes on while the caller is in the channel
	a.st = stDone
	a.closeSegment(c, ResultTransfer)
	c.Enter(next)
}

// discordHears is what the caller hears: the step's own settings over the
// channel's.
func discordHears(cfg *DiscordConfig, h engine.DiscordHears) engine.DiscordHears {
	switch cfg.Welcome {
	case "":
	case "standard":
		h.Welcome = ""
	default:
		h.Welcome = cfg.Welcome
	}
	switch cfg.Waiting {
	case "":
	case "music":
		h.Waiting = ""
	default:
		h.Waiting = cfg.Waiting
	}
	if cfg.MusicClass != "" {
		h.MusicClass = cfg.MusicClass
	}
	if cfg.MuteHint != "" {
		h.NoMuteHint = cfg.MuteHint == "off"
	}
	return h
}

// discordWays are the ends of a caller's time in a Discord channel the step
// has a way for, its own or the one that stands in for it (discordElse). The
// required ones count also in a flow that leaves them open, which then fails
// there.
func (a *app) discordWays() []engine.DiscordEnd {
	var out []engine.DiscordEnd
	for _, p := range a.node.Component.Ports {
		_, own := a.node.Next[p.Name]
		_, other := discordElse[engine.DiscordEnd(p.Name)]
		if own || other || !p.Optional {
			out = append(out, engine.DiscordEnd(p.Name))
		}
	}
	return out
}

// discordWay goes on at the step's way for how the caller's time in the
// channel ended. An end without a way ends the call, as in the channel.
func (a *app) discordWay(c *engine.Call, end engine.DiscordEnd, reason string) {
	if slices.Contains(a.discordWays(), end) {
		if _, own := a.node.Next[string(end)]; !own && discordElse[end] != "" {
			end = discordElse[end]
		}
		a.leave(c, string(end), reason)
		return
	}
	a.st = stDone
	a.trace(c, "end", "", ResultTransfer+": "+string(end))
	a.closeStep(c, string(end))
	a.closeSegment(c, ResultTransfer)
	c.End(engine.OutcomeAnswered, engine.EndedBySystem, asterisk.CauseNormal)
}

// allowed keeps what a flow sends a call to inside its company in
// multi-company mode (#584), with the engine's one reach rule for every
// kind of destination: the call's own department may reach it
// (Call.MayReach), and so may the flow's department, which counts also
// for a call without a department. An outside number passes here and
// meets the trunks and outbound rules instead.
func (a *app) allowed(c *engine.Call, ref engine.Ref) bool {
	if !c.MayReach(ref) {
		return false
	}
	routing, err := c.Routing()
	if err != nil {
		return false
	}
	return routing.Reaches(strconv.FormatInt(a.run.Flow.DepartmentID, 10), ref)
}

// numberRef is what a number leads to: an internal number's destination,
// with the extension it calls when there is one (an intercom code names
// its extension) and that extension's department, or an outside number.
func (a *app) numberRef(c *engine.Call, number string) (engine.Ref, string, string, error) {
	if number == "" {
		return engine.Ref{}, "", "", errors.New("empty number")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if d, err := c.Directory().ResolveNumber(ctx, number); err == nil && d.Kind != "" {
		return engine.Ref{Kind: d.Kind, ID: d.ID}, d.Extension.ID, d.Extension.DepartmentID, nil
	}
	routing, err := c.Routing()
	if err != nil || routing == nil || routing.Plan == nil {
		return engine.Ref{}, "", "", errors.New("no number plan")
	}
	e164 := number
	if !numbering.ValidE164(number) {
		if e164, err = routing.Plan.Dialled(number, routing.AreaCode); err != nil {
			return engine.Ref{}, "", "", fmt.Errorf("%q is no number", clip(number))
		}
	}
	return engine.Ref{Kind: engine.DestinationKind(KindExternal), ID: e164}, "", "", nil
}

// bridgeReaches reports whether a call that came in over a bridge may go
// on to a number it chose (Call.BridgeReachesKind): reach is what the
// number calls, an extension or the destination ref, and extDept the
// extension's department. A call that came in otherwise reaches it.
func (a *app) bridgeReaches(c *engine.Call, ref, reach engine.Ref, number, extDept string) bool {
	routing, err := c.Routing()
	if err != nil {
		routing = nil
	}
	dept := extDept
	if reach.Kind != engine.DestinationExtension && routing != nil {
		dept = routing.Departments[ref]
	}
	return c.BridgeReachesKind(routing, reach.Kind, number, dept)
}

// async runs work outside the engine's loop and hands its result to done
// in the loop, unless the call moved on in between. A timer guards it.
func (a *app) async(c *engine.Call, work func(ctx context.Context) any, done func(c *engine.Call, res any)) {
	a.async2(c, 30*time.Second, work, done)
}

func (a *app) async2(c *engine.Call, timeout time.Duration, work func(ctx context.Context) any, done func(c *engine.Call, res any)) {
	a.token++
	token := a.token
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	a.cancel = cancel
	a.st = stAsync
	a.waited()
	if a.afterCall == "" {
		c.After("async", timeout+time.Second)
	}
	eng := c.Engine()
	a.r.pending.Add(1)
	go func() {
		defer a.r.pending.Done()
		res := work(ctx)
		cancel()
		_ = eng.Exec(context.Background(), func() {
			if a.gone(c) || a.token != token || a.st != stAsync || a.expire(c) {
				return
			}
			if a.afterCall == "" {
				c.Cancel("async")
			}
			a.cancel = nil
			a.st = stIdle
			done(c, res)
		})
	}()
}

// asyncFailed takes the error port of a node whose request did not come
// back in time.
func (a *app) asyncFailed(c *engine.Call, why string) {
	if a.next != nil {
		next := a.next
		a.next = nil
		next(c)
		return
	}
	switch a.node.Config.(type) {
	case *HTTPConfig:
		a.leave(c, "error", why)
	case *LookupConfig:
		a.leave(c, "not_found", why)
	case *SendSMSConfig:
		a.textFailed(c, why)
	case *EmailConfig, *ChatPostConfig:
		a.leave(c, "failed", why)
	case *SpeechInputConfig:
		a.leave(c, "error", why)
	case *QueueStatusConfig:
		a.leave(c, "error", why)
	default:
		a.fail(c, errors.New(why))
	}
}

func (a *app) joinPlayback(call *engine.Call, next func(*engine.Call)) {
	if a.playback != "" {
		a.st, a.next = stPlaying, next
		return
	}
	next(call)
}

func (a *app) request(call *engine.Call, prompts []Item, timeout time.Duration, work func(context.Context) any, done func(*engine.Call, any)) {
	if len(prompts) == 0 || a.afterCall != "" {
		a.async2(call, timeout, work, done)
		return
	}
	start := func(items []SayItem) {
		a.next = nil
		a.playItems(call, items, stAsync, func(*engine.Call) {})
		if a.expire(call) {
			return
		}
		a.async2(call, timeout, work, func(call *engine.Call, result any) {
			a.joinPlayback(call, func(call *engine.Call) { done(call, result) })
		})
	}
	a.next = func(*engine.Call) { start(nil) }
	a.preparePrompts(call, prompts, start)
}

func (a *app) http(c *engine.Call, cfg *HTTPConfig) {
	if a.used(c, "requests") > a.p.Limits.MaxRequests {
		a.limit(c, "max_requests")
		return
	}
	secret := func(name string) (string, bool) { v, ok := a.run.Secrets[name]; return v, ok }
	renderSecret := func(src string, escape func(string) string) (string, string, error) {
		t, err := a.p.Template(src, true)
		if err != nil {
			return "", "", err
		}
		real, err := t.Render(a.env(c), secret, escape)
		if err != nil {
			return "", "", err
		}
		shown, _ := t.Render(a.env(c), nil, escape)
		return real, shown, nil
	}
	u, shownURL, err := renderSecret(cfg.URL, url.QueryEscape)
	if err != nil {
		a.fail(c, err)
		return
	}
	// A secret goes only to the host it was saved for (#587): a request
	// that would carry one elsewhere is not sent.
	host := ""
	if names := a.requestSecrets(cfg); len(names) > 0 {
		host = HostOf(u)
		for _, name := range names {
			if bound := a.run.Hosts[name]; host == "" || bound != host {
				a.trace(c, "request", "", "refused: the secret "+name+" may go only to "+bound)
				a.leave(c, "error", "secret_host")
				return
			}
		}
	}
	header := http.Header{}
	for _, h := range cfg.Headers {
		v, _, err := renderSecret(h.Value, nil)
		if err != nil {
			a.fail(c, err)
			return
		}
		header.Set(h.Name, strings.NewReplacer("\r", "", "\n", "").Replace(v))
	}
	var body []byte
	if cfg.Body != "" {
		b, _, err := renderSecret(cfg.Body, nil)
		if err != nil {
			a.fail(c, err)
			return
		}
		body = []byte(b)
		ct := cfg.ContentType
		if ct == "" {
			ct = "application/json"
		}
		header.Set("Content-Type", ct)
	}
	req := Request{Method: cfg.Method, URL: u, Header: header, Body: body,
		Timeout: time.Duration(intOr(cfg.TimeoutMS, 3000)) * time.Millisecond, MaxBytes: intOr(cfg.MaxBytes, 65536), Host: host}
	a.trace(c, "request", "", cfg.Method+" "+shownURL)
	if a.r.Requests == nil {
		a.leave(c, "error", "no requests")
		return
	}
	requests, node := a.r.Requests, a.node.ID
	a.request(c, cfg.WhileWaiting, req.Timeout, func(ctx context.Context) any {
		return requests.Do(context.WithValue(ctx, nodeKey{}, node), req)
	}, func(c *engine.Call, res any) {
		a.httpDone(c, cfg, res.(Response))
	})
}

// requestSecrets lists the secrets a request's URL, headers and body
// name.
func (a *app) requestSecrets(cfg *HTTPConfig) []string {
	srcs := []string{cfg.URL, cfg.Body}
	for _, h := range cfg.Headers {
		srcs = append(srcs, h.Value)
	}
	var out []string
	for _, src := range srcs {
		if src == "" {
			continue
		}
		t, err := a.p.Template(src, true)
		if err != nil {
			continue
		}
		for _, s := range t.Secrets() {
			if !slices.Contains(out, s) {
				out = append(out, s)
			}
		}
	}
	return out
}

type nodeKey struct{}

// NodeOf returns the id of the node a request belongs to, from the
// request's context.
func NodeOf(ctx context.Context) string {
	s, _ := ctx.Value(nodeKey{}).(string)
	return s
}

func (a *app) httpDone(c *engine.Call, cfg *HTTPConfig, res Response) {
	if res.Err != nil {
		a.trace(c, "request", "", "failed: "+clip(scrubSecrets(res.Err.Error(), a.run.Secrets)))
		a.leave(c, "error", "failed")
		return
	}
	a.trace(c, "request", "", "status "+strconv.Itoa(res.Status))
	a.outside = true
	if err := a.set(c, cfg.Status, expr.Num(float64(res.Status))); err != nil {
		a.fail(c, err)
		return
	}
	if err := a.set(c, cfg.BodyVar, expr.Str(expr.Cut(string(res.Body), expr.MaxString))); err != nil {
		a.fail(c, err)
		return
	}
	if len(cfg.Extract) > 0 {
		found := extract(res.Body, cfg.Extract)
		for _, e := range cfg.Extract {
			v, ok := found[e.Path]
			if !ok {
				v = expr.Zero(a.p.Vars[e.Variable])
			}
			if err := a.set(c, e.Variable, v); err != nil {
				// A value that does not fit the variable's type is left at
				// the type's zero.
				_ = a.set(c, e.Variable, expr.Zero(a.p.Vars[e.Variable]))
			}
		}
	}
	if res.Status >= 200 && res.Status < 300 {
		a.leave(c, "ok", strconv.Itoa(res.Status))
		return
	}
	a.leave(c, "error", strconv.Itoa(res.Status))
}

// scrubSecrets replaces every secret's value in a text with the mask, for
// errors that may quote the URL, also as Go quotes it. The longest go
// first: one secret may hold another.
func scrubSecrets(s string, secrets map[string]string) string {
	var values []string
	for _, v := range secrets {
		if v != "" {
			quoted := strconv.Quote(v)
			values = append(values, v, url.QueryEscape(v), quoted[1:len(quoted)-1])
		}
	}
	slices.SortFunc(values, func(a, b string) int { return len(b) - len(a) })
	for _, v := range values {
		s = strings.ReplaceAll(s, v, expr.SecretMask)
	}
	return s
}

func (a *app) lookup(c *engine.Call, cfg *LookupConfig) {
	if a.used(c, "requests") > a.p.Limits.MaxRequests {
		a.limit(c, "max_requests")
		return
	}
	src := cfg.Number
	if src == "" {
		src = "caller.number"
	}
	v, err := a.eval(c, src)
	if err != nil {
		a.fail(c, err)
		return
	}
	provider := a.r.Lookups[cfg.Provider]
	if provider == nil || v.Text() == "" {
		a.leave(c, "not_found", "")
		return
	}
	if cfg.Provider == ProvidersName && !reE164.MatchString(v.Text()) {
		// Only a number goes to the providers outside, never other text
		// the caller said or keyed
		a.leave(c, "not_found", clip(v.Text()))
		return
	}
	if cfg.Provider == ProvidersName && c.MayBeCallBack() {
		// As for the caller's name (engine.Call.lookUpName, #2852)
		a.leave(c, "not_found", "")
		return
	}
	number, dept := v.Text(), a.run.Flow.DepartmentID
	type result struct {
		r     LookupResult
		found bool
	}
	a.request(c, cfg.WhileWaiting, 5*time.Second, func(ctx context.Context) any {
		r, found, err := provider.Lookup(ctx, dept, number)
		return result{r, found && err == nil}
	}, func(c *engine.Call, res any) {
		out := res.(result)
		if !out.found {
			a.leave(c, "not_found", number)
			return
		}
		a.outside = true
		if err := a.set(c, cfg.NameVariable, expr.Str(out.r.Name)); err != nil {
			a.fail(c, err)
			return
		}
		if err := a.set(c, cfg.CompanyVariable, expr.Str(out.r.Company)); err != nil {
			a.fail(c, err)
			return
		}
		a.leave(c, "found", out.r.Name)
	})
}

func (a *app) email(c *engine.Call, cfg *EmailConfig) {
	if !a.message(c) {
		return
	}
	attach, err := a.mailRecording(c, cfg)
	if err != nil {
		a.fail(c, err)
		return
	}
	var parts [3]string
	for i, src := range []string{cfg.To, cfg.Subject, cfg.Body} {
		s, err := a.render(c, src)
		if err != nil {
			a.fail(c, err)
			return
		}
		parts[i] = s
	}
	to := strings.TrimSpace(parts[0])
	subject := strings.NewReplacer("\r", " ", "\n", " ").Replace(parts[1])
	a.trace(c, "request", "", "mail to "+clip(to))
	if a.draftMessage(c, MessageMail, "sent", to) {
		return
	}
	mailer := a.r.mailer()
	if mailer == nil {
		a.leave(c, "failed", "no mail")
		return
	}
	callID, message, log := c.ID, savingOf(c, attach), c.Logger()
	a.async2(c, 10*time.Second, func(ctx context.Context) any {
		if why := a.admit(ctx, MessageMail, to, callID); why != "" {
			return refusal(why)
		}
		m := Mail{To: to, Subject: subject, Body: parts[2], Recording: attach, CallID: callID, DepartmentID: a.run.Flow.DepartmentID}
		if !message.onItsWay() {
			return mailer.Send(ctx, m)
		}
		// The message is not saved yet: the mail waits for it, not the caller
		a.r.pending.Add(1)
		go func() {
			defer a.r.pending.Done()
			<-message.done
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err := mailer.Send(ctx, m); err != nil {
				log.Error("the mail of a call flow with a message was not queued", "flow", a.ref.ID, "err", err)
			}
		}()
		return nil
	}, func(c *engine.Call, res any) {
		if why, ok := res.(refusal); ok {
			a.refused(c, MessageMail, string(why))
			a.leave(c, "failed", "refused: "+string(why))
			return
		}
		if err, _ := res.(error); err != nil {
			a.leave(c, "failed", clip(err.Error()))
			return
		}
		a.leave(c, "sent", to)
	})
}

// refusal is the reason the outbox refused a message, as the result of
// the work of async2.
type refusal string

// admit asks the outbox whether the flow may send a message; it runs
// outside the engine's loop. An outbox that cannot answer refuses.
func (a *app) admit(ctx context.Context, kind, to, callID string) string {
	box := a.r.outbox()
	if box == nil {
		return "error"
	}
	why, err := box.Admit(ctx, OutMessage{FlowID: a.run.Flow.ID, DepartmentID: a.run.Flow.DepartmentID, Kind: kind, To: to, CallID: callID})
	if err != nil {
		return "error"
	}
	return why
}

// refused notes a message the flow did not send in the call's record: a
// finished segment after the flow's open one, its detail the kind and why
// ("sms:flow_hour").
func (a *app) refused(c *engine.Call, kind, why string) {
	now := c.Now()
	c.AppendSegment(engine.Segment{Kind: SegmentMessage, StartedAt: now, EndedAt: now, Result: "refused", Detail: kind + ":" + why,
		Target: a.ref})
	c.Logger().Warn("a call flow's message was not sent", "flow", a.ref.ID, "kind", kind, "why", why)
	a.trace(c, "request", "", kind+" not sent: "+why)
}

// used counts one more request, message or placed call of this flow on
// the call and answers how many there are now. The count is kept with the
// call, not with this entry of the flow, so a flow the call comes back to
// (after a call, from a sub-flow, through a transfer to itself) goes on
// counting against the same limit of its call.
func (a *app) used(c *engine.Call, what string) int {
	key := valueUsed + what + "." + a.ref.ID
	n, _ := strconv.Atoi(c.StringValue(key))
	n++
	c.SetValue(key, strconv.Itoa(n))
	return n
}

// message counts one more mail, text, post or event against the flow's
// limit, and ends the flow when it is used up.
func (a *app) message(c *engine.Call) bool {
	if a.used(c, "mails") > a.p.Limits.MaxMails {
		a.limit(c, "max_mails")
		return false
	}
	return true
}

func (a *app) textFailed(c *engine.Call, why string) {
	a.refused(c, MessageSMS, why)
	a.leave(c, "failed", "refused: "+why)
}

func (a *app) draftMessage(c *engine.Call, kind, port, detail string) bool {
	if c.StringValue(valueDraft) == "" {
		return false
	}
	a.refused(c, kind, "draft")
	a.leave(c, port, detail)
	return true
}

// text queues a text through the chat part's SMS outbox.
func (a *app) text(c *engine.Call, cfg *SendSMSConfig) {
	if !a.message(c) {
		return
	}
	to, err := a.render(c, cfg.To)
	if err != nil {
		a.textFailed(c, "invalid_recipient")
		return
	}
	body, err := a.render(c, cfg.Text)
	if err != nil {
		a.textFailed(c, "invalid_text")
		return
	}
	to = strings.TrimSpace(to)
	a.trace(c, "request", "", "text to "+clip(to))
	if a.draftMessage(c, MessageSMS, "sent", to) {
		return
	}
	m := a.r.messages()
	if m == nil {
		a.textFailed(c, "no_chat")
		return
	}
	t := Text{FlowID: a.run.Flow.ID, DepartmentID: a.run.Flow.DepartmentID, Flow: a.run.Flow.Name, DID: c.Record().DID, To: to, Body: body}
	callID := c.ID
	a.async2(c, 10*time.Second, func(ctx context.Context) any {
		if why := a.admit(ctx, MessageSMS, to, callID); why != "" {
			return refusal(why)
		}
		return m.Text(ctx, t)
	}, func(c *engine.Call, res any) {
		if why, ok := res.(refusal); ok {
			a.textFailed(c, string(why))
			return
		}
		if err, _ := res.(error); err != nil {
			a.textFailed(c, textFailureReason(err))
			return
		}
		a.leave(c, "sent", to)
	})
}

// post writes into the team chat of the flow's department.
func (a *app) post(c *engine.Call, cfg *ChatPostConfig) {
	if !a.message(c) {
		return
	}
	body, err := a.render(c, cfg.Text)
	if err != nil {
		a.fail(c, err)
		return
	}
	a.trace(c, "request", "", "team chat")
	if a.draftMessage(c, MessagePost, "sent", "") {
		return
	}
	m := a.r.messages()
	if m == nil {
		a.leave(c, "failed", "no messages")
		return
	}
	dept, flow, callID := a.run.Flow.DepartmentID, a.run.Flow.Name, c.ID
	a.async2(c, 10*time.Second, func(ctx context.Context) any {
		if why := a.admit(ctx, MessagePost, "", callID); why != "" {
			return refusal(why)
		}
		return m.Post(ctx, dept, flow, body)
	}, func(c *engine.Call, res any) {
		if why, ok := res.(refusal); ok {
			a.refused(c, MessagePost, string(why))
			a.leave(c, "failed", "refused: "+string(why))
			return
		}
		if err, _ := res.(error); err != nil {
			a.leave(c, "failed", clip(err.Error()))
			return
		}
		a.leave(c, "sent", "")
	})
}

// webhook queues the event call_flow.event with the variables the step
// names; the webhooks that want it get it from the webhook queue.
func (a *app) webhook(c *engine.Call, cfg *WebhookConfig) {
	if !a.message(c) {
		return
	}
	values := make(map[string]any, len(cfg.Variables))
	for _, name := range cfg.Variables {
		if v, ok := a.vars[name]; ok {
			values[name] = v
		}
	}
	rec := c.Record()
	line := c.LineCaller()
	ev := FlowEvent{DepartmentID: a.run.Flow.DepartmentID, Name: cfg.Event, CallID: c.ID, FlowID: a.run.Flow.ID, Flow: a.run.Flow.Name,
		CallerNumber: line.Number, CallerName: line.Name, DID: rec.DID, Values: values}
	a.trace(c, "request", "", "webhooks "+cfg.Event)
	if a.draftMessage(c, MessageEvent, "next", cfg.Event) {
		return
	}
	m := a.r.messages()
	if m == nil {
		a.leave(c, "next", cfg.Event)
		return
	}
	event := cfg.Event
	a.async2(c, 10*time.Second, func(ctx context.Context) any {
		if why := a.admit(ctx, MessageEvent, "", ev.CallID); why != "" {
			return refusal(why)
		}
		// Emit only writes the event into the webhook queue
		m.Emit(ctx, ev)
		return nil
	}, func(c *engine.Call, res any) {
		if why, ok := res.(refusal); ok {
			a.refused(c, MessageEvent, string(why))
		}
		a.leave(c, "next", event)
	})
}

// subFlow runs another flow's published version with the values of the
// step's inputs; when it goes back, this flow goes on at "done" with the
// outputs. A flow that is not there, not published, out of reach or too
// deep takes "error".
func (a *app) subFlow(c *engine.Call, cfg *SubFlowConfig) {
	st := stackOf(c)
	id, err := strconv.ParseInt(cfg.FlowID, 10, 64)
	ref := engine.Ref{Kind: Kind, ID: cfg.FlowID}
	switch {
	case err != nil || cfg.FlowID == a.ref.ID:
		a.leave(c, "error", "no such flow")
		return
	case len(st) >= MaxDepth:
		a.leave(c, "error", "too deep")
		return
	case !a.allowed(c, ref):
		a.leave(c, "error", "out of reach")
		return
	}
	run, err := a.r.Flows.Running(context.Background(), id)
	if a.expire(c) {
		return
	}
	if err != nil || run == nil || run.Program == nil || run.Program.Start == "" {
		a.leave(c, "error", "not published")
		return
	}
	if run.Flow.DepartmentID != a.run.Flow.DepartmentID {
		a.leave(c, "error", "out of reach")
		return
	}
	from := a.origins()
	in := &inputs{flow: cfg.FlowID, vars: map[string]expr.Value{}, origins: origins{}}
	for _, name := range cfg.Inputs {
		if v, ok := a.vars[name]; ok {
			in.vars[name], in.origins[name] = v, from[name]
		}
	}
	f := &frame{resumeState: resumeState{flow: a.ref.ID, node: a.node.ID, vars: maps.Clone(a.vars),
		loops: maps.Clone(a.loops), path: slices.Clone(a.path), origins: from}, outputs: slices.Clone(cfg.Outputs), ran: run.Flow.Name}
	c.SetValue(valueStack, append(slices.Clone(st), f))
	c.SetValue(valueInputs, in)
	a.st = stDone
	a.trace(c, "end", "", ResultSubFlow+": "+cfg.FlowID)
	a.closeSegment(c, ResultSubFlow)
	c.Enter(&app{r: a.r, run: run, ref: ref})
}

// goBack hands the call back to the flow that ran this one, with this
// flow's variables for its outputs. A flow nobody ran fails, so its
// fallback takes the call.
func (a *app) goBack(c *engine.Call) {
	st := stackOf(c)
	if len(st) == 0 {
		a.fail(c, errors.New("no flow to go back to"))
		return
	}
	top := st[len(st)-1]
	ref := engine.Ref{Kind: Kind, ID: top.flow}
	if !a.allowed(c, ref) {
		a.fail(c, engine.ErrUnreachable)
		return
	}
	parent, err := a.r.resolve(c, ref)
	if a.expire(c) {
		return
	}
	if err != nil || parent.run == nil || parent.run.Flow.DepartmentID != a.run.Flow.DepartmentID {
		a.fail(c, engine.ErrUnreachable)
		return
	}
	from := a.origins()
	back, gave := map[string]expr.Value{}, origins{}
	for _, name := range top.outputs {
		if v, ok := a.vars[name]; ok {
			back[name], gave[name] = v, from[name]
		}
	}
	f := *top
	f.back, f.gave = back, gave
	c.SetValue(valueStack, append(slices.Clone(st[:len(st)-1]), &f))
	a.st = stDone
	a.trace(c, "end", "", ResultWentBack+": "+top.flow)
	a.closeSegment(c, ResultWentBack)
	c.Enter(parent)
}

func (a *app) makeCall(c *engine.Call, cfg *MakeCallConfig) {
	if a.used(c, "calls") > a.p.Limits.MaxCalls {
		a.limit(c, "max_calls")
		return
	}
	number, err := a.render(c, cfg.Number)
	if err != nil {
		a.fail(c, err)
		return
	}
	number = strings.TrimSpace(number)
	if number == "" {
		a.leave(c, "next", "no number")
		return
	}
	req := engine.CallRequest{ExtensionID: cfg.ExtensionID, Number: number}
	// The calling extension and an internal number stay in the flow's
	// company (#584); the engine checks the rest when it places the call.
	reach := []engine.Ref{{Kind: engine.DestinationExtension, ID: cfg.ExtensionID}}
	if ref, ext, _, err := a.numberRef(c, number); err == nil {
		if ext != "" {
			ref = engine.Ref{Kind: engine.DestinationExtension, ID: ext}
		}
		reach = append(reach, ref)
	}
	for _, ref := range reach {
		if !a.allowed(c, ref) {
			a.trace(c, "request", "", "call refused: the destination is in another company")
			a.leave(c, "next", number)
			return
		}
	}
	step, _ := numberStepOf(a.node)
	if err := a.makeCallTakes(c, cfg.ExtensionID, step, number); err != nil {
		c.Logger().Warn("the flow does not place a call", "flow", a.ref.ID, "node", a.node.ID, "err", err)
		a.trace(c, "request", "", "call refused: "+errorText(err))
		a.leave(c, "next", number)
		return
	}
	if a.r.DryCalls {
		a.trace(c, "request", "", cfg.When+": "+cfg.ExtensionID+" "+number)
		a.leave(c, "next", number)
		return
	}
	if cfg.When == "now" {
		if _, err := c.Engine().Place(req, nil); err != nil {
			c.Logger().Warn("the flow could not place a call", "flow", a.ref.ID, "err", err)
			a.trace(c, "request", "", "call failed: "+clip(err.Error()))
		} else {
			a.trace(c, "request", "", "call "+number)
		}
		a.leave(c, "next", number)
		return
	}
	flow, log := a.ref.ID, c.Logger()
	c.OnEnd(func(ended *engine.Call) {
		if _, err := ended.Engine().Place(req, nil); err != nil {
			log.Warn("the flow could not place its callback", "flow", flow, "err", err)
		}
	})
	a.trace(c, "request", "", "callback "+number)
	a.leave(c, "next", number)
}

func (a *app) recordingDone(c *engine.Call, name string, d time.Duration) {
	a.recording = ""
	a.waited()
	switch cfg := a.node.Config.(type) {
	case *RecordConfig:
		if name == "" || d <= 0 {
			a.leave(c, "empty", "")
			return
		}
		// Only a recording the caller said something into counts: silence
		// until the limit, or a caller who waited and hung up, is no message
		quiet, need := float64(cmp.Or(cfg.QuietLevel, DefaultQuietLevel)), time.Duration(cmp.Or(cfg.HeardMS, DefaultHeardMS))*time.Millisecond
		keep, hear, wait := a.keeper(c, name, d), 25*time.Second, 2*time.Minute
		if a.afterCall == "" {
			// A caller does not wait longer: the message is saved beside the
			// call, and nobody tells them that it was or was not
			// (messagePending)
			hear, wait = hearWait, keepWait
		}
		a.async2(c, 30*time.Second, func(ctx context.Context) any {
			if keep != nil {
				// A caller who hangs up now left the message all the same
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(context.WithoutCancel(ctx), hear)
				defer cancel()
			}
			h := a.heardIn(ctx, c, name, d, quiet)
			if keep != nil && (h.err != nil || h.heard >= need) {
				h.saving = a.save(keep)
				h.lost = h.saving.wait(wait)
			}
			return h
		}, func(c *engine.Call, res any) {
			h := res.(heardResult)
			if h.err == nil && h.heard < need {
				_ = a.deleteRecording(c, name)
				a.leave(c, "empty", "silence: "+h.heard.String())
				return
			}
			if h.err != nil {
				// The file could not be read: keep the message rather than lose it
				c.Logger().Warn("call flow recording not checked for silence", "recording", name, "err", h.err)
			}
			if errors.Is(h.lost, recording.ErrMessagePending) {
				now := c.Now()
				a.tell(c, c.AddSpan(engine.Segment{Kind: segmentRecording, Result: messagePending, StartedAt: now, EndedAt: now}), h.saving)
				a.pending = true
				setSaving(c, messageIn(name), h.saving)
			} else if h.lost != nil {
				c.Logger().Error("call flow message not kept", "recording", name, "err", h.lost)
				a.notRecorded(c, recording.MessageNotKept)
				return
			}
			if err := a.set(c, cfg.Variable, expr.Str(name)); err != nil {
				a.fail(c, err)
				return
			}
			if keep != nil {
				a.kept = messageIn(name)
			}
			a.leave(c, "recorded", d.Round(time.Second).String())
		})
	case *SpeechInputConfig:
		if name == "" || d <= 0 {
			a.leave(c, "no_match", "")
			return
		}
		speech, lang := a.r.speech(), a.languages[0]
		a.async2(c, 15*time.Second, func(ctx context.Context) any {
			text, err := speech.Recognize(ctx, lang, name)
			// The text is what the flow keeps of it, never the audio
			if derr := a.deleteRecording(c, name); derr != nil {
				c.Logger().Warn("could not remove what speech input recorded", "recording", name, "err", derr)
			}
			if err != nil {
				return err
			}
			return text
		}, func(c *engine.Call, res any) {
			switch x := res.(type) {
			case error:
				a.leave(c, "error", clip(x.Error()))
			case string:
				if strings.TrimSpace(x) == "" {
					a.leave(c, "no_match", "")
					return
				}
				a.outside = true
				if err := a.set(c, cfg.Variable, expr.Str(x)); err != nil {
					a.fail(c, err)
					return
				}
				a.leave(c, "recognized", clip(x))
			}
		})
	}
}

// queueStatus asks a queue's live numbers outside the engine's loop and
// goes on by them: an agent free, all logged-in agents busy, or nobody
// logged in. A queue that cannot be asked takes "error".
func (a *app) queueStatus(c *engine.Call, cfg *QueueStatusConfig) {
	if a.r.QueueState == nil {
		a.leave(c, "error", "no queues")
		return
	}
	// The queue must be in the flow's reach as at publishing, also for a
	// draft run from one's phone, which no publish checked (#1390): a
	// queue of another company tells nothing of its numbers
	if !a.allowed(c, engine.Ref{Kind: "queue", ID: cfg.QueueID}) {
		a.trace(c, "request", "", "queue refused: it is in another company")
		a.leave(c, "error", "out of reach")
		return
	}
	ask := a.r.QueueState
	type answer struct {
		st  QueueState
		err error
	}
	a.async2(c, 5*time.Second, func(ctx context.Context) any {
		st, err := ask(ctx, cfg.QueueID)
		return answer{st, err}
	}, func(c *engine.Call, res any) {
		r := res.(answer)
		if r.err != nil {
			a.leave(c, "error", errorText(r.err))
			return
		}
		for _, v := range []struct {
			name string
			n    float64
		}{{cfg.WaitingVariable, float64(r.st.Waiting)}, {cfg.LongestVariable, float64(int(r.st.Longest / time.Second))}} {
			if err := a.set(c, v.name, expr.Num(v.n)); err != nil {
				a.fail(c, err)
				return
			}
		}
		detail := fmt.Sprintf("free %d, logged in %d, waiting %d", r.st.Free, r.st.LoggedIn, r.st.Waiting)
		switch {
		case r.st.Free > 0:
			a.leave(c, "available", detail)
		case r.st.LoggedIn > 0:
			a.leave(c, "busy", detail)
		default:
			a.leave(c, "nobody", detail)
		}
	})
}

// agentLogin logs an extension in to a queue or out of it, or in to or
// out of every queue it is an agent of, as the agents' codes *62 and *63
// do: it needs nothing but to be an agent there (#544). It acts only for
// the extension whose own phone dialled the flow, on a call that came
// here directly (P147a): a call that was transferred, forwarded, picked
// up or parked on the way, or that the server placed for someone, changes
// nobody's log-in, and an outside caller never does. Those calls, and a
// call from an extension that is no agent there, take "not_agent". A queue out of the flow's reach is treated as one the
// caller is no agent of. A try in the designer changes no login.
func (a *app) agentLogin(c *engine.Call, cfg *AgentLoginConfig) {
	in := cfg.Action == "login"
	if cfg.QueueID != "" && !a.allowed(c, engine.Ref{Kind: "queue", ID: cfg.QueueID}) {
		a.trace(c, "request", "", "queue refused: it is in another company")
		a.leave(c, "not_agent", "out of reach")
		return
	}
	ext := c.DialledBy()
	switch {
	case a.r.DryCalls:
		a.trace(c, "request", "", "a try logs nobody in or out")
		a.leave(c, "done", cfg.Action)
	case c.HandedOn():
		a.leave(c, "not_agent", "not from this call: the call was handed on")
	case ext == "":
		a.leave(c, "not_agent", "not from an extension")
	case a.r.AgentLogin == nil || !a.r.AgentLogin(ext, cfg.QueueID, in, a.ref.ID, c.ID):
		a.leave(c, "not_agent", "no agent there")
	default:
		a.leave(c, "done", cfg.Action)
	}
}

// waiting tells the runtime's Waiting that the call waits for the caller.
func (a *app) waiting(c *engine.Call) {
	if a.r.Waiting != nil && a.node != nil {
		a.r.Waiting(c.ID, a.node.ID, a.node.Type)
	}
}

// heardResult is how long a recording has sound, or why it could not be
// read.
type heardResult struct {
	heard time.Duration
	err   error
	// lost is why the recording part did not keep the message, which saving
	// hands over.
	lost   error
	saving *saving
}

// heardIn reads a finished recording from Asterisk and measures how long
// it is louder than quiet dBFS (audio.Heard).
//
// After a hang-up the recording was just stopped and Asterisk may still be
// closing the file: a file that does not read yet is fetched again, for up
// to two seconds.
func (a *app) heardIn(ctx context.Context, c *engine.Call, name string, d time.Duration, quiet float64) heardResult {
	var last error
	for try := 0; try < 6; try++ {
		if try > 0 {
			select {
			case <-ctx.Done():
				return heardResult{err: ctx.Err()}
			case <-time.After(400 * time.Millisecond):
			}
		}
		var buf bytes.Buffer
		err := c.Do("read recording", func(_ context.Context, p asterisk.Port) error {
			rec, ok := a.r.storedRecordings(p)
			if !ok {
				return errors.New("the port hands over no recordings")
			}
			return rec.StoredRecording(ctx, name, &buf)
		})
		if err != nil {
			return heardResult{err: err}
		}
		sig, err := audio.Read(buf.Bytes(), d+time.Minute)
		if err == nil {
			return heardResult{heard: audio.Heard(sig, quiet)}
		}
		last = err
	}
	return heardResult{err: last}
}

// needsCaller reports whether a step talks to the caller, sends them on
// or places a call, so it cannot run once they hung up.
func needsCaller(n *CompiledNode) bool {
	switch n.Config.(type) {
	case *PlayConfig, *MenuConfig, *InputConfig, *RecordConfig, *SpeechInputConfig, *DisconnectConfig, *TransferConfig, *DiscordConfig,
		*MakeCallConfig, *SubFlowConfig, *GoBackConfig, *RecordCallConfig:
		return true
	}
	return false
}
