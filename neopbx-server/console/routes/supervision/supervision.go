// Package supervision holds the routes of the call centre's live tools
// (docs/supervisor.md): listen, whisper and barge on a live call, the
// supervisors of a queue and their live queue monitor, the wallboards
// with their kiosk links, and the receptionist's switchboard.
//
// A record outside the departments a permission reaches answers 404.
package supervision

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/monitor"
	"github.com/neodeskapp/neopbx/neopbx-server/queues/queuestore"
	"github.com/neodeskapp/neopbx/neopbx-server/supervisor"
)

type handlers struct {
	d *kit.Deps
	s *supervisor.Service
}

// Register adds the group's routes.
func Register(d *kit.Deps, a *authn.Service) {
	if d.Supervisor == nil || d.Queues == nil {
		return
	}
	h := &handlers{d: d, s: d.Supervisor}
	d.Router.Post("/api/calls/{id}/monitor", h.startMonitor, d.RequireAuth, routeutil.NoCallsAs)
	d.Router.Post("/api/calls/{id}/divert", h.divert, d.RequireAuth)
	d.Router.Get("/api/monitor/sessions", h.sessions, d.RequireAuth)
	d.Router.Patch("/api/monitor/sessions/{id}", h.setSessionMode, d.RequireAuth)
	d.Router.Delete("/api/monitor/sessions/{id}", h.endSession, d.RequireAuth)
	d.Router.Get("/api/settings/monitor", h.getSettings, d.RequirePermission("server.config"))
	d.Router.Patch("/api/settings/monitor", h.setSettings, d.RequirePermission("server.config"), a.StepUpForSessions)

	d.Router.Get("/api/queues/{id}/supervisors", h.supervisors, d.RequirePermission("queue.view"))
	d.Router.Put("/api/queues/{id}/supervisors", h.setSupervisors, d.RequirePermission("queue.edit"))
	d.Router.Get("/api/supervisor/live", h.liveBoard, d.RequireAuth)
	d.Router.Get("/api/supervisor/live/people", h.livePeople, d.RequireAuth)
	d.Router.Get("/api/supervisor/queues", h.monitorQueues, d.RequireAuth)
	d.Router.Get("/api/supervisor/queues/{id}", h.monitorQueue, d.RequireAuth)
	d.Router.Patch("/api/supervisor/queues/{id}/agents/{extension_id}", h.setAgent, d.RequireAuth)

	d.Router.Get("/api/wallboards", h.listWallboards, d.RequireAuth)
	d.Router.Post("/api/wallboards", h.createWallboard, d.RequirePermission("queue.edit"))
	d.Router.Get("/api/wallboards/{id}", h.getWallboard, d.RequireAuth)
	d.Router.Patch("/api/wallboards/{id}", h.updateWallboard, d.RequirePermission("queue.edit"))
	d.Router.Delete("/api/wallboards/{id}", h.deleteWallboard, d.RequirePermission("queue.edit"))
	d.Router.Get("/api/wallboards/{id}/live", h.wallboardLive, d.RequireAuth)
	d.Router.Post("/api/wallboards/{id}/kiosk-link", h.newKioskLink, d.RequirePermission("queue.edit"), a.StepUpForSessions)
	d.Router.Delete("/api/wallboards/{id}/kiosk-link", h.revokeKioskLink, d.RequirePermission("queue.edit"))
	d.Router.Get("/api/kiosk/wallboard", h.kioskBoard)

	d.Router.Get("/api/switchboard", h.switchboard, d.RequireAuth)

	d.Router.Get("/api/me/queue-missed", h.queueMissed, d.RequireAuth)
	d.Router.Post("/api/me/queue-missed/{call_id}/handled", h.queueMissedHandled, d.RequireAuth)
}

// fail answers a refusal of the store with its code, anything else as 500.
func fail(w http.ResponseWriter, r *http.Request, where string, err error) {
	if p, ok := calling.AsProblem(err); ok {
		routeutil.Fail(w, r, p.Status, "api_errors."+p.Code, p.Code)
		return
	}
	routeutil.Internal(w, r, where, err)
}

func idText(id int64) string { return strconv.FormatInt(id, 10) }

func audit(r *http.Request, tx *store.Tx, e auditlog.Entry) error {
	return auditlog.Write(r.Context(), tx, authn.Actor(r), e)
}

// own returns the signed-in person's extension.
func (h *handlers) own(r *http.Request) (calling.Extension, bool, error) {
	return routeutil.OwnExtension(r, h.d.Store)
}

// mustOwn answers queue_no_extension for a person without an extension.
func (h *handlers) mustOwn(w http.ResponseWriter, r *http.Request) (calling.Extension, bool) {
	x, found, err := h.own(r)
	if err != nil {
		routeutil.Internal(w, r, "extension", err)
		return x, false
	}
	if !found {
		if !routeutil.RefuseTokenNotForSelf(w, r) {
			fail(w, r, "", queuestore.ErrNoExtension)
		}
		return x, false
	}
	return x, true
}

// off answers a request that needs the call engine while it does not run.
func off(w http.ResponseWriter, r *http.Request) {
	kit.FailCode(w, r, http.StatusConflict, kit.T(r, "api_errors.pbx_asterisk_off", nil), "asterisk_off")
}

func callNotFound(w http.ResponseWriter, r *http.Request) {
	routeutil.Fail(w, r, http.StatusNotFound, "api_errors.call_not_found", "call_not_found")
}

// engineFailed answers an engine refusal of a listen-in or divert.
func engineFailed(w http.ResponseWriter, r *http.Request, err error) {
	code := ""
	switch {
	case errors.Is(err, engine.ErrCallNotFound), errors.Is(err, monitor.ErrNotSession):
		callNotFound(w, r)
		return
	case errors.Is(err, monitor.ErrNotRunning), errors.Is(err, engine.ErrStopped):
		off(w, r)
		return
	case errors.Is(err, engine.ErrNoDevice):
		code = "monitor_no_device"
	case errors.Is(err, engine.ErrNotParty):
		code = "call_party_not_found"
	case errors.Is(err, engine.ErrNotPossibleForThisCall):
		code = "not_possible_for_this_call"
	case errors.Is(err, engine.ErrFaxCall):
		code = "call_is_fax"
	case errors.Is(err, engine.ErrNotAnswered):
		code = "call_not_answered"
	case errors.Is(err, engine.ErrMonitorRefused), errors.Is(err, supervisor.ErrNotAllowed):
		code = "monitor_not_allowed"
	case errors.Is(err, supervisor.ErrEmergency):
		code = "monitor_emergency"
	case errors.Is(err, engine.ErrNotWaiting):
		code = "call_not_waiting"
	case errors.Is(err, engine.ErrTransferRefused):
		code = "transfer_refused"
	case errors.Is(err, monitor.ErrReplaced):
		// A later change of the same session came first
		code = "monitor_mode_replaced"
	case errors.Is(err, engine.ErrRecordingNotStopped):
		// A barge the call's recording refuses; the session goes on
		code = "recording_not_stopped"
	default:
		routeutil.Internal(w, r, "engine", err)
		return
	}
	routeutil.Fail(w, r, http.StatusConflict, "api_errors."+code, code)
}
