package recording

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/monitor"
)

// A supervisor who barges into a recorded call is recorded only when their
// own rule records them (P139). Without such a rule the recording ends
// when they barge in and starts again when they leave; with one it goes
// on with them in it. Listening puts no voice into the call and changes
// nothing.
func TestABargingSupervisorIsRecordedOnlyByTheirOwnRule(t *testing.T) {
	for _, tc := range []struct {
		name    string
		code    string
		ownRule bool
	}{
		{name: "barge, no rule of their own", code: "*82"},
		{name: "barge, their own rule records them", code: "*82", ownRule: true},
		{name: "listen", code: "*80"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rules := []Rule{{ID: "1", Name: "Agent", Enabled: true, AppliesTo: AppliesExtension, TargetID: "2",
				Direction: DirectionAll, Mode: ModeAlways, Announcement: AnnounceNone}}
			if tc.ownRule {
				rules = append(rules, Rule{ID: "2", Name: "Supervisor", Enabled: true, AppliesTo: AppliesExtension, TargetID: "9",
					Direction: DirectionAll, Mode: ModeAlways, Announcement: AnnounceNone})
			}
			mon := monitor.New(monitor.Options{
				Authorize: func(context.Context, string, engine.Target) error { return nil },
				Record:    func(monitor.Change) {},
			})
			codes := engine.NewDialCodes(engine.StaticDialCodes{
				{Code: "*80", Feature: monitor.FeatureListen}, {Code: "*82", Feature: monitor.FeatureBarge},
			})
			mon.RegisterFeatures(codes)
			h := newEngineHarness(t, rules, func(cfg *engine.Config) { cfg.DialCodes = codes }, func(s *Settings) { s.Stereo = false })
			mon.Attach(h.eng)
			caller := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
			agent := h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
			sup := h.phone(h.ext("9", "900", "10"), "s1", fake.Behaviour{})
			caller.Dial("202")
			h.advance(3 * time.Second)
			if !caller.TalksTo(agent) || len(h.segments("c1", "recording")) != 1 {
				t.Fatal("the call is not recorded")
			}
			sup.Dial(tc.code + "202")
			// The permission check runs outside the engine's loop
			deadline := time.Now().Add(5 * time.Second)
			for sup.Calls() == 0 || len(sup.Audible()) == 0 {
				if time.Now().After(deadline) {
					t.Fatal("the supervisor did not join")
				}
				h.settle()
				time.Sleep(10 * time.Millisecond)
			}
			joinedAt := h.clk.Now()
			h.advance(4 * time.Second)
			spans := h.segments("c1", "recording")
			switch {
			case tc.code == "*80":
				if len(spans) != 1 || !spans[0].EndedAt.IsZero() {
					t.Errorf("listening changed the recording: %+v", spans)
				}
			case tc.ownRule:
				if len(spans) != 2 || !spans[1].StartedAt.Equal(joinedAt) || !spans[1].EndedAt.IsZero() {
					t.Errorf("the supervisor's own rule does not record the barge: %+v", spans)
				}
			default:
				if len(spans) != 1 || !spans[0].EndedAt.Equal(joinedAt) {
					t.Errorf("the barge was recorded without a rule of the supervisor's own: %+v", spans)
				}
			}
			sup.HangUp()
			leftAt := h.clk.Now()
			h.advance(3 * time.Second)
			if tc.code == "*82" && !tc.ownRule {
				spans = h.segments("c1", "recording")
				if len(spans) != 2 || spans[1].StartedAt.Before(leftAt) {
					t.Errorf("the recording did not start again after the barge: %+v", spans)
				}
			}
			caller.HangUp()
			h.advance(40 * time.Second)
			h.assertClean()
		})
	}
}

// A barge waits for the recording to stop, like anyone who joins (P138):
// while Asterisk refuses the stop, the supervisor does not get into the
// call.
func TestABargeIsRefusedWhileTheRecordingCannotBeStopped(t *testing.T) {
	s := &stopFailer{}
	mon := monitor.New(monitor.Options{
		Authorize: func(context.Context, string, engine.Target) error { return nil },
		Record:    func(monitor.Change) {},
	})
	codes := engine.NewDialCodes(engine.StaticDialCodes{{Code: "*82", Feature: monitor.FeatureBarge}})
	mon.RegisterFeatures(codes)
	h := newEngineHarness(t, []Rule{serverRule(ModeAlways)}, func(cfg *engine.Config) {
		cfg.DialCodes = codes
		s.install(cfg)
	}, func(set *Settings) { set.Stereo = false })
	mon.Attach(h.eng)
	caller := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
	agent := h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
	sup := h.phone(h.ext("9", "900", "10"), "s1", fake.Behaviour{})
	caller.Dial("202")
	h.advance(3 * time.Second)
	s.failAll()
	sup.Dial("*82202")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		h.settle()
		time.Sleep(10 * time.Millisecond)
	}
	h.advance(2 * time.Second)
	if len(sup.Audible()) != 0 || len(caller.Audible()) != 1 {
		t.Errorf("the supervisor got into a call whose recording still runs: supervisor hears %v, caller hears %v", sup.Audible(), caller.Audible())
	}
	if !caller.TalksTo(agent) {
		t.Error("the call did not go on")
	}
	s.fail = nil
	sup.HangUp()
	caller.HangUp()
	h.advance(40 * time.Second)
	h.assertClean()
}
