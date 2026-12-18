package supervision

import (
	"context"
	"net/http"
	"slices"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/queues/queuestore"
)

// The follow-up list of abandoned queue calls (#309): each abandoned call
// of a queue stays on the list of everyone who sees that queue's waiting
// callers until someone of them marks it handled or calls back, the
// caller gets through to the queue later, or the queue's followup_days
// pass.
//
//   - GET /api/me/queue-missed: any signed-in person; the entries of the
//     queues followedQueues gives them, newest first.
//   - POST /api/me/queue-missed/{call_id}/handled: the same people, for an
//     entry on their list; publishes queue.missed_handled.

type missedQueueRef struct {
	ID     string `json:"id"`
	Number string `json:"number"`
	Name   string `json:"name"`
}

type missedOut struct {
	CallID    string         `json:"call_id"`
	Queue     missedQueueRef `json:"queue"`
	Number    string         `json:"number"`
	Name      string         `json:"name"`
	StartedAt httpx.Time     `json:"started_at"`
	WaitedMS  int64          `json:"waited_ms"`
}

// followedQueues are the queues whose follow-up list a person sees: the
// queues whose waiting callers they see on the live board (queuesInView:
// queue.view and the queues they supervise) and the queues their own
// extension is an agent of, whose waiting callers they see in their agent
// panel.
func (h *handlers) followedQueues(r *http.Request) ([]queuestore.Queue, error) {
	ctx := r.Context()
	g := authn.Grants(r)
	own, hasOwn, err := h.own(r)
	if err != nil {
		return nil, err
	}
	sup, err := h.supervisedBy(r)
	if err != nil {
		return nil, err
	}
	multi, err := access.MultiCompany(ctx, h.d.Store)
	if err != nil {
		return nil, err
	}
	list, err := h.queuesInView(ctx, g, sup, multi, own, hasOwn)
	if err != nil {
		return nil, err
	}
	if !hasOwn {
		return list, nil
	}
	agentOf, err := allPages(func(limit, offset int) ([]queuestore.Queue, int, error) {
		return queuestore.List(ctx, h.d.Store, accessAll(), queuestore.Filter{ExtensionID: own.ID}, limit, offset)
	})
	if err != nil {
		return nil, err
	}
	for _, x := range agentOf {
		if !slices.ContainsFunc(list, func(q queuestore.Queue) bool { return q.ID == x.ID }) {
			list = append(list, x)
		}
	}
	return list, nil
}

// followUp reads the person's follow-up entries with their queues.
func (h *handlers) followUp(ctx context.Context, list []queuestore.Queue) ([]missedOut, error) {
	entries, err := queuestore.Missed(ctx, h.d.Store, list, h.now())
	if err != nil {
		return nil, err
	}
	out := make([]missedOut, 0, len(entries))
	for _, e := range entries {
		i := slices.IndexFunc(list, func(q queuestore.Queue) bool { return q.ID == e.QueueID })
		if i < 0 {
			continue
		}
		q := list[i]
		out = append(out, missedOut{CallID: e.CallID, Queue: missedQueueRef{ID: idText(q.ID), Number: q.Number, Name: q.Name},
			Number: e.Number, Name: e.Name, StartedAt: e.StartedAt, WaitedMS: e.WaitMS})
	}
	return out, nil
}

func (h *handlers) queueMissed(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	list, err := h.followedQueues(r)
	if err != nil {
		routeutil.Internal(w, r, "queues", err)
		return
	}
	all, err := h.followUp(r.Context(), list)
	if err != nil {
		routeutil.Internal(w, r, "follow-up list", err)
		return
	}
	items := []missedOut{}
	if offset < len(all) {
		items = all[offset:min(len(all), offset+limit)]
	}
	kit.OK(w, r, kit.Page[missedOut]{Items: items, Total: len(all), Limit: limit, Offset: offset})
}

func (h *handlers) queueMissedHandled(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CalledBack bool `json:"called_back"`
	}
	if !kit.BindOptional(w, r, &in) {
		return
	}
	callID := r.PathValue("call_id")
	list, err := h.followedQueues(r)
	if err != nil {
		routeutil.Internal(w, r, "queues", err)
		return
	}
	all, err := h.followUp(r.Context(), list)
	if err != nil {
		routeutil.Internal(w, r, "follow-up list", err)
		return
	}
	// Only an entry on the person's own list: anything else, handled or
	// not, of another queue or company, answers like a missing call
	i := slices.IndexFunc(all, func(m missedOut) bool { return m.CallID == callID })
	if i < 0 {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.call_not_found", "call_not_found")
		return
	}
	entry := all[i]
	q := list[slices.IndexFunc(list, func(x queuestore.Queue) bool { return idText(x.ID) == entry.Queue.ID })]
	how := queuestore.HandledMarked
	if in.CalledBack {
		how = queuestore.HandledCalledBack
	}
	p := authn.From(r)
	err = h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		if err := queuestore.MarkHandled(r.Context(), tx, callID, q.ID, p.Account.ID, how, h.now()); err != nil {
			return err
		}
		return auditlog.Write(r.Context(), tx, authn.Actor(r), auditlog.Entry{Action: "queue.missed_handled", TargetType: "call",
			TargetID: callID, DepartmentID: q.DepartmentID, Details: map[string]any{"queue": q.Number, "how": how}})
	})
	if err != nil {
		routeutil.Internal(w, r, "mark handled", err)
		return
	}
	exts, err := h.queueTeam(r.Context(), q)
	if err == nil {
		live.PublishQueueMissedHandled(h.d.Bus, live.QueueMissed{CallID: callID, QueueID: idText(q.ID)}, idText(q.DepartmentID), exts)
	}
	kit.OK(w, r, map[string]string{"call_id": callID, "how": how})
}

// queueTeam are the extensions of a queue's agents and supervisors, in
// multi-company mode those of the queue's company (#766).
func (h *handlers) queueTeam(ctx context.Context, q queuestore.Queue) ([]string, error) {
	rows, err := h.d.Store.Query(ctx, `SELECT m.extension_id FROM (SELECT extension_id FROM queue_agents WHERE queue_id = ?
		UNION SELECT extension_id FROM queue_supervisors WHERE queue_id = ?) m
		WHERE `+access.ExtensionInCompanySQL("m.extension_id", "?")+` ORDER BY m.extension_id`, q.ID, q.ID, q.DepartmentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var exts []string
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		exts = append(exts, idText(id))
	}
	return exts, rows.Err()
}
