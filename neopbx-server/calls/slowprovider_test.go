//go:build calls

package calls_test

import (
	"context"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/lines"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// slowRelay stands between Asterisk and the carrier simulator on one
// trunk, on the test process's own address in the sandbox: it passes what
// Asterisk sends at once and holds every packet the simulator sends for
// delay, as a slow provider's network does. The answers to the first
// unregister (a REGISTER with Expires: 0, and the same again with the
// password) it holds for unregisterDelay.
type slowRelay struct {
	t               testing.TB
	front, back     *net.UDPConn
	delay           time.Duration
	unregisterDelay time.Duration
	mu              sync.Mutex
	peer            *net.UDPAddr
	unregisters     map[string]bool
	wg              sync.WaitGroup
}

func newSlowRelay(t *testing.T, ip, target string, delay, unregisterDelay time.Duration) *slowRelay {
	t.Helper()
	front, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP(ip)})
	if err != nil {
		t.Fatal(err)
	}
	to, err := net.ResolveUDPAddr("udp4", target)
	if err != nil {
		t.Fatal(err)
	}
	back, err := net.DialUDP("udp4", &net.UDPAddr{IP: net.ParseIP(ip)}, to)
	if err != nil {
		t.Fatal(err)
	}
	r := &slowRelay{t: t, front: front, back: back, delay: delay, unregisterDelay: unregisterDelay, unregisters: map[string]bool{}}
	r.wg.Add(2)
	go r.forward()
	go r.backward()
	t.Cleanup(func() {
		front.Close()
		back.Close()
		r.wg.Wait()
	})
	return r
}

// Port is the port Asterisk sends to.
func (r *slowRelay) Port() int { return r.front.LocalAddr().(*net.UDPAddr).Port }

// sipHeader is the value of a header of a SIP message, "" when it has none.
func sipHeader(msg, name string) string {
	for _, line := range strings.Split(msg, "\r\n") {
		if line == "" {
			break
		}
		if k, v, ok := strings.Cut(line, ":"); ok && strings.EqualFold(strings.TrimSpace(k), name) {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// transaction names a request and its answers: its Call-ID and CSeq.
func transaction(msg string) string { return sipHeader(msg, "Call-ID") + " " + sipHeader(msg, "CSeq") }

func (r *slowRelay) forward() {
	defer r.wg.Done()
	buf := make([]byte, 65535)
	for {
		n, from, err := r.front.ReadFromUDP(buf)
		if err != nil {
			return
		}
		msg := string(buf[:n])
		if strings.HasPrefix(msg, "REGISTER ") {
			r.t.Logf("A2RELAY %s -> REGISTER cseq=%q expires=%q auth=%v", time.Now().Format("15:04:05.000"), sipHeader(msg, "CSeq"), sipHeader(msg, "Expires"), strings.Contains(msg, "\nAuthorization:"))
		}
		r.mu.Lock()
		r.peer = from
		if strings.HasPrefix(msg, "REGISTER ") && sipHeader(msg, "Expires") == "0" {
			tx := transaction(msg)
			if _, seen := r.unregisters[tx]; !seen {
				r.unregisters[tx] = len(r.unregisters) < 2
			}
		}
		r.mu.Unlock()
		_, _ = r.back.Write(buf[:n])
	}
}

func (r *slowRelay) backward() {
	defer r.wg.Done()
	buf := make([]byte, 65535)
	for {
		n, err := r.back.Read(buf)
		if err != nil {
			return
		}
		pkt := append([]byte(nil), buf[:n]...)
		delay := r.delay
		r.mu.Lock()
		if strings.HasPrefix(string(pkt), "SIP/2.0 ") && r.unregisters[transaction(string(pkt))] {
			delay = r.unregisterDelay
		}
		r.mu.Unlock()
		time.AfterFunc(delay, func() {
			r.mu.Lock()
			peer := r.peer
			r.mu.Unlock()
			if peer != nil {
				if line, _, _ := strings.Cut(string(pkt), "\r\n"); strings.HasPrefix(line, "SIP/2.0 ") {
					r.t.Logf("A2RELAY %s <- %s cseq=%q", time.Now().Format("15:04:05.000"), line, sipHeader(string(pkt), "CSeq"))
				}
				_, _ = r.front.WriteToUDP(pkt, peer)
			}
		})
	}
}

func TestASlowProviderIsSignedInAgainAfterATestThatEndsStillTrying(t *testing.T) {
	t.Parallel()
	sb := sandbox.Get(t)
	var relay *slowRelay
	p := calls.Start(t, calls.Setup{
		Extensions:   outsideUsers(),
		Carrier:      &carriersim.Options{},
		PhoneTimeout: 10 * time.Minute,
		Peers:        []string{sb.IP},
		Routing: func(p *calls.PBX) *engine.Routing {
			return calls.SimRouting(p, nil)
		},
		Configure: func(p *calls.PBX, cfg *astconf.Config) error {
			relay = newSlowRelay(t, sb.IP, p.Carrier.Addr(), 1500*time.Millisecond, 16*time.Second)
			for i := range cfg.Trunks {
				if cfg.Trunks[i].ID == calls.TrunkRegistration {
					cfg.Trunks[i].Host, cfg.Trunks[i].Port = sb.IP, relay.Port()
				}
			}
			return nil
		},
	})
	ctx := p.WaitRegistered()
	t.Cleanup(func() {
		full, err := p.Asterisk.ReadFile(context.Background(), sandbox.LogDir+"/full.log")
		if err != nil {
			t.Logf("full.log: %v", err)
			return
		}
		for _, l := range strings.Split(full, "\n") {
			if strings.Contains(l, "A2PROBE") {
				t.Log(l)
			}
		}
	})
	heard := &heardTrunks{regs: map[string][]string{}, testing: map[string][]bool{}}
	svc := pbx.NewControlOnly(cliControl{ast: p.Asterisk}, heard)
	resource := engine.TrunkEndpointPrefix + calls.TrunkRegistration
	waitRegistered := func(within time.Duration) pbx.RegistrationLine {
		t.Helper()
		deadline := time.Now().Add(within)
		for {
			reg, err := svc.RegistrationNow(ctx, resource)
			must(t, err)
			if reg.Status == "Registered" && reg.Next > 12 {
				return reg
			}
			if time.Now().After(deadline) {
				t.Fatalf("the line is not registered after %s: %+v", within, reg)
			}
			time.Sleep(time.Second)
		}
	}
	// The first registration, through the slow relay.
	waitRegistered(60 * time.Second)

	tctx, cancel := context.WithTimeout(context.Background(), lines.MaxTestTime)
	res, err := lines.Test(tctx, lines.ServiceProbe(lines.Probe{Engine: lines.EngineConnected, Enabled: true, Registers: true,
		Host: sb.IP, Transport: "udp"}, svc, resource))
	cancel()
	must(t, err)
	t.Logf("the test: %s after %d ms (%s)", res.Result, res.WaitedMS, res.Registration)
	if res.Result != lines.TestStillTrying {
		t.Fatalf("the test of a line whose unregister is answered late: %+v", res)
	}
	reg := waitRegistered(90 * time.Second)
	t.Logf("registered again: %+v", reg)
	relay.mu.Lock()
	unregisters := len(relay.unregisters)
	relay.mu.Unlock()
	if unregisters != 2 {
		t.Errorf("got %d unregister transactions, want only the first request and its answer to the challenge", unregisters)
	}
	regs, _ := heard.heard(resource)
	if len(regs) == 0 || regs[len(regs)-1] != "Registered" {
		t.Errorf("the live listener heard %v", regs)
	}
}

func TestChangingThePasswordWhileTheUnregisterWaits(t *testing.T) {
	t.Parallel()
	sb := sandbox.Get(t)
	var relay *slowRelay
	p := calls.Start(t, calls.Setup{
		Extensions:   outsideUsers(),
		Carrier:      &carriersim.Options{},
		PhoneTimeout: 10 * time.Minute,
		Peers:        []string{sb.IP},
		Routing: func(p *calls.PBX) *engine.Routing {
			return calls.SimRouting(p, nil)
		},
		Configure: func(p *calls.PBX, cfg *astconf.Config) error {
			relay = newSlowRelay(t, sb.IP, p.Carrier.Addr(), 1500*time.Millisecond, 12*time.Second)
			for i := range cfg.Trunks {
				if cfg.Trunks[i].ID == calls.TrunkRegistration {
					cfg.Trunks[i].Host, cfg.Trunks[i].Port = sb.IP, relay.Port()
				}
			}
			return nil
		},
	})
	ctx := p.WaitRegistered()
	t.Cleanup(func() {
		full, err := p.Asterisk.ReadFile(context.Background(), sandbox.LogDir+"/full.log")
		if err != nil {
			t.Logf("full.log: %v", err)
			return
		}
		for _, l := range strings.Split(full, "\n") {
			if strings.Contains(l, "A2PROBE") {
				t.Log(l)
			}
		}
	})
	heard := &heardTrunks{regs: map[string][]string{}, testing: map[string][]bool{}}
	svc := pbx.NewControlOnly(cliControl{ast: p.Asterisk}, heard)
	resource := engine.TrunkEndpointPrefix + calls.TrunkRegistration
	waitRegistered := func(within time.Duration) pbx.RegistrationLine {
		t.Helper()
		deadline := time.Now().Add(within)
		for {
			reg, err := svc.RegistrationNow(ctx, resource)
			must(t, err)
			if reg.Status == "Registered" && reg.Next > 12 {
				return reg
			}
			if time.Now().After(deadline) {
				t.Fatalf("the line is not registered after %s: %+v", within, reg)
			}
			time.Sleep(time.Second)
		}
	}
	// The first registration, through the slow relay.
	waitRegistered(60 * time.Second)

	must(t, svc.RefreshRegistration(ctx, resource))
	limit := time.Now().Add(25 * time.Second)
	for {
		relay.mu.Lock()
		count := len(relay.unregisters)
		relay.mu.Unlock()
		if count == 2 {
			break
		}
		if time.Now().After(limit) {
			t.Fatal("the challenge was not answered")
		}
		time.Sleep(100 * time.Millisecond)
	}
	change := func(password string) {
		_, err := p.Reconfigure(ctx, func(cfg *astconf.Config) {
			for index := range cfg.Trunks {
				if cfg.Trunks[index].ID == calls.TrunkRegistration {
					cfg.Trunks[index].Password = password
				}
			}
		})
		must(t, err)
	}
	change("test-only-wrong-password")
	limit = time.Now().Add(45 * time.Second)
	for {
		reg, err := svc.RegistrationNow(ctx, resource)
		must(t, err)
		if reg.Status == "Rejected" && reg.Next > 12 {
			t.Log("new settings refused as expected")
			break
		}
		if time.Now().After(limit) {
			t.Fatalf("deferred registration did not use the changed settings: %+v", reg)
		}
		time.Sleep(time.Second)
	}
	change(p.Carrier.RegistrationPassword())
	must(t, svc.RefreshRegistration(ctx, resource))
	waitRegistered(60 * time.Second)
}
func TestAnExplicitUnregisterCancelsTheDeferredSignIn(t *testing.T) {
	t.Parallel()
	sb := sandbox.Get(t)
	var relay *slowRelay
	p := calls.Start(t, calls.Setup{
		Extensions:   outsideUsers(),
		Carrier:      &carriersim.Options{},
		PhoneTimeout: 10 * time.Minute,
		Peers:        []string{sb.IP},
		Routing: func(p *calls.PBX) *engine.Routing {
			return calls.SimRouting(p, nil)
		},
		Configure: func(p *calls.PBX, cfg *astconf.Config) error {
			relay = newSlowRelay(t, sb.IP, p.Carrier.Addr(), 1500*time.Millisecond, 12*time.Second)
			for i := range cfg.Trunks {
				if cfg.Trunks[i].ID == calls.TrunkRegistration {
					cfg.Trunks[i].Host, cfg.Trunks[i].Port = sb.IP, relay.Port()
				}
			}
			return nil
		},
	})
	ctx := p.WaitRegistered()
	t.Cleanup(func() {
		full, err := p.Asterisk.ReadFile(context.Background(), sandbox.LogDir+"/full.log")
		if err != nil {
			t.Logf("full.log: %v", err)
			return
		}
		for _, l := range strings.Split(full, "\n") {
			if strings.Contains(l, "A2PROBE") {
				t.Log(l)
			}
		}
	})
	heard := &heardTrunks{regs: map[string][]string{}, testing: map[string][]bool{}}
	svc := pbx.NewControlOnly(cliControl{ast: p.Asterisk}, heard)
	resource := engine.TrunkEndpointPrefix + calls.TrunkRegistration
	waitRegistered := func(within time.Duration) pbx.RegistrationLine {
		t.Helper()
		deadline := time.Now().Add(within)
		for {
			reg, err := svc.RegistrationNow(ctx, resource)
			must(t, err)
			if reg.Status == "Registered" && reg.Next > 12 {
				return reg
			}
			if time.Now().After(deadline) {
				t.Fatalf("the line is not registered after %s: %+v", within, reg)
			}
			time.Sleep(time.Second)
		}
	}
	// The first registration, through the slow relay.
	waitRegistered(60 * time.Second)

	must(t, svc.RefreshRegistration(ctx, resource))
	limit := time.Now().Add(25 * time.Second)
	for {
		relay.mu.Lock()
		count := len(relay.unregisters)
		relay.mu.Unlock()
		if count == 2 {
			break
		}
		if time.Now().After(limit) {
			t.Fatal("the challenge was not answered")
		}
		time.Sleep(100 * time.Millisecond)
	}
	_, err := p.Asterisk.CLI(ctx, "pjsip send unregister "+resource)
	must(t, err)
	limit = time.Now().Add(25 * time.Second)
	for {
		reg, err := svc.RegistrationNow(ctx, resource)
		must(t, err)
		if reg.Status == "Unregistered" {
			break
		}
		if time.Now().After(limit) {
			t.Fatalf("unregister did not finish: %+v", reg)
		}
		time.Sleep(time.Second)
	}
	for deadline := time.Now().Add(12 * time.Second); time.Now().Before(deadline); {
		reg, err := svc.RegistrationNow(ctx, resource)
		must(t, err)
		if reg.Status != "Unregistered" {
			t.Fatalf("sign-in resumed after explicit unregister: %+v", reg)
		}
		time.Sleep(time.Second)
	}
}
func TestTheOriginalSlowUnregisterCompletesWithoutASecondUnregister(t *testing.T) {
	t.Parallel()
	sb := sandbox.Get(t)
	var relay *slowRelay
	p := calls.Start(t, calls.Setup{
		Extensions:   outsideUsers(),
		Carrier:      &carriersim.Options{},
		PhoneTimeout: 10 * time.Minute,
		Peers:        []string{sb.IP},
		Routing: func(p *calls.PBX) *engine.Routing {
			return calls.SimRouting(p, nil)
		},
		Configure: func(p *calls.PBX, cfg *astconf.Config) error {
			relay = newSlowRelay(t, sb.IP, p.Carrier.Addr(), 1500*time.Millisecond, 12*time.Second)
			for i := range cfg.Trunks {
				if cfg.Trunks[i].ID == calls.TrunkRegistration {
					cfg.Trunks[i].Host, cfg.Trunks[i].Port = sb.IP, relay.Port()
				}
			}
			return nil
		},
	})
	ctx := p.WaitRegistered()
	t.Cleanup(func() {
		full, err := p.Asterisk.ReadFile(context.Background(), sandbox.LogDir+"/full.log")
		if err != nil {
			t.Logf("full.log: %v", err)
			return
		}
		for _, l := range strings.Split(full, "\n") {
			if strings.Contains(l, "A2PROBE") {
				t.Log(l)
			}
		}
	})
	heard := &heardTrunks{regs: map[string][]string{}, testing: map[string][]bool{}}
	svc := pbx.NewControlOnly(cliControl{ast: p.Asterisk}, heard)
	resource := engine.TrunkEndpointPrefix + calls.TrunkRegistration
	waitRegistered := func(within time.Duration) pbx.RegistrationLine {
		t.Helper()
		deadline := time.Now().Add(within)
		for {
			reg, err := svc.RegistrationNow(ctx, resource)
			must(t, err)
			if reg.Status == "Registered" && reg.Next > 12 {
				return reg
			}
			if time.Now().After(deadline) {
				t.Fatalf("the line is not registered after %s: %+v", within, reg)
			}
			time.Sleep(time.Second)
		}
	}
	// The first registration, through the slow relay.
	waitRegistered(60 * time.Second)

	must(t, svc.RefreshRegistration(ctx, resource))
	limit := time.Now().Add(25 * time.Second)
	for {
		relay.mu.Lock()
		count := len(relay.unregisters)
		relay.mu.Unlock()
		if count == 2 {
			break
		}
		if time.Now().After(limit) {
			t.Fatal("the challenge was not answered")
		}
		time.Sleep(100 * time.Millisecond)
	}
	reg := waitRegistered(90 * time.Second)
	relay.mu.Lock()
	count := len(relay.unregisters)
	relay.mu.Unlock()
	if count != 2 {
		t.Fatalf("extra unregister transactions: %d", count)
	}
	t.Logf("registered again without another CLI command: %+v", reg)
}
