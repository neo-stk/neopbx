// Package pbx holds the routes of the server's link to Asterisk: its
// status, an apply of the configuration now, and a restart of Asterisk.
//
// Every route asks for the permission server.config (the system admin's
// settings permission) through kit's permission guard, so the route
// table and openapi.json name it. A request without a session or token
// gets 401, one without the permission 403. Every change writes an
// audit entry.
package pbx

import (
	"errors"
	"net/http"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	link "github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// Permission is what every route of the group asks for.
const Permission = "server.config"

type handlers struct {
	d *kit.Deps
	// steppedUp reports whether the request may restart at once (decision
	// P26): an API token may, a browser session only after a step-up. nil
	// without accounts.
	steppedUp func(r *http.Request) bool
}

// Register adds the group's routes. a is the sign-in service, nil on a
// server without a store.
func Register(d *kit.Deps, a *authn.Service) {
	h := &handlers{d: d}
	if a != nil {
		h.steppedUp = a.SessionSteppedUp
	}
	guard := d.RequirePermission(Permission)
	d.Router.Get("/api/pbx/status", h.status, guard)
	d.Router.Post("/api/pbx/apply", h.apply, guard)
	d.Router.Post("/api/pbx/restart", h.restart, guard)
}

// audit writes an audit entry for a change of state, with the action
// written literally at each call.
func (h *handlers) audit(r *http.Request, action string, details map[string]any) {
	if h.d.Store == nil {
		return
	}
	_ = auditlog.Write(r.Context(), h.d.Store, authn.Actor(r), auditlog.Entry{Action: action, TargetType: "asterisk", Details: details})
}

type statusAnswer struct {
	Enabled           bool             `json:"enabled"`
	Link              *linkAnswer      `json:"link"`
	Asterisk          *asteriskAnswer  `json:"asterisk"`
	Config            *configAnswer    `json:"config"`
	Restart           *restartAnswer   `json:"restart"`
	RegisteredDevices int              `json:"registered_devices"`
	ActiveCalls       int              `json:"active_calls"`
	Emergency         *emergencyAnswer `json:"emergency"`
	// EmergencyClashes are the internal numbers and dial codes that call
	// the emergency services when dialled, as Admin Home lists them, for
	// administrators who use the command line (P153b).
	EmergencyClashes clashesAnswer `json:"emergency_clashes"`
}

type clashesAnswer struct {
	Numbers   []calling.NumberClash   `json:"numbers"`
	DialCodes []calling.DialCodeClash `json:"dial_codes"`
}

// emergencyAnswer is the first trunk the failsafe tries for an emergency
// call, and whether it can send the emergency caller ID.
type emergencyAnswer struct {
	TrunkID         *string `json:"trunk_id"`
	CarriesCallerID bool    `json:"carries_caller_id"`
}

type linkAnswer struct {
	Connected  bool       `json:"connected"`
	Since      httpx.Time `json:"since"`
	Reconnects int64      `json:"reconnects"`
	Error      *string    `json:"error"`
}

type asteriskAnswer struct {
	Version       string       `json:"version"`
	StartedAt     httpx.Time   `json:"started_at"`
	ReloadedAt    httpx.Time   `json:"reloaded_at"`
	UptimeSeconds int64        `json:"uptime_seconds"`
	Build         *buildAnswer `json:"build"`
	// ExpectedLevel is the level of NeoPBX's Asterisk build this server
	// expects.
	ExpectedLevel int `json:"expected_level"`
}

// buildAnswer is the build the server read from Asterisk at the connect.
type buildAnswer struct {
	// Level is NeoPBX's level of the build, 0 for any other build.
	Level int `json:"level"`
	// Recipe is the recipe's tag of NeoPBX's build; null for another.
	Recipe *string `json:"recipe"`
	// User is the build user Asterisk names; null when it names none.
	User *string `json:"user"`
	// Expected is whether it is the build this server expects.
	Expected bool `json:"expected"`
}

type configAnswer struct {
	Folder              string        `json:"folder"`
	NATMediaWarning     *string       `json:"nat_media_warning"`
	Revision            *string       `json:"revision"`
	AppliedAt           httpx.Time    `json:"applied_at"`
	MatchesDisk         *bool         `json:"matches_disk"`
	Drift               []driftAnswer `json:"drift"`
	LastError           *errorAnswer  `json:"last_error"`
	ReloadPending       []string      `json:"reload_pending"`
	LoginChangesPending int           `json:"login_changes_pending,omitempty"`
}

type driftAnswer struct {
	File string `json:"file"`
	// Kind is "changed" (edited by hand) or "missing" (removed).
	Kind string `json:"kind"`
}

type errorAnswer struct {
	Code    string     `json:"code"`
	Message string     `json:"message"`
	Detail  string     `json:"detail"`
	At      httpx.Time `json:"at"`
}

type restartAnswer struct {
	Needed      bool       `json:"needed"`
	Files       []string   `json:"files"`
	Since       httpx.Time `json:"since"`
	Scheduled   *string    `json:"scheduled"`
	ScheduledAt httpx.Time `json:"scheduled_at"`
}

// status answers GET /api/pbx/status.
func (h *handlers) status(w http.ResponseWriter, r *http.Request) {
	st := h.d.PBX.Status(r.Context())
	clashes, err := h.emergencyClashes(r)
	if err != nil {
		routeutil.Internal(w, r, "emergency clashes", err)
		return
	}
	if !st.Enabled {
		kit.OK(w, r, statusAnswer{EmergencyClashes: clashes})
		return
	}
	out := statusAnswer{
		EmergencyClashes: clashes,
		Enabled:          true,
		Link: &linkAnswer{
			Connected:  st.Connected,
			Since:      httpx.TimeOf(st.Since),
			Reconnects: st.Reconnects,
		},
		Config: &configAnswer{
			Folder:              st.Config.Folder,
			AppliedAt:           httpx.TimeOf(st.Config.AppliedAt),
			Drift:               []driftAnswer{},
			ReloadPending:       append([]string{}, st.Config.ReloadPending...),
			LoginChangesPending: st.Config.LoginPending,
		},
		Restart: &restartAnswer{
			Needed:      st.Restart.Needed,
			Files:       append([]string{}, st.Restart.Files...),
			Since:       httpx.TimeOf(st.Restart.Since),
			ScheduledAt: httpx.TimeOf(st.Restart.ScheduledAt),
		},
		RegisteredDevices: st.RegisteredDevices,
		ActiveCalls:       st.ActiveCalls,
	}
	if st.LinkError != "" {
		out.Link.Error = &st.LinkError
	}
	if a := st.Asterisk; a != nil {
		out.Asterisk = &asteriskAnswer{
			Version:       a.Version,
			StartedAt:     httpx.TimeOf(a.StartedAt),
			ReloadedAt:    httpx.TimeOf(a.ReloadedAt),
			ExpectedLevel: link.ExpectedAsteriskLevel,
		}
		if b := a.Build; b != nil {
			out.Asterisk.Build = &buildAnswer{Level: b.Level, Expected: !b.Outdated()}
			if b.Ref != "" {
				out.Asterisk.Build.Recipe = &b.Ref
			}
			if b.User != "" {
				out.Asterisk.Build.User = &b.User
			}
		}
		if !a.StartedAt.IsZero() {
			out.Asterisk.UptimeSeconds = max(int64(time.Since(a.StartedAt)/time.Second), 0)
		}
	}
	if st.Config.NATMediaWarning {
		message := kit.T(r, "server.pbx.nat_media_warning", nil)
		out.Config.NATMediaWarning = &message
	}
	if st.Config.Revision != "" {
		out.Config.Revision = &st.Config.Revision
	}
	if st.Config.Checked {
		matches := st.Config.MatchesDisk
		out.Config.MatchesDisk = &matches
		for _, c := range st.Config.Drift {
			kind := c.Kind
			if kind == "added" {
				kind = "missing"
			}
			out.Config.Drift = append(out.Config.Drift, driftAnswer{File: c.File, Kind: kind})
		}
	}
	if e := st.Config.LastError; e != nil {
		out.Config.LastError = &errorAnswer{Code: e.Code, Message: ApplyErrorText(r, e.Code), Detail: e.Detail, At: httpx.TimeOf(e.At)}
	}
	if e := st.Emergency; e != nil {
		out.Emergency = &emergencyAnswer{CarriesCallerID: e.CarriesCallerID}
		if e.TrunkID != "" {
			id := e.TrunkID
			out.Emergency.TrunkID = &id
		}
	}
	if st.Restart.Scheduled != "" {
		when := string(st.Restart.Scheduled)
		out.Restart.Scheduled = &when
	}
	kit.OK(w, r, out)
}

// ApplyErrorText is the sentence for people that goes with an apply
// error's code.
func ApplyErrorText(r *http.Request, code string) string {
	switch code {
	case link.ErrCodeSource:
		return kit.T(r, "api_errors.pbx_source_failed", nil)
	case link.ErrCodeInvalid:
		return kit.T(r, "api_errors.pbx_config_invalid", nil)
	case link.ErrCodeWrite:
		return kit.T(r, "api_errors.pbx_write_failed", nil)
	case link.ErrCodeLoginPending:
		return kit.T(r, "api_errors.pbx_login_pending", nil)
	default:
		return kit.T(r, "api_errors.pbx_reload_failed", nil)
	}
}

// off answers a write while the server runs without Asterisk.
func off(w http.ResponseWriter, r *http.Request) {
	kit.FailCode(w, r, http.StatusConflict, kit.T(r, "api_errors.pbx_asterisk_off", nil), "asterisk_off")
}

type changeAnswer struct {
	File string `json:"file"`
	// Kind is "added" or "changed".
	Kind string `json:"kind"`
}

type applyAnswer struct {
	Revision      string         `json:"revision"`
	Changes       []changeAnswer `json:"changes"`
	Reloaded      []string       `json:"reloaded"`
	RestartNeeded bool           `json:"restart_needed"`
	RestartFiles  []string       `json:"restart_files"`
}

// apply answers POST /api/pbx/apply: build, write and reload now.
func (h *handlers) apply(w http.ResponseWriter, r *http.Request) {
	if h.d.PBX == nil {
		off(w, r)
		return
	}
	res, err := h.d.PBX.Apply(r.Context())
	var ae *link.ApplyError
	switch {
	case errors.As(err, &ae):
		h.audit(r, "pbx.config_apply_failed", map[string]any{"error": ae.Code})
		status := http.StatusInternalServerError
		switch ae.Code {
		case link.ErrCodeInvalid:
			status = http.StatusUnprocessableEntity
		case link.ErrCodeSource, link.ErrCodeLoginPending:
			status = http.StatusServiceUnavailable
		case link.ErrCodeReload:
			status = http.StatusBadGateway
		}
		kit.FailCode(w, r, status, ApplyErrorText(r, ae.Code), ae.Code)
		return
	case err != nil:
		kit.FailCode(w, r, http.StatusServiceUnavailable, kit.T(r, "api_errors.pbx_busy", nil), "busy")
		return
	}
	out := applyAnswer{
		Revision:      res.Revision,
		Changes:       []changeAnswer{},
		Reloaded:      append([]string{}, res.Reloaded...),
		RestartNeeded: res.RestartNeeded,
		RestartFiles:  append([]string{}, res.RestartFiles...),
	}
	for _, c := range res.Changes {
		out.Changes = append(out.Changes, changeAnswer{File: c.File, Kind: c.Kind})
	}
	if len(res.Changes) > 0 {
		h.audit(r, "pbx.config_applied", map[string]any{"revision": res.Revision, "files": len(res.Changes)})
	}
	kit.OK(w, r, out)
}

type restartRequest struct {
	When string `json:"when"`
}

// accepted is the answer envelope of a 202.
type accepted struct {
	Success bool `json:"success"`
	Data    any  `json:"data"`
}

type restartRequested struct {
	When        string     `json:"when"`
	RequestedAt httpx.Time `json:"requested_at"`
}

// restart answers POST /api/pbx/restart.
func (h *handlers) restart(w http.ResponseWriter, r *http.Request) {
	if h.d.PBX == nil {
		off(w, r)
		return
	}
	var req restartRequest
	if !kit.Bind(w, r, &req) {
		return
	}
	when := link.RestartWhen(req.When)
	if when != link.RestartWhenIdle && when != link.RestartNow {
		kit.FailCode(w, r, http.StatusBadRequest, kit.T(r, "api_errors.pbx_invalid_when", nil), "invalid_when")
		return
	}
	// "now" ends every call: a person in the browser proves the password
	// again first, a token made for scripts does not have to.
	if when == link.RestartNow && h.steppedUp != nil && !h.steppedUp(r) {
		kit.FailCode(w, r, http.StatusForbidden, kit.T(r, "api_errors.step_up_required", nil), "step_up_required")
		return
	}
	at := time.Now()
	err := h.d.PBX.Restart(r.Context(), when)
	switch {
	case errors.Is(err, link.ErrNotRunning):
		kit.FailCode(w, r, http.StatusServiceUnavailable, kit.T(r, "api_errors.pbx_asterisk_not_running", nil), "asterisk_not_running")
		return
	case err != nil:
		kit.FailCode(w, r, http.StatusBadGateway, kit.T(r, "api_errors.pbx_restart_failed", nil), "restart_failed")
		return
	}
	h.audit(r, "pbx.restart_requested", map[string]any{"when": string(when)})
	kit.JSON(w, r, http.StatusAccepted, accepted{Success: true, Data: restartRequested{When: string(when), RequestedAt: httpx.TimeOf(at)}})
}

// emergencyClashes reads the server's internal numbers and dial codes
// that call the emergency services when dialled.
func (h *handlers) emergencyClashes(r *http.Request) (clashesAnswer, error) {
	ctx := r.Context()
	q := h.d.Store
	numbers, err := calling.NumberClashes(ctx, q)
	if err != nil {
		return clashesAnswer{}, err
	}
	plan, err := calling.Plan(ctx, q)
	if err != nil {
		return clashesAnswer{}, err
	}
	codes, err := calling.FeatureCodeClashes(ctx, q, plan)
	if err != nil {
		return clashesAnswer{}, err
	}
	return clashesAnswer{Numbers: numbers, DialCodes: codes}, nil
}
