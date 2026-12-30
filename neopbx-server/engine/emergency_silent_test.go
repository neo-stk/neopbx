package engine

import (
	"context"
	"maps"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// heldReads is an Asterisk that is slow to tell about a channel: the next
// questions wait until goOn, or until the server gives them up. What is told is
// how the channel was when it was asked about.
type heldReads struct {
	asterisk.Port
	mu      sync.Mutex
	next    int  // how many questions are held
	silent  bool // the application is not told either
	asked   int
	release chan struct{}
	gaveUp  func() // runs as a question is given up

	// The next hangs hang-ups wait too, and are carried out when hangUp lets them
	// go on, or, with done, at once and only their answer is lost.
	hangs, hung int
	done        bool
	let         chan struct{}
}

func (p *heldReads) Hangup(ctx context.Context, id asterisk.ChannelID, cause asterisk.Cause) error {
	p.mu.Lock()
	let, done, hold := p.let, p.done, p.hangs > 0
	if hold {
		p.hangs--
		p.hung++
	}
	p.mu.Unlock()
	if hold && done {
		_ = p.Port.Hangup(ctx, id, cause)
	}
	if hold {
		if err := p.wait(ctx, let, nil); err != nil {
			return err
		}
	}
	return p.Port.Hangup(ctx, id, cause)
}

func (p *heldReads) holdHangups(n int, done bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.hangs, p.hung, p.done, p.let = n, 0, done, make(chan struct{})
}

// hangUp carries out the hang-ups that wait.
func (p *heldReads) hangUp() { close(p.let) }

// waitHangups waits until n hang-ups were held.
func (p *heldReads) waitHangups(t *testing.T, n int) {
	t.Helper()
	p.waitFor(t, n, &p.hung, "to hang up")
}

// held is what the questions held now wait for.
func (p *heldReads) held() chan struct{} {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.release
}

func (p *heldReads) wait(ctx context.Context, release chan struct{}, gaveUp func()) error {
	select {
	case <-release:
		return nil
	case <-ctx.Done():
		if gaveUp != nil {
			gaveUp()
		}
		return &asterisk.Error{Op: "ask", Kind: asterisk.ErrUnavailable, Err: ctx.Err()}
	}
}

func (p *heldReads) Channel(ctx context.Context, id asterisk.ChannelID) (asterisk.Channel, error) {
	p.mu.Lock()
	release, gaveUp := p.release, p.gaveUp
	hold := p.next > 0
	if hold {
		p.next--
		p.asked++
	}
	p.mu.Unlock()
	ch, err := p.Port.Channel(ctx, id)
	if hold {
		if err := p.wait(ctx, release, gaveUp); err != nil {
			return asterisk.Channel{}, err
		}
	}
	return ch, err
}

func (p *heldReads) Application(ctx context.Context) (asterisk.Application, error) {
	p.mu.Lock()
	release, silent := p.release, p.silent
	p.mu.Unlock()
	if silent {
		if err := p.wait(ctx, release, nil); err != nil {
			return asterisk.Application{}, err
		}
	}
	return p.Port.Application(ctx)
}

// hold keeps the next n questions about a channel back, with silent also those
// about the application.
func (p *heldReads) hold(n int, silent bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.next, p.silent, p.asked, p.release = n, silent, 0, make(chan struct{})
}

// goOn has Asterisk answer what it was asked, and everything from now on.
func (p *heldReads) goOn() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.next, p.silent = 0, false
	close(p.release)
}

// waitAsked waits until n questions are held at once.
func (p *heldReads) waitAsked(t *testing.T, n int) {
	t.Helper()
	p.waitFor(t, n, &p.asked, "about")
}

func (p *heldReads) waitFor(t *testing.T, n int, count *int, what string) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		p.mu.Lock()
		asked := *count
		p.mu.Unlock()
		if asked >= n {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("Asterisk was asked %s %d channels, want %d", what, asked, n)
		}
	}
}

// handled waits until the engine has handled what is here, not for questions
// that are out, and fails when a question holds the loop up.
func (h *routingHarness) handled() {
	h.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	for range 5 {
		if _, err := h.eng.Stats(ctx); err != nil {
			h.t.Fatalf("a question to Asterisk holds up every call: %v", err)
		}
		for h.ast.Pending() > 0 && ctx.Err() == nil {
			time.Sleep(time.Millisecond)
		}
	}
}

// ringsUntilTheEnd is an emergency call on lines that only ring, with timeout
// for each request to Asterisk, a moment before line 1's ring time ends. two
// has a second leg on line 2 beside it, whose ring time ends then too.
func ringsUntilTheEnd(t *testing.T, timeout time.Duration, lines int, two bool) (*routingHarness, *fake.Phone, *heldReads) {
	t.Helper()
	h, third := withLine3(t)
	for id := range h.r.Trunks {
		if int(id[0]-'0') > lines {
			delete(h.r.Trunks, id)
		}
	}
	h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: time.Hour})
	h.carrierB.SetNumber("112", fake.Behaviour{AnswerAfter: time.Hour})
	port := &heldReads{Port: h.ast}
	h.stopEngine()
	h.cfg.CommandTimeout, h.cfg.Asterisk = timeout, port
	h.startEngine()
	h.a1.Dial("112")
	h.settle()
	ring := DefaultEmergencyRing
	if two {
		h.restart(func() { strayLegOn(t, h, "2") })
	}
	if lines == 1 || two && lines == 2 {
		ring = h.eng.cfg.OutboundRingTimeout
	}
	h.advance(ring - time.Second)
	return h, third, port
}

// toTheEnd lets the ring time end, with n questions to Asterisk held.
func (h *routingHarness) toTheEnd(port *heldReads, n int, silent bool) {
	h.t.Helper()
	port.hold(n, silent)
	h.clk.Advance(time.Second)
	port.waitAsked(h.t, n)
}

// Asterisk does not tell whether a line of an emergency call is up as its ring
// time ends. All lines are asked about at once and every other call is served;
// the call goes on after the pair wait.
func TestAnEmergencyCallGoesOnWhenAsteriskDoesNotTellAboutItsLines(t *testing.T) {
	const timeout = 400 * time.Millisecond
	for _, tc := range []struct {
		name  string
		lines int
		two   bool
		check func(h *routingHarness, third *fake.Phone) bool
	}{
		{"one line, another to go", 2, false, func(h *routingHarness, _ *fake.Phone) bool {
			return h.carrierA.Calls() == 0 && len(h.carrierB.Dials()) == 1
		}},
		{"two lines, another to go", 3, true, func(h *routingHarness, third *fake.Phone) bool {
			return h.carrierA.Calls()+h.carrierB.Calls() == 0 && len(third.Dials()) == 1
		}},
		{"the last line", 1, false, func(h *routingHarness, _ *fake.Phone) bool {
			return h.call("c1").Outcome == OutcomeNoAnswer && len(h.carrierA.Dials()) == 1
		}},
		{"two lines, the last ones", 2, true, func(h *routingHarness, _ *fake.Phone) bool {
			return h.call("c1").Outcome == OutcomeNoAnswer && len(h.carrierA.Dials()) == 1
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, third, port := ringsUntilTheEnd(t, timeout, tc.lines, tc.two)
			endsAtTwoMinutes(h)
			n := 1
			h.ast.FailChannelReads(lineChannel(h, "1"), 1000)
			if tc.two {
				n = 2
				h.ast.FailChannelReads("c1-9", 1000)
			}
			began := time.Now()
			h.toTheEnd(port, n, false)
			h.handled()
			if took := time.Since(began); took > timeout/2 {
				t.Errorf("the lines were asked about and the other calls served after %v, want at once", took)
			}
			h.advance(emergencyPairWait - time.Second)
			if h.carrierA.Calls()+h.carrierB.Calls() == 0 || h.call("c1").Ended() {
				t.Fatalf("a line that may have answered was left: %v", h.ast.Leftovers())
			}
			h.advance(2 * time.Second)
			if !tc.check(h, third) {
				t.Fatalf("the call did not go on: %v", h.ast.Leftovers())
			}
			h.a1.HangUp()
			h.settle()
			h.advance(time.Minute)
			h.assertClean()
		})
	}
	// The route is through: back to the line left first (#2264)
	t.Run("the route's last line", func(t *testing.T) {
		h, _, _ := ringsUntilTheEnd(t, timeout, 2, false)
		endsAtTwoMinutes(h)
		h.advance(2 * time.Second)
		h.ast.FailChannelReads(lineChannel(h, "2"), 1000)
		h.advance(DefaultEmergencyRing + emergencyPairWait)
		if len(h.carrierA.Dials()) != 2 || len(h.carrierB.Dials()) != 1 || h.carrierA.Calls() != 1 || h.carrierB.Calls() != 0 {
			t.Fatalf("line 1 %d dials, line 2 %d; %v", len(h.carrierA.Dials()), len(h.carrierB.Dials()), h.ast.Leftovers())
		}
		h.a1.HangUp()
		h.assertClean()
	})
}

// A line answers while Asterisk is asked about it at the ring time: the caller is
// connected to it, also when the question ends without an answer or tells how the
// line was before. The next line is not dialled.
func TestAnEmergencyCallKeepsALineThatAnswersWhileAsteriskIsAsked(t *testing.T) {
	connected := func(t *testing.T, h *routingHarness) {
		t.Helper()
		h.settle()
		if !h.a1.TalksTo(h.carrierA) || len(h.carrierA.Dials()) != 1 || len(h.carrierB.Dials()) != 0 {
			t.Fatalf("a1 talks to line 1 %v, line 1 %d dials, line 2 %d; %v", h.a1.TalksTo(h.carrierA),
				len(h.carrierA.Dials()), len(h.carrierB.Dials()), h.ast.Leftovers())
		}
		h.a1.HangUp()
		h.assertClean()
	}
	for name, lines := range map[string]int{"another to go": 2, "the last line": 1} {
		for how, timeout := range map[string]time.Duration{"told late": 5 * time.Second, "never told": 200 * time.Millisecond} {
			t.Run(name+", "+how, func(t *testing.T) {
				h, _, port := ringsUntilTheEnd(t, timeout, lines, false)
				h.toTheEnd(port, 1, false)
				h.carrierA.Answer()
				h.handled()
				if !h.a1.TalksTo(h.carrierA) {
					t.Error("the answer waits for the question")
				}
				if how == "told late" {
					port.goOn()
				}
				connected(t, h)
			})
		}
	}
	// The event of its answer is late, and Asterisk cannot tell about the channel
	for name, lines := range map[string]int{"another to go": 2, "the last line": 1} {
		t.Run(name+", not told and its event late", func(t *testing.T) {
			h, _, _ := ringsUntilTheEnd(t, 5*time.Second, lines, false)
			line := lineChannel(h, "1")
			h.ast.HoldEvents(line)
			h.ast.FailChannelReads(line, 3)
			h.carrierA.Answer()
			h.advance(3 * time.Second)
			h.ast.ReleaseEvents(line)
			connected(t, h)
		})
	}
	t.Run("as the question is given up", func(t *testing.T) {
		// The loop is busy until both are here. Which it takes first is left to
		// chance
		for range 12 {
			h, _, port := ringsUntilTheEnd(t, 50*time.Millisecond, 2, false)
			both := make(chan struct{})
			port.gaveUp = func() {
				h.carrierA.Answer()
				time.AfterFunc(30*time.Millisecond, func() { close(both) })
			}
			h.toTheEnd(port, 1, false)
			if err := h.eng.Exec(context.Background(), func() { <-both }); err != nil {
				t.Fatal(err)
			}
			connected(t, h)
		}
	})
	// Asterisk stood still. It tells that the line rings before it reads the
	// answer that came meanwhile.
	for name, timeout := range map[string]time.Duration{"within one question": 5 * time.Second, "for longer": 300 * time.Millisecond} {
		t.Run("Asterisk stands still "+name, func(t *testing.T) {
			h, _, port := ringsUntilTheEnd(t, timeout, 2, false)
			h.toTheEnd(port, 1, true)
			time.Sleep(catchUp + 100*time.Millisecond)
			if name == "for longer" {
				h.settle()
				if h.carrierA.Calls() != 1 {
					t.Fatalf("the line was hung up while Asterisk answers nothing: %v", h.ast.Leftovers())
				}
				h.toTheEnd(port, 1, true) // asked again
			}
			port.goOn()
			time.AfterFunc(catchUp/5, func() { h.carrierA.Answer() })
			connected(t, h)
		})
	}
}

// Asterisk answers nothing for much longer than one question takes: the ring
// time's end is not lost, and the next line rings once Asterisk goes on.
func TestAnEmergencyCallGoesOnOnceAnAsteriskThatStoodStillAnswers(t *testing.T) {
	h, third, port := ringsUntilTheEnd(t, 50*time.Millisecond, 3, false)
	line := lineChannel(h, "1")
	port.hold(1000, true)
	h.advance(5 * time.Second)
	if h.carrierA.Calls() != 1 || len(h.carrierB.Dials()) != 0 {
		t.Fatalf("while it answers nothing: line 1 %d calls, line 2 %d dials", h.carrierA.Calls(), len(h.carrierB.Dials()))
	}
	port.goOn()
	h.advance(time.Second)
	if n := h.ast.Count("hangup " + string(line)); n != 1 {
		t.Errorf("line 1 was hung up %d times", n)
	}
	if h.carrierA.Calls() != 0 || len(h.carrierB.Dials()) != 1 || h.carrierB.Calls() != 1 || len(third.Dials()) != 0 {
		t.Fatalf("line 1 %d calls, line 2 %d dials, line 3 %d; %v", h.carrierA.Calls(), len(h.carrierB.Dials()), len(third.Dials()), h.ast.Leftovers())
	}
	h.a1.HangUp()
	h.assertClean()
}

// A line fails by itself while Asterisk answers nothing as its ring time ends.
// That says nothing about the lines after it: the last one refuses the call, and
// it goes back to the line it left.
func TestAnEmergencyCallForgetsTheSilenceWithTheLine(t *testing.T) {
	h, third, port := ringsUntilTheEnd(t, 50*time.Millisecond, 3, false)
	h.advance(4 * DefaultEmergencyRing) // once through, and line 1 left again
	port.hold(1000, true)
	h.advance(2 * time.Second)
	h.carrierB.HangUp()
	h.settle()
	port.goOn()
	if len(third.Dials()) != 2 || len(h.carrierA.Dials()) != 2 {
		t.Fatalf("line 3 was dialled %d times, line 1 %d", len(third.Dials()), len(h.carrierA.Dials()))
	}
	third.HangUp()
	h.settle()
	if len(h.carrierA.Dials()) != 3 || h.carrierA.Calls() != 1 {
		t.Fatalf("the call did not go back to line 1: record %+v, %v", h.call("c1"), h.ast.Leftovers())
	}
	h.a1.HangUp()
	h.assertClean()
}

// What happens to an emergency call while Asterisk is asked at the ring time
// counts before the late answer: the call goes on once, not twice.
func TestAnEmergencyCallGoesOnOnceWhenAsteriskTellsLate(t *testing.T) {
	const timeout = 5 * time.Second
	// told lets Asterisk answer and checks which lines ring, each dialled once
	told := func(t *testing.T, h *routingHarness, port *heldReads, third *fake.Phone, calls, dials [3]int) {
		t.Helper()
		port.goOn()
		h.settle()
		var c, d [3]int
		for i, p := range []*fake.Phone{h.carrierA, h.carrierB, third} {
			c[i], d[i] = p.Calls(), len(p.Dials())
		}
		if c != calls || d != dials {
			t.Fatalf("lines 1 to 3 ring %v and were dialled %v, want %v and %v; %v", c, d, calls, dials, h.ast.Leftovers())
		}
		h.a1.HangUp()
		h.advance(time.Minute)
		h.assertClean()
	}
	t.Run("the line fails", func(t *testing.T) {
		h, third, port := ringsUntilTheEnd(t, timeout, 3, false)
		h.toTheEnd(port, 1, false)
		h.carrierA.HangUp()
		h.handled()
		if h.carrierB.Calls() != 1 {
			t.Fatal("line 2 waits for the question about line 1")
		}
		told(t, h, port, third, [3]int{0, 1, 0}, [3]int{1, 1, 0})
	})
	t.Run("the line fails, and the next one's time ends too", func(t *testing.T) {
		h, third, port := ringsUntilTheEnd(t, timeout, 3, false)
		h.toTheEnd(port, 1, false)
		h.carrierA.HangUp()
		h.handled()
		first := port.release
		h.ast.HoldEvents(lineChannel(h, "2"))
		h.carrierB.Answer()
		port.hold(1, false)
		h.clk.Advance(DefaultEmergencyRing)
		port.waitAsked(t, 1)
		close(first)
		time.Sleep(50 * time.Millisecond)
		h.handled()
		if h.carrierB.Calls() != 1 || len(third.Dials()) != 0 {
			t.Fatalf("line 2 was left on what was told about line 1: %v", h.ast.Leftovers())
		}
		port.goOn()
		h.ast.ReleaseEvents(lineChannel(h, "2"))
		h.settle()
		if !h.a1.TalksTo(h.carrierB) {
			t.Fatalf("line 2's answer did not connect: %v", h.ast.Leftovers())
		}
		h.a1.HangUp()
		h.assertClean()
	})
	t.Run("the caller hangs up", func(t *testing.T) {
		h, third, port := ringsUntilTheEnd(t, timeout, 3, false)
		h.toTheEnd(port, 1, false)
		h.a1.HangUp()
		h.handled()
		told(t, h, port, third, [3]int{}, [3]int{1, 0, 0})
	})
	// The recheck after a restart: at 3 seconds, while the question is out
	restarted := func(t *testing.T, between func(h *routingHarness)) (*routingHarness, *fake.Phone, *heldReads) {
		h, third, port := ringsUntilTheEnd(t, timeout, 3, false)
		h.restart(func() { between(h) })
		h.toTheEnd(port, 1, false)
		return h, third, port
	}
	t.Run("the recheck finds the line gone", func(t *testing.T) {
		h, third, port := restarted(t, func(h *routingHarness) { h.ast.FailChannelReads(lineChannel(h, "1"), 1) })
		h.ast.HoldEvents(lineChannel(h, "1"))
		h.carrierA.HangUp()
		h.clk.Advance(recheckEvery)
		for end := time.Now().Add(5 * time.Second); h.carrierB.Calls() != 1; h.handled() {
			if time.Now().After(end) {
				t.Fatalf("the recheck did not go on: %v", h.ast.Leftovers())
			}
			time.Sleep(time.Millisecond)
		}
		told(t, h, port, third, [3]int{0, 1, 0}, [3]int{1, 1, 0})
	})
	t.Run("the recheck finds another line that rings", func(t *testing.T) {
		h, third, port := restarted(t, func(h *routingHarness) {
			strayLegOn(t, h, "2")
			h.ast.FailVariableReads("c1-9", 3)
		})
		h.clk.Advance(recheckEvery)
		h.handled()
		told(t, h, port, third, [3]int{1, 1, 0}, [3]int{1, 1, 0})
	})
}

// Asterisk answers nothing as the last line's ring time ends. The call does not
// end until it speaks: a line that answered meanwhile connects, one that only rang
// ends the call, once. One that stays silent ends it after silentFor.
func TestAnEmergencyCallsLastLineWaitsForAnAsteriskThatStandsStill(t *testing.T) {
	const timeout = 600 * time.Millisecond
	// stands is the call after Asterisk was silent for more than one question
	stands := func(t *testing.T) (*routingHarness, *heldReads) {
		t.Helper()
		h, _, port := ringsUntilTheEnd(t, timeout, 1, false)
		endsAtTwoMinutes(h)
		port.hold(1000, true)
		h.clk.Advance(time.Second)
		port.waitAsked(t, 1)
		h.settle()
		h.clk.Advance(catchUp)
		h.settle()
		if h.call("c1").Ended() || h.carrierA.Calls() != 1 || h.a1.Hears() != "ringback" {
			t.Fatalf("while Asterisk is silent: record %+v, line 1 %d calls, the caller hears %s", h.call("c1"), h.carrierA.Calls(), h.a1.Hears())
		}
		return h, port
	}
	connected := func(t *testing.T, h *routingHarness) {
		t.Helper()
		if !h.a1.TalksTo(h.carrierA) || len(h.carrierA.Dials()) != 1 {
			t.Fatalf("the line that answered is not connected: %v, record %+v", h.ast.Leftovers(), h.call("c1"))
		}
		h.a1.HangUp()
		h.assertClean()
	}
	t.Run("the line answered", func(t *testing.T) {
		h, port := stands(t)
		endsAtTwoMinutes(h)
		line := lineChannel(h, "1")
		h.ast.HoldEvents(line)
		h.carrierA.Answer()
		port.goOn()
		h.advance(catchUp)
		h.ast.ReleaseEvents(line)
		h.settle()
		connected(t, h)
	})
	t.Run("it only rang", func(t *testing.T) {
		h, port := stands(t)
		endsAtTwoMinutes(h)
		line := lineChannel(h, "1")
		port.goOn()
		h.advance(time.Minute)
		rec := h.call("c1")
		if rec.Outcome != OutcomeNoAnswer || rec.Cause != asterisk.CauseNoAnswer || len(h.carrierA.Dials()) != 1 || h.ast.Count("hangup "+string(line)) != 1 {
			t.Fatalf("record %+v, line 1 %d dials, hung up %d times", rec, len(h.carrierA.Dials()), h.ast.Count("hangup "+string(line)))
		}
		h.assertClean()
	})
	// Asterisk tells how the line was and only then reads its answer, whose
	// event does not come: the connection went meanwhile.
	t.Run("the answer is read late and its event is lost", func(t *testing.T) {
		h, port := stands(t)
		endsAtTwoMinutes(h)
		line := lineChannel(h, "1")
		h.ast.HoldEvents(line)
		port.goOn()
		time.AfterFunc(catchUp/2, func() { h.carrierA.Answer() })
		h.advance(catchUp)
		if h.call("c1").Ended() || h.carrierA.Calls() != 1 {
			t.Fatalf("the line that answered was hung up: %+v", h.call("c1"))
		}
		h.ast.ReleaseEvents(line)
		h.settle()
		connected(t, h)
	})
	// It answers a question just before the server gives it up: no time is left
	// for the line's answer to be read.
	t.Run("it speaks at the end of a question", func(t *testing.T) {
		h, port := stands(t)
		endsAtTwoMinutes(h)
		release := port.held()
		time.AfterFunc(timeout-60*time.Millisecond, func() {
			port.mu.Lock()
			port.next, port.silent = 0, false
			port.mu.Unlock()
			close(release)
			time.AfterFunc(100*time.Millisecond, func() { h.carrierA.Answer() })
		})
		h.clk.Advance(catchUp)
		h.settle()
		h.advance(catchUp)
		connected(t, h)
	})
	t.Run("it stays silent", func(t *testing.T) {
		h, _, port := ringsUntilTheEnd(t, 5*time.Millisecond, 1, false)
		endsAtTwoMinutes(h)
		port.hold(1000000, true)
		h.advance(silentFor)
		if h.call("c1").Ended() {
			t.Fatal("the call ended while Asterisk may still speak")
		}
		h.advance(2 * time.Second)
		if h.call("c1").Outcome != OutcomeNoAnswer {
			t.Fatalf("the call does not end: %+v", h.call("c1"))
		}
		port.goOn()
		h.assertClean()
	})
	t.Run("the line gives up", func(t *testing.T) {
		h, port := stands(t)
		endsAtTwoMinutes(h)
		h.carrierA.HangUp()
		h.settle()
		if rec := h.call("c1"); rec.Outcome != OutcomeNoAnswer || len(h.carrierA.Dials()) != 1 {
			t.Fatalf("record %+v, line 1 %d dials", rec, len(h.carrierA.Dials()))
		}
		port.goOn()
		h.assertClean()
	})
}

// Asterisk does not answer the hang-up of the line an emergency call leaves, or
// ends with. Another emergency call is placed, connected and moved on meanwhile.
func TestAnEmergencyCallThatWaitsForAHangUpHoldsUpNoOther(t *testing.T) {
	const timeout = 1500 * time.Millisecond
	for name, last := range map[string]bool{"another line to go": false, "the last line": true} {
		for _, what := range []string{"placed", "answered", "its ring time ends"} {
			t.Run(name+", the other is "+what, func(t *testing.T) {
				h, third := withLine3(t)
				endsAtTwoMinutes(h)
				h.stopEngine()
				bob := h.bob
				bob.DepartmentID = "d2"
				h.dir.AddExtension(bob)
				h.r.DepartmentEmergency = map[string]EmergencyRoute{"d2": {TrunkID: "3"}}
				h.carrierA.SetNumber("112", fake.Behaviour{AnswerAfter: time.Hour})
				h.carrierB.SetNumber("112", fake.Behaviour{AnswerAfter: time.Hour})
				all, ring := maps.Clone(h.r.Trunks), DefaultEmergencyRing
				port := &heldReads{Port: h.ast}
				h.cfg.CommandTimeout, h.cfg.Asterisk = timeout, port
				if last {
					delete(h.r.Trunks, "2")
					delete(h.r.Trunks, "3")
				}
				h.startEngine()
				h.a1.Dial("112")
				h.settle()
				if last {
					ring = h.eng.cfg.OutboundRingTimeout
					maps.Copy(h.r.Trunks, all)
				}
				h.advance(ring - DefaultEmergencyRing + 100*time.Millisecond)
				if what != "placed" {
					h.b1.Dial("112")
					h.settle()
				}
				port.holdHangups(1, false)
				h.advance(DefaultEmergencyRing - 200*time.Millisecond)
				h.clk.Advance(100 * time.Millisecond)
				port.waitHangups(t, 1)
				began := time.Now()
				var went func() bool
				switch what {
				case "placed":
					h.b1.Dial("112")
					went = func() bool { return len(third.Dials()) == 1 }
				case "answered":
					third.Answer()
					went = func() bool { return h.b1.TalksTo(third) }
				default:
					h.clk.Advance(100 * time.Millisecond)
					went = func() bool { return len(third.Dials()) == 1 && third.Calls() == 0 && len(h.carrierA.Dials()) == 2 }
				}
				for !went() {
					if time.Since(began) > timeout/2 {
						t.Fatalf("the other emergency call waits for the hang-up: %v", h.ast.Leftovers())
					}
					time.Sleep(time.Millisecond)
				}
				h.a1.HangUp()
				h.b1.HangUp()
				h.advance(5 * time.Second)
				h.assertClean()
			})
		}
	}
}

// What a line does while its hang-up at the ring time is out counts after
// Asterisk's answer. The next line is dialled once, and only when the first is gone.
func TestAnEmergencyCallLeavesALineOnceItIsGone(t *testing.T) {
	const timeout = 300 * time.Millisecond
	// leaves is the call as the hang-up of line 1 is out
	leaves := func(t *testing.T, timeout time.Duration, n int, done bool) (*routingHarness, *heldReads) {
		t.Helper()
		h, _, port := ringsUntilTheEnd(t, timeout, 2, false)
		endsAtTwoMinutes(h)
		port.holdHangups(n, done)
		h.clk.Advance(time.Second)
		port.waitHangups(t, 1)
		h.handled()
		if !done && (h.carrierA.Calls() != 1 || len(h.carrierB.Dials()) != 0) {
			t.Fatalf("before line 1 is gone: line 1 %d calls, line 2 %d dials", h.carrierA.Calls(), len(h.carrierB.Dials()))
		}
		return h, port
	}
	// want checks how often the lines were dialled and which rings or talks
	want := func(t *testing.T, h *routingHarness, dialsA, dialsB, callsA, callsB int) {
		t.Helper()
		if a, b := len(h.carrierA.Dials()), len(h.carrierB.Dials()); a != dialsA || b != dialsB || h.carrierA.Calls() != callsA || h.carrierB.Calls() != callsB {
			t.Fatalf("line 1 %d dials, %d calls, line 2 %d and %d; want %d, %d, %d and %d; %v", a, h.carrierA.Calls(), b, h.carrierB.Calls(),
				dialsA, callsA, dialsB, callsB, h.ast.Leftovers())
		}
	}
	t.Run("it answers and is hung up", func(t *testing.T) {
		h, port := leaves(t, 5*time.Second, 1, false)
		endsAtTwoMinutes(h)
		h.carrierA.Answer()
		h.handled()
		if h.a1.TalksTo(h.carrierA) {
			t.Fatal("connected to a line that is being hung up")
		}
		port.hangUp()
		h.settle()
		want(t, h, 1, 1, 0, 1)
		h.a1.HangUp()
		h.assertClean()
	})
	t.Run("it answers and is not hung up", func(t *testing.T) {
		h, _ := leaves(t, timeout, 1, false)
		endsAtTwoMinutes(h)
		h.carrierA.Answer()
		h.settle()
		if !h.a1.TalksTo(h.carrierA) {
			t.Fatalf("the line that answered is not connected: %v", h.ast.Leftovers())
		}
		h.advance(time.Minute)
		want(t, h, 1, 0, 1, 0)
		h.a1.HangUp()
		h.assertClean()
	})
	t.Run("the hang-up gets no answer twice", func(t *testing.T) {
		h, port := leaves(t, timeout, 2, false)
		endsAtTwoMinutes(h)
		h.settle()
		want(t, h, 1, 0, 1, 0)
		h.advance(dialAgainWait)
		port.waitHangups(t, 2)
		want(t, h, 1, 0, 1, 0)
		h.advance(dialAgainWait)
		want(t, h, 1, 1, 0, 1)
		// Line 1 is kept to go back to, once
		h.advance(DefaultEmergencyRing)
		want(t, h, 2, 1, 1, 0)
		h.advance(DefaultEmergencyRing)
		want(t, h, 2, 2, 0, 1)
		h.advance(h.eng.cfg.OutboundRingTimeout)
		if rec := h.call("c1"); rec.Outcome != OutcomeNoAnswer {
			t.Errorf("record %+v", rec)
		}
		want(t, h, 2, 2, 0, 0)
		left := 0
		for _, s := range h.call("c1").Trace {
			if s.Target == trunkRef("1") && s.Result == string(LegNoAnswer) {
				left++
			}
		}
		if left != 2 {
			t.Errorf("the trace says %d times that line 1 only rang, want once for each time it was dialled: %+v", left, h.call("c1").Trace)
		}
		h.assertClean()
	})
	t.Run("a restart before it is hung up", func(t *testing.T) {
		h, port := leaves(t, timeout, 1, false)
		endsAtTwoMinutes(h)
		h.settle()
		h.restart(func() { port.holdHangups(0, false) })
		h.advance(time.Second)
		want(t, h, 1, 1, 0, 1)
		h.advance(DefaultEmergencyRing)
		want(t, h, 2, 1, 1, 0)
		h.advance(DefaultEmergencyRing)
		want(t, h, 2, 2, 0, 1)
		h.advance(h.eng.cfg.OutboundRingTimeout)
		want(t, h, 2, 2, 0, 0)
		h.assertClean()
	})
	t.Run("it is hung up and the answer is lost", func(t *testing.T) {
		h, _ := leaves(t, time.Second, 1, true)
		endsAtTwoMinutes(h)
		want(t, h, 1, 1, 0, 1)
		h.a1.HangUp()
		h.settle()
		h.assertClean()
		if l, _ := legOn(h.call("c1"), "1"); l.Result != LegNoAnswer {
			t.Errorf("line 1's leg %+v", l)
		}
	})
	t.Run("the caller hangs up", func(t *testing.T) {
		h, port := leaves(t, 5*time.Second, 1, false)
		endsAtTwoMinutes(h)
		h.a1.HangUp()
		h.handled()
		port.hangUp()
		h.settle()
		want(t, h, 1, 0, 0, 0)
		h.assertClean()
	})
	t.Run("one of two lines is not hung up", func(t *testing.T) {
		h, third, port := ringsUntilTheEnd(t, timeout, 3, true)
		endsAtTwoMinutes(h)
		port.holdHangups(1, false)
		h.advance(time.Second)
		if n := h.carrierA.Calls() + h.carrierB.Calls(); n != 1 || len(third.Dials()) != 0 {
			t.Fatalf("%d of lines 1 and 2 ring, line 3 was dialled %d times", n, len(third.Dials()))
		}
		h.carrierA.HangUp() // whichever is left
		h.carrierB.HangUp()
		h.settle()
		if len(third.Dials()) != 1 {
			t.Fatalf("line 3 is not dialled once both are gone: %v", h.ast.Leftovers())
		}
		h.a1.HangUp()
		h.assertClean()
	})
}

// Asterisk hangs up, but its answer and the line's events are lost: asked again,
// it says that there is no such channel, and the engine forgets the call.
func TestAnEmergencyCallThatEndsIsForgotten(t *testing.T) {
	h, _, port := ringsUntilTheEnd(t, 50*time.Millisecond, 1, false)
	endsAtTwoMinutes(h)
	h.ast.HoldEvents(lineChannel(h, "1"))
	port.holdHangups(2, true)
	h.advance(5 * time.Second)
	h.assertClean()
}

// Asterisk does not answer the hang-ups of an emergency call that ends: it is
// asked until nothing of the call is left, and the record is the same.
func TestAnEmergencyCallThatEndsLeavesNoChannel(t *testing.T) {
	h, _, port := ringsUntilTheEnd(t, 50*time.Millisecond, 1, false)
	endsAtTwoMinutes(h)
	port.holdHangups(4, false) // of the line and the caller, twice
	h.advance(time.Second)
	rec := h.call("c1")
	l, _ := legOn(rec, "1")
	if rec.Outcome != OutcomeNoAnswer || l.Result != LegCancelled || l.EndedAt.IsZero() || rec.Legs[0].EndedAt.IsZero() {
		t.Errorf("record %+v", rec)
	}
	if h.a1.Calls() != 1 || h.carrierA.Calls() != 1 {
		t.Fatalf("hung up without a hang-up: %v", h.ast.Leftovers())
	}
	h.advance(5 * time.Second)
	h.assertClean()
}
