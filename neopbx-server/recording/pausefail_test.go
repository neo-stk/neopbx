package recording

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// muteFailer is an Asterisk that silences no recording while fails is set, and
// ends no silence while unmuteFails is.
type muteFailer struct {
	asterisk.Recordings
	fails, unmuteFails bool
	// waits: Asterisk has not begun the recording
	waits bool
}

func (m *muteFailer) UnmuteRecording(ctx context.Context, name string) error {
	if m.unmuteFails {
		return errors.New("recording unmute failed")
	}
	return m.Recordings.UnmuteRecording(ctx, name)
}

func (m *muteFailer) MuteRecording(ctx context.Context, name string) error {
	if m.waits {
		return asterisk.NewError("mute recording", asterisk.ErrConflict, "Recording not in session")
	}
	if m.fails {
		return errors.New("recording mute failed")
	}
	return m.Recordings.MuteRecording(ctx, name)
}

// A recording Asterisk does not silence is never called paused: it stops, its
// file ends there, and the call hears that it stopped, or that it could not
// be stopped either (#2889). It starts again only when somebody asks for it.
func TestAPauseAsteriskDoesNotCarryOutStopsTheRecording(t *testing.T) {
	for _, tc := range []struct {
		name              string
		stereo, byKeys    bool
		stopFails, secret bool
		says              string
		err               error
	}{
		{name: "mixed", says: "recording.stopped", err: ErrPauseFailed},
		{name: "stereo", stereo: true, says: "recording.stopped", err: ErrPauseFailed},
		{name: "with the dial code", byKeys: true, says: "recording.stopped"},
		{name: "and no stop either", stopFails: true, says: "recording.not_stopped", err: ErrStopFailed},
		{name: "while a door's code goes out", secret: true, says: "recording.stopped"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stops := &stopFailer{}
			h := newEngineHarness(t, []Rule{serverRule(ModeAlways)}, stops.install, func(set *Settings) { set.Stereo = tc.stereo })
			m := &muteFailer{Recordings: h.ast}
			h.svc.SetPort(m)
			caller := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
			agent := h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
			caller.Dial("202")
			h.advance(5 * time.Second)
			started := len(stops.names)
			m.fails = true
			if tc.stopFails {
				stops.failAll()
			}
			switch {
			case tc.secret:
				if err := h.eng.WithCall(t.Context(), "c1", func(c *engine.Call) error {
					c.Companion(CompanionName).(*recorder).SecretTones(c, true)
					return nil
				}); err != nil {
					t.Fatal(err)
				}
			case tc.byKeys:
				agent.SendDTMF(DefaultSettings().PauseCode)
			default:
				if _, err := h.svc.Control(t.Context(), h.eng.WithCall, "c1", ActionPause, "1", 0); !errors.Is(err, tc.err) {
					t.Errorf("the pause answered %v, want %v", err, tc.err)
				}
			}
			h.advance(5 * time.Second)
			if st, err := h.svc.CallState(t.Context(), h.eng.WithCall, "c1", "1"); err != nil || st.Recording || st.Paused {
				t.Errorf("the state is %+v %v", st, err)
			}
			if !played(h, tc.says) || played(h, "recording.paused") {
				t.Errorf("the call did not hear %s, or heard that it is paused: %v", tc.says, played(h, "recording.paused"))
			}
			if n := len(h.segments("c1", "recording_paused")); n != 0 {
				t.Errorf("the journal has %d pauses", n)
			}
			if !caller.TalksTo(agent) || len(stops.names) != started {
				t.Errorf("the call goes on: %v, %d recordings, before %d", caller.TalksTo(agent), len(stops.names), started)
			}
			stops.fail, m.fails = nil, false
			caller.HangUp()
			h.advance(40 * time.Second)
			if rows := h.recordings(); len(rows) != 1 || rows[0].DurationMS > 6000 {
				t.Errorf("the file goes on after the pause was asked for: %+v", rows)
			}
			h.assertClean()
		})
	}
}

// A track that starts while its recording is paused is silenced then; when
// Asterisk does not do it, the recording stops and the call hears it.
func TestATrackThatIsNotSilencedAtItsStartStopsTheRecording(t *testing.T) {
	h := newHarness(t, []Rule{serverRule(ModeAlways)}, func(set *Settings) { set.Stereo = false })
	m := &muteFailer{Recordings: h.ast}
	h.svc.SetPort(m)
	caller := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
	h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
	caller.Dial("202")
	h.advance(5 * time.Second)
	m.fails = true
	if err := h.eng.WithCall(t.Context(), "c1", func(c *engine.Call) error {
		r := c.Companion(CompanionName).(*recorder)
		track := r.span.tracks[0]
		track.started = time.Time{} // Asterisk has not said it began
		m.waits = true
		if err := r.control(c, ActionPause, "1", 0); err != nil {
			return err
		}
		m.waits = false
		r.Event(c, nil, asterisk.RecordingStarted{At: asterisk.At{At: c.Now()}, Recording: asterisk.Recording{Name: track.name}})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	h.advance(2 * time.Second)
	if st, err := h.svc.CallState(t.Context(), h.eng.WithCall, "c1", "1"); err != nil || st.Recording || st.Paused || !played(h, "recording.stopped") {
		t.Errorf("the state is %+v %v, the call heard it: %v", st, err, played(h, "recording.stopped"))
	}
	caller.HangUp()
	h.advance(40 * time.Second)
	h.assertClean()
}

// The next server silences a paused recording again when it cannot tell that
// the former one did. When Asterisk does not carry that out, or does not say
// that the recording was heard before (a second mute would let it be heard),
// the recording stops and the call hears it (#2889).
func TestAPauseThatIsNotCarriedOutAtATakeoverStopsTheRecording(t *testing.T) {
	for _, tc := range []struct {
		name      string
		unstarted bool // the former server had not heard of the track's start
		fails     muteFailer
		stops     bool
	}{
		{name: "the mute fails", fails: muteFailer{fails: true}, stops: true},
		{name: "the unmute before it fails", fails: muteFailer{unmuteFails: true}, stops: true},
		{name: "the mute of a track that just began fails", unstarted: true, fails: muteFailer{fails: true}, stops: true},
		{name: "the unmute of a track that just began fails", unstarted: true, fails: muteFailer{unmuteFails: true}, stops: true},
		{name: "Asterisk does it", stops: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, []Rule{serverRule(ModeAlways)}, func(set *Settings) { set.Stereo = false })
			caller := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
			h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
			caller.Dial("202")
			h.advance(5 * time.Second)
			// The former server gave Asterisk the word of the pause and stopped
			// there: neither the mute nor the snapshot followed
			if err := h.eng.WithCall(t.Context(), "c1", func(c *engine.Call) error {
				r := c.Companion(CompanionName).(*recorder)
				if tc.unstarted {
					r.span.tracks[0].started = time.Time{}
					c.SnapshotChanged()
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			h.advance(time.Second)
			if err := h.eng.WithCall(t.Context(), "c1", func(c *engine.Call) error {
				r := c.Companion(CompanionName).(*recorder)
				r.span.paused, r.span.pausedAt = true, c.Now()
				r.keepWord(c)
				r.span.paused, r.span.pausedAt = false, time.Time{}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			h.stop()
			<-h.done
			svc := h.newService()
			m := tc.fails
			m.Recordings = h.ast
			svc.SetPort(&m)
			h.startWith(svc)
			h.advance(2 * time.Second)
			st, err := h.svc.CallState(t.Context(), h.eng.WithCall, "c1", "1")
			if err != nil || st.Recording == tc.stops || st.Paused == tc.stops || played(h, "recording.stopped") != tc.stops {
				t.Errorf("the state is %+v %v, the call heard of a stop: %v", st, err, played(h, "recording.stopped"))
			}
			m.fails, m.unmuteFails = false, false
			h.advance(10 * time.Second)
			caller.HangUp()
			h.advance(40 * time.Second)
			if rows := h.recordings(); len(rows) != 1 || tc.stops && rows[0].DurationMS > 7000 {
				t.Errorf("recordings %+v", rows)
			}
			h.assertClean()
		})
	}
}
