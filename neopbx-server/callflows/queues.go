package callflows

import (
	"context"

	"github.com/neodeskapp/neopbx/neopbx-server/queues"
)

// QueueStateOf answers the queue check from the queues' Manager: agents
// free, agents logged in (every state but logged out), callers waiting and
// how long the first has waited, at the Manager's time.
func QueueStateOf(m *queues.Manager) func(ctx context.Context, id string) (QueueState, error) {
	return func(ctx context.Context, id string) (QueueState, error) {
		lq, err := m.Live(ctx, id)
		if err != nil {
			return QueueState{}, err
		}
		st := QueueState{Free: lq.Agents[queues.AgentAvailable], Waiting: lq.Waiting}
		for state, n := range lq.Agents {
			if state != queues.AgentLoggedOut {
				st.LoggedIn += n
			}
		}
		if !lq.LongestSince.IsZero() {
			st.Longest = lq.At.Sub(lq.LongestSince)
		}
		return st, nil
	}
}
