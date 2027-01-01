package gateway

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
	"github.com/neodeskapp/neopbx/neopbx-server/provisioning"
	"github.com/neodeskapp/neopbx/neopbx-server/sbc"
)

// lanSide is what the gateway serves on the office's network: SIP on one
// port over UDP and TCP, the media sessions, the provisioning ports and plug and play.
type lanSide struct {
	g *Gateway

	mu        sync.Mutex
	settings  sbc.Settings
	applied   bool
	sip, sip6 *net.UDPConn
	sipTCP    net.Listener
	tcpPhones tcpPhones
	media     *sbc.Media
	provHTTPS net.Listener
	provHTTP  net.Listener
	pnp       *provisioning.PnP
	pnpStop   context.CancelFunc
	// flows are the phones the server took a request from or sent one, and
	// when that was last.
	flows     map[string]time.Time
	newcomers newcomers
	waiting   waiting
	own       ownLine
	noOwn     sync.Once
}

func newLANSide(g *Gateway) *lanSide {
	s := &lanSide{g: g, flows: map[string]time.Time{}}
	s.own.g, s.own.s = g, s
	return s
}

// ports are the media ports of the settings and the SIP port.
func (s *lanSide) ports() (media string, sip int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.settings.MediaPorts, s.settings.SIPPort
}

func (s *lanSide) bind() netip.Addr {
	if s.g.Bind.IsValid() {
		return s.g.Bind
	}
	return netip.IPv4Unspecified()
}

// apply opens what the settings name and closes what they no longer do.
// A port that cannot be opened is an error at the first start and a log
// line later, so a bad setting from the console does not stop a running
// gateway.
func (s *lanSide) apply(ctx context.Context, set sbc.Settings) error {
	set = set.WithDefaults()
	s.newcomers.learn()
	s.mu.Lock()
	defer s.mu.Unlock()
	first := !s.applied
	old := s.settings
	s.applied, s.settings = true, set
	fail := func(err error) error {
		if first {
			return err
		}
		s.g.log().Errorf("%v", err)
		return nil
	}
	if s.sip == nil || old.SIPPort != set.SIPPort {
		s.closeSIP()
		if s.sipTCP != nil {
			s.sipTCP.Close()
			s.sipTCP = nil
			s.tcpPhones.closeAll()
		}
		c, err := listenUDPShared(netip.AddrPortFrom(s.bind(), uint16(set.SIPPort)))
		if err != nil {
			return fail(err)
		}
		s.sip = c
		go s.sipLoop(c)
		if !s.g.Bind.IsValid() {
			c, err := listenUDPShared(netip.AddrPortFrom(netip.IPv6Unspecified(), uint16(set.SIPPort)))
			if err != nil {
				s.g.log().Infof("phones reach the gateway over IPv4 only: %v", err)
			} else {
				s.sip6 = c
				go s.sipLoop(c)
			}
		}
		s.g.log().Infof("phones register at %s:%d", s.g.lanAddress(), set.SIPPort)
	}
	if s.sipTCP == nil {
		// Another program on the TCP port must not keep the phones on UDP
		// from calling: the gateway says so and runs without TCP
		ln, err := net.Listen("tcp", netip.AddrPortFrom(s.bind(), uint16(set.SIPPort)).String())
		if err != nil {
			s.g.log().Errorf("SIP over TCP is off: %v", err)
		} else {
			s.sipTCP = ln
			go s.tcpLoop(ln)
		}
	}
	if s.media == nil || old.MediaPorts != set.MediaPorts {
		lo, hi, err := sbc.ParsePortRange(set.MediaPorts)
		if err != nil {
			return fail(err)
		}
		if s.media != nil {
			s.media.Close()
		}
		s.media = &sbc.Media{Phones: true, Bind: s.g.Bind, Advertise: s.g.lanAddress(), PortLo: lo, PortHi: hi,
			Emergency: numbering.EmergencyAnywhere, Send: s.sendMedia}
		go s.sweep(ctx, s.media)
	}
	var err error
	if s.provHTTPS, err = s.reopen(ctx, s.provHTTPS, old.ProvisioningPort, set.ProvisioningPort, sbc.KindProvHTTPS); err != nil {
		return fail(err)
	}
	if s.provHTTP, err = s.reopen(ctx, s.provHTTP, old.ProvisioningHTTPPort, set.ProvisioningHTTPPort, sbc.KindProvHTTP); err != nil {
		return fail(err)
	}
	wantPnP := set.PnP && !s.g.NoPnP && set.ProvisioningPort > 0
	switch {
	case wantPnP && s.pnp == nil:
		in, out, err := provisioning.ListenPnP("")
		if err != nil {
			return fail(err)
		}
		pctx, cancel := context.WithCancel(ctx)
		s.pnpStop = cancel
		pnp := &provisioning.PnP{URL: func(context.Context) string {
			s.mu.Lock()
			defer s.mu.Unlock()
			return "https://" + net.JoinHostPort(s.g.lanAddress().String(), strconv.Itoa(s.settings.ProvisioningPort)) + "/provisioning/mac/"
		}}
		s.pnp = pnp
		go func() {
			_ = pnp.Serve(pctx, in, out)
			out.Close()
		}()
		s.g.log().Infof("SIP plug and play answers on the LAN")
	case !wantPnP && s.pnp != nil:
		s.pnpStop()
		s.pnp, s.pnpStop = nil, nil
	}
	return nil
}

// reopen opens a provisioning port, or closes it for port 0.
func (s *lanSide) reopen(ctx context.Context, ln net.Listener, oldPort, port int, kind byte) (net.Listener, error) {
	if ln != nil && oldPort == port {
		return ln, nil
	}
	if ln != nil {
		ln.Close()
	}
	if port == 0 {
		return nil, nil
	}
	nl, err := net.Listen("tcp", netip.AddrPortFrom(s.bind(), uint16(port)).String())
	if err != nil {
		return nil, err
	}
	go s.provLoop(ctx, nl, kind)
	return nl, nil
}

// closeSIP closes the SIP port over UDP. s.mu is held.
func (s *lanSide) closeSIP() {
	for _, c := range []*net.UDPConn{s.sip, s.sip6} {
		if c != nil {
			c.Close()
		}
	}
	s.sip, s.sip6 = nil, nil
}

func (s *lanSide) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closeSIP()
	if s.media != nil {
		s.media.Close()
	}
	for _, ln := range []net.Listener{s.provHTTPS, s.provHTTP, s.sipTCP} {
		if ln != nil {
			ln.Close()
		}
	}
	s.tcpPhones.closeAll()
	if s.pnpStop != nil {
		s.pnpStop()
	}
	s.own.close()
}

func (s *lanSide) mediaNow() *sbc.Media {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.media
}

// pnpNow is plug and play as it runs now, nil while it is off.
func (s *lanSide) pnpNow() *provisioning.PnP {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pnp
}

// phones counts the phones of the last 10 minutes.
func (s *lanSide) phones() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for id, at := range s.flows {
		if time.Since(at) < 10*time.Minute {
			n++
		} else {
			delete(s.flows, id)
		}
	}
	return n
}

func (s *lanSide) sendMedia(d []byte) {
	if l := s.g.current(); l != nil {
		_ = l.SendMedia(d)
	}
}

func (s *lanSide) deliverMedia(d []byte) {
	if m := s.mediaNow(); m != nil {
		m.Deliver(d)
	}
}

func (s *lanSide) sweep(ctx context.Context, m *sbc.Media) {
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			if s.mediaNow() != m {
				return
			}
			m.Sweep(now)
		}
	}
}

// sipLoop takes what phones send to the gateway's SIP port and passes it
// into the tunnel. While the tunnel is down a request gets 503, so the
// phone tries again or shows that the line is down; a new call may wait a
// moment for the tunnel (Gateway.takes).
func (s *lanSide) sipLoop(c *net.UDPConn) {
	buf := make([]byte, sbc.MaxSIP)
	for {
		n, from, err := c.ReadFromUDPAddrPort(buf)
		if err != nil {
			return
		}
		from = netip.AddrPortFrom(from.Addr().Unmap(), from.Port())
		raw := buf[:n]
		if len(strings.TrimSpace(string(raw))) == 0 {
			continue // a keep-alive
		}
		msg, err := sbc.ParseMessage(raw)
		if err != nil {
			continue
		}
		if msg.Request && msg.Method == "SUBSCRIBE" && strings.HasPrefix(strings.ToLower(msg.Header("Event")), "ua-profile") {
			continue // plug and play, answered by its own socket
		}
		s.fromPhone(from.String(), msg, func(answer []byte) { s.sendUDP(from.String(), from, answer) })
	}
}

// maxFlows is how many phones are remembered at most.
const maxFlows = 2048

// known notes a phone the server deals with.
func (s *lanSide) known(flow string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.flows[flow]; ok || len(s.flows) < maxFlows {
		s.flows[flow] = time.Now()
	}
}

// sendUDP sends a phone a message from the SIP port and never waits: it is
// called from the loops that read the tunnel and the phones.
func (s *lanSide) sendUDP(flow string, to netip.AddrPort, raw []byte) {
	to = netip.AddrPortFrom(to.Addr().Unmap(), to.Port())
	s.mu.Lock()
	_, known := s.flows[flow]
	c := s.sip
	if to.Addr().Is6() && s.sip6 != nil {
		c = s.sip6
	}
	s.mu.Unlock()
	if c == nil || (!known && !s.newcomers.admit(to.Addr(), time.Now())) {
		return
	}
	var none ownSocketError
	if err := sendFrom(c, to, raw); errors.As(err, &none) {
		s.noOwn.Do(func() {
			s.g.log().Errorf("a message to a phone got no socket of its own, it leaves from the SIP port's: %v", err)
		})
		_ = sendWithin(c, to, raw)
	}
}

// fromPhone passes a phone's message into the tunnel; answer sends the
// phone what the gateway says itself.
func (s *lanSide) fromPhone(flow string, msg *sbc.Message, answer func([]byte)) {
	if s.own.takes(flow, msg) || s.waiting.ofLine(flow, msg) && s.own.takes(flow, msg) || s.waiting.repeated(flow, msg, answer) || s.own.registers(flow, msg, answer) {
		return
	}
	if s.waiting.cancelled(flow, msg, answer) {
		s.mediaNow().Learn(flow, msg)
		s.g.deliver()
		return
	}
	no := func(code int, reason string) []byte {
		if !msg.Request || msg.Method == "ACK" {
			return nil
		}
		return sbc.Response(msg, code, reason)
	}
	call := newCall{flow: flow, away: no(503, "Service Unavailable"), answer: answer}
	isNew := begins(msg)
	if isNew {
		call.ended, call.emergency = no(487, "Request Terminated"), numbering.EmergencyAnywhere(sbc.Dialled(msg))
		if n := s.own.reads(sbc.Dialled(msg)); n != "" && s.own.serves(flow) {
			call.emergency, call.number, call.raw = true, n, msg.Bytes()
		}
	}
	if isNew && !s.g.takes(call.emergency) && !(call.number != "" && s.g.serverAway()) || !isNew && s.g.current() == nil {
		// A call that waits gets its refusal once, with the others
		if call.away != nil && !(isNew && s.waiting.has(flow, msg)) {
			answer(call.away)
		}
		return
	}
	s.g.log().Debugf("from %s: %s", flow, msg.Redacted())
	if _, tcp, _ := sbc.ParseFlow(flow); tcp {
		msg.SetViaTransport("UDP")
	}
	s.mediaNow().Learn(flow, msg)
	if isNew {
		call.invite, call.cancel = msg.Bytes(), sbc.Cancel(msg)
		if s.waiting.note(msg, call) {
			s.divert()
			s.g.deliver()
			if !s.g.takes(call.emergency) {
				s.unanswered(call.emergency) // the server was given up in between
			}
			return
		}
	}
	if !s.g.send(sbc.SIPFrame(flow, msg.Bytes())) {
		s.g.log().Errorf("a message of %s did not get into the tunnel", flow)
		if call.away != nil {
			answer(call.away)
		}
	}
}

const (
	// lineFree is how long a device may be busy with a call that just ended, until the next
	// one is given up there. It is also how long the first try is waited for when nobody
	// knows whether the device answers questions.
	lineFree = 3 * time.Second
	// lineWakes is how long a call the server refused waits for a device that answered the
	// last check and says nothing to the call: it may stand still, or its line may just be
	// back. lineSlow is the same for a call while the server is away, after the 4 seconds
	// of its try: a caller nobody can help should hear that soon, and take another phone.
	lineWakes = 10 * time.Second
	lineSlow  = 5 * time.Second
	// lineOrder is how much later than the answer to a question a device's word to an
	// INVITE that came before may be.
	lineOrder = 200 * time.Millisecond
)

// ready waits until the device can get another try after t, whose call there was given up.
// It never has two calls then. false when it says nothing for that long.
func (s *lanSide) ready(t *lineTry, long time.Duration) bool {
	dev := t.device()
	if dev == nil {
		return true
	}
	ctx, cancel := context.WithTimeout(context.Background(), long)
	defer cancel()
	answers := make(chan struct{})
	go func() {
		if dev.d.answers(ctx) {
			close(answers)
		}
	}()
	select {
	case <-dev.word:
	case <-dev.done:
		return true
	case <-answers:
		// It takes what comes in its order: with the INVITE it would have said a word before
		select {
		case <-dev.word:
		case <-time.After(lineOrder):
			return true
		}
	case <-ctx.Done():
		return false
	}
	<-dev.done // which the CANCEL ends, after hangUpFor at the latest
	return true
}

// readyBlind is ready for a device that never answered a check: whether it stands still
// cannot be told, so it is not waited for longer than lineFree.
func (s *lanSide) readyBlind(t *lineTry) {
	dev := t.device()
	if dev == nil {
		return
	}
	select {
	case <-dev.word:
		<-dev.done
	case <-dev.done:
	case <-time.After(lineFree):
	}
}

// divert has the site's own line try the emergency calls that wait, once the
// server is away, and at any time the ones the server refused after it had taken them
// from the line.
func (s *lanSide) divert() {
	for key, w := range s.waiting.divert(s.g.serverAway()) {
		if w.before == nil {
			s.tryLine(key, w)
			continue
		}
		go func() {
			free := true
			if s.own.answersChecks() {
				free = s.ready(w.before, lineWakes)
			} else {
				s.readyBlind(w.before)
			}
			switch {
			case !s.waiting.open(w): // the phone hung up
			case free:
				s.tryLine(key, w)
			default:
				s.nobodyTook(w)
			}
		}()
	}
}

// tryLine has the site's own line dial a call.
func (s *lanSide) tryLine(key string, w *waitingCall) {
	var c *ownCall
	invite, err := sbc.ParseMessage(w.raw)
	if err == nil {
		c, err = s.own.begin(w.flow, invite, w.number, w.why())
	}
	if err != nil {
		if !errors.Is(err, errLineBusy) {
			s.g.log().Errorf("an emergency call cannot go out over the site's own line: %v", err)
		}
		if w.before != nil {
			s.nobodyTook(w)
			return
		}
		s.waiting.unbegun(key, errors.Is(err, errLineBusy))
		return
	}
	if w.before == nil {
		w.answer(sbc.Response(invite, 100, "Trying"))
	}
	t := &lineTry{giveUp: c.giveUp, moves: c.moves, device: c.device}
	s.waiting.tries(key, t)
	took := func() bool {
		w := s.waiting.taken(t, c.own)
		if w == nil {
			return false
		}
		if msg, err := sbc.ParseMessage(w.cancel); err == nil {
			s.mediaNow().Learn(w.flow, msg)
		}
		s.g.deliver() // the CANCEL, if the server may have the call
		return true
	}
	gave := func(busy bool) {
		if w.before != nil && !s.g.serverAway() {
			s.nobodyTook(w)
			return
		}
		if dev := t.device(); !busy && dev != nil && dev.silent() && s.own.wasThere() {
			if key, c := s.waiting.wakes(t); c != nil {
				s.g.deliver() // the server gets it as well, if it is there
				go func() {
					if s.ready(t, lineSlow) && s.waiting.still(key, c) {
						s.tryLine(key, c)
						return
					}
					s.waiting.unbegun(key, false)
					s.g.deliver()
					if !s.g.takes(true) {
						s.unanswered(true)
					}
				}()
				return
			}
		}
		s.waiting.untried(t, busy)
		s.g.deliver()
		if !s.g.takes(true) {
			s.unanswered(true)
		}
	}
	go c.run(took, gave)
}

// nobodyTook tells the phone that neither the server nor the line took its call.
func (s *lanSide) nobodyTook(w *waitingCall) {
	if raw := s.waiting.lost(w); raw != nil {
		s.g.log().Errorf("an emergency call from %s was refused by the server, and the site's own line did not take it either", w.flow)
		w.answer(raw)
	}
}

// unanswered refuses the calls the server has not answered and takes them back
// there; emergency calls only with all set.
func (s *lanSide) unanswered(all bool) { s.takeBack(s.waiting.refuse(all)) }

func (s *lanSide) takeBack(calls []*waitingCall) {
	for _, c := range calls {
		s.g.log().Errorf("a call from %s got no answer from the server; the gateway answered 503", c.flow)
		if msg, err := sbc.ParseMessage(c.cancel); err == nil {
			s.mediaNow().Learn(c.flow, msg)
		}
	}
	if len(calls) > 0 {
		s.g.deliver()
	}
}

// tidy ends the wait of calls whose phones gave up, until ctx ends.
func (s *lanSide) tidy(ctx context.Context) {
	for sleep(ctx, time.Second) {
		s.takeBack(s.waiting.tidy(time.Now()))
	}
}

// toPhone sends a message from the server to the phone of the flow, with
// its SDP pointed at the gateway's media sockets.
func (s *lanSide) toPhone(flow string, raw []byte) {
	to, tcp, ok := sbc.ParseFlow(flow)
	if !ok {
		return
	}
	m := s.mediaNow()
	if m == nil {
		return
	}
	msg, err := sbc.ParseMessage(raw)
	if err == nil {
		if s.waiting.answered(flow, msg) {
			s.divert() // when it was the server's refusal of a call the line had begun
			return
		}
		m.Rewrite(flow, msg)
		// The phone sends a dialog's later requests to the gateway, not to
		// Asterisk's address in Contact. A REGISTER's answer lists the
		// phone's own bindings.
		if msg.Request || msg.CSeqMethod() != "REGISTER" {
			s.mu.Lock()
			port := s.settings.SIPPort
			s.mu.Unlock()
			msg.PointContactsAt(netip.AddrPortFrom(s.g.lanAddress(), uint16(port)).String())
			if tcp {
				msg.SetContactTransport("tcp")
			}
		}
		if tcp {
			msg.SetViaTransport("TCP")
		}
		s.g.log().Debugf("to %s: %s", flow, msg.Redacted())
		raw = msg.Bytes()
	}
	took := err == nil && (msg.Request || msg.Status < 300)
	if !tcp {
		if took {
			s.known(flow)
		}
		s.sendUDP(flow, to, raw)
		return
	}
	if err != nil {
		return
	}
	inCall := !msg.Request || strings.Contains(strings.ToLower(msg.Header("To")), ";tag=")
	if p := s.tcpPhones.find(flow, inCall); p != nil && p.send(raw) {
		if took {
			s.known(p.flow)
		}
		return
	}
	// The phone's connection is gone. A caller hears that at once instead
	// of waiting until Asterisk gives up.
	if msg.Request && msg.Method != "ACK" {
		msg.SetViaTransport("UDP")
		s.g.send(sbc.SIPFrame(flow, sbc.Response(msg, 480, "Temporarily Unavailable")))
	}
}

// sendPhone sends a phone what the gateway says itself.
func (s *lanSide) sendPhone(flow string, raw []byte, inCall bool) {
	to, tcp, ok := sbc.ParseFlow(flow)
	switch {
	case !ok:
	case !tcp:
		s.sendUDP(flow, to, raw)
	default:
		if p := s.tcpPhones.find(flow, inCall); p != nil {
			p.send(raw)
		}
	}
}

// provLoop passes each provisioning connection through the tunnel as it
// is: the phone's TLS session ends at the server, so the gateway sees
// only encrypted bytes.
func (s *lanSide) provLoop(ctx context.Context, ln net.Listener, kind byte) {
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		go func() {
			defer c.Close()
			l := s.g.current()
			if l == nil {
				return
			}
			octx, cancel := context.WithTimeout(ctx, 10*time.Second)
			st, err := l.OpenStream(octx, kind)
			cancel()
			if err != nil {
				return
			}
			defer st.Close()
			s.g.log().Debugf("a provisioning connection from %s", c.RemoteAddr())
			passBoth(c, st)
		}()
	}
}

// provStall is how long a provisioning connection waits for a phone that takes
// nothing.
const provStall = 30 * time.Second

// passBoth passes what the phone and the server send each other until one of
// them ends.
func passBoth(phone, server net.Conn) {
	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(server, phone); done <- struct{}{} }()
	go func() { _, _ = io.Copy(stallWriter{phone}, server); done <- struct{}{} }()
	<-done
}

// stallWriter gives every write to a connection provStall.
type stallWriter struct{ c net.Conn }

func (w stallWriter) Write(b []byte) (int, error) {
	_ = w.c.SetWriteDeadline(time.Now().Add(provStall))
	return w.c.Write(b)
}
