//go:build calls

package calls_test

import (
	"context"
	"errors"
	"net"
	"os"
	"strconv"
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
// password) it holds for unregisterDelay; with holdEvery, the answers to
// every unregister.
type slowRelay struct {
	front, back     *net.UDPConn
	delay           time.Duration
	unregisterDelay time.Duration
	holdEvery       bool
	mu              sync.Mutex
	peer            *net.UDPAddr
	unregisters     map[string]bool
	// unregistered is when the relay handed Asterisk the final answer to
	// the held unregister, registerAfter when the next REGISTER with a
	// positive Expires came after it
	unregistered, registerAfter time.Time
	wg                          sync.WaitGroup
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
				r.unregisters[tx] = r.holdEvery || len(r.unregisters) < 2
			}
		} else if strings.HasPrefix(msg, "REGISTER ") && !r.unregistered.IsZero() && r.registerAfter.IsZero() {
			r.registerAfter = time.Now()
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
		final := strings.HasPrefix(string(pkt), "SIP/2.0 2")
		held := delay == r.unregisterDelay
		time.AfterFunc(delay, func() {
			r.mu.Lock()
			peer := r.peer
			if held && final && r.unregistered.IsZero() {
				r.unregistered = time.Now()
			}
			r.mu.Unlock()
			if peer != nil {
				_, _ = r.front.WriteToUDP(pkt, peer)
			}
		})
	}
}

// slowLine is a PBX whose registration trunk reaches the carrier
// simulator through a slowRelay, with the server's control of its sign-in.
type slowLine struct {
	p        *calls.PBX
	relay    *slowRelay
	svc      *pbx.Service
	heard    *heardTrunks
	ctx      context.Context
	resource string
}

// startSlowLine starts the PBX with answers 1.5 s late and the first
// unregister's answers held for unregisterDelay, and waits until the line
// is registered through the relay.
func startSlowLine(t *testing.T, unregisterDelay time.Duration) *slowLine {
	t.Helper()
	return startSlowLineHolding(t, unregisterDelay, false)
}

// startSlowLineHolding is startSlowLine whose relay holds the answers to
// every unregister when holdEvery is set.
func startSlowLineHolding(t *testing.T, unregisterDelay time.Duration, holdEvery bool) *slowLine {
	t.Helper()
	sb := sandbox.Get(t)
	l := &slowLine{resource: engine.TrunkEndpointPrefix + calls.TrunkRegistration}
	l.p = calls.Start(t, calls.Setup{
		Extensions:   outsideUsers(),
		Carrier:      &carriersim.Options{},
		PhoneTimeout: 10 * time.Minute,
		Peers:        []string{sb.IP},
		Routing: func(p *calls.PBX) *engine.Routing {
			return calls.SimRouting(p, nil)
		},
		Configure: func(p *calls.PBX, cfg *astconf.Config) error {
			l.relay = newSlowRelay(t, sb.IP, p.Carrier.Addr(), 1500*time.Millisecond, unregisterDelay)
			l.relay.mu.Lock()
			l.relay.holdEvery = holdEvery
			l.relay.mu.Unlock()
			for i := range cfg.Trunks {
				if cfg.Trunks[i].ID == calls.TrunkRegistration {
					cfg.Trunks[i].Host, cfg.Trunks[i].Port = sb.IP, l.relay.Port()
				}
			}
			return nil
		},
	})
	l.ctx = l.p.WaitRegistered()
	l.heard = &heardTrunks{regs: map[string][]string{}, testing: map[string][]bool{}}
	l.svc = pbx.NewControlOnly(cliControl{ast: l.p.Asterisk}, l.heard)
	l.waitRegistered(t, 60*time.Second)
	return l
}

// waitRegistered waits until Asterisk has the line registered with a
// fresh expiry.
func (l *slowLine) waitRegistered(t *testing.T, within time.Duration) pbx.RegistrationLine {
	t.Helper()
	deadline := time.Now().Add(within)
	for {
		reg, err := l.svc.RegistrationNow(l.ctx, l.resource)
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

// unregisters is how many unregister transactions the relay saw.
func (l *slowLine) unregisters() int {
	l.relay.mu.Lock()
	defer l.relay.mu.Unlock()
	return len(l.relay.unregisters)
}

// sendRegisterAndWaitForTheChallenge has Asterisk send the sign-in again
// (an unregister first) and waits until it answered the unregister's
// challenge, which the relay holds.
func (l *slowLine) sendRegisterAndWaitForTheChallenge(t *testing.T) {
	t.Helper()
	must(t, l.svc.RefreshRegistration(l.ctx, l.resource))
	for limit := time.Now().Add(25 * time.Second); l.unregisters() != 2; {
		if time.Now().After(limit) {
			t.Fatal("the challenge to the unregister was not answered")
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// TestASlowProviderIsSignedInAgainAfterATestThatEndsStillTrying: Test
// connection of a line whose unregister is answered 16 s late ends still
// trying, and the line is signed in again with no more than the first
// unregister. It guards that exit; it is no proof of the fix for #1314:
// through the line test the server's own re-send brings the line back on a
// stock Asterisk too, at Asterisk's default delay before the sign-in. The
// two tests below without the line test are the ones stock fails.
func TestASlowProviderIsSignedInAgainAfterATestThatEndsStillTrying(t *testing.T) {
	t.Parallel()
	l := startSlowLine(t, 16*time.Second)
	tctx, cancel := context.WithTimeout(context.Background(), lines.MaxTestTime)
	res, err := lines.Test(tctx, lines.ServiceProbe(lines.Probe{Engine: lines.EngineConnected, Enabled: true, Registers: true,
		Host: sandbox.Get(t).IP, Transport: "udp"}, l.svc, l.resource))
	cancel()
	must(t, err)
	t.Logf("the test: %s after %d ms (%s)", res.Result, res.WaitedMS, res.Registration)
	if res.Result != lines.TestStillTrying {
		t.Fatalf("the test of a line whose unregister is answered late: %+v", res)
	}
	reg := l.waitRegistered(t, 90*time.Second)
	t.Logf("registered again: %+v", reg)
	if n := l.unregisters(); n != 2 {
		t.Errorf("got %d unregister transactions, want only the first request and its answer to the challenge", n)
	}
	regs, _ := l.heard.heard(l.resource)
	if len(regs) == 0 || regs[len(regs)-1] != "Registered" {
		t.Errorf("the live listener heard %v", regs)
	}
}

// TestTheOriginalSlowUnregisterCompletesWithoutASecondUnregister: the
// sign-in Asterisk scheduled waits for the held unregister and goes out
// right after its final answer, with no second unregister (#1314).
func TestTheOriginalSlowUnregisterCompletesWithoutASecondUnregister(t *testing.T) {
	t.Parallel()
	l := startSlowLine(t, 12*time.Second)
	l.sendRegisterAndWaitForTheChallenge(t)
	reg := l.waitRegistered(t, 90*time.Second)
	if n := l.unregisters(); n != 2 {
		t.Fatalf("got %d unregister transactions, want the first request and its answer to the challenge", n)
	}
	l.relay.mu.Lock()
	done, sent := l.relay.unregistered, l.relay.registerAfter
	l.relay.mu.Unlock()
	if done.IsZero() || sent.IsZero() || sent.Sub(done) > 5*time.Second {
		t.Fatalf("the sign-in went out %v after the unregister's final answer (at %v, sign-in at %v); want within 5 s", sent.Sub(done), done, sent)
	}
	t.Logf("registered again %v after the unregister's final answer, without another command: %+v", sent.Sub(done), reg)
}

// TestAnExplicitUnregisterCancelsTheDeferredSignIn: an unregister while
// the sign-in waits for the earlier one ends it; the line stays
// unregistered (#1314). It guards that exit of the patch; a stock Asterisk
// passes it too, so it is no proof of the fix.
func TestAnExplicitUnregisterCancelsTheDeferredSignIn(t *testing.T) {
	t.Parallel()
	l := startSlowLine(t, 12*time.Second)
	l.sendRegisterAndWaitForTheChallenge(t)
	_, err := l.p.Asterisk.CLI(l.ctx, "pjsip send unregister "+l.resource)
	must(t, err)
	for limit := time.Now().Add(25 * time.Second); ; {
		reg, err := l.svc.RegistrationNow(l.ctx, l.resource)
		must(t, err)
		if reg.Status == "Unregistered" {
			break
		}
		if time.Now().After(limit) {
			t.Fatalf("the unregister did not finish: %+v", reg)
		}
		time.Sleep(time.Second)
	}
	for deadline := time.Now().Add(12 * time.Second); time.Now().Before(deadline); {
		reg, err := l.svc.RegistrationNow(l.ctx, l.resource)
		must(t, err)
		if reg.Status != "Unregistered" {
			t.Fatalf("the sign-in came back after an explicit unregister: %+v", reg)
		}
		time.Sleep(time.Second)
	}
}

// TestAServerStartedAfterADroppedSignInSendsItAgain: the line's sign-in is
// gone with nothing scheduled, as Asterisk leaves it after the drop of
// #898, and no watch follows it, as after a server restart. The new
// server's background poll sends it again and the line is registered
// (#923).
func TestAServerStartedAfterADroppedSignInSendsItAgain(t *testing.T) {
	t.Parallel()
	l := startSlowLine(t, 12*time.Second)
	l.sendRegisterAndWaitForTheChallenge(t)
	_, err := l.p.Asterisk.CLI(l.ctx, "pjsip send unregister "+l.resource)
	must(t, err)
	for limit := time.Now().Add(45 * time.Second); ; {
		reg, err := l.svc.RegistrationNow(l.ctx, l.resource)
		must(t, err)
		if reg.Status == "Unregistered" && reg.Next < -6 {
			break
		}
		if time.Now().After(limit) {
			t.Fatalf("the sign-in is not overdue: %+v", reg)
		}
		time.Sleep(time.Second)
	}
	restarted := pbx.NewControlOnly(cliControl{ast: l.p.Asterisk}, l.heard)
	must(t, restarted.PollSignIns(l.ctx))
	l.waitRegistered(t, 60*time.Second)
}

// TestChangingThePasswordWhileTheUnregisterWaits: a reload while the
// sign-in waits for the unregister lets go of it; the new settings decide
// (#1314).
func TestChangingThePasswordWhileTheUnregisterWaits(t *testing.T) {
	t.Parallel()
	l := startSlowLine(t, 12*time.Second)
	l.sendRegisterAndWaitForTheChallenge(t)
	change := func(password string) {
		_, err := l.p.Reconfigure(l.ctx, func(cfg *astconf.Config) {
			for i := range cfg.Trunks {
				if cfg.Trunks[i].ID == calls.TrunkRegistration {
					cfg.Trunks[i].Password = password
				}
			}
		})
		must(t, err)
	}
	change("test-only-wrong-password")
	for limit := time.Now().Add(45 * time.Second); ; {
		reg, err := l.svc.RegistrationNow(l.ctx, l.resource)
		must(t, err)
		if reg.Status == "Rejected" && reg.Next > 12 {
			break
		}
		if time.Now().After(limit) {
			t.Fatalf("the waiting sign-in did not take the changed settings: %+v", reg)
		}
		time.Sleep(time.Second)
	}
	change(l.p.Carrier.RegistrationPassword())
	must(t, l.svc.RefreshRegistration(l.ctx, l.resource))
	l.waitRegistered(t, 60*time.Second)
}

// Register again at a provider that holds the answers to every unregister
// 16 s, as the server does it: one sign-in, then the watch (P159). On
// NeoPBX's build (level 1 and up) the guard holds the line's next sign-ins
// until the answer, the patched Asterisk sends the REGISTER after the
// unregister's answer, and the line is signed in again. On an older one (a
// stock Asterisk) the guard is off and the watch sends again as before;
// whether that brings the line back depends on timing, as on main (here
// 36.5 s, on a busy two-core runner not within 120 s), so the test checks
// that it behaves as main and only logs the outcome. The calls job's slow
// part runs it on the checkout's image and on stock 24.0.0
// (NEOPBX_ASTERISK_LEVEL says which level to expect).
func TestRegisterAgainBringsBackALineAtAnAlwaysSlowProvider(t *testing.T) {
	t.Parallel()
	l := startSlowLineHolding(t, 16*time.Second, true)
	build, err := l.svc.AsteriskBuild(l.ctx)
	must(t, err)
	t.Logf("Asterisk build %q, level %d", build.User, build.Level)
	if want := os.Getenv("NEOPBX_ASTERISK_LEVEL"); want != "" && strconv.Itoa(build.Level) != want {
		t.Fatalf("Asterisk says level %d, want %s", build.Level, want)
	}
	guarded := build.Level >= pbx.LevelSignInGuard
	start := time.Now()
	must(t, l.svc.RefreshRegistration(l.ctx, l.resource))
	l.svc.WatchRegistration(l.resource)
	under := l.svc.SignInUnderWay(l.ctx, l.resource)
	if guarded != errors.Is(under, pbx.ErrSignInUnderWay) {
		t.Errorf("level %d: the sign-in holds the line: %v", build.Level, under)
	}
	defer func() {
		// The patch registers anyway after 64 s without the unregister's
		// final answer; say whether it had to
		text, _ := l.p.Asterisk.ReadFile(context.Background(), "/var/log/asterisk/full.log")
		t.Logf("level %d: the patch registered without the unregister's answer %d times", build.Level, strings.Count(text, "registering anyway"))
	}()
	for time.Since(start) < 120*time.Second {
		reg, err := l.svc.RegistrationNow(l.ctx, l.resource)
		must(t, err)
		if reg.Status == "Registered" && reg.Next > 12 {
			t.Logf("level %d: registered again after %.1f s, %d unregister transactions", build.Level, time.Since(start).Seconds(), l.unregisters())
			return
		}
		time.Sleep(time.Second)
	}
	reg, _ := l.svc.RegistrationNow(l.ctx, l.resource)
	if guarded {
		t.Errorf("level %d: not registered again after 120 s: %+v, %d unregister transactions", build.Level, reg, l.unregisters())
		return
	}
	// As on main: the watch sent the sign-in again every 15 s while it was
	// overdue, not held back (each send is one more unregister of two
	// transactions; held back, it would send once more at 70 s)
	t.Logf("level %d: not registered again after 120 s: %+v, %d unregister transactions", build.Level, reg, l.unregisters())
	if l.unregisters() < 6 {
		t.Errorf("level %d: the watch sent nothing again: %d unregister transactions", build.Level, l.unregisters())
	}
}
