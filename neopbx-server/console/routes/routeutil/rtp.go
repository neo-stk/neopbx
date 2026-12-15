package routeutil

import (
	"context"
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
)

// RTPCallsCarried is how many calls the audio port range in force carries
// at once (config.RTPCallsCarried over the saved settings); ok is false on
// a server without a configuration, where nothing is checked.
func RTPCallsCarried(ctx context.Context, d *kit.Deps) (calls int, ok bool, err error) {
	if d.Config == nil {
		return 0, false, nil
	}
	saved, err := d.Store.AllConfig(ctx)
	if err != nil {
		return 0, false, err
	}
	cfg, _ := d.Config.Reload(saved)
	if cfg == nil {
		return 0, false, nil
	}
	return config.RTPCallsCarried(cfg.RTPPortStart, cfg.RTPPortEnd), true, nil
}

// CallLimitPastRTP answers 400 call_limit_past_rtp_range and reports true
// when an enabled trunk or bridge with the call limit would bring the call
// limits of all of them past what the audio port range carries (decision
// P96). exceptTrunk and exceptBridge leave out its saved self.
func CallLimitPastRTP(w http.ResponseWriter, r *http.Request, d *kit.Deps, enabled bool, limit int, exceptTrunk, exceptBridge int64) bool {
	if !enabled || limit <= 0 {
		return false
	}
	ctx := r.Context()
	carried, ok, err := RTPCallsCarried(ctx, d)
	if err != nil {
		Internal(w, r, "audio port range", err)
		return true
	}
	if !ok {
		return false
	}
	others, err := calling.CallLimitsTotal(ctx, d.Store, exceptTrunk, exceptBridge)
	if err != nil {
		Internal(w, r, "call limits", err)
		return true
	}
	if others+limit <= carried {
		return false
	}
	kit.FailCode(w, r, http.StatusBadRequest, kit.T(r, "api_errors.call_limit_past_rtp_range",
		kit.Vars{"calls": carried, "limits": others + limit}), "call_limit_past_rtp_range")
	return true
}
