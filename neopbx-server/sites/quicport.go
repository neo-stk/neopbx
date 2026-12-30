package sites

import (
	"context"
	"crypto/tls"
	"errors"
	"log"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// lookEvery is how often the server looks whether the tunnel's UDP port is as it should
// be: open while there is a site.
const lookEvery = 10 * time.Second

// answerIn is how long the database has to say whether there is a site.
const answerIn = 5 * time.Second

// Why the port is not open although there is a site.
const (
	PortTaken   = "taken"   // another program has it
	PortRefused = "refused" // the system does not let the server have it
)

// PortProblem is why the tunnel's UDP port is not open. Gateways use the WebSocket then.
type PortProblem struct {
	Port int    `json:"port"`
	Code string `json:"code"`
	// By is the program that has the port, or the user it runs as, "" when the system
	// does not say.
	By string `json:"by"`
}

// quicPort keeps the tunnel's UDP port open while there is a site, paired or not, so
// also while a setup code waits for its gateway. Without one the port is left to others,
// such as a reverse proxy with HTTP/3.
type quicPort struct {
	addr string
	port int
	open func() (net.Addr, func(), error)
	any  func(ctx context.Context) (bool, error)
	by   func(port int) string

	mu    sync.Mutex
	close func() // nil while it is closed
	// seen: the sites could be counted once; none: the last look found no site.
	seen, none bool

	problem atomic.Pointer[PortProblem]
}

// KeepQUIC keeps the UDP port of the gateways' tunnel open on addr while there is a site,
// until ctx ends. The first look is over when it returns: a server that has sites opens
// the port as it starts.
func (s *Service) KeepQUIC(ctx context.Context, addr string, port int, tlsConf *tls.Config) {
	p := &quicPort{addr: addr, port: port, by: portHolder,
		open: func() (net.Addr, func(), error) { return s.listenQUIC(ctx, addr, tlsConf) },
		any: func(ctx context.Context) (is bool, err error) {
			ctx, cancel := context.WithTimeout(ctx, answerIn)
			defer cancel()
			err = s.o.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM sites)`).Scan(&is)
			return is, err
		}}
	// A gateway that pairs learns the port also while it is taken: it looks for the
	// tunnel there from time to time, and finds it once the port is free
	s.SetTunnelPort(port)
	s.mu.Lock()
	s.port = p
	s.mu.Unlock()
	p.look(ctx, true)
	go func() {
		t := time.NewTicker(lookEvery)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				p.look(ctx, true)
			}
		}
	}()
}

// SiteMade opens the tunnel's port for the first site at once.
func (s *Service) SiteMade(ctx context.Context) {
	if p := s.keeper(); p != nil {
		p.look(context.WithoutCancel(ctx), false)
	}
}

// PortProblem is why the tunnel's port is not open, nil when it is or need not be.
func (s *Service) PortProblem() *PortProblem {
	if p := s.keeper(); p != nil {
		return p.problem.Load()
	}
	return nil
}

func (s *Service) keeper() *quicPort {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.port
}

// look opens the port when there is a site, and closes it with mayClose when two looks
// in a row found none: the gateway of the last one hears first that it is gone. A
// database that does not answer changes nothing, and at the start it opens the port:
// a site's emergency calls come through it.
func (p *quicPort) look(ctx context.Context, mayClose bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	is, err := p.any(ctx)
	switch {
	case ctx.Err() != nil:
		return
	case err != nil && p.seen:
		return
	case err != nil:
		log.Printf("WARN: sites: look whether there is a remote site, whose port opens anyway: %v", err)
		is = true
	default:
		p.seen = true
	}
	if !is {
		last := p.none
		p.none = true
		p.problem.Store(nil)
		if p.close != nil && last && mayClose {
			p.close()
			p.close = nil
			log.Printf("No remote site is left: UDP %s is closed", p.addr)
		}
		return
	}
	p.none = false
	if p.close != nil {
		return
	}
	at, stop, err := p.open()
	if err == nil {
		p.close = stop
		p.problem.Store(nil)
		log.Printf("Remote site gateways on udp://%s (QUIC)", at)
		return
	}
	now := PortProblem{Port: p.port, Code: PortRefused}
	if errors.Is(err, syscall.EADDRINUSE) {
		now.Code, now.By = PortTaken, p.by(p.port)
	}
	if was := p.problem.Load(); was == nil || *was != now {
		by := ""
		if now.By != "" {
			by = ", it belongs to " + strconv.Quote(now.By)
		}
		log.Printf("WARN: the remote sites' tunnel cannot listen on UDP %s (NEOPBX_SITES_TUNNEL_PORT): %v%s; gateways use the WebSocket, and the server tries again", p.addr, err, by)
	}
	p.problem.Store(&now)
}
