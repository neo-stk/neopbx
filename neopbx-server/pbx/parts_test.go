package pbx

import (
	"bufio"
	"context"
	"errors"
	"io/fs"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// The server ships the module list of the Asterisk build from the same
// commit.
func TestModulesAreTheBuildsList(t *testing.T) {
	build, err := os.ReadFile(filepath.Join("..", "..", "docker", "asterisk", "modules.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(build) != string(modulesTxt) {
		t.Error("pbx/modules.txt differs from docker/asterisk/modules.txt: copy it over")
	}
	if m := Modules(); len(m) < 100 || m[0] != "res_pjproject" {
		t.Errorf("modules %v", m)
	}
}

// The settings decide the system part of Asterisk's configuration.
func TestSettingsSourceFollowsTheSettings(t *testing.T) {
	env := map[string]string{
		"NEOPBX_DATA_DIR":            "/srv/neopbx",
		"NEOPBX_ASTERISK_CONFIG_DIR": "/srv/asterisk/etc",
		"NEOPBX_ASTERISK_SPOOL_DIR":  "/srv/asterisk/spool",
		"NEOPBX_ASTERISK_CONTROL":    "/srv/asterisk/run/pbx.ctl",
		"NEOPBX_ASTERISK_ARI_URL":    "http://127.0.0.2:8090",
		"NEOPBX_SIP_PORT":            "5070",
		"NEOPBX_RTP_PORT_START":      "20000",
		"NEOPBX_RTP_PORT_END":        "20999",
	}
	saved := map[string]string{"nat.external_address": "pbx.example.com", "nat.local_networks": "192.168.10.0/24, 10.1.2.3/8", "sip.tls_port": "5071"}
	src := NewSettingsSource(func(context.Context) (*config.Config, error) {
		return config.Load(func(k string) string { return env[k] }, saved)
	}, testPassword)
	m, err := src.Model(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	s := m.Asterisk.System
	if s.Directories.Config != "/srv/asterisk/etc" || s.Directories.Spool != "/srv/asterisk/spool" ||
		s.Directories.Run != "/srv/asterisk/run" || s.ControlSocket != "pbx.ctl" {
		t.Errorf("folders %+v, socket %q", s.Directories, s.ControlSocket)
	}
	if s.UDP.Port != 5070 || s.TCP.Port != 5070 || s.TLS.Port != 5071 || s.TLS.Enabled || s.RTPPortStart != 20000 || s.RTPPortEnd != 20999 {
		t.Errorf("ports %+v %+v %+v %d-%d", s.UDP, s.TCP, s.TLS, s.RTPPortStart, s.RTPPortEnd)
	}
	if s.ExternalAddress != "pbx.example.com" || !reflect.DeepEqual(s.LocalNetworks, []string{"192.168.10.0/24", "10.0.0.0/8"}) {
		t.Errorf("NAT %q %v", s.ExternalAddress, s.LocalNetworks)
	}
	if s.HTTP.Address != "127.0.0.2" || s.HTTP.Port != 8090 || s.ARIPassword != testPassword {
		t.Errorf("ARI %+v", s.HTTP)
	}
	if !reflect.DeepEqual(m.Asterisk.Modules, Modules()) || len(m.Asterisk.Devices) != 0 || len(m.Extensions) != 0 {
		t.Errorf("modules or data: %+v", m)
	}
	if _, err := astconf.Render(m.Asterisk); err != nil {
		t.Errorf("the default model does not render: %v", err)
	}

	// A part fills in its data; a failing part fails the model.
	src.Add(part{})
	if m, err := src.Model(context.Background()); err != nil || len(m.Extensions) != 2 || len(m.Asterisk.Devices) != 2 {
		t.Errorf("with a part: %v %+v", err, m.Extensions)
	}
	src.Add(failingPart{})
	if _, err := src.Model(context.Background()); err == nil || !strings.Contains(err.Error(), "store down") {
		t.Errorf("a failing part: %v", err)
	}
}

type failingPart struct{}

func (failingPart) Fill(context.Context, *Model) error { return errors.New("store down") }

// The ARI password is made once, kept with mode 0600, and read back.
func TestARIPasswordIsMadeOnce(t *testing.T) {
	dir := t.TempDir()
	p1, err := LoadARIPassword(dir)
	if err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(filepath.Join(dir, ARIPasswordFile))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 || len(p1) != 64 {
		t.Errorf("mode %v, length %d", fi.Mode().Perm(), len(p1))
	}
	p2, err := LoadARIPassword(dir)
	if err != nil || p2 != p1 {
		t.Errorf("second read: %v, same %v", err, p2 == p1)
	}
	other, _ := LoadARIPassword(t.TempDir())
	if other == p1 {
		t.Error("two data folders got the same password")
	}
	if err := os.WriteFile(filepath.Join(dir, ARIPasswordFile), []byte("short\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadARIPassword(dir); err == nil || strings.Contains(err.Error(), "short") {
		t.Errorf("a short password: %v", err)
	}
}

// consoleServer speaks Asterisk's side of the control socket and records
// what the client sent.
func consoleServer(t *testing.T, answer string) (path string, got chan string) {
	t.Helper()
	dir, err := os.MkdirTemp("", "ctl")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	path = filepath.Join(dir, "asterisk.ctl")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	got = make(chan string, 4)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			_, _ = conn.Write([]byte("pbx-host/1/24.0.0\n"))
			cmd, _ := bufio.NewReader(conn).ReadString(0)
			got <- cmd
			_, _ = conn.Write([]byte(answer))
			conn.Close()
		}
	}()
	return path, got
}

func TestControlRunsOneCommand(t *testing.T) {
	path, got := consoleServer(t, "Waiting for inactivity to perform restart\n")
	out, err := Control{Path: path}.Command(context.Background(), "core restart when convenient")
	if err != nil || out != "Waiting for inactivity to perform restart\n" {
		t.Fatalf("%q %v", out, err)
	}
	if cmd := <-got; cmd != "cli quit after core restart when convenient\x00" {
		t.Errorf("sent %q", cmd)
	}
	if _, err := (Control{Path: path}).Command(context.Background(), "core show version\nquit"); err == nil {
		t.Error("two commands in one were sent")
	}
}

func TestControlRefusesATruncatedAnswer(t *testing.T) {
	answer := strings.Repeat("x", 1<<20) + "\n0 results found.\n"
	path, _ := consoleServer(t, answer)
	control := Control{Path: path}
	if text, err := control.Command(t.Context(), "core show uptime"); err == nil || text != "" {
		t.Error("an oversized answer must not be returned as complete")
	}
	if text, err := control.Command(t.Context(), "database show registrar/contact"); err != nil || text != answer {
		t.Error("lost the end of a large contact listing")
	}
}

// Asterisk that stops, or starts, closes the connection too: a list without its end
// says of nothing that it is gone, and no version is not that of a stock Asterisk.
func TestControlRefusesAListWithoutItsEnd(t *testing.T) {
	for _, tc := range []struct {
		command, answer string
		whole           bool
	}{
		{listContacts, contactsOutput, true},
		{listContacts, "No objects found.\n\n", true},
		{listContacts, contactsOutput[:300], false},
		{listContacts, "", false},
		{listRegistrations, "No such command 'pjsip show registrations' (type 'core show help pjsip show' for other possible commands)\n", false},
		{listTransports, "", false},
		{listEndpoints, "", false},
		{"pjsip show aor trk-1", "", false},
		{"pjsip show aor trk-1", "Unable to find object trk-1.\n\n", true},
		{"database show fax", "", false},
		{"database show fax", "0 results found.\n", true},
		{"core show channels concise", "", true},
		{showVersion, "", false},
		{showVersion, stockVersion, true},
	} {
		path, _ := consoleServer(t, tc.answer)
		if out, err := (Control{Path: path}).Command(t.Context(), tc.command); (err == nil) != tc.whole || tc.whole && out != tc.answer {
			t.Errorf("%s with %q: %q, %v", tc.command, tc.answer, out, err)
		}
	}
}

func TestControlWithoutAsterisk(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "asterisk.ctl")
	if _, err := (Control{Path: missing}).Command(context.Background(), "core show version"); !errors.Is(err, ErrNotRunning) || !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing socket: %v", err)
	}
	// A socket file nobody listens on any more, as a stopped Asterisk
	// leaves it.
	stale := filepath.Join(t.TempDir(), "stale.ctl")
	l, err := net.Listen("unix", stale)
	if err != nil {
		t.Fatal(err)
	}
	l.(*net.UnixListener).SetUnlinkOnClose(false)
	l.Close()
	if _, err := (Control{Path: stale}).Command(context.Background(), "core show version"); !errors.Is(err, ErrNotRunning) {
		t.Errorf("stale socket: %v", err)
	}
}

func TestControlTimesOut(t *testing.T) {
	dir, err := os.MkdirTemp("", "ctl")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "asterisk.ctl")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		conn, err := ln.Accept()
		if err == nil {
			defer conn.Close()
			time.Sleep(2 * time.Second) // never greets
		}
	}()
	start := time.Now()
	_, err = Control{Path: path, Timeout: 100 * time.Millisecond}.Command(context.Background(), "core show version")
	if err == nil || time.Since(start) > time.Second {
		t.Errorf("%v after %v", err, time.Since(start))
	}
}

// The journal keeps the newest records only.
func TestRecentJournalKeepsTheNewest(t *testing.T) {
	j := newRecentJournal(2)
	ctx := context.Background()
	for _, id := range []string{"c1", "c2", "c2", "c3"} {
		_ = j.Save(ctx, engine.CallRecord{ID: id})
	}
	if j.len() != 2 || j.calls["c1"].ID != "" || j.calls["c3"].ID != "c3" {
		t.Errorf("%v", j.order)
	}
}

func TestRevisionFollowsTheFiles(t *testing.T) {
	a := revision(astconf.Files{"a.conf": []byte("x"), "b.conf": []byte("y")})
	if a != revision(astconf.Files{"b.conf": []byte("y"), "a.conf": []byte("x")}) || len(a) != 16 {
		t.Error("the same files give another revision")
	}
	if a == revision(astconf.Files{"a.conf": []byte("x"), "b.conf": []byte("z")}) ||
		a == revision(astconf.Files{"a.conf": []byte("xb.conf"), "": []byte("y")}) {
		t.Error("other files give the same revision")
	}
}

// Send returns once the command is handed over, also when Asterisk keeps
// the connection open, as "core restart when convenient" does while calls
// are up.
func TestControlSendDoesNotWaitForTheCommand(t *testing.T) {
	path := filepath.Join(t.TempDir(), "asterisk.ctl")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	got := make(chan string, 1)
	release := make(chan struct{})
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = conn.Write([]byte("pbx-host/1/24.0.0\n"))
		cmd, _ := bufio.NewReader(conn).ReadString(0)
		got <- cmd
		<-release
	}()
	defer close(release)
	start := time.Now()
	if err := (Control{Path: path}).Send(context.Background(), "core restart when convenient"); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > sendWait+time.Second {
		t.Errorf("Send waited %v", d)
	}
	if cmd := <-got; cmd != "cli quit after core restart when convenient\x00" {
		t.Errorf("sent %q", cmd)
	}
	if err := (Control{Path: filepath.Join(t.TempDir(), "none.ctl")}).Send(context.Background(), "core restart now"); !errors.Is(err, ErrNotRunning) {
		t.Errorf("without Asterisk: %v", err)
	}
}

// NEOPBX_ASTERISK_LOG_FILES turns Asterisk's own log files on; without it
// Asterisk logs to its output only (#576).
func TestAsteriskLogFilesFollowTheSetting(t *testing.T) {
	for _, tc := range []struct {
		value string
		want  bool
	}{{"", false}, {"off", false}, {"on", true}} {
		cfg, err := config.Load(func(k string) string {
			return map[string]string{"NEOPBX_DATA_DIR": "/srv/neopbx", "NEOPBX_ASTERISK_LOG_FILES": tc.value}[k]
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := SystemConfig(cfg, "test-only-ari-password-0123456789", Modules()).System.LogFiles; got != tc.want {
			t.Errorf("NEOPBX_ASTERISK_LOG_FILES=%q: %v, want %v", tc.value, got, tc.want)
		}
	}
}

// NEOPBX_SIP_IPV6 turns the IPv6 transports on and off; auto follows
// whether the machine has a public IPv6 address (#154). Without the
// setting they stay off, also on a machine with a public address (#256).
func TestSIPOverIPv6FollowsTheSetting(t *testing.T) {
	had := HasPublicIPv6
	t.Cleanup(func() { HasPublicIPv6 = had })
	for _, tc := range []struct {
		value  string
		public bool
		want   string
	}{
		{"on", false, "::"}, {"off", true, ""}, {"auto", true, "::"}, {"auto", false, ""}, {"", true, ""},
	} {
		HasPublicIPv6 = func() bool { return tc.public }
		cfg, err := config.Load(func(k string) string {
			return map[string]string{"NEOPBX_DATA_DIR": "/srv/neopbx", "NEOPBX_SIP_IPV6": tc.value}[k]
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := SystemConfig(cfg, "test-only-ari-password-0123456789", Modules()).System.IPv6Address; got != tc.want {
			t.Errorf("NEOPBX_SIP_IPV6=%q with a public address %v: %q, want %q", tc.value, tc.public, got, tc.want)
		}
	}
	if _, err := config.Load(func(k string) string {
		return map[string]string{"NEOPBX_DATA_DIR": "/srv/neopbx", "NEOPBX_SIP_IPV6": "maybe"}[k]
	}, nil); err == nil || !strings.Contains(err.Error(), "NEOPBX_SIP_IPV6") {
		t.Errorf("a wrong value: %v", err)
	}
}

func TestPublicIPv6(t *testing.T) {
	for addr, want := range map[string]bool{
		"2001:db8::1": true, "fd7a:115c:a1e0::1": false, "fe80::1": false, "::1": false,
		"::ffff:192.0.2.1": false, "192.0.2.1": false,
	} {
		if got := publicIPv6(netip.MustParseAddr(addr)); got != want {
			t.Errorf("%s: %v", addr, got)
		}
	}
}

type fakeTLS struct {
	file, id string
	ok       bool
}

func (f fakeTLS) AsteriskTLS() (string, string, bool) { return f.file, f.id, f.ok }

// The TLS part turns the transport on with the certificate's file in
// Asterisk's folder and its id, and leaves it off without one; the
// files render and a new id changes only pjsip.conf, which reloads.
func TestTLSPartTurnsTheTransportOn(t *testing.T) {
	env := map[string]string{"NEOPBX_ASTERISK_CONFIG_DIR": "/srv/asterisk/etc"}
	render := func(src fakeTLS) (astconf.System, astconf.Files) {
		s := NewSettingsSource(func(context.Context) (*config.Config, error) {
			return config.Load(func(k string) string { return env[k] }, nil)
		}, testPassword)
		s.Add(TLSPart{Source: src})
		m, err := s.Model(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		files, err := astconf.Render(m.Asterisk)
		if err != nil {
			t.Fatal(err)
		}
		return m.Asterisk.System, files
	}
	if sys, files := render(fakeTLS{}); sys.TLS.Enabled || strings.Contains(string(files[astconf.FilePJSIPTransport]), "transport-tls") {
		t.Error("TLS is on without a certificate")
	}
	id1, id2 := strings.Repeat("a", 64), strings.Repeat("b", 64)
	sys, first := render(fakeTLS{"keys/neopbx-tls.pem", id1, true})
	want := "/srv/asterisk/etc/keys/neopbx-tls.pem"
	if !sys.TLS.Enabled || sys.TLS.Port != 5061 || sys.TLSCertFile != want || sys.TLSKeyFile != want || sys.TLSCertID != id1 {
		t.Fatalf("system %+v", sys)
	}
	if !strings.Contains(string(first[astconf.FilePJSIPTransport]), "[transport-tls]") {
		t.Errorf("transports:\n%s", first[astconf.FilePJSIPTransport])
	}
	_, second := render(fakeTLS{"keys/neopbx-tls.pem", id2, true})
	var differ []string
	for name := range first {
		if string(first[name]) != string(second[name]) {
			differ = append(differ, name)
		}
	}
	if len(differ) != 1 || differ[0] != astconf.FilePJSIP {
		t.Errorf("a new certificate changes %v, want only %s", differ, astconf.FilePJSIP)
	}
}

func TestParseRegistrations(t *testing.T) {
	text := ` <Registration/ServerURI..............................>  <Auth..........>  <Status.......>
==========================================================================================

 trk-1/sip:203.0.113.20                                   trk-1             Registered        (exp. 543s)
 trk-12/sip:sip.example.net\;transport=tls                trk-12            Rejected
 other/sip:198.51.100.1                                   other             Registered

Objects found: 3
`
	got := ParseRegistrations(text)
	if len(got) != 2 || got["trk-1"] != "Registered" || got["trk-12"] != "Rejected" {
		t.Fatalf("got %v", got)
	}
}
