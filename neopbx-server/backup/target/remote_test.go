package target_test

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target/targettest"
	"github.com/neodeskapp/neopbx/neopbx-server/console/ssrfguard"
)

// The SMB client is this program again
func TestMain(m *testing.M) {
	target.MaybeSMB()
	os.Exit(m.Run())
}

const (
	older = "neopbx-20261204-020000-scheduled-0a1b2c.tar"
	newer = "neopbx-20261205-020000-scheduled-3d4e5f.tar"
)

func localFile(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "b.tar")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func open(t *testing.T, s target.Settings) target.Files {
	t.Helper()
	if err := s.Check("/var/lib/neopbx/backups"); err != nil {
		t.Fatal(err)
	}
	tg, err := target.OpenBackups(t.Context(), s, target.Options{Timeout: 10 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tg.Close() })
	return tg
}

// round is what a target has to do, on any server.
func round(t *testing.T, s target.Settings) {
	t.Helper()
	ctx := t.Context()
	s.Folder = strings.Trim(s.Folder+"/a b/pbx", "/")
	tg := open(t, s)
	start := time.Now()
	if list, err := tg.List(ctx); err != nil || len(list) != 0 {
		t.Fatalf("the list of a folder that is not there yet: %v %v", list, err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("that took %s", d)
	}
	if err := tg.Try(ctx); err != nil {
		t.Fatalf("try: %v", err)
	}
	if holds, err := tg.Holds(ctx); err != nil || holds {
		t.Errorf("after the try something is there: %v %v", holds, err)
	}
	if _, there, err := tg.Has(ctx, older); err != nil || there {
		t.Errorf("a copy nobody made is there: %v %v", there, err)
	}
	large := strings.Repeat("0123456789abcdef", 200_000)
	for name, content := range map[string]string{older: "first", newer: large} {
		if err := tg.Put(ctx, name, localFile(t, content)); err != nil {
			t.Fatalf("put: %v", err)
		}
	}
	// Once more, as after a copy nobody noted
	if err := tg.Put(ctx, older, localFile(t, "first again")); err != nil {
		t.Errorf("put over a copy: %v", err)
	}
	if err := tg.Mark(ctx); err != nil {
		t.Errorf("mark: %v", err)
	}
	if size, there, err := tg.Has(ctx, target.Marker); err != nil || !there || size == 0 {
		t.Errorf("the marker: %d %v %v", size, there, err)
	}
	list, err := tg.List(ctx)
	if err != nil || len(list) != 2 || list[0].Name != newer || list[1].Name != older || list[0].SizeBytes != int64(len(large)) {
		t.Fatalf("list %+v %v", list, err)
	}
	if d := time.Since(list[0].ModifiedAt).Abs(); d > 25*time.Hour {
		t.Errorf("made at %s", list[0].ModifiedAt)
	}
	for name, want := range map[string]string{older: "first again", newer: large} {
		var got bytes.Buffer
		if err := tg.Get(ctx, name, &got); err != nil || got.String() != want {
			t.Errorf("get: %d bytes of %d, %v", got.Len(), len(want), err)
		}
	}
	if err := tg.Delete(ctx, older); err != nil {
		t.Fatal(err)
	}
	if err := tg.Get(ctx, older, &bytes.Buffer{}); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("get of one that is gone: %v", err)
	}
	if err := tg.Delete(ctx, older); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("delete of one that is gone: %v", err)
	}
	if err := tg.Put(ctx, "../escape.tar", localFile(t, "x")); err == nil {
		t.Error("a name outside the backups' was taken")
	}
	// The next file goes over the same connection
	if err := tg.Delete(ctx, newer); err != nil {
		t.Error(err)
	}
}

func TestFTPTarget(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{target.TLSExplicit, target.TLSImplicit, target.TLSNone} {
		for name, noList := range map[string]bool{"": false, " without MLSD": true} {
			t.Run(mode+name, func(t *testing.T) {
				srv := targettest.FTP(t, t.TempDir(), mode)
				srv.NoList = noList
				round(t, srv.Settings)
				// Servers such as vsftpd take no file from another session
				if n := srv.Resumed.Load(); mode != target.TLSNone && n == 0 {
					t.Error("no file went in the TLS session of the commands")
				}
			})
		}
	}
}

// A certificate nobody vouches for is named with its fingerprint before the
// password goes out, and is good once an admin trusts it.
func TestFTPTakesOnlyACertificateSomebodyVouchesFor(t *testing.T) {
	t.Parallel()
	srv := targettest.FTP(t, t.TempDir(), target.TLSExplicit)
	var asked atomic.Bool
	srv.Before = func(cmd, _ string) string {
		if cmd == "USER" || cmd == "PASS" {
			asked.Store(true)
		}
		return ""
	}
	s := srv.Settings
	for _, trusted := range []string{"", strings.Repeat("ab", 32)} {
		s.HostKey = trusted
		_, err := target.Open(t.Context(), s, target.Options{Timeout: 5 * time.Second})
		var cert *target.CertificateError
		if !errors.As(err, &cert) || strings.ToLower(strings.ReplaceAll(cert.Fingerprint, ":", "")) != srv.Fingerprint {
			t.Fatalf("trusting %q: %v", trusted, err)
		}
		if asked.Load() {
			t.Fatal("the name or the password went out")
		}
		s.HostKey = "sha256 Fingerprint=" + cert.Fingerprint + "\n"
		open(t, s)
		asked.Store(false)
	}
}

// Without TLS the password goes in the clear: only into a network the admin
// allowed, and not at all to a server that says it has no TLS.
func TestFTPKeepsThePasswordFromAnOpenLine(t *testing.T) {
	t.Parallel()
	srv := targettest.FTP(t, t.TempDir(), target.TLSNone)
	var signIns atomic.Int32
	srv.Before = func(cmd, _ string) string {
		if cmd == "USER" || cmd == "PASS" {
			signIns.Add(1)
		}
		return ""
	}
	s := srv.Settings
	s.TLS = target.TLSExplicit
	if _, err := target.Open(t.Context(), s, target.Options{}); err == nil || signIns.Load() != 0 {
		t.Errorf("signed in without TLS: %v", err)
	}
	s.TLS, s.AllowedNetworks = target.TLSNone, nil
	var field *target.SettingsError
	if err := s.Check(""); !errors.As(err, &field) || field.Field != "tls" {
		t.Errorf("no TLS and no network: %v", err)
	}
	s.AllowedNetworks = []string{"192.0.2.0/24"}
	// The server may reach the address, as it may a public one
	if _, err := target.Open(t.Context(), s, target.Options{AllowLoopback: true}); !errors.Is(err, ssrfguard.ErrBlocked) || signIns.Load() != 0 {
		t.Errorf("outside the allowed network: %v", err)
	}
}

// A server that is slow to read still gets the end of a file: over TLS it has
// sent something of its own that nobody waits for.
func TestAnFTPServerThatReadsLateGetsTheWholeFile(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{target.TLSExplicit, target.TLSNone} {
		srv := targettest.FTP(t, t.TempDir(), mode)
		srv.Slow = 200 * time.Millisecond
		if err := open(t, srv.Settings).Put(t.Context(), older, localFile(t, strings.Repeat("all of it waits on the way ", 40_000))); err != nil {
			t.Errorf("%s: %v", mode, err)
		}
	}
}

// Half a file is not a copy, whatever the server says of it.
func TestFTPNoticesAFileThatWasCutOff(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	srv := targettest.FTP(t, dir, target.TLSExplicit)
	tg := open(t, srv.Settings)
	if err := tg.Put(t.Context(), older, localFile(t, "a whole backup")); err != nil {
		t.Fatal(err)
	}
	cut := ""
	srv.Before = func(cmd, _ string) string {
		if cmd == cut {
			return "cut"
		}
		return ""
	}
	cut = "STOR"
	if err := tg.Put(t.Context(), newer, localFile(t, "another whole backup")); err == nil {
		t.Error("half a copy counts")
	}
	cut = "RETR"
	if err := tg.Get(t.Context(), older, &bytes.Buffer{}); err == nil {
		t.Error("half a backup came back without an error")
	}
	if left, _ := os.ReadDir(dir); len(left) != 1 {
		t.Errorf("on the server: %v", left)
	}
}

// A server that renames over no file still takes a copy again, and one that
// refuses the new name keeps the copy it had.
func TestFTPReplacesACopyWhereARenameDoesNot(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	srv := targettest.FTP(t, dir, target.TLSExplicit)
	tg := open(t, srv.Settings)
	put := func(content string) error { return tg.Put(t.Context(), older, localFile(t, content)) }
	if err := put("old"); err != nil {
		t.Fatal(err)
	}
	never := false
	srv.Before = func(cmd, arg string) string {
		if _, err := os.Stat(filepath.Join(dir, arg)); cmd == "RNTO" && arg == older && (err == nil || never) {
			return "553 There is one."
		}
		return ""
	}
	if err := put("new"); err != nil {
		t.Error(err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, older)); string(got) != "new" {
		t.Errorf("the copy is %q", got)
	}
	if err := os.WriteFile(filepath.Join(dir, older), []byte("kept"), 0o600); err != nil {
		t.Fatal(err)
	}
	srv.Before = func(cmd, arg string) string {
		if cmd == "RNTO" && arg == older {
			if never = !never; never {
				return "553 No."
			}
		}
		if cmd == "RNFR" && strings.HasSuffix(arg, ".partial") && never {
			return "553 No."
		}
		return ""
	}
	if err := put("refused"); err == nil {
		t.Error("the refused name counts")
	}
	if got, _ := os.ReadFile(filepath.Join(dir, older)); string(got) != "kept" {
		t.Errorf("the copy before is %q", got)
	}
}

func TestAnFTPServerThatHangsHoldsNobody(t *testing.T) {
	t.Parallel()
	srv := targettest.FTP(t, t.TempDir(), target.TLSExplicit)
	tg := open(t, srv.Settings)
	hang := make(chan struct{})
	t.Cleanup(func() { close(hang) })
	srv.Before = func(cmd, _ string) string { <-hang; return "drop" }
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := tg.List(ctx); !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 5*time.Second {
		t.Errorf("the list ended after %s with %v", time.Since(start), err)
	}
}

// Whatever a server at the address of a share sends, only the target fails. A
// packet that is too short ended other programs with this protocol.
func TestAnSMBServerThatSpeaksNonsenseHarmsNothing(t *testing.T) {
	t.Parallel()
	header := append([]byte("\xfeSMB\x40\x00"), make([]byte, 58)...)
	next := bytes.Clone(header)
	next[20], next[21] = 0xff, 0xff
	answers := [][]byte{next, append(bytes.Clone(header), 0x41, 0), append(bytes.Clone(header), bytes.Repeat([]byte{0xff}, 64)...), []byte("HTTP/1.1 400")}
	for n := range 64 {
		answers = append(answers, header[:n])
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	next1 := make(chan []byte, 1)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				_, _ = c.Read(make([]byte, 4096))
				a := <-next1
				_, _ = c.Write(append([]byte{0, 0, byte(len(a) >> 8), byte(len(a))}, a...))
				time.Sleep(20 * time.Millisecond)
			}()
		}
	}()
	s := target.Settings{Kind: target.KindSMB, Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, Share: "Backups", User: "backup", Password: "secret", AllowedNetworks: []string{"127.0.0.1"}}
	for _, a := range answers {
		next1 <- a
		if _, err := target.Open(t.Context(), s, target.Options{Timeout: 2 * time.Second}); err == nil {
			t.Errorf("% x was taken for a sign-in", a)
		}
	}
}

// A server that knows only SMB 1 hangs up at the first message, as it offers
// none that is as old.
func TestAnOldSMBServerIsNamed(t *testing.T) {
	t.Parallel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_, _ = c.Read(make([]byte, 4096))
			c.Close()
		}
	}()
	s := target.Settings{Kind: target.KindSMB, Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, Share: "Backups", User: "backup", Password: "secret", AllowedNetworks: []string{"127.0.0.1"}}
	if _, err := target.Open(t.Context(), s, target.Options{Timeout: 5 * time.Second}); err == nil || !strings.Contains(err.Error(), "SMB 1") {
		t.Errorf("%v", err)
	}
}

func TestTheSettingsOfAShareAndAnFTPServer(t *testing.T) {
	t.Parallel()
	smb := target.Settings{Kind: target.KindSMB, Host: "nas.fernhill.example", Share: "Backups", User: "backup", Password: "secret"}
	ftp := target.Settings{Kind: target.KindFTP, Host: "nas.fernhill.example", User: "backup", Password: "secret"}
	for _, c := range []struct {
		field  string
		s      target.Settings
		change func(*target.Settings)
	}{
		{"", smb, func(s *target.Settings) { s.User, s.Domain, s.Share = "Anna Becker", "FERNHILL", "Back ups$" }},
		{"host", smb, func(s *target.Settings) { s.Host = "" }},
		{"share", smb, func(s *target.Settings) { s.Share = "" }},
		{"share", smb, func(s *target.Settings) { s.Share = `Backups\pbx` }},
		{"user", smb, func(s *target.Settings) { s.User = `FERNHILL\backup` }},
		{"domain", smb, func(s *target.Settings) { s.Domain = `FERN\HILL` }},
		{"folder", smb, func(s *target.Settings) { s.Folder = `a\..\..\b` }},
		{"password", smb, func(s *target.Settings) { s.Password = "" }},
		{"port", smb, func(s *target.Settings) { s.Port = 70000 }},
		{"", ftp, func(*target.Settings) {}},
		{"tls", ftp, func(s *target.Settings) { s.TLS = "maybe" }},
		{"tls", ftp, func(s *target.Settings) { s.TLS = target.TLSNone }},
		{"host_key", ftp, func(s *target.Settings) { s.HostKey = "ssh-ed25519 AAAA" }},
		{"folder", ftp, func(s *target.Settings) { s.Folder = "a\r\nDELE b" }},
		{"password", ftp, func(s *target.Settings) { s.Password = "a\r\nDELE b" }},
	} {
		c.change(&c.s)
		err := c.s.Check("")
		var field *target.SettingsError
		if errors.As(err, &field) && field.Field == c.field || err == nil && c.field == "" {
			continue
		}
		t.Errorf("%+v: %v, want %q", c.s, err, c.field)
	}
	for _, c := range []struct {
		s    target.Settings
		port int
	}{{smb, 445}, {ftp, 21}, {target.Settings{Kind: target.KindFTP, Host: "nas", User: "backup", Password: "x", TLS: target.TLSImplicit}, 990}} {
		if err := c.s.Check(""); err != nil || c.s.Port != c.port {
			t.Errorf("%s: port %d, %v", c.s.Place(), c.s.Port, err)
		}
	}
}

// On real servers: NEOPBX_TEST_REMOTE names them, such as
// "smb://backup2@172.20.0.2:445/Backups ftp://backup2@172.20.0.2:2121/explicit".
func TestRealServers(t *testing.T) {
	list := strings.Fields(os.Getenv("NEOPBX_TEST_REMOTE"))
	if len(list) == 0 {
		t.Skip("no NEOPBX_TEST_REMOTE")
	}
	run := time.Now().Format("150405")
	for i, at := range list {
		t.Run(at, func(t *testing.T) {
			t.Parallel()
			s := remoteOf(t, at)
			// Several may be one server
			s.Folder = run + "-" + strconv.Itoa(i)
			_, err := target.Open(t.Context(), s, target.Options{Timeout: 10 * time.Second})
			var cert *target.CertificateError
			if errors.As(err, &cert) {
				s.HostKey = cert.Fingerprint
			}
			wrong := s
			wrong.Password = "wrong"
			if _, err := target.Open(t.Context(), wrong, target.Options{Timeout: 10 * time.Second}); err == nil {
				t.Error("signed in with a wrong password")
			} else {
				t.Logf("a wrong password: %v", err)
			}
			round(t, s)
		})
	}
}

// On a Samba with "map to guest = bad user" and a share for guests, named by
// NEOPBX_TEST_REMOTE_GUEST: an account it does not know gets no session here.
func TestARealServerWithGuests(t *testing.T) {
	at := os.Getenv("NEOPBX_TEST_REMOTE_GUEST")
	if at == "" {
		t.Skip("no NEOPBX_TEST_REMOTE_GUEST")
	}
	s := remoteOf(t, at)
	open(t, s)
	s.User = "nobody-there"
	if _, err := target.Open(t.Context(), s, target.Options{Timeout: 10 * time.Second}); err == nil || !strings.Contains(err.Error(), "did not accept the sign-in as nobody-there") {
		t.Errorf("an account it does not know: %v", err)
	}
}

// On servers with little room: NEOPBX_TEST_REMOTE_SMALL names some with 8 MB.
// A copy that does not fit fails as such, leaves nothing, and takes nothing from
// the one before.
func TestRealServersThatAreFull(t *testing.T) {
	list := strings.Fields(os.Getenv("NEOPBX_TEST_REMOTE_SMALL"))
	if len(list) == 0 {
		t.Skip("no NEOPBX_TEST_REMOTE_SMALL")
	}
	for _, at := range list {
		t.Run(at, func(t *testing.T) {
			s := remoteOf(t, at)
			_, err := target.Open(t.Context(), s, target.Options{Timeout: 10 * time.Second})
			var cert *target.CertificateError
			if errors.As(err, &cert) {
				s.HostKey = cert.Fingerprint
			}
			tg := open(t, s)
			if err := tg.Put(t.Context(), older, localFile(t, "the one before")); err != nil {
				t.Fatal(err)
			}
			err = tg.Put(t.Context(), newer, localFile(t, strings.Repeat("0123456789abcdef", 2_000_000)))
			t.Logf("full: %v", err)
			if err == nil || s.Kind == target.KindSMB && !errors.Is(err, syscall.ENOSPC) {
				t.Errorf("a copy that does not fit: %v", err)
			}
			if list, err := tg.List(t.Context()); err != nil || len(list) != 1 || list[0].Name != older {
				t.Errorf("afterwards: %+v %v", list, err)
			}
			var got bytes.Buffer
			if err := tg.Get(t.Context(), older, &got); err != nil || got.String() != "the one before" {
				t.Errorf("the one before: %q %v", got.String(), err)
			}
			if err := tg.Put(t.Context(), newer, localFile(t, strings.Repeat("0123456789abcdef", 300_000))); err != nil {
				t.Errorf("one that fits: %v", err)
			}
			_, _ = tg.Delete(t.Context(), newer), tg.Delete(t.Context(), older)
		})
	}
}

func remoteOf(t *testing.T, at string) target.Settings {
	t.Helper()
	u, err := url.Parse(at)
	if err != nil {
		t.Fatal(err)
	}
	port, _ := strconv.Atoi(u.Port())
	s := target.Settings{Kind: u.Scheme, Host: u.Hostname(), Port: port, User: u.User.Username(), Password: "test-only", AllowedNetworks: []string{u.Hostname()}}
	if s.Kind == target.KindSMB {
		s.Share = strings.Trim(u.Path, "/")
	} else {
		s.TLS = strings.Trim(u.Path, "/")
	}
	return s
}
