package recording

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// stopFailer is an Asterisk whose stops fail for the recordings fail
// picks, and which can start each recording late.
type stopFailer struct {
	asterisk.Port
	// mu: the recorder's stops run outside the engine's loop
	mu         sync.Mutex
	clock      *clock.Manual
	fail       func(name string) bool
	startDelay time.Duration
	names      []string
	stops      map[string]int
	noRecord   bool
}

func (s *stopFailer) Record(ctx context.Context, req asterisk.RecordRequest) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.startDelay > 0 {
		s.clock.Advance(s.startDelay)
	}
	if s.noRecord {
		return errors.New("recording refused")
	}
	err := s.Port.Record(ctx, req)
	if err == nil {
		s.names = append(s.names, req.Name)
	}
	return err
}

func (s *stopFailer) StopRecording(ctx context.Context, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stops == nil {
		s.stops = map[string]int{}
	}
	s.stops[name]++
	if s.fail != nil && s.fail(name) {
		return errors.New("recording stop failed")
	}
	return s.Port.StopRecording(ctx, name)
}

func (s *stopFailer) install(cfg *engine.Config) {
	s.Port = cfg.Asterisk
	s.clock = cfg.Clock.(*clock.Manual)
	cfg.Asterisk = s
}

// failAll makes every stop fail from now on.
func (s *stopFailer) failAll() { s.fail = func(string) bool { return true } }

// emergencyNumber is the test plan's emergency number, from the example
// range: no real emergency number is dialled anywhere.
const emergencyNumber = "+493023125999"

// withEmergency gives the harness a trunk (the fake provider) with
// outbound calls and the test plan, whose only emergency number is
// emergencyNumber.
func withEmergency(t *testing.T, s *stopFailer) func(*engine.Config) {
	plan, err := numbering.Get("DE")
	if err != nil {
		t.Fatal(err)
	}
	testPlan := *plan
	testPlan.EmergencyPlan.Numbers = []string{strings.TrimPrefix(emergencyNumber, "+")}
	r := &engine.Routing{
		Plan: &testPlan,
		Trunks: map[string]engine.Trunk{
			"1": {ID: "1", Name: "Carrier A", Enabled: true, Inbound: true, Outbound: true, MainNumber: "+493023125000",
				Numbers: []string{"+493023125000"}, Domain: "carrier-a.example", NetworkHeader: "pai",
				CallerIDFormat: numbering.FormatE164, DialFormat: numbering.FormatE164, InboundFormat: numbering.FormatNational, InboundSource: "request_uri"},
		},
		Outbound:  []engine.OutboundRule{{ID: "r1", TrunkIDs: []string{"1"}}},
		Emergency: engine.EmergencyRoute{TrunkID: "1", CallerID: "+493023125000"},
	}
	return func(cfg *engine.Config) {
		cfg.Routing = engine.StaticRouting{R: r}
		s.install(cfg)
	}
}

// An emergency call goes on whatever the recording does (P138): a stop
// Asterisk refuses is reported and the call is not ended, and the call can
// still be transferred.
func TestAnEmergencyCallGoesOnWhenItsRecordingCannotBeStopped(t *testing.T) {
	for _, op := range []string{"stop", "transfer"} {
		t.Run(op, func(t *testing.T) {
			s := &stopFailer{}
			rule := serverRule(ModeAlways, func(r *Rule) { r.Direction = DirectionEmergency })
			h := newEngineHarness(t, []Rule{rule}, withEmergency(t, s), func(set *Settings) { set.Stereo = false })
			caller := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
			colleague := h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
			service := h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
			caller.Dial(emergencyNumber)
			h.advance(5 * time.Second)
			if rec, _ := h.journal.Get("c1"); !rec.Emergency || !caller.TalksTo(service) || len(s.names) != 1 {
				t.Fatalf("the emergency call is not talking or not recorded: %+v", s.names)
			}
			s.failAll()
			switch op {
			case "stop":
				if _, err := h.svc.Control(t.Context(), h.eng.WithCall, "c1", ActionStop, "1", 7); !errors.Is(err, ErrStopFailed) {
					t.Errorf("the failed stop was not reported: %v", err)
				}
				h.advance(2 * time.Second)
				if !caller.TalksTo(service) {
					t.Error("the emergency call did not go on")
				}
			case "transfer":
				if err := h.eng.Transfer(t.Context(), "c1", "1", "202"); err != nil {
					t.Fatalf("the emergency call was not transferred: %v", err)
				}
				h.advance(3 * time.Second)
				if !service.TalksTo(colleague) {
					t.Error("the emergency service does not talk to the colleague")
				}
			}
			if rec, _ := h.journal.Get("c1"); !rec.EndedAt.IsZero() {
				t.Errorf("the emergency call was ended: %s by %s", rec.Outcome, rec.EndedBy)
			}
			s.fail = nil
			service.HangUp()
			h.advance(40 * time.Second)
			h.assertClean()
		})
	}
}

// A transfer to an emergency number goes out also when the recording of
// the call cannot be stopped (P138).
func TestATransferToAnEmergencyNumberGoesOutWhenTheRecordingCannotBeStopped(t *testing.T) {
	s := &stopFailer{}
	h := newEngineHarness(t, []Rule{serverRule(ModeAlways)}, withEmergency(t, s), func(set *Settings) { set.Stereo = false })
	caller := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
	h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
	service := h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
	caller.Dial("202")
	h.advance(5 * time.Second)
	if len(s.names) != 1 {
		t.Fatal("the call is not recorded")
	}
	s.failAll()
	if err := h.eng.Transfer(t.Context(), "c1", "2", emergencyNumber); err != nil {
		t.Fatalf("the transfer to the emergency number was refused: %v", err)
	}
	h.advance(3 * time.Second)
	if !caller.TalksTo(service) {
		t.Error("the caller does not talk to the emergency service")
	}
	s.fail = nil
	caller.HangUp()
	h.advance(40 * time.Second)
	h.assertClean()
}

// A stop that fails before someone else would join refuses the join
// (P138): the call goes on with the parties it had and hears why, the
// person who asked gets ErrRecordingNotStopped, and the call's record
// names no outside number it never dialled.
func TestATransferIsRefusedWhileTheRecordingCannotBeStopped(t *testing.T) {
	for _, to := range []string{"203", "+493023125100"} {
		t.Run(to, func(t *testing.T) {
			s := &stopFailer{}
			h := newEngineHarness(t, []Rule{serverRule(ModeAlways)}, withEmergency(t, s), func(set *Settings) { set.Stereo = false })
			caller := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
			agent := h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
			target := h.phone(h.ext("3", "203", "10"), "c1", fake.Behaviour{AnswerAfter: time.Second})
			outside := h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
			caller.Dial("202")
			h.advance(5 * time.Second)
			s.failAll()
			err := h.eng.Transfer(t.Context(), "c1", "2", to)
			h.advance(3 * time.Second)
			if !errors.Is(err, engine.ErrRecordingNotStopped) {
				t.Fatalf("got %v, want the recording to refuse the transfer", err)
			}
			if !caller.TalksTo(agent) || target.Calls() != 0 || outside.Calls() != 0 {
				t.Error("the call did not go on with the parties it had")
			}
			if !played(h, "recording.not_stopped") {
				t.Error("the call did not hear why")
			}
			if rec, _ := h.journal.Get("c1"); rec.OutsideNumber != "" || !rec.EndedAt.IsZero() {
				t.Errorf("the record names %q, ended %v", rec.OutsideNumber, !rec.EndedAt.IsZero())
			}
			s.fail = nil
			caller.HangUp()
			h.advance(40 * time.Second)
			h.assertClean()
		})
	}
}

// A party who leaves a conference of three ends nothing when the stop
// fails (P138): the two who are left go on talking, and no second
// recording starts next to the one that may still run.
func TestAPartyWhoLeavesEndsNothingWhenTheStopFails(t *testing.T) {
	s := &stopFailer{}
	h := newEngineHarness(t, []Rule{serverRule(ModeAlways)}, s.install, func(set *Settings) { set.Stereo = false })
	caller := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
	agent := h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
	third := h.phone(h.ext("3", "203", "10"), "c1", fake.Behaviour{AnswerAfter: time.Second})
	caller.Dial("202")
	h.advance(5 * time.Second)
	agent.Hold()
	agent.Dial("203")
	h.advance(3 * time.Second)
	if err := h.eng.Merge(t.Context(), "c1", "c2", "2"); err != nil {
		t.Fatal(err)
	}
	agent.Resume()
	h.advance(3 * time.Second)
	if !caller.TalksTo(third) || !caller.TalksTo(agent) {
		t.Fatal("no conference of three")
	}
	started := len(s.names)
	s.failAll()
	third.HangUp()
	h.advance(3 * time.Second)
	if rec, _ := h.journal.Get("c1"); !rec.EndedAt.IsZero() || !caller.TalksTo(agent) {
		t.Fatal("the two who were left were cut off")
	}
	if len(s.names) != started {
		t.Errorf("a recording started next to the one that could not be stopped: %v", s.names)
	}
	s.fail = nil
	caller.HangUp()
	h.advance(40 * time.Second)
	h.assertClean()
}

// A stop someone asks for that Asterisk refuses is reported, the call hears
// it and goes on, and the file ends where the stop was asked for, measured
// from the moment Asterisk started it (P138, review point 3).
func TestAStopThatFailsIsReportedAndTheFileEndsThere(t *testing.T) {
	s := &stopFailer{startDelay: 300 * time.Millisecond}
	h := newEngineHarness(t, []Rule{serverRule(ModeAlways)}, s.install, func(set *Settings) { set.Stereo = false })
	caller := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
	agent := h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
	caller.Dial("202")
	h.advance(5 * time.Second)
	s.failAll()
	stoppedAt := h.clk.Now()
	if _, err := h.svc.Control(t.Context(), h.eng.WithCall, "c1", ActionStop, "1", 7); !errors.Is(err, ErrStopFailed) {
		t.Errorf("the failed stop was not reported: %v", err)
	}
	h.advance(4 * time.Second)
	if !caller.TalksTo(agent) || !played(h, "recording.not_stopped") {
		t.Error("the call did not go on, or did not hear that the stop failed")
	}
	s.fail = nil
	caller.HangUp()
	h.advance(40 * time.Second)
	spans := h.segments("c1", "recording")
	if len(spans) != 1 || !spans[0].EndedAt.Equal(stoppedAt) {
		t.Fatalf("want one recording ending at %v: %+v", stoppedAt, spans)
	}
	info, audio := h.file(h.recording(spans[0].RecordingID))
	// Asterisk started the file 300 ms after the recording was asked for
	fileStart := spans[0].StartedAt.Add(s.startDelay)
	if want := int(stoppedAt.Sub(fileStart).Milliseconds()) * info.Rate / 1000; len(audio) != want {
		t.Errorf("the file holds %d samples, %d from its start to the stop", len(audio), want)
	}
	h.assertClean()
}

// A notice that still plays when the parties change stops at once, before
// anyone else joins; the new parties hear it from the start.
func TestANoticeStopsWhenThePartiesChange(t *testing.T) {
	h := newHarness(t, []Rule{serverRule(ModeAlways, func(r *Rule) { r.Announcement = AnnounceNotice })})
	caller := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
	agent := h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
	target := h.phone(h.ext("3", "203", "10"), "c1", fake.Behaviour{AnswerAfter: time.Second})
	caller.Dial("202")
	h.advance(2 * time.Second)
	if !caller.TalksTo(agent) || !played(h, "recording.notice") {
		t.Fatal("the notice does not play")
	}
	if !agent.Transfer("203") {
		t.Fatal("no transfer")
	}
	h.settle()
	if !slices.ContainsFunc(h.ast.Actions(), func(a string) bool { return strings.HasPrefix(a, "stop-playback ") }) {
		t.Error("the notice for the first parties still plays after the transfer")
	}
	h.advance(10 * time.Second)
	if !caller.TalksTo(target) {
		t.Fatal("the transfer did not connect")
	}
	caller.HangUp()
	h.advance(40 * time.Second)
	h.assertClean()
}

// When the second call's recording cannot be stopped, a join is refused
// and the first call, whose recording already ended for the join, is
// recorded again by its rule.
func TestARefusedJoinRecordsTheFirstCallAgain(t *testing.T) {
	s := &stopFailer{}
	h := newEngineHarness(t, []Rule{serverRule(ModeAlways)}, s.install, func(set *Settings) { set.Stereo = false })
	caller := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
	agent := h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
	h.phone(h.ext("3", "203", "10"), "c1", fake.Behaviour{AnswerAfter: time.Second})
	caller.Dial("202")
	h.advance(5 * time.Second)
	agent.Hold()
	agent.Dial("203")
	h.advance(3 * time.Second)
	if len(s.names) != 2 {
		t.Fatalf("want both calls recorded: %v", s.names)
	}
	second := s.names[1]
	s.fail = func(name string) bool { return name == second }
	joinedAt := h.clk.Now()
	if err := h.eng.JoinCalls(t.Context(), "c1", "c2", "2"); !errors.Is(err, engine.ErrRecordingNotStopped) {
		t.Fatalf("got %v, want the recording to refuse the join", err)
	}
	h.advance(3 * time.Second)
	spans := h.segments("c1", "recording")
	if len(spans) != 2 || !spans[0].EndedAt.Equal(joinedAt) || spans[1].StartedAt.Before(joinedAt) {
		t.Errorf("the first call is not recorded again after the refused join: %+v", spans)
	}
	s.fail = nil
	caller.HangUp()
	agent.HangUp()
	h.advance(40 * time.Second)
	h.assertClean()
}
