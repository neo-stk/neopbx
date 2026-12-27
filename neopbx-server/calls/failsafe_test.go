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
	serverEmergencyCallerID = "+493023125100"
	aliceEmergencyCallerID  = "+493023125101"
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

	rec, err := pbx.Carrier.WaitRecord(pbx.Context(), func(r carriersim.Record) bool { return r.Emergency() })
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
	rec, err := pbx.Carrier.WaitRecord(pbx.Context(), func(r carriersim.Record) bool { return r.Emergency() && r.Answered() })
	must(t, err)
	if rec.Number != "110" || rec.CallerNumber != serverEmergencyCallerID || rec.Trunk != carriersim.Address {
		t.Errorf("record %+v, want 110 from %s through the address-based trunk", rec, serverEmergencyCallerID)
	}
	must(t, out.Hangup(ctx))
	if _, err := pbx.Carrier.WaitRecord(pbx.Context(), func(r carriersim.Record) bool { return r.Emergency() && r.Ended() }); err != nil {
		t.Error(err)
	}

	// Any other number is refused while the engine is down, and nothing
	// reaches the trunk.
	other, err := pbx.Phone("b1").Dial(ctx, "+493023125932")
	must(t, err)
	code, err := other.WaitFailed(ctx)
	must(t, err)
	if code != 503 {
		t.Errorf("an outside number with the engine down got %d, want 503", code)
	}
	recs, err := pbx.Carrier.Records(pbx.Context())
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
	rec, err := pbx.Carrier.WaitRecord(pbx.Context(), func(r carriersim.Record) bool { return r.Source == "phone" && r.Ended() })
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
	rec, err := pbx.Carrier.WaitRecord(pbx.Context(), func(r carriersim.Record) bool { return r.Key == key && r.Ended() })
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
	recs := waitRecords(t, pbx, answeredEmergencies(1))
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
			for i := range cfg.Trunks {
				if tr := &cfg.Trunks[i]; tr.ID == calls.TrunkAddress {
					// Not checked: a line whose check gets no answer in time on a
					// busy machine is passed over
					tr.QualifySeconds = -1
					addr = *tr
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
	recs := waitRecords(t, pbx, func(recs []carriersim.Record) bool {
		return slices.ContainsFunc(recs, func(r carriersim.Record) bool { return r.Emergency() && r.Answered() })
	})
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
	over := func(r carriersim.Record) bool { return r.Source == "phone" && r.Ended() }
	for _, r := range waitRecords(t, pbx, func(recs []carriersim.Record) bool { return slices.ContainsFunc(recs, over) }) {
		if r.Source != "phone" {
			t.Errorf("the redirect placed a call: %+v", r)
		}
	}
	pbx.StartEngine()
	pbx.AssertIdle(pbx.Context())
}

// While the server is down, the failsafe rings the fallback's outside
// number, and that number forwards back here (a mobile that forwards to
// the office). The provider sends the call back as a new one, with the
// caller: it does not go out again (#111). With the failsafe's mark it is
// busy; without it, it may as well be a second person who calls from the
// same number, so it rings the fallback's devices. A second caller
// meanwhile and the first one's next try go out as ever, also while callers
// without a number have all their places. Those are told only by the count
// of calls up, or by the mark. Only the server's own mark counts: a call
// that carries another server's, which is down too, goes on as one without
// (#2778).
func TestTheInboundFailsafeDoesNotLoopThroughANumberThatForwardsBack(t *testing.T) {
	t.Parallel()
	const mark = "40718263955104827361"
	for name, sim := range map[string]carriersim.Options{
		"the provider drops the mark": {},
		"the provider keeps the mark": {KeepsFailsafeMark: true},
		"another server's mark":       {FailsafeMark: "40718263955104827362"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			keeps := sim.KeepsFailsafeMark
			back := carriersim.AddressDID(9)
			pbx := calls.Start(t, calls.Setup{
				Extensions: failsafeUsers(),
				Carrier:    &sim,
				Configure: func(_ *calls.PBX, cfg *astconf.Config) error {
					// A number the provider routes back to this server, which
					// the configuration does not know as one of its own
					cfg.InboundFallback = astconf.InboundFallback{DeviceIDs: []string{"b1"}, Number: back, TrunkID: calls.TrunkAddress, Mark: mark, RingSeconds: 40}
					for i := range cfg.Trunks {
						cfg.Trunks[i].DIDs = slices.DeleteFunc(cfg.Trunks[i].DIDs, func(d string) bool { return d == back })
					}
					return nil
				},
			})
			b1 := pbx.Phone("b1")
			// placed counts the failsafe's calls to the outside number, and
			// those of them that ring or were answered
			placed := func() (n, up int) {
				t.Helper()
				recs, err := pbx.Carrier.Records(pbx.Context())
				must(t, err)
				for _, r := range recs {
					if r.Source == "pbx" {
						n++
						if !r.Ended() {
							up++
						}
					}
				}
				return n, up
			}
			// call places a call and takes what rings at b1: the call, and
			// without the mark the same call come back
			type placedCall struct {
				key   string
				rings []*phonefarm.Call
			}
			call := func(req carriersim.CallRequest) placedCall {
				t.Helper()
				req.Trunk, req.To, req.Tone = carriersim.Address, carriersim.AddressDID(0), carriersim.EmergencyTone
				key, err := pbx.Carrier.Call(pbx.Context(), req)
				must(t, err)
				p := placedCall{key: key}
				n := 2
				if keeps {
					n = 1
				}
				for range n {
					in, err := b1.WaitCall(pbx.Context())
					must(t, err)
					must(t, in.Ring(pbx.Context()))
					p.rings = append(p.rings, in)
				}
				// Long enough for a loop to go round
				time.Sleep(3 * time.Second)
				return p
			}
			end := func(p placedCall) {
				t.Helper()
				must(t, pbx.Carrier.Hangup(pbx.Context(), p.key))
				for _, in := range p.rings {
					must(t, in.WaitEnded(pbx.Context()))
				}
				// The caller's channel ends a moment after the phone's, and
				// the guard's entry with it
				time.Sleep(time.Second)
			}
			pbx.StopEngine()
			want := 0
			check := func(what string, more int) {
				t.Helper()
				want += more
				if n, _ := placed(); n != want {
					t.Errorf("%s: %d calls to the outside number so far, want %d", what, n, want)
				}
			}

			// The caller sends the national form, the call out carries it on
			caller := carriersim.CallRequest{From: carriersim.PhoneNumber(1)}
			first := call(caller)
			check("the first caller", 1)
			second := call(carriersim.CallRequest{From: carriersim.PhoneNumber(2)})
			check("a second caller meanwhile", 1)
			end(second)
			end(first)
			again := call(caller)
			check("the first caller's next try", 1)
			// The call that came back leaves the first one ringing, and the
			// devices answer it
			must(t, again.rings[0].Answer(pbx.Context()))
			must(t, again.rings[0].HearsOnly(pbx.Context(), carriersim.EmergencyTone))
			end(again)

			hidden, err := pbx.Carrier.Call(pbx.Context(), carriersim.CallRequest{Anonymous: true, From: carriersim.PhoneNumber(3),
				Trunk: carriersim.Address, To: carriersim.AddressDID(0), Tone: carriersim.EmergencyTone})
			must(t, err)
			time.Sleep(5 * time.Second)
			more := 5
			if keeps {
				more = 1
			}
			check("a caller without a number", more)
			// A caller with a number still reaches the outside number
			_, err = pbx.Carrier.Call(pbx.Context(), carriersim.CallRequest{From: carriersim.PhoneNumber(4), RingTime: 3 * time.Second,
				Trunk: carriersim.Address, To: carriersim.AddressDID(0), Tone: carriersim.EmergencyTone})
			must(t, err)
			time.Sleep(3 * time.Second)
			check("a caller with a number while the others have their places", 1)
			must(t, pbx.Carrier.Hangup(pbx.Context(), hidden))
			pbx.StartEngine()
			pbx.AssertIdle(pbx.Context())
		})
	}
}

// Two people behind one number, or a control room that calls back twice,
// both reach the fallback while the server is down: one caller number is no
// reason to refuse anybody, and neither is a hidden one (#111).
func TestTheInboundFailsafeRefusesNoSecondCallerOfOneNumber(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{
		Extensions: failsafeUsers(),
		Carrier:    &carriersim.Options{Phones: []carriersim.Phone{{User: "mobile"}}},
		Configure: func(_ *calls.PBX, cfg *astconf.Config) error {
			cfg.InboundFallback = astconf.InboundFallback{DeviceIDs: []string{"b1"}, Number: carriersim.PhoneNumber(1), TrunkID: calls.TrunkAddress, Mark: "40718263955104827361", RingSeconds: 40}
			return nil
		},
	})
	ctx := pbx.Context()
	b1 := pbx.Phone("b1")
	// The mobile rings and nobody answers it
	_, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "mobile")
	must(t, err)
	pbx.StopEngine()
	for _, hidden := range []bool{false, true} {
		var keys []string
		var rings []*phonefarm.Call
		for range 2 {
			key, err := pbx.Carrier.Call(ctx, carriersim.CallRequest{From: carriersim.PhoneNumber(2), Anonymous: hidden,
				Trunk: carriersim.Address, To: carriersim.AddressDID(0), Tone: carriersim.EmergencyTone})
			must(t, err)
			in, err := b1.WaitCall(ctx)
			must(t, err)
			must(t, in.Ring(ctx))
			keys, rings = append(keys, key), append(rings, in)
		}
		must(t, rings[1].Answer(ctx))
		must(t, rings[1].HearsOnly(ctx, carriersim.EmergencyTone))
		for i := range keys {
			must(t, pbx.Carrier.Hangup(ctx, keys[i]))
			must(t, rings[i].WaitEnded(ctx))
		}
	}
	pbx.StartEngine()
	pbx.AssertIdle(ctx)
}
