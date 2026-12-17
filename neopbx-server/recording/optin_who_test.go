package recording

import (
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
)

// questions counts the questions for the caller's key played on the
// call c1 so far (a consult call has its own).
func questions(h *harness) int {
	n := 0
	for _, act := range h.ast.Actions() {
		if strings.Contains(act, "bridge:c1 ") && strings.Contains(act, "recording.ask_key") {
			n++
		}
	}
	return n
}

// optInFor asks the caller to agree on calls of the extensions, whose
// parties may also start the recording by hand (a queue rule in the
// product; the harness has no queues, and the recorder does not look at
// which rule asked).
func optInFor(exts ...string) []Rule {
	var rules []Rule
	for _, ext := range exts {
		rules = append(rules, Rule{ID: ext, Name: "Ask " + ext, Enabled: true, AppliesTo: AppliesExtension, TargetID: ext,
			Direction: DirectionAll, Mode: ModeAlways, AllowControl: true, Announcement: AnnounceNoticeOptIn, ObjectionKey: "1"})
	}
	return rules
}

func TestTheCallbackSegmentIsTheQueues(t *testing.T) {
	if queueCallback != queues.SegmentCallback {
		t.Errorf("the recorder looks for %q, the queues write %q", queueCallback, queues.SegmentCallback)
	}
}

// A queue's callback is placed from the agent's phone, so the agent's leg
// is the call's caller: there only the person called back agrees, never
// the agent (#416).
func TestOnAQueueCallbackOnlyThePersonCalledBackAgrees(t *testing.T) {
	for _, who := range []string{"agent", "person called back"} {
		t.Run(who, func(t *testing.T) {
			h := newHarness(t, []Rule{{ID: "1", Name: "Queue", Enabled: true, AppliesTo: AppliesQueue, TargetID: "7",
				Direction: DirectionAll, Mode: ModeAlways, Announcement: AnnounceNoticeOptIn, ObjectionKey: "1"}})
			customer := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{AnswerAfter: time.Second, HangUpAfter: 40 * time.Second})
			agent := h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
			if err := h.eng.Exec(t.Context(), func() {
				call, err := h.eng.Place(engine.CallRequest{ExtensionID: "2", Number: "201"}, nil)
				if err != nil {
					t.Errorf("place: %v", err)
					return
				}
				call.OpenSegmentFor(queues.SegmentCallback, engine.Ref{Kind: QueueKind, ID: "7"}, "2", "")
			}); err != nil {
				t.Fatal(err)
			}
			h.advance(4 * time.Second)
			if !agent.TalksTo(customer) {
				t.Fatalf("the callback does not talk: %v", h.ast.Actions())
			}
			if questions(h) == 0 {
				t.Fatalf("no question: %v", h.ast.Actions())
			}
			if who == "agent" {
				agent.SendDTMF("1")
			} else {
				customer.SendDTMF("1")
			}
			h.advance(time.Second)
			recorded := h.ast.Did("snoop") || h.ast.Did("record npr-")
			if who == "agent" && recorded {
				t.Fatalf("the agent agreed for the person called back: %v", h.ast.Actions())
			}
			if who != "agent" && !recorded {
				t.Fatalf("the person called back agreed and nothing is recorded: %v", h.ast.Actions())
			}
			h.advance(45 * time.Second)
			want := map[string]string{"agent": "not_agreed", "person called back": "agreed"}[who]
			if segs := h.segments("c1", "recording"); len(segs) == 0 || segs[0].Result != want {
				t.Errorf("segments %+v, want %s first", segs, want)
			}
			h.assertClean()
		})
	}
}

// A caller who did not agree is not recorded for the rest of the call,
// also after a blind or an attended transfer to a colleague: nobody is
// asked again by the rules. A colleague who starts the recording by hand
// asks the caller again, the colleague's own key does nothing, and only
// the caller's key starts it (#416).
func TestANoHoldsThroughATransferAndOnlyTheCallerAgreesLater(t *testing.T) {
	for _, way := range []string{"blind", "attended"} {
		t.Run(way, func(t *testing.T) {
			h := newHarness(t, optInFor("1", "3"))
			a1 := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
			b1 := h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
			x1 := h.phone(h.ext("3", "203", "10"), "x1", fake.Behaviour{AnswerAfter: time.Second})
			a1.Dial("202")
			h.advance(20 * time.Second)
			if segs := h.segments("c1", "recording"); len(segs) != 1 || segs[0].Result != "not_agreed" {
				t.Fatalf("segments before the transfer: %+v", segs)
			}
			asked := questions(h)
			if way == "blind" {
				if !b1.Transfer("203") {
					t.Fatal("no transfer")
				}
			} else {
				b1.Hold()
				b1.Dial("203")
				h.advance(3 * time.Second)
				if !b1.AttendedTransfer() {
					t.Fatal("no attended transfer")
				}
			}
			h.advance(5 * time.Second)
			if !a1.TalksTo(x1) {
				t.Fatalf("the transfer did not connect: %v", h.ast.Actions())
			}
			h.advance(20 * time.Second)
			if questions(h) != asked || h.ast.Did("snoop") || h.ast.Did("record npr-") {
				t.Fatalf("the caller's no did not hold through the transfer: %v", h.ast.Actions())
			}

			// The colleague starts it by hand: the caller is asked again
			calls, err := h.eng.Calls(t.Context())
			if err != nil || len(calls) != 1 {
				t.Fatalf("live calls after the transfer: %+v %v", calls, err)
			}
			call := calls[0].ID
			if _, err := h.svc.Control(t.Context(), h.eng.WithCall, call, ActionStart, "3", 0); err != nil {
				t.Fatalf("start on demand: %v", err)
			}
			h.advance(time.Second)
			if questions(h) != asked+1 {
				t.Fatalf("the caller was not asked again: %v", h.ast.Actions())
			}
			x1.SendDTMF("1")
			h.advance(time.Second)
			if h.ast.Did("snoop") || h.ast.Did("record npr-") {
				t.Fatalf("the colleague agreed for the caller: %v", h.ast.Actions())
			}
			a1.SendDTMF("1")
			h.advance(time.Second)
			if !h.ast.Did("snoop") && !h.ast.Did("record npr-") {
				t.Fatalf("the caller agreed and nothing is recorded: %v", h.ast.Actions())
			}
			a1.HangUp()
			h.advance(40 * time.Second)
			if rows := h.recordings(); len(rows) != 1 {
				t.Errorf("recordings %+v", rows)
			}
			h.assertClean()
		})
	}
}

// A restart while the question plays records nothing without a new
// question and the caller's key; a restart after the caller did not agree
// keeps the no: no question and no recording (#416).
func TestARestartNeverRecordsWithoutTheCallersKey(t *testing.T) {
	t.Run("during the question", func(t *testing.T) {
		h := newHarness(t, optInFor("1"))
		a1 := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
		b1 := h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
		a1.Dial("202")
		h.advance(2 * time.Second)
		asked := questions(h)
		if asked == 0 {
			t.Fatalf("no question: %v", h.ast.Actions())
		}
		h.restart()
		h.advance(2 * time.Second)
		if !a1.TalksTo(b1) {
			t.Fatalf("the call does not talk after the restart: %v", h.ast.Leftovers())
		}
		if questions(h) <= asked {
			t.Fatalf("no new question after the restart: %+v", h.segments("c1", "recording"))
		}
		if h.ast.Did("snoop") || h.ast.Did("record npr-") {
			t.Fatalf("recorded after the restart without the caller's key: %v", h.ast.Actions())
		}
		b1.SendDTMF("1")
		h.advance(time.Second)
		if h.ast.Did("snoop") || h.ast.Did("record npr-") {
			t.Fatalf("the other side agreed for the caller after the restart: %v", h.ast.Actions())
		}
		a1.SendDTMF("1")
		h.advance(time.Second)
		if !h.ast.Did("snoop") && !h.ast.Did("record npr-") {
			t.Fatalf("the caller agreed after the restart and nothing is recorded: %v", h.ast.Actions())
		}
		a1.HangUp()
		h.advance(40 * time.Second)
		if rows := h.recordings(); len(rows) != 1 {
			t.Errorf("recordings %+v", rows)
		}
		h.assertClean()
	})
	t.Run("after a no", func(t *testing.T) {
		h := newHarness(t, optInFor("1"))
		a1 := h.phone(h.ext("1", "201", "10"), "a1", fake.Behaviour{})
		b1 := h.phone(h.ext("2", "202", "10"), "b1", fake.Behaviour{AnswerAfter: time.Second})
		a1.Dial("202")
		h.advance(20 * time.Second)
		if segs := h.segments("c1", "recording"); len(segs) != 1 || segs[0].Result != "not_agreed" {
			t.Fatalf("segments before the restart: %+v", segs)
		}
		h.settle()
		app, _ := h.ast.Application(t.Context())
		kept := false
		for _, id := range app.Channels {
			if v, _ := h.ast.GlobalVariable(t.Context(), engine.SnapshotVar(id)); strings.Contains(v, `"objected":true`) {
				kept = true
			}
		}
		if !kept {
			t.Fatal("the caller's no is not in the call's snapshot")
		}
		asked := questions(h)
		h.restart()
		h.advance(20 * time.Second)
		if !a1.TalksTo(b1) {
			t.Fatalf("the call does not talk after the restart: %v", h.ast.Leftovers())
		}
		if questions(h) != asked || h.ast.Did("snoop") || h.ast.Did("record npr-") {
			t.Fatalf("the caller's no did not hold across the restart: %v", h.ast.Actions())
		}
		a1.HangUp()
		h.advance(5 * time.Second)
		if rows := h.recordings(); len(rows) != 0 {
			t.Errorf("recordings %+v", rows)
		}
		h.assertClean()
	})
}
