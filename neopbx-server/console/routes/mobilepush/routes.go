// Package mobilepush exposes phone push settings, device tokens and wakes.
package mobilepush

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/housekeeping"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/mobilepush"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

const settingsPath = "/api/settings/push-relay"
const devicePath = "/api/me/devices/{id}/push"

// accountPath registers the phone for the account's notices without a
// calling device (#1614).
const accountPath = "/api/me/push"

type handlers struct {
	d *kit.Deps
	s *mobilepush.Service
}

func Register(d *kit.Deps, a *authn.Service, s *mobilepush.Service) {
	h := &handlers{d: d, s: s}
	settings := d.RequirePermission("server.config")
	d.Router.Get(settingsPath, h.settings, settings)
	d.Router.Patch(settingsPath, h.save, settings, a.StepUpForSessions)
	d.Router.Put(devicePath, h.register, d.RequireAuth, ownSessionOrApp)
	d.Router.Delete(devicePath, h.remove, d.RequireAuth, ownSessionOrApp)
	d.Router.Get(devicePath+"/pending", h.pending)
	d.Router.Post(devicePath+"/test", h.testCall, d.RequireAuth, ownSessionOrApp)
	// The phone sends no cookies, only its device credential
	d.Router.Post(devicePath+"/decline", h.decline, kit.MachineCall)
	d.Router.Put(accountPath, h.registerAccount, d.RequireAuth, ownSessionOrApp)
	d.Router.Delete(accountPath, h.removeAccount, d.RequireAuth, ownSessionOrApp)
	d.Router.Get(accountPath+"/pending", h.pendingAccount)
	if d.Housekeeping != nil {
		d.Housekeeping.Add(housekeeping.Rule{Name: "mobile push pending items", Table: "mobile_push_pending", Column: "created_at", Key: "handle",
			Keep: func(context.Context) time.Duration { return mobilepush.Retention() }})
		d.Housekeeping.Add(housekeeping.Rule{Name: "mobile push account items", Table: "mobile_push_install_pending", Column: "created_at", Key: "handle",
			Keep: func(context.Context) time.Duration { return mobilepush.Retention() }})
	}
}

func ownSessionOrApp(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := authn.From(r)
		if p == nil {
			kit.SignInRequired(w, r)
			return
		}
		if p.Session == nil && p.App == nil {
			routeutil.Fail(w, r, http.StatusForbidden, "api_errors.token_not_allowed", "token_not_allowed")
			return
		}
		if p.Impersonator != nil {
			routeutil.Fail(w, r, http.StatusForbidden, "api_errors.not_while_impersonating", "not_while_impersonating")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func pushOwner(p *authn.Principal) mobilepush.Owner {
	if p.App != nil {
		return mobilepush.Owner{AppSessionID: p.App.ID}
	}
	return mobilepush.Owner{SessionID: p.Session.ID}
}

type report struct {
	mobilepush.Settings
	Delivery mobilepush.Status `json:"delivery"`
}

func (h *handlers) settings(w http.ResponseWriter, r *http.Request) {
	st, err := h.s.Settings(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	kit.OK(w, r, report{Settings: st, Delivery: h.s.Status()})
}

func (h *handlers) save(w http.ResponseWriter, r *http.Request) {
	var in mobilepush.Change
	if !kit.Bind(w, r, &in) {
		return
	}
	st, err := h.s.Save(r.Context(), in, func(tx *store.Tx, st mobilepush.Settings) error {
		return auditlog.Write(r.Context(), tx, authn.Actor(r), auditlog.Entry{Action: "mobile_push.settings_updated", TargetType: "settings", TargetID: "mobile_push",
			Details: map[string]any{"mode": st.Mode, "registered": st.ServerID != ""}})
	})
	if err == nil {
		err = h.s.Refresh(r.Context())
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	kit.OK(w, r, report{Settings: st, Delivery: h.s.Status()})
}

func deviceID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	return routeutil.ID(w, r, "id", "api_errors.mobile_push_device_not_found", "mobile_push_device_not_found")
}

func (h *handlers) register(w http.ResponseWriter, r *http.Request) {
	id, ok := deviceID(w, r)
	if !ok {
		return
	}
	var in mobilepush.Registration
	if !kit.Bind(w, r, &in) {
		return
	}
	p := authn.From(r)
	err := h.s.Register(r.Context(), h.d.Calling, p.Account.ID, pushOwner(p), id, r.Header.Get("X-Neopbx-Sip-Password"), in, func(tx *store.Tx) error {
		return auditlog.Write(r.Context(), tx, authn.Actor(r), auditlog.Entry{Action: "mobile_push.registered", TargetType: "device", TargetID: r.PathValue("id"),
			Details: map[string]any{"platform": in.Platform}})
	})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	serverID, _ := h.s.RegisterDefault(r.Context())
	if serverID != "" {
		if err := h.s.Refresh(r.Context()); err != nil {
			h.fail(w, r, err)
			return
		}
	}
	kit.OK(w, r, map[string]any{"server_id": serverID, "wakes_failing": serverID != "" && h.s.WakesFailing(in)})
}

func (h *handlers) remove(w http.ResponseWriter, r *http.Request) {
	id, ok := deviceID(w, r)
	if !ok {
		return
	}
	p := authn.From(r)
	err := h.s.Remove(r.Context(), h.d.Calling, p.Account.ID, pushOwner(p), id, r.Header.Get("X-Neopbx-Sip-Password"), func(tx *store.Tx) error {
		return auditlog.Write(r.Context(), tx, authn.Actor(r), auditlog.Entry{Action: "mobile_push.removed", TargetType: "device", TargetID: r.PathValue("id")})
	})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	kit.OK(w, r, map[string]bool{"removed": true})
}

// registerAccount registers the phone's alert token for the account's
// notices, for the sign-in it comes with (PUT /api/me/push).
func (h *handlers) registerAccount(w http.ResponseWriter, r *http.Request) {
	var in mobilepush.Registration
	if !kit.Bind(w, r, &in) {
		return
	}
	p := authn.From(r)
	err := h.s.RegisterAccount(r.Context(), p.Account.ID, pushOwner(p), in, func(tx *store.Tx) error {
		return auditlog.Write(r.Context(), tx, authn.Actor(r), auditlog.Entry{Action: "mobile_push.account_registered",
			TargetType: "account", TargetID: routeutil.IDText(p.Account.ID), Details: map[string]any{"platform": in.Platform}})
	})
	if errors.Is(err, mobilepush.ErrCallsNeedDevice) {
		err = mobilepush.ErrToken
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	serverID, _ := h.s.RegisterDefault(r.Context())
	kit.OK(w, r, map[string]string{"server_id": serverID})
}

// removeAccount ends the sign-in's account registration
// (DELETE /api/me/push).
func (h *handlers) removeAccount(w http.ResponseWriter, r *http.Request) {
	p := authn.From(r)
	removed, err := h.s.RemoveAccount(r.Context(), pushOwner(p), func(tx *store.Tx) error {
		return auditlog.Write(r.Context(), tx, authn.Actor(r), auditlog.Entry{Action: "mobile_push.account_removed",
			TargetType: "account", TargetID: routeutil.IDText(p.Account.ID)})
	})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	kit.OK(w, r, map[string]bool{"removed": removed})
}

// pendingAccount lists the items of the account registration whose
// device credential the phone sends (GET /api/me/push/pending).
func (h *handlers) pendingAccount(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 200)
	if !ok {
		return
	}
	credential, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Device ")
	if !ok {
		credential = ""
	}
	items, total, err := h.s.PendingAccount(r.Context(), credential, r.URL.Query().Get("handle"), limit, offset)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	kit.OK(w, r, kit.Page[mobilepush.Item]{Items: items, Total: total, Limit: limit, Offset: offset})
}

func (h *handlers) pending(w http.ResponseWriter, r *http.Request) {
	id, ok := deviceID(w, r)
	if !ok {
		return
	}
	limit, offset, ok := kit.PageParams(w, r, 50, 200)
	if !ok {
		return
	}
	credential, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Device ")
	if !ok {
		credential = ""
	}
	items, total, err := h.s.Pending(r.Context(), id, credential, r.URL.Query().Get("handle"), limit, offset)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	kit.OK(w, r, kit.Page[mobilepush.Item]{Items: items, Total: total, Limit: limit, Offset: offset})
}

type testCallIn struct {
	DelaySeconds int `json:"delay_seconds"`
}

type testCallView struct {
	Handle string     `json:"handle"`
	SendAt httpx.Time `json:"send_at"`
}

// testCall rings the person's own app as a test, through the relay, after
// delay_seconds, so they can close the app or lock the phone first.
func (h *handlers) testCall(w http.ResponseWriter, r *http.Request) {
	id, ok := deviceID(w, r)
	if !ok {
		return
	}
	var in testCallIn
	if !kit.BindOptional(w, r, &in) {
		return
	}
	p := authn.From(r)
	test, err := h.s.TestCall(r.Context(), h.d.Calling, p.Account.ID, pushOwner(p), id, r.Header.Get("X-Neopbx-Sip-Password"),
		time.Duration(in.DelaySeconds)*time.Second, func(tx *store.Tx) error {
			return auditlog.Write(r.Context(), tx, authn.Actor(r), auditlog.Entry{Action: "mobile_push.test_call", TargetType: "device", TargetID: r.PathValue("id")})
		})
	if errors.Is(err, mobilepush.ErrTestTooSoon) {
		w.Header().Set("Retry-After", strconv.Itoa(int(mobilepush.TestEvery.Seconds())))
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	kit.OK(w, r, testCallView{Handle: test.Handle, SendAt: httpx.TimeOf(test.SendAt)})
}

type declineIn struct {
	Handle string `json:"handle"`
}

// decline stops ringing a call on the phone a wake rang, which declined it
// on its call screen; the person's other devices keep ringing. The phone
// sends its device credential, as for its pending items.
func (h *handlers) decline(w http.ResponseWriter, r *http.Request) {
	id, ok := deviceID(w, r)
	if !ok {
		return
	}
	var in declineIn
	if !kit.Bind(w, r, &in) {
		return
	}
	credential, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Device ")
	callID, err := h.s.DeclineWake(r.Context(), id, credential, in.Handle)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if h.d.Moves == nil {
		routeutil.Fail(w, r, http.StatusServiceUnavailable, "api_errors.pbx_asterisk_not_running", "asterisk_unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	switch err := h.d.Moves.DeclineWakeOn(ctx, callID, mobilepush.DeviceIDText(id)); {
	case errors.Is(err, engine.ErrCallNotFound), errors.Is(err, engine.ErrNotWaiting):
		h.fail(w, r, mobilepush.ErrNotRinging)
	case errors.Is(err, engine.ErrStopped), errors.Is(err, pbx.ErrOff), errors.Is(err, context.DeadlineExceeded):
		routeutil.Fail(w, r, http.StatusServiceUnavailable, "api_errors.pbx_asterisk_not_running", "asterisk_unavailable")
	case err != nil:
		routeutil.Internal(w, r, "decline", err)
	default:
		kit.OK(w, r, map[string]bool{"declined": true})
	}
}

func (h *handlers) fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, mobilepush.ErrPushOff):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.mobile_push_off", "mobile_push_off")
	case errors.Is(err, mobilepush.ErrNoCallToken):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.mobile_push_no_call_token", "mobile_push_no_call_token")
	case errors.Is(err, mobilepush.ErrTestTooSoon):
		routeutil.Fail(w, r, http.StatusTooManyRequests, "api_errors.mobile_push_test_too_soon", "mobile_push_test_too_soon")
	case errors.Is(err, mobilepush.ErrNotRinging):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.call_not_ringing", "call_not_ringing")
	case errors.Is(err, mobilepush.ErrSettings):
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.mobile_push_settings_invalid", "mobile_push_settings_invalid")
	case errors.Is(err, mobilepush.ErrRegister):
		routeutil.Fail(w, r, http.StatusBadGateway, "api_errors.mobile_push_register_failed", "mobile_push_register_failed")
	case errors.Is(err, mobilepush.ErrDevice):
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.mobile_push_device_not_found", "mobile_push_device_not_found")
	case errors.Is(err, mobilepush.ErrHasDevice):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.mobile_push_has_device", "mobile_push_has_device")
	case errors.Is(err, mobilepush.ErrCredentialTaken):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.mobile_push_credential_taken", "mobile_push_credential_taken")
	case errors.Is(err, mobilepush.ErrCredential):
		routeutil.Fail(w, r, http.StatusUnauthorized, "api_errors.mobile_push_credential_invalid", "mobile_push_credential_invalid")
	case errors.Is(err, mobilepush.ErrToken):
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.mobile_push_input_invalid", "mobile_push_input_invalid")
	default:
		routeutil.Internal(w, r, "mobile push", err)
	}
}
