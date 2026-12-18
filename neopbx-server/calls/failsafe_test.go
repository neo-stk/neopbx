//go:build calls

package calls_test

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	pbxcontrol "github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts"
)

// The failsafe is static dialplan that works without the engine: emergency
// numbers go out through the emergency trunk with the right caller ID, and
// inbound calls ring the fallback destination. Every trunk of these tests
// is the carrier simulator.

const (
	serverEmergencyCallerID = "+49305550100"
	aliceEmergencyCallerID  = "+49305550101"
)

func failsafeUsers() []calls.Extension {
	return []calls.Extension{
		{ID: "alice", Number: "201", Name: "Alice Example", Devices: []calls.Device{{ID: "a1", EmergencyCallerID: aliceEmergencyCallerID}}},
		{ID: "bob", Number: "202", Name: "Bob Example", Devices: []calls.Device{{ID: "b1"}, {ID: "b2"}}},
	}
}

func TestFailsafeEmergencyCallReachesTheEmergencyTrunk(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{
		Extensions:        failsafeUsers(),
		Carrier:           &carriersim.Options{Phones: []carriersim.Phone{{User: "operator"}}, EmergencyOperator: "operator"},
		EmergencyCallerID: serverEmergencyCallerID,
	})
	ctx := pbx.Context()
	operator, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "operator")
	must(t, err)
	a1 := pbx.Phone("a1")

	pbx.StopEngine()
	out, err := a1.Dial(ctx, "112")
	must(t, err)
	in, err := operator.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	// Audio both ways between the device and the emergency operator.
	must(t, out.HearsOnly(ctx, operator.Tone()))
	must(t, in.HearsOnly(ctx, a1.Tone()))

	rec, err := pbx.Carrier.WaitRecord(ctx, func(r carriersim.Record) bool { return r.Emergency() })
	must(t, err)
	if rec.Number != "112" || rec.Trunk != carriersim.Address || rec.Source != "pbx" {
		t.Errorf("the emergency call arrived as %q through %q from %q, want 112 through the address-based trunk", rec.Number, rec.Trunk, rec.Source)
	}
	// The device's own emergency caller ID, shown, in From and in
	// P-Asserted-Identity.
	if rec.CallerNumber != aliceEmergencyCallerID || !strings.HasPrefix(rec.Presentation, "allowed") {
		t.Errorf("caller ID %q (%s), want %s shown", rec.CallerNumber, rec.Presentation, aliceEmergencyCallerID)
	}
	if !strings.Contains(rec.FromHeader, aliceEmergencyCallerID) || !strings.Contains(rec.PAI, aliceEmergencyCallerID) {
		t.Errorf("From %q, P-Asserted-Identity %q; want both to carry %s", rec.FromHeader, rec.PAI, aliceEmergencyCallerID)
	}
	if in.Remote().User != aliceEmergencyCallerID {
		t.Errorf("the operator sees %+v", in.Remote())
	}

	must(t, out.Hangup(ctx))
	must(t, in.WaitEnded(ctx))
	if _, ok := pbx.Journal.Get("c1"); ok {
		t.Error("the engine saw a call while it was stopped")
	}
	pbx.AssertIdle(ctx)
}

func TestFailsafeEmergencyCallCarriesTheServersCallerID(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{
		Extensions:        failsafeUsers(),
		Carrier:           &carriersim.Options{},
		EmergencyCallerID: serverEmergencyCallerID,
		NoEngine:          true,
	})
	ctx := pbx.Context()

	// bob's device has no emergency caller ID of its own. The sink answers
	// with its tone.
	out, err := pbx.Phone("b1").Dial(ctx, "110")
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, carriersim.EmergencyTone))
	rec, err := pbx.Carrier.WaitRecord(ctx, func(r carriersim.Record) bool { return r.Emergency() && r.Answered() })
	must(t, err)
	if rec.Number != "110" || rec.CallerNumber != serverEmergencyCallerID || rec.Trunk != carriersim.Address {
		t.Errorf("record %+v, want 110 from %s through the address-based trunk", rec, serverEmergencyCallerID)
	}
	must(t, out.Hangup(ctx))
	if _, err := pbx.Carrier.WaitRecord(ctx, func(r carriersim.Record) bool { return r.Emergency() && r.Ended() }); err != nil {
		t.Error(err)
	}

	// Any other number is refused while the engine is down, and nothing
	// reaches the trunk.
	other, err := pbx.Phone("b1").Dial(ctx, "+493055511900")
	must(t, err)
	code, err := other.WaitFailed(ctx)
	must(t, err)
	if code != 503 {
		t.Errorf("an outside number with the engine down got %d, want 503", code)
	}
	recs, err := pbx.Carrier.Records(ctx)
	must(t, err)
	if len(recs) != 1 {
		t.Errorf("the carrier saw %d calls, want only the emergency call: %+v", len(recs), recs)
	}
	pbx.AssertIdle(ctx)
}

func TestFailsafeRingsTheFallbackForInboundCalls(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{
		Extensions: failsafeUsers(),
		Carrier:    &carriersim.Options{Phones: []carriersim.Phone{{User: "outside"}}},
		Fallback:   []string{"b1", "b2"},
	})
	ctx := pbx.Context()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	b2 := pbx.Phone("b2")

	pbx.StopEngine()
	// A phone of the outside world calls one of NeoPBX's numbers.
	out, err := outside.Dial(ctx, carriersim.AddressDID(0))
	must(t, err)
	in1, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	in2, err := b2.WaitCall(ctx)
	must(t, err)
	must(t, in1.Ring(ctx))
	must(t, in2.Ring(ctx))
	must(t, out.WaitRinging(ctx))
	if got := in2.Remote().User; got != carriersim.PhoneNumber(1) {
		t.Errorf("the fallback sees the caller as %q, want %s", got, carriersim.PhoneNumber(1))
	}
	must(t, in2.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, in1.WaitEnded(ctx))
	must(t, out.HearsOnly(ctx, b2.Tone()))
	must(t, in2.HearsOnly(ctx, outside.Tone()))

	must(t, in2.Hangup(ctx))
	must(t, out.WaitEnded(ctx))
	rec, err := pbx.Carrier.WaitRecord(ctx, func(r carriersim.Record) bool { return r.Source == "phone" && r.Ended() })
	must(t, err)
	if rec.DialStatus != "ANSWER" {
		t.Errorf("the carrier's call to NeoPBX ended with %q, want ANSWER", rec.DialStatus)
	}
	wantInboundTrunk(t, pbx, calls.TrunkAddress)
	pbx.AssertIdle(ctx)
}

func TestFailsafeInboundThroughTheRegistrationTrunk(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{
		Extensions: failsafeUsers(),
		Carrier:    &carriersim.Options{},
		Fallback:   []string{"a1"},
		NoEngine:   true,
	})
	ctx := pbx.WaitRegistered()
	a1 := pbx.Phone("a1")

	tone := carriersim.EmergencyTone
	key, err := pbx.Carrier.Call(ctx, carriersim.CallRequest{
		Trunk: carriersim.Registration,
		To:    carriersim.RegistrationDID(7),
		From:  carriersim.National(carriersim.PhoneNumber(42)),
		Name:  "Outside Caller",
		Tone:  tone,
	})
	must(t, err)
	in, err := a1.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, in.HearsOnly(ctx, tone))
	if got := in.Remote().User; got != carriersim.National(carriersim.PhoneNumber(42)) {
		t.Errorf("the fallback sees the caller as %q", got)
	}
	must(t, in.Hangup(ctx))
	rec, err := pbx.Carrier.WaitRecord(ctx, func(r carriersim.Record) bool { return r.Key == key && r.Ended() })
	must(t, err)
	if !rec.Answered() || rec.DialStatus != "ANSWER" {
		t.Errorf("record %+v", rec)
	}
	wantInboundTrunk(t, pbx, calls.TrunkRegistration)
	pbx.AssertIdle(ctx)
}

// wantInboundTrunk checks that NeoPBX took the inbound call on the trunk:
// both trunks lead to the same simulator, the registration trunk's calls
// are told apart by the line parameter of its contact.
func wantInboundTrunk(t *testing.T, pbx *calls.PBX, trunk string) {
	t.Helper()
	want := `Stasis("PJSIP/` + astconf.TrunkEndpoint(trunk) + `-`
	full := waitForLogEntries(t, t.Context(), pbx.Asterisk, want)
	for _, other := range []string{calls.TrunkAddress, calls.TrunkRegistration} {
		if other != trunk && strings.Contains(full, `Stasis("PJSIP/`+astconf.TrunkEndpoint(other)+`-`) {
			t.Errorf("the inbound call came in on the trunk %s", other)
		}
	}
}

// storeNotRead is the engine's directory and routing data before the
// server read the store once: both fail until read is set.
type storeNotRead struct {
	engine.Directory
	routing engine.RoutingSource
	read    *atomic.Bool
}

var errNotRead = errors.New("the store was not read yet")

func (s storeNotRead) DeviceByResource(ctx context.Context, resource string) (engine.Device, error) {
	if !s.read.Load() {
		return engine.Device{}, errNotRead
	}
	return s.Directory.DeviceByResource(ctx, resource)
}

func (s storeNotRead) Routing(ctx context.Context) (*engine.Routing, error) {
	if !s.read.Load() {
		return nil, errNotRead
	}
	return s.routing.Routing(ctx)
}

// Right after a start, before the server read the store once, the engine
// hands a call to the failsafe with no routing data to judge it by: 112
// reaches the emergency trunk, the journal keeps the call open without a
// number, and once the store was read the record says emergency, 112
// (#329).
func TestAnEmergencyCallBeforeTheStoreWasReadIsJournalledAsOneOnceItIs(t *testing.T) {
	t.Parallel()
	read := &atomic.Bool{}
	setup := emergencyFormsSetup(false)
	setup.Engine = func(_ *calls.PBX, cfg *engine.Config) {
		s := storeNotRead{Directory: cfg.Directory, routing: cfg.Routing, read: read}
		cfg.Directory, cfg.Routing = s, s
	}
	pbx := calls.Start(t, setup)
	ctx := pbx.Context()
	out, err := pbx.Phone("a1").Dial(ctx, "112")
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, carriersim.EmergencyTone))
	must(t, out.Hangup(ctx))
	recs, err := pbx.Carrier.Records(ctx)
	must(t, err)
	if len(recs) != 1 || !recs[0].Emergency() || recs[0].Number != "112" {
		t.Fatalf("the carrier saw %+v", recs)
	}
	for _, rec := range pbx.Journal.All() {
		if !rec.EndedAt.IsZero() || rec.To.Number != "" || rec.Emergency {
			t.Fatalf("before the store was read the record says: ended %v, to %q, emergency %v", rec.EndedAt, rec.To.Number, rec.Emergency)
		}
	}
	read.Store(true)
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if rec.Outcome != engine.OutcomeFailsafe || !rec.Emergency || rec.Direction != engine.DirectionEmergency || rec.To.Number != "112" {
		t.Errorf("record: outcome %s, emergency %v, direction %s, to %q", rec.Outcome, rec.Emergency, rec.Direction, rec.To.Number)
	}
	pbx.AssertIdle(ctx)
}

// A call in the failsafe is a call up for everything that waits for none:
// the server sees it in Asterisk (pbx.Service.FailsafeCallsUp, which holds
// a SIP reload for it) while it lasts and not after, and Asterisk's own
// count, which an update and the appliance's restart ask, has it too.
func TestACallInTheFailsafeCountsAsACallUp(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, emergencyFormsSetup(true))
	ctx := pbx.Context()
	svc := pbxcontrol.NewControlOnly(cliControl{ast: pbx.Asterisk}, nil)
	up, err := svc.FailsafeCallsUp(ctx)
	must(t, err)
	if up {
		t.Fatal("a call in the failsafe before any call")
	}
	out, err := pbx.Phone("a1").Dial(ctx, "112")
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, carriersim.EmergencyTone))
	up, err = svc.FailsafeCallsUp(ctx)
	must(t, err)
	if !up {
		t.Error("the server does not see the call in the failsafe")
	}
	calls, err := pbx.Asterisk.CLI(ctx, "core show calls")
	must(t, err)
	if m := regexp.MustCompile(`(?m)^(\d+) active calls?`).FindStringSubmatch(calls); m == nil || m[1] == "0" {
		t.Errorf("Asterisk counts no call: %q", calls)
	}
	must(t, out.Hangup(ctx))
	deadline := time.Now().Add(10 * time.Second)
	for {
		up, err = svc.FailsafeCallsUp(ctx)
		must(t, err)
		if !up {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the call in the failsafe is still seen after its end")
		}
		time.Sleep(200 * time.Millisecond)
	}
	pbx.AssertIdle(ctx)
}

// The failsafe walks an emergency route of 41 lines, far past the old cap
// of 16 (#1997): 39 more lines to the simulator's address-based trunk and
// that trunk itself refuse the call, and the registration line, the 41st,
// takes it. Asterisk loads the configuration without a warning.
func TestFailsafeTriesEveryLineOfALongEmergencyRoute(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{
		Extensions: failsafeUsers(),
		Carrier:    &carriersim.Options{RefuseEmergency: carriersim.Address},
		Configure: func(p *calls.PBX, cfg *astconf.Config) error {
			var addr astconf.Trunk
			for _, tr := range cfg.Trunks {
				if tr.ID == calls.TrunkAddress {
					addr = tr
				}
			}
			var route []astconf.EmergencyHop
			for i := 1; i <= 39; i++ {
				tr := addr
				tr.ID = fmt.Sprintf("x%02d", i)
				cfg.Trunks = append(cfg.Trunks, tr)
				route = append(route, astconf.EmergencyHop{TrunkID: tr.ID})
			}
			cfg.Emergency.Route = append(route, astconf.EmergencyHop{TrunkID: calls.TrunkAddress},
				astconf.EmergencyHop{TrunkID: calls.TrunkRegistration})
			return nil
		},
	})
	ctx := pbx.WaitRegistered()
	pbx.StopEngine()
	out, err := pbx.Phone("b1").Dial(ctx, "112")
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, carriersim.EmergencyTone))
	recs, err := pbx.Carrier.Records(ctx)
	must(t, err)
	refused, via := 0, carriersim.Trunk("")
	for _, r := range recs {
		if !r.Emergency() {
			continue
		}
		if r.Trunk == carriersim.Address {
			refused++
		} else {
			via = r.Trunk
		}
	}
	if refused != 40 || via != carriersim.Registration {
		t.Errorf("the failsafe tried %d refusing lines, then %q; want 40, then the registration line", refused, via)
	}
	must(t, out.Hangup(ctx))
	pbx.AssertIdle(ctx)
}

// With the engine stopped, the failsafe plays its prompts before it
// refuses, as early media through Asterisk: a call it does not put
// through hears emergency.failsafe, an emergency call no line took hears
// emergency.no_route; neither is answered, and both end with 503 (#232).
// The test pack's one prompt stands in for both.
func TestTheFailsafePlaysItsPromptsAsEarlyMedia(t *testing.T) {
	t.Parallel()
	lib, enc, uploads := promptSetup(t)
	player := prompts.Player{Library: lib, Languages: []string{"de"}}
	media, err := player.Media(prompts.Say("unavailable.person", nil))
	must(t, err)
	var files []string
	for _, m := range media {
		files = append(files, strings.TrimPrefix(m, "sound:"))
	}
	pbx := calls.Start(t, calls.Setup{
		Extensions: []calls.Extension{
			{ID: "alice", Number: "201", Name: "Alice Example", Devices: []calls.Device{{ID: "a1", Codecs: []phonefarm.Codec{phonefarm.PCMU}}}},
			{ID: "bob", Number: "202", Name: "Bob Example", Devices: []calls.Device{{ID: "b1", Codecs: []phonefarm.Codec{phonefarm.PCMU}}}},
			{ID: "carol", Number: "203", Name: "Carol Example", Devices: []calls.Device{{ID: "c1", Codecs: []phonefarm.Codec{phonefarm.PCMU}}}},
		},
		Uploads: uploads,
		// Every emergency call the line takes is refused
		Carrier: &carriersim.Options{RefuseEmergency: carriersim.Address},
		Configure: func(_ *calls.PBX, cfg *astconf.Config) error {
			cfg.Emergency.Sounds = astconf.FailsafeSounds{Refused: files, NoRoute: files}
			for i := range cfg.Devices {
				// c1 may only make emergency calls
				cfg.Devices[i].EmergencyOnly = cfg.Devices[i].ID == "c1"
			}
			return nil
		},
	})
	ctx := pbx.WaitRegistered()
	pbx.StopEngine()
	for _, c := range []struct{ name, device, number string }{
		{"refused", "a1", "202"},
		{"no route", "b1", "112"},
	} {
		out, err := pbx.Phone(c.device).Dial(ctx, c.number)
		must(t, err)
		must(t, out.WaitRinging(ctx))
		must(t, out.HearsOtherAudio(ctx))
		code, err := out.WaitFailed(ctx)
		must(t, err)
		if code != 503 {
			t.Errorf("%s: the call ended with %d, want 503", c.name, code)
		}
		var got []float64
		for _, l := range out.Levels() {
			got = append(got, l.RMS)
		}
		corr, at := bestMatch(expected(enc, "ulaw"), envelope(got))
		t.Logf("%s: the early media matches the prompt's envelope with %.3f at offset %d of %d", c.name, corr, at, len(got))
		if corr < 0.85 {
			t.Errorf("%s: what the phone heard before the refusal does not follow the prompt (correlation %.3f)", c.name, corr)
		}
	}
	// A phone that may only make emergency calls is refused at once,
	// without the emergency mode prompt: it runs in the failsafe while the
	// server runs too
	out, err := pbx.Phone("c1").Dial(ctx, "202")
	must(t, err)
	code, err := out.WaitFailed(ctx)
	must(t, err)
	if code != 503 {
		t.Errorf("emergency only: the call ended with %d, want 503", code)
	}
	for _, l := range out.Levels() {
		if l.RMS > 0.001 {
			t.Errorf("emergency only: the phone heard sound (RMS %.4f) before the refusal", l.RMS)
			break
		}
	}
	pbx.AssertIdle(ctx)
}

// While the engine is away for a moment (an update, the seconds after
// Asterisk came back), a call between two phones rings and waits for it
// instead of being refused at once: back within the wait, the engine
// takes the call and it connects; away longer, the failsafe refuses it
// after about ServerWaitTries seconds (#2357).
func TestADeviceCallWaitsForTheServerBeforeTheFailsafeRefusesIt(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{
		Extensions: []calls.Extension{
			{ID: "alice", Number: "201", Name: "Alice Example", Devices: []calls.Device{{ID: "a1"}}},
			{ID: "bob", Number: "202", Name: "Bob Example", Devices: []calls.Device{{ID: "b1"}}},
		},
	})
	ctx := pbx.Context()
	alice, bob := pbx.Phone("a1"), pbx.Phone("b1")

	// The engine comes back 2 s after the call was placed
	pbx.StopEngine()
	placed := time.Now()
	out, err := alice.Dial(ctx, "202")
	must(t, err)
	must(t, out.WaitRinging(ctx))
	time.Sleep(2*time.Second - time.Since(placed))
	pbx.StartEngine()
	in, err := bob.WaitCall(ctx)
	must(t, err)
	t.Logf("back after 2 s: Bob's phone rang %s after the call was placed", time.Since(placed).Round(100*time.Millisecond))
	must(t, in.Answer(ctx))
	talk(t, pbx, out, in, alice.Tone(), bob.Tone(), 2*time.Second)
	must(t, out.Hangup(ctx))
	must(t, in.WaitEnded(ctx))
	pbx.AssertIdle(ctx)

	// The engine stays away past the wait: the call rings and is refused
	// after about five tries, a second apart
	ctx = pbx.Context()
	pbx.StopEngine()
	placed = time.Now()
	out, err = alice.Dial(ctx, "202")
	must(t, err)
	must(t, out.WaitRinging(ctx))
	code, err := out.WaitFailed(ctx)
	must(t, err)
	took := time.Since(placed)
	t.Logf("away: refused with %d after %s", code, took.Round(100*time.Millisecond))
	if code != 503 {
		t.Errorf("away: the call ended with %d, want 503", code)
	}
	if want := time.Duration(astconf.ServerWaitTries) * time.Second; took < want-500*time.Millisecond || took > want+2500*time.Millisecond {
		t.Errorf("away: refused after %s, want about %s", took, want)
	}
	wctx, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	if _, err := bob.WaitCall(wctx); err == nil {
		t.Error("away: Bob's phone rang")
	}
	cancel()
	pbx.StartEngine()
	pbx.AssertIdle(pbx.Context())
}

// Without an emergency route, an emergency number and its forms are
// refused at once while the engine is away, as before: they never wait
// for the server (#2357), so the caller learns at once to use another
// phone.
func TestWithoutAnEmergencyRouteTheFailsafeRefusesEmergencyFormsAtOnce(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{
		Extensions: []calls.Extension{
			{ID: "alice", Number: "201", Name: "Alice Example", Devices: []calls.Device{{ID: "a1"}}},
		},
		Configure: func(_ *calls.PBX, cfg *astconf.Config) error {
			cfg.Emergency.Countries = []string{"DE"}
			cfg.Emergency.Route = nil
			for i := range cfg.Devices {
				cfg.Devices[i].EmergencyRoute = nil
			}
			return nil
		},
	})
	ctx := pbx.Context()
	pbx.StopEngine()
	for _, dialled := range []string{"112", "+49112", "0049112", "110"} {
		placed := time.Now()
		out, err := pbx.Phone("a1").Dial(ctx, dialled)
		must(t, err)
		code, err := out.WaitFailed(ctx)
		must(t, err)
		took := time.Since(placed)
		t.Logf("%s: refused with %d after %s", dialled, code, took.Round(10*time.Millisecond))
		if code != 503 || took > time.Second {
			t.Errorf("%s: refused with %d after %s, want 503 within a second", dialled, code, took)
		}
	}
	pbx.StartEngine()
	pbx.AssertIdle(pbx.Context())
}

// The failsafe's Dial never follows a forward the far end asks for: a
// fallback phone that answers a caller from outside with a redirect
// (302) to a number through a line places no call; the caller's call
// ends.
func TestTheFailsafeFollowsNoRedirect(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{
		Extensions: failsafeUsers(),
		Carrier:    &carriersim.Options{Phones: []carriersim.Phone{{User: "outside"}}},
		Fallback:   []string{"b1"},
	})
	ctx := pbx.Context()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	pbx.StopEngine()
	out, err := outside.Dial(ctx, carriersim.AddressDID(0))
	must(t, err)
	in, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, in.Redirect(ctx, "sip:PJSIP%2F%2B493023125999%40"+astconf.TrunkEndpoint(calls.TrunkAddress)+"@203.0.113.9"))
	must(t, out.WaitEnded(ctx))
	time.Sleep(2 * time.Second)
	recs, err := pbx.Carrier.Records(ctx)
	must(t, err)
	for _, r := range recs {
		if r.Source != "phone" {
			t.Errorf("the redirect placed a call: %+v", r)
		}
	}
	pbx.StartEngine()
	pbx.AssertIdle(pbx.Context())
}

// While the server is down, a call from outside rings the fallback's
// device and its outside number, and that number forwards back here (a
// mobile that forwards to the office). The call that comes back arrives
// from the provider as a new call without the failsafe's mark, as over
// the public network: the failsafe rings the outside number at most once
// per ring time and 15 s, so the loop ends at one call out (#111). A
// second caller within that time rings the device only; one after it
// rings the outside number again.
func TestTheInboundFailsafeDoesNotLoopThroughAFallbackNumberThatForwardsBack(t *testing.T) {
	t.Parallel()
	const ring = 8
	back := carriersim.AddressDID(9)
	pbx := calls.Start(t, calls.Setup{
		Extensions: failsafeUsers(),
		Carrier:    &carriersim.Options{Phones: []carriersim.Phone{{User: "outside"}, {User: "outside2"}, {User: "outside3"}}},
		Configure: func(_ *calls.PBX, cfg *astconf.Config) error {
			// A number the provider routes back to this server, which the
			// configuration does not know as one of its own
			cfg.InboundFallback = astconf.InboundFallback{DeviceIDs: []string{"b1"}, Number: back, TrunkID: calls.TrunkAddress, RingSeconds: ring}
			for i := range cfg.Trunks {
				cfg.Trunks[i].DIDs = slices.DeleteFunc(cfg.Trunks[i].DIDs, func(d string) bool { return d == back })
			}
			return nil
		},
	})
	ctx := pbx.Context()
	callers := map[string]*phonefarm.Phone{}
	for _, u := range []string{"outside", "outside2", "outside3"} {
		ph, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, u)
		must(t, err)
		callers[u] = ph
	}
	b1 := pbx.Phone("b1")
	placed := func() int {
		t.Helper()
		recs, err := pbx.Carrier.Records(pbx.Context())
		must(t, err)
		n := 0
		for _, r := range recs {
			if r.Source == "pbx" {
				n++
			}
		}
		return n
	}
	call := func(who string) *phonefarm.Call {
		t.Helper()
		ctx := pbx.Context()
		out, err := callers[who].Dial(ctx, carriersim.AddressDID(0))
		must(t, err)
		in, err := b1.WaitCall(ctx)
		must(t, err)
		_ = in
		return out
	}
	pbx.StopEngine()
	start := time.Now()
	first := call("outside")
	time.Sleep(5 * time.Second)
	if n := placed(); n != 1 {
		t.Fatalf("the first caller: the failsafe placed %d calls to the outside number, want one", n)
	}
	second := call("outside2")
	time.Sleep(2 * time.Second)
	if n := placed(); n != 1 {
		t.Errorf("a second caller within the window: %d calls to the outside number, want still one", n)
	}
	_ = first.Hangup(ctx)
	_ = second.Hangup(ctx)
	time.Sleep(time.Duration(ring+15)*time.Second - time.Since(start) + time.Second)
	third := call("outside3")
	time.Sleep(2 * time.Second)
	if n := placed(); n != 2 {
		t.Errorf("a caller after the window: %d calls to the outside number, want two", n)
	}
	_ = third.Hangup(ctx)
	time.Sleep(time.Duration(ring) * time.Second)
	pbx.StartEngine()
	pbx.AssertIdle(pbx.Context())
}
