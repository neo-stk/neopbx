package calling

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/housekeeping"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// Journal is the engine's call journal in the store. Save never waits
// for the database: it keeps the newest version of each call and a writer
// stores them in batches (Run). A call saved several times between two
// batches is written once.
//
// The queue holds at most MaxPending calls. While it is full, the first
// version of a call that is not queued yet is dropped and counted
// (Dropped); calls already queued still get their newer versions, and an
// emergency call is always taken. A batch the database refuses is split
// until the record it refuses stands alone; a record that fails alone in
// three flushes, the first of them while other records went in, is
// skipped and counted (Refused), so one bad record never keeps the calls
// after it out of the journal. When no record goes in at all, the
// database is at fault and every record waits. While records wait, Run
// tries again less often, up to every maxRetryWait, and at once when a
// new record comes in.
type Journal struct {
	db *store.DB
	// write stores one record; tests replace it.
	write func(ctx context.Context, tx *store.Tx, r engine.CallRecord) error

	// flushing holds one Flush at a time.
	flushing chan struct{}

	mu      sync.Mutex
	pending map[string]queued
	// order holds the id of every pending call once, oldest first.
	order      []string
	version    int64
	wake       chan struct{}
	maxPending int
	// tick is how often Run writes the queue; tests shorten it.
	tick time.Duration
	full bool

	dropped atomic.Int64
	refused atomic.Int64
	// since is when this journal was made: every call it writes started
	// later, every open record that started earlier was left by a server
	// that stopped (CloseInterrupted).
	since time.Time
}

var _ engine.Journal = (*Journal)(nil)

// queued is a record waiting to be written, with the version Save gave
// it, so a write does not drop a newer version that came in meanwhile.
type queued struct {
	rec     engine.CallRecord
	version int64
	// failures counts the flushes in which this version failed alone
	// while the database answered.
	failures int
}

// MaxPending is how many calls the journal's queue holds.
const MaxPending = 20000

// maxRetryWait is the longest Run waits before it tries the records the
// database did not take again, unless a new record comes in.
const maxRetryWait = time.Minute

// refuseAfter is how many flushes a record may fail alone before it is
// skipped.
const refuseAfter = 3

// NewJournal returns the journal of the store.
func NewJournal(db *store.DB) *Journal {
	return &Journal{db: db, write: writeCall, flushing: make(chan struct{}, 1), pending: map[string]queued{}, wake: make(chan struct{}, 1), maxPending: MaxPending,
		tick: 250 * time.Millisecond, since: time.Now()}
}

// Dropped is how many call versions were dropped because the queue was
// full.
func (j *Journal) Dropped() int64 { return j.dropped.Load() }

// Pending is how many calls wait in the queue to be written.
func (j *Journal) Pending() int {
	j.mu.Lock()
	defer j.mu.Unlock()
	return len(j.order)
}

// Refused is how many call versions were skipped because the database
// refused them.
func (j *Journal) Refused() int64 { return j.refused.Load() }

// Save queues the call's current record.
func (j *Journal) Save(_ context.Context, rec engine.CallRecord) error {
	j.mu.Lock()
	if _, ok := j.pending[rec.ID]; !ok {
		if len(j.order) >= j.maxPending && !rec.Emergency {
			first := !j.full
			j.full = true
			j.mu.Unlock()
			n := j.dropped.Add(1)
			if first {
				logging.Logf("calling", "WARN: %d call records wait for the database; records of new calls are dropped until it catches up (%d dropped so far)", j.maxPending, n)
			}
			return nil
		}
		j.order = append(j.order, rec.ID)
	}
	j.version++
	j.pending[rec.ID] = queued{rec: rec, version: j.version}
	j.mu.Unlock()
	select {
	case j.wake <- struct{}{}:
	default:
	}
	return nil
}

// batchSize is how many calls one transaction writes.
const batchSize = 200

// Run writes queued records until ctx ends, then writes what is left.
func (j *Journal) Run(ctx context.Context) {
	if n, err := CloseInterrupted(ctx, j.db, j.since); err != nil && ctx.Err() == nil {
		logging.Logf("calling", "WARN: could not end the call records a stopped server left open: %v", err)
	} else if n > 0 {
		logging.Logf("calling", "ended %d call records a stopped server left open", n)
	}
	tick := time.NewTicker(j.tick)
	defer tick.Stop()
	// After a flush that left records behind, the ticks wait twice as
	// long each time, so a record the database keeps refusing on a quiet
	// server does not fill the log (#327). A new record flushes at once:
	// it may go in, and the refused one is then counted
	var wait time.Duration
	var retryAt time.Time
	for {
		select {
		case <-ctx.Done():
			flush, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			_ = j.Flush(flush)
			cancel()
			return
		case <-j.wake:
		case now := <-tick.C:
			if now.Before(retryAt) {
				continue
			}
		}
		err := j.Flush(ctx)
		if err == nil || ctx.Err() != nil {
			wait, retryAt = 0, time.Time{}
			continue
		}
		wait = min(max(2*wait, j.tick), maxRetryWait)
		retryAt = time.Now().Add(wait)
		logging.Logf("calling", "WARN: call records not written yet, trying again in %s: %v", wait, err)
	}
}

// Flush writes every queued record now. It returns the database's error
// when the database fails; records it refuses one by one are skipped.
func (j *Journal) Flush(ctx context.Context) error {
	select {
	case j.flushing <- struct{}{}:
		defer func() { <-j.flushing }()
	case <-ctx.Done():
		return ctx.Err()
	}
	for {
		j.mu.Lock()
		n := min(len(j.order), batchSize)
		batch := make([]queued, 0, n)
		for _, id := range j.order[:n] {
			batch = append(batch, j.pending[id])
		}
		j.mu.Unlock()
		if n == 0 {
			return nil
		}
		written, failed, err := j.writeBatch(ctx, batch)
		j.mu.Lock()
		done := map[string]bool{}
		for _, q := range written {
			done[q.rec.ID] = true
		}
		retry := 0
		for _, q := range failed {
			cur, ok := j.pending[q.rec.ID]
			if !ok || cur.version != q.version {
				continue
			}
			retry++
			if len(written) == 0 && cur.failures == 0 {
				// A record is to blame once it failed while others went
				// in; when nothing goes in, the database refuses writes
				// (a full disk) and every record waits.
				continue
			}
			cur.failures++
			if cur.failures >= refuseAfter {
				done[q.rec.ID] = true
				retry--
				j.refused.Add(1)
				logging.Logf("calling", "ERROR: the database refused the record of call %s %d times; it is skipped", q.rec.ID, cur.failures)
			} else {
				j.pending[q.rec.ID] = cur
			}
		}
		kept := make([]string, 0, n)
		for _, q := range batch {
			// A newer version that came in meanwhile stays queued.
			if cur := j.pending[q.rec.ID]; done[q.rec.ID] && cur.version == q.version {
				delete(j.pending, q.rec.ID)
			} else {
				kept = append(kept, q.rec.ID)
			}
		}
		j.order = append(kept, j.order[n:]...)
		if len(j.order) < j.maxPending/2 {
			j.full = false
		}
		j.mu.Unlock()
		if err != nil {
			return err
		}
		if retry > 0 {
			// Records that failed alone wait for the next flush.
			return fmt.Errorf("%d call records refused by the database, tried again later", retry)
		}
	}
}

// writeBatch writes a batch in one transaction. When the database refuses
// it, the batch is split in halves until each refused record stands
// alone: written lists what went in, failed the records the database
// refused alone while it answered other queries. err is set when the
// database itself fails.
func (j *Journal) writeBatch(ctx context.Context, batch []queued) (written, failed []queued, err error) {
	err = j.db.InTx(ctx, func(tx *store.Tx) error {
		for _, q := range batch {
			late, err := endsLate(ctx, tx, q.rec)
			if err == nil {
				err = j.write(ctx, tx, q.rec)
			}
			if err == nil && late {
				_, err = tx.Exec(ctx, `UPDATE calls SET end_noted_at = ? WHERE id = ?`, store.TimeValue(time.Now()), q.rec.ID)
			}
			if err != nil {
				return fmt.Errorf("call %s: %w", q.rec.ID, err)
			}
		}
		return nil
	})
	if err == nil {
		return slices.Clone(batch), nil, nil
	}
	if ctx.Err() != nil {
		return nil, nil, err
	}
	if len(batch) == 1 {
		// A database that answers a plain query refused the record itself.
		var one int
		if perr := j.db.QueryRow(ctx, `SELECT 1`).Scan(&one); perr != nil {
			return nil, nil, err
		}
		logging.Logf("calling", "WARN: the database refused a call record: %v", err)
		return nil, slices.Clone(batch), nil
	}
	half := len(batch) / 2
	w1, f1, err := j.writeBatch(ctx, batch[:half])
	if err != nil {
		return w1, f1, err
	}
	w2, f2, err := j.writeBatch(ctx, batch[half:])
	// New slices: w1 may share batch's array, and appending to it would
	// overwrite the second half.
	return slices.Concat(w1, w2), slices.Concat(f1, f2), err
}

// lateEnd is after how long the end of a call counts as noted late. It is
// shorter than the time an hourly report waits after its hour
// (reports.Scheduler).
const lateEnd = 20 * time.Second

// endsLate reports whether a record is the first to end its call, long after
// the call ended.
func endsLate(ctx context.Context, tx *store.Tx, r engine.CallRecord) (bool, error) {
	if r.EndedAt.IsZero() || time.Since(r.EndedAt) < lateEnd {
		return false, nil
	}
	var ended int
	err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM calls WHERE id = ? AND ended_at IS NOT NULL`, r.ID).Scan(&ended)
	return ended == 0, err
}

func timeOrNil(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return store.TimeValue(t)
}

func deptID(s string) int64 {
	id, _ := parseID(s)
	return id
}

// writeCall replaces a call's rows with the record.
func writeCall(ctx context.Context, tx *store.Tx, r engine.CallRecord) error {
	if r.Continued {
		// The engine took the call over before the database said what it did so
		// far: replacing its rows would lose that (#2942)
		all, err := readHistories(ctx, tx, `SELECT id FROM calls WHERE id = ?`, r.ID)
		if err != nil {
			return err
		}
		r.Legs, r.Segments = all[r.ID].With(r.Legs, r.Segments)
	}
	if !r.HelpLine && dialsHelpLine(ctx, tx, r) {
		r.HelpLine = true
	}
	if r.HelpLine {
		// The engine keeps a help line's number out of the record; the
		// store makes sure of it (decision P86).
		r = withoutHelpLineNumber(r)
	}
	answered := engine.Party{}
	if r.AnsweredBy != nil {
		answered = *r.AnsweredBy
	}
	presented := r.CallerIDPresented
	if _, err := tx.Exec(ctx, `DELETE FROM call_legs WHERE call_id = ?`, r.ID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM call_segments WHERE call_id = ?`, r.ID); err != nil {
		return err
	}
	args := []any{r.ID, deptID(r.DepartmentID), string(r.Direction), r.From.Number, r.From.Name, r.From.ExtensionID, r.From.DeviceID,
		r.To.Number, r.To.Name, r.To.ExtensionID, answered.ExtensionID, answered.DeviceID, r.TrunkID, r.DID, r.OutboundRuleID,
		r.CallerIDReceived, presented, boolInt(r.Anonymous), boolInt(r.Emergency), store.TimeValue(r.StartedAt),
		timeOrNil(r.AnsweredAt), timeOrNil(r.EndedAt), r.RingDuration().Milliseconds(), r.TalkDuration().Milliseconds(),
		string(r.Outcome), string(r.EndedBy), int(r.Cause), r.OutsideFor, r.OutsideNumber, boolInt(r.HelpLine),
		r.EmergencyTime.Milliseconds(), r.InboundRuleID}
	if _, err := tx.Exec(ctx, `INSERT INTO calls (id, department_id, direction, from_number, from_name, from_extension_id,
		from_device_id, to_number, to_name, to_extension_id, answered_extension_id, answered_device_id, trunk_id, did,
		outbound_rule_id, caller_id_received, caller_id_presented, anonymous, emergency, started_at, answered_at, ended_at,
		ring_ms, talk_ms, outcome, ended_by, cause, outside_for, outside_number, help_line, emergency_ms, inbound_rule_id) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET department_id = excluded.department_id, direction = excluded.direction,
		from_number = excluded.from_number, from_name = excluded.from_name, from_extension_id = excluded.from_extension_id,
		from_device_id = excluded.from_device_id, to_number = excluded.to_number, to_name = excluded.to_name,
		to_extension_id = excluded.to_extension_id, answered_extension_id = excluded.answered_extension_id,
		answered_device_id = excluded.answered_device_id, trunk_id = excluded.trunk_id, did = excluded.did,
		outbound_rule_id = excluded.outbound_rule_id, caller_id_received = excluded.caller_id_received,
		caller_id_presented = excluded.caller_id_presented, anonymous = excluded.anonymous, emergency = excluded.emergency,
		started_at = excluded.started_at, answered_at = excluded.answered_at, ended_at = excluded.ended_at,
		ring_ms = excluded.ring_ms, talk_ms = excluded.talk_ms, outcome = excluded.outcome, ended_by = excluded.ended_by,
		cause = excluded.cause, outside_for = excluded.outside_for, outside_number = excluded.outside_number,
		help_line = excluded.help_line, emergency_ms = excluded.emergency_ms, inbound_rule_id = excluded.inbound_rule_id`, args...); err != nil {
		return err
	}
	for i, l := range r.Legs {
		if _, err := tx.Exec(ctx, `INSERT INTO call_legs (call_id, position, channel_id, role, extension_id, device_id, trunk_id,
			number, started_at, ringing_at, answered_at, ended_at, result, cause, outside_for, outside_number, outside_ms)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			r.ID, i, string(l.Channel), string(l.Role), l.ExtensionID, l.DeviceID, l.TrunkID, l.Number, store.TimeValue(l.StartedAt),
			timeOrNil(l.RingingAt), timeOrNil(l.AnsweredAt), timeOrNil(l.EndedAt), string(l.Result), int(l.Cause),
			l.OutsideFor, l.OutsideNumber, l.OutsideTime.Milliseconds()); err != nil {
			return err
		}
	}
	if err := writeTrace(ctx, tx, r); err != nil {
		return err
	}
	for i, s := range r.Segments {
		var ms int64
		if !s.EndedAt.IsZero() {
			ms = s.EndedAt.Sub(s.StartedAt).Milliseconds()
		}
		if _, err := tx.Exec(ctx, `INSERT INTO call_segments (call_id, position, kind, extension_id, device_id, trunk_id,
			target_kind, target_id, started_at, ended_at, duration_ms, result, detail, recording_id) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			r.ID, i, s.Kind, s.ExtensionID, s.DeviceID, s.TrunkID, string(s.Target.Kind), s.Target.ID, store.TimeValue(s.StartedAt),
			timeOrNil(s.EndedAt), ms, s.Result, s.Detail, s.RecordingID); err != nil {
			return err
		}
	}
	if !r.EndedAt.IsZero() {
		return queueForOutput(ctx, tx, r.ID)
	}
	return nil
}

// OutputKey is the setting that switches the call record output on ("1",
// package cdr).
const OutputKey = "cdr.enabled"

// queueForOutput puts an ended call into the queue of the call record
// output, once, while the output is on. It is part of the call's own
// write, so a call the journal has is one the output has or had; whatever
// happens to the output's target never reaches the journal.
func queueForOutput(ctx context.Context, tx *store.Tx, callID string) error {
	_, err := tx.Exec(ctx, `INSERT INTO cdr_queue (call_id) SELECT c.id FROM calls c WHERE c.id = ? AND c.ended_at IS NOT NULL
		AND EXISTS (SELECT 1 FROM server_config WHERE key = ? AND value = '1') ON CONFLICT (call_id) DO NOTHING`, callID, OutputKey)
	return err
}

// Call is a call of the journal as the API answers it.
type Call struct {
	ID                  string `json:"id"`
	DepartmentID        string `json:"department_id"`
	Direction           string `json:"direction"`
	FromNumber          string `json:"from_number"`
	FromName            string `json:"from_name"`
	FromExtensionID     string `json:"from_extension_id"`
	FromDeviceID        string `json:"from_device_id"`
	FromDeviceName      string `json:"from_device_name,omitempty"`
	ToNumber            string `json:"to_number"`
	ToName              string `json:"to_name"`
	ToExtensionID       string `json:"to_extension_id"`
	AnsweredExtensionID string `json:"answered_extension_id"`
	AnsweredDeviceID    string `json:"answered_device_id"`
	AnsweredDeviceName  string `json:"answered_device_name,omitempty"`
	TrunkID             string `json:"trunk_id"`
	TrunkName           string `json:"trunk_name,omitempty"`
	DID                 string `json:"did"`
	OutboundRuleID      string `json:"outbound_rule_id"`
	InboundRuleID       string `json:"inbound_rule_id"`
	CallerIDReceived    string `json:"caller_id_received"`
	CallerIDPresented   string `json:"caller_id_presented"`
	Anonymous           bool   `json:"anonymous"`
	Emergency           bool   `json:"emergency"`
	// HelpLine marks a call to a help line (decision P86): ToNumber and
	// ToName are empty, people see "Help line".
	HelpLine bool `json:"help_line"`
	// Kind is "fax" for a call that became a fax (received, detected,
	// taken as a fax, sent from a fax box) and "voice" for every other,
	// also for a call missed as a fax (FaxCallCond); FaxBoxID names the
	// box of a fax call.
	Kind     string `json:"kind"`
	FaxBoxID string `json:"fax_box_id"`
	// OwnExtensionID is the reader's own extension in the call, the one
	// they had then; empty for a call that is not theirs.
	OwnExtensionID string `json:"own_extension_id,omitempty"`
	// MissedAsFax marks a call that fax detection took from ringing
	// phones and that ended without a received page: a missed call for
	// them that sounded like a fax machine (docs/fax.md).
	MissedAsFax     bool        `json:"missed_as_fax"`
	StartedAt       httpx.Time  `json:"started_at"`
	AnsweredAt      *httpx.Time `json:"answered_at"`
	EndedAt         *httpx.Time `json:"ended_at"`
	RingMS          int64       `json:"ring_ms"`
	TalkMS          int64       `json:"talk_ms"`
	Outcome         string      `json:"outcome"`
	EndedBy         string      `json:"ended_by"`
	Cause           int         `json:"cause"`
	HasRecording    bool        `json:"has_recording,omitempty"`
	HasTranscript   bool        `json:"has_transcript,omitempty"`
	QueueName       string      `json:"queue_name,omitempty"`
	QueueNumber     string      `json:"queue_number,omitempty"`
	RingGroupName   string      `json:"ring_group_name,omitempty"`
	RingGroupNumber string      `json:"ring_group_number,omitempty"`
	MenuName        string      `json:"menu_name,omitempty"`
	// AlsoCalled are the outside numbers a party added or merged into the
	// call, beside the one it was made to.
	AlsoCalled []string      `json:"also_called,omitempty"`
	Legs       []CallLeg     `json:"legs,omitempty"`
	Segments   []CallSegment `json:"segments,omitempty"`
}

// dialsHelpLine reports whether a record names a help line of the
// server's country, or in E.164 one of a site's own, as the number it
// dialled: the store's own check, so a
// path of the engine that missed one still stores no number.
func dialsHelpLine(ctx context.Context, q store.Querier, r engine.CallRecord) bool {
	var numbers []string
	if r.To.ExtensionID == "" && r.To.Number != "" {
		numbers = append(numbers, r.To.Number)
	}
	if r.OutsideNumber != "" {
		numbers = append(numbers, r.OutsideNumber)
	}
	for i, l := range r.Legs {
		if i > 0 && l.ExtensionID == "" && l.Number != "" {
			numbers = append(numbers, l.Number)
		}
		if l.OutsideNumber != "" {
			numbers = append(numbers, l.OutsideNumber)
		}
	}
	if len(numbers) == 0 {
		return false
	}
	plan, err := Plan(ctx, q)
	if err != nil || plan == nil {
		return false
	}
	for _, n := range numbers {
		if _, ok := plan.HelpLine(n); ok {
			return true
		}
	}
	// A help line of a site's own country goes out in E.164 (#2477): in
	// that form it is no number of any other country
	var e164 []string
	for _, n := range numbers {
		if strings.HasPrefix(n, "+") {
			e164 = append(e164, n)
		}
	}
	if len(e164) == 0 {
		return false
	}
	sites, err := SiteCountries(ctx, q)
	if err != nil {
		return false
	}
	for _, c := range sites {
		p, err := numbering.Get(c)
		if err != nil {
			continue
		}
		for _, n := range e164 {
			if _, ok := p.HelpLine(n); ok {
				return true
			}
		}
	}
	return false
}

// withoutHelpLineNumber is r without any number of the help line it went
// to: To, the answering party and every leg without an extension but the
// caller's. The outbound rule goes too: one may be there for that number
// alone, and its name say so.
func withoutHelpLineNumber(r engine.CallRecord) engine.CallRecord {
	if r.To.ExtensionID == "" {
		r.To.Number, r.To.Name = "", ""
	}
	r.OutsideNumber, r.OutboundRuleID = "", ""
	if r.AnsweredBy != nil && r.AnsweredBy.ExtensionID == "" {
		a := *r.AnsweredBy
		a.Number, a.Name = "", ""
		r.AnsweredBy = &a
	}
	legs := make([]engine.LegRecord, len(r.Legs))
	copy(legs, r.Legs)
	for i := range legs {
		if i > 0 && legs[i].ExtensionID == "" {
			legs[i].Number, legs[i].OutsideNumber = "", ""
		}
	}
	r.Legs = legs
	return r
}

// CallLeg is one channel of a call.
type CallLeg struct {
	ChannelID   string      `json:"channel_id"`
	Role        string      `json:"role"`
	ExtensionID string      `json:"extension_id"`
	DeviceID    string      `json:"device_id"`
	DeviceName  string      `json:"device_name,omitempty"`
	TrunkID     string      `json:"trunk_id"`
	TrunkName   string      `json:"trunk_name,omitempty"`
	Number      string      `json:"number"`
	StartedAt   httpx.Time  `json:"started_at"`
	RingingAt   *httpx.Time `json:"ringing_at"`
	AnsweredAt  *httpx.Time `json:"answered_at"`
	EndedAt     *httpx.Time `json:"ended_at"`
	Result      string      `json:"result"`
	Cause       int         `json:"cause"`
	// Quality is what a web or app device measured on this leg and sent
	// when the call ended; nil for other legs.
	Quality *CallQuality `json:"quality"`
}

// CallSegment is one stretch of a call.
type CallSegment struct {
	Kind        string `json:"kind"`
	ExtensionID string `json:"extension_id"`
	DeviceID    string `json:"device_id"`
	DeviceName  string `json:"device_name,omitempty"`
	TrunkID     string `json:"trunk_id"`
	TrunkName   string `json:"trunk_name,omitempty"`
	// TargetKind and TargetID name what the stretch was about: the IVR
	// menu, the schedule of an office hours check, or a queue.
	TargetKind   string      `json:"target_kind"`
	TargetID     string      `json:"target_id"`
	TargetName   string      `json:"target_name,omitempty"`
	TargetNumber string      `json:"target_number,omitempty"`
	QueueName    string      `json:"queue_name,omitempty"`
	StartedAt    httpx.Time  `json:"started_at"`
	EndedAt      *httpx.Time `json:"ended_at"`
	DurationMS   int64       `json:"duration_ms"`
	Result       string      `json:"result"`
	// Detail is what happened there, such as the keys pressed in a menu.
	Detail string `json:"detail"`
	// RecordingID names the recording of a recorded span ("recording"
	// and "recording_paused" segments), "" for other segments.
	RecordingID string `json:"recording_id"`
}

// CallFilter narrows the call journal.
type CallFilter struct {
	// ExtensionID matches calls from, to or answered by the extension.
	ExtensionID string
	Direction   string
	Outcome     string
	TrunkID     string
	// Number matches the caller's or the called number.
	Number string
	// Query searches caller/callee name or number, DID and party extensions.
	Query string
	// Missed keeps ended unanswered calls (excluding feature codes and self-calls).
	Missed bool
	// Recorded keeps calls with a recording visible under RecordingScope or Own.
	Recorded       bool
	RecordingScope access.Scope
	ListenScope    access.Scope
	// QueueID keeps calls that passed through a queue segment for that queue.
	QueueID string
	// Tag keeps calls a call flow tagged with it ("Tag the call"), without
	// case; Query finds tags too.
	Tag string
	// DepartmentID matches the call's department; EndedBy who ended it
	// (caller, callee, system).
	DepartmentID string
	EndedBy      string
	From         time.Time
	To           time.Time
	// Own adds the person's own calls to the scope: they need no
	// permission.
	Own Own
	// OnlyOwn leaves out every call that is not the person's own.
	OnlyOwn bool
	// With keeps the voice calls with somebody, by number or extension.
	With With
}

// With is somebody a person was in touch with: numbers as the records keep
// them (E.164 outside, an extension's number inside) and, for a colleague,
// their extension. The zero With is nobody.
type With struct {
	Numbers     []string
	ExtensionID int64
}

// None reports whether it names nobody.
func (w With) None() bool { return len(w.Numbers) == 0 && w.ExtensionID == 0 }

// SQL is the condition that a record's number column, or its extension
// column (as text when asText), names them.
func (w With) SQL(number, extension string, asText bool) (string, []any) {
	cond, args := "1=0", []any{}
	if len(w.Numbers) > 0 {
		ph, a := inStringPlaceholders(w.Numbers)
		cond, args = number+" IN ("+ph+")", append(args, a...)
	}
	if w.ExtensionID != 0 {
		cond += " OR " + extension + " = ?"
		if asText {
			args = append(args, idText(w.ExtensionID))
		} else {
			args = append(args, w.ExtensionID)
		}
	}
	return "(" + cond + ")", args
}

const callColumns = `c.id, c.department_id, c.direction, c.from_number, c.from_name, c.from_extension_id, c.from_device_id,
	c.to_number, c.to_name, c.to_extension_id, c.answered_extension_id, c.answered_device_id, c.trunk_id, c.did,
	c.outbound_rule_id, c.caller_id_received, c.caller_id_presented, c.anonymous, c.emergency, c.started_at,
	c.answered_at, c.ended_at, c.ring_ms, c.talk_ms, c.outcome, c.ended_by, c.cause, c.help_line, c.inbound_rule_id,
	CASE WHEN ` + FaxCallCond + ` THEN (SELECT s.target_id FROM call_segments s WHERE s.call_id = c.id AND s.kind = 'fax' ORDER BY s.position LIMIT 1) END,
	CASE WHEN ` + MissedAsFaxCond + ` THEN 1 ELSE 0 END`

// FaxCallCond is the condition on calls c of a call that became a fax:
// one with a segment of the kind fax (docs/fax.md), unless fax detection
// took it from ringing phones and no page came (MissedAsFaxCond), which
// is a missed voice call. Reports and counts of voice calls leave fax
// calls out.
const FaxCallCond = `(EXISTS (SELECT 1 FROM call_segments fs WHERE fs.call_id = c.id AND fs.kind = 'fax') AND NOT ` + MissedAsFaxCond + `)`

// MissedAsFaxCond is the condition on calls c of a call that fax
// detection took from ringing phones and that brought no page: its
// listening segment says so (engine.FaxMissed). Such a call is a missed
// call although the fax answered it.
const MissedAsFaxCond = `EXISTS (SELECT 1 FROM call_segments mf WHERE mf.call_id = c.id AND mf.kind = 'fax_detect' AND mf.detail = 'missed')`

// missedCond is the condition on calls c of a missed call: ended without
// an answer (no feature code, no call to oneself), or missed as a fax.
const missedCond = `((c.answered_at IS NULL AND c.ended_at IS NOT NULL AND c.outcome NOT IN ('', 'answered', 'feature', 'nothing_to_pick_up', 'pickup_refused', 'self_call')) OR ` + MissedAsFaxCond + `)`

func scanCall(s interface{ Scan(...any) error }) (Call, error) {
	var c Call
	var dept int64
	var anon, emerg, help, missedFax int
	var answered, ended httpx.Time
	var faxBox sql.NullString
	err := s.Scan(&c.ID, &dept, &c.Direction, &c.FromNumber, &c.FromName, &c.FromExtensionID, &c.FromDeviceID,
		&c.ToNumber, &c.ToName, &c.ToExtensionID, &c.AnsweredExtensionID, &c.AnsweredDeviceID, &c.TrunkID, &c.DID,
		&c.OutboundRuleID, &c.CallerIDReceived, &c.CallerIDPresented, &anon, &emerg, &c.StartedAt, &answered, &ended,
		&c.RingMS, &c.TalkMS, &c.Outcome, &c.EndedBy, &c.Cause, &help, &c.InboundRuleID, &faxBox, &missedFax)
	c.Kind, c.FaxBoxID = "voice", ""
	if faxBox.Valid {
		c.Kind, c.FaxBoxID = "fax", faxBox.String
	}
	c.DepartmentID = idText(dept)
	if dept == 0 {
		c.DepartmentID = ""
	}
	c.Anonymous, c.Emergency, c.HelpLine, c.MissedAsFax = anon == 1, emerg == 1, help == 1, missedFax == 1
	if !answered.IsZero() {
		c.AnsweredAt = &answered
	}
	if !ended.IsZero() {
		c.EndedAt = &ended
	}
	return c, err
}

func callVisibility(scope, listen access.Scope, own Own) (string, []any) {
	cond, args := scope.SQL("c.department_id")
	if !own.None() {
		mine, a := own.callSQL()
		cond = "(" + cond + " OR " + mine + ")"
		args = append(args, a...)
	}
	allowed, departments := listen.SQL("target.department_id")
	cond += ` AND NOT EXISTS (SELECT 1 FROM call_segments s WHERE s.call_id = c.id
		AND s.kind IN ('listen', 'whisper', 'barge')`
	if !own.None() {
		// The calls the person listened with are their own
		by, a := own.SQL(callBegan, "c.department_id", func(id int64) (string, []any) { return "c.from_extension_id = ?", []any{idText(id)} })
		cond += ` AND NOT ` + by
		args = append(args, a...)
	}
	cond += ` AND NOT EXISTS (SELECT 1 FROM calls target WHERE s.target_kind = 'call'
		AND target.id = s.target_id AND target.department_id > 0 AND ` + allowed + `))`
	return cond, append(args, departments...)
}

// ListCalls lists the journal's calls, newest first.
func ListCalls(ctx context.Context, q store.Querier, scope access.Scope, f CallFilter, limit, offset int) ([]Call, int, error) {
	if f.OnlyOwn {
		scope = access.Scope{}
	}
	cond, args := callVisibility(scope, f.ListenScope, f.Own)
	add := func(c string, v ...any) {
		cond += " AND " + c
		args = append(args, v...)
	}
	if f.ExtensionID != "" {
		add("(c.from_extension_id = ? OR c.to_extension_id = ? OR c.answered_extension_id = ?)", f.ExtensionID, f.ExtensionID, f.ExtensionID)
	}
	if f.Direction != "" {
		add("c.direction = ?", f.Direction)
	}
	if f.Outcome != "" {
		add("c.outcome = ?", f.Outcome)
	}
	if f.TrunkID != "" {
		add("c.trunk_id = ?", f.TrunkID)
	}
	if f.DepartmentID != "" {
		add("c.department_id = ?", deptID(f.DepartmentID))
	}
	if f.EndedBy != "" {
		add("c.ended_by = ?", f.EndedBy)
	}
	if num := strings.TrimSpace(f.Number); num != "" {
		like := "%" + store.EscapeLike(num) + "%"
		if compact := compactPhoneQuery(num); compact != "" {
			clike := "%" + store.EscapeLike(compact) + "%"
			add(`(((c.anonymous = 0 OR c.direction = 'outbound') AND (c.from_number LIKE ? ESCAPE '\' OR c.from_number LIKE ? ESCAPE '\')) OR c.to_number LIKE ? ESCAPE '\' OR c.to_number LIKE ? ESCAPE '\'
				OR EXISTS (SELECT 1 FROM call_legs l WHERE l.call_id = c.id AND l.outside_number LIKE ? ESCAPE '\'))`,
				like, clike, like, clike, clike)
		} else {
			add(`(((c.anonymous = 0 OR c.direction = 'outbound') AND c.from_number LIKE ? ESCAPE '\') OR c.to_number LIKE ? ESCAPE '\'
				OR EXISTS (SELECT 1 FROM call_legs l WHERE l.call_id = c.id AND l.outside_number LIKE ? ESCAPE '\'))`, like, like, like)
		}
	}
	if !f.With.None() {
		// A caller who hid their number is nobody's: the record names them, its reader may not
		from, fa := f.With.SQL("c.from_number", "c.from_extension_id", true)
		to, ta := f.With.SQL("c.to_number", "c.to_extension_id", true)
		leg, la := With{Numbers: f.With.Numbers}.SQL("l.outside_number", "", true)
		add(`(((c.anonymous = 0 OR c.direction = 'outbound') AND `+from+`) OR `+to+`
			OR EXISTS (SELECT 1 FROM call_legs l WHERE l.call_id = c.id AND `+leg+`))`, append(append(fa, ta...), la...)...)
		add("NOT " + FaxCallCond)
	}
	if qtext := strings.TrimSpace(f.Query); qtext != "" {
		like := "%" + store.EscapeLike(strings.ToLower(qtext)) + "%"
		extCond, extArgs := scope.SQL("x.department_id")
		for _, h := range f.Own.Held {
			extCond = "(" + extCond + " OR x.id = ?)"
			extArgs = append(extArgs, h.ExtensionID)
		}
		qCond := `(((c.anonymous = 0 OR c.direction = 'outbound') AND (LOWER(c.from_number) LIKE ? ESCAPE '\' OR ` + store.LowerFor("c.from_name", qtext) + ` LIKE ? ESCAPE '\')) OR LOWER(c.to_number) LIKE ? ESCAPE '\' OR ` + store.LowerFor("c.to_name", qtext) + ` LIKE ? ESCAPE '\' OR LOWER(c.did) LIKE ? ESCAPE '\'
			OR EXISTS (SELECT 1 FROM call_legs l WHERE l.call_id = c.id AND l.outside_number LIKE ? ESCAPE '\')`
		qArgs := []any{like, like, like, like, like, like}
		if compact := compactPhoneQuery(qtext); compact != "" {
			clike := "%" + store.EscapeLike(strings.ToLower(compact)) + "%"
			qCond += ` OR ((c.anonymous = 0 OR c.direction = 'outbound') AND LOWER(c.from_number) LIKE ? ESCAPE '\') OR LOWER(c.to_number) LIKE ? ESCAPE '\' OR LOWER(c.did) LIKE ? ESCAPE '\'`
			qCond += ` OR EXISTS (SELECT 1 FROM call_legs l WHERE l.call_id = c.id AND l.outside_number LIKE ? ESCAPE '\')`
			qArgs = append(qArgs, clike, clike, clike, clike)
		}
		qCond += ` OR EXISTS (SELECT 1 FROM call_segments s WHERE s.call_id = c.id AND s.kind = 'tag' AND ` + store.LowerFor("s.detail", qtext) + ` LIKE ? ESCAPE '\')`
		qArgs = append(qArgs, like)
		qCond += ` OR EXISTS (SELECT 1 FROM extensions x WHERE (` + extCond + `) AND CAST(x.id AS TEXT) IN (c.from_extension_id, c.to_extension_id, c.answered_extension_id) AND (` + store.LowerFor("x.name", qtext) + ` LIKE ? ESCAPE '\' OR LOWER(x.number) LIKE ? ESCAPE '\')))`
		qArgs = append(qArgs, extArgs...)
		qArgs = append(qArgs, like, like)
		add(qCond, qArgs...)
	}
	if f.Missed {
		add(missedCond)
	}
	if f.Recorded {
		recCond, recArgs := f.RecordingScope.SQL("r.department_id")
		mine, mineArgs := f.Own.RecordingSQL()
		vis := "(" + recCond + " OR " + mine + ")"
		recArgs = append(recArgs, mineArgs...)
		// A conference room's recording belongs to no single call: the
		// recorded segments of its people's calls name it
		add(`(EXISTS (SELECT 1 FROM recordings r WHERE r.call_id = c.id AND `+vis+`) OR EXISTS (SELECT 1 FROM call_segments rs
			JOIN recordings r ON r.id = rs.recording_id WHERE rs.call_id = c.id AND r.call_id = '' AND `+vis+`))`, append(recArgs, recArgs...)...)
	}
	if f.QueueID != "" {
		add(`EXISTS (SELECT 1 FROM call_segments s WHERE s.call_id = c.id AND s.target_kind = 'queue' AND s.target_id = ?)`, f.QueueID)
	}
	if tag := strings.TrimSpace(f.Tag); tag != "" {
		add(`EXISTS (SELECT 1 FROM call_segments s WHERE s.call_id = c.id AND s.kind = 'tag' AND `+store.LowerFor("s.detail", tag)+` = `+store.LowerFor("?", tag)+`)`, tag)
	}
	if !f.From.IsZero() {
		add("c.started_at >= ?", store.TimeValue(f.From))
	}
	if !f.To.IsZero() {
		add("c.started_at < ?", store.TimeValue(f.To))
	}
	total, err := count(ctx, q, `SELECT COUNT(*) FROM calls c WHERE `+cond, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("count calls: %w", err)
	}
	rows, err := q.Query(ctx, `SELECT `+callColumns+` FROM calls c WHERE `+cond+` ORDER BY c.started_at DESC, c.id LIMIT ? OFFSET ?`,
		append(args, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list calls: %w", err)
	}
	defer rows.Close()
	out := []Call{}
	for rows.Next() {
		c, err := scanCall(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	if err := f.Own.nameOwn(ctx, q, out); err != nil {
		return nil, 0, err
	}
	return out, total, readAlsoCalled(ctx, q, out)
}

// CallsByID reads calls of the journal as the call log lists them, in the
// order of ids; one that is gone is left out. It asks for no permission:
// the caller answers for who gets to see them.
func CallsByID(ctx context.Context, q store.Querier, ids []string) ([]Call, error) {
	if len(ids) == 0 {
		return []Call{}, nil
	}
	ph, args := inStringPlaceholders(ids)
	rows, err := q.Query(ctx, `SELECT `+callColumns+` FROM calls c WHERE c.id IN (`+ph+`)`, args...)
	if err != nil {
		return nil, fmt.Errorf("read calls: %w", err)
	}
	defer rows.Close()
	found := map[string]Call{}
	for rows.Next() {
		c, err := scanCall(rows)
		if err != nil {
			return nil, err
		}
		found[c.ID] = c
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]Call, 0, len(found))
	for _, id := range ids {
		if c, ok := found[id]; ok {
			out = append(out, c)
		}
	}
	return out, nil
}

// CalledNumber is the number the call was made to as people may see it:
// helpLine in place of the number of a help line (decision P86).
func (c Call) CalledNumber(helpLine string) string {
	if c.HelpLine {
		return helpLine
	}
	return c.ToNumber
}

// readAlsoCalled fills in Call.AlsoCalled.
func readAlsoCalled(ctx context.Context, q store.Querier, calls []Call) error {
	if len(calls) == 0 {
		return nil
	}
	at := make(map[string]int, len(calls))
	ids := make([]string, 0, len(calls))
	for i, c := range calls {
		at[c.ID] = i
		ids = append(ids, c.ID)
	}
	ph, args := inStringPlaceholders(ids)
	rows, err := q.Query(ctx, `SELECT call_id, outside_number FROM call_legs WHERE call_id IN (`+ph+`) AND outside_number <> ''
		ORDER BY call_id, position`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, number string
		if err := rows.Scan(&id, &number); err != nil {
			return err
		}
		// The number the call was made to counts by its leg once it left a
		// call of three (#2699)
		if c := &calls[at[id]]; number != c.ToNumber && !slices.Contains(c.AlsoCalled, number) {
			c.AlsoCalled = append(c.AlsoCalled, number)
		}
	}
	return rows.Err()
}

// RecentCallWith reports whether an extension was a party to a completed
// call with another party matching raw, number or otherExtensionID since
// the given time.
func RecentCallWith(ctx context.Context, q store.Querier, extensionID, otherExtensionID, raw, number string, since time.Time) (bool, error) {
	return recentCallWith(ctx, q, extensionID, otherExtensionID, raw, number, since, "")
}

// RecentCallBackWith reports whether such a call may have been the emergency service
// calling back: its caller came in within the window after an emergency call, or
// during one. Which departments an emergency call reached is known only while the
// engine remembers it, so one of any department counts.
func RecentCallBackWith(ctx context.Context, q store.Querier, extensionID, otherExtensionID, raw, number string, since time.Time) (bool, error) {
	from := since.Add(-engine.EmergencyCallBackWindow)
	// No emergency call runs for a day: one without an end was never closed
	rows, err := q.Query(ctx, `SELECT started_at, ended_at FROM calls WHERE (emergency = 1 OR emergency_ms > 0) AND started_at >= ? AND (ended_at IS NULL OR ended_at >= ?)`,
		store.TimeValue(from.Add(-24*time.Hour)), store.TimeValue(from))
	if err != nil {
		return false, err
	}
	defer rows.Close()
	type window struct{ from, until httpx.Time }
	var open []window
	for rows.Next() {
		var w window
		if err := rows.Scan(&w.from, &w.until); err != nil {
			return false, err
		}
		open = append(open, w)
	}
	if err := rows.Err(); err != nil {
		return false, err
	}
	for _, w := range open {
		until := w.from.Add(24 * time.Hour)
		if !w.until.IsZero() {
			until = w.until.Add(engine.EmergencyCallBackWindow)
		}
		// A caller who came in on a line and was handed on or merged is in a call of any
		// direction
		and := ` AND c.ended_at >= ? AND (c.direction = 'inbound' AND c.started_at <= ? OR EXISTS (SELECT 1 FROM call_legs l3
			WHERE l3.call_id = c.id AND l3.trunk_id <> '' AND l3.role IN ('caller', 'transfer') AND l3.started_at <= ?))`
		args := []any{store.TimeValue(w.from.Time), store.TimeValue(until), store.TimeValue(until)}
		if found, err := recentCallWith(ctx, q, extensionID, otherExtensionID, raw, number, since, and, args...); err != nil || found {
			return found, err
		}
	}
	return false, nil
}

func recentCallWith(ctx context.Context, q store.Querier, extensionID, otherExtensionID, raw, number string, since time.Time, and string, more ...any) (bool, error) {
	var found bool
	args := append([]any{store.TimeValue(since), extInt(extensionID)}, more...)
	args = append(args,
		extensionID, extensionID, extensionID, extensionID,
		extensionID, raw, number, raw, number, otherExtensionID, otherExtensionID,
		extensionID, raw, number, otherExtensionID, otherExtensionID,
		extensionID, raw, number, otherExtensionID, otherExtensionID,
	)
	err := q.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM calls c
		WHERE c.ended_at IS NOT NULL AND c.ended_at >= ?`+sinceHeld+and+`
		AND (
			c.from_extension_id = ? OR c.to_extension_id = ? OR c.answered_extension_id = ?
			OR EXISTS (SELECT 1 FROM call_legs l WHERE l.call_id = c.id AND l.extension_id = ?)
		)
		AND (
			(c.from_extension_id <> ? AND (
				c.from_number IN (?, ?) OR c.caller_id_received IN (?, ?) OR (? <> '' AND c.from_extension_id = ?)
			))
			OR (c.to_extension_id <> ? AND (
				((c.did = '' OR c.to_number <> c.did) AND c.to_number IN (?, ?)) OR (? <> '' AND c.to_extension_id = ?)
			))
			OR EXISTS (
				SELECT 1 FROM call_legs l2
				WHERE l2.call_id = c.id AND l2.extension_id <> ?
				AND (l2.number IN (?, ?) OR (? <> '' AND l2.extension_id = ?))
			)
		)
	)`, args...).Scan(&found)
	return found, err
}

// GetCall reads one call with its legs and segments.
func GetCall(ctx context.Context, q store.Querier, id string) (Call, bool, error) {
	return getCall(ctx, q, id, "1=1", nil)
}

func GetVisibleCall(ctx context.Context, q store.Querier, id string, scope, listen access.Scope, own Own) (Call, bool, error) {
	cond, args := callVisibility(scope, listen, own)
	c, found, err := getCall(ctx, q, id, cond, args)
	if err != nil || !found {
		return c, found, err
	}
	one := []Call{c}
	err = own.nameOwn(ctx, q, one)
	return one[0], true, err
}

func getCall(ctx context.Context, q store.Querier, id, cond string, args []any) (Call, bool, error) {
	c, err := scanCall(q.QueryRow(ctx, `SELECT `+callColumns+` FROM calls c WHERE `+cond+` AND c.id = ?`, append(args, id)...))
	if isNoRows(err) {
		return c, false, nil
	}
	if err != nil {
		return c, false, err
	}
	rows, err := q.Query(ctx, `SELECT channel_id, role, extension_id, device_id, trunk_id, number, started_at, ringing_at,
		answered_at, ended_at, result, cause FROM call_legs WHERE call_id = ? ORDER BY position`, id)
	if err != nil {
		return c, false, err
	}
	c.Legs = []CallLeg{}
	for rows.Next() {
		var l CallLeg
		var ringing, answered, ended httpx.Time
		if err := rows.Scan(&l.ChannelID, &l.Role, &l.ExtensionID, &l.DeviceID, &l.TrunkID, &l.Number, &l.StartedAt,
			&ringing, &answered, &ended, &l.Result, &l.Cause); err != nil {
			rows.Close()
			return c, false, err
		}
		l.RingingAt, l.AnsweredAt, l.EndedAt = optional(ringing), optional(answered), optional(ended)
		c.Legs = append(c.Legs, l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return c, false, err
	}
	quality, err := qualityOfLegs(ctx, q, id)
	if err != nil {
		return c, false, err
	}
	for i := range c.Legs {
		c.Legs[i].Quality = quality[c.Legs[i].ChannelID]
	}
	rows, err = q.Query(ctx, `SELECT kind, extension_id, device_id, trunk_id, target_kind, target_id, started_at, ended_at,
		duration_ms, result, detail, recording_id FROM call_segments WHERE call_id = ? ORDER BY position`, id)
	if err != nil {
		return c, false, err
	}
	defer rows.Close()
	c.Segments = []CallSegment{}
	for rows.Next() {
		var s CallSegment
		var ended httpx.Time
		if err := rows.Scan(&s.Kind, &s.ExtensionID, &s.DeviceID, &s.TrunkID, &s.TargetKind, &s.TargetID, &s.StartedAt, &ended,
			&s.DurationMS, &s.Result, &s.Detail, &s.RecordingID); err != nil {
			return c, false, err
		}
		s.EndedAt = optional(ended)
		c.Segments = append(c.Segments, s)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return c, false, err
	}
	one := []Call{c}
	if err := readAlsoCalled(ctx, q, one); err != nil {
		return c, false, err
	}
	return one[0], true, nil
}

// CallNameAccess controls which display names and summary indicators
// ResolveCallNames and ResolveCallListMeta fill so callers never learn
// trunks, queues, routing targets, devices, or recordings that the
// console would not show them.
type CallNameAccess struct {
	TrunkScope     access.Scope
	RecordingScope access.Scope
	OwnExtensionID int64
	// Own is what else is the person's: the recordings and calls of the
	// extensions they had.
	Own             Own
	MaySeeQueue     func(queueID, deptID int64, isMember bool) bool
	MaySeeDevice    func(extID, deptID int64) bool
	MaySeeRingGroup func(deptID int64) bool
	MaySeeIVR       func(deptID int64) bool
	MaySeeSchedule  func(deptID int64) bool
	MaySeeVoicemail func(boxID, extID, deptID int64, isMember bool) bool
}

type targetInfo struct {
	name   string
	number string
}

func compactPhoneQuery(raw string) string {
	var b strings.Builder
	hasDigit := false
	for _, r := range raw {
		switch {
		case r >= '0' && r <= '9':
			hasDigit = true
			b.WriteRune(r)
		case r == '+':
			b.WriteRune(r)
		case r == ' ' || r == '\t' || r == '-' || r == '(' || r == ')' || r == '.' || r == '/':
		default:
			return ""
		}
	}
	if !hasDigit {
		return ""
	}
	out := b.String()
	if out == raw {
		return ""
	}
	return out
}

func inPlaceholders(m map[int64]bool) (string, []any) {
	args := make([]any, 0, len(m))
	for id := range m {
		args = append(args, id)
	}
	return strings.TrimSuffix(strings.Repeat("?,", len(args)), ","), args
}

func inStringPlaceholders(ids []string) (string, []any) {
	args := make([]any, 0, len(ids))
	for _, id := range ids {
		args = append(args, id)
	}
	return strings.TrimSuffix(strings.Repeat("?,", len(args)), ","), args
}

// QueueChoice is a queue option for call log filtering.
type QueueChoice struct {
	ID     int64
	Name   string
	Number string
}

// ListVisibleQueues returns the queues permitted by maySee, ordered by number and name.
func ListVisibleQueues(ctx context.Context, q store.Querier, ownExtID int64, maySee func(queueID, deptID int64, isMember bool) bool) ([]QueueChoice, error) {
	if maySee == nil {
		return []QueueChoice{}, nil
	}
	rows, err := q.Query(ctx,
		`SELECT q.id, q.name, q.number, q.department_id,
			CASE WHEN EXISTS (SELECT 1 FROM queue_agents qa WHERE qa.queue_id = q.id AND qa.extension_id = ?)
			       OR EXISTS (SELECT 1 FROM queue_supervisors qs WHERE qs.queue_id = q.id AND qs.extension_id = ?)
			THEN 1 ELSE 0 END
		FROM queues q
		ORDER BY q.number, q.name`, ownExtID, ownExtID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []QueueChoice{}
	for rows.Next() {
		var item QueueChoice
		var deptID int64
		var member int
		if err := rows.Scan(&item.ID, &item.Name, &item.Number, &deptID, &member); err != nil {
			return nil, err
		}
		if maySee(item.ID, deptID, member == 1) {
			out = append(out, item)
		}
	}
	return out, rows.Err()
}

// QueueVisible reports whether the given queue exists and is permitted by maySee.
func QueueVisible(ctx context.Context, q store.Querier, queueID, ownExtID int64, maySee func(queueID, deptID int64, isMember bool) bool) (bool, error) {
	if maySee == nil {
		return false, nil
	}
	var deptID int64
	var member int
	err := q.QueryRow(ctx,
		`SELECT q.department_id,
			CASE WHEN EXISTS (SELECT 1 FROM queue_agents qa WHERE qa.queue_id = q.id AND qa.extension_id = ?)
			       OR EXISTS (SELECT 1 FROM queue_supervisors qs WHERE qs.queue_id = q.id AND qs.extension_id = ?)
			THEN 1 ELSE 0 END
		FROM queues q
		WHERE q.id = ?`, ownExtID, ownExtID, queueID).Scan(&deptID, &member)
	if isNoRows(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return maySee(queueID, deptID, member == 1), nil
}

func loadPermittedQueues(ctx context.Context, q store.Querier, ids map[int64]bool, acc CallNameAccess) (map[string]targetInfo, error) {
	out := map[string]targetInfo{}
	if len(ids) == 0 || acc.MaySeeQueue == nil {
		return out, nil
	}
	ph, args := inPlaceholders(ids)
	qArgs := append([]any{acc.OwnExtensionID, acc.OwnExtensionID}, args...)
	rows, err := q.Query(ctx,
		`SELECT q.id, q.name, q.number, q.department_id,
			CASE WHEN EXISTS (SELECT 1 FROM queue_agents qa WHERE qa.queue_id = q.id AND qa.extension_id = ?)
			       OR EXISTS (SELECT 1 FROM queue_supervisors qs WHERE qs.queue_id = q.id AND qs.extension_id = ?)
			THEN 1 ELSE 0 END
		FROM queues q
		WHERE q.id IN (`+ph+`)`, qArgs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, deptID int64
		var name, number string
		var member int
		if err := rows.Scan(&id, &name, &number, &deptID, &member); err != nil {
			return nil, err
		}
		if acc.MaySeeQueue(id, deptID, member == 1) {
			out[idText(id)] = targetInfo{name: name, number: number}
		}
	}
	return out, rows.Err()
}

func loadPermittedRingGroups(ctx context.Context, q store.Querier, ids map[int64]bool, acc CallNameAccess) (map[string]targetInfo, error) {
	out := map[string]targetInfo{}
	if len(ids) == 0 || acc.MaySeeRingGroup == nil {
		return out, nil
	}
	ph, args := inPlaceholders(ids)
	rows, err := q.Query(ctx, `SELECT id, name, number, department_id FROM ring_groups WHERE id IN (`+ph+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, deptID int64
		var name, number string
		if err := rows.Scan(&id, &name, &number, &deptID); err != nil {
			return nil, err
		}
		if acc.MaySeeRingGroup(deptID) {
			out[idText(id)] = targetInfo{name: name, number: number}
		}
	}
	return out, rows.Err()
}

func loadPermittedIVRs(ctx context.Context, q store.Querier, ids map[int64]bool, acc CallNameAccess) (map[string]targetInfo, error) {
	out := map[string]targetInfo{}
	if len(ids) == 0 || acc.MaySeeIVR == nil {
		return out, nil
	}
	ph, args := inPlaceholders(ids)
	rows, err := q.Query(ctx, `SELECT id, name, number, department_id FROM ivr_menus WHERE id IN (`+ph+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, deptID int64
		var name, number string
		if err := rows.Scan(&id, &name, &number, &deptID); err != nil {
			return nil, err
		}
		if acc.MaySeeIVR(deptID) {
			out[idText(id)] = targetInfo{name: name, number: number}
		}
	}
	return out, rows.Err()
}

func loadPermittedSchedules(ctx context.Context, q store.Querier, ids map[int64]bool, acc CallNameAccess) (map[string]targetInfo, error) {
	out := map[string]targetInfo{}
	if len(ids) == 0 || acc.MaySeeSchedule == nil {
		return out, nil
	}
	ph, args := inPlaceholders(ids)
	rows, err := q.Query(ctx, `SELECT id, name, department_id FROM schedules WHERE id IN (`+ph+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, deptID int64
		var name string
		if err := rows.Scan(&id, &name, &deptID); err != nil {
			return nil, err
		}
		if acc.MaySeeSchedule(deptID) {
			out[idText(id)] = targetInfo{name: name}
		}
	}
	return out, rows.Err()
}

func loadPermittedVoicemails(ctx context.Context, q store.Querier, ids map[int64]bool, acc CallNameAccess) (map[string]targetInfo, error) {
	out := map[string]targetInfo{}
	if len(ids) == 0 || acc.MaySeeVoicemail == nil {
		return out, nil
	}
	ph, args := inPlaceholders(ids)
	qArgs := append([]any{acc.OwnExtensionID}, args...)
	rows, err := q.Query(ctx,
		`SELECT b.id, b.name, COALESCE(b.extension_id, 0), b.department_id,
			COALESCE(n.number, x.number, ''),
			CASE WHEN EXISTS (SELECT 1 FROM voicemail_box_members vm WHERE vm.box_id = b.id AND vm.extension_id = ?)
			THEN 1 ELSE 0 END
		FROM voicemail_boxes b
		LEFT JOIN numbers n ON n.kind = 'voicemail' AND n.owner_id = b.id
		LEFT JOIN extensions x ON x.id = b.extension_id
		WHERE b.id IN (`+ph+`)`, qArgs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, extID, deptID int64
		var name, number string
		var member int
		if err := rows.Scan(&id, &name, &extID, &deptID, &number, &member); err != nil {
			return nil, err
		}
		if acc.MaySeeVoicemail(id, extID, deptID, member == 1) {
			out[idText(id)] = targetInfo{name: name, number: number}
		}
	}
	return out, rows.Err()
}

func permittedRecordingsOf(ctx context.Context, q store.Querier, callIDs []string, acc CallNameAccess) (map[string]bool, map[string]bool, map[string]bool, error) {
	hasRec := map[string]bool{}
	hasTr := map[string]bool{}
	recIDs := map[string]bool{}
	if len(callIDs) == 0 || (acc.RecordingScope.None() && acc.Own.None()) {
		return hasRec, hasTr, recIDs, nil
	}
	ph, idArgs := inStringPlaceholders(callIDs)
	recCond, recArgs := acc.RecordingScope.SQL("r.department_id")
	mine, mineArgs := acc.Own.RecordingSQL()
	vis := "(" + recCond + " OR " + mine + ")"
	recArgs = append(recArgs, mineArgs...)
	qArgs := append(append([]any{}, idArgs...), recArgs...)
	// The recordings of the calls, and those of the conference rooms the
	// calls were in, which their recorded segments name
	rows, err := q.Query(ctx,
		`SELECT r.call_id, r.id, r.transcript_state FROM recordings r WHERE r.call_id IN (`+ph+`) AND `+vis+`
		UNION SELECT rs.call_id, r.id, r.transcript_state FROM call_segments rs JOIN recordings r ON r.id = rs.recording_id
		WHERE rs.call_id IN (`+ph+`) AND r.call_id = '' AND `+vis, append(qArgs, qArgs...)...)
	if err != nil {
		return nil, nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var cid, rid, tstate string
		if err := rows.Scan(&cid, &rid, &tstate); err != nil {
			return nil, nil, nil, err
		}
		hasRec[cid] = true
		recIDs[rid] = true
		if tstate == "done" {
			hasTr[cid] = true
		}
	}
	return hasRec, hasTr, recIDs, rows.Err()
}

// ResolveCallListMeta enriches a page of call rows with caller-permitted
// recording/transcript indicators and routing target labels (queue, ring
// group, menu).
func ResolveCallListMeta(ctx context.Context, q store.Querier, calls []Call, acc CallNameAccess) error {
	if len(calls) == 0 {
		return nil
	}
	callIDs := make([]string, 0, len(calls))
	for _, c := range calls {
		callIDs = append(callIDs, c.ID)
	}
	ph, idArgs := inStringPlaceholders(callIDs)

	// 1. Permitted recordings & transcripts per call.
	hasRec, hasTr, _, err := permittedRecordingsOf(ctx, q, callIDs, acc)
	if err != nil {
		return err
	}

	// 2. Routing segments (queue, ring_group, ivr_menu) per call.
	type callTargets struct {
		queueID string
		rgID    string
		ivrID   string
	}
	byCall := map[string]*callTargets{}
	queueIDs := map[int64]bool{}
	rgIDs := map[int64]bool{}
	ivrIDs := map[int64]bool{}
	rows, err := q.Query(ctx,
		`SELECT call_id, target_kind, target_id FROM call_segments
		WHERE call_id IN (`+ph+`) AND target_kind IN ('queue', 'ring_group', 'ivr_menu')
		ORDER BY position`, idArgs...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var cid, kind, tid string
		if err := rows.Scan(&cid, &kind, &tid); err != nil {
			rows.Close()
			return err
		}
		ct := byCall[cid]
		if ct == nil {
			ct = &callTargets{}
			byCall[cid] = ct
		}
		id, ok := parseID(tid)
		if !ok {
			continue
		}
		switch kind {
		case "queue":
			if ct.queueID == "" {
				ct.queueID = tid
			}
			queueIDs[id] = true
		case "ring_group":
			if ct.rgID == "" {
				ct.rgID = tid
			}
			rgIDs[id] = true
		case "ivr_menu":
			if ct.ivrID == "" {
				ct.ivrID = tid
			}
			ivrIDs[id] = true
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	queues, err := loadPermittedQueues(ctx, q, queueIDs, acc)
	if err != nil {
		return err
	}
	ringGroups, err := loadPermittedRingGroups(ctx, q, rgIDs, acc)
	if err != nil {
		return err
	}
	ivrs, err := loadPermittedIVRs(ctx, q, ivrIDs, acc)
	if err != nil {
		return err
	}

	for i := range calls {
		cid := calls[i].ID
		calls[i].HasRecording = hasRec[cid]
		calls[i].HasTranscript = hasTr[cid]
		if ct := byCall[cid]; ct != nil {
			if qi, ok := queues[ct.queueID]; ok {
				calls[i].QueueName = qi.name
				calls[i].QueueNumber = qi.number
			}
			if rg, ok := ringGroups[ct.rgID]; ok {
				calls[i].RingGroupName = rg.name
				calls[i].RingGroupNumber = rg.number
			}
			if m, ok := ivrs[ct.ivrID]; ok {
				calls[i].MenuName = m.name
			}
		}
	}
	return nil
}

// ResolveCallNames fills display names on a single call detail for permitted
// trunks, routing segments and devices according to acc.
func ResolveCallNames(ctx context.Context, q store.Querier, c *Call, acc CallNameAccess) error {
	addID := func(seen map[int64]bool, raw string) {
		if id, ok := parseID(raw); ok {
			seen[id] = true
		}
	}
	trunkIDs := map[int64]bool{}
	queueIDs := map[int64]bool{}
	rgIDs := map[int64]bool{}
	ivrIDs := map[int64]bool{}
	schedIDs := map[int64]bool{}
	vmIDs := map[int64]bool{}
	deviceIDs := map[int64]bool{}
	addID(trunkIDs, c.TrunkID)
	addID(deviceIDs, c.FromDeviceID)
	addID(deviceIDs, c.AnsweredDeviceID)
	for _, l := range c.Legs {
		addID(trunkIDs, l.TrunkID)
		addID(deviceIDs, l.DeviceID)
	}
	for _, s := range c.Segments {
		addID(trunkIDs, s.TrunkID)
		addID(deviceIDs, s.DeviceID)
		switch s.TargetKind {
		case "queue":
			addID(queueIDs, s.TargetID)
		case "ring_group":
			addID(rgIDs, s.TargetID)
		case "ivr_menu":
			addID(ivrIDs, s.TargetID)
		case "schedule":
			addID(schedIDs, s.TargetID)
		case "voicemail":
			addID(vmIDs, s.TargetID)
		}
	}

	trunkNames := map[string]string{}
	if len(trunkIDs) > 0 && !acc.TrunkScope.None() {
		ph, args := inPlaceholders(trunkIDs)
		rows, err := q.Query(ctx, `SELECT id, name FROM trunks WHERE id IN (`+ph+`)`, args...)
		if err != nil {
			return err
		}
		var trunks []Trunk
		for rows.Next() {
			var t Trunk
			if err := rows.Scan(&t.ID, &t.Name); err != nil {
				rows.Close()
				return err
			}
			trunks = append(trunks, t)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if acc.TrunkScope.All {
			for _, t := range trunks {
				trunkNames[idText(t.ID)] = t.Name
			}
		} else if len(trunks) > 0 {
			if err := loadTrunkDepartments(ctx, q, trunks); err != nil {
				return err
			}
			multi, err := access.MultiCompany(ctx, q)
			if err != nil {
				return err
			}
			for _, t := range trunks {
				if TrunkVisible(t, acc.TrunkScope, multi) {
					trunkNames[idText(t.ID)] = t.Name
				}
			}
		}
	}

	queues, err := loadPermittedQueues(ctx, q, queueIDs, acc)
	if err != nil {
		return err
	}
	ringGroups, err := loadPermittedRingGroups(ctx, q, rgIDs, acc)
	if err != nil {
		return err
	}
	ivrs, err := loadPermittedIVRs(ctx, q, ivrIDs, acc)
	if err != nil {
		return err
	}
	schedules, err := loadPermittedSchedules(ctx, q, schedIDs, acc)
	if err != nil {
		return err
	}
	voicemails, err := loadPermittedVoicemails(ctx, q, vmIDs, acc)
	if err != nil {
		return err
	}

	deviceNames := map[string]string{}
	if len(deviceIDs) > 0 && acc.MaySeeDevice != nil {
		ph, args := inPlaceholders(deviceIDs)
		rows, err := q.Query(ctx,
			`SELECT d.id, d.name, d.extension_id, x.department_id
			FROM devices d
			JOIN extensions x ON x.id = d.extension_id
			WHERE d.id IN (`+ph+`)`, args...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id, extID, deptID int64
			var name string
			if err := rows.Scan(&id, &name, &extID, &deptID); err != nil {
				rows.Close()
				return err
			}
			if acc.MaySeeDevice(extID, deptID) {
				deviceNames[idText(id)] = name
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
	}

	c.TrunkName = trunkNames[c.TrunkID]
	c.FromDeviceName = deviceNames[c.FromDeviceID]
	c.AnsweredDeviceName = deviceNames[c.AnsweredDeviceID]
	for i := range c.Legs {
		c.Legs[i].TrunkName = trunkNames[c.Legs[i].TrunkID]
		c.Legs[i].DeviceName = deviceNames[c.Legs[i].DeviceID]
	}
	for i := range c.Segments {
		c.Segments[i].TrunkName = trunkNames[c.Segments[i].TrunkID]
		c.Segments[i].DeviceName = deviceNames[c.Segments[i].DeviceID]
		switch c.Segments[i].TargetKind {
		case "queue":
			if info, ok := queues[c.Segments[i].TargetID]; ok {
				c.Segments[i].QueueName = info.name
				c.Segments[i].TargetName = info.name
				c.Segments[i].TargetNumber = info.number
			}
		case "ring_group":
			if info, ok := ringGroups[c.Segments[i].TargetID]; ok {
				c.Segments[i].TargetName = info.name
				c.Segments[i].TargetNumber = info.number
			}
		case "ivr_menu":
			if info, ok := ivrs[c.Segments[i].TargetID]; ok {
				c.Segments[i].TargetName = info.name
				c.Segments[i].TargetNumber = info.number
			}
		case "schedule":
			if info, ok := schedules[c.Segments[i].TargetID]; ok {
				c.Segments[i].TargetName = info.name
			}
		case "voicemail":
			if info, ok := voicemails[c.Segments[i].TargetID]; ok {
				c.Segments[i].TargetName = info.name
				c.Segments[i].TargetNumber = info.number
			}
		}
	}
	_, _, recIDs, err := permittedRecordingsOf(ctx, q, []string{c.ID}, acc)
	if err != nil {
		return err
	}
	callDept, hasDept := parseID(c.DepartmentID)
	canSeeUnlinkedRecSeg := hasDept && acc.RecordingScope.Contains(callDept)
	if !canSeeUnlinkedRecSeg {
		if canSeeUnlinkedRecSeg, err = acc.Own.ownsCall(ctx, q, c.ID); err != nil {
			return err
		}
	}
	kept := make([]CallSegment, 0, len(c.Segments))
	for _, s := range c.Segments {
		if s.Kind == "recording" {
			if s.RecordingID != "" {
				if !recIDs[s.RecordingID] {
					continue
				}
			} else if !canSeeUnlinkedRecSeg {
				continue
			}
		} else if s.RecordingID != "" && !recIDs[s.RecordingID] {
			s.RecordingID = ""
		}
		kept = append(kept, s)
	}
	c.Segments = kept

	single := []Call{*c}
	if err := ResolveCallListMeta(ctx, q, single, acc); err != nil {
		return err
	}
	c.HasRecording = single[0].HasRecording
	c.HasTranscript = single[0].HasTranscript
	c.QueueName = single[0].QueueName
	c.QueueNumber = single[0].QueueNumber
	c.RingGroupName = single[0].RingGroupName
	c.RingGroupNumber = single[0].RingGroupNumber
	c.MenuName = single[0].MenuName
	return nil
}

func optional(t httpx.Time) *httpx.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// RetentionDays is how many days the journal keeps a call: the saved
// setting, else DefaultRetentionDays; 0 keeps every call.
// A setting that cannot be read is an error, never the default: who
// deletes by it would delete calls that are to stay.
func RetentionDays(ctx context.Context, q store.Querier) (int, error) {
	v, err := config(ctx, q, KeyRetentionDays)
	if err != nil {
		return 0, err
	}
	if v == "" {
		return DefaultRetentionDays, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return 0, ErrRetentionSetting
	}
	return n, nil
}

// ErrRetentionSetting: the saved retention of the journal is no number of
// days.
var ErrRetentionSetting = errors.New("the setting " + KeyRetentionDays + " is no number of days")

// Retention is RetentionDays as a time; 0 keeps every call.
func Retention(ctx context.Context, q store.Querier) (time.Duration, error) {
	n, err := RetentionDays(ctx, q)
	return time.Duration(n) * 24 * time.Hour, err
}

// JournalRule is the housekeeping rule of the call journal: calls older
// than the retention setting go, with their legs and segments.
func JournalRule(db *store.DB) housekeeping.Rule {
	return housekeeping.Rule{Name: "call journal", Table: "calls", Column: "started_at", Key: "id",
		Keep: func(ctx context.Context) time.Duration {
			keep, err := Retention(ctx, db)
			if err != nil {
				logging.Logf("calling", "WARN: no old calls deleted, the journal's retention could not be read: %v", err)
				return 0
			}
			return keep
		}}
}

// WriteCalls stores call records in the caller's transaction, as the
// journal does; the sample data uses it.
func WriteCalls(ctx context.Context, tx *store.Tx, recs []engine.CallRecord) error {
	for _, r := range recs {
		if err := writeCall(ctx, tx, r); err != nil {
			return err
		}
	}
	return nil
}

// CloseInterrupted ends the call records a stopped server left open: those
// without an end that started before the server's start (before). Their
// calls ran on in Asterisk, which the new engine does not know, so nothing
// else ends them (#1470). Each ends with the outcome interrupted, by the
// system, at the last moment its record knew of the call (the latest time
// of the call, its legs and its segments); its open legs and segments end
// there too. When it ended them is noted (end_noted_at). It answers how many
// records it ended.
func CloseInterrupted(ctx context.Context, db *store.DB, before time.Time) (int, error) {
	type open struct {
		id                string
		started, answered httpx.Time
	}
	rows, err := db.Query(ctx, `SELECT id, started_at, answered_at FROM calls WHERE ended_at IS NULL`)
	if err != nil {
		return 0, err
	}
	var list []open
	for rows.Next() {
		var o open
		if err := rows.Scan(&o.id, &o.started, &o.answered); err != nil {
			rows.Close()
			return 0, err
		}
		if !o.started.Time.IsZero() && o.started.Time.Before(before) {
			list = append(list, o)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	done := 0
	for _, o := range list {
		err := db.InTx(ctx, func(tx *store.Tx) error {
			last := latest(o.started.Time, o.answered.Time)
			for _, q := range []string{
				`SELECT started_at, ringing_at, answered_at, ended_at FROM call_legs WHERE call_id = ?`,
				`SELECT started_at, ended_at, started_at, started_at FROM call_segments WHERE call_id = ?`,
			} {
				r, err := tx.Query(ctx, q, o.id)
				if err != nil {
					return err
				}
				for r.Next() {
					var a, b, c, d httpx.Time
					if err := r.Scan(&a, &b, &c, &d); err != nil {
						r.Close()
						return err
					}
					last = latest(last, a.Time, b.Time, c.Time, d.Time)
				}
				r.Close()
				if err := r.Err(); err != nil {
					return err
				}
			}
			var talk int64
			if !o.answered.Time.IsZero() {
				talk = last.Sub(o.answered.Time).Milliseconds()
			}
			end := store.TimeValue(last)
			if _, err := tx.Exec(ctx, `UPDATE calls SET ended_at = ?, end_noted_at = ?, outcome = ?, ended_by = ?, talk_ms = ? WHERE id = ? AND ended_at IS NULL`,
				end, store.TimeValue(time.Now()), string(engine.OutcomeInterrupted), string(engine.EndedBySystem), talk, o.id); err != nil {
				return err
			}
			if err := endOutsideLegs(ctx, tx, o.id, last); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE call_legs SET ended_at = ? WHERE call_id = ? AND ended_at IS NULL`, end, o.id); err != nil {
				return err
			}
			// A segment still open ends here too; its length is filled in
			// below, from its start
			r, err := tx.Query(ctx, `SELECT position, started_at FROM call_segments WHERE call_id = ? AND ended_at IS NULL`, o.id)
			if err != nil {
				return err
			}
			type seg struct {
				pos     int
				started httpx.Time
			}
			var segs []seg
			for r.Next() {
				var s seg
				if err := r.Scan(&s.pos, &s.started); err != nil {
					r.Close()
					return err
				}
				segs = append(segs, s)
			}
			r.Close()
			for _, s := range segs {
				if _, err := tx.Exec(ctx, `UPDATE call_segments SET ended_at = ?, duration_ms = ?, result = CASE WHEN result = '' THEN ? ELSE result END
					WHERE call_id = ? AND position = ?`, end, max(0, last.Sub(s.started.Time).Milliseconds()), string(engine.OutcomeInterrupted), o.id, s.pos); err != nil {
					return err
				}
			}
			return queueForOutput(ctx, tx, o.id)
		})
		if err != nil {
			return done, err
		}
		done++
	}
	return done, nil
}

// endOutsideLegs gives the outside legs that count by themselves and were
// still up in an interrupted call their talk, from their answer to last:
// nothing holds when a merge brought one in, so that part counts twice
// rather than not at all.
func endOutsideLegs(ctx context.Context, tx *store.Tx, callID string, last time.Time) error {
	rows, err := tx.Query(ctx, `SELECT position, answered_at FROM call_legs WHERE call_id = ? AND outside_for <> '' AND ended_at IS NULL`, callID)
	if err != nil {
		return err
	}
	talk := map[int]int64{}
	for rows.Next() {
		var pos int
		var answered httpx.Time
		if err := rows.Scan(&pos, &answered); err != nil {
			rows.Close()
			return err
		}
		if !answered.Time.IsZero() {
			talk[pos] = max(0, last.Sub(answered.Time).Milliseconds())
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for pos, ms := range talk {
		if _, err := tx.Exec(ctx, `UPDATE call_legs SET outside_ms = ? WHERE call_id = ? AND position = ?`, ms, callID, pos); err != nil {
			return err
		}
	}
	return nil
}

// latest is the latest of the times that are set.
func latest(times ...time.Time) time.Time {
	var out time.Time
	for _, t := range times {
		if t.After(out) {
			out = t
		}
	}
	return out
}

// EmergencyCallsSince lists the emergency calls up at or after since, with
// their department, line, the number they showed and their times only
// (engine.EmergencyHistory, #2581): from the queue and the database. An
// emergency call longer than a day is not looked for.
func (j *Journal) EmergencyCallsSince(ctx context.Context, since time.Time) ([]engine.CallRecord, error) {
	seen := map[string]bool{}
	var out []engine.CallRecord
	j.mu.Lock()
	for id, q := range j.pending {
		seen[id] = true
		r := q.rec
		if (r.Emergency || r.EmergencyTime > 0) && (r.EndedAt.IsZero() || !r.EndedAt.Before(since)) {
			out = append(out, engine.CallRecord{ID: id, DepartmentID: r.DepartmentID, TrunkID: r.TrunkID,
				CallerIDPresented: r.CallerIDPresented, Emergency: true, StartedAt: r.StartedAt, EndedAt: r.EndedAt})
		}
	}
	j.mu.Unlock()
	rows, err := j.db.Query(ctx, `SELECT id, department_id, trunk_id, caller_id_presented, started_at, ended_at FROM calls
		WHERE started_at >= ? AND (emergency = 1 OR emergency_ms > 0) AND (ended_at IS NULL OR ended_at >= ?)`,
		store.TimeValue(since.Add(-24*time.Hour)), store.TimeValue(since))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var r engine.CallRecord
		var dept int64
		var started, ended httpx.Time
		if err := rows.Scan(&r.ID, &dept, &r.TrunkID, &r.CallerIDPresented, &started, &ended); err != nil {
			return nil, err
		}
		if seen[r.ID] {
			continue
		}
		if dept != 0 {
			r.DepartmentID = idText(dept)
		}
		r.Emergency, r.StartedAt, r.EndedAt = true, started.Time, ended.Time
		out = append(out, r)
	}
	return out, rows.Err()
}

// History gives back a call's legs and segments for the engine's adoption
// of a call that was up at a restart (engine.JournalReader, #2016): from
// the queue when a version waits there, else from the database. ok is
// false when neither has the call.
func (j *Journal) History(ctx context.Context, id string) ([]engine.LegRecord, []engine.Segment, bool, error) {
	j.mu.Lock()
	q, queued := j.pending[id]
	j.mu.Unlock()
	if queued {
		return slices.Clone(q.rec.Legs), slices.Clone(q.rec.Segments), true, nil
	}
	all, err := readHistories(ctx, j.db, `SELECT id FROM calls WHERE id = ?`, id)
	h, ok := all[id]
	return h.Legs, h.Segments, ok, err
}

// openFor is how long ago a call may have begun that OpenHistories reads.
const openFor = 24 * time.Hour

// OpenHistories gives back the calls a stopped server left open, for the
// engine's adoption (engine.JournalHistories). CloseInterrupted may have closed
// them meanwhile. Only calls of the last day (openFor) are in it, so the answer
// comes from the index on started_at however many calls there are (#3595); the
// engine reads one that was up longer by its id (History).
func (j *Journal) OpenHistories(ctx context.Context) (all map[string]engine.CallHistory, err error) {
	err = j.db.InSnapshot(ctx, func(tx *store.Tx) error {
		all, err = readHistories(ctx, tx, `SELECT id FROM calls WHERE started_at >= ? AND (ended_at IS NULL OR outcome = ?)`,
			store.TimeValue(j.since.Add(-openFor)), string(engine.OutcomeInterrupted))
		return err
	})
	return all, err
}

// readHistories reads the legs and segments of the calls whose ids a query
// answers.
func readHistories(ctx context.Context, q store.Querier, calls string, args ...any) (map[string]engine.CallHistory, error) {
	out := map[string]engine.CallHistory{}
	rows, err := q.Query(ctx, calls, args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		out[id] = engine.CallHistory{}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil || len(out) == 0 {
		return out, err
	}
	of := ` WHERE call_id IN (` + calls + `) ORDER BY call_id, position`
	rows, err = q.Query(ctx, `SELECT call_id, channel_id, role, extension_id, device_id, trunk_id, number, started_at, ringing_at,
		answered_at, ended_at, result, cause, outside_for, outside_number, outside_ms FROM call_legs`+of, args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id string
		var l engine.LegRecord
		var channel, role, result string
		var cause int
		var outside int64
		var started, ringing, answered, ended httpx.Time
		if err := rows.Scan(&id, &channel, &role, &l.ExtensionID, &l.DeviceID, &l.TrunkID, &l.Number, &started, &ringing,
			&answered, &ended, &result, &cause, &l.OutsideFor, &l.OutsideNumber, &outside); err != nil {
			rows.Close()
			return nil, err
		}
		l.Channel, l.Role, l.Result, l.Cause = asterisk.ChannelID(channel), engine.LegRole(role), engine.LegResult(result), asterisk.Cause(cause)
		l.StartedAt, l.RingingAt, l.AnsweredAt, l.EndedAt = started.Time, ringing.Time, answered.Time, ended.Time
		l.OutsideTime = time.Duration(outside) * time.Millisecond
		h := out[id]
		h.Legs = append(h.Legs, l)
		out[id] = h
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	rows, err = q.Query(ctx, `SELECT call_id, kind, extension_id, device_id, trunk_id, target_kind, target_id, started_at, ended_at,
		result, detail, recording_id FROM call_segments`+of, args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id string
		var s engine.Segment
		var kind string
		var started, ended httpx.Time
		if err := rows.Scan(&id, &s.Kind, &s.ExtensionID, &s.DeviceID, &s.TrunkID, &kind, &s.Target.ID, &started, &ended,
			&s.Result, &s.Detail, &s.RecordingID); err != nil {
			rows.Close()
			return nil, err
		}
		s.Target.Kind = engine.DestinationKind(kind)
		s.StartedAt, s.EndedAt = started.Time, ended.Time
		h := out[id]
		h.Segments = append(h.Segments, s)
		out[id] = h
	}
	return out, errors.Join(rows.Err(), rows.Close())
}

var (
	_ engine.JournalReader    = (*Journal)(nil)
	_ engine.JournalHistories = (*Journal)(nil)
	_ engine.JournalFlusher   = (*Journal)(nil)
)
