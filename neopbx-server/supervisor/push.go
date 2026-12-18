package supervisor

import (
	"context"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
	"github.com/neodeskapp/neopbx/neopbx-server/queues/queuestore"
)

// queueAudience is how long PushQueues keeps a queue's department before
// it reads it again. The supervisors it reads for every event, so one who
// left the queue's company gets nothing from the moment of the move (#766).
const queueAudience = 5 * time.Second

type audience struct {
	department string
	at         time.Time
}

// PushQueues turns the queue engine's queue_changed events into live
// messages for the console's events socket (type queue.changed), for
// queue.view in the queue's department, the queue's supervisors, and
// (with only the fields of GET /api/me/queues) the queue's own agents.
// It runs until ctx ends.
func PushQueues(ctx context.Context, db *store.DB, bus *events.Bus) {
	if bus == nil {
		return
	}
	sub := bus.SubscribeBuffered(queuestore.EventQueueChanged, 1024)
	defer bus.Unsubscribe(sub)
	cache := map[string]audience{}
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-sub.Ch:
			if !ok {
				return
			}
			q := QueueMessage(ev.Data)
			a, ok := cache[q.ID]
			if !ok || time.Since(a.at) > queueAudience {
				a = readAudience(ctx, db, q.ID)
				cache[q.ID] = a
			}
			q.DepartmentID = a.department
			if q.DepartmentID == "" {
				continue
			}
			agents := readQueueAgents(ctx, db, q.ID, ev.Payload)
			live.PublishQueue(bus, q, httpx.TimeOf(time.Now()), readSupervisors(ctx, db, q.ID), agents)
		}
	}
}

func readAudience(ctx context.Context, db *store.DB, queueID string) audience {
	a := audience{at: time.Now()}
	id, err := strconv.ParseInt(queueID, 10, 64)
	if err != nil {
		return a
	}
	var dept int64
	if err := db.QueryRow(ctx, `SELECT department_id FROM queues WHERE id = ?`, id).Scan(&dept); err != nil {
		return a
	}
	a.department = strconv.FormatInt(dept, 10)
	return a
}

// readSupervisors are the extensions of the queue's supervisors, in
// multi-company mode those of its company.
func readSupervisors(ctx context.Context, db *store.DB, queueID string) []string {
	id, err := strconv.ParseInt(queueID, 10, 64)
	if err != nil {
		return nil
	}
	sup, _ := ids(ctx, db, `SELECT s.extension_id FROM queue_supervisors s JOIN queues x ON x.id = s.queue_id
		WHERE s.queue_id = ? AND `+access.ExtensionInCompanySQL("s.extension_id", "x.department_id"), id)
	var out []string
	for _, s := range sup {
		out = append(out, strconv.FormatInt(s, 10))
	}
	return out
}

// readQueueAgents returns each current queue_agents member's own live state
// in the queue, overlaying the engine's LiveSummary states onto the current
// queue_agents rows so an agent removed from the queue stops receiving
// queue.changed immediately even when an in-flight LiveSummary still listed
// them.
func readQueueAgents(ctx context.Context, db *store.DB, queueID string, payload any) map[string]live.QueueAgent {
	if db == nil {
		return nil
	}
	id, err := strconv.ParseInt(queueID, 10, 64)
	if err != nil {
		return nil
	}
	rows, err := db.Query(ctx, `
		SELECT a.extension_id, a.logged_in, b.extension_id IS NOT NULL
		FROM queue_agents a JOIN queues x ON x.id = a.queue_id
		LEFT JOIN queue_breaks b ON b.extension_id = a.extension_id
		WHERE a.queue_id = ? AND `+access.ExtensionInCompanySQL("a.extension_id", "x.department_id"), id)
	if err != nil {
		return nil
	}
	defer rows.Close()
	liveSummary, hasLive := payload.(queues.LiveSummary)
	out := map[string]live.QueueAgent{}
	for rows.Next() {
		var ext int64
		var loggedIn int
		var onBreak bool
		if err := rows.Scan(&ext, &loggedIn, &onBreak); err != nil {
			continue
		}
		extText := strconv.FormatInt(ext, 10)
		if hasLive {
			if st, ok := liveSummary.Members[extText]; ok {
				out[extText] = live.QueueAgent{
					LoggedIn: st != queues.AgentLoggedOut,
					State:    string(st),
				}
				continue
			}
		}
		st := string(queues.AgentAvailable)
		if loggedIn == 0 {
			st = string(queues.AgentLoggedOut)
		} else if onBreak {
			st = string(queues.AgentOnBreak)
		}
		out[extText] = live.QueueAgent{
			LoggedIn: loggedIn != 0,
			State:    st,
		}
	}
	return out
}

// QueueMessage reads the data of a queue_changed event.
func QueueMessage(data map[string]string) live.Queue {
	n := func(k string) int {
		v, _ := strconv.Atoi(data[k])
		return v
	}
	agents := live.QueueAgents{
		Available: n("agents_available"), Ringing: n("agents_ringing"), Busy: n("agents_busy"),
		WrapUp: n("agents_wrap_up"), OnBreak: n("agents_on_break"), LoggedOut: n("agents_logged_out"),
	}
	q := live.Queue{ID: data["queue_id"], Waiting: n("waiting"), Agents: &agents}
	if s := data["longest_waiting_since"]; s != "" {
		if t, err := httpx.ParseTime(s); err == nil {
			ht := httpx.TimeOf(t)
			q.LongestWaitingSince = &ht
		}
	}
	return q
}
