// Package mailtest is an SMTP server inside the test process: it speaks
// enough SMTP for net/smtp (EHLO, STARTTLS, AUTH PLAIN, MAIL, RCPT, DATA,
// RSET, NOOP, QUIT), with a certificate of its own, and keeps every mail
// it gets. Tests point the mail settings at it and read what arrived.
package mailtest

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"math/big"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Mail is one mail the server got.
type Mail struct {
	From string
	To   []string
	// Data is the message as sent, with CRLF line ends.
	Data string
	// TLS says the mail came over TLS; User is the AUTH PLAIN user.
	TLS  bool
	User string
}

// Server is a running fake mail server.
type Server struct {
	// Host is "localhost"; Port the port it listens on.
	Host string
	Port int
	// Roots trusts the server's certificate.
	Roots *x509.CertPool
	// ImplicitTLS makes the server speak TLS from the first byte
	// (port 465 style) instead of offering STARTTLS.
	implicit bool

	ln   net.Listener
	cert tls.Certificate

	mu sync.Mutex
	// User and Password are the login AUTH PLAIN takes; "" takes none.
	user, password string
	// RejectRcpt answers RCPT with this reply ("550 no such user").
	rejectRcpt string
	noStartTLS bool
	hangUp     bool
	mails      []Mail
	got        chan struct{}
}

// Options change the server.
type Options struct {
	User, Password string
	ImplicitTLS    bool
	NoStartTLS     bool
	// HangUpOnQuit ends the connection at QUIT without an answer.
	HangUpOnQuit bool
}

// Start runs a server until the test ends.
func Start(t testing.TB, o Options) *Server {
	t.Helper()
	cert, roots := selfSigned(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{Host: "localhost", Port: ln.Addr().(*net.TCPAddr).Port, Roots: roots, implicit: o.ImplicitTLS,
		ln: ln, cert: cert, user: o.User, password: o.Password, noStartTLS: o.NoStartTLS, hangUp: o.HangUpOnQuit, got: make(chan struct{}, 100)}
	go s.serve()
	t.Cleanup(func() { ln.Close() })
	return s
}

// RejectRecipients makes RCPT answer reply ("550 5.1.1 no such user");
// "" accepts again.
func (s *Server) RejectRecipients(reply string) {
	s.mu.Lock()
	s.rejectRcpt = reply
	s.mu.Unlock()
}

// Mails returns the mails so far.
func (s *Server) Mails() []Mail {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Mail(nil), s.mails...)
}

// Wait waits up to d for n mails in all and returns them.
func (s *Server) Wait(t testing.TB, n int, d time.Duration) []Mail {
	t.Helper()
	end := time.After(d)
	for {
		if m := s.Mails(); len(m) >= n {
			return m
		}
		select {
		case <-s.got:
		case <-end:
			t.Fatalf("mailtest: %d mails after %s, want %d", len(s.Mails()), d, n)
		}
	}
}

func (s *Server) serve() {
	for {
		c, err := s.ln.Accept()
		if err != nil {
			return
		}
		go s.session(c)
	}
}

func (s *Server) session(c net.Conn) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(30 * time.Second))
	secure := false
	if s.implicit {
		tc := tls.Server(c, &tls.Config{Certificates: []tls.Certificate{s.cert}})
		if tc.Handshake() != nil {
			return
		}
		c, secure = tc, true
	}
	r := bufio.NewReader(c)
	reply := func(lines ...string) {
		for _, l := range lines {
			_, _ = c.Write([]byte(l + "\r\n"))
		}
	}
	reply("220 localhost fake ESMTP")
	var cur Mail
	user := ""
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		verb, arg, _ := strings.Cut(line, " ")
		switch strings.ToUpper(verb) {
		case "EHLO", "HELO":
			lines := []string{"250-localhost"}
			s.mu.Lock()
			if !secure && !s.noStartTLS {
				lines = append(lines, "250-STARTTLS")
			}
			s.mu.Unlock()
			lines = append(lines, "250-AUTH PLAIN", "250 8BITMIME")
			reply(lines...)
		case "STARTTLS":
			reply("220 go ahead")
			tc := tls.Server(c, &tls.Config{Certificates: []tls.Certificate{s.cert}})
			if tc.Handshake() != nil {
				return
			}
			c, secure = tc, true
			r = bufio.NewReader(c)
		case "AUTH":
			parts := strings.Fields(arg)
			if len(parts) != 2 || !strings.EqualFold(parts[0], "PLAIN") {
				reply("504 only PLAIN")
				continue
			}
			raw, _ := base64.StdEncoding.DecodeString(parts[1])
			f := strings.Split(string(raw), "\x00")
			s.mu.Lock()
			ok := len(f) == 3 && f[1] == s.user && f[2] == s.password
			s.mu.Unlock()
			if !ok {
				reply("535 5.7.8 authentication failed")
				continue
			}
			user = f[1]
			reply("235 ok")
		case "MAIL":
			s.mu.Lock()
			need := s.user != ""
			s.mu.Unlock()
			if need && user == "" {
				reply("530 5.7.0 authentication required")
				continue
			}
			cur = Mail{From: addr(arg), TLS: secure, User: user}
			reply("250 ok")
		case "RCPT":
			s.mu.Lock()
			rej := s.rejectRcpt
			s.mu.Unlock()
			if rej != "" {
				reply(rej)
				continue
			}
			cur.To = append(cur.To, addr(arg))
			reply("250 ok")
		case "DATA":
			reply("354 go ahead")
			var b strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" {
					break
				}
				l = strings.TrimPrefix(l, ".")
				b.WriteString(l)
			}
			cur.Data = b.String()
			s.mu.Lock()
			s.mails = append(s.mails, cur)
			s.mu.Unlock()
			s.got <- struct{}{}
			reply("250 queued")
		case "RSET", "NOOP":
			reply("250 ok")
		case "QUIT":
			if !s.hangUp {
				reply("221 bye")
			}
			return
		default:
			reply("502 unknown")
		}
	}
}

func addr(arg string) string {
	if i := strings.IndexByte(arg, '<'); i >= 0 {
		if j := strings.IndexByte(arg[i:], '>'); j > 0 {
			return arg[i+1 : i+j]
		}
	}
	return arg
}

// Addr is host:port.
func (s *Server) Addr() string { return net.JoinHostPort(s.Host, strconv.Itoa(s.Port)) }

func selfSigned(t testing.TB) (tls.Certificate, *x509.CertPool) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "localhost"}, DNSNames: []string{"localhost"},
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		NotBefore:   time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IsCA: true, BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, _ := x509.ParseCertificate(der)
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}, pool
}
