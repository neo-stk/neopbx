package callflows

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

func parallelHTTP() HTTPConfig {
	return HTTPConfig{Method: "GET", URL: "https://shop.example/orders", Status: "status", TimeoutMS: 500,
		WhileWaiting: prompt("ivr.welcome")}
}

func TestAnEarlyHTTPAnswerWaitsForTheWholePrompt(t *testing.T) {
	for _, port := range []string{"ok", "error"} {
		t.Run(port, func(t *testing.T) {
			config := parallelHTTP()
			harness := newHarness(t, httpFlow(config).Document)
			if port == "ok" {
				harness.requests.answers[config.URL] = Response{Status: 200}
			}
			harness.callIn()
			harness.advance(1900 * time.Millisecond)
			if len(harness.requests.all()) != 1 || harness.ports() != "start.next" || !slices.Equal(harness.plays(), []string{"1000"}) {
				t.Fatalf("before playback ended: %v, %v, %s", harness.requests.all(), harness.plays(), harness.ports())
			}
			harness.advance(100 * time.Millisecond)
			if harness.ports() != "start.next ask."+port {
				t.Fatalf("after playback ended: %s", harness.ports())
			}
			harness.clean()
		})
	}
}

type gatedRequest struct {
	started chan struct{}
	release chan struct{}
}

func (request gatedRequest) Do(ctx context.Context, _ Request) Response {
	close(request.started)
	select {
	case <-request.release:
		return Response{Status: 200}
	case <-ctx.Done():
		return Response{Err: ctx.Err()}
	}
}

func TestParallelPromptJoinsOnlyOnce(t *testing.T) {
	for _, order := range []string{"playback first", "request timeout", "hang up", "flow limit"} {
		t.Run(order, func(t *testing.T) {
			config := parallelHTTP()
			if order != "request timeout" {
				config.TimeoutMS = 10000
			}
			doc := httpFlow(config).Document
			doc.Limits.MaxSeconds = 5
			harness := newHarness(t, doc)
			gate := gatedRequest{make(chan struct{}), make(chan struct{})}
			harness.rt.Requests = gate
			harness.trunk.CallIn("+493023125100", asterisk.Party{Number: "+493023125017"}, nil)
			select {
			case <-gate.started:
			case <-time.After(2 * time.Second):
				t.Fatal("request did not start alongside playback")
			}
			syncCall := func() {
				if err := harness.eng.Sync(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			syncCall()
			if !slices.Equal(harness.plays(), []string{"1000"}) {
				close(gate.release)
				t.Fatalf("no prompt during the request: %v", harness.plays())
			}
			want := "start.next"
			switch order {
			case "playback first":
				harness.clk.Advance(2 * time.Second)
				syncCall()
				if harness.ports() != want {
					t.Errorf("left before request returned: %s", harness.ports())
				}
				close(gate.release)
				want += " ask.ok"
			case "request timeout":
				harness.clk.Advance(1500 * time.Millisecond)
				syncCall()
				if harness.ports() != want {
					t.Errorf("left before playback finished: %s", harness.ports())
				}
				want += " ask.error"
			case "hang up":
				harness.trunk.HangUp()
				syncCall()
			case "flow limit":
				harness.clk.Advance(5 * time.Second)
				syncCall()
			}
			harness.advance(10 * time.Second)
			if harness.ports() != want {
				t.Errorf("got %s, want %s", harness.ports(), want)
			}
			if order == "flow limit" {
				checkEndedAtFlowLimit(t, harness, 1, 0)
			}
			harness.clean()
		})
	}
}

func TestALookupPlaysItsTextBeforeUsingTheAnswer(t *testing.T) {
	config := LookupConfig{Provider: "phonebook", NameVariable: "name", WhileWaiting: []Item{{Text: "Hello {{name}}"}}}
	doc := newFlow().variable("name", "string", "there").node("start", TypeStart, StartConfig{}).
		node("find", TypeLookup, config).node("bye", TypeDisconnect, DisconnectConfig{}).
		edge("start", "next", "find").edge("find", "found", "bye").edge("find", "not_found", "bye").Document
	harness := newHarness(t, doc)
	harness.rt.SetSpeech(speech{})
	harness.callIn()
	if harness.ports() != "start.next" || !slices.Equal(harness.plays(), []string{"sound:/tts/en-Hello_there"}) {
		t.Fatalf("during the lookup: %v, %s", harness.plays(), harness.ports())
	}
	harness.advance(2 * time.Second)
	if harness.ports() != "start.next find.found" {
		t.Errorf("after the lookup: %s", harness.ports())
	}
	harness.clean()
}

type stalledPrompt struct {
	speech
	started chan struct{}
}

func (prompt stalledPrompt) Synthesize(ctx context.Context, _, _ string) (string, error) {
	close(prompt.started)
	<-ctx.Done()
	return "", ctx.Err()
}

func TestAStalledPromptCannotSkipTheRequest(t *testing.T) {
	config := parallelHTTP()
	config.WhileWaiting = []Item{{Text: "One moment"}}
	harness := newHarness(t, httpFlow(config).Document)
	harness.requests.answers[config.URL] = Response{Status: 200}
	prompt := stalledPrompt{started: make(chan struct{})}
	harness.rt.SetSpeech(prompt)
	harness.trunk.CallIn("+493023125100", asterisk.Party{Number: "+493023125017"}, nil)
	select {
	case <-prompt.started:
	case <-time.After(2 * time.Second):
		t.Fatal("speech synthesis did not start")
	}
	harness.clk.Advance(31 * time.Second)
	harness.advance(time.Second)
	if len(harness.requests.all()) != 1 || harness.ports() != "start.next ask.ok" || len(harness.plays()) != 0 {
		t.Fatalf("after speech timed out: %v, %v, %s", harness.requests.all(), harness.plays(), harness.ports())
	}
	harness.clean()
}

func TestParallelPromptsHaveTheSameChecksAsPlay(t *testing.T) {
	config := parallelHTTP()
	config.WhileWaiting = make([]Item, 21)
	_, findings := Check(httpFlow(config).Document, testEnv)
	if !hasFinding(findings, FindRange, "ask", "while_waiting") {
		t.Errorf("no limit on the prompt list: %v", findings)
	}
	doc := newFlow().node("start", TypeStart, StartConfig{}).
		node("find", TypeLookup, LookupConfig{Provider: "phonebook", WhileWaiting: []Item{{}}}).node("bye", TypeDisconnect, bye()).
		edge("start", "next", "find").edge("find", "found", "bye").edge("find", "not_found", "bye").Document
	_, findings = Check(doc, testEnv)
	if !hasFinding(findings, FindItem, "find", "while_waiting.0") {
		t.Errorf("accepted an empty item: %v", findings)
	}
}
