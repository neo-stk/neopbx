package metrics

import (
	"math"

	"github.com/prometheus/client_golang/prometheus"
)

// newStandbyGauge says how a standby server's last sync went. It asks at each
// scrape, so it follows a server whose role changes.
func newStandbyGauge(c *Collector) prometheus.Collector {
	return prometheus.NewGaugeFunc(prometheus.GaugeOpts{
		Name: "neopbx_standby_sync_ok",
		Help: "1 when this standby server's last sync with the active server's backups worked, 0 when it failed; NaN on a server that is no standby and before the first sync",
	}, func() float64 {
		read := c.standby.Load()
		if read == nil {
			return math.NaN()
		}
		ok, known := (*read)()
		switch {
		case !known:
			return math.NaN()
		case ok:
			return 1
		}
		return 0
	})
}

// ReadStandby gives the Collector what tells whether the last sync worked;
// known is false while there is nothing to tell.
func (c *Collector) ReadStandby(read func() (ok, known bool)) {
	if c != nil {
		c.standby.Store(&read)
	}
}
