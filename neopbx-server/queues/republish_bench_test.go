package queues

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// BenchmarkRepublishOnABusyServer measures the queues' work on the
// engine's loop after each leg that comes or goes (#541), on a busy server:
// 50 queues of 30 agents each and 200 calls up. CI's test jobs do not run
// benchmarks; run it by hand before and after a change to that path:
//
//	go test ./queues -run '^$' -bench RepublishOnABusyServer
//
// On t3vm under load (December 2026): a full republish 0.27 to 0.37 ms,
// one changed agent 0.10 to 0.18 ms.
func BenchmarkRepublishOnABusyServer(b *testing.B) {
	h := newHarness(b)
	agents := h.agents(1500, fake.Behaviour{AnswerAfter: time.Second})
	callers := h.callers(200)
	var qs []Queue
	for i := range 50 {
		q := Queue{ID: fmt.Sprintf("q%d", i), Number: fmt.Sprintf("%d", 800+i), Name: "Queue", Strategy: RingAll,
			Ring: 15 * time.Second, StatsReset: ResetNever}
		for j := range 30 {
			q.Agents = append(q.Agents, Agent{ExtensionID: fmt.Sprintf("a%d", 30*i+j+1), Skill: 1, LoggedIn: true})
		}
		qs = append(qs, q)
	}
	h.load(qs...)
	for i := range 200 {
		callers[i].Dial(fmt.Sprintf("%d", 201+i))
	}
	h.advance(2 * time.Second)
	for i := range 200 {
		if !callers[i].TalksTo(agents[i]) {
			b.Fatalf("call %d is not up", i+1)
		}
	}
	// Each runs in the engine's loop, as the hook does
	inLoop := func(b *testing.B, fn func()) {
		b.Helper()
		if err := h.eng.Exec(context.Background(), func() {
			h.m.republish()
			b.ResetTimer()
			for range b.N {
				fn()
			}
			b.StopTimer()
		}); err != nil {
			b.Fatal(err)
		}
	}
	// One leg change: the engine's busy set (built once and walked once
	// more for its diff) and the queues of the one agent that changed
	oneChange := func() {
		busy := h.eng.BusyExtensions()
		for range busy {
		}
		h.m.republishFor([]string{"a1"}, busy)
	}
	b.Run("full republish", func(b *testing.B) { inLoop(b, h.m.republish) })
	b.Run("one changed agent, nothing to publish", func(b *testing.B) { inLoop(b, oneChange) })
	b.Run("one changed agent, its queue publishes", func(b *testing.B) {
		q := h.m.queues["q0"]
		inLoop(b, func() {
			q.published = nil
			oneChange()
		})
	})
	for _, c := range callers {
		c.HangUp()
	}
	h.settle()
}
