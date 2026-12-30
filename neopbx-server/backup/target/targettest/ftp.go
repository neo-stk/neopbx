package targettest

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"fmt"
	"io"
	"math/big"
	"net"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
)

// FTPServer is an FTP server on a folder, with one account.
type FTPServer struct {
	Settings target.Settings
	// Fingerprint is the SHA-256 of its certificate.
	Fingerprint string
	// Before may answer a command in the server's place: with an answer, or
	// with "drop" for the end of the connection. A STOR answered with "cut"
	// keeps the first half of the file and says that all is well.
	Before func(command, arg string) string
	// NoList leaves out the list for machines (MLSD), as vsftpd does.
	NoList bool
	// Slow is how long it waits before it reads a file. It sends something of
	// its own first, as OpenSSL does with the ticket for the next session.
	Slow time.Duration
	// Resumed counts the connections for files that took up the TLS session.
	Resumed atomic.Int32

	root string
}

// FTP starts an FTP server whose account starts in the folder root, and answers
// the settings of a target on it, encrypted as mode says, with its certificate
// trusted.
func FTP(t *testing.T, root, mode string) *FTPServer {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	about := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "nas.fernhill.example"}, NotBefore: time.Now().Add(-time.Hour),
		NotAfter: time.Now().Add(time.Hour), IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}}
	der, err := x509.CreateCertificate(rand.Reader, about, about, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	sum := sha256.Sum256(der)
	s := &FTPServer{Fingerprint: hex.EncodeToString(sum[:]), root: root}
	s.Settings = target.Settings{Kind: target.KindFTP, Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, User: "backup", Password: "secret",
		TLS: mode, HostKey: s.Fingerprint, AllowedNetworks: []string{"127.0.0.1"}}
	cfg := &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go s.serve(conn, cfg, mode)
		}
	}()
	return s
}

func (s *FTPServer) serve(conn net.Conn, cfg *tls.Config, mode string) {
	defer func() { conn.Close() }()
	if mode == target.TLSImplicit {
		conn = tls.Server(conn, cfg)
	}
	in := bufio.NewReader(conn)
	say := func(format string, a ...any) { fmt.Fprintf(conn, format+"\r\n", a...) }
	var data net.Listener
	defer func() {
		if data != nil {
			data.Close()
		}
	}()
	at, from, user, signedIn, secure, private := "/", "", "", false, mode == target.TLSImplicit, false
	full := func(name string) (shown, local string) {
		if !strings.HasPrefix(name, "/") {
			name = at + "/" + name
		}
		shown = path.Clean(name)
		return shown, filepath.Join(s.root, filepath.FromSlash(shown))
	}
	done := func(err error, code int, text string) {
		if err != nil {
			say("550 No.")
		} else {
			say("%d %s", code, text)
		}
	}
	// with opens the connection for a file, which the client starts
	with := func(fn func(net.Conn) error) {
		if data == nil {
			say("425 Use EPSV first.")
			return
		}
		say("150 Here it comes.")
		_ = data.(*net.TCPListener).SetDeadline(time.Now().Add(10 * time.Second))
		c, err := data.Accept()
		data.Close()
		data = nil
		if err != nil {
			say("425 No connection.")
			return
		}
		if private {
			t := tls.Server(c, cfg)
			_ = c.SetDeadline(time.Now().Add(5 * time.Second))
			if err := t.Handshake(); err != nil {
				c.Close()
				say("522 The connection for the file has no TLS.")
				return
			}
			_ = c.SetDeadline(time.Time{})
			if t.ConnectionState().DidResume {
				s.Resumed.Add(1)
			}
			c = t
		}
		err = fn(c)
		c.Close()
		if err != nil {
			say("426 Cut off.")
		} else {
			say("226 Done.")
		}
	}
	say("220 Test")
	for {
		line, err := in.ReadString('\n')
		if err != nil {
			return
		}
		cmd, arg, _ := strings.Cut(strings.TrimRight(line, "\r\n"), " ")
		cmd = strings.ToUpper(cmd)
		answer := ""
		if s.Before != nil {
			answer = s.Before(cmd, arg)
		}
		if answer == "drop" {
			return
		}
		if answer != "" && answer != "cut" {
			say("%s", answer)
			continue
		}
		if !signedIn && !strings.Contains(" AUTH USER PASS PBSZ PROT FEAT QUIT ", " "+cmd+" ") {
			say("530 Sign in first.")
			continue
		}
		shown, local := full(arg)
		switch cmd {
		case "AUTH":
			if mode != target.TLSExplicit {
				say("502 No TLS.")
				continue
			}
			say("234 Go on.")
			conn = tls.Server(conn, cfg)
			in, secure = bufio.NewReader(conn), true
		case "USER":
			user = arg
			if mode != target.TLSNone && !secure {
				say("530 Not without TLS.")
				continue
			}
			say("331 Password?")
		case "PASS":
			if signedIn = user == "backup" && arg == "secret"; signedIn {
				say("230 Welcome.")
			} else {
				say("530 Wrong user or password.")
			}
		case "FEAT":
			if s.NoList {
				say("211-Features:\r\n SIZE\r\n211 End")
			} else {
				say("211-Features:\r\n SIZE\r\n MLST type*;size*;modify*;\r\n211 End")
			}
		case "PBSZ", "TYPE", "OPTS":
			say("200 Fine.")
		case "PROT":
			private = arg == "P"
			say("200 Fine.")
		case "PWD":
			say("257 %q", at)
		case "CWD":
			info, err := os.Stat(local)
			if err == nil && !info.IsDir() {
				err = os.ErrInvalid
			}
			if err == nil {
				at = shown
			}
			done(err, 250, "There.")
		case "SIZE":
			info, err := os.Stat(local)
			if err == nil && info.IsDir() {
				err = os.ErrInvalid
			}
			if err != nil {
				say("550 No.")
			} else {
				say("213 %d", info.Size())
			}
		case "EPSV":
			if data != nil {
				data.Close()
			}
			if data, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
				return
			}
			say("229 Entering (|||%d|)", data.Addr().(*net.TCPAddr).Port)
		case "MLSD", "LIST":
			if arg == "" {
				_, local = full(".")
			}
			list, err := os.ReadDir(local)
			if err != nil {
				say("550 No.")
				continue
			}
			with(func(c net.Conn) error {
				for _, e := range list {
					info, err := e.Info()
					if err != nil {
						continue
					}
					if cmd == "MLSD" {
						fmt.Fprintf(c, "type=%s;size=%d;modify=%s; %s\r\n", map[bool]string{true: "dir", false: "file"}[e.IsDir()], info.Size(), info.ModTime().UTC().Format("20060102150405"), e.Name())
					} else if !strings.HasPrefix(e.Name(), ".") {
						fmt.Fprintf(c, "%s 1 backup backup %d %s %s\r\n", map[bool]string{true: "drwxr-x---", false: "-rw-r-----"}[e.IsDir()], info.Size(), info.ModTime().UTC().Format("Jan _2 15:04"), e.Name())
					}
				}
				return nil
			})
		case "STOR":
			f, err := os.Create(local)
			if err != nil {
				say("553 No.")
				continue
			}
			with(func(c net.Conn) error {
				defer f.Close()
				if s.Slow > 0 {
					_, _ = c.Write([]byte("ticket"))
					time.Sleep(s.Slow)
				}
				n, err := io.Copy(f, c)
				if err == nil && answer == "cut" {
					err = f.Truncate(n / 2)
				}
				return err
			})
		case "RETR":
			f, err := os.Open(local)
			if err != nil {
				say("550 No.")
				continue
			}
			with(func(c net.Conn) error {
				defer f.Close()
				if answer == "cut" {
					_, err := io.CopyN(c, f, 3)
					return err
				}
				_, err := io.Copy(c, f)
				return err
			})
		case "RNFR":
			from = local
			_, err := os.Stat(local)
			done(err, 350, "To what?")
		case "RNTO":
			done(os.Rename(from, local), 250, "Renamed.")
		case "DELE":
			info, err := os.Stat(local)
			if err == nil && info.IsDir() {
				err = os.ErrInvalid
			}
			if err == nil {
				err = os.Remove(local)
			}
			done(err, 250, "Gone.")
		case "MKD":
			done(os.Mkdir(local, 0o750), 257, "Made.")
		case "RMD":
			done(os.Remove(local), 250, "Gone.")
		case "QUIT":
			say("221 Bye.")
			return
		default:
			say("502 Not here.")
		}
	}
}
