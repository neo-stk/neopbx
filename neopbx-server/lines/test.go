package lines

import (
	"context"
	"errors"
	"net"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
)

// The results of a connection test. Each names the first thing that
// failed, or how far the test could look when nothing did.
const (
	// TestSignedIn: the provider took the sign-in.
	TestSignedIn = "signed_in"
	// TestAnswers: the line does not sign in, and the provider answers.
	TestAnswers = "answers"
	// TestNotChecked: the line does not sign in and the phone engine does
	// not check whether the provider answers; only a call shows more.
	TestNotChecked = "not_checked"
	// TestEngineOff and TestEngineLost: the phone engine is off or not
	// connected, so nothing could be tried.
	TestEngineOff  = "engine_off"
	TestEngineLost = "engine_lost"
	// TestLineOff: the line is turned off.
	TestLineOff = "line_off"
	// TestAddressUnknown: the provider's address does not resolve, by
	// name or by its SIP service records.
	TestAddressUnknown = "address_unknown"
	// TestRejected: the provider refused the sign-in (user name or
	// password).
	TestRejected = "rejected"
	// TestNoAnswer: the provider did not answer the sign-in or is not
	// reached (address, port, transport or a firewall).
	TestNoAnswer = "no_answer"
	// TestStillTrying: the provider answers Asterisk's checks but has not
	// answered the new sign-in within the test's time; the server watches
	// the sign-in and sends it again for a few minutes (Probe.Watch), and
	// the line's state says when the answer comes.
	TestStillTrying = "still_trying"
)

// Probe is what a connection test needs from the running server.
type Probe struct {
	Engine  Engine
	Enabled bool
	// Registers is whether the line signs in at the provider.
	Registers bool
	// Host is the provider's address the line uses, Transport its
	// transport (udp, tcp, tls).
	Host      string
	Transport string
	// Resolve looks an address up (ResolveAddress); nil skips the look.
	Resolve func(ctx context.Context, host, transport string) error
	// Hold marks the line as under test until the function it returns
	// is called (pbx.Service.HoldTrunk); nil holds nothing.
	Hold func() func()
	// Qualify has Asterisk send the provider an OPTIONS request now;
	// Contact reads what Asterisk knows of the provider now.
	Qualify func(ctx context.Context) error
	Contact func(ctx context.Context) (pbx.Contact, error)
	// Register has Asterisk send the line's sign-in again now;
	// Registration reads the line's registration now.
	Register     func(ctx context.Context) error
	Registration func(ctx context.Context) (pbx.RegistrationLine, error)
	// Watch follows the line's registration in the background after a
	// test that ended without the provider's answer, and sends the
	// sign-in again when Asterisk dropped it
	// (pbx.Service.WatchRegistration); nil watches nothing.
	Watch func()
	// Limit is how long the test waits for the provider's answer to the
	// sign-in; zero is TestLimit. QualifyWait is how long it waits for
	// the answer to the OPTIONS request; zero is TestQualifyWait. Every
	// is the step between two looks; zero is 250 ms.
	Limit, QualifyWait, Every time.Duration
	// Now and Sleep stand in for the clock in tests; nil takes the real
	// one.
	Now   func() time.Time
	Sleep func(ctx context.Context, d time.Duration) error
}

// TestLimit is how long a test waits for the provider's answer to the
// sign-in. Asterisk sends the sign-in again 1 to 11 seconds after it was
// told to (res_pjsip_outbound_registration, max_random_initial_delay), and
// a provider asks for the password once more before it answers.
const TestLimit = 30 * time.Second

// TestQualifyWait is how long a test waits for the provider's answer to
// an OPTIONS request: Asterisk calls a provider that has not answered
// within 3 seconds unavailable (qualify_timeout).
const TestQualifyWait = 4 * time.Second

// MaxTestTime is the longest a test can take, for the request's deadline.
const MaxTestTime = TestLimit + TestQualifyWait + 10*time.Second

// Result is what a connection test found.
type Result struct {
	Result string `json:"result"`
	// Registration is Asterisk's word for the sign-in at the end ("" for a
	// line that does not sign in); Reachable whether the provider answers
	// (nil when not checked).
	Registration string `json:"registration"`
	Reachable    *bool  `json:"reachable"`
	// WaitedMS is how long the test waited for the provider.
	WaitedMS int64 `json:"waited_ms"`
}

// Test tries a line's connection and says what failed first. Nothing in
// it drops a working registration on its own: the sign-in Asterisk sends
// again unregisters first (Asterisk 24 has no other way to send it now),
// so the test holds the line meanwhile (Probe.Hold), and the engine keeps
// using it, and the hold keeps the moment out of the line's state, its
// since and its history. It waits for Asterisk's answer to the new
// sign-in, not for a fixed time (fresh), and says so honestly when the
// answer has not come.
func Test(ctx context.Context, p Probe) (Result, error) {
	switch {
	case p.Engine == EngineOff:
		return Result{Result: TestEngineOff}, nil
	case p.Engine == EngineLost:
		return Result{Result: TestEngineLost}, nil
	case !p.Enabled:
		return Result{Result: TestLineOff}, nil
	}
	if p.Resolve != nil && p.Host != "" && net.ParseIP(p.Host) == nil {
		rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := p.Resolve(rctx, p.Host, p.Transport)
		cancel()
		if err != nil {
			return Result{Result: TestAddressUnknown}, nil
		}
	}
	res, err := held(ctx, p)
	// Without the provider's answer the new sign-in may be lost: the
	// unregister Asterisk sent first can still wait for a slow provider,
	// and then Asterisk drops the sign-in and schedules none (#898). The
	// watch starts once the hold is over, so what it sees counts.
	switch res.Result {
	case TestStillTrying, TestNoAnswer, TestRejected:
		if err == nil && p.Registers && p.Watch != nil {
			p.Watch()
		}
	}
	return res, err
}

// held is the part of a test that holds the line (Probe.Hold).
func held(ctx context.Context, p Probe) (Result, error) {
	c := newClock(p)
	if p.Hold != nil {
		defer p.Hold()()
	}
	before, err := p.Contact(ctx)
	if err != nil {
		return engineErr(err)
	}
	start := c.now()
	if err := p.Qualify(ctx); err != nil && !errors.Is(err, pbx.ErrNoRegistration) {
		return engineErr(err)
	}
	if !p.Registers {
		return testAddress(ctx, p, c, before, start)
	}
	return testSignIn(ctx, p, c, start)
}

// engineErr turns a failure to reach Asterisk into the test's answer.
func engineErr(err error) (Result, error) {
	if errors.Is(err, pbx.ErrNotRunning) || errors.Is(err, pbx.ErrOff) {
		return Result{Result: TestEngineLost}, nil
	}
	return Result{}, err
}

// testAddress waits for the provider's answer to the OPTIONS request of a
// line that does not sign in: a new round trip, or a change of the
// contact's state, is the answer; the state at the end is the answer
// otherwise.
func testAddress(ctx context.Context, p Probe, c clock, before pbx.Contact, start time.Time) (Result, error) {
	var now pbx.Contact
	for {
		if err := c.sleep(ctx); err != nil {
			return Result{}, err
		}
		var err error
		if now, err = p.Contact(ctx); err != nil {
			return engineErr(err)
		}
		fresh := now.Status != before.Status || (now.Status == "Avail" && now.RTT != before.RTT)
		if (fresh && (now.Status == "Avail" || now.Status == "Unavail")) || c.since(start) >= c.qualifyWait {
			break
		}
	}
	res := Result{Reachable: reachable(now), WaitedMS: c.since(start).Milliseconds()}
	switch now.Status {
	case "Avail":
		res.Result = TestAnswers
	case "Unavail":
		res.Result = TestNoAnswer
	default:
		res.Result = TestNotChecked
	}
	return res, nil
}

// testSignIn has Asterisk send the line's sign-in again and waits for the
// provider's answer to it.
func testSignIn(ctx context.Context, p Probe, c clock, start time.Time) (Result, error) {
	first, err := p.Registration(ctx)
	if err != nil {
		return engineErr(err)
	}
	sent := c.now()
	if err := p.Register(ctx); err != nil && !errors.Is(err, pbx.ErrNoRegistration) {
		// ErrNoRegistration: Asterisk has no sign-in for the line yet (its
		// configuration has not reached Asterisk); the looks say the rest.
		return engineErr(err)
	}
	// The same rule the sign-in guard uses (pbx.SignInAnswer)
	f := pbx.NewSignInAnswer(sent, first)
	var reg pbx.RegistrationLine
	for {
		if err := c.sleep(ctx); err != nil {
			return Result{}, err
		}
		if reg, err = p.Registration(ctx); err != nil {
			return engineErr(err)
		}
		if f.Look(c.now(), reg) {
			break
		}
		if c.since(start) >= c.limit {
			break
		}
	}
	res := Result{Registration: reg.Status, WaitedMS: c.since(start).Milliseconds()}
	contact, err := p.Contact(ctx)
	if err != nil {
		return engineErr(err)
	}
	res.Reachable = reachable(contact)
	switch {
	case f.Answered() && reg.Status == "Registered":
		res.Result = TestSignedIn
	case contact.Status == "Unavail":
		// Asterisk also says Rejected when the provider never answered.
		res.Result = TestNoAnswer
	case f.Answered():
		res.Result = TestRejected
	default:
		res.Result = TestStillTrying
	}
	return res, nil
}

// reachable is whether the provider answers Asterisk's checks, nil when
// they do not tell.
func reachable(c pbx.Contact) *bool {
	switch c.Status {
	case "Avail":
		v := true
		return &v
	case "Unavail":
		v := false
		return &v
	}
	return nil
}

// clock is the test's clock with its waits.
type clock struct {
	now                       func() time.Time
	sleepFn                   func(ctx context.Context, d time.Duration) error
	every, limit, qualifyWait time.Duration
}

func newClock(p Probe) clock {
	c := clock{now: p.Now, sleepFn: p.Sleep, every: p.Every, limit: p.Limit, qualifyWait: p.QualifyWait}
	if c.now == nil {
		c.now = time.Now
	}
	if c.sleepFn == nil {
		c.sleepFn = func(ctx context.Context, d time.Duration) error {
			t := time.NewTimer(d)
			defer t.Stop()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-t.C:
				return nil
			}
		}
	}
	if c.every <= 0 {
		c.every = 250 * time.Millisecond
	}
	if c.limit <= 0 {
		c.limit = TestLimit
	}
	if c.qualifyWait <= 0 {
		c.qualifyWait = TestQualifyWait
	}
	return c
}

func (c clock) sleep(ctx context.Context) error     { return c.sleepFn(ctx, c.every) }
func (c clock) since(start time.Time) time.Duration { return c.now().Sub(start) }

// Resolver is what ResolveAddress looks addresses up with;
// *net.Resolver is one.
type Resolver interface {
	LookupHost(ctx context.Context, host string) ([]string, error)
	LookupSRV(ctx context.Context, service, proto, name string) (string, []*net.SRV, error)
}

// ResolveAddress says whether a provider's address can be reached by name:
// its A or AAAA records, or the SIP service records Asterisk follows for a
// name without a port (_sip._udp, _sip._tcp, _sips._tcp; the transport's
// first). A provider that publishes only service records is found.
func ResolveAddress(ctx context.Context, r Resolver, host, transport string) error {
	_, hostErr := r.LookupHost(ctx, host)
	if hostErr == nil {
		return nil
	}
	services := [][2]string{{"sip", "udp"}, {"sip", "tcp"}, {"sips", "tcp"}}
	switch transport {
	case "tcp":
		services[0], services[1] = services[1], services[0]
	case "tls":
		services = [][2]string{{"sips", "tcp"}, {"sip", "tcp"}, {"sip", "udp"}}
	}
	for _, s := range services {
		if _, srv, err := r.LookupSRV(ctx, s[0], s[1], host); err == nil && len(srv) > 0 {
			return nil
		}
	}
	return hostErr
}

// ServiceProbe fills in the phone engine's side of a probe from the
// running service, for the line whose endpoint is resource (trk-<id>):
// the hold, the OPTIONS request, the sign-in and the looks at both. The
// connection test route and the test against a real Asterisk use it.
func ServiceProbe(p Probe, svc *pbx.Service, resource string) Probe {
	p.Hold = func() func() { return svc.HoldTrunk(resource) }
	p.Qualify = func(ctx context.Context) error { return svc.Qualify(ctx, resource) }
	p.Contact = func(ctx context.Context) (pbx.Contact, error) { return svc.ContactNow(ctx, resource) }
	p.Register = func(ctx context.Context) error { return svc.RefreshRegistration(ctx, resource) }
	p.Registration = func(ctx context.Context) (pbx.RegistrationLine, error) { return svc.RegistrationNow(ctx, resource) }
	p.Watch = func() { svc.WatchRegistration(resource) }
	return p
}
