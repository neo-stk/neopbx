package prompts

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/voicemail"
)

// A recording made by phone (#234): the server rings the account's own
// extension and keeps what the person says after the tone for them alone.
// It changes no prompt: the page plays it and uploads it like a file
// (upload, uploadAnnouncement) when the person saves it, with the
// permission check and the audit entry of any upload.

// placeTimeout guards against an engine that stopped answering.
const placeTimeout = 10 * time.Second

func (h *handlers) recordByPhone(w http.ResponseWriter, r *http.Request) {
	x, found, err := routeutil.OwnExtension(r, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "extension", err)
		return
	}
	if !found {
		if !routeutil.RefuseTokenNotForSelf(w, r) {
			routeutil.Fail(w, r, http.StatusConflict, "api_errors.no_extension", "no_extension")
		}
		return
	}
	if h.d.PBX == nil || h.d.Voicemail == nil {
		kit.FailCode(w, r, http.StatusConflict, kit.T(r, "api_errors.pbx_asterisk_off", nil), "asterisk_off")
		return
	}
	// The call goes on when the browser goes away meanwhile
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), placeTimeout)
	defer cancel()
	t, err := h.d.Voicemail.RequestTake(ctx, authn.From(r).Account.ID, x.ID)
	if p, ok := voicemail.AsProblem(err); ok {
		routeutil.Fail(w, r, p.Status, "api_errors."+p.Code, p.Code)
		return
	}
	if errors.Is(err, engine.ErrNoDevice) {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.no_device_online", "no_device_online")
		return
	}
	if errors.Is(err, engine.ErrUnknown) {
		// The extension is switched off
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.no_extension", "no_extension")
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "call", err)
		return
	}
	if err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "prompt.phone_recording_requested", TargetType: "extension",
			TargetID: routeutil.IDText(x.ID), DepartmentID: x.DepartmentID, Details: map[string]any{"call_id": t.CallID}})
	}); err != nil {
		routeutil.Internal(w, r, "audit", err)
		return
	}
	httpx.WriteJSON(w, r, http.StatusAccepted, map[string]any{"success": true, "data": t})
}

// cancelPhoneRecording ends the account's recording: a phone that rings or
// records hangs up, and what it recorded is gone.
func (h *handlers) cancelPhoneRecording(w http.ResponseWriter, r *http.Request) {
	t, _, ok := h.take(w, r)
	if !ok {
		return
	}
	// The call ends also when the browser goes away meanwhile
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), placeTimeout)
	defer cancel()
	h.d.Voicemail.CancelTake(ctx, authn.From(r).Account.ID)
	x, found, err := routeutil.OwnExtension(r, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "extension", err)
		return
	}
	entry := auditlog.Entry{Action: "prompt.phone_recording_cancelled", TargetType: "extension", Details: map[string]any{"call_id": t.CallID}}
	if found {
		entry.TargetID, entry.DepartmentID = routeutil.IDText(x.ID), x.DepartmentID
	}
	if err := h.d.Store.InTx(ctx, func(tx *store.Tx) error { return auditlog.Write(ctx, tx, authn.Actor(r), entry) }); err != nil {
		routeutil.Internal(w, r, "audit", err)
		return
	}
	kit.OK(w, r, nil)
}

// take is the account's recording; false answered 404.
func (h *handlers) take(w http.ResponseWriter, r *http.Request) (voicemail.Take, []byte, bool) {
	if p := authn.From(r); p != nil && p.Grants.ActsForSelf() && h.d.Voicemail != nil {
		if t, wav, ok := h.d.Voicemail.TakeOf(p.Account.ID); ok {
			return t, wav, true
		}
	}
	if !routeutil.RefuseTokenNotForSelf(w, r) {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.phone_recording_not_found", "phone_recording_not_found")
	}
	return voicemail.Take{}, nil, false
}

func (h *handlers) phoneRecording(w http.ResponseWriter, r *http.Request) {
	t, _, ok := h.take(w, r)
	if !ok {
		return
	}
	if t.State == voicemail.TakeRinging && t.CallID != "" && !h.callLive(r.Context(), t.CallID) {
		// Nobody picked up. A call that ended just now set its state first
		if t, _, ok = h.take(w, r); !ok {
			return
		}
		if t.State == voicemail.TakeRinging {
			t.State = voicemail.TakeFailed
		}
	}
	kit.OK(w, r, t)
}

func (h *handlers) callLive(ctx context.Context, id string) bool {
	calls, err := h.d.PBX.Calls(ctx)
	if err != nil {
		return true
	}
	for _, c := range calls {
		if c.ID == id {
			return true
		}
	}
	return false
}

func (h *handlers) phoneRecordingAudio(w http.ResponseWriter, r *http.Request) {
	t, wav, ok := h.take(w, r)
	if !ok {
		return
	}
	if t.State != voicemail.TakeReady {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.phone_recording_not_found", "phone_recording_not_found")
		return
	}
	h.answerWAV(w, r, "phone", wav)
}
