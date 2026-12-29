package main

import (
	"context"
	"log"
	"sync/atomic"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/eventlog"
	"github.com/neodeskapp/neopbx/neopbx-server/failover"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// standbyPair is the active server's side of a pair (failover.Active) with this
// server's Asterisk. link is set once the link to it runs.
type standbyPair struct {
	*failover.Active
	link atomic.Pointer[pbx.Service]
}

func newStandbyPair(cfg *config.Config, db *store.DB, sealer *auth.Sealer) *standbyPair {
	backups := backup.NewService(backup.Options{Env: backup.Env{Config: cfg, Store: db, Version: version()}, Sealer: sealer})
	p := &standbyPair{}
	p.Active = failover.NewActive(failover.ActiveOptions{
		Config: cfg,
		Targets: func(ctx context.Context) ([]target.Settings, error) {
			sch, err := backups.Schedule(ctx)
			if err != nil {
				return nil, err
			}
			var out []target.Settings
			for _, id := range sch.TargetIDs {
				if row, err := backups.Target(ctx, id); err == nil && row.Enabled {
					out = append(out, row.Settings)
				}
			}
			return out, nil
		},
		LinesOut: func(ctx context.Context, out bool) {
			if out && cfg.Asterisk && !cfg.AsteriskSimulated {
				// At once, also while the link is not there yet. What Asterisk does
				// not take now, the next configuration brings
				ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
				pbx.SignOutLines(ctx, cfg.AsteriskConfigDir, pbx.NewControl(cfg.AsteriskControl))
				cancel()
			}
			if l := p.link.Load(); l != nil {
				l.Changed()
			}
		},
		HasLines: func() bool { l := p.link.Load(); return l != nil && l.Connected() },
		SignInAgain: func(context.Context) {
			if l := p.link.Load(); l != nil {
				l.SignInAgain()
			}
		},
		Tell: func(ctx context.Context, state string) {
			code, details := eventlog.CodeFailoverOtherActive, map[string]string{"state": state}
			if state == failover.OtherNoLines {
				code, details = eventlog.CodeFailoverNoLines, nil
			}
			if err := eventlog.Write(ctx, db, code, details, time.Now()); err != nil {
				log.Printf("WARN: event of the other active server: %v", err)
			}
			if err := auditlog.Write(ctx, db, auditlog.Actor{Via: auditlog.ViaSystem}, auditlog.Entry{Action: "standby.other_active", TargetType: "server",
				Details: map[string]any{"state": state}}); err != nil {
				log.Printf("WARN: audit entry of the other active server: %v", err)
			}
		},
	})
	return p
}

// Fill leaves the sign-ins of the lines out of Asterisk's configuration while
// this server has stepped back.
func (p *standbyPair) Fill(_ context.Context, m *pbx.Model) error {
	m.Asterisk.LinesOut = p.LinesAreOut()
	return nil
}
