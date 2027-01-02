package live

import (
	"encoding/json"

	"github.com/neo-stk/neopbx/neopbx-server/console/httpx"
	"github.com/neo-stk/neopbx/neopbx-server/events"
)

// Queue is a queue's live numbers as the queue engine publishes them
// after every change: who waits and what its agents do. Accounts with
// queue.view in the queue's department and the queue's supervisors get
// department_id, longest_waiting_since and agents; plain agents of the
// queue get only id, waiting, logged_in and state (what GET /api/me/queues
// exposes). The counters of the day are not in it; a page that shows them
// reads them again from its route when the message comes (the wallboard,
// the queue's live view).
type Queue struct {
	ID                  string       `json:"id"`
	DepartmentID        string       `json:"department_id,omitempty"`
	Waiting             int          `json:"waiting"`
	LongestWaitingSince *httpx.Time  `json:"longest_waiting_since,omitempty"`
	Agents              *QueueAgents `json:"agents,omitempty"`
	// LoggedIn and State carry the recipient agent's own state in this
	// queue, matching GET /api/me/queues.
	LoggedIn *bool  `json:"logged_in,omitempty"`
	State    string `json:"state,omitempty"`
}

// MarshalJSON keeps longest_waiting_since (including null) on the full
// view (Agents != nil) while omitting department_id, longest_waiting_since
// and agents on the agent-only view.
func (q Queue) MarshalJSON() ([]byte, error) {
	if q.Agents != nil {
		return json.Marshal(struct {
			ID                  string      `json:"id"`
			DepartmentID        string      `json:"department_id"`
			Waiting             int         `json:"waiting"`
			LongestWaitingSince *httpx.Time `json:"longest_waiting_since"`
			Agents              QueueAgents `json:"agents"`
			LoggedIn            *bool       `json:"logged_in,omitempty"`
			State               string      `json:"state,omitempty"`
		}{
			ID:                  q.ID,
			DepartmentID:        q.DepartmentID,
			Waiting:             q.Waiting,
			LongestWaitingSince: q.LongestWaitingSince,
			Agents:              *q.Agents,
			LoggedIn:            q.LoggedIn,
			State:               q.State,
		})
	}
	return json.Marshal(struct {
		ID       string `json:"id"`
		Waiting  int    `json:"waiting"`
		LoggedIn *bool  `json:"logged_in,omitempty"`
		State    string `json:"state"`
	}{
		ID:       q.ID,
		Waiting:  q.Waiting,
		LoggedIn: q.LoggedIn,
		State:    q.State,
	})
}

// QueueAgents counts a queue's agents by state.
type QueueAgents struct {
	Available int `json:"available"`
	Ringing   int `json:"ringing"`
	Busy      int `json:"busy"`
	WrapUp    int `json:"wrap_up"`
	OnBreak   int `json:"on_break"`
	LoggedOut int `json:"logged_out"`
}

// QueueAgent is one agent's own state in a queue.
type QueueAgent struct {
	LoggedIn bool
	State    string
}

// PublishQueue puts a queue message on the bus. It reaches queue.view in
// the queue's department and the queue's supervisors with the full queue
// numbers, and the queue's own agent extensions (in agents) with only the
// fields an agent may read on GET /api/me/queues (id, waiting, logged_in
// and state).
func PublishQueue(bus *events.Bus, q Queue, at httpx.Time, supervisors []string, agents map[string]QueueAgent) {
	if bus == nil {
		return
	}
	var own map[string]QueueAgent
	if len(agents) > 0 {
		own = make(map[string]QueueAgent, len(agents))
		for k, v := range agents {
			own[k] = v
		}
	}
	base := q
	if base.Agents != nil {
		cp := *base.Agents
		base.Agents = &cp
	}
	m := &Message{
		Type:     TypeQueue,
		At:       at,
		Queue:    &base,
		Audience: Audience{Permission: "queue.view", Department: parseID(q.DepartmentID), Extensions: supervisors},
	}
	if len(own) > 0 {
		m.For = func(full bool, extension string) *Message {
			ag, isAgent := own[extension]
			if !full && !isAgent {
				return nil
			}
			var view Queue
			if full {
				view = base
			} else {
				view = Queue{ID: base.ID, Waiting: base.Waiting}
			}
			if isAgent {
				in := ag.LoggedIn
				view.LoggedIn = &in
				view.State = ag.State
			}
			return &Message{Type: TypeQueue, At: at, Queue: &view}
		}
	}
	bus.Publish(events.Event{Type: BusType, Payload: m})
}
