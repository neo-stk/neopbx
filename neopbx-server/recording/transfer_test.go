package recording

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
)

type recordingProbe struct {
	asterisk.Port
	// mu: the recorder's stops run outside the engine's loop
	mu              sync.Mutex
	clock           *clock.Manual
	failures, stops int
	first           string
	bridge          asterisk.BridgeID
	live, overlap   bool
}

func (probe *recordingProbe) Record(ctx context.Context, req asterisk.RecordRequest) error {
	probe.mu.Lock()
	defer probe.mu.Unlock()
	err := probe.Port.Record(ctx, req)
	if err == nil && probe.first == "" {
		probe.first, probe.bridge, probe.live = req.Name, req.Bridge, true
	}
	return err
}

func (probe *recordingProbe) AddToBridge(ctx context.Context, bridge asterisk.BridgeID, channel asterisk.ChannelID, opts asterisk.BridgeOptions) error {
	probe.mu.Lock()
	defer probe.mu.Unlock()
	err := probe.Port.AddToBridge(ctx, bridge, channel, opts)
	if err == nil && probe.bridge == bridge && probe.live {
		probe.overlap = true
		probe.clock.Advance(400 * time.Millisecond)
	}
	return err
}

func (probe *recordingProbe) StopRecording(ctx context.Context, name string) error {
	probe.mu.Lock()
	defer probe.mu.Unlock()
	if name == probe.first {
		probe.stops++
		if probe.stops <= probe.failures {
			probe.clock.Advance(400 * time.Millisecond)
			return errors.New("recording stop failed")
		}
		probe.live = false
	}
	return probe.Port.StopRecording(ctx, name)
}

func (probe *recordingProbe) install(cfg *engine.Config) {
	probe.Port = cfg.Asterisk
	probe.clock = cfg.Clock.(*clock.Manual)
	cfg.Asterisk = probe
}

func TestTheOldMixEndsBeforeAdmittingAnotherParty(t *testing.T) {
	for _, test := range []struct{ basis, operation string }{
		{"rule", "transfer"}, {"rule", "join"}, {"rule", "merge"}, {"rule", "retry"}, {"rule", "stop unavailable"},
		{"consent", "transfer"}, {"consent", "join"}, {"consent", "merge"}, {"consent", "stop unavailable"},
	} {
		operation := test.operation
		t.Run(test.basis+"/"+operation, func(t *testing.T) {
			probe := &recordingProbe{}
			if operation == "retry" {
				probe.failures = 1
			} else if operation == "stop unavailable" {
				probe.failures = 100
			}
			// The party who joins is protected; the first conversation is
			// recorded by a rule or because the caller said yes in a flow.
			rules := []Rule{{ID: "2", Enabled: true, AppliesTo: AppliesExtension, TargetID: "3", Direction: DirectionAll, Mode: ModeOnDemand, Protect: true}}
			if test.basis == "rule" {
				rules = append(rules, serverRule(ModeAlways))
			}
			harness := newEngineHarness(t, rules, probe.install, func(settings *Settings) { settings.Stereo = false })
			caller := harness.phone(harness.ext("1", "201", "10"), "a1", fake.Behaviour{})
			agent := harness.phone(harness.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
			target := harness.phone(harness.ext("3", "203", "10"), "c1", fake.Behaviour{AnswerAfter: time.Second})
			caller.Dial("202")
			if test.basis == "consent" {
				harness.flowAnswer("yes", engine.Ref{})
			}
			harness.advance(5 * time.Second)
			if !caller.TalksTo(agent) || !probe.live {
				t.Fatal("first conversation not recorded")
			}
			if operation == "join" || operation == "merge" {
				agent.Hold()
				agent.Dial("203")
				harness.advance(3 * time.Second)
			}
			boundary := harness.clk.Now()
			var err error
			switch operation {
			case "merge":
				err = harness.eng.Merge(t.Context(), "c1", "c2", "2")
			case "join":
				err = harness.eng.JoinCalls(t.Context(), "c1", "c2", "2")
			default:
				err = harness.eng.Transfer(t.Context(), "c1", "2", "203")
			}
			harness.advance(4 * time.Second)
			if operation == "stop unavailable" {
				// The recorder still runs: nobody joins, the call goes on
				// as it was and hears why
				if !errors.Is(err, engine.ErrRecordingNotStopped) || target.Calls() != 0 || !caller.TalksTo(agent) {
					t.Errorf("a party joined while the old recording still ran: %v, target calls %d", err, target.Calls())
				}
				if !played(harness, "recording.not_stopped") {
					t.Error("the call did not hear that the recording could not be stopped")
				}
			} else if err != nil || !caller.TalksTo(target) {
				t.Fatalf("new conversation not connected: %v", err)
			}
			if probe.overlap || (probe.failures > 0 && probe.stops < 2) {
				t.Errorf("recording during admission: %v, stops: %d", probe.overlap, probe.stops)
			}
			caller.HangUp()
			agent.HangUp()
			harness.advance(40 * time.Second)
			spans := harness.segments("c1", "recording")
			// After a refused transfer the rules record the same two
			// people again, in a file of its own
			wantSpans := 1
			if operation == "stop unavailable" {
				wantSpans = 2
			}
			if len(spans) != wantSpans || !spans[0].EndedAt.Equal(boundary) {
				t.Fatalf("want the first recording ending at %v, got %+v", boundary, spans)
			}
			info, audio := harness.file(harness.recording(spans[0].RecordingID))
			if want := int(boundary.Sub(spans[0].StartedAt)/time.Second) * info.Rate; len(audio) != want {
				t.Errorf("first recording has %d samples, want %d", len(audio), want)
			}
			harness.assertClean()
		})
	}
}

// A recording an extension's rule asked for ends when that extension
// transfers the call away, and does not start again for new parties no
// rule records.
func TestRecordingEndsWhenATransferLeavesNoRuleThatRecords(t *testing.T) {
	h := newHarness(t, []Rule{{ID: "1", Name: "Bob", Enabled: true, AppliesTo: AppliesExtension, TargetID: "2",
		Direction: DirectionAll, Mode: ModeAlways, Announcement: AnnounceNone}})
	a := h.ext("1", "201", "10")
	b := h.ext("2", "202", "10")
	c := h.ext("3", "203", "10")
	a1 := h.phone(a, "a1", fake.Behaviour{})
	b1 := h.phone(b, "b1", fake.Behaviour{AnswerAfter: time.Second})
	x1 := h.phone(c, "x1", fake.Behaviour{AnswerAfter: 2 * time.Second})
	a1.Dial("202")
	h.advance(5 * time.Second)
	if n := h.ast.Count("record npr-"); n != 2 {
		t.Fatalf("%d recordings before the transfer: %v", n, h.ast.Actions())
	}
	if !b1.Transfer("203") {
		t.Fatal("no transfer")
	}
	h.advance(5 * time.Second)
	if !a1.TalksTo(x1) {
		t.Fatal("the transfer did not connect")
	}
	if n := h.ast.Count("record npr-"); n != 2 {
		t.Errorf("the recording went on for parties no rule records: %v", h.ast.Actions())
	}
	a1.HangUp()
	h.advance(40 * time.Second)
	if rows := h.recordings(); len(rows) != 1 {
		t.Errorf("%d recordings", len(rows))
	}
	h.assertClean()
}

// A party that joins a call recorded with a notice hears the notice
// before the recording of the new parties starts.
func TestNewPartyHearsTheNoticeBeforeItIsRecorded(t *testing.T) {
	h := newHarness(t, []Rule{serverRule(ModeAlways, func(r *Rule) { r.Announcement = AnnounceNotice })})
	a := h.ext("1", "201", "10")
	b := h.ext("2", "202", "10")
	c := h.ext("3", "203", "10")
	a1 := h.phone(a, "a1", fake.Behaviour{})
	b1 := h.phone(b, "b1", fake.Behaviour{AnswerAfter: time.Second})
	x1 := h.phone(c, "x1", fake.Behaviour{AnswerAfter: 2 * time.Second})
	a1.Dial("202")
	h.advance(8 * time.Second)
	if n := h.ast.Count("record npr-"); n != 2 {
		t.Fatalf("%d recordings before the transfer: %v", n, h.ast.Actions())
	}
	if !b1.Transfer("203") {
		t.Fatal("no transfer")
	}
	h.advance(3 * time.Second)
	if !a1.TalksTo(x1) {
		t.Fatal("the transfer did not connect")
	}
	h.advance(500 * time.Millisecond)
	if n := h.ast.Count("record npr-"); n != 2 {
		t.Fatalf("the new parties were recorded before the notice ended: %v", h.ast.Actions())
	}
	h.advance(6 * time.Second)
	if n := h.ast.Count("record npr-"); n != 4 {
		t.Errorf("no recording of the new parties after the notice: %v", h.ast.Actions())
	}
	plays := 0
	for _, act := range h.ast.Actions() {
		if strings.HasPrefix(act, "play ") {
			plays++
		}
	}
	if plays < 2 {
		t.Errorf("the notice played %d times: %v", plays, h.ast.Actions())
	}
	a1.HangUp()
	h.advance(40 * time.Second)
	if rows := h.recordings(); len(rows) != 2 {
		t.Errorf("%d recordings, want one per pair of parties", len(rows))
	}
	h.assertClean()
}
