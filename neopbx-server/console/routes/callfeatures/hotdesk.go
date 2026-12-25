package callfeatures

import (
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/doors"
	"github.com/neodeskapp/neopbx/neopbx-server/hotdesk"
)

func (h *handlers) registerHotDesk() {
	d := h.d
	d.Router.Get("/api/hotdesk/devices", h.listDesks, d.RequirePermission("device.view"))
	d.Router.Get("/api/hotdesk/devices/{device_id}", h.getDesk, d.RequirePermission("device.view"))
	d.Router.Put("/api/hotdesk/devices/{device_id}", h.putDesk, d.RequirePermission("device.edit"))
	d.Router.Delete("/api/hotdesk/devices/{device_id}", h.deleteDesk, d.RequirePermission("device.edit"))
	d.Router.Post("/api/hotdesk/devices/{device_id}/login", h.loginDesk, d.RequirePermission("device.edit"))
	d.Router.Post("/api/hotdesk/devices/{device_id}/logout", h.logoutDesk, d.RequirePermission("device.edit"))
	d.Router.Get("/api/hotdesk/settings", h.getDeskSettings, d.RequirePermission("device.view"))
	d.Router.Patch("/api/hotdesk/settings", h.setDeskSettings, d.RequirePermission("server.config"), h.a.StepUpForSessions)
	// A person reads and changes their own PIN without a permission.
	d.Router.Get("/api/extensions/{id}/hotdesk", h.getDeskUser, d.RequireAuth)
	d.Router.Patch("/api/extensions/{id}/hotdesk", h.setDeskUser, d.RequireAuth)
}

func (h *handlers) listDesks(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	items, total, err := hotdesk.ListDevices(r.Context(), h.d.Store, authn.Grants(r).Scope("device.view"), limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	kit.OK(w, r, page(items, total, limit, offset))
}

// device reads the device of the path, which the view permission must
// reach in its department.
func (h *handlers) device(w http.ResponseWriter, r *http.Request, need string) (calling.Device, bool) {
	id, ok := pathID(w, r, "device_id", calling.ErrDeviceNotFound)
	if !ok {
		return calling.Device{}, false
	}
	dev, err := calling.GetDevice(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return dev, false
	}
	return dev, reach(w, r, "device.view", need, dev.DepartmentID, calling.ErrDeviceNotFound)
}

func (h *handlers) getDesk(w http.ResponseWriter, r *http.Request) {
	dev, ok := h.device(w, r, "device.view")
	if !ok {
		return
	}
	h.answerDesk(w, r, dev.ID)
}

func (h *handlers) answerDesk(w http.ResponseWriter, r *http.Request, id int64) {
	x, err := hotdesk.GetDevice(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	kit.OK(w, r, x)
}

func (h *handlers) putDesk(w http.ResponseWriter, r *http.Request) {
	var in struct {
		LogoutTime string `json:"logout_time"`
		// IdleCalls "" keeps what the phone has
		IdleCalls string `json:"idle_calls"`
	}
	if !kit.BindOptional(w, r, &in) {
		return
	}
	dev, ok := h.device(w, r, "device.edit")
	if !ok {
		return
	}
	if !h.write(w, r, "save", func(tx *store.Tx) error {
		created, err := h.desks.Enable(r.Context(), tx, dev.ID, in.LogoutTime, in.IdleCalls)
		if err != nil {
			return err
		}
		desk, err := hotdesk.GetDevice(r.Context(), tx, dev.ID)
		if err != nil {
			return err
		}
		details := map[string]any{"logout_time": desk.LogoutTime, "idle_calls": desk.IdleCalls}
		action := "hotdesk.device_updated"
		if created {
			action = "hotdesk.device_added"
		}
		switch action {
		case "hotdesk.device_added":
			return audit(r, tx, auditlog.Entry{Action: "hotdesk.device_added", TargetType: "device", TargetID: idText(dev.ID),
				DepartmentID: dev.DepartmentID, Details: details})
		default:
			return audit(r, tx, auditlog.Entry{Action: "hotdesk.device_updated", TargetType: "device", TargetID: idText(dev.ID),
				DepartmentID: dev.DepartmentID, Details: details})
		}
	}) {
		return
	}
	// Its file has other keys as a shared phone
	h.desks.Publish(idText(dev.ID), h.desks.LoggedIn(r.Context(), idText(dev.ID)), idText(dev.DepartmentID), "api")
	h.answerDesk(w, r, dev.ID)
}

func (h *handlers) deleteDesk(w http.ResponseWriter, r *http.Request) {
	dev, ok := h.device(w, r, "device.edit")
	if !ok {
		return
	}
	logged := h.desks.LoggedIn(r.Context(), idText(dev.ID))
	if !h.write(w, r, "delete", func(tx *store.Tx) error {
		if err := h.desks.Disable(r.Context(), tx, dev.ID); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "hotdesk.device_removed", TargetType: "device", TargetID: idText(dev.ID),
			DepartmentID: dev.DepartmentID, Details: map[string]any{"logged_in_extension_id": logged}})
	}) {
		return
	}
	h.desks.Publish(idText(dev.ID), "", idText(dev.DepartmentID), "api")
	kit.OK(w, r, nil)
}

func (h *handlers) loginDesk(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ExtensionID string `json:"extension_id"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	dev, ok := h.device(w, r, "device.edit")
	if !ok {
		return
	}
	ext, err := calling.GetExtension(r.Context(), h.d.Store, parseID(in.ExtensionID))
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	// The phone becomes a device of the extension: for somebody else's that
	// takes what adding a device to it takes
	mine, found, err := routeutil.OwnExtension(r, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "own extension", err)
		return
	}
	own := found && mine.ID == ext.ID && authn.From(r).Impersonator == nil
	if !own && !reach(w, r, "extension.view", "device.edit", ext.DepartmentID, calling.ErrExtensionNotFound) {
		return
	}
	var moved int64
	if !h.write(w, r, "login", func(tx *store.Tx) error {
		// It may have moved to another department or person since
		now, err := calling.GetExtension(r.Context(), tx, ext.ID)
		if err != nil {
			return err
		}
		if now.DepartmentID != ext.DepartmentID || own && (now.AccountID == nil || *now.AccountID != authn.From(r).Account.ID) {
			return calling.ErrExtensionNotFound
		}
		// Their own PIN at the phone is theirs to use; this login asks for none
		if err := doors.MayActFor(r.Context(), tx, ext.ID); err != nil {
			return err
		}
		if moved, err = h.desks.Login(r.Context(), tx, dev.ID, ext.ID); err != nil {
			return err
		}
		details := map[string]any{"extension": ext.Number, "extension_id": idText(ext.ID), "via": "api"}
		if moved != 0 {
			details["moved_from_device_id"] = idText(moved)
		}
		// Whoever reads the log of the extension's department sees it too
		if ext.DepartmentID != dev.DepartmentID {
			if err := audit(r, tx, auditlog.Entry{Action: "hotdesk.logged_in", TargetType: "extension", TargetID: idText(ext.ID),
				DepartmentID: ext.DepartmentID, Details: map[string]any{"extension": ext.Number, "device_id": idText(dev.ID), "via": "api"}}); err != nil {
				return err
			}
		}
		return audit(r, tx, auditlog.Entry{Action: "hotdesk.logged_in", TargetType: "device", TargetID: idText(dev.ID),
			DepartmentID: dev.DepartmentID, Details: details})
	}) {
		return
	}
	if moved != 0 {
		h.desks.Publish(idText(moved), "", idText(dev.DepartmentID), "roaming")
	}
	h.desks.Publish(idText(dev.ID), idText(ext.ID), idText(dev.DepartmentID), "api")
	h.answerDesk(w, r, dev.ID)
}

func (h *handlers) logoutDesk(w http.ResponseWriter, r *http.Request) {
	dev, ok := h.device(w, r, "device.edit")
	if !ok {
		return
	}
	var ext int64
	if !h.write(w, r, "logout", func(tx *store.Tx) error {
		var err error
		if ext, err = h.desks.Logout(r.Context(), tx, dev.ID); err != nil || ext == 0 {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "hotdesk.logged_out", TargetType: "device", TargetID: idText(dev.ID),
			DepartmentID: dev.DepartmentID, Details: map[string]any{"extension_id": idText(ext), "via": "api"}})
	}) {
		return
	}
	if ext != 0 {
		h.desks.Publish(idText(dev.ID), "", idText(dev.DepartmentID), "api")
	}
	h.answerDesk(w, r, dev.ID)
}

func (h *handlers) getDeskSettings(w http.ResponseWriter, r *http.Request) {
	code, err := hotdesk.GetCode(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	kit.OK(w, r, map[string]string{"dial_code": code})
}

func (h *handlers) setDeskSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Dial *string `json:"dial_code"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	if in.Dial == nil {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.field_required", "field_required")
		return
	}
	if !h.write(w, r, "save", func(tx *store.Tx) error {
		if err := h.desks.SaveCode(r.Context(), tx, *in.Dial); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "hotdesk.settings_updated", TargetType: "settings", TargetID: "hotdesk",
			Details: map[string]any{"dial": *in.Dial}})
	}) {
		return
	}
	kit.OK(w, r, map[string]string{"dial_code": *in.Dial})
}

// deskUserExtension reads the extension of the path: one's own, or one
// the permission reaches.
func (h *handlers) deskUserExtension(w http.ResponseWriter, r *http.Request, need string) (calling.Extension, bool, bool) {
	id, ok := pathID(w, r, "id", calling.ErrExtensionNotFound)
	if !ok {
		return calling.Extension{}, false, false
	}
	x, err := calling.GetExtension(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return x, false, false
	}
	if own, isOwn := h.ownExtension(r); isOwn && own.ID == x.ID {
		return x, true, true
	}
	return x, false, reach(w, r, "extension.view", need, x.DepartmentID, calling.ErrExtensionNotFound)
}

func (h *handlers) getDeskUser(w http.ResponseWriter, r *http.Request) {
	x, _, ok := h.deskUserExtension(w, r, "extension.view")
	if !ok {
		return
	}
	u, err := hotdesk.GetUser(r.Context(), h.d.Store, x.ID)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	kit.OK(w, r, u)
}

func (h *handlers) setDeskUser(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Allowed *bool   `json:"allowed"`
		PIN     *string `json:"pin"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	need := "extension.edit"
	x, own, ok := h.deskUserExtension(w, r, need)
	if !ok {
		return
	}
	// A person sets their own PIN; whether an extension may log in at shared
	// phones is an admin's call.
	if in.Allowed != nil && !authn.Grants(r).HasIn(need, x.DepartmentID) {
		routeutil.Forbidden(w, r, need)
		return
	}
	if !own && !authn.Grants(r).HasIn(need, x.DepartmentID) {
		routeutil.Forbidden(w, r, need)
		return
	}
	// The PIN signs in at a shared phone as the person, also once the admin
	// has stopped
	if p := authn.From(r); own && in.PIN != nil && p.Impersonator != nil {
		routeutil.Fail(w, r, http.StatusForbidden, "api_errors.not_while_impersonating", "not_while_impersonating")
		return
	}
	if !h.write(w, r, "save", func(tx *store.Tx) error {
		if !own && in.PIN != nil && *in.PIN != "" {
			if err := doors.MayActFor(r.Context(), tx, x.ID); err != nil {
				return err
			}
		}
		if err := h.desks.SaveUser(r.Context(), tx, x.ID, in.Allowed, in.PIN); err != nil {
			return err
		}
		details := map[string]any{"extension": x.Number}
		if in.Allowed != nil {
			details["allowed"] = *in.Allowed
		}
		if in.PIN != nil {
			details["pin_changed"] = true
			details["pin_removed"] = *in.PIN == ""
		}
		return audit(r, tx, auditlog.Entry{Action: "hotdesk.user_updated", TargetType: "extension", TargetID: idText(x.ID),
			DepartmentID: x.DepartmentID, Details: details})
	}) {
		return
	}
	u, err := hotdesk.GetUser(r.Context(), h.d.Store, x.ID)
	if err != nil {
		routeutil.Internal(w, r, "read", err)
		return
	}
	kit.OK(w, r, u)
}
