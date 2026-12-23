// Package callfeatures holds the routes of call parking, conference rooms
// and hot desking: docs/parking.md, docs/conferences.md and
// docs/hot-desking.md describe them. A record outside the departments a
// permission reaches answers 404, as everywhere; every change writes an
// audit entry.
package callfeatures

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/conferences"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/hotdesk"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/parking"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
)

type handlers struct {
	d       *kit.Deps
	a       *authn.Service
	calls   *calling.Store
	parking *parking.Store
	rooms   *conferences.Store
	desks   *hotdesk.Store
}

// Register adds the group's routes.
func Register(d *kit.Deps, a *authn.Service) {
	if d.Calling == nil {
		return
	}
	h := &handlers{d: d, a: a, calls: d.Calling, parking: parking.For(d.Calling), rooms: conferences.For(d.Calling), desks: hotdesk.For(d.Calling)}
	if d.Secret != "" {
		if err := h.rooms.UseSecret(d.Secret); err != nil {
			logging.Logf("callfeatures", "WARN: conference PINs: %v", err)
		}
		if err := h.desks.UseSecret(d.Secret); err != nil {
			logging.Logf("callfeatures", "WARN: hot desking PINs: %v", err)
		}
	}
	h.desks.UseBus(d.Bus)
	h.registerParking()
	h.registerConferences()
	h.registerHotDesk()
}

// fail answers an error: a refusal of a store with its code, anything
// else as 500.
func fail(w http.ResponseWriter, r *http.Request, where string, err error) {
	if p, ok := calling.AsProblem(err); ok {
		routeutil.Fail(w, r, p.Status, "api_errors."+p.Code, p.Code)
		return
	}
	routeutil.Internal(w, r, where, err)
}

// pathID reads the id in the path; a bad one answers like a missing
// record.
func pathID(w http.ResponseWriter, r *http.Request, name string, missing error) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil || id <= 0 {
		fail(w, r, "", missing)
		return 0, false
	}
	return id, true
}

// reach checks a record of a department: one the view permission does not
// reach answers 404, one it reaches but the needed permission does not
// answers 403.
func reach(w http.ResponseWriter, r *http.Request, view, need string, department int64, missing error) bool {
	g := authn.Grants(r)
	if !g.HasIn(view, department) && !g.HasIn(need, department) {
		fail(w, r, "", missing)
		return false
	}
	if !g.HasIn(need, department) {
		routeutil.Forbidden(w, r, need)
		return false
	}
	return true
}

// write runs a change and its audit entry in one transaction, and tells
// the engine and Asterisk after it was committed.
func (h *handlers) write(w http.ResponseWriter, r *http.Request, where string, fn func(tx *store.Tx) error) bool {
	if err := h.d.Store.InTx(r.Context(), fn); err != nil {
		fail(w, r, where, err)
		return false
	}
	h.calls.Changed()
	return true
}

func audit(r *http.Request, tx *store.Tx, e auditlog.Entry) error {
	return auditlog.Write(r.Context(), tx, authn.Actor(r), e)
}

func page[T any](items []T, total, limit, offset int) kit.Page[T] {
	return kit.Page[T]{Items: items, Total: total, Limit: limit, Offset: offset}
}

func idText(id int64) string { return strconv.FormatInt(id, 10) }

func parseID(v string) int64 {
	id, _ := routeutil.ParseID(v)
	return id
}

// engineOf returns the call engine, nil while the server runs without
// Asterisk.
func (h *handlers) engineOf() *engine.Engine {
	if h.d.PBX == nil {
		return nil
	}
	return h.d.PBX.Engine()
}

// off answers a request that needs the call engine while the server runs
// without Asterisk.
func off(w http.ResponseWriter, r *http.Request) {
	kit.FailCode(w, r, http.StatusConflict, kit.T(r, "api_errors.pbx_asterisk_off", nil), "asterisk_off")
}

// ownExtension is the extension of the signed-in account.
func (h *handlers) ownExtension(r *http.Request) (calling.Extension, bool) {
	x, found, err := routeutil.OwnExtension(r, h.d.Store)
	return x, found && err == nil
}

// actor resolves the extension that acts on a call (park, retrieve): one's
// own when asked is empty, another's with call.control in its department.
func (h *handlers) actor(w http.ResponseWriter, r *http.Request, asked string) (calling.Extension, bool) {
	own, isOwn := h.ownExtension(r)
	if asked == "" {
		if !isOwn {
			if !routeutil.RefuseTokenNotForSelf(w, r) {
				fail(w, r, "", calling.ErrExtensionNotFound)
			}
			return calling.Extension{}, false
		}
		return own, true
	}
	id, ok := routeutil.ParseID(asked)
	if !ok {
		fail(w, r, "", calling.ErrExtensionNotFound)
		return calling.Extension{}, false
	}
	if isOwn && own.ID == id {
		return own, true
	}
	x, err := calling.GetExtension(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return calling.Extension{}, false
	}
	if !reach(w, r, "call.view", "call.control", x.DepartmentID, calling.ErrExtensionNotFound) {
		return calling.Extension{}, false
	}
	return x, true
}

// engineFailed answers a refusal of the engine.
func engineFailed(w http.ResponseWriter, r *http.Request, err error) {
	code, status := "", http.StatusConflict
	switch {
	case errors.Is(err, engine.ErrCallNotFound), errors.Is(err, engine.ErrNotParty):
		code, status = "call_not_found", http.StatusNotFound
	case errors.Is(err, engine.ErrNotPossibleForThisCall):
		code = "not_possible_for_this_call"
	case errors.Is(err, engine.ErrFaxCall):
		code = "call_is_fax"
	case errors.Is(err, engine.ErrEmergencyCall):
		code = "call_is_emergency"
	case errors.Is(err, engine.ErrNotAnswered):
		code = "call_not_answered"
	case errors.Is(err, engine.ErrNotTwoParties):
		code = "call_has_three_parties"
	case errors.Is(err, engine.ErrHeldByOther):
		code = "call_held_by_other"
	case errors.Is(err, engine.ErrParkFull), errors.Is(err, engine.ErrTransferRefused):
		code = "park_full"
	case errors.Is(err, engine.ErrRecordingNotStopped):
		code = "recording_not_stopped"
	case errors.Is(err, engine.ErrParkNotAllowed):
		code = "park_not_allowed"
	case errors.Is(err, engine.ErrNotParked):
		code, status = "parked_call_not_found", http.StatusNotFound
	case errors.Is(err, engine.ErrConferenceNotFound):
		fail(w, r, "", conferences.ErrNobodyInRoom)
		return
	case errors.Is(err, engine.ErrConferenceParticipant):
		fail(w, r, "", conferences.ErrParticipantGone)
		return
	case errors.Is(err, engine.ErrConferenceFull):
		fail(w, r, "", conferences.ErrRoomFull)
		return
	case errors.Is(err, engine.ErrConferenceNotOpen):
		fail(w, r, "", conferences.ErrNotOpen)
		return
	case errors.Is(err, engine.ErrConferenceNumber):
		fail(w, r, "", conferences.ErrNumberNotCallable)
		return
	case errors.Is(err, engine.ErrConferenceNoRoute):
		fail(w, r, "", conferences.ErrNumberRefused)
		return
	case errors.Is(err, engine.ErrConferenceLimited):
		fail(w, r, "", conferences.ErrCallLimited)
		return
	case errors.Is(err, recording.ErrNoticeFailed):
		code = "conference_recording_failed"
	case errors.Is(err, recording.ErrRoomHalted):
		code = "conference_recording_halted"
	case errors.Is(err, recording.ErrRoomQuiet):
		code = "conference_recording_quiet"
	case errors.Is(err, recording.ErrNotAllowed), errors.Is(err, recording.ErrNoRecorder):
		code, status = "conference_recording_not_allowed", http.StatusForbidden
	case errors.Is(err, recording.ErrNotRecording):
		code = "recording_not_running"
	case errors.Is(err, recording.ErrAlreadyRunning):
		code = "recording_already_running"
	case errors.Is(err, recording.ErrAnnouncing):
		code = "recording_announcing"
	case errors.Is(err, recording.ErrStopFailed):
		code = "recording_stop_failed"
	case errors.Is(err, recording.ErrStorageFull):
		code = "recording_storage_full"
	case errors.Is(err, engine.ErrNoDevice):
		fail(w, r, "", conferences.ErrNoDeviceToInvite)
		return
	case errors.Is(err, engine.ErrUnknown):
		code, status = "extension_not_found", http.StatusNotFound
	case errors.Is(err, engine.ErrStopped):
		routeutil.Fail(w, r, http.StatusServiceUnavailable, "api_errors.pbx_asterisk_not_running", "asterisk_unavailable")
		return
	default:
		routeutil.Internal(w, r, "engine", err)
		return
	}
	routeutil.Fail(w, r, status, "api_errors."+code, code)
}
