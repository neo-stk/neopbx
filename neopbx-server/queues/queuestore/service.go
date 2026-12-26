package queuestore

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
	"github.com/neodeskapp/neopbx/neopbx-server/schedules"
)

// EventQueueChanged is the bus event with a queue's live numbers. Its data:
// queue_id, waiting, longest_waiting_since (RFC 3339, "" when nobody
// waits) and agents_<state> for each agent state; its Payload is the
// queues.LiveSummary with each agent's state.
const EventQueueChanged events.Type = "queue_changed"

// Service ties the store to the engine's queue Manager: it loads the
// queues into the Manager after every change, writes what the engine
// changed (feature codes, automatic logouts) with an audit entry, and puts
// the live numbers on the event bus.
type Service struct {
	Store   *Store
	Manager *queues.Manager
	db      *store.DB
	bus     *events.Bus

	wake chan struct{}
	// pending are the engine's changes Run has not written yet, in
	// order; changed wakes Run for them. Nothing is dropped (#362).
	mu      sync.Mutex
	pending []queues.AgentChange
	changed chan struct{}
	notices chan queues.Notice
	mailer  atomic.Pointer[MailSender]
	// loads counts the readings, for tests.
	loads atomic.Int64
}

// NewService makes the store and the Manager. location answers
// the server's time zone for the counter resets, nil is UTC; bus may be nil.
func NewService(db *store.DB, bus *events.Bus, location func() *time.Location, announcer queues.Announcer) *Service {
	s := &Service{
		Store: New(db), db: db, bus: bus,
		wake:    make(chan struct{}, 1),
		changed: make(chan struct{}, 1),
		notices: make(chan queues.Notice, 1024),
	}
	s.Manager = queues.New(queues.Options{
		Announcer: announcer,
		Location:  location,
		Publish:   s.publish,
		Persist:   s.persist,
		Notify:    s.notify,
	})
	s.Store.OnChange(s.Reload)
	return s
}

// Follow reads the queues again after every change of core calling (an
// OnChange of calling.Store): a deleted extension takes its queue_agents
// rows and the destinations that pointed at it, and the running engine
// must not keep offering the old agent or send callers to the old
// destination (#361).
func (s *Service) Follow(c interface{ OnChange(func()) }) { c.OnChange(s.Reload) }

// Reload asks for the queues to be read again; Run does it.
func (s *Service) Reload() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Run loads the queues now and after every change, and writes the
// engine's changes, until ctx ends.
func (s *Service) Run(ctx context.Context) {
	s.Reload()
	var statuses, settings <-chan events.Event
	if s.bus != nil {
		sub := s.bus.SubscribeBuffered(forwarding.EventStatusChanged, 256)
		defer s.bus.Unsubscribe(sub)
		statuses = sub.Ch
		config := s.bus.Subscribe(events.TypeSettingsChanged)
		defer s.bus.Unsubscribe(config)
		settings = config.Ch
	}
	hours := time.NewTicker(hoursEvery)
	defer hours.Stop()
	s.followHours(ctx)
	digest := time.NewTicker(DigestEvery)
	defer digest.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-hours.C:
			s.followHours(ctx)
		case n := <-s.notices:
			s.mailNotice(ctx, n)
		case <-digest.C:
			s.sendDigests(ctx)
		case <-s.wake:
			s.load(ctx)
		case <-s.changed:
			s.mu.Lock()
			list := s.pending
			s.pending = nil
			s.mu.Unlock()
			for _, c := range list {
				s.write(ctx, c)
			}
		case ev, ok := <-statuses:
			if !ok {
				statuses = nil
				continue
			}
			s.followStatus(ctx, ev.Data)
		case ev, ok := <-settings:
			if !ok {
				settings = nil
				continue
			}
			// The time zone may have changed, and with it the next reset
			if ev.Data["what"] == events.SettingsConfig {
				s.Reload()
			}
		}
	}
}

// followStatus applies an extension's new status to its queue logins as
// the status's queues mode says (#321): by hand, by dial code, by its
// schedule or when it runs out, all the same.
func (s *Service) followStatus(ctx context.Context, data map[string]string) {
	ext, err := strconv.ParseInt(data["extension_id"], 10, 64)
	if err != nil {
		return
	}
	f, err := forwarding.GetForwarding(ctx, s.db, ext)
	if err != nil {
		return
	}
	mode := forwarding.QueuesKeep
	for _, p := range f.Profiles {
		if string(p.Status) == data["status"] {
			mode = p.Queues
		}
	}
	changed := false
	err = s.db.InTx(ctx, func(tx *store.Tx) error {
		in, out, err := s.Store.ApplyStatus(ctx, tx, ext, mode)
		if err != nil {
			return err
		}
		changed = len(in)+len(out) > 0
		actor := auditlog.Actor{Via: auditlog.ViaSystem}
		details := map[string]any{"extension_id": data["extension_id"], "reason": "status", "status": data["status"]}
		for _, list := range []struct {
			ids    []int64
			action string
		}{{in, "queue.agent_logged_in"}, {out, "queue.agent_logged_out"}} {
			for _, q := range list.ids {
				var dept int64
				if err := tx.QueryRow(ctx, `SELECT department_id FROM queues WHERE id = ?`, q).Scan(&dept); err != nil {
					return err
				}
				if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: list.action, TargetType: "queue",
					TargetID: strconv.FormatInt(q, 10), DepartmentID: dept, Details: details}); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		logging.Logf("queues", "WARN: could not follow a status change of extension %d: %v", ext, err)
		return
	}
	if changed {
		s.Reload()
	}
}

// hoursEvery is how often Run reads the queues' office hours; a variable
// for tests.
var hoursEvery = time.Minute

// followHours logs agents out of a queue whose office hours closed, and
// back in when they open (#308). A queue without a schedule is open.
func (s *Service) followHours(ctx context.Context) {
	rows, err := s.db.Query(ctx, `SELECT id, department_id, schedule_id, hours_closed FROM queues WHERE schedule_id <> '' OR hours_closed = 1`)
	if err != nil {
		logging.Logf("queues", "WARN: could not read the queues' office hours: %v", err)
		return
	}
	type queue struct {
		id, dept int64
		schedule string
		closed   bool
	}
	var list []queue
	for rows.Next() {
		var q queue
		var c int
		if err := rows.Scan(&q.id, &q.dept, &q.schedule, &c); err != nil {
			rows.Close()
			return
		}
		q.closed = c == 1
		list = append(list, q)
	}
	rows.Close()
	now := s.Store.now()
	changed := false
	for _, q := range list {
		closed := false
		if q.schedule != "" {
			sched, err := schedules.GetText(ctx, s.db, q.schedule)
			if err != nil {
				continue
			}
			closed = sched.HoursAt(now, schedules.Location(ctx, s.db, sched)) != engine.HoursOpen
		}
		if closed == q.closed {
			continue
		}
		err := s.db.InTx(ctx, func(tx *store.Tx) error {
			in, out, err := s.Store.ApplyHours(ctx, tx, q.id, closed)
			if err != nil {
				return err
			}
			changed = true
			actor := auditlog.Actor{Via: auditlog.ViaSystem}
			for _, list := range []struct {
				ids    []int64
				action string
			}{{in, "queue.agent_logged_in"}, {out, "queue.agent_logged_out"}} {
				for _, ext := range list.ids {
					if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: list.action, TargetType: "queue",
						TargetID: strconv.FormatInt(q.id, 10), DepartmentID: q.dept,
						Details: map[string]any{"extension_id": strconv.FormatInt(ext, 10), "reason": "office_hours"}}); err != nil {
						return err
					}
				}
			}
			return nil
		})
		if err != nil {
			logging.Logf("queues", "WARN: could not follow the office hours of queue %d: %v", q.id, err)
		}
	}
	if changed {
		s.Reload()
	}
}

// SetMailer sets what writes the mails to queue supervisors (#307); nil
// sends none.
func (s *Service) SetMailer(m *MailSender) { s.mailer.Store(m) }

// notify queues a notice of the engine for Run. It never blocks.
func (s *Service) notify(n queues.Notice) {
	select {
	case s.notices <- n:
	default:
		logging.Logf("queues", "WARN: dropped a supervisor notice of queue %s: too many at once", n.QueueID)
	}
}

// mailNotice mails a notice to the queue's supervisors if the queue mails
// them about it: at once, or into the next digest for a caller who waited
// past the SLA or hung up.
func (s *Service) mailNotice(ctx context.Context, n queues.Notice) {
	ms := s.mailer.Load()
	id, err := strconv.ParseInt(n.QueueID, 10, 64)
	if ms == nil || err != nil {
		return
	}
	err = s.db.InTx(ctx, func(tx *store.Tx) error {
		x, err := Get(ctx, tx, id)
		if err != nil || !slices.Contains(x.SupervisorMails, string(n.Kind)) {
			return nil
		}
		switch n.Kind {
		case queues.NoticeSLABreached, queues.NoticeAbandoned:
			_, err := tx.Exec(ctx, `INSERT INTO queue_mail_batch (queue_id, kind, caller, caller_name, wait_seconds, at)
				VALUES (?, ?, ?, ?, ?, ?)`, id, string(n.Kind), n.Caller, n.CallerName, int(n.Wait/time.Second), store.TimeValue(n.At))
			return err
		}
		m := mailOne{notice: &n}
		if n.ExtensionID != "" {
			var number, name string
			if err := tx.QueryRow(ctx, `SELECT number, name FROM extensions WHERE id = ?`, n.ExtensionID).Scan(&number, &name); err == nil {
				m.agent = strings.TrimSpace(name + " (" + number + ")")
			}
		}
		_, err = ms.send(ctx, tx, x, m)
		return err
	})
	if err != nil {
		logging.Logf("queues", "WARN: could not mail the supervisors of queue %d: %v", id, err)
		return
	}
	ms.Mail.Wake()
}

// sendDigests mails each queue's collected callers to its supervisors in
// one mail, and forgets them.
func (s *Service) sendDigests(ctx context.Context) {
	ms := s.mailer.Load()
	rows, err := s.db.Query(ctx, `SELECT id, queue_id, kind, caller, caller_name, wait_seconds, at FROM queue_mail_batch ORDER BY queue_id, at, id`)
	if err != nil {
		logging.Logf("queues", "WARN: could not read the queue mail digests: %v", err)
		return
	}
	byQueue := map[int64][]digestLine{}
	var order []int64
	var last int64
	for rows.Next() {
		var id, queue int64
		var kind string
		var wait int
		var at httpx.Time
		var l digestLine
		if err := rows.Scan(&id, &queue, &kind, &l.caller, &l.name, &wait, &at); err != nil {
			rows.Close()
			return
		}
		l.kind, l.wait, l.at = queues.NoticeKind(kind), time.Duration(wait)*time.Second, at.Time
		if _, ok := byQueue[queue]; !ok {
			order = append(order, queue)
		}
		byQueue[queue] = append(byQueue[queue], l)
		last = max(last, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		logging.Logf("queues", "WARN: could not read the queue mail digests: %v", err)
		return
	}
	if len(order) == 0 {
		return
	}
	sent := false
	err = s.db.InTx(ctx, func(tx *store.Tx) error {
		for _, queue := range order {
			x, err := Get(ctx, tx, queue)
			if errors.Is(err, ErrQueueNotFound) {
				continue
			}
			if err != nil {
				return err // the callers stay for the next round
			}
			ok, err := ms.send(ctx, tx, x, mailOne{lines: byQueue[queue]})
			if err != nil {
				return err
			}
			sent = sent || ok
		}
		_, err := tx.Exec(ctx, `DELETE FROM queue_mail_batch WHERE id <= ?`, last)
		return err
	})
	if err != nil {
		logging.Logf("queues", "WARN: could not mail the queue digests: %v", err)
		return
	}
	if sent {
		ms.Mail.Wake()
	}
}

func (s *Service) load(ctx context.Context) {
	s.loads.Add(1)
	snap, err := s.Store.Snapshot(ctx)
	if err != nil {
		logging.Logf("queues", "WARN: could not read the queues: %v", err)
		return
	}
	lctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := s.Manager.Load(lctx, snap); err != nil && err != queues.ErrNotRunning {
		logging.Logf("queues", "WARN: could not load the queues into the engine: %v", err)
	}
}

// persist queues a change of the engine for Run. It never blocks.
func (s *Service) persist(c queues.AgentChange) {
	s.mu.Lock()
	s.pending = append(s.pending, c)
	s.mu.Unlock()
	select {
	case s.changed <- struct{}{}:
	default:
	}
}

// write stores a change the engine made, with its audit entry.
func (s *Service) write(ctx context.Context, c queues.AgentChange) {
	if c.LoggedIn == nil {
		return
	}
	ext, err := strconv.ParseInt(c.ExtensionID, 10, 64)
	if err != nil {
		return
	}
	queueID, _ := strconv.ParseInt(c.QueueID, 10, 64)
	err = s.db.InTx(ctx, func(tx *store.Tx) error {
		// The person on the line acted (a code or a call flow's step); the
		// entry names their extension, the call and the flow
		actor := auditlog.Actor{Via: auditlog.ViaSystem}
		var number, name string
		var account sql.NullInt64
		if err := tx.QueryRow(ctx, `SELECT number, name, account_id FROM extensions WHERE id = ?`, ext).Scan(&number, &name, &account); err == nil {
			actor.ID, actor.Name = account.Int64, strings.TrimSpace(number+" "+name)
		}
		details := map[string]any{"extension_id": c.ExtensionID, "reason": c.Reason}
		if c.CallID != "" {
			details["call_id"] = c.CallID
		}
		if c.FlowID != "" {
			details["call_flow_id"] = c.FlowID
		}
		changed, err := s.Store.SetLoginAt(ctx, tx, queueID, ext, *c.LoggedIn, c.At)
		if err != nil {
			return err
		}
		for _, q := range changed {
			var dept int64
			if err := tx.QueryRow(ctx, `SELECT department_id FROM queues WHERE id = ?`, q).Scan(&dept); err != nil {
				return err
			}
			e := auditlog.Entry{TargetType: "queue", TargetID: strconv.FormatInt(q, 10), DepartmentID: dept, Details: details}
			if *c.LoggedIn {
				e.Action = "queue.agent_logged_in"
			} else {
				e.Action = "queue.agent_logged_out"
			}
			if err := auditlog.Write(ctx, tx, actor, e); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		logging.Logf("queues", "WARN: could not save an agent change: %v", err)
	}
	// Read the tables again so the engine's own change counts as stored.
	s.Reload()
}

func (s *Service) publish(l queues.LiveSummary) {
	if s.bus == nil {
		return
	}
	s.bus.Publish(ChangedEvent(l))
}

// ChangedEvent is the bus event queue_changed of a queue's live numbers.
func ChangedEvent(l queues.LiveSummary) events.Event {
	data := map[string]string{
		"queue_id":              l.QueueID,
		"waiting":               strconv.Itoa(l.Waiting),
		"longest_waiting_since": "",
	}
	if !l.LongestSince.IsZero() {
		data["longest_waiting_since"] = httpx.Time{Time: l.LongestSince}.String()
	}
	for st, n := range l.Agents {
		data["agents_"+string(st)] = strconv.Itoa(n)
	}
	return events.Event{Type: EventQueueChanged, Data: data, Payload: l}
}
