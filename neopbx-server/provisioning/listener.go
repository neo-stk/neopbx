package provisioning

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"
)

// directKey marks a request that came in on a listener for desk phones.
type directKey struct{}

// PhoneOnly lets the phone-facing paths through to next and answers
// everything else 404, for the listeners that serve desk phones only:
// nothing of the console or the API is reachable there. Phones reach
// these listeners directly, so RequestOf reads no forwarding header for a
// request that came this way, also when NEOPBX_TRUST_PROXY trusts the
// sender.
func PhoneOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		posts := r.Method == http.MethodPost && IsPhonebookFile(path.Base(r.URL.Path))
		if (r.Method != http.MethodGet && r.Method != http.MethodHead && !posts) || !strings.HasPrefix(r.URL.Path, URLPrefix) || strings.Contains(r.URL.Path, "..") {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(refusal))
			return
		}
		// The console's pipeline behind this (the address list, the rate
		// limits) reads the client's address from these headers when
		// NEOPBX_TRUST_PROXY trusts the sender; here they are the sender's
		// own claim, so a blocked phone or scanner could name another
		// address.
		for _, h := range forwardingHeaders {
			r.Header.Del(h)
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), directKey{}, true)))
	})
}

// forwardingHeaders are the headers a proxy names the client and the
// scheme in.
var forwardingHeaders = []string{"Forwarded", "X-Forwarded-For", "X-Real-Ip", "X-Forwarded-Proto", "X-Forwarded-Host"}

// direct reports whether a request came in on a listener for desk phones.
func direct(r *http.Request) bool {
	on, _ := r.Context().Value(directKey{}).(bool)
	return on
}

// PhoneServer is the http.Server of a listener for desk phones: only the
// phone-facing paths, and with base set, TLS that asks for the phone's
// device certificate (TLSConfig). base nil is the plain HTTP listener,
// where the handler serves no file with a secret. With svc set, a TLS
// connection that ends before its handshake goes into the fetch log
// (Service.HandshakeFailed).
func PhoneServer(handler http.Handler, base *tls.Config, svc *Service) *http.Server {
	srv := &http.Server{
		Handler:           PhoneOnly(handler),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       time.Minute,
		MaxHeaderBytes:    16 << 10,
	}
	if base != nil {
		srv.TLSConfig = TLSConfig(base)
		if svc != nil {
			watchHandshakes(srv, svc.HandshakeFailed)
		}
	}
	return srv
}

// HandshakeFailure is a phone's TLS connection that ended before its
// handshake did.
type HandshakeFailure struct {
	// Address is the client's address, without the port.
	Address string
}

// watchHandshakes calls failed for every connection of the server that
// closes before its TLS handshake completed: the listener notes each
// client hello (GetConfigForClient) and ConnState reports the close. A
// connection that sends no client hello (a port scan) is not reported.
func watchHandshakes(srv *http.Server, failed func(HandshakeFailure)) {
	var hellos sync.Map // the connection under TLS -> HandshakeFailure
	inner := srv.TLSConfig.GetConfigForClient
	srv.TLSConfig.GetConfigForClient = func(h *tls.ClientHelloInfo) (*tls.Config, error) {
		if h.Conn != nil {
			host, _, err := net.SplitHostPort(h.Conn.RemoteAddr().String())
			if err != nil {
				host = h.Conn.RemoteAddr().String()
			}
			hellos.Store(h.Conn, HandshakeFailure{Address: host})
		}
		if inner != nil {
			return inner(h)
		}
		return nil, nil
	}
	srv.ConnState = func(c net.Conn, state http.ConnState) {
		tc, ok := c.(*tls.Conn)
		if !ok {
			return
		}
		switch state {
		case http.StateActive:
			hellos.Delete(tc.NetConn())
		case http.StateClosed, http.StateHijacked:
			if v, ok := hellos.LoadAndDelete(tc.NetConn()); ok && !tc.ConnectionState().HandshakeComplete {
				failed(v.(HandshakeFailure))
			}
		}
	}
}
