package gateway

import (
	"context"
	"io"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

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
	sip       *net.UDPConn
	sipTCP    net.Listener
	tcpPhones tcpPhones
	media     *sbc.Media
	provHTTPS net.Listener
	provHTTP  net.Listener
	pnp       *provisioning.PnP
	pnpStop   context.CancelFunc
	flows     map[string]time.Time
}

func newLANSide(g *Gateway) *lanSide {
	return &lanSide{g: g, flows: map[string]time.Time{}}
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
		if s.sip != nil {
			s.sip.Close()
			s.sip = nil
		}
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
		s.g.log().Infof("phones register at %s:%d", s.g.LAN, set.SIPPort)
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
		s.media = &sbc.Media{Bind: s.g.Bind, Advertise: s.g.LAN, PortLo: lo, PortHi: hi, Send: s.sendMedia}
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
		s.pnp = &provisioning.PnP{URL: func(context.Context) string {
			s.mu.Lock()
			defer s.mu.Unlock()
			return "https://" + net.JoinHostPort(s.g.LAN.String(), strconv.Itoa(s.settings.ProvisioningPort)) + "/provisioning/mac/"
		}}
		go func() {
			_ = s.pnp.Serve(pctx, in, out)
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

func (s *lanSide) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sip != nil {
		s.sip.Close()
	}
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
}

func (s *lanSide) mediaNow() *sbc.Media {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.media
}

func (s *lanSide) sipNow() *net.UDPConn {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sip
}

// phones counts the phones that sent SIP in the last 10 minutes.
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
	t := time.NewTicker(30 * time.Second)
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
// phone tries again or shows that the line is down.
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
		s.fromPhone(from.String(), msg, func(answer []byte) { _, _ = c.WriteToUDPAddrPort(answer, from) })
	}
}

// fromPhone passes a phone's message into the tunnel; answer sends the
// phone what the gateway says itself.
func (s *lanSide) fromPhone(flow string, msg *sbc.Message, answer func([]byte)) {
	s.mu.Lock()
	s.flows[flow] = time.Now()
	m := s.media
	s.mu.Unlock()
	l := s.g.current()
	if l == nil {
		if msg.Request && msg.Method != "ACK" {
			answer(sbc.Response(msg, 503, "Service Unavailable"))
		}
		return
	}
	s.g.log().Debugf("from %s: %s", flow, msg.Redacted())
	if _, tcp, _ := sbc.ParseFlow(flow); tcp {
		msg.SetViaTransport("UDP")
	}
	m.Learn(msg)
	m.Follow(msg)
	if err := l.WriteFrame(sbc.SIPFrame(flow, msg.Bytes())); err != nil {
		s.g.log().Errorf("pass a message of %s: %v", flow, err)
	}
}

// toPhone sends a message from the server to the phone of the flow, with
// its SDP pointed at the gateway's media sockets.
func (s *lanSide) toPhone(flow string, raw []byte) {
	to, tcp, ok := sbc.ParseFlow(flow)
	if !ok {
		return
	}
	c := s.sipNow()
	m := s.mediaNow()
	if c == nil || m == nil {
		return
	}
	msg, err := sbc.ParseMessage(raw)
	if err == nil {
		m.Rewrite(msg)
		m.Follow(msg)
		// The phone sends a dialog's later requests to the gateway, not to
		// Asterisk's address in Contact. A REGISTER's answer lists the
		// phone's own bindings.
		if msg.Request || msg.CSeqMethod() != "REGISTER" {
			s.mu.Lock()
			port := s.settings.SIPPort
			s.mu.Unlock()
			msg.PointContactsAt(netip.AddrPortFrom(s.g.LAN, uint16(port)).String())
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
	if !tcp {
		_, _ = c.WriteToUDPAddrPort(raw, to)
		return
	}
	if err != nil {
		return
	}
	inCall := !msg.Request || strings.Contains(strings.ToLower(msg.Header("To")), ";tag=")
	if p := s.tcpPhones.find(flow, inCall); p != nil && p.send(raw) {
		return
	}
	// The phone's connection is gone. A caller hears that at once instead
	// of waiting until Asterisk gives up.
	if msg.Request && msg.Method != "ACK" {
		msg.SetViaTransport("UDP")
		if l := s.g.current(); l != nil {
			_ = l.WriteFrame(sbc.SIPFrame(flow, sbc.Response(msg, 480, "Temporarily Unavailable")))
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
