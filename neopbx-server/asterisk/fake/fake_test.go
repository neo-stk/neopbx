package fake

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
)

var start = time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)

func newFake() (*Fake, *clock.Manual) {
	clk := clock.NewManual(start)
	return New(clk, Options{}), clk
}

// drain returns the events waiting on the stream, as "Kind" or
// "Kind:detail" lines.
func drain(f *Fake) []string {
	var out []string
	for {
		select {
		case ev := <-f.Events():
			s := ev.Kind()
			switch e := ev.(type) {
			case asterisk.Dial:
				s += ":" + string(e.Status)
			case asterisk.ChannelStateChange:
				s += ":" + string(e.Channel.State)
			case asterisk.ChannelDestroyed:
				s += ":" + e.Cause.String()
			case asterisk.ChannelEnteredBridge:
				s += ":" + string(e.Bridge.ID)
			case asterisk.ChannelLeftBridge:
				s += ":" + string(e.Bridge.ID)
			}
			out = append(out, s)
		default:
			return out
		}
	}
}

func expect(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("events\n got  %v\n want %v", got, want)
	}
}

var ctx = context.Background()

func TestOriginateRingsAndAnswersLikeAsterisk(t *testing.T) {
	f, clk := newFake()
	ph := f.AddPhone("dev-b", asterisk.Party{}, Behaviour{AnswerAfter: 3 * time.Second})
	ch, err := f.Originate(ctx, asterisk.OriginateRequest{ID: "leg-1", Endpoint: "PJSIP/dev-b", CallerID: asterisk.Party{Name: "Alice", Number: "201"}, AppArgs: []string{"leg"}})
	if err != nil {
		t.Fatal(err)
	}
	if ch.ID != "leg-1" || ch.Endpoint() != "PJSIP/dev-b" || ch.State != asterisk.StateDown {
		t.Fatalf("channel %+v", ch)
	}
	expect(t, drain(f), "StasisStart", "Dial:", "ChannelStateChange:Ringing", "Dial:RINGING")
	if !ph.Ringing() || ph.ShownCaller().Number != "201" {
		t.Fatalf("phone rings %v, shows %+v", ph.Ringing(), ph.ShownCaller())
	}
	clk.Advance(2999 * time.Millisecond)
	expect(t, drain(f))
	clk.Advance(time.Millisecond)
	expect(t, drain(f), "ChannelStateChange:Up", "Dial:ANSWER")
	if ph.Ringing() {
		t.Fatal("phone still rings after answering")
	}
}

func TestBusyPhoneEndsTheChannelWithCause17(t *testing.T) {
	f, _ := newFake()
	f.AddPhone("dev-b", asterisk.Party{}, Behaviour{Busy: true})
	if _, err := f.Originate(ctx, asterisk.OriginateRequest{ID: "leg-1", Endpoint: "PJSIP/dev-b"}); err != nil {
		t.Fatal(err)
	}
	expect(t, drain(f), "StasisStart", "Dial:", "ChannelHangupRequest", "StasisEnd", "ChannelDestroyed:busy")
	if _, err := f.Channel(ctx, "leg-1"); !errors.Is(err, asterisk.ErrNotFound) {
		t.Fatalf("destroyed channel gives %v, want not found", err)
	}
	if err := f.Answer(ctx, "leg-1"); !errors.Is(err, asterisk.ErrNotFound) {
		t.Fatalf("answer on destroyed channel gives %v", err)
	}
}

func TestUnreachablePhoneFailsAfterTimerB(t *testing.T) {
	f, clk := newFake()
	f.AddPhone("dev-b", asterisk.Party{}, Behaviour{Unreachable: true})
	f.Originate(ctx, asterisk.OriginateRequest{ID: "leg-1", Endpoint: "PJSIP/dev-b"})
	expect(t, drain(f), "StasisStart", "Dial:")
	clk.Advance(32 * time.Second)
	expect(t, drain(f), "ChannelHangupRequest", "StasisEnd", "ChannelDestroyed:no_user_response")
}

func TestDialTimeoutHangsUpLikeAnARIHangup(t *testing.T) {
	f, clk := newFake()
	f.AddPhone("dev-b", asterisk.Party{}, Behaviour{})
	f.Originate(ctx, asterisk.OriginateRequest{ID: "leg-1", Endpoint: "PJSIP/dev-b", Timeout: 5 * time.Second})
	drain(f)
	clk.Advance(5 * time.Second)
	evs := drainEvents(f)
	if len(evs) != 3 {
		t.Fatalf("events %v", evs)
	}
	// Asterisk 24 ends a dial that timed out with a soft hangup request
	// carrying cause 32; only ChannelDestroyed has cause 19.
	if r, ok := evs[0].(asterisk.ChannelHangupRequest); !ok || !r.Soft || r.Cause != 32 {
		t.Errorf("hangup request %+v, want soft with cause 32", evs[0])
	}
	if d, ok := evs[2].(asterisk.ChannelDestroyed); !ok || d.Cause != asterisk.CauseNoAnswer {
		t.Errorf("destroyed %+v, want cause 19", evs[2])
	}
}

func TestOfflineOrUnknownEndpointCannotBeOriginated(t *testing.T) {
	f, _ := newFake()
	ph := f.AddPhone("dev-b", asterisk.Party{}, Behaviour{})
	ph.SetOnline(false)
	expect(t, drain(f), "ContactStatusChange", "EndpointStateChange")
	for _, ep := range []string{"PJSIP/dev-b", "PJSIP/dev-nobody"} {
		_, err := f.Originate(ctx, asterisk.OriginateRequest{ID: asterisk.ChannelID("x-" + ep), Endpoint: ep})
		if !errors.Is(err, asterisk.ErrFailed) {
			t.Errorf("originate to %s gives %v, want failed", ep, err)
		}
	}
	if left := f.Leftovers(); len(left) != 0 {
		t.Errorf("leftovers %v", left)
	}
	e, _ := f.Endpoint(ctx, "PJSIP", "dev-b")
	if e.State != asterisk.EndpointOffline {
		t.Errorf("endpoint state %q", e.State)
	}
}

func TestDuplicateIDsConflict(t *testing.T) {
	f, _ := newFake()
	f.AddPhone("dev-b", asterisk.Party{}, Behaviour{})
	f.Originate(ctx, asterisk.OriginateRequest{ID: "leg-1", Endpoint: "PJSIP/dev-b"})
	if _, err := f.Originate(ctx, asterisk.OriginateRequest{ID: "leg-1", Endpoint: "PJSIP/dev-b"}); !errors.Is(err, asterisk.ErrConflict) {
		t.Errorf("second originate gives %v", err)
	}
	f.CreateBridge(ctx, asterisk.BridgeRequest{ID: "b"})
	if _, err := f.CreateBridge(ctx, asterisk.BridgeRequest{ID: "b"}); !errors.Is(err, asterisk.ErrConflict) {
		t.Errorf("second bridge gives %v", err)
	}
}

func TestAChannelIsInAtMostOneBridge(t *testing.T) {
	f, _ := newFake()
	a := f.AddPhone("dev-a", asterisk.Party{Number: "201"}, Behaviour{})
	ch := a.Dial("202")
	f.CreateBridge(ctx, asterisk.BridgeRequest{ID: "b1"})
	f.CreateBridge(ctx, asterisk.BridgeRequest{ID: "b2"})
	drain(f)
	if err := f.AddToBridge(ctx, "b1", ch, asterisk.BridgeOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := f.AddToBridge(ctx, "b2", ch, asterisk.BridgeOptions{}); err != nil {
		t.Fatal(err)
	}
	expect(t, drain(f), "ChannelEnteredBridge:b1", "ChannelLeftBridge:b1", "ChannelEnteredBridge:b2")
	b1, _ := f.Bridge(ctx, "b1")
	b2, _ := f.Bridge(ctx, "b2")
	if len(b1.Channels) != 0 || len(b2.Channels) != 1 {
		t.Fatalf("b1 %v b2 %v", b1.Channels, b2.Channels)
	}
	if err := f.RemoveFromBridge(ctx, "b1", ch); !errors.Is(err, asterisk.ErrInvalidState) {
		t.Errorf("remove from the wrong bridge gives %v", err)
	}
}

func TestHangupInABridgeKeepsAsterisksOrder(t *testing.T) {
	f, _ := newFake()
	a := f.AddPhone("dev-a", asterisk.Party{}, Behaviour{})
	b := f.AddPhone("dev-b", asterisk.Party{}, Behaviour{})
	ca := a.Dial("202")
	f.Answer(ctx, ca)
	f.Originate(ctx, asterisk.OriginateRequest{ID: "leg", Endpoint: "PJSIP/dev-b", Caller: ca})
	b.Answer()
	f.CreateBridge(ctx, asterisk.BridgeRequest{ID: "br", Type: asterisk.BridgeMixing})
	f.AddToBridge(ctx, "br", ca, asterisk.BridgeOptions{})
	f.AddToBridge(ctx, "br", "leg", asterisk.BridgeOptions{})
	if !a.TalksTo(b) || !b.TalksTo(a) || a.Hears() != "PJSIP/dev-b" {
		t.Fatalf("phones do not talk; a hears %q", a.Hears())
	}
	drain(f)
	b.HangUp()
	expect(t, drain(f), "ChannelHangupRequest", "ChannelLeftBridge:br", "StasisEnd", "ChannelDestroyed:normal")
	if a.TalksTo(b) {
		t.Fatal("still talking after hangup")
	}
	f.Hangup(ctx, ca, asterisk.CauseNormal)
	f.DestroyBridge(ctx, "br")
	if left := f.Leftovers(); len(left) != 0 {
		t.Fatalf("leftovers %v", left)
	}
}

func TestHoldAndMuteStopTalking(t *testing.T) {
	f, _ := newFake()
	a := f.AddPhone("dev-a", asterisk.Party{}, Behaviour{})
	b := f.AddPhone("dev-b", asterisk.Party{}, Behaviour{AnswerAfter: time.Millisecond})
	ca := a.Dial("202")
	f.Answer(ctx, ca)
	f.Originate(ctx, asterisk.OriginateRequest{ID: "leg", Endpoint: "PJSIP/dev-b"})
	b.Answer()
	f.CreateBridge(ctx, asterisk.BridgeRequest{ID: "br"})
	f.AddToBridge(ctx, "br", ca, asterisk.BridgeOptions{})
	f.AddToBridge(ctx, "br", "leg", asterisk.BridgeOptions{})
	f.Mute(ctx, "leg", asterisk.DirectionIn)
	if a.TalksTo(b) {
		t.Fatal("talking while muted")
	}
	f.Unmute(ctx, "leg", asterisk.DirectionIn)
	f.Hold(ctx, ca)
	if a.TalksTo(b) {
		t.Fatal("talking while on hold")
	}
	f.Unhold(ctx, ca)
	if !a.TalksTo(b) {
		t.Fatal("not talking after unhold")
	}
}

// A mute from AddToBridge holds as in Asterisk 24: not in a native bridge
// of two, but with proxy media or a third channel (#142).
func TestABridgeMuteHoldsOnlyWhereAsteriskHonoursIt(t *testing.T) {
	for _, tc := range []struct {
		name  string
		proxy bool
		third bool
		muted bool
	}{{"two, native", false, false, false}, {"two, proxy media", true, false, true}, {"three", false, true, true}} {
		t.Run(tc.name, func(t *testing.T) {
			f, _ := newFake()
			a := f.AddPhone("dev-a", asterisk.Party{}, Behaviour{})
			b := f.AddPhone("dev-b", asterisk.Party{}, Behaviour{AnswerAfter: time.Millisecond})
			ca := a.Dial("202")
			f.Answer(ctx, ca)
			f.Originate(ctx, asterisk.OriginateRequest{ID: "leg", Endpoint: "PJSIP/dev-b"})
			b.Answer()
			f.CreateBridge(ctx, asterisk.BridgeRequest{ID: "br", ProxyMedia: tc.proxy})
			f.AddToBridge(ctx, "br", ca, asterisk.BridgeOptions{})
			f.AddToBridge(ctx, "br", "leg", asterisk.BridgeOptions{Mute: true})
			if tc.third {
				c := f.AddPhone("dev-c", asterisk.Party{}, Behaviour{})
				cc := c.Dial("203")
				f.Answer(ctx, cc)
				f.AddToBridge(ctx, "br", cc, asterisk.BridgeOptions{})
			}
			if got := f.Muted("leg") == asterisk.DirectionIn; got != tc.muted {
				t.Errorf("muted %v, want %v", got, tc.muted)
			}
			if tc.third {
				return
			}
			if hears := a.Hears(); (hears == "silence") != tc.muted {
				t.Errorf("a hears %q", hears)
			}
		})
	}
}

func TestDisconnectLosesEventsAndRefusesOperations(t *testing.T) {
	f, _ := newFake()
	a := f.AddPhone("dev-a", asterisk.Party{}, Behaviour{})
	ch := a.Dial("202")
	drain(f)
	f.Disconnect()
	expect(t, drain(f), "ConnectionLost")
	if err := f.Answer(ctx, ch); !errors.Is(err, asterisk.ErrUnavailable) {
		t.Fatalf("answer while disconnected gives %v", err)
	}
	a.HangUp()
	expect(t, drain(f))
	f.Reconnect()
	expect(t, drain(f), "ConnectionRestored")
	if _, err := f.Channel(ctx, ch); !errors.Is(err, asterisk.ErrNotFound) {
		t.Fatalf("channel that hung up while disconnected gives %v", err)
	}
}

func TestContinueLeavesTheApplication(t *testing.T) {
	f, _ := newFake()
	a := f.AddPhone("dev-a", asterisk.Party{}, Behaviour{})
	ch := a.Dial("112")
	drain(f)
	if err := f.Continue(ctx, ch, asterisk.DialplanTarget{Context: "neopbx-failsafe", Extension: "112", Priority: 1}); err != nil {
		t.Fatal(err)
	}
	expect(t, drain(f), "StasisEnd")
	if err := f.Answer(ctx, ch); !errors.Is(err, asterisk.ErrNotInApplication) {
		t.Fatalf("answer after continue gives %v", err)
	}
	app, _ := f.Application(ctx)
	if len(app.Channels) != 0 {
		t.Fatalf("application still owns %v", app.Channels)
	}
}

func TestPlaybackAndRecording(t *testing.T) {
	f, clk := newFake()
	a := f.AddPhone("dev-a", asterisk.Party{}, Behaviour{})
	ch := a.Dial("202")
	f.Answer(ctx, ch)
	drain(f)
	if err := f.Play(ctx, asterisk.PlayRequest{ID: "p1", Channel: ch, Media: []string{"sound:a", "sound:b"}}); err != nil {
		t.Fatal(err)
	}
	if err := f.Record(ctx, asterisk.RecordRequest{Name: "r1", Channel: ch, Format: "wav"}); err != nil {
		t.Fatal(err)
	}
	if err := f.Record(ctx, asterisk.RecordRequest{Name: "r1", Channel: ch, Format: "wav"}); !errors.Is(err, asterisk.ErrConflict) {
		t.Fatalf("second recording with the same name gives %v", err)
	}
	expect(t, drain(f), "PlaybackStarted", "RecordingStarted")
	clk.Advance(3 * time.Second)
	expect(t, drain(f))
	clk.Advance(time.Second)
	expect(t, drain(f), "PlaybackFinished")
	f.StopRecording(ctx, "r1")
	ev := <-f.Events()
	if r := ev.(asterisk.RecordingFinished).Recording; r.Duration != 4*time.Second || r.State != asterisk.RecordingStateDone {
		t.Fatalf("recording %+v", r)
	}
}

func TestSnoopEndsWithItsChannel(t *testing.T) {
	f, _ := newFake()
	a := f.AddPhone("dev-a", asterisk.Party{}, Behaviour{})
	ch := a.Dial("202")
	if _, err := f.Snoop(ctx, asterisk.SnoopRequest{ID: "s1", Channel: ch, Spy: asterisk.DirectionBoth, AppArgs: []string{"listen"}}); err != nil {
		t.Fatal(err)
	}
	a.HangUp()
	if _, err := f.Channel(ctx, "s1"); !errors.Is(err, asterisk.ErrNotFound) {
		t.Fatalf("snoop channel outlived its target: %v", err)
	}
}

func TestSnoopEnterDelayHoldsStasisStart(t *testing.T) {
	clk := clock.NewManual(start)
	f := New(clk, Options{SnoopEnterDelay: 5 * time.Millisecond})
	a := f.AddPhone("dev-a", asterisk.Party{}, Behaviour{})
	ch := a.Dial("202")
	drain(f)
	if _, err := f.CreateBridge(ctx, asterisk.BridgeRequest{ID: "b1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Snoop(ctx, asterisk.SnoopRequest{ID: "s1", Channel: ch, Spy: asterisk.DirectionBoth}); err != nil {
		t.Fatal(err)
	}
	if evs := drain(f); len(evs) != 0 {
		t.Fatalf("events before SnoopEnterDelay elapsed: %v", evs)
	}
	if err := f.AddToBridge(ctx, "b1", "s1", asterisk.BridgeOptions{}); !errors.Is(err, asterisk.ErrNotInApplication) {
		t.Fatalf("AddToBridge before StasisStart: %v, want ErrNotInApplication", err)
	}
	clk.Advance(5 * time.Millisecond)
	expect(t, drain(f), "StasisStart")
	if err := f.AddToBridge(ctx, "b1", "s1", asterisk.BridgeOptions{}); err != nil {
		t.Fatalf("AddToBridge after StasisStart: %v", err)
	}
}

func TestExternalEnterDelayHoldsStasisStart(t *testing.T) {
	clk := clock.NewManual(start)
	f := New(clk, Options{ExternalEnterDelay: 5 * time.Millisecond})
	if _, err := f.CreateBridge(ctx, asterisk.BridgeRequest{ID: "b1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.ExternalMedia(ctx, asterisk.ExternalMediaRequest{ID: "m1", Host: "127.0.0.1:40000", Format: "slin16"}); err != nil {
		t.Fatal(err)
	}
	if evs := drain(f); len(evs) != 0 {
		t.Fatalf("events before ExternalEnterDelay elapsed: %v", evs)
	}
	if err := f.AddToBridge(ctx, "b1", "m1", asterisk.BridgeOptions{}); !errors.Is(err, asterisk.ErrNotInApplication) {
		t.Fatalf("AddToBridge before StasisStart: %v, want ErrNotInApplication", err)
	}
	clk.Advance(5 * time.Millisecond)
	expect(t, drain(f), "StasisStart")
	if err := f.AddToBridge(ctx, "b1", "m1", asterisk.BridgeOptions{}); err != nil {
		t.Fatalf("AddToBridge after StasisStart: %v", err)
	}
}

func TestDTMFBothWays(t *testing.T) {
	f, clk := newFake()
	b := f.AddPhone("dev-b", asterisk.Party{}, Behaviour{AnswerAfter: time.Second, DTMF: "12#", DTMFAfter: 2 * time.Second})
	f.Originate(ctx, asterisk.OriginateRequest{ID: "leg", Endpoint: "PJSIP/dev-b"})
	clk.Advance(time.Second)
	drain(f)
	clk.Advance(2 * time.Second)
	var digits []string
	for _, e := range drainEvents(f) {
		if d, ok := e.(asterisk.ChannelDTMF); ok {
			digits = append(digits, d.Digit)
		}
	}
	if strings.Join(digits, "") != "12#" {
		t.Fatalf("digits %v", digits)
	}
	f.SendDTMF(ctx, "leg", asterisk.DTMF{Digits: "55"})
	if b.ReceivedDTMF() != "55" {
		t.Fatalf("phone got %q", b.ReceivedDTMF())
	}
}

// A phone whose call was not answered is sent elsewhere with SIP 302 and its
// channel ends with cause 23; what Asterisk refuses or ignores, the fake
// does too.
func TestRedirectSendsAnUnansweredCallElsewhere(t *testing.T) {
	f, _ := newFake()
	a := f.AddPhone("dev-a", asterisk.Party{}, Behaviour{})
	b := f.AddPhone("dev-b", asterisk.Party{}, Behaviour{})
	id := a.Dial("202")
	drain(f)
	for _, tc := range []struct {
		endpoint string
		want     error
	}{
		{"", asterisk.ErrInvalid}, {"dev-b", asterisk.ErrInvalid}, {"PJSIP/", asterisk.ErrInvalid},
		{"IAX2/dev-b", asterisk.ErrInvalid}, {"PJSIP/dev-nobody", nil},
	} {
		if err := f.Redirect(ctx, id, tc.endpoint); !errors.Is(err, tc.want) {
			t.Errorf("redirect to %q gives %v, want %v", tc.endpoint, err, tc.want)
		}
	}
	if evs := drain(f); len(evs) != 0 || len(a.RedirectedTo()) != 0 {
		t.Fatalf("a redirect that went nowhere gave %v, %v", evs, a.RedirectedTo())
	}
	if err := f.Redirect(ctx, id, "PJSIP/dev-b"); err != nil {
		t.Fatal(err)
	}
	evs := drainEvents(f)
	if d, ok := evs[len(evs)-1].(asterisk.ChannelDestroyed); !ok || d.Cause != asterisk.CauseRedirected {
		t.Fatalf("the redirected call ended with %+v", evs[len(evs)-1])
	}
	if got := a.RedirectedTo(); len(got) != 1 || got[0] != "dev-b" {
		t.Fatalf("redirected to %v", got)
	}

	// An answered call goes on.
	up := a.Dial("202")
	f.Answer(ctx, up)
	if err := f.Redirect(ctx, up, "PJSIP/dev-b"); err != nil || a.Calls() != 1 {
		t.Fatalf("redirect of an answered call: %v, %d calls", err, a.Calls())
	}
	// A phone the engine rings cannot be redirected.
	f.Originate(ctx, asterisk.OriginateRequest{ID: "leg", Endpoint: b.Endpoint()})
	if err := f.Redirect(ctx, "leg", "PJSIP/dev-a"); !errors.Is(err, asterisk.ErrInvalidState) {
		t.Fatalf("redirect of a ringing phone gives %v", err)
	}
}

// An external media channel enters the application, hears the phones in
// its bridge and is heard by them; a muted phone is not heard.
func TestExternalMediaTalksThroughABridge(t *testing.T) {
	f, _ := newFake()
	if _, err := f.ExternalMedia(ctx, asterisk.ExternalMediaRequest{ID: "x"}); !errors.Is(err, asterisk.ErrInvalid) {
		t.Errorf("external media without a host gives %v", err)
	}
	a := f.AddPhone("dev-a", asterisk.Party{}, Behaviour{})
	ca := a.Dial("800")
	f.Answer(ctx, ca)
	f.CreateBridge(ctx, asterisk.BridgeRequest{ID: "br", Type: asterisk.BridgeMixing})
	drain(f)
	if _, err := f.ExternalMedia(ctx, asterisk.ExternalMediaRequest{ID: "ext", Host: "127.0.0.1:4000", Format: "slin16"}); err != nil {
		t.Fatal(err)
	}
	expect(t, drain(f), "StasisStart")
	f.AddToBridge(ctx, "br", ca, asterisk.BridgeOptions{})
	f.AddToBridge(ctx, "br", "ext", asterisk.BridgeOptions{})
	if got := a.Audible(); len(got) != 1 || got[0] != "external:127.0.0.1:4000" {
		t.Fatalf("the phone hears %v", got)
	}
	if got := f.ExternalHears("ext"); len(got) != 1 || got[0] != "PJSIP/dev-a" {
		t.Fatalf("the external channel hears %v", got)
	}
	f.Mute(ctx, ca, asterisk.DirectionIn)
	if got := f.ExternalHears("ext"); len(got) != 0 {
		t.Fatalf("the external channel hears a muted phone: %v", got)
	}
	f.Hangup(ctx, "ext", asterisk.CauseNormal)
	if _, ok := f.ExternalChannels()["ext"]; ok {
		t.Fatal("the external channel is still there after the hangup")
	}
}

func drainEvents(f *Fake) []asterisk.Event {
	var out []asterisk.Event
	for {
		select {
		case ev := <-f.Events():
			out = append(out, ev)
		default:
			return out
		}
	}
}

func TestHoldFromThePhonePlaysMusicToTheOtherSide(t *testing.T) {
	f, _ := newFake()
	a := f.AddPhone("dev-a", asterisk.Party{}, Behaviour{})
	b := f.AddPhone("dev-b", asterisk.Party{}, Behaviour{AnswerAfter: time.Millisecond})
	ca := a.Dial("202")
	f.Answer(ctx, ca)
	f.Originate(ctx, asterisk.OriginateRequest{ID: "leg", Endpoint: "PJSIP/dev-b"})
	b.Answer()
	f.CreateBridge(ctx, asterisk.BridgeRequest{ID: "br"})
	f.AddToBridge(ctx, "br", ca, asterisk.BridgeOptions{})
	f.AddToBridge(ctx, "br", "leg", asterisk.BridgeOptions{})
	drain(f)

	// A phone that holds stops sending audio and gets none. The bridge
	// passes the hold on, and Asterisk plays music on hold to the other
	// side (the call tests saw it with Asterisk 24).
	if !a.Hold() {
		t.Fatal("nothing to hold")
	}
	if evs := drain(f); len(evs) != 1 || evs[0] != "ChannelHold" {
		t.Fatalf("events %v, want ChannelHold", evs)
	}
	if a.TalksTo(b) || b.TalksTo(a) {
		t.Fatal("talking while a phone holds")
	}
	if got := b.Hears(); got != "moh" {
		t.Errorf("the held side hears %s, want music on hold", got)
	}
	if got := a.Hears(); got != "silence" {
		t.Errorf("the holding phone hears %s, want silence", got)
	}
	if !a.Resume() {
		t.Fatal("nothing to resume")
	}
	if evs := drain(f); len(evs) != 1 || evs[0] != "ChannelUnhold" {
		t.Fatalf("events %v, want ChannelUnhold", evs)
	}
	if !a.TalksTo(b) || b.Hears() != "PJSIP/dev-a" {
		t.Fatal("not talking after the phone resumed")
	}
}

func TestStallHangsAnOperationUntilItsContextEnds(t *testing.T) {
	f, _ := newFake()
	f.AddPhone("dev-b1", asterisk.Party{}, Behaviour{})
	f.Stall("originate", 1)
	// Taken before the context, whose deadline counts from its making
	began := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, err := f.Originate(ctx, asterisk.OriginateRequest{ID: "c1-1", Endpoint: "PJSIP/dev-b1"})
	if !errors.Is(err, asterisk.ErrUnavailable) {
		t.Fatalf("error %v, want unavailable", err)
	}
	if time.Since(began) < 20*time.Millisecond {
		t.Error("the stalled operation returned before its context ended")
	}
	if left := f.Leftovers(); len(left) != 0 || len(drain(f)) != 0 {
		t.Errorf("a stalled operation changed something: %v", left)
	}
	// Only the next one stalls.
	if _, err := f.Originate(context.Background(), asterisk.OriginateRequest{ID: "c1-2", Endpoint: "PJSIP/dev-b1"}); err != nil {
		t.Fatal(err)
	}
	if got := f.Actions(); !reflect.DeepEqual(got, []string{"stalled originate", "originate c1-2 PJSIP/dev-b1"}) {
		t.Errorf("actions %v", got)
	}
}

// Checked against Asterisk 24.0.0 with the phone farm: a phone's channel
// sends nothing after StasisEnd unless the application is subscribed to
// endpoint:PJSIP; a channel made with Originate always sends
// ChannelDestroyed.
func TestEventsAfterStasisEndFollowTheSubscriptions(t *testing.T) {
	for _, sub := range []bool{true, false} {
		f := New(clockAt(), Options{NoEndpointSubscription: !sub})
		a := f.AddPhone("dev-a", asterisk.Party{Number: "201"}, Behaviour{})
		f.AddPhone("dev-b", asterisk.Party{}, Behaviour{AnswerAfter: time.Second})
		a.Dial("202")
		if _, err := f.Originate(ctx, asterisk.OriginateRequest{ID: "leg-1", Endpoint: "PJSIP/dev-b"}); err != nil {
			t.Fatal(err)
		}
		drain(f)
		a.HangUp()
		f.Hangup(ctx, "leg-1", asterisk.CauseNormal)
		want := []string{"ChannelHangupRequest", "StasisEnd", "ChannelDestroyed:normal", "ChannelHangupRequest", "StasisEnd", "ChannelDestroyed:normal"}
		if !sub {
			want = []string{"ChannelHangupRequest", "StasisEnd", "ChannelHangupRequest", "StasisEnd", "ChannelDestroyed:normal"}
		}
		expect(t, drain(f), want...)
	}
}

func clockAt() *clock.Manual { return clock.NewManual(start) }

// Checked against Asterisk 24.0.0 with the phone farm: the events of a
// blind transfer by a phone whose call is in a bridge of the application.
func TestBlindTransferPutsLocalChannelsIntoTheApplication(t *testing.T) {
	f, _ := newFake()
	a := f.AddPhone("dev-a", asterisk.Party{}, Behaviour{})
	a.Dial("202")
	if _, err := f.CreateBridge(ctx, asterisk.BridgeRequest{ID: "b"}); err != nil {
		t.Fatal(err)
	}
	var caller asterisk.ChannelID
	for ev := range f.Events() {
		caller = ev.(asterisk.StasisStart).Channel.ID
		break
	}
	f.AddToBridge(ctx, "b", caller, asterisk.BridgeOptions{})
	drain(f)
	if !a.Transfer("203") {
		t.Fatal("no transfer")
	}
	var starts []asterisk.StasisStart
	var kinds []string
	for len(f.events) > 0 {
		ev := <-f.Events()
		kinds = append(kinds, ev.Kind())
		if s, ok := ev.(asterisk.StasisStart); ok {
			starts = append(starts, s)
		}
	}
	if !reflect.DeepEqual(kinds, []string{"StasisStart", "StasisStart", "ChannelLeftBridge", "ChannelEnteredBridge"}) {
		t.Fatalf("events %v", kinds)
	}
	two, one := starts[0], starts[1]
	if !strings.HasPrefix(two.Channel.Name, "Local/203@neopbx-devices-") || !strings.HasSuffix(two.Channel.Name, ";2") ||
		!reflect.DeepEqual(two.Args, []string{"device"}) || two.Replaced != nil {
		t.Errorf("first StasisStart %+v", two)
	}
	if !strings.HasSuffix(one.Channel.Name, ";1") || len(one.Args) != 0 || one.Replaced == nil || one.Replaced.ID != caller {
		t.Errorf("second StasisStart %+v", one)
	}
	if got := f.BridgeOf(one.Channel.ID); got != "b" {
		t.Errorf("the Local channel is in %q", got)
	}
	// Hanging up one half ends both, and neither sends ChannelDestroyed.
	// The phone's channel is still in the application; its events come
	// through the endpoint subscription.
	f.Hangup(ctx, two.Channel.ID, asterisk.CauseRejected)
	expect(t, drain(f), "ChannelHangupRequest", "StasisEnd", "ChannelHangupRequest", "ChannelLeftBridge:b", "StasisEnd")
	a.HangUp()
	expect(t, drain(f), "ChannelHangupRequest", "StasisEnd", "ChannelDestroyed:normal")
}

// Modules reload by file name, and Asterisk's core parts by their own
// name, as Asterisk 24 takes them over ARI; anything else is not found.
func TestReloadModuleTakesWhatAsteriskTakes(t *testing.T) {
	f, _ := newFake()
	ctx := context.Background()
	for _, m := range []string{"res_pjsip.so", "logger", "http", "cdr", "cel", "indications"} {
		if err := f.ReloadModule(ctx, m); err != nil {
			t.Errorf("%s: %v", m, err)
		}
	}
	if err := f.ReloadModule(ctx, "res_pjsip"); !errors.Is(err, asterisk.ErrNotFound) {
		t.Errorf("a module without .so: %v", err)
	}
	if got := f.Reloads(); !reflect.DeepEqual(got, []string{"res_pjsip.so", "logger", "http", "cdr", "cel", "indications"}) {
		t.Errorf("reloads %v", got)
	}
}
