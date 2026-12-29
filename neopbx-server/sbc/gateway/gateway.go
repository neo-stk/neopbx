package gateway

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"log"
	"math/rand/v2"
	"net"
	"net/http"
	"net/netip"
	"net/url"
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
	// QUICTimeout is how long a QUIC attempt may take; 0 is 5 seconds.
	QUICTimeout time.Duration
	// Backoff is the time between two tries, and the first pause once they
	// come in rounds; 0 is a second.
	Backoff time.Duration
	// ForgetAfter is how long the server must have said that it does not know the
	// gateway until that forgets the site's emergency line; 0 is 10 minutes.
	ForgetAfter time.Duration
	// NoPnP keeps SIP plug and play off whatever the settings say
	// (tests, which cannot join a multicast group).
	NoPnP bool

	mu    sync.Mutex
	state State
	// sure is a LAN that was given, or found on the way to the server; any
	// other is looked for again (findLAN).
	sure bool
	// unknown is since when the server says that it does not know the gateway
	unknown time.Time
	link    sbc.Link
	out     *outbox // writes into link
	gone    bool    // nothing came over link for goneAfter
	away    bool    // nothing came over link for ownAfter
	byWS    bool    // the last tunnel was a WebSocket
	// holdUntil is how long after its end calls wait for the next tunnel;
	// goodbye is whether the server said that it stops
	holdUntil time.Time
	goodbye   bool
	reached   atomic.Bool // a search has a connection to the server
	// probe and look replace a session's searches (tests)
	probe, look func(context.Context) (tunnel, bool)
	since       time.Time
	lastErr     string
	rtt         atomic.Int64
	reconnects  atomic.Uint64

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
	g.mu.Lock()
	settings := g.state.Settings.WithDefaults()
	g.mu.Unlock()
	g.mu.Lock()
	g.sure = g.LAN.IsValid()
	g.mu.Unlock()
	g.findLAN(ctx)
	g.log().SetLevel(settings.LogLevel)
	g.mu.Lock()
	g.lan = newLANSide(g)
	g.mu.Unlock()
	if err := g.lan.apply(ctx, settings); err != nil {
		return err
	}
	defer g.lan.close()
	g.lan.own.load()
	g.mu.Lock()
	line := g.state.Line
	g.mu.Unlock()
	g.lan.own.apply(ctx, line)
	go g.report(ctx)
	go g.lan.tidy(ctx)
	g.keepUp(ctx)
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

func (g *Gateway) dialQUIC(ctx context.Context, u *url.URL, port int) (sbc.Link, error) {
	qctx, cancel := context.WithTimeout(ctx, g.quicTimeout())
	defer cancel()
	return sbc.DialQUIC(qctx, net.JoinHostPort(u.Hostname(), strconv.Itoa(port)), sbc.ClientTLS(u.Hostname(), g.Roots, g.pins))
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
	if !w.KeepLine {
		g.state.Line = w.Line
	}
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
	if err := g.lan.apply(ctx, settings); err != nil {
		return err
	}
	g.lan.own.apply(ctx, s.Line)
	return nil
}

// forgetAfter is ForgetAfter unless it is set. A server that was restored from an
// older backup, or a standby that is behind, does not know the gateway either, for a
// while, and the site may need its line just then.
const forgetAfter = 10 * time.Minute

// notKnown drops the site's own line with its password once the server has said for
// long enough that it does not know this gateway, without a welcome in between.
func (g *Gateway) notKnown(ctx context.Context) {
	after := g.ForgetAfter
	if after == 0 {
		after = forgetAfter
	}
	g.mu.Lock()
	if g.unknown.IsZero() {
		g.unknown = time.Now()
	}
	if time.Since(g.unknown) < after {
		g.mu.Unlock()
		return
	}
	had := g.state.Line != nil
	g.state.Line = nil
	s := g.state
	g.mu.Unlock()
	if !had {
		return
	}
	g.log().Errorf("the server does not know this gateway any more; it forgets the site's emergency line")
	if err := SaveState(g.Dir, s); err != nil {
		g.log().Errorf("save the state: %v", err)
	}
	g.lan.own.apply(ctx, nil)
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

// Stats are the gateway's counters.
func (g *Gateway) Stats() sbc.Stats {
	st := sbc.Stats{RTTMs: g.rtt.Load()}
	g.mu.Lock()
	lan := g.lan // nil while the gateway starts
	g.mu.Unlock()
	if lan != nil {
		st.Phones = lan.phones()
		m := lan.mediaNow()
		if m != nil {
			st.MediaSessions = m.Sessions()
			st.PacketsIn, st.PacketsOut = m.PacketsIn.Load(), m.PacketsOut.Load()
			st.BytesIn, st.BytesOut = m.BytesIn.Load(), m.BytesOut.Load()
		}
	}
	return st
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
		pnp := g.lan.pnpNow()
		if g.current() == nil || pnp == nil {
			continue
		}
		newest := last
		for _, p := range pnp.Seen() {
			if !p.At.After(last) {
				continue
			}
			b, _ := json.Marshal(sbc.Discovered{MAC: p.MAC, Vendor: p.Vendor, Model: p.Model, Firmware: p.Firmware, LANAddress: p.Address})
			if !g.send(sbc.Frame{Type: sbc.FrameDiscovered, Body: b}) {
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

// nameLimit is how long a start waits for the server's name: without the internet
// nobody resolves it, and the phones wait.
const nameLimit = 2 * time.Second

// lanAddressToward is the address this machine uses toward the server, which is its
// LAN address in an office whose router does NAT. While the server's name does not
// resolve it is the one toward the internet, and sure is false.
func lanAddressToward(ctx context.Context, u *url.URL, route func(context.Context, string) (netip.Addr, error)) (a netip.Addr, sure bool) {
	if u != nil && u.Hostname() != "" {
		// A time of its own: a name server that answers nothing uses it up
		named, cancel := context.WithTimeout(ctx, nameLimit)
		defer cancel()
		if a, err := route(named, net.JoinHostPort(u.Hostname(), "443")); err == nil {
			return a, true
		}
	}
	if a, err := route(ctx, "192.0.2.1:443"); err == nil {
		return a, false
	}
	return netip.IPv4Unspecified(), false
}

// routeTo is this machine's address toward another one. Nothing is sent.
func routeTo(ctx context.Context, addr string) (netip.Addr, error) {
	c, err := (&net.Dialer{}).DialContext(ctx, "udp", addr)
	if err != nil {
		return netip.Addr{}, err
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).AddrPort().Addr().Unmap().WithZone(""), nil
}

// lanAddress is the address phones reach the gateway at.
func (g *Gateway) lanAddress() netip.Addr {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.LAN
}

// findLAN looks for that address, unless it is known for sure: a gateway that started
// without a network or a name server finds it once it reaches the server.
func (g *Gateway) findLAN(ctx context.Context) {
	g.mu.Lock()
	sure, old := g.sure, g.LAN
	g.mu.Unlock()
	if sure {
		return
	}
	a, sure := lanAddressToward(ctx, g.server(), routeTo)
	if a.IsUnspecified() && old.IsValid() {
		return
	}
	g.mu.Lock()
	g.LAN, g.sure = a, sure
	g.mu.Unlock()
	if g.lan != nil && a != old {
		g.log().Infof("phones reach the gateway at %s", a)
		if m := g.lan.mediaNow(); m != nil {
			m.SetAdvertise(a)
		}
	}
}

// toward is the gateway's address on the way to a device of the site, such as the
// phone of a call it carries itself.
func (g *Gateway) toward(a netip.Addr) netip.Addr {
	if g.Bind.IsValid() {
		return g.Bind
	}
	if own, err := routeTo(context.Background(), netip.AddrPortFrom(a, 9).String()); err == nil {
		return own
	}
	return g.lanAddress()
}
