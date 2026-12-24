package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/certs"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/metrics"
)

// newCerts makes the certificate manager (package certs) and loads the
// certificate: the chosen source's, else a self-signed one it makes. The
// background work starts with Start once the link to Asterisk exists, so
// a new certificate reaches Asterisk.
func newCerts(ctx context.Context, cfg *config.Config, db *store.DB, mc *metrics.Collector) (*certs.Manager, error) {
	client, err := acmeHTTPClient(cfg.ACMECAFile)
	if err != nil {
		return nil, err
	}
	asteriskDir := ""
	if cfg.Asterisk && !cfg.AsteriskSimulated {
		// A simulated Asterisk reads no certificate.
		asteriskDir = cfg.AsteriskConfigDir
	}
	m, err := certs.NewManager(certs.Options{
		DataDir: cfg.DataDir,
		Load: func(ctx context.Context) (certs.Settings, error) {
			saved, err := db.AllConfig(ctx)
			if err != nil {
				return certs.Settings{}, err
			}
			c, err := config.Load(os.Getenv, saved)
			if err != nil {
				return certs.Settings{}, err
			}
			return c.CertSettings(), nil
		},
		AsteriskConfigDir: asteriskDir,
		Audit: func(ctx context.Context, action string, details map[string]any) {
			err := auditlog.Write(ctx, db, auditlog.Actor{Via: auditlog.ViaSystem}, auditlog.Entry{Action: action, TargetType: "certificate", Details: details})
			if err != nil {
				log.Printf("WARN: certificates: %v", err)
			}
		},
		// The provisioning routes know the phones (SetPhones)
		WaitForPhones:     true,
		Metrics:           mc.TLS(),
		HTTPClient:        client,
		HTTPChallenges:    cfg.HTTPS && cfg.HTTPPort > 0,
		TLSALPNChallenges: cfg.HTTPS,
		UserAgent:         "NeoPBX/" + version(),
	})
	if err != nil {
		return nil, err
	}
	if err := m.Load(ctx); err != nil {
		return nil, err
	}
	b, src := m.Active()
	log.Printf("Certificates: the %s certificate for %v, valid until %s, kept in %s", src, b.Info.Names,
		b.Info.NotAfter.UTC().Format("2006-01-02T15:04:05.000Z"), m.Store().Path())
	return m, nil
}

// acmeHTTPClient talks to the ACME directory: the system's authorities,
// plus the ones in NEOPBX_ACME_CA_FILE.
func acmeHTTPClient(caFile string) (*http.Client, error) {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if caFile != "" {
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		pem, err := os.ReadFile(caFile)
		if err != nil {
			return nil, fmt.Errorf("NEOPBX_ACME_CA_FILE: %w", err)
		}
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("NEOPBX_ACME_CA_FILE: %s holds no certificate", caFile)
		}
		tr.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	}
	return &http.Client{Transport: tr, Timeout: 30 * time.Second}, nil
}

// webListeners are the HTTPS listener and the HTTP listener for ACME and
// the redirect, both nil with NEOPBX_HTTPS off.
type webListeners struct {
	https, http *http.Server
	served      chan error
}

// startWeb opens the HTTPS listener with the manager's certificate and,
// unless NEOPBX_HTTP_PORT is 0, the HTTP listener that answers ACME's
// challenges and sends the rest to HTTPS. A port that cannot be opened
// ends the start, as NEOPBX_PORT does.
func startWeb(cfg *config.Config, m *certs.Manager, handler http.Handler) (*webListeners, error) {
	w := &webListeners{served: make(chan error, 2)}
	if !cfg.HTTPS {
		return w, nil
	}
	addr := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.HTTPSPort))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("listen on %s (NEOPBX_HOST, NEOPBX_HTTPS_PORT): %w", addr, err)
	}
	w.https = &http.Server{
		Handler:           handler,
		TLSConfig:         certs.ServerTLSConfig(m),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		ErrorLog:          log.New(tlsLogWriter{}, "", 0),
	}
	go func() { w.served <- w.https.ServeTLS(ln, "", "") }()
	log.Printf("HTTPS on https://%s", ln.Addr())
	if cfg.HTTPPort == 0 {
		return w, nil
	}
	addr = net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.HTTPPort))
	hl, err := net.Listen("tcp", addr)
	if err != nil {
		w.https.Close()
		return nil, fmt.Errorf("listen on %s (NEOPBX_HOST, NEOPBX_HTTP_PORT): %w", addr, err)
	}
	w.http = &http.Server{
		Handler:           m.ChallengeHandler(certs.RedirectHandler(cfg.HTTPSPort)),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       time.Minute,
		ErrorLog:          log.New(logWriter{}, "", 0),
	}
	go func() { w.served <- w.http.Serve(hl) }()
	log.Printf("HTTP on http://%s for ACME and the redirect to HTTPS", hl.Addr())
	return w, nil
}

// shutdown stops both listeners, letting open requests end.
func (w *webListeners) shutdown(ctx context.Context) {
	for _, s := range []*http.Server{w.https, w.http} {
		if s == nil {
			continue
		}
		if err := s.Shutdown(ctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("WARN: requests still running at the stop: %v", err)
		}
	}
}

// tlsLogWriter drops failed handshakes (scanners, old clients refused by
// the TLS 1.2 floor) and passes the rest on as warnings.
type tlsLogWriter struct{}

func (tlsLogWriter) Write(p []byte) (int, error) {
	if strings.Contains(string(p), "TLS handshake error") {
		return len(p), nil
	}
	return logWriter{}.Write(p)
}
