package fax

import (
	"errors"
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/fax"
)

// Mail to fax (docs/fax.md, Mail to fax): the mailbox the server reads,
// a test of it, and each person's address with their secret.

func registerMail(d *kit.Deps, h *handlers) {
	r := d.Router
	need := d.RequirePermission("server.config")
	r.Get("/api/fax/mail-to-fax", h.getMail, need)
	r.Patch("/api/fax/mail-to-fax", h.setMail, need, h.a.StepUpForSessions)
	r.Post("/api/fax/mail-to-fax/check", h.checkMail, need, d.Limits.MailTest.Middleware)
	r.Get("/api/fax/mail-to-fax/me", h.myMail, d.RequireAuth)
	r.Post("/api/fax/mail-to-fax/me/secret", h.renewSecret, d.RequireAuth, h.a.NotSignedInAs)
}

// mailView is the settings as the API answers them. The password never
// leaves the server; password_set says whether one is stored.
type mailView struct {
	Enabled     bool       `json:"enabled"`
	Host        string     `json:"host"`
	Port        int        `json:"port"`
	Security    string     `json:"security"`
	Username    string     `json:"username"`
	PasswordSet bool       `json:"password_set"`
	Folder      string     `json:"folder"`
	Address     string     `json:"address"`
	NumberIn    string     `json:"number_in"`
	AuthServID  string     `json:"authserv_id"`
	Secrets     bool       `json:"secrets"`
	Cover       bool       `json:"cover"`
	MaxPerHour  int        `json:"max_per_hour"`
	PollSeconds int        `json:"poll_seconds"`
	Delete      bool       `json:"delete"`
	LastPollAt  httpx.Time `json:"last_poll_at"`
	LastError   string     `json:"last_error"`
}

func (h *handlers) mailView(m fax.MailSettings) mailView {
	st := h.s.MailStatus()
	return mailView{Enabled: m.Enabled, Host: m.Host, Port: m.Port, Security: m.Security, Username: m.Username, PasswordSet: m.Password != "",
		Folder: m.Folder, Address: m.Address, NumberIn: m.NumberIn, AuthServID: m.AuthServID, Secrets: m.Secrets, Cover: m.Cover,
		MaxPerHour: m.MaxPerHour, PollSeconds: m.PollSeconds, Delete: m.Delete, LastPollAt: st.LastPollAt, LastError: st.LastError}
}

// mailSettings reads the settings. A saved password that does not open any
// more is missing in them, so a new one can be saved over it.
func (h *handlers) mailSettings(w http.ResponseWriter, r *http.Request) (fax.MailSettings, bool) {
	if h.s.Sealer() == nil {
		fail(w, r, "", fax.ErrMailOff)
		return fax.MailSettings{}, false
	}
	m, err := fax.LoadMailSettings(r.Context(), h.d.Store, h.s.Sealer())
	if err != nil && !errors.Is(err, fax.ErrMailPasswordRequired) {
		routeutil.Internal(w, r, "mail to fax", err)
		return m, false
	}
	return m, true
}

func (h *handlers) getMail(w http.ResponseWriter, r *http.Request) {
	if m, ok := h.mailSettings(w, r); ok {
		kit.OK(w, r, h.mailView(m))
	}
}

type mailFields struct {
	Enabled     *bool   `json:"enabled"`
	Host        *string `json:"host"`
	Port        *int    `json:"port"`
	Security    *string `json:"security"`
	Username    *string `json:"username"`
	Password    *string `json:"password"`
	Folder      *string `json:"folder"`
	Address     *string `json:"address"`
	NumberIn    *string `json:"number_in"`
	AuthServID  *string `json:"authserv_id"`
	Secrets     *bool   `json:"secrets"`
	Cover       *bool   `json:"cover"`
	MaxPerHour  *int    `json:"max_per_hour"`
	PollSeconds *int    `json:"poll_seconds"`
	Delete      *bool   `json:"delete"`
}

// setMail changes the fields it gets. A password that is left out keeps
// the stored one, but only while the host, the port, the security and the
// user name stay: the password goes only to the server it was typed for.
func (h *handlers) setMail(w http.ResponseWriter, r *http.Request) {
	old, ok := h.mailSettings(w, r)
	if !ok {
		return
	}
	var in mailFields
	if !kit.Bind(w, r, &in) {
		return
	}
	m := old
	changed := []string{}
	str := func(dst *string, v *string, name string) {
		if v != nil && *v != *dst {
			*dst = *v
			changed = append(changed, name)
		}
	}
	num := func(dst *int, v *int, name string) {
		if v != nil && *v != *dst {
			*dst = *v
			changed = append(changed, name)
		}
	}
	flag := func(dst *bool, v *bool, name string) {
		if v != nil && *v != *dst {
			*dst = *v
			changed = append(changed, name)
		}
	}
	flag(&m.Enabled, in.Enabled, "enabled")
	str(&m.Host, in.Host, "host")
	num(&m.Port, in.Port, "port")
	str(&m.Security, in.Security, "security")
	str(&m.Username, in.Username, "username")
	str(&m.Password, in.Password, "password")
	str(&m.Folder, in.Folder, "folder")
	str(&m.Address, in.Address, "address")
	str(&m.NumberIn, in.NumberIn, "number_in")
	str(&m.AuthServID, in.AuthServID, "authserv_id")
	flag(&m.Secrets, in.Secrets, "secrets")
	flag(&m.Cover, in.Cover, "cover")
	num(&m.MaxPerHour, in.MaxPerHour, "max_per_hour")
	num(&m.PollSeconds, in.PollSeconds, "poll_seconds")
	flag(&m.Delete, in.Delete, "delete")
	if m.Enabled && old.Enabled && old.Password == "" && in.Password == nil {
		fail(w, r, "", fax.ErrMailPasswordRequired)
		return
	}
	m, err := fax.CheckMail(m)
	if err != nil {
		fail(w, r, "", err)
		return
	}
	if in.Password == nil && m.Password != "" && !m.SameServer(old) {
		fail(w, r, "", fax.ErrMailPasswordRequired)
		return
	}
	err = h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		if err := fax.SaveMailSettings(r.Context(), tx, h.s.Sealer(), m, h.a.Now()); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "fax_settings.mail_updated", TargetType: "settings", TargetID: "fax_mail",
			Details: map[string]any{"changed": changed, "enabled": m.Enabled}})
	})
	if err != nil {
		fail(w, r, "save mail to fax", err)
		return
	}
	h.s.WakeMail()
	kit.OK(w, r, h.mailView(m))
}

// checkMail signs in to the stored mailbox and opens its folder, without
// reading mail.
func (h *handlers) checkMail(w http.ResponseWriter, r *http.Request) {
	m, ok := h.mailSettings(w, r)
	if !ok {
		return
	}
	if m.Enabled && m.Password == "" {
		fail(w, r, "", fax.ErrMailPasswordRequired)
		return
	}
	if m.Host == "" || m.Username == "" || m.Password == "" {
		fail(w, r, "", fax.ErrMailOff)
		return
	}
	if err := h.s.CheckMailbox(r.Context(), m); err != nil {
		fail(w, r, "check mailbox", err)
		return
	}
	kit.OK(w, r, map[string]bool{"ok": true})
}

// myMailView is how a person sends faxes by mail.
type myMailView struct {
	// Enabled says mail to fax is on.
	Enabled bool `json:"enabled"`
	// CanSend says the person may send faxes by mail: they read a fax
	// box and have an extension.
	CanSend bool `json:"can_send"`
	// Address is the mailbox; PersonalAddress the form the person writes
	// to, with "<number>" where the fax number goes and, for a request that
	// holdsMailSecret, their secret.
	Address         string `json:"address"`
	PersonalAddress string `json:"personal_address"`
	NumberIn        string `json:"number_in"`
	BoxName         string `json:"box_name"`
	FaxNumber       string `json:"fax_number"`
}

func (h *handlers) myMailAnswer(w http.ResponseWriter, r *http.Request, renew bool) {
	m, ok := h.mailSettings(w, r)
	if !ok {
		return
	}
	if !m.Enabled {
		if renew {
			fail(w, r, "", fax.ErrMailOff)
			return
		}
		kit.OK(w, r, myMailView{NumberIn: m.NumberIn})
		return
	}
	id := accountID(r)
	v := myMailView{Enabled: true, Address: m.Address, NumberIn: m.NumberIn}
	b, can, err := fax.MailSender(r.Context(), h.d.Store, id)
	if err != nil {
		routeutil.Internal(w, r, "mail to fax", err)
		return
	}
	can = can && readerID(r) != 0
	mine := holdsMailSecret(r)
	if renew && (!can || !mine) {
		routeutil.Forbidden(w, r, "fax.send")
		return
	}
	if !can {
		kit.OK(w, r, v)
		return
	}
	v.CanSend, v.BoxName, v.FaxNumber = true, b.Name, b.FaxNumber
	secret := ""
	if imp := authn.From(r); imp != nil && imp.Impersonator != nil {
		// The secret sends faxes as the person from any mail program, also
		// once the admin has stopped
		kit.OK(w, r, v)
		return
	}
	if m.Secrets && mine {
		err := h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
			var err error
			if secret, err = h.s.MailSecret(r.Context(), tx, id, renew); err != nil || !renew {
				return err
			}
			return audit(r, tx, auditlog.Entry{Action: "fax.mail_secret_renewed", TargetType: "account", TargetID: idText(id)})
		})
		if err != nil {
			fail(w, r, "mail to fax", err)
			return
		}
	} else if renew {
		fail(w, r, "", fax.ErrMailOff)
		return
	}
	v.PersonalAddress = fax.PersonalAddress(m, secret)
	kit.OK(w, r, v)
}

func (h *handlers) myMail(w http.ResponseWriter, r *http.Request) { h.myMailAnswer(w, r, false) }

func (h *handlers) renewSecret(w http.ResponseWriter, r *http.Request) { h.myMailAnswer(w, r, true) }
