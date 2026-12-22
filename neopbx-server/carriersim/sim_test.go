//go:build calls

package carriersim_test

import (
	"context"
	"net"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// These tests check the simulator itself, with phones registered directly
// at it. Phones of the farm stand in for NeoPBX where a test needs the
// other end of a trunk.

func TestMain(m *testing.M) { os.Exit(sandbox.Main(m)) }

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func farm(t *testing.T) *phonefarm.Farm {
	return phonefarm.New(t, phonefarm.WithIP(sandbox.Get(t).IP))
}

func phones(users ...string) carriersim.Options {
	var o carriersim.Options
	for _, u := range users {
		o.Phones = append(o.Phones, carriersim.Phone{User: u})
	}
	return o
}

// lastEnded waits for the record of an ended call to a number.
func lastEnded(t *testing.T, ctx context.Context, sim *carriersim.Sim, number string) carriersim.Record {
	t.Helper()
	rec, err := sim.WaitRecord(ctx, func(r carriersim.Record) bool { return r.Number == number && r.Ended() })
	must(t, err)
	return rec
}

func TestToneNumberAnswersWithItsTone(t *testing.T) {
	t.Parallel()
	sim := carriersim.Start(t, phones("out1"))
	f := farm(t)
	ctx := f.Context()
	p, err := sim.RegisterPhone(ctx, f, "out1")
	must(t, err)
	tone := phonefarm.Tones[2]
	call, err := p.Dial(ctx, carriersim.ToneNumber(tone))
	must(t, err)
	must(t, call.WaitAnswered(ctx))
	must(t, call.HearsOnly(ctx, tone))
	must(t, call.Hangup(ctx))
	rec := lastEnded(t, ctx, sim, carriersim.ToneNumber(tone))
	if rec.Source != "phone" || !rec.Answered() || rec.CallerNumber != carriersim.PhoneNumber(1) {
		t.Errorf("record %+v", rec)
	}
}

func TestNumbersInNationalAndInternationalFormat(t *testing.T) {
	t.Parallel()
	sim := carriersim.Start(t, phones("out1"))
	f := farm(t)
	ctx := f.Context()
	p, err := sim.RegisterPhone(ctx, f, "out1")
	must(t, err)
	tone := phonefarm.Tones[3]
	e164 := carriersim.ToneNumber(tone)
	for _, n := range []string{carriersim.National(e164), "00" + carriersim.WithoutPlus(e164), carriersim.WithoutPlus(e164)} {
		call, err := p.Dial(ctx, n)
		must(t, err)
		must(t, call.WaitAnswered(ctx))
		must(t, call.HearsOnly(ctx, tone))
		must(t, call.Hangup(ctx))
		// The record keeps the number as it was dialled.
		lastEnded(t, ctx, sim, n)
	}
}

func TestRingingBusyAndFailingNumbers(t *testing.T) {
	t.Parallel()
	sim := carriersim.Start(t, phones("out1"))
	f := farm(t)
	ctx := f.Context()
	p, err := sim.RegisterPhone(ctx, f, "out1")
	must(t, err)

	ringing, err := p.Dial(ctx, carriersim.RingingNumber(1))
	must(t, err)
	must(t, ringing.WaitRinging(ctx))
	must(t, ringing.Hangup(ctx))
	must(t, ringing.WaitEnded(ctx))
	if rec := lastEnded(t, ctx, sim, carriersim.RingingNumber(1)); rec.Answered() {
		t.Errorf("the ringing number answered: %+v", rec)
	}

	for number, want := range map[string]int{
		carriersim.BusyNumber(1):      486,
		carriersim.FailingNumber(404): 404,
		carriersim.FailingNumber(480): 480,
		carriersim.FailingNumber(503): 503,
		carriersim.FailingNumber(603): 603,
		"+493023125998":               404, // no such number
	} {
		call, err := p.Dial(ctx, number)
		must(t, err)
		code, err := call.WaitFailed(ctx)
		must(t, err)
		if code != want {
			t.Errorf("%s answered %d, want %d", number, code, want)
		}
	}
}

func TestEmergencySinkAnswersWithItsToneAndRecordsTheCaller(t *testing.T) {
	t.Parallel()
	sim := carriersim.Start(t, phones("out1"))
	f := farm(t)
	ctx := f.Context()
	p, err := sim.RegisterPhone(ctx, f, "out1")
	must(t, err)
	for _, n := range []string{"110", "112"} {
		call, err := p.Dial(ctx, n)
		must(t, err)
		must(t, call.WaitAnswered(ctx))
		must(t, call.HearsOnly(ctx, carriersim.EmergencyTone))
		must(t, call.Hangup(ctx))
		rec := lastEnded(t, ctx, sim, n)
		if !rec.Emergency() || !rec.Answered() || rec.CallerNumber != carriersim.PhoneNumber(1) {
			t.Errorf("record %+v", rec)
		}
	}
}

func TestEmergencySinkRingsTheOperator(t *testing.T) {
	t.Parallel()
	opts := phones("out1", "operator")
	opts.EmergencyOperator = "operator"
	sim := carriersim.Start(t, opts)
	f := farm(t)
	ctx := f.Context()
	caller, err := sim.RegisterPhone(ctx, f, "out1")
	must(t, err)
	operator, err := sim.RegisterPhone(ctx, f, "operator")
	must(t, err)
	out, err := caller.Dial(ctx, "112")
	must(t, err)
	in, err := operator.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.HearsOnly(ctx, operator.Tone()))
	must(t, in.HearsOnly(ctx, caller.Tone()))
	must(t, out.Hangup(ctx))
	must(t, in.WaitEnded(ctx))
}

func TestPhonesAtTheSimulatorCallEachOther(t *testing.T) {
	t.Parallel()
	sim := carriersim.Start(t, phones("out1", "out2"))
	f := farm(t)
	ctx := f.Context()
	a, err := sim.RegisterPhone(ctx, f, "out1")
	must(t, err)
	b, err := sim.RegisterPhone(ctx, f, "out2")
	must(t, err)
	out, err := a.Dial(ctx, carriersim.PhoneNumber(2))
	must(t, err)
	in, err := b.WaitCall(ctx)
	must(t, err)
	if got := in.Remote().User; got != carriersim.PhoneNumber(1) {
		t.Errorf("out2 sees %q", got)
	}
	must(t, in.Answer(ctx))
	must(t, out.HearsOnly(ctx, b.Tone()))
	must(t, in.HearsOnly(ctx, a.Tone()))
	must(t, in.Hangup(ctx))
	must(t, out.WaitEnded(ctx))
}

// A phone that registers as the registration trunk's user stands in for
// NeoPBX: the simulator's calls to NeoPBX's numbers reach it.
func TestRegistrationTrunkDeliversCallsWithCallerIDFormats(t *testing.T) {
	t.Parallel()
	sim := carriersim.Start(t, carriersim.Options{})
	f := farm(t)
	ctx := f.Context()
	pbx := f.Phone(carriersim.RegistrationUser, phonefarm.Password(sim.RegistrationPassword()),
		phonefarm.Configure(func(c *phonefarm.Config) { c.Registrar = sim.Addr() }))
	must(t, pbx.Register(ctx))
	must(t, sim.WaitRegistered(ctx, carriersim.RegistrationUser))

	caller := carriersim.PhoneNumber(42)
	cases := []struct {
		name string
		req  carriersim.CallRequest
		// what NeoPBX sees: the user in From, and P-Asserted-Identity
		from, pai string
		privacy   bool
	}{
		{name: "E.164 with plus", req: carriersim.CallRequest{From: caller}, from: caller},
		{name: "E.164 without plus", req: carriersim.CallRequest{From: carriersim.WithoutPlus(caller)}, from: carriersim.WithoutPlus(caller)},
		{name: "national", req: carriersim.CallRequest{From: carriersim.National(caller)}, from: carriersim.National(caller)},
		{name: "P-Asserted-Identity", req: carriersim.CallRequest{From: caller, PAI: true}, from: caller, pai: caller},
		{name: "anonymous", req: carriersim.CallRequest{From: caller, Anonymous: true}, from: "anonymous"},
		{name: "anonymous with P-Asserted-Identity", req: carriersim.CallRequest{From: caller, Anonymous: true, PAI: true}, from: "anonymous", pai: caller, privacy: true},
	}
	for i, tc := range cases {
		req := tc.req
		req.Trunk = carriersim.Registration
		req.To = carriersim.RegistrationDID(i)
		req.Name = "Outside Caller"
		req.Tone = carriersim.EmergencyTone
		key, err := sim.Call(ctx, req)
		must(t, err)
		in, err := pbx.WaitCall(ctx)
		must(t, err)
		if got := in.Remote().User; got != tc.from {
			t.Errorf("%s: From user %q, want %q", tc.name, got, tc.from)
		}
		pai := in.Header("P-Asserted-Identity")
		if tc.pai == "" && pai != "" || tc.pai != "" && !strings.Contains(pai, tc.pai) {
			t.Errorf("%s: P-Asserted-Identity %q, want %q", tc.name, pai, tc.pai)
		}
		if got := strings.Contains(in.Header("Privacy"), "id"); got != tc.privacy {
			t.Errorf("%s: Privacy %q", tc.name, in.Header("Privacy"))
		}
		if !strings.Contains(in.Header("To"), req.To) {
			t.Errorf("%s: To %q, want %s", tc.name, in.Header("To"), req.To)
		}
		must(t, in.Answer(ctx))
		must(t, in.HearsOnly(ctx, carriersim.EmergencyTone))
		must(t, in.Hangup(ctx))
		rec, err := sim.WaitRecord(ctx, func(r carriersim.Record) bool { return r.Key == key && r.Ended() })
		must(t, err)
		if rec.Trunk != carriersim.Registration || !rec.Answered() || rec.DialStatus != "ANSWER" {
			t.Errorf("%s: record %+v", tc.name, rec)
		}
	}
}

// A call the simulator placed ends from the caller's side with Hangup.
func TestPlacedCallEndsWithHangup(t *testing.T) {
	t.Parallel()
	sim := carriersim.Start(t, carriersim.Options{})
	f := farm(t)
	ctx := f.Context()
	pbx := f.Phone(carriersim.RegistrationUser, phonefarm.Password(sim.RegistrationPassword()),
		phonefarm.Configure(func(c *phonefarm.Config) { c.Registrar = sim.Addr() }))
	must(t, pbx.Register(ctx))
	must(t, sim.WaitRegistered(ctx, carriersim.RegistrationUser))
	key, err := sim.Call(ctx, carriersim.CallRequest{
		Trunk: carriersim.Registration, To: carriersim.RegistrationDID(1),
		From: carriersim.PhoneNumber(9), Tone: carriersim.EmergencyTone,
	})
	must(t, err)
	in, err := pbx.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, in.HearsOnly(ctx, carriersim.EmergencyTone))
	must(t, sim.Hangup(ctx, key))
	must(t, in.WaitEnded(ctx))
	if !in.EndedByRemote() {
		t.Error("NeoPBX's side did not get a BYE")
	}
	rec, err := sim.WaitRecord(ctx, func(r carriersim.Record) bool { return r.Key == key && r.Ended() })
	must(t, err)
	if !rec.Answered() {
		t.Errorf("record %+v", rec)
	}
}

// A phone without a registrar stands in for NeoPBX on the address-based
// trunk.
func TestAddressTrunkTakesCallsFromNeoPBXAndDeliversToIt(t *testing.T) {
	t.Parallel()
	sim := carriersim.Start(t, phones("out1"))
	f := farm(t)
	ctx := f.Context()
	pbx := f.Phone("neopbx", phonefarm.Configure(func(c *phonefarm.Config) { c.Registrar = "" }))
	host, port := splitHostPort(t, pbx.Addr())
	must(t, sim.ConnectPBX(ctx, host, port))
	out1, err := sim.RegisterPhone(ctx, f, "out1")
	must(t, err)

	// NeoPBX calls out: the simulator knows it by its address. The phone
	// at the simulator has the same address, but is known by its user.
	tone := phonefarm.Tones[4]
	call, err := pbx.Dial(ctx, carriersim.ToneNumber(tone)+"@"+sim.Addr())
	must(t, err)
	must(t, call.WaitAnswered(ctx))
	must(t, call.HearsOnly(ctx, tone))
	must(t, call.Hangup(ctx))
	rec := lastEnded(t, ctx, sim, carriersim.ToneNumber(tone))
	if rec.Trunk != carriersim.Address || rec.Source != "pbx" || rec.Endpoint != "neopbx-addr" {
		t.Errorf("record %+v, want a call from NeoPBX through the address-based trunk", rec)
	}

	// The outside world calls one of NeoPBX's numbers.
	out, err := out1.Dial(ctx, carriersim.AddressDID(5))
	must(t, err)
	in, err := pbx.WaitCall(ctx)
	must(t, err)
	if got := in.Remote().User; got != carriersim.PhoneNumber(1) {
		t.Errorf("NeoPBX sees the caller as %q", got)
	}
	must(t, in.Answer(ctx))
	must(t, out.HearsOnly(ctx, pbx.Tone()))
	must(t, in.HearsOnly(ctx, out1.Tone()))
	must(t, out.Hangup(ctx))
	must(t, in.WaitEnded(ctx))
}

func splitHostPort(t *testing.T, addr string) (string, int) {
	t.Helper()
	host, p, err := net.SplitHostPort(addr)
	must(t, err)
	port, err := strconv.Atoi(p)
	must(t, err)
	return host, port
}

// The provider trunk takes a registration only for its own domain, which
// resolves nowhere, so only a registrant that sends to the simulator's
// address as its outbound proxy gets in.
func TestTheProviderTrunkRegistersItsDomainThroughTheProxyOnly(t *testing.T) {
	t.Parallel()
	const login = "plusnet-login"
	sim := carriersim.Start(t, carriersim.Options{Provider: &carriersim.ProviderTrunk{
		User: login, Numbers: []string{"+493023125010"}, CallerIDHeader: "pai", CallerIDFormat: "national"}})
	f := farm(t)
	ctx := f.Context()
	direct := f.Phone(login, phonefarm.Password(sim.ProviderPassword()), phonefarm.Configure(func(c *phonefarm.Config) {
		c.Registrar = sim.Addr()
		c.Domain = ""
	}))
	if err := direct.Register(ctx); err == nil {
		t.Fatal("a REGISTER for the simulator's address got in")
	}
	viaProxy := f.Phone(login+"-2", phonefarm.AuthUser(login), phonefarm.Password(sim.ProviderPassword()), phonefarm.Configure(func(c *phonefarm.Config) {
		c.User = login
		c.Registrar = sim.Addr()
		c.Domain = sim.ProviderDomain()
	}))
	must(t, viaProxy.Register(ctx))
	must(t, sim.WaitRegistered(ctx, login+"@"+carriersim.ProviderDomain))
}
