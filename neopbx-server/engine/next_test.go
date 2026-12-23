package engine

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// announce is a small application of the kind voicemail will be: it
// answers, plays a prompt and hangs up when the prompt is over.
type announce struct {
	media    string
	playback asterisk.PlaybackID
	finished bool
}

func (a *announce) Name() string { return "announce" }

func (a *announce) Enter(c *Call) {
	if err := c.Answer(); err != nil {
		c.End(OutcomeFailed, EndedBySystem, asterisk.CauseFailure)
		return
	}
	id, err := c.Play(c.Caller(), a.media)
	if err != nil {
		c.End(OutcomeFailed, EndedBySystem, asterisk.CauseFailure)
		return
	}
	a.playback = id
}

func (a *announce) Event(c *Call, leg *Leg, ev asterisk.Event) {
	if f, ok := ev.(asterisk.PlaybackFinished); ok && f.Playback.ID == a.playback {
		a.finished = true
		c.End(OutcomeNoAnswer, EndedBySystem, asterisk.CauseNormal)
	}
}

func (a *announce) Timer(c *Call, name string) {}
func (a *announce) Leave(c *Call)              {}

func TestNextSendsTheCallOnWhenTheRingingGivesUp(t *testing.T) {
	var seen []Outcome
	app := &announce{media: "sound:vm-nobodyavail"}
	h := newHarness(t, func(cfg *Config) {
		cfg.Next = func(c *Call, o Outcome) Application {
			seen = append(seen, o)
			if o == OutcomeNoAnswer {
				return app
			}
			return nil
		}
	})
	alice := h.user("alice", "201", "Alice")
	bob := h.user("bob", "202", "Bob")
	a1 := h.device(alice, "a1", fake.Behaviour{})
	b1 := h.device(bob, "b1", fake.Behaviour{})
	ch := a1.Dial("202")
	h.advance(30 * time.Second)
	if b1.Ringing() {
		t.Fatal("b1 still rings after the call moved on")
	}
	if !h.ast.Did("answer "+string(ch)) || !h.ast.Did("play c1-p2 channel:"+string(ch)+" sound:vm-nobodyavail") {
		t.Fatalf("announcement not played: %v", h.ast.Actions())
	}
	if a1.Calls() != 1 {
		t.Fatal("call ended before the announcement was over")
	}
	h.advance(2 * time.Second) // the fake plays each media for two seconds
	if !app.finished || a1.Calls() != 0 {
		t.Fatalf("call did not end after the announcement (finished %v)", app.finished)
	}
	if len(seen) != 1 || seen[0] != OutcomeNoAnswer {
		t.Errorf("Next saw %v", seen)
	}
	h.assertClean()
}

// recordUntilHash answers, records the caller and stops when the caller
// presses #, the way a greeting is recorded.
type recordUntilHash struct {
	name     string
	duration time.Duration
}

func (r *recordUntilHash) Name() string { return "record_until_hash" }

func (r *recordUntilHash) Enter(c *Call) {
	c.Answer()
	if err := c.StartRecording(c.Caller(), asterisk.RecordRequest{Name: r.name, Format: "wav"}); err != nil {
		c.End(OutcomeFailed, EndedBySystem, asterisk.CauseFailure)
	}
}

func (r *recordUntilHash) Event(c *Call, leg *Leg, ev asterisk.Event) {
	switch ev := ev.(type) {
	case asterisk.ChannelDTMF:
		if ev.Digit == "#" {
			c.Do("stop recording", func(ctx context.Context, p asterisk.Port) error { return p.StopRecording(ctx, r.name) })
		}
	case asterisk.RecordingFinished:
		r.duration = ev.Recording.Duration
		c.End(OutcomeAnswered, EndedBySystem, asterisk.CauseNormal)
	}
}

func (r *recordUntilHash) Timer(c *Call, name string) {}
func (r *recordUntilHash) Leave(c *Call)              {}

func TestApplicationsGetDTMFAndRecordingEvents(t *testing.T) {
	app := &recordUntilHash{name: "greeting-alice"}
	h := newHarness(t, func(cfg *Config) {
		cfg.Route = func(c *Call, d Destination) Application {
			if d.Number == "*97" {
				return app
			}
			return nil
		}
	})
	alice := h.user("alice", "201", "Alice")
	h.dir.AddExtension(Extension{ID: "greeting", Number: "*97"})
	a1 := h.device(alice, "a1", fake.Behaviour{})
	a1.Dial("*97")
	h.advance(7 * time.Second)
	a1.SendDTMF("1#")
	h.settle()
	if a1.Calls() != 0 || app.duration != 7*time.Second {
		t.Fatalf("calls %d, recorded %v; want the call ended after 7s of recording", a1.Calls(), app.duration)
	}
	h.assertClean()
}

// A person the server called is recorded only after their channel went
// through a bridge: Asterisk gives the recording half of the audio
// otherwise (#2787). A caller who dialled is recorded at once.
func TestAPlacedCallGoesThroughABridgeBeforeItIsRecorded(t *testing.T) {
	setup := func(t *testing.T, change ...func(*Config)) (*harness, *recordUntilHash, *fake.Phone) {
		app := &recordUntilHash{name: "greeting-alice"}
		h := newHarness(t, func(cfg *Config) {
			for _, fn := range change {
				fn(cfg)
			}
			cfg.Route = func(c *Call, d Destination) Application { return app }
		})
		alice := h.user("alice", "201", "Alice")
		h.dir.AddExtension(Extension{ID: "greeting", Number: "*97"})
		return h, app, h.device(alice, "a1", fake.Behaviour{})
	}
	place := func(t *testing.T, h *harness, a1 *fake.Phone) {
		t.Helper()
		if _, err := h.eng.MakeCall(t.Context(), CallRequest{ExtensionID: "alice", Number: "*97", Own: true}); err != nil {
			t.Fatal(err)
		}
		h.settle()
		a1.Answer()
		h.settle()
	}
	steps := func(h *harness) (out []string) {
		for _, a := range h.ast.Actions() {
			switch verb, _, _ := strings.Cut(a, " "); verb {
			case "bridge-add", "bridge-remove", "record":
				out = append(out, verb)
			}
		}
		return out
	}

	t.Run("placed", func(t *testing.T) {
		h, app, a1 := setup(t)
		place(t, h, a1)
		if got := steps(h); !slices.Equal(got, []string{"bridge-add", "bridge-remove", "record"}) {
			t.Fatalf("steps %v in %v", got, h.ast.Actions())
		}
		h.advance(3 * time.Second)
		a1.SendDTMF("#")
		h.settle()
		if a1.Calls() != 0 || app.duration != 3*time.Second {
			t.Errorf("calls %d, recorded %v", a1.Calls(), app.duration)
		}
		h.assertClean()
	})
	t.Run("dialled", func(t *testing.T) {
		h, _, a1 := setup(t)
		a1.Dial("*97")
		h.settle()
		if got := steps(h); !slices.Equal(got, []string{"record"}) {
			t.Fatalf("steps %v in %v", got, h.ast.Actions())
		}
		a1.HangUp()
		h.assertClean()
	})
	t.Run("the bridge fails", func(t *testing.T) {
		h, _, a1 := setup(t, func(cfg *Config) { cfg.Asterisk = bridgeRefuser{cfg.Asterisk} })
		place(t, h, a1)
		if got := steps(h); !slices.Contains(got, "record") {
			t.Fatalf("not recorded: %v", h.ast.Actions())
		}
		a1.HangUp()
		h.assertClean()
	})
}

// A call that goes on elsewhere while the person's phone is on its way
// through the bridge is not recorded for the application it left, and the
// next one can put the phone into the bridge to stay.
func TestAPlacedCallThatMovesOnBeforeItsRecordingIsNotRecorded(t *testing.T) {
	h := newHarness(t, func(cfg *Config) {
		cfg.Route = func(c *Call, d Destination) Application { return &joinBridge{} }
	})
	alice := h.user("alice", "201", "Alice")
	a1 := h.device(alice, "a1", fake.Behaviour{})
	next := &joinBridge{join: true}
	if _, err := h.eng.MakeCall(t.Context(), CallRequest{ExtensionID: "alice", Number: "*97", Own: true, Then: enterBoth{&recordUntilHash{name: "greeting-alice"}, next}}); err != nil {
		t.Fatal(err)
	}
	h.settle()
	a1.Answer()
	h.advance(2 * bridgedLimit)
	var steps []string
	for _, a := range h.ast.Actions() {
		if verb, _, _ := strings.Cut(a, " "); verb == "bridge-add" || verb == "bridge-remove" || verb == "record" {
			steps = append(steps, verb)
		}
	}
	if !slices.Equal(steps, []string{"bridge-add", "bridge-remove", "bridge-add"}) {
		t.Errorf("steps %v, want the phone in the bridge at the end and no recording", steps)
	}
	a1.HangUp()
	h.assertClean()
}

// enterBoth moves the call into one application and at once into the next,
// before any event of Asterisk comes.
type enterBoth struct{ first, next Application }

func (enterBoth) Name() string                      { return "both" }
func (a enterBoth) Enter(c *Call)                   { c.Enter(a.first); c.Enter(a.next) }
func (enterBoth) Event(*Call, *Leg, asterisk.Event) {}
func (enterBoth) Timer(*Call, string)               {}
func (enterBoth) Leave(*Call)                       {}

// joinBridge puts the caller into the call's bridge when join is set.
type joinBridge struct{ join bool }

func (*joinBridge) Name() string { return "join" }
func (a *joinBridge) Enter(c *Call) {
	if a.join && c.ensureBridge() == nil {
		_ = c.addToBridge(c.caller)
	}
}
func (*joinBridge) Event(*Call, *Leg, asterisk.Event) {}
func (*joinBridge) Timer(*Call, string)               {}
func (*joinBridge) Leave(*Call)                       {}

// bridgeRefuser is an Asterisk that lets no channel into a bridge.
type bridgeRefuser struct{ asterisk.Port }

func (bridgeRefuser) AddToBridge(context.Context, asterisk.BridgeID, asterisk.ChannelID, asterisk.BridgeOptions) error {
	return asterisk.ErrInvalidState
}
