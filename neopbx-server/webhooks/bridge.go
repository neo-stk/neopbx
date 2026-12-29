package webhooks

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/fax"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
	"github.com/neodeskapp/neopbx/neopbx-server/queues/queuestore"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
)

// auditCursorKey is the server_config key of the last audit entry the
// feed handed out.
const auditCursorKey = "webhooks.audit_cursor"

// BridgeOptions tune Bridge; the zero value is the server's.
type BridgeOptions struct {
	// RecordDelay is how long Bridge waits after a call ended before it
	// reads the journal's record, and between tries (default 1 s; the
	// journal writes within 250 ms).
	RecordDelay time.Duration
	// AuditEvery is how often the audit log is read (default 2 s).
	AuditEvery time.Duration
}

// Bridge turns what the server publishes into events until ctx ends: the
// live state of the event bus, the journal's record of each call that
// ended, the queues' numbers and the entries of the audit log.
func (s *Service) Bridge(ctx context.Context, bus *events.Bus, o BridgeOptions) {
	if s == nil || bus == nil {
		return
	}
	if o.RecordDelay <= 0 {
		o.RecordDelay = time.Second
	}
	if o.AuditEvery <= 0 {
		o.AuditEvery = 2 * time.Second
	}
	liveSub := bus.SubscribeBuffered(live.BusType, 4096)
	defer bus.Unsubscribe(liveSub)
	queueSub := bus.SubscribeBuffered(queuestore.EventQueueChanged, 256)
	defer bus.Unsubscribe(queueSub)
	faxSub := bus.SubscribeBuffered(fax.BusType, 1024)
	defer bus.Unsubscribe(faxSub)
	recordingSub := bus.SubscribeBuffered(recording.EventReady, 1024)
	defer bus.Unsubscribe(recordingSub)
	records := make(chan recordWanted, 1024)
	go s.followRecords(ctx, records, o.RecordDelay)
	tick := time.NewTicker(o.AuditEvery)
	defer tick.Stop()
	s.FollowAudit(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-liveSub.Ch:
			if !ok {
				return
			}
			if m, ok := ev.Payload.(*live.Message); ok {
				s.fromLive(ctx, m, records)
			}
		case ev, ok := <-queueSub.Ch:
			if !ok {
				return
			}
			// A change of only the queue's chats leaves the call numbers
			// as they were: no queue.changed event (#523).
			if l, ok := ev.Payload.(queues.LiveSummary); ok && l.ChatsOnly {
				continue
			}
			s.fromQueue(ctx, ev.Data)
		case ev, ok := <-faxSub.Ch:
			if !ok {
				return
			}
			if e, ok := ev.Payload.(fax.Event); ok {
				s.Emit(ctx, e.Type, strconv.FormatInt(e.Fax.DepartmentID, 10), e.Fax)
			}
		case ev, ok := <-recordingSub.Ch:
			if !ok {
				return
			}
			s.fromRecording(ctx, ev.Data["recording_id"])
		case <-tick.C:
			s.FollowAudit(ctx)
		}
	}
}

// fromRecording emits recording.ready for a recording whose file is ready,
// in the department the recording belongs to.
func (s *Service) fromRecording(ctx context.Context, id string) {
	if !s.wants(ctx, TypeRecordingReady) {
		return
	}
	row, err := recording.Get(ctx, s.o.DB, id)
	if errors.Is(err, recording.ErrRecordingNotFound) {
		// deleted meanwhile
		return
	}
	help := false
	if err == nil {
		help, err = calling.HelpLineCall(ctx, s.o.DB, row.CallID, row.From.Number, row.To.Number)
	}
	if err != nil {
		if ctx.Err() == nil {
			logging.Logf("webhooks", "ERROR: read recording %s: %v", id, err)
		}
		return
	}
	e := RecordingReady{RecordingID: row.ID, CallID: row.CallID, ConferenceRoomID: row.ConferenceRoomID, Direction: row.Direction,
		HelpLine: help, From: row.From, To: row.To, Reason: row.Reason, StartedAt: row.StartedAt, EndedAt: row.EndedAt,
		DurationMS: row.DurationMS}
	if help {
		for _, p := range []*recording.CallParty{&e.From, &e.To} {
			if p.ExtensionID == "" {
				p.Number, p.Name = "", ""
			}
		}
	}
	s.Emit(ctx, TypeRecordingReady, row.DepartmentID, e)
}

// recordWanted is a call whose journal record is read at due.
type recordWanted struct {
	callID, department string
	due                time.Time
	tries              int
}

// fromLive emits a live message as the event of the same type.
func (s *Service) fromLive(ctx context.Context, m *live.Message, records chan<- recordWanted) {
	switch {
	case m.Call != nil:
		s.Emit(ctx, m.Type, m.Call.DepartmentID, m.Call)
		if m.Type == live.TypeCallEnded && s.wants(ctx, TypeCallRecord) {
			select {
			case records <- recordWanted{callID: m.Call.ID, department: m.Call.DepartmentID}:
			default:
				logging.Logf("webhooks", "WARN: too many call records wait; call %s gets no %s event", m.Call.ID, TypeCallRecord)
			}
		}
	case m.Device != nil:
		s.Emit(ctx, m.Type, m.Device.DepartmentID, m.Device)
	case m.Trunk != nil && m.Type == live.TypeTrunk:
		// trunk.calls is for the console's lists; a hook hears of a
		// trunk when its state changes
		s.Emit(ctx, m.Type, "", m.Trunk)
	case m.Extension != nil:
		s.Emit(ctx, m.Type, m.Extension.DepartmentID, m.Extension)
	case m.Link != nil:
		s.Emit(ctx, m.Type, "", m.Link)
	}
}

// maxRecordsWaiting is how many calls followRecords waits for at once; more
// stay in its channel.
const maxRecordsWaiting = 4096

// followRecords reads the journal's record of each call that ended, once
// the journal wrote it, and emits it. Each call waits its own delay, so many
// that end together do not wait for one another.
func (s *Service) followRecords(ctx context.Context, in <-chan recordWanted, delay time.Duration) {
	var waiting []recordWanted // the next one due first
	for {
		var due <-chan time.Time
		if len(waiting) > 0 {
			due = time.After(time.Until(waiting[0].due))
		}
		next := in
		if len(waiting) >= maxRecordsWaiting {
			next = nil
		}
		select {
		case <-ctx.Done():
			return
		case r := <-next:
			r.due = time.Now().Add(delay)
			waiting = append(waiting, r)
		case <-due:
			r := waiting[0]
			waiting = waiting[1:]
			if r.tries++; !s.emitRecord(ctx, r) {
				r.due = time.Now().Add(delay)
				waiting = append(waiting, r)
			}
		}
	}
}

// recordTries is how often the journal is asked for a call's record.
const recordTries = 10

// emitRecord emits a call's record and reports whether the call is done
// with: its record was there, or this was the last try.
func (s *Service) emitRecord(ctx context.Context, r recordWanted) bool {
	c, found, err := calling.GetCall(ctx, s.o.DB, r.callID)
	switch {
	case ctx.Err() != nil:
		return true
	case err == nil && found && c.EndedAt != nil:
		s.Emit(ctx, TypeCallRecord, c.DepartmentID, c)
		return true
	case r.tries < recordTries:
		return false
	case err != nil:
		logging.Logf("webhooks", "ERROR: read call %s: %v", r.callID, err)
	default:
		logging.Logf("webhooks", "WARN: the journal has no ended record of call %s; no %s event", r.callID, TypeCallRecord)
	}
	return true
}

// fromQueue emits a queue's live numbers.
func (s *Service) fromQueue(ctx context.Context, data map[string]string) {
	if !s.wants(ctx, TypeQueueChanged) {
		return
	}
	q := QueueState{QueueID: data["queue_id"], Agents: map[string]int{}}
	q.Waiting, _ = strconv.Atoi(data["waiting"])
	if v := data["longest_waiting_since"]; v != "" {
		if t, err := httpx.ParseTime(v); err == nil {
			at := httpx.TimeOf(t)
			q.LongestWaitingSince = &at
		}
	}
	for k, v := range data {
		if state, ok := strings.CutPrefix(k, "agents_"); ok {
			q.Agents[state], _ = strconv.Atoi(v)
		}
	}
	if id, ok := ParseID(q.QueueID); ok {
		var dept int64
		if err := s.o.DB.QueryRow(ctx, `SELECT department_id FROM queues WHERE id = ?`, id).Scan(&dept); err == nil {
			q.DepartmentID = strconv.FormatInt(dept, 10)
		}
	}
	s.Emit(ctx, TypeQueueChanged, q.DepartmentID, q)
}

// AuditType is the event type of an audit action besides audit.entry, ""
// for none.
func AuditType(action string) string {
	switch action {
	case "account.created", "account.created_at_sign_in", "account.created_by_directory_sync":
		return TypeAccountCreated
	case "account.deleted":
		return TypeAccountDeleted
	case "account.disabled":
		return TypeAccountDisabled
	case "account.enabled":
		return TypeAccountEnabled
	case "auth.signed_in":
		return TypeSignInSucceeded
	case "auth.sign_in_failed", "auth.provider_sign_in_failed":
		return TypeSignInFailed
	case "token.created", "token.created_locally":
		return TypeTokenCreated
	case "token.revoked", "token.revoked_locally":
		return TypeTokenRevoked
	case "voicemail.message_received":
		return TypeVoicemailReceived
	}
	if strings.HasPrefix(action, "account.") {
		return TypeAccountUpdated
	}
	return ""
}

// The audit actions auditEvent turns into events of their own.
const (
	// auditReportSent is a scheduled report's run, whatever its status
	// (reports.Scheduler.Send).
	auditReportSent = "report_schedule.sent"
	// auditMonitorStarted is a listen-in that started
	// (supervisor.Service).
	auditMonitorStarted = "call.monitor_started"
	// reportRunSent is the status of a run whose mails were queued
	// (reports.RunSent).
	reportRunSent = "sent"
)

// auditEvent is the event with a payload of its own an audit entry makes,
// "" for none: report.sent for a report's run that was sent (not one that
// failed or was skipped), supervision.started for a listen-in, whisper or
// barge that started.
func (s *Service) auditEvent(ctx context.Context, r auditlog.Row) (string, any) {
	switch r.Action {
	case auditReportSent:
		if text(r.Details["status"]) != reportRunSent {
			return "", nil
		}
		return TypeReportSent, ReportSent{ScheduleID: r.TargetID, Name: text(r.Details["name"]), ReportID: text(r.Details["report_id"]),
			Format: text(r.Details["format"]), Kind: text(r.Details["kind"]), RunID: text(r.Details["run_id"]),
			PeriodFrom: detailTime(r.Details["period_from"]), PeriodTo: detailTime(r.Details["period_to"]),
			RowCount: number(r.Details["rows"]), RecipientCount: number(r.Details["recipients"]), SentAt: r.At}
	case auditMonitorStarted:
		if !s.wants(ctx, TypeSupervisionStarted) {
			return "", nil
		}
		started := detailTime(r.Details["at"])
		if started.IsZero() {
			started = r.At
		}
		sup := SupervisionAccount{SupervisionParty: s.extensionParty(ctx, text(r.Details["supervisor_extension_id"]))}
		if r.ActorID != nil {
			sup.AccountID, sup.Username = *r.ActorID, r.ActorName
		}
		return TypeSupervisionStarted, SupervisionStarted{CallID: text(r.Details["monitor_call_id"]), Mode: text(r.Details["mode"]),
			Supervisor: sup, TargetCallID: r.TargetID, Party: s.extensionParty(ctx, text(r.Details["extension_id"])),
			Source: text(r.Details["source"]), StartedAt: started}
	}
	return "", nil
}

// extensionParty names an extension by its id: its number and name now,
// only the id when it is gone.
func (s *Service) extensionParty(ctx context.Context, id string) SupervisionParty {
	p := SupervisionParty{ExtensionID: id}
	if n, ok := ParseID(id); ok {
		_ = s.o.DB.QueryRow(ctx, `SELECT number, name FROM extensions WHERE id = ?`, n).Scan(&p.Number, &p.Name)
	}
	return p
}

// text is a detail of an audit entry as text.
func text(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return ""
}

// number is a detail of an audit entry as a whole number.
func number(v any) int {
	f, _ := v.(float64)
	return int(f)
}

// detailTime is a time an audit entry's details hold, zero for none.
func detailTime(v any) httpx.Time {
	t, err := httpx.ParseTime(text(v))
	if err != nil {
		return httpx.Time{}
	}
	return httpx.TimeOf(t)
}

// FollowAudit hands out the audit entries written since the last call:
// each as audit.entry, and the account and security ones also as their
// own type. The first call starts at the newest entry, so the history is
// not sent.
//
// On PostgreSQL an entry's id comes from a sequence when it is written,
// not when its transaction commits, so an entry can become visible after
// one with a higher id was already handed out (#532). The feed keeps the
// ids it passed by without seeing them (gaps) and reads them again on
// every call until the entry shows up, or until every transaction that
// was open when the gap was found has ended without it (a rollback). A
// gap's entry is handed out once, late; nothing is handed out twice
// unless the server stops between handing out a batch and saving the
// cursor. SQLite has one writer at a time, so it has no such gaps.
func (s *Service) FollowAudit(ctx context.Context) {
	if s == nil || s.o.DB == nil {
		return
	}
	db := s.o.DB
	raw, found, err := db.GetConfig(ctx, auditCursorKey)
	if err != nil {
		return
	}
	if !found {
		var max sql.NullInt64
		if err := db.QueryRow(ctx, `SELECT MAX(id) FROM audit_log`).Scan(&max); err != nil {
			return
		}
		_ = db.SetConfig(ctx, auditCursorKey, auditCursor{After: max.Int64}.text())
		return
	}
	c := readAuditCursor(raw)
	fail := func(err error) {
		// a stop of the server is no error
		if ctx.Err() == nil {
			logging.Logf("webhooks", "ERROR: read the audit log: %v", err)
		}
	}
	if len(c.Gaps) > 0 {
		// The oldest open transaction is read before the gaps, so a gap
		// whose writer had ended by then is either read now or never.
		oldest, err := oldestOpenTransaction(ctx, db)
		if err != nil {
			fail(err)
			return
		}
		ids := make([]int64, len(c.Gaps))
		for i, g := range c.Gaps {
			ids[i] = g.ID
		}
		rows, err := auditByID(ctx, db, ids)
		if err != nil {
			fail(err)
			return
		}
		got := map[int64]bool{}
		for _, r := range rows {
			s.emitAudit(ctx, r)
			got[mustAuditID(r)] = true
		}
		var open []auditGap
		for _, g := range c.Gaps {
			if !got[g.ID] && !oldest.IsZero() && !oldest.After(g.Found) {
				open = append(open, g)
			}
		}
		if len(open) != len(c.Gaps) {
			c.Gaps = open
			if err := db.SetConfig(ctx, auditCursorKey, c.text()); err != nil {
				return
			}
		}
	}
	for range 10 {
		rows, err := auditAfter(ctx, db, c.After, 200)
		if err != nil {
			fail(err)
			return
		}
		if len(rows) == 0 {
			return
		}
		var gaps []int64
		next := c.After + 1
		for _, r := range rows {
			id := mustAuditID(r)
			for g := max(next, id-maxAuditGaps); g < id; g++ {
				gaps = append(gaps, g)
			}
			next = id + 1
			s.emitAudit(ctx, r)
		}
		c.After = next - 1
		if len(gaps) > 0 && db.IsPostgres() {
			// Found after the read that passed the gaps by, so a
			// transaction that wrote one began before it.
			var now time.Time
			if err := db.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now); err != nil {
				fail(err)
				return
			}
			for _, g := range gaps {
				c.Gaps = append(c.Gaps, auditGap{ID: g, Found: now})
			}
			if n := len(c.Gaps) - maxAuditGaps; n > 0 {
				logging.Logf("webhooks", "WARN: the audit feed stops waiting for %d entries it passed by", n)
				c.Gaps = c.Gaps[n:]
			}
		}
		if err := db.SetConfig(ctx, auditCursorKey, c.text()); err != nil {
			return
		}
		if len(rows) < 200 {
			return
		}
	}
}

// maxAuditGaps is how many passed-by ids the audit feed waits for at most;
// beyond it the oldest go.
const maxAuditGaps = 1000

// auditCursor is where the audit feed is: every entry up to After was
// handed out, except the Gaps it waits for.
type auditCursor struct {
	After int64      `json:"after"`
	Gaps  []auditGap `json:"gaps,omitempty"`
}

// auditGap is an id the feed passed by without its entry, and when (the
// database's clock) it found it missing.
type auditGap struct {
	ID    int64     `json:"id"`
	Found time.Time `json:"found"`
}

// readAuditCursor reads the saved cursor; a plain number is a cursor
// without gaps.
func readAuditCursor(raw string) auditCursor {
	var c auditCursor
	if json.Unmarshal([]byte(raw), &c) != nil {
		c = auditCursor{}
		c.After, _ = strconv.ParseInt(raw, 10, 64)
	}
	return c
}

func (c auditCursor) text() string {
	b, _ := json.Marshal(c)
	return string(b)
}

// oldestOpenTransaction is when the oldest transaction of another
// connection to the database began, zero when none is open (always on
// SQLite).
func oldestOpenTransaction(ctx context.Context, db *store.DB) (time.Time, error) {
	if !db.IsPostgres() {
		return time.Time{}, nil
	}
	var t sql.NullTime
	err := db.QueryRow(ctx, `SELECT MIN(xact_start) FROM pg_stat_activity WHERE datname = current_database()
		AND backend_type = 'client backend' AND pid <> pg_backend_pid()`).Scan(&t)
	return t.Time, err
}

// emitAudit hands out one audit entry.
func (s *Service) emitAudit(ctx context.Context, r auditlog.Row) {
	dept := ""
	if r.DepartmentID != nil {
		dept = *r.DepartmentID
	}
	s.Emit(ctx, TypeAuditEntry, dept, r)
	if t := AuditType(r.Action); t != "" {
		s.Emit(ctx, t, dept, r)
	}
	if t, data := s.auditEvent(ctx, r); t != "" {
		s.Emit(ctx, t, dept, data)
	}
}

func mustAuditID(r auditlog.Row) int64 {
	id, _ := strconv.ParseInt(r.ID, 10, 64)
	return id
}

// auditAfter reads the entries after an id, oldest first.
func auditAfter(ctx context.Context, q store.Querier, after int64, limit int) ([]auditlog.Row, error) {
	return auditRows(ctx, q, `WHERE id > ? ORDER BY id LIMIT ?`, after, limit)
}

// auditByID reads the entries with the ids there are of these, oldest first.
func auditByID(ctx context.Context, q store.Querier, ids []int64) ([]auditlog.Row, error) {
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	return auditRows(ctx, q, `WHERE id IN (?`+strings.Repeat(", ?", len(ids)-1)+`) ORDER BY id`, args...)
}

func auditRows(ctx context.Context, q store.Querier, where string, args ...any) ([]auditlog.Row, error) {
	rows, err := q.Query(ctx, `SELECT id, at, actor_id, actor_name, impersonator_id, impersonator_name, via, ip, action,
		target_type, target_id, department_id, details FROM audit_log `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []auditlog.Row
	for rows.Next() {
		var r auditlog.Row
		var id int64
		var actor, imp, dept *int64
		var details string
		if err := rows.Scan(&id, &r.At, &actor, &r.ActorName, &imp, &r.ImpersonatorName, &r.Via, &r.IP, &r.Action,
			&r.TargetType, &r.TargetID, &dept, &details); err != nil {
			return nil, err
		}
		r.ID = strconv.FormatInt(id, 10)
		r.ActorID, r.ImpersonatorID, r.DepartmentID = idText(actor), idText(imp), idText(dept)
		r.Details = map[string]any{}
		_ = json.Unmarshal([]byte(details), &r.Details)
		out = append(out, r)
	}
	return out, rows.Err()
}

func idText(id *int64) *string {
	if id == nil {
		return nil
	}
	s := fmt.Sprint(*id)
	return &s
}
