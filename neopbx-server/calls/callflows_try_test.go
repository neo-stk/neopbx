//go:build calls

package calls_test

// The try-out does what a real call does (#1022): every case runs a flow
// twice with the same input, once in the try-out (callflows.Debugger) and
// once as a real call through Asterisk with the phone farm, and compares
// the steps the call passed, how the flow ended and the mails it sent.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/callflows"
	"github.com/neodeskapp/neopbx/neopbx-server/callflows/expr"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

type tryHours string

func (h tryHours) HoursState(context.Context, string, time.Time) (engine.HoursState, error) {
	return engine.HoursState(h), nil
}

type tryMailer struct {
	mu   sync.Mutex
	sent []string
}

func (m *tryMailer) Send(_ context.Context, to, subject, _ string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent = append(m.sent, to+" "+subject)
	return nil
}

func tryCfg(v any) json.RawMessage { b, _ := json.Marshal(v); return b }

var tryTones = map[string]float64{
	"ivr.welcome": phonefarm.Tones[6], "ivr.option_sales": phonefarm.Tones[6], "ivr.option_support": phonefarm.Tones[6],
	"general.goodbye": phonefarm.Tones[4], "hours.closed": phonefarm.Tones[5], "flow.record_after_tone": phonefarm.Tones[7],
	"hours.holiday": phonefarm.Tones[5], "hours.call_again": phonefarm.Tones[5],
}

// tryTemplate is a ready flow with its empty choices filled in.
func tryTemplate(t *testing.T, id string, fill func(d *callflows.Document)) callflows.Document {
	t.Helper()
	for _, tp := range callflows.Templates() {
		if tp.ID == id {
			d := tp.Document
			d.Nodes = append([]callflows.Node(nil), d.Nodes...)
			if fill != nil {
				fill(&d)
			}
			return d
		}
	}
	t.Fatalf("no template %s", id)
	return callflows.Document{}
}

func trySetNode(d *callflows.Document, id string, v any) {
	for i := range d.Nodes {
		if d.Nodes[i].ID == id {
			d.Nodes[i].Config = tryCfg(v)
		}
	}
}

var tryBob = &calling.Destination{Kind: calling.KindExtension, ID: "bob"}

type tryPress struct {
	hear  float64 // the tone to hear first; 0 hears nothing first
	after int     // seconds to wait after hearing it
	press string  // "" presses nothing
}

type tryCase struct {
	name    string
	doc     func(t *testing.T) callflows.Document
	hours   string // the state the office hours answer, real and in the try (asked, not scripted)
	inputs  []string
	real    []tryPress
	hangUp  float64 // hang up after hearing this tone (0: wait for the flow to end)
	talk    int     // seconds to stay on after hearing hangUp
	waitEnd bool
	// everyRun cases run on pull requests too; the others on the nightly
	// run, on main and locally (tryOnlySome)
	everyRun bool
}

func tryCases() []tryCase {
	menu := func(t *testing.T) callflows.Document {
		return tryTemplate(t, "menu", func(d *callflows.Document) {
			trySetNode(d, "sales", callflows.TransferConfig{Target: "number", Number: "202"})
			trySetNode(d, "support", callflows.TransferConfig{Target: "number", Number: "201"})
		})
	}
	split := func(t *testing.T) callflows.Document {
		d := menu(t)
		d.Nodes = append(d.Nodes, callflows.Node{ID: "bye_invalid", Type: callflows.TypeDisconnect,
			Config: tryCfg(callflows.DisconnectConfig{Prompts: []callflows.Item{{Prompt: "general.goodbye"}}})})
		var edges []callflows.Edge
		for _, e := range d.Edges {
			if e.From == "menu" && e.Port == "invalid" {
				e.To = "bye_invalid"
			}
			edges = append(edges, e)
		}
		d.Edges = edges
		return d
	}
	holiday := func(t *testing.T) callflows.Document {
		return tryTemplate(t, "holiday", func(d *callflows.Document) {
			trySetNode(d, "hours", callflows.OfficeHoursConfig{ScheduleID: "7"})
			trySetNode(d, "team", callflows.TransferConfig{Target: "destination", Destination: tryBob})
		})
	}
	closed := func(t *testing.T) callflows.Document {
		return tryTemplate(t, "closed_hours", func(d *callflows.Document) {
			trySetNode(d, "hours", callflows.OfficeHoursConfig{ScheduleID: "7"})
			trySetNode(d, "team", callflows.TransferConfig{Target: "destination", Destination: tryBob})
			trySetNode(d, "mail", callflows.EmailConfig{To: "office@fernhill.example",
				Subject: "Message from {{caller.number}}", Body: "{{caller.number}} left a message"})
		})
	}
	nobeep := func(t *testing.T) callflows.Document {
		d := closed(t)
		trySetNode(&d, "record", callflows.RecordConfig{Prompts: []callflows.Item{{Prompt: "flow.record_after_tone"}},
			Variable: "message", MaxSeconds: 120, SilenceSeconds: 5, Beep: false, StopKey: "#"})
		return d
	}
	failing := func(t *testing.T) callflows.Document {
		return callflows.Document{Format: callflows.Format, Version: callflows.FormatVersion, Fallback: tryBob,
			Nodes: []callflows.Node{
				{ID: "start", Type: callflows.TypeStart, Config: tryCfg(callflows.StartConfig{})},
				{ID: "nowhere", Type: callflows.TypeTransfer, Config: tryCfg(callflows.TransferConfig{Target: "number", Number: "{{caller.name}}9x"})},
			},
			Edges: []callflows.Edge{{From: "start", Port: "next", To: "nowhere"}}}
	}
	waited := func(t *testing.T) callflows.Document {
		return callflows.Document{Format: callflows.Format, Version: callflows.FormatVersion,
			Nodes: []callflows.Node{
				{ID: "start", Type: callflows.TypeStart, Config: tryCfg(callflows.StartConfig{})},
				{ID: "hello", Type: callflows.TypePlay, Config: tryCfg(callflows.PlayConfig{Prompts: []callflows.Item{{Prompt: "ivr.welcome"}}})},
				{ID: "long", Type: callflows.TypeCondition, Config: tryCfg(callflows.ConditionConfig{Branches: []callflows.Branch{
					{ID: "yes", When: "call.seconds >= 3"}}})},
				{ID: "bob", Type: callflows.TypeTransfer, Config: tryCfg(callflows.TransferConfig{Target: "destination", Destination: tryBob})},
				{ID: "bye", Type: callflows.TypeDisconnect, Config: tryCfg(callflows.DisconnectConfig{Prompts: []callflows.Item{{Prompt: "general.goodbye"}}})},
			},
			Edges: []callflows.Edge{{From: "start", Port: "next", To: "hello"}, {From: "hello", Port: "next", To: "long"},
				{From: "long", Port: "yes", To: "bob"}, {From: "long", Port: "else", To: "bye"}}}
	}
	// An input of 4 to 6 digits ended by # or three seconds without a key,
	// asked three times
	digits := func(t *testing.T) callflows.Document {
		return callflows.Document{Format: callflows.Format, Version: callflows.FormatVersion,
			Variables: []callflows.Variable{{Name: "pin", Type: "string"}},
			Nodes: []callflows.Node{
				{ID: "start", Type: callflows.TypeStart, Config: tryCfg(callflows.StartConfig{})},
				{ID: "ask", Type: callflows.TypeInput, Config: tryCfg(callflows.InputConfig{Prompts: []callflows.Item{{Prompt: "ivr.welcome"}},
					Variable: "pin", MinDigits: 4, MaxDigits: 6, StopKey: "#", TimeoutSeconds: 5, DigitTimeoutSeconds: 3, Repeats: 2})},
				{ID: "ok", Type: callflows.TypeTransfer, Config: tryCfg(callflows.TransferConfig{Target: "number", Number: "202"})},
				{ID: "bad", Type: callflows.TypeDisconnect, Config: tryCfg(callflows.DisconnectConfig{Prompts: []callflows.Item{{Prompt: "general.goodbye"}}})},
				{ID: "none", Type: callflows.TypeDisconnect, Config: tryCfg(callflows.DisconnectConfig{Prompts: []callflows.Item{{Prompt: "hours.closed"}}})},
			},
			Edges: []callflows.Edge{{From: "start", Port: "next", To: "ask"}, {From: "ask", Port: "valid", To: "ok"},
				{From: "ask", Port: "invalid", To: "bad"}, {From: "ask", Port: "timeout", To: "none"}}}
	}
	menuTone := phonefarm.Tones[6]
	return []tryCase{
		// The re-check's cases of input (#941)
		{name: "menu no key, then 1", everyRun: true, doc: menu, inputs: []string{"", "1"},
			real: []tryPress{{hear: menuTone, press: ""}, {hear: menuTone, press: "1"}}},
		{name: "menu no key at all", doc: menu},
		{name: "menu a wrong key, then 2", everyRun: true, doc: split, inputs: []string{"9", "2"},
			real: []tryPress{{hear: menuTone, press: "9"}, {hear: menuTone, press: "2"}}},
		{name: "digits ended by # during the prompt", doc: digits, inputs: []string{"1234#"},
			real: []tryPress{{hear: menuTone, press: "1234#"}}},
		{name: "digits ended by # after the prompt", doc: digits, inputs: []string{"1234#"},
			real: []tryPress{{hear: menuTone, after: 5, press: "1234#"}}},
		{name: "digits ended by the time-out", everyRun: true, doc: digits, inputs: []string{"1234"},
			real: []tryPress{{hear: menuTone, after: 5, press: "1234"}}},
		{name: "too few digits", everyRun: true, doc: digits, inputs: []string{"12#"},
			real: []tryPress{{hear: menuTone, after: 5, press: "12#"}}, waitEnd: true},
		{name: "no digits", doc: digits, waitEnd: true},
		{name: "no digits, then digits", doc: digits, inputs: []string{"", "1234#"},
			real: []tryPress{{hear: menuTone, press: ""}, {hear: menuTone, after: 5, press: "1234#"}}},
		{name: "menu key 1", doc: menu, inputs: []string{"1"}, real: []tryPress{{hear: menuTone, press: "1"}}},
		{name: "menu key 2", doc: menu, inputs: []string{"2"}, real: []tryPress{{hear: menuTone, press: "2"}}},
		{name: "menu no input", doc: menu, inputs: []string{""}, real: []tryPress{{hear: menuTone, press: ""}}},
		{name: "menu wrong key three times", doc: split, inputs: []string{"9", "9", "9"},
			real: []tryPress{{hear: menuTone, press: "9"}, {hear: menuTone, press: "9"}, {hear: menuTone, press: "9"}}},
		{name: "menu wrong key three times on one line", doc: split, inputs: []string{"999"},
			real: []tryPress{{hear: menuTone, press: "9"}, {hear: menuTone, press: "9"}, {hear: menuTone, press: "9"}}},
		{name: "holiday open", doc: holiday, hours: "open"},
		{name: "holiday closed", everyRun: true, doc: holiday, hours: "closed"},
		{name: "holiday on a holiday", doc: holiday, hours: "holiday"},
		{name: "holiday on a break", doc: holiday, hours: "break"},
		{name: "closed hours open", doc: closed, hours: "open"},
		{name: "a step fails", everyRun: true, doc: failing},
		{name: "closed hours closed, caller speaks 8 seconds and hangs up", everyRun: true, doc: closed, hours: "closed",
			hangUp: phonefarm.Tones[7], talk: 6},
		{name: "closed hours without beep, caller speaks 8 seconds and hangs up", doc: nobeep, hours: "closed",
			hangUp: phonefarm.Tones[7], talk: 6},
		{name: "closed hours closed, caller speaks and presses hash", doc: closed, hours: "closed",
			// The prompt lasts four seconds; the caller speaks two and presses #
			inputs: []string{"#"}, real: []tryPress{{hear: phonefarm.Tones[7], after: 6, press: "#"}}, waitEnd: true},
		// The prompt lasts four seconds on both: call.seconds is past three
		{name: "call.seconds after a prompt", everyRun: true, doc: waited},
	}
}

func TestTheTryOutTakesTheWayARealCallTakes(t *testing.T) {
	quick := tryOnlySome()
	for _, tc := range tryCases() {
		if quick && !tc.everyRun {
			continue
		}
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			d := tc.doc(t)
			prog, fs := callflows.Check(d, callflows.Env{})
			if callflows.HasErrors(fs) {
				t.Fatalf("the flow has problems: %+v", fs)
			}
			flow := callflows.Flow{ID: 1, Number: "700", DepartmentID: 1, PublishedVersion: 1}

			// The try, as the server runs it: office hours asked, not scripted
			// The prompts play as long as on the call: the tone files last
			// four seconds
			dbg := &callflows.Debugger{Speaker: callflows.ToneSpeaker{Dir: flowToneDir, Tones: tryTones},
				Length: func(string) time.Duration { return 4 * time.Second }, Hours: func(context.Context, string, time.Time) (engine.HoursState, error) {
					if tc.hours == "" {
						return engine.HoursOpen, nil
					}
					return engine.HoursState(tc.hours), nil
				}}
			run, err := dbg.Test(context.Background(), flow, prog, callflows.SecretSet{}, callflows.Script{Inputs: tc.inputs, CallerName: "outside", CallerNumber: "+49305557001", DID: carriersim.RegistrationDID(1)})
			if err != nil {
				t.Fatal(err)
			}
			tried := strings.Join(run.Path, ",")

			// The real call
			mailer := &tryMailer{}
			var tmu sync.Mutex
			var realPath []string
			realResult := ""
			rt := &callflows.Runtime{Flows: flowStore{1: {Flow: flow, Program: prog}},
				Speaker: callflows.ToneSpeaker{Dir: flowToneDir, Tones: tryTones}, Mailer: mailer, Outbox: testFlowOutbox{},
				Trace: func(_ string, ev callflows.TraceEvent) {
					tmu.Lock()
					defer tmu.Unlock()
					if ev.Event == "entered" {
						realPath = append(realPath, ev.NodeID)
					}
				},
				Finished: func(_ string, result string, _ map[string]expr.Value) {
					tmu.Lock()
					defer tmu.Unlock()
					realResult = result
				}}
			pbx := startRuntime(t, rt, tc.hours)
			ctx := pbx.Context()
			outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
			must(t, err)
			out, err := outside.Dial(ctx, carriersim.RegistrationDID(1))
			must(t, err)
			must(t, out.WaitAnswered(ctx))
			for _, p := range tc.real {
				if p.hear != 0 {
					must(t, out.Hears(ctx, p.hear))
				}
				time.Sleep(time.Duration(p.after) * time.Second)
				if p.press != "" {
					must(t, out.SendDTMF(ctx, p.press))
				}
			}
			if tc.hangUp != 0 {
				must(t, out.Hears(ctx, tc.hangUp))
				time.Sleep(time.Duration(tc.talk) * time.Second)
				must(t, out.Hangup(ctx))
			}
			wctx, wcancel := context.WithTimeout(context.Background(), 80*time.Second)
			defer wcancel()
			rec, err := pbx.WaitRecord(wctx, "c1", func(r engine.CallRecord) bool {
				if tc.waitEnd {
					return r.Ended()
				}
				for _, s := range r.Segments {
					if (s.Kind == callflows.SegmentCallFlow && s.Result != "") || s.Kind == "ring" {
						return true
					}
				}
				return r.Ended()
			})
			must(t, err)
			_ = out.Hangup(ctx)
			rec, err = pbx.WaitEnded(wctx, "c1")
			must(t, err)
			_ = rec
			rt.Wait()
			tmu.Lock()
			real := strings.Join(realPath, ",")
			res := realResult
			tmu.Unlock()
			t.Logf("TRY  result=%s path=%s mails=%v", run.Result, tried, run.Mails)
			t.Logf("REAL result=%s path=%s mails=%v", res, real, mailer.sent)
			if real != tried {
				t.Errorf("DIFFERENT PATH: try %q, real %q", tried, real)
			}
			if res != run.Result {
				t.Errorf("DIFFERENT RESULT: try %q, real %q", run.Result, res)
			}
			if len(mailer.sent) != len(run.Mails) {
				t.Errorf("DIFFERENT MAILS: try %v, real %v", run.Mails, mailer.sent)
			}
		})
	}
}

// startRuntime is startFlowWith with a runtime of the test's own and the
// office hours answering a fixed state.
func startRuntime(t *testing.T, rt *callflows.Runtime, hours string) *calls.PBX {
	t.Helper()
	s := outsideSetup(func(r *engine.Routing) {
		d := r.DIDs[carriersim.RegistrationDID(1)]
		d.Destination = engine.Ref{Kind: callflows.Kind, ID: "1"}
		r.DIDs[d.Number] = d
		if hours != "" {
			r.Hours = tryHours(hours)
		}
	})
	return startWith(t, s, rt)
}

func startWith(t *testing.T, s calls.Setup, rt *callflows.Runtime) *calls.PBX {
	t.Helper()
	s.Engine = func(p *calls.PBX, cfg *engine.Config) {
		dests := engine.NewDestinations(20 * time.Second)
		dests.Register(callflows.Kind, rt)
		cfg.Destinations = dests
	}
	pbx := calls.Start(t, s)
	t.Cleanup(rt.Wait)
	speaker := rt.Speaker.(callflows.ToneSpeaker)
	files := map[string][]byte{}
	for _, hz := range speaker.Frequencies() {
		files[fmt.Sprintf("neopbx/flow-test/%d.wav", int(hz))] = sandbox.ToneWAV([]float64{hz}, 4*time.Second)
	}
	if err := pbx.Asterisk.Put(pbx.Context(), sandbox.Upload{Dir: "/var/lib", Files: files}); err != nil {
		t.Fatal(err)
	}
	pbx.WaitRegistered()
	return pbx
}

// tryOnlySome reports whether the comparison runs only a case of each
// kind: on a pull request's CI run (GitHub sets GITHUB_EVENT_NAME), where
// each case's own phone system would push the call tests past their time
// limit. The nightly run, main and a local run take every case.
func tryOnlySome() bool { return os.Getenv("GITHUB_EVENT_NAME") == "pull_request" }
