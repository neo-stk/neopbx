package sysadmin

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/alerts"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/serverzone"
)

// AlertSettings is GET and PUT /api/settings/alerts.
type AlertSettings struct {
	Topics          []AlertTopic `json:"topics"`
	ToAdmins        bool         `json:"to_admins"`
	Addresses       []string     `json:"addresses"`
	IntervalMinutes int          `json:"interval_minutes"`
	// MailReady says whether the server can send mail at all.
	MailReady bool `json:"mail_ready"`
	// AdminRecipients counts the owners and system admins with an address.
	AdminRecipients int `json:"admin_recipients"`
}

// AlertTopic is one topic with the event codes it covers.
type AlertTopic struct {
	Key   string   `json:"key"`
	On    bool     `json:"on"`
	Codes []string `json:"codes"`
}

func newNotifier(d *kit.Deps) *alerts.Notifier {
	return &alerts.Notifier{DB: d.Store, Mail: d.Mail, I18n: d.I18n,
		PublicURL:       func() string { return d.ConsoleURL(d.PublicURL(context.Background()), "") },
		Zone:            serverzone.Location,
		DefaultLanguage: d.DefaultLanguage}
}

func (h *handlers) alertAnswer(ctx context.Context, s alerts.Settings) (AlertSettings, error) {
	out := AlertSettings{ToAdmins: s.ToAdmins, Addresses: s.Addresses, IntervalMinutes: s.IntervalMinutes}
	for _, t := range alerts.Topics {
		out.Topics = append(out.Topics, AlertTopic{Key: t.Key, On: s.Topics[t.Key], Codes: t.Codes})
	}
	if h.d.Mail != nil {
		_, ready, err := h.d.Mail.Ready(ctx, h.d.Store)
		if err != nil {
			return out, err
		}
		out.MailReady = ready
	}
	admins, err := h.alerts.Recipients(ctx, alerts.Settings{ToAdmins: true})
	if err != nil {
		return out, err
	}
	out.AdminRecipients = len(admins)
	return out, nil
}

func (h *handlers) getAlerts(w http.ResponseWriter, r *http.Request) {
	s, err := alerts.Read(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "alert settings", err)
		return
	}
	a, err := h.alertAnswer(r.Context(), s)
	if err != nil {
		routeutil.Internal(w, r, "alert settings", err)
		return
	}
	kit.OK(w, r, a)
}

func (h *handlers) saveAlerts(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Topics          map[string]bool `json:"topics"`
		ToAdmins        *bool           `json:"to_admins"`
		Addresses       []string        `json:"addresses"`
		IntervalMinutes *int            `json:"interval_minutes"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	ctx := r.Context()
	s, err := alerts.Read(ctx, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "alert settings", err)
		return
	}
	for k, v := range in.Topics {
		s.Topics[k] = v
	}
	if in.ToAdmins != nil {
		s.ToAdmins = *in.ToAdmins
	}
	if in.Addresses != nil {
		s.Addresses = in.Addresses
	}
	if in.IntervalMinutes != nil {
		s.IntervalMinutes = *in.IntervalMinutes
	}
	if err := s.Check(); err != nil {
		var bad *alerts.ErrSettings
		field := "topics"
		if errors.As(err, &bad) {
			field = bad.Field
		}
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.alerts_"+field+"_invalid", "alerts_"+field+"_invalid")
		return
	}
	err = h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := alerts.Save(ctx, tx, s, time.Now()); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "settings.alerts_changed", TargetType: "settings",
			Details: map[string]any{"topics": s.Topics, "to_admins": s.ToAdmins, "addresses": len(s.Addresses), "interval_minutes": s.IntervalMinutes}})
	})
	if err != nil {
		routeutil.Internal(w, r, "alert settings", err)
		return
	}
	a, err := h.alertAnswer(ctx, s)
	if err != nil {
		routeutil.Internal(w, r, "alert settings", err)
		return
	}
	kit.OK(w, r, a)
}

type alertTest struct {
	Sent int `json:"sent"`
}

func (h *handlers) testAlerts(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	s, err := alerts.Read(ctx, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "alert test", err)
		return
	}
	n, err := h.alerts.Test(ctx, s)
	switch {
	case errors.Is(err, alerts.ErrNoMail):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.mail_not_configured", "mail_not_configured")
		return
	case errors.Is(err, alerts.ErrNoRecipients):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.alerts_no_recipients", "alerts_no_recipients")
		return
	case err != nil:
		routeutil.Internal(w, r, "alert test", err)
		return
	}
	if err := auditlog.Write(ctx, h.d.Store, authn.Actor(r), auditlog.Entry{Action: "settings.alerts_tested", TargetType: "settings",
		Details: map[string]any{"sent": n}}); err != nil {
		routeutil.Internal(w, r, "audit", err)
		return
	}
	kit.OK(w, r, alertTest{Sent: n})
}
