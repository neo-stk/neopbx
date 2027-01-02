package main

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/calling"
	"github.com/neo-stk/neopbx/neopbx-server/console/auditlog"
	"github.com/neo-stk/neopbx/neopbx-server/console/store"
	"github.com/neo-stk/neopbx/neopbx-server/queues"
	"github.com/neo-stk/neopbx/neopbx-server/queues/queuestore"
)

// seedQueues gives Fernhill IT three call queues: the support line with
// most settings in use, sales by skills, and billing, where Ben Schulz
// (e2e_user) is an agent too, so his own page lists two queues. The DID
// +49 30 23125006 leads to the support queue, which sends callers who
// wait too long to the reception.
func seedQueues(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	qs := queuestore.New(nil)
	qs.SetClock(func() time.Time { return s.now })
	ext := func(n string) int64 { return s.extensions[n] }
	agent := func(n string, skill int, in bool) queuestore.Agent {
		return queuestore.Agent{ExtensionID: ext(n), Skill: skill, LoggedIn: in}
	}
	support := queuestore.Defaults()
	support.Number, support.Name, support.DepartmentID = "700", "Support line", s.departments["Fernhill IT"]
	support.Strategy, support.RingSeconds, support.WrapUpSeconds, support.SLASeconds = string(queues.RoundRobin), 20, 15, 30
	support.MaxWaitSeconds, support.MaxCallers, support.Priority = 600, 20, 5
	support.PositionIntervalSeconds, support.AnnounceWait = 60, true
	support.ComfortPrompts, support.ComfortIntervalSeconds = []string{"queue.still_busy", "queue.thanks_for_waiting"}, 45
	support.Callback, support.CallbackAfterSeconds, support.CallbackKey = string(queues.CallbackOffer), 120, "2"
	support.PriorityCallers = []string{"+4930231255*"}
	support.TimeoutDestination = &calling.Destination{Kind: calling.KindExtension, ID: fmt.Sprint(ext("202"))}
	support.Agents = []queuestore.Agent{agent("202", 1, true), agent("203", 1, true), agent("200", 2, true), agent("201", 2, false)}

	sales := queuestore.Defaults()
	sales.Number, sales.Name, sales.DepartmentID = "710", "Sales", s.departments["Sales"]
	sales.Strategy, sales.Escalation, sales.EscalationSeconds = string(queues.SkillsRingAll), string(queues.EscalateTime), 30
	sales.SLASeconds, sales.StatsReset = 20, string(queues.ResetWeekly)
	sales.Agents = []queuestore.Agent{agent("300", 1, true), agent("301", 2, true), agent("400", 3, false)}

	billing := queuestore.Defaults()
	billing.Number, billing.Name, billing.DepartmentID = "720", "Billing questions", s.departments["Accounting"]
	billing.Strategy, billing.WrapUpSeconds = string(queues.Hunt), 30
	billing.Agents = []queuestore.Agent{agent("500", 1, true), agent("301", 1, false)}

	ids := map[string]int64{}
	for _, q := range []queuestore.Queue{support, sales, billing} {
		id, err := qs.Create(ctx, tx, q)
		if err != nil {
			return "", fmt.Errorf("queue %s: %w", q.Number, err)
		}
		ids[q.Number] = id
	}
	if _, err := tx.Exec(ctx, `UPDATE dids SET destination_kind = ?, destination_id = ? WHERE number = ?`,
		queues.Kind, strconv.FormatInt(ids["700"], 10), "+493023125006"); err != nil {
		return "", err
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.queues_seeded", TargetType: "queue",
		Details: map[string]any{"queues": len(ids)}}); err != nil {
		return "", err
	}
	return fmt.Sprintf("%d queues with agents; +493023125006 leads to the support line", len(ids)), nil
}
