package metrics

import (
	"math"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/neodeskapp/neopbx/neopbx-server/timesync"
)

// ClockMetrics is what the clock check found last.
type ClockMetrics struct {
	offset, ok prometheus.Gauge
}

// newClockMetrics starts at NaN: before the first answer nothing is known,
// and a 0 would read as a clock that is exactly right.
func newClockMetrics(reg prometheus.Registerer) *ClockMetrics {
	m := &ClockMetrics{
		offset: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "neopbx_clock_offset_milliseconds",
			Help: "The time server's clock minus this server's, positive when this one is behind; NaN while no time server answered",
		}),
		ok: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "neopbx_clock_ok",
			Help: "1 while the clock is within the largest offset (NEOPBX_NTP_MAX_SKEW_MS), or no time server answered and the operating system keeps it right; 0 while it is further off; NaN while neither says anything",
		}),
	}
	m.offset.Set(math.NaN())
	m.ok.Set(math.NaN())
	reg.MustRegister(m.offset, m.ok)
	return m
}

// Clock returns the clock check's recorder, nil without a Collector.
func (c *Collector) Clock() *ClockMetrics {
	if c == nil {
		return nil
	}
	return c.clock
}

// Checked records a check's result.
func (m *ClockMetrics) Checked(st timesync.Status) {
	if m == nil {
		return
	}
	offset, ok := math.NaN(), math.NaN()
	if st.OffsetKnown() {
		offset = float64(st.OffsetMS)
	}
	switch st.State() {
	case timesync.StateOK:
		ok = 1
	case timesync.StateWrong:
		ok = 0
	}
	m.offset.Set(offset)
	m.ok.Set(ok)
}
