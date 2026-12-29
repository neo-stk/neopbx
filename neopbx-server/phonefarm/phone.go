package phonefarm

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/emiago/sipgo"
	"github.com/emiago/sipgo/sip"
)

// Transport is the SIP transport a phone uses.
type Transport string

// SIP transports. WS and WSS are SIP over WebSocket (RFC 7118), as the
// web caller speaks it.
const (
	UDP Transport = "udp"
	TCP Transport = "tcp"
	TLS Transport = "tls"
	WS  Transport = "ws"
	WSS Transport = "wss"
)

// MediaSecurity chooses how a phone protects its audio.
type MediaSecurity string

// Media security modes: plain RTP, SRTP with keys in the SDP (RTP/SAVP
// with a=crypto, RFC 4568), and SRTP with keys from a DTLS handshake (RFC
// 5763) over an address ICE agreed on, as WebRTC does it.
const (
	PlainRTP MediaSecurity = ""
	SDESSRTP MediaSecurity = "sdes"
	DTLSSRTP MediaSecurity = "dtls"
)

// Config describes one virtual phone.
type Config struct {
	// User is the SIP user name and the user part of the phone's address.
	User string
	// Password is the digest password. Empty means the phone does not
	// answer challenges.
	Password string
	// AuthUser is the digest user name. Empty means User.
	AuthUser string
	// DisplayName goes into the From header of calls and registrations.
	DisplayName string
	// Registrar is the host:port of the registrar and outbound proxy, such
	// as the PBX. Empty for phones that only call each other directly.
	Registrar string
	// Domain is the domain of the phone's address of record. Empty means
	// the registrar's host, or the phone's IP without a registrar.
	Domain string
	// Transport is the SIP transport. Empty means UDP.
	Transport Transport
	// TLSConfig is used for the TLS and WSS transports, both to listen and
	// to connect. It must hold a certificate for listening.
	TLSConfig *tls.Config
	// WebSocketPath is the path of the registrar's WebSocket for WS and
	// WSS, such as "/ws" for Asterisk. Empty means "/".
	WebSocketPath string
	// IP is the address the phone binds its SIP and RTP sockets to and
	// writes into Contact and SDP. Empty means 127.0.0.1. Against a PBX in
	// a container, use an address the container can reach, such as the
	// Docker bridge gateway.
	IP string
	// MediaIP is the address of the phone's RTP sockets and in its SDP when
	// it is another than IP: a web caller outside, whose signalling comes
	// from the server's own socket. Empty means IP.
	MediaIP string
	// Codecs lists the codecs the phone offers, best first. Empty means
	// PCMU, then PCMA.
	Codecs []Codec
	// Media chooses plain RTP or SRTP. A phone with SDESSRTP offers and
	// takes only RTP/SAVP with an AES_CM_128_HMAC_SHA1_80 key, and refuses
	// plain RTP with 488, as a desk phone set to SRTP does. A phone with
	// DTLSSRTP offers and takes only UDP/TLS/RTP/SAVPF with ICE and
	// rtcp-mux, as a browser does, and needs DTLS.
	Media MediaSecurity
	// DTLS does the handshakes of a phone with DTLSSRTP: farmdtls.New().
	DTLS DTLSStack
	// Tone is the frequency in Hz the phone plays in every call. Zero means
	// the first table tone.
	Tone float64
	// DTMF chooses how SendDTMF sends keys.
	DTMF DTMFMode
	// EarlyMedia lets the phone send its tone before a call it placed is
	// answered, once the far side sent an SDP with a 180 or 183. Without
	// it the phone only listens until then.
	EarlyMedia bool
	// SymmetricRTP makes the phone send to the address the far side's RTP
	// comes from, once some came, instead of the address in its SDP, as
	// phones do whose far side is behind NAT.
	SymmetricRTP bool
	// PRACK makes the phone require reliable provisional responses (RFC
	// 3262) in the calls it places, and send its own reliably when the
	// caller takes them.
	PRACK bool
	// Updates makes the phone take UPDATE (RFC 3311) and say so while it
	// rings, as most desk phones do: the far side can change who it says it
	// is before the call is answered. Without it, such a change comes with
	// the re-INVITE after the answer.
	Updates bool
	// SessionExpires turns on session timers (RFC 4028) and is the time
	// the phone asks for in the calls it places. In a call it takes, the
	// caller's time holds. A far side with a higher minimum refuses the
	// call with 422; the phone does not try again.
	SessionExpires time.Duration
	// SessionRefresher is who refreshes where this phone may choose. Empty
	// leaves it to the far side, or to the caller in a call this phone
	// takes.
	SessionRefresher Refresher
	// RegisterExpires is the registration lifetime asked for. Zero means
	// 300 seconds. The phone renews the registration when half of the
	// time the registrar granted is over.
	RegisterExpires time.Duration
	// SubscribeExpires is the lifetime asked for a subscription, which the
	// phone renews the same way. Zero means 600 seconds.
	SubscribeExpires time.Duration
	// NoRefresh leaves registrations and subscriptions to run out, as a
	// phone does that lost its power.
	NoRefresh bool
	// StableWindow is how long an audio condition must hold before Hears
	// and friends accept it. Zero means 200 ms.
	StableWindow time.Duration
	// RejectTransfers makes the phone refuse REFER requests with 603.
	// By default it follows them like a desk phone does.
	RejectTransfers bool
	// PendingReInvites makes the phone answer that many re-INVITEs with
	// 491 Request Pending, as a far side does whose own re-INVITE crossed
	// this one's.
	PendingReInvites int
	// KeepCallAfterTransfer keeps a call up after this phone transferred
	// it and the transfer succeeded. By default the phone hangs up, as a
	// desk phone does.
	KeepCallAfterTransfer bool
	// Logf receives every log line of the phone as it is written, in
	// addition to the phone's own log (see Log). It may be nil.
	Logf func(line string)
	// Headers ("Name: value") go on every request the phone sends, in and
	// outside a call, except ACK, CANCEL, BYE and NOTIFY.
	Headers []string
	// UserAgent is the User-Agent header of every request. Empty means
	// "phonefarm". Asterisk adds vendor parts to presence bodies by it.
	UserAgent string
}

// StatusError is a SIP request that ended with a failure response.
type StatusError struct {
	Method string
	Code   int
	Reason string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("phonefarm: %s failed with %d %s", e.Method, e.Code, e.Reason)
}

// Phone is a virtual SIP phone.
type Phone struct {
	cfg     Config
	ip      net.IP
	port    int
	network string // "udp", "tcp" or "tls" as sipgo names it
	codecs  []audioCodec
	aor     sip.Uri
	contact sip.ContactHeader
	// contactURI is what REGISTER writes instead of contact (RegisterAs)
	contactURI string

	ua     *sipgo.UserAgent
	srv    *sipgo.Server
	client *sipgo.Client
	dua    *sipgo.DialogUA

	pconn net.PacketConn
	ln    net.Listener

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
	log    phoneLog

	// handlers counts SIP request handlers that are running. Once stopping
	// is set (under mu), new requests are dropped and shutdown waits for
	// the running ones.
	handlers sync.WaitGroup
	stopping bool

	// pending counts the re-INVITEs still to answer with 491
	// (Config.PendingReInvites).
	pending atomic.Int32

	mu        sync.Mutex
	changed   chan struct{}
	closed    bool
	calls     map[string]*Call
	incoming  []*Call
	subs      map[string]*Subscription
	unsolicit []Notification
	reg       *registration
	regFresh  refresher
}

type registration struct {
	callID  string
	fromTag string
	cseq    uint32
}

// NewPhone starts a phone: it opens its SIP socket on a free port and
// waits for requests. Close stops it.
func NewPhone(cfg Config) (*Phone, error) {
	if cfg.User == "" {
		return nil, errors.New("phonefarm: a phone needs a user")
	}
	if cfg.Transport == "" {
		cfg.Transport = UDP
	}
	if cfg.IP == "" {
		cfg.IP = "127.0.0.1"
	}
	if len(cfg.Codecs) == 0 {
		cfg.Codecs = []Codec{PCMU, PCMA}
	}
	if cfg.Tone == 0 {
		cfg.Tone = Tones[0]
	}
	if cfg.RegisterExpires == 0 {
		cfg.RegisterExpires = 300 * time.Second
	}
	if cfg.SubscribeExpires == 0 {
		cfg.SubscribeExpires = 600 * time.Second
	}
	if cfg.StableWindow == 0 {
		cfg.StableWindow = 200 * time.Millisecond
	}
	switch {
	case cfg.Media == DTLSSRTP && cfg.DTLS == nil:
		return nil, errors.New("phonefarm: DTLSSRTP needs Config.DTLS (package phonefarm/farmdtls)")
	case cfg.Media != PlainRTP && cfg.Media != SDESSRTP && cfg.Media != DTLSSRTP:
		return nil, fmt.Errorf("phonefarm: unknown media security %q", cfg.Media)
	}
	ip := net.ParseIP(cfg.IP)
	if ip == nil || ip.IsUnspecified() {
		return nil, fmt.Errorf("phonefarm: IP must be one concrete address, not %q", cfg.IP)
	}
	if cfg.MediaIP != "" {
		if ip = net.ParseIP(cfg.MediaIP); ip == nil || ip.IsUnspecified() {
			return nil, fmt.Errorf("phonefarm: MediaIP must be one concrete address, not %q", cfg.MediaIP)
		}
	}
	p := &Phone{
		cfg:     cfg,
		ip:      ip,
		changed: make(chan struct{}),
		calls:   map[string]*Call{},
		subs:    map[string]*Subscription{},
	}
	p.log.sink = cfg.Logf
	for _, c := range cfg.Codecs {
		ac, err := newAudioCodec(c)
		if err != nil {
			return nil, err
		}
		p.codecs = append(p.codecs, ac)
	}
	if err := p.start(); err != nil {
		p.shutdown()
		return nil, err
	}
	p.pending.Store(int32(cfg.PendingReInvites))
	return p, nil
}

func (p *Phone) start() error {
	cfg := p.cfg
	logger := slog.New(logHandler{p: p})
	uaOpts := []sipgo.UserAgentOption{
		sipgo.WithUserAgent(p.userAgent()),
		sipgo.WithUserAgentTransportLayerOptions(sip.WithTransportLayerLogger(logger)),
		sipgo.WithUserAgentTransactionLayerOptions(sip.WithTransactionLayerLogger(logger)),
	}
	if cfg.TLSConfig != nil {
		uaOpts = append(uaOpts, sipgo.WithUserAgenTLSConfig(cfg.TLSConfig))
	}
	if cfg.Transport == WS || cfg.Transport == WSS {
		path := cfg.WebSocketPath
		if path == "" {
			path = "/"
		}
		if !strings.HasPrefix(path, "/") {
			return fmt.Errorf("phonefarm: WebSocketPath %q does not start with /", path)
		}
		uaOpts = append(uaOpts, sipgo.WithUserAgentTransportLayerOptions(sip.WithTransportLayerTransports(sip.TransportsConfig{
			WS:  &sip.TransportWS{DialURI: func(addr string) string { return "ws://" + addr + path }},
			WSS: &sip.TransportWSS{TransportWS: &sip.TransportWS{DialURI: func(addr string) string { return "wss://" + addr + path }}},
		})))
	}
	ua, err := sipgo.NewUA(uaOpts...)
	if err != nil {
		return err
	}
	p.ua = ua
	if p.srv, err = sipgo.NewServer(ua, sipgo.WithServerLogger(logger)); err != nil {
		return err
	}
	p.ctx, p.cancel = context.WithCancel(context.Background())

	addr := net.JoinHostPort(cfg.IP, "0")
	switch cfg.Transport {
	case UDP:
		p.network = "udp"
		pc, err := net.ListenPacket("udp", addr)
		if err != nil {
			return fmt.Errorf("phonefarm: open SIP socket: %w", err)
		}
		p.pconn = pc
		p.port = pc.LocalAddr().(*net.UDPAddr).Port
	case TCP, TLS, WS, WSS:
		p.network = string(cfg.Transport)
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			return fmt.Errorf("phonefarm: open SIP socket: %w", err)
		}
		p.port = ln.Addr().(*net.TCPAddr).Port
		if cfg.Transport == TLS || cfg.Transport == WSS {
			if cfg.TLSConfig == nil {
				ln.Close()
				return fmt.Errorf("phonefarm: the %s transport needs a TLSConfig", strings.ToUpper(string(cfg.Transport)))
			}
			ln = tls.NewListener(ln, cfg.TLSConfig)
		}
		p.ln = ln
	default:
		return fmt.Errorf("phonefarm: transport %q is not built yet", cfg.Transport)
	}
	listen := net.JoinHostPort(cfg.IP, strconv.Itoa(p.port))
	registerTrace(listen, p)

	clientOpts := []sipgo.ClientOption{sipgo.WithClientLogger(logger), sipgo.WithClientHostname(cfg.IP), sipgo.WithClientPort(p.port)}
	if cfg.Transport == UDP {
		clientOpts = append(clientOpts, sipgo.WithClientConnectionAddr(listen))
	}
	if p.client, err = sipgo.NewClient(ua, clientOpts...); err != nil {
		return err
	}

	domain := cfg.Domain
	if domain == "" {
		if cfg.Registrar != "" {
			domain, _, _ = net.SplitHostPort(cfg.Registrar)
			if domain == "" {
				domain = cfg.Registrar
			}
		} else {
			domain = cfg.IP
		}
	}
	p.aor = sip.Uri{Scheme: "sip", User: cfg.User, Host: domain}
	p.contact = sip.ContactHeader{Address: sip.Uri{Scheme: "sip", User: cfg.User, Host: cfg.IP, Port: p.port}}
	if cfg.Transport != UDP {
		p.contact.Address.UriParams = sip.NewParams()
		p.contact.Address.UriParams.Add("transport", p.network)
	}
	p.dua = &sipgo.DialogUA{Client: p.client, ContactHDR: p.contact}

	p.srv.OnInvite(p.guard(p.handleInvite))
	p.srv.OnAck(p.guard(p.handleAck))
	p.srv.OnBye(p.guard(p.handleBye))
	p.srv.OnCancel(p.guard(func(req *sip.Request, tx sip.ServerTransaction) {
		_ = tx.Respond(sip.NewResponseFromRequest(req, sip.StatusCallTransactionDoesNotExists, "Call/Transaction Does Not Exist", nil))
	}))
	p.srv.OnRefer(p.guard(p.handleRefer))
	p.srv.OnNotify(p.guard(p.handleNotify))
	p.srv.OnInfo(p.guard(p.handleInfo))
	p.srv.OnUpdate(p.guard(p.handleUpdate))
	p.srv.OnPrack(p.guard(p.handlePrack))
	p.srv.OnOptions(p.guard(func(req *sip.Request, tx sip.ServerTransaction) {
		_ = tx.Respond(sip.NewResponseFromRequest(req, sip.StatusOK, "OK", nil))
	}))
	p.srv.OnNoRoute(p.guard(func(req *sip.Request, tx sip.ServerTransaction) {
		respond(tx, req, sip.StatusMethodNotAllowed, "Method Not Allowed")
	}))

	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		var err error
		switch {
		case p.pconn != nil:
			err = p.srv.ServeUDP(p.pconn)
		case cfg.Transport == TLS:
			err = p.srv.ServeTLS(p.ln)
		case cfg.Transport == WS:
			err = p.srv.ServeWS(p.ln)
		case cfg.Transport == WSS:
			err = p.srv.ServeWSS(p.ln)
		default:
			err = p.srv.ServeTCP(p.ln)
		}
		if err != nil && !errors.Is(err, net.ErrClosed) && p.ctx.Err() == nil {
			p.logf("sip: serving stopped: %v", err)
		}
	}()
	if p.pconn != nil {
		// Requests leave from the listening socket only once sipgo has put
		// it into its connection pool, which the serving goroutine does.
		// Before that, a request would try to open a second socket on the
		// same port.
		deadline := time.Now().Add(5 * time.Second)
		for {
			if c, _ := ua.TransportLayer().GetConnection("udp", listen); c != nil {
				break
			}
			if time.Now().After(deadline) {
				return errors.New("phonefarm: the SIP socket did not start")
			}
			time.Sleep(time.Millisecond)
		}
	}
	p.logf("phone %s listening on %s/%s, tone %.0f Hz", cfg.User, listen, p.network, cfg.Tone)
	return nil
}

// Close hangs up the phone's calls, ends its subscriptions and stops it.
// Nothing of the phone keeps running afterwards: no goroutine, no socket.
func (p *Phone) Close() error {
	if p.hangUpAll() {
		p.shutdown()
	}
	return nil
}

// hangUpAll marks the phone closed and hangs up its calls, giving each a
// second, so a PBX does not keep channels. The phone keeps answering SIP
// until shutdown. It returns false when the phone was closed before.
func (p *Phone) hangUpAll() bool {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return false
	}
	p.closed = true
	calls := make([]*Call, 0, len(p.calls))
	for _, c := range p.calls {
		calls = append(calls, c)
	}
	p.mu.Unlock()

	var wg sync.WaitGroup
	for _, c := range calls {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			_ = c.Hangup(ctx)
		}()
	}
	wg.Wait()
	return true
}

// guard runs a SIP request handler unless the phone is stopping, and lets
// shutdown wait for the handlers that run.
//
// sipgo reads each request on the phone's socket and hands it to a
// goroutine of its own, which looks up a socket for the reply and only then
// calls the handler. When the phone stops, shutdown empties sipgo's socket
// pool, so a request that was read just before can find no socket and make
// sipgo open a new one. shutdown cannot wait for that goroutine, but the
// goroutine ends up here: closing sipgo's sockets again after the new one
// exists leaves nothing behind.
func (p *Phone) guard(h sipgo.RequestHandler) sipgo.RequestHandler {
	return func(req *sip.Request, tx sip.ServerTransaction) {
		p.mu.Lock()
		if p.stopping {
			p.mu.Unlock()
			_ = p.ua.Close()
			return
		}
		p.handlers.Add(1)
		p.mu.Unlock()
		defer p.handlers.Done()
		h(req, tx)
	}
}

// goTracked runs fn in a goroutine that shutdown waits for. It reports
// false and runs nothing once the phone is stopping: a WaitGroup must not
// gain work after its Wait began (#146), so the check and the Add happen
// under the lock that shutdown takes to set stopping.
func (p *Phone) goTracked(fn func()) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stopping {
		return false
	}
	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		fn()
	}()
	return true
}

func (p *Phone) shutdown() {
	p.mu.Lock()
	p.stopping = true
	p.mu.Unlock()
	if p.cancel != nil {
		p.cancel()
	}
	if p.ua != nil {
		_ = p.ua.Close()
	}
	if p.pconn != nil {
		_ = p.pconn.Close()
	}
	if p.ln != nil {
		_ = p.ln.Close()
	}
	p.handlers.Wait()
	p.mu.Lock()
	calls := make([]*Call, 0, len(p.calls))
	for _, c := range p.calls {
		calls = append(calls, c)
	}
	p.mu.Unlock()
	for _, c := range calls {
		c.endWith(0, "phone closed", false)
	}
	p.wg.Wait()
	if p.ua != nil {
		// A handler or call goroutine that sent a message after the first
		// Close made sipgo open a new socket for it, since the old one had
		// left its pool. Closing again closes those sockets.
		_ = p.ua.Close()
	}
	for _, c := range calls {
		c.closeMedia()
	}
	unregisterTrace(p)
	p.logf("phone %s closed", p.cfg.User)
}

// User is the phone's SIP user name.
func (p *Phone) User() string { return p.cfg.User }

// Tone is the frequency in Hz the phone plays in its calls.
func (p *Phone) Tone() float64 { return p.cfg.Tone }

// Addr is the host:port of the phone's SIP socket.
func (p *Phone) Addr() string { return net.JoinHostPort(p.cfg.IP, strconv.Itoa(p.port)) }

// URI is the phone's direct SIP address, for calls that do not go through a
// registrar, such as sip:alice@127.0.0.1:41234.
func (p *Phone) URI() string { return p.contact.Address.String() }

// Log returns everything the phone logged: SIP messages it sent and
// received, media events and errors, one line or block per entry.
func (p *Phone) Log() string { return p.log.String() }

func (p *Phone) logf(format string, args ...any) { p.log.printf(format, args...) }

// bind makes a request inside a call leave from the phone's own UDP socket.
// sipgo's dialog sessions skip the client option that sets the local
// address, and would otherwise send from a socket that last talked to the
// far side's address, or open a new one when there is none, as with a far
// side whose Contact is not the address it sends from.
func (p *Phone) bind(req *sip.Request) {
	if p.pconn != nil {
		req.Laddr = sip.Addr{IP: p.ip, Port: p.port}
	}
	if p.cfg.Registrar != "" && (p.cfg.Transport == WS || p.cfg.Transport == WSS) {
		// A browser or an app sends every request over its one socket to
		// the server, the requests of a call too, whatever the far end's
		// Contact names
		req.SetDestination(p.cfg.Registrar)
	}
}

func (p *Phone) notifyLocked() {
	close(p.changed)
	p.changed = make(chan struct{})
}

func (p *Phone) authUser() string {
	if p.cfg.AuthUser != "" {
		return p.cfg.AuthUser
	}
	return p.cfg.User
}

func (p *Phone) from() *sip.FromHeader {
	f := &sip.FromHeader{DisplayName: p.cfg.DisplayName, Address: p.aor, Params: sip.NewParams()}
	f.Params.Add("tag", sip.GenerateTagN(16))
	return f
}

// registrarURI is the Request-URI of requests to the registrar.
func (p *Phone) registrarURI() (sip.Uri, error) {
	if p.cfg.Registrar == "" {
		return sip.Uri{}, errors.New("phonefarm: the phone has no registrar")
	}
	host, portStr, err := net.SplitHostPort(p.cfg.Registrar)
	if err != nil {
		return sip.Uri{}, fmt.Errorf("phonefarm: registrar %q: %w", p.cfg.Registrar, err)
	}
	port, _ := strconv.Atoi(portStr)
	u := sip.Uri{Scheme: "sip", Host: host, Port: port}
	if p.cfg.Transport != UDP {
		u.UriParams = sip.NewParams()
		u.UriParams.Add("transport", p.network)
	}
	return u, nil
}

// targetURI turns what a test dials into a Request-URI: a number or user
// goes to the registrar, a full sip: URI is used as it is.
func (p *Phone) targetURI(target string) (sip.Uri, error) {
	var u sip.Uri
	switch {
	case strings.HasPrefix(target, "sip:") || strings.HasPrefix(target, "sips:"):
		if err := sip.ParseUri(target, &u); err != nil {
			return u, fmt.Errorf("phonefarm: bad URI %q: %w", target, err)
		}
		return u, nil
	case strings.Contains(target, "@"):
		if err := sip.ParseUri("sip:"+target, &u); err != nil {
			return u, fmt.Errorf("phonefarm: bad URI %q: %w", target, err)
		}
		return u, nil
	}
	r, err := p.registrarURI()
	if err != nil {
		return u, fmt.Errorf("phonefarm: dial %q: %w", target, err)
	}
	r.User = target
	return r, nil
}

func (p *Phone) userAgent() string {
	if p.cfg.UserAgent != "" {
		return p.cfg.UserAgent
	}
	return "phonefarm"
}

// prepare sets the transport and the outbound proxy of a new request.
func (p *Phone) prepare(req *sip.Request) {
	if req.GetHeader("User-Agent") == nil {
		req.AppendHeader(sip.NewHeader("User-Agent", p.userAgent()))
	}
	p.addHeaders(req)
	req.SetTransport(strings.ToUpper(p.network))
	if p.cfg.Registrar != "" {
		req.SetDestination(p.cfg.Registrar)
	}
}

// addHeaders puts Config.Headers on a request.
func (p *Phone) addHeaders(req *sip.Request) {
	for _, h := range p.cfg.Headers {
		name, value, _ := strings.Cut(h, ": ")
		req.AppendHeader(sip.NewHeader(name, value))
	}
}

// Register registers the phone with its registrar, answering a digest
// challenge with its password. A refusal returns a *StatusError.
func (p *Phone) Register(ctx context.Context) error {
	return p.register(ctx, p.cfg.RegisterExpires)
}

// Unregister removes the phone's registration.
func (p *Phone) Unregister(ctx context.Context) error {
	return p.register(ctx, 0)
}

func (p *Phone) register(ctx context.Context, expires time.Duration) error {
	p.regFresh.stop()
	granted, err := p.registerOnce(ctx, expires)
	if err != nil || expires == 0 || p.cfg.NoRefresh {
		return err
	}
	p.regFresh.start(p, "registration", granted, func(ctx context.Context) (time.Duration, error) { return p.registerOnce(ctx, expires) })
	return nil
}

// RegisterAs is Register with the URI of the Contact as the test writes it,
// which the phone's registrations keep from then on.
func (p *Phone) RegisterAs(ctx context.Context, contactURI string) error {
	p.contactURI = contactURI
	return p.Register(ctx)
}

// registerOnce sends a REGISTER and returns how long the registrar granted
// the registration.
func (p *Phone) registerOnce(ctx context.Context, expires time.Duration) (time.Duration, error) {
	ruri, err := p.registrarURI()
	if err != nil {
		return 0, err
	}
	p.mu.Lock()
	if p.reg == nil {
		p.reg = &registration{callID: sip.GenerateTagN(24), fromTag: sip.GenerateTagN(16), cseq: 1}
	}
	reg := p.reg
	reg.cseq += 2
	cseq := reg.cseq
	p.mu.Unlock()

	req := sip.NewRequest(sip.REGISTER, ruri)
	from := &sip.FromHeader{DisplayName: p.cfg.DisplayName, Address: p.aor, Params: sip.NewParams()}
	from.Params.Add("tag", reg.fromTag)
	to := &sip.ToHeader{DisplayName: p.cfg.DisplayName, Address: p.aor}
	callID := sip.CallIDHeader(reg.callID)
	req.AppendHeader(from)
	req.AppendHeader(to)
	req.AppendHeader(&callID)
	req.AppendHeader(&sip.CSeqHeader{SeqNo: cseq, MethodName: sip.REGISTER})
	if p.contactURI != "" {
		req.AppendHeader(sip.NewHeader("Contact", "<"+p.contactURI+">"))
	} else {
		contact := p.contact
		req.AppendHeader(&contact)
	}
	req.AppendHeader(sip.NewHeader("Expires", strconv.Itoa(int(expires/time.Second))))
	p.prepare(req)

	res, err := p.client.Do(ctx, req)
	if err != nil {
		return 0, fmt.Errorf("phonefarm: REGISTER %s: %w", p.cfg.User, err)
	}
	if (res.StatusCode == 401 || res.StatusCode == 407) && p.cfg.Password != "" {
		res, err = p.client.DoDigestAuth(ctx, req, res, sipgo.DigestAuth{Username: p.authUser(), Password: p.cfg.Password})
		if err != nil {
			return 0, fmt.Errorf("phonefarm: REGISTER %s: %w", p.cfg.User, err)
		}
		p.mu.Lock()
		reg.cseq = max(reg.cseq, req.CSeq().SeqNo)
		p.mu.Unlock()
	}
	if !res.IsSuccess() {
		return 0, &StatusError{Method: "REGISTER", Code: res.StatusCode, Reason: res.Reason}
	}
	if expires == 0 {
		p.logf("unregistered")
	} else {
		granted := p.grantedFor(res, expires)
		p.logf("registered at %s for %v", p.cfg.Registrar, granted)
		return granted, nil
	}
	return 0, nil
}

// WaitCall waits for the next incoming call and returns it. Calls are
// returned in the order they arrived, each once.
func (p *Phone) WaitCall(ctx context.Context) (*Call, error) {
	for {
		p.mu.Lock()
		if len(p.incoming) > 0 {
			c := p.incoming[0]
			p.incoming = p.incoming[1:]
			p.mu.Unlock()
			return c, nil
		}
		ch := p.changed
		closed := p.closed
		p.mu.Unlock()
		if closed {
			return nil, errors.New("phonefarm: phone is closed")
		}
		select {
		case <-ch:
		case <-ctx.Done():
			return nil, fmt.Errorf("phonefarm: phone on local port %d got no call: %w", p.port, ctx.Err())
		}
	}
}

func callKey(callID, localTag string) string { return callID + "|" + localTag }

func (p *Phone) addCall(c *Call) {
	p.mu.Lock()
	p.calls[callKey(c.callID, c.localTag)] = c
	p.mu.Unlock()
}

func (p *Phone) removeCall(c *Call) {
	p.mu.Lock()
	delete(p.calls, callKey(c.callID, c.localTag))
	p.mu.Unlock()
}

// findCall returns the call an incoming in-dialog request belongs to.
func (p *Phone) findCall(req *sip.Request) *Call {
	to := req.To()
	callID := req.CallID()
	if to == nil || callID == nil {
		return nil
	}
	tag, _ := to.Params.Get("tag")
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls[callKey(callID.Value(), tag)]
}

func respond(tx sip.ServerTransaction, req *sip.Request, code int, reason string) {
	_ = tx.Respond(sip.NewResponseFromRequest(req, code, reason, nil))
}

func (p *Phone) handleAck(req *sip.Request, tx sip.ServerTransaction) {
	if c := p.findCall(req); c != nil && c.ss != nil {
		_ = c.ss.ReadAck(req, tx)
	}
}

func (p *Phone) handleBye(req *sip.Request, tx sip.ServerTransaction) {
	c := p.findCall(req)
	if c == nil {
		respond(tx, req, sip.StatusCallTransactionDoesNotExists, "Call/Transaction Does Not Exist")
		return
	}
	if c.cs != nil {
		_ = c.cs.ReadBye(req, tx)
	} else {
		_ = c.ss.ReadBye(req, tx)
	}
	c.logf("remote hung up")
	c.endWith(0, "remote hung up", true)
	c.closeMedia()
}

func (p *Phone) handleInfo(req *sip.Request, tx sip.ServerTransaction) {
	c := p.findCall(req)
	if c == nil {
		respond(tx, req, sip.StatusCallTransactionDoesNotExists, "Call/Transaction Does Not Exist")
		return
	}
	// The answer goes out last: the far side sends the next key after it,
	// and the keys keep their order.
	defer respond(tx, req, sip.StatusOK, "OK")
	ct := req.ContentType()
	if ct == nil || !strings.EqualFold(ct.Value(), "application/dtmf-relay") {
		return
	}
	for _, line := range strings.Split(string(req.Body()), "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if ok && strings.EqualFold(strings.TrimSpace(k), "Signal") {
			v = strings.TrimSpace(v)
			if v != "" {
				c.addInfoDigit(rune(v[0]))
			}
		}
	}
}

// phoneLog is the in-memory log of one phone.
type phoneLog struct {
	mu    sync.Mutex
	lines []string
	sink  func(string)
}

func (l *phoneLog) printf(format string, args ...any) {
	line := time.Now().UTC().Format("2006-01-02T15:04:05.000Z") + " " + fmt.Sprintf(format, args...)
	l.mu.Lock()
	l.lines = append(l.lines, line)
	sink := l.sink
	l.mu.Unlock()
	if sink != nil {
		sink(line)
	}
}

func (l *phoneLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.lines, "\n")
}
