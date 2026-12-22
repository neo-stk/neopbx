package metrics

import "github.com/prometheus/client_golang/prometheus"

// SIPSocketMetrics are the web callers' SIP sockets the server carries to
// Asterisk's WebSocket transport (console/sipws). They belong to the
// Asterisk group.
type SIPSocketMetrics struct {
	open     prometheus.Gauge
	messages *prometheus.CounterVec
	bytes    *prometheus.CounterVec
	refused  *prometheus.CounterVec
	closed   *prometheus.CounterVec
}

func newSIPSocketMetrics(reg prometheus.Registerer) *SIPSocketMetrics {
	m := &SIPSocketMetrics{
		open: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "neopbx_asterisk_ws_sockets",
			Help: "Web callers' SIP sockets the server carries to Asterisk now",
		}),
		messages: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "neopbx_asterisk_ws_messages_total",
			Help: "SIP messages carried between web callers and Asterisk, by direction (to_asterisk, to_browser)",
		}, []string{"direction"}),
		bytes: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "neopbx_asterisk_ws_bytes_total",
			Help: "Bytes of the SIP messages carried between web callers and Asterisk, by direction",
		}, []string{"direction"}),
		refused: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "neopbx_asterisk_ws_refused_total",
			Help: "SIP sockets refused before they carried anything, by reason (signed_out, device, unavailable)",
		}, []string{"reason"}),
		closed: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "neopbx_asterisk_ws_closed_total",
			Help: "SIP sockets that ended after they opened, by reason (browser, heartbeat, asterisk, replaced, signed_out, device, refused_message, rate, too_big, server)",
		}, []string{"reason"}),
	}
	reg.MustRegister(m.open, m.messages, m.bytes, m.refused, m.closed)
	return m
}

// SIPSockets is the recorder of the web callers' SIP sockets, nil while
// the Asterisk group is off.
func (c *Collector) SIPSockets() *SIPSocketMetrics {
	if c == nil {
		return nil
	}
	return c.sip
}

// Opened counts a socket that started to carry messages.
func (m *SIPSocketMetrics) Opened() {
	if m == nil {
		return
	}
	m.open.Inc()
}

// Closed counts a socket that ended, with why.
func (m *SIPSocketMetrics) Closed(reason string) {
	if m == nil {
		return
	}
	m.open.Dec()
	m.closed.WithLabelValues(reason).Inc()
}

// Refused counts a socket refused before it carried anything.
func (m *SIPSocketMetrics) Refused(reason string) {
	if m == nil {
		return
	}
	m.refused.WithLabelValues(reason).Inc()
}

// Message counts one message and its bytes in a direction.
func (m *SIPSocketMetrics) Message(direction string, size int) {
	if m == nil {
		return
	}
	m.messages.WithLabelValues(direction).Inc()
	m.bytes.WithLabelValues(direction).Add(float64(size))
}

// MessagesFor, ClosedFor and RefusedFor are the counters of one label, for
// tests.
func (m *SIPSocketMetrics) MessagesFor(direction string) prometheus.Counter {
	return m.messages.WithLabelValues(direction)
}

// ClosedFor is the counter of sockets closed for a reason.
func (m *SIPSocketMetrics) ClosedFor(reason string) prometheus.Counter {
	return m.closed.WithLabelValues(reason)
}

// RefusedFor is the counter of sockets refused for a reason.
func (m *SIPSocketMetrics) RefusedFor(reason string) prometheus.Counter {
	return m.refused.WithLabelValues(reason)
}
