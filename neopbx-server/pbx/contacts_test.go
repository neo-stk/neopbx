package pbx

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
	"github.com/neodeskapp/neopbx/neopbx-server/metrics"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// commandControl answers each command from a table.
type commandControl struct {
	testControl
	answers map[string]string
}

func (c *commandControl) Command(ctx context.Context, command string) (string, error) {
	if _, err := c.testControl.Command(ctx, command); err != nil {
		return "", err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.answers[command], nil
}

func (c *commandControl) setAnswer(command, answer string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.answers == nil {
		c.answers = map[string]string{}
	}
	c.answers[command] = answer
}

const contactsOutput = `  Contact:  <Aor/ContactUri..............................> <Hash....> <Status> <RTT(ms)..>
==========================================================================================

  Contact:  trk-1/sip:sip.example.net:5060                 4a5b6c7d8e NonQual         nan
  Contact:  trk-2/sip:198.51.100.20:5060                   1a2b3c4d5e Avail         12.430
  Contact:  dev-7/sip:dev-7@192.0.2.30:5062;ob             9f8e7d6c5b Avail          3.101

Objects found: 3
`

// The firewall set keeps the contacts' addresses out (#1187): IPv4 and
// IPv6 hosts, with or without a user and parameters; a host name gives none.
func TestParseContactAddresses(t *testing.T) {
	text := contactsOutput + "  Contact:  dev-8/sips:dev-8@[2001:db8::8]:5061;transport=tls  1a1a1a1a1a Avail   4.0\n"
	if got := fmt.Sprint(ParseContactAddresses(text)); got != "map[dev-7:[192.0.2.30] dev-8:[2001:db8::8] trk-2:[198.51.100.20]]" {
		t.Fatalf("got %v", got)
	}
}

func TestParseContacts(t *testing.T) {
	got := ParseContacts(contactsOutput)
	if len(got) != 3 || got["trk-1"][0] != "NonQual" || got["trk-2"][0] != "Avail" {
		t.Fatalf("got %v", got)
	}
}

// A registered trunk that Asterisk does not qualify shows its
// reachability as unknown, not as unreachable (#428).
func TestATrunkWithoutQualifyIsNotUnreachable(t *testing.T) {
	link := newTestLink(clock.NewManual(testStart))
	link.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{}).SetOnline(false)
	link.AddPhone("trk-2", asterisk.Party{}, fake.Behaviour{}).SetOnline(false)
	c := &commandControl{answers: map[string]string{
		"pjsip show registrations": " trk-1/sip:sip.example.net   trk-1   Registered   (exp. 543s)\n",
		"pjsip show contacts":      contactsOutput,
	}}
	s := &Service{o: Options{Link: link, Control: c}}
	regs, err := s.TrunkRegistrations(context.Background(), []string{"trk-1", "trk-2"})
	if err != nil {
		t.Fatal(err)
	}
	if r := regs["trk-1"]; !r.Known || r.Reachable != nil || r.Status != "Registered" {
		t.Errorf("the trunk without qualify: %+v", r)
	}
	if r := regs["trk-2"]; r.Reachable == nil || *r.Reachable {
		t.Errorf("the qualified trunk that is offline: %+v", r)
	}
}

// While Asterisk does not list the contacts, a trunk it does not qualify is not
// unreachable either: the last list tells, and before the first nobody knows.
func TestATrunkIsNotUnreachableWhileAsteriskDoesNotAnswer(t *testing.T) {
	link := newTestLink(clock.NewManual(testStart))
	link.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{}).SetOnline(false)
	link.AddPhone("trk-2", asterisk.Party{}, fake.Behaviour{}).SetOnline(false)
	c := &commandControl{answers: map[string]string{listContacts: contactsOutput}}
	s := &Service{clock: clock.NewManual(testStart), o: Options{Link: link, Control: c}}
	reachable := func() (one, two *bool) {
		t.Helper()
		regs, err := s.TrunkRegistrations(t.Context(), []string{"trk-1", "trk-2"})
		if err != nil {
			t.Fatal(err)
		}
		return regs["trk-1"].Reachable, regs["trk-2"].Reachable
	}
	c.mute = true
	if one, two := reachable(); one != nil || two != nil {
		t.Errorf("before the first list: %v, %v", one, two)
	}
	c.mute = false
	s.readTrunkReach(t.Context())
	c.mute = true
	if one, two := reachable(); one != nil || two == nil || *two {
		t.Errorf("after it: %v, %v", one, two)
	}
}

// The live state the console gets over the events socket says nothing of
// the reachability of a trunk whose contacts Asterisk does not qualify, as
// the status route does (#510): its endpoint is offline after Asterisk
// starts, which is no outage. A qualified trunk keeps its endpoint's state.
func TestTheLiveStateOfATrunkWithoutQualifyIsNotUnreachable(t *testing.T) {
	rec := &liveRecorder{devices: map[string]bool{}, trunks: map[string]live.Registration{}}
	c := &commandControl{answers: map[string]string{
		"pjsip show registrations": " trk-1/sip:sip.example.net   trk-1   Registered   (exp. 543s)\n",
		"pjsip show contacts":      strings.Replace(contactsOutput, "Avail         12.430", "Unavail          nan", 1),
	}}
	s := NewControlOnly(c, rec)
	for _, r := range []string{"trk-1", "trk-2"} {
		s.liveEndpoint(asterisk.EndpointStateChange{Endpoint: asterisk.Endpoint{Tech: "PJSIP", Resource: r, State: asterisk.EndpointOffline}})
	}
	if err := s.PollSignIns(context.Background()); err != nil {
		t.Fatal(err)
	}
	if r, _ := rec.trunk("trk-1"); r.Reachable != nil || r.Status != "Registered" {
		t.Errorf("the trunk without qualify: %+v", r)
	}
	if r, _ := rec.trunk("trk-2"); r.Reachable == nil || *r.Reachable {
		t.Errorf("the qualified trunk that is offline: %+v", r)
	}
	// An endpoint event after the poll keeps it unmeasured
	s.liveEndpoint(asterisk.EndpointStateChange{Endpoint: asterisk.Endpoint{Tech: "PJSIP", Resource: "trk-1", State: asterisk.EndpointOnline}})
	if r, _ := rec.trunk("trk-1"); r.Reachable != nil {
		t.Errorf("the trunk without qualify after an endpoint event: %+v", r)
	}
}

// When watchRegistrations polled a new trunk while Asterisk had not yet
// sent its first REGISTER, TrunkRegistrations observing "Registered" must
// update the engine's cached state at once so outbound calls do not stay
// skipped until the next 15-second poll.
func TestTrunkRegistrationsUpdatesTheEngineCache(t *testing.T) {
	clk := clock.NewManual(testStart)
	link := newTestLink(clk)
	ctrl := &commandControl{answers: map[string]string{
		"pjsip show registrations": " trk-1/sip:sip.example.net   trk-1   Unregistered\n",
	}}
	dir := t.TempDir()
	src := NewSettingsSource(func(context.Context) (*config.Config, error) {
		cfg := defaultSettings(t)
		cfg.AsteriskConfigDir = dir
		return cfg, nil
	}, testPassword)
	src.Add(part{})
	plan, err := numbering.Get("DE")
	if err != nil {
		t.Fatal(err)
	}
	routing := &engine.Routing{
		Plan: plan,
		Trunks: map[string]engine.Trunk{
			"1": {
				ID: "1", Name: "Provider", Enabled: true, Inbound: true, Outbound: true,
				MainNumber: "+493023125000", Numbers: []string{"+493023125000"}, Domain: "sip.example.net",
				NetworkHeader: "pai", CallerIDFormat: numbering.FormatE164, DialFormat: numbering.FormatE164,
				InboundFormat: numbering.FormatE164, InboundSource: "request_uri",
			},
		},
		Outbound: []engine.OutboundRule{{ID: "r1", TrunkIDs: []string{"1"}}},
	}
	journal := engine.NewMemoryJournal()
	liveRec := &liveRecorder{devices: map[string]bool{}, trunks: map[string]live.Registration{}}
	mc := metrics.New(metrics.Settings{Asterisk: true})
	svc, err := New(Options{
		ConfigDir: dir, Source: src, Link: link, Control: ctrl,
		Routing: engine.StaticRouting{R: routing}, Journal: journal, Live: liveRec,
		Metrics: mc.Asterisk(), Clock: clk,
		Debounce: 500 * time.Millisecond, MaxDelay: 2 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, svc: svc, link: link, clk: clk, dir: dir, mc: mc}
	alice := link.AddPhone("dev-alice1", asterisk.Party{Name: "Alice", Number: "201"}, fake.Behaviour{})
	trunk := link.AddPhone("trk-1", asterisk.Party{Name: "Provider"}, fake.Behaviour{AnswerAfter: 50 * time.Millisecond})
	h.start()
	h.connect(time.Now())

	// The periodic poll sees the trunk before Asterisk's first REGISTER.
	clk.Advance(registrationPoll)
	h.eventually("the unregistered poll", func() bool { return svc.trunkDown("1") })

	// While cached as Unregistered, an outbound call skips the trunk.
	alice.Dial("03023125999")
	h.eventually("the skipped call to end", func() bool {
		all := journal.All()
		return len(all) == 1 && all[0].Ended()
	})
	if got := journal.All()[0].Outcome; got != engine.OutcomeTrunksFailed {
		t.Fatalf("call while unregistered ended with %s, want %s", got, engine.OutcomeTrunksFailed)
	}
	if got := trunk.Dials(); len(got) != 0 {
		t.Fatalf("the unregistered trunk was dialled: %+v", got)
	}

	// Asterisk finishes registering; a status check sees Registered before
	// the next 15-second poll tick.
	ctrl.setAnswer("pjsip show registrations", " trk-1/sip:sip.example.net   trk-1   Registered   (exp. 543s)\n")
	regs, err := svc.TrunkRegistrations(context.Background(), []string{"trk-1"})
	if err != nil {
		t.Fatal(err)
	}
	if regs["trk-1"].Status != "Registered" {
		t.Fatalf("status check saw %+v", regs["trk-1"])
	}
	if got, ok := liveRec.trunk("trk-1"); !ok || got.Status != "Registered" {
		t.Errorf("live listener saw %+v (ok=%v), want Registered", got, ok)
	}

	// Without advancing the poll ticker, the very next outbound call must
	// use the trunk instead of skipping it as not_registered.
	alice.Dial("03023125999")
	h.eventually("the trunk to be dialled", func() bool { return len(trunk.Dials()) == 1 })
	clk.Advance(100 * time.Millisecond)
	h.eventually("alice to talk to the trunk", func() bool { return alice.TalksTo(trunk) })
	alice.HangUp()
	h.eventually("the call to end", func() bool {
		all := journal.All()
		return len(all) == 2 && all[1].Ended()
	})
}

type queuedRegControl struct {
	testControl
	entered chan struct{}
	release chan struct{}
	calls   int
}

func (c *queuedRegControl) Command(ctx context.Context, command string) (string, error) {
	if command != "pjsip show registrations" {
		return "", nil
	}
	c.mu.Lock()
	c.calls++
	n := c.calls
	c.mu.Unlock()
	if n == 1 {
		close(c.entered)
		<-c.release
		return " trk-1/sip:sip.example.net   trk-1   Unregistered\n", nil
	}
	return " trk-1/sip:sip.example.net   trk-1   Registered   (exp. 543s)\n", nil
}

// A slower background poll that started while a trunk was unregistered
// cannot finish later and overwrite a fresher status check.
func TestSlowRegistrationPollCannotOverwriteStatusCheck(t *testing.T) {
	link := newTestLink(clock.NewManual(testStart))
	link.AddPhone("trk-1", asterisk.Party{}, fake.Behaviour{})
	ctrl := &queuedRegControl{entered: make(chan struct{}), release: make(chan struct{})}
	s := &Service{o: Options{Link: link, Control: ctrl}}

	pollDone := make(chan struct{})
	go func() {
		defer close(pollDone)
		_, _ = s.pollRegistrations(context.Background())
	}()
	<-ctrl.entered

	statusDone := make(chan map[string]Registration, 1)
	go func() {
		regs, err := s.TrunkRegistrations(context.Background(), []string{"trk-1"})
		if err != nil {
			t.Errorf("TrunkRegistrations: %v", err)
		}
		statusDone <- regs
	}()

	select {
	case <-statusDone:
		t.Fatal("TrunkRegistrations ran concurrently with an older registration poll")
	case <-time.After(20 * time.Millisecond):
	}
	close(ctrl.release)
	<-pollDone
	regs := <-statusDone
	if regs["trk-1"].Status != "Registered" {
		t.Fatalf("status check saw %+v, want Registered", regs["trk-1"])
	}
	if s.trunkDown("1") {
		t.Fatal("the slower poll overwrote the Registered state with Unregistered")
	}
}

// A line that is back after a restart of Asterisk takes calls out within
// seconds, not only at the next regular look, whoever found it out: the
// regular look, or the question after a sign-in the server sent.
func TestALineThatIsBackTakesCallsOutWithinSeconds(t *testing.T) {
	const line = " trk-1/sip:sip.example.net   trk-1   "
	for _, tc := range []struct {
		found string
		asked bool
	}{{"by the regular look", false}, {"by a question of its own", true}} {
		t.Run(tc.found, func(t *testing.T) {
			ctrl := &commandControl{answers: map[string]string{"pjsip show registrations": line + "Registered   (exp. 543s)\n"}}
			h := newHarness(t, func(o *Options) { o.Control = ctrl })
			h.start()
			h.connect(testStart)
			// until lets the time pass in small steps and says how long it took
			until := func(what string, down bool) time.Duration {
				from := h.clk.Now()
				h.eventually(what, func() bool {
					if h.svc.trunkDown("1") == down {
						return true
					}
					h.clk.Advance(100 * time.Millisecond)
					time.Sleep(3 * time.Millisecond)
					return h.svc.trunkDown("1") == down
				})
				return h.clk.Now().Sub(from)
			}
			ctrl.setAnswer("pjsip show registrations", line+"Unregistered\n")
			until("the line is out", true) // just now, by a regular look
			if tc.asked {
				ctrl.setAnswer("pjsip show registrations", line+"Registered   (exp. 543s)\n")
				until("the line is back", false)
				ctrl.setAnswer("pjsip show registrations", line+"Unregistered\n")
				if r, err := h.svc.RegistrationNow(t.Context(), "trk-1"); err != nil || r.Status != "Unregistered" {
					t.Fatalf("asked: %+v, %v", r, err)
				}
			}
			ctrl.setAnswer("pjsip show registrations", line+"Registered   (exp. 543s)\n")
			if took := until("the line is back", false); took > registrationRecheck+time.Second {
				t.Errorf("the line is back for calls after %s", took)
			}
		})
	}
}
