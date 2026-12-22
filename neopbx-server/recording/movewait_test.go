package recording

import (
	"errors"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// moveCall is a call from the fake provider to 202 that a rule (rule) or
// the caller's yes records, ready to move to a phone number.
func moveCall(t *testing.T, s *stopHolder2, rule bool) (*harness, *fake.Phone, *fake.Phone) {
	t.Helper()
	plan, err := numbering.Get("DE")
	if err != nil {
		t.Fatal(err)
	}
	routing := &engine.Routing{Plan: plan,
		Trunks: map[string]engine.Trunk{"1": {ID: "1", Name: "Carrier", Enabled: true, Inbound: true, Outbound: true,
			MainNumber: "+493023125001", Numbers: []string{"+493023125001"}, Domain: "carrier.example", NetworkHeader: "pai",
			CallerIDFormat: numbering.FormatE164, DialFormat: numbering.FormatE164, InboundFormat: numbering.FormatNational,
			InboundSource: "request_uri"}},
		Outbound: []engine.OutboundRule{{ID: "r1", TrunkIDs: []string{"1"}}},
		DIDs: map[string]engine.DID{"+493023125001": {Number: "+493023125001", TrunkID: "1", DepartmentID: "10",
			Destination: engine.Ref{Kind: engine.DestinationExtension, ID: "2"}}},
	}
	var rules []Rule
	if rule {
		rules = []Rule{serverRule(ModeAlways)}
	}
	h := newEngineHarness(t, rules, func(cfg *engine.Config) {
		cfg.Routing = engine.StaticRouting{R: routing}
		s.install(cfg)
		cfg.Asterisk = s
		cfg.Announcements = engine.AnnouncementsFunc(func(c *engine.Call, prompt string) []string { return []string{"sound:" + prompt} })
	}, func(st *Settings) { st.Stereo = false })
	b1 := h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{})
	carrier := h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{})
	carrier.CallIn("03023125001", asterisk.Party{Number: "03023125950"}, nil)
	if rule {
		h.settle()
	} else {
		h.yesOn("c1", "yes")
	}
	b1.Answer()
	h.advance(3 * time.Second)
	if len(h.recordings()) != 1 {
		t.Fatal("the call is not recorded")
	}
	if _, err := h.eng.MoveCall(t.Context(), engine.MoveRequest{CallID: "c1", ExtensionID: "2", Number: "+493023125100"}); err != nil {
		t.Fatal(err)
	}
	h.settle()
	return h, b1, carrier
}

func moveSegment(h *harness) (engine.Segment, bool) {
	rec, _ := h.journal.Get("c1")
	for _, sg := range rec.Segments {
		if sg.Kind == engine.SegmentMove {
			return sg, true
		}
	}
	return engine.Segment{}, false
}

// The person moves a call a yes records to their mobile, answers there and
// hangs up the desk phone while the move waits for the recording to stop:
// the move goes on and the call with it.
func TestAMoveGoesOnWhenTheOldPhoneHangsUpDuringTheWait(t *testing.T) {
	s := &stopHolder2{}
	h, b1, carrier := moveCall(t, s, false)
	release := s.holdStops(t, 1)
	carrier.Answer()
	s.waiting.Wait()
	b1.HangUp()
	time.Sleep(30 * time.Millisecond)
	release()
	h.advance(3 * time.Second)
	rec, _ := h.journal.Get("c1")
	if !rec.EndedAt.IsZero() || carrier.Calls() != 2 {
		t.Fatalf("the call ended with the old phone: %s, provider calls %d", rec.Outcome, carrier.Calls())
	}
	if sg, ok := moveSegment(h); !ok || sg.Result != string(engine.LegMoved) {
		t.Fatalf("the move did not happen: %+v", sg)
	}
	carrier.HangUp()
	carrier.HangUp()
	h.advance(40 * time.Second)
	h.assertClean()
}

// A move a recording refuses tells the person at the number nothing about
// the recording: they hear "try again later" and are hung up, and the
// call's record says why the move failed.
func TestARefusedMoveSaysTryLaterAndRecordsWhy(t *testing.T) {
	s := &stopHolder2{}
	h, b1, carrier := moveCall(t, s, false)
	s.failAll()
	carrier.Answer()
	h.advance(time.Second)
	if !played(h, "sound:"+engine.PromptTryLater) {
		t.Errorf("the person at the number did not hear try later: %v", h.ast.Actions())
	}
	if sg, ok := moveSegment(h); !ok || sg.Result != engine.MoveFailed || sg.Detail != engine.MoveRecordingNotStopped {
		t.Errorf("the record does not say why the move failed: %+v", sg)
	}
	h.advance(5 * time.Second)
	if carrier.Calls() != 1 || b1.Calls() != 1 {
		t.Errorf("after the prompt the number is not hung up or the call moved: provider calls %d, agent calls %d", carrier.Calls(), b1.Calls())
	}
	s.fail = nil
	carrier.HangUp()
	h.advance(40 * time.Second)
	h.assertClean()
}

// A recording by a rule goes on across a move to a phone number as one
// recording; only a yes recording stops.
func TestARuleRecordingGoesOnAcrossAMoveToANumber(t *testing.T) {
	s := &stopHolder2{}
	h, _, carrier := moveCall(t, s, true)
	carrier.Answer()
	h.advance(3 * time.Second)
	if sg, ok := moveSegment(h); !ok || sg.Result != string(engine.LegMoved) {
		t.Fatalf("the move did not happen: %+v", sg)
	}
	rows := h.recordings()
	if len(rows) != 1 || rows[0].EndedAt != nil || len(s.stops) != 0 {
		t.Fatalf("the rule's recording did not go on as one: %+v, stops %v", rows, s.stops)
	}
	carrier.HangUp()
	carrier.HangUp()
	h.advance(40 * time.Second)
	h.assertClean()
}

// An emergency call's move to a phone number never waits for a recording
// stop: with a stop of its recording held by Asterisk, the move completes
// at once (P138a).
func TestAnEmergencyCallsMoveNeverWaits(t *testing.T) {
	s := &stopHolder2{}
	rule := serverRule(ModeAlways, func(r *Rule) { r.Direction, r.AllowControl = DirectionEmergency, true })
	h := newEngineHarness(t, []Rule{rule}, waitConfig(t, s, nil), func(set *Settings) { set.Stereo = false })
	caller := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
	carrier := h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{})
	caller.Dial(emergencyNumber)
	h.settle()
	carrier.Answer() // the emergency service
	h.advance(5 * time.Second)
	if rec, _ := h.journal.Get("c1"); !rec.Emergency || len(h.recordings()) != 1 {
		t.Fatal("no recorded emergency call")
	}
	// Someone who is not on the call does not touch its recording
	if _, err := h.svc.Control(t.Context(), h.eng.WithCall, "c1", ActionStop, "", 7); !errors.Is(err, engine.ErrEmergencyCall) {
		t.Fatalf("stopping it from outside the call: %v", err)
	}
	release := s.holdStops(t, 1)
	stopped := make(chan error, 1)
	go func() {
		_, err := h.svc.Control(t.Context(), h.eng.WithCall, "c1", ActionStop, "1", 7)
		stopped <- err
	}()
	s.waiting.Wait()
	if _, err := h.eng.MoveCall(t.Context(), engine.MoveRequest{CallID: "c1", ExtensionID: "1", Number: "+493023125100"}); err != nil {
		t.Fatal(err)
	}
	// The engine runs on; only Sync would wait for the held stop
	eventually(t, "the mobile rings", func() bool { return carrier.Calls() == 2 })
	carrier.Answer()
	eventually(t, "the move completes while the stop is held", func() bool {
		rec, _ := h.journal.Get("c1")
		for _, sg := range rec.Segments {
			if sg.Kind == engine.SegmentMove && sg.Result == string(engine.LegMoved) {
				return true
			}
		}
		return false
	})
	release()
	<-stopped
	carrier.HangUp()
	carrier.HangUp()
	h.advance(40 * time.Second)
}
