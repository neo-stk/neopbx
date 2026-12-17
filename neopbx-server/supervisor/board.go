package supervisor

import (
	"context"
	"errors"
	"sort"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/chat"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
	"github.com/neodeskapp/neopbx/neopbx-server/queues/queuestore"
)

// AgentCounts counts agents by state.
type AgentCounts struct {
	Available int `json:"available"`
	Ringing   int `json:"ringing"`
	Busy      int `json:"busy"`
	WrapUp    int `json:"wrap_up"`
	OnBreak   int `json:"on_break"`
	LoggedOut int `json:"logged_out"`
}

func (a *AgentCounts) add(st queues.AgentState) {
	switch st {
	case queues.AgentAvailable:
		a.Available++
	case queues.AgentRinging:
		a.Ringing++
	case queues.AgentBusy:
		a.Busy++
	case queues.AgentWrapUp:
		a.WrapUp++
	case queues.AgentOnBreak:
		a.OnBreak++
	default:
		a.LoggedOut++
	}
}

// BoardNumbers are the numbers a wallboard shows for one queue or for
// all of its queues together.
type BoardNumbers struct {
	Waiting             int         `json:"waiting"`
	LongestWaitingSince *httpx.Time `json:"longest_waiting_since"`
	Agents              AgentCounts `json:"agents"`
	// Calls, answered and abandoned since the counters' last reset (today
	// with the default daily reset).
	Calls         int `json:"calls"`
	Answered      int `json:"answered"`
	Abandoned     int `json:"abandoned"`
	AnsweredInSLA int `json:"answered_in_sla"`
	// ServiceLevelPercent is the share of answered callers who waited no
	// longer than the SLA time; null without an SLA time or an answer.
	ServiceLevelPercent *int  `json:"service_level_percent"`
	AverageWaitMS       int64 `json:"average_wait_ms"`
	SLABreachedWaiting  int   `json:"sla_breached_waiting"`
	// Chats are the chat numbers, beside the calls' (#523).
	Chats chat.QueueChats `json:"chats"`
}

// BoardQueue is one queue of a wallboard.
type BoardQueue struct {
	ID         string       `json:"id"`
	Number     string       `json:"number"`
	Name       string       `json:"name"`
	SLASeconds int          `json:"sla_seconds"`
	Since      *httpx.Time  `json:"counters_since"`
	Numbers    BoardNumbers `json:"numbers"`
}

// BoardAgent is one agent of a wallboard's queues, in the state that
// says most about them.
type BoardAgent struct {
	ExtensionID string `json:"extension_id"`
	Number      string `json:"number"`
	Name        string `json:"name"`
	State       string `json:"state"`
}

// Board is a wallboard's live state.
type Board struct {
	ID     string       `json:"id"`
	Name   string       `json:"name"`
	Live   bool         `json:"live"`
	Queues []BoardQueue `json:"queues"`
	// Totals add up every queue; the same as the one queue on a board of
	// one.
	Totals BoardNumbers `json:"totals"`
	Agents []BoardAgent `json:"agents"`
	At     httpx.Time   `json:"at"`
}

// statePriority orders states by how much they say: an agent who talks in
// one queue and is free in another shows as busy.
var statePriority = map[queues.AgentState]int{
	queues.AgentBusy: 6, queues.AgentRinging: 5, queues.AgentWrapUp: 4, queues.AgentAvailable: 3,
	queues.AgentOnBreak: 2, queues.AgentLoggedOut: 1,
}

// BuildBoard reads a wallboard's live state. manager may be nil or not
// running: the board then has the queues without live numbers (Live
// false).
func BuildBoard(ctx context.Context, q store.Querier, manager *queues.Manager, w Wallboard, now time.Time) (Board, error) {
	b := Board{ID: strconv.FormatInt(w.ID, 10), Name: w.Name, Live: manager != nil, Queues: []BoardQueue{}, Agents: []BoardAgent{}, At: httpx.TimeOf(now)}
	agents := map[string]*BoardAgent{}
	states := map[string]queues.AgentState{}
	var slaAnswered, slaInSLA int
	var waitMS int64
	for _, id := range w.QueueIDs {
		x, err := queuestore.Get(ctx, q, id)
		if errors.Is(err, queuestore.ErrQueueNotFound) {
			continue
		}
		if err != nil {
			return b, err
		}
		if x.DepartmentID != w.DepartmentID {
			// The queue moved to another department after the board was
			// made: those who see the board may not see it.
			continue
		}
		bq := BoardQueue{ID: strconv.FormatInt(x.ID, 10), Number: x.Number, Name: x.Name, SLASeconds: x.SLASeconds}
		names := map[string]queuestore.Agent{}
		for _, a := range x.Agents {
			names[strconv.FormatInt(a.ExtensionID, 10)] = a
		}
		var live queues.LiveQueue
		if b.Live {
			live, err = manager.Live(ctx, bq.ID)
			if errors.Is(err, queues.ErrNotRunning) || errors.Is(err, queues.ErrUnknownQueue) {
				b.Live = false
			} else if err != nil {
				return b, err
			}
		}
		if b.Live {
			n := &bq.Numbers
			c := live.Counters
			n.Waiting = live.Waiting
			if !live.LongestSince.IsZero() {
				t := httpx.TimeOf(live.LongestSince)
				n.LongestWaitingSince = &t
			}
			n.Calls, n.Answered, n.Abandoned, n.AnsweredInSLA = c.Calls, c.Answered, c.Abandoned, c.AnsweredInSLA
			if c.Answered > 0 {
				n.AverageWaitMS = c.WaitMS / int64(c.Answered)
				if x.SLASeconds > 0 {
					p := c.AnsweredInSLA * 100 / c.Answered
					n.ServiceLevelPercent = &p
					slaAnswered += c.Answered
					slaInSLA += c.AnsweredInSLA
				}
			}
			waitMS += c.WaitMS
			if !c.Since.IsZero() {
				t := httpx.TimeOf(c.Since)
				bq.Since = &t
			}
			for _, cl := range live.Callers {
				if cl.SLABreached {
					n.SLABreachedWaiting++
				}
			}
			for _, m := range live.Members {
				n.Agents.add(m.State)
				if cur, ok := states[m.ExtensionID]; !ok || statePriority[m.State] > statePriority[cur] {
					states[m.ExtensionID] = m.State
				}
				if agents[m.ExtensionID] == nil {
					a := names[m.ExtensionID]
					agents[m.ExtensionID] = &BoardAgent{ExtensionID: m.ExtensionID, Number: a.Number, Name: a.Name}
				}
			}
			t := &b.Totals
			t.Waiting += n.Waiting
			if n.LongestWaitingSince != nil && (t.LongestWaitingSince == nil || n.LongestWaitingSince.Before(t.LongestWaitingSince.Time)) {
				t.LongestWaitingSince = n.LongestWaitingSince
			}
			t.Calls += n.Calls
			t.Answered += n.Answered
			t.Abandoned += n.Abandoned
			t.AnsweredInSLA += n.AnsweredInSLA
			t.SLABreachedWaiting += n.SLABreachedWaiting
		}
		b.Queues = append(b.Queues, bq)
	}
	if b.Live {
		if err := boardChats(ctx, q, &b); err != nil {
			return b, err
		}
	}
	for id, a := range agents {
		a.State = string(states[id])
		b.Totals.Agents.add(states[id])
		b.Agents = append(b.Agents, *a)
	}
	sort.Slice(b.Agents, func(i, j int) bool {
		pi, pj := statePriority[queues.AgentState(b.Agents[i].State)], statePriority[queues.AgentState(b.Agents[j].State)]
		if pi != pj {
			return pi > pj
		}
		return b.Agents[i].Number < b.Agents[j].Number
	})
	if slaAnswered > 0 {
		p := slaInSLA * 100 / slaAnswered
		b.Totals.ServiceLevelPercent = &p
	}
	if b.Totals.Answered > 0 {
		b.Totals.AverageWaitMS = waitMS / int64(b.Totals.Answered)
	}
	if !b.Live {
		b.Totals = BoardNumbers{}
		b.Agents = []BoardAgent{}
		for i := range b.Queues {
			b.Queues[i].Numbers = BoardNumbers{}
		}
	}
	return b, nil
}

// boardChats adds the chat numbers of a live board's queues and their sum.
// The sum's service level counts only the queues with an SLA time, as the
// calls' does.
func boardChats(ctx context.Context, q store.Querier, b *Board) error {
	windows := map[string]chat.QueueWindow{}
	for _, bq := range b.Queues {
		w := chat.QueueWindow{SLASeconds: bq.SLASeconds}
		if bq.Since != nil {
			w.Since = bq.Since.Time
		}
		windows[bq.ID] = w
	}
	nums, err := chat.QueueChatNumbers(ctx, q, windows)
	if err != nil {
		return err
	}
	var taken, inSLA int
	for i := range b.Queues {
		c := nums[b.Queues[i].ID]
		b.Queues[i].Numbers.Chats = c
		b.Totals.Chats.Add(c)
		if b.Queues[i].SLASeconds > 0 {
			taken += c.Taken
			inSLA += c.TakenInSLA
		}
	}
	if taken > 0 {
		b.Totals.Chats.Share(taken, inSLA)
	}
	return nil
}
