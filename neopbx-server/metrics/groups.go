package metrics

import (
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// The recorders of the server's internals. Each is nil while its group
// is off, and every method is safe to call on nil.

// DBMetrics are the database's query times and connection pool.
type DBMetrics struct {
	duration *prometheus.HistogramVec
	errors   *prometheus.CounterVec
	mu       sync.Mutex
	pools    []func() PoolStats
}

// PoolStats is a connection pool's state.
type PoolStats struct {
	Driver               string // "sqlite" or "postgres"
	InUse, Idle, MaxOpen int
}

var (
	poolConnsDesc = prometheus.NewDesc("neopbx_db_pool_connections",
		"Connections of the database pool, by state", []string{"driver", "state"}, nil)
	poolMaxDesc = prometheus.NewDesc("neopbx_db_pool_max_connections",
		"Most connections the database pool opens", []string{"driver"}, nil)
)

func newDBMetrics(reg prometheus.Registerer) *DBMetrics {
	m := &DBMetrics{
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "neopbx_db_query_duration_seconds",
			Help:    "Time of a database statement, by driver and operation: until its first result on SQLite, until its rows are read on PostgreSQL",
			Buckets: []float64{0.0001, 0.0005, 0.001, 0.0025, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5},
		}, []string{"driver", "op"}),
		errors: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "neopbx_db_query_errors_total",
			Help: "Database statements that failed, by driver",
		}, []string{"driver"}),
	}
	reg.MustRegister(m.duration, m.errors, dbPoolCollector{m})
	return m
}

// Query records a statement: op is "query" or "exec".
func (m *DBMetrics) Query(driver, op string, d time.Duration, failed bool) {
	if m == nil {
		return
	}
	m.duration.WithLabelValues(driver, op).Observe(d.Seconds())
	if failed {
		m.errors.WithLabelValues(driver).Inc()
	}
}

// AddPool reports a connection pool on every scrape.
func (m *DBMetrics) AddPool(stats func() PoolStats) {
	if m == nil || stats == nil {
		return
	}
	m.mu.Lock()
	m.pools = append(m.pools, stats)
	m.mu.Unlock()
}

type dbPoolCollector struct{ m *DBMetrics }

func (c dbPoolCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- poolConnsDesc
	ch <- poolMaxDesc
}

func (c dbPoolCollector) Collect(ch chan<- prometheus.Metric) {
	c.m.mu.Lock()
	pools := append([]func() PoolStats(nil), c.m.pools...)
	c.m.mu.Unlock()
	for _, fn := range pools {
		st := fn()
		ch <- prometheus.MustNewConstMetric(poolConnsDesc, prometheus.GaugeValue, float64(st.InUse), st.Driver, "in_use")
		ch <- prometheus.MustNewConstMetric(poolConnsDesc, prometheus.GaugeValue, float64(st.Idle), st.Driver, "idle")
		ch <- prometheus.MustNewConstMetric(poolMaxDesc, prometheus.GaugeValue, float64(st.MaxOpen), st.Driver)
	}
}

// AuthMetrics are sign-ins, second-factor failures and requests the rate
// limits refused.
type AuthMetrics struct {
	logins       *prometheus.CounterVec
	twoFAFailure prometheus.Counter
	rateLimited  *prometheus.CounterVec
}

// Sign-in results (label "result").
const (
	LoginSuccess = "success"
	LoginFailure = "failure"
	LoginLocked  = "locked"
)

func newAuthMetrics(reg prometheus.Registerer) *AuthMetrics {
	m := &AuthMetrics{
		logins: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "neopbx_auth_logins_total",
			Help: "Sign-ins by result: success, failure (wrong credentials), locked (refused for too many failures)",
		}, []string{"result"}),
		twoFAFailure: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "neopbx_auth_2fa_failures_total",
			Help: "Second-factor codes that were refused",
		}),
		rateLimited: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "neopbx_rate_limit_refusals_total",
			Help: "Requests a rate limit refused with 429, by limit: api, read, write, login, second_factor, password_change, invitation",
		}, []string{"limit"}),
	}
	for _, r := range []string{LoginSuccess, LoginFailure, LoginLocked} {
		m.logins.WithLabelValues(r)
	}
	reg.MustRegister(m.logins, m.twoFAFailure, m.rateLimited)
	return m
}

// Login counts a sign-in with result LoginSuccess, LoginFailure or
// LoginLocked.
func (m *AuthMetrics) Login(result string) {
	if m != nil {
		m.logins.WithLabelValues(result).Inc()
	}
}

// RateLimited counts a request the rate limit of this name refused.
func (m *AuthMetrics) RateLimited(limit string) {
	if m != nil {
		m.rateLimited.WithLabelValues(limit).Inc()
	}
}

// TwoFactorFailure counts a refused second-factor code.
func (m *AuthMetrics) TwoFactorFailure() {
	if m != nil {
		m.twoFAFailure.Inc()
	}
}

// EventSource is an event bus's counts (events.Bus).
type EventSource interface {
	Published() int64
	Dropped() int64
}

var (
	eventsPublishedDesc = prometheus.NewDesc("neopbx_events_published_total",
		"Events published on the server's event bus", nil, nil)
	eventsDroppedDesc = prometheus.NewDesc("neopbx_events_dropped_total",
		"Events a subscriber missed because it was too slow to take them", nil, nil)
)

type eventsCollector struct{ src EventSource }

func (c eventsCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- eventsPublishedDesc
	ch <- eventsDroppedDesc
}

func (c eventsCollector) Collect(ch chan<- prometheus.Metric) {
	ch <- prometheus.MustNewConstMetric(eventsPublishedDesc, prometheus.CounterValue, float64(c.src.Published()))
	ch <- prometheus.MustNewConstMetric(eventsDroppedDesc, prometheus.CounterValue, float64(c.src.Dropped()))
}

// SetEventSource adds the event bus's counts (NEOPBX_METRICS_EVENTS); a no-op
// while the group is off. Call it once.
func (c *Collector) SetEventSource(src EventSource) {
	if c == nil || !c.settings.Events || src == nil {
		return
	}
	c.reg.MustRegister(eventsCollector{src})
}

// JournalSource is the call journal's counts (calling.Journal): the call
// versions it dropped while its queue was full, those the database
// refused, and the calls that wait to be written (#286).
type JournalSource interface {
	Dropped() int64
	Refused() int64
	Pending() int
}

var (
	journalDroppedDesc = prometheus.NewDesc("neopbx_call_journal_dropped_total",
		"Call versions the call journal dropped because its queue was full", nil, nil)
	journalRefusedDesc = prometheus.NewDesc("neopbx_call_journal_refused_total",
		"Call versions the call journal skipped because the database refused them", nil, nil)
	journalPendingDesc = prometheus.NewDesc("neopbx_call_journal_pending",
		"Calls that wait in the call journal's queue to be written", nil, nil)
)

type journalCollector struct{ src JournalSource }

func (c journalCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- journalDroppedDesc
	ch <- journalRefusedDesc
	ch <- journalPendingDesc
}

func (c journalCollector) Collect(ch chan<- prometheus.Metric) {
	ch <- prometheus.MustNewConstMetric(journalDroppedDesc, prometheus.CounterValue, float64(c.src.Dropped()))
	ch <- prometheus.MustNewConstMetric(journalRefusedDesc, prometheus.CounterValue, float64(c.src.Refused()))
	ch <- prometheus.MustNewConstMetric(journalPendingDesc, prometheus.GaugeValue, float64(c.src.Pending()))
}

// SetJournalSource adds the call journal's counts to the database group
// (NEOPBX_METRICS_DB): what it writes goes to the database. A no-op while
// the group is off. Call it once.
func (c *Collector) SetJournalSource(src JournalSource) {
	if c == nil || !c.settings.DB || src == nil {
		return
	}
	c.reg.MustRegister(journalCollector{src})
}

// JobMetrics are the background jobs' runs.
type JobMetrics struct {
	runs        *prometheus.CounterVec
	lastRun     *prometheus.GaugeVec
	lastSuccess *prometheus.GaugeVec
	lastOK      *prometheus.GaugeVec
	now         func() time.Time
}

func newJobMetrics(reg prometheus.Registerer) *JobMetrics {
	m := &JobMetrics{
		runs: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "neopbx_job_runs_total",
			Help: "Runs of background jobs, by job name and result",
		}, []string{"name", "result"}),
		lastRun: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "neopbx_job_last_run_timestamp_seconds",
			Help: "When the job last finished a run (Unix time)",
		}, []string{"name"}),
		lastSuccess: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "neopbx_job_last_success_timestamp_seconds",
			Help: "When the job last finished a run without an error (Unix time)",
		}, []string{"name"}),
		lastOK: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "neopbx_job_last_run_success",
			Help: "1 when the job's last run succeeded, 0 when it failed",
		}, []string{"name"}),
		now: time.Now,
	}
	reg.MustRegister(m.runs, m.lastRun, m.lastSuccess, m.lastOK)
	return m
}

// Ran records a finished run of the job name; err nil is a success.
func (m *JobMetrics) Ran(name string, err error) {
	if m == nil {
		return
	}
	now := float64(m.now().UnixNano()) / 1e9
	m.lastRun.WithLabelValues(name).Set(now)
	if err != nil {
		m.runs.WithLabelValues(name, "failure").Inc()
		m.lastOK.WithLabelValues(name).Set(0)
		return
	}
	m.runs.WithLabelValues(name, "success").Inc()
	m.lastSuccess.WithLabelValues(name).Set(now)
	m.lastOK.WithLabelValues(name).Set(1)
}

// The recorders of a Collector, nil while their group is off.

func (c *Collector) DB() *DBMetrics {
	if c == nil {
		return nil
	}
	return c.db
}

func (c *Collector) Auth() *AuthMetrics {
	if c == nil {
		return nil
	}
	return c.auth
}

func (c *Collector) Jobs() *JobMetrics {
	if c == nil {
		return nil
	}
	return c.jobs
}
