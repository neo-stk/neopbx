//go:build calls

package calls_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neo-stk/neopbx/neopbx-server/calling"
	"github.com/neo-stk/neopbx/neopbx-server/calls"
	"github.com/neo-stk/neopbx/neopbx-server/calls/sandbox"
	"github.com/neo-stk/neopbx/neopbx-server/carriersim"
	"github.com/neo-stk/neopbx/neopbx-server/engine"
	"github.com/neo-stk/neopbx/neopbx-server/ivr"
	"github.com/neo-stk/neopbx/neopbx-server/phonefarm"
)

// The digital receptionist through the real Asterisk: callers hear the
// menu's greeting, press keys as RFC 4733 events or as tones in the
// audio, dial an extension directly, and office hours send them
// elsewhere. Each prompt plays as a sound file of one tone of the phone
// farm's table (ivr.ToneSpeaker), so a phone hears which one played.

// The tones of the prompts; the phones of a test take the first ones of
// the table, so the prompts take the last.
var (
	greetingTone = phonefarm.Tones[6] // ivr.welcome
	optionTone   = phonefarm.Tones[5] // ivr.option_sales and the rest
)

const toneDir = "/var/lib/neopbx/ivr-test"

type menuStore map[int64]ivr.Menu

func (m menuStore) Menu(_ context.Context, id int64) (ivr.Menu, error) {
	x, ok := m[id]
	if !ok {
		return ivr.Menu{}, ivr.ErrNotFound
	}
	return x, nil
}

// menuDirectory resolves the menus' numbers besides the extensions.
type menuDirectory struct {
	engine.Directory
	menus menuStore
}

func (d menuDirectory) ResolveNumber(ctx context.Context, number string) (engine.Destination, error) {
	for id, m := range d.menus {
		if m.Number == number {
			return engine.Destination{Kind: ivr.Kind, ID: fmt.Sprint(id), Number: number}, nil
		}
	}
	return d.Directory.ResolveNumber(ctx, number)
}

type fixedHours map[string]engine.HoursState

func (f fixedHours) HoursState(_ context.Context, id string, _ time.Time) (engine.HoursState, error) {
	return f[id], nil
}

// ivrSetup is outsideSetup with the menus registered in the engine, the
// DID RegistrationDID(1) going to menu 1, and the tone files in Asterisk.
func ivrSetup(menus menuStore, change func(r *engine.Routing)) calls.Setup {
	speaker := ivr.ToneSpeaker{Dir: toneDir, Tones: map[string]float64{"ivr.welcome": greetingTone}, Fallback: []float64{optionTone}}
	s := outsideSetup(func(r *engine.Routing) {
		d := r.DIDs[carriersim.RegistrationDID(1)]
		d.Destination = engine.Ref{Kind: ivr.Kind, ID: "1"}
		r.DIDs[d.Number] = d
		if change != nil {
			change(r)
		}
	})
	s.Engine = func(p *calls.PBX, cfg *engine.Config) {
		dests := engine.NewDestinations(20 * time.Second)
		dests.Register(ivr.Kind, &ivr.Resolver{Menus: menus, Speaker: speaker,
			Extensions: func(context.Context) ([]engine.Extension, error) {
				var out []engine.Extension
				for _, u := range outsideUsers() {
					out = append(out, engine.Extension{ID: u.ID, Number: u.Number, DepartmentID: u.DepartmentID})
				}
				return out, nil
			}})
		cfg.Destinations = dests
		cfg.Directory = menuDirectory{Directory: cfg.Directory, menus: menus}
	}
	return s
}

// startIVR starts the system and puts the tone files where the speaker
// says.
func startIVR(t *testing.T, s calls.Setup) *calls.PBX {
	t.Helper()
	pbx := calls.Start(t, s)
	files := map[string][]byte{}
	for _, hz := range []float64{greetingTone, optionTone} {
		files[fmt.Sprintf("neopbx/ivr-test/%d.wav", int(hz))] = sandbox.ToneWAV([]float64{hz}, 4*time.Second)
	}
	ctx := pbx.Context()
	if err := pbx.Asterisk.Put(ctx, sandbox.Upload{Dir: "/var/lib", Files: files}); err != nil {
		t.Fatal(err)
	}
	return pbx
}

func salesMenu() ivr.Menu {
	return ivr.Menu{ID: 1, Number: "500", DepartmentID: 1, Name: "Main", TimeoutSeconds: 10, MaxInvalid: 3, Repeats: 2,
		Greetings: []ivr.Greeting{{Prompt: "ivr.welcome"}},
		Options: []ivr.Option{{Key: "1", Action: ivr.ActionDestination, Prompt: "ivr.option_sales",
			Destination: &calling.Destination{Kind: calling.KindExtension, ID: "bob"}}}}
}

func ivrSegment(t *testing.T, rec engine.CallRecord) engine.Segment {
	t.Helper()
	for _, s := range rec.Segments {
		if s.Kind == ivr.SegmentIVR {
			return s
		}
	}
	t.Fatalf("no IVR segment in %+v", rec.Segments)
	return engine.Segment{}
}

// keyFromOutside calls the menu from the simulator's phone, waits for
// the greeting, presses 1 with send and checks that Bob's phone rings
// and both talk.
func keyFromOutside(t *testing.T, pbx *calls.PBX, send func(ctx context.Context, c *phonefarm.Call) error) {
	t.Helper()
	ctx := pbx.WaitRegistered()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	out, err := outside.Dial(ctx, carriersim.RegistrationDID(1))
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	must(t, out.Hears(ctx, greetingTone))
	must(t, send(ctx, out))
	in, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	if _, err := pbx.WaitRecord(ctx, "c1", func(r engine.CallRecord) bool { return !r.AnsweredAt.IsZero() }); err != nil {
		t.Fatal(err)
	}
	must(t, out.HearsOnly(ctx, pbx.Phone("b1").Tone()))
	must(t, in.HearsOnly(ctx, outside.Tone()))
	must(t, out.Hangup(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if seg := ivrSegment(t, rec); seg.Result != ivr.ResultKey || seg.Detail != "1" || seg.Target != (engine.Ref{Kind: ivr.Kind, ID: "1"}) {
		t.Errorf("segment %+v", seg)
	}
	if rec.AnsweredBy == nil || rec.AnsweredBy.DeviceID != "b1" || rec.Outcome != engine.OutcomeAnswered {
		t.Errorf("record %+v", rec)
	}
	pbx.AssertIdle(ctx)
}

func TestIVRMenuTakesAKeyAsRFC4733FromTheOutside(t *testing.T) {
	t.Parallel()
	pbx := startIVR(t, ivrSetup(menuStore{1: salesMenu()}, nil))
	keyFromOutside(t, pbx, func(ctx context.Context, c *phonefarm.Call) error { return c.SendDTMF(ctx, "1") })
}

func TestIVRMenuTakesAKeyAsToneOnATrunkWithInbandDTMF(t *testing.T) {
	t.Parallel()
	pbx := startIVR(t, ivrSetup(menuStore{1: salesMenu()}, nil))
	ctx := pbx.Context()
	if _, err := pbx.Reconfigure(ctx, func(c *astconf.Config) {
		for i := range c.Trunks {
			if c.Trunks[i].ID == calls.TrunkRegistration {
				c.Trunks[i].DTMF = "inband"
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	keyFromOutside(t, pbx, func(ctx context.Context, c *phonefarm.Call) error { return c.SendDTMFInband(ctx, "1") })
}

func TestIVRMenuLetsAnInternalCallerDialAnExtension(t *testing.T) {
	t.Parallel()
	m := salesMenu()
	m.DirectDial = true
	pbx := startIVR(t, ivrSetup(menuStore{1: m}, nil))
	ctx := pbx.Context()
	out, err := pbx.Phone("a1").Dial(ctx, "500")
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	must(t, out.Hears(ctx, greetingTone))
	must(t, out.SendDTMF(ctx, "202"))
	in, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	if _, err := pbx.WaitRecord(ctx, "c1", func(r engine.CallRecord) bool { return !r.AnsweredAt.IsZero() }); err != nil {
		t.Fatal(err)
	}
	must(t, out.HearsOnly(ctx, pbx.Phone("b1").Tone()))
	must(t, in.HearsOnly(ctx, pbx.Phone("a1").Tone()))
	must(t, in.Hangup(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if seg := ivrSegment(t, rec); seg.Result != ivr.ResultDirectDial || seg.Detail != "202" {
		t.Errorf("segment %+v", seg)
	}
	pbx.AssertIdle(ctx)
}

func TestClosedOfficeHoursSendAnOutsideCallerPastTheMenu(t *testing.T) {
	t.Parallel()
	pbx := startIVR(t, ivrSetup(menuStore{1: salesMenu()}, func(r *engine.Routing) {
		r.Hours = fixedHours{"office": engine.HoursClosed}
		d := r.DIDs[carriersim.RegistrationDID(1)]
		d.Hours = engine.Hours{Schedule: "office", Closed: engine.Ref{Kind: engine.DestinationExtension, ID: "alice"}}
		r.DIDs[d.Number] = d
	}))
	ctx := pbx.WaitRegistered()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	out, err := outside.Dial(ctx, carriersim.RegistrationDID(1))
	must(t, err)
	in, err := pbx.Phone("a1").WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.WaitAnswered(ctx))
	must(t, out.HearsOnly(ctx, pbx.Phone("a1").Tone()))
	must(t, in.HearsOnly(ctx, outside.Tone()))
	must(t, out.Hangup(ctx))
	rec, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	if len(rec.Segments) == 0 || rec.Segments[0].Kind != engine.SegmentHours || rec.Segments[0].Result != "closed" {
		t.Errorf("segments %+v", rec.Segments)
	}
	for _, s := range rec.Segments {
		if s.Kind == ivr.SegmentIVR {
			t.Errorf("the caller went through the menu: %+v", rec.Segments)
		}
	}
	pbx.AssertIdle(ctx)
}
