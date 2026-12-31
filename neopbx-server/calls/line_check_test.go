//go:build calls

package calls_test

import (
	"context"
	"fmt"
	"net/netip"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

var reCheck = regexp.MustCompile(`\[([^\]\n]+)\][^\n]*Transmitting SIP request[^\n]* to ([^\n]+) --->\r?\nOPTIONS sip:([^\s;]+)[^\n]*\n(?:[^\n]+\n)*?Call-ID: (\S+)`)

// lineCheck is a check (OPTIONS) Asterisk sent: when, to which address and whom.
type lineCheck struct {
	at      time.Time
	to, who string
}

// checksSince reads the checks Asterisk sent after since from its log, a request it
// repeats once. The log has them once "pjsip set logger on" ran.
func checksSince(ctx context.Context, t *testing.T, p *calls.PBX, since time.Time) (out []lineCheck) {
	t.Helper()
	full, err := p.Asterisk.ReadFile(ctx, sandbox.LogDir+"/full.log")
	must(t, err)
	seen := map[string]bool{}
	for _, m := range reCheck.FindAllStringSubmatch(full, -1) {
		at, err := time.Parse(time.RFC3339Nano, m[1])
		must(t, err)
		if !seen[m[4]] && at.After(since) {
			out = append(out, lineCheck{at, m[2], m[3]})
		}
		seen[m[4]] = true
	}
	return out
}

// A line that gave no answer to its check is asked again every eight seconds (the
// three an answer may take, and five more), not only after its interval: each address
// of its provider once, however many it has. Soon after the provider is back the line
// is up, is asked at its interval again, and an emergency call without the server goes
// out over it. A phone that is away is asked no more often than before
// (line-check.patch, #3224).
func TestALineThatGaveNoAnswerIsAskedAgainSoon(t *testing.T) {
	t.Parallel()
	for name, addresses := range map[string]int{"one address": 1, "a name with two addresses": 2} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			setup := uncheckedLines(uncheckedWay{}, "", calls.TrunkAddress)
			setup.NoEngine = true
			host := fmt.Sprintf("line-check-%d.invalid", addresses)
			setup.Names = map[string]string{host: "4"}
			configure := setup.Configure
			setup.Configure = func(p *calls.PBX, cfg *astconf.Config) error {
				if addresses > 1 {
					// Nobody is at the other address
					other, err := p.Sandbox.NewIP(context.Background())
					if err != nil {
						return err
					}
					p.NameServer.Set(host, netip.MustParseAddr(other), netip.MustParseAddr(p.Carrier.IP()))
				}
				for i := range cfg.Trunks {
					if tr := &cfg.Trunks[i]; tr.ID == calls.TrunkAddress {
						tr.Host = host
					} else {
						tr.QualifySeconds = -1
					}
				}
				return configure(p, cfg)
			}
			p := calls.Start(t, setup)
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
			defer cancel()
			waitContact(ctx, t, p, calls.TrunkAddress, "Avail")
			_, err := p.Asterisk.CLI(ctx, "pjsip set logger on")
			must(t, err)
			must(t, p.Phone("a1").Close())
			_, err = p.Asterisk.CLI(ctx, "pjsip qualify dev-a1")
			must(t, err)

			began := time.Now()
			back := providerAway(ctx, t, p)
			checkEvery(ctx, t, p, 600, calls.TrunkAddress)
			byAddress, phone := map[string][]time.Time{}, 0
			for rounds := 0; rounds < 4; time.Sleep(time.Second) {
				must(t, ctx.Err())
				clear(byAddress)
				phone, rounds = 0, 0
				for _, c := range checksSince(ctx, t, p, began) {
					if strings.HasPrefix(c.who, "dev-a1") {
						phone++
					} else if strings.HasPrefix(c.who, host) {
						byAddress[c.to] = append(byAddress[c.to], c.at)
						rounds = max(rounds, len(byAddress[c.to]))
					}
				}
			}
			if len(byAddress) != addresses {
				t.Errorf("the line was asked at %d addresses, want %d: %v", len(byAddress), addresses, byAddress)
			}
			for to, at := range byAddress {
				// The first check may be followed by the one Asterisk makes at a random
				// moment within 10 seconds of the change
				for i := 1; i < len(at); i++ {
					if gap := at[i].Sub(at[i-1]); i > 1 && gap < 7*time.Second || gap > 12*time.Second {
						t.Errorf("%s was asked again after %s, want 8 s", to, gap)
					}
				}
			}
			if phone > 3 {
				t.Errorf("the phone that is away was asked %d times in %s", phone, time.Since(began))
			}

			back()
			began = time.Now()
			waitContact(ctx, t, p, calls.TrunkAddress, "Avail")
			if took := time.Since(began); took > 12*time.Second {
				t.Errorf("the line was up %s after its provider was back", took)
			}
			out, err := p.Phone("b1").Dial(ctx, "112")
			must(t, err)
			must(t, out.WaitAnswered(ctx))
			must(t, out.HearsOnly(ctx, carriersim.EmergencyTone))
			must(t, out.Hangup(ctx))
			waitRecords(t, p, answeredEmergencies(1))

			// The check that was due next, and then none for its interval
			up, after := time.Now(), map[string]int{}
			time.Sleep(20 * time.Second)
			for _, c := range checksSince(ctx, t, p, up) {
				if strings.HasPrefix(c.who, host) {
					if after[c.to]++; after[c.to] > 1 {
						t.Errorf("%s was asked again %s after the line was up", c.to, c.at.Sub(up))
					}
				}
			}
		})
	}
}

// A line that sends the caller's place has a second endpoint with the same address of
// record. While its provider is away it is asked once at a time: by Asterisk, or on an
// older image by the server, and never by both.
func TestALineWithAnEndpointForTheLocationIsAskedOnce(t *testing.T) {
	t.Parallel()
	s, _, _ := startNamedLines(t, "asked-once", func(setup *calls.Setup) {
		setup.Streams = true
		configure := setup.Configure
		setup.Configure = func(p *calls.PBX, cfg *astconf.Config) error {
			err := configure(p, cfg)
			for i := range cfg.Trunks {
				if tr := &cfg.Trunks[i]; tr.ID == calls.TrunkAddress {
					tr.Port, tr.Transport, tr.SendsLocation, tr.QualifySeconds = 5060, astconf.TransportTCP, true, 600
				}
			}
			return err
		}
	})
	s.start()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	build, err := s.svc.AsteriskBuild(ctx)
	must(t, err)
	waitContact(ctx, t, s.sys, calls.TrunkAddress, "Avail")
	endpoints, err := s.sys.Asterisk.CLI(ctx, "pjsip show endpoint "+astconf.TrunkEndpoint(calls.TrunkAddress)+astconf.LocationSuffix)
	must(t, err)
	if !regexp.MustCompile(`aors +: ` + astconf.TrunkEndpoint(calls.TrunkAddress) + `\s`).MatchString(endpoints) {
		t.Fatalf("the endpoint for the location does not share the line's address of record:\n%s", endpoints)
	}
	_, err = s.sys.Asterisk.CLI(ctx, "pjsip set logger on")
	must(t, err)
	// Asterisk's own first check comes at some time after its start, and only then
	// is the next one due after the line's 600 seconds
	first := regexp.MustCompile(`(?m)^\S+\s+600\s+[1-9]`)
	for {
		tasks, err := s.sys.Asterisk.CLI(ctx, "pjsip show scheduled_tasks")
		must(t, err)
		if first.MatchString(tasks) {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	began := time.Now()
	providerAway(ctx, t, s.sys)
	_, err = s.sys.Asterisk.CLI(ctx, "pjsip qualify "+astconf.TrunkEndpoint(calls.TrunkAddress))
	must(t, err)
	var at []time.Time
	for len(at) < 6 && time.Since(began) < 80*time.Second {
		time.Sleep(time.Second)
		at = nil
		for _, c := range checksSince(ctx, t, s.sys, began) {
			if strings.HasPrefix(c.to, "TCP:") {
				at = append(at, c.at)
			}
		}
	}
	for i := 1; i < len(at); i++ {
		// The server asks at its next look, a moment after the check failed
		if gap := at[i].Sub(at[i-1]); gap < 7*time.Second && (i > 1 || build.Level >= pbx.LevelLineChecks || gap < 2500*time.Millisecond) {
			t.Errorf("the line was asked again after %s", gap)
		}
	}
	if len(at) < 3 {
		t.Errorf("the line was asked %d times in %s, want at least 3", len(at), time.Since(began))
	}
	t.Logf("Asterisk of level %d: asked at %v", build.Level, at)
}
