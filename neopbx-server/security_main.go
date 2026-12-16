package main

import (
	"context"
	"log"
	"net"
	"net/netip"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/ami"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/bridges"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/jobs"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/security"
)

// newSecurity makes the attack protection and the limits of outside
// calls and reads them from the store (docs/security.md). Core calling
// asks the limits on every outside call. A list that cannot be read is
// logged; the server starts with an empty one and reads it again every
// 15 seconds.
func newSecurity(ctx context.Context, cfg *config.Config, db *store.DB, bus *events.Bus, calls *calling.Store) (*security.Service, *security.CallLimits) {
	sec := security.New(security.Options{DB: db, Bus: bus})
	if err := sec.Load(ctx); err != nil {
		log.Printf("WARN: the address list: %v", err)
	}
	limits := security.NewCallLimits(db, nil, func() *time.Location { return cfg.TimeZone })
	if err := limits.Refresh(ctx); err != nil {
		log.Printf("WARN: the call limits: %v", err)
	}
	calls.SetGuard(limits)
	return sec, limits
}

// securityPart adds the address list and the manager interface to
// Asterisk's configuration and starts the job that reads Asterisk's
// security events, with NEOPBX_ASTERISK_AMI_PORT not 0. The same
// connection reads how far a running fax got (docs/fax.md); the second
// result is nil without the manager interface.
func securityPart(cfg *config.Config, sec *security.Service, ariPassword string, registry *jobs.Registry) (security.Part, engine.FaxSessionReader) {
	part := security.Part{S: sec, AMIPort: cfg.AsteriskAMIPort, AMISecret: security.AMISecretFrom(ariPassword)}
	// A simulated Asterisk (NEOPBX_ASTERISK_SIMULATED) has no manager
	// interface to report attacks; the ACL is still written.
	if cfg.AsteriskAMIPort == 0 || sec == nil || cfg.AsteriskSimulated {
		return part, nil
	}
	client := ami.New(ami.Config{
		Addr:     net.JoinHostPort(cfg.ARIHost, strconv.Itoa(cfg.AsteriskAMIPort)),
		Username: astconf.AMIUser,
		Secret:   part.AMISecret,
		OnState: func(err error) {
			if err != nil {
				log.Printf("WARN: Asterisk's security events: %v", err)
			}
		},
	})
	sec.SetSIPWatcher(client.Connected)
	registry.Add("sip attack detection", func(ctx context.Context) {
		client.Run(ctx, func(e ami.Event) {
			sec.HandleSecurityEvent(ctx, security.SecurityEvent{Name: e.Name(), Service: e["Service"],
				AccountID: e["AccountID"], RemoteAddress: e["RemoteAddress"]})
		})
	})
	return part, amiFaxSessions{s: &ami.FaxSessions{C: client}}
}

// amiFaxSessions reads a running fax's state through AMI.
type amiFaxSessions struct{ s *ami.FaxSessions }

// FaxRunning tells whether Asterisk runs a fax on the file.
func (a amiFaxSessions) FaxRunning(ctx context.Context, file string) (bool, error) {
	return a.s.Running(ctx, file)
}

// ForgetFaxSession drops the session number kept for a channel whose fax
// ended.
func (a amiFaxSessions) ForgetFaxSession(channel string) { a.s.Forget(channel) }

func (a amiFaxSessions) FaxSession(ctx context.Context, channel string) (engine.FaxSessionState, error) {
	st, err := a.s.Session(ctx, channel)
	if err != nil {
		return engine.FaxSessionState{}, err
	}
	done := st.PagesSent
	if st.Operation == "receive" {
		done = st.PagesRecv
	}
	return engine.FaxSessionState{Page: st.Page, PagesDone: done, RateBPS: st.RateBPS, Negotiated: st.Negotiated}, nil
}

// startSIPBlocker starts the job that keeps the firewall set of blocked
// SIP addresses in step with the block list (decision P154), where the
// server may change the firewall: nft is installed and the server has
// CAP_NET_ADMIN, which the installer and the compose file grant only on
// request. Elsewhere, or with NEOPBX_SIP_FIREWALL=off, Asterisk's ACL
// keeps them out and the status says why.
func startSIPBlocker(ctx context.Context, cfg *config.Config, db *store.DB, sec *security.Service, contacts func(context.Context) ([]netip.Addr, error),
	registry *jobs.Registry) *security.SIPBlocker {
	b := &security.SIPBlocker{S: sec, Contacts: contacts}
	table := ""
	switch {
	case cfg.SIPFirewall == "off":
		b.Reason = security.FirewallOff
	case cfg.AsteriskSimulated:
		// A simulated Asterisk listens on no SIP port
		b.Reason = security.FirewallOff
	default:
		// The table is named after this server, so two on one host keep
		// a table each
		id, err := bridges.ServerID(ctx, db)
		name, ok := security.FirewallTableName(id)
		if err != nil || !ok {
			log.Printf("WARN: blocked SIP addresses: no id for the firewall table (%v)", err)
			b.Reason = security.FirewallFailed
			break
		}
		table = name
		fw, reason := detectFirewall(ctx, table)
		if fw == nil {
			b.Reason = reason
		} else {
			b.Firewall = fw
		}
	}
	sec.SetSIPBlocker(b)
	// In both modes the job keeps the addresses that are never blocked up
	// to date; with the firewall it keeps the table too
	registry.Add("sip firewall", b.Run)
	if b.Firewall == nil {
		log.Printf("Blocked SIP addresses: Asterisk rejects them (firewall: %s)", b.Reason)
		return b
	}
	log.Printf("Blocked SIP addresses: the firewall drops them (nftables table inet %s)", table)
	return b
}

// detectFirewall finds out whether the server may manage its table; tests
// replace it.
var detectFirewall = func(ctx context.Context, table string) (security.Firewall, string) {
	fw, reason := security.DetectNFTables(ctx, table)
	if fw == nil {
		return nil, reason
	}
	return fw, reason
}
