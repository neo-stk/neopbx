package lines

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/pbx"
)

// fakeAsterisk plays Asterisk for a connection test on a clock of its
// own: what the line's registration and its provider's contact look like
// before the sign-in is sent again, and dt after.
type fakeAsterisk struct {
	now                time.Time
	sent               time.Time
	sends, qualifies   int
	holds, releases    int
	before             pbx.RegistrationLine
	after              func(dt time.Duration) pbx.RegistrationLine
	contact            pbx.Contact
	contactAfter       func(dt time.Duration) pbx.Contact
	qualified          time.Time
	registerErr        error
	registrationsAsked int
}

func registered(next int) pbx.RegistrationLine {
	return pbx.RegistrationLine{Known: true, Status: "Registered", Next: next}
}

func (f *fakeAsterisk) probe(registers bool) Probe {
	return Probe{
		Engine: EngineConnected, Enabled: true, Registers: registers, Host: "sip.provider.example.com", Transport: "udp",
		Resolve: func(context.Context, string, string) error { return nil },
		Hold: func() func() {
			f.holds++
			return func() { f.releases++ }
		},
		Qualify: func(context.Context) error { f.qualifies++; f.qualified = f.now; return nil },
		Contact: func(context.Context) (pbx.Contact, error) {
			if f.contactAfter != nil && !f.qualified.IsZero() {
				return f.contactAfter(f.now.Sub(f.qualified)), nil
			}
			return f.contact, nil
		},
		Register: func(context.Context) error {
			if f.registerErr != nil {
				return f.registerErr
			}
			f.sends++
			f.sent = f.now
			return nil
		},
		Registration: func(context.Context) (pbx.RegistrationLine, error) {
			f.registrationsAsked++
			if f.sends == 0 {
				return f.before, nil
			}
			return f.after(f.now.Sub(f.sent)), nil
		},
		Now:   func() time.Time { return f.now },
		Sleep: func(_ context.Context, d time.Duration) error { f.now = f.now.Add(d); return nil },
	}
}

func newFake() *fakeAsterisk {
	return &fakeAsterisk{now: time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC), before: registered(3000),
		contact: pbx.Contact{Known: true, Status: "Avail", RTT: "12.031"}}
}

// reRegisters is a healthy provider's answer to a sign-in sent again:
// Asterisk keeps saying Registered until the provider took the
// unregister (drop), then Unregistered until it answers the new sign-in
// (answer), then Registered with a new expiry.
func reRegisters(before int, drop, answer time.Duration) func(time.Duration) pbx.RegistrationLine {
	return func(dt time.Duration) pbx.RegistrationLine {
		secs := int(dt / time.Second)
		switch {
		case dt < drop:
			return registered(before - secs)
		case dt < answer:
			// Asterisk scheduled the new sign-in for answer.
			return pbx.RegistrationLine{Known: true, Status: "Unregistered", Next: int((answer - dt) / time.Second)}
		}
		return registered(3590 - int((dt-answer)/time.Second))
	}
}

func TestConnectionTestSaysWhatFailedFirst(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name string
		p    func(f *fakeAsterisk) Probe
		want string
	}{
		{"engine off", func(f *fakeAsterisk) Probe { p := f.probe(true); p.Engine = EngineOff; return p }, TestEngineOff},
		{"engine lost", func(f *fakeAsterisk) Probe { p := f.probe(true); p.Engine = EngineLost; return p }, TestEngineLost},
		{"line off", func(f *fakeAsterisk) Probe { p := f.probe(true); p.Enabled = false; return p }, TestLineOff},
		{"address unknown", func(f *fakeAsterisk) Probe {
			p := f.probe(true)
			p.Resolve = func(context.Context, string, string) error { return errors.New("no such host") }
			return p
		}, TestAddressUnknown},
		{"an address given as an address is not looked up", func(f *fakeAsterisk) Probe {
			f.after = reRegisters(3000, time.Second, 3*time.Second)
			p := f.probe(true)
			p.Host = "192.0.2.10"
			p.Resolve = func(context.Context, string, string) error { return errors.New("looked up") }
			return p
		}, TestSignedIn},
		{"the phone engine goes away", func(f *fakeAsterisk) Probe {
			f.registerErr = pbx.ErrNotRunning
			return f.probe(true)
		}, TestEngineLost},
		{"wrong password", func(f *fakeAsterisk) Probe {
			f.after = func(dt time.Duration) pbx.RegistrationLine {
				if dt < 2*time.Second {
					return registered(3000)
				}
				// Asterisk retries a refused sign-in in 300 seconds.
				return pbx.RegistrationLine{Known: true, Status: "Rejected", Next: 300}
			}
			return f.probe(true)
		}, TestRejected},
		{"still refused after a refusal", func(f *fakeAsterisk) Probe {
			f.before = pbx.RegistrationLine{Known: true, Status: "Rejected", Next: 40}
			f.after = func(dt time.Duration) pbx.RegistrationLine {
				if dt < 3*time.Second {
					// Told to register again: in a few seconds.
					return pbx.RegistrationLine{Known: true, Status: "Rejected", Next: 3 - int(dt/time.Second)}
				}
				return pbx.RegistrationLine{Known: true, Status: "Rejected", Next: 300}
			}
			return f.probe(true)
		}, TestRejected},
		{"a silent provider", func(f *fakeAsterisk) Probe {
			f.after = func(dt time.Duration) pbx.RegistrationLine { return registered(3000 - int(dt/time.Second)) }
			f.contactAfter = func(dt time.Duration) pbx.Contact {
				if dt < 3*time.Second {
					return f.contact
				}
				return pbx.Contact{Known: true, Status: "Unavail"}
			}
			return f.probe(true)
		}, TestNoAnswer},
		{"a provider that answers its checks but not yet the sign-in", func(f *fakeAsterisk) Probe {
			f.after = func(dt time.Duration) pbx.RegistrationLine {
				return pbx.RegistrationLine{Known: true, Status: "Unregistered", Next: 0}
			}
			return f.probe(true)
		}, TestStillTrying},
		{"answers without sign-in", func(f *fakeAsterisk) Probe {
			f.contactAfter = func(dt time.Duration) pbx.Contact {
				if dt < time.Second {
					return f.contact
				}
				return pbx.Contact{Known: true, Status: "Avail", RTT: "11.412"}
			}
			return f.probe(false)
		}, TestAnswers},
		{"not reached without sign-in", func(f *fakeAsterisk) Probe {
			f.contactAfter = func(dt time.Duration) pbx.Contact {
				if dt < 3*time.Second {
					return f.contact
				}
				return pbx.Contact{Known: true, Status: "Unavail"}
			}
			return f.probe(false)
		}, TestNoAnswer},
		{"not checked", func(f *fakeAsterisk) Probe {
			f.contact = pbx.Contact{Known: true, Status: "NonQual"}
			return f.probe(false)
		}, TestNotChecked},
	}
	for _, c := range cases {
		f := newFake()
		got, err := Test(ctx, c.p(f))
		if err != nil || got.Result != c.want {
			t.Errorf("%s: %+v %v, want %s", c.name, got, err, c.want)
		}
		if f.holds != f.releases {
			t.Errorf("%s: %d holds, %d releases", c.name, f.holds, f.releases)
		}
	}
}

// A healthy line answers "signed in" however long Asterisk waits before it
// sends the new sign-in (1 to 11 seconds), and only for the answer to the
// new sign-in: not for the Registered Asterisk still says before the
// provider took the unregister, and also when no look falls into the
// moment the registration is down.
func TestConnectionTestWaitsForTheAnswerToTheNewSignIn(t *testing.T) {
	for _, c := range []struct {
		name         string
		drop, answer time.Duration
	}{
		{"answered at once", 100 * time.Millisecond, 1200 * time.Millisecond},
		{"answered after 9 seconds, past the old fixed wait of 8", 300 * time.Millisecond, 9 * time.Second},
		{"answered after 12 seconds", 300 * time.Millisecond, 12500 * time.Millisecond},
		{"the drop between two looks", 1100 * time.Millisecond, 1200 * time.Millisecond},
	} {
		f := newFake()
		f.after = reRegisters(3000, c.drop, c.answer)
		got, err := Test(context.Background(), f.probe(true))
		if err != nil || got.Result != TestSignedIn {
			t.Errorf("%s: %+v %v", c.name, got, err)
			continue
		}
		if waited := time.Duration(got.WaitedMS) * time.Millisecond; waited < c.answer || waited > c.answer+time.Second {
			t.Errorf("%s: answered after %s, the provider answered after %s", c.name, waited, c.answer)
		}
		if f.sends != 1 || f.holds != 1 || f.releases != 1 {
			t.Errorf("%s: %d sign-ins sent, %d holds, %d releases", c.name, f.sends, f.holds, f.releases)
		}
	}
}

func TestConnectionTestWaitsNoLongerThanItsLimit(t *testing.T) {
	f := newFake()
	f.after = func(time.Duration) pbx.RegistrationLine {
		return pbx.RegistrationLine{Known: true, Status: "Unregistered"}
	}
	p := f.probe(true)
	p.Limit = 5 * time.Second
	got, err := Test(context.Background(), p)
	if err != nil || got.Result != TestStillTrying || got.WaitedMS < 5000 || got.WaitedMS > 5500 {
		t.Errorf("got %+v, %v", got, err)
	}
}

// A test that ends without the provider's answer leaves the line's
// sign-in to the watch, which sends it again when Asterisk dropped it
// (#898); a test that got the answer leaves nothing behind.
func TestConnectionTestWithoutAnAnswerWatchesTheSignIn(t *testing.T) {
	for _, c := range []struct {
		name  string
		after func(time.Duration) pbx.RegistrationLine
		want  string
		watch int
	}{
		{"still trying", func(time.Duration) pbx.RegistrationLine {
			return pbx.RegistrationLine{Known: true, Status: "Unregistered", Next: -20}
		}, TestStillTrying, 1},
		{"signed in", reRegisters(3000, time.Second, 2*time.Second), TestSignedIn, 0},
	} {
		f := newFake()
		f.after = c.after
		p := f.probe(true)
		watches := 0
		p.Watch = func() {
			watches++
			if f.releases != 1 {
				t.Errorf("%s: the watch started while the test still held the line", c.name)
			}
		}
		got, err := Test(context.Background(), p)
		if err != nil || got.Result != c.want || watches != c.watch {
			t.Errorf("%s: %+v %v, %d watches", c.name, got, err, watches)
		}
	}
}

func TestConnectionTestSendsTheSignInOnlyForALineThatSignsIn(t *testing.T) {
	f := newFake()
	f.after = reRegisters(3000, time.Second, 2*time.Second)
	if _, err := Test(context.Background(), f.probe(true)); err != nil || f.sends != 1 || f.qualifies != 1 {
		t.Errorf("signs in: sent %d, qualified %d, %v", f.sends, f.qualifies, err)
	}
	f = newFake()
	if _, err := Test(context.Background(), f.probe(false)); err != nil || f.sends != 0 || f.qualifies != 1 {
		t.Errorf("does not sign in: sent %d, qualified %d, %v", f.sends, f.qualifies, err)
	}
}

// fakeResolver knows some names and some service records.
type fakeResolver struct {
	hosts map[string]bool
	srv   map[string]bool
	asked []string
}

func (r *fakeResolver) LookupHost(_ context.Context, host string) ([]string, error) {
	if r.hosts[host] {
		return []string{"192.0.2.10"}, nil
	}
	return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
}

func (r *fakeResolver) LookupSRV(_ context.Context, service, proto, name string) (string, []*net.SRV, error) {
	key := "_" + service + "._" + proto + "." + name
	r.asked = append(r.asked, key)
	if r.srv[key] {
		return key, []*net.SRV{{Target: "edge.provider.example.com.", Port: 5060}}, nil
	}
	return "", nil, &net.DNSError{Err: "no such host", Name: key, IsNotFound: true}
}

// A provider that publishes only SIP service records is found (#880).
func TestAnAddressWithOnlyServiceRecordsIsFound(t *testing.T) {
	ctx := context.Background()
	r := &fakeResolver{hosts: map[string]bool{"sip.provider.example.com": true},
		srv: map[string]bool{"_sip._udp.srv.provider.example.com": true, "_sips._tcp.tls.provider.example.com": true}}
	for _, c := range []struct {
		host, transport string
		found           bool
	}{
		{"sip.provider.example.com", "udp", true},
		{"srv.provider.example.com", "udp", true},
		{"srv.provider.example.com", "tcp", true},
		{"tls.provider.example.com", "tls", true},
		{"nothing.provider.example.com", "udp", false},
	} {
		if err := ResolveAddress(ctx, r, c.host, c.transport); (err == nil) != c.found {
			t.Errorf("%s over %s: %v", c.host, c.transport, err)
		}
	}
	r.asked = nil
	_ = ResolveAddress(ctx, r, "tls.provider.example.com", "tls")
	if len(r.asked) == 0 || r.asked[0] != "_sips._tcp.tls.provider.example.com" {
		t.Errorf("a TLS line asks %v first", r.asked)
	}
}

// One test of a line runs at a time, the line is tested again only after
// TestGap, and only TestsAtOnce tests run at once (#880).
func TestTheGateLetsOneTestOfALineRunAndLimitsTheRest(t *testing.T) {
	now := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	g := &TestGate{Now: func() time.Time { return now }}
	done, err := g.Start("1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := g.Start("1"); !errors.Is(err, ErrTestRunning) {
		t.Errorf("a second test of a running line: %v", err)
	}
	done()
	var soon TooSoon
	if _, err := g.Start("1"); !errors.As(err, &soon) || soon.RetryAfter != TestGap {
		t.Errorf("right after a test: %v", err)
	}
	now = now.Add(TestGap)
	if d, err := g.Start("1"); err != nil {
		t.Errorf("after the gap: %v", err)
	} else {
		d()
	}
	var dones []func()
	for _, id := range []string{"2", "3", "4", "5"} {
		d, err := g.Start(id)
		if err != nil {
			t.Fatalf("test %s: %v", id, err)
		}
		dones = append(dones, d)
	}
	if _, err := g.Start("6"); !errors.Is(err, ErrTestTooSoon) {
		t.Errorf("a fifth test at once: %v", err)
	}
	for _, d := range dones {
		d()
		d()
	}
	now = now.Add(TestGap)
	if _, err := g.Start("6"); err != nil {
		t.Errorf("after the others ended: %v", err)
	}
}
