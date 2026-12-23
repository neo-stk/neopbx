// Package metrics is the server's Prometheus exposition, built on
// prometheus/client_golang. A Collector has its own registry.
//
// A Collector always has neopbx_uptime_seconds and neopbx_build_info.
// The groups of Settings add the rest: go_* and process_* (Runtime), and
// the recorders of the other groups, which are nil while their group is
// off. Every recorder method is safe to call on nil, so the code that
// records does not check the switches.
package metrics

import (
	"io"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/prometheus/common/expfmt"
)

// Settings say which groups of metrics a Collector has.
type Settings struct {
	Runtime bool // go_* and process_*
	HTTP    bool // neopbx_http_*
	DB      bool // neopbx_db_*
	Auth    bool // neopbx_auth_*
	Events  bool // neopbx_events_*
	Jobs    bool // neopbx_job_*
	// Asterisk is neopbx_asterisk_*: the link to Asterisk.
	Asterisk bool
	// TLS is neopbx_tls_* and neopbx_acme_*: the certificate in use and
	// the ACME orders.
	TLS bool
	// HTTPBuckets are the bounds of the HTTP latency histogram (seconds);
	// nil is DefaultHTTPBuckets.
	HTTPBuckets []float64
	// Version is the build's version, the label of neopbx_build_info.
	Version string
}

// DefaultHTTPBuckets are the HTTP latency buckets without a setting.
var DefaultHTTPBuckets = prometheus.DefBuckets

// AllOn are Settings with every group on: the default.
func AllOn() Settings {
	return Settings{Runtime: true, HTTP: true, DB: true, Auth: true, Events: true, Jobs: true, Asterisk: true, TLS: true}
}

// Collector is the metrics of one target.
type Collector struct {
	startTime time.Time
	settings  Settings
	reg       *prometheus.Registry

	// The recorders, nil while their group is off
	http *HTTPMetrics
	db   *DBMetrics
	auth *AuthMetrics
	jobs *JobMetrics
	ast  *AsteriskMetrics
	sip  *SIPSocketMetrics
	tls  *TLSMetrics

	clock *ClockMetrics
	// standby reads how the last sync of a standby server went
	standby atomic.Pointer[func() (ok, known bool)]
}

// New returns a Collector with the groups that s switches on.
func New(s Settings) *Collector {
	c := &Collector{startTime: time.Now(), settings: s, reg: prometheus.NewRegistry()}
	c.reg.MustRegister(prometheus.NewGaugeFunc(prometheus.GaugeOpts{
		Name: "neopbx_uptime_seconds",
		Help: "Server uptime in seconds",
	}, func() float64 { return time.Since(c.startTime).Seconds() }))
	version := s.Version
	if version == "" {
		version = "unknown"
	}
	info := prometheus.NewGauge(prometheus.GaugeOpts{
		Name:        "neopbx_build_info",
		Help:        "The running NeoPBX build; always 1",
		ConstLabels: prometheus.Labels{"version": version},
	})
	info.Set(1)
	c.reg.MustRegister(info)
	c.clock = newClockMetrics(c.reg)
	c.reg.MustRegister(newStandbyGauge(c))
	if s.Runtime {
		c.reg.MustRegister(
			collectors.NewGoCollector(),
			collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		)
	}
	if s.HTTP {
		c.http = newHTTPMetrics(c.reg, s.HTTPBuckets)
	}
	if s.DB {
		c.db = newDBMetrics(c.reg)
	}
	if s.Auth {
		c.auth = newAuthMetrics(c.reg)
	}
	if s.Jobs {
		c.jobs = newJobMetrics(c.reg)
	}
	if s.Asterisk {
		c.ast = newAsteriskMetrics(c.reg)
		c.sip = newSIPSocketMetrics(c.reg)
	}
	if s.TLS {
		c.tls = newTLSMetrics(c.reg)
	}
	return c
}

// NewCollector returns a Collector with every group on.
func NewCollector() *Collector { return New(AllOn()) }

// Settings returns the groups the Collector was made with.
func (c *Collector) Settings() Settings { return c.settings }

// Registry is the Collector's registry, for collectors of other packages.
func (c *Collector) Registry() *prometheus.Registry { return c.reg }

// Handler serves the metrics in the Prometheus text format. It does not
// check who asks: the callers put their access rules in front of it.
func (c *Collector) Handler() http.Handler {
	return promhttp.HandlerFor(c.reg, promhttp.HandlerOpts{ErrorHandling: promhttp.ContinueOnError})
}

// WritePrometheus writes every metric in the Prometheus text format.
func (c *Collector) WritePrometheus(w io.Writer) error {
	families, err := c.reg.Gather()
	enc := expfmt.NewEncoder(w, expfmt.NewFormat(expfmt.TypeTextPlain))
	for _, f := range families {
		if encErr := enc.Encode(f); encErr != nil {
			return encErr
		}
	}
	return err
}
