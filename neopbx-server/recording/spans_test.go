package recording

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// parkNumbers lets the harness's directory reach the park slots.
type parkNumbers struct {
	engine.Directory
	slots engine.StaticParkSlots
}

func (d parkNumbers) ResolveNumber(ctx context.Context, number string) (engine.Destination, error) {
	if ref, ok := engine.ResolveParkNumber(number, engine.DefaultParkCodes, d.slots); ok {
		return engine.Destination{Kind: ref.Kind, ID: ref.ID, Number: number}, nil
	}
	return d.Directory.ResolveNumber(ctx, number)
}

func withParking(probe *recordingProbe) func(*engine.Config) {
	slots := engine.StaticParkSlots{{ID: "s1", Number: "701", Name: "Front desk", Timeout: time.Minute}}
	return func(cfg *engine.Config) {
		if probe != nil {
			probe.install(cfg)
		}
		cfg.Parking = &engine.Parking{Source: slots}
		cfg.Directory = parkNumbers{Directory: cfg.Directory, slots: slots}
	}
}

// Parking separates the parties: the recording of their conversation ends
// then, not when someone takes the call from the slot, so the hold music
// and the wait are not in it.
func TestARecordingEndsWhenTheCallIsParked(t *testing.T) {
	for _, basis := range []string{"rule", "consent"} {
		for _, stereo := range []bool{false, true} {
			name := basis + "/mono"
			if stereo {
				name = basis + "/stereo"
			}
			t.Run(name, func(t *testing.T) {
				var rules []Rule
				if basis == "rule" {
					rules = []Rule{serverRule(ModeAlways)}
				}
				h := newEngineHarness(t, rules, withParking(nil), func(s *Settings) { s.Stereo = stereo })
				caller := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
				agent := h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
				taker := h.phone(h.ext("3", "203", "10"), "c1", fake.Behaviour{})
				caller.Dial("202")
				if basis == "consent" {
					h.flowAnswer("yes", engine.Ref{})
				}
				h.advance(5 * time.Second)
				if !caller.TalksTo(agent) || !h.ast.Did("record") {
					t.Fatal("the first conversation is not recorded")
				}
				parked := h.clk.Now()
				if !agent.Transfer("701") {
					t.Fatal("the agent could not park the call")
				}
				h.advance(6 * time.Second)
				if caller.Hears() != "moh" {
					t.Fatalf("the parked caller hears %q", caller.Hears())
				}
				taker.Dial("701")
				h.advance(3 * time.Second)
				if !caller.TalksTo(taker) {
					t.Fatal("the call was not taken from the slot")
				}
				caller.HangUp()
				h.advance(40 * time.Second)
				spans := h.segments("c1", "recording")
				if len(spans) == 0 || !spans[0].EndedAt.Equal(parked) {
					t.Fatalf("the first recording should end at %v when the call is parked: %+v", parked, spans)
				}
				var first *Row
				rows := h.recordings()
				for i := range rows {
					if rows[i].ID == spans[0].RecordingID {
						first = &rows[i]
					}
				}
				if first == nil {
					t.Fatalf("no file for the first recording: %+v", rows)
				}
				if want := parked.Sub(spans[0].StartedAt).Milliseconds(); first.DurationMS != want {
					t.Errorf("the first recording lasts %d ms, the conversation %d ms", first.DurationMS, want)
				}
				h.assertClean()
			})
		}
	}
}

// A stop Asterisk refuses is tried again. When the recorder still runs,
// the call goes on to the survey all the same, and the file holds the
// conversation only.
func TestAStopFailureDoesNotRecordTheSurvey(t *testing.T) {
	for _, basis := range []string{"rule", "consent"} {
		for _, failures := range []int{1, 100} {
			name := basis + "/retried"
			if failures > 1 {
				name = basis + "/unavailable"
			}
			t.Run(name, func(t *testing.T) {
				probe := &recordingProbe{failures: failures}
				var rules []Rule
				if basis == "rule" {
					rules = []Rule{serverRule(ModeAlways)}
				}
				h := newEngineHarness(t, rules, func(cfg *engine.Config) {
					probe.install(cfg)
					cfg.Destinations = engine.NewDestinations(cfg.RingTimeout)
					cfg.Destinations.Register("survey", engine.ResolverFunc(func(*engine.Call, engine.Ref) (engine.Application, error) {
						return &survey{}, nil
					}))
				}, func(s *Settings) { s.Stereo = false })
				caller := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
				agent := h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
				caller.Dial("202")
				answer := ""
				if basis == "consent" {
					answer = "yes"
				}
				h.flowAnswer(answer, engine.Ref{Kind: "survey", ID: "1"})
				h.advance(5 * time.Second)
				if !caller.TalksTo(agent) || !probe.live {
					t.Fatal("the conversation is not recorded")
				}
				agent.HangUp()
				h.advance(3 * time.Second)
				if probe.stops != 2 {
					t.Errorf("%d stop attempts, want 2", probe.stops)
				}
				// A party who leaves ends nothing: the survey runs also when
				// the recorder could not be stopped, and the file still ends
				// with the conversation
				if !played(h, "sound:survey") || caller.Calls() != 1 {
					t.Errorf("the survey did not run: calls %d, %v", caller.Calls(), h.ast.Actions())
				}
				caller.HangUp()
				h.advance(40 * time.Second)
				rows := h.recordings()
				if len(rows) != 1 {
					t.Fatalf("%d recordings, want 1", len(rows))
				}
				info, audio := h.file(rows[0])
				if want := 4 * info.Rate; len(audio) != want {
					t.Errorf("the file holds %d samples, the conversation %d", len(audio), want)
				}
				h.assertClean()
			})
		}
	}
}

// A caller who said no is joined into a consultation a rule records: the
// consultation's mix ends before the caller is in the bridge.
func TestARefusingCallerJoinedIntoARecordedCallIsNotInItsMix(t *testing.T) {
	probe := &recordingProbe{}
	h := newEngineHarness(t, []Rule{serverRule(ModeAlways)}, probe.install, func(s *Settings) { s.Stereo = false })
	caller := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
	agent := h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
	h.phone(h.ext("3", "203", "10"), "c1", fake.Behaviour{AnswerAfter: time.Second})
	caller.Dial("202")
	h.flowAnswer("no", engine.Ref{})
	h.advance(3 * time.Second)
	if h.ast.Did("record") {
		t.Fatal("recorded the caller who said no")
	}
	agent.Hold()
	agent.Dial("203")
	h.advance(5 * time.Second)
	if !probe.live {
		t.Fatal("the consultation is not recorded")
	}
	joined := h.clk.Now()
	if err := h.eng.JoinCalls(t.Context(), "c2", "c1", "2"); err != nil {
		t.Fatal(err)
	}
	h.advance(5 * time.Second)
	caller.HangUp()
	h.advance(40 * time.Second)
	if probe.overlap {
		t.Error("the consultation was still recorded when the caller who said no joined it")
	}
	rows := h.recordings()
	spans := h.segments("c2", "recording")
	if len(rows) != 1 || len(spans) != 1 || !spans[0].EndedAt.Equal(joined) {
		t.Fatalf("want the consultation only, ending at %v: %+v", joined, spans)
	}
	if want := joined.Sub(spans[0].StartedAt).Milliseconds(); rows[0].DurationMS != want {
		t.Errorf("the consultation's file lasts %d ms, the consultation %d ms", rows[0].DurationMS, want)
	}
	h.assertClean()
}

// played reports whether the call played a medium of that name.
func played(h *harness, media string) bool {
	for _, a := range h.ast.Actions() {
		if strings.HasPrefix(a, "play ") && strings.Contains(a, media) {
			return true
		}
	}
	return false
}

// recording reads the row of a recording by its id.
func (h *harness) recording(id string) Row {
	h.t.Helper()
	for _, r := range h.recordings() {
		if r.ID == id {
			return r
		}
	}
	h.t.Fatalf("no recording %s", id)
	return Row{}
}
