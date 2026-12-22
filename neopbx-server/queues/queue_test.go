package queues

import (
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

func TestCallerWaitsWithMusicUntilAnAgentAnswers(t *testing.T) {
	h := newHarness(t)
	ag := h.agents(1, fake.Behaviour{AnswerAfter: 4 * time.Second})
	k := h.callers(1)
	h.load(h.queue("q1", "801", RingAll, 1))

	k[0].Dial("801")
	h.settle()
	if got := k[0].Hears(); got != "moh" {
		t.Fatalf("the caller hears %s, want music on hold", got)
	}
	if !ag[0].Ringing() {
		t.Fatal("the agent does not ring")
	}
	h.advance(4 * time.Second)
	if !k[0].TalksTo(ag[0]) {
		t.Fatal("caller and agent do not talk")
	}
	if l := h.live("q1"); l.Waiting != 0 || l.Agents[AgentBusy] != 1 {
		t.Fatalf("live: waiting %d, busy %d", l.Waiting, l.Agents[AgentBusy])
	}
	h.advance(30 * time.Second)
	k[0].HangUp()
	h.settle()
	rec := h.rec("c1")
	if rec.Outcome != engine.OutcomeAnswered || rec.AnsweredBy == nil || rec.AnsweredBy.ExtensionID != "a1" {
		t.Fatalf("record: outcome %s, answered by %+v", rec.Outcome, rec.AnsweredBy)
	}
	var kinds []string
	for _, s := range rec.Segments {
		kinds = append(kinds, s.Kind+":"+s.Result)
	}
	want := []string{"queue_offer:answered", "talk:answered"}
	if !eq(kinds, want) {
		t.Fatalf("segments %v, want %v", kinds, want)
	}
	if rec.Segments[0].Target != (engine.Ref{Kind: Kind, ID: "q1"}) || rec.Segments[0].ExtensionID != "a1" {
		t.Fatalf("offer segment %+v", rec.Segments[0])
	}
	c := h.counters("q1")
	if c.Calls != 1 || c.Answered != 1 || c.WaitMS != 4000 || c.TalkMS != 30000 {
		t.Fatalf("counters %+v", c)
	}
	h.assertClean()
}

func TestCallerWhoHangsUpIsCountedAsAbandoned(t *testing.T) {
	h := newHarness(t)
	h.agents(2, fake.Behaviour{})
	k := h.callers(1)
	h.load(h.queue("q1", "801", Hunt, 2))
	k[0].Dial("801")
	h.advance(5 * time.Second)
	k[0].HangUp()
	h.settle()
	if got := h.ringing(); len(got) != 0 {
		t.Fatalf("agents still ring: %v", got)
	}
	c := h.counters("q1")
	if c.Abandoned != 1 || c.Answered != 0 {
		t.Fatalf("counters %+v", c)
	}
	rec := h.rec("c1")
	last := rec.Segments[len(rec.Segments)-1]
	if last.Kind != SegmentOffer || last.Result != "abandoned" {
		t.Fatalf("last segment %+v", last)
	}
	if rec.Outcome != engine.OutcomeCancelled {
		t.Fatalf("outcome %s", rec.Outcome)
	}
	h.assertClean()
}

// A call to an agent's own extension, outside the queue, shows them busy
// in the queue's published states as it starts and available again as it
// ends, without waiting for the queue's next change: the agent state
// report keeps its times from them (#541).
func TestACallOutsideTheQueuePublishesTheAgentBusyAndFreeAgain(t *testing.T) {
	h := newHarness(t)
	h.agents(1, fake.Behaviour{AnswerAfter: 2 * time.Second})
	k := h.callers(1)
	h.load(h.queue("q1", "801", RingAll, 1))
	h.settle()
	last := func() (AgentState, time.Time) {
		h.mu.Lock()
		defer h.mu.Unlock()
		for i := len(h.published) - 1; i >= 0; i-- {
			if h.published[i].QueueID == "q1" {
				return h.published[i].Members["a1"], h.published[i].At
			}
		}
		return "", time.Time{}
	}
	if got, _ := last(); got != AgentAvailable {
		t.Fatalf("before the call the agent is %q", got)
	}
	k[0].Dial("201")
	h.settle()
	got, at := last()
	if got != AgentBusy || !at.Equal(h.clk.Now()) {
		t.Fatalf("while their own phone rings the agent is published %q at %s, want busy now (%s)", got, at, h.clk.Now())
	}
	h.advance(20 * time.Second)
	k[0].HangUp()
	h.settle()
	got, at = last()
	if got != AgentAvailable || !at.Equal(h.clk.Now()) {
		t.Fatalf("after the call the agent is published %q at %s, want available now (%s)", got, at, h.clk.Now())
	}
	h.assertClean()
}

// Each offer to an agent goes out as a live event that names the agent and
// the queue, the first one too: the push to a closed browser follows it
// (#2677).
func TestAnOfferIsALiveEventThatNamesTheAgent(t *testing.T) {
	sink := &engine.MemorySink{}
	h := newHarness(t, func(c *engine.Config) { c.Sink = sink })
	h.agents(2, fake.Behaviour{})
	k := h.callers(1)
	h.load(h.queue("q1", "801", Hunt, 2))
	k[0].Dial("801")
	h.advance(20 * time.Second)
	var offered []string
	for _, ev := range sink.Events() {
		if c := ev.Call; ev.Type == engine.LiveCallChanged && c.State != engine.CallTalking && slices.Equal(c.Queues, []string{"q1"}) {
			offered = append(offered, c.RingingForIDs...)
		}
	}
	if got := slices.Compact(offered); !slices.Equal(got, []string{"a1", "a2"}) {
		t.Errorf("offers in the live events: %v, want a1 then a2", got)
	}
	k[0].HangUp()
	h.settle()
	h.assertClean()
}
