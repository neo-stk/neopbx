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
