package users

import (
	"net/http"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/signin"
	"github.com/neodeskapp/neopbx/neopbx-server/console/securitymail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/voicemail"
)

// POST /api/people makes what "Add a person" makes, in one transaction:
// the account, its extension, a desk phone on the extension and the
// voicemail box, switched off when asked. Each part is checked under the
// permission of its own route before anything is written (account.create,
// extension.edit, device.edit with a step-up for a browser session, and
// voicemail.edit to switch the box off), and a part the store refuses
// undoes the parts before it, so a person never stays half made.

// personFields are the fields of a new person: the account's fields and,
// for a person who takes calls, the extension.
type personFields struct {
	accountFields
	Extension *personExtension `json:"extension"`
}

type personExtension struct {
	Number string `json:"number"`
	// DeskPhone adds a device of kind desk phone to the extension.
	DeskPhone bool `json:"desk_phone"`
	// Voicemail keeps the extension's box on; false switches it off.
	Voicemail *bool `json:"voicemail"`
	// DeskPhoneName names the desk phone; empty takes the person's name.
	DeskPhoneName string `json:"desk_phone_name"`
}

type personExtensionAnswer struct {
	ID     string `json:"id"`
	Number string `json:"number"`
}

type personCreated struct {
	User           routeutil.User         `json:"user"`
	PasswordLink   *linkAnswer            `json:"password_link"`
	Extension      *personExtensionAnswer `json:"extension"`
	DeskPhoneID    *string                `json:"desk_phone_id"`
	VoicemailBoxID *string                `json:"voicemail_box_id"`
}

func (h *handlers) registerPeople(d *kit.Deps) {
	d.Router.Post("/api/people", h.addPerson, d.RequirePermission("account.create"))
}

func (h *handlers) addPerson(w http.ResponseWriter, r *http.Request) {
	var in personFields
	if !kit.Bind(w, r, &in) {
		return
	}
	n, ok := h.checkAccount(w, r, in.accountFields)
	if !ok {
		return
	}
	if in.Extension == nil {
		h.makePerson(w, r, n, nil)
		return
	}
	g := authn.Grants(r)
	if !g.HasIn("extension.edit", n.dept) {
		routeutil.Forbidden(w, r, "extension.edit")
		return
	}
	x := *in.Extension
	if x.Voicemail != nil && !*x.Voicemail && !g.HasIn("voicemail.edit", n.dept) {
		routeutil.Forbidden(w, r, "voicemail.edit")
		return
	}
	if !x.DeskPhone {
		h.makePerson(w, r, n, &x)
		return
	}
	if !g.HasIn("device.edit", n.dept) {
		routeutil.Forbidden(w, r, "device.edit")
		return
	}
	// A desk phone hands out a working SIP login, as POST /api/devices
	// does: a browser session proves the password first
	h.a.StepUpForSessions(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.makePerson(w, r, n, &x)
	})).ServeHTTP(w, r)
}

func (h *handlers) makePerson(w http.ResponseWriter, r *http.Request, n newAccount, x *personExtension) {
	ctx := r.Context()
	sender := securitymail.New(h.d)
	var (
		id      int64
		link    *linkAnswer
		ext     *personExtensionAnswer
		phoneID *string
		boxID   *string
	)
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		var err error
		if id, link, err = h.insertAccount(r, tx, n, sender); err != nil {
			return err
		}
		if x == nil {
			return nil
		}
		name := strings.TrimSpace(strings.TrimSpace(n.in.FirstName) + " " + strings.TrimSpace(n.in.LastName))
		e := calling.Extension{Number: strings.TrimSpace(x.Number), DepartmentID: n.dept, AccountID: &id, Name: name,
			Enabled: true, OutboundCalls: calling.OutboundAll}
		extID, err := h.d.Calling.CreateExtension(ctx, tx, e)
		if err != nil {
			return err
		}
		ext = &personExtensionAnswer{ID: routeutil.IDText(extID), Number: e.Number}
		if err := auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "extension.created", TargetType: "extension",
			TargetID: ext.ID, DepartmentID: n.dept, Details: map[string]any{"number": e.Number, "name": e.Name}}); err != nil {
			return err
		}
		if x.DeskPhone {
			phoneName := strings.TrimSpace(x.DeskPhoneName)
			if phoneName == "" {
				phoneName = name
			}
			dev := calling.Device{ExtensionID: extID, Enabled: true, Kind: calling.DeviceDeskPhone, Name: phoneName}
			devID, _, err := h.d.Calling.CreateDevice(ctx, tx, dev)
			if err != nil {
				return err
			}
			s := routeutil.IDText(devID)
			phoneID = &s
			if err := auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "device.created", TargetType: "device",
				TargetID: s, DepartmentID: n.dept, Details: map[string]any{"extension": e.Number, "name": dev.Name, "kind": dev.Kind}}); err != nil {
				return err
			}
		}
		// The voicemail part makes a box for every extension; make this
		// one now, so the answer names it and the switch below finds it.
		// Only this one: the boxes of other extensions are the voicemail
		// part's, which may be making them at the same moment (#895)
		set, err := voicemail.LoadSettings(ctx, tx)
		if err != nil {
			return err
		}
		box, err := voicemail.EnsureBox(ctx, tx, extID, set.DefaultDelivery, h.a.Now())
		if err != nil {
			return err
		}
		s := routeutil.IDText(box)
		boxID = &s
		if x.Voicemail != nil && !*x.Voicemail {
			if _, err := tx.Exec(ctx, `UPDATE voicemail_boxes SET enabled = 0, updated_at = ? WHERE id = ?`,
				store.TimeValue(h.a.Now()), box); err != nil {
				return err
			}
			if err := auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "voicemail.box_updated", TargetType: "voicemail_box",
				TargetID: s, DepartmentID: n.dept, Details: map[string]any{"enabled": false, "number": e.Number}}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		if p, ok := calling.AsProblem(err); ok {
			routeutil.Fail(w, r, p.Status, "api_errors."+p.Code, p.Code)
			return
		}
		if signin.AccountError(w, r, err) {
			return
		}
		routeutil.Internal(w, r, "create", err)
		return
	}
	sender.Wake()
	if x != nil {
		h.d.Calling.Changed()
		if h.d.Voicemail != nil {
			h.d.Voicemail.Changed()
		}
		h.d.AccessChanged()
	}
	u, ok := h.userAnswer(w, r, id)
	if !ok {
		return
	}
	kit.Created(w, r, personCreated{User: u, PasswordLink: link, Extension: ext, DeskPhoneID: phoneID, VoicemailBoxID: boxID})
}
