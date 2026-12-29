package chat

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/chat/channel"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
)

// fakeAgents stands in for the call side of the queues.
type fakeAgents struct {
	mu     sync.Mutex
	states map[string]queues.ChatAgentState
}

func (f *fakeAgents) ChatAgentStates(context.Context, string) (map[string]queues.ChatAgentState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]queues.ChatAgentState{}
	for k, v := range f.states {
		out[k] = v
	}
	return out, nil
}

func (f *fakeAgents) set(ext int64, st queues.ChatAgentState) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.states[idText(ext)] = st
}

// queueWorld is an SMS number that goes to a queue with the agents ben,
// carl and dan, in that order; mia supervises the chat.
type queueWorld struct {
	*smsWorld
	queue  int64
	danExt int64
	agents *fakeAgents
	from   int
}

func newQueueWorld(t *testing.T, db *store.DB, strategy string, limit int, duringCalls bool) *queueWorld {
	w := &queueWorld{smsWorld: newSMSWorld(t, db), agents: &fakeAgents{states: map[string]queues.ChatAgentState{}}}
	if err := db.QueryRow(w.ctx, `SELECT id FROM extensions WHERE number = '203'`).Scan(&w.danExt); err != nil {
		t.Fatal(err)
	}
	w.tx(func(tx *store.Tx) error {
		now := store.TimeValue(w.clock.now())
		var err error
		if w.queue, err = tx.Insert(w.ctx, `INSERT INTO queues (number, department_id, name, strategy, ring_seconds, chat_limit, chat_during_calls, created_at, updated_at)
			VALUES ('700', ?, 'Support', ?, 20, ?, ?, ?, ?)`, w.main, strategy, limit, map[bool]int{false: 0, true: 1}[duringCalls], now, now); err != nil {
			return err
		}
		for i, x := range []int64{w.benExt, w.carlExt, w.danExt} {
			if _, err := tx.Exec(w.ctx, `INSERT INTO queue_agents (queue_id, extension_id, position, logged_in) VALUES (?, ?, ?, 1)`, w.queue, x, i); err != nil {
				return err
			}
		}
		return nil
	})
	must(w.s.UpdateSMSNumber(w.ctx, w.viewer(w.mia), act, w.number, SMSNumberInput{Destination: calling.DestPatch{Set: true, Value: &calling.Destination{Kind: "queue", ID: idText(w.queue)}}}))
	w.s.o.Queues = w.agents
	return w
}

// chat is a new SMS from a new person; it answers the conversation.
func (w *queueWorld) chat() int64 {
	w.t.Helper()
	w.from++
	from := fmt.Sprintf("+4930231259%02d", w.from)
	if err := w.s.Receive(w.ctx, channel.Inbound{Channel: ChannelSMS, To: "493023125005", From: channel.Identity{Address: from}, Text: "Hello"}); err != nil {
		w.t.Fatal(err)
	}
	var id int64
	if err := w.db.QueryRow(w.ctx, `SELECT c.id FROM chat_conversations c JOIN chat_contacts ct ON ct.id = c.contact_id WHERE ct.address = ?`, from).Scan(&id); err != nil {
		w.t.Fatal(err)
	}
	return id
}

// offered answers the account a chat is offered to, 0 for none.
func (w *queueWorld) offered(id int64) int64 {
	w.t.Helper()
	c, err := getConversationRow(w.ctx, w.db, id)
	if err != nil {
		w.t.Fatal(err)
	}
	return c.OfferedTo.Int64
}

func (w *queueWorld) sweep() {
	w.t.Helper()
	if _, err := w.s.SweepOffers(w.ctx); err != nil {
		w.t.Fatal(err)
	}
}

func (w *queueWorld) name(account int64) string {
	switch account {
	case w.ben:
		return "ben"
	case w.carl:
		return "carl"
	case w.dan:
		return "dan"
	case 0:
		return "nobody"
	}
	return idText(account)
}

func (w *queueWorld) want(what string, id, account int64) {
	w.t.Helper()
	if got := w.offered(id); got != account {
		w.t.Errorf("%s: offered to %s, want %s", what, w.name(got), w.name(account))
	}
}

// sees reports whether the agent lists the chat and may read it. An
// agent on a call may read a ring-all chat they do not list (#2400).
func (w *queueWorld) sees(account, id int64) bool {
	w.t.Helper()
	v := w.viewer(account)
	listed := slices.ContainsFunc(w.only(v, "waiting"), func(c Conversation) bool { return c.ID == idText(id) })
	_, err := w.s.Get(w.ctx, v, id)
	busy := must(w.agents.ChatAgentStates(w.ctx, ""))[idText(v.ExtensionID)].Busy()
	if (listed && err != nil) || (!listed && err == nil && !busy) {
		w.t.Errorf("%s lists the chat %v but reads it with %v", w.name(account), listed, err)
	}
	return listed
}

func TestAQueueOffersAChatByItsStrategy(t *testing.T) {
	t.Run("hunt", func(t *testing.T) {
		storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
			w := newQueueWorld(t, db, "hunt", 3, false)
			a, b := w.chat(), w.chat()
			w.want("the first chat", a, w.ben)
			// Ben is under the limit of three: hunt offers him the next too.
			w.want("the second chat", b, w.ben)
		})
	})
	for _, strategy := range []string{"round_robin", "longest_waiting", "least_talk_time", "fewest_answered", "ring_all"} {
		t.Run(strategy, func(t *testing.T) {
			storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
				w := newQueueWorld(t, db, strategy, 3, false)
				at := w.clock.now()
				// Dan has been free the longest, carl talked the least,
				// ben answered the fewest.
				w.agents.set(w.benExt, queues.ChatAgentState{FreeSince: at.Add(-time.Minute), Talk: time.Hour, Answered: 1})
				w.agents.set(w.carlExt, queues.ChatAgentState{FreeSince: at.Add(-2 * time.Minute), Talk: time.Minute, Answered: 5})
				w.agents.set(w.danExt, queues.ChatAgentState{FreeSince: at.Add(-time.Hour), Talk: 2 * time.Hour, Answered: 9})
				a, b, c := w.chat(), w.chat(), w.chat()
				switch strategy {
				case "round_robin":
					w.want("the first chat", a, w.ben)
					w.want("the second chat", b, w.carl)
					w.want("the third chat", c, w.dan)
				case "longest_waiting":
					w.want("the first chat", a, w.dan)
				case "least_talk_time":
					w.want("the first chat", a, w.carl)
				case "fewest_answered":
					w.want("the first chat", a, w.ben)
				case "ring_all":
					w.want("the first chat", a, 0)
					for _, x := range []int64{w.ben, w.carl, w.dan} {
						if !w.sees(x, a) {
							t.Errorf("ring all: %s does not see the chat", w.name(x))
						}
					}
				}
			})
		})
	}
}

func TestAQueueOffersNoChatOverTheAgentsLimit(t *testing.T) {
	t.Run("limit", func(t *testing.T) {
		storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
			w := newQueueWorld(t, db, "hunt", 1, false)
			a := w.chat()
			w.want("the first chat", a, w.ben)
			must(w.s.Take(w.ctx, w.viewer(w.ben), act, a))
			// Ben holds one chat, the limit: the next goes to carl, the
			// one after it to dan (carl has one offered).
			b, c := w.chat(), w.chat()
			w.want("the second chat", b, w.carl)
			w.want("the third chat", c, w.dan)
			// Nobody has room: the fourth waits until ben closes his.
			d := w.chat()
			w.want("the fourth chat", d, 0)
			must(w.s.Close(w.ctx, w.viewer(w.ben), act, a))
			w.sweep()
			w.want("the fourth chat after ben closed his", d, w.ben)
		})
	})
	t.Run("no limit", func(t *testing.T) {
		storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
			w := newQueueWorld(t, db, "hunt", 0, false)
			for i := range 5 {
				id := w.chat()
				must(w.s.Take(w.ctx, w.viewer(w.ben), act, id))
				_ = i
			}
			w.want("a chat to ben holding five", w.chat(), w.ben)
		})
	})
}

func TestAQueueSkipsAgentsOnABreakOrLoggedOut(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newQueueWorld(t, db, "hunt", 3, false)
		w.tx(func(tx *store.Tx) error {
			if _, err := tx.Exec(w.ctx, `INSERT INTO queue_breaks (extension_id, started_at) VALUES (?, ?)`, w.benExt, store.TimeValue(w.clock.now())); err != nil {
				return err
			}
			_, err := tx.Exec(w.ctx, `UPDATE queue_agents SET logged_in = 0 WHERE extension_id = ?`, w.carlExt)
			return err
		})
		id := w.chat()
		w.want("with ben on a break and carl logged out", id, w.dan)
		if w.sees(w.ben, id) || w.sees(w.carl, id) {
			t.Error("ben or carl sees dan's offer")
		}
	})
}

func TestAQueueOffersNoChatsDuringCallsUnlessItSaysSo(t *testing.T) {
	t.Run("off", func(t *testing.T) {
		storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
			w := newQueueWorld(t, db, "hunt", 3, false)
			w.agents.set(w.benExt, queues.ChatAgentState{OnCall: true})
			w.agents.set(w.carlExt, queues.ChatAgentState{WrapUp: true})
			w.want("ben on a call, carl in wrap-up", w.chat(), w.dan)
			// Everyone busy: the chat waits, offered to nobody, and does
			// not go round the busy ones.
			w.agents.set(w.danExt, queues.ChatAgentState{OnCall: true})
			id := w.chat()
			w.want("everyone busy", id, 0)
			for range 5 {
				w.clock.add(20 * time.Second)
				w.sweep()
			}
			w.want("everyone busy, after the ring times", id, 0)
			if u := must(w.s.UnreadOf(w.ctx, w.viewer(w.carl))); u.Waiting != 2 {
				t.Errorf("carl's waiting count %d, want 2", u.Waiting)
			}
			// Carl is the first who is free.
			w.agents.set(w.carlExt, queues.ChatAgentState{})
			pushed := w.note.take()
			w.sweep()
			w.want("carl free", id, w.carl)
			if got := w.note.take(); !slices.Contains(got, w.carl) {
				t.Errorf("the offer pushed %v, not carl %d (before: %v)", got, w.carl, pushed)
			}
		})
	})
	t.Run("on", func(t *testing.T) {
		storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
			w := newQueueWorld(t, db, "hunt", 3, true)
			w.agents.set(w.benExt, queues.ChatAgentState{OnCall: true, WrapUp: true})
			w.want("ben on a call", w.chat(), w.ben)
		})
	})
	t.Run("ring all off", func(t *testing.T) {
		storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
			w := newQueueWorld(t, db, "ring_all", 3, false)
			w.agents.set(w.benExt, queues.ChatAgentState{OnCall: true})
			id := w.chat()
			if w.sees(w.ben, id) || !w.sees(w.carl, id) || !w.sees(w.dan, id) {
				t.Errorf("ring all with ben on a call: ben %v, carl %v, dan %v", w.sees(w.ben, id), w.sees(w.carl, id), w.sees(w.dan, id))
			}
			w.sweep()
			w.note.take()
			w.agents.set(w.benExt, queues.ChatAgentState{})
			w.sweep()
			if !w.sees(w.ben, id) {
				t.Error("ben does not see the ring-all chat after his call")
			}
			if got := w.note.take(); !slices.Equal(got, []int64{w.ben}) {
				t.Errorf("after his call the sweep pushed %v, want ben %d", got, w.ben)
			}
		})
	})
}

// An agent on a call does not list a ring-all chat, find it or count it,
// but opens it by its id and answers it, as the messages and Take allow
// (#2400).
func TestABusyAgentOpensARingAllChatByItsID(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newQueueWorld(t, db, "ring_all", 3, false)
		w.agents.set(w.benExt, queues.ChatAgentState{OnCall: true})
		id := w.chat()
		bv := w.viewer(w.ben)
		if slices.ContainsFunc(w.only(bv, ""), func(c Conversation) bool { return c.ID == idText(id) }) {
			t.Error("ben on a call lists the ring-all chat")
		}
		if _, n := must2s(t, w.s, bv, "Hello"); n != 0 {
			t.Errorf("ben on a call finds %d messages of it", n)
		}
		from := []string{"+493023125901"}
		if _, n, err := w.s.MessagesWith(w.ctx, bv, 0, from, 10); err != nil || n != 0 {
			t.Errorf("ben on a call sees %d messages with the caller: %v", n, err)
		}
		w.agents.set(w.benExt, queues.ChatAgentState{})
		if _, n, err := w.s.MessagesWith(w.ctx, bv, 0, from, 10); err != nil || n != 1 {
			t.Errorf("ben free again sees %d messages with the caller: %v", n, err)
		}
		w.agents.set(w.benExt, queues.ChatAgentState{OnCall: true})
		got, err := w.s.Get(w.ctx, bv, id)
		if err != nil {
			t.Fatalf("ben on a call opens the chat by its id: %v", err)
		}
		if !got.Can.Write || !got.Can.Take {
			t.Errorf("ben's view of the chat %+v", got.Can)
		}
		must(w.s.Messages(w.ctx, bv, id, 0, 0, 50))
		must(w.s.Send(w.ctx, bv, act, id, SendInput{Body: "I'm on it."}))
		c := must(getConversationRow(w.ctx, db, id))
		if c.AssigneeID.Int64 != w.ben || c.State != StateActive {
			t.Errorf("after ben answered: assignee %d, state %s", c.AssigneeID.Int64, c.State)
		}
	})
}

// owners answers who holds a chat: its assignee, and the agent it is
// offered to.
func (w *queueWorld) owners(id int64) (assignee, offered int64) {
	w.t.Helper()
	c := must(getConversationRow(w.ctx, w.db, id))
	if c.AssigneeID.Valid != (c.State == StateActive) {
		w.t.Errorf("chat %d: assignee %v in state %s", id, c.AssigneeID, c.State)
	}
	return c.AssigneeID.Int64, c.OfferedTo.Int64
}

// A take and the sweep moving the same offer at the same moment, in
// either order and at once: the chat ends with exactly one owner, the
// agent who took it or the next agent it is offered to, never both and
// never nobody.
func TestATakeAndTheSweepLeaveExactlyOneOwner(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newQueueWorld(t, db, "hunt", 0, false)
		bv := w.viewer(w.ben)
		one := func(what string, id int64) {
			t.Helper()
			assignee, offered := w.owners(id)
			if (assignee == 0) == (offered == 0) {
				t.Errorf("%s: taken by %s and offered to %s", what, w.name(assignee), w.name(offered))
			}
		}
		// Take, then the sweep at the ring time: ben has it.
		a := w.chat()
		w.want("the first chat", a, w.ben)
		w.clock.add(20 * time.Second)
		must(w.s.Take(w.ctx, bv, act, a))
		w.sweep()
		one("take then sweep", a)
		if got, _ := w.owners(a); got != w.ben {
			t.Errorf("take then sweep: taken by %s", w.name(got))
		}
		// The sweep at the ring time, then the take: carl has the offer.
		b := w.chat()
		w.want("the second chat", b, w.ben)
		w.clock.add(20 * time.Second)
		w.sweep()
		_, err := w.s.Take(w.ctx, bv, act, b)
		wantErr(t, "ben takes the offer that moved on", err, ErrNotFound)
		one("sweep then take", b)
		if _, got := w.owners(b); got != w.carl {
			t.Errorf("sweep then take: offered to %s", w.name(got))
		}
		// Both at once, a few times.
		for i := range 10 {
			id := w.chat()
			if w.offered(id) != w.ben {
				t.Fatalf("round %d: the chat is offered to %s", i, w.name(w.offered(id)))
			}
			w.clock.add(20 * time.Second)
			var wg sync.WaitGroup
			var takeErr, sweepErr error
			wg.Add(2)
			go func() {
				defer wg.Done()
				_, takeErr = w.s.Take(w.ctx, bv, act, id)
			}()
			go func() {
				defer wg.Done()
				_, sweepErr = w.s.SweepOffers(w.ctx)
			}()
			wg.Wait()
			if sweepErr != nil {
				t.Fatalf("round %d: the sweep: %v", i, sweepErr)
			}
			if takeErr != nil && !errors.Is(takeErr, ErrNotFound) {
				t.Fatalf("round %d: the take: %v", i, takeErr)
			}
			assignee, offered := w.owners(id)
			one(fmt.Sprintf("round %d", i), id)
			if (takeErr == nil) != (assignee == w.ben) {
				t.Errorf("round %d: the take answered %v, the chat is taken by %s", i, takeErr, w.name(assignee))
			}
			if offered == w.ben {
				t.Errorf("round %d: still offered to ben after the ring time", i)
			}
		}
	})
}

func TestAnOfferMovesOnAfterTheRingTimeOrADecline(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newQueueWorld(t, db, "hunt", 3, false)
		id := w.chat()
		w.want("the chat", id, w.ben)
		if got := w.note.take(); !slices.Equal(got, []int64{w.ben}) {
			t.Errorf("the new chat pushed %v, want ben %d", got, w.ben)
		}
		w.clock.add(19 * time.Second)
		w.sweep()
		w.want("before the ring time", id, w.ben)
		w.clock.add(time.Second)
		w.sweep()
		w.want("after the ring time", id, w.carl)
		if got := w.note.take(); !slices.Equal(got, []int64{w.carl}) {
			t.Errorf("the moved offer pushed %v, want carl %d", got, w.carl)
		}
		cv := w.viewer(w.carl)
		got := must(w.s.Get(w.ctx, cv, id))
		if !got.OfferedToMe || !got.Can.Decline || !got.Can.Take || got.OfferedTo == nil || got.OfferedTo.Username != "carl" {
			t.Errorf("carl's view of the offer %+v", got)
		}
		// Carl declines: dan at once.
		left := must(w.s.Decline(w.ctx, cv, act, id))
		if left.ID != idText(id) || left.Can.Write || left.Can.Take || left.OfferedTo != nil {
			t.Errorf("the decline answered %+v", left)
		}
		// Carl no longer reads the chat: the answer is its id alone.
		if left.Title != "" || left.Contact != nil || left.ChannelAddress != "" || left.LastMessage != nil || left.Destination != nil ||
			left.State != StateWaiting || left.CreatedAt.Time.IsZero() {
			t.Errorf("the decline answered carl what he no longer reads: %+v", left)
		}
		w.want("after carl declined", id, w.dan)
		if w.sees(w.carl, id) {
			t.Error("carl still sees the chat he declined")
		}
		// Dan lets it run out: a new round starts a ring time later.
		w.clock.add(20 * time.Second)
		w.sweep()
		w.want("after dan let it run out", id, 0)
		w.clock.add(20 * time.Second)
		w.sweep()
		w.want("the next round", id, w.ben)
		// Nobody was logged out or put on a break.
		var out, breaks int
		if err := db.QueryRow(w.ctx, `SELECT COUNT(*) FROM queue_agents WHERE logged_in = 0`).Scan(&out); err != nil {
			t.Fatal(err)
		}
		if err := db.QueryRow(w.ctx, `SELECT COUNT(*) FROM queue_breaks`).Scan(&breaks); err != nil {
			t.Fatal(err)
		}
		if out != 0 || breaks != 0 {
			t.Errorf("%d agents logged out, %d on a break", out, breaks)
		}
		// Only the agent it is offered to declines.
		_, err := w.s.Decline(w.ctx, w.viewer(w.mia), act, id)
		wantErr(t, "mia declines ben's offer", err, ErrNotOffered)
		_, err = w.s.Decline(w.ctx, cv, act, id)
		wantErr(t, "carl declines ben's offer", err, ErrNotFound)
	})
}

// A chat reopened into a queue is offered anew and pushes the agent it
// goes to, as a new chat does.
func TestAChatReopenedIntoAQueuePushesTheOfferedAgent(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newQueueWorld(t, db, "hunt", 3, false)
		id := w.chat()
		w.want("the chat", id, w.ben)
		mv := w.viewer(w.mia)
		must(w.s.Close(w.ctx, mv, act, id))
		w.want("the closed chat", id, 0)
		w.note.take()
		must(w.s.Reopen(w.ctx, mv, act, id))
		w.want("the reopened chat", id, w.ben)
		if got := w.note.take(); !slices.Equal(got, []int64{w.ben}) {
			t.Errorf("the reopened chat pushed %v, want ben %d once", got, w.ben)
		}
	})
}

func TestOnlyTheOfferedAgentSeesTheChatAndASupervisorTakesIt(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newQueueWorld(t, db, "hunt", 3, false)
		id := w.chat()
		w.want("the chat", id, w.ben)
		if !w.sees(w.ben, id) || w.sees(w.carl, id) || w.sees(w.dan, id) {
			t.Error("someone other than ben sees the chat, or ben does not")
		}
		for _, x := range []int64{w.ben, w.carl, w.dan} {
			if u := must(w.s.UnreadOf(w.ctx, w.viewer(x))); u.Waiting != 1 {
				t.Errorf("%s's waiting count %d, want 1", w.name(x), u.Waiting)
			}
		}
		_, err := w.s.Take(w.ctx, w.viewer(w.carl), act, id)
		wantErr(t, "carl takes ben's offer", err, ErrNotFound)
		mv := w.viewer(w.mia)
		got := must(w.s.Get(w.ctx, mv, id))
		if got.OfferedTo == nil || got.OfferedTo.Username != "ben" || got.OfferedToMe || got.Can.Decline || !got.Can.Take {
			t.Errorf("mia's view of ben's offer %+v", got)
		}
		taken := must(w.s.Take(w.ctx, mv, act, id))
		if taken.Assignee == nil || taken.Assignee.Username != "mia" || taken.OfferedTo != nil {
			t.Errorf("mia took %+v", taken)
		}
		if w.offered(id) != 0 || w.sees(w.ben, id) {
			t.Error("the offer stayed after mia took the chat")
		}
		// Taking the offer is the agent's Take.
		b := w.chat()
		w.want("the next chat", b, w.ben)
		if took := must(w.s.Take(w.ctx, w.viewer(w.ben), act, b)); took.Assignee == nil || took.Assignee.Username != "ben" {
			t.Errorf("ben took %+v", took)
		}
		// Handed back to the queue, it is offered anew: ben holds one, under
		// the limit of three.
		must(w.s.Transfer(w.ctx, mv, act, id, TransferInput{Destination: &calling.Destination{Kind: "queue", ID: idText(w.queue)}}))
		w.want("handed back to the queue", id, w.ben)
		if !w.sees(w.ben, id) || w.sees(w.carl, id) {
			t.Error("after the hand-on ben does not see it, or carl does")
		}
	})
}

func TestARestartResumesTheOffersFromTheStore(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newQueueWorld(t, db, "hunt", 3, false)
		id := w.chat()
		w.want("the chat", id, w.ben)
		before := must(getConversationRow(w.ctx, db, id)).OfferedAt
		w.clock.add(10 * time.Second)
		restarted := New(Options{DB: db, Bus: w.bus, Channels: w.s.o.Channels, Notifier: w.note, Now: w.clock.now, Queues: w.agents})
		if _, err := restarted.SweepOffers(w.ctx); err != nil {
			t.Fatal(err)
		}
		c := must(getConversationRow(w.ctx, db, id))
		if c.OfferedTo.Int64 != w.ben || c.OfferedAt == nil || before == nil || !c.OfferedAt.Equal(before.Time) {
			t.Errorf("after the restart: offered to %s at %v, before at %v", w.name(c.OfferedTo.Int64), c.OfferedAt, before)
		}
		w.clock.add(10 * time.Second)
		if _, err := restarted.SweepOffers(w.ctx); err != nil {
			t.Fatal(err)
		}
		w.want("the ring time from the stored offer", id, w.carl)
	})
}

// With nobody logged in the chat waits as it did before the offers: the
// supervisors see it, no agent does, and the first agent who logs in is
// offered it.
func TestAChatNobodyMayTakeWaitsAsBefore(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newQueueWorld(t, db, "hunt", 3, false)
		if _, err := db.Exec(w.ctx, `UPDATE queue_agents SET logged_in = 0`); err != nil {
			t.Fatal(err)
		}
		id := w.chat()
		w.want("nobody logged in", id, 0)
		c := must(getConversationRow(w.ctx, db, id))
		if c.State != StateWaiting || c.AssigneeID.Valid || c.OfferedAt != nil {
			t.Errorf("the chat %+v", c)
		}
		for _, x := range []int64{w.ben, w.carl, w.dan} {
			if w.sees(x, id) {
				t.Errorf("%s sees it", w.name(x))
			}
		}
		if !slices.ContainsFunc(w.only(w.viewer(w.mia), "waiting"), func(c Conversation) bool { return c.ID == idText(id) }) {
			t.Error("mia, a supervisor, does not see it")
		}
		if w.s.WebStaffed(w.ctx, w.main, calling.Destination{Kind: "queue", ID: idText(w.queue)}) {
			t.Error("the website chat counts as staffed")
		}
		if _, err := db.Exec(w.ctx, `UPDATE queue_agents SET logged_in = 1 WHERE extension_id = ?`, w.danExt); err != nil {
			t.Fatal(err)
		}
		w.sweep()
		w.want("dan logged in", id, w.dan)
	})
}

// attach puts a file on the chat's last message, as a visitor's upload
// would, and answers its id.
func (w *queueWorld) attach(id int64) int64 {
	w.t.Helper()
	c := must(getConversationRow(w.ctx, w.db, id))
	token := fmt.Sprintf("ab%030d", id)
	path := w.s.filePath(token)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("note"), 0o600); err != nil {
		w.t.Fatal(err)
	}
	f, err := w.db.Insert(w.ctx, `INSERT INTO chat_files (token, message_id, name, media_type, size_bytes, created_at) VALUES (?, ?, 'note.txt', 'text/plain', 4, ?)`,
		token, c.LastMessageID, store.TimeValue(w.clock.now()))
	if err != nil {
		w.t.Fatal(err)
	}
	return f
}

// reach lists what the viewer may still do with the chat: list it, open
// it, read its messages and its file, answer, take and decline it.
// Nothing listed is no access. The writes run last; one that works
// changes the chat.
func (w *queueWorld) reach(v Viewer, id, file int64) []string {
	w.t.Helper()
	var out []string
	if slices.ContainsFunc(w.only(v, "all"), func(c Conversation) bool { return c.ID == idText(id) }) {
		out = append(out, "list")
	}
	if _, err := w.s.Get(w.ctx, v, id); err == nil {
		out = append(out, "open")
	}
	if _, err := w.s.Messages(w.ctx, v, id, 0, 0, 50); err == nil {
		out = append(out, "messages")
	}
	if _, err := w.s.ReadFile(w.ctx, v, file); err == nil {
		out = append(out, "file")
	}
	if _, err := w.s.Decline(w.ctx, v, act, id); err == nil {
		out = append(out, "decline")
	}
	if _, err := w.s.Send(w.ctx, v, act, id, SendInput{Body: "Hi"}); err == nil {
		out = append(out, "answer")
	}
	if _, err := w.s.Take(w.ctx, v, act, id); err == nil {
		out = append(out, "take")
	}
	return out
}

// An agent who may no longer be offered the chat loses it at once, before
// the upkeep moves the offer on: in the list, opening it, its messages and
// files, answering, taking and declining it. The upkeep then offers it to
// the next agent.
func TestAnOfferedAgentWhoMayNoLongerBeOfferedItLosesTheChatAtOnce(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(w *queueWorld)
	}{
		{"logged out of the queue", func(w *queueWorld) {
			w.exec(`UPDATE queue_agents SET logged_in = 0 WHERE extension_id = ?`, w.benExt)
		}},
		{"on a break", func(w *queueWorld) {
			w.exec(`INSERT INTO queue_breaks (extension_id, started_at) VALUES (?, ?)`, w.benExt, store.TimeValue(w.clock.now()))
		}},
		{"chat.view taken away", func(w *queueWorld) {
			w.exec(`UPDATE memberships SET role = 'receptionist' WHERE account_id = ?`, w.ben)
			w.exec(`INSERT INTO role_permissions (role, permission, granted) VALUES ('receptionist', ?, 0)`, PermAgent)
		}},
		{"account disabled", func(w *queueWorld) {
			w.exec(`UPDATE accounts SET status = 'disabled' WHERE id = ?`, w.ben)
		}},
		{"extension disabled", func(w *queueWorld) {
			w.exec(`UPDATE extensions SET enabled = 0 WHERE id = ?`, w.benExt)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
				w := newQueueWorld(t, db, "hunt", 3, false)
				id := w.chat()
				file := w.attach(id)
				w.want("the chat", id, w.ben)
				if !w.sees(w.ben, id) {
					t.Fatal("ben does not see the chat offered to him")
				}
				if _, err := w.s.ReadFile(w.ctx, w.viewer(w.ben), file); err != nil {
					t.Fatalf("ben does not read its file: %v", err)
				}
				tc.change(w)
				if got := w.reach(w.viewer(w.ben), id, file); len(got) != 0 {
					t.Errorf("ben, %s, still may %v before the sweep", tc.name, got)
				}
				w.want("before the sweep", id, w.ben)
				w.sweep()
				w.want("after the sweep", id, w.carl)
			})
		})
	}
	// A deleted account's offer ends with the account; a request still
	// under way with its viewer reads nothing.
	t.Run("account deleted", func(t *testing.T) {
		storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
			w := newQueueWorld(t, db, "hunt", 3, false)
			id := w.chat()
			file := w.attach(id)
			bv := w.viewer(w.ben)
			w.want("the chat", id, w.ben)
			w.exec(`DELETE FROM accounts WHERE id = ?`, w.ben)
			w.want("ben deleted", id, 0)
			if got := w.reach(bv, id, file); len(got) != 0 {
				t.Errorf("ben's last viewer still may %v", got)
			}
			w.sweep()
			w.want("after the sweep", id, w.carl)
		})
	})
}

func (w *queueWorld) exec(query string, args ...any) {
	w.t.Helper()
	if _, err := w.db.Exec(w.ctx, query, args...); err != nil {
		w.t.Fatal(err)
	}
}

// chat.view counts in the chat's department only: an agent of the queue
// who has it in another department alone is not offered the chat and does
// not read it, and the offered agent who loses it there loses the chat.
func TestAQueueOffersAChatOnlyToAgentsWithChatViewInItsDepartment(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newQueueWorld(t, db, "hunt", 3, false)
		id := w.chat()
		w.want("the chat", id, w.ben)
		// Ben moves to the support department: chat.view there only.
		w.exec(`UPDATE memberships SET department_id = ? WHERE account_id = ?`, w.support, w.ben)
		bv := w.viewer(w.ben)
		if slices.ContainsFunc(w.only(bv, "waiting"), func(c Conversation) bool { return c.ID == idText(id) }) {
			t.Error("ben, in support only, lists the chat offered to him")
		}
		if _, err := w.s.Get(w.ctx, bv, id); err == nil {
			t.Error("ben, in support only, opens the chat offered to him")
		}
		_, err := w.s.Messages(w.ctx, bv, id, 0, 0, 50)
		wantErr(t, "ben reads its messages", err, ErrNotFound)
		_, err = w.s.Take(w.ctx, bv, act, id)
		wantErr(t, "ben takes it", err, ErrNotFound)
		_, err = w.s.Decline(w.ctx, bv, act, id)
		wantErr(t, "ben declines it", err, ErrNotFound)
		w.sweep()
		w.want("after the sweep", id, w.carl)
		// The next chat skips ben, first in the queue's list.
		next := w.chat()
		w.want("the next chat", next, w.carl)
		if slices.ContainsFunc(w.only(bv, "waiting"), func(c Conversation) bool { return c.ID == idText(next) }) {
			t.Error("ben lists the next chat")
		}
	})
}

// A chat that fails in the sweep does not hold up the others' offers.
func TestASweepGoesOnPastAChatThatFails(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newQueueWorld(t, db, "hunt", 3, false)
		a, b := w.chat(), w.chat()
		w.want("the first chat", a, w.ben)
		w.want("the second chat", b, w.ben)
		w.exec(`UPDATE queue_agents SET logged_in = 0 WHERE extension_id = ?`, w.benExt)
		// The store refuses to change the first chat's offer.
		if db.Dialect() == store.Postgres {
			w.exec(`CREATE FUNCTION refuse_offer() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'offer refused'; END; $$`)
		}
		w.exec(`CREATE TRIGGER refuse_offer BEFORE UPDATE OF offered_to ON chat_conversations FOR EACH ROW WHEN (OLD.id = ` + idText(a) + `) ` +
			db.Pick(`BEGIN SELECT RAISE(ABORT, 'offer refused'); END`, `EXECUTE FUNCTION refuse_offer()`))
		n, err := w.s.SweepOffers(w.ctx)
		if err != nil || n != 1 {
			t.Errorf("the sweep moved %d offers with %v, want 1", n, err)
		}
		w.want("the first chat, refused", a, w.ben)
		w.want("the second chat", b, w.carl)
		w.exec(`DROP TRIGGER refuse_offer` + db.Pick("", " ON chat_conversations"))
		w.sweep()
		w.want("the first chat, no longer refused", a, w.carl)
	})
}

// A queue that is deleted ends its chats' offers: they wait for the
// supervisors and count against no agent's chat limit.
func TestDeletingAQueueEndsItsChatsOffers(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newQueueWorld(t, db, "hunt", 1, false)
		id := w.chat()
		w.want("the chat", id, w.ben)
		w.tx(func(tx *store.Tx) error {
			if _, err := calling.ReleaseDestination(w.ctx, tx, calling.Destination{Kind: queues.Kind, ID: idText(w.queue)}); err != nil {
				return err
			}
			_, err := tx.Exec(w.ctx, `DELETE FROM queues WHERE id = ?`, w.queue)
			return err
		})
		c := must(getConversationRow(w.ctx, db, id))
		if c.OfferedTo.Valid || c.OfferedAt != nil || c.DestinationKind != "" {
			t.Errorf("after the queue went: offered to %v at %v, destination %q", c.OfferedTo, c.OfferedAt, c.DestinationKind)
		}
		if got := must(w.s.Get(w.ctx, w.viewer(w.mia), id)); got.OfferedTo != nil {
			t.Errorf("mia sees it offered to %s", got.OfferedTo.Username)
		}
		// Another queue with a limit of one still offers ben a chat.
		var other int64
		w.tx(func(tx *store.Tx) error {
			now := store.TimeValue(w.clock.now())
			var err error
			if other, err = tx.Insert(w.ctx, `INSERT INTO queues (number, department_id, name, strategy, ring_seconds, chat_limit, chat_during_calls, created_at, updated_at)
				VALUES ('701', ?, 'Sales', 'hunt', 20, 1, 0, ?, ?)`, w.main, now, now); err != nil {
				return err
			}
			_, err = tx.Exec(w.ctx, `INSERT INTO queue_agents (queue_id, extension_id, position, logged_in) VALUES (?, ?, 0, 1)`, other, w.benExt)
			return err
		})
		must(w.s.UpdateSMSNumber(w.ctx, w.viewer(w.mia), act, w.number, SMSNumberInput{Destination: calling.DestPatch{Set: true, Value: &calling.Destination{Kind: "queue", ID: idText(other)}}}))
		w.want("a chat of the other queue", w.chat(), w.ben)
	})
}

// Who a chat is offered to is shown to the supervisors and to that agent
// alone, in the list and in the conversation: here carl reads ben's offer
// because the queue now offers to everyone at once, until the sweep.
func TestOnlySupervisorsAndTheOfferedAgentSeeWhoAChatIsOfferedTo(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newQueueWorld(t, db, "hunt", 3, false)
		id := w.chat()
		w.want("the chat", id, w.ben)
		w.exec(`UPDATE queues SET strategy = 'ring_all' WHERE id = ?`, w.queue)
		for _, x := range []int64{w.ben, w.carl, w.mia} {
			v := w.viewer(x)
			i := slices.IndexFunc(w.only(v, "waiting"), func(c Conversation) bool { return c.ID == idText(id) })
			if i < 0 {
				t.Fatalf("%s does not list the chat", v.Username)
			}
			listed := w.only(v, "waiting")[i]
			got := must(w.s.Get(w.ctx, v, id))
			for where, c := range map[string]Conversation{"list": listed, "conversation": got} {
				shown := c.OfferedTo != nil && c.OfferedTo.Username == "ben"
				if want := x != w.carl; shown != want || c.OfferedToMe != (x == w.ben) {
					t.Errorf("%s's %s: offered to %+v, to me %v", v.Username, where, c.OfferedTo, c.OfferedToMe)
				}
			}
		}
	})
}
