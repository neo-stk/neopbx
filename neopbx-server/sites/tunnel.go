package sites

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/binary"
	"encoding/json"
	"errors"
	"log"
	"maps"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/quic-go/quic-go"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
	"github.com/neodeskapp/neopbx/neopbx-server/sbc"
)

// Options configure the server's end of the tunnel.
type Options struct {
	DB *store.DB
	// Asterisk is where Asterisk takes SIP over UDP, 127.0.0.1:5060 on a
	// server; AsteriskMedia the address its RTP answers on.
	Asterisk      netip.AddrPort
	AsteriskMedia netip.Addr
	// Bind gives the address a site's sockets toward Asterisk are bound
	// to; nil is SiteAddress (127.77.x.y, one per site).
	Bind func(siteID int64) netip.Addr
	// Provisioning serves a phone's provisioning connection that came
	// through a gateway: kind is sbc.KindProvHTTPS or KindProvHTTP; the
	// connection's RemoteAddr is the site's provisioning address
	// (ProvisioningAddress). Nil refuses them.
	Provisioning func(kind byte, c net.Conn)
	// Pins are the pins of the server's current certificate.
	Pins func() []string
	// Grace is how long a site's flows and media outlive a broken tunnel;
	// 0 is 2 minutes.
	Grace time.Duration
	// ResetKey lets a server that started anew tell gateways that the tunnel
	// they still use is gone (a stateless reset, RFC 9000 10.3): the same
	// bytes after every start, and secret. Empty says nothing.
	ResetKey []byte
	// Ports is the row KeyPorts as it was at the start.
	Ports string
	// Check has Asterisk ask devices ("dev-5") whether they are there, once
	// their site's gateway is back; nil leaves that to Asterisk's own rounds.
	Check func(ctx context.Context, users []string)
	// Calls lists the calls Asterisk has with the devices of says yes to ("dev-5"). With
	// it the calls of a site keep their sound when the server starts anew; nil leaves
	// them silent. With an error Asterisk could not tell about all of them; without a connection to it
	// that is ErrNotYet.
	Calls func(ctx context.Context, of func(device string) bool) ([]LiveCall, error)
	// HangUp ends the call a device began with the INVITE of a SIP Call-ID and CSeq, if
	// Asterisk has it still; nil leaves such a call to Asterisk's own timers.
	HangUp func(ctx context.Context, device, callID string, seq uint64) error
	// Secrets opens the passwords of the sites' own emergency lines; without it
	// no gateway gets such a line.
	Secrets Secrets
	// LineCalled writes down an emergency call a gateway placed over the site's
	// own line. The same call may come more than once.
	LineCalled func(ctx context.Context, site int64, call sbc.LineCall) error
	// Now is the clock; nil is time.Now.
	Now func() time.Time
}

// Service is the server's end of the gateways' tunnels.
type Service struct {
	o Options

	mu       sync.Mutex
	live     map[int64]*siteConn
	fails    map[string][]time.Time
	quicPort int
	stopped  bool
	tests    map[int64]*LineTest // the last test call of each site
	reports  map[int64]*reportShare
	ports    *ports

	looks looks

	amu      sync.Mutex
	assign   Assignment
	assignAt time.Time
}

// New returns the service.
func New(o Options) *Service {
	if o.Grace <= 0 {
		o.Grace = 2 * time.Minute
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Bind == nil {
		o.Bind = SiteAddress
	}
	if !o.Asterisk.IsValid() {
		o.Asterisk = netip.MustParseAddrPort("127.0.0.1:5060")
	}
	if !o.AsteriskMedia.IsValid() {
		o.AsteriskMedia = o.Asterisk.Addr()
	}
	s := &Service{o: o, live: map[int64]*siteConn{}, fails: map[string][]time.Time{}}
	var write func(context.Context, string) error
	if o.DB != nil {
		write = func(ctx context.Context, row string) error { return o.DB.SetConfig(ctx, KeyPorts, row) }
	}
	s.ports = newPorts(o.Ports, write, o.Now)
	return s
}

// MaxSiteID is the highest site id that has addresses of its own
// (SiteAddress, ProvisioningAddress); a server never makes more sites.
const MaxSiteID = (0xff-0x53+1)<<16 - 1

// SiteAddress is a site's address on the loopback interface: 127.77.x.y
// from the site's id, so Asterisk's log and contacts name the site. Ids
// past 65535 go on in 127.78, 127.79 and so on (#642).
func SiteAddress(id int64) netip.Addr {
	return netip.AddrFrom4([4]byte{127, byte(77 + id>>16), byte(id >> 8), byte(id)})
}

// ProvisioningAddress is the address the phones of a site fetch their
// files from, as the provisioning rules see it: one /64 per site in a
// unique local range, so the first-contact rules treat a site like an
// office behind one public address. The id's low 16 bits are the
// subnet; ids past 65535 move the range's last byte on (#642).
func ProvisioningAddress(id int64) netip.Addr {
	var b [16]byte
	copy(b[:], []byte{0xfd, 0x4e, 0x50, 0x42, 0x58, 0x53})
	b[5] += byte(id >> 16)
	binary.BigEndian.PutUint16(b[6:], uint16(id))
	b[15] = 1
	return netip.AddrFrom16(b)
}

// Live is the tunnel's state of a site, for the status route.
type Live struct {
	Connected      bool
	Transport      string
	ConnectedSince time.Time
	RemoteAddress  string
	RTTMs          int64
	Stats          sbc.Stats
	Flows          int
	MediaSessions  int
	Refusals       int
	LastRefusal    *RefusalRecord
}

// RefusalRecord is the last request the trust rule refused.
type RefusalRecord struct {
	At     time.Time
	Flow   string
	User   string
	Reason string
}

// siteConn is a site's relay: its flows and media outlive one link for
// the grace time.
type siteConn struct {
	s      *Service
	id     int64
	name   string
	bind   netip.Addr
	media  *sbc.Media
	ctx    context.Context
	cancel context.CancelFunc
	// began is when the relay did, nextLook when the next look for calls from before it
	// may be (missed), in nanoseconds, and pause the time to that one (takeBack).
	began    time.Time
	nextLook atomic.Int64
	pause    time.Duration

	mu        sync.Mutex
	givenUp   map[invited]uint64 // the calls endGivenUp is at, with the CSeq
	invites   invites
	link      sbc.Link
	since     time.Time
	remote    string
	stats     sbc.Stats
	rtt       int64
	flows     map[string]*flow
	refusals  int
	last      *RefusalRecord
	graceStop *time.Timer
	line      lineConn
	// reports are the calls over the site's line that wait to be written down, waits
	// the same by ID. They stay over a new tunnel.
	reports chan sbc.LineCall
	waits   map[string]bool

	checking atomic.Bool
}

// flow is one phone's address on the LAN and its socket toward Asterisk.
type flow struct {
	id        string
	conn      *net.UDPConn
	userAgent string
	last      time.Time
	// user is the first one Asterisk took a request of from there.
	user   string
	noting atomic.Bool // its phone is being written to the database
}

// State is the live state of a site's tunnel.
func (s *Service) State(id int64) Live {
	s.mu.Lock()
	sc := s.live[id]
	s.mu.Unlock()
	if sc == nil {
		return Live{}
	}
	sc.mu.Lock()
	defer sc.mu.Unlock()
	l := Live{Connected: sc.link != nil, Stats: sc.stats, RTTMs: sc.rtt, Flows: len(sc.flows), Refusals: sc.refusals,
		MediaSessions: sc.media.Sessions()}
	if sc.link != nil {
		l.Transport, l.ConnectedSince, l.RemoteAddress = sc.link.Transport(), sc.since, sc.remote
	}
	if sc.last != nil {
		r := *sc.last
		l.LastRefusal = &r
	}
	return l
}

// Fill sets the live members of a site.
func (s *Service) Fill(site *Site) {
	if s == nil {
		return
	}
	l := s.State(site.ID)
	if l.Connected {
		site.State, site.Transport = StateConnected, l.Transport
		site.ConnectedSince = ptr(httpx.TimeOf(l.ConnectedSince))
	}
}

// Drop ends a site's tunnel and everything that hangs on it, at once: the
// site was deleted, switched off or its gateway forgotten.
func (s *Service) Drop(id int64) {
	s.mu.Lock()
	sc := s.live[id]
	delete(s.live, id)
	s.mu.Unlock()
	if sc != nil {
		sc.shutdown("site_dropped")
	}
}

// Stop says goodbye to every gateway, which then looks for the server at once
// instead of missing its answers, and takes no new one. It returns when the
// goodbyes are out and the phones' ports are written, at the latest after twice
// goodbyeLimit.
func (s *Service) Stop() {
	s.mu.Lock()
	s.stopped = true
	live := s.live
	s.live = map[int64]*siteConn{}
	s.mu.Unlock()
	var all sync.WaitGroup
	for _, sc := range live {
		all.Go(func() { sc.shutdown(sbc.ReasonStopping) })
	}
	said := make(chan struct{})
	go func() { all.Wait(); close(said) }()
	select {
	case <-said:
	case <-time.After(goodbyeLimit):
	}
	ctx, cancel := context.WithTimeout(context.Background(), goodbyeLimit)
	defer cancel()
	s.ports.flush(ctx)
}

// goodbyeLimit is how long a stop waits for a gateway whose line stands still,
// and for a database that does.
const goodbyeLimit = 2 * time.Second

func (s *Service) stopping() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stopped
}

// Push sends a site's settings to its connected gateway.
func (s *Service) Push(ctx context.Context, id int64) {
	s.mu.Lock()
	sc := s.live[id]
	s.mu.Unlock()
	if sc == nil {
		return
	}
	site, err := Get(ctx, s.o.DB, id)
	if err != nil {
		return
	}
	if !site.Enabled || !site.Paired {
		s.Drop(id)
		return
	}
	sc.mu.Lock()
	l, knows := sc.link, sc.line.knows
	sc.mu.Unlock()
	if l != nil {
		w := s.welcome(ctx, site, knows)
		sc.mu.Lock()
		sc.line.pushed = pushedText(w)
		if w.Line == nil && !w.KeepLine {
			sc.line.state = nil
		}
		sc.mu.Unlock()
		_ = l.WriteFrame(jsonFrame(sbc.FrameConfig, w))
	}
}

// PushPins sends the server's pins to every connected gateway, after the
// certificate changed.
func (s *Service) PushPins(ctx context.Context) {
	s.mu.Lock()
	ids := make([]int64, 0, len(s.live))
	for id := range s.live {
		ids = append(ids, id)
	}
	s.mu.Unlock()
	for _, id := range ids {
		s.Push(ctx, id)
	}
}

// Invalidate makes the relay read the sites' devices again before the
// next request; the routes call it after a change.
func (s *Service) Invalidate() {
	s.amu.Lock()
	s.assignAt = time.Time{}
	s.amu.Unlock()
}

func (s *Service) assignments(ctx context.Context) Assignment {
	s.amu.Lock()
	defer s.amu.Unlock()
	if !s.assignAt.IsZero() && s.o.Now().Sub(s.assignAt) < 30*time.Second {
		return s.assign
	}
	a, err := Assignments(ctx, s.o.DB)
	if err != nil {
		log.Printf("WARN: sites: read the devices of the sites: %v", err)
		return s.assign
	}
	s.assign, s.assignAt = a, s.o.Now()
	return a
}

// welcome are the settings for a site's gateway, with its own emergency line for
// one that knows it.
func (s *Service) welcome(ctx context.Context, site Site, knowsLine bool) sbc.Welcome {
	w := sbc.Welcome{SiteID: itoa(site.ID), SiteName: site.Name, Settings: site.Settings, Pins: []string{}}
	if s.o.Pins != nil {
		w.Pins = s.o.Pins()
	}
	if knowsLine {
		line, err := s.lineOf(ctx, site)
		if w.Line = line; err != nil {
			// Without a line the gateway would drop the one it has, password and all
			log.Printf("ERROR: sites: the emergency line of %q, whose gateway keeps the one it has: %v", site.Name, err)
			w.KeepLine = true
		}
	}
	return w
}

func jsonFrame(t byte, v any) sbc.Frame {
	b, _ := json.Marshal(v)
	return sbc.Frame{Type: t, Body: b}
}

// ListenQUIC serves the QUIC tunnel on addr until ctx ends. tlsConf is the
// server's TLS configuration (its certificate).
func (s *Service) ListenQUIC(ctx context.Context, addr string, tlsConf *tls.Config) (net.Addr, error) {
	tc := tlsConf.Clone()
	tc.NextProtos = []string{sbc.ALPN}
	tc.MinVersion = tls.VersionTLS13
	at, err := net.ResolveUDPAddr("udp", addr)
	if err != nil {
		return nil, err
	}
	conn, err := net.ListenUDP("udp", at)
	if err != nil {
		return nil, err
	}
	tr := &quic.Transport{Conn: conn}
	if len(s.o.ResetKey) > 0 {
		key := quic.StatelessResetKey(sha256.Sum256(s.o.ResetKey))
		tr.StatelessResetKey = &key
		// A reset token is bound to a connection's id: 8 random bytes keep both
		// from being guessed.
		tr.ConnectionIDLength = 8
	}
	ln, err := tr.Listen(tc, sbc.QUICConfig())
	if err != nil {
		conn.Close()
		return nil, err
	}
	go func() {
		<-ctx.Done()
		ln.Close()
		tr.Close()
		conn.Close()
	}()
	go func() {
		for {
			conn, err := ln.Accept(ctx)
			if err != nil {
				return
			}
			go func() {
				actx, cancel := context.WithTimeout(ctx, 10*time.Second)
				l, err := sbc.AcceptQUIC(actx, conn)
				cancel()
				if err != nil {
					conn.CloseWithError(1, "no control stream")
					return
				}
				s.Serve(ctx, l)
			}()
		}
	}()
	return ln.Addr(), nil
}

const (
	// maxFailures is how many failed hellos an address (an IPv6 network
	// /64 counts as one) may send in failureWindow.
	maxFailures   = 10
	failureWindow = 15 * time.Minute
	// maxFailedHosts is how many addresses are counted at most: when the
	// list is full, the ones whose last failures are the oldest go first.
	maxFailedHosts = 10000
)

// failureHost is the part of an address its failures count for.
func failureHost(addr string) string {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	a, err := netip.ParseAddr(host)
	if err != nil {
		return host
	}
	if a = a.Unmap().WithZone(""); a.Is6() {
		p, _ := a.Prefix(64)
		return p.String()
	}
	return a.String()
}

func (s *Service) failed(addr string, record bool) bool {
	host := failureHost(addr)
	now := s.o.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.recentFailures(host, now)
	if record {
		if len(list) == 0 && len(s.fails) >= maxFailedHosts {
			s.dropFailures(now)
		}
		list = append(list, now)
		s.fails[host] = list
	}
	return len(list) >= maxFailures
}

// recentFailures is a host's failures within the window; the host goes
// from the list when none are left. s.mu is held.
func (s *Service) recentFailures(host string, now time.Time) []time.Time {
	list := s.fails[host]
	for len(list) > 0 && now.Sub(list[0]) >= failureWindow {
		list = list[1:]
	}
	if len(list) == 0 {
		delete(s.fails, host)
		return nil
	}
	s.fails[host] = list
	return list
}

// dropFailures makes room in a full list. s.mu is held.
func (s *Service) dropFailures(now time.Time) {
	for host := range s.fails {
		s.recentFailures(host, now)
	}
	if len(s.fails) < maxFailedHosts {
		return
	}
	// A tenth at once, so a full list is not sorted for every address
	last := func(host string) time.Time { return s.fails[host][len(s.fails[host])-1] }
	hosts := slices.SortedFunc(maps.Keys(s.fails), func(a, b string) int { return last(a).Compare(last(b)) })
	for _, host := range hosts[:maxFailedHosts/10] {
		delete(s.fails, host)
	}
}

// Serve runs one link until it ends: the hello, then frames, media and
// provisioning streams.
func (s *Service) Serve(ctx context.Context, pending sbc.PendingLink) {
	remote := ""
	if a := pending.RemoteAddr(); a != nil {
		remote = a.String()
	}
	if s.stopping() {
		pending.Close(sbc.ReasonStopping)
		return
	}
	if s.failed(remote, false) {
		pending.Close("too_many_failures")
		return
	}
	type first struct {
		f   sbc.Frame
		err error
	}
	got := make(chan first, 1)
	go func() {
		f, err := pending.ReadHello()
		got <- first{f, err}
	}()
	var hello sbc.Hello
	select {
	case r := <-got:
		if r.err != nil || r.f.Type != sbc.FrameHello || json.Unmarshal(r.f.Body, &hello) != nil {
			pending.Close("hello_expected")
			return
		}
	case <-time.After(10 * time.Second):
		pending.Close("hello_expected")
		return
	case <-ctx.Done():
		pending.Close(sbc.ReasonStopping)
		return
	}
	site, err := BySecret(ctx, s.o.DB, hello.Secret)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			s.failed(remote, true)
			log.Printf("WARN: sites: a gateway from %s sent an unknown secret", remote)
			pending.Close(sbc.ReasonUnknownGateway)
			return
		}
		log.Printf("ERROR: sites: read the site of a gateway from %s: %v", remote, err)
		pending.Close("server_error")
		return
	}
	if !site.Enabled {
		pending.Close("site_off")
		return
	}
	g := Gateway{Host: hello.Host, Version: hello.Version, Arch: hello.Arch, Address: remote, LANAddress: hello.LANAddress}
	link := pending.Activate()
	knows := slices.Contains(hello.Can, sbc.CanLine)
	w := s.welcome(ctx, site, knows)
	if err := link.WriteFrame(jsonFrame(sbc.FrameWelcome, w)); err != nil {
		link.Close("")
		return
	}
	sc := s.attach(site, link, remote, lineConn{knows: knows, marks: slices.Contains(hello.Can, sbc.CanGiveUp), pushed: pushedText(w)})
	if sc == nil {
		reason := "site_dropped"
		if s.stopping() {
			reason = sbc.ReasonStopping
		}
		link.Close(reason)
		return
	}
	go sc.check()
	log.Printf("sites: the gateway of %q connected over %s from %s (version %s)", site.Name, link.Transport(), remote, clip(hello.Version))
	// A database that is busy, as after a restart, holds up no site's calls
	go func() {
		if err := Seen(ctx, s.o.DB, site.ID, g, s.o.Now()); err != nil && ctx.Err() == nil {
			log.Printf("WARN: sites: note the gateway of site %d: %v", site.ID, err)
		}
	}()
	go sc.mediaLoop(link)
	go sc.streamLoop(link)
	sc.frameLoop(link)
	sc.detach(link)
	log.Printf("sites: the gateway of %q disconnected", site.Name)
}

// check has Asterisk ask the site's devices whether they are there: it may have
// asked while the tunnel was away, and would count them as offline until it
// asks again a minute later.
func (sc *siteConn) check() {
	if sc.s.o.Check == nil || !sc.checking.CompareAndSwap(false, true) {
		return
	}
	defer sc.checking.Store(false)
	a := sc.s.assignments(sc.ctx)
	var users []string
	for dev, of := range a.Site {
		if of == sc.id && a.Enabled[dev] {
			users = append(users, "dev-"+itoa(dev))
		}
	}
	slices.Sort(users)
	sc.s.o.Check(sc.ctx, users)
}

// attach makes the link the site's current one; a link the site had is
// closed (a gateway that came back before the old link timed out). It returns
// nil when the site was dropped meanwhile and once the server stops.
func (s *Service) attach(site Site, l sbc.Link, remote string, line lineConn) *siteConn {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return nil
	}
	sc := s.live[site.ID]
	if sc == nil {
		ctx, cancel := context.WithCancel(context.Background())
		sc = &siteConn{s: s, id: site.ID, name: site.Name, bind: s.o.Bind(site.ID), flows: map[string]*flow{}, ctx: ctx, cancel: cancel, began: time.Now()}
		sc.media = &sbc.Media{Bind: sc.bind, Advertise: sc.bind, Max: maxMedia, Target: s.o.AsteriskMedia,
			Emergency: numbering.EmergencyAnywhere, Send: sc.sendMedia, Missed: sc.missed}
		s.live[site.ID] = sc
		go sc.sweep()
		sc.missed()
		sc.mu.Lock()
		s.mu.Unlock()
		sc.reopen()
	} else {
		s.mu.Unlock()
		sc.mu.Lock()
	}
	old := sc.link
	sc.link, sc.since, sc.remote, sc.line = l, s.o.Now(), remote, line
	if sc.graceStop != nil {
		sc.graceStop.Stop()
		sc.graceStop = nil
	}
	sc.mu.Unlock()
	if old != nil {
		old.Close("replaced")
	}
	if sc.ctx.Err() != nil {
		return nil // dropped in between, or the server stops
	}
	return sc
}

// detach forgets the link; the flows wait the grace time for the gateway
// to come back.
func (sc *siteConn) detach(l sbc.Link) {
	l.Close("")
	sc.mu.Lock()
	defer sc.mu.Unlock()
	if sc.link != l {
		return
	}
	sc.link = nil
	sc.graceStop = time.AfterFunc(sc.s.o.Grace, func() {
		sc.s.mu.Lock()
		if sc.s.live[sc.id] == sc {
			sc.mu.Lock()
			back := sc.link != nil
			sc.mu.Unlock()
			if back {
				sc.s.mu.Unlock()
				return
			}
			delete(sc.s.live, sc.id)
		}
		sc.s.mu.Unlock()
		sc.shutdown("")
	})
}

func (sc *siteConn) shutdown(reason string) {
	sc.cancel()
	sc.mu.Lock()
	l := sc.link
	sc.link = nil
	flows := sc.flows
	sc.flows = map[string]*flow{}
	if sc.graceStop != nil {
		sc.graceStop.Stop()
	}
	sc.mu.Unlock()
	if l != nil {
		l.Close(reason)
	}
	for _, f := range flows {
		f.conn.Close()
	}
	sc.media.Close()
}

func (sc *siteConn) current() sbc.Link {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	return sc.link
}

func (sc *siteConn) sendMedia(d []byte) {
	if l := sc.current(); l != nil {
		_ = l.SendMedia(d)
	}
}

func (sc *siteConn) sweep() {
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	ticks := 0
	for {
		select {
		case <-sc.ctx.Done():
			return
		case now := <-t.C:
			sc.media.Sweep(now)
			if ticks++; ticks%6 == 0 {
				go sc.lineChanged(sc.ctx)
			}
			// A flow without a message for 10 minutes is a phone that went
			// away, unless Asterisk still has its registration.
			sc.mu.Lock()
			for id, f := range sc.flows {
				if now.Sub(f.last) > 10*time.Minute && !sc.s.ports.held(sc.id, portOf(f.conn), id) {
					f.conn.Close()
					delete(sc.flows, id)
				}
			}
			sc.mu.Unlock()
		}
	}
}

func (sc *siteConn) mediaLoop(l sbc.Link) {
	for {
		d, err := l.ReadMedia(sc.ctx)
		if err != nil {
			return
		}
		sc.media.Deliver(d)
	}
}

func (sc *siteConn) streamLoop(l sbc.Link) {
	for {
		kind, c, err := l.AcceptStream(sc.ctx)
		if err != nil {
			return
		}
		if sc.s.o.Provisioning == nil || (kind != sbc.KindProvHTTPS && kind != sbc.KindProvHTTP) {
			c.Close()
			continue
		}
		go sc.s.o.Provisioning(kind, &siteConnAddr{Conn: c, remote: &net.TCPAddr{IP: ProvisioningAddress(sc.id).AsSlice(), Port: 1}})
	}
}

// siteConnAddr is a provisioning connection with the site's address.
type siteConnAddr struct {
	net.Conn
	remote net.Addr
}

func (c *siteConnAddr) RemoteAddr() net.Addr { return c.remote }

func (sc *siteConn) frameLoop(l sbc.Link) {
	for {
		f, err := l.ReadFrame()
		if err != nil {
			return
		}
		switch f.Type {
		case sbc.FrameSIP:
			id, msg, err := sbc.ParseSIPFrame(f.Body)
			if err != nil || len(msg) > sbc.MaxSIP {
				continue
			}
			sc.fromGateway(l, id, msg)
		case sbc.FrameLine:
			sc.fromLine(f.Body)
		case sbc.FramePing:
			_ = l.WriteFrame(sbc.Frame{Type: sbc.FramePong, Body: f.Body})
		case sbc.FramePong:
			sc.lineForgotten(f.Body)
		case sbc.FrameStats:
			var st sbc.Stats
			if json.Unmarshal(f.Body, &st) == nil {
				sc.mu.Lock()
				sc.stats, sc.rtt = st, st.RTTMs
				sc.mu.Unlock()
			}
		case sbc.FrameDiscovered:
			var d sbc.Discovered
			if json.Unmarshal(f.Body, &d) == nil {
				if err := SawDiscovered(sc.ctx, sc.s.o.DB, sc.id, d, sc.s.o.Now()); err != nil {
					log.Printf("WARN: sites: note a phone found at %q: %v", sc.name, err)
				}
			}
		}
	}
}

// deviceOf reads "dev-<id>" (decision P8).
func deviceOf(user string) (int64, bool) {
	rest, ok := strings.CutPrefix(user, "dev-")
	if !ok {
		return 0, false
	}
	id, err := strconv.ParseInt(rest, 10, 64)
	// Only the endpoint's own spelling: "dev-05" or "dev-+5" name no
	// endpoint of Asterisk's.
	return id, err == nil && id > 0 && strconv.FormatInt(id, 10) == rest
}

// trust is the rule of docs/sbc.md: a request from a gateway must come
// from an enabled device of its site, by From and by any credentials.
func (sc *siteConn) trust(msg *sbc.Message) (int64, string) {
	// One From only: with two, the relay and Asterisk could each read
	// another.
	if len(msg.Headers("From")) != 1 {
		return 0, sbc.ReasonNoDevice
	}
	user := msg.FromUser()
	dev, ok := deviceOf(user)
	if !ok {
		return 0, sbc.ReasonNoDevice
	}
	a := sc.s.assignments(sc.ctx)
	if a.Site[dev] != sc.id {
		return dev, sbc.ReasonNotOfSite
	}
	for _, u := range msg.AuthUsers() {
		if u != user {
			return dev, sbc.ReasonAuthMismatch
		}
	}
	if !a.Enabled[dev] {
		return dev, sbc.ReasonDisabled
	}
	return dev, ""
}

func (sc *siteConn) refuse(l sbc.Link, id string, msg *sbc.Message, reason string) {
	sc.mu.Lock()
	sc.refusals++
	sc.last = &RefusalRecord{At: sc.s.o.Now(), Flow: id, User: clip(msg.FromUser()), Reason: reason}
	sc.mu.Unlock()
	log.Printf("WARN: sites: refused %s from %s at %q: %s (user %q)", msg.Method, id, sc.name, reason, clip(msg.FromUser()))
	if msg.Method != "ACK" {
		_ = l.WriteFrame(sbc.SIPFrame(id, sbc.Response(msg, 403, "Forbidden")))
	}
	_ = l.WriteFrame(jsonFrame(sbc.FrameRefused, sbc.Refusal{Flow: id, User: msg.FromUser(), Reason: reason}))
}

// fromGateway passes a phone's message to Asterisk from the phone's flow
// socket, after the trust rule, with its SDP pointed at the relay.
func (sc *siteConn) fromGateway(l sbc.Link, id string, raw []byte) {
	msg, err := sbc.ParseMessage(raw)
	if err != nil {
		return // a keep-alive or garbage; Asterisk needs neither
	}
	if msg.Request {
		if _, reason := sc.trust(msg); reason != "" {
			sc.refuse(l, id, msg, reason)
			return
		}
	}
	// A response answers a request Asterisk sent to a flow that exists; one
	// for no flow opens no socket and reaches nobody.
	f, err := sc.flow(id, msg.Request)
	if err != nil {
		if msg.Request {
			log.Printf("WARN: sites: no socket for %s at %q: %v", id, sc.name, err)
		}
		return
	}
	sc.media.Rewrite(id, msg)
	if msg.Request && msg.Method == "REGISTER" {
		sc.mu.Lock()
		f.userAgent = msg.Header("User-Agent")
		sc.mu.Unlock()
	}
	if msg.Request && msg.Method == "INVITE" {
		sc.mu.Lock()
		sc.invites.note(callOf(msg), msg.CSeqNumber())
		sc.mu.Unlock()
	}
	given := msg.Request && msg.Method == "CANCEL" && msg.Header(sbc.GivenUpHeader) != ""
	msg.Drop(sbc.GivenUpHeader)
	_, _ = f.conn.WriteToUDPAddrPort(msg.Bytes(), sc.s.o.Asterisk)
	if given {
		sc.endGivenUp(msg.FromUser(), msg.CallID(), msg.CSeqNumber())
	}
}

// invited names a device's call: the hash of its user and the Call-ID, which a phone may
// make as long as it likes.
type invited [sha256.Size]byte

func callOf(m *sbc.Message) invited { return sha256.Sum256([]byte(m.FromUser() + "\x00" + m.CallID())) }

// invites are the highest CSeq of the INVITEs that came through, by call, for the newest
// maxInvites calls of a site.
type invites struct {
	seq   map[invited]uint64
	order []invited
}

func (i *invites) note(call invited, seq uint64) {
	if old, ok := i.seq[call]; ok {
		i.seq[call] = max(old, seq)
		return
	}
	if i.seq == nil {
		i.seq = map[invited]uint64{}
	}
	if len(i.order) >= maxInvites {
		delete(i.seq, i.order[0])
		i.order = i.order[1:]
	}
	i.seq[call] = seq
	i.order = append(i.order, call)
}

const (
	// givenUpAfter is how long Asterisk has to carry out the CANCEL of a call the gateway
	// gave up, before the server ends what is left of it. givenUpTries is how often it asks
	// Asterisk when that says nothing.
	givenUpAfter = 700 * time.Millisecond
	givenUpTries = 5
)

// endGivenUp ends a call whose phone has heard from the gateway that it failed. Asterisk
// takes the CANCEL of a call that was answered already without ending it, and would wait
// 32 seconds for a phone that never confirms (#3215). A phone may call again with the same
// Call-ID and a higher CSeq: that call is another one and stays.
func (sc *siteConn) endGivenUp(device, callID string, seq uint64) {
	if sc.s.o.HangUp == nil || callID == "" {
		return
	}
	call := invited(sha256.Sum256([]byte(device + "\x00" + callID)))
	sc.mu.Lock()
	defer sc.mu.Unlock()
	if !sc.line.marks {
		return
	}
	if at, ok := sc.givenUp[call]; ok && at >= seq || !ok && len(sc.givenUp) >= maxGivenUp {
		return // the gateway may send it again
	}
	if sc.givenUp == nil {
		sc.givenUp = map[invited]uint64{}
	}
	sc.givenUp[call] = seq
	go func() {
		defer func() {
			sc.mu.Lock()
			if sc.givenUp[call] == seq {
				delete(sc.givenUp, call)
			}
			sc.mu.Unlock()
		}()
		for range givenUpTries {
			select {
			case <-sc.ctx.Done():
				return
			case <-time.After(givenUpAfter):
			}
			sc.mu.Lock()
			another := sc.invites.seq[call] > seq
			sc.mu.Unlock()
			if another {
				return
			}
			ctx, cancel := context.WithTimeout(sc.ctx, 5*time.Second)
			err := sc.s.o.HangUp(ctx, device, callID, seq)
			cancel()
			if err == nil {
				return
			}
			log.Printf("WARN: sites: end a call of %q its phone gave up: %v", sc.name, err)
		}
	}()
}

const (
	// maxGivenUp is how many calls the gateway gave up a site ends at once.
	maxGivenUp = 512
	// maxInvites is of how many calls a site's relay keeps the last INVITE's number.
	maxInvites = 4096
	// maxFlows is how many phone addresses a site's relay keeps sockets
	// for, userFlows how many of them one user keeps when there are more
	// (dropFlows).
	maxFlows  = 2048
	userFlows = 32
	// maxMedia is how many media sessions a site has at most, far more than
	// one gateway carries calls.
	maxMedia = 2048
)

// errNoFlow is a flow that does not exist and is not to be made.
var errNoFlow = errors.New("sites: no such flow")

// flow returns the phone's socket toward Asterisk, making it when create is
// true.
func (sc *siteConn) flow(id string, create bool) (*flow, error) {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	if f := sc.flows[id]; f != nil {
		f.last = sc.s.o.Now()
		return f, nil
	}
	if !create {
		return nil, errNoFlow
	}
	if sc.ctx.Err() != nil {
		return nil, net.ErrClosed
	}
	if len(sc.flows) >= maxFlows {
		if sc.dropFlows(); len(sc.flows) >= maxFlows {
			return nil, errors.New("too many phone addresses at the site")
		}
	}
	conn, err := sc.listen(id)
	if err != nil {
		return nil, err
	}
	return sc.newFlow(id, conn), nil
}

// newFlow starts a flow on its socket; sc.mu is held.
func (sc *siteConn) newFlow(id string, conn *net.UDPConn) *flow {
	f := &flow{id: id, conn: conn, last: sc.s.o.Now()}
	sc.flows[id] = f
	go sc.fromAsterisk(f)
	return f
}

// dropFlows makes room for another phone address: the tenth quiet longest
// goes, of the addresses Asterisk took nothing from and of a user that has
// more than its share. sc.mu is held.
func (sc *siteConn) dropFlows() {
	held := map[string]int{}
	for _, f := range sc.flows {
		held[f.user]++
	}
	var list []*flow
	for _, f := range sc.flows {
		if f.user == "" || held[f.user] > userFlows {
			list = append(list, f)
		}
	}
	slices.SortFunc(list, func(a, b *flow) int { return a.last.Compare(b.last) })
	for _, f := range list[:min(len(list), maxFlows/10)] {
		f.conn.Close()
		delete(sc.flows, f.id)
	}
}

// fromAsterisk passes what Asterisk sends to a phone's socket into the
// tunnel, learning Asterisk's media from its SDP.
func (sc *siteConn) fromAsterisk(f *flow) {
	buf := make([]byte, sbc.MaxSIP)
	for {
		n, from, err := f.conn.ReadFromUDPAddrPort(buf)
		if err != nil {
			return
		}
		if from.Addr().Unmap() != sc.s.o.Asterisk.Addr() {
			continue
		}
		raw := append([]byte(nil), buf[:n]...)
		if msg, err := sbc.ParseMessage(raw); err == nil {
			sc.media.Learn(f.id, msg)
			if !msg.Request && msg.Status < 300 {
				sc.mu.Lock()
				if f.user == "" {
					f.user = sbc.URIUser(msg.Header("From"))
				}
				sc.mu.Unlock()
			}
			if !msg.Request && msg.Status == 200 && msg.CSeqMethod() == "REGISTER" {
				sc.sawRegistration(f, msg)
			}
			raw = msg.Bytes()
		}
		if l := sc.current(); l != nil {
			_ = l.WriteFrame(sbc.SIPFrame(f.id, raw))
		}
	}
}

// sawRegistration notes the port and the phone of a registration Asterisk
// took, unless it was the phone's goodbye (an expiry of 0).
func (sc *siteConn) sawRegistration(f *flow, msg *sbc.Message) {
	user := sbc.URIUser(msg.Header("To"))
	dev, ok := deviceOf(user)
	if !ok {
		return
	}
	sc.s.ports.registered(sc.id, portOf(f.conn), f.id, user, registrationLasts(msg))
	if strings.Contains(strings.ReplaceAll(strings.ToLower(msg.Header("Contact")), " ", ""), "expires=0") || msg.Header("Contact") == "" {
		return
	}
	sc.mu.Lock()
	ua := f.userAgent
	sc.mu.Unlock()
	lan := f.id
	if at, _, ok := sbc.ParseFlow(f.id); ok {
		lan = at.String()
	}
	// What Asterisk sends the phone next, such as an answer to a call, does not
	// wait for the database
	if !f.noting.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer f.noting.Store(false)
		if err := SawPhone(sc.ctx, sc.s.o.DB, sc.id, dev, lan, ua, sc.s.o.Now()); err != nil && sc.ctx.Err() == nil {
			log.Printf("WARN: sites: note a phone of %q: %v", sc.name, err)
		}
	}()
}

// TunnelPort is the UDP port gateways reach QUIC on, 0 when it is off.
func (s *Service) TunnelPort() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.quicPort
}

// SetTunnelPort records the port the QUIC listener took, for the pairing
// answer.
func (s *Service) SetTunnelPort(p int) {
	s.mu.Lock()
	s.quicPort = p
	s.mu.Unlock()
}

// Pair redeems a gateway's code and answers what it needs.
func (s *Service) Pair(ctx context.Context, req sbc.PairRequest, address string) (sbc.PairAnswer, Site, error) {
	if s.failed(address, false) {
		return sbc.PairAnswer{}, Site{}, ErrCode
	}
	var site Site
	var secret string
	err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		var err error
		site, secret, err = Redeem(ctx, tx, req.Code, Gateway{Host: req.Host, Version: req.Version, Arch: req.Arch, Address: address}, s.o.Now())
		return err
	})
	if errors.Is(err, ErrCode) {
		s.failed(address, true)
	}
	if err != nil {
		return sbc.PairAnswer{}, Site{}, err
	}
	// A gateway paired anew replaces the one connected before.
	s.Drop(site.ID)
	a := sbc.PairAnswer{SiteID: itoa(site.ID), SiteName: site.Name, Secret: secret, TunnelPort: s.TunnelPort(), Pins: []string{},
		Settings: site.Settings}
	if s.o.Pins != nil {
		a.Pins = s.o.Pins()
	}
	return a, site, nil
}
