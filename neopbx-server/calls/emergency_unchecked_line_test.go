//go:build calls

package calls_test

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

var uncheckedNames atomic.Int64

// uncheckedLast is how the last line of uncheckedLines reaches its provider: at
// its address over UDP, by name over transport, or only through the proxy at that
// address. The provider's certificate is for the name, or with another for its
// address only.
type uncheckedLast struct {
	transport      astconf.Transport
	another, proxy bool
}

// uncheckedLines is a server whose emergency calls take these lines in this
// order.
func uncheckedLines(last uncheckedLast, lines ...string) calls.Setup {
	setup := emergencyFormsSetup(false)
	if len(lines) > 1 {
		setup.Carrier.RefuseEmergency = map[string]carriersim.Trunk{
			calls.TrunkAddress: carriersim.Address, calls.TrunkRegistration: carriersim.Registration}[lines[0]]
	}
	// The tests that run at the same time share one name server
	name := fmt.Sprintf("unchecked-%d.invalid", uncheckedNames.Add(1))
	if last.transport != "" {
		setup.Streams, setup.Names = true, map[string]string{name: "4"}
		if !last.another {
			setup.StreamNames = []string{name}
		}
		// A phone over TLS, so Asterisk speaks it
		setup.Extensions[0].Devices = append(setup.Extensions[0].Devices, calls.Device{ID: "a9", SRTP: true, Offline: true})
	}
	routing := setup.Routing
	setup.Routing = func(p *calls.PBX) *engine.Routing {
		r := routing(p)
		for id := range r.Trunks {
			if len(lines) == 1 && id != lines[0] {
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
		for i := range cfg.Trunks {
			tr := &cfg.Trunks[i]
			if tr.ID != lines[len(lines)-1] {
				continue
			}
			if last.proxy {
				tr.Host, tr.OutboundProxy, tr.OutboundProxyPort = "192.0.2.10", p.Carrier.IP(), 5060
				tr.Match = []string{p.Carrier.IP()}
			}
			if last.transport != "" {
				tr.Host, tr.Port, tr.Transport = name, 5060, last.transport
			}
			if last.transport == astconf.TransportTLS {
				tr.Port = 5061
			}
		}
		return nil
	}
	return setup
}

// checkEvery sets how often Asterisk checks a line; it checks it at once then.
func checkEvery(ctx context.Context, t *testing.T, pbx *calls.PBX, line string, seconds int) {
	t.Helper()
	_, err := pbx.Reconfigure(ctx, func(cfg *astconf.Config) {
		for i := range cfg.Trunks {
			if tr := &cfg.Trunks[i]; tr.ID == line {
				tr.QualifySeconds = seconds
			}
		}
	})
	must(t, err)
}

// waitContact waits until Asterisk's last check of a line has this result.
func waitContact(ctx context.Context, t *testing.T, pbx *calls.PBX, line, status string) {
	t.Helper()
	of := regexp.MustCompile(`Contact:\s+` + engine.TrunkEndpointPrefix + line + `/\S+\s+\S+\s+(\w+)`)
	for end := time.Now().Add(40 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		contacts, err := pbx.Asterisk.CLI(ctx, "pjsip show contacts")
		must(t, err)
		if m := of.FindStringSubmatch(contacts); m != nil && m[1] == status {
			return
		} else if time.Now().After(end) {
			t.Fatalf("the check of line %s is not %s:\n%s", line, status, contacts)
		}
	}
}

// checksLines has the engine check a refused last line again, as the server does.
func checksLines(setup calls.Setup) calls.Setup {
	setup.Engine = func(p *calls.PBX, cfg *engine.Config) {
		cfg.LineAnswers = pbx.LineAnswers(cliControl{ast: p.Asterisk})
	}
	return setup
}

// providerAway pauses the simulator until back is called.
func providerAway(ctx context.Context, t *testing.T, p *calls.PBX) (back func()) {
	t.Helper()
	docker, id := p.Sandbox.Docker, p.Carrier.Asterisk().ID
	must(t, docker.PauseContainer(ctx, id))
	var once sync.Once
	back = func() { once.Do(func() { _ = docker.UnpauseContainer(context.Background(), id) }) }
	t.Cleanup(back)
	return back
}

// The provider was away for a moment as Asterisk checked the last line of the
// emergency route, and is back: Asterisk refuses to dial the line until the next
// check. The line is checked again at once and the emergency call goes out over it
// as it did before, with everything the provider sees (#3224). Two people who call
// at the same moment both get through.
func TestAnEmergencyCallTakesALineWhoseCheckGotNoAnswer(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		lines []string
		last  uncheckedLast
		// restarts has the provider's server start anew, so the line's connection
		// is dead
		restarts bool
	}{
		// It signs in, and its provider asks each call for the password
		{"one line", []string{calls.TrunkRegistration}, uncheckedLast{}, false},
		{"one line by name over TCP", []string{calls.TrunkAddress}, uncheckedLast{transport: astconf.TransportTCP}, false},
		{"one line by name over TLS", []string{calls.TrunkAddress}, uncheckedLast{transport: astconf.TransportTLS}, false},
		{"over TLS to a server that started anew", []string{calls.TrunkAddress}, uncheckedLast{transport: astconf.TransportTLS}, true},
		{"one line behind a proxy", []string{calls.TrunkAddress}, uncheckedLast{proxy: true}, false},
		{"the last of two lines", []string{calls.TrunkRegistration, calls.TrunkAddress}, uncheckedLast{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := calls.Start(t, checksLines(uncheckedLines(tc.last, tc.lines...)))
			p.WaitRegistered()
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
			defer cancel()
			last := tc.lines[len(tc.lines)-1]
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
			checkEvery(ctx, t, p, last, 600)
			waitContact(ctx, t, p, last, "Unavail")
			back()
			if tc.restarts {
				must(t, p.Carrier.Asterisk().Restart(ctx))
				time.Sleep(3 * time.Second)
				seen = 0
			}
			waitContact(ctx, t, p, last, "Unavail") // still: the next check is far away

			for _, after := range call("a1", "b1") {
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
		last  uncheckedLast
		hang  bool
	}{
		{"one line", []string{calls.TrunkAddress}, uncheckedLast{}, false},
		{"one line over TCP", []string{calls.TrunkAddress}, uncheckedLast{transport: astconf.TransportTCP}, false},
		{"one line over TLS", []string{calls.TrunkAddress}, uncheckedLast{transport: astconf.TransportTLS}, false},
		{"another name's certificate", []string{calls.TrunkAddress}, uncheckedLast{transport: astconf.TransportTLS, another: true}, false},
		{"the caller hangs up", []string{calls.TrunkAddress}, uncheckedLast{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := calls.Start(t, checksLines(uncheckedLines(tc.last, tc.lines...)))
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			back := func() {}
			if !tc.last.another {
				waitContact(ctx, t, p, calls.TrunkAddress, "Avail")
				back = providerAway(ctx, t, p)
				checkEvery(ctx, t, p, calls.TrunkAddress, 600)
			}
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
