package calling

import (
	"errors"
	"net/http"
	"slices"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/siplogins"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/doors"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// maxPasswordExtensions is how many extensions one request for new
// passwords names. Each device also counts against the hourly SIP login
// limit of the account (package siplogins), which ends most requests
// earlier.
const maxPasswordExtensions = 100

// The refusals of a request for new passwords that the transaction
// returns; the answer is written after it.
var (
	errPasswordsForbidden = errors.New("an extension the caller may not change")
	errPasswordsLimited   = errors.New("past the SIP login limit")
)

type passwordsAnswer struct {
	// Items are the devices with their new password, each once, as
	// POST /api/devices/{id}/password answers one.
	Items []deviceSecret `json:"items"`
}

// newDevicePasswords makes new SIP passwords for the devices of several
// extensions at once (EXT-37, #331), as New password does for one: the
// answer carries each password this once, each device is audited and
// counts against the hourly SIP login limit, and a provisioned phone is
// told to fetch its file with the new one. Web callers and apps signed in
// through the server (the ws transport) are left out: they get short-lived
// credentials from the server and fetch new ones by themselves. One
// extension the caller may not change refuses the whole request, and
// nothing changes.
func (h *handlers) newDevicePasswords(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ExtensionIDs []string `json:"extension_ids"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	if len(in.ExtensionIDs) == 0 || len(in.ExtensionIDs) > maxPasswordExtensions {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.bulk_size", "bulk_size")
		return
	}
	var ids []int64
	for _, raw := range in.ExtensionIDs {
		id, ok := routeutil.ParseID(raw)
		if !ok {
			problem(w, r, calling.ErrExtensionNotFound)
			return
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	ctx := r.Context()
	g := authn.Grants(r)
	var devices []calling.Device
	passwords := map[int64]string{}
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		// The check and the change in one transaction, so no extension
		// moves in between. An extension the caller cannot see answers as
		// one that does not exist, without saying which: the request
		// names no index
		for _, id := range ids {
			x, err := calling.GetExtension(ctx, tx, id)
			if err != nil {
				return err
			}
			if !g.HasIn("extension.view", x.DepartmentID) && !g.HasIn("device.view", x.DepartmentID) && !g.HasIn("device.edit", x.DepartmentID) {
				return calling.ErrExtensionNotFound
			}
			if !g.HasIn("device.edit", x.DepartmentID) {
				return errPasswordsForbidden
			}
			if err := doors.MayActFor(ctx, tx, x.ID); err != nil {
				return err
			}
		}
		byExtension, err := calling.DevicesOf(ctx, tx, ids)
		if err != nil {
			return err
		}
		for _, id := range ids {
			for _, d := range byExtension[id] {
				if astconf.Transport(d.Transport) != astconf.TransportWS {
					devices = append(devices, d)
				}
			}
		}
		// Every password is a working SIP login, as New password on one
		// device
		if len(devices) > 0 && !h.logins.Logins(w, r, siplogins.NewPassword, len(devices)) {
			return errPasswordsLimited
		}
		for _, d := range devices {
			if passwords[d.ID], err = h.s.RegeneratePassword(ctx, tx, d.ID); err != nil {
				return err
			}
			if err := audit(r, tx, auditlog.Entry{Action: "device.password_regenerated", TargetType: "device", TargetID: idText(d.ID),
				DepartmentID: d.DepartmentID, Details: map[string]any{"bulk": true}}); err != nil {
				return err
			}
		}
		return nil
	})
	switch {
	case errors.Is(err, errPasswordsForbidden):
		routeutil.Forbidden(w, r, "device.edit")
		return
	case errors.Is(err, errPasswordsLimited):
		h.auditRefusedPasswords(r, devices)
		return
	case err != nil:
		fail(w, r, "regenerate", err)
		return
	}
	out := passwordsAnswer{Items: []deviceSecret{}}
	if len(devices) == 0 {
		kit.OK(w, r, out)
		return
	}
	h.s.Changed()
	for _, d := range devices {
		dev, err := calling.GetDevice(ctx, h.d.Store, d.ID)
		if err != nil {
			routeutil.Internal(w, r, "read", err)
			return
		}
		out.Items = append(out.Items, h.secret(r, dev, passwords[d.ID]))
	}
	h.resyncPhonesOf(r, devices)
	kit.OK(w, r, out)
}

// auditRefusedPasswords writes the refusal of the SIP login limit for each
// device, as New password does for one.
func (h *handlers) auditRefusedPasswords(r *http.Request, devices []calling.Device) {
	if err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		for _, d := range devices {
			if err := audit(r, tx, auditlog.Entry{Action: "device.password_reveal_refused", TargetType: "device", TargetID: idText(d.ID),
				DepartmentID: d.DepartmentID, Details: map[string]any{"per_hour": RevealsPerHour, "what": siplogins.NewPassword, "bulk": true}}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		logging.Logf("api", "ERROR: audit refused passwords: %v", err)
	}
}

// resyncPhonesOf tells the provisioned phones of the devices, and the
// DECT bases whose handsets they are, to fetch their files with the new
// passwords (the check-sync NOTIFY). A phone that cannot be told takes
// them at its next fetch.
func (h *handlers) resyncPhonesOf(r *http.Request, devices []calling.Device) {
	if h.d.ResyncPhones == nil {
		return
	}
	ids := make([]int64, 0, len(devices))
	for _, d := range devices {
		ids = append(ids, d.ID)
	}
	phones, err := routeutil.PhonesOfDevices(r.Context(), h.d.Store, ids)
	if err != nil {
		logging.Logf("api", "WARN: phones of new passwords not told: %v", err)
		return
	}
	if len(phones) > 0 {
		h.d.ResyncPhones(r, phones, "password_changed")
	}
}
