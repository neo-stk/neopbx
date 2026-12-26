//go:build calls

package calls_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// Statuses and forwarding rules through the real Asterisk (forwarding.md).
// Every outside number is the carrier simulator.

// forwardingSetup is outsideSetup with a third extension, an extension
// rung by its status (package forwarding) and the status dial codes.
func forwardingSetup(t *testing.T, src *forwarding.MemorySource) calls.Setup {
	s := outsideSetup(nil)
	s.Extensions = append(s.Extensions, calls.Extension{ID: "carol", Number: "203", Name: "Carol Example", DepartmentID: "d1",
		Devices: []calls.Device{{ID: "c1"}}})
	s.Destinations = func(p *calls.PBX) *engine.Destinations {
		d := engine.NewDestinations(0)
		forwarding.Register(d, forwarding.Options{Source: src})
		return d
	}
	s.DialCodes = func(p *calls.PBX) *engine.DialCodes {
		f := engine.NewDialCodes(engine.StaticDialCodes{{Code: "*32", Feature: forwarding.FeatureDND}, {Code: "*30", Feature: forwarding.FeatureAvailable}})
		forwarding.RegisterFeatures(f, src, func(id string, st forwarding.Status, _ string) { src.SetStatus(id, st) })
		return f
	}
	return s
}

func rules(src *forwarding.MemorySource, id string, st forwarding.Status, fn func(*forwarding.Profile)) {
	state := forwarding.DefaultState(id)
	state.Status = st
	p := forwarding.DefaultProfile(st)
	fn(&p)
	state.Profiles = map[forwarding.Status]forwarding.Profile{st: p}
	src.Set(state)
}

// rang reports whether a call dialled a device.
func rang(r engine.CallRecord, device string) bool {
	for _, l := range r.Legs {
		if l.DeviceID == device && l.Role == engine.RoleCallee {
			return true
		}
	}
	return false
}

func segmentsOf(r engine.CallRecord) string {
	var out []string
	for _, s := range r.Segments {
		out = append(out, s.Kind+":"+s.ExtensionID+":"+s.Result)
	}
	return strings.Join(out, " ")
}

func TestNoAnswerForwardsToAnotherExtensionWithAudio(t *testing.T) {
	t.Parallel()
	src := forwarding.NewMemorySource()
	rules(src, "bob", forwarding.Available, func(p *forwarding.Profile) {
		p.NoAnswerSeconds = 5
		p.Forward.NoAnswer.Internal = &forwarding.Target{Kind: "extension", ID: "carol"}
	})
	pbx := calls.Start(t, forwardingSetup(t, src))
	ctx := pbx.Context()
	out, err := pbx.Phone("a1").Dial(ctx, "202")
	must(t, err)
	bob, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	// Bob does not answer: after 5 s his phone stops and Carol's rings.
	must(t, bob.WaitEnded(ctx))
	carol, err := pbx.Phone("c1").WaitCall(ctx)
	must(t, err)
	must(t, carol.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, pbx.Phone("c1").Tone()))
	must(t, carol.HearsOnly(ctx, pbx.Phone("a1").Tone()))
	must(t, out.Hangup(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if rec.AnsweredBy == nil || rec.AnsweredBy.ExtensionID != "carol" || rec.Outcome != engine.OutcomeAnswered ||
		!strings.HasPrefix(segmentsOf(rec), "ring:bob:no_answer forward:bob:no_answer ring:carol:answered talk:carol") {
		t.Errorf("record %+v, segments %s", rec, segmentsOf(rec))
	}
	pbx.AssertIdle(ctx)
}

func TestDoNotDisturbForwardsAnOutsideCallerToAnOutsideNumber(t *testing.T) {
	t.Parallel()
	src := forwarding.NewMemorySource()
	tone := phonefarm.Tones[6]
	rules(src, "bob", forwarding.DND, func(p *forwarding.Profile) {
		p.Forward.NoAnswer.External = &forwarding.Target{Kind: forwarding.KindExternal, ID: carriersim.ToneNumber(tone)}
	})
	pbx := calls.Start(t, forwardingSetup(t, src))
	ctx := pbx.Context()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	// The outside caller dials Bob's DID; Bob's phone never rings, the
	// call goes back out to the simulator's tone number.
	out, err := outside.Dial(ctx, carriersim.AddressDID(2))
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, tone))
	must(t, out.Hangup(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if rec.AnsweredBy == nil || rec.AnsweredBy.TrunkID == "" || !strings.HasPrefix(segmentsOf(rec), "forward:bob:no_answer") || rang(rec, "b1") {
		t.Errorf("record %+v, segments %s", rec, segmentsOf(rec))
	}
	pbx.AssertIdle(ctx)
}

// The mobile rings with the desk phone; it hears the announcement tone,
// accepts with 1, and then talks to the caller.
func TestMyMobileRingsTooAndAcceptsWithOne(t *testing.T) {
	t.Parallel()
	src := forwarding.NewMemorySource()
	pbx := calls.Start(t, forwardingSetup(t, src))
	ctx := pbx.Context()
	mobile, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	state := forwarding.DefaultState("bob")
	state.MobileNumber, state.MobileConfirm = pbx.Carrier.Phones()[0].Number, true
	p := forwarding.DefaultProfile(forwarding.Available)
	p.RingMobile = true
	state.Profiles = map[forwarding.Status]forwarding.Profile{forwarding.Available: p}
	src.Set(state)

	out, err := pbx.Phone("a1").Dial(ctx, "202")
	must(t, err)
	desk, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	in, err := mobile.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, in.Hears(ctx, forwarding.AnnounceTone))
	must(t, in.SendDTMF(ctx, "1"))
	must(t, desk.WaitEnded(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, mobile.Tone()))
	must(t, in.HearsOnly(ctx, pbx.Phone("a1").Tone()))
	must(t, out.Hangup(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if rec.AnsweredBy == nil || rec.AnsweredBy.TrunkID == "" || rec.Outcome != engine.OutcomeAnswered {
		t.Errorf("record %+v", rec)
	}
	pbx.AssertIdle(ctx)
}

func TestStatusDialCodeSetsDoNotDisturb(t *testing.T) {
	t.Parallel()
	src := forwarding.NewMemorySource()
	pbx := calls.Start(t, forwardingSetup(t, src))
	ctx := pbx.Context()
	code, err := pbx.Phone("b1").Dial(ctx, "*32")
	must(t, err)
	must(t, code.WaitAnswered(ctx))
	must(t, code.Hears(ctx, forwarding.AckTone))
	must(t, code.WaitEnded(ctx))
	if st, _ := src.State(ctx, "bob"); st.Status != forwarding.DND {
		t.Fatalf("status %s", st.Status)
	}
	// A call to Bob now ends at once: do not disturb without a rule.
	out, err := pbx.Phone("a1").Dial(ctx, "202")
	must(t, err)
	must(t, out.WaitEnded(ctx))
	rec, err := pbx.WaitEnded(ctx, "c2")
	must(t, err)
	if rec.Outcome != engine.OutcomeNoAnswer || rang(rec, "b1") {
		t.Errorf("record %+v", rec)
	}
	pbx.AssertIdle(ctx)
}

// Outside office hours an exception sends an outside caller to Carol; when
// she does not answer, Bob's own phone rings (rebound). After an emergency
// call of the department the same number reaches Bob at once: it may be the
// emergency service calling back.
func TestAnExceptionByOfficeHoursReboundsAndLeavesAnEmergencyCallBackAlone(t *testing.T) {
	t.Parallel()
	src := forwarding.NewMemorySource()
	bob := forwarding.DefaultState("bob")
	bob.Schedule = "office"
	bob.Exceptions = []forwarding.Exception{{ID: 1, Hours: forwarding.Hours{When: forwarding.WhenOutOfOffice},
		Destination: forwarding.Target{Kind: "extension", ID: "carol"}, Rebound: true}}
	src.Set(bob)
	rules(src, "carol", forwarding.Available, func(p *forwarding.Profile) { p.NoAnswerSeconds = 5 })
	setup := forwardingSetup(t, src)
	routing := setup.Routing
	setup.Routing = func(p *calls.PBX) *engine.Routing {
		r := routing(p)
		r.Hours = fixedHours{"office": engine.HoursClosed}
		return r
	}
	pbx := calls.Start(t, setup)
	ctx := pbx.WaitRegistered()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	out, err := outside.Dial(ctx, carriersim.AddressDID(2))
	must(t, err)
	carol, err := pbx.Phone("c1").WaitCall(ctx)
	must(t, err)
	must(t, carol.WaitEnded(ctx))
	in, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, pbx.Phone("b1").Tone()))
	must(t, in.HearsOnly(ctx, outside.Tone()))
	must(t, out.Hangup(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if !strings.HasPrefix(segmentsOf(rec), "forward:bob:exception ring:carol:no_answer ring:bob:answered") {
		t.Errorf("segments %s", segmentsOf(rec))
	}

	// The simulator's 112 only records that it was called
	emergency, err := pbx.Phone("a1").Dial(ctx, "112")
	must(t, err)
	must(t, emergency.WaitAnswered(ctx))
	must(t, emergency.Hangup(ctx))
	if rec, err = pbx.WaitEnded(ctx, "c2"); err != nil || !rec.Emergency {
		t.Fatalf("112 was no emergency call: %+v %v", rec, err)
	}
	back, err := outside.Dial(ctx, carriersim.AddressDID(2))
	must(t, err)
	again, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, again.Answer(ctx))
	must(t, back.WaitAnswered(ctx))
	must(t, back.HearsOnly(ctx, pbx.Phone("b1").Tone()))
	must(t, back.Hangup(ctx))
	rec, err = pbx.WaitEnded(ctx, "c3")
	must(t, err)
	if rang(rec, "c1") {
		t.Errorf("the call-back went to Carol: %s", segmentsOf(rec))
	}
	pbx.AssertIdle(ctx)
}

// Bob forwards all calls by dial code: his phone hears the tone for on, the
// next call rings Carol with audio, 112 from his phone still reaches the
// emergency service, and after the code that switches the forward off his own
// phone rings again.
func TestACallForwardByDialCodeSendsCallsOnUntilItIsOff(t *testing.T) {
	t.Parallel()
	src := forwarding.NewMemorySource()
	setup := forwardingSetup(t, src)
	setup.DialCodes = func(*calls.PBX) *engine.DialCodes {
		f := engine.NewDialCodes(engine.StaticDialCodes{{Code: "*21*", Feature: forwarding.FeatureForwardAll}, {Code: "#21", Feature: forwarding.FeatureForwardAllOff}})
		forwarding.RegisterForwardCodes(f, nil, func(_ context.Context, ch forwarding.ForwardChange) (forwarding.ForwardInfo, error) {
			st := forwarding.DefaultState(ch.ExtensionID)
			st.Forwards = map[string]forwarding.CallForward{ch.Case: {Enabled: ch.On, Target: ch.Target}}
			src.Set(st)
			return forwarding.ForwardInfo{Enabled: ch.On}, nil
		})
		return f
	}
	pbx := calls.Start(t, setup)
	dial := func(number string, tone float64) {
		t.Helper()
		ctx := pbx.Context()
		code, err := pbx.Phone("b1").Dial(ctx, number)
		must(t, err)
		must(t, code.WaitAnswered(ctx))
		must(t, code.Hears(ctx, tone))
		must(t, code.WaitEnded(ctx))
	}
	dial("*21*203", forwarding.ForwardOnTone)

	ctx := pbx.Context()
	out, err := pbx.Phone("a1").Dial(ctx, "202")
	must(t, err)
	carol, err := pbx.Phone("c1").WaitCall(ctx)
	must(t, err)
	must(t, carol.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, out.Hangup(ctx))
	must(t, carol.WaitEnded(ctx))

	ctx = pbx.Context()
	help, err := pbx.Phone("b1").Dial(ctx, "112")
	must(t, err)
	must(t, help.WaitAnswered(ctx))
	must(t, help.Hangup(ctx))

	dial("#21", forwarding.ForwardOffTone)
	ctx = pbx.Context()
	out, err = pbx.Phone("a1").Dial(ctx, "202")
	must(t, err)
	bob, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, out.Hangup(ctx))
	must(t, bob.WaitEnded(ctx))
	pbx.AssertIdle(ctx)
}

// A caller from outside whom Bob forwards to his mobile (#3188): on a line
// whose provider allows it From carries the caller's number and
// P-Asserted-Identity the line's own, and the call goes on with audio both
// ways. On a line without it both carry ours, as before. Where the provider takes
// only the line's user in From, the caller's number is in the display name.
func TestAForwardedCallShowsItsCallerWhereTheLineAllowsIt(t *testing.T) {
	t.Parallel()
	const login = "fernhill"
	for _, tc := range []struct{ allowed, display bool }{{true, false}, {false, false}, {true, true}} {
		allowed := tc.allowed
		t.Run(fmt.Sprintf("allowed %v, in the display name %v", allowed, tc.display), func(t *testing.T) {
			t.Parallel()
			src := forwarding.NewMemorySource()
			setup := forwardingSetup(t, src)
			setup.Carrier = &carriersim.Options{Phones: []carriersim.Phone{{User: "outside"}, {User: "mobile"}}}
			routing := setup.Routing
			setup.Routing = func(p *calls.PBX) *engine.Routing {
				r := routing(p)
				r.ForwardedCaller = true
				for id, tr := range r.Trunks {
					tr.ForeignNumbers = allowed
					if tc.display {
						tr.ForeignFrom = login
					}
					r.Trunks[id] = tr
				}
				return r
			}
			setup.Configure = func(_ *calls.PBX, cfg *astconf.Config) error {
				for i := range cfg.Trunks {
					cfg.Trunks[i].ForeignNumbers = allowed
					if tc.display {
						cfg.Trunks[i].FromUser, cfg.Trunks[i].ForeignDisplay = login, true
					}
				}
				return nil
			}
			pbx := calls.Start(t, setup)
			ctx := pbx.WaitRegistered()
			phones := pbx.Carrier.Phones()
			st := forwarding.DefaultState("bob")
			st.Forwards = map[string]forwarding.CallForward{forwarding.CaseAll: {Enabled: true, Target: forwarding.Target{Kind: forwarding.KindExternal, ID: phones[1].Number}}}
			src.Set(st)
			outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
			must(t, err)
			mobile, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "mobile")
			must(t, err)
			out, err := outside.Dial(ctx, carriersim.AddressDID(2))
			must(t, err)
			in, err := mobile.WaitCall(ctx)
			must(t, err)
			must(t, in.Answer(ctx))
			must(t, out.WaitAnswered(ctx))
			must(t, out.HearsOnly(ctx, mobile.Tone()))
			must(t, in.HearsOnly(ctx, outside.Tone()))
			sim, err := pbx.Carrier.WaitRecord(pbx.Context(), func(r carriersim.Record) bool { return r.Source == "pbx" })
			must(t, err)
			want := carriersim.AddressDID(1)
			if allowed {
				want = phones[0].Number
			}
			if tc.display {
				// The line's own user, and the caller in all three places the
				// provider may read
				name, uri, _ := strings.Cut(sim.FromHeader, "<")
				if !strings.Contains(name, want) || !strings.HasPrefix(uri, "sip:"+login+"@") || !strings.Contains(sim.PAI, want) || !strings.Contains(sim.PPI, want) {
					t.Errorf("From %q, P-Asserted-Identity %q, P-Preferred-Identity %q; want %s beside %s", sim.FromHeader, sim.PAI, sim.PPI, want, login)
				}
			} else if !strings.Contains(sim.FromHeader, want) || !strings.Contains(sim.PAI, carriersim.AddressDID(1)) || strings.Contains(sim.PAI, phones[0].Number) {
				t.Errorf("From %q, P-Asserted-Identity %q; want %s and ours", sim.FromHeader, sim.PAI, want)
			}
			must(t, out.Hangup(ctx))
			must(t, in.WaitEnded(ctx))
			pbx.AssertIdle(pbx.Context())
		})
	}
}

// What the second try with our number does at a provider (#3188): 403 for the
// caller's number and Asterisk without the line's endpoint for it get one, a
// declined mobile (603) gets none.
func TestAForwardedCallIsTriedOnceMoreWithOurNumber(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		target   string // "" for the mobile
		endpoint bool
		from     []bool // for each call the provider saw: From is the caller's
	}{
		{"the provider refuses", "+493023125403", true, []bool{true, false}},
		{"no endpoint", "", false, []bool{false}},
		{"declined", "+493023125603", true, []bool{true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			src := forwarding.NewMemorySource()
			setup := forwardingSetup(t, src)
			setup.Carrier = &carriersim.Options{Phones: []carriersim.Phone{{User: "outside"}, {User: "mobile"}}}
			routing := setup.Routing
			setup.Routing = func(p *calls.PBX) *engine.Routing {
				r := routing(p)
				r.ForwardedCaller, r.Outbound[0].TrunkIDs = true, r.Outbound[0].TrunkIDs[:1]
				for id, tr := range r.Trunks {
					tr.ForeignNumbers = true
					r.Trunks[id] = tr
				}
				return r
			}
			setup.Configure = func(_ *calls.PBX, cfg *astconf.Config) error {
				for i := range cfg.Trunks {
					cfg.Trunks[i].ForeignNumbers = tc.endpoint
				}
				return nil
			}
			pbx := calls.Start(t, setup)
			ctx := pbx.WaitRegistered()
			phones := pbx.Carrier.Phones()
			target := tc.target
			if target == "" {
				target = phones[1].Number
			}
			st := forwarding.DefaultState("bob")
			st.Forwards = map[string]forwarding.CallForward{forwarding.CaseAll: {Enabled: true, Target: forwarding.Target{Kind: forwarding.KindExternal, ID: target}}}
			src.Set(st)
			outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
			must(t, err)
			mobile, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "mobile")
			must(t, err)
			out, err := outside.Dial(ctx, carriersim.AddressDID(2))
			must(t, err)
			if tc.target == "" {
				in, err := mobile.WaitCall(ctx)
				must(t, err)
				must(t, in.Answer(ctx))
				must(t, out.WaitAnswered(ctx))
				must(t, out.Hangup(ctx))
			}
			must(t, out.WaitEnded(ctx))
			rec, err := pbx.WaitEnded(pbx.Context(), "c1")
			must(t, err)
			records, err := pbx.Carrier.Records(pbx.Context())
			must(t, err)
			var from []bool
			for _, r := range records {
				if r.Source == "pbx" {
					from = append(from, strings.Contains(r.FromHeader, phones[0].Number))
				}
			}
			if !slices.Equal(from, tc.from) {
				t.Errorf("the provider saw calls with the caller in From %v, want %v", from, tc.from)
			}
			said := slices.ContainsFunc(rec.Trace, func(s engine.TraceStep) bool { return s.Result == engine.TraceOwnNumber })
			if want := tc.endpoint && !tc.from[len(tc.from)-1]; said != want {
				t.Errorf("the trace says the second try %v, want %v", said, want)
			}
		})
	}
}
