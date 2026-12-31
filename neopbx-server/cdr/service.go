package cdr

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// The states of a call in the queue.
const (
	stateWaiting = "waiting"
	stateWritten = "written"
	stateDropped = "dropped"
)

// MaxWaiting is how many calls wait for a target that takes none.
const MaxWaiting = 100_000

const (
	// tick is how often Run looks for ended calls.
	tick = 2 * time.Second
	// settle is how long after its end a call goes out, so its last version
	// is in the journal.
	settle = 5 * time.Second
	// batch is how many calls are read at once.
	batch = 200
	// batchTime is how long one batch goes on with a slow target.
	batchTime = 10 * time.Second
	// maxWait is the longest pause between two tries of a target that
	// fails.
	maxWait = time.Minute
	// failingFor is how long a target fails before Admin home says so.
	failingFor = 5 * time.Minute
	// expireEvery is how often the files are checked for their age, as the
	// journal is.
	expireEvery = time.Hour
)

// Service writes the ended calls out.
type Service struct {
	db  *store.DB
	dir string
	now func() time.Time
	// maxWaiting is MaxWaiting; tests lower it.
	maxWaiting int

	// Of Run's goroutine.
	expireAt time.Time // when expire looks next
	out      sink
	outFor   Settings
	wait     time.Duration
	retryAt  time.Time

	mu           sync.Mutex
	lastWritten  time.Time
	lastError    string
	failingSince time.Time

	// Of Run's goroutine: what the event log was told (alarm.go), nil until it
	// is read.
	told *alarm
	// dropping says that this step gave calls up.
	dropping bool
}

// New makes the service. dir is the server's own folder for the files.
func New(db *store.DB, dir string) *Service {
	return &Service{db: db, dir: dir, now: time.Now, maxWaiting: MaxWaiting}
}

// Dir is the folder the files go to.
func (s *Service) Dir() string { return s.dir }

// Status is how the output does.
type Status struct {
	// Waiting calls have not gone out yet, Dropped ones were given up while
	// the target took none (they can be sent again).
	Waiting int `json:"waiting"`
	Dropped int `json:"dropped"`
	// LastWrittenAt is when a record went out last, since the server's
	// start.
	LastWrittenAt *httpx.Time `json:"last_written_at"`
	// LastError is why the target takes nothing now, "" while it does.
	LastError    string      `json:"last_error"`
	FailingSince *httpx.Time `json:"failing_since"`
}

// Failing reports whether an administrator should look: records were
// dropped, or the target has failed for a while.
func (st Status) Failing(now time.Time) bool {
	return st.Dropped > 0 || (st.FailingSince != nil && failsForGood(st.LastError, now.Sub(st.FailingSince.Time)))
}

// failsForGood reports whether a target that has failed for a time counts as
// failing. An address that is refused does not get better by itself.
func failsForGood(code string, since time.Duration) bool {
	return code == ErrRefused || since >= failingFor
}

// Status reads how the output does.
func (s *Service) Status(ctx context.Context) (Status, error) {
	var st Status
	rows, err := s.db.Query(ctx, `SELECT state, COUNT(*) FROM cdr_queue WHERE state <> 'written' GROUP BY state`)
	if err != nil {
		return st, err
	}
	defer rows.Close()
	for rows.Next() {
		var state string
		var n int
		if err := rows.Scan(&state, &n); err != nil {
			return st, err
		}
		if state == stateDropped {
			st.Dropped = n
		} else {
			st.Waiting = n
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st.LastError = s.lastError
	if !s.lastWritten.IsZero() {
		t := httpx.TimeOf(s.lastWritten)
		st.LastWrittenAt = &t
	}
	if !s.failingSince.IsZero() {
		t := httpx.TimeOf(s.failingSince)
		st.FailingSince = &t
	}
	return st, rows.Err()
}

// Run writes ended calls out until ctx ends. What waits then goes out
// after the next start.
func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(tick)
	defer t.Stop()
	defer s.closeSink()
	for {
		for _, f := range []func(context.Context) error{s.step, s.alarm} {
			if err := f(ctx); err != nil && ctx.Err() == nil {
				logging.Logf("cdr", "WARN: call record output: %v", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Service) closeSink() {
	if s.out != nil {
		s.out.close()
		s.out = nil
	}
}

func same(a, b Settings) bool { return reflect.DeepEqual(a, b) }

// step writes out what waits. An error is the database's; a target that
// fails is noted and tried again later, less and less often.
func (s *Service) step(ctx context.Context) error {
	set, err := Load(ctx, s.db)
	if err != nil {
		return err
	}
	if !same(set, s.outFor) {
		// New settings are tried at once
		s.closeSink()
		s.outFor, s.wait, s.retryAt, s.expireAt = set, 0, time.Time{}, time.Time{}
	}
	if !s.now().Before(s.expireAt) {
		// Also while the output is off or goes to a socket: the files of
		// before are still there
		s.expireAt = s.now().Add(expireEvery)
		if err := s.expire(ctx, set); err != nil {
			logging.Logf("cdr", "WARN: could not delete old call record files: %v", err)
		}
	}
	if !set.Enabled {
		s.forget()
		return nil
	}
	if err := s.trim(ctx); err != nil {
		return err
	}
	if s.now().Before(s.retryAt) {
		return nil
	}
	for ctx.Err() == nil {
		more, err := s.writeBatch(ctx, set)
		var te *targetError
		if errors.As(err, &te) {
			s.closeSink()
			s.wait = min(max(2*s.wait, tick), maxWait)
			s.retryAt = s.now().Add(s.wait)
			s.note(te)
			return nil
		}
		if err != nil {
			return err
		}
		if !more {
			// Nothing waits for the target, also when the settings now
			// leave out the calls it refused
			s.forget()
			return nil
		}
		// A slow target keeps this going, and calls end meanwhile
		if err := errors.Join(s.trim(ctx), s.alarm(ctx)); err != nil {
			return err
		}
	}
	return nil
}

// expire deletes the files whose calls are all past their time: the
// journal's retention, or the output's own setting.
func (s *Service) expire(ctx context.Context, set Settings) error {
	keep := time.Duration(set.KeepDays) * 24 * time.Hour
	if keep == 0 {
		var err error
		if keep, err = calling.Retention(ctx, s.db); err != nil || keep == 0 {
			return err
		}
	}
	before, open := s.now().Add(-keep), ""
	if f, ok := s.out.(*folder); ok {
		if err := f.finishBefore(before); err != nil {
			return err
		}
		if f.current != nil {
			open = f.name()
		}
	}
	return expireFiles(s.dir, before, open)
}

// note keeps why the target fails, nil once it works; the log gets a line
// when that changes, not one per try.
func (s *Service) note(e *targetError) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e == nil {
		if s.lastError != "" {
			logging.Logf("cdr", "the call record output's target takes records again")
		}
		s.lastError, s.failingSince = "", time.Time{}
		return
	}
	if s.failingSince.IsZero() {
		s.failingSince = s.now()
	}
	if s.lastError != e.code {
		logging.Logf("cdr", "WARN: the call record output's target takes no records, trying again: %v", e)
	}
	s.lastError = e.code
}

// forget drops why the target failed, when no call waits for it.
func (s *Service) forget() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastError, s.failingSince = "", time.Time{}
}

// trim drops the oldest calls beyond what may wait.
func (s *Service) trim(ctx context.Context) error {
	var n int
	if err := s.db.QueryRow(ctx, `SELECT COUNT(*) FROM cdr_queue WHERE state = 'waiting'`).Scan(&n); err != nil {
		return err
	}
	if n <= s.maxWaiting {
		return nil
	}
	_, err := s.db.Exec(ctx, `UPDATE cdr_queue SET state = 'dropped' WHERE id IN (SELECT id FROM cdr_queue WHERE state = 'waiting' ORDER BY id LIMIT ?)`,
		n-s.maxWaiting)
	s.dropping = s.dropping || err == nil
	return err
}

// Resend puts the dropped calls back into the queue, and answers how many
// there were.
func Resend(ctx context.Context, tx *store.Tx) (int, error) {
	res, err := tx.Exec(ctx, `UPDATE cdr_queue SET state = 'waiting' WHERE state = 'dropped'`)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

// skipped is the condition on calls that are no calls to write out: dial
// codes and pickups that found nothing, as in the reports, and the calls
// of supervisors who listen in, which the call log shows only to who may
// listen there too.
const skipped = `(c.outcome IN ('', 'feature', 'nothing_to_pick_up', 'pickup_refused')
	OR EXISTS (SELECT 1 FROM call_segments s WHERE s.call_id = c.id AND s.kind IN ('listen', 'whisper', 'barge')))`

// writeBatch writes the next calls out and marks them; more says that others may
// wait. A call is marked after it went out: a server that
// stops between the two sends it once more, with the same id.
func (s *Service) writeBatch(ctx context.Context, set Settings) (more bool, err error) {
	rows, err := s.db.Query(ctx, `SELECT q.call_id, CASE WHEN `+skipped+` THEN 1 ELSE 0 END FROM cdr_queue q JOIN calls c ON c.id = q.call_id
		WHERE q.state = 'waiting' AND c.ended_at <= ? ORDER BY q.id LIMIT ?`, store.TimeValue(s.now().Add(-settle)), batch)
	if err != nil {
		return false, err
	}
	var all, ids, done []string
	for rows.Next() {
		var id string
		var skip int
		if err := rows.Scan(&id, &skip); err != nil {
			rows.Close()
			return false, err
		}
		all = append(all, id)
		if skip == 0 {
			ids = append(ids, id)
		} else {
			done = append(done, id)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(all) == 0 {
		return false, err
	}
	calls, err := calling.CallsByID(ctx, s.db, ids)
	if err != nil {
		return false, err
	}
	nm, err := s.names(ctx)
	if err != nil {
		return false, err
	}
	var failed error
	begun, cut := s.now(), false
	for _, c := range calls {
		if cut = s.now().Sub(begun) >= batchTime; cut {
			break
		}
		if set.DepartmentID == "" || c.DepartmentID == set.DepartmentID {
			if failed = s.writeCall(ctx, set, c, nm); failed != nil {
				break
			}
		}
		done = append(done, c.ID)
	}
	if err := s.mark(ctx, done); err != nil {
		return false, err
	}
	return cut || len(all) == batch, failed
}

func (s *Service) writeCall(ctx context.Context, set Settings, c calling.Call, nm names) error {
	line, err := record(set, c, nm)
	if err != nil {
		return err
	}
	if s.out == nil {
		if s.out, err = openSink(ctx, s.dir, set); err != nil {
			s.out = nil
			return err
		}
	}
	if err := s.out.write(ctx, c, line); err != nil {
		return err
	}
	s.wait = 0
	s.note(nil)
	s.mu.Lock()
	s.lastWritten = s.now()
	s.mu.Unlock()
	return nil
}

func (s *Service) mark(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	return s.db.InTx(ctx, func(tx *store.Tx) error {
		for _, id := range ids {
			if _, err := tx.Exec(ctx, `UPDATE cdr_queue SET state = 'written' WHERE call_id = ?`, id); err != nil {
				return err
			}
		}
		return nil
	})
}

// names reads the names a record may hold.
func (s *Service) names(ctx context.Context) (names, error) {
	n := names{map[string]string{}, map[string]string{}, map[string]string{}}
	for _, q := range []struct {
		sql string
		to  map[string]string
	}{{`SELECT CAST(id AS TEXT), name FROM departments`, n.departments}, {`SELECT CAST(id AS TEXT), number FROM extensions`, n.extensions},
		{`SELECT CAST(id AS TEXT), name FROM trunks`, n.trunks}} {
		rows, err := s.db.Query(ctx, q.sql)
		if err != nil {
			return n, err
		}
		for rows.Next() {
			var id, name string
			if err := rows.Scan(&id, &name); err != nil {
				rows.Close()
				return n, err
			}
			q.to[id] = name
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return n, err
		}
	}
	return n, nil
}

// Test opens the target of checked settings and closes it again, without
// sending a record. It answers why the target does not work, "" when it
// does.
func (s *Service) Test(ctx context.Context, set Settings) string {
	out, err := openSink(ctx, s.dir, set)
	if err != nil {
		var te *targetError
		if errors.As(err, &te) {
			return te.code
		}
		return ErrConnect
	}
	out.close()
	return ""
}
