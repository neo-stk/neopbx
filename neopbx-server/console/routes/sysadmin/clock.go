package sysadmin

import (
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
)

// Clock is GET /api/system/clock: what the clock check found last.
type Clock struct {
	// State is ok, wrong, unknown or off (the timesync.State constants).
	State string `json:"state"`
	// OffsetMS is the time server's clock minus this server's, null while
	// no time server answered.
	OffsetMS *int64 `json:"offset_ms"`
	// MaxOffsetMS is the largest offset that still counts as right.
	MaxOffsetMS int64 `json:"max_offset_ms"`
	// TimeServer is the one that answered, or null.
	TimeServer *string     `json:"time_server"`
	CheckedAt  *httpx.Time `json:"checked_at"`
}

func (h *handlers) getClock(w http.ResponseWriter, r *http.Request) {
	st := h.d.Clock.GetStatus()
	out := Clock{State: h.d.Clock.State(), MaxOffsetMS: st.MaxSkewMS, CheckedAt: routeutil.TimeOrNil(st.LastCheckAt.Time)}
	if st.NTPServer != "" {
		out.TimeServer = &st.NTPServer
		// The operating system says only that its clock is synced, not how
		// far it is off
		if st.Stratum > 0 {
			out.OffsetMS = &st.OffsetMS
		}
	}
	kit.OK(w, r, out)
}
