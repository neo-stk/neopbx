package queues

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// takeNotices answers the notices so far as "kind queue caller extension
// wait" and forgets them.
func (h *harness) takeNotices() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []string
	for _, n := range h.notices {
		out = append(out, fmt.Sprintf("%s %s %s %s %s", n.Kind, n.QueueID, n.Caller, n.ExtensionID, n.Wait))
	}
	h.notices = nil
	return out
}

// The engine tells the supervisors' mailer about each event a queue may
// mail (#307): a caller past the SLA, a caller who hangs up, an agent
// logged out after missed calls, a booked and a failed callback.
func TestTheQueueReportsWhatItsSupervisorsAreMailedAbout(t *testing.T) {
	t.Run("sla and hang-up", func(t *testing.T) {
		h := newHarness(t)
		h.agents(1, fake.Behaviour{})
		k := h.callers(1)
		h.load(h.queue("q1", "801", RingAll, 1, func(q *Queue) { q.SLA = 20 * time.Second }))
		k[0].Dial("801")
		h.advance(25 * time.Second)
		k[0].HangUp()
		h.settle()
		caller := h.rec("c1").From.Number
		want := []string{"sla_breached q1 " + caller + "  20s", "abandoned q1 " + caller + "  25s"}
		if got := h.takeNotices(); !slices.Equal(got, want) {
			t.Fatalf("notices %q, want %q", got, want)
		}
	})
	t.Run("missed calls", func(t *testing.T) {
		h := newHarness(t)
		h.agents(2, fake.Behaviour{})
		k := h.callers(1)
		h.load(h.queue("q1", "801", Hunt, 2, func(q *Queue) { q.MissedLogout = 1 }))
		k[0].Dial("801")
		h.settle()
		h.advance(15 * time.Second)
		if got := h.takeNotices(); !slices.Equal(got, []string{"agent_logged_out q1  a1 0s"}) {
			t.Fatalf("notices %q", got)
		}
		k[0].HangUp()
		h.settle()
	})
	t.Run("callbacks", func(t *testing.T) {
		h := newHarness(t)
		ag := h.agents(1, fake.Behaviour{})
		k := h.callers(1)
		h.load(h.queue("q1", "801", Hunt, 1, func(q *Queue) {
			q.MaxWait, q.CallbackOnTimeout = 20*time.Second, true
		}))
		ag[0].SetOnline(false)
		k[0].Dial("801")
		h.advance(25 * time.Second)
		caller := h.rec("c1").From.Number
		if got := h.takeNotices(); !slices.Equal(got, []string{"callback_booked q1 " + caller + "  20s"}) {
			t.Fatalf("after booking: %q", got)
		}
		ag[0].SetOnline(true)
		h.advance(3 * time.Second)
		ag[0].Answer()
		h.settle()
		k[0].HangUp()
		h.settle()
		got := h.takeNotices()
		if len(got) != 1 || got[0] != "callback_failed q1 "+caller+"  28s" {
			t.Fatalf("after the failed callback: %q", got)
		}
		h.assertClean()
	})
}
