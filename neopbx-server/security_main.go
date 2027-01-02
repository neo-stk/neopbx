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
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/jobs"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/events"
	"github.com/neodeskapp/neopbx/neopbx-server/security"
	"github.com/neodeskapp/neopbx/neopbx-server/serverzone"
	"github.com/neodeskapp/neopbx/neopbx-server/sites"
)

// newSecurity makes the attack protection and the limits of outside
// calls and reads them from the store (docs/security.md). Core calling
// asks the limits on every outside call. A list that cannot be read is
// logged; the server starts with an empty one and reads it again every
// 15 seconds.
func newSecurity(ctx context.Context, cfg *config.Config, db *store.DB, bus *events.Bus, calls *calling.Store) (*security.Service, *security.CallLimits) {
	sec := security.New(security.Options{DB: db, Bus: bus})
	sec.SetGateways(func(ctx context.Context) ([]netip.Addr, error) { return sites.GatewayAddresses(ctx, db) })
	if err := sec.Load(ctx); err != nil {
		log.Printf("WARN: the address list: %v", err)
	}
	limits := security.NewCallLimits(db, nil, serverzone.Location)
	limits.Bus = bus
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
			if e.Name() == security.LimitEvent {
				dropped, _ := strconv.Atoi(e["Dropped"])
				sec.HandleRequestLimit(ctx, security.LimitReport{Address: e["Address"], User: e["User"], Limit: e["Limit"],
					Registered: e["Registered"] == "yes", Dropped: dropped})
				return
			}
			sec.HandleManagerEvent(ctx, e)
		})
	})
	return part, amiFaxSessions{s: &ami.FaxSessions{C: client}}
}

// amiFaxSessions reads a running fax's state through AMI.
type amiFaxSessions struct{ s *ami.FaxSessions }

// FaxState reads the fax Asterisk runs on the file; runs is false when none
// does.
func (a amiFaxSessions) FaxState(ctx context.Context, file string) (st engine.FaxSessionState, runs bool, err error) {
	x, runs, err := a.s.OnFile(ctx, file)
	return faxStateOf(x), runs, err
}

// faxStateOf is the engine's form of what AMI says of a fax.
func faxStateOf(st ami.FaxSession) engine.FaxSessionState {
	done := st.PagesSent
	if st.Operation == "receive" {
		done = st.PagesRecv
	}
	return engine.FaxSessionState{Page: st.Page, PagesDone: done, RateBPS: st.RateBPS, Negotiated: st.Negotiated, ECM: st.ECM,
		T38: st.Type == "T.38"}
}

// ForgetFaxSession drops the session number kept for a channel whose fax
// ended.
func (a amiFaxSessions) ForgetFaxSession(channel string) { a.s.Forget(channel) }

func (a amiFaxSessions) FaxSession(ctx context.Context, channel string) (engine.FaxSessionState, error) {
	st, err := a.s.Session(ctx, channel)
	if err != nil {
		return engine.FaxSessionState{}, err
	}
	return faxStateOf(st), nil
}

// startSIPBlocker starts the job that keeps the firewall set of blocked
// SIP addresses in step with the block list (decisions P154, P154b), where
// the firewall helper runs: the installer starts it only with
// --sip-firewall, and it alone may change the firewall. Elsewhere, or with
// NEOPBX_SIP_FIREWALL=off, Asterisk's ACL keeps them out and the status
// says why. While NeoPBX's module in Asterisk holds the list (inModule), the
// set is empty.
func startSIPBlocker(ctx context.Context, cfg *config.Config, sec *security.Service, contacts func(context.Context) (map[string][]netip.Addr, error),
	resolve func(context.Context, string) ([]netip.Addr, error), held func() bool, heldReason func() string, inModule func() bool, registry *jobs.Registry) *security.SIPBlocker {
	b := &security.SIPBlocker{S: sec, Contacts: contacts, Resolve: resolve, Held: held, HeldReason: heldReason, InModule: inModule}
	switch {
	case cfg.SIPFirewall == "off":
		b.Reason = security.FirewallOff
		// A table a helper still keeps would no longer follow the list: the
		// server asks until a helper answers, also one that starts after it
		// (decision P154d)
		go func() {
			for {
				if removeFirewallTable(ctx, cfg.SIPFirewallSocket, cfg.Instance) == nil {
					log.Printf("Blocked SIP addresses: the firewall helper removed its table (NEOPBX_SIP_FIREWALL=off)")
					return
				}
				select {
				case <-ctx.Done():
					return
				case <-time.After(offRemoveRetry):
				}
			}
		}()
	case cfg.AsteriskSimulated:
		// A simulated Asterisk listens on no SIP port
		b.Reason = security.FirewallOff
	default:
		b.Firewall, b.Reason = detectFirewall(ctx, cfg.SIPFirewallSocket, cfg.Instance)
	}
	sec.SetSIPBlocker(b)
	// In both modes the job keeps the addresses that are never blocked up
	// to date; with the firewall it keeps the table too
	registry.Add("sip firewall", b.Run)
	if b.Firewall == nil || b.Reason != "" {
		log.Printf("Blocked SIP addresses: Asterisk rejects them (firewall: %s); the server takes the firewall helper up when it answers", b.Reason)
		return b
	}
	log.Printf("Blocked SIP addresses: the firewall drops them (the firewall helper's table inet neopbx_sip_%s)", cfg.Instance)
	return b
}

// detectFirewall asks the firewall helper, removeFirewallTable asks it to
// remove its table; tests replace them.
var (
	detectFirewall      = security.DetectHelper
	removeFirewallTable = security.RemoveTable
)

// offRemoveRetry is how often a server with the switch off asks again for
// the removal of a helper's table until one answers; tests shorten it.
var offRemoveRetry = 30 * time.Second
