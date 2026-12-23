//go:build calls

package attack_test

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/ami"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
	"github.com/neodeskapp/neopbx/neopbx-server/security"
)

// flood sends REGISTER requests without a login from a socket of its own on
// ip until stop is called, about perSecond of them, as the SIP users user
// names. stop returns how many were sent and how many Asterisk answered.
func flood(t *testing.T, ip, registrar string, perSecond int, user func(i int) string) (stop func() (sent, answered int64)) {
	t.Helper()
	conn, err := net.DialUDP("udp4", &net.UDPAddr{IP: net.ParseIP(ip)}, mustUDP(t, registrar))
	if err != nil {
		t.Fatal(err)
	}
	var sent, answered atomic.Int64
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		buf := make([]byte, 65535)
		for {
			n, err := conn.Read(buf)
			if err != nil {
				return
			}
			if strings.HasPrefix(string(buf[:n]), "SIP/2.0 401") {
				answered.Add(1)
			}
		}
	}()
	go func() {
		defer wg.Done()
		tick := time.NewTicker(10 * time.Millisecond)
		defer tick.Stop()
		local := conn.LocalAddr().String()
		for i := 0; ; {
			select {
			case <-done:
				return
			case <-tick.C:
			}
			for range perSecond / 100 {
				i++
				u := user(i)
				fmt.Fprintf(conn, "REGISTER sip:%s SIP/2.0\r\nVia: SIP/2.0/UDP %s;branch=z9hG4bKflood%d;rport\r\nMax-Forwards: 70\r\n"+
					"From: <sip:%s@%s>;tag=f%d\r\nTo: <sip:%s@%s>\r\nCall-ID: flood-%d-%s\r\nCSeq: 1 REGISTER\r\nContact: <sip:%s@%s>\r\nContent-Length: 0\r\n\r\n",
					registrar, local, i, u, registrar, i, u, registrar, i, local, u, local)
				sent.Add(1)
			}
		}
	}()
	return func() (int64, int64) {
		close(done)
		time.Sleep(300 * time.Millisecond) // the last answers
		conn.Close()
		wg.Wait()
		return sent.Load(), answered.Load()
	}
}

// asked reports whether Asterisk asks for a password when user is called
// from a new socket on ip without one.
func asked(t *testing.T, ip, registrar, user string) bool {
	t.Helper()
	conn, err := net.DialUDP("udp4", &net.UDPAddr{IP: net.ParseIP(ip)}, mustUDP(t, registrar))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	local := conn.LocalAddr().String()
	fmt.Fprintf(conn, "INVITE sip:%s@%s SIP/2.0\r\nVia: SIP/2.0/UDP %s;branch=z9hG4bKasked;rport\r\nMax-Forwards: 70\r\n"+
		"From: <sip:x1@%s>;tag=asked\r\nTo: <sip:%s@%s>\r\nCall-ID: asked-%s\r\nCSeq: 1 INVITE\r\nContact: <sip:x1@%s>\r\nContent-Length: 0\r\n\r\n",
		user, registrar, local, registrar, user, registrar, local, local)
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	buf := make([]byte, 4096)
	n, _ := conn.Read(buf)
	return strings.HasPrefix(string(buf[:n]), "SIP/2.0 401")
}

func mustUDP(t *testing.T, addr string) *net.UDPAddr {
	t.Helper()
	a, err := net.ResolveUDPAddr("udp4", addr)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// TestAFloodIsLimitedAndEverybodyElseAtItsAddressCalls: phones and a flood
// share one address, as in an office behind one router. A phone's flood is
// left out while another phone there registers; a flood under many names
// uses up the whole address, and phones that registered still call each
// other with audio, an emergency call from a phone that did not register
// gets through at once, and the same phone's ordinary call does not. The
// server hears of it and blocks nobody. A network left out of the limit is
// answered in full once the new settings are loaded (#409).
func TestAFloodIsLimitedAndEverybodyElseAtItsAddressCalls(t *testing.T) {
	ctx := context.Background()
	const addressRate, phoneRate, burst = 20, 10, 10
	p := calls.Start(t, calls.Setup{
		Extensions: []calls.Extension{
			{ID: "alice", Number: "201", Name: "Alice Example", Devices: []calls.Device{{ID: "a1"}}},
			{ID: "bob", Number: "202", Name: "Bob Example", Devices: []calls.Device{{ID: "b1"}}},
		},
		Carrier:           &carriersim.Options{},
		EmergencyCallerID: carriersim.AddressDID(1),
		Routing:           func(p *calls.PBX) *engine.Routing { return calls.SimRouting(p, nil) },
		Configure: func(_ *calls.PBX, cfg *astconf.Config) error {
			cfg.System.AMI = astconf.AMIServer{Port: 5038, Secret: amiSecret}
			cfg.RequestLimit = astconf.RequestLimit{AddressPerSecond: addressRate, PhonePerSecond: phoneRate}
			return nil
		},
	})
	registrar := p.Asterisk.IP + ":5060"
	ip, _, err := net.SplitHostPort(p.Phone("a1").Addr())
	if err != nil {
		t.Fatal(err)
	}

	// What the server hears
	sec := security.New(security.Options{})
	var mu sync.Mutex
	heard := map[string]int{}
	watchCtx, stopWatching := context.WithCancel(ctx)
	defer stopWatching()
	client := ami.New(ami.Config{Addr: net.JoinHostPort(p.Asterisk.IP, "5038"), Username: astconf.AMIUser, Secret: amiSecret})
	go client.Run(watchCtx, func(e ami.Event) {
		if e.Name() != security.LimitEvent {
			sec.HandleSecurityEvent(watchCtx, security.SecurityEvent{Name: e.Name(), Service: e["Service"],
				AccountID: e["AccountID"], RemoteAddress: e["RemoteAddress"]})
			return
		}
		dropped, _ := strconv.Atoi(e["Dropped"])
		sec.HandleRequestLimit(watchCtx, security.LimitReport{Address: e["Address"], User: e["User"], Limit: e["Limit"], Registered: e["Registered"] == "yes", Dropped: dropped})
		mu.Lock()
		heard[e["Limit"]+" "+e["Address"]+" "+e["User"]] += dropped
		mu.Unlock()
	})
	if !waitUntil(30*time.Second, client.Connected) {
		t.Fatal("the manager interface did not connect")
	}
	hears := func(source string) {
		t.Helper()
		waitFor(t, "the report of "+source, 15*time.Second, func() bool { mu.Lock(); defer mu.Unlock(); return heard[source] > 100 })
	}
	stranger := func(user, password string) *phonefarm.Phone {
		ph, err := phonefarm.NewPhone(phonefarm.Config{User: user, Password: password, Registrar: registrar, IP: ip})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { ph.Close() })
		return ph
	}

	// One phone sends 300 requests a second. Nobody else notices.
	started := time.Now()
	stop := flood(t, ip, registrar, 300, func(int) string { return "dev-a1" })
	time.Sleep(3 * time.Second)
	if err := p.Phone("b1").Register(p.Context()); err != nil {
		t.Fatalf("another phone at the address could not register: %v", err)
	}
	hears("phone " + ip + " dev-a1")
	sent, answered := stop()
	if most := int64(phoneRate*burst + phoneRate*(int(time.Since(started).Seconds())+2)); sent < 1000 || answered == 0 || answered > most {
		t.Errorf("one phone's flood: %d of %d answered, want at most %d", answered, sent, most)
	}

	// Many names use up the whole address
	stop = flood(t, ip, registrar, 500, func(i int) string { return fmt.Sprintf("x%d", i%200) })
	hears("address " + ip + " ")

	// Asterisk reads 79 characters of a dialled number, and so does the limit
	if !asked(t, ip, registrar, strings.Repeat("a", 76)+"112") {
		t.Error("an emergency number at the end of a long one was left out")
	}
	if asked(t, ip, registrar, strings.Repeat("a", 77)+"112") {
		t.Error("an emergency number beyond what Asterisk dials passed the limit")
	}

	pctx := p.Context()
	begin := time.Now()
	em, err := stranger("dev-a1", p.DevicePassword("a1")).Dial(pctx, "112")
	if err != nil {
		t.Fatal(err)
	}
	if err := em.WaitAnswered(pctx); err != nil {
		t.Fatalf("the emergency call was not answered: %v", err)
	}
	t.Logf("the emergency call was answered after %s", time.Since(begin))
	if err := em.HearsOnly(pctx, carriersim.EmergencyTone); err != nil {
		t.Fatal(err)
	}
	if err := em.Hangup(pctx); err != nil {
		t.Fatal(err)
	}
	if rec, err := p.WaitEnded(pctx, "c1"); err != nil || !rec.Emergency || rec.AnsweredAt.IsZero() {
		t.Fatalf("emergency call: %+v, %v", rec, err)
	}

	pctx = p.Context()
	out, err := p.Phone("a1").Dial(pctx, "202")
	if err != nil {
		t.Fatal(err)
	}
	in, err := p.Phone("b1").WaitCall(pctx)
	if err != nil {
		t.Fatalf("a registered phone's call did not arrive: %v", err)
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
	if _, err := p.WaitEnded(pctx, "c2"); err != nil {
		t.Fatal(err)
	}

	// Without the exception for emergency calls the first one would have
	// ended like this one
	short, cancel := context.WithTimeout(ctx, 4*time.Second)
	ordinary, err := stranger("dev-a1", p.DevicePassword("a1")).Dial(short, "202")
	if err == nil {
		err = ordinary.WaitAnswered(short)
	}
	cancel()
	if err == nil {
		t.Error("an ordinary call of a phone that did not register got through the flood")
	}
	sent, answered = stop()
	if answered*4 > sent {
		t.Errorf("a flood under many names: %d of %d answered", answered, sent)
	}
	if v := sec.Check(ip); v.Blocked() {
		t.Errorf("the flood blocked the address: %+v", v)
	}

	// New settings: the address is left out of the limit
	if _, err := p.Reconfigure(ctx, func(c *astconf.Config) { c.RequestLimit.Exempt = []string{ip + "/32"} }); err != nil {
		t.Fatal(err)
	}
	stop = flood(t, ip, registrar, 300, func(int) string { return "dev-a1" })
	time.Sleep(2 * time.Second)
	if sent, answered = stop(); answered*10 < sent*9 {
		t.Errorf("an address without a limit: %d of %d answered", answered, sent)
	}
	p.AssertIdle(p.Context())
}
