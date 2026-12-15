package queues

import (
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// A caller whose maximum wait in a queue ends without a destination hears
// why after Asterisk took them out of the holding bridge, which it does a
// little later (#1643), and the call ends once the announcement played:
// 4.5 s after the maximum wait here, never 20 s of silence (#1484).
func TestTheMaxWaitAnnouncementPlaysAfterTheHoldingBridge(t *testing.T) {
	h := newHarness(t, func(c *engine.Config) {
		c.Announcements = engine.AnnouncementsFunc(func(c *engine.Call, prompt string) []string { return []string{"sound:" + prompt} })
	})
	h.ast.SetHoldLeaveDelay(300 * time.Millisecond)
	h.agents(1, fake.Behaviour{})
	k := h.callers(1)
	h.load(h.queue("q1", "801", RingAll, 1, func(q *Queue) { q.MaxWait = 30 * time.Second }))
	k[0].Dial("801")
	h.advance(30 * time.Second)
	end := time.Duration(0)
	for step := time.Duration(0); step < 25*time.Second; step += 500 * time.Millisecond {
		h.advance(500 * time.Millisecond)
		if k[0].Calls() == 0 {
			end = step + 500*time.Millisecond
			break
		}
	}
	var plays []string
	for _, a := range h.ast.Actions() {
		if strings.HasPrefix(a, "play ") {
			plays = append(plays, a)
		}
	}
	if len(plays) == 0 || strings.HasSuffix(plays[len(plays)-1], " lost") {
		t.Fatalf("the caller did not hear why: %v", plays)
	}
	if !strings.Contains(strings.Join(plays, " "), "sound:"+engine.PromptNobodyAvailable) {
		t.Errorf("plays %v, want the announcement that nobody is available", plays)
	}
	if end != 4500*time.Millisecond {
		t.Errorf("the call ended %s after the maximum wait, want 4.5s", end)
	}
}
