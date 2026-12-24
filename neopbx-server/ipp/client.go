package ipp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unicode"

	"github.com/neodeskapp/neopbx/neopbx-server/httplogin"
)

// The operations the client asks for (RFC 8011).
const (
	OpPrintJob             = 0x0002
	OpCreateJob            = 0x0005
	OpSendDocument         = 0x0006
	OpCancelJob            = 0x0008
	OpGetJobAttributes     = 0x0009
	OpGetJobs              = 0x000a
	OpGetPrinterAttributes = 0x000b
)

// Address is where a printer is and how to sign in there.
type Address struct {
	Host string
	Port int
	// Path is the printer's resource, such as /ipp/print.
	Path string
	// TLS speaks IPPS.
	TLS bool
	// User and Password answer the printer when it asks for a login.
	User, Password string
	// Pin is the certificate trusted for the printer (PinOf). Nearly every
	// printer signs its own, so the first one seen is trusted and a new one
	// is refused with ErrCertificateChanged.
	Pin string
}

// URI is the printer's address as IPP writes it.
func (a Address) URI() string {
	scheme := "ipp"
	if a.TLS {
		scheme = "ipps"
	}
	return scheme + "://" + net.JoinHostPort(a.Host, strconv.Itoa(a.Port)) + a.Path
}

func (a Address) url() string {
	scheme := "http"
	if a.TLS {
		scheme = "https"
	}
	return (&url.URL{Scheme: scheme, Host: net.JoinHostPort(a.Host, strconv.Itoa(a.Port)), Path: a.Path}).String()
}

// What can be wrong between the server and a printer.
var (
	// ErrUnreachable is a printer that is off, away or does not answer.
	ErrUnreachable = errors.New("ipp: the printer does not answer")
	// ErrAddress is an address no printer has.
	ErrAddress = errors.New("ipp: not an address a printer may have")
	// ErrLogin is a printer that wants another user name or password.
	ErrLogin = errors.New("ipp: the printer refuses the login")
	// ErrNotPrinter is something that answers without speaking IPP.
	ErrNotPrinter = errors.New("ipp: no printer answers there")
	// ErrCertificateChanged is a printer that shows another certificate than
	// the one trusted.
	ErrCertificateChanged = errors.New("ipp: the printer shows another certificate")
)

// StatusError is a refusal of the printer in its own words.
type StatusError struct {
	Code uint16
	Text string
}

func (e *StatusError) Error() string {
	return strings.TrimSpace(fmt.Sprintf("ipp: the printer answers 0x%04x %s", e.Code, e.Text))
}

// The refusals the client looks at.
const (
	statusNotFound      = 0x0406
	statusGone          = 0x0407
	statusFormat        = 0x040a
	statusAttributes    = 0x040b
	statusOpUnsupported = 0x0501
	statusBusy          = 0x0507
	statusNotAccepting  = 0x0506
)

// IsStatus reports whether err is the printer's refusal with one of codes.
func IsStatus(err error, codes ...uint16) bool {
	var se *StatusError
	if !errors.As(err, &se) {
		return false
	}
	for _, c := range codes {
		if se.Code == c {
			return true
		}
	}
	return false
}

// The limits of an exchange. A printer's answer is untrusted: a few hundred
// attributes, never megabytes.
const (
	maxAnswer     = 2 << 20
	maxDrain      = 64 << 10
	dialTimeout   = 5 * time.Second
	answerTimeout = 20 * time.Second
	// documentTimeout covers a document: a slow printer takes it no faster
	// than it prints.
	documentTimeout = 10 * time.Minute
)

// Client speaks to one printer. The zero value of every field but Address
// works.
type Client struct {
	Address Address
	// Wait is how long an answer may take, zero for answerTimeout; a document
	// has DocumentWait, zero for documentTimeout.
	Wait, DocumentWait time.Duration
	// Seen gets the certificate the printer showed, when it speaks TLS.
	Seen func(cert *x509.Certificate)
	// Dial connects in another way than over the network: the socket of a
	// CUPS on this computer.
	Dial func(ctx context.Context) (net.Conn, error)
	// As is the user whose jobs they are, "" for NeoPBX.
	As string
	// Roots are the authorities a certificate may chain to instead of being
	// pinned; nil is the system's.
	Roots *x509.CertPool

	id atomic.Int32
	// reached is the address the last connection went to; byIP names it in
	// the request instead of the printer's name (do).
	reached, byIP atomic.Pointer[string]
}

// PinOf names a certificate by the SHA-256 of its public key, so one the
// printer renews with the same key stays trusted.
func PinOf(c *x509.Certificate) string {
	sum := sha256.Sum256(c.RawSubjectPublicKeyInfo)
	return hex.EncodeToString(sum[:])
}

// neverPrinter: link-local addresses (a cloud's metadata service is one) and
// what is no single machine. A CUPS on the server itself is a printer.
func neverPrinter(ip netip.Addr) bool {
	ip = ip.Unmap().WithZone("")
	return !ip.IsValid() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() ||
		ip == netip.AddrFrom4([4]byte{255, 255, 255, 255})
}

func (c *Client) transport() *http.Transport {
	dialer := &net.Dialer{Timeout: dialTimeout, Control: func(_, address string, _ syscall.RawConn) error {
		// The address the connection goes to, after any look-up
		ap, err := netip.ParseAddrPort(address)
		if err != nil || neverPrinter(ap.Addr()) {
			return ErrAddress
		}
		c.reached.Store(&address)
		return nil
	}}
	t := &http.Transport{DialContext: dialer.DialContext, TLSHandshakeTimeout: dialTimeout, DisableKeepAlives: true,
		MaxResponseHeaderBytes: 32 << 10, DisableCompression: true, ExpectContinueTimeout: time.Second}
	if c.Dial != nil {
		t.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) { return c.Dial(ctx) }
	}
	if c.Address.TLS {
		t.TLSClientConfig = &tls.Config{ServerName: c.Address.Host, MinVersion: tls.VersionTLS12,
			// verify checks the pin or the chain instead
			InsecureSkipVerify: true, //nolint:gosec // see above
			VerifyConnection:   c.verify}
	}
	return t
}

func (c *Client) verify(cs tls.ConnectionState) error {
	if len(cs.PeerCertificates) == 0 {
		return ErrCertificateChanged
	}
	leaf := cs.PeerCertificates[0]
	if c.Seen != nil {
		c.Seen(leaf)
	}
	if c.Address.Pin == "" || PinOf(leaf) == c.Address.Pin {
		return nil
	}
	inter := x509.NewCertPool()
	for _, x := range cs.PeerCertificates[1:] {
		inter.AddCert(x)
	}
	if _, err := leaf.Verify(x509.VerifyOptions{DNSName: c.Address.Host, Roots: c.Roots, Intermediates: inter}); err != nil {
		return ErrCertificateChanged
	}
	return nil
}

// request starts a request with the attributes every one has.
func (c *Client) request(op uint16, attrs ...Attr) *Message {
	head := []Attr{ACharset("attributes-charset", "utf-8"), ALang("attributes-natural-language", "en"), AURI("printer-uri", c.Address.URI())}
	return &Message{Major: 2, Minor: 0, Code: op, RequestID: c.id.Add(1), Groups: []Group{{Tag: TagOperation, Attrs: append(head, attrs...)}}}
}

// do sends a request, with the document in m.Data, and reads the answer. sent
// reports whether the printer may have read the whole request: only then can a
// lost answer hide a job.
func (c *Client) do(ctx context.Context, m *Message) (answer *Message, sent bool, err error) {
	wait := c.Wait
	if wait <= 0 {
		wait = answerTimeout
	}
	if len(m.Data) > 0 {
		if wait = c.DocumentWait; wait <= 0 {
			wait = documentTimeout
		}
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	t := c.transport()
	defer t.CloseIdleConnections()
	client := &http.Client{Transport: t, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	raw := Encode(m)
	login := ""
	for {
		body := &countingReader{r: bytes.NewReader(raw), size: int64(len(raw))}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Address.url(), io.NopCloser(body))
		if err != nil {
			return nil, false, ErrAddress
		}
		req.ContentLength = int64(len(raw))
		req.Header.Set("Content-Type", "application/ipp")
		req.Header.Set("Accept", "application/ipp")
		req.Header.Set("User-Agent", "NeoPBX")
		if ip := c.byIP.Load(); ip != nil {
			req.Host = *ip
		}
		if c.Address.User != "" {
			// The printer may ask for the login before it takes the document
			req.Header.Set("Expect", "100-continue")
		}
		if login != "" {
			req.Header.Set("Authorization", login)
		}
		res, err := client.Do(req)
		if err != nil {
			return nil, body.done.Load(), c.failure(err)
		}
		if ip := c.reached.Load(); res.StatusCode == http.StatusBadRequest && c.byIP.Load() == nil && ip != nil {
			// CUPS and others answer only to names they know as their own, and
			// always to their address
			c.byIP.Store(ip)
			drain(res)
			continue
		}
		if res.StatusCode == http.StatusUnauthorized && login == "" && c.Address.User != "" {
			login, err = httplogin.Answer(res.Header.Values("WWW-Authenticate"), http.MethodPost, req.URL.RequestURI(), c.Address.User, c.Address.Password)
			drain(res)
			if err != nil {
				return nil, false, ErrLogin
			}
			continue
		}
		answer, sent, err := read(res, m)
		drain(res)
		return answer, sent, err
	}
}

func drain(res *http.Response) {
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, maxDrain))
	res.Body.Close()
}

// read reads the printer's answer to m.
func read(res *http.Response, m *Message) (*Message, bool, error) {
	switch {
	case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
		return nil, false, ErrLogin
	case res.StatusCode >= 500:
		// It broke somewhere after the request arrived
		return nil, true, fmt.Errorf("%w: HTTP %d", ErrUnreachable, res.StatusCode)
	case res.StatusCode != http.StatusOK:
		// A redirect too: it is not followed
		return nil, false, fmt.Errorf("%w: HTTP %d", ErrNotPrinter, res.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxAnswer+1))
	if err != nil {
		return nil, true, fmt.Errorf("%w: the answer broke off", ErrUnreachable)
	}
	if len(raw) > maxAnswer {
		return nil, true, fmt.Errorf("%w: the answer is too long", ErrNotPrinter)
	}
	answer, err := Decode(raw)
	if err != nil {
		return nil, true, fmt.Errorf("%w: %v", ErrNotPrinter, err)
	}
	if answer.RequestID != m.RequestID {
		return nil, true, fmt.Errorf("%w: it answers another request", ErrNotPrinter)
	}
	if answer.Code >= 0x0100 {
		return answer, false, &StatusError{Code: answer.Code, Text: Clean(answer.Find(TagOperation, "status-message").Str(), 200)}
	}
	return answer, true, nil
}

// failure is what went wrong with a connection, without its address.
func (c *Client) failure(err error) error {
	for _, known := range []error{ErrCertificateChanged, ErrAddress} {
		if errors.Is(err, known) {
			return known
		}
	}
	if errors.Is(err, context.Canceled) {
		return err
	}
	var rh tls.RecordHeaderError
	if errors.As(err, &rh) {
		return fmt.Errorf("%w: no TLS there", ErrNotPrinter)
	}
	return ErrUnreachable
}

// countingReader knows whether the whole request was read for sending.
type countingReader struct {
	r    *bytes.Reader
	n    int64
	size int64
	done atomic.Bool
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if c.n += int64(n); c.n >= c.size {
		c.done.Store(true)
	}
	return n, err
}

// Clean makes a printer's text fit to show: one line without control
// characters, at most limit characters.
func Clean(s string, limit int) string {
	var b strings.Builder
	n, space := 0, false
	for _, r := range strings.ToValidUTF8(s, "") {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			space = b.Len() > 0
			continue
		}
		if !unicode.IsPrint(r) {
			continue
		}
		if space {
			b.WriteByte(' ')
			n++
			space = false
		}
		if n++; n > limit {
			break
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}
