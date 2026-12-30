package forwarding_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
)

func TestNoAnswerForwardsAfterTheStatusTime(t *testing.T) {
	h := newHarness(t)
	h.state("alice", func(st *forwarding.State) {
		profile(st, forwarding.Available, func(p *forwarding.Profile) {
			p.NoAnswerSeconds = 10
			p.Forward.NoAnswer.Internal = to("extension", "bob")
		})
	})
	h.c1.Dial("201")
	h.advance(9 * time.Second)
	if !h.a1.Ringing() || h.b1.Ringing() {
		t.Fatalf("after 9 s: a1 %v b1 %v", h.a1.Ringing(), h.b1.Ringing())
	}
	h.advance(time.Second)
	if h.a1.Ringing() || !h.b1.Ringing() {
		t.Fatalf("after 10 s: a1 %v b1 %v", h.a1.Ringing(), h.b1.Ringing())
	}
	h.b1.Answer()
	h.settle()
	if !h.c1.TalksTo(h.b1) {
		t.Fatal("Carol does not talk to Bob")
	}
	h.c1.HangUp()
	h.settle()
	rec := h.call("c1")
	if got := segments(rec); got != "ring:alice:no_answer forward:alice:no_answer ring:bob:answered talk:bob:answered" {
		t.Errorf("segments %s", got)
	}
	if rec.AnsweredBy == nil || rec.AnsweredBy.ExtensionID != "bob" || rec.Outcome != engine.OutcomeAnswered {
		t.Errorf("record %+v", rec)
	}
	h.assertClean()
}

// Without a rule the call ends as not answered, as before statuses.
func TestNoRuleEndsTheCall(t *testing.T) {
	h := newHarness(t)
	h.c1.Dial("201")
	h.advance(30 * time.Second)
	if h.a1.Ringing() || h.c1.Calls() != 0 {
		t.Fatal("the call goes on")
	}
	if rec := h.call("c1"); rec.Outcome != engine.OutcomeNoAnswer {
		t.Fatalf("outcome %s", rec.Outcome)
	}
	h.assertClean()
}

func TestInternalAndExternalCallersTakeTheirOwnRule(t *testing.T) {
	h := newHarness(t)
	h.state("alice", func(st *forwarding.State) {
		profile(st, forwarding.Available, func(p *forwarding.Profile) {
			p.NoAnswerSeconds = 5
			p.Forward.NoAnswer.Internal = to("extension", "bob")
			p.Forward.NoAnswer.External = to(forwarding.KindExternal, outsideNum)
		})
	})
	h.carrier.SetNumber(outsideNum, fake.Behaviour{AnswerAfter: time.Second})
	// An external caller on Alice's DID goes to the outside number.
	h.carrier.CallIn("03023125001", asterisk.Party{Number: "04066969777"}, nil)
	h.advance(5 * time.Second)
	if h.b1.Ringing() {
		t.Fatal("an external caller took the internal rule")
	}
	h.advance(time.Second)
	if d := h.carrier.Dials(); len(d) != 1 || d[0].Number != outsideNum {
		t.Fatalf("dials %+v", d)
	}
	h.carrier.HangUp()
	h.settle()
	// Carol, an internal caller, goes to Bob.
	h.c1.Dial("201")
	h.advance(5 * time.Second)
	if !h.b1.Ringing() || len(h.carrier.Dials()) != 1 {
		t.Fatalf("b1 %v, dials %v", h.b1.Ringing(), h.carrier.Dials())
	}
	h.c1.HangUp()
	h.assertClean()
}

func TestBusyRuleWhenTheExtensionTakesNoSecondCall(t *testing.T) {
	h := newHarness(t)
	h.state("alice", func(st *forwarding.State) {
		profile(st, forwarding.Available, func(p *forwarding.Profile) {
			p.AcceptMultipleCalls = false
			p.Forward.Busy.Internal = to("extension", "dave")
		})
	})
	h.b1.Dial("201")
	h.settle()
	h.a1.Answer()
	h.settle()
	if !h.a1.TalksTo(h.b1) {
		t.Fatal("Alice and Bob do not talk")
	}
	h.c1.Dial("201")
	h.settle()
	if !h.d1.Ringing() {
		t.Fatal("the busy rule did not send Carol to Dave")
	}
	if rec := h.call("c2"); segments(rec) != "forward:alice:busy ring:dave:" {
		t.Errorf("segments %s", segments(rec))
	}
	h.c1.HangUp()
	h.b1.HangUp()
	h.assertClean()
}

// With "accept multiple calls" the devices ring while Alice talks.
func TestAcceptMultipleCallsRingsWhileOnACall(t *testing.T) {
	h := newHarness(t)
	h.state("alice", func(st *forwarding.State) {
		profile(st, forwarding.Available, func(p *forwarding.Profile) {
			p.AcceptMultipleCalls = true
			p.Forward.Busy.Internal = to("extension", "dave")
		})
	})
	h.b1.Dial("201")
	h.settle()
	h.a1.Answer()
	h.settle()
	h.c1.Dial("201")
	h.settle()
	if h.d1.Ringing() || h.a1.Calls() != 2 {
		t.Fatalf("call waiting: dave rings %v, a1 has %d calls", h.d1.Ringing(), h.a1.Calls())
	}
	h.c1.HangUp()
	h.b1.HangUp()
	h.assertClean()
}

func TestUnregisteredRuleWhenNoDeviceIsOnline(t *testing.T) {
	h := newHarness(t)
	h.a1.SetOnline(false)
	h.state("alice", func(st *forwarding.State) {
		st.MobileNumber = mobileAlice
		profile(st, forwarding.Available, func(p *forwarding.Profile) {
			p.Forward.Unregistered.Internal = to(forwarding.KindMyMobile, "alice")
		})
	})
	h.carrier.SetNumber(mobileAlice, fake.Behaviour{AnswerAfter: 2 * time.Second})
	h.c1.Dial("201")
	h.advance(3 * time.Second)
	if d := h.carrier.Dials(); len(d) != 1 || d[0].Number != mobileAlice {
		t.Fatalf("dials %+v", d)
	}
	if !h.c1.TalksTo(h.carrier) {
		t.Fatal("Carol does not talk to Alice's mobile")
	}
	h.c1.HangUp()
	h.settle()
	if got := segments(h.call("c1")); !strings.HasPrefix(got, "forward:alice:unregistered ring:alice:answered talk:") {
		t.Errorf("segments %s", got)
	}
	h.assertClean()
}

// A person whose app is not back from the server's restart is not registered only
// once the wait for the app is over (#3247).
func TestTheUnregisteredRuleWaitsForAnAppAfterTheRestart(t *testing.T) {
	h := newHarness(t)
	h.a1.SetOnline(false)
	h.ast.Tell(asterisk.ContactStatusChange{Endpoint: asterisk.Endpoint{Tech: "PJSIP", Resource: "dev-a1"},
		Contact: asterisk.Contact{URI: "sip:dev-a1@203.0.113.10:5060", Status: asterisk.ContactUnreachable}})
	h.state("alice", func(st *forwarding.State) {
		profile(st, forwarding.Available, func(p *forwarding.Profile) {
			p.Forward.Unregistered.Internal = to("extension", "bob")
		})
	})
	h.settle()
	if err := h.eng.KeepDevices(context.Background(), map[string]time.Duration{"a1": 10 * time.Second}); err != nil {
		t.Fatal(err)
	}
	h.c1.Dial("201")
	h.advance(10*time.Second - time.Millisecond)
	if h.b1.Ringing() {
		t.Fatal("the rule came while the app may still come back")
	}
	h.advance(time.Millisecond)
	if !h.b1.Ringing() {
		t.Fatal("the rule did not come after the wait")
	}
	h.c1.HangUp()
	h.settle()
	h.assertClean()
}

// Do not disturb rings nothing: the no-answer rule takes the call at once,
// and a rule may answer busy.
func TestDoNotDisturbRingsNothing(t *testing.T) {
	h := newHarness(t)
	h.state("alice", func(st *forwarding.State) {
		st.Status = forwarding.DND
		profile(st, forwarding.DND, func(p *forwarding.Profile) {
			p.RingDevices = true // ignored: do not disturb never rings
			p.Forward.NoAnswer.Internal = to(forwarding.KindBusy, "")
		})
	})
	h.c1.Dial("201")
	h.settle()
	if h.a1.Ringing() || h.c1.Calls() != 0 {
		t.Fatalf("a1 rings %v, caller has %d calls", h.a1.Ringing(), h.c1.Calls())
	}
	rec := h.call("c1")
	if rec.Outcome != engine.OutcomeBusy || rec.Cause != asterisk.CauseBusy || segments(rec) != "forward:alice:no_answer" {
		t.Fatalf("record %s %d %s", rec.Outcome, rec.Cause, segments(rec))
	}
	h.assertClean()
}

func TestTemporaryStatusRevertsAtItsEnd(t *testing.T) {
	h := newHarness(t)
	h.state("alice", func(st *forwarding.State) {
		st.Status, st.Until, st.RevertTo = forwarding.DND, start.Add(time.Hour), forwarding.Available
	})
	h.c1.Dial("201")
	h.settle()
	if h.a1.Ringing() {
		t.Fatal("a1 rings during do not disturb")
	}
	h.clk.Set(start.Add(time.Hour))
	h.c1.Dial("201")
	h.settle()
	if !h.a1.Ringing() {
		t.Fatal("a1 does not ring after the temporary status ended")
	}
	h.c1.HangUp()
	h.assertClean()
}

func TestMobileRingsTogetherWithTheDevices(t *testing.T) {
	h := newHarness(t)
	h.state("alice", func(st *forwarding.State) {
		st.MobileNumber = mobileAlice
		profile(st, forwarding.Available, func(p *forwarding.Profile) { p.RingMobile = true })
	})
	h.carrier.SetNumber(mobileAlice, fake.Behaviour{AnswerAfter: 3 * time.Second})
	h.c1.Dial("201")
	h.advance(time.Second)
	if !h.a1.Ringing() || len(h.carrier.Dials()) != 1 {
		t.Fatalf("a1 %v, dials %v", h.a1.Ringing(), h.carrier.Dials())
	}
	// The caller ID on the mobile is the trunk's number the extension
	// may present.
	if d := h.carrier.Dials()[0]; d.Number != mobileAlice || d.CallerID.Number != "+493023125000" {
		t.Errorf("dial %+v", d)
	}
	h.advance(3 * time.Second)
	if h.a1.Ringing() || !h.c1.TalksTo(h.carrier) {
		t.Fatal("the mobile answered, but the desk phone still rings or the call is not connected")
	}
	h.c1.HangUp()
	h.settle()
	if rec := h.call("c1"); rec.AnsweredBy == nil || rec.AnsweredBy.TrunkID != "1" {
		t.Fatalf("answered by %+v", rec.AnsweredBy)
	}
	h.assertClean()
}

func TestMobileConfirmsWithOne(t *testing.T) {
	h := newHarness(t)
	h.state("alice", func(st *forwarding.State) {
		st.MobileNumber, st.MobileConfirm = mobileAlice, true
		profile(st, forwarding.Available, func(p *forwarding.Profile) {
			p.RingMobile = true
			p.Forward.NoAnswer.Internal = to("extension", "bob")
		})
	})
	// The mobile answers after 2 s and presses 2: the call is refused
	// there and the desk phone goes on ringing.
	h.carrier.SetNumber(mobileAlice, fake.Behaviour{AnswerAfter: 2 * time.Second, DTMF: "2", DTMFAfter: time.Second})
	h.c1.Dial("201")
	h.advance(2 * time.Second)
	if !h.ast.Did("play c1-p") || h.c1.TalksTo(h.carrier) {
		t.Fatalf("no announcement, or connected before the person accepted: %v", h.ast.Actions())
	}
	h.advance(2 * time.Second)
	if !h.a1.Ringing() || h.carrier.Calls() != 0 {
		t.Fatalf("after 2: a1 %v, mobile calls %d", h.a1.Ringing(), h.carrier.Calls())
	}
	h.advance(30 * time.Second)
	if !h.b1.Ringing() {
		t.Fatal("the no-answer rule did not follow")
	}
	h.c1.HangUp()
	h.settle()

	// Pressing 1 takes the call.
	h.carrier.SetNumber(mobileAlice, fake.Behaviour{AnswerAfter: 2 * time.Second, DTMF: "1", DTMFAfter: time.Second})
	h.c1.Dial("201")
	h.advance(4 * time.Second)
	if h.a1.Ringing() || !h.c1.TalksTo(h.carrier) {
		t.Fatal("pressing 1 did not connect the mobile")
	}
	h.c1.HangUp()
	h.assertClean()
}

// A forward is never a way around barring, block lists or refused ranges,
// of the forwarding extension or of an internal caller.
func TestForwardToAnOutsideNumberKeepsTheRules(t *testing.T) {
	h := newHarness(t, func(r *engine.Routing) {
		r.Blocked = []engine.Block{{Pattern: "+4940669690*", Direction: "outbound"}}
		r.Refused = []string{"+49900"}
	})
	setRule := func(target string) {
		h.state("alice", func(st *forwarding.State) {
			profile(st, forwarding.Available, func(p *forwarding.Profile) {
				p.RingDevices = false
				p.Forward.NoAnswer.Internal = to(forwarding.KindExternal, target)
			})
		})
	}
	cases := []struct {
		name, target string
		caller       *fake.Phone
		outcome      engine.Outcome
	}{
		{"blocked", "+494066969012", h.c1, engine.OutcomeBlocked},
		{"refused range", "+499000234567", h.c1, engine.OutcomeBlocked},
		{"emergency number", "+49112", h.c1, engine.OutcomeBarred},
	}
	for _, tc := range cases {
		setRule(tc.target)
		tc.caller.Dial("201")
		h.settle()
	}
	// Alice herself may only call internal numbers.
	h.dir.AddExtension(engine.Extension{ID: "alice", Number: "201", Name: "Alice", DepartmentID: "d1", OutboundCalls: engine.OutboundInternal})
	setRule(outsideNum)
	h.c1.Dial("201")
	h.settle()
	// Carol may call Alice, but no outside number: Alice's forward does
	// not take her out.
	h.dir.AddExtension(engine.Extension{ID: "alice", Number: "201", Name: "Alice", DepartmentID: "d1", OutboundCalls: engine.OutboundAll})
	h.dir.AddExtension(engine.Extension{ID: "carol", Number: "203", Name: "Carol", DepartmentID: "d1", OutboundCalls: engine.OutboundInternal})
	h.c1.Dial("201")
	h.settle()
	if d := h.carrier.Dials(); len(d) != 0 {
		t.Fatalf("a forward went out: %+v", d)
	}
	want := []engine.Outcome{engine.OutcomeBlocked, engine.OutcomeBlocked, engine.OutcomeBarred, engine.OutcomeBarred, engine.OutcomeBarred}
	for i, w := range want {
		id := "c" + string(rune('1'+i))
		if got := h.call(id).Outcome; got != w {
			t.Errorf("call %s: outcome %s, want %s", id, got, w)
		}
	}
	// Bob, with no barring, calls Alice: the forward goes out.
	h.b1.Dial("201")
	h.settle()
	if d := h.carrier.Dials(); len(d) != 1 || d[0].Number != outsideNum {
		t.Fatalf("the allowed forward did not go out: %+v", d)
	}
	h.b1.HangUp()
	h.assertClean()
}

// A department may forward only over trunks it may use.
func TestForwardUsesOnlyTheDepartmentsTrunks(t *testing.T) {
	h := newHarness(t, func(r *engine.Routing) {
		r.MultiCompany = true
		tr := r.Trunks["1"]
		tr.Departments = map[string]int{"d2": 0}
		r.Trunks["1"] = tr
	})
	h.state("alice", func(st *forwarding.State) {
		profile(st, forwarding.Available, func(p *forwarding.Profile) {
			p.RingDevices = false
			p.Forward.NoAnswer.Internal = to(forwarding.KindExternal, outsideNum)
		})
	})
	h.c1.Dial("201")
	h.settle()
	if len(h.carrier.Dials()) != 0 || h.call("c1").Outcome != engine.OutcomeNoRoute {
		t.Fatalf("dials %v, outcome %s", h.carrier.Dials(), h.call("c1").Outcome)
	}
	h.assertClean()
}

func TestForwardLoopsEnd(t *testing.T) {
	h := newHarness(t)
	h.a1.SetOnline(false)
	h.b1.SetOnline(false)
	for _, pair := range [][2]string{{"alice", "bob"}, {"bob", "alice"}} {
		h.state(pair[0], func(st *forwarding.State) {
			profile(st, forwarding.Available, func(p *forwarding.Profile) {
				p.Forward.Unregistered.Internal = to("extension", pair[1])
			})
		})
	}
	h.c1.Dial("201")
	h.settle()
	rec := h.call("c1")
	if rec.Outcome != engine.OutcomeUnavailable || segments(rec) != "forward:alice:unregistered forward:bob:loop" {
		t.Fatalf("outcome %s, segments %s", rec.Outcome, segments(rec))
	}
	h.assertClean()
}

// A chain of forwards ends after engine.MaxForwards.
func TestForwardChainsEndAfterTheLimit(t *testing.T) {
	h := newHarness(t)
	ids := []string{"alice", "bob", "carol", "dave"}
	for i := 0; i < 4; i++ {
		ids = append(ids, "x"+string(rune('a'+i)))
		h.user(ids[len(ids)-1], "21"+string(rune('0'+i)), "X")
	}
	for i, id := range ids {
		next := ""
		if i+1 < len(ids) {
			next = ids[i+1]
		}
		h.state(id, func(st *forwarding.State) {
			profile(st, forwarding.Available, func(p *forwarding.Profile) {
				p.RingDevices = false
				if next != "" {
					p.Forward.NoAnswer.Internal = to("extension", next)
				}
			})
		})
	}
	h.d1.Dial("201")
	h.settle()
	rec := h.call("c1")
	forwards := strings.Count(segments(rec), "forward:")
	if rec.Outcome != engine.OutcomeNoAnswer || forwards != engine.MaxForwards+1 || !strings.HasSuffix(segments(rec), ":limit") {
		t.Fatalf("outcome %s, segments %s", rec.Outcome, segments(rec))
	}
	h.assertClean()
}

// An exception's caller pattern written in national or international form
// takes the same callers as its E.164 form (#1944).
func TestAnExceptionReadsTheCallerPatternInAnyForm(t *testing.T) {
	for _, pattern := range []string{"040*", "004940*"} {
		t.Run(pattern, func(t *testing.T) {
			h := newHarness(t)
			h.state("alice", func(st *forwarding.State) {
				st.Location = time.UTC
				st.Exceptions = []forwarding.Exception{
					{ID: 1, CallerPattern: pattern, Destination: forwarding.Target{Kind: "extension", ID: "bob"}},
				}
			})
			h.carrier.CallIn("03023125001", asterisk.Party{Number: "04066969777"}, nil)
			h.settle()
			if h.a1.Ringing() || !h.b1.Ringing() {
				t.Fatalf("the Hamburg caller with the exception %s: a1 %v b1 %v", pattern, h.a1.Ringing(), h.b1.Ringing())
			}
			h.carrier.HangUp()
			h.settle()
			h.carrier.CallIn("03023125001", asterisk.Party{Number: "03023125999"}, nil)
			h.settle()
			if !h.a1.Ringing() || h.b1.Ringing() {
				t.Fatalf("a Berlin caller took the exception %s", pattern)
			}
			h.carrier.HangUp()
			h.settle()
			h.assertClean()
		})
	}
}

// An outside caller whose line sends the number of an extension is not that
// person, and not hidden either: only the exception for every caller takes
// them. A number nobody has here is matched as it came (#3580).
func TestAnExceptionForAnExtensionDoesNotTakeAnOutsideCallerWithItsNumber(t *testing.T) {
	for _, tc := range []struct {
		sent, pattern string
		taken         bool
	}{{"202", "202", false}, {"202", "20*", false}, {"202", "anonymous", false}, {"202", "*", true}, {"4502", "45*", true}, {"4502", "anonymous", false}} {
		t.Run(tc.sent+" "+tc.pattern, func(t *testing.T) {
			h := newHarness(t)
			h.state("alice", func(st *forwarding.State) {
				st.Location = time.UTC
				st.Exceptions = []forwarding.Exception{{ID: 1, CallerPattern: tc.pattern, Destination: forwarding.Target{Kind: "extension", ID: "bob"}}}
			})
			h.carrier.CallIn("03023125001", asterisk.Party{Number: tc.sent}, nil)
			h.settle()
			if h.b1.Ringing() != tc.taken || h.a1.Ringing() == tc.taken {
				t.Errorf("a1 %v b1 %v", h.a1.Ringing(), h.b1.Ringing())
			}
			h.carrier.HangUp()
			h.settle()
			h.assertClean()
		})
	}
}

func TestExceptionsByCallerAndHours(t *testing.T) {
	h := newHarness(t)
	h.state("alice", func(st *forwarding.State) {
		st.Location = time.UTC
		st.Exceptions = []forwarding.Exception{
			{ID: 1, CallerPattern: "+4940*", Hours: forwarding.Hours{Days: []int{1, 2, 3, 4, 5}, From: "09:00", To: "17:00"},
				Destination: forwarding.Target{Kind: "extension", ID: "bob"}},
			{ID: 2, CallerPattern: "203", Destination: forwarding.Target{Kind: "extension", ID: "dave"}},
		}
	})
	// Monday 10:00, a Hamburg number: Bob.
	h.carrier.CallIn("03023125001", asterisk.Party{Number: "04066969777"}, nil)
	h.settle()
	if h.a1.Ringing() || !h.b1.Ringing() {
		t.Fatalf("a1 %v b1 %v", h.a1.Ringing(), h.b1.Ringing())
	}
	h.carrier.HangUp()
	h.settle()
	// Carol's extension: Dave.
	h.c1.Dial("201")
	h.settle()
	if h.a1.Ringing() || !h.d1.Ringing() {
		t.Fatalf("a1 %v d1 %v", h.a1.Ringing(), h.d1.Ringing())
	}
	h.c1.HangUp()
	h.settle()
	// Monday 18:00, the Hamburg number again: Alice, no exception.
	h.clk.Set(start.Add(8 * time.Hour))
	h.carrier.CallIn("03023125001", asterisk.Party{Number: "04066969777"}, nil)
	h.settle()
	if !h.a1.Ringing() || h.b1.Ringing() {
		t.Fatalf("after hours: a1 %v b1 %v", h.a1.Ringing(), h.b1.Ringing())
	}
	h.carrier.HangUp()
	h.assertClean()
}

func TestStatusDialCodes(t *testing.T) {
	h := newHarness(t)
	h.a1.Dial("*32")
	h.settle()
	if !h.ast.Did("answer ") || !h.ast.Did("play c1-p") {
		t.Fatalf("no confirmation: %v", h.ast.Actions())
	}
	h.advance(2 * time.Second)
	if h.a1.Calls() != 0 {
		t.Fatal("the dial code call goes on")
	}
	if rec := h.call("c1"); rec.Outcome != engine.OutcomeFeature {
		t.Fatalf("outcome %s", rec.Outcome)
	}
	st, _ := h.src.State(t.Context(), "alice")
	if st.Status != forwarding.DND {
		t.Fatalf("status %s", st.Status)
	}
	// The toggle switches do not disturb off again, then on.
	h.a1.Dial("*35")
	h.advance(2 * time.Second)
	h.a1.Dial("*35")
	h.advance(2 * time.Second)
	if strings.Join(h.set, ",") != "alice dnd *32,alice available *35,alice dnd *35" {
		t.Fatalf("set %v", h.set)
	}
	h.assertClean()
}

func TestPlayedToneIsTheAckTone(t *testing.T) {
	h := newHarness(t)
	h.a1.Dial("*30")
	h.advance(2 * time.Second)
	found := false
	for _, a := range h.ast.Actions() {
		if strings.HasPrefix(a, "play ") && strings.HasSuffix(a, "tone:1400") {
			found = true
		}
	}
	if !found {
		t.Fatalf("actions %v", h.ast.Actions())
	}
	h.assertClean()
}

// A blind transfer to an extension rings it for the transfer's ring time
// (engine.DefaultFeatures: 20 s), not the status's, also when the
// statuses' application rings it, and then rings the transferrer again.
func TestABlindTransferRingsForTheTransfersTime(t *testing.T) {
	h := newHarness(t)
	h.c1.Dial("201")
	h.settle()
	h.a1.Answer()
	h.settle()
	if !h.c1.TalksTo(h.a1) {
		t.Fatal("Carol does not talk to Alice")
	}
	if err := h.eng.Transfer(context.Background(), "c1", "alice", "202"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !h.b1.Ringing() {
		t.Fatal("Bob does not ring")
	}
	h.advance(19 * time.Second)
	if !h.b1.Ringing() {
		t.Fatal("Bob stopped ringing before the transfer's ring time")
	}
	h.advance(time.Second)
	if h.b1.Ringing() || !h.a1.Ringing() {
		t.Fatalf("after 20 s: Bob rings %v, Alice rings again %v", h.b1.Ringing(), h.a1.Ringing())
	}
	h.c1.HangUp()
	h.settle()
	h.assertClean()
}

// Declining on one device declines the call on all of them, the mobile
// too, and the busy rule takes it; the others stop as answered
// elsewhere, so they show no missed call (docs/own-devices.md).
func TestDecliningOnOneDeviceDeclinesOnAll(t *testing.T) {
	h := newHarness(t)
	a2 := h.device(h.alice, "a2", fake.Behaviour{})
	h.state("alice", func(st *forwarding.State) {
		st.MobileNumber = mobileAlice
		profile(st, forwarding.Available, func(p *forwarding.Profile) {
			p.RingMobile = true
			p.Forward.Busy.Internal = to("extension", "dave")
		})
	})
	h.carrier.SetNumber(mobileAlice, fake.Behaviour{})
	h.c1.Dial("201")
	h.advance(time.Second)
	if !h.a1.Ringing() || !a2.Ringing() || len(h.carrier.Dials()) != 1 {
		t.Fatal("not everything rings")
	}
	a2.HangUp()
	h.settle()
	if h.a1.Ringing() || h.carrier.Calls() != 0 {
		t.Fatal("a1 or the mobile still rings after the decline")
	}
	if !h.d1.Ringing() {
		t.Fatal("the busy rule did not take the declined call")
	}
	rec := h.call("c1")
	for _, l := range rec.Legs {
		if l.DeviceID == "a1" || l.TrunkID == "1" {
			if l.Result != engine.LegDeclinedElsewhere || l.Cause != asterisk.CauseAnsweredElsewhere {
				t.Errorf("leg %+v", l)
			}
		}
	}
	h.c1.HangUp()
	h.assertClean()
}

func TestDecliningOnOneDeviceClearsWakeAndAppliesBusyRule(t *testing.T) {
	h := newHarness(t)
	aSleep := h.device(h.alice, "a-sleep", fake.Behaviour{})
	aSleep.SetOnline(false)
	h.wakeable["a-sleep"] = true
	h.wakeable["d-sleep"] = true
	dSleep := h.device(h.dave, "d-sleep", fake.Behaviour{})
	dSleep.SetOnline(false)
	h.state("alice", func(st *forwarding.State) {
		profile(st, forwarding.Available, func(p *forwarding.Profile) {
			p.Push = true
			p.Forward.Busy.Internal = to("extension", "dave")
		})
	})

	h.c1.Dial("201")
	h.settle()
	live, err := h.eng.Calls(context.Background())
	if err != nil || len(live) != 1 || len(live[0].WakeDevices) != 1 || live[0].WakeDevices[0] != "a-sleep" {
		t.Fatalf("alice sleeping device was not woken: %+v (%v)", live, err)
	}
	// Alice declines on her online device a1: her wake clears at once and the busy rule rings Dave.
	h.a1.HangUp()
	h.settle()
	if !h.d1.Ringing() {
		t.Fatal("busy rule did not forward immediately while a sleeping device was wakeable")
	}
	live, err = h.eng.Calls(context.Background())
	if err != nil || len(live) != 1 || len(live[0].WakeDevices) != 1 || live[0].WakeDevices[0] != "d-sleep" ||
		len(live[0].DeclinedWake) != 1 || live[0].DeclinedWake[0] != "a-sleep" {
		t.Fatalf("unexpected wake snapshot after decline and busy forward: %+v (%v)", live, err)
	}
	h.c1.HangUp()
	h.assertClean()
}

// A registered phone app whose socket went silent may be frozen: it rings
// over SIP and is woken as well (#868), as the person's push setting allows.
func TestASilentRegisteredAppRingsAndIsWoken(t *testing.T) {
	h := newHarness(t)
	aApp := h.device(h.alice, "a-app", fake.Behaviour{})
	h.wakeable["a-app"] = true
	h.state("alice", func(st *forwarding.State) {
		profile(st, forwarding.Available, func(p *forwarding.Profile) { p.Push = true })
	})

	h.c1.Dial("201")
	h.settle()
	live, err := h.eng.Calls(context.Background())
	if err != nil || len(live) != 1 || len(live[0].WakeDevices) != 0 || !aApp.Ringing() {
		t.Fatalf("a heard app: %+v (%v)", live, err)
	}
	h.c1.HangUp()
	h.settle()

	h.silent["a-app"] = true
	h.c1.Dial("201")
	h.settle()
	live, err = h.eng.Calls(context.Background())
	if err != nil || len(live) != 1 || len(live[0].WakeDevices) != 1 || live[0].WakeDevices[0] != "a-app" || !aApp.Ringing() {
		t.Fatalf("a silent app is not rung and woken: %+v (%v)", live, err)
	}
	h.c1.HangUp()
	h.assertClean()
}

// With push off in the current status the sleeping app is left out and the
// desk phone rings; in a status with push on it is woken (EXT-14).
func TestThePushOfTheCurrentStatusDecidesWhetherTheAppIsWoken(t *testing.T) {
	h := newHarness(t)
	h.device(h.alice, "a-app", fake.Behaviour{}).SetOnline(false)
	h.wakeable["a-app"] = true
	for status, push := range map[forwarding.Status]bool{forwarding.Available: true, forwarding.Custom1: false} {
		h.state("alice", func(st *forwarding.State) {
			st.Status = status
			profile(st, status, func(p *forwarding.Profile) { p.Push = push })
		})
		h.c1.Dial("201")
		h.settle()
		live, err := h.eng.Calls(context.Background())
		if err != nil || len(live) != 1 || (len(live[0].WakeDevices) == 1) != push || !h.a1.Ringing() {
			t.Errorf("%s with push %v: live %+v (%v), desk phone rings %v", status, push, live, err, h.a1.Ringing())
		}
		h.c1.HangUp()
		h.settle()
	}
	h.assertClean()
}

// A leg that went stops counting against the trunk's call limit at once,
// while its call goes on (#1236): Alice's mobile rang beside her desk
// phone for a call from outside, the desk phone took it, and with a limit
// of two Bob's outside call goes out beside it.
func TestTheMobilesLegFreesTheTrunkWhenTheDeskPhoneAnswers(t *testing.T) {
	h := newHarness(t)
	h.state("alice", func(st *forwarding.State) {
		st.MobileNumber = mobileAlice
		profile(st, forwarding.Available, func(p *forwarding.Profile) { p.RingMobile = true })
	})
	h.carrier.SetNumber(mobileAlice, fake.Behaviour{})
	h.carrier.CallIn("03023125001", asterisk.Party{Number: "04066969123"}, nil)
	h.advance(time.Second)
	if !h.a1.Ringing() || len(h.carrier.Dials()) != 1 {
		t.Fatalf("a1 %v, dials %v", h.a1.Ringing(), h.carrier.Dials())
	}
	h.a1.Answer()
	h.advance(time.Second)
	tr := h.routing.Trunks["1"]
	tr.CallLimit = 2
	h.routing.Trunks["1"] = tr
	h.carrier.SetNumber(outsideNum, fake.Behaviour{AnswerAfter: time.Second})
	h.b1.Dial("040 66969123")
	h.advance(2 * time.Second)
	if d := h.carrier.Dials(); len(d) != 2 || d[1].Number != outsideNum {
		t.Fatalf("Bob's call did not go out beside Alice's: %+v", d)
	}
}

// A device's forward key (a redirect, SIP 302) on a call that rings the
// extension alone sends the call where the person named, as their divert
// would: the other devices stop, the record names the divert on the
// extension's ring (#282).
func TestADevicesRedirectDivertsACallThatRingsTheExtensionAlone(t *testing.T) {
	h := newHarness(t)
	h.device(h.alice, "a2", fake.Behaviour{RespondAfter: time.Second, Redirect: "204"})
	h.c1.Dial("201")
	h.advance(2 * time.Second)
	if h.a1.Ringing() || !h.d1.Ringing() {
		t.Fatalf("after the redirect alice's a1 rings %v, dave %v", h.a1.Ringing(), h.d1.Ringing())
	}
	h.d1.Answer()
	h.settle()
	if !h.c1.TalksTo(h.d1) {
		t.Fatal("the caller does not talk to dave")
	}
	h.c1.HangUp()
	h.settle()
	rec := h.call("c1")
	diverted := false
	for _, s := range rec.Segments {
		diverted = diverted || s.Result == "diverted" && s.ExtensionID == "alice"
	}
	if !diverted || rec.AnsweredBy == nil || rec.AnsweredBy.ExtensionID != "dave" {
		t.Fatalf("record: answered by %+v, segments %+v", rec.AnsweredBy, rec.Segments)
	}
	h.assertClean()
}

// The redirect of an extension's only device diverts the call also when
// Asterisk sends the hang-up request (cause 23) before the Dial event that
// names the number: the leg waits for its end (#282).
func TestARedirectDivertsWhenTheHangupComesBeforeTheNumber(t *testing.T) {
	h := newHarness(t)
	erin := h.user("erin", "205", "Erin")
	h.device(erin, "e1", fake.Behaviour{RespondAfter: time.Second, Redirect: "204", RedirectHangupFirst: true})
	h.c1.Dial("205")
	h.advance(2 * time.Second)
	if !h.d1.Ringing() {
		t.Fatal("dave does not ring after erin's redirect")
	}
	h.d1.Answer()
	h.settle()
	if !h.c1.TalksTo(h.d1) {
		t.Fatal("the caller does not talk to dave")
	}
	h.c1.HangUp()
	h.settle()
	h.assertClean()
}

// A redirect the divert refuses (an emergency number, the extension
// itself, a number nobody has) is the device's decline: declined on every
// device, and the busy rule takes the call (#282).
func TestARedirectTheDivertRefusesIsTheDevicesDecline(t *testing.T) {
	for _, target := range []string{"112", "201", "999"} {
		h := newHarness(t)
		h.device(h.alice, "a2", fake.Behaviour{RespondAfter: time.Second, Redirect: target})
		h.state("alice", func(st *forwarding.State) {
			profile(st, forwarding.Available, func(p *forwarding.Profile) {
				p.Forward.Busy.Internal = to("extension", "dave")
			})
		})
		h.c1.Dial("201")
		h.advance(2 * time.Second)
		if h.a1.Ringing() || !h.d1.Ringing() {
			t.Fatalf("%s: a1 rings %v, the busy rule rings dave %v", target, h.a1.Ringing(), h.d1.Ringing())
		}
		h.c1.HangUp()
		h.settle()
		rec := h.call("c1")
		for _, l := range rec.Legs {
			if l.DeviceID == "a2" && l.Result != engine.LegRejected {
				t.Errorf("%s: the redirecting leg ended %s, want rejected", target, l.Result)
			}
		}
		for _, s := range rec.Segments {
			if s.Result == "diverted" {
				t.Errorf("%s: the call was diverted: %+v", target, rec.Segments)
			}
		}
		h.assertClean()
	}
}

// The provider's server of the first line sends nothing back: the mobile rings over the next
// line after seconds, over that one alone, beside the desk phone, which rings on (#3390).
func TestTheMobileGoesOnFromAServerThatSaysNothing(t *testing.T) {
	h := newHarness(t, func(r *engine.Routing) {
		second := r.Trunks["1"]
		second.ID, second.Name = "2", "Second"
		third := second
		third.ID, third.Name = "3", "Third"
		r.Trunks["2"], r.Trunks["3"] = second, third
		r.Outbound[0].TrunkIDs = []string{"1", "2", "3"}
	})
	second := h.ast.AddPhone("trk-2", asterisk.Party{}, fake.Behaviour{})
	third := h.ast.AddPhone("trk-3", asterisk.Party{}, fake.Behaviour{})
	h.state("alice", func(st *forwarding.State) {
		st.MobileNumber = mobileAlice
		profile(st, forwarding.Available, func(p *forwarding.Profile) { p.RingMobile = true })
	})
	h.carrier.SetNumber(mobileAlice, fake.Behaviour{Unreachable: true})
	h.c1.Dial("201")
	h.advance(5 * time.Second)
	if h.carrier.Calls() != 0 || !second.Ringing() || !h.a1.Ringing() {
		t.Fatalf("line 1 has %d calls, line 2 rings: %v, the desk phone: %v", h.carrier.Calls(), second.Ringing(), h.a1.Ringing())
	}
	if n := len(third.Dials()); n != 0 {
		t.Errorf("line 3 was dialled %d times while line 2 rings", n)
	}
	second.Answer()
	h.settle()
	if !h.c1.TalksTo(second) {
		t.Error("the caller does not talk to the mobile")
	}
	h.c1.HangUp()
	h.settle()
	h.assertClean()
}
