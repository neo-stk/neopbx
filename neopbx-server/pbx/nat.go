package pbx

import (
	"context"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
)

// natCheck keeps what the last check of the NAT settings found: it looks
// names up, so a page that asks often does not check each time.
type natCheck struct {
	mu    sync.Mutex
	known bool
	cfg   astconf.Config
	at    time.Time
	found []astconf.NATProblem
}

// natCheckEvery is how long a finding holds, natCheckBudget how long a check
// waits for names: one without an answer finds nothing.
const (
	natCheckEvery  = time.Minute
	natCheckBudget = time.Second
)

// applied takes the configuration Asterisk has now, for the next check.
func (c *natCheck) applied(cfg astconf.Config) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cfg = astconf.Config{System: cfg.System, Trunks: slices.Clone(cfg.Trunks)}
	c.known, c.at = true, time.Time{}
}

func (s *Service) natView() astconf.NATView {
	return astconf.NATView{Lookup: astconf.Remember(s.o.Lookup), Source: s.o.SendsFrom}
}

// NATProblems says what is wrong with the external address and the local
// networks, as far as the server sees it without a call: from the names, its
// own routes and the addresses phones registered from.
func (s *Service) NATProblems(ctx context.Context) []astconf.NATProblem {
	if s == nil || s.o.SendsFrom == nil {
		return nil
	}
	c := &s.nat
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.known || !c.at.IsZero() && s.clock.Now().Sub(c.at) < natCheckEvery {
		return c.found
	}
	ctx, cancel := context.WithTimeout(ctx, natCheckBudget)
	defer cancel()
	var phones []netip.Addr
	if s.o.Control != nil {
		if text, err := s.o.Control.Command(ctx, "pjsip show contacts"); err == nil {
			phones = ParsePhoneAddresses(text)
		}
	}
	c.found, c.at = s.natView().Problems(ctx, c.cfg, phones), s.clock.Now()
	return c.found
}

// LineNAT is what the check of one line's NAT settings found.
type LineNAT struct {
	astconf.NATProblem
	// External are the external address as set and the addresses it stands
	// for.
	External    string
	ExternalIPs []netip.Addr
	// Behind says that the server reaches the provider, which has a public
	// address, from a private one: only the provider can tell at which
	// address it sees the server.
	Behind bool
	// Bind is the address the server's SIP is bound to, "" for any.
	Bind string
}

// CheckLineNAT checks the NAT settings of one line now, by trunk id.
func (s *Service) CheckLineNAT(ctx context.Context, id string) LineNAT {
	if s == nil || s.o.SendsFrom == nil {
		return LineNAT{}
	}
	s.nat.mu.Lock()
	cfg := s.nat.cfg
	s.nat.mu.Unlock()
	i := slices.IndexFunc(cfg.Trunks, func(t astconf.Trunk) bool { return t.ID == id })
	if i < 0 {
		return LineNAT{}
	}
	ctx, cancel := context.WithTimeout(ctx, natCheckBudget)
	defer cancel()
	v := s.natView()
	out := LineNAT{External: cfg.System.ExternalAddress}
	var public netip.Addr
	out.NATProblem, public = v.Line(ctx, cfg.System, cfg.Trunks[i])
	out.Behind = public.IsValid()
	ips, known := v.ExternalIPs(ctx, cfg.System)
	out.ExternalIPs = ips
	if known && len(ips) == 0 && out.External != "" || cfg.System.ExternalUnresolved() && out.Kind != astconf.NATExternalPrivate {
		out.Kind = astconf.NATExternalUnknown
	}
	if bind, err := netip.ParseAddr(cfg.System.UDP.Address); err == nil && !bind.IsUnspecified() {
		out.Bind = bind.String()
	}
	return out
}

// SeenAt adds the address the provider sees the server at: another one than
// the external address is the wrong setting, and a missing one is known now.
// The other side can write anything there, so only a public address counts,
// and all it does is name an address for the admin to look at.
func (l LineNAT) SeenAt(seen netip.Addr) LineNAT {
	if !l.Behind || !astconf.PublicIPv4(seen) {
		return l
	}
	switch {
	case l.Kind == astconf.NATExternalMissing:
		l.Address = seen
	case l.Kind == "" && len(l.ExternalIPs) > 0 && !slices.Contains(l.ExternalIPs, seen):
		l.Kind, l.Address = astconf.NATExternalWrong, seen
	}
	return l
}
