package supervision

import (
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/queues/queuestore"
	"github.com/neodeskapp/neopbx/neopbx-server/supervisor"
)

// breakReach says whose break the person may start or end. A break holds
// in every queue the agent is signed in to, so the person must be able to
// change the agents of each of them: supervise the queue, or hold
// queue.agents in its department (#567). Ending a break follows the same
// rule as starting one.
type breakReach struct {
	// signedIn are the queues each extension is signed in to as an agent
	signedIn   map[int64][]queueDept
	supervised map[int64]bool
	grants     *access.Grants
}

type queueDept struct{ queue, department int64 }

// breakReachOf reads what breakReach needs once for a request.
func (h *handlers) breakReachOf(r *http.Request) (breakReach, error) {
	b := breakReach{signedIn: map[int64][]queueDept{}, supervised: map[int64]bool{}, grants: authn.Grants(r)}
	own, found, err := h.own(r)
	if err != nil {
		return b, err
	}
	if found {
		ids, err := supervisor.SupervisedQueues(r.Context(), h.d.Store, own.ID)
		if err != nil {
			return b, err
		}
		for _, id := range ids {
			b.supervised[id] = true
		}
	}
	rows, err := h.d.Store.Query(r.Context(), `SELECT qa.extension_id, q.id, q.department_id
		FROM queue_agents qa JOIN queues q ON q.id = qa.queue_id WHERE qa.logged_in = 1`)
	if err != nil {
		return b, err
	}
	defer rows.Close()
	for rows.Next() {
		var ext int64
		var q queueDept
		if err := rows.Scan(&ext, &q.queue, &q.department); err != nil {
			return b, err
		}
		b.signedIn[ext] = append(b.signedIn[ext], q)
	}
	return b, rows.Err()
}

// may reports whether the person may start or end ext's break through
// queue x: x and every queue the agent is signed in to must be theirs to
// change. An agent signed in to no queue is no exception: x counts.
func (b breakReach) may(ext int64, x queuestore.Queue) bool {
	if !b.changes(queueDept{x.ID, x.DepartmentID}) {
		return false
	}
	for _, q := range b.signedIn[ext] {
		if !b.changes(q) {
			return false
		}
	}
	return true
}

func (b breakReach) changes(q queueDept) bool {
	return b.supervised[q.queue] || b.grants.HasIn("queue.agents", q.department)
}
