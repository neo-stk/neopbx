package main

import (
	"context"
	"log"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"sync"

	"github.com/neodeskapp/neopbx/neopbx-server/certs"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	siteroutes "github.com/neodeskapp/neopbx/neopbx-server/console/routes/sites"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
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
func newSites(cfg *config.Config, db *store.DB, m *certs.Manager) *siteParts {
	p := &siteParts{https: newConnListener(), http: newConnListener()}
	asterisk := netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(cfg.SIPPort))
	p.svc = sites.New(sites.Options{
		DB: db, Asterisk: asterisk,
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
