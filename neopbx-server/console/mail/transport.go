package mail

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/smtp"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/ssrfguard"
)

// Transport delivers one built message.
type Transport interface {
	Send(ctx context.Context, s Settings, m Message, raw []byte) error
}

// SMTP is the Transport of a running server: one connection per mail,
// STARTTLS or TLS as the settings say, the certificate always checked.
type SMTP struct {
	// RootCAs are the certificates the mail server's must chain to; nil
	// is the system's. Tests set their own.
	RootCAs *x509.CertPool
	// Dial connects; nil is a net.Dialer. Every address goes through the
	// relay check first.
	Dial func(ctx context.Context, network, address string) (net.Conn, error)
	// Timeout bounds one mail from the connection to QUIT; 0 is a minute.
	Timeout time.Duration
	// HelloName is the name in EHLO; "" is the machine's host name.
	HelloName string
}

// ErrRelayRefused is a mail server address no relay has: link-local,
// where cloud metadata services answer.
var ErrRelayRefused = errors.New("mail: link-local addresses cannot be a mail server")

// ErrNoStartTLS is a mail server that does not offer STARTTLS.
var ErrNoStartTLS = errors.New("mail: the mail server does not offer STARTTLS")

// refusedRelay reports addresses a mail server cannot have: link-local
// (169.254.0.0/16 holds the cloud metadata services) and multicast.
// Loopback and private networks pass: a relay on this machine or the
// local network is common.
func refusedRelay(address string) bool {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		host = address
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(append(ssrfguard.Embedded(ip), ip.Unmap().WithZone("")), func(ip netip.Addr) bool {
		return ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified()
	})
}

func (t *SMTP) dial(ctx context.Context, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	dial := t.Dial
	if dial == nil {
		dial = (&net.Dialer{}).DialContext
	}
	var last error = ErrRelayRefused
	for _, ip := range ips {
		a := net.JoinHostPort(ip.Unmap().String(), port)
		if refusedRelay(a) {
			continue
		}
		conn, err := dial(ctx, "tcp", a)
		if err == nil {
			return conn, nil
		}
		last = err
	}
	return nil, last
}

func (t *SMTP) tlsConfig(host string) *tls.Config {
	return &tls.Config{ServerName: host, RootCAs: t.RootCAs, MinVersion: tls.VersionTLS12}
}

// Send connects, says EHLO, turns TLS on, signs in when the settings have
// a user name, and hands over the message.
func (t *SMTP) Send(ctx context.Context, s Settings, m Message, raw []byte) error {
	timeout := t.Timeout
	if timeout == 0 {
		timeout = time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	conn, err := t.dial(ctx, net.JoinHostPort(s.Host, strconv.Itoa(s.Port)))
	if err != nil {
		return err
	}
	deadline, _ := ctx.Deadline()
	_ = conn.SetDeadline(deadline)
	if s.Security == SecurityTLS {
		tc := tls.Client(conn, t.tlsConfig(s.Host))
		if err := tc.HandshakeContext(ctx); err != nil {
			conn.Close()
			return err
		}
		conn = tc
	}
	c, err := smtp.NewClient(conn, s.Host)
	if err != nil {
		conn.Close()
		return err
	}
	defer c.Close()
	name := t.HelloName
	if name == "" {
		if name, _ = os.Hostname(); name == "" {
			name = "localhost"
		}
	}
	if err := c.Hello(name); err != nil {
		return err
	}
	if s.Security == SecurityStartTLS {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return ErrNoStartTLS
		}
		if err := c.StartTLS(t.tlsConfig(s.Host)); err != nil {
			return err
		}
	}
	if s.Username != "" {
		if s.Security == SecurityNone {
			return ErrPlainPW
		}
		if err := c.Auth(smtp.PlainAuth("", s.Username, s.Password, s.Host)); err != nil {
			return fmt.Errorf("sign-in: %w", err)
		}
	}
	if err := c.Mail(s.FromAddress); err != nil {
		return err
	}
	if err := c.Rcpt(m.To); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(raw); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	// The server has the mail: whatever happens to the goodbye, sending it
	// again would deliver it twice.
	_ = c.Quit()
	return nil
}

// Sink is the Transport of the test stack: each mail is written into Dir
// as a JSON file (SinkMail) and nothing is sent.
type Sink struct {
	Dir string
	n   atomic.Int64
}

// SinkMail is one file the Sink writes.
type SinkMail struct {
	Kind     string `json:"kind"`
	From     string `json:"from"`
	To       string `json:"to"`
	Language string `json:"language"`
	Subject  string `json:"subject"`
	Text     string `json:"text"`
	HTML     string `json:"html"`
	// Attachments names the files the mail carries and their sizes.
	Attachments []SinkAttachment `json:"attachments,omitempty"`
	SentAt      string           `json:"sent_at"`
}

// SinkAttachment is a file of a mail the Sink wrote.
type SinkAttachment struct {
	Name        string `json:"name"`
	ContentType string `json:"content_type"`
	SizeBytes   int    `json:"size_bytes"`
}

// Send writes the mail. The file appears whole: it is written under
// another name first and renamed.
func (k *Sink) Send(_ context.Context, _ Settings, m Message, _ []byte) error {
	if err := os.MkdirAll(k.Dir, 0o700); err != nil {
		return err
	}
	now := time.Now().UTC()
	var files []SinkAttachment
	for _, a := range m.Attachments {
		files = append(files, SinkAttachment{Name: a.Name, ContentType: a.ContentType, SizeBytes: len(a.Data)})
	}
	body, err := json.MarshalIndent(SinkMail{Kind: m.Kind, From: m.From.Address, To: m.To, Language: m.Lang, Subject: m.Subject,
		Text: m.Text, HTML: m.HTML, Attachments: files, SentAt: now.Format("2006-01-02T15:04:05.000Z")}, "", "  ")
	if err != nil {
		return err
	}
	name := fmt.Sprintf("%d-%04d.json", now.UnixNano(), k.n.Add(1))
	tmp := filepath.Join(k.Dir, "."+name)
	if err := os.WriteFile(tmp, body, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(k.Dir, name))
}
