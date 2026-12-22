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
	"sort"
	"strconv"
	"strings"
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

func parseHostKey(line string) (ssh.PublicKey, error) {
	key, _, _, _, err := ssh.ParseAuthorizedKey([]byte(strings.TrimSpace(line)))
	return key, err
}

// sftpTarget is a folder on an SFTP server.
type sftpTarget struct {
	conn   *ssh.Client
	client *sftp.Client
	dir    string
	names  *regexp.Regexp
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
	var trusted ssh.PublicKey
	if s.HostKey != "" {
		if trusted, err = parseHostKey(s.HostKey); err != nil {
			return nil, bad("host_key", "not a public key")
		}
	}
	cfg := &ssh.ClientConfig{
		User: s.User,
		Auth: auth,
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			if trusted != nil && bytes.Equal(trusted.Marshal(), key.Marshal()) {
				return nil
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
	// A server that accepts the connection and then says nothing ends here
	_ = raw.SetDeadline(time.Now().Add(o.Timeout))
	c, chans, reqs, err := ssh.NewClientConn(raw, addr, cfg)
	if err != nil {
		raw.Close()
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
		return nil, err
	}
	_ = raw.SetDeadline(time.Time{})
	dir := s.Folder
	if dir == "" {
		dir = "."
	}
	return &sftpTarget{conn: conn, client: client, dir: dir}, nil
}

func (t *sftpTarget) Put(ctx context.Context, name, local string) error {
	if !validName(t.names, name) {
		return fmt.Errorf("target: %q is not a name this target takes", name)
	}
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
	entries, err := t.client.ReadDir(t.dir)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, os.ErrNotExist) {
		return []Object{}, nil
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
	f, err := t.client.Open(path.Join(t.dir, name))
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteTo(w)
	return err
}

func (t *sftpTarget) Delete(ctx context.Context, name string) error {
	if !validName(t.names, name) {
		return fmt.Errorf("target: %q is not a name this target takes", name)
	}
	// What a copy that was cut off left goes too
	_ = t.client.Remove(path.Join(t.dir, "."+name+".partial"))
	return t.client.Remove(path.Join(t.dir, name))
}

// Close ends the connection first: the client's own Close waits for the
// server to end its side, which a broken one never does.
func (t *sftpTarget) Close() error {
	err := t.conn.Close()
	t.client.Close()
	return err
}
