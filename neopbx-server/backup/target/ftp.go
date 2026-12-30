package target

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/netip"
	"net/textproto"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/jlaffaye/ftp"

	"github.com/neodeskapp/neopbx/neopbx-server/console/ssrfguard"
)

// How an FTP target is encrypted.
const (
	// TLSExplicit asks for TLS on the usual port, before the password.
	TLSExplicit = "explicit"
	// TLSImplicit starts with TLS, on a port of its own.
	TLSImplicit = "implicit"
	// TLSNone sends the password and the files in the clear, so only into a
	// network the admin allowed.
	TLSNone = "none"
)

// ErrCertificate is the error of an FTP server whose certificate no public
// authority signed for its name and the admin did not trust;
// CertificateError carries its fingerprint.
var ErrCertificate = errors.New("the FTP server's certificate is not trusted")

// CertificateError is ErrCertificate with what the server presented, so the
// admin can compare and trust it.
type CertificateError struct {
	// Fingerprint is the SHA-256 of the certificate, as openssl prints it.
	Fingerprint string
	Reason      error
}

func (e *CertificateError) Error() string {
	return ErrCertificate.Error() + " (" + e.Fingerprint + "): " + e.Reason.Error()
}

// Is makes errors.Is(err, ErrCertificate) true.
func (e *CertificateError) Is(t error) bool { return t == ErrCertificate }

// parseFingerprints reads the trusted certificates' SHA-256, one a line, with
// or without colons and the words openssl prints before it.
func parseFingerprints(lines string) ([]string, error) {
	var out []string
	for line := range strings.Lines(lines) {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' {
			continue
		}
		if i := strings.LastIndexAny(line, "= "); i >= 0 {
			line = line[i+1:]
		}
		sum, err := hex.DecodeString(strings.ReplaceAll(strings.TrimPrefix(strings.ToLower(line), "sha256:"), ":", ""))
		if err != nil || len(sum) != sha256.Size {
			return nil, errors.New("not a SHA-256 fingerprint")
		}
		out = append(out, fingerprint(sum))
	}
	return out, nil
}

func fingerprint(sum []byte) string {
	parts := make([]string, len(sum))
	for i, b := range sum {
		parts[i] = fmt.Sprintf("%02X", b)
	}
	return strings.Join(parts, ":")
}

// tlsConfig takes a certificate that a public authority signed for the host, or
// one the admin trusts. Many servers want the session of the commands again
// for each file, so it is kept.
func tlsConfig(host string, trusted []string) *tls.Config {
	return &tls.Config{
		ServerName:         host,
		MinVersion:         tls.VersionTLS12,
		ClientSessionCache: tls.NewLRUClientSessionCache(4),
		// VerifyConnection decides, also for a session taken up again
		InsecureSkipVerify: true,
		VerifyConnection: func(c tls.ConnectionState) error {
			if len(c.PeerCertificates) == 0 {
				return errors.New("the server has no certificate")
			}
			leaf := c.PeerCertificates[0]
			sum := sha256.Sum256(leaf.Raw)
			shown := fingerprint(sum[:])
			if slices.Contains(trusted, shown) {
				return nil
			}
			above := x509.NewCertPool()
			for _, x := range c.PeerCertificates[1:] {
				above.AddCert(x)
			}
			if _, err := leaf.Verify(x509.VerifyOptions{DNSName: host, Intermediates: above}); err != nil {
				return &CertificateError{Fingerprint: shown, Reason: err}
			}
			return nil
		},
	}
}

// ftpRemote is an FTP server. It has one connection for the commands, so one
// request runs at a time.
type ftpRemote struct {
	mu    sync.Mutex
	c     *ftp.ServerConn
	conns *ftpConns
	home  string
	// open: without TLS
	open bool
}

// ftpConns are the open connections of an ftpRemote: the commands' and that of
// the file under way.
type ftpConns struct {
	mu     sync.Mutex
	open   map[net.Conn]bool
	closed bool
}

func (c *ftpConns) add(n net.Conn) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		n.Close()
		return net.ErrClosed
	}
	c.open[n] = true
	return nil
}

// Close ends all of them.
func (c *ftpConns) Close() error {
	c.mu.Lock()
	open := c.open
	c.open, c.closed = map[net.Conn]bool{}, true
	c.mu.Unlock()
	// Each takes the lock to leave
	for n := range open {
		n.Close()
	}
	return nil
}

// ftpConn notes when a connection last moved something, also to the server: it
// does not answer while a file goes to it.
type ftpConn struct {
	net.Conn
	at    *atomic.Int64
	conns *ftpConns
}

func (c *ftpConn) moved(n int, err error) (int, error) {
	if n > 0 {
		c.at.Store(time.Now().UnixNano())
	}
	return n, err
}

func (c *ftpConn) Read(p []byte) (int, error)  { return c.moved(c.Conn.Read(p)) }
func (c *ftpConn) Write(p []byte) (int, error) { return c.moved(c.Conn.Write(p)) }

func (c *ftpConn) Close() error {
	c.conns.mu.Lock()
	delete(c.conns.open, net.Conn(c))
	c.conns.mu.Unlock()
	return c.Conn.Close()
}

// ftpData is the connection for a file. After one that went to the server, that
// is told so and heard out: it may have sent something nobody read, such as the ticket for the
// next TLS session, and a connection closed with that in it is torn down before
// the server has read the end of the file.
type ftpData struct {
	net.Conn
	raw *ftpConn
	// sent: something went to the server
	sent bool
}

func (c *ftpData) Write(p []byte) (int, error) {
	c.sent = true
	return c.Conn.Write(p)
}

// goodbye is how long the end of a file may take to reach the server.
const goodbye = 10 * time.Second

func (c *ftpData) Close() error {
	defer c.raw.Close()
	if !c.sent {
		return c.Conn.Close()
	}
	if t, ok := c.Conn.(*tls.Conn); ok {
		if err := t.CloseWrite(); err != nil {
			return t.Close()
		}
	}
	if t, ok := c.raw.Conn.(*net.TCPConn); ok && t.CloseWrite() == nil {
		_ = t.SetReadDeadline(time.Now().Add(goodbye))
		_, _ = io.Copy(io.Discard, io.LimitReader(t, 1<<20))
	}
	return nil
}

// Handshake is for a file without content, whose connection says nothing by
// itself.
func (c *ftpData) Handshake() error {
	c.sent = true
	if t, ok := c.Conn.(*tls.Conn); ok {
		return t.Handshake()
	}
	return nil
}

func openFTP(ctx context.Context, s Settings, o Options) (Target, error) {
	pol, err := policy(s, o)
	if err != nil {
		return nil, err
	}
	trusted, err := parseFingerprints(s.HostKey)
	if err != nil {
		return nil, bad("host_key", err.Error())
	}
	host := strings.Trim(s.Host, "[]")
	conns := &ftpConns{open: map[net.Conn]bool{}}
	g := newGuard(conns)
	dctx, cancel := context.WithTimeout(ctx, o.Timeout)
	defer cancel()
	stop := context.AfterFunc(dctx, func() { conns.Close() })
	defer stop()

	options := []ftp.DialOption{}
	var secure *tls.Config
	if s.TLS != TLSNone {
		secure = tlsConfig(host, trusted)
		if s.TLS == TLSImplicit {
			options = append(options, ftp.DialWithTLS(secure))
		} else {
			options = append(options, ftp.DialWithExplicitTLS(secure))
		}
	}
	commands := true
	dial := func(network, address string) (net.Conn, error) {
		first := commands
		commands = false
		var raw net.Conn
		var err error
		if first {
			raw, err = pol.Dialer(o.Timeout).DialContext(dctx, network, address)
		} else {
			// To the server of the commands, whatever address it names
			raw, err = pol.Dialer(o.Timeout).Dial(network, address)
		}
		if err != nil {
			return nil, err
		}
		if s.TLS == TLSNone {
			if err := inTheClear(s.AllowedNetworks, raw.RemoteAddr()); err != nil {
				raw.Close()
				return nil, err
			}
		}
		conn := &ftpConn{raw, &g.heard, conns}
		if err := conns.add(conn); err != nil {
			return nil, err
		}
		var out net.Conn = conn
		if secure != nil && (!first || s.TLS == TLSImplicit) {
			out = tls.Client(conn, secure)
		}
		if !first {
			out = &ftpData{Conn: out, raw: conn}
		}
		return out, nil
	}
	options = append(options, ftp.DialWithDialFunc(dial))
	fail := func(err error) (Target, error) {
		conns.Close()
		var cert *CertificateError
		if dctx.Err() != nil && !errors.As(err, &cert) {
			return nil, dctx.Err()
		}
		return nil, err
	}
	c, err := ftp.Dial(net.JoinHostPort(host, strconv.Itoa(s.Port)), options...)
	if err != nil {
		return fail(err)
	}
	if err := c.Login(s.User, s.Password); err != nil {
		return fail(fmt.Errorf("sign in: %w", err))
	}
	home, err := c.CurrentDir()
	if err != nil {
		return fail(err)
	}
	return openRemote(&ftpRemote{c: c, conns: conns, home: home, open: s.TLS == TLSNone}, g, s.Folder), nil
}

// inTheClear refuses a connection without TLS to an address outside the networks
// the admin entered for the target.
func inTheClear(networks []string, addr net.Addr) error {
	allowed, err := ssrfguard.ParseNetworks(networks)
	if err != nil {
		return err
	}
	a, err := netip.ParseAddrPort(addr.String())
	if err == nil && slices.ContainsFunc(allowed, func(n netip.Prefix) bool { return n.Contains(a.Addr().Unmap()) }) {
		return nil
	}
	return &ssrfguard.BlockedError{Address: addr.String(), Reason: "not in an allowed network, and the connection has no TLS"}
}

// refused is the code of a server that answered no, 0 for any other error.
func refused(err error) int {
	var e *textproto.Error
	if errors.As(err, &e) && e.Code >= 400 {
		return e.Code
	}
	return 0
}

// info asks for the size, as nearly every server knows it. The answer no has
// one code for a file that is not there and for one the account may not read,
// so the folder's list decides.
func (r *ftpRemote) info(name string) (entry, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.look(name)
}

func (r *ftpRemote) look(name string) (entry, error) {
	if name == "." || name == "/" {
		return entry{name: name}, nil
	}
	size, err := r.c.FileSize(name)
	if err == nil {
		return entry{name: path.Base(name), size: size, file: true}, nil
	}
	if refused(err) == 0 {
		return entry{}, err
	}
	if err := r.c.ChangeDir(name); err == nil {
		return entry{name: path.Base(name)}, r.c.ChangeDir(r.home)
	} else if refused(err) == 0 {
		return entry{}, err
	}
	list, err := r.listed(path.Dir(name))
	if err != nil {
		return entry{}, err
	}
	for _, e := range list {
		if e.name == path.Base(name) {
			return e, nil
		}
	}
	return entry{}, fs.ErrNotExist
}

func (r *ftpRemote) list(dir string) ([]entry, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.listed(dir)
}

func (r *ftpRemote) listed(dir string) ([]entry, error) {
	at := dir
	if dir == "." {
		at = ""
	}
	list, err := r.c.List(at)
	if refused(err) != 0 && dir != "." && dir != "/" {
		if _, missing := r.look(dir); errors.Is(missing, fs.ErrNotExist) {
			return nil, missing
		}
	}
	if err != nil {
		return nil, err
	}
	out := []entry{}
	for _, e := range list {
		if e.Name == "." || e.Name == ".." || e.Name == "" {
			continue
		}
		out = append(out, entry{name: e.Name, size: int64(e.Size), at: e.Time, file: e.Type == ftp.EntryTypeFile})
	}
	return out, nil
}

func (r *ftpRemote) mkdir(name string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.c.MakeDir(name)
}

func (r *ftpRemote) put(name string, in io.Reader) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return denied(r.c.Stor(name, in))
}

// denied is the server's own word about a file it did not take, without what the
// broken connection for the file adds, and names a right the account lacks and a
// full disk as a file server does.
func denied(err error) error {
	var said *textproto.Error
	if !errors.As(err, &said) || said.Code < 400 {
		return err
	}
	switch said.Code {
	case ftp.StatusFileUnavailable, ftp.StatusBadFileName:
		return fmt.Errorf("%w: %w", fs.ErrPermission, said)
	case ftp.Status452, ftp.StatusExceededStorage:
		return fmt.Errorf("the FTP server is full: %w: %w", syscall.ENOSPC, said)
	}
	return said
}

func (r *ftpRemote) get(name string, w io.Writer) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	resp, err := r.c.Retr(name)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, resp)
	return errors.Join(err, resp.Close())
}

func (r *ftpRemote) rename(from, to string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	err := r.c.Rename(from, to)
	if refused(err) == 0 {
		return err
	}
	// Some servers rename over no file: the one there makes room, and comes
	// back when that was not the reason
	old := from + ".old"
	if r.c.Rename(to, old) != nil {
		return err
	}
	if err := r.c.Rename(from, to); err != nil {
		return errors.Join(err, r.c.Rename(old, to))
	}
	return r.c.Delete(old)
}

func (r *ftpRemote) remove(name string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	err := r.c.Delete(name)
	if refused(err) == 0 {
		return err
	}
	if r.c.RemoveDir(name) == nil {
		return nil
	}
	if _, missing := r.look(name); errors.Is(missing, fs.ErrNotExist) {
		return missing
	}
	return err
}

func (r *ftpRemote) openLine() bool { return r.open }

// close says goodbye without waiting for the answer.
func (r *ftpRemote) close() error { return r.conns.Close() }
