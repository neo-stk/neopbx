package metrics

import (
	"math"
	"testing"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/neodeskapp/neopbx/neopbx-server/timesync"
)

// The operating system vouches for the clock without an offset: a 0 in its
// place would read as a clock that a time server found exactly right.
func TestTheClocksOffsetIsOnlyShownWhenATimeServerAnswered(t *testing.T) {
	reg := prometheus.NewRegistry()
	m := newClockMetrics(reg)
	nan := math.NaN()
	for _, tc := range []struct {
		name       string
		st         timesync.Status
		offset, ok float64
	}{
		{"wrong", timesync.Status{NTPServer: "ntp.example", Stratum: 2, OffsetMS: -62000}, -62000, 0},
		{"the operating system's word", timesync.Status{NTPServer: "os", Synced: true}, nan, 1},
		{"exactly right", timesync.Status{NTPServer: "ntp.example", Stratum: 2, Synced: true}, 0, 1},
		{"no answer", timesync.Status{}, nan, nan},
	} {
		m.Checked(tc.st)
		families, err := reg.Gather()
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]float64{}
		for _, f := range families {
			got[f.GetName()] = f.GetMetric()[0].GetGauge().GetValue()
		}
		for name, want := range map[string]float64{"neopbx_clock_offset_milliseconds": tc.offset, "neopbx_clock_ok": tc.ok} {
			if v, has := got[name]; !has || v != want && !(math.IsNaN(v) && math.IsNaN(want)) {
				t.Errorf("%s: %s is %v, want %v", tc.name, name, v, want)
			}
		}
	}
}
