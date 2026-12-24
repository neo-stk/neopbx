// Package system holds the routes of the server itself: the health check,
// the API description and the Prometheus metrics.
package system

import (
	"context"
	"io"
	"net/http"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/metrics"
	"github.com/neodeskapp/neopbx/neopbx-server/openapi"
)

// MetricsPath is where the server serves its metrics.
const MetricsPath = "/metrics"

// healthTimeout is how long the health check waits for the database.
const healthTimeout = 3 * time.Second

type handlers struct {
	d *kit.Deps
}

// Register adds the group's routes. GET /metrics exists only when the
// metrics are on (Deps.Metrics).
func Register(d *kit.Deps) {
	h := &handlers{d: d}
	d.Router.Get("/api/health", h.health)
	d.Router.Get("/api/openapi.json", h.openAPI)
	if d.Metrics != nil {
		d.Router.Get(MetricsPath, h.metrics, h.metricsGate, d.RequirePermission("metrics.view"))
	}
}

type health struct {
	Status string `json:"status"`
	// Product is always "neopbx": the desktop app and the browser
	// extension check with it that an address is a NeoPBX server.
	Product        string `json:"product"`
	Version        string `json:"version"`
	StoreReachable bool   `json:"store_reachable"`
	// Asterisk is "connected", "disconnected" or "off". The server serves
	// without Asterisk, so it does not change the status.
	Asterisk string `json:"asterisk"`
	// Clock is "ok", "wrong", "unknown" (no time server answered yet) or
	// "off" (NEOPBX_TIMESYNC). A wrong clock does not change the status:
	// a restart would not set it right.
	Clock string `json:"clock"`
}

// health answers GET /api/health: 200 when the database answers, 503 when
// it does not. It names the state of the link to Asterisk and the clock's
// state and nothing more about them. While an update is not through it
// answers 503 to everyone but the server's own check.
func (h *handlers) health(w http.ResponseWriter, r *http.Request) {
	if h.d.StartCheck.Holds(r) {
		kit.FailCode(w, r, http.StatusServiceUnavailable, "The update is not finished yet.", "update_unfinished")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), healthTimeout)
	defer cancel()
	if h.d.Store == nil || h.d.Store.Ping(ctx) != nil {
		logging.Logf("health", "WARN: the database does not answer")
		msg := kit.T(r, "api_errors.store_unreachable", nil)
		if msg == "api_errors.store_unreachable" {
			msg = "The database does not answer."
		}
		kit.FailCode(w, r, http.StatusServiceUnavailable, msg, "store_unreachable")
		return
	}
	asterisk := "off"
	if h.d.PBX != nil {
		asterisk = "disconnected"
		if h.d.PBX.Connected() {
			asterisk = "connected"
		}
	}
	kit.OK(w, r, health{Status: "ok", Product: "neopbx", Version: h.d.Version, StoreReachable: true, Asterisk: asterisk, Clock: h.d.Clock.State()})
}

// openAPI answers GET /api/openapi.json: the description with the running
// version, without the answer envelope.
func (h *handlers) openAPI(w http.ResponseWriter, r *http.Request) {
	body, err := openapi.WithVersion(h.d.Version)
	if err != nil {
		kit.FailCode(w, r, http.StatusInternalServerError, "The API description could not be read.", "internal")
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	kit.JSONBytes(w, r, http.StatusOK, body)
}

// metricsGate lets a caller straight to the metrics that the settings let
// in without an account (NEOPBX_METRICS_PUBLIC, the address list, the
// token); everyone else goes on to the permission guard. A scraper that
// is not signed in gets 401 as text with how to get in, not the answer
// envelope, so Prometheus reports it plainly.
func (h *handlers) metricsGate(next http.Handler) http.Handler {
	c := h.d.Config
	access := metrics.Access{Public: c.MetricsPublic, Allowlist: c.MetricsAllowlist, Token: c.MetricsToken}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if access.Allows(r, kit.ClientIP(r)) {
			h.metrics(w, r)
			return
		}
		if kit.Who(r) == nil {
			w.Header().Set("WWW-Authenticate", `Bearer realm="NeoPBX metrics"`)
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, "Sign-in required: send NEOPBX_METRICS_TOKEN or an API token with metrics.view as a bearer token\n")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (h *handlers) metrics(w http.ResponseWriter, r *http.Request) {
	h.d.Metrics.Handler().ServeHTTP(w, r)
}
