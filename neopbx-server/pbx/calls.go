package pbx

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
)

// ErrOff is returned by the call methods while the server runs without
// Asterisk (NEOPBX_ASTERISK off).
var ErrOff = errors.New("pbx: the server runs without Asterisk")

// Calls lists the live calls of the engine.
func (s *Service) Calls(ctx context.Context) ([]engine.CallSnapshot, error) {
	if s == nil {
		return nil, ErrOff
	}
	return s.eng.Calls(ctx)
}

// MakeCall asks the engine to make a call for an extension.
func (s *Service) MakeCall(ctx context.Context, req engine.CallRequest) (string, error) {
	if s == nil {
		return "", ErrOff
	}
	return s.eng.MakeCall(ctx, req)
}

// PickUp picks up a ringing call from an extension's own devices
// (engine.PickUp).
func (s *Service) PickUp(ctx context.Context, req engine.PickupRequest) (engine.PickedCall, error) {
	if s == nil {
		return engine.PickedCall{}, ErrOff
	}
	return s.eng.PickUp(ctx, req)
}

// HangUp ends a live call (engine.HangUp).
func (s *Service) HangUp(ctx context.Context, id string, opts ...engine.ControlOption) error {
	if s == nil {
		return ErrOff
	}
	return s.eng.HangUp(ctx, id, opts...)
}

// TrunkStates returns what the engine knows of each trunk.
func (s *Service) TrunkStates(ctx context.Context) (map[string]engine.TrunkState, error) {
	if s == nil {
		return nil, ErrOff
	}
	return s.eng.TrunkStates(ctx)
}

// Registration is a trunk's state in Asterisk.
type Registration struct {
	// Known is false when Asterisk has no endpoint for the trunk.
	Known bool
	// Reachable is whether Asterisk reaches the provider (qualify), nil
	// when it does not check.
	Reachable *bool
	// Status is the outbound registration's state as Asterisk names it
	// ("Registered", "Unregistered", "Rejected"), "" for a trunk that
	// does not register or when Asterisk could not be asked.
	Status string
}

// TrunkRegistrations asks Asterisk about trunks by their endpoint names
// (trk-<id>): the endpoint over ARI, the registrations over the control
// socket.
func (s *Service) TrunkRegistrations(ctx context.Context, resources []string) (map[string]Registration, error) {
	if s == nil {
		return nil, ErrOff
	}
	out := map[string]Registration{}
	for _, r := range resources {
		var reg Registration
		ep, err := s.o.Link.Endpoint(ctx, "PJSIP", r)
		if err == nil {
			reg.Known = true
			up := ep.State == asterisk.EndpointOnline
			if ep.State != asterisk.EndpointUnknown {
				reg.Reachable = &up
			}
		}
		out[r] = reg
	}
	if s.o.Control != nil {
		if regs, err := s.pollRegistrations(ctx); err == nil {
			for name, status := range regs {
				if reg, ok := out[name]; ok {
					reg.Status = status
					out[name] = reg
				}
			}
		}
		// A trunk whose contacts Asterisk does not qualify (NonQual) has
		// no measured reachability: its endpoint shows offline, but that
		// says nothing about the provider (#428).
		var unqualified map[string]bool
		if text, err := s.o.Control.Command(ctx, listContacts); err == nil {
			unqualified = unqualifiedTrunks(ParseContacts(text))
		} else {
			// As the last look saw them, nil before the first
			s.mu.Lock()
			unqualified = s.st.trunkUnqualified
			s.mu.Unlock()
		}
		for name, reg := range out {
			if unqualified == nil || unqualified[name] {
				reg.Reachable = nil
				out[name] = reg
			}
		}
	}
	return out, nil
}

// unqualifiedTrunks names the trunks (by endpoint name) none of whose
// contacts Asterisk measured: every one is NonQual, because the trunk's
// qualify is off or its first check is still to come.
func unqualifiedTrunks(contacts map[string][]string) map[string]bool {
	out := map[string]bool{}
	for name, statuses := range contacts {
		if !strings.HasPrefix(name, engine.TrunkEndpointPrefix) || len(statuses) == 0 {
			continue
		}
		unmeasured := true
		for _, st := range statuses {
			if st != "NonQual" {
				unmeasured = false
			}
		}
		if unmeasured {
			out[name] = true
		}
	}
	return out
}

// ParseContacts reads the output of "pjsip show contacts": a line per
// contact, "Contact:  <aor>/<uri>  <hash>  <status>  <rtt>". It returns
// the statuses of each AOR's contacts ("Avail", "Unavail", "NonQual",
// "Unknown").
func ParseContacts(text string) map[string][]string {
	out := map[string][]string{}
	for _, line := range strings.Split(text, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 || f[0] != "Contact:" {
			continue
		}
		aor, _, ok := strings.Cut(f[1], "/")
		if !ok || strings.HasPrefix(aor, "<") {
			continue
		}
		out[aor] = append(out[aor], f[3])
	}
	return out
}

// ContactAddresses are the IP addresses of Asterisk's contacts now by their
// endpoint: the addresses phones registered from and the trunks' contacts.
// The firewall set of blocked SIP addresses never holds them (#1187).
func (s *Service) ContactAddresses(ctx context.Context) (map[string][]netip.Addr, error) {
	if s.o.Control == nil {
		return nil, ErrNotRunning
	}
	text, err := s.o.Control.Command(ctx, listContacts)
	if err != nil {
		return nil, err
	}
	return ParseContactAddresses(text), nil
}

// ParseContactAddresses reads the IP addresses of each endpoint's contacts in the
// output of "pjsip show contacts" (see ParseContacts); a contact with a
// host name gives none.
func ParseContactAddresses(text string) map[string][]netip.Addr {
	out := map[string][]netip.Addr{}
	eachContact(text, func(aor, _ string, a netip.Addr) { out[aor] = append(out[aor], a) })
	return out
}

// ParsePhoneAddresses are ParseContactAddresses of the devices' contacts
// alone, without those of web callers, whose calls find their way with ICE.
func ParsePhoneAddresses(text string) []netip.Addr {
	var out []netip.Addr
	eachContact(text, func(aor, uri string, a netip.Addr) {
		if strings.HasPrefix(aor, "dev-") && !strings.Contains(strings.ToLower(uri), "transport=ws") {
			out = append(out, a)
		}
	})
	return out
}

// eachContact calls fn with the AOR, the URI and the IP address of each
// contact in the output of "pjsip show contacts".
func eachContact(text string, fn func(aor, uri string, a netip.Addr)) {
	for _, line := range strings.Split(text, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 || f[0] != "Contact:" {
			continue
		}
		aor, uri, ok := strings.Cut(f[1], "/")
		if !ok || strings.HasPrefix(f[1], "<") {
			continue
		}
		// sip:user@host:port;params, sips:..., host may be [IPv6]
		_, rest, ok := strings.Cut(uri, ":")
		if !ok {
			continue
		}
		if _, after, found := strings.Cut(rest, "@"); found {
			rest = after
		}
		rest, _, _ = strings.Cut(rest, ";")
		host := rest
		if strings.HasPrefix(host, "[") {
			if end := strings.Index(host, "]"); end > 0 {
				host = host[1:end]
			}
		} else if h, _, found := strings.Cut(host, ":"); found {
			host = h
		}
		if a, err := netip.ParseAddr(host); err == nil {
			fn(aor, uri, a.Unmap().WithZone(""))
		}
	}
}

// ParseRegistrations reads the output of "pjsip show registrations": a
// line per registration, "<name>/<server uri>  <auth>  <status> ...".
func ParseRegistrations(text string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		name, _, ok := strings.Cut(f[0], "/")
		if !ok || !strings.HasPrefix(name, engine.TrunkEndpointPrefix) {
			continue
		}
		for _, w := range f[1:] {
			switch w {
			case "Registered", "Unregistered", "Rejected":
				out[name] = w
			}
		}
	}
	return out
}

// registrationPoll is how often the service asks Asterisk about the
// trunks' registrations.
const registrationPoll = 15 * time.Second

// registrationRecheck is how often it asks while a line is out, for
// recheckFor: calls out leave such a line out, and after a restart of
// Asterisk, or an answer of the provider that came late, it is back within
// seconds.
const (
	registrationRecheck = 2 * time.Second
	recheckFor          = time.Minute
)

// pollRegistrations reads the outbound registrations from Asterisk's
// control socket, keeps them for trunkDown and notifies the live listener.
func (s *Service) pollRegistrations(ctx context.Context) (map[string]string, error) {
	m, _, err := s.pollRegistrationLines(ctx)
	return m, err
}

// PollSignIns is one look of the background poll: it reads which trunks
// Asterisk does not qualify, which it reaches and the registrations, keeps them for trunkDown and the live listener, and
// starts a watch for every sign-in Asterisk dropped (resumeDropped).
func (s *Service) PollSignIns(ctx context.Context) error {
	if s == nil || s.o.Control == nil {
		return ErrNotRunning
	}
	// Which trunks Asterisk does not qualify and which it reaches, before the
	// registrations pass the trunks' state on
	s.readTrunkReach(ctx)
	_, lines, err := s.pollRegistrationLines(ctx)
	if err != nil {
		return err
	}
	s.resumeDropped(lines)
	return nil
}

// pollRegistrationLines is pollRegistrations with the time to each next
// registration.
func (s *Service) pollRegistrationLines(ctx context.Context) (map[string]string, map[string]RegistrationLine, error) {
	s.regMu.Lock()
	text, err := s.o.Control.Command(ctx, listRegistrations)
	if err != nil {
		s.regMu.Unlock()
		return nil, nil, err
	}
	m := ParseRegistrations(text)
	s.keepRegistrations(m)
	s.regMu.Unlock()
	s.followSecondServers(m)
	s.liveTrunks()
	return m, ParseRegistrationLines(text), nil
}

// keepRegistrations keeps an answer for trunkDown. When a line is out,
// watchRegistrations looks again soon, whoever asked. regMu is held.
func (s *Service) keepRegistrations(m map[string]string) {
	s.regs.Store(&m)
	if s.linesOut() == "" {
		return
	}
	select {
	case s.lineOut <- struct{}{}:
	default:
	}
}

// watchRegistrations keeps the trunks' registration states, which ARI
// does not report, from the control socket.
func (s *Service) watchRegistrations(ctx context.Context) {
	if s.o.Control == nil {
		return
	}
	t := s.clock.NewTicker(registrationPoll)
	defer t.Stop()
	var out string
	var since time.Time
	look := true
	for {
		if look && s.Connected() {
			qctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			_ = s.PollSignIns(qctx)
			cancel()
		}
		look = true
		// Which lines are out, on which connection
		if now := s.linesOut(); now != out {
			out, since = now, s.clock.Now()
		}
		var soon clock.Timer
		var again <-chan time.Time
		if out != "" && s.clock.Now().Sub(since) < recheckFor {
			soon = s.clock.NewTimer(registrationRecheck)
			again = soon.C()
		}
		select {
		case <-ctx.Done():
		case <-t.C():
		case <-again:
		case <-s.lineOut:
			look = false // that answer is fresh
		}
		if soon != nil {
			soon.Stop()
		}
		if ctx.Err() != nil {
			return
		}
	}
}

// linesOut names the lines Asterisk is not registered for, with the time of
// its connection, "" for none.
func (s *Service) linesOut() string {
	m := s.regs.Load()
	if m == nil {
		return ""
	}
	var names []string
	for name, state := range *m {
		if state == "Rejected" || state == "Unregistered" {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return ""
	}
	slices.Sort(names)
	return s.ConnectedSince().String() + " " + strings.Join(names, " ")
}

// trunkDown reports a trunk whose registration Asterisk names as failed
// or not registered. Trunks that do not register are never down here.
func (s *Service) trunkDown(trunkID string) bool {
	// A connection test sends the sign-in again, which drops it for a
	// moment: the engine keeps using the line meanwhile.
	if _, out := s.LeftOut()[trunkID]; out {
		return true
	}
	if s.underTest(engine.TrunkEndpointPrefix + trunkID) {
		return false
	}
	m := s.regs.Load()
	regs := map[string]string{}
	if m != nil {
		regs = *m
	}
	// A line with a second server (#213): trunkID names its first server,
	// or its second with engine.SecondServerSuffix
	line, second := strings.CutSuffix(trunkID, engine.SecondServerSuffix)
	if down, known := s.secondDown(line, second, regs); known {
		return down
	}
	switch regs[engine.TrunkEndpointPrefix+trunkID] {
	case "Rejected", "Unregistered":
		return true
	}
	return false
}

// Registered answers, for each endpoint name (dev-<id>), whether Asterisk
// reports it online, from the endpoint events the link follows. connected
// is false while the link to Asterisk is down: then nothing is known.
func (s *Service) Registered(resources []string) (online map[string]bool, connected bool, err error) {
	if s == nil {
		return nil, false, ErrOff
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	online = make(map[string]bool, len(resources))
	for _, r := range resources {
		online[r] = s.registered(r)
	}
	return online, s.st.connected, nil
}

// DeviceMoving tells the engine the web caller's socket moves the
// device to another SIP keeper; false while the device is in a call
// (engine.DeviceMoving, #2319).
func (s *Service) DeviceMoving(ctx context.Context, deviceID string) (bool, error) {
	if s == nil {
		return false, ErrOff
	}
	return s.eng.DeviceMoving(ctx, deviceID)
}

// DeviceMoved tells the engine the device's move ended.
func (s *Service) DeviceMoved(ctx context.Context, deviceID string) error {
	if s == nil {
		return ErrOff
	}
	return s.eng.DeviceMoved(ctx, deviceID)
}

// DeviceInCall reports whether the engine has the device in a call.
func (s *Service) DeviceInCall(ctx context.Context, deviceID string) (bool, error) {
	if s == nil {
		return false, ErrOff
	}
	return s.eng.DeviceInCall(ctx, deviceID)
}

// EmergencyDevices lists the devices that stay for an emergency call
// (engine.EmergencyDevices, #2840).
func (s *Service) EmergencyDevices(ctx context.Context) (map[string]engine.EmergencyDevice, error) {
	if s == nil {
		return nil, ErrOff
	}
	out, err := s.eng.EmergencyDevices(ctx)
	for id, d := range out {
		d.Owner = s.keptOwner(id)
		out[id] = d
	}
	return out, err
}

// HangUpDevice ends the device's part in the calls it placed or answered
// (engine.HangUpDevice, #1834).
func (s *Service) HangUpDevice(ctx context.Context, deviceID string, invites []string) (int, error) {
	if s == nil {
		return 0, ErrOff
	}
	return s.eng.HangUpDevice(ctx, deviceID, invites)
}

// HangUpGuest ends the call of a website visitor whose browser is gone
// (engine.HangUpGuest, #615).
func (s *Service) HangUpGuest(ctx context.Context, id string) (bool, error) {
	if s == nil {
		return false, ErrOff
	}
	return s.eng.HangUpGuest(ctx, id)
}

// EndOtherCalls ends the calls of a device but those it stays for
// (engine.EndOtherCalls, #2598).
func (s *Service) EndOtherCalls(ctx context.Context, deviceID string, invites []string) (int, error) {
	if s == nil {
		return 0, ErrOff
	}
	return s.eng.EndOtherCalls(ctx, deviceID, invites)
}
