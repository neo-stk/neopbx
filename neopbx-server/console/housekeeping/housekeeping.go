// Package housekeeping deletes old rows: every part that keeps a table of
// things that expire (call records, logs, notifications) registers a rule
// with the table, the time column and how long rows stay, and one job
// runs every rule once an hour.
//
// The time column holds times as store.TimeValue writes them (RFC 3339
// UTC text on SQLite, timestamptz on PostgreSQL), so one comparison works
// on both databases.
package housekeeping

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/jobs"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// Interval is how often the job runs.
const Interval = time.Hour

// Rule is one table's retention.
type Rule struct {
	// Name names the rule in the log and in errors ("call records").
	Name string
	// Table and Column are the table and its time column. Both are plain
	// names of letters, digits and underscores.
	Table, Column string
	// Keep is how long rows stay, read at every run so a setting can
	// change it; zero or less keeps every row.
	Keep func(ctx context.Context) time.Duration
	// Key is the table's key column, by which rows are deleted in
	// batches; empty means "id". A key of several columns lists them
	// with commas ("account_id, browser_hash"). Rows of other tables that
	// reference a deleted row go with it through ON DELETE CASCADE.
	Key string
	// Removed, when set, is called after a run that deleted rows of the
	// rule, for whoever must hear that rows went (Asterisk's endpoints of
	// expired app sessions).
	Removed func()
	// Unless, when set, is a condition on the table's columns that keeps
	// a row past Keep: rows that meet it stay (the chat's messages the
	// archive has not written yet, #519). It is read at every run; ""
	// keeps nothing back.
	Unless func(ctx context.Context) (string, []any, error)

	keyRow string
}

// BatchSize is how many rows one delete statement removes. Each batch
// is its own statement, so other writes get a turn between batches
// (#24): on SQLite all writes share one connection.
var BatchSize = 500

var plainName = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)

// Service holds the rules and runs them.
type Service struct {
	db  *store.DB
	now func() time.Time

	mu    sync.Mutex
	rules []Rule
}

// New returns a service without rules.
func New(db *store.DB) *Service {
	return &Service{db: db, now: time.Now}
}

// NewAt returns a service without rules on the clock now, for the tests
// of a part's rule.
func NewAt(db *store.DB, now func() time.Time) *Service {
	return &Service{db: db, now: now}
}

// Add registers a rule. It panics on a rule with a name that is not plain,
// which is a programming error.
func (s *Service) Add(r Rule) {
	if r.Key == "" {
		r.Key = "id"
	}
	keys := strings.Split(r.Key, ",")
	for i, k := range keys {
		keys[i] = strings.TrimSpace(k)
		if !plainName.MatchString(keys[i]) {
			panic(fmt.Sprintf("housekeeping: rule %q needs plain key columns", r.Name))
		}
	}
	r.Key = strings.Join(keys, ", ")
	if len(keys) > 1 {
		r.keyRow = "(" + r.Key + ")"
	} else {
		r.keyRow = r.Key
	}
	if !plainName.MatchString(r.Table) || !plainName.MatchString(r.Column) || r.Keep == nil {
		panic(fmt.Sprintf("housekeeping: rule %q needs a plain table, a plain column and Keep", r.Name))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rules = append(s.rules, r)
}

// Rules lists the registered rules' names in order.
func (s *Service) Rules() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	names := make([]string, len(s.rules))
	for i, r := range s.rules {
		names[i] = r.Name
	}
	return names
}

// Result is what one rule deleted.
type Result struct {
	Name    string
	Deleted int64
}

// RunOnce runs every rule. A rule that fails does not stop the others;
// the error names every rule that failed.
func (s *Service) RunOnce(ctx context.Context) ([]Result, error) {
	s.mu.Lock()
	rules := append([]Rule(nil), s.rules...)
	s.mu.Unlock()
	var out []Result
	var errs []error
	for _, r := range rules {
		keep := r.Keep(ctx)
		if keep <= 0 {
			continue
		}
		cutoff := s.now().Add(-keep)
		var deleted int64
		where, args := ` WHERE `+r.Column+` < ?`, []any{store.TimeValue(cutoff)}
		var err error
		if r.Unless != nil {
			var unless string
			var more []any
			if unless, more, err = r.Unless(ctx); err != nil {
				errs = append(errs, fmt.Errorf("housekeeping %s: %w", r.Name, err))
				continue
			}
			if unless != "" {
				where += ` AND NOT (` + unless + `)`
				args = append(args, more...)
			}
		}
		for {
			var res sql.Result
			res, err = s.db.Exec(ctx, `DELETE FROM `+r.Table+` WHERE `+r.keyRow+` IN (SELECT `+r.Key+` FROM `+r.Table+
				where+` LIMIT ?)`, append(slices.Clone(args), BatchSize)...)
			if err != nil {
				break
			}
			n, _ := res.RowsAffected()
			deleted += n
			if n < int64(BatchSize) {
				break
			}
			select {
			case <-ctx.Done():
				err = ctx.Err()
			case <-time.After(5 * time.Millisecond):
			}
			if err != nil {
				break
			}
		}
		// Rows a failed later batch left are no reason to keep quiet
		// about the ones already gone.
		if deleted > 0 && r.Removed != nil {
			r.Removed()
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("housekeeping %s: %w", r.Name, err))
			continue
		}
		out = append(out, Result{Name: r.Name, Deleted: deleted})
	}
	return out, errors.Join(errs...)
}

// Register adds the job that runs the rules every Interval to reg.
func (s *Service) Register(reg *jobs.Registry) {
	reg.Every("housekeeping", Interval, func(ctx context.Context) {
		results, err := s.RunOnce(ctx)
		for _, r := range results {
			if r.Deleted > 0 {
				logging.Logf("housekeeping", "Deleted %d old rows of %s", r.Deleted, r.Name)
			}
		}
		if err != nil {
			logging.Logf("housekeeping", "WARN: %v", err)
		}
		jobs.Ran(ctx, err)
	})
}
