// Package imaptest is an IMAP server inside the test process: one folder
// of mails, with a certificate of its own, TLS from the first byte or
// STARTTLS. It speaks what package imap sends (CAPABILITY, STARTTLS,
// LOGIN, SELECT, UID SEARCH UNSEEN, UID FETCH, UID STORE, EXPUNGE, UID
// EXPUNGE with UIDPlus, NOOP, LOGOUT). Tests put mails in with Add and read the flags afterwards.
package imaptest

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"io"
	"math/big"
	"net"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Mail is one mail in the folder.
type Mail struct {
	UID     uint32
	Data    []byte
	Seen    bool
	Deleted bool
}

// Options change the server.
type Options struct {
	// User and Password are the login LOGIN takes.
	User, Password string
	// StartTLS makes the server start in plain text and offer STARTTLS
	// instead of speaking TLS from the first byte.
	StartTLS bool
	// Folder is the one folder; "" is INBOX.
	Folder string
	// UIDPlus makes the server offer UIDPLUS (RFC 4315) and take UID
	// EXPUNGE.
	UIDPlus bool
	// Flood makes the server answer UID SEARCH with that many untagged
	// lines of a 1 KiB literal each first, as a hostile server could.
	Flood int
}

// Server is a running fake mailbox.
type Server struct {
	Host  string
	Port  int
	Roots *x509.CertPool

	o    Options
	ln   net.Listener
	cert tls.Certificate

	mu       sync.Mutex
	next     uint32
	mails    []*Mail
	logins   int
	commands []string
}

// Start runs a server until the test ends.
func Start(t testing.TB, o Options) *Server {
	t.Helper()
	if o.Folder == "" {
		o.Folder = "INBOX"
	}
	cert, roots := selfSigned(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{Host: "localhost", Port: ln.Addr().(*net.TCPAddr).Port, Roots: roots, o: o, ln: ln, cert: cert, next: 1}
	go s.serve()
	t.Cleanup(func() { ln.Close() })
	return s
}

// Add puts a mail into the folder and returns its UID.
func (s *Server) Add(data []byte) uint32 {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := &Mail{UID: s.next, Data: append([]byte{}, data...)}
	s.next++
	s.mails = append(s.mails, m)
	return m.UID
}

// Mails returns the mails in the folder.
func (s *Server) Mails() []Mail {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Mail, len(s.mails))
	for i, m := range s.mails {
		out[i] = *m
	}
	return out
}

// MarkDeleted flags a mail \Deleted, as another program could.
func (s *Server) MarkDeleted(uid uint32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range s.mails {
		if m.UID == uid {
			m.Deleted = true
		}
	}
}

// See marks every mail read, as if a person had looked at them.
func (s *Server) See() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range s.mails {
		m.Seen = true
	}
}

// Unsee takes \Seen off every mail, as if another program had.
func (s *Server) Unsee() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range s.mails {
		m.Seen = false
	}
}

// Logins counts the accepted logins.
func (s *Server) Logins() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.logins
}

// Commands returns every command the server got, the login's password
// replaced.
func (s *Server) Commands() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string{}, s.commands...)
}

func (s *Server) serve() {
	for {
		c, err := s.ln.Accept()
		if err != nil {
			return
		}
		go s.handle(c)
	}
}

type session struct {
	s        *Server
	conn     net.Conn
	r        *bufio.Reader
	w        *bufio.Writer
	tls      bool
	authed   bool
	selected bool
}

func (s *Server) handle(c net.Conn) {
	defer c.Close()
	ss := &session{s: s, conn: c}
	if !s.o.StartTLS {
		t := tls.Server(c, &tls.Config{Certificates: []tls.Certificate{s.cert}})
		if err := t.Handshake(); err != nil {
			return
		}
		ss.conn, ss.tls = t, true
	}
	ss.r, ss.w = bufio.NewReader(ss.conn), bufio.NewWriter(ss.conn)
	ss.send("* OK fake IMAP ready")
	for {
		_ = ss.conn.SetDeadline(time.Now().Add(30 * time.Second))
		tag, cmd, args, err := ss.read()
		if err != nil {
			return
		}
		if !ss.run(tag, cmd, args) {
			return
		}
	}
}

func (ss *session) send(format string, a ...any) {
	fmt.Fprintf(ss.w, format+"\r\n", a...)
	ss.w.Flush()
}

// read reads one command with its literals resolved into args.
func (ss *session) read() (tag, cmd string, args []string, err error) {
	var full strings.Builder
	for {
		l, err := ss.r.ReadString('\n')
		if err != nil {
			return "", "", nil, err
		}
		l = strings.TrimRight(l, "\r\n")
		if strings.HasSuffix(l, "}") {
			if i := strings.LastIndexByte(l, '{'); i >= 0 {
				n, err := strconv.Atoi(l[i+1 : len(l)-1])
				if err == nil {
					full.WriteString(l[:i])
					ss.send("+ go ahead")
					buf := make([]byte, n)
					if _, err := io.ReadFull(ss.r, buf); err != nil {
						return "", "", nil, err
					}
					full.WriteString(`"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(string(buf)) + `"`)
					continue
				}
			}
		}
		full.WriteString(l)
		break
	}
	toks := tokens(full.String())
	if len(toks) < 2 {
		return "", "", nil, fmt.Errorf("short command")
	}
	tag, cmd = toks[0], strings.ToUpper(toks[1])
	if cmd == "UID" && len(toks) > 2 {
		cmd = "UID " + strings.ToUpper(toks[2])
		return tag, cmd, toks[3:], nil
	}
	return tag, cmd, toks[2:], nil
}

// tokens splits a command into atoms, quoted strings (unquoted) and
// parenthesised lists (kept whole).
func tokens(s string) []string {
	var out []string
	for i := 0; i < len(s); {
		switch {
		case s[i] == ' ':
			i++
		case s[i] == '"':
			var b strings.Builder
			i++
			for i < len(s) && s[i] != '"' {
				if s[i] == '\\' && i+1 < len(s) {
					i++
				}
				b.WriteByte(s[i])
				i++
			}
			i++
			out = append(out, b.String())
		case s[i] == '(':
			depth, j := 0, i
			for ; j < len(s); j++ {
				if s[j] == '(' {
					depth++
				}
				if s[j] == ')' {
					depth--
					if depth == 0 {
						break
					}
				}
			}
			out = append(out, s[i:min(j+1, len(s))])
			i = j + 1
		default:
			j := strings.IndexByte(s[i:], ' ')
			if j < 0 {
				j = len(s) - i
			}
			out = append(out, s[i:i+j])
			i += j
		}
	}
	return out
}

func (ss *session) log(tag, cmd string, args []string) {
	line := cmd
	if cmd == "LOGIN" && len(args) == 2 {
		line = "LOGIN " + args[0] + " <password>"
	} else if len(args) > 0 {
		line += " " + strings.Join(args, " ")
	}
	ss.s.mu.Lock()
	ss.s.commands = append(ss.s.commands, line)
	ss.s.mu.Unlock()
}

func (ss *session) run(tag, cmd string, args []string) bool {
	ss.log(tag, cmd, args)
	s := ss.s
	switch cmd {
	case "CAPABILITY":
		caps := "IMAP4rev1"
		if !ss.tls && s.o.StartTLS {
			caps += " STARTTLS LOGINDISABLED"
		}
		if s.o.UIDPlus {
			caps += " UIDPLUS"
		}
		ss.send("* CAPABILITY %s", caps)
		ss.send("%s OK done", tag)
	case "STARTTLS":
		if ss.tls || !s.o.StartTLS {
			ss.send("%s BAD no", tag)
			return true
		}
		ss.send("%s OK begin TLS", tag)
		t := tls.Server(ss.conn, &tls.Config{Certificates: []tls.Certificate{s.cert}})
		if err := t.Handshake(); err != nil {
			return false
		}
		ss.conn, ss.tls = t, true
		ss.r, ss.w = bufio.NewReader(t), bufio.NewWriter(t)
	case "NOOP":
		ss.send("%s OK done", tag)
	case "LOGOUT":
		ss.send("* BYE bye")
		ss.send("%s OK done", tag)
		return false
	case "LOGIN":
		if !ss.tls || len(args) != 2 || args[0] != s.o.User || args[1] != s.o.Password {
			ss.send("%s NO [AUTHENTICATIONFAILED] wrong", tag)
			return true
		}
		ss.authed = true
		s.mu.Lock()
		s.logins++
		s.mu.Unlock()
		ss.send("%s OK logged in", tag)
	case "SELECT":
		if !ss.authed || len(args) != 1 || !strings.EqualFold(args[0], s.o.Folder) {
			ss.send("%s NO no such folder", tag)
			return true
		}
		ss.selected = true
		s.mu.Lock()
		n := len(s.mails)
		s.mu.Unlock()
		ss.send("* %d EXISTS", n)
		ss.send("* OK [UIDVALIDITY 7] ok")
		ss.send("%s OK [READ-WRITE] selected", tag)
	case "UID SEARCH":
		if !ss.selected {
			ss.send("%s BAD select first", tag)
			return true
		}
		for i := 0; i < s.o.Flood; i++ {
			ss.send("* 1 FETCH (BODY[] {1024}\r\n%s)", strings.Repeat("x", 1024))
		}
		s.mu.Lock()
		var uids []string
		for _, m := range s.mails {
			if !m.Seen && !m.Deleted {
				uids = append(uids, strconv.FormatUint(uint64(m.UID), 10))
			}
		}
		s.mu.Unlock()
		if len(uids) == 0 {
			ss.send("* SEARCH")
		} else {
			ss.send("* SEARCH %s", strings.Join(uids, " "))
		}
		ss.send("%s OK done", tag)
	case "UID FETCH":
		if !ss.selected || len(args) != 2 {
			ss.send("%s BAD fetch", tag)
			return true
		}
		for i, m := range ss.s.pick(args[0]) {
			item := strings.ToUpper(args[1])
			switch {
			case strings.Contains(item, "RFC822.SIZE"):
				ss.send("* %d FETCH (UID %d RFC822.SIZE %d)", i+1, m.UID, len(m.Data))
			case strings.Contains(item, "BODY.PEEK[HEADER]"):
				h := m.Data
				if j := strings.Index(string(h), "\r\n\r\n"); j >= 0 {
					h = h[:j+4]
				}
				name := "BODY[HEADER]"
				// A partial fetch <0.n> answers at most n bytes.
				if k := strings.Index(item, "]<0."); k >= 0 {
					if n, err := strconv.Atoi(strings.TrimRight(item[k+4:], ">)")); err == nil && n < len(h) {
						h = h[:n]
					}
					name += "<0>"
				}
				fmt.Fprintf(ss.w, "* %d FETCH (UID %d %s {%d}\r\n", i+1, m.UID, name, len(h))
				ss.w.Write(h)
				ss.send(")")
			case strings.Contains(item, "BODY.PEEK[]"):
				fmt.Fprintf(ss.w, "* %d FETCH (UID %d BODY[] {%d}\r\n", i+1, m.UID, len(m.Data))
				ss.w.Write(m.Data)
				ss.send(")")
			}
		}
		ss.send("%s OK done", tag)
	case "UID STORE":
		if !ss.selected || len(args) != 3 {
			ss.send("%s BAD store", tag)
			return true
		}
		flags := strings.ToUpper(args[2])
		s.mu.Lock()
		for _, m := range s.pickLocked(args[0]) {
			if strings.Contains(flags, `\SEEN`) {
				m.Seen = true
			}
			if strings.Contains(flags, `\DELETED`) {
				m.Deleted = true
			}
		}
		s.mu.Unlock()
		ss.send("%s OK done", tag)
	case "EXPUNGE", "UID EXPUNGE":
		if cmd == "UID EXPUNGE" && (!s.o.UIDPlus || len(args) != 1) {
			ss.send("%s BAD unknown command", tag)
			return true
		}
		s.mu.Lock()
		only := map[*Mail]bool{}
		if cmd == "UID EXPUNGE" {
			for _, m := range s.pickLocked(args[0]) {
				only[m] = true
			}
		}
		kept := s.mails[:0]
		for _, m := range s.mails {
			if !m.Deleted || (cmd == "UID EXPUNGE" && !only[m]) {
				kept = append(kept, m)
			}
		}
		s.mails = kept
		s.mu.Unlock()
		ss.send("%s OK done", tag)
	default:
		ss.send("%s BAD unknown command", tag)
	}
	return true
}

func (s *Server) pick(set string) []Mail {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Mail
	for _, m := range s.pickLocked(set) {
		out = append(out, *m)
	}
	return out
}

func (s *Server) pickLocked(set string) []*Mail {
	want := map[uint32]bool{}
	for _, p := range strings.Split(set, ",") {
		v, err := strconv.ParseUint(p, 10, 32)
		if err == nil {
			want[uint32(v)] = true
		}
	}
	var out []*Mail
	for _, m := range s.mails {
		if want[m.UID] {
			out = append(out, m)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UID < out[j].UID })
	return out
}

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
