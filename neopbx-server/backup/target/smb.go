package target

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"time"

	"github.com/cloudsoda/go-smb2"
)

// smbRemote is a share on a file server: Windows, Samba, a NAS. It speaks SMB 2
// and 3, not version 1. Every message is signed, and the password itself is
// never sent. It runs in a process of its own (smb_process.go).
type smbRemote struct {
	conn  net.Conn
	share *smb2.Share
	// open: the files can be read on the way, as in SMB 2 or with a server that
	// can't encrypt
	open bool
}

// errOldServer is a server that hangs up instead of an answer.
var errOldServer = errors.New("the file server ended the connection before the sign-in. One that knows only SMB 1 does that: turn on SMB 2 or 3 there")

// notAs is a server that opened a session, but not for the person: a guest's,
// where anybody could answer in the server's place.
func notAs(user string) error {
	return fmt.Errorf("the file server did not accept the sign-in as %s. It opened a session for a guest instead, which NeoPBX does not use: check the user name and the password", user)
}

// signIn opens a share over a connection that is there.
func signIn(ctx context.Context, conn net.Conn, s smbOrder) (*smbRemote, error) {
	d := &smb2.Dialer{
		Negotiator: smb2.Negotiator{RequireMessageSigning: true},
		Initiator:  &smb2.NTLMInitiator{User: s.User, Password: s.Password, Domain: s.Domain},
	}
	session, err := d.DialConn(ctx, conn, s.Address)
	var line *smb2.TransportError
	if errors.As(err, &line) && ctx.Err() == nil {
		// So does a server that finds no version it knows in the first message
		return nil, errOldServer
	}
	if errors.Is(err, smb2.ErrNotSigned) {
		return nil, notAs(s.User)
	}
	if err != nil {
		return nil, fmt.Errorf("sign in: %w", err)
	}
	share, err := session.WithContext(ctx).Mount(s.Share)
	if err != nil {
		return nil, fmt.Errorf("open the share %q: %w", s.Share, err)
	}
	return &smbRemote{conn, share, !session.Encrypted()}, nil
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
