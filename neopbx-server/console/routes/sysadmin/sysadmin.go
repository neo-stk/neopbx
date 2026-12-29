// Package sysadmin holds the routes of the server's own administration
// that are not settings of a calling feature (docs/system.md): updates,
// storage and retention, system notifications, the texts of the mails, the
// advanced settings and the standby server.
package sysadmin

import (
	"context"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/alerts"
	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinsettings"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/failover"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/mailtemplates"
	"github.com/neodeskapp/neopbx/neopbx-server/storage"
	"github.com/neodeskapp/neopbx/neopbx-server/updater"
)

type handlers struct {
	d       *kit.Deps
	updates *updater.Service
	storage *storage.Watcher
	alerts  *alerts.Notifier
	standby *failover.Service
	a       *authn.Service
	// standbyRunning says this start runs as a standby server.
	standbyRunning bool
}

func (h *handlers) sealer() *auth.Sealer { return h.a.Sealer() }

// Register adds the routes and the background jobs.
func Register(d *kit.Deps, a *authn.Service) *updater.Service {
	h := &handlers{d: d, a: a, updates: newUpdater(d), storage: &storage.Watcher{Config: d.Config, DB: d.Store}, alerts: newNotifier(d)}
	view := d.RequirePermission("server.config")
	restore := d.RequirePermission("backup.restore")
	step := a.StepUpForSessions

	d.Router.Get("/api/system/updates", h.getUpdates, view)
	d.Router.Post("/api/system/updates/check", h.checkUpdates, view)
	d.Router.Post("/api/system/updates/install", h.installUpdate, view, step)
	d.Router.Delete("/api/system/updates/request", h.cancelUpdate, view, step)
	d.Router.Post("/api/system/updates/go-back", h.goBack, view, step)
	d.Router.Post("/api/system/updates/upload", h.uploadUpdate, view, step, kit.TakesUpload(updateUploadTypes...))
	d.Router.Get("/api/system/ssh", h.getSSH, view)
	// SSH on gives root on the machine: server.ssh, the owner's by default
	d.Router.Put("/api/system/ssh", h.switchSSHOn, d.RequirePermission("server.ssh"), step)
	d.Router.Delete("/api/system/ssh", h.switchSSHOff, view, step)
	d.Router.Get("/api/system/os", h.getOS, view)
	d.Router.Put("/api/system/os", h.saveOS, view, step)
	d.Router.Get("/api/settings/updates", h.getUpdateSettings, view)
	d.Router.Put("/api/settings/updates", h.saveUpdateSettings, view, step)

	d.Router.Get("/api/system/clock", h.getClock, view)

	d.Router.Get("/api/system/storage", h.getStorage, view)
	d.Router.Post("/api/system/storage/measure", h.measureStorage, view)
	d.Router.Get("/api/settings/storage", h.getStorageSettings, view)
	d.Router.Put("/api/settings/storage", h.saveStorageSettings, view, step)

	d.Router.Get("/api/settings/alerts", h.getAlerts, view)
	d.Router.Put("/api/settings/alerts", h.saveAlerts, view, step)
	d.Router.Post("/api/settings/alerts/test", h.testAlerts, view)

	d.Router.Get("/api/system/parameters", h.parameters, view)

	d.Router.Get("/api/mail-templates", h.listMailTemplates, view)
	d.Router.Get("/api/mail-templates/{name}", h.getMailTemplate, view)
	// The texts of sign-in mails are sign-in settings (signinsettings,
	// decision P148a); the other mails' are not
	d.Router.Put("/api/mail-templates/{name}", h.saveMailTemplate, view, step, signinsettings.ChangesPart(d, a, signinsettings.AreaMailTexts))
	d.Router.Delete("/api/mail-templates/{name}", h.resetMailTemplate, view, step, signinsettings.ChangesPart(d, a, signinsettings.AreaMailTexts))
	d.Router.Post("/api/mail-templates/{name}/preview", h.previewMailTemplate, view)

	d.Router.Get("/api/system/standby", h.getStandby, view)
	d.Router.Put("/api/system/standby", h.saveStandby, restore, routeutil.RestoreNeedsConsole(a, "api_errors.standby_needs_console", "standby_needs_console"))
	d.Router.Post("/api/system/standby/sync", h.syncStandby, view)
	d.Router.Post("/api/system/standby/take-over", h.takeOver, restore, routeutil.RestoreNeedsConsole(a, "api_errors.standby_needs_console", "standby_needs_console"))
	d.Router.Post("/api/system/standby/go-on", h.goOn, restore, routeutil.RestoreNeedsConsole(a, "api_errors.standby_needs_console", "standby_needs_console"))

	if d.Store == nil {
		return h.updates
	}
	h.standby = newStandby(d, a)
	d.Metrics.ReadStandby(func() (ok, known bool) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		st, err := failover.LastSync(ctx, d.Store)
		return st.SyncError == "", err == nil && !st.SyncTried.IsZero()
	})
	if saved, err := d.Store.AllConfig(context.Background()); err == nil {
		h.standbyRunning = failover.IsStandby(saved)
	}
	if d.I18n != nil {
		if err := mailtemplates.Load(context.Background(), d.Store, d.I18n); err != nil {
			logging.Logf("mail templates", "WARN: the changed texts of the mails: %v", err)
		}
	}
	d.Job("update check", h.runUpdateChecks)
	d.Job("manager script", h.runManagerRenewal)
	d.Job("ssh results", h.auditSSHResults)
	d.Job("restarts for updates", h.auditOSRestarts)
	d.Job("storage", h.storage.Run)
	d.Job("standby", h.standby.Run)
	if d.Mail != nil && d.I18n != nil {
		d.Job("system notifications", h.alerts.Run)
	}
	return h.updates
}

// setConfig saves a setting inside a transaction, like store.SetConfig.
func setConfig(ctx context.Context, q store.Querier, key, value string) error {
	err := store.PutConfig(ctx, q, key, value, time.Now())
	return err
}

// getConfig reads a setting, "" when it was never saved or does not read.
func getConfig(ctx context.Context, db *store.DB, key string) string {
	v, _, err := db.GetConfig(ctx, key)
	if err != nil {
		return ""
	}
	return v
}
