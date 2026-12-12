package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"strconv"

	"github.com/neodeskapp/neopbx/neopbx-server/certs"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/provisioning"
)

// phoneListeners are the listeners for desk phones only: HTTPS on
// NEOPBX_PROVISIONING_PORT, which asks for the phones' device
// certificates, and plain HTTP on NEOPBX_PROVISIONING_HTTP_PORT. Each is
// nil when its port is 0.
type phoneListeners struct {
	https, http *http.Server
	served      chan error
}

// startPhones opens the phones' listeners in front of the console's
// handler. The HTTPS one uses the server's certificate from the manager
// (certs.ServerTLSConfig) and asks every client for a certificate, which
// the provisioning handler checks against the phone's vendor
// (docs/provisioning.md). A handshake that fails goes into the fetch log
// through svc. A port that cannot be opened ends the start.
func startPhones(cfg *config.Config, m *certs.Manager, handler http.Handler, svc *provisioning.Service) (*phoneListeners, error) {
	p := &phoneListeners{served: make(chan error, 2)}
	if cfg.ProvisioningPort > 0 {
		addr := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.ProvisioningPort))
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			return nil, fmt.Errorf("listen on %s (NEOPBX_HOST, NEOPBX_PROVISIONING_PORT): %w", addr, err)
		}
		p.https = provisioning.PhoneServer(handler, certs.ServerTLSConfig(m), svc)
		p.https.ErrorLog = log.New(tlsLogWriter{}, "", 0)
		go func() { p.served <- p.https.ServeTLS(ln, "", "") }()
		log.Printf("Desk phones on https://%s", ln.Addr())
	}
	if cfg.ProvisioningHTTPPort > 0 {
		addr := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.ProvisioningHTTPPort))
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			if p.https != nil {
				p.https.Close()
			}
			return nil, fmt.Errorf("listen on %s (NEOPBX_HOST, NEOPBX_PROVISIONING_HTTP_PORT): %w", addr, err)
		}
		p.http = provisioning.PhoneServer(handler, nil, nil)
		p.http.ErrorLog = log.New(logWriter{}, "", 0)
		go func() { p.served <- p.http.Serve(ln) }()
		log.Printf("Desk phones on http://%s, for files without secrets", ln.Addr())
	}
	return p, nil
}

// shutdown stops both listeners, letting open requests end.
func (p *phoneListeners) shutdown(ctx context.Context) {
	if p == nil {
		return
	}
	for _, s := range []*http.Server{p.https, p.http} {
		if s == nil {
			continue
		}
		if err := s.Shutdown(ctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("WARN: phone requests still running at the stop: %v", err)
		}
	}
}
