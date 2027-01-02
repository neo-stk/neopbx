package main

import (
	"context"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
	"github.com/neodeskapp/neopbx/neopbx-server/onsite"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts"
	"github.com/neodeskapp/neopbx/neopbx-server/serverzone"
)

// tellOnSite runs the notices of emergency calls (package onsite) until ctx
// ends. The call engine hands them over from its start (callFeatures.onsite);
// those from before wait.
func tellOnSite(ctx context.Context, n *onsite.Notifier, db *store.DB, srv *console.Server, calls *calling.Store, link *pbx.Service, lib *prompts.Library, cfg *config.Config) {
	deps := srv.Deps()
	t := &onsite.Teller{DB: db, I18n: deps.I18n, Language: deps.DefaultLanguage, Zone: serverzone.Location, Mail: deps.Mail,
		Plan: func(ctx context.Context) *numbering.Plan {
			r, err := calls.Directory().Routing(ctx)
			if err != nil {
				return nil
			}
			return r.Plan
		},
		Post: srv.Chat().PostNotice, Ring: link.MakeCall,
		Player: func(_ context.Context, extensionID string) prompts.Player {
			return prompts.Player{Library: lib, Languages: prompts.Languages("", "", "", deps.DefaultLanguage()), Extension: extensionID, Location: serverzone.Location()}
		}}
	n.Places = func(ctx context.Context) (onsite.Places, error) { return onsite.Read(ctx, db) }
	n.Describe = func(ctx context.Context, notice *onsite.Notice) error { return onsite.Describe(ctx, db, notice) }
	n.Ways = t.Ways()
	go n.Run(ctx)
}
