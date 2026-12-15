package recording

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/monitor"
)

func supervisedHeld(t *testing.T, s *stopHolder2) (h *harness, mon *monitor.Service, caller, agent, sup *fake.Phone) {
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
	h = newEngineHarness(t, []Rule{agentRecorded()}, func(cfg *engine.Config) {
		cfg.DialCodes = codes
		s.install(cfg)
		cfg.Asterisk = s
	}, func(set *Settings) { set.Stereo = false })
	mon.Attach(h.eng)
	caller = h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
	agent = h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
	sup = h.phone(h.ext("9", "900", "20"), "s1", fake.Behaviour{})
	caller.Dial("202")
	h.advance(3 * time.Second)
	return h, mon, caller, agent, sup
}

// The supervisor asks for a barge and, while it waits for the recording's
// stop, for whisper: the last request wins, and the caller never hears the
// supervisor (P138b). By the keys and through the API, where the barge's
// request answers that it was replaced.
func TestTheLastModeChangeWinsWhileABargeWaits(t *testing.T) {
	for _, via := range []string{"keys", "api"} {
		t.Run(via, func(t *testing.T) {
			s := &stopHolder2{}
			h, mon, caller, _, sup := supervisedHeld(t, s)
			sup.Dial("*80202")
			joined(t, h, sup)
			h.advance(2 * time.Second)
			release := s.holdStops(t, 1)
			bargeDone := make(chan error, 1)
			if via == "keys" {
				sup.SendDTMF("6")
			} else {
				go func() { bargeDone <- mon.SetMode(context.Background(), "c2", monitor.Barge) }()
			}
			s.waiting.Wait()
			if via == "keys" {
				sup.SendDTMF("5")
				time.Sleep(50 * time.Millisecond)
			} else if err := mon.SetMode(context.Background(), "c2", monitor.Whisper); err != nil {
				t.Fatalf("whisper: %v", err)
			}
			release()
			if via == "api" {
				if err := <-bargeDone; !errors.Is(err, monitor.ErrReplaced) {
					t.Errorf("the replaced barge answers %v", err)
				}
			}
			h.advance(2 * time.Second)
			sessions, _ := mon.Sessions(t.Context())
			mode := monitor.Mode("")
			if len(sessions) == 1 {
				mode = sessions[0].Mode
			}
			t.Logf("final mode %q; caller hears %v", mode, caller.Audible())
			if mode != monitor.Whisper || strings.Contains(strings.Join(caller.Audible(), ","), "s1") {
				t.Errorf("the supervisor asked for whisper last, but the session is %q and the caller hears them: %v", mode, caller.Audible())
			}
			sup.HangUp()
			caller.HangUp()
			h.advance(40 * time.Second)
			h.assertClean()
		})
	}
}

// A supervisor listens to a call that becomes an emergency call by a
// merge: the session ends at once, as one is refused at the start
// (P138b), and the supervisor hears why.
func TestASessionEndsWhenItsCallBecomesAnEmergencyCall(t *testing.T) {
	s := &stopHolder2{}
	mon := monitor.New(monitor.Options{
		Authorize: func(context.Context, string, engine.Target) error { return nil },
		Record:    func(monitor.Change) {},
		Media:     func(c *engine.Call, key string) []string { return []string{"sound:" + key} },
	})
	codes := engine.NewDialCodes(engine.StaticDialCodes{{Code: "*80", Feature: monitor.FeatureListen}})
	mon.RegisterFeatures(codes)
	emergency := waitConfig(t, s, nil)
	h := newEngineHarness(t, nil, func(cfg *engine.Config) {
		emergency(cfg)
		cfg.DialCodes = codes
	}, func(set *Settings) { set.Stereo = false })
	mon.Attach(h.eng)
	caller := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
	agent := h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
	sup := h.phone(h.ext("9", "900", "20"), "s1", fake.Behaviour{})
	service := h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
	caller.Dial("202")
	h.advance(3 * time.Second)
	sup.Dial("*80202")
	joined(t, h, sup)
	agent.Hold()
	agent.Dial(emergencyNumber)
	h.advance(5 * time.Second)
	if err := h.eng.Merge(t.Context(), "c1", "c3", "2"); err != nil {
		t.Fatal(err)
	}
	h.advance(time.Second)
	if rec, _ := h.journal.Get("c1"); !rec.Emergency {
		t.Fatal("the merged call is no emergency call")
	}
	if !played(h, "sound:"+monitor.PromptRefused) || len(sup.Audible()) != 0 {
		t.Errorf("the supervisor still listens to an emergency call: hears %v", sup.Audible())
	}
	h.advance(10 * time.Second)
	if sup.Calls() != 0 {
		t.Error("the session did not end")
	}
	service.HangUp()
	caller.HangUp()
	agent.HangUp()
	h.advance(40 * time.Second)
	h.assertClean()
}

// A barge asked through the API whose request ends while it waits for the
// recording's stop is not carried out: the API answers its context's error
// and the supervisor goes on listening (P138b).
func TestABargeWhoseRequestGivesUpIsNotCarriedOut(t *testing.T) {
	s := &stopHolder2{}
	h, mon, caller, _, sup := supervisedHeld(t, s)
	sup.Dial("*80202")
	joined(t, h, sup)
	h.advance(2 * time.Second)
	release := s.holdStops(t, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if err := mon.SetMode(ctx, "c2", monitor.Barge); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("the API answered %v, not that it gave up", err)
	}
	release()
	h.advance(2 * time.Second)
	sessions, _ := mon.Sessions(t.Context())
	if len(sessions) != 1 || sessions[0].Mode != monitor.Listen || strings.Contains(strings.Join(caller.Audible(), ","), "s1") {
		t.Errorf("the barge went ahead after its request gave up: %+v, caller hears %v", sessions, caller.Audible())
	}
	sup.HangUp()
	caller.HangUp()
	h.advance(40 * time.Second)
	h.assertClean()
}
