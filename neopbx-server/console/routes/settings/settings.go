// Package settings holds the routes of the server's settings pages in the
// console's settings frame: General (name, default language, time zone,
// formats), Network for calls (SIP and RTP ports, NAT) and Appearance
// (product name, logos, favicon, themes, accents). Sign-in has its routes
// in package me.
//
// Every route asks for server.config, and every change a step-up from a
// browser session (not from an API token). Every change writes one audit
// entry with the action literal at the call, in the same transaction as
// the change.
package settings

import (
	"context"
	"net/http"
	"os"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/console/authn"
	"github.com/neo-stk/neopbx/neopbx-server/console/branding"
	"github.com/neo-stk/neopbx/neopbx-server/console/config"
	"github.com/neo-stk/neopbx/neopbx-server/console/kit"
	"github.com/neo-stk/neopbx/neopbx-server/console/store"
	"github.com/neo-stk/neopbx/neopbx-server/events"
)

// Permission is what every route of the group asks for.
const Permission = "server.config"

type handlers struct {
	d     *kit.Deps
	a     *authn.Service
	brand *branding.Service
	// getenv reads the environment, for the values a setting falls back to
	getenv func(string) string
}

// Register adds the group's routes.
func Register(d *kit.Deps, a *authn.Service, brand *branding.Service) {
	h := &handlers{d: d, a: a, brand: brand, getenv: os.Getenv}
	need := d.RequirePermission(Permission)
	// A browser session proves the password again before a change; an API
	// token with server.config does not (decision P26)
	step := a.StepUpForSessions
	d.Router.Get("/api/settings/general", h.general, need)
	d.Router.Patch("/api/settings/general", h.saveGeneral, need, step)
	d.Router.Get("/api/settings/network", h.network, need)
	d.Router.Patch("/api/settings/network", h.saveNetwork, need, step)
	d.Router.Get("/api/settings/appearance", h.appearance, need)
	d.Router.Patch("/api/settings/appearance", h.saveAppearance, need, step)
	d.Router.Put("/api/settings/appearance/files/{kind}", h.putFile, need, step)
	d.Router.Delete("/api/settings/appearance/files/{kind}", h.deleteFile, need, step)
	d.Router.Post("/api/settings/appearance/themes", h.createTheme, need, step)
	d.Router.Patch("/api/settings/appearance/themes/{id}", h.updateTheme, need, step)
	d.Router.Delete("/api/settings/appearance/themes/{id}", h.deleteTheme, need, step)
}

// now is the sign-in service's clock, so tests move it.
func (h *handlers) now() time.Time {
	if h.a != nil {
		return h.a.Now()
	}
	return time.Now()
}

// current is the configuration with the saved settings over the
// environment, as the server would read it now.
func (h *handlers) current(ctx context.Context) (*config.Config, error) {
	saved, err := h.d.Store.AllConfig(ctx)
	if err != nil {
		return nil, err
	}
	cfg, _ := config.Load(h.getenv, saved)
	return cfg, nil
}

// changed tells the parts that read the saved settings (the link to
// Asterisk among them) that they changed.
func (h *handlers) changed() {
	if h.d.Bus != nil {
		h.d.Bus.SettingsChanged(events.SettingsConfig)
	}
}

// setConfig saves or removes one row of server_config in a transaction.
func setConfig(ctx context.Context, tx *store.Tx, key, value string, now time.Time) error {
	return branding.SetConfig(ctx, tx, key, value, now)
}

// fail answers an error with a text of the language files.
func fail(w http.ResponseWriter, r *http.Request, status int, key, code string, vars kit.Vars) {
	kit.FailCode(w, r, status, kit.T(r, key, vars), code)
}
