package target

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/netip"
	"os"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"github.com/neodeskapp/neopbx/neopbx-server/console/ssrfguard"
)

// policy is the ssrfguard policy of a target's settings.
func policy(s Settings, o Options) (ssrfguard.Policy, error) {
	nets, err := ssrfguard.ParseNetworks(s.AllowedNetworks)
	if err != nil {
		return ssrfguard.Policy{}, err
	}
	if o.AllowLoopback {
		nets = append(nets, netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("::1/128"))
	}
	return ssrfguard.Policy{Allowed: nets}, nil
}

func parsePrivateKey(pemText string) (ssh.Signer, error) {
	return ssh.ParsePrivateKey([]byte(pemText))
}

// parseHostKeys reads the trusted host keys, one a line: a server has one
// of each kind.
func parseHostKeys(lines string) ([]ssh.PublicKey, error) {
	var keys []ssh.PublicKey
	rest := []byte(strings.TrimSpace(lines))
	for {
		key, _, _, next, err := ssh.ParseAuthorizedKey(rest)
		if err != nil && len(keys) == 0 {
			return nil, err
		}
		if err != nil {
			return keys, nil
		}
		keys = append(keys, key)
		rest = next
	}
}

// checkHostKeys refuses a list with a line that is no key, so nobody takes
// a key for trusted that the target does not read. Comments may stand in
// it, and the names before a key as ssh-keyscan prints them.
func checkHostKeys(lines string) error {
	n := 0
	for line := range strings.Lines(lines) {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' {
			continue
		}
		if _, err := parseHostKeys(line); err != nil {
			return err
		}
		n++
	}
	if n == 0 {
		return errors.New("no key")
	}
	return nil
}

// HostKeyFingerprints are the SHA256 fingerprints of the trusted host keys,
// for the audit log.
func (s Settings) HostKeyFingerprints() []string {
	out := []string{}
	keys, _ := parseHostKeys(s.HostKey)
	for _, k := range keys {
		out = append(out, ssh.FingerprintSHA256(k))
	}
	return out
}

// hostKeyAlgorithms asks a server for the kinds of the trusted keys first.
// A server shows one of its keys, the first kind the client asks for, so
// without this it may show a valid key nobody compared. The other kinds
// follow, so a server without a trusted key still names the one it has and
// the callback refuses it. Certificates are asked for only when one is
// trusted, because no authority is checked.
func hostKeyAlgorithms(trusted []ssh.PublicKey) []string {
	var first []string
	for _, k := range trusted {
		switch k.Type() {
		case ssh.KeyAlgoRSA:
			first = append(first, ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSA)
		case ssh.CertAlgoRSAv01:
			first = append(first, ssh.CertAlgoRSASHA256v01, ssh.CertAlgoRSASHA512v01, ssh.CertAlgoRSAv01)
		default:
			first = append(first, k.Type())
		}
	}
	// ssh-rsa last, for old servers that sign with nothing newer
	out := []string{}
	for _, a := range append(append(first, ssh.SupportedAlgorithms().HostKeys...), ssh.KeyAlgoRSA) {
		if slices.Contains(out, a) || strings.Contains(a, "-cert-v01@") && !slices.Contains(first, a) {
			continue
		}
		out = append(out, a)
	}
	return out
}

// sftpTarget is a folder on an SFTP server.
type sftpTarget struct {
	conn   *ssh.Client
	client *sftp.Client
	dir    string
	names  *regexp.Regexp
	// heard is when the server last sent something, silence how long it may
	// send nothing (endWith)
	heard   *atomic.Int64
	silence time.Duration
	// grace is the time a Put or Get has to end by itself once its context has
	grace time.Duration
	// writing counts the Gets that wait for whoever takes the file
	writing atomic.Int32
}

func openSFTP(ctx context.Context, s Settings, o Options) (Target, error) {
	pol, err := policy(s, o)
	if err != nil {
		return nil, err
	}
	var auth []ssh.AuthMethod
	if s.PrivateKey != "" {
		signer, err := parsePrivateKey(s.PrivateKey)
		if err != nil {
			return nil, bad("private_key", "not an unencrypted private key")
		}
		auth = append(auth, ssh.PublicKeys(signer))
	}
	if s.Password != "" {
		auth = append(auth, ssh.Password(s.Password))
	}
	var trusted []ssh.PublicKey
	if s.HostKey != "" {
		if trusted, err = parseHostKeys(s.HostKey); err != nil {
			return nil, bad("host_key", "not a public key")
		}
	}
	cfg := &ssh.ClientConfig{
		User:              s.User,
		Auth:              auth,
		HostKeyAlgorithms: hostKeyAlgorithms(trusted),
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			for _, k := range trusted {
				if bytes.Equal(k.Marshal(), key.Marshal()) {
					return nil
				}
			}
			return &HostKeyError{
				Presented:   strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))),
				Fingerprint: ssh.FingerprintSHA256(key),
			}
		},
		Timeout: o.Timeout,
	}
	addr := net.JoinHostPort(strings.Trim(s.Host, "[]"), strconv.Itoa(s.Port))
	dctx, cancel := context.WithTimeout(ctx, o.Timeout)
	defer cancel()
	raw, err := pol.Dialer(o.Timeout).DialContext(dctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	heard := &atomic.Int64{}
	// Neither the handshake nor the start of SFTP takes a context: closing
	// the connection ends both when the server does not answer
	stop := context.AfterFunc(dctx, func() { raw.Close() })
	defer stop()
	c, chans, reqs, err := ssh.NewClientConn(heardConn{raw, heard}, addr, cfg)
	if err != nil {
		raw.Close()
		if dctx.Err() != nil {
			return nil, dctx.Err()
		}
		var hk *HostKeyError
		if errors.As(err, &hk) {
			return nil, hk
		}
		return nil, err
	}
	conn := ssh.NewClient(c, chans, reqs)
	client, err := sftp.NewClient(conn)
	if err != nil {
		conn.Close()
		if dctx.Err() != nil {
			return nil, dctx.Err()
		}
		return nil, err
	}
	dir := s.Folder
	if dir == "" {
		dir = "."
	}
	return &sftpTarget{conn: conn, client: client, dir: dir, heard: heard, silence: maxSilence, grace: sftpGrace}, nil
}

func (t *sftpTarget) Put(ctx context.Context, name, local string) error {
	if !validName(t.names, name) {
		return fmt.Errorf("target: %q is not a name this target takes", name)
	}
	// With time to remove the half file when the server still answers
	defer t.endAfter(ctx, t.grace)()
	err := t.put(ctx, name, local)
	if err != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func (t *sftpTarget) put(ctx context.Context, name, local string) error {
	if err := t.client.MkdirAll(t.dir); err != nil {
		return err
	}
	in, err := os.Open(local)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := path.Join(t.dir, "."+name+".partial")
	out, err := t.client.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
	if err != nil {
		return err
	}
	if _, err := out.ReadFrom(contextReader{ctx, in}); err != nil {
		out.Close()
		_ = t.client.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = t.client.Remove(tmp)
		return err
	}
	final := path.Join(t.dir, name)
	if err := t.client.PosixRename(tmp, final); err != nil {
		// Servers without the posix-rename extension refuse a rename over
		// a file; a backup's name is new, so the plain rename works.
		if err2 := t.client.Rename(tmp, final); err2 != nil {
			_ = t.client.Remove(tmp)
			return err2
		}
	}
	return nil
}

func (t *sftpTarget) List(ctx context.Context) ([]Object, error) {
	defer t.endWith(ctx)()
	entries, err := t.client.ReadDir(t.dir)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, os.ErrNotExist) {
		return []Object{}, nil
	}
	if err != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, err
	}
	out := []Object{}
	for _, e := range entries {
		if !e.Mode().IsRegular() || !validName(t.names, e.Name()) {
			continue
		}
		out = append(out, Object{Name: e.Name(), SizeBytes: e.Size(), ModifiedAt: e.ModTime().UTC()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name > out[j].Name })
	return out, nil
}

func (t *sftpTarget) Get(ctx context.Context, name string, w io.Writer) error {
	if !validName(t.names, name) {
		return fmt.Errorf("target: %q is not a name this target takes", name)
	}
	defer t.endAfter(ctx, t.grace)()
	f, err := t.client.Open(path.Join(t.dir, name))
	if err == nil {
		defer f.Close()
		_, err = f.WriteTo(taker{w, t})
	}
	if err != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func (t *sftpTarget) Delete(ctx context.Context, name string) error {
	if !validName(t.names, name) {
		return fmt.Errorf("target: %q is not a name this target takes", name)
	}
	defer t.endWith(ctx)()
	// What a copy that was cut off left goes too
	_ = t.client.Remove(path.Join(t.dir, "."+name+".partial"))
	err := t.client.Remove(path.Join(t.dir, name))
	if err != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func (t *sftpTarget) Has(ctx context.Context, name string) (int64, bool, error) {
	defer t.endWith(ctx)()
	return has(t.client.Stat(path.Join(t.dir, name)))
}

func (t *sftpTarget) Mark(ctx context.Context) error {
	defer t.endWith(ctx)()
	name, flags := path.Join(t.dir, Marker), os.O_WRONLY|os.O_CREATE|os.O_TRUNC
	f, err := t.client.OpenFile(name, flags)
	if errors.Is(err, fs.ErrPermission) && t.client.Remove(name) == nil {
		// The empty one of an admin who made it as another account
		f, err = t.client.OpenFile(name, flags)
	}
	if err != nil {
		return err
	}
	_, err = f.Write([]byte(markerText))
	return errors.Join(err, f.Close())
}

func (t *sftpTarget) Holds(ctx context.Context) (bool, error) {
	defer t.endWith(ctx)()
	entries, err := t.client.ReadDir(t.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return len(entries) > 0, err
}

// maxSilence is how long an SFTP server or S3 storage may stand still while a
// request waits for it. Every block of a file counts, so also a slow line is
// not silent that long.
const maxSilence = 5 * time.Minute

// sftpGrace is how long a Put whose context ended may take to remove its half
// file, and a Get to notice that nobody reads on. The connection then stays for
// the next file.
const sftpGrace = 5 * time.Second

// endWith closes the connection when ctx ends or the server falls silent,
// until the function it answers is called: a request takes no context, and one
// the server does not answer waits for ever.
func (t *sftpTarget) endWith(ctx context.Context) func() { return t.endAfter(ctx, 0) }

// endAfter is endWith with some time for a last request once ctx has ended.
func (t *sftpTarget) endAfter(ctx context.Context, grace time.Duration) func() {
	done := make(chan struct{})
	start := time.Now()
	go func() {
		look := time.NewTicker(t.silence / 10)
		defer look.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				select {
				case <-done:
				case <-time.After(grace):
				}
				// Both can be there at once: what ended keeps the connection
				select {
				case <-done:
				default:
					t.conn.Close()
				}
				return
			case <-look.C:
				if t.writing.Load() == 0 && time.Since(start) > t.silence && time.Since(time.Unix(0, t.heard.Load())) > t.silence {
					t.conn.Close()
					return
				}
			}
		}
	}()
	return func() { close(done) }
}

// taker is where a Get writes to. The server has nothing to send while it is
// slow, so that time does not count as silence.
type taker struct {
	io.Writer
	t *sftpTarget
}

func (w taker) Write(p []byte) (int, error) {
	w.t.writing.Add(1)
	defer func() {
		w.t.heard.Store(time.Now().UnixNano())
		w.t.writing.Add(-1)
	}()
	return w.Writer.Write(p)
}

// heardConn notes when the server last sent something.
type heardConn struct {
	net.Conn
	at *atomic.Int64
}

func (c heardConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 {
		c.at.Store(time.Now().UnixNano())
	}
	return n, err
}

// Close ends the connection first: the client's own Close waits for the
// server to end its side, which a broken one never does.
func (t *sftpTarget) Close() error {
	err := t.conn.Close()
	t.client.Close()
	return err
}
