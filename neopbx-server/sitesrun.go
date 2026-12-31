package main

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/certs"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	siteroutes "github.com/neodeskapp/neopbx/neopbx-server/console/routes/sites"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/onsite"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/provisioning"
	"github.com/neodeskapp/neopbx/neopbx-server/sbc"
	"github.com/neodeskapp/neopbx/neopbx-server/sites"
)

// siteParts is the server's end of the remote site gateways
// (docs/sbc.md): the relay toward Asterisk, the phones' listeners for the
// provisioning connections that come through a gateway, and the QUIC
// tunnel.
type siteParts struct {
	svc        *sites.Service
	https      *connListener
	http       *connListener
	handlerSet sync.Once
}

// newSites makes the service. The phones' listeners serve the console's
// handler, which exists only later: setHandler starts them.
//
// secret is the server's, "" on a standby server, which has the same one and
// answers for no tunnel of the server that runs.
//
// ports is the row of the phones' ports, and link asks Asterisk about the devices and
// their calls. secrets opens the passwords of the sites' own emergency
// lines, and tell hears of the calls over them.
func newSites(cfg *config.Config, db *store.DB, m *certs.Manager, secret, ports string, link *pbx.Service,
	secrets sites.Secrets, tell func(onsite.Notice)) *siteParts {
	p := &siteParts{https: newConnListener(), http: newConnListener()}
	asterisk := netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(cfg.SIPPort))
	var resetKey []byte
	if secret != "" {
		resetKey = []byte("sites tunnel reset key\x00" + secret)
	}
	p.svc = sites.New(sites.Options{
		DB: db, Asterisk: asterisk, ResetKey: resetKey, Ports: ports, Check: link.CheckDevices, Calls: siteCalls(link), HangUp: link.HangUpDeviceCall,
		Secrets: secrets, LineCalled: siteLineCalled(db, tell),
		Pins: func() []string {
			if m == nil {
				return []string{}
			}
			b, _ := m.Active()
			if b == nil {
				return []string{}
			}
			return siteroutes.PinsOfPEM(b.CertPEM)
		},
		Provisioning: func(kind byte, c net.Conn) {
			if kind == sbc.KindProvHTTPS {
				p.https.put(c)
			} else {
				p.http.put(c)
			}
		},
	})
	return p
}

// siteCalls lists the calls of devices for the sites' relay.
func siteCalls(link *pbx.Service) func(context.Context, func(string) bool) ([]sites.LiveCall, error) {
	return func(ctx context.Context, of func(string) bool) ([]sites.LiveCall, error) {
		calls, err := link.DeviceCalls(ctx, of)
		if errors.Is(err, pbx.ErrNotConnected) {
			err = sites.ErrNotYet
		}
		out := make([]sites.LiveCall, 0, len(calls))
		for _, c := range calls {
			out = append(out, sites.LiveCall{Device: c.Device, CallID: c.CallID, FromPhone: c.Inbound, Up: c.Up, Dialled: c.Dialled,
				Audio: sites.LivePorts{Here: c.Audio[0], There: c.Audio[1]}, Video: sites.LivePorts{Here: c.Video[0], There: c.Video[1]}})
		}
		return out, err
	}
}

// setHandler starts the phones' listeners of the gateways' provisioning
// connections, in front of the console's handler, with the same rules as
// the phones' own ports (provisioning.PhoneServer).
func (p *siteParts) setHandler(m *certs.Manager, handler http.Handler, svc *provisioning.Service) {
	p.handlerSet.Do(func() {
		if m != nil {
			srv := provisioning.PhoneServer(handler, certs.ServerTLSConfig(m), svc)
			srv.ErrorLog = log.New(tlsLogWriter{}, "", 0)
			go func() { _ = srv.ServeTLS(p.https, "", "") }()
		}
		plain := provisioning.PhoneServer(handler, nil, nil)
		plain.ErrorLog = log.New(logWriter{}, "", 0)
		go func() { _ = plain.Serve(p.http) }()
	})
}

// listenQUIC opens the gateways' QUIC tunnel on NEOPBX_SITES_TUNNEL_PORT.
// A port that cannot be opened is logged: gateways still reach the
// server over the WebSocket.
func (p *siteParts) listenQUIC(ctx context.Context, cfg *config.Config, m *certs.Manager) {
	if cfg.SitesTunnelPort == 0 || m == nil {
		return
	}
	addr := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.SitesTunnelPort))
	at, err := p.svc.ListenQUIC(ctx, addr, certs.ServerTLSConfig(m))
	if err != nil {
		log.Printf("WARN: the remote sites' tunnel cannot listen on UDP %s (NEOPBX_SITES_TUNNEL_PORT): %v; gateways use the WebSocket", addr, err)
		return
	}
	p.svc.SetTunnelPort(cfg.SitesTunnelPort)
	log.Printf("Remote site gateways on udp://%s (QUIC)", at)
}

// goodbyeAfter is how long a stop may take before the gateways hear of it. The
// server's end of their tunnels works until the server is gone, and Asterisk
// takes a site's emergency calls without the server too, so the goodbye comes
// last; but it has to come before whoever stops the server ends it, which
// systemd, Compose and the Helm chart do after 30 seconds.
const goodbyeAfter = 25 * time.Second

// stopping returns the function that says goodbye to the gateways; it runs by
// itself after goodbyeAfter.
func (p *siteParts) stopping() (goodbye func()) {
	goodbye = sync.OnceFunc(p.svc.Stop)
	time.AfterFunc(goodbyeAfter, goodbye)
	return goodbye
}

func (p *siteParts) close() {
	p.https.Close()
	p.http.Close()
}

// connListener is a net.Listener fed with connections by hand.
type connListener struct {
	ch   chan net.Conn
	done chan struct{}
	once sync.Once
}

func newConnListener() *connListener {
	return &connListener{ch: make(chan net.Conn), done: make(chan struct{})}
}

func (l *connListener) put(c net.Conn) {
	select {
	case l.ch <- c:
	case <-l.done:
		c.Close()
	}
}

func (l *connListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.ch:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}

func (l *connListener) Close() error {
	l.once.Do(func() { close(l.done) })
	return nil
}

func (l *connListener) Addr() net.Addr { return &net.TCPAddr{IP: net.IPv6loopback} }
