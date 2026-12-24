//go:build calls

package calls_test

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/callflows"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/chat"
	"github.com/neodeskapp/neopbx/neopbx-server/chat/channel"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/fakeneodesk"
	"github.com/neodeskapp/neopbx/neopbx-server/ivr"
	"github.com/neodeskapp/neopbx/neopbx-server/lookup"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
	"github.com/neodeskapp/neopbx/neopbx-server/webhooks"
)

// A call flow through the real Asterisk: a caller from the simulator hears
// the menu, presses 1, hears the prompt for the order number, enters it,
// the flow asks a shop's API (an HTTP server in the test process, reached
// through the SSRF guard with its network allowed), a condition reads the
// answer, and the call goes to Bob, with the audio checked both ways.
// Each prompt plays as a sound file of one tone (callflows.ToneSpeaker).

var (
	flowMenuTone  = phonefarm.Tones[6] // ivr.welcome
	flowInputTone = phonefarm.Tones[5] // flow.enter_digits
	flowByeTone   = phonefarm.Tones[4] // general.goodbye
)

const flowToneDir = "/var/lib/neopbx/flow-test"

const flowDID = "+493023125100"
const flowCaller = "+493023125017"

func flowOutsideSetup(hours string) calls.Setup {
	return calls.Setup{
		Extensions: queueUsers(),
		Carrier: &carriersim.Options{ExtraRegistrationDID: flowDID,
			Phones: []carriersim.Phone{{User: "outside", Number: flowCaller}}},
		Routing: func(pbx *calls.PBX) *engine.Routing {
			routing := calls.SimRouting(pbx, nil)
			routing.DIDs[flowDID] = engine.DID{Number: flowDID, TrunkID: calls.TrunkRegistration, DepartmentID: "d1",
				Destination: engine.Ref{Kind: callflows.Kind, ID: "1"}}
			if hours != "" {
				routing.Hours = tryHours(hours)
			}
			return routing
		},
	}
}

type flowStore map[int64]*callflows.Running

func (f flowStore) Running(_ context.Context, id int64) (*callflows.Running, error) {
	r, ok := f[id]
	if !ok {
		return nil, callflows.ErrNotFound
	}
	return r, nil
}

// shop is the test's HTTP server: it knows order 4711 of Fernhill IT and
// wants the key in its header.
type shop struct {
	mu   sync.Mutex
	seen []string
	addr string
}

func startShop(t *testing.T) *shop {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &shop{addr: ln.Addr().String()}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.seen = append(s.seen, r.Method+" "+r.URL.Path+" "+r.Header.Get("X-Shop-Key"))
		s.mu.Unlock()
		if r.Header.Get("X-Shop-Key") != "shop-test-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/orders/4711" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"customer": map[string]any{"name": "Fernhill IT"}, "state": "packed"})
	}), ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return s
}

func (s *shop) requests() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.seen...)
}

func TestAFlowPlaysWhileWaitingForTheShop(t *testing.T) {
	t.Parallel()
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	shop := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		started <- struct{}{}
		select {
		case <-release:
			writer.WriteHeader(http.StatusOK)
		case <-request.Context().Done():
		}
	}))
	defer shop.Close()
	answer := sync.OnceFunc(func() { close(release) })
	defer answer()
	config := func(value any) json.RawMessage { raw, err := json.Marshal(value); must(t, err); return raw }
	doc := callflows.Document{Format: callflows.Format, Version: callflows.FormatVersion,
		Nodes: []callflows.Node{
			{ID: "start", Type: callflows.TypeStart, Config: config(callflows.StartConfig{})},
			{ID: "ask", Type: callflows.TypeHTTP, Config: config(callflows.HTTPConfig{URL: shop.URL, Method: "GET", TimeoutMS: 8000,
				WhileWaiting: []callflows.Item{{Prompt: "ivr.welcome"}}})},
			{ID: "done", Type: callflows.TypeDisconnect, Config: config(callflows.DisconnectConfig{Prompts: []callflows.Item{{Prompt: "general.goodbye"}}})},
			{ID: "error", Type: callflows.TypeDisconnect, Config: config(callflows.DisconnectConfig{})},
		}, Edges: []callflows.Edge{{From: "start", Port: "next", To: "ask"}, {From: "ask", Port: "ok", To: "done"}, {From: "ask", Port: "error", To: "error"}}}
	program, findings := callflows.Check(doc, callflows.Env{})
	if callflows.HasErrors(findings) {
		t.Fatalf("flow: %+v", findings)
	}
	runtime := &callflows.Runtime{
		Flows:   flowStore{1: {Flow: callflows.Flow{ID: 1, DepartmentID: 1, PublishedVersion: 1}, Program: program}},
		Speaker: callflows.ToneSpeaker{Dir: flowToneDir, Tones: map[string]float64{"ivr.welcome": flowMenuTone, "general.goodbye": flowByeTone}},
		Requests: callflows.HTTPRequester{Settings: func(context.Context) (callflows.Settings, error) {
			return callflows.Settings{AllowedNetworks: []string{"127.0.0.1"}, AllowHTTP: true}, nil
		}},
	}
	pbx := startWith(t, internalFlowSetup(), runtime)
	ctx := pbx.Context()
	call, err := pbx.Phone("a1").Dial(ctx, "700")
	must(t, err)
	must(t, call.WaitAnswered(ctx))
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("the request did not start during the four-second prompt")
	}
	listening, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	must(t, call.Hears(listening, flowMenuTone))
	answer()
	must(t, call.Hears(ctx, flowByeTone))
	record, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if segment := flowSegment(t, record); segment.Detail != "start,ask,done" {
		t.Fatalf("path %s", segment.Detail)
	}
	pbx.AssertIdle(ctx)
}

func orderLine(t *testing.T, shopAddr string) *callflows.Program {
	t.Helper()
	cfg := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	d := callflows.Document{Format: callflows.Format, Version: callflows.FormatVersion,
		Variables: []callflows.Variable{{Name: "pin", Type: "string"}, {Name: "status", Type: "number"}, {Name: "customer", Type: "string"}},
		Nodes: []callflows.Node{
			{ID: "start", Type: callflows.TypeStart, Config: cfg(callflows.StartConfig{})},
			{ID: "menu", Type: callflows.TypeMenu, Config: cfg(callflows.MenuConfig{Prompts: []callflows.Item{{Prompt: "ivr.welcome"}},
				Options: []string{"1", "2"}, TimeoutSeconds: 10, Repeats: 1, MaxInvalid: 2})},
			{ID: "pin", Type: callflows.TypeInput, Config: cfg(callflows.InputConfig{Prompts: []callflows.Item{{Prompt: "flow.enter_digits"}},
				Variable: "pin", MinDigits: 4, MaxDigits: 8, StopKey: "#", TimeoutSeconds: 10, DigitTimeoutSeconds: 5})},
			{ID: "shop", Type: callflows.TypeHTTP, Config: cfg(callflows.HTTPConfig{Method: "GET",
				URL: "http://" + shopAddr + "/orders/{{pin}}", Headers: []callflows.Header{{Name: "X-Shop-Key", Value: "{{secret.shop_key}}"}},
				TimeoutMS: 3000, MaxBytes: 4096, Status: "status", Extract: []callflows.Extract{{Variable: "customer", Path: "customer.name"}}})},
			{ID: "known", Type: callflows.TypeCondition, Config: cfg(callflows.ConditionConfig{Branches: []callflows.Branch{
				{ID: "yes", When: "status == 200 && customer == 'Fernhill IT'"}}})},
			{ID: "bob", Type: callflows.TypeTransfer, Config: cfg(callflows.TransferConfig{Target: "destination",
				Destination: &calling.Destination{Kind: calling.KindExtension, ID: "bob"}})},
			{ID: "bye", Type: callflows.TypeDisconnect, Config: cfg(callflows.DisconnectConfig{Prompts: []callflows.Item{{Prompt: "general.goodbye"}}})},
		},
		Edges: []callflows.Edge{
			{From: "start", Port: "next", To: "menu"}, {From: "menu", Port: "1", To: "pin"}, {From: "menu", Port: "2", To: "bye"},
			{From: "menu", Port: "timeout", To: "bye"}, {From: "menu", Port: "invalid", To: "bye"},
			{From: "pin", Port: "valid", To: "shop"}, {From: "pin", Port: "invalid", To: "bye"}, {From: "pin", Port: "timeout", To: "bye"},
			{From: "shop", Port: "ok", To: "known"}, {From: "shop", Port: "error", To: "bye"},
			{From: "known", Port: "yes", To: "bob"}, {From: "known", Port: "else", To: "bye"},
		}}
	prog, fs := callflows.Check(d, callflows.Env{Secrets: []string{"shop_key"}})
	if callflows.HasErrors(fs) {
		t.Fatalf("the flow has problems: %+v", fs)
	}
	return prog
}

func startFlow(t *testing.T) (*calls.PBX, *shop) {
	t.Helper()
	sh := startShop(t)
	flows := flowStore{1: {Flow: callflows.Flow{ID: 1, Number: "700", DepartmentID: 1, PublishedVersion: 1},
		Program: orderLine(t, sh.addr), Secrets: map[string]string{"shop_key": "shop-test-key"},
		// The secret goes only to the shop's host (#587).
		Hosts: map[string]string{"shop_key": callflows.HostOf("http://" + sh.addr)}}}
	speaker := callflows.ToneSpeaker{Dir: flowToneDir, Tones: map[string]float64{"ivr.welcome": flowMenuTone,
		"flow.enter_digits": flowInputTone, "general.goodbye": flowByeTone}}
	return startFlowWith(t, flows, speaker), sh
}

// startFlowWith starts a phone system whose first DID goes to flow 1 of
// flows, with the speaker's tone files in Asterisk.
func startFlowWith(t *testing.T, flows flowStore, speaker callflows.ToneSpeaker) *calls.PBX {
	t.Helper()
	return startFlowWithLookups(t, flows, speaker, nil)
}

// startFlowWithLookups is startFlowWith with lookup providers for the
// flows' lookup steps.
func startFlowWithLookups(t *testing.T, flows flowStore, speaker callflows.ToneSpeaker,
	lookups map[string]callflows.LookupProvider) *calls.PBX {
	t.Helper()
	return startFlowRuntime(t, &callflows.Runtime{Lookups: lookups, Flows: flows, Speaker: speaker}, speaker)
}

// startFlowRuntime starts a phone system whose first DID goes to flow 1 of
// the runtime's flows. Its HTTP requests reach only 127.0.0.1.
func startFlowRuntime(t *testing.T, rt *callflows.Runtime, speaker callflows.ToneSpeaker) *calls.PBX {
	t.Helper()
	rt.Requests = callflows.HTTPRequester{
		Settings: func(context.Context) (callflows.Settings, error) {
			return callflows.Settings{AllowedNetworks: []string{"127.0.0.1"}, AllowHTTP: true}, nil
		}}
	s := flowOutsideSetup("")
	s.Engine = func(p *calls.PBX, cfg *engine.Config) {
		dests := engine.NewDestinations(20 * time.Second)
		dests.Register(callflows.Kind, rt)
		cfg.Destinations = dests
	}
	pbx := calls.Start(t, s)
	t.Cleanup(rt.Wait)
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

func flowSegment(t *testing.T, rec engine.CallRecord) engine.Segment {
	t.Helper()
	for _, s := range rec.Segments {
		if s.Kind == callflows.SegmentCallFlow {
			return s
		}
	}
	t.Fatalf("no call flow segment in %+v", rec.Segments)
	return engine.Segment{}
}

func TestCallFlowAsksTheShopAndTransfersTheCaller(t *testing.T) {
	t.Parallel()
	pbx, sh := startFlow(t)
	ctx := pbx.Context()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	out, err := outside.Dial(ctx, flowDID)
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	must(t, out.Hears(ctx, flowMenuTone))
	must(t, out.SendDTMF(ctx, "1"))
	must(t, out.Hears(ctx, flowInputTone))
	must(t, out.SendDTMF(ctx, "4711#"))
	in, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	if _, err := pbx.WaitRecord(ctx, "c1", func(r engine.CallRecord) bool { return !r.AnsweredAt.IsZero() }); err != nil {
		t.Fatal(err)
	}
	must(t, out.HearsOnly(ctx, pbx.Phone("b1").Tone()))
	must(t, in.HearsOnly(ctx, outside.Tone()))
	must(t, out.Hangup(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	seg := flowSegment(t, rec)
	if seg.Result != callflows.ResultTransfer || seg.Detail != "start,menu,pin,shop,known,bob" {
		t.Errorf("segment %+v", seg)
	}
	if got := sh.requests(); len(got) != 1 || got[0] != "GET /orders/4711 shop-test-key" {
		t.Errorf("the shop got %v", got)
	}
	if rec.AnsweredBy == nil || rec.AnsweredBy.DeviceID != "b1" {
		t.Errorf("record %+v", rec)
	}
	pbx.AssertIdle(ctx)
}

func TestCallFlowSaysGoodbyeWhenTheShopDoesNotKnowTheOrder(t *testing.T) {
	t.Parallel()
	pbx, sh := startFlow(t)
	ctx := pbx.Context()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	out, err := outside.Dial(ctx, flowDID)
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	must(t, out.Hears(ctx, flowMenuTone))
	must(t, out.SendDTMF(ctx, "1"))
	must(t, out.Hears(ctx, flowInputTone))
	must(t, out.SendDTMF(ctx, "1234#"))
	must(t, out.Hears(ctx, flowByeTone))
	must(t, out.WaitEnded(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	seg := flowSegment(t, rec)
	if seg.Result != callflows.ResultDisconnect || !strings.HasSuffix(seg.Detail, "shop,bye") {
		t.Errorf("segment %+v", seg)
	}
	if got := sh.requests(); len(got) != 1 || got[0] != "GET /orders/1234 shop-test-key" {
		t.Errorf("the shop got %v", got)
	}
	pbx.AssertIdle(ctx)
}

// The language step and call.seconds through the real Asterisk: the caller
// hears the welcome in English, the flow switches to German and the same
// prompt plays in German (its own tone), and a condition on call.seconds
// takes its "else" way on the first pass and its other way once the call
// has gone on for a while, which puts the call through to Bob.
var (
	flowWelcomeEN = phonefarm.Tones[6]
	flowWelcomeDE = phonefarm.Tones[7]
)

func TestCallFlowSpeaksGermanAfterTheLanguageStepAndGoesOnByTheCallsTime(t *testing.T) {
	t.Parallel()
	cfg := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	d := callflows.Document{Format: callflows.Format, Version: callflows.FormatVersion, Language: "en",
		Nodes: []callflows.Node{
			{ID: "start", Type: callflows.TypeStart, Config: cfg(callflows.StartConfig{})},
			{ID: "waited", Type: callflows.TypeCondition, Config: cfg(callflows.ConditionConfig{Branches: []callflows.Branch{
				{ID: "long", When: "call.seconds >= 5"}}})},
			{ID: "english", Type: callflows.TypePlay, Config: cfg(callflows.PlayConfig{Prompts: []callflows.Item{{Prompt: "ivr.welcome"}}})},
			{ID: "german", Type: callflows.TypeSetLanguage, Config: cfg(callflows.SetLanguageConfig{Language: "de"})},
			{ID: "again", Type: callflows.TypePlay, Config: cfg(callflows.PlayConfig{Prompts: []callflows.Item{{Prompt: "ivr.welcome"}}})},
			{ID: "bob", Type: callflows.TypeTransfer, Config: cfg(callflows.TransferConfig{Target: "destination",
				Destination: &calling.Destination{Kind: calling.KindExtension, ID: "bob"}})},
		},
		Edges: []callflows.Edge{
			{From: "start", Port: "next", To: "waited"}, {From: "waited", Port: "long", To: "bob"},
			{From: "waited", Port: "else", To: "english"}, {From: "english", Port: "next", To: "german"},
			{From: "german", Port: "next", To: "again"}, {From: "again", Port: "next", To: "waited"},
		}}
	prog, fs := callflows.Check(d, callflows.Env{})
	if callflows.HasErrors(fs) {
		t.Fatalf("the flow has problems: %+v", fs)
	}
	flows := flowStore{1: {Flow: callflows.Flow{ID: 1, Number: "700", DepartmentID: 1, PublishedVersion: 1}, Program: prog}}
	speaker := callflows.ToneSpeaker{Dir: flowToneDir, Tones: map[string]float64{"en:ivr.welcome": flowWelcomeEN,
		"de:ivr.welcome": flowWelcomeDE}}
	pbx := startFlowWith(t, flows, speaker)
	ctx := pbx.Context()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	out, err := outside.Dial(ctx, flowDID)
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	must(t, out.Hears(ctx, flowWelcomeEN))
	must(t, out.Hears(ctx, flowWelcomeDE))
	in, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	if _, err := pbx.WaitRecord(ctx, "c1", func(r engine.CallRecord) bool { return !r.AnsweredAt.IsZero() }); err != nil {
		t.Fatal(err)
	}
	must(t, out.HearsOnly(ctx, pbx.Phone("b1").Tone()))
	must(t, in.HearsOnly(ctx, outside.Tone()))
	must(t, out.Hangup(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	seg := flowSegment(t, rec)
	if seg.Result != callflows.ResultTransfer || seg.Detail != "start,waited,english,german,again,waited,bob" {
		t.Errorf("segment %+v", seg)
	}
}

// The queue check through the real Asterisk and the real queue Manager:
// with Bob logged in and free the flow puts the caller through to him;
// with Bob logged in but on a call with Alice the caller hears the "busy"
// way's prompt; with Bob logged out the "nobody" way's prompt.
var (
	flowQueueBusyTone   = phonefarm.Tones[6]
	flowQueueNobodyTone = phonefarm.Tones[5]
)

func TestCallFlowChecksTheQueueAndGoesOnByItsAgents(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		loggedIn  bool
		bobOnCall bool
		way       string
	}{
		{"an agent free", true, false, "available"},
		{"all agents busy", true, true, "busy"},
		{"nobody logged in", false, false, "nobody"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
			d := callflows.Document{Format: callflows.Format, Version: callflows.FormatVersion,
				Variables: []callflows.Variable{{Name: "waiting", Type: "number"}},
				Nodes: []callflows.Node{
					{ID: "start", Type: callflows.TypeStart, Config: cfg(callflows.StartConfig{})},
					{ID: "queue", Type: callflows.TypeQueueStatus, Config: cfg(callflows.QueueStatusConfig{QueueID: "q1", WaitingVariable: "waiting"})},
					{ID: "bob", Type: callflows.TypeTransfer, Config: cfg(callflows.TransferConfig{Target: "destination",
						Destination: &calling.Destination{Kind: calling.KindExtension, ID: "bob"}})},
					{ID: "busy", Type: callflows.TypeDisconnect, Config: cfg(callflows.DisconnectConfig{Prompts: []callflows.Item{{Prompt: "ivr.welcome"}}})},
					{ID: "nobody", Type: callflows.TypeDisconnect, Config: cfg(callflows.DisconnectConfig{Prompts: []callflows.Item{{Prompt: "flow.not_available"}}})},
				},
				Edges: []callflows.Edge{
					{From: "start", Port: "next", To: "queue"}, {From: "queue", Port: "available", To: "bob"},
					{From: "queue", Port: "busy", To: "busy"}, {From: "queue", Port: "nobody", To: "nobody"},
					{From: "queue", Port: "error", To: "nobody"},
				}}
			prog, fs := callflows.Check(d, callflows.Env{})
			if callflows.HasErrors(fs) {
				t.Fatalf("the flow has problems: %+v", fs)
			}
			m := queues.New(queues.Options{RetryPause: time.Second})
			q := queues.Queue{ID: "q1", Number: "801", Name: "Support", Strategy: queues.Hunt, Ring: 15 * time.Second,
				StatsReset: queues.ResetNever, Agents: []queues.Agent{{ExtensionID: "bob", Skill: 1, LoggedIn: tc.loggedIn}}}
			speaker := callflows.ToneSpeaker{Dir: flowToneDir, Tones: map[string]float64{"ivr.welcome": flowQueueBusyTone,
				"flow.not_available": flowQueueNobodyTone}}
			rt := &callflows.Runtime{Flows: flowStore{1: {Flow: callflows.Flow{ID: 1, Number: "700", DepartmentID: 1, PublishedVersion: 1},
				Program: prog}}, Speaker: speaker, QueueState: callflows.QueueStateOf(m)}
			s := flowOutsideSetup("")
			s.RunInEngine = func(cfg *engine.Config) func(*engine.Engine) {
				dests := engine.NewDestinations(20 * time.Second)
				m.Register(dests)
				dests.Register(callflows.Kind, rt)
				cfg.Destinations = dests
				cfg.Directory = m.Directory(cfg.Directory)
				return func(eng *engine.Engine) {
					ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
					defer cancel()
					if err := m.Attach(ctx, eng); err != nil {
						t.Fatal(err)
					}
					if err := m.Load(ctx, queues.Snapshot{Queues: []queues.Queue{q}}); err != nil {
						t.Fatal(err)
					}
				}
			}
			pbx := calls.Start(t, s)
			t.Cleanup(rt.Wait)
			files := map[string][]byte{}
			for _, hz := range speaker.Frequencies() {
				files[fmt.Sprintf("neopbx/flow-test/%d.wav", int(hz))] = sandbox.ToneWAV([]float64{hz}, 4*time.Second)
			}
			ctx := pbx.Context()
			must(t, pbx.Asterisk.Put(ctx, sandbox.Upload{Dir: "/var/lib", Files: files}))
			pbx.WaitRegistered()
			if tc.bobOnCall {
				inside, err := pbx.Phone("a1").Dial(ctx, "202")
				must(t, err)
				bobIn, err := pbx.Phone("b1").WaitCall(ctx)
				must(t, err)
				must(t, bobIn.Answer(ctx))
				must(t, inside.WaitAnswered(ctx))
			}
			outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
			must(t, err)
			out, err := outside.Dial(ctx, flowDID)
			must(t, err)
			must(t, out.WaitAnswered(ctx))
			switch tc.way {
			case "available":
				in, err := pbx.Phone("b1").WaitCall(ctx)
				must(t, err)
				must(t, in.Answer(ctx))
				must(t, out.HearsOnly(ctx, pbx.Phone("b1").Tone()))
				must(t, in.HearsOnly(ctx, outside.Tone()))
			case "busy":
				must(t, out.Hears(ctx, flowQueueBusyTone))
			case "nobody":
				must(t, out.Hears(ctx, flowQueueNobodyTone))
			}
			id := "c1"
			if tc.bobOnCall {
				id = "c2"
			}
			must(t, out.Hangup(ctx))
			rec, err := pbx.WaitEnded(ctx, id)
			must(t, err)
			seg := flowSegment(t, rec)
			want := "start,queue," + map[string]string{"available": "bob", "busy": "busy", "nobody": "nobody"}[tc.way]
			if seg.Detail != want {
				t.Errorf("path %q, want %q", seg.Detail, want)
			}
		})
	}
}

// After the call through the real Asterisk: the caller is put through to
// Bob and both hear each other; Bob hangs up first, the caller comes back
// to the flow and hears the survey, presses 3, and hears goodbye. The
// journal has the flow's segment before the transfer and one after it.
func TestCallFlowAsksForASurveyAfterTheOtherSideHangsUp(t *testing.T) {
	t.Parallel()
	cfg := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	d := callflows.Document{Format: callflows.Format, Version: callflows.FormatVersion,
		Variables: []callflows.Variable{{Name: "score", Type: "string"}},
		Nodes: []callflows.Node{
			{ID: "start", Type: callflows.TypeStart, Config: cfg(callflows.StartConfig{})},
			{ID: "bob", Type: callflows.TypeTransfer, Config: cfg(callflows.TransferConfig{Target: "destination",
				Destination: &calling.Destination{Kind: calling.KindExtension, ID: "bob"}})},
			{ID: "survey", Type: callflows.TypeMenu, Config: cfg(callflows.MenuConfig{Prompts: []callflows.Item{{Prompt: "ivr.welcome"}},
				Options: []string{"1", "2", "3"}, Variable: "score", TimeoutSeconds: 10, MaxInvalid: 1})},
			{ID: "bye", Type: callflows.TypeDisconnect, Config: cfg(callflows.DisconnectConfig{Prompts: []callflows.Item{{Prompt: "general.goodbye"}}})},
		},
		Edges: []callflows.Edge{
			{From: "start", Port: "next", To: "bob"}, {From: "bob", Port: "after_call", To: "survey"},
			{From: "survey", Port: "1", To: "bye"}, {From: "survey", Port: "2", To: "bye"}, {From: "survey", Port: "3", To: "bye"},
			{From: "survey", Port: "timeout", To: "bye"}, {From: "survey", Port: "invalid", To: "bye"},
		}}
	prog, fs := callflows.Check(d, callflows.Env{})
	if callflows.HasErrors(fs) {
		t.Fatalf("the flow has problems: %+v", fs)
	}
	flows := flowStore{1: {Flow: callflows.Flow{ID: 1, Number: "700", DepartmentID: 1, PublishedVersion: 1}, Program: prog}}
	speaker := callflows.ToneSpeaker{Dir: flowToneDir, Tones: map[string]float64{"ivr.welcome": flowMenuTone,
		"general.goodbye": flowByeTone}}
	pbx := startFlowWith(t, flows, speaker)
	ctx := pbx.Context()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	out, err := outside.Dial(ctx, flowDID)
	must(t, err)
	in, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, pbx.Phone("b1").Tone()))
	must(t, in.HearsOnly(ctx, outside.Tone()))
	must(t, in.Hangup(ctx))
	must(t, out.Hears(ctx, flowMenuTone))
	must(t, out.SendDTMF(ctx, "3"))
	must(t, out.Hears(ctx, flowByeTone))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	var flowSegs []engine.Segment
	for _, s := range rec.Segments {
		if s.Kind == callflows.SegmentCallFlow {
			flowSegs = append(flowSegs, s)
		}
	}
	if len(flowSegs) != 2 || flowSegs[0].Result != callflows.ResultTransfer || flowSegs[1].Result != callflows.ResultDisconnect ||
		!strings.HasSuffix(flowSegs[1].Detail, "survey,bye") {
		t.Errorf("flow segments %+v", flowSegs)
	}
}

// Recording by the caller's answer in a call flow, through the real
// Asterisk and the recording part: Alice dials the flow's number 700, the
// flow says "record" or "do not record" and puts her through to Bob. With
// "yes" and no rule the call is recorded (reason call_flow) with both
// voices in it; with "no" and a rule that records always nothing is.
func TestCallFlowRecordsTheCallByTheCallersAnswer(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		answer string
		rules  []recording.RuleRow
		want   int
	}{
		{"yes without a rule", "yes", nil, 1},
		{"yes with protected never", "yes", []recording.RuleRow{{Name: "Bob", AppliesTo: recording.AppliesExtension, TargetID: "2", Mode: recording.ModeNever, Protect: true}}, 0},
		{"yes with never unprotected", "yes", []recording.RuleRow{{Name: "Bob", AppliesTo: recording.AppliesExtension, TargetID: "2", Mode: recording.ModeNever}}, 1},
		{"no under an always rule", "no", []recording.RuleRow{{Name: "All", AppliesTo: recording.AppliesServer, Mode: recording.ModeAlways}}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
			d := callflows.Document{Format: callflows.Format, Version: callflows.FormatVersion,
				Nodes: []callflows.Node{
					{ID: "start", Type: callflows.TypeStart, Config: cfg(callflows.StartConfig{})},
					{ID: "answer", Type: callflows.TypeRecordCall, Config: cfg(callflows.RecordCallConfig{Record: tc.answer})},
					{ID: "bob", Type: callflows.TypeTransfer, Config: cfg(callflows.TransferConfig{Target: "destination",
						Destination: &calling.Destination{Kind: calling.KindExtension, ID: "2"}})},
				},
				Edges: []callflows.Edge{{From: "start", Port: "next", To: "answer"}, {From: "answer", Port: "next", To: "bob"}}}
			prog, fs := callflows.Check(d, callflows.Env{})
			if callflows.HasErrors(fs) {
				t.Fatalf("the flow has problems: %+v", fs)
			}
			rt := &callflows.Runtime{Flows: flowStore{1: {Flow: callflows.Flow{ID: 1, Number: "700", DepartmentID: 1, PublishedVersion: 1},
				Program: prog}}}
			pbx, svc := recordingPBXWith(t, []calls.Extension{
				{ID: "1", Number: "201", Name: "Alice", Devices: []calls.Device{{ID: "a1"}}},
				{ID: "2", Number: "202", Name: "Bob", Devices: []calls.Device{{ID: "b1"}}},
			}, tc.rules, nil, func(s *calls.Setup) {
				s.Resolve = func(number string) (engine.Destination, bool) {
					if number == "700" {
						return engine.Destination{Kind: callflows.Kind, ID: "1", Number: number}, true
					}
					return engine.Destination{}, false
				}
				s.Extend = func(_ *calls.PBX, dests *engine.Destinations, dir engine.Directory) engine.Directory {
					dests.Register(callflows.Kind, rt)
					return dir
				}
			})
			t.Cleanup(rt.Wait)
			ctx := pbx.Context()
			out, err := pbx.Phone("a1").Dial(ctx, "700")
			must(t, err)
			in, err := pbx.Phone("b1").WaitCall(ctx)
			must(t, err)
			must(t, in.Answer(ctx))
			must(t, out.WaitAnswered(ctx))
			talk(t, pbx, out, in, pbx.Phone("a1").Tone(), pbx.Phone("b1").Tone(), 3*time.Second)
			must(t, out.Hangup(ctx))
			_, err = pbx.WaitEnded(ctx, "c1")
			must(t, err)
			if tc.want == 1 {
				r := waitReady(t, svc, "c1")
				if r.Reason != recording.ReasonFlow {
					t.Errorf("reason %q, want %q", r.Reason, recording.ReasonFlow)
				}
				return
			}
			time.Sleep(3 * time.Second)
			svc.Changed()
			rows, _, err := recording.List(context.Background(), svc.db, recording.Filter{Scope: "1=1", CallID: "c1", Limit: 10})
			must(t, err)
			if len(rows) != 0 {
				t.Errorf("expected no recording, got %d", len(rows))
			}
		})
	}
}

// A yes is for the call (P100, #1390): Alice says yes in the flow, talks
// with Bob, Bob hangs up first, the flow's way after the call plays her a
// prompt alone and puts her through to Bob again, and that second
// conversation is recorded too. With mixed recording and a first stop that
// Asterisk refuses after a delay, the first file still ends with the first
// conversation: the prompt after it is not in it.
func TestCallFlowRecordsTheSecondConversationAfterAYes(t *testing.T) {
	t.Parallel()
	for _, failedStop := range []bool{false, true} {
		name := "stereo"
		if failedStop {
			name = "mixed with a failed stop"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			secondConversationAfterAYes(t, failedStop)
		})
	}
}

func secondConversationAfterAYes(t *testing.T, failedStop bool) {
	cfg := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	toBob := &calling.Destination{Kind: calling.KindExtension, ID: "2"}
	d := callflows.Document{Format: callflows.Format, Version: callflows.FormatVersion,
		Nodes: []callflows.Node{
			{ID: "start", Type: callflows.TypeStart, Config: cfg(callflows.StartConfig{})},
			{ID: "ask", Type: callflows.TypeMenu, Config: cfg(callflows.MenuConfig{
				Prompts: []callflows.Item{{Prompt: "recording.ask_key", Vars: map[string]string{"key": "'1'"}}},
				Options: []string{"1"}, TimeoutSeconds: 8, MaxInvalid: 1})},
			{ID: "declined", Type: callflows.TypeDisconnect, Config: cfg(callflows.DisconnectConfig{})},
			{ID: "answer", Type: callflows.TypeRecordCall, Config: cfg(callflows.RecordCallConfig{Record: "yes"})},
			{ID: "bob", Type: callflows.TypeTransfer, Config: cfg(callflows.TransferConfig{Target: "destination", Destination: toBob})},
			{ID: "hold", Type: callflows.TypePlay, Config: cfg(callflows.PlayConfig{Prompts: []callflows.Item{{Prompt: "ivr.welcome"}}})},
			{ID: "again", Type: callflows.TypeTransfer, Config: cfg(callflows.TransferConfig{Target: "destination", Destination: toBob})},
		},
		Edges: []callflows.Edge{{From: "start", Port: "next", To: "ask"}, {From: "ask", Port: "1", To: "answer"},
			{From: "ask", Port: "timeout", To: "declined"}, {From: "ask", Port: "invalid", To: "declined"},
			{From: "answer", Port: "next", To: "bob"},
			{From: "bob", Port: "after_call", To: "hold"}, {From: "hold", Port: "next", To: "again"}}}
	prog, fs := callflows.Check(d, callflows.Env{})
	if callflows.HasErrors(fs) {
		t.Fatalf("the flow has problems: %+v", fs)
	}
	speaker := callflows.ToneSpeaker{Dir: flowToneDir, Tones: map[string]float64{"ivr.welcome": flowMenuTone, "recording.ask_key": flowMenuTone}}
	rt := &callflows.Runtime{Speaker: speaker, Flows: flowStore{1: {Flow: callflows.Flow{ID: 1, Number: "700", DepartmentID: 1,
		PublishedVersion: 1}, Program: prog}}}
	pbx, svc := recordingPBXWith(t, []calls.Extension{
		{ID: "1", Number: "201", Name: "Alice", Devices: []calls.Device{{ID: "a1"}}},
		{ID: "2", Number: "202", Name: "Bob", Devices: []calls.Device{{ID: "b1"}}},
	}, nil, func(settings *recording.Settings) { settings.Stereo = !failedStop }, func(s *calls.Setup) {
		if failedStop {
			s.Engine = func(_ *calls.PBX, config *engine.Config) {
				config.Asterisk = &slowBridgeReply{Port: config.Asterisk, failStop: true}
			}
		}
		s.Uploads = append(s.Uploads, sandbox.Upload{Dir: "/var/lib", Files: map[string][]byte{
			fmt.Sprintf("neopbx/flow-test/%d.wav", int(flowMenuTone)): sandbox.ToneWAV([]float64{flowMenuTone}, 2*time.Second)}})
		s.Resolve = func(number string) (engine.Destination, bool) {
			if number == "700" {
				return engine.Destination{Kind: callflows.Kind, ID: "1", Number: number}, true
			}
			return engine.Destination{}, false
		}
		s.Extend = func(_ *calls.PBX, dests *engine.Destinations, dir engine.Directory) engine.Directory {
			dests.Register(callflows.Kind, rt)
			return dir
		}
	})
	t.Cleanup(rt.Wait)
	ctx := pbx.Context()
	out, err := pbx.Phone("a1").Dial(ctx, "700")
	must(t, err)
	must(t, out.Hears(ctx, flowMenuTone))
	time.Sleep(2200 * time.Millisecond)
	must(t, out.SendDTMF(ctx, "1"))
	in, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	talk(t, pbx, out, in, pbx.Phone("a1").Tone(), pbx.Phone("b1").Tone(), 3*time.Second)
	must(t, in.Hangup(ctx))
	must(t, out.Hears(ctx, flowMenuTone))
	again, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, again.Answer(ctx))
	talk(t, pbx, out, again, pbx.Phone("a1").Tone(), pbx.Phone("b1").Tone(), 3*time.Second)
	must(t, out.Hangup(ctx))
	journal, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	var answers []string
	var recordings []engine.Segment
	for _, segment := range journal.Segments {
		switch segment.Kind {
		case "call_flow_consent":
			answers = append(answers, segment.Result)
		case "recording":
			recordings = append(recordings, segment)
		}
	}
	if strings.Join(answers, ",") != "asked,yes" || len(recordings) != 2 || recordings[1].StartedAt.Sub(recordings[0].EndedAt) < 1900*time.Millisecond {
		t.Errorf("consent %v, recordings around the two-second prompt: %+v", answers, recordings)
	}
	deadline := time.Now().Add(60 * time.Second)
	for {
		rows, _, err := recording.List(context.Background(), svc.db, recording.Filter{Scope: "1=1", CallID: "c1", Limit: 10})
		must(t, err)
		ready := 0
		for _, r := range rows {
			if r.State == recording.StateReady && r.Reason == recording.ReasonFlow {
				ready++
			}
			if len(recordings) == 0 || r.State != recording.StateReady || r.ID != recordings[0].RecordingID {
				continue
			}
			if first := recordings[0]; r.DurationMS > first.EndedAt.Sub(first.StartedAt).Milliseconds()+1 {
				t.Fatalf("the first file lasts %d ms, the first conversation %v", r.DurationMS, first.EndedAt.Sub(first.StartedAt))
			}
		}
		if ready == 2 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("want both conversations recorded, have %+v", rows)
		}
		svc.Changed()
		time.Sleep(100 * time.Millisecond)
	}
}

// The lookup step with the server's lookup providers, through the real
// Asterisk and the real lookup part asking a fake NeoDesk: a number the
// NeoDesk knows puts the caller through to Bob, one it does not know takes
// the "not found" way and its prompt.
func TestCallFlowLooksTheCallerUpWithTheLookupProviders(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		number string
		found  bool
	}{
		{"a number the NeoDesk knows", "+493023125700", true},
		{"a number nobody knows", "+493023125799", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			nd := fakeneodesk.Start("nd-token", fakeneodesk.People...)
			t.Cleanup(nd.Close)
			db := storetest.Migrated(t)
			lk, err := lookup.New(lookup.Options{DB: db, Secret: "test-only-secret-0123456789"})
			must(t, err)
			tpl, _ := lookup.Shipped(lookup.TemplateNeoDesk)
			sealed, err := lk.SealSecret("nd-token", nd.URL)
			must(t, err)
			p := lookup.Provider{Name: "NeoDesk", Template: tpl.ID, Enabled: true, BaseURL: nd.URL, AuthKind: tpl.AuthKind,
				AllowedNetworks: []string{"127.0.0.0/8"}, TimeoutMS: 2000, CacheSeconds: 300, SearchLimit: lookup.DefaultSearchLimit, Mapping: tpl.Mapping,
				Departments: []int64{}, SealedSecret: sealed}
			must(t, p.Check())
			must(t, db.InTx(context.Background(), func(tx *store.Tx) error {
				_, err := lookup.Create(context.Background(), tx, p, time.Now())
				return err
			}))
			lk.Invalidate()
			cfg := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
			d := callflows.Document{Format: callflows.Format, Version: callflows.FormatVersion,
				Variables: []callflows.Variable{{Name: "name", Type: "string"}},
				Nodes: []callflows.Node{
					{ID: "start", Type: callflows.TypeStart, Config: cfg(callflows.StartConfig{})},
					{ID: "who", Type: callflows.TypeLookup, Config: cfg(callflows.LookupConfig{Provider: callflows.ProvidersName,
						Number: "'" + tc.number + "'", NameVariable: "name"})},
					{ID: "bob", Type: callflows.TypeTransfer, Config: cfg(callflows.TransferConfig{Target: "destination",
						Destination: &calling.Destination{Kind: calling.KindExtension, ID: "bob"}})},
					{ID: "bye", Type: callflows.TypeDisconnect, Config: cfg(callflows.DisconnectConfig{Prompts: []callflows.Item{{Prompt: "general.goodbye"}}})},
				},
				Edges: []callflows.Edge{{From: "start", Port: "next", To: "who"}, {From: "who", Port: "found", To: "bob"},
					{From: "who", Port: "not_found", To: "bye"}}}
			prog, fs := callflows.Check(d, callflows.Env{Providers: []string{"phonebook", callflows.ProvidersName}})
			if callflows.HasErrors(fs) {
				t.Fatalf("the flow has problems: %+v", fs)
			}
			flows := flowStore{1: {Flow: callflows.Flow{ID: 1, Number: "700", DepartmentID: 1, PublishedVersion: 1}, Program: prog}}
			speaker := callflows.ToneSpeaker{Dir: flowToneDir, Tones: map[string]float64{"general.goodbye": flowByeTone}}
			pbx := startFlowWithLookups(t, flows, speaker, map[string]callflows.LookupProvider{
				callflows.ProvidersName: callflows.LookupProviders{Service: lk}})
			ctx := pbx.Context()
			outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
			must(t, err)
			out, err := outside.Dial(ctx, flowDID)
			must(t, err)
			if tc.found {
				in, err := pbx.Phone("b1").WaitCall(ctx)
				must(t, err)
				must(t, in.Answer(ctx))
				must(t, out.WaitAnswered(ctx))
				must(t, out.HearsOnly(ctx, pbx.Phone("b1").Tone()))
				must(t, in.HearsOnly(ctx, outside.Tone()))
				must(t, out.Hangup(ctx))
			} else {
				must(t, out.WaitAnswered(ctx))
				must(t, out.Hears(ctx, flowByeTone))
			}
			rec, err := pbx.WaitEnded(ctx, "c1")
			must(t, err)
			want := map[bool]string{true: "start,who,bob", false: "start,who,bye"}[tc.found]
			if seg := flowSegment(t, rec); seg.Detail != want {
				t.Errorf("path %q, want %q", seg.Detail, want)
			}
			if q := nd.Queries(); len(q) != 1 {
				t.Errorf("the NeoDesk was asked %v", q)
			}
		})
	}
}

type testFlowOutbox struct{}

func (testFlowOutbox) Admit(context.Context, callflows.OutMessage) (string, error) { return "", nil }

// smsBox is the SMS channel of the messages test: it keeps what it sends.
type smsBox struct {
	mu   sync.Mutex
	sent []channel.Outbound
}

func (b *smsBox) Name() string               { return chat.ChannelSMS }
func (b *smsBox) Ready(context.Context) bool { return true }
func (b *smsBox) Send(_ context.Context, m channel.Outbound) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.sent = append(b.sent, m)
	return fmt.Sprintf("box-%d", len(b.sent)), nil
}

// A call flow on the real Asterisk texts the caller through the chat
// part's SMS outbox, posts in the team chat and tells a webhook (a server
// of the test, reached through the guard with loopback allowed), and the
// caller is put through to Bob at once, with the audio checked both ways.
func TestCallFlowTextsPostsAndTellsTheWebhooks(t *testing.T) {
	t.Parallel()
	db := storetest.Migrated(t)
	ctx := context.Background()
	now := store.TimeValue(time.Now())
	const smsNumber = "+493023125005"
	must(t, db.InTx(ctx, func(tx *store.Tx) error {
		trunk, err := tx.Insert(ctx, `INSERT INTO trunks (name, created_at, updated_at) VALUES ('SMS line', ?, ?)`, now, now)
		if err != nil {
			return err
		}
		did, err := tx.Insert(ctx, `INSERT INTO dids (number, trunk_id, department_id, created_at, updated_at) VALUES (?, ?, 1, ?, ?)`,
			smsNumber, trunk, now, now)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO chat_sms_numbers (did_id, department_id, created_at, updated_at) VALUES (?, 1, ?, ?)`, did, now, now)
		return err
	}))
	box := &smsBox{}
	reg := channel.NewRegistry()
	reg.Add(box)
	chatSvc := chat.New(chat.Options{DB: db, Channels: reg})

	type hit struct {
		event string
		body  []byte
	}
	var mu sync.Mutex
	var hits []hit
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		hits = append(hits, hit{r.Header.Get(webhooks.HeaderEvent), body})
		mu.Unlock()
	}))
	t.Cleanup(receiver.Close)
	sealer, err := auth.NewSealerFor(strings.Repeat("s", 64), "neopbx webhook secrets")
	must(t, err)
	hooks := webhooks.New(webhooks.Options{DB: db, Sealer: sealer})
	must(t, db.InTx(ctx, func(tx *store.Tx) error {
		_, _, err := hooks.Create(ctx, tx, &access.Grants{Owner: true}, webhooks.Input{Name: "Shop", URL: receiver.URL, Events: []string{webhooks.TypeCallFlowEvent},
			AllowedNetworks: []string{"127.0.0.0/8"}, Enabled: true})
		return err
	}))
	hooks.Changed()

	cfg := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	d := callflows.Document{Format: callflows.Format, Version: callflows.FormatVersion,
		Variables: []callflows.Variable{{Name: "order", Type: "string", Default: "4711"}, {Name: "pin", Type: "string", Default: "1234"}},
		Nodes: []callflows.Node{
			{ID: "start", Type: callflows.TypeStart, Config: cfg(callflows.StartConfig{})},
			{ID: "sms", Type: callflows.TypeSendSMS, Config: cfg(callflows.SendSMSConfig{To: "{{caller.number}}",
				Text: "Order {{order}} is on its way"})},
			{ID: "post", Type: callflows.TypeChatPost, Config: cfg(callflows.ChatPostConfig{Text: "{{caller.number}} asked about order {{order}}"})},
			{ID: "hook", Type: callflows.TypeWebhook, Config: cfg(callflows.WebhookConfig{Event: "order_checked", Variables: []string{"order"}})},
			{ID: "bob", Type: callflows.TypeTransfer, Config: cfg(callflows.TransferConfig{Target: "destination",
				Destination: &calling.Destination{Kind: calling.KindExtension, ID: "bob"}})},
			{ID: "bye", Type: callflows.TypeDisconnect, Config: cfg(callflows.DisconnectConfig{Prompts: []callflows.Item{{Prompt: "general.goodbye"}}})},
		},
		Edges: []callflows.Edge{{From: "start", Port: "next", To: "sms"}, {From: "sms", Port: "sent", To: "post"},
			{From: "sms", Port: "failed", To: "bye"}, {From: "post", Port: "sent", To: "hook"}, {From: "post", Port: "failed", To: "bye"},
			{From: "hook", Port: "next", To: "bob"}}}
	flows, err := callflows.New(db, strings.Repeat("s", 64))
	must(t, err)
	var publisher int64
	must(t, db.InTx(ctx, func(tx *store.Tx) error {
		publisher, err = tx.Insert(ctx, `INSERT INTO accounts (username, first_name, last_name, email, created_at, updated_at)
			VALUES ('orders', 'Order', 'Manager', 'orders@fernhill.example', ?, ?)`, now, now)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO memberships (account_id, department_id, role, created_at) VALUES (?, 1, 'group_admin', ?)`, publisher, now); err != nil {
			return err
		}
		id, err := flows.Create(ctx, tx, callflows.Flow{Number: "700", DepartmentID: 1, Name: "Orders"}, d, "Order Manager")
		if err != nil {
			return err
		}
		_, err = flows.Publish(ctx, tx, id, d, "", "Order Manager")
		return err
	}))
	_, err = db.Exec(ctx, `DELETE FROM accounts WHERE id = ?`, publisher)
	must(t, err)
	speaker := callflows.ToneSpeaker{Dir: flowToneDir, Tones: map[string]float64{"general.goodbye": flowByeTone}}
	rt := &callflows.Runtime{Flows: flows, Speaker: speaker, Messages: callflows.Messages{Chat: chatSvc, Webhooks: hooks}, Outbox: testFlowOutbox{}}
	pbx := startFlowRuntime(t, rt, speaker)
	pctx := pbx.Context()
	outside, err := pbx.Carrier.RegisterPhone(pctx, pbx.Farm, "outside")
	must(t, err)
	out, err := outside.Dial(pctx, flowDID)
	must(t, err)
	in, err := pbx.Phone("b1").WaitCall(pctx)
	must(t, err)
	must(t, in.Answer(pctx))
	must(t, out.WaitAnswered(pctx))
	must(t, out.HearsOnly(pctx, pbx.Phone("b1").Tone()))
	must(t, in.HearsOnly(pctx, outside.Tone()))
	must(t, out.Hangup(pctx))
	rec, err := pbx.WaitEnded(pctx, "c1")
	must(t, err)
	if seg := flowSegment(t, rec); seg.Detail != "start,sms,post,hook,bob" {
		t.Fatalf("path %q", seg.Detail)
	}
	rt.Wait()

	// The SMS goes out from the department's number to the caller.
	if _, err := chatSvc.SendQueued(ctx); err != nil {
		t.Fatal(err)
	}
	caller := rec.From.Number
	if caller != flowCaller || rec.DID != flowDID {
		t.Fatalf("got caller %q and dialled number %q", caller, rec.DID)
	}
	box.mu.Lock()
	sent := append([]channel.Outbound(nil), box.sent...)
	box.mu.Unlock()
	if len(sent) != 1 || sent[0].From != smsNumber || sent[0].To.Address != caller || sent[0].Text != "Order 4711 is on its way" {
		t.Errorf("SMS %+v, caller %q", sent, caller)
	}
	// The post is in the department's team chat, by the flow.
	var author, body string
	must(t, db.QueryRow(ctx, `SELECT m.author_name, m.body FROM chat_messages m JOIN chat_conversations c ON c.id = m.conversation_id
		WHERE c.kind = 'department' AND c.department_id = 1`).Scan(&author, &body))
	if author != "Orders" || body != caller+" asked about order 4711" {
		t.Errorf("the post %q by %q", body, author)
	}
	// The webhook gets call_flow.event with the order and not the PIN.
	hooks.Step(ctx, nil, nil)
	deadline := time.Now().Add(10 * time.Second)
	for {
		mu.Lock()
		n := len(hits)
		mu.Unlock()
		if n > 0 || time.Now().After(deadline) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(hits) != 1 || hits[0].event != webhooks.TypeCallFlowEvent {
		t.Fatalf("the webhook got %d deliveries %+v", len(hits), hits)
	}
	var payload struct {
		Event struct {
			Data webhooks.FlowEvent `json:"data"`
		} `json:"event"`
	}
	must(t, json.Unmarshal(hits[0].body, &payload))
	ev := payload.Event.Data
	if ev.Name != "order_checked" || ev.CallID != "c1" || ev.FlowName != "Orders" || ev.Caller.Number != caller ||
		len(ev.Values) != 1 || ev.Values["order"] != "4711" {
		t.Errorf("the event %+v", ev)
	}
}

// A call flow on the real Asterisk runs another flow with the order: the
// other flow says its prompt, finds the order shipped and goes back with
// that, and the first flow puts the caller through to Bob, with the audio
// checked both ways. The journal has both flows' segments.
func TestCallFlowRunsAnotherFlowAndGoesOnWithWhatItHandsBack(t *testing.T) {
	t.Parallel()
	cfg := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	outer := callflows.Document{Format: callflows.Format, Version: callflows.FormatVersion,
		Variables: []callflows.Variable{{Name: "order", Type: "string", Default: "4711"}, {Name: "state", Type: "string"}},
		Nodes: []callflows.Node{
			{ID: "start", Type: callflows.TypeStart, Config: cfg(callflows.StartConfig{})},
			{ID: "check", Type: callflows.TypeSubFlow, Config: cfg(callflows.SubFlowConfig{FlowID: "2", Inputs: []string{"order"},
				Outputs: []string{"state"}})},
			{ID: "shipped", Type: callflows.TypeCondition, Config: cfg(callflows.ConditionConfig{
				Branches: []callflows.Branch{{ID: "yes", When: "state == 'shipped'"}}})},
			{ID: "bob", Type: callflows.TypeTransfer, Config: cfg(callflows.TransferConfig{Target: "destination",
				Destination: &calling.Destination{Kind: calling.KindExtension, ID: "bob"}})},
			{ID: "bye", Type: callflows.TypeDisconnect, Config: cfg(callflows.DisconnectConfig{Prompts: []callflows.Item{{Prompt: "general.goodbye"}}})},
		},
		Edges: []callflows.Edge{{From: "start", Port: "next", To: "check"}, {From: "check", Port: "done", To: "shipped"},
			{From: "check", Port: "error", To: "bye"}, {From: "shipped", Port: "yes", To: "bob"}, {From: "shipped", Port: "else", To: "bye"}}}
	inner := callflows.Document{Format: callflows.Format, Version: callflows.FormatVersion,
		Variables: []callflows.Variable{{Name: "order", Type: "string"}, {Name: "state", Type: "string", Default: "unknown"}},
		Nodes: []callflows.Node{
			{ID: "start", Type: callflows.TypeStart, Config: cfg(callflows.StartConfig{})},
			{ID: "look", Type: callflows.TypeSet, Config: cfg(callflows.SetConfig{Assignments: []callflows.Assignment{
				{Variable: "state", Value: "if(order == '4711', 'shipped', 'unknown')"}}})},
			{ID: "say", Type: callflows.TypePlay, Config: cfg(callflows.PlayConfig{Prompts: []callflows.Item{{Prompt: "ivr.welcome"}}})},
			{ID: "back", Type: callflows.TypeGoBack, Config: cfg(callflows.GoBackConfig{})},
		},
		Edges: []callflows.Edge{{From: "start", Port: "next", To: "look"}, {From: "look", Port: "next", To: "say"},
			{From: "say", Port: "next", To: "back"}}}
	flows := flowStore{}
	for id, d := range map[int64]callflows.Document{1: outer, 2: inner} {
		prog, fs := callflows.Check(d, callflows.Env{})
		if callflows.HasErrors(fs) {
			t.Fatalf("flow %d has problems: %+v", id, fs)
		}
		flows[id] = &callflows.Running{Flow: callflows.Flow{ID: id, Number: fmt.Sprint(699 + id), DepartmentID: 1, PublishedVersion: 1},
			Program: prog}
	}
	speaker := callflows.ToneSpeaker{Dir: flowToneDir, Tones: map[string]float64{"ivr.welcome": flowMenuTone,
		"general.goodbye": flowByeTone}}
	pbx := startFlowWith(t, flows, speaker)
	ctx := pbx.Context()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	out, err := outside.Dial(ctx, flowDID)
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	// The other flow's prompt
	must(t, out.Hears(ctx, flowMenuTone))
	in, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.HearsOnly(ctx, pbx.Phone("b1").Tone()))
	must(t, in.HearsOnly(ctx, outside.Tone()))
	must(t, out.Hangup(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	var got []string
	for _, s := range rec.Segments {
		if s.Kind == callflows.SegmentCallFlow {
			got = append(got, s.Target.ID+":"+s.Result+":"+s.Detail)
		}
	}
	want := []string{"1:sub_flow:start,check", "2:went_back:start,look,say,back", "1:transfer:start,check,shipped,bob"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("segments %v, want %v", got, want)
	}
}

// A call flow on the real Asterisk tags the call and shows the caller as
// "VIP" and their number: Bob's phone rings with that name, the audio goes
// both ways, and the journal keeps the tag.
func TestCallFlowTagsTheCallAndShowsTheCallerAs(t *testing.T) {
	t.Parallel()
	cfg := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	d := callflows.Document{Format: callflows.Format, Version: callflows.FormatVersion, Variables: []callflows.Variable{},
		Nodes: []callflows.Node{
			{ID: "start", Type: callflows.TypeStart, Config: cfg(callflows.StartConfig{})},
			{ID: "tag", Type: callflows.TypeTagCall, Config: cfg(callflows.TagCallConfig{Tag: "order line"})},
			{ID: "vip", Type: callflows.TypeShowCallerAs, Config: cfg(callflows.ShowCallerAsConfig{Name: "VIP {{caller.number}}"})},
			{ID: "bob", Type: callflows.TypeTransfer, Config: cfg(callflows.TransferConfig{Target: "destination",
				Destination: &calling.Destination{Kind: calling.KindExtension, ID: "bob"}})},
		},
		Edges: []callflows.Edge{{From: "start", Port: "next", To: "tag"}, {From: "tag", Port: "next", To: "vip"},
			{From: "vip", Port: "next", To: "bob"}}}
	prog, fs := callflows.Check(d, callflows.Env{})
	if callflows.HasErrors(fs) {
		t.Fatalf("the flow has problems: %+v", fs)
	}
	flows := flowStore{1: {Flow: callflows.Flow{ID: 1, Number: "700", DepartmentID: 1, PublishedVersion: 1}, Program: prog}}
	pbx := startFlowWith(t, flows, callflows.ToneSpeaker{Dir: flowToneDir, Tones: map[string]float64{"general.goodbye": flowByeTone}})
	ctx := pbx.Context()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	out, err := outside.Dial(ctx, flowDID)
	must(t, err)
	in, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	shown := in.Remote().DisplayName
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, pbx.Phone("b1").Tone()))
	must(t, in.HearsOnly(ctx, outside.Tone()))
	must(t, out.Hangup(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if want := "VIP " + rec.From.Number; shown != want || rec.From.Name != want {
		t.Errorf("Bob's phone showed %q, the record has %q, want %q", shown, rec.From.Name, want)
	}
	var tags []string
	for _, s := range rec.Segments {
		if s.Kind == callflows.SegmentTag {
			tags = append(tags, s.Detail)
		}
	}
	if len(tags) != 1 || tags[0] != "order line" {
		t.Errorf("tags %q", tags)
	}
}

// A voice menu turned into a call flow (#956) answers on the real Asterisk
// as the menu did: the caller hears the greeting, presses 1 and is put
// through to Bob, with the audio checked both ways.
func TestAMenuTurnedIntoACallFlowAnswersLikeTheMenu(t *testing.T) {
	t.Parallel()
	m := ivr.Menu{ID: 3, Number: "800", Name: "Front desk", TimeoutSeconds: 8, Repeats: 1, MaxInvalid: 2,
		Greetings: []ivr.Greeting{{Prompt: "ivr.welcome"}},
		Options: []ivr.Option{{Key: "1", Action: ivr.ActionDestination,
			Destination: &calling.Destination{Kind: calling.KindExtension, ID: "bob"}}, {Key: "9", Action: ivr.ActionEndCall}}}
	doc, left := callflows.FromMenu(m)
	if len(left) != 0 {
		t.Fatalf("left %v", left)
	}
	prog, fs := callflows.Check(doc, callflows.Env{})
	if callflows.HasErrors(fs) {
		t.Fatalf("the flow has problems: %+v", fs)
	}
	flows := flowStore{1: {Flow: callflows.Flow{ID: 1, Number: "700", DepartmentID: 1, PublishedVersion: 1}, Program: prog}}
	speaker := callflows.ToneSpeaker{Dir: flowToneDir, Tones: map[string]float64{"ivr.welcome": flowMenuTone, "general.goodbye": flowByeTone}}
	pbx := startFlowWith(t, flows, speaker)
	ctx := pbx.Context()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	out, err := outside.Dial(ctx, flowDID)
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	must(t, out.Hears(ctx, flowMenuTone))
	must(t, out.SendDTMF(ctx, "1"))
	in, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.HearsOnly(ctx, pbx.Phone("b1").Tone()))
	must(t, in.HearsOnly(ctx, outside.Tone()))
	must(t, out.Hangup(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if seg := flowSegment(t, rec); seg.Detail != "start,menu,to_key_1" {
		t.Errorf("path %q", seg.Detail)
	}
}

// Calling a draft (#954) on the real Asterisk: the published version
// says goodbye, the draft plays the menu prompt and puts the call through
// to Bob. Alice asks to try the draft: her phone rings, she answers, hears
// the draft's prompt and talks with Bob. A call from outside to the same
// number still hears the published goodbye.
func TestADraftIsCalledFromOnesOwnExtension(t *testing.T) {
	t.Parallel()
	cfg := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	published := callflows.Document{Format: callflows.Format, Version: callflows.FormatVersion, Variables: []callflows.Variable{},
		Nodes: []callflows.Node{
			{ID: "start", Type: callflows.TypeStart, Config: cfg(callflows.StartConfig{})},
			{ID: "bye", Type: callflows.TypeDisconnect, Config: cfg(callflows.DisconnectConfig{Prompts: []callflows.Item{{Prompt: "general.goodbye"}}})},
		},
		Edges: []callflows.Edge{{From: "start", Port: "next", To: "bye"}}}
	draft := callflows.Document{Format: callflows.Format, Version: callflows.FormatVersion, Variables: []callflows.Variable{},
		Nodes: []callflows.Node{
			{ID: "start", Type: callflows.TypeStart, Config: cfg(callflows.StartConfig{})},
			{ID: "hello", Type: callflows.TypePlay, Config: cfg(callflows.PlayConfig{Prompts: []callflows.Item{{Prompt: "ivr.welcome"}}})},
			{ID: "bob", Type: callflows.TypeTransfer, Config: cfg(callflows.TransferConfig{Target: "destination",
				Destination: &calling.Destination{Kind: calling.KindExtension, ID: "bob"}})},
		},
		Edges: []callflows.Edge{{From: "start", Port: "next", To: "hello"}, {From: "hello", Port: "next", To: "bob"}}}
	compile := func(d callflows.Document) *callflows.Program {
		prog, fs := callflows.Check(d, callflows.Env{})
		if callflows.HasErrors(fs) {
			t.Fatalf("problems: %+v", fs)
		}
		return prog
	}
	flow := callflows.Flow{ID: 1, Number: "700", DepartmentID: 1, PublishedVersion: 1}
	flows := flowStore{1: {Flow: flow, Program: compile(published)}}
	speaker := callflows.ToneSpeaker{Dir: flowToneDir, Tones: map[string]float64{"ivr.welcome": flowMenuTone, "general.goodbye": flowByeTone}}
	rt := &callflows.Runtime{Flows: flows, Speaker: speaker, Drafts: func(_ context.Context, id int64) (*callflows.Running, error) {
		return &callflows.Running{Flow: flow, Program: compile(draft)}, nil
	}}
	pbx := startFlowRuntime(t, rt, speaker)
	ctx := pbx.Context()
	if _, err := pbx.Engine().MakeCall(ctx, engine.CallRequest{ExtensionID: "alice", Number: "700", Then: rt.Draft(1)}); err != nil {
		t.Fatal(err)
	}
	mine, err := pbx.Phone("a1").WaitCall(ctx)
	must(t, err)
	must(t, mine.Answer(ctx))
	must(t, mine.Hears(ctx, flowMenuTone))
	bob, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, bob.Answer(ctx))
	must(t, mine.HearsOnly(ctx, pbx.Phone("b1").Tone()))
	must(t, bob.HearsOnly(ctx, pbx.Phone("a1").Tone()))
	must(t, mine.Hangup(ctx))
	if _, err := pbx.WaitEnded(ctx, "c1"); err != nil {
		t.Fatal(err)
	}
	// Everyone else reaches the published version
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	out, err := outside.Dial(ctx, flowDID)
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	must(t, out.Hears(ctx, flowByeTone))
}
