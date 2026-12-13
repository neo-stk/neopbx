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
	r := &slowRelay{front: front, back: back, delay: delay, unregisterDelay: unregisterDelay, unregisters: map[string]bool{}}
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
