//go:build calls

package calls_test

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
)

// Call queues through the real Asterisk: the caller waits in a holding
// bridge with music, the queue rings its agents, prompts play as tones
// (queues.DefaultTones; queue_prompts_test.go plays them from a sound
// pack) and a callback rings the agent first and then the caller.

// withQueues runs the queue Manager inside the test's engine with the
// queues given.
func withQueues(t *testing.T, qs ...queues.Queue) (*queues.Manager, func(*engine.Config) func(*engine.Engine)) {
	m := queues.New(queues.Options{RetryPause: time.Second})
	return m, func(cfg *engine.Config) func(*engine.Engine) {
		dests := engine.NewDestinations(20 * time.Second)
		m.Register(dests)
		cfg.Destinations = dests
		cfg.Directory = m.Directory(cfg.Directory)
		return func(eng *engine.Engine) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err := m.Attach(ctx, eng); err != nil {
				t.Fatal(err)
			}
			if err := m.Load(ctx, queues.Snapshot{Queues: qs}); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// queueUsers are alice (201, a1), the caller, and the agents bob (202, b1)
// and carol (203, c1).
func queueUsers() []calls.Extension {
	return []calls.Extension{
		{ID: "alice", Number: "201", Name: "Alice Example", Devices: []calls.Device{{ID: "a1"}}},
		{ID: "bob", Number: "202", Name: "Bob Example", Devices: []calls.Device{{ID: "b1"}}},
		{ID: "carol", Number: "203", Name: "Carol Example", Devices: []calls.Device{{ID: "c1"}}},
	}
}

func support(change func(*queues.Queue)) queues.Queue {
	q := queues.Queue{ID: "q1", Number: "801", Name: "Support", Strategy: queues.Hunt, Ring: 15 * time.Second,
		StatsReset: queues.ResetNever,
		Agents:     []queues.Agent{{ExtensionID: "bob", Skill: 1, LoggedIn: true}, {ExtensionID: "carol", Skill: 1, LoggedIn: true}}}
	if change != nil {
		change(&q)
	}
	return q
}

func TestQueueCallerHearsMusicUntilTheNextAgentAnswers(t *testing.T) {
	t.Parallel()
	m, hook := withQueues(t, support(nil))
	pbx := calls.Start(t, calls.Setup{Extensions: queueUsers(), RunInEngine: hook})
	ctx := pbx.Context()

	out, err := pbx.Phone("a1").Dial(ctx, "801")
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	must(t, out.Hears(ctx, calls.MusicOnHoldTones[0]))
	// Hunt: bob first. He declines; carol rings next.
	in, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, in.Reject(ctx, 603))
	in, err = pbx.Phone("c1").WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, in.WaitAnswered(ctx))
	_, err = pbx.WaitRecord(ctx, "c1", func(r engine.CallRecord) bool { return !r.AnsweredAt.IsZero() })
	must(t, err)
	must(t, out.HearsOnly(ctx, pbx.Phone("c1").Tone()))
	must(t, in.HearsOnly(ctx, pbx.Phone("a1").Tone()))
	must(t, out.Hangup(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	wantOutcome(t, rec, engine.OutcomeAnswered, engine.EndedByCaller)
	if rec.AnsweredBy == nil || rec.AnsweredBy.ExtensionID != "carol" {
		t.Errorf("answered by %+v", rec.AnsweredBy)
	}
	var offers, talk int
	for _, s := range rec.Segments {
		switch s.Kind {
		case queues.SegmentOffer:
			offers++
			if s.Target.ID != "q1" {
				t.Errorf("offer segment %+v", s)
			}
		case "talk":
			talk++
		}
	}
	if offers != 2 || talk != 1 {
		t.Errorf("segments %+v", rec.Segments)
	}
	l, err := m.Live(ctx, "q1")
	must(t, err)
	if l.Counters.Answered != 1 || l.Counters.Missed != 1 {
		t.Errorf("counters %+v", l.Counters)
	}
	pbx.AssertIdle(ctx)
}

func TestQueueCallerHearsTheirPosition(t *testing.T) {
	t.Parallel()
	_, hook := withQueues(t, support(func(q *queues.Queue) {
		q.PositionEvery = 3 * time.Second
		for i := range q.Agents {
			q.Agents[i].LoggedIn = false
		}
	}))
	pbx := calls.Start(t, calls.Setup{Extensions: queueUsers(), RunInEngine: hook})
	ctx := pbx.Context()
	out, err := pbx.Phone("a1").Dial(ctx, "801")
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	must(t, out.Hears(ctx, calls.MusicOnHoldTones[0]))
	must(t, out.Hears(ctx, float64(queues.DefaultTones[queues.PromptPositionNext])))
	// The music comes back after the prompt.
	must(t, out.Hears(ctx, calls.MusicOnHoldTones[0]))
	must(t, out.Hangup(ctx))
	_, err = pbx.WaitEnded(ctx, "c1")
	must(t, err)
	pbx.AssertIdle(ctx)
}

func TestQueueCallbackRingsTheAgentAndThenTheCaller(t *testing.T) {
	t.Parallel()
	m, hook := withQueues(t, support(func(q *queues.Queue) {
		q.Callback, q.CallbackAfter, q.CallbackKey = queues.CallbackOffer, 2*time.Second, "2"
		q.Agents = q.Agents[:1]
		q.Agents[0].LoggedIn = false
	}))
	pbx := calls.Start(t, calls.Setup{Extensions: queueUsers(), RunInEngine: hook})
	ctx := pbx.Context()

	// Alice waits, hears the offer and books the callback.
	out, err := pbx.Phone("a1").Dial(ctx, "801")
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	must(t, out.Hears(ctx, float64(queues.DefaultTones[queues.PromptCallbackOffer])))
	must(t, out.SendDTMF(ctx, "2"))
	must(t, out.Hears(ctx, float64(queues.DefaultTones[queues.PromptCallbackBooked])))
	must(t, out.WaitEnded(ctx))
	l, err := m.Live(ctx, "q1")
	must(t, err)
	if len(l.Callers) != 1 || !l.Callers[0].Callback || l.Callers[0].Number != "201" {
		t.Fatalf("callers %+v", l.Callers)
	}

	// Bob logs in with the feature code.
	code, err := pbx.Phone("b1").Dial(ctx, queues.CodeLogin)
	must(t, err)
	must(t, code.WaitAnswered(ctx))
	must(t, code.Hears(ctx, float64(queues.DefaultTones[queues.PromptAgentLoggedIn])))
	must(t, code.WaitEnded(ctx))

	// The callback: bob's phone rings first, then alice's.
	agent, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, agent.Answer(ctx))
	back, err := pbx.Phone("a1").WaitCall(ctx)
	must(t, err)
	must(t, back.Answer(ctx))
	must(t, back.HearsOnly(ctx, pbx.Phone("b1").Tone()))
	must(t, agent.HearsOnly(ctx, pbx.Phone("a1").Tone()))
	must(t, back.Hangup(ctx))
	_, err = pbx.WaitEnded(ctx, "c3")
	must(t, err)
	l, err = m.Live(ctx, "q1")
	must(t, err)
	if l.Waiting != 0 || l.Counters.CallbacksAnswered != 1 {
		t.Fatalf("after the callback: %+v", l.LiveSummary)
	}
	pbx.AssertIdle(ctx)
}
