package target

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/cloudsoda/go-smb2"
)

// smbRemote is a share on a file server: Windows, Samba, a NAS. It speaks SMB 2
// and 3, not version 1. Every message is signed, and the password itself is
// never sent.
type smbRemote struct {
	conn  net.Conn
	share *smb2.Share
}

func openSMB(ctx context.Context, s Settings, o Options) (t Target, err error) {
	pol, err := policy(s, o)
	if err != nil {
		return nil, err
	}
	addr := net.JoinHostPort(strings.Trim(s.Host, "[]"), strconv.Itoa(s.Port))
	dctx, cancel := context.WithTimeout(ctx, o.Timeout)
	defer cancel()
	raw, err := pol.Dialer(o.Timeout).DialContext(dctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	g := newGuard(raw)
	stop := context.AfterFunc(dctx, func() { raw.Close() })
	defer stop()
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("target: the server sent an answer that does not read (%v)", p)
		}
		if err == nil {
			return
		}
		raw.Close()
		if t = nil; dctx.Err() != nil {
			err = dctx.Err()
		}
	}()
	d := &smb2.Dialer{
		Negotiator: smb2.Negotiator{RequireMessageSigning: true},
		Initiator:  &smb2.NTLMInitiator{User: s.User, Password: s.Password, Domain: s.Domain},
	}
	session, err := d.DialConn(dctx, heardConn{raw, &g.heard}, addr)
	if err != nil {
		return nil, fmt.Errorf("sign in: %w", err)
	}
	share, err := session.WithContext(dctx).Mount(s.Share)
	if err != nil {
		return nil, fmt.Errorf("open the share %q: %w", s.Share, err)
	}
	return openRemote(&smbRemote{raw, share}, g, strings.Trim(strings.ReplaceAll(s.Folder, `\`, "/"), "/")), nil
}

func (r *smbRemote) info(name string) (entry, error) {
	i, err := r.share.Stat(name)
	if err != nil {
		return entry{}, err
	}
	return smbEntry(i), nil
}

func smbEntry(i fs.FileInfo) entry {
	return entry{name: i.Name(), size: i.Size(), at: i.ModTime(), file: i.Mode().IsRegular()}
}

func (r *smbRemote) list(dir string) ([]entry, error) {
	list, err := r.share.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	out := make([]entry, 0, len(list))
	for _, i := range list {
		out = append(out, smbEntry(i))
	}
	return out, nil
}

func (r *smbRemote) mkdir(name string) error { return r.share.Mkdir(name, 0o750) }

func (r *smbRemote) put(name string, in io.Reader) error {
	f, err := r.share.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o640)
	if err != nil {
		return err
	}
	_, err = f.ReadFrom(in)
	return errors.Join(err, f.Close())
}

func (r *smbRemote) get(name string, w io.Writer) error {
	f, err := r.share.Open(name)
	if err != nil {
		return err
	}
	_, err = f.WriteTo(w)
	return errors.Join(err, f.Close())
}

func (r *smbRemote) rename(from, to string) error { return r.share.Rename(from, to) }
func (r *smbRemote) remove(name string) error     { return r.share.Remove(name) }

// close ends the connection, and the server the session with it: a proper
// goodbye waits for a server that may not answer.
func (r *smbRemote) close() error {
	_ = r.conn.SetDeadline(time.Now())
	return r.conn.Close()
}
