package voicemail

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
	"github.com/neodeskapp/neopbx/neopbx-server/ringgroups"
)

// everywhere resolves the numbers of the queue and the ring group too.
type everywhere struct {
	engine.Directory
	refs map[string]engine.Ref
}

func (d everywhere) ResolveNumber(ctx context.Context, number string) (engine.Destination, error) {
	if ref, ok := d.refs[number]; ok {
		return engine.Destination{Kind: ref.Kind, ID: ref.ID, Number: number}, nil
	}
	return d.Directory.ResolveNumber(ctx, number)
}

// A call nobody answers goes to the mailbox of the person it rang last at,
// whoever passed it on to them: a queue, a ring group or a colleague's
// forward. Without such a mailbox the one before takes it, and none does as
// before.
func TestACallPassedOnEndsInTheMailboxOfTheOneItRangLastAt(t *testing.T) {
	for _, tc := range []struct {
		name, dial string
		// bob forwards to carol, whose mailbox may be off
		forward, carolOff, bobOff bool
		// rebound: bob's exception takes the call back from carol
		rebound bool
		// toGroup: carol forwards on to a group nobody answers in
		toGroup bool
		// transfer: erin answers and transfers the caller to dial; back is
		// what she does when it rings her again
		transfer, erinOff bool
		back              string
		want              string
	}{
		{name: "called directly", dial: "202", want: "bob"},
		{name: "queue", dial: "800", want: "bob"},
		{name: "queue without a wait", dial: "802", want: "bob"},
		{name: "ring group", dial: "600", want: "bob"},
		{name: "queue, no mailbox", dial: "800", bobOff: true},
		{name: "forward", dial: "202", forward: true, want: "carol"},
		{name: "forward to somebody without a mailbox", dial: "202", forward: true, carolOff: true, want: "bob"},
		{name: "queue, then a forward", dial: "800", forward: true, want: "carol"},
		{name: "queue, then a forward to somebody without a mailbox", dial: "800", forward: true, carolOff: true, want: "bob"},
		{name: "forward that comes back", dial: "202", rebound: true, want: "bob"},
		{name: "forward, then a forward to a group", dial: "202", forward: true, toGroup: true, want: "carol"},
		{name: "transfer to a queue, taken back", dial: "800", transfer: true, back: "answers"},
		{name: "transfer to a queue, not taken back", dial: "800", transfer: true, want: "erin"},
		{name: "transfer to a queue, not taken back, no mailbox", dial: "800", transfer: true, erinOff: true, want: "bob"},
		{name: "transfer to a ring group, taken back", dial: "600", transfer: true, back: "answers"},
		{name: "transfer to an extension", dial: "202", transfer: true, want: "bob"},
		{name: "transfer to an extension without a mailbox, then a forward, taken back", dial: "202", transfer: true, bobOff: true, forward: true, back: "answers"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := forwarding.NewMemorySource()
			groups := &ringgroups.MemorySource{Ring: map[string]ringgroups.RingGroup{}}
			rt := &ringgroups.Runtime{Source: groups}
			qs := queues.New(queues.Options{Logger: slog.New(slog.NewTextHandler(testWriter{t}, nil))})
			h := newHarnessWith(t, func(c *engine.Config) {
				qs.Register(c.Destinations)
				rt.Register(c.Destinations)
				c.Directory = everywhere{c.Directory, map[string]engine.Ref{"800": {Kind: queues.Kind, ID: "q1"},
					"802": {Kind: queues.Kind, ID: "q2"}, "600": {Kind: ringgroups.KindRingGroup, ID: "1"}}}
			}, src)
			_, a1 := h.extension("201", "Alice Example", "a1", fake.Behaviour{})
			bob, _ := h.extension("202", "Bob Example", "b1", fake.Behaviour{})
			carol, _ := h.extension("203", "Carol Example", "c1", fake.Behaviour{})
			dave, _ := h.extension("204", "Dave Example", "d1", fake.Behaviour{})
			erin, e1 := h.extension("205", "Erin Example", "e1", fake.Behaviour{})
			off := false
			if tc.erinOff {
				h.patch(h.box(erin), Patch{TakeUnanswered: &off})
			}
			if tc.toGroup {
				cs := forwarding.DefaultState(idText(carol.id))
				p := cs.Profile(forwarding.Available)
				p.Forward.NoAnswer.Internal = &forwarding.Target{Kind: string(ringgroups.KindRingGroup), ID: "2"}
				cs.Profiles = map[forwarding.Status]forwarding.Profile{forwarding.Available: p}
				src.Set(cs)
			}
			if tc.bobOff {
				h.patch(h.box(bob), Patch{TakeUnanswered: &off})
			}
			if tc.carolOff {
				h.patch(h.box(carol), Patch{TakeUnanswered: &off})
			}
			st := forwarding.DefaultState(idText(bob.id))
			if tc.forward {
				p := st.Profile(forwarding.Available)
				p.Forward.NoAnswer.Internal = &forwarding.Target{Kind: "extension", ID: idText(carol.id)}
				st.Profiles = map[forwarding.Status]forwarding.Profile{forwarding.Available: p}
			}
			if tc.rebound {
				st.Exceptions = []forwarding.Exception{{Destination: forwarding.Target{Kind: "extension", ID: idText(carol.id)}, Rebound: true}}
			}
			src.Set(st)
			to := engine.Ref{Kind: engine.DestinationExtension, ID: idText(bob.id)}
			if err := qs.Attach(h.ctx, h.eng); err != nil {
				t.Fatal(err)
			}
			if err := qs.Load(h.ctx, queues.Snapshot{Queues: []queues.Queue{
				{ID: "q1", Number: "800", Name: "Sales", Strategy: queues.RingAll, Ring: 5 * time.Second, StatsReset: queues.ResetNever,
					MaxWait: 5 * time.Second, Timeout: to, Agents: []queues.Agent{{ExtensionID: idText(dave.id), Skill: 1, LoggedIn: true}}},
				{ID: "q2", Number: "802", Name: "Night", Strategy: queues.RingAll, Ring: 5 * time.Second, StatsReset: queues.ResetNever, NoAgents: to},
			}}); err != nil {
				t.Fatal(err)
			}
			groups.Ring["1"] = ringgroups.RingGroup{ID: 1, Number: "600", Name: "Office", Strategy: ringgroups.StrategyRingAll, RingSeconds: 5,
				Members: []ringgroups.Member{{ExtensionID: dave.id}}, NoAnswer: &calling.Destination{Kind: "extension", ID: idText(bob.id)}}
			groups.Ring["2"] = ringgroups.RingGroup{ID: 2, Number: "601", Name: "Shop", Strategy: ringgroups.StrategyRingAll, RingSeconds: 5,
				Members: []ringgroups.Member{{ExtensionID: dave.id}}}
			if tc.transfer {
				a1.Dial("205")
				h.advance(time.Second)
				e1.Answer()
				h.advance(time.Second)
				e1.Transfer(tc.dial)
			} else {
				a1.Dial(tc.dial)
			}
			if tc.back != "" {
				rang := false
				for range 60 {
					h.advance(time.Second)
					if e1.Ringing() {
						rang = true
						e1.Answer()
						break
					}
				}
				h.advance(time.Second)
				if !rang || !a1.TalksTo(e1) {
					t.Fatalf("erin rings again: %v, talks to the caller: %v", rang, a1.TalksTo(e1))
				}
			}
			h.advance(70 * time.Second)
			if a1.Calls() > 0 {
				a1.HangUp()
			}
			boxes := map[string]Box{"bob": h.box(bob), "carol": h.box(carol), "dave": h.box(dave), "erin": h.box(erin)}
			if tc.want != "" {
				h.until("the message in the mailbox of "+tc.want, func() bool { return len(h.messages(boxes[tc.want])) == 1 })
			}
			for name, b := range boxes {
				if n := len(h.messages(b)); name != tc.want && n != 0 {
					t.Errorf("%d messages in the mailbox of %s", n, name)
				}
			}
		})
	}
}

// Bob's rule sends calls to a mailbox while he is busy: the caller hears the
// greeting for busy, and the one for not available after a rule for no answer.
func TestABusyRuleToAMailboxPlaysTheBusyGreeting(t *testing.T) {
	for _, busy := range []bool{true, false} {
		src := forwarding.NewMemorySource()
		h := newHarness(t, src)
		_, a1 := h.extension("201", "Alice Example", "a1", fake.Behaviour{})
		bob, _ := h.extension("202", "Bob Example", "b1", fake.Behaviour{Busy: busy})
		st := forwarding.DefaultState(idText(bob.id))
		p := st.Profile(forwarding.Available)
		box := &forwarding.Target{Kind: KindVoicemail, ID: idText(h.box(bob).ID)}
		p.Forward.Busy.Internal, p.Forward.NoAnswer.Internal = box, box
		st.Profiles = map[forwarding.Status]forwarding.Profile{forwarding.Available: p}
		src.Set(st)
		a1.Dial("202")
		h.advance(22 * time.Second)
		if got := h.played("voicemail/greeting_busy"); got != busy {
			t.Errorf("busy %v: the greeting for busy played: %v", busy, got)
		}
		if got := h.played("voicemail/greeting_extension"); got == busy {
			t.Errorf("busy %v: the greeting for not available played: %v", busy, got)
		}
		a1.HangUp()
	}
}
