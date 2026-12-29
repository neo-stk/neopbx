//go:build calls

package calls_test

import (
	"context"
	"errors"
	"fmt"
	"net"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

var uncheckedNames atomic.Int64

// uncheckedWay is how the address line of uncheckedLines reaches its provider: at
// its address over UDP, by name over transport, by a name with these addresses
// ("6", "46"), or only through the proxy at that address. The provider's
// certificate is for the name, or with another for its address only.
type uncheckedWay struct {
	transport      astconf.Transport
	addresses      string
	another, proxy bool
}

// uncheckedLines is a server whose emergency calls take these lines in this
// order; the provider refuses them on the lines refuses.
func uncheckedLines(way uncheckedWay, refuses string, lines ...string) calls.Setup {
	setup := emergencyFormsSetup(false)
	setup.Carrier.RefuseEmergency = map[string]carriersim.Trunk{
		calls.TrunkAddress: carriersim.Address, calls.TrunkRegistration: carriersim.Registration}[refuses]
	// The tests that run at the same time share one name server
	name := fmt.Sprintf("unchecked-%d.invalid", uncheckedNames.Add(1))
	if way.addresses != "" {
		setup.IPv6, setup.Names = true, map[string]string{name: way.addresses}
	}
	if way.transport != "" {
		setup.Streams, setup.Names = true, map[string]string{name: "4"}
		if !way.another {
			setup.StreamNames = []string{name}
		}
		// A phone over TLS, so Asterisk speaks it
		setup.Extensions[0].Devices = append(setup.Extensions[0].Devices, calls.Device{ID: "a9", SRTP: true, Offline: true})
	}
	routing := setup.Routing
	setup.Routing = func(p *calls.PBX) *engine.Routing {
		r := routing(p)
		for id := range r.Trunks {
			if !slices.Contains(lines, id) {
				delete(r.Trunks, id)
			}
		}
		r.Emergency.TrunkID = lines[0]
		return r
	}
	setup.Configure = func(p *calls.PBX, cfg *astconf.Config) error {
		hop := cfg.Emergency.Route[0]
		cfg.Emergency.Route = nil
		for _, id := range lines {
			hop.TrunkID = id
			cfg.Emergency.Route = append(cfg.Emergency.Route, hop)
		}
		if way.addresses != "" {
			cfg.System.IPv6Address = "::"
		}
		for i := range cfg.Trunks {
			tr := &cfg.Trunks[i]
			if len(lines) > 1 || way.another {
				tr.QualifySeconds = -1 // only checkEvery has them checked
			}
			if tr.ID != calls.TrunkAddress {
				continue
			}
			if way.addresses != "" {
				tr.Host = name
			}
			if way.proxy {
				tr.Host, tr.OutboundProxy, tr.OutboundProxyPort = "192.0.2.10", p.Carrier.IP(), 5060
				tr.Match = []string{p.Carrier.IP()}
			}
			if way.transport != "" {
				tr.Host, tr.Port, tr.Transport = name, 5060, way.transport
			}
			if way.transport == astconf.TransportTLS {
				tr.Port = 5061
			}
		}
		return nil
	}
	return setup
}

// checkEvery sets how often Asterisk checks lines; it checks them at once then.
func checkEvery(ctx context.Context, t *testing.T, pbx *calls.PBX, seconds int, lines ...string) {
	t.Helper()
	_, err := pbx.Reconfigure(ctx, func(cfg *astconf.Config) {
		for i := range cfg.Trunks {
			if tr := &cfg.Trunks[i]; slices.Contains(lines, tr.ID) {
				tr.QualifySeconds = seconds
			}
		}
	})
	must(t, err)
}

// atNobody moves lines to addresses of their own where nobody answers; with second
// the provider is their second server.
func atNobody(ctx context.Context, t *testing.T, p *calls.PBX, second bool, lines ...string) {
	t.Helper()
	at := map[string]string{}
	for _, line := range lines {
		ip, err := p.Sandbox.NewIP(ctx)
		must(t, err)
		at[line] = ip
	}
	_, err := p.Reconfigure(ctx, func(cfg *astconf.Config) {
		for i := range cfg.Trunks {
			tr := &cfg.Trunks[i]
			if at[tr.ID] == "" {
				continue
			}
			if second {
				tr.Second = &astconf.TrunkServer{Host: tr.Host, Port: tr.Port}
			}
			tr.Host, tr.QualifySeconds = at[tr.ID], 600
		}
	})
	must(t, err)
	for _, line := range lines {
		waitContact(ctx, t, p, line, "Unavail")
	}
}

// waitContact waits until Asterisk's last check of a line has this result. On a busy
// machine the first check may get no answer, or not come at all after a reload, so
// the line is checked again after some seconds.
func waitContact(ctx context.Context, t *testing.T, pbx *calls.PBX, line, status string) {
	t.Helper()
	of := regexp.MustCompile(`Contact:\s+` + engine.TrunkEndpointPrefix + line + `/\S+\s+\S+\s+(\w+)`)
	again := time.Now().Add(15 * time.Second)
	for end := time.Now().Add(75 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		contacts, err := pbx.Asterisk.CLI(ctx, "pjsip show contacts")
		must(t, err)
		if m := of.FindStringSubmatch(contacts); m != nil && m[1] == status {
			return
		} else if time.Now().After(end) {
			t.Fatalf("the check of line %s is not %s:\n%s", line, status, contacts)
		}
		if time.Now().After(again) {
			again = time.Now().Add(15 * time.Second)
			_, err := pbx.Asterisk.CLI(ctx, "pjsip qualify "+engine.TrunkEndpointPrefix+line)
			must(t, err)
		}
	}
}

// checksLines has the engine check refused lines again as the server does, over
// Asterisk's control socket.
func checksLines(setup calls.Setup) calls.Setup {
	setup.Engine = func(p *calls.PBX, cfg *engine.Config) {
		cfg.LineAnswers = pbx.LineAnswers(controlOf(p.Asterisk))
	}
	return setup
}

// controlOf is an Asterisk's control socket as the server has it.
func controlOf(ast *sandbox.Asterisk) pbx.Control { return pbx.NewControl(ast.ControlSocket()) }

// providerAwayFor is how long providerAway keeps the provider away at least.
const providerAwayFor = 14 * time.Second

// providerAway pauses the simulator until back is called. After a change of the
// configuration Asterisk checks a line at a random moment within 10 seconds, for 3
// seconds, also when it did so at once: back waits for that, for the provider would
// answer it.
func providerAway(ctx context.Context, t *testing.T, p *calls.PBX) (back func()) {
	t.Helper()
	docker, id := p.Sandbox.Docker, p.Carrier.Asterisk().ID
	must(t, docker.PauseContainer(ctx, id))
	var once sync.Once
	over := time.Now().Add(providerAwayFor)
	back = func() {
		once.Do(func() {
			time.Sleep(time.Until(over))
			_ = docker.UnpauseContainer(context.Background(), id)
		})
	}
	t.Cleanup(back)
	return back
}

// The provider was away for a moment as Asterisk checked lines of the emergency
// route, and is back: Asterisk refuses to dial them until its next check. Once no
// other line takes the call they are checked again at once, and it goes out over
// the first of them that is back as it did before, with everything the provider
// sees (#3224). Two people who call at the same moment both get through.
func TestAnEmergencyCallTakesALineWhoseCheckGotNoAnswer(t *testing.T) {
	t.Parallel()
	addr, reg := []string{calls.TrunkAddress}, []string{calls.TrunkRegistration}
	both := slices.Concat(addr, reg)
	for _, tc := range []struct {
		name  string
		lines []string
		way   uncheckedWay
		// out are the lines the provider was away for; the others refuse the call
		out []string
		// gone is a line whose provider stays away, with second only its first server
		gone   string
		second bool
		// restarts has the provider's server start anew, so the line's connection
		// is dead
		restarts bool
	}{
		// It signs in, and its provider asks each call for the password
		{name: "one line", lines: reg, out: reg},
		{name: "one line by name over TCP", lines: addr, way: uncheckedWay{transport: astconf.TransportTCP}, out: addr},
		{name: "one line by name over TLS", lines: addr, way: uncheckedWay{transport: astconf.TransportTLS}, out: addr},
		{name: "over TLS to a server that started anew", lines: addr, way: uncheckedWay{transport: astconf.TransportTLS}, out: addr, restarts: true},
		{name: "one line behind a proxy", lines: addr, way: uncheckedWay{proxy: true}, out: addr},
		{name: "one line by name over IPv6", lines: addr, way: uncheckedWay{addresses: "6"}, out: addr},
		{name: "a name with several addresses", lines: both, way: uncheckedWay{addresses: "46"}, out: addr},
		{name: "a line's second server", lines: addr, out: addr, gone: calls.TrunkAddress, second: true},
		{name: "the last of two lines", lines: []string{calls.TrunkRegistration, calls.TrunkAddress}, out: addr},
		{name: "the first of two lines", lines: both, out: addr},
		{name: "the first of two lines, over TLS", lines: both, way: uncheckedWay{transport: astconf.TransportTLS}, out: addr},
		{name: "both lines", lines: both, out: both},
		{name: "both lines, and the first stays away", lines: both, out: reg, gone: calls.TrunkAddress},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			refuses := ""
			for _, line := range tc.lines {
				if !slices.Contains(tc.out, line) && line != tc.gone {
					refuses = line
				}
			}
			setup := checksLines(uncheckedLines(tc.way, refuses, tc.lines...))
			if tc.second {
				routing := setup.Routing
				setup.Routing = func(p *calls.PBX) *engine.Routing {
					r := routing(p)
					line := r.Trunks[tc.gone]
					line.Second = true
					r.Trunks[tc.gone] = line
					return r
				}
			}
			p := calls.Start(t, setup)
			p.WaitRegistered()
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
			defer cancel()
			contacts := slices.Clone(tc.out)
			if tc.gone != "" {
				atNobody(ctx, t, p, tc.second, tc.gone)
			}
			if tc.second {
				contacts = []string{tc.gone + engine.SecondServerSuffix}
				waitContact(ctx, t, p, contacts[0], "Avail")
			}
			away := func() {
				t.Helper()
				for _, contact := range contacts {
					waitContact(ctx, t, p, contact, "Unavail")
				}
			}
			tag := regexp.MustCompile(`;tag=[^;>]*`)
			seen := 0
			call := func(devices ...string) []carriersim.Record {
				t.Helper()
				var up sync.WaitGroup
				for _, device := range devices {
					up.Go(func() {
						began := time.Now()
						out, err := p.Phone(device).Dial(ctx, "112")
						if err == nil {
							err = out.WaitAnswered(ctx)
						}
						took := time.Since(began)
						if err == nil {
							err = out.HearsOnly(ctx, carriersim.EmergencyTone)
						}
						t.Logf("%s: answered after %.1f s", device, took.Seconds())
						if err != nil || took > 5*time.Second {
							t.Errorf("%s: answered after %s: %v", device, took, err)
						}
						if out != nil {
							_ = out.Hangup(ctx)
						}
					})
				}
				up.Wait()
				var got []carriersim.Record
				for _, r := range waitRecords(t, p, answeredEmergencies(seen+len(devices))) {
					if r.Emergency() && r.Answered() {
						r.FromHeader = tag.ReplaceAllString(r.FromHeader, "")
						got = append(got, r)
					}
				}
				got, seen = got[seen:], seen+len(devices)
				return got
			}
			before := call("a1")[0]

			back := providerAway(ctx, t, p)
			checkEvery(ctx, t, p, 601, tc.out...)
			away()
			back()
			if tc.restarts {
				must(t, p.Carrier.Asterisk().Restart(ctx))
				time.Sleep(3 * time.Second)
				seen = 0
			}
			// Asterisk asks the lines again within seconds (line-check.patch), so in some
			// of the cases it has before these calls. Of two lines that are out it may ask
			// the second first, and the calls take that one then
			for _, after := range call("a1", "b1") {
				if len(tc.out) > 1 && after.Trunk != before.Trunk {
					after.Trunk, after.Endpoint, after.FromHeader = before.Trunk, before.Endpoint, before.FromHeader
				}
				if after.Trunk != before.Trunk || after.Endpoint != before.Endpoint || after.Number != before.Number || after.CallerNumber != before.CallerNumber ||
					after.FromHeader != before.FromHeader || after.PAI != before.PAI || after.PPI != before.PPI || after.Privacy != before.Privacy {
					t.Errorf("the provider saw\n%+v, before the check it saw\n%+v", after, before)
				}
			}
			p.AssertIdle(ctx)
		})
	}
}

// The provider of the last line is gone, or has a certificate for another name: an
// emergency call ends as before once the check had its few seconds, and no longer.
// The caller may hang up meanwhile.
func TestAnEmergencyCallOverAProviderThatIsGoneEndsAfterTheCheck(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		lines []string
		way   uncheckedWay
		hang  bool
	}{
		{"one line", []string{calls.TrunkAddress}, uncheckedWay{}, false},
		{"one line over TCP", []string{calls.TrunkAddress}, uncheckedWay{transport: astconf.TransportTCP}, false},
		{"one line over TLS", []string{calls.TrunkAddress}, uncheckedWay{transport: astconf.TransportTLS}, false},
		{"another name's certificate", []string{calls.TrunkAddress}, uncheckedWay{transport: astconf.TransportTLS, another: true}, false},
		{"the caller hangs up", []string{calls.TrunkAddress}, uncheckedWay{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := calls.Start(t, checksLines(uncheckedLines(tc.way, "", tc.lines...)))
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
			defer cancel()
			back := func() {}
			if !tc.way.another {
				waitContact(ctx, t, p, calls.TrunkAddress, "Avail")
				back = providerAway(ctx, t, p)
			}
			checkEvery(ctx, t, p, 600, calls.TrunkAddress)
			waitContact(ctx, t, p, calls.TrunkAddress, "Unavail")
			began := time.Now()
			out, err := p.Phone("a1").Dial(ctx, "112")
			must(t, err)
			if tc.hang {
				time.Sleep(time.Second)
				must(t, out.Hangup(ctx))
				back()
				time.Sleep(6 * time.Second)
			} else {
				err = out.WaitAnswered(ctx)
				took := time.Since(began)
				t.Logf("refused after %.1f s: %v", took.Seconds(), err)
				if err == nil || !strings.Contains(err.Error(), "INVITE failed") {
					t.Errorf("the call ended with %v, want a refusal", err)
				}
				if took < 3*time.Second || took > 7*time.Second {
					t.Errorf("the call was refused after %s, want 4 s", took)
				}
				back()
			}
			recs, err := p.Carrier.Records(ctx)
			must(t, err)
			for _, r := range recs {
				if r.Emergency() {
					t.Errorf("the call reached the provider: %+v", r)
				}
			}
			p.AssertIdle(ctx)
		})
	}
}

// The providers of all lines are gone, one or three: they are checked at the same
// time, so the caller waits as long for three as for one.
func TestAnEmergencyCallOverLinesThatAreAllGoneWaitsOnce(t *testing.T) {
	t.Parallel()
	const third = "third"
	for n, lines := range [][]string{{calls.TrunkAddress}, {calls.TrunkAddress, calls.TrunkRegistration},
		{calls.TrunkAddress, calls.TrunkRegistration, third}} {
		t.Run(fmt.Sprint(n+1), func(t *testing.T) {
			t.Parallel()
			setup := checksLines(uncheckedLines(uncheckedWay{}, "", lines...))
			routing := setup.Routing
			setup.Routing = func(p *calls.PBX) *engine.Routing {
				r := routing(p)
				if len(lines) == 3 {
					line := r.Trunks[calls.TrunkAddress]
					line.ID, line.Name, line.Numbers = third, third, nil
					r.Trunks[third] = line
				}
				return r
			}
			configure := setup.Configure
			setup.Configure = func(p *calls.PBX, cfg *astconf.Config) error {
				if len(lines) == 3 {
					line := cfg.Trunks[0]
					line.ID, line.Port = third, 5070
					cfg.Trunks = append(cfg.Trunks, line)
				}
				return configure(p, cfg)
			}
			p := calls.Start(t, setup)
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
			defer cancel()
			atNobody(ctx, t, p, false, lines...)
			began := time.Now()
			out, err := p.Phone("a1").Dial(ctx, "112")
			must(t, err)
			err = out.WaitAnswered(ctx)
			took := time.Since(began)
			t.Logf("%d lines: refused after %.1f s: %v", len(lines), took.Seconds(), err)
			if err == nil || took < 3*time.Second || took > 7*time.Second {
				t.Errorf("the call ended after %s with %v, want a refusal after 4 s", took, err)
			}
			rec, err := p.WaitEnded(ctx, "c1")
			must(t, err)
			if len(rec.Legs) != len(lines)+1 {
				t.Errorf("%d legs, want the caller's and one for each line: %+v", len(rec.Legs), rec.Legs)
			}
			p.AssertIdle(ctx)
		})
	}
}

// The first line is gone, and the second rings until its ring time is over. It
// rings on while the first is checked, and its answer in that time connects: it is
// not hung up and dialled again.
func TestAnEmergencyCallKeepsTheLineThatRingsWhileAnotherIsChecked(t *testing.T) {
	t.Parallel()
	const ring = astconf.MinEmergencyRingSeconds * time.Second
	for name, after := range map[string]time.Duration{"it answers during the check": ring + 2*time.Second, "it answers after it": ring + 8*time.Second} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			setup := checksLines(uncheckedLines(uncheckedWay{}, "", calls.TrunkRegistration, calls.TrunkAddress))
			setup.Carrier.RingEmergency, setup.Carrier.AnswerEmergencyAfter = carriersim.Address, after
			routing := setup.Routing
			setup.Routing = func(p *calls.PBX) *engine.Routing {
				r := routing(p)
				r.EmergencyRing = ring
				return r
			}
			p := calls.Start(t, setup)
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
			defer cancel()
			atNobody(ctx, t, p, false, calls.TrunkRegistration)
			began := time.Now()
			out, err := p.Phone("a1").Dial(ctx, "112")
			must(t, err)
			must(t, out.WaitAnswered(ctx))
			t.Logf("answered after %.1f s", time.Since(began).Seconds())
			if took := time.Since(began); took < after || took > after+5*time.Second {
				t.Errorf("answered after %s, want %s", took, after)
			}
			must(t, out.HearsOnly(ctx, carriersim.EmergencyTone))
			must(t, out.Hangup(ctx))
			if recs := waitRecords(t, p, answeredEmergencies(1)); len(recs) != 1 {
				t.Errorf("the provider got %d calls, want one: %+v", len(recs), recs)
			}
			p.AssertIdle(ctx)
		})
	}
}

// Six people call at once, and each call has six lines, of which only the last is
// back. The server asks Asterisk for much else meanwhile, over the same socket, and
// reloads its configuration: every call gets through.
func TestSixEmergencyCallsGetTheOneLineOfSixThatIsBack(t *testing.T) {
	t.Parallel()
	const callers = 6
	more := []string{"x0", "x1", "x2", "x3"}
	gone := append([]string{calls.TrunkRegistration}, more...)
	setup := uncheckedLines(uncheckedWay{}, "", append(slices.Clone(gone), calls.TrunkAddress)...)
	for i := range callers {
		setup.Extensions[0].Devices = append(setup.Extensions[0].Devices, calls.Device{ID: fmt.Sprintf("m%d", i)})
	}
	routing, configure := setup.Routing, setup.Configure
	setup.Routing = func(p *calls.PBX) *engine.Routing {
		r := routing(p)
		for _, id := range more {
			line := r.Trunks[calls.TrunkAddress]
			line.ID, line.Name, line.Numbers = id, id, nil
			r.Trunks[id] = line
		}
		return r
	}
	setup.Configure = func(p *calls.PBX, cfg *astconf.Config) error {
		for i, id := range more {
			line := cfg.Trunks[0]
			line.ID, line.Port = id, 5070+i
			cfg.Trunks = append(cfg.Trunks, line)
		}
		return configure(p, cfg)
	}
	var control pbx.Control
	setup.Engine = func(p *calls.PBX, cfg *engine.Config) {
		control = controlOf(p.Asterisk)
		cfg.LineAnswers = pbx.LineAnswers(control)
	}
	p := calls.Start(t, setup)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	atNobody(ctx, t, p, false, gone...)
	back := providerAway(ctx, t, p)
	checkEvery(ctx, t, p, 600, calls.TrunkAddress)
	waitContact(ctx, t, p, calls.TrunkAddress, "Unavail")
	back()

	busy, stop := context.WithCancel(ctx)
	var others, all sync.WaitGroup
	for i := range 20 {
		command := []string{"pjsip show contacts", "pjsip show registrations", "database show registrar/contact"}[i%3]
		if i == 0 {
			command = "module reload res_pjsip.so"
		}
		others.Go(func() {
			for busy.Err() == nil {
				if _, err := control.Command(busy, command); err != nil && busy.Err() == nil {
					t.Errorf("%s: %v", command, err)
				}
				time.Sleep(20 * time.Millisecond)
			}
		})
	}
	for i := range callers {
		all.Go(func() {
			began := time.Now()
			out, err := p.Phone(fmt.Sprintf("m%d", i)).Dial(ctx, "112")
			if err == nil {
				err = out.WaitAnswered(ctx)
			}
			t.Logf("caller %d after %.1f s: %v", i, time.Since(began).Seconds(), err)
			if err != nil {
				t.Errorf("caller %d did not get through: %v", i, err)
				return
			}
			if err := errors.Join(out.HearsOnly(ctx, carriersim.EmergencyTone), out.Hangup(ctx)); err != nil {
				t.Errorf("caller %d: %v", i, err)
			}
		})
	}
	all.Wait()
	stop()
	others.Wait()
	if recs := waitRecords(t, p, answeredEmergencies(callers)); len(recs) != callers {
		t.Errorf("the provider got %d calls, want %d: %+v", len(recs), callers, recs)
	}
	p.AssertIdle(ctx)
}

// A line that takes the caller's location gets it after the check too.
func TestAnUncheckedLineGetsTheCallersLocation(t *testing.T) {
	t.Parallel()
	var p *calls.PBX
	p, ctx, _, waitFor := locationProvider(t, "3", func(cfg *engine.Config) {
		if r, ok := cfg.Routing.(engine.StaticRouting); ok {
			delete(r.R.Trunks, calls.TrunkRegistration)
		}
		cfg.LineAnswers = func(ctx context.Context, endpoint string, _ bool) (bool, error) {
			return pbx.LineAnswers(controlOf(p.Asterisk))(ctx, endpoint, false)
		}
	})
	back := providerAway(ctx, t, p)
	checkEvery(ctx, t, p, 600, calls.TrunkAddress)
	waitContact(ctx, t, p, calls.TrunkAddress, "Unavail")
	back()
	out, err := p.Phone("a1").Dial(ctx, "112")
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	waitFor(1, "with INVITE", "with answers", "with ACK")
	must(t, out.Hangup(ctx))
}

// standStill has Asterisk stand still for 6 seconds and returns when it goes on.
func standStill(t *testing.T, ast *sandbox.Asterisk) <-chan time.Time {
	docker, goesOn := sandbox.Get(t).Docker, make(chan time.Time, 1)
	if err := docker.PauseContainer(context.Background(), ast.ID); err != nil {
		t.Error(err)
	}
	time.AfterFunc(6*time.Second, func() {
		if err := docker.UnpauseContainer(context.Background(), ast.ID); err != nil {
			t.Error(err)
		}
		goesOn <- time.Now()
	})
	return goesOn
}

// The provider is back as the check of its line begins, and Asterisk stands still for
// longer than that may take: nobody knows then that the line is there, so the call
// goes out over it once Asterisk goes on.
func TestAnEmergencyCallOutlastsAnAsteriskThatStandsStillDuringTheCheck(t *testing.T) {
	t.Parallel()
	setup := uncheckedLines(uncheckedWay{}, "", calls.TrunkAddress)
	var once sync.Once
	var goesOn <-chan time.Time
	var back func()
	setup.Engine = func(p *calls.PBX, cfg *engine.Config) {
		answers := pbx.LineAnswers(controlOf(p.Asterisk))
		cfg.LineAnswers = func(ctx context.Context, endpoint string, _ bool) (bool, error) {
			once.Do(func() {
				back()
				goesOn = standStill(t, p.Asterisk)
			})
			return answers(ctx, endpoint, false)
		}
	}
	p := calls.Start(t, setup)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	waitContact(ctx, t, p, calls.TrunkAddress, "Avail")
	back = providerAway(ctx, t, p)
	away := time.Now()
	checkEvery(ctx, t, p, 600, calls.TrunkAddress)
	waitContact(ctx, t, p, calls.TrunkAddress, "Unavail")
	time.Sleep(time.Until(away.Add(providerAwayFor)))
	began := time.Now()
	out, err := p.Phone("a1").Dial(ctx, "112")
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	took := time.Since(began)
	after := time.Since(<-goesOn)
	t.Logf("answered after %.1f s, %.1f s after Asterisk went on", took.Seconds(), after.Seconds())
	if took < 6*time.Second || after > 6*time.Second {
		t.Errorf("answered after %s, %s after Asterisk went on, want it soon after that", took, after)
	}
	must(t, out.HearsOnly(ctx, carriersim.EmergencyTone))
	must(t, out.Hangup(ctx))
	if recs := waitRecords(t, p, answeredEmergencies(1)); len(recs) != 1 {
		t.Errorf("the provider got %d calls, want one: %+v", len(recs), recs)
	}
	p.AssertIdle(ctx)
}

// answersFrom is a provider that answers OPTIONS from a moment on, but none that
// was sent before it.
type answersFrom struct {
	conn net.PacketConn
	back atomic.Bool
}

func (a *answersFrom) serve() {
	lost, buf := map[string]bool{}, make([]byte, 65535)
	for {
		n, from, err := a.conn.ReadFrom(buf)
		if err != nil {
			return
		}
		msg := string(buf[:n])
		if id := sipHeader(msg, "Call-ID"); !a.back.Load() || lost[id] {
			lost[id] = true
			continue
		}
		answer := "SIP/2.0 200 OK\r\n"
		for _, name := range []string{"Via", "From", "To", "Call-ID", "CSeq"} {
			value := sipHeader(msg, name)
			if name == "To" {
				value += ";tag=1"
			}
			answer += name + ": " + value + "\r\n"
		}
		_, _ = a.conn.WriteTo([]byte(answer+"Content-Length: 0\r\n\r\n"), from)
	}
}

// A line answers the second check, and the first, which got no answer, runs out
// after that: Asterisk has the line unavailable then until its next check, and one
// more puts that right.
func TestALineThatAnsweredItsCheckStaysAvailable(t *testing.T) {
	t.Parallel()
	p := calls.Start(t, uncheckedLines(uncheckedWay{}, "", calls.TrunkAddress))
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	conn, err := net.ListenPacket("udp4", net.JoinHostPort(p.Sandbox.IP, "0"))
	must(t, err)
	provider := &answersFrom{conn: conn}
	served := make(chan struct{})
	go func() { defer close(served); provider.serve() }()
	t.Cleanup(func() { _ = conn.Close(); <-served })
	_, err = p.Reconfigure(ctx, func(cfg *astconf.Config) {
		for i := range cfg.Trunks {
			if tr := &cfg.Trunks[i]; tr.ID == calls.TrunkAddress {
				tr.Host, tr.Port, tr.QualifySeconds = p.Sandbox.IP, conn.LocalAddr().(*net.UDPAddr).Port, 600
			}
		}
	})
	must(t, err)
	waitContact(ctx, t, p, calls.TrunkAddress, "Unavail")
	time.Sleep(4 * time.Second) // the checks of the reload are over
	time.AfterFunc(500*time.Millisecond, func() { provider.back.Store(true) })
	began := time.Now()
	check, over := context.WithTimeout(ctx, 12*time.Second)
	up, err := pbx.LineAnswers(controlOf(p.Asterisk))(check, engine.TrunkEndpointPrefix+calls.TrunkAddress, false)
	over()
	t.Logf("answered %v after %.1f s", up, time.Since(began).Seconds())
	if err != nil || !up {
		t.Fatalf("the line did not answer its checks: %v", err)
	}
	time.Sleep(6 * time.Second)
	contacts, err := p.Asterisk.CLI(ctx, "pjsip show contacts")
	must(t, err)
	if !regexp.MustCompile(calls.TrunkAddress + `/.*\bAvail\b`).MatchString(contacts) {
		t.Errorf("the line is not available after its checks:\n%s", contacts)
	}
}
