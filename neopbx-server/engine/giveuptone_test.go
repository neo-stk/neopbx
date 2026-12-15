package engine

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// answerThenRing answers the caller, as a voice menu, a call flow or a
// queue does, and then rings an extension, as when the caller pressed a
// key; told says the application already told the caller why.
type answerThenRing struct {
	to   Extension
	told bool
	// plain answers as any other application does (Answer), not as a
	// menu, a flow or a queue
	plain bool
}

func (a answerThenRing) Name() string                               { return "menu" }
func (a answerThenRing) Event(c *Call, leg *Leg, ev asterisk.Event) {}
func (a answerThenRing) Timer(c *Call, name string)                 {}
func (a answerThenRing) Leave(c *Call)                              {}
func (a answerThenRing) Enter(c *Call) {
	answer := c.AnswerAsService
	if a.plain {
		answer = c.Answer
	}
	if err := answer(); err != nil {
		c.End(OutcomeFailed, EndedBySystem, asterisk.CauseFailure)
		return
	}
	if a.told {
		c.SaidWhy()
	}
	c.dest = Destination{Kind: DestinationExtension, ID: a.to.ID, Number: a.to.Number, Extension: a.to}
	c.Enter(NewRingExtension(a.to, 5*time.Second))
}

func menuCall(t *testing.T, answer, told bool, plain ...bool) (*harness, *fake.Phone) {
	t.Helper()
	var bob Extension
	dests := NewDestinations(30 * time.Second)
	dests.Register("menu", ResolverFunc(func(c *Call, ref Ref) (Application, error) {
		if !answer {
			return NewRingExtension(bob, 5*time.Second), nil
		}
		return answerThenRing{to: bob, told: told, plain: len(plain) > 0 && plain[0]}, nil
	}))
	r := &Routing{
		Plan:   germany(t),
		Trunks: map[string]Trunk{"1": {ID: "1", Enabled: true, Inbound: true, InboundFormat: numbering.FormatE164, InboundSource: "request_uri"}},
		DIDs: map[string]DID{"+493023125005": {Number: "+493023125005", TrunkID: "1", DepartmentID: "d1",
			Destination: Ref{Kind: "menu", ID: "1"}}},
	}
	h := newHarness(t, func(c *Config) {
		c.Routing, c.Destinations = StaticRouting{R: r}, dests
		c.Announcements = AnnouncementsFunc(func(c *Call, prompt string) []string { return []string{"sound:" + prompt} })
	})
	bob = h.user("bob", "202", "Bob")
	h.device(bob, "b1", fake.Behaviour{})
	carrier := h.ast.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{})
	carrier.CallIn("+493023125005", asterisk.Party{Number: "+493023125100"}, nil)
	h.settle()
	return h, carrier
}

func heard(h *harness, prompt string) bool {
	for _, a := range h.ast.Actions() {
		if strings.HasPrefix(a, "play ") && strings.Contains(a, "sound:"+prompt) {
			return true
		}
	}
	return false
}

// A caller whom an application answered and sent to a person who does not
// answer hears that the person is not available before the call ends,
// instead of silence (#1484). A caller nobody answered gets their
// network's tone as before, and one the application already told why hears
// nothing more.
func TestACallerAnsweredByAMenuHearsWhyNobodyTookTheCall(t *testing.T) {
	t.Run("answered by the menu", func(t *testing.T) {
		h, carrier := menuCall(t, true, false)
		h.advance(6 * time.Second)
		if !heard(h, PromptPersonUnavailable) || !heard(h, PromptTryLater) || carrier.Calls() != 1 {
			t.Fatalf("the caller did not hear why before the end: calls %d, %v", carrier.Calls(), h.ast.Actions())
		}
		h.advance(10 * time.Second)
		rec, _ := h.journal.Get("c1")
		if carrier.Calls() != 0 || rec.Outcome != OutcomeNoAnswer || rec.EndedBy != EndedBySystem {
			t.Fatalf("the call did not end as before: %s by %s", rec.Outcome, rec.EndedBy)
		}
		h.assertClean()
	})
	t.Run("never answered", func(t *testing.T) {
		h, carrier := menuCall(t, false, false)
		h.advance(6 * time.Second)
		if heard(h, PromptPersonUnavailable) || carrier.Calls() != 0 {
			t.Fatalf("a caller nobody answered heard a prompt or still has the call: %d", carrier.Calls())
		}
		h.assertClean()
	})
	t.Run("already told why", func(t *testing.T) {
		h, carrier := menuCall(t, true, true)
		h.advance(6 * time.Second)
		if heard(h, PromptPersonUnavailable) || carrier.Calls() != 0 {
			t.Fatalf("the caller heard why twice or still has the call: %d", carrier.Calls())
		}
		h.assertClean()
	})
	t.Run("answered by something else", func(t *testing.T) {
		h, carrier := menuCall(t, true, false, true)
		h.advance(6 * time.Second)
		if heard(h, PromptPersonUnavailable) || heard(h, PromptNobodyAvailable) || carrier.Calls() != 0 {
			t.Fatalf("a caller no menu, flow or queue answered heard a prompt or still has the call: %d", carrier.Calls())
		}
		h.assertClean()
	})
}

// The prompt is for callers a menu, a flow or a queue answered and nobody
// else (#1484): Alice's own click to call to Bob, who does not answer, ends
// without "the person is not available" on her phone.
func TestAClickToCallThatNobodyAnswersPlaysNoPrompt(t *testing.T) {
	h := newHarness(t, func(c *Config) {
		c.Announcements = AnnouncementsFunc(func(c *Call, prompt string) []string { return []string{"sound:" + prompt} })
	})
	alice := h.user("alice", "201", "Alice")
	bob := h.user("bob", "202", "Bob")
	a1 := h.device(alice, "a1", fake.Behaviour{})
	h.device(bob, "b1", fake.Behaviour{})
	if _, err := h.eng.MakeCall(context.Background(), CallRequest{ExtensionID: "alice", DeviceID: "a1", Number: "202"}); err != nil {
		t.Fatal(err)
	}
	h.settle()
	a1.Answer()
	h.advance(2 * time.Minute)
	if heard(h, PromptPersonUnavailable) || heard(h, PromptNobodyAvailable) || heard(h, PromptTryLater) {
		t.Fatalf("the click to call played a prompt: %v", h.ast.Actions())
	}
	if a1.Calls() != 0 {
		t.Fatal("the click to call goes on")
	}
	h.assertClean()
}

// answerThenDial answers the caller as a voice menu does and then dials an
// outside number for them, as the voicemail menu's call-back does
// (Call.DialAs).
type answerThenDial struct{ number string }

func (a answerThenDial) Name() string                               { return "menu_then_callback" }
func (a answerThenDial) Event(c *Call, leg *Leg, ev asterisk.Event) {}
func (a answerThenDial) Timer(c *Call, name string)                 {}
func (a answerThenDial) Leave(c *Call)                              {}
func (a answerThenDial) Enter(c *Call) {
	if err := c.AnswerAsService(); err != nil {
		c.End(OutcomeFailed, EndedBySystem, asterisk.CauseFailure)
		return
	}
	c.DialAs(c.Caller().Device, Extension{ID: "alice", Number: "201", Name: "Alice"}, a.number)
}

// The prompt is for callers a menu, a flow or a queue answered and whom
// nobody took (#1484), not for a call-back they place from there: Alice,
// answered by a menu, calls back an outside number from the voicemail
// menu, and nobody answers. Her call ends without "nobody is available".
// The same holds for a caller who was up already, such as a person's own
// click to call to a menu's number: the menu marks nobody.
func TestNoPromptForACallBackOrACallerWhoWasUp(t *testing.T) {
	setup := func(t *testing.T, app func(h *routingHarness) Application) *routingHarness {
		dests := NewDestinations(30 * time.Second)
		h := newRoutingHarness(t, func(r *Routing) { r.AreaCode = "30" })
		dests.Register("menu", ResolverFunc(func(c *Call, ref Ref) (Application, error) { return app(h), nil }))
		h.stopEngine()
		h.cfg.Destinations, h.cfg.Route = dests, nil
		h.cfg.Directory = probeMenu{h.cfg.Directory}
		h.cfg.Announcements = AnnouncementsFunc(func(c *Call, prompt string) []string { return []string{"sound:" + prompt} })
		h.startEngine()
		h.carrierA.SetNumber("+493023125030", fake.Behaviour{})
		h.carrierB.SetNumber("+493023125030", fake.Behaviour{})
		return h
	}
	quiet := func(t *testing.T, h *routingHarness, what string) {
		t.Helper()
		h.advance(5 * time.Minute)
		if heard(h.harness, PromptNobodyAvailable) || heard(h.harness, PromptPersonUnavailable) || heard(h.harness, PromptTryLater) {
			t.Fatalf("%s heard a prompt: %v", what, h.ast.Actions())
		}
	}
	t.Run("a call-back from the voicemail menu", func(t *testing.T) {
		h := setup(t, func(h *routingHarness) Application { return answerThenDial{number: "03023125030"} })
		h.a1.Dial("500")
		h.settle()
		if d := h.carrierA.Dials(); len(d) != 1 {
			t.Fatalf("dials %+v", d)
		}
		quiet(t, h, "the call-back nobody answered")
	})
	t.Run("a caller who was up already", func(t *testing.T) {
		h := setup(t, func(h *routingHarness) Application { return answerThenRing{to: h.bob} })
		if _, err := h.eng.MakeCall(context.Background(), CallRequest{ExtensionID: "alice", DeviceID: "a1", Number: "500"}); err != nil {
			t.Fatal(err)
		}
		h.settle()
		h.a1.Answer()
		h.settle()
		if !h.b1.Ringing() {
			t.Fatal("Bob does not ring")
		}
		quiet(t, h, "a caller who was up already")
	})
}

// probeMenu gives 500 to the "menu" destination.
type probeMenu struct{ Directory }

func (d probeMenu) ResolveNumber(ctx context.Context, number string) (Destination, error) {
	if number == "500" {
		return Destination{Kind: "menu", ID: "1", Number: number}, nil
	}
	return d.Directory.ResolveNumber(ctx, number)
}
