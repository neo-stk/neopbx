//go:build calls

// Package attack_test places a SIP scanner on its own address in the call
// test sandbox and checks the attack protection end to end: Asterisk's
// security events reach the server over the manager interface, the
// scanner's address is blocked in Asterisk's SIP ACL, a real phone on
// another address keeps calling, the block stays while the server is
// stopped and after a new server read it from the store, and an allow
// entry wins (docs/security.md).
//
// The scanner is this test binary started again in a second container on
// the sandbox network, so it has an address of its own.
package attack_test

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/ami"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/docker"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
	"github.com/neodeskapp/neopbx/neopbx-server/security"
)

// scanMode is the environment variable that turns the test binary into
// the scanner: "<mode> <registrar> <user> <password> <count> <transport>".
const scanMode = "SIPSCAN_ARGS"

func TestMain(m *testing.M) {
	if args := os.Getenv(scanMode); args != "" {
		os.Exit(scan(strings.Fields(args)))
	}
	os.Exit(sandbox.Main(m))
}

// scan registers count times as user (with a number added for the mode
// "users") and prints "STATUS <user> <code>" for each answer: 200 for a
// registration that worked, the SIP code of a refusal, 0 for none. The mode
// "emergency" calls 112 over UDP without a password instead, and
// "call:<number>" calls the number and prints 200 once it heard the simulated
// emergency service.
func scan(args []string) int {
	if len(args) != 6 {
		fmt.Println("usage: <mode> <registrar> <user> <password> <count> <transport>")
		return 2
	}
	mode, registrar, user, password := args[0], args[1], args[2], args[3]
	count, _ := strconv.Atoi(args[4])
	ip := ownIP()
	if mode == "emergency" {
		r, err := dialRaw("udp4", ip, registrar, user)
		if err != nil {
			fmt.Println("ERROR", err)
			return 1
		}
		defer r.conn.Close()
		for range count {
			fmt.Printf("STATUS %s %d\n", user, r.status("INVITE", "112"))
		}
		return 0
	}
	if number, ok := strings.CutPrefix(mode, "call:"); ok {
		for range count {
			fmt.Printf("STATUS %s %d\n", user, callOnce(phonefarm.Config{User: user, Password: password, Registrar: registrar, IP: ip,
				Transport: phonefarm.Transport(args[5])}, number))
		}
		return 0
	}
	for i := range count {
		u := user
		if mode == "users" {
			u = fmt.Sprintf("%s%d", user, 100+i)
		}
		ph, err := phonefarm.NewPhone(phonefarm.Config{User: u, Password: password, Registrar: registrar, IP: ip,
			Transport: phonefarm.Transport(args[5])})
		if err != nil {
			fmt.Println("ERROR", err)
			return 1
		}
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		err = ph.Register(ctx)
		cancel()
		code := 200
		var se *phonefarm.StatusError
		switch {
		case errors.As(err, &se):
			code = se.Code
		case err != nil:
			code = 0
		}
		fmt.Printf("STATUS %s %d\n", u, code)
		ph.Close()
	}
	return 0
}

// callOnce calls number and returns 200 once the call has the audio of the
// simulated emergency service, else the SIP code of its end, 0 for none.
func callOnce(cfg phonefarm.Config, number string) int {
	ph, err := phonefarm.NewPhone(cfg)
	if err != nil {
		fmt.Println("ERROR", err)
		return 0
	}
	defer ph.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	call, err := ph.Dial(ctx, number)
	if err != nil {
		fmt.Println("ERROR", err)
		return 0
	}
	if call.WaitAnswered(ctx) != nil {
		code, _ := call.WaitFailed(ctx)
		return code
	}
	if err := call.HearsOnly(ctx, carriersim.EmergencyTone); err != nil {
		fmt.Println("ERROR", err)
		return 0
	}
	_ = call.Hangup(ctx)
	return 200
}

func ownIP() string {
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLoopback() {
			return n.IP.String()
		}
	}
	return "127.0.0.1"
}

// scanner is a container on the sandbox network that runs the scanner.
type scanner struct {
	t   *testing.T
	s   *sandbox.Sandbox
	id  string
	IP  string
	reg string
	// transport is what it sends over
	transport phonefarm.Transport
}

func startScanner(t *testing.T, s *sandbox.Sandbox, registrar string) *scanner {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bin, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.Docker.CreateContainer(ctx, docker.ContainerSpec{
		Name: s.Name("scanner"), Image: s.Image, Entrypoint: []string{"sleep", "infinity"},
		Labels: map[string]string{sandbox.LabelRun: s.Run}, Network: s.Network,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Docker.RemoveContainer(context.Background(), id) })
	tarball, err := docker.Tar([]docker.File{{Path: "scanner", Data: bin, Mode: 0o755}})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Docker.Upload(ctx, id, "/tmp", tarball); err != nil {
		t.Fatal(err)
	}
	if err := s.Docker.StartContainer(ctx, id); err != nil {
		t.Fatal(err)
	}
	ip, err := s.Docker.IP(ctx, id, s.Network)
	if err != nil {
		t.Fatal(err)
	}
	return &scanner{t: t, s: s, id: id, IP: ip, reg: registrar, transport: phonefarm.TCP}
}

// run runs the scanner and returns the SIP codes it got, in order.
func (sc *scanner) run(mode, user, password string, count int) []int {
	sc.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(count)*6*time.Second+30*time.Second)
	defer cancel()
	cmd := fmt.Sprintf("%s=%q exec /tmp/scanner", scanMode, strings.Join([]string{mode, sc.reg, user, password, strconv.Itoa(count), string(sc.transport)}, " "))
	out, code, err := sc.s.Docker.Exec(ctx, sc.id, "sh", "-c", cmd)
	if err != nil || code != 0 {
		sc.t.Fatalf("scanner %s: %v, status %d\n%s", mode, err, code, out)
	}
	var codes []int
	sc2 := bufio.NewScanner(strings.NewReader(out))
	for sc2.Scan() {
		f := strings.Fields(sc2.Text())
		if len(f) == 3 && f[0] == "STATUS" {
			n, _ := strconv.Atoi(f[2])
			codes = append(codes, n)
		}
	}
	if len(codes) != count {
		sc.t.Fatalf("scanner %s printed %d answers:\n%s", mode, len(codes), out)
	}
	return codes
}

// waitUntil polls cond every 200 ms and reports whether it held in time.
func waitUntil(d time.Duration, cond func() bool) bool {
	end := time.Now().Add(d)
	for !cond() {
		if time.Now().After(end) {
			return false
		}
		time.Sleep(200 * time.Millisecond)
	}
	return true
}

// waitFor polls cond every 200 ms until it holds or the deadline passes.
func waitFor(t *testing.T, what string, d time.Duration, cond func() bool) {
	t.Helper()
	end := time.Now().Add(d)
	for !cond() {
		if time.Now().After(end) {
			t.Fatalf("%s: not within %s", what, d)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

const amiSecret = "test-only-ami-secret-of-the-call-test"

// aclOf fills the address list into a copy of the configuration, as the
// server's part does.
func aclOf(t *testing.T, sec *security.Service, cfg astconf.Config) astconf.ACL {
	t.Helper()
	m := pbx.Model{Asterisk: cfg}
	if err := (security.Part{S: sec}).Fill(context.Background(), &m); err != nil {
		t.Fatal(err)
	}
	return m.Asterisk.ACL
}

func TestASIPScannerIsBlockedAndARealPhoneKeepsCalling(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := storetest.Migrated(t)
	sec := security.New(security.Options{DB: db})
	set := security.DefaultSettings()
	set.SIPPasswordFailures, set.SIPUnknownUsers, set.SIPBlockSeconds = 4, 4, 3600
	if err := db.InTx(ctx, func(tx *store.Tx) error {
		return sec.SaveSettings(ctx, tx, auditlog.Actor{Name: "test"}, set)
	}); err != nil {
		t.Fatal(err)
	}
	if err := sec.Load(ctx); err != nil {
		t.Fatal(err)
	}
	p := calls.Start(t, calls.Setup{
		Extensions: []calls.Extension{
			{ID: "alice", Number: "201", Name: "Alice Example", Devices: []calls.Device{{ID: "a1"}}},
			{ID: "bob", Number: "202", Name: "Bob Example", Devices: []calls.Device{{ID: "b1"}}},
		},
		Configure: func(_ *calls.PBX, cfg *astconf.Config) error {
			cfg.System.AMI = astconf.AMIServer{Port: 5038, Secret: amiSecret}
			return nil
		},
	})
	// The server's link: every change of the list is written into the ACL
	// and res_pjsip reloads it.
	sec.OnChange(func() {
		acl := aclOf(t, sec, p.Config)
		if _, err := p.Reconfigure(ctx, func(c *astconf.Config) { c.ACL = acl }); err != nil {
			t.Errorf("write the ACL: %v", err)
		}
	})
	watchCtx, stopWatching := context.WithCancel(ctx)
	defer stopWatching()
	client := ami.New(ami.Config{Addr: net.JoinHostPort(p.Asterisk.IP, "5038"), Username: astconf.AMIUser, Secret: amiSecret})
	watched := make(chan struct{})
	go func() {
		defer close(watched)
		client.Run(watchCtx, func(e ami.Event) {
			sec.HandleManagerEvent(watchCtx, e)
		})
	}()
	if !waitUntil(30*time.Second, client.Connected) {
		for _, c := range []string{"manager show settings", "module show like manager", "manager show users"} {
			out, err := p.Asterisk.CLI(ctx, c)
			t.Logf("%s: %v\n%s", c, err, out)
		}
		conf, _ := p.Asterisk.ReadFile(ctx, "/etc/asterisk/manager.conf")
		t.Fatalf("the manager interface did not connect; manager.conf:\n%s", conf)
	}
	checkAMIUserSendsNoCommand(t, net.JoinHostPort(p.Asterisk.IP, "5038"))
	// The server reloads the manager over ARI when manager.conf changes.
	if err := p.ARI().ReloadModule(ctx, "manager"); err != nil {
		t.Fatalf("reload the manager over ARI: %v", err)
	}

	sc := startScanner(t, p.Sandbox, p.Asterisk.IP+":5060")
	// Over UDP failures are logged and block nobody.
	sc.transport = phonefarm.UDP
	sc.run("password", "dev-a1", "not-the-password", 6)
	sc.run("users", "ext", "guess", 6)
	waitFor(t, "the event about failures over UDP", 30*time.Second, func() bool {
		list, _, err := security.ListEvents(ctx, db, security.EventFilter{Kind: security.EventKindUnproven, Address: sc.IP}, 1, 0)
		return err == nil && len(list) == 1
	})
	if sec.Check(sc.IP).Blocked() {
		t.Fatal("failures over UDP blocked the address")
	}
	sc.transport = phonefarm.TCP
	// Wrong passwords for a real device, then users that do not exist.
	for _, c := range sc.run("password", "dev-a1", "not-the-password", 3) {
		if c == 200 {
			t.Fatal("a wrong password registered")
		}
	}
	if sec.Check(sc.IP).Blocked() {
		t.Fatal("blocked below the threshold")
	}
	sc.run("users", "ext", "guess", 5)
	waitFor(t, "the scanner's block", 30*time.Second, func() bool { return sec.Check(sc.IP).Blocked() })
	if sec.Check(p.Sandbox.IP).Blocked() {
		t.Fatal("the real phone's address was blocked too")
	}
	// Asterisk refuses the scanner now, even with the right password. The
	// ACL is written and reloaded after the block, so the test waits until
	// a wrong password gets the ACL's 403 instead of a challenge before it
	// tries the right one: a registration that got through before the
	// reload would take over the real phone's contact.
	var acl string
	waitFor(t, "the ACL file", 30*time.Second, func() bool {
		var err error
		acl, err = p.Asterisk.ReadFile(ctx, "/etc/asterisk/"+astconf.FilePJSIPACL)
		return err == nil && strings.Contains(acl, "deny = "+sc.IP+"/32")
	})
	waitFor(t, "Asterisk's ACL", 30*time.Second, func() bool { return sc.run("password", "dev-b1", "not-the-password", 1)[0] == 403 })
	b1 := p.DevicePassword("b1")
	if c := sc.run("right", "dev-b1", b1, 1)[0]; c != 403 {
		t.Fatalf("the blocked scanner got %d with the right password, want 403", c)
	}

	// The real phone on another address keeps working: it registers
	// again and calls with audio both ways.
	pctx := p.Context()
	if err := p.Phone("a1").Register(pctx); err != nil {
		t.Fatalf("the real phone could not register: %v", err)
	}
	out, err := p.Phone("a1").Dial(pctx, "202")
	if err != nil {
		t.Fatal(err)
	}
	in, err := p.Phone("b1").WaitCall(pctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := in.Answer(pctx); err != nil {
		t.Fatal(err)
	}
	if err := out.HearsOnly(pctx, p.Phone("b1").Tone()); err != nil {
		t.Fatal(err)
	}
	if err := in.HearsOnly(pctx, p.Phone("a1").Tone()); err != nil {
		t.Fatal(err)
	}
	if err := out.Hangup(pctx); err != nil {
		t.Fatal(err)
	}
	if _, err := p.WaitEnded(pctx, "c1"); err != nil {
		t.Fatal(err)
	}
	p.AssertIdle(pctx)

	// The server stops: the block stays in Asterisk.
	stopWatching()
	<-watched
	p.StopEngine()
	if c := sc.run("right", "dev-b1", b1, 1)[0]; c == 200 {
		t.Fatal("the block went away with the server")
	}
	// A new server reads the block from the store and writes the same
	// ACL: nothing changes in Asterisk.
	again := security.New(security.Options{DB: db})
	if err := again.Load(ctx); err != nil {
		t.Fatal(err)
	}
	if !again.Check(sc.IP).Blocked() {
		t.Fatal("the new server does not know the block")
	}
	res, err := p.Reconfigure(ctx, func(c *astconf.Config) { c.ACL = aclOf(t, again, *c) })
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range res.Changes {
		if c.File == astconf.FilePJSIPACL {
			t.Fatalf("the restarted server wrote a different ACL: %+v", res.Changes)
		}
	}

	// An allow entry wins over the block.
	if err := db.InTx(ctx, func(tx *store.Tx) error {
		_, err := security.CreateEntry(ctx, tx, time.Now(), security.NewEntry{Action: security.ActionAllow, Address: sc.IP, Source: security.SourceManual})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	again.Changed(ctx)
	if _, err := p.Reconfigure(ctx, func(c *astconf.Config) { c.ACL = aclOf(t, again, *c) }); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the allow entry in Asterisk", 30*time.Second, func() bool { return sc.run("right", "dev-b1", b1, 1)[0] == 200 })
}

// checkAMIUserSendsNoCommand logs in as the server's manager user and
// expects a command to be refused.
func checkAMIUserSendsNoCommand(t *testing.T, addr string) {
	t.Helper()
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	r := bufio.NewReader(conn)
	if _, err := r.ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(conn, "Action: Login\r\nUsername: %s\r\nSecret: %s\r\nEvents: off\r\n\r\n", astconf.AMIUser, amiSecret)
	fmt.Fprintf(conn, "Action: Command\r\nActionID: cmd\r\nCommand: core show version\r\n\r\n")
	var block []string
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			t.Fatalf("read the answers: %v (%v)", err, block)
		}
		line = strings.TrimSpace(line)
		if line == "" {
			if strings.Contains(strings.Join(block, "\n"), "ActionID: cmd") {
				break
			}
			block = nil
			continue
		}
		block = append(block, line)
	}
	text := strings.Join(block, "\n")
	if !strings.Contains(text, "Response: Error") || !strings.Contains(strings.ToLower(text), "permission denied") {
		t.Fatalf("the manager user may send commands:\n%s", text)
	}
}
