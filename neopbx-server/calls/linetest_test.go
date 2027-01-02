//go:build calls

package calls_test

import (
	"context"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neo-stk/neopbx/neopbx-server/calls"
	"github.com/neo-stk/neopbx/neopbx-server/carriersim"
	"github.com/neo-stk/neopbx/neopbx-server/engine"
	"github.com/neo-stk/neopbx/neopbx-server/lines"
	"github.com/neo-stk/neopbx/neopbx-server/live"
	"github.com/neo-stk/neopbx/neopbx-server/pbx"
	"github.com/neo-stk/neopbx/neopbx-server/phonefarm"
)

// heardTrunks is a live listener that keeps every registration it heard
// of each trunk, and the starts and ends of tests.
type heardTrunks struct {
	mu      sync.Mutex
	regs    map[string][]string
	testing map[string][]bool
}

func (h *heardTrunks) DeviceRegistered(string, bool)         {}
func (h *heardTrunks) DevicesRegistered(map[string]bool)     {}
func (h *heardTrunks) TrunkTesting(resource string, on bool) { h.add(resource, "", &on) }
func (h *heardTrunks) TrunksRegistered(regs map[string]live.Registration) {
	for name, r := range regs {
		h.add(name, r.Status, nil)
	}
}

func (h *heardTrunks) add(name, status string, testing *bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if testing != nil {
		h.testing[name] = append(h.testing[name], *testing)
		return
	}
	h.regs[name] = append(h.regs[name], status)
}

func (h *heardTrunks) heard(name string) ([]string, []bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.regs[name]...), append([]bool(nil), h.testing[name]...)
}

// noNames is a resolver that knows no name, so the unknown address is
// looked up without a query leaving the machine.
type noNames struct{}

func (noNames) LookupHost(_ context.Context, host string) ([]string, error) {
	return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
}

func (noNames) LookupSRV(_ context.Context, _, _, name string) (string, []*net.SRV, error) {
	return "", nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
}

// Test connection against a real Asterisk and the carrier simulator
// (#855): the registration trunk, healthy, answers "signed in" 20 times
// in a row while a call on it stays up, and each answer is the answer to
// the new sign-in (Asterisk sends it 1 to 11 seconds after it was told
// to, so a fixed wait of 8 seconds fails some of them, and the state
// before the new sign-in answers at once). The test's own drop of the
// registration reaches no live listener and the engine keeps using the
// line. Then a wrong password, a provider that does not answer, an
// unknown address, a line that is off and a phone engine that is not
// connected each give their answer.
func TestConnectionTestAgainstAsteriskAndTheCarrierSimulator(t *testing.T) {
	t.Parallel()
	p := calls.Start(t, calls.Setup{
		Extensions:   outsideUsers(),
		Carrier:      &carriersim.Options{},
		PhoneTimeout: 10 * time.Minute,
		Routing: func(p *calls.PBX) *engine.Routing {
			r := calls.SimRouting(p, nil)
			// Outside calls take the registration trunk, the one under test.
			r.Outbound = []engine.OutboundRule{{ID: "r1", TrunkIDs: []string{calls.TrunkRegistration}}}
			return r
		},
	})
	ctx := p.WaitRegistered()
	heard := &heardTrunks{regs: map[string][]string{}, testing: map[string][]bool{}}
	svc := pbx.NewControlOnly(cliControl{ast: p.Asterisk}, heard)
	resource := engine.TrunkEndpointPrefix + calls.TrunkRegistration
	probe := func() lines.Probe {
		return lines.ServiceProbe(lines.Probe{Engine: lines.EngineConnected, Enabled: true, Registers: true,
			Host: p.Carrier.IP(), Transport: "udp"}, svc, resource)
	}
	run := func(name string, pr lines.Probe) lines.Result {
		t.Helper()
		tctx, cancel := context.WithTimeout(context.Background(), lines.MaxTestTime)
		defer cancel()
		res, err := lines.Test(tctx, pr)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		t.Logf("%s: %s after %d ms (%s)", name, res.Result, res.WaitedMS, res.Registration)
		return res
	}

	// A call on the line, up for the whole run
	tone := phonefarm.Tones[4]
	out, err := p.Phone("a1").Dial(ctx, carriersim.National(carriersim.ToneNumber(tone)))
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, tone))

	for i := range 20 {
		res := run("healthy line", probe())
		if res.Result != lines.TestSignedIn {
			t.Fatalf("test %d of a healthy line: %+v", i+1, res)
		}
		// Asterisk sends the new sign-in a second after it was told to at
		// the earliest: an answer before that is the state from before.
		if res.WaitedMS < 1000 {
			t.Fatalf("test %d answered after %d ms, before the new sign-in went out", i+1, res.WaitedMS)
		}
	}
	regs, testing := heard.heard(resource)
	for _, r := range regs {
		if r != "Registered" {
			t.Errorf("the live listener heard the line as %s: %v", r, regs)
			break
		}
	}
	if len(testing) != 40 {
		t.Errorf("the listener heard %d starts and ends of tests, want 40", len(testing))
	}
	must(t, out.HearsOnly(ctx, tone))
	must(t, out.Hangup(ctx))

	// The engine keeps using a line under test, also while Asterisk says
	// it is not registered (the engine asks the hold through trunkDown;
	// here the service's own view).
	release := svc.HoldTrunk(resource)
	if st, err := svc.RegistrationNow(ctx, resource); err != nil || !st.Known {
		t.Fatalf("registration under a hold: %+v %v", st, err)
	}
	release()

	// Only the line's own answers: an unknown address, a line that is
	// off and a phone engine that is not connected need no sign-in.
	unknown := probe()
	unknown.Host = "sip.provider.invalid"
	unknown.Resolve = func(ctx context.Context, host, transport string) error {
		return lines.ResolveAddress(ctx, noNames{}, host, transport)
	}
	if res := run("unknown address", unknown); res.Result != lines.TestAddressUnknown {
		t.Errorf("unknown address: %+v", res)
	}
	off := probe()
	off.Enabled = false
	if res := run("line off", off); res.Result != lines.TestLineOff {
		t.Errorf("line off: %+v", res)
	}
	lost := probe()
	lost.Engine = lines.EngineLost
	if res := run("engine not connected", lost); res.Result != lines.TestEngineLost {
		t.Errorf("engine not connected: %+v", res)
	}
	gone := lines.ServiceProbe(lines.Probe{Engine: lines.EngineConnected, Enabled: true, Registers: true, Host: p.Carrier.IP()},
		pbx.NewControlOnly(failingControl{}, nil), resource)
	if res := run("engine gone during the test", gone); res.Result != lines.TestEngineLost {
		t.Errorf("engine gone: %+v", res)
	}

	// A wrong password: Asterisk keeps saying Registered after the change
	// until it signs in again; the test signs in and hears the refusal.
	if _, err := p.Reconfigure(ctx, func(cfg *astconf.Config) {
		for i := range cfg.Trunks {
			if cfg.Trunks[i].ID == calls.TrunkRegistration {
				cfg.Trunks[i].Password = "test-only-wrong-password"
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	if res := run("wrong password", probe()); res.Result != lines.TestRejected {
		t.Errorf("wrong password: %+v", res)
	}

	// A provider that does not answer: an address of the sandbox where
	// nothing runs.
	silent, err := p.Sandbox.NewIP(ctx)
	must(t, err)
	if _, err := p.Reconfigure(ctx, func(cfg *astconf.Config) {
		for i := range cfg.Trunks {
			if cfg.Trunks[i].ID == calls.TrunkRegistration {
				cfg.Trunks[i].Host = silent
				cfg.Trunks[i].Password = p.Carrier.RegistrationPassword()
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	quiet := probe()
	quiet.Host = silent
	if res := run("silent provider", quiet); res.Result != lines.TestNoAnswer {
		t.Errorf("silent provider: %+v", res)
	}
}

// failingControl is an Asterisk whose control socket is gone.
type failingControl struct{}

func (failingControl) Command(context.Context, string) (string, error) { return "", pbx.ErrNotRunning }
func (failingControl) Send(context.Context, string) error              { return pbx.ErrNotRunning }
