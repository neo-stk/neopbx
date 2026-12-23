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
)

// goneTracks is an Asterisk that lost the recordings: an unmute finds none.
type goneTracks struct{ asterisk.Recordings }

func (goneTracks) UnmuteRecording(context.Context, string) error { return asterisk.ErrNotFound }

// A recording Asterisk does not let go on is never called running again: it
// stops, its file ends there with the pause to its end, and the call hears that
// it stopped, or that it could not be stopped either (#2899).
func TestAResumeAsteriskDoesNotCarryOutStopsTheRecording(t *testing.T) {
	for _, tc := range []struct {
		name            string
		stereo, byKeys  bool
		stopFails, gone bool
		// secret: the resume comes while a door's code goes out, so Asterisk is
		// asked once that is over
		secret bool
		says   string
		err    error
	}{
		{name: "mixed", says: "recording.stopped", err: ErrResumeFailed},
		{name: "stereo", stereo: true, says: "recording.stopped", err: ErrResumeFailed},
		{name: "with the dial code", byKeys: true, says: "recording.stopped"},
		{name: "and no stop either", stopFails: true, says: "recording.not_stopped", err: ErrStopFailed},
		{name: "Asterisk has the recording no more", gone: true, says: "recording.stopped", err: ErrResumeFailed},
		{name: "after a door's code", secret: true, says: "recording.stopped"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stops := &stopFailer{}
			h := newEngineHarness(t, []Rule{serverRule(ModeAlways)}, stops.install, func(set *Settings) { set.Stereo = tc.stereo })
			m := &muteFailer{Recordings: h.ast}
			h.svc.SetPort(m)
			caller := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
			agent := h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
			caller.Dial("202")
			h.advance(5 * time.Second) // recorded for four
			started := len(stops.names)
			h.control(ActionPause)
			h.advance(3 * time.Second)
			secret := func(on bool) {
				t.Helper()
				if err := h.eng.WithCall(t.Context(), "c1", func(c *engine.Call) error {
					c.Companion(CompanionName).(*recorder).SecretTones(c, on)
					return nil
				}); err != nil {
					t.Fatal(err)
				}
			}
			m.unmuteFails = true
			if tc.gone {
				h.svc.SetPort(goneTracks{h.ast})
			}
			if tc.stopFails {
				stops.failAll()
			}
			switch {
			case tc.secret:
				secret(true)
				h.control(ActionResume)
				h.settle()
				if played(h, "recording.resumed") {
					t.Error("the call hears that it goes on while it is silent for the code")
				}
				secret(false)
			case tc.byKeys:
				agent.SendDTMF(DefaultSettings().PauseCode)
			default:
				if _, err := h.svc.Control(t.Context(), h.eng.WithCall, "c1", ActionResume, "1", 0); !errors.Is(err, tc.err) {
					t.Errorf("the resume answered %v, want %v", err, tc.err)
				}
			}
			h.advance(5 * time.Second)
			if st, err := h.svc.CallState(t.Context(), h.eng.WithCall, "c1", "1"); err != nil || st.Recording || st.Paused {
				t.Errorf("the state is %+v %v", st, err)
			}
			if !played(h, tc.says) || played(h, "recording.resumed") {
				t.Errorf("the call did not hear %s, or heard that it goes on: %v", tc.says, played(h, "recording.resumed"))
			}
			if !caller.TalksTo(agent) || len(stops.names) != started {
				t.Errorf("the call goes on: %v, %d recordings, before %d", caller.TalksTo(agent), len(stops.names), started)
			}
			h.svc.SetPort(h.ast)
			stops.fail, m.unmuteFails = nil, false
			caller.HangUp()
			h.advance(40 * time.Second)
			rows := h.recordings()
			if len(rows) != 1 || rows[0].DurationMS != 7000 || rows[0].PausedMS != 3000 || len(rows[0].Pauses) != 1 {
				t.Errorf("want one file of seven seconds, the last three a pause: %+v", rows)
			}
			if segs := h.segments("c1", "recording_paused"); len(segs) != 1 || !tc.secret && segs[0].Result != "stopped" {
				t.Errorf("the journal's pause %+v", segs)
			}
			h.assertClean()
		})
	}
}

// A pause that waits for a recording of its own (the parties changed) ends with
// a start: when Asterisk refuses it, nobody hears that the recording goes on.
func TestAResumeWhoseRecordingDoesNotStartSaysSo(t *testing.T) {
	stops := &stopFailer{}
	h := newEngineHarness(t, []Rule{serverRule(ModeAlways)}, stops.install, func(set *Settings) { set.Stereo = false })
	caller := h.callUp()
	h.advance(5 * time.Second)
	h.control(ActionPause)
	if err := h.eng.WithCall(t.Context(), "c1", func(c *engine.Call) error {
		r := c.Companion(CompanionName).(*recorder)
		r.endSpan(c, "parties_changed")
		r.restart = &restartAfterStop{}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	h.advance(2 * time.Second)
	if st, err := h.svc.CallState(t.Context(), h.eng.WithCall, "c1", "1"); err != nil || !st.Paused {
		t.Fatalf("not held: %+v %v", st, err)
	}
	stops.noRecord = true
	if _, err := h.svc.Control(t.Context(), h.eng.WithCall, "c1", ActionResume, "1", 0); !errors.Is(err, ErrResumeFailed) {
		t.Errorf("the resume answered %v", err)
	}
	h.advance(2 * time.Second)
	if st, err := h.svc.CallState(t.Context(), h.eng.WithCall, "c1", "1"); err != nil || st.Recording || played(h, "recording.resumed") || !played(h, "recording.stopped") {
		t.Errorf("the state is %+v %v, heard resumed %v, stopped %v", st, err, played(h, "recording.resumed"), played(h, "recording.stopped"))
	}
	caller.HangUp()
	h.advance(5 * time.Second)
	h.assertClean()
}

// The next server lets a recording go on that somebody resumed right before the
// restart, or that was silent for a door's code. When Asterisk does not, the
// recording stops and the call hears it. One nobody had silenced goes on.
func TestAResumeThatIsNotCarriedOutAtATakeoverStopsTheRecording(t *testing.T) {
	for _, paused := range []bool{true, false} {
		h := newHarness(t, []Rule{serverRule(ModeAlways)}, func(set *Settings) { set.Stereo = false })
		caller := h.callUp()
		h.advance(5 * time.Second)
		if paused {
			h.control(ActionPause)
			h.advance(2 * time.Second)
			// The former server gave Asterisk the word of the resume and
			// stopped there
			if err := h.eng.WithCall(t.Context(), "c1", func(c *engine.Call) error {
				r := c.Companion(CompanionName).(*recorder)
				r.span.paused = false
				r.keepWord(c)
				r.span.paused = true
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		}
		h.stop()
		<-h.done
		svc := h.newService()
		m := &muteFailer{Recordings: h.ast, unmuteFails: true}
		svc.SetPort(m)
		h.startWith(svc)
		h.advance(2 * time.Second)
		st, err := h.svc.CallState(t.Context(), h.eng.WithCall, "c1", "1")
		if err != nil || st.Recording == paused || played(h, "recording.stopped") != paused {
			t.Errorf("paused before %v: the state is %+v %v, the call heard of a stop: %v", paused, st, err, played(h, "recording.stopped"))
		}
		m.unmuteFails = false
		caller.HangUp()
		h.advance(40 * time.Second)
		h.assertClean()
	}
}

// A recording resumed while a door's code goes out is heard again after it: the
// call hears that it goes on then, once.
func TestAResumeDuringADoorsCodeIsToldAfterIt(t *testing.T) {
	h := newHarness(t, []Rule{serverRule(ModeAlways)}, func(set *Settings) { set.Stereo = false })
	caller := h.callUp()
	h.advance(5 * time.Second)
	h.control(ActionPause)
	secret := func(on bool) {
		t.Helper()
		if err := h.eng.WithCall(t.Context(), "c1", func(c *engine.Call) error {
			c.Companion(CompanionName).(*recorder).SecretTones(c, on)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		secret(true)
		if st, err := h.svc.CallState(t.Context(), h.eng.WithCall, "c1", "1"); err == nil && st.Paused {
			h.control(ActionResume)
		}
		secret(false)
		h.advance(time.Second)
	}
	told := 0
	for _, a := range h.ast.Actions() {
		if strings.HasPrefix(a, "play") && strings.Contains(a, "sound:recording.resumed") {
			told++
		}
	}
	if st, err := h.svc.CallState(t.Context(), h.eng.WithCall, "c1", "1"); err != nil || !st.Recording || st.Paused || told != 1 {
		t.Errorf("the state is %+v %v, and the call heard %d times that it goes on", st, err, told)
	}
	caller.HangUp()
	h.advance(5 * time.Second)
	h.assertClean()
}
