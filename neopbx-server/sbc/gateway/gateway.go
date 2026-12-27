package gateway

import (
	"context"
	"crypto/x509"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/rand/v2"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"runtime"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/sbc"
)

// Gateway is one running gateway.
type Gateway struct {
	// Dir is the folder of the state file.
	Dir string
	// LAN is the address phones reach the gateway at, which the SDP names;
	// invalid finds it from the route to the server.
	LAN netip.Addr
	// Bind is the address the LAN sockets are bound to; invalid binds to
	// every address. Tests bind to a loopback address of their own.
	Bind netip.Addr
	// Version is the gateway's version, which the console shows.
	Version string
	// Roots replaces the system's roots (tests).
	Roots *x509.CertPool
	// Log logs; nil logs to the standard logger.
	Log *Logger
	// QUICTimeout is how long a QUIC attempt may take before the
	// WebSocket is tried; 0 is 5 seconds.
	QUICTimeout time.Duration
	// Backoff is the first pause after a break; 0 is a second.
	Backoff time.Duration
	// NoPnP keeps SIP plug and play off whatever the settings say
	// (tests, which cannot join a multicast group).
	NoPnP bool

	mu         sync.Mutex
	state      State
	link       sbc.Link
	since      time.Time
	lastErr    string
	rtt        atomic.Int64
	reconnects atomic.Uint64
	upgrade    chan sbc.Link

	lan *lanSide
}

// Logger logs at the level of the settings.
type Logger struct {
	mu    sync.Mutex
	level int
	out   *log.Logger
}

// NewLogger logs to the standard logger.
func NewLogger() *Logger { return &Logger{level: 1, out: log.Default()} }

// SetLevel sets "error", "info" or "debug".
func (l *Logger) SetLevel(s string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if i := slices.Index(sbc.LogLevels, s); i >= 0 {
		l.level = i
	}
}

func (l *Logger) at(level int, format string, args ...any) {
	l.mu.Lock()
	ok := level <= l.level
	l.mu.Unlock()
	if ok {
		l.out.Printf(format, args...)
	}
}

// Errorf, Infof and Debugf log at their level.
func (l *Logger) Errorf(format string, args ...any) { l.at(0, "ERROR: "+format, args...) }
func (l *Logger) Infof(format string, args ...any)  { l.at(1, format, args...) }
func (l *Logger) Debugf(format string, args ...any) { l.at(2, "debug: "+format, args...) }

// Load reads the state of the folder.
func (g *Gateway) Load() error {
	s, err := LoadState(g.Dir)
	if err != nil {
		return err
	}
	g.mu.Lock()
	g.state = s
	g.mu.Unlock()
	return nil
}

func (g *Gateway) log() *Logger {
	if g.Log == nil {
		g.Log = NewLogger()
	}
	return g.Log
}

func (g *Gateway) pins() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.state.Pins...)
}

func (g *Gateway) server() *url.URL {
	g.mu.Lock()
	defer g.mu.Unlock()
	u, _ := url.Parse(g.state.Server)
	return u
}

// current is the link of the moment, nil while the tunnel is down.
func (g *Gateway) current() sbc.Link {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.link
}

// Run keeps the tunnel up and serves the LAN until ctx ends.
func (g *Gateway) Run(ctx context.Context) error {
	if err := g.Load(); err != nil {
		return err
	}
	g.upgrade = make(chan sbc.Link, 1)
	g.mu.Lock()
	settings := g.state.Settings.WithDefaults()
	g.mu.Unlock()
	if !g.LAN.IsValid() {
		g.LAN = lanAddressToward(g.server())
	}
	g.log().SetLevel(settings.LogLevel)
	g.lan = newLANSide(g)
	if err := g.lan.apply(ctx, settings); err != nil {
		return err
	}
	defer g.lan.close()
	go g.report(ctx)
	backoff := g.Backoff
	if backoff <= 0 {
		backoff = time.Second
	}
	pause := backoff
	var quicFailed time.Time
	for ctx.Err() == nil {
		l, err := g.dial(ctx, &quicFailed)
		if err != nil {
			g.setErr(err)
			g.log().Errorf("the tunnel to %s: %v; again in %s", g.server().Host, err, pause.Round(time.Millisecond))
			if !sleep(ctx, jitter(pause)) {
				break
			}
			pause = min(pause*2, 60*time.Second)
			continue
		}
		started := time.Now()
		err = g.session(ctx, l)
		g.reconnects.Add(1)
		if err != nil && ctx.Err() == nil {
			g.setErr(err)
			g.log().Errorf("the tunnel broke: %v", err)
		}
		if time.Since(started) >= time.Minute {
			pause = backoff
		}
		if ctx.Err() != nil {
			break
		}
		// A link handed over by the QUIC probe takes the place at once.
		select {
		case next := <-g.upgrade:
			if err := g.session(ctx, next); err != nil && ctx.Err() == nil {
				g.log().Errorf("the tunnel broke: %v", err)
			}
		default:
		}
		if !sleep(ctx, jitter(pause)) {
			break
		}
		pause = min(pause*2, 60*time.Second)
	}
	return nil
}

func jitter(d time.Duration) time.Duration {
	return d + time.Duration(rand.Int64N(int64(d)/5+1))
}

func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func (g *Gateway) setErr(err error) {
	g.mu.Lock()
	g.lastErr = err.Error()
	g.mu.Unlock()
}

// quicRetry is how long the gateway stays on the WebSocket after QUIC
// failed before it tries QUIC again.
const quicRetry = 10 * time.Minute

// dial opens the tunnel: QUIC on the server's UDP port, else the
// WebSocket on the console's address.
func (g *Gateway) dial(ctx context.Context, quicFailed *time.Time) (sbc.Link, error) {
	u := g.server()
	g.mu.Lock()
	port := g.state.TunnelPort
	g.mu.Unlock()
	if port > 0 && (quicFailed.IsZero() || time.Since(*quicFailed) > quicRetry) {
		l, err := g.dialQUIC(ctx, u, port)
		if err == nil {
			return l, nil
		}
		*quicFailed = time.Now()
		g.log().Infof("QUIC to %s:%d did not answer (%v); the tunnel takes the WebSocket", u.Hostname(), port, err)
	}
	dctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	return sbc.DialWebSocket(dctx, u.String(), httpClient(u, g.Roots, g.pins))
}

func (g *Gateway) dialQUIC(ctx context.Context, u *url.URL, port int) (sbc.Link, error) {
	to := g.QUICTimeout
	if to <= 0 {
		to = 5 * time.Second
	}
	qctx, cancel := context.WithTimeout(ctx, to)
	defer cancel()
	return sbc.DialQUIC(qctx, net.JoinHostPort(u.Hostname(), strconv.Itoa(port)), sbc.ClientTLS(u.Hostname(), g.Roots, g.pins))
}

// session runs one link: hello, welcome, then frames until it ends.
func (g *Gateway) session(ctx context.Context, l sbc.Link) error {
	defer l.Close("")
	g.mu.Lock()
	secret := g.state.Secret
	g.mu.Unlock()
	host, _ := os.Hostname()
	hello, _ := json.Marshal(sbc.Hello{Secret: secret, Version: g.Version, Host: host, Arch: runtime.GOARCH, LANAddress: g.LAN.String()})
	if err := l.WriteFrame(sbc.Frame{Type: sbc.FrameHello, Body: hello}); err != nil {
		return err
	}
	first, err := readWithin(l, 15*time.Second)
	if err != nil {
		return fmt.Errorf("no welcome: %w", err)
	}
	if first.Type != sbc.FrameWelcome {
		return errors.New("no welcome: the server refused the gateway's secret; pair it again")
	}
	if err := g.welcome(ctx, first.Body); err != nil {
		return err
	}
	g.mu.Lock()
	g.link, g.since, g.lastErr = l, time.Now(), ""
	g.mu.Unlock()
	g.log().Infof("the tunnel is up over %s", l.Transport())
	defer func() {
		g.mu.Lock()
		if g.link == l {
			g.link = nil
		}
		g.mu.Unlock()
	}()
	sctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		<-sctx.Done()
		l.Close("")
	}()
	go g.mediaLoop(sctx, l)
	go g.keepalive(sctx, l)
	if l.Transport() == "websocket" {
		go g.probeQUIC(sctx, l)
	}
	for {
		f, err := l.ReadFrame()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		switch f.Type {
		case sbc.FrameSIP:
			flow, msg, err := sbc.ParseSIPFrame(f.Body)
			if err == nil {
				g.lan.toPhone(flow, msg)
			}
		case sbc.FrameConfig:
			if err := g.welcome(ctx, f.Body); err != nil {
				g.log().Errorf("new settings: %v", err)
			}
		case sbc.FramePong:
			if len(f.Body) == 8 {
				sent := int64(binary.BigEndian.Uint64(f.Body))
				g.rtt.Store(time.Since(time.Unix(0, sent)).Milliseconds())
			}
		case sbc.FrameRefused:
			var r sbc.Refusal
			if json.Unmarshal(f.Body, &r) == nil {
				g.log().Errorf("the server refused a request of %s (user %q): %s", r.Flow, r.User, r.Reason)
			}
		case sbc.FramePing:
			_ = l.WriteFrame(sbc.Frame{Type: sbc.FramePong, Body: f.Body})
		}
	}
}

func readWithin(l sbc.Link, d time.Duration) (sbc.Frame, error) {
	type res struct {
		f   sbc.Frame
		err error
	}
	ch := make(chan res, 1)
	go func() {
		f, err := l.ReadFrame()
		ch <- res{f, err}
	}()
	select {
	case r := <-ch:
		return r.f, r.err
	case <-time.After(d):
		l.Close("")
		return sbc.Frame{}, errors.New("timed out")
	}
}

// welcome takes the site's settings and the server's pins, and saves them.
func (g *Gateway) welcome(ctx context.Context, body []byte) error {
	var w sbc.Welcome
	if err := json.Unmarshal(body, &w); err != nil {
		return err
	}
	settings := w.Settings.WithDefaults()
	if err := settings.Validate(); err != nil {
		return fmt.Errorf("the server sent a bad setting: %v", err)
	}
	g.mu.Lock()
	g.state.SiteName = w.SiteName
	g.state.Settings = w.Settings
	for _, p := range w.Pins {
		if n, ok := sbc.NormalizePin(p); ok && !slices.Contains(g.state.Pins, n) {
			g.state.Pins = append(g.state.Pins, n)
		}
	}
	// Keep the newest pins only, so an old key does not stay trusted
	// forever.
	if len(g.state.Pins) > 4 {
		g.state.Pins = g.state.Pins[len(g.state.Pins)-4:]
	}
	s := g.state
	g.mu.Unlock()
	if err := SaveState(g.Dir, s); err != nil {
		g.log().Errorf("save the state: %v", err)
	}
	g.log().SetLevel(settings.LogLevel)
	return g.lan.apply(ctx, settings)
}

func (g *Gateway) mediaLoop(ctx context.Context, l sbc.Link) {
	for {
		d, err := l.ReadMedia(ctx)
		if err != nil {
			return
		}
		g.lan.deliverMedia(d)
	}
}

// keepalive pings every 15 seconds and sends the counters every 30.
func (g *Gateway) keepalive(ctx context.Context, l sbc.Link) {
	ping := time.NewTicker(15 * time.Second)
	defer ping.Stop()
	n := 0
	g.sendStats(l)
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ping.C:
			b := make([]byte, 8)
			binary.BigEndian.PutUint64(b, uint64(now.UnixNano()))
			if l.WriteFrame(sbc.Frame{Type: sbc.FramePing, Body: b}) != nil {
				return
			}
			n++
			if n%2 == 0 {
				g.sendStats(l)
			}
		}
	}
}

func (g *Gateway) sendStats(l sbc.Link) {
	b, _ := json.Marshal(g.Stats())
	_ = l.WriteFrame(sbc.Frame{Type: sbc.FrameStats, Body: b})
}

// Stats are the gateway's counters.
func (g *Gateway) Stats() sbc.Stats {
	st := sbc.Stats{RTTMs: g.rtt.Load()}
	if g.lan != nil {
		st.Phones = g.lan.phones()
		m := g.lan.mediaNow()
		if m != nil {
			st.MediaSessions = m.Sessions()
			st.PacketsIn, st.PacketsOut = m.PacketsIn.Load(), m.PacketsOut.Load()
			st.BytesIn, st.BytesOut = m.BytesIn.Load(), m.BytesOut.Load()
		}
	}
	return st
}

// probeQUIC tries QUIC every quicRetry while the link is a WebSocket and
// hands a working QUIC link over when no call is up.
func (g *Gateway) probeQUIC(ctx context.Context, ws sbc.Link) {
	g.mu.Lock()
	port := g.state.TunnelPort
	g.mu.Unlock()
	if port == 0 {
		return
	}
	t := time.NewTicker(quicRetry)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if m := g.lan.mediaNow(); m != nil && m.Busy() {
			continue
		}
		l, err := g.dialQUIC(ctx, g.server(), port)
		if err != nil {
			continue
		}
		select {
		case g.upgrade <- l:
			g.log().Infof("QUIC answers again; the tunnel moves off the WebSocket")
			ws.Close("moving to QUIC")
		default:
			l.Close("")
		}
		return
	}
}

// report sends the phones plug and play found to the server.
func (g *Gateway) report(ctx context.Context) {
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	var last time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		l := g.current()
		if l == nil || g.lan.pnp == nil {
			continue
		}
		newest := last
		for _, p := range g.lan.pnp.Seen() {
			if !p.At.After(last) {
				continue
			}
			b, _ := json.Marshal(sbc.Discovered{MAC: p.MAC, Vendor: p.Vendor, Model: p.Model, Firmware: p.Firmware, LANAddress: p.Address})
			if l.WriteFrame(sbc.Frame{Type: sbc.FrameDiscovered, Body: b}) != nil {
				break
			}
			if p.At.After(newest) {
				newest = p.At
			}
		}
		last = newest
	}
}

// Status is what neopbx-sbc status and /status answer.
type Status struct {
	Site           string    `json:"site"`
	Server         string    `json:"server"`
	Connected      bool      `json:"connected"`
	Transport      string    `json:"transport"`
	ConnectedSince string    `json:"connected_since"`
	LANAddress     string    `json:"lan_address"`
	Reconnects     uint64    `json:"reconnects"`
	LastError      string    `json:"last_error"`
	Stats          sbc.Stats `json:"stats"`
}

// Status is the gateway's state.
func (g *Gateway) Status() Status {
	g.mu.Lock()
	s := Status{Site: g.state.SiteName, Server: g.state.Server, Connected: g.link != nil, LastError: g.lastErr,
		LANAddress: g.LAN.String(), Reconnects: g.reconnects.Load()}
	if g.link != nil {
		s.Transport = g.link.Transport()
		s.ConnectedSince = g.since.UTC().Format("2006-01-02T15:04:05.000Z")
	}
	g.mu.Unlock()
	s.Stats = g.Stats()
	return s
}

// StatusHandler answers /status (JSON) and /metrics (Prometheus text).
func (g *Gateway) StatusHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /status", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(g.Status())
	})
	mux.HandleFunc("GET /metrics", func(w http.ResponseWriter, r *http.Request) {
		s := g.Status()
		up := 0
		if s.Connected {
			up = 1
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		fmt.Fprintf(w, "# HELP neopbx_sbc_tunnel_up Whether the tunnel to the server is up.\n# TYPE neopbx_sbc_tunnel_up gauge\nneopbx_sbc_tunnel_up %d\n", up)
		fmt.Fprintf(w, "# HELP neopbx_sbc_tunnel_reconnects_total Tunnels that ended since the start.\n# TYPE neopbx_sbc_tunnel_reconnects_total counter\nneopbx_sbc_tunnel_reconnects_total %d\n", s.Reconnects)
		fmt.Fprintf(w, "# HELP neopbx_sbc_rtt_seconds Round trip to the server.\n# TYPE neopbx_sbc_rtt_seconds gauge\nneopbx_sbc_rtt_seconds %g\n", float64(s.Stats.RTTMs)/1000)
		fmt.Fprintf(w, "# HELP neopbx_sbc_phones Phones the server took a request from or sent one in the last 10 minutes.\n# TYPE neopbx_sbc_phones gauge\nneopbx_sbc_phones %d\n", s.Stats.Phones)
		fmt.Fprintf(w, "# HELP neopbx_sbc_media_sessions Media sessions being relayed.\n# TYPE neopbx_sbc_media_sessions gauge\nneopbx_sbc_media_sessions %d\n", s.Stats.MediaSessions)
		fmt.Fprintf(w, "# HELP neopbx_sbc_packets_total Media packets relayed.\n# TYPE neopbx_sbc_packets_total counter\nneopbx_sbc_packets_total{direction=\"to_server\"} %d\nneopbx_sbc_packets_total{direction=\"to_phones\"} %d\n", s.Stats.PacketsOut, s.Stats.PacketsIn)
		fmt.Fprintf(w, "# HELP neopbx_sbc_bytes_total Media bytes relayed.\n# TYPE neopbx_sbc_bytes_total counter\nneopbx_sbc_bytes_total{direction=\"to_server\"} %d\nneopbx_sbc_bytes_total{direction=\"to_phones\"} %d\n", s.Stats.BytesOut, s.Stats.BytesIn)
	})
	return mux
}

// lanAddressToward is the address this machine uses toward the server,
// which is its LAN address in an office whose router does NAT.
func lanAddressToward(u *url.URL) netip.Addr {
	host := "192.0.2.1"
	if u != nil && u.Hostname() != "" {
		host = u.Hostname()
	}
	c, err := net.Dial("udp", net.JoinHostPort(host, "443"))
	if err != nil {
		return netip.IPv4Unspecified()
	}
	defer c.Close()
	a, _ := netip.ParseAddrPort(c.LocalAddr().String())
	return a.Addr().Unmap()
}
