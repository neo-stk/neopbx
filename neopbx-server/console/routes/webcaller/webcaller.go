// Package webcaller holds the routes of the web caller app beyond its SIP
// login (console/sipws): what the app may offer on this server, the Web
// Push subscriptions of each person's browsers, and the push settings.
// docs/web-caller.md and docs/web-push.md describe them.
package webcaller

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/calling"
	"github.com/neo-stk/neopbx/neopbx-server/console/auditlog"
	"github.com/neo-stk/neopbx/neopbx-server/console/authn"
	"github.com/neo-stk/neopbx/neopbx-server/console/httpx"
	"github.com/neo-stk/neopbx/neopbx-server/console/kit"
	"github.com/neo-stk/neopbx/neopbx-server/console/limits"
	"github.com/neo-stk/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neo-stk/neopbx/neopbx-server/console/store"
	"github.com/neo-stk/neopbx/neopbx-server/presence"
	"github.com/neo-stk/neopbx/neopbx-server/voicemail"
	"github.com/neo-stk/neopbx/neopbx-server/webpush"
)

// Routes the app looks for to offer a control. A control whose route the
// server does not have is not shown, never shown dead.
const (
	// RouteStatus is the statuses part's own status.
	RouteStatus = "GET /api/me/status"
	// RouteRecord starts and stops the recording of a call on demand: the
	// recording part's control of a live call.
	RouteRecord = "POST /api/calls/{id}/recording"
	// RouteMerge joins two calls into a call of three.
	RouteMerge = "POST /api/calls/{id}/merge"
	// RouteTransfer hands a call on, blind or to the party of another
	// call (an attended transfer the engine carries out).
	RouteTransfer = "POST /api/calls/{id}/transfer"
	// RouteMove moves a call to another device of the person
	// (docs/own-devices.md).
	RouteMove = "POST /api/me/calls/{id}/move"
	// RouteVoicemail sends a ringing call to the person's own voicemail box.
	RouteVoicemail = "POST /api/me/calls/{id}/voicemail"
	// RouteReply sends a short message and declines a ringing call.
	RouteReply = "POST /api/me/calls/{id}/reply"
)

type handlers struct {
	d    *kit.Deps
	push *webpush.Service
	now  func() time.Time
}

// Register adds the group's routes. push is nil on a server without a
// store.
func Register(d *kit.Deps, a *authn.Service, push *webpush.Service) {
	if d.Store == nil || a == nil || push == nil {
		return
	}
	h := &handlers{d: d, push: push, now: time.Now}
	d.Router.Get("/api/webcaller/me", h.me, d.RequireAuth)
	d.Router.Get("/api/webcaller/push", h.pushInfo, d.RequireAuth)
	d.Router.Get("/api/webcaller/push/subscriptions", h.listSubs, d.RequireAuth)
	d.Router.Post("/api/webcaller/push/subscriptions", h.subscribe, d.RequireAuth, a.SessionOnly)
	d.Router.Delete("/api/webcaller/push/subscriptions/{id}", h.unsubscribe, d.RequireAuth)
	testLimit := limits.New(limits.Config{Name: "push_test", WindowMs: time.Minute.Milliseconds(), Max: testPushes,
		Key: func(r *http.Request) string { return strconv.FormatInt(accountOf(r), 10) },
		MessageFor: func(r *http.Request) any {
			return map[string]any{"success": false, "error": kit.T(r, "api_errors.push_test_rate_limited", nil), "code": "push_test_rate_limited"}
		}})
	d.Router.Post("/api/webcaller/push/test", h.test, d.RequireAuth, testLimit.Middleware)
	d.Router.Get("/api/webcaller/settings", h.settings, d.RequirePermission("server.config"))
	// A browser session proves the password again before a change; an API
	// token with server.config does not (decision P26)
	d.Router.Patch("/api/webcaller/settings", h.saveSettings, d.RequirePermission("server.config"), a.StepUpForSessions)
}

func fail(w http.ResponseWriter, r *http.Request, where string, err error) {
	if p, ok := webpush.AsProblem(err); ok {
		routeutil.Fail(w, r, p.Status, "api_errors."+p.Code, p.Code)
		return
	}
	routeutil.Internal(w, r, where, err)
}

func accountOf(r *http.Request) int64 {
	if p := authn.From(r); p != nil {
		return p.Account.ID
	}
	return 0
}

// sessionOf is the browser session of the request; subscribe takes
// sessions only (a.SessionOnly).
func sessionOf(r *http.Request) int64 {
	if p := authn.From(r); p != nil && p.Session != nil {
		return p.Session.ID
	}
	return 0
}

// testPushes is how many test pushes one person may send in a minute: each
// one posts to every browser of the person, and a loop of them costs the
// server's VAPID key its standing with the push services (#465).
const testPushes = 3

type extensionView struct {
	ID           string `json:"id"`
	Number       string `json:"number"`
	Name         string `json:"name"`
	DepartmentID string `json:"department_id"`
	Enabled      bool   `json:"enabled"`
}

type features struct {
	// Status: the statuses part is there; the app shows and sets the
	// person's status.
	Status bool `json:"status"`
	// Record: calls can be recorded on demand.
	Record bool `json:"record"`
	// Merge: the call engine runs and joins two calls into a call of
	// three.
	Merge bool `json:"merge"`
	// Transfer: the call engine runs and completes a transfer that asked
	// first, so the app needs no REFER with Replaces.
	Transfer bool `json:"transfer"`
	// Move: the call engine runs and moves a call to another device of
	// the person, or takes it from one.
	Move bool `json:"move"`
	// Voicemail: a ringing call can be sent straight to the person's
	// enabled voicemail box.
	Voicemail bool `json:"voicemail"`
	// Reply: a ringing call can be answered with a short chat or SMS
	// message and declined.
	Reply bool `json:"reply"`
	// PickupCode is the code that picks up a call ringing at an
	// extension, followed by its number.
	PickupCode string `json:"pickup_code"`
}

type meAnswer struct {
	Extension   *extensionView `json:"extension"`
	WebDeviceID *string        `json:"web_device_id"`
	Features    features       `json:"features"`
	Push        pushAnswer     `json:"push"`
}

// hasRoute reports whether the server has a route, by method and pattern.
func (h *handlers) hasRoute(route string) bool {
	method, path, _ := strings.Cut(route, " ")
	for _, rt := range h.d.Router.Routes() {
		if rt.Method == method && rt.Path == path {
			return true
		}
	}
	return false
}

func (h *handlers) me(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	ans := meAnswer{Features: features{
		Status:     h.hasRoute(RouteStatus),
		Record:     h.hasRoute(RouteRecord) && h.d.PBX != nil,
		Merge:      h.hasRoute(RouteMerge) && h.d.PBX != nil,
		Transfer:   h.hasRoute(RouteTransfer) && h.d.PBX != nil,
		Move:       h.hasRoute(RouteMove) && h.d.Moves != nil,
		PickupCode: presence.PickupCode,
	}}
	x, found, err := routeutil.OwnExtension(r, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "extension", err)
		return
	}
	if found {
		ans.Features.Reply = h.hasRoute(RouteReply) && h.hasRoute("GET /api/chat/conversations") && h.d.PBX != nil && h.d.Moves != nil
		if h.hasRoute(RouteVoicemail) && h.d.PBX != nil && h.d.Moves != nil {
			if box, err := voicemail.BoxOfExtension(ctx, h.d.Store, x.ID); err == nil && box.Enabled {
				ans.Features.Voicemail = true
			} else if err != nil && !errors.Is(err, voicemail.ErrNoBox) && !errors.Is(err, voicemail.ErrBoxNotFound) {
				routeutil.Internal(w, r, "voicemail", err)
				return
			}
		}
		ans.Extension = &extensionView{ID: routeutil.IDText(x.ID), Number: x.Number, Name: x.Name,
			DepartmentID: routeutil.IDText(x.DepartmentID), Enabled: x.Enabled}
		var dev int64
		err := h.d.Store.QueryRow(ctx, `SELECT id FROM devices WHERE extension_id = ? AND kind = ? ORDER BY id LIMIT 1`, x.ID, calling.DeviceWeb).Scan(&dev)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			routeutil.Internal(w, r, "web device", err)
			return
		}
		if err == nil {
			id := routeutil.IDText(dev)
			ans.WebDeviceID = &id
		}
	}
	if ans.Push, err = h.pushState(ctx); err != nil {
		routeutil.Internal(w, r, "push", err)
		return
	}
	kit.OK(w, r, ans)
}

// pushAnswer is what a browser needs to subscribe.
type pushAnswer struct {
	// Enabled: the server pushes incoming calls.
	Enabled bool `json:"enabled"`
	// PublicKey is the server's VAPID key for pushManager.subscribe, empty
	// while push is off.
	PublicKey string `json:"public_key"`
	// ShowCaller: the messages name the caller.
	ShowCaller bool `json:"show_caller"`
}

func (h *handlers) pushState(ctx context.Context) (pushAnswer, error) {
	st, err := webpush.ReadSettings(ctx, h.d.Store)
	if err != nil {
		return pushAnswer{}, err
	}
	ans := pushAnswer{Enabled: st.Enabled, ShowCaller: st.ShowCaller}
	if st.Enabled {
		k, err := h.push.Keys(ctx)
		if err != nil {
			return ans, err
		}
		ans.PublicKey = k.PublicKey()
	}
	return ans, nil
}

func (h *handlers) pushInfo(w http.ResponseWriter, r *http.Request) {
	ans, err := h.pushState(r.Context())
	if err != nil {
		routeutil.Internal(w, r, "push", err)
		return
	}
	kit.OK(w, r, ans)
}

func (h *handlers) listSubs(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 50)
	if !ok {
		return
	}
	items, total, err := h.push.List(r.Context(), h.d.Store, accountOf(r), limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	kit.OK(w, r, kit.Page[webpush.Subscription]{Items: items, Total: total, Limit: limit, Offset: offset})
}

func (h *handlers) subscribe(w http.ResponseWriter, r *http.Request) {
	var in webpush.Input
	if !kit.Bind(w, r, &in) {
		return
	}
	st, err := webpush.ReadSettings(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "settings", err)
		return
	}
	if !st.Enabled {
		fail(w, r, "", webpush.ErrPushOff)
		return
	}
	sub, err := h.push.Check(in)
	if err != nil {
		fail(w, r, "", err)
		return
	}
	var saved webpush.Subscription
	var created bool
	err = h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		if saved, created, err = h.push.Save(r.Context(), tx, accountOf(r), sessionOf(r), sub); err != nil {
			return err
		}
		return auditlog.Write(r.Context(), tx, authn.Actor(r), auditlog.Entry{Action: "webcaller.push_subscribed", TargetType: "push_subscription",
			TargetID: routeutil.IDText(saved.ID), Details: map[string]any{"service": saved.Service, "label": saved.Label}})
	})
	if err != nil {
		fail(w, r, "subscribe", err)
		return
	}
	if created {
		kit.Created(w, r, saved)
		return
	}
	kit.OK(w, r, saved)
}

func (h *handlers) unsubscribe(w http.ResponseWriter, r *http.Request) {
	id, ok := routeutil.ID(w, r, "id", "api_errors.push_subscription_not_found", "push_subscription_not_found")
	if !ok {
		return
	}
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		sub, err := h.push.Get(r.Context(), tx, accountOf(r), id)
		if err != nil {
			return err
		}
		if err := h.push.Delete(r.Context(), tx, id); err != nil {
			return err
		}
		return auditlog.Write(r.Context(), tx, authn.Actor(r), auditlog.Entry{Action: "webcaller.push_unsubscribed", TargetType: "push_subscription",
			TargetID: strconv.FormatInt(id, 10), Details: map[string]any{"service": sub.Service, "label": sub.Label}})
	})
	if err != nil {
		fail(w, r, "unsubscribe", err)
		return
	}
	kit.OK(w, r, map[string]any{"deleted": true})
}

type testAnswer struct {
	Sent   int `json:"sent"`
	Failed int `json:"failed"`
}

func (h *handlers) test(w http.ResponseWriter, r *http.Request) {
	st, err := webpush.ReadSettings(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "settings", err)
		return
	}
	if !st.Enabled {
		fail(w, r, "", webpush.ErrPushOff)
		return
	}
	sent, failed, err := h.push.SendTo(r.Context(), []int64{accountOf(r)}, webpush.Message{Type: "test", At: httpx.TimeOf(h.now()).String()})
	if err != nil {
		routeutil.Internal(w, r, "send", err)
		return
	}
	kit.OK(w, r, testAnswer{Sent: sent, Failed: failed})
}

func (h *handlers) settings(w http.ResponseWriter, r *http.Request) {
	st, err := webpush.ReadSettings(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "settings", err)
		return
	}
	kit.OK(w, r, st)
}

func (h *handlers) saveSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Enabled    *bool `json:"enabled"`
		ShowCaller *bool `json:"show_caller"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	var st webpush.Settings
	err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		old, err := webpush.ReadSettings(r.Context(), tx)
		if err != nil {
			return err
		}
		st = old
		if in.Enabled != nil {
			st.Enabled = *in.Enabled
		}
		if in.ShowCaller != nil {
			st.ShowCaller = *in.ShowCaller
		}
		if err := webpush.WriteSettings(r.Context(), tx, st, h.now()); err != nil {
			return err
		}
		return auditlog.Write(r.Context(), tx, authn.Actor(r), auditlog.Entry{Action: "webcaller.settings_updated", TargetType: "settings",
			TargetID: "webcaller", Details: map[string]any{"enabled": st.Enabled, "show_caller": st.ShowCaller}})
	})
	if err != nil {
		routeutil.Internal(w, r, "save", err)
		return
	}
	kit.OK(w, r, st)
}
