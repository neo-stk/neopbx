// Package imap is the small IMAP4rev1 client the server reads a mailbox
// with (RFC 3501): TLS from the first byte or STARTTLS, LOGIN, SELECT,
// UID SEARCH, UID FETCH of sizes, headers and whole messages, UID STORE
// of flags, UID EXPUNGE (RFC 4315) or EXPUNGE, and LOGOUT. It is no general client: it speaks only
// what reading a mailbox for new mails needs.
//
// The mail server is the admin's, but what it answers is read as hostile:
// lines, literals and the whole answer to a command have limits, and an
// answer over them ends the connection instead of filling memory. The certificate is
// always checked, and a password never goes over a connection without
// TLS.
package imap

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/console/ssrfguard"
)

// The connection's security.
const (
	SecurityTLS      = "tls"
	SecurityStartTLS = "starttls"
)

// Errors a caller tells apart.
var (
	// ErrLogin is a refused user name or password.
	ErrLogin = errors.New("imap: the mail server refused the login")
	// ErrNoStartTLS is a server that does not offer STARTTLS.
	ErrNoStartTLS = errors.New("imap: the mail server does not offer STARTTLS")
	// ErrFolder is a folder the server does not have.
	ErrFolder = errors.New("imap: the mail server does not have the folder")
	// ErrTooLarge is a line or literal over the limits.
	ErrTooLarge = errors.New("imap: the answer is too large")
	// ErrProtocol is an answer the client does not understand.
	ErrProtocol = errors.New("imap: the mail server's answer does not follow IMAP")
	// ErrAddress is an address no mail server has: link-local, multicast.
	ErrAddress = errors.New("imap: link-local addresses cannot be a mail server")
)

// Options say where and how to connect.
type Options struct {
	Host     string
	Port     int
	Security string
	// RootCAs are the certificates the server's must chain to; nil is
	// the system's. Tests set their own.
	RootCAs *x509.CertPool
	// Dial connects; nil is a net.Dialer.
	Dial func(ctx context.Context, network, address string) (net.Conn, error)
	// Timeout bounds every command; 0 is a minute.
	Timeout time.Duration
	// MaxLiteral is the largest literal the client reads; 0 is 64 MiB.
	MaxLiteral int
}

// Client is one connection.
type Client struct {
	conn    net.Conn
	r       *bufio.Reader
	w       *bufio.Writer
	tag     int
	timeout time.Duration
	maxLit  int
	caps    map[string]bool
	host    string
	roots   *x509.CertPool
	// left is how many more bytes the answer to the current command may
	// have: one literal at the limit and room for the lines around it.
	left int
}

const maxLine = 1 << 20

// answerRoom is what an answer may have on top of its largest literal.
const answerRoom = 4 << 20

// spend takes n bytes off the answer's room.
func (c *Client) spend(n int) error {
	c.left -= n
	if c.left < 0 {
		return ErrTooLarge
	}
	return nil
}

// refused reports addresses no mail server can have.
func refused(ip netip.Addr) bool {
	return slices.ContainsFunc(append(ssrfguard.Embedded(ip), ip.Unmap().WithZone("")), func(ip netip.Addr) bool {
		return ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified()
	})
}

func dial(ctx context.Context, o Options) (net.Conn, error) {
	port := strconv.Itoa(o.Port)
	d := o.Dial
	if d == nil {
		d = (&net.Dialer{}).DialContext
	}
	var ips []netip.Addr
	if ip, err := netip.ParseAddr(o.Host); err == nil {
		ips = []netip.Addr{ip}
	} else {
		ips, err = net.DefaultResolver.LookupNetIP(ctx, "ip", o.Host)
		if err != nil {
			return nil, err
		}
	}
	var last error = ErrAddress
	for _, ip := range ips {
		if refused(ip) {
			continue
		}
		c, err := d(ctx, "tcp", net.JoinHostPort(ip.Unmap().String(), port))
		if err == nil {
			return c, nil
		}
		last = err
	}
	return nil, last
}

// Dial connects, reads the greeting and, with STARTTLS, turns on TLS.
func Dial(ctx context.Context, o Options) (*Client, error) {
	if o.Timeout <= 0 {
		o.Timeout = time.Minute
	}
	if o.MaxLiteral <= 0 {
		o.MaxLiteral = 64 << 20
	}
	if o.Security != SecurityTLS && o.Security != SecurityStartTLS {
		return nil, fmt.Errorf("imap: security %q", o.Security)
	}
	raw, err := dial(ctx, o)
	if err != nil {
		return nil, err
	}
	c := &Client{conn: raw, timeout: o.Timeout, maxLit: o.MaxLiteral, host: o.Host, roots: o.RootCAs}
	if o.Security == SecurityTLS {
		if err := c.startTLS(ctx); err != nil {
			raw.Close()
			return nil, err
		}
	}
	c.r, c.w = bufio.NewReader(c.conn), bufio.NewWriter(c.conn)
	if err := c.greeting(); err != nil {
		c.conn.Close()
		return nil, err
	}
	if o.Security == SecurityStartTLS {
		if err := c.capability(); err != nil {
			c.conn.Close()
			return nil, err
		}
		if !c.caps["STARTTLS"] {
			c.conn.Close()
			return nil, ErrNoStartTLS
		}
		if _, err := c.cmd("STARTTLS"); err != nil {
			c.conn.Close()
			return nil, err
		}
		if err := c.startTLS(ctx); err != nil {
			c.conn.Close()
			return nil, err
		}
		c.r, c.w = bufio.NewReader(c.conn), bufio.NewWriter(c.conn)
		c.caps = nil
	}
	return c, nil
}

func (c *Client) startTLS(ctx context.Context) error {
	t := tls.Client(c.conn, &tls.Config{ServerName: c.host, RootCAs: c.roots, MinVersion: tls.VersionTLS12})
	hctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	if err := t.HandshakeContext(hctx); err != nil {
		return err
	}
	c.conn = t
	return nil
}

func (c *Client) greeting() error {
	_ = c.conn.SetDeadline(time.Now().Add(c.timeout))
	c.left = answerRoom
	l, err := c.readLine()
	if err != nil {
		return err
	}
	if !strings.HasPrefix(strings.ToUpper(l.text), "* OK") && !strings.HasPrefix(strings.ToUpper(l.text), "* PREAUTH") {
		return ErrProtocol
	}
	return nil
}

// Close ends the connection without LOGOUT.
func (c *Client) Close() error { return c.conn.Close() }

// Logout says goodbye and closes the connection.
func (c *Client) Logout() error {
	_, err := c.cmd("LOGOUT")
	c.conn.Close()
	return err
}

// line is one answer line with the literals it carried. Each literal's
// place in text is "{n}".
type line struct {
	text string
	lits [][]byte
}

// readLine reads one line and the literals that follow lines ending in
// "{n}".
func (c *Client) readLine() (line, error) {
	var l line
	var b strings.Builder
	for {
		part, err := c.readRawLine()
		if err != nil {
			return l, err
		}
		b.WriteString(part)
		n, ok := literalAtEnd(part)
		if !ok {
			l.text = b.String()
			return l, nil
		}
		if n > c.maxLit {
			return l, ErrTooLarge
		}
		if err := c.spend(n); err != nil {
			return l, err
		}
		buf := make([]byte, n)
		if _, err := io.ReadFull(c.r, buf); err != nil {
			return l, err
		}
		l.lits = append(l.lits, buf)
		if b.Len() > maxLine {
			return l, ErrTooLarge
		}
	}
}

func (c *Client) readRawLine() (string, error) {
	var b []byte
	for {
		chunk, isPrefix, err := c.r.ReadLine()
		if err != nil {
			return "", err
		}
		b = append(b, chunk...)
		if len(b) > maxLine {
			return "", ErrTooLarge
		}
		if err := c.spend(len(chunk) + 2); err != nil {
			return "", err
		}
		if !isPrefix {
			return string(b), nil
		}
	}
}

// literalAtEnd reads "{n}" (or "{n+}") at the end of a line.
func literalAtEnd(s string) (int, bool) {
	if !strings.HasSuffix(s, "}") {
		return 0, false
	}
	i := strings.LastIndexByte(s, '{')
	if i < 0 {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimSuffix(s[i+1:len(s)-1], "+"))
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

// statusError is a NO or BAD answer.
type statusError struct{ text string }

func (e *statusError) Error() string { return "imap: " + e.text }

// cmd sends a command and returns the untagged lines of its answer.
// Arguments that need literals are sent with cmdArgs.
func (c *Client) cmd(text string) ([]line, error) {
	return c.cmdArgs(text)
}

// cmdArgs sends a command whose parts are joined by spaces. A part of the
// type literal goes as an IMAP literal, waiting for the server's "+".
func (c *Client) cmdArgs(parts ...any) ([]line, error) {
	c.tag++
	tag := "a" + strconv.Itoa(c.tag)
	_ = c.conn.SetDeadline(time.Now().Add(c.timeout))
	c.left = c.maxLit + answerRoom
	if _, err := c.w.WriteString(tag); err != nil {
		return nil, err
	}
	for _, p := range parts {
		c.w.WriteByte(' ')
		switch v := p.(type) {
		case string:
			c.w.WriteString(v)
		case literal:
			fmt.Fprintf(c.w, "{%d}\r\n", len(v))
			if err := c.w.Flush(); err != nil {
				return nil, err
			}
			l, err := c.readLine()
			if err != nil {
				return nil, err
			}
			if !strings.HasPrefix(l.text, "+") {
				return nil, &statusError{text: l.text}
			}
			c.w.WriteString(string(v))
		}
	}
	c.w.WriteString("\r\n")
	if err := c.w.Flush(); err != nil {
		return nil, err
	}
	var out []line
	for {
		l, err := c.readLine()
		if err != nil {
			return nil, err
		}
		if strings.HasPrefix(l.text, "* ") || strings.HasPrefix(l.text, "+") {
			out = append(out, l)
			continue
		}
		rest, ok := strings.CutPrefix(l.text, tag+" ")
		if !ok {
			// A tag of another command cannot come: one runs at a time.
			return nil, ErrProtocol
		}
		status, text, _ := strings.Cut(rest, " ")
		switch strings.ToUpper(status) {
		case "OK":
			return out, nil
		case "NO", "BAD":
			return out, &statusError{text: strings.ToUpper(status) + " " + text}
		}
		return nil, ErrProtocol
	}
}

type literal string

// astring writes a string argument: quoted when it is plain ASCII without
// line breaks, else a literal.
func astring(s string) any {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] > 0x7e {
			return literal(s)
		}
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

func (c *Client) capability() error {
	lines, err := c.cmd("CAPABILITY")
	if err != nil {
		return err
	}
	c.caps = map[string]bool{}
	for _, l := range lines {
		if rest, ok := strings.CutPrefix(l.text, "* CAPABILITY "); ok {
			for _, f := range strings.Fields(rest) {
				c.caps[strings.ToUpper(f)] = true
			}
		}
	}
	return nil
}

// Login signs in with a user name and password.
func (c *Client) Login(user, password string) error {
	_, err := c.cmdArgs("LOGIN", astring(user), astring(password))
	var se *statusError
	if errors.As(err, &se) {
		return ErrLogin
	}
	return err
}

// Mailbox is a selected folder.
type Mailbox struct {
	Exists      int
	UIDValidity uint32
}

// Select opens a folder for reading and changing flags.
func (c *Client) Select(folder string) (Mailbox, error) {
	name := EncodeFolder(folder)
	lines, err := c.cmdArgs("SELECT", astring(name))
	var se *statusError
	if errors.As(err, &se) && name != folder && encodedFolder(folder) {
		// A name can be both a folder's own name and one in modified
		// UTF-7, as an admin may copy it from another mail program: the
		// server says which folder there is (#2566).
		lines, err = c.cmdArgs("SELECT", astring(folder))
	}
	if errors.As(err, &se) {
		return Mailbox{}, ErrFolder
	}
	if err != nil {
		return Mailbox{}, err
	}
	var m Mailbox
	for _, l := range lines {
		f := strings.Fields(l.text)
		if len(f) >= 3 && strings.EqualFold(f[2], "EXISTS") {
			m.Exists, _ = strconv.Atoi(f[1])
		}
		if i := strings.Index(strings.ToUpper(l.text), "[UIDVALIDITY "); i >= 0 {
			rest := l.text[i+len("[UIDVALIDITY "):]
			if j := strings.IndexByte(rest, ']'); j > 0 {
				v, _ := strconv.ParseUint(rest[:j], 10, 32)
				m.UIDValidity = uint32(v)
			}
		}
	}
	return m, nil
}

// SearchUnseen returns the UIDs of the mails without the flag \Seen, in
// the server's order.
func (c *Client) SearchUnseen() ([]uint32, error) {
	lines, err := c.cmd("UID SEARCH UNSEEN")
	if err != nil {
		return nil, err
	}
	var out []uint32
	for _, l := range lines {
		rest, ok := strings.CutPrefix(l.text, "* SEARCH")
		if !ok {
			continue
		}
		for _, f := range strings.Fields(rest) {
			v, err := strconv.ParseUint(f, 10, 32)
			if err != nil {
				return nil, ErrProtocol
			}
			out = append(out, uint32(v))
		}
	}
	return out, nil
}

// Sizes returns the size in bytes of each mail of uids.
func (c *Client) Sizes(uids []uint32) (map[uint32]int, error) {
	if len(uids) == 0 {
		return map[uint32]int{}, nil
	}
	lines, err := c.cmd("UID FETCH " + uidSet(uids) + " (UID RFC822.SIZE)")
	if err != nil {
		return nil, err
	}
	out := map[uint32]int{}
	for _, l := range lines {
		uid, ok := fetchNumber(l.text, "UID")
		size, ok2 := fetchNumber(l.text, "RFC822.SIZE")
		if ok && ok2 {
			out[uint32(uid)] = int(size)
		}
	}
	return out, nil
}

// Fetch returns a whole mail without setting \Seen. header fetches only
// its header.
func (c *Client) Fetch(uid uint32, header bool) ([]byte, error) {
	item := "BODY.PEEK[]"
	if header {
		item = "BODY.PEEK[HEADER]"
	}
	lines, err := c.cmd("UID FETCH " + strconv.FormatUint(uint64(uid), 10) + " (UID " + item + ")")
	if err != nil {
		return nil, err
	}
	for _, l := range lines {
		got, ok := fetchNumber(l.text, "UID")
		if !ok || uint32(got) != uid || len(l.lits) != 1 {
			continue
		}
		return l.lits[0], nil
	}
	return nil, ErrProtocol
}

// FetchHeader returns at most max bytes of a mail's header without
// setting \Seen, and whether the header is longer (cut): a header over
// the limit is skipped by the caller instead of failing the connection
// (#2566).
func (c *Client) FetchHeader(uid uint32, max int) (data []byte, cut bool, err error) {
	max = min(max, c.maxLit)
	lines, err := c.cmd("UID FETCH " + strconv.FormatUint(uint64(uid), 10) + " (UID BODY.PEEK[HEADER]<0." + strconv.Itoa(max) + ">)")
	if err != nil {
		return nil, false, err
	}
	for _, l := range lines {
		got, ok := fetchNumber(l.text, "UID")
		if !ok || uint32(got) != uid || len(l.lits) != 1 {
			continue
		}
		return l.lits[0], len(l.lits[0]) >= max, nil
	}
	return nil, false, ErrProtocol
}

// Flag adds flags to a mail: `\Seen`, `\Deleted`.
func (c *Client) Flag(uid uint32, flags ...string) error {
	_, err := c.cmd("UID STORE " + strconv.FormatUint(uint64(uid), 10) + " +FLAGS.SILENT (" + strings.Join(flags, " ") + ")")
	return err
}

// Expunge removes the mails of uids, which the caller flagged \Deleted.
// With UIDPLUS (RFC 4315) or IMAP4rev2 only those go; without it the
// server has only EXPUNGE, which removes every mail of the folder flagged
// \Deleted, also ones another program flagged.
func (c *Client) Expunge(uids []uint32) error {
	if len(uids) == 0 {
		return nil
	}
	if c.caps == nil {
		// The capabilities after the login: a server may offer more then.
		if err := c.capability(); err != nil {
			return err
		}
	}
	if !c.caps["UIDPLUS"] && !c.caps["IMAP4REV2"] {
		_, err := c.cmd("EXPUNGE")
		return err
	}
	for len(uids) > 0 {
		n := min(len(uids), 500)
		if _, err := c.cmd("UID EXPUNGE " + uidSet(uids[:n])); err != nil {
			return err
		}
		uids = uids[n:]
	}
	return nil
}

// EncodeFolder writes a folder name the way IMAP4rev1 names folders:
// modified UTF-7 (RFC 3501, 5.1.3). Printable ASCII stays, "&" becomes
// "&-", and every run of other characters is "&", its UTF-16 in base64
// with "," for "/" and without padding, and "-".
func EncodeFolder(name string) string {
	var b strings.Builder
	var run []rune
	flush := func() {
		if len(run) == 0 {
			return
		}
		units := utf16.Encode(run)
		raw := make([]byte, 0, 2*len(units))
		for _, u := range units {
			raw = append(raw, byte(u>>8), byte(u))
		}
		b.WriteByte('&')
		b.WriteString(strings.ReplaceAll(base64.RawStdEncoding.EncodeToString(raw), "/", ","))
		b.WriteByte('-')
		run = run[:0]
	}
	for _, r := range name {
		switch {
		case r == '&':
			flush()
			b.WriteString("&-")
		case r >= 0x20 && r <= 0x7e:
			flush()
			b.WriteRune(r)
		default:
			run = append(run, r)
		}
	}
	flush()
	return b.String()
}

// encodedFolder reports a name that is valid modified UTF-7: only
// printable ASCII, and every "&" starts "&-" or a run of modified base64
// that decodes to UTF-16 of characters that are not printable ASCII, ended
// by "-".
func encodedFolder(name string) bool {
	for i := 0; i < len(name); i++ {
		ch := name[i]
		if ch < 0x20 || ch > 0x7e {
			return false
		}
		if ch != '&' {
			continue
		}
		end := strings.IndexByte(name[i+1:], '-')
		if end < 0 {
			return false
		}
		run := name[i+1 : i+1+end]
		i += end + 1
		if run == "" {
			continue
		}
		raw, err := base64.RawStdEncoding.Strict().DecodeString(strings.ReplaceAll(run, ",", "/"))
		if err != nil || len(raw) == 0 || len(raw)%2 != 0 {
			return false
		}
		units := make([]uint16, len(raw)/2)
		for j := range units {
			units[j] = uint16(raw[2*j])<<8 | uint16(raw[2*j+1])
		}
		for _, r := range utf16.Decode(units) {
			if r == utf8.RuneError || (r >= 0x20 && r <= 0x7e) {
				return false
			}
		}
	}
	return true
}

// fetchNumber reads "NAME n" from a FETCH answer.
func fetchNumber(text, name string) (uint64, bool) {
	up := strings.ToUpper(text)
	i := strings.Index(up, " "+name+" ")
	if i < 0 {
		i = strings.Index(up, "("+name+" ")
	}
	if i < 0 {
		return 0, false
	}
	rest := text[i+len(name)+2:]
	end := strings.IndexAny(rest, " )")
	if end < 0 {
		end = len(rest)
	}
	v, err := strconv.ParseUint(rest[:end], 10, 32)
	return v, err == nil
}

func uidSet(uids []uint32) string {
	parts := make([]string, len(uids))
	for i, u := range uids {
		parts[i] = strconv.FormatUint(uint64(u), 10)
	}
	return strings.Join(parts, ",")
}
