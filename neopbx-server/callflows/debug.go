package callflows

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"regexp"
	"slices"
	"strconv"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/callflows/expr"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// Script is what the caller does in a test run, and what the outside
// world answers. The debugger runs the flow against the fake Asterisk on
// a clock of its own, so a whole call takes milliseconds.
type Script struct {
	// CallerNumber and CallerName are who calls; the number in E.164.
	CallerNumber string `json:"caller_number"`
	CallerName   string `json:"caller_name"`
	// DID is the number dialled, in E.164; "" for a call from inside.
	DID string `json:"did"`
	// StartAt is when the call starts; "" is now.
	StartAt string `json:"start_at"`
	// Inputs are the keys the caller presses, one entry each time the flow
	// waits for keys (a menu, an input, a recording); "" presses nothing.
	Inputs []string `json:"inputs"`
	// Responses answer the flow's HTTP requests, by node, in order.
	Responses []ScriptResponse `json:"responses"`
	// LiveRequests sends the requests for real instead, through the guard.
	LiveRequests bool `json:"live_requests"`
	// Lookups answer the lookups, by node.
	Lookups []ScriptLookup `json:"lookups"`
	// Hours is the state of office hours by schedule id; a schedule not
	// listed takes its own state at StartAt (Debugger.Hours).
	Hours map[string]string `json:"hours"`
	// Speech is what the speech recogniser hears; "" hears nothing.
	Speech string `json:"speech"`
	// ExtensionStates answer the extension status component, by id.
	ExtensionStates map[string]string `json:"extension_states"`
	// Queues answer the queue check, by queue id; a queue not listed has
	// nobody logged in.
	Queues map[string]ScriptQueue `json:"queues"`
	// Discord says how the caller's time in a Discord channel ended, by
	// node, in order; the last one holds for every further visit, and a
	// node not listed ended with people in the channel.
	Discord []ScriptDiscord `json:"discord"`
	// MaxSeconds is how long the run may last on its clock; 0 is 600.
	MaxSeconds int `json:"max_seconds"`
	// Recordings say what the caller does at each recording, in the order the
	// flow records: ScriptSpeak, or ScriptSilent, which takes "if nothing was
	// recorded".
	Recordings []string `json:"recordings"`
	// SilentCaller is what the caller does at the recordings past those, for
	// scripts from before Recordings: false speaks.
	SilentCaller bool `json:"silent_caller"`
}

// What a script's caller does at a recording.
const (
	ScriptSpeak  = "speak"
	ScriptSilent = "silent"
)

// silentAt reports whether the caller says nothing at the nth recording, from 0.
func (s *Script) silentAt(n int) bool {
	if n < len(s.Recordings) {
		return s.Recordings[n] == ScriptSilent
	}
	return s.SilentCaller
}

// ScriptQueue is how a queue looks in a test run.
type ScriptQueue struct {
	Free           int `json:"free"`
	LoggedIn       int `json:"logged_in"`
	Waiting        int `json:"waiting"`
	LongestSeconds int `json:"longest_seconds"`
}

// ScriptDiscord is how a caller's time in a Discord channel ended in a test
// run.
type ScriptDiscord struct {
	NodeID string `json:"node_id"`
	End    string `json:"end"`
}

// ScriptResponse is one scripted answer to an HTTP request.
type ScriptResponse struct {
	NodeID string `json:"node_id"`
	Status int    `json:"status"`
	Body   string `json:"body"`
	// Fail makes the request fail without an answer (a timeout).
	Fail bool `json:"fail"`
}

// ScriptLookup is one scripted answer to a lookup.
type ScriptLookup struct {
	NodeID  string `json:"node_id"`
	Found   bool   `json:"found"`
	Name    string `json:"name"`
	Company string `json:"company"`
}

// Run is the result of a test run.
type Run struct {
	// Result is how the flow ended: transfer, disconnect, error, limit,
	// left (the caller hung up after the last input), or running (the
	// run's time ran out).
	Result string `json:"result"`
	// Path lists the nodes in the order the call passed them.
	Path   []string     `json:"path"`
	Events []TraceEvent `json:"events"`
	// Variables are the flow's variables at the end.
	Variables map[string]expr.Value `json:"variables"`
	// InputsUsed counts the inputs of the script the flow took.
	InputsUsed int `json:"inputs_used"`
	// DurationMS is how long the call lasted on the run's clock.
	DurationMS int64 `json:"duration_ms"`
	// Mails lists the mails the flow would have sent (they are not sent).
	Mails []string `json:"mails"`
	// Messages lists the texts, team chat posts and webhook events the
	// flow would have sent (they are not sent).
	Messages []RunMessage `json:"messages"`
}

// RunMessage is a text, team chat post or webhook event of a run.
type RunMessage struct {
	// Kind is sms, chat or webhook.
	Kind string `json:"kind"`
	// To is the number a text goes to, "" for the others.
	To string `json:"to"`
	// Text is the message, or the webhook event's name.
	Text string `json:"text"`
}

var reE164Script = regexp.MustCompile(`^\+[1-9][0-9]{4,14}$`)

// Check checks a script.
func (s *Script) Check() error {
	if s.CallerNumber == "" {
		s.CallerNumber = "+493023125017"
	}
	if !reE164Script.MatchString(s.CallerNumber) || (s.DID != "" && !reE164Script.MatchString(s.DID)) ||
		utf8.RuneCountInString(s.CallerName) > 80 || len(s.Inputs) > 50 || len(s.Responses) > 50 || len(s.Lookups) > 50 ||
		s.MaxSeconds < 0 || s.MaxSeconds > 3600 || utf8.RuneCountInString(s.Speech) > 500 || len(s.Hours) > 50 || len(s.ExtensionStates) > 50 ||
		len(s.Queues) > 50 || len(s.Recordings) > 50 ||
		slices.ContainsFunc(s.Recordings, func(r string) bool { return r != ScriptSpeak && r != ScriptSilent }) {
		return ErrScriptInvalid
	}
	for _, q := range s.Queues {
		if q.Free < 0 || q.LoggedIn < q.Free || q.Waiting < 0 || q.LongestSeconds < 0 || q.LoggedIn > 10000 || q.Waiting > 10000 ||
			q.LongestSeconds > 86400 {
			return ErrScriptInvalid
		}
	}
	for _, in := range s.Inputs {
		if len(in) > 30 {
			return ErrScriptInvalid
		}
		for _, r := range in {
			if (r < '0' || r > '9') && r != '*' && r != '#' {
				return ErrScriptInvalid
			}
		}
	}
	for _, r := range s.Responses {
		if r.Status < 0 || r.Status > 599 || len(r.Body) > 1<<20 {
			return ErrScriptInvalid
		}
	}
	discord, _ := ComponentByType(TypeDiscord)
	if len(s.Discord) > 50 {
		return ErrScriptInvalid
	}
	for _, d := range s.Discord {
		if !slices.Contains(PortsOf(discord, nil), d.End) {
			return ErrScriptInvalid
		}
	}
	for _, st := range s.Hours {
		switch engine.HoursState(st) {
		case engine.HoursOpen, engine.HoursClosed, engine.HoursBreak, engine.HoursHoliday:
		default:
			return ErrScriptInvalid
		}
	}
	if s.StartAt != "" {
		if _, err := time.Parse(time.RFC3339, s.StartAt); err != nil {
			return ErrScriptInvalid
		}
	}
	return nil
}

// Debugger runs flows in test runs.
type Debugger struct {
	// Requests sends the requests of a run with LiveRequests.
	Requests Requester
	// Hours answers the state of office hours the script does not name,
	// at the run's time; nil counts them as open.
	Hours func(ctx context.Context, id string, at time.Time) (engine.HoursState, error)
	// Kinds are the destination kinds a run ends at; nil is a fixed list.
	Kinds []string
	// Flows gives the published versions of the flows a run's sub-flow
	// steps run; nil makes them take "error".
	Flows Flows
	// Speaker says the prompts as calls hear them; nil names each prompt
	// and plays it for two seconds.
	Speaker Speaker
	// Length says how long a media reference plays, as on a real call (a
	// sound pack's lengths), so call.seconds and time-outs come out as
	// on a call; nil or zero plays two seconds.
	Length func(media string) time.Duration
	// Guard gives the limits of outside calls, for the countries a number from
	// the caller may go to; nil names none.
	Guard func() engine.CallGuard
}

// debugKinds are the destination kinds a test run ends at: the run
// shows where the call would go.
var debugKinds = []string{"extension", "ring_group", "paging_group", "intercom", "ivr_menu", "queue", "external_number",
	"my_mobile", "voicemail", "fax", "park", "conference", "schedule_override", "busy"}

type stopApp struct{}

func (stopApp) Name() string { return "test_end" }
func (stopApp) Enter(c *engine.Call) {
	c.End(engine.OutcomeAnswered, engine.EndedBySystem, asterisk.CauseNormal)
}
func (stopApp) Event(*engine.Call, *engine.Leg, asterisk.Event) {}
func (stopApp) Timer(*engine.Call, string)                      {}
func (stopApp) Leave(*engine.Call)                              {}

type flowOnly struct {
	rt *Runtime
	id string
}

func (f flowOnly) Resolve(c *engine.Call, ref engine.Ref) (engine.Application, error) {
	if ref.ID == f.id {
		return f.rt.Resolve(c, ref)
	}
	return stopApp{}, nil
}

type namedSpeaker struct{}

func (namedSpeaker) Media(_ []string, items []SayItem, _ time.Time) ([]string, error) {
	out := make([]string, 0, len(items))
	for _, it := range items {
		if it.Media != "" {
			out = append(out, it.Media)
		} else {
			out = append(out, "sound:prompt/"+it.Prompt)
		}
	}
	return out, nil
}

type scriptRequests struct {
	mu        sync.Mutex
	responses []ScriptResponse
	live      Requester
}

func (s *scriptRequests) Do(ctx context.Context, req Request) Response {
	if s.live != nil {
		return s.live.Do(ctx, req)
	}
	node := NodeOf(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, r := range s.responses {
		if r.NodeID == node {
			s.responses = append(s.responses[:i:i], s.responses[i+1:]...)
			if r.Fail {
				return Response{Err: errors.New("no answer")}
			}
			return Response{Status: r.Status, Body: []byte(r.Body)}
		}
	}
	return Response{Err: errors.New("no scripted answer")}
}

type scriptLookups struct {
	mu   sync.Mutex
	list []ScriptLookup
	node func() string
}

func (s *scriptLookups) Lookup(_ context.Context, _ int64, _ string) (LookupResult, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	node := s.node()
	for i, l := range s.list {
		if l.NodeID == node {
			s.list = append(s.list[:i:i], s.list[i+1:]...)
			return LookupResult{Name: l.Name, Company: l.Company}, l.Found, nil
		}
	}
	return LookupResult{}, false, nil
}

// scriptDiscord answers the Discord steps of a run. It is asked in the
// engine's loop only.
func scriptDiscord(list []ScriptDiscord) func(nodeID string) engine.DiscordEnd {
	list = slices.Clone(list)
	return func(node string) engine.DiscordEnd {
		end := engine.DiscordEnded
		for i, d := range list {
			if d.NodeID != node {
				continue
			}
			end = engine.DiscordEnd(d.End)
			if slices.ContainsFunc(list[i+1:], func(x ScriptDiscord) bool { return x.NodeID == node }) {
				list = slices.Delete(list, i, i+1)
			}
			break
		}
		return end
	}
}

type scriptMailer struct {
	mu   sync.Mutex
	sent []string
}

func (m *scriptMailer) Send(_ context.Context, x Mail) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent = append(m.sent, x.To+": "+x.Subject)
	return nil
}

type scriptMessages struct {
	mu   sync.Mutex
	sent []RunMessage
}

func (*scriptMessages) Admit(context.Context, OutMessage) (string, error) { return "", nil }

func (m *scriptMessages) add(r RunMessage) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent = append(m.sent, r)
}

func (m *scriptMessages) Text(_ context.Context, t Text) error {
	m.add(RunMessage{Kind: "sms", To: t.To, Text: t.Body})
	return nil
}

func (m *scriptMessages) Post(_ context.Context, _ int64, _, body string) error {
	m.add(RunMessage{Kind: "chat", Text: body})
	return nil
}

func (m *scriptMessages) Emit(_ context.Context, ev FlowEvent) {
	m.add(RunMessage{Kind: "webhook", Text: ev.Name})
}

type scriptSpeech struct{ heard string }

func (s scriptSpeech) Synthesize(_ context.Context, language, _ string) (string, error) {
	return "sound:speech/" + language, nil
}
func (s scriptSpeech) Recognize(context.Context, string, string) (string, error) { return s.heard, nil }

// scriptHours is the state of office hours in a run: the script's, else
// the schedule's own at the run's time, else open.
type scriptHours struct {
	states map[string]string
	real   func(ctx context.Context, id string, at time.Time) (engine.HoursState, error)
}

func (h scriptHours) HoursState(ctx context.Context, id string, at time.Time) (engine.HoursState, error) {
	if st, ok := h.states[id]; ok {
		return engine.HoursState(st), nil
	}
	if h.real != nil {
		if st, err := h.real(ctx, id, at); err == nil {
			return st, nil
		}
	}
	return engine.HoursOpen, nil
}

type debugDirectory struct {
	*engine.MemoryDirectory
	number string
	id     string
}

func (d debugDirectory) ResolveNumber(ctx context.Context, number string) (engine.Destination, error) {
	if number == d.number {
		return engine.Destination{Kind: Kind, ID: d.id, Number: number}, nil
	}
	// Every other internal number is "somewhere else": the run ends there.
	if len(number) >= 2 && len(number) <= 8 && number[0] != '0' && number[0] != '+' {
		return engine.Destination{Kind: "extension", ID: "number:" + number, Number: number}, nil
	}
	return d.MemoryDirectory.ResolveNumber(ctx, number)
}

// SecretSet is a flow's secrets in the clear and the one host each may go
// to (#587).
type SecretSet struct {
	Values map[string]string
	Hosts  map[string]string
}

// Test runs a flow against the fake Asterisk with the script's caller and
// answers, and returns the trace. Nothing reaches a phone, a provider or a
// mail server; HTTP requests go out only with LiveRequests, and a secret
// only to its host.
func (dbg *Debugger) Test(ctx context.Context, flow Flow, prog *Program, secrets SecretSet, s Script) (Run, error) {
	if err := s.Check(); err != nil {
		return Run{}, err
	}
	start := time.Now().UTC().Truncate(time.Second)
	if s.StartAt != "" {
		start, _ = time.Parse(time.RFC3339, s.StartAt)
	}
	clk := clock.NewManual(start)
	ast := fake.New(clk, fake.Options{MediaLength: 2 * time.Second, MediaLengthOf: dbg.Length})
	id := strconv.FormatInt(flow.ID, 10)
	if flow.ID == 0 {
		id = "1"
	}
	reqs := &scriptRequests{responses: append([]ScriptResponse(nil), s.Responses...)}
	if s.LiveRequests {
		reqs.live = dbg.Requests
	}
	var mu sync.Mutex
	var events []TraceEvent
	var finalResult string
	var finalVars map[string]expr.Value
	current := ""
	// waits are the times the call waited for the caller, by node type
	var waits []string
	mailer := &scriptMailer{}
	messages := &scriptMessages{}
	running := &Running{Flow: flow, Program: prog, Secrets: secrets.Values, Hosts: secrets.Hosts}
	running.Flow.ID, _ = strconv.ParseInt(id, 10, 64)
	if running.Flow.PublishedVersion == 0 {
		running.Flow.PublishedVersion = 1
	}
	// Every lookup provider answers from the script, by node
	scripted := &scriptLookups{list: append([]ScriptLookup(nil), s.Lookups...),
		node: func() string { mu.Lock(); defer mu.Unlock(); return current }}
	rt := &Runtime{
		Flows:    staticFlows{id: running.Flow.ID, run: running, others: dbg.Flows},
		Speaker:  speakerOr(dbg.Speaker),
		Requests: reqs,
		Lookups:  map[string]LookupProvider{"phonebook": scripted, ProvidersName: scripted},
		Mailer:   mailer,
		Messages: messages,
		Outbox:   messages,
		ExtensionState: func(x string) string {
			if st, ok := s.ExtensionStates[x]; ok {
				return st
			}
			return "idle"
		},
		QueueState: func(_ context.Context, id string) (QueueState, error) {
			q := s.Queues[id]
			return QueueState{Free: q.Free, LoggedIn: q.LoggedIn, Waiting: q.Waiting,
				Longest: time.Duration(q.LongestSeconds) * time.Second}, nil
		},
		DryCalls: true,
		Guard:    dbg.Guard,
		Discord:  scriptDiscord(s.Discord),
		Finished: func(_, result string, vars map[string]expr.Value) {
			mu.Lock()
			finalResult, finalVars = result, vars
			mu.Unlock()
		},
		Trace: func(_ string, ev TraceEvent) {
			mu.Lock()
			events = append(events, ev)
			if ev.Event == "entered" {
				current = ev.NodeID
			}
			mu.Unlock()
		},
		Waiting: func(_, _, kind string) {
			mu.Lock()
			waits = append(waits, kind)
			mu.Unlock()
		},
	}
	if s.Speech != "" {
		rt.Speech = scriptSpeech{heard: s.Speech}
	}
	dests := engine.NewDestinations(30 * time.Second)
	kinds := dbg.Kinds
	if kinds == nil {
		kinds = debugKinds
	}
	for _, k := range kinds {
		dests.Register(engine.DestinationKind(k), engine.ResolverFunc(func(*engine.Call, engine.Ref) (engine.Application, error) {
			return stopApp{}, nil
		}))
	}
	dests.Register(Kind, flowOnly{rt: rt, id: id})
	plan, err := numbering.Get("DE")
	if err != nil {
		return Run{}, err
	}
	did := s.DID
	if did == "" {
		did = "+493023125999"
	}
	routing := &engine.Routing{Plan: plan, AreaCode: "30", Hours: scriptHours{states: s.Hours, real: dbg.Hours},
		Trunks: map[string]engine.Trunk{"test": {ID: "test", Name: "Test", Enabled: true, Inbound: true, Outbound: true,
			InboundFormat: numbering.FormatE164, InboundSource: "request_uri"}},
		DIDs: map[string]engine.DID{did: {Number: did, TrunkID: "test", DepartmentID: strconv.FormatInt(flow.DepartmentID, 10),
			Destination: engine.Ref{Kind: Kind, ID: id}}},
	}
	journal := engine.NewMemoryJournal()
	n := 0
	eng, err := engine.New(engine.Config{
		Asterisk: ast, Directory: debugDirectory{MemoryDirectory: engine.NewMemoryDirectory(), number: flow.Number, id: id},
		Journal: journal, Clock: clk, Routing: engine.StaticRouting{R: routing}, Destinations: dests,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		NewID:  func() string { n++; return fmt.Sprintf("t%d", n) },
	})
	if err != nil {
		return Run{}, err
	}
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { _ = eng.Run(runCtx); close(done) }()
	defer func() { rt.Wait(); cancel(); <-done }()
	caller := ast.AddPhone("trk-test", asterisk.Party{}, fake.Behaviour{})
	name := s.CallerName
	caller.CallIn(did, asterisk.Party{Number: s.CallerNumber, Name: name}, nil)

	settle := func() error {
		for range 3 {
			sctx, scancel := context.WithTimeout(ctx, 5*time.Second)
			err := eng.Sync(sctx)
			scancel()
			if err != nil {
				return err
			}
			rt.Wait()
		}
		return nil
	}
	if err := settle(); err != nil {
		return Run{}, err
	}
	maxRun := time.Duration(s.MaxSeconds) * time.Second
	if maxRun == 0 {
		maxRun = 600 * time.Second
	}
	end := start.Add(maxRun)
	// The caller's keys: one line each time the flow waits for keys, as
	// on a real call. A menu takes the line's keys one per wait (it asks
	// again after a wrong key), an input the whole line; an empty line,
	// or none left, presses nothing, so the time-outs come. At a
	// recording a line is pressed after three seconds of speaking; with
	// no line left the caller speaks five seconds and hangs up, as most
	// callers end a message.
	used, served, recorded, queue := 0, 0, 0, ""
	nextWait := func() (string, bool) {
		mu.Lock()
		defer mu.Unlock()
		if served >= len(waits) {
			return "", false
		}
		served++
		return waits[served-1], true
	}
	press := func(keys string) error {
		clk.Set(clk.Now().Add(time.Second))
		caller.SendDTMF(keys)
		return settle()
	}
	deadline := time.Now().Add(10 * time.Second)
	for clk.Now().Before(end) && caller.Calls() > 0 {
		if time.Now().After(deadline) || ctx.Err() != nil {
			break
		}
		if kind, ok := nextWait(); ok {
			if kind == TypeRecord {
				ast.SilenceRecordings(s.silentAt(recorded))
				recorded++
			}
			if queue == "" && used < len(s.Inputs) {
				queue = s.Inputs[used]
				used++
			} else if queue == "" && kind == TypeRecord {
				// No line left at a recording: speak, then hang up
				clk.Set(clk.Now().Add(5 * time.Second))
				_ = settle()
				caller.HangUp()
				_ = settle()
				break
			}
			if queue == "" {
				continue
			}
			keys := queue
			switch kind {
			case TypeMenu:
				keys, queue = queue[:1], queue[1:]
			case TypeRecord:
				clk.Set(clk.Now().Add(2 * time.Second))
				queue = ""
			default:
				queue = ""
			}
			if err := press(keys); err != nil {
				return Run{}, err
			}
			continue
		}
		next, ok := clk.Next()
		if !ok || next.After(end) {
			break
		}
		clk.Set(next)
		if err := settle(); err != nil {
			return Run{}, err
		}
	}
	running2 := caller.Calls() > 0
	if running2 {
		caller.HangUp()
		_ = settle()
	}
	mu.Lock()
	defer mu.Unlock()
	run := Run{Result: "running", Events: append([]TraceEvent{}, events...), Variables: map[string]expr.Value{},
		InputsUsed: used, DurationMS: clk.Now().Sub(start).Milliseconds(), Mails: append([]string{}, mailer.sent...), Path: []string{}}
	messages.mu.Lock()
	run.Messages = append([]RunMessage{}, messages.sent...)
	messages.mu.Unlock()
	for _, ev := range events {
		if ev.Event == "entered" {
			run.Path = append(run.Path, ev.NodeID)
		}
	}
	if finalResult != "" {
		run.Result = finalResult
		if running2 || (finalResult == "left" && used >= len(s.Inputs)) {
			// The run stopped the call: the caller had nothing more to do.
			run.Result = "left"
		}
	}
	if running2 {
		run.Result = "running"
	}
	for k, v := range prog.Defaults {
		run.Variables[k] = v
	}
	for k, v := range finalVars {
		run.Variables[k] = v
	}
	_ = journal
	return run, nil
}

type staticFlows struct {
	id  int64
	run *Running
	// others are the published flows a sub-flow step runs.
	others Flows
}

func (s staticFlows) Running(ctx context.Context, id int64) (*Running, error) {
	if id == s.id {
		return s.run, nil
	}
	if s.others != nil {
		return s.others.Running(ctx, id)
	}
	return nil, ErrNotFound
}

// speakerOr is the try's speaker: the server's, so prompts play as long
// as on a call, and the prompt's name for what the server has no sound
// of, so the try still says what the caller would hear.
func speakerOr(sp Speaker) Speaker {
	if sp == nil {
		return namedSpeaker{}
	}
	return fallbackSpeaker{sp}
}

type fallbackSpeaker struct{ real Speaker }

func (f fallbackSpeaker) Media(languages []string, items []SayItem, now time.Time) ([]string, error) {
	media, err := f.real.Media(languages, items, now)
	if err != nil || len(media) == 0 {
		return namedSpeaker{}.Media(languages, items, now)
	}
	return media, nil
}
