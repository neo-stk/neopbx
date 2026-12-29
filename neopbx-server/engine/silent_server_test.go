package engine

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// silentCallTo is a number the tests of silent servers call, and as line 1 gets it.
const silentCallTo, silentCallE164 = "04066969503", "+494066969503"

// saysNothing is a provider's server that is gone: Asterisk gives it up after 32 s.
var saysNothing = fake.Behaviour{Unreachable: true}

// silentServerHarness has line 1, whose server says nothing, and line 2, which answers.
func silentServerHarness(t *testing.T, change ...func(*Routing)) (*routingHarness, *lineHooks) {
	t.Helper()
	h := newRoutingHarness(t, change...)
	port := &lineHooks{Port: h.ast}
	h.stopEngine()
	h.cfg.Asterisk = port
	h.startEngine()
	h.carrierA.SetNumber(silentCallE164, saysNothing)
	h.carrierB.SetNumber(silentCallTo, fake.Behaviour{AnswerAfter: time.Second})
	return h, port
}

func connects(id string) func(*Routing) {
	return func(r *Routing) {
		line := r.Trunks[id]
		line.Connects = true
		r.Trunks[id] = line
	}
}

// An ordinary call leaves a server that sends nothing back after four seconds, eight
// over TCP and TLS, for the line's second server or the next line.
func TestAnOutsideCallLeavesAServerThatSaysNothing(t *testing.T) {
	second := func(r *Routing) {
		line := r.Trunks["1"]
		line.Second, line.CallLimit = true, 1 // the call itself takes the line's only place
		r.Trunks["1"] = line
	}
	for name, tc := range map[string]struct {
		change []func(*Routing)
		after  time.Duration
		dials  string
	}{
		"to the next line":               {after: serverSilence, dials: "1 2"},
		"to the next line, over TCP":     {change: []func(*Routing){connects("1")}, after: connectSilence, dials: "1 2"},
		"to the line's second server":    {change: []func(*Routing){second}, after: serverSilence, dials: "1 1-2"},
		"only the next line is over TCP": {change: []func(*Routing){connects("2")}, after: serverSilence, dials: "1 2"},
	} {
		t.Run(name, func(t *testing.T) {
			h, _ := silentServerHarness(t, tc.change...)
			to, line := h.carrierB, "2"
			if tc.dials == "1 1-2" {
				to, line = h.ast.AddPhone("trk-1"+SecondServerSuffix, asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second}), "1"
			}
			h.a1.Dial(silentCallTo)
			h.advance(tc.after - 100*time.Millisecond)
			wantDials(t, h, "1")
			h.advance(100 * time.Millisecond)
			wantDials(t, h, tc.dials)
			if h.carrierA.Calls() != 0 {
				t.Error("the silent server still has the call")
			}
			h.advance(2 * time.Second)
			wantTalk(t, h, to, "after the silent server")
			h.a1.HangUp()
			h.settle()
			rec := h.call("c1")
			if rec.Outcome != OutcomeAnswered || rec.TrunkID != line || rec.Legs[1].Result != LegUnavailable {
				t.Errorf("record %+v", rec)
			}
			h.assertClean()
		})
	}
}

// What is left to try counts as it is once the silent server has given its place back: the
// second server of a line at its call limit, and that of a later line whose first is down.
func TestAnOutsideCallFindsASecondServerToGoTo(t *testing.T) {
	for name, tc := range map[string]struct {
		line  string // whose second server takes the call
		dials string
	}{
		"of the full line":   {line: "1", dials: "1 1-2"},
		"of the line behind": {line: "2", dials: "1 2-2"},
	} {
		t.Run(name, func(t *testing.T) {
			h, _ := silentServerHarness(t, func(r *Routing) {
				line := r.Trunks[tc.line]
				line.Second = true
				if tc.line == "1" {
					line.CallLimit = 1
				}
				r.Trunks[tc.line] = line
			})
			h.stopEngine()
			h.cfg.TrunkDown = func(id string) bool { return id == "2" } // the first server of line 2
			h.startEngine()
			h.settle()
			second := h.ast.AddPhone("trk-"+tc.line+SecondServerSuffix, asterisk.Party{}, fake.Behaviour{AnswerAfter: time.Second})
			h.a1.Dial(silentCallTo)
			h.advance(serverSilence + 2*time.Second)
			wantDials(t, h, tc.dials)
			wantTalk(t, h, second, "after the silent server")
			h.a1.HangUp()
			h.advance(time.Minute)
			h.assertClean()
		})
	}
}

// A server that said anything keeps the call, and so does a silent one when there is
// nothing else to try: no other line, or none that can take the call now.
func TestAnOutsideCallStaysWithItsServer(t *testing.T) {
	limited := func(r *Routing) {
		line := r.Trunks["2"]
		line.CallLimit = 1
		r.Trunks["2"] = line
	}
	for name, tc := range map[string]struct {
		change []func(*Routing)
		first  fake.Behaviour
		busy   bool // line 2 has a call
		down   bool // line 2 is not signed in
	}{
		"it says 100 Trying":   {first: fake.Behaviour{RespondAfter: 20 * time.Second, AnswerAfter: time.Second}},
		"it sends early media": {first: fake.Behaviour{Progress: true, AnswerAfter: 20 * time.Second}},
		"it rings":             {first: fake.Behaviour{AnswerAfter: 20 * time.Second}},
		"no other line":        {first: saysNothing, change: []func(*Routing){func(r *Routing) { delete(r.Trunks, "2") }}},
		"the other is full":    {first: saysNothing, change: []func(*Routing){limited}, busy: true},
		"the other is down":    {first: saysNothing, down: true},
	} {
		t.Run(name, func(t *testing.T) {
			h, _ := silentServerHarness(t, tc.change...)
			h.stopEngine()
			h.cfg.TrunkDown = func(id string) bool { return tc.down && id == "2" }
			h.startEngine()
			h.settle()
			h.carrierA.SetNumber(silentCallE164, tc.first)
			before := ""
			if tc.busy {
				h.carrierA.SetNumber("+494066969504", refuses)
				h.b1.Dial("04066969504")
				h.advance(2 * time.Second)
				before = "1 2 "
			}
			h.a1.Dial(silentCallTo)
			h.advance(connectSilence + 5*time.Second)
			if wantDials(t, h, before+"1"); h.carrierA.Calls() != 1 {
				t.Errorf("line 1 has %d calls: %+v", h.carrierA.Calls(), h.call("c1"))
			}
			h.a1.HangUp()
			h.advance(time.Minute)
		})
	}
}

// Every server says nothing: the call goes from one to the next, and stays with the last
// until Asterisk gives that one up.
func TestAnOutsideCallStaysWithTheLastSilentServer(t *testing.T) {
	h, _ := silentServerHarness(t)
	h.carrierB.SetNumber(silentCallTo, saysNothing)
	h.a1.Dial(silentCallTo)
	h.advance(serverSilence + 20*time.Second)
	if wantDials(t, h, "1 2"); h.carrierB.Calls() != 1 {
		t.Fatalf("line 2 has %d calls", h.carrierB.Calls())
	}
	h.advance(13 * time.Second)
	if rec := h.call("c1"); rec.Outcome != OutcomeTrunksFailed {
		t.Errorf("record %+v", rec)
	}
	h.advance(time.Minute)
	h.assertClean()
}

// The server that is left answers in that moment. Once Asterisk hung it up nobody hears
// it, and the next line has the call; when Asterisk could not, the caller is connected and
// nobody else is called.
func TestAServerThatAnswersAsItIsLeft(t *testing.T) {
	for name, hungUp := range map[string]bool{"Asterisk hung it up": true, "Asterisk did not": false} {
		t.Run(name, func(t *testing.T) {
			h, port := silentServerHarness(t)
			port.silent = true
			h.carrierA.SetNumber(silentCallE164, fake.Behaviour{RespondAfter: serverSilence - 100*time.Millisecond, AnswerAfter: time.Hour})
			port.set(&port.hangup, func(context.Context) error {
				port.set(&port.hangup, nil)
				h.carrierA.Answer()
				if hungUp {
					return nil
				}
				h.ast.ReleaseEvents("c1-1")
				return errNoAnswer
			})
			h.a1.Dial(silentCallTo)
			h.settle()
			h.ast.HoldEvents("c1-1")
			h.advance(serverSilence)
			h.ast.ReleaseEvents("c1-1")
			h.advance(2 * time.Second)
			line, dials := h.carrierA, "1"
			if hungUp {
				line, dials = h.carrierB, "1 2"
			}
			wantDials(t, h, dials)
			wantTalk(t, h, line, "after the late answer")
			h.a1.HangUp()
			h.advance(time.Minute)
			h.assertClean()
		})
	}
}

// Asterisk does not say whether anything came back: the line is not hung up for that. It
// is asked again until it does.
func TestAnOutsideCallAsksUntilAsteriskSaysThatNothingCame(t *testing.T) {
	h, port := silentServerHarness(t)
	port.set(&port.heard, func(context.Context) error { return errNoAnswer })
	h.a1.Dial(silentCallTo)
	h.advance(serverSilence + 5*time.Second)
	wantDials(t, h, "1")
	port.set(&port.heard, nil)
	h.advance(3 * time.Second)
	wantDials(t, h, "1 2")
	wantTalk(t, h, h.carrierB, "after the answer")
	h.a1.HangUp()
	h.advance(time.Minute)
	h.assertClean()
}

// A line refuses the number a forwarded call shows, and gets it again with its own: that
// one has its own four seconds.
func TestTheCallWithTheLinesOwnNumberHasItsOwnTime(t *testing.T) {
	h, _ := silentServerHarness(t, func(r *Routing) {
		line := r.Trunks["1"]
		line.ForeignNumbers = true
		r.Trunks["1"] = line
	})
	shown := h.ast.AddPhone(ForeignEndpointPrefix+"1", asterisk.Party{},
		fake.Behaviour{RespondAfter: serverSilence - 100*time.Millisecond, FailCause: asterisk.CauseRejected, FailSIP: 403})
	h.a1.Dial(silentCallTo)
	h.settle()
	if err := h.eng.Exec(t.Context(), func() {
		c := h.eng.calls["c1"]
		d := c.app.(*OutboundDial).d
		d.Trunks[0].ShownE164 = "+494066969123"
		c.Enter(newOutboundDial(d, false))
	}); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.advance(serverSilence + 3*time.Second)
	if wantDials(t, h, "1 1"); len(shown.Dials()) != 1 {
		t.Fatalf("the caller's number went out %d times", len(shown.Dials()))
	}
	h.advance(time.Second)
	wantDials(t, h, "1 1 2")
	h.a1.HangUp()
	h.advance(time.Minute)
	h.assertClean()
}
