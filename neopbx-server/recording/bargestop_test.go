package recording

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/monitor"
)

// supervised is a harness with the monitor's dial codes, a caller (201),
// an agent (202) whose rule records every call, and a supervisor (900).
func supervised(t *testing.T, s *stopFailer, agentRule Rule) (h *harness, mon *monitor.Service, caller, agent, sup *fake.Phone) {
	t.Helper()
	mon = monitor.New(monitor.Options{
		Authorize: func(context.Context, string, engine.Target) error { return nil },
		Record:    func(monitor.Change) {},
		Media:     func(c *engine.Call, key string) []string { return []string{"sound:" + key} },
	})
	codes := engine.NewDialCodes(engine.StaticDialCodes{
		{Code: "*80", Feature: monitor.FeatureListen}, {Code: "*82", Feature: monitor.FeatureBarge},
	})
	mon.RegisterFeatures(codes)
	h = newEngineHarness(t, []Rule{agentRule}, func(cfg *engine.Config) {
		cfg.DialCodes = codes
		s.install(cfg)
	}, func(set *Settings) { set.Stereo = false })
	mon.Attach(h.eng)
	caller = h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
	agent = h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
	sup = h.phone(h.ext("9", "900", "20"), "s1", fake.Behaviour{})
	caller.Dial("202")
	h.advance(3 * time.Second)
	if !caller.TalksTo(agent) || len(h.segments("c1", "recording")) != 1 {
		t.Fatal("the call is not recorded")
	}
	return h, mon, caller, agent, sup
}

// joined waits for the supervisor's session: the permission check runs
// outside the engine's loop.
func joined(t *testing.T, h *harness, sup *fake.Phone) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for sup.Calls() == 0 || len(sup.Audible()) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the supervisor did not join")
		}
		h.settle()
		time.Sleep(10 * time.Millisecond)
	}
}

// playedTo reports whether media played on a channel of the call.
func playedTo(h *harness, callID, media string) bool {
	for _, a := range h.ast.Actions() {
		if strings.HasPrefix(a, "play ") && strings.Contains(a, " "+callID) && strings.Contains(a, media) {
			return true
		}
	}
	return false
}

func agentRecorded() Rule {
	return Rule{ID: "1", Name: "Agent", Enabled: true, AppliesTo: AppliesExtension, TargetID: "2",
		Direction: DirectionAll, Mode: ModeAlways, Announcement: AnnounceNone, AllowControl: true}
}

// A barge the call's recording refuses, because Asterisk does not stop it,
// is told to the supervisor only: the call hears nothing, and a supervisor
// who listened keeps listening (P138a). Through the key 6, through the API
// and with *82 from the start.
func TestARefusedBargeIsToldToTheSupervisorOnly(t *testing.T) {
	for _, how := range []string{"key", "api", "dial code"} {
		t.Run(how, func(t *testing.T) {
			s := &stopFailer{}
			h, mon, caller, agent, sup := supervised(t, s, agentRecorded())
			if how != "dial code" {
				sup.Dial("*80202")
				joined(t, h, sup)
				h.advance(2 * time.Second)
			}
			s.failAll()
			switch how {
			case "key":
				sup.SendDTMF("6")
			case "api":
				if err := mon.SetMode(t.Context(), "c2", monitor.Barge); !errors.Is(err, engine.ErrRecordingNotStopped) {
					t.Errorf("the API answers %v", err)
				}
			case "dial code":
				sup.Dial("*82202")
				deadline := time.Now().Add(5 * time.Second)
				for !played(h, "sound:"+monitor.PromptRefused) && time.Now().Before(deadline) {
					h.settle()
					time.Sleep(10 * time.Millisecond)
				}
			}
			h.advance(2 * time.Second)
			if played(h, "sound:recording.not_stopped") {
				t.Error("the call listened to heard about its recording")
			}
			if !played(h, "sound:"+monitor.PromptRefused) || playedTo(h, "c1", monitor.PromptRefused) {
				t.Error("the supervisor was not told, or the call was")
			}
			if !caller.TalksTo(agent) {
				t.Error("the call did not go on")
			}
			if how != "dial code" {
				if sup.Calls() != 1 || len(sup.Audible()) == 0 {
					t.Error("the refused barge ended the supervisor's listening")
				}
				if strings.Contains(strings.Join(caller.Audible(), ","), "s1") {
					t.Error("the caller hears the supervisor")
				}
			}
			s.fail = nil
			sup.HangUp()
			caller.HangUp()
			h.advance(40 * time.Second)
			h.assertClean()
		})
	}
}

// A recording the agent paused stays paused when a supervisor barges in
// and leaves again; the agent resumes it (P138a).
func TestAPausedRecordingStaysPausedThroughABarge(t *testing.T) {
	s := &stopFailer{}
	h, _, caller, agent, sup := supervised(t, s, agentRecorded())
	if _, err := h.svc.Control(t.Context(), h.eng.WithCall, "c1", ActionPause, "2", 0); err != nil {
		t.Fatal(err)
	}
	h.advance(time.Second)
	records := h.ast.Count("record npr-")
	sup.Dial("*82202")
	joined(t, h, sup)
	h.advance(2 * time.Second)
	sup.HangUp()
	h.advance(3 * time.Second)
	if st, _ := h.svc.CallState(t.Context(), h.eng.WithCall, "c1", "2"); !st.Recording || !st.Paused || h.ast.Count("record npr-") != records {
		t.Fatalf("the recording is not paused after the barge: %+v", st)
	}
	agent.SendDTMF("*2")
	h.advance(2 * time.Second)
	if st, _ := h.svc.CallState(t.Context(), h.eng.WithCall, "c1", "2"); !st.Recording || st.Paused {
		t.Errorf("the agent could not resume: %+v", st)
	}
	caller.HangUp()
	h.advance(40 * time.Second)
	h.assertClean()
}

// While a supervisor whom no rule of their own records barges in, nobody
// starts a recording on demand: it answers not allowed and starts nothing,
// also once the barge is over (P139).
func TestNoRecordingStartsOnDemandDuringABarge(t *testing.T) {
	s := &stopFailer{}
	onDemand := Rule{ID: "1", Name: "Agent", Enabled: true, AppliesTo: AppliesExtension, TargetID: "2",
		Direction: DirectionAll, Mode: ModeOnDemand, Announcement: AnnounceNone}
	mon := monitor.New(monitor.Options{
		Authorize: func(context.Context, string, engine.Target) error { return nil },
		Record:    func(monitor.Change) {},
	})
	codes := engine.NewDialCodes(engine.StaticDialCodes{{Code: "*82", Feature: monitor.FeatureBarge}})
	mon.RegisterFeatures(codes)
	h := newEngineHarness(t, []Rule{onDemand}, func(cfg *engine.Config) {
		cfg.DialCodes = codes
		s.install(cfg)
	}, func(set *Settings) { set.Stereo = false })
	mon.Attach(h.eng)
	caller := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
	agent := h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
	sup := h.phone(h.ext("9", "900", "20"), "s1", fake.Behaviour{})
	caller.Dial("202")
	h.advance(3 * time.Second)
	sup.Dial("*82202")
	joined(t, h, sup)
	if _, err := h.svc.Control(t.Context(), h.eng.WithCall, "c1", ActionStart, "2", 0); !errors.Is(err, ErrNotAllowed) {
		t.Errorf("a start during the barge answers %v", err)
	}
	agent.SendDTMF("*1")
	h.advance(2 * time.Second)
	if n := h.ast.Count("record npr-"); n != 0 {
		t.Errorf("a recording started during the barge: %v", h.ast.Actions())
	}
	sup.HangUp()
	h.advance(3 * time.Second)
	if n := h.ast.Count("record npr-"); n != 0 {
		t.Errorf("a start asked for during the barge ran after it: %v", h.ast.Actions())
	}
	caller.HangUp()
	h.advance(40 * time.Second)
	h.assertClean()
}
