//go:build calls

package calls_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/callflows"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
	"github.com/neodeskapp/neopbx/neopbx-server/queues"
	"github.com/neodeskapp/neopbx/neopbx-server/ringgroups"
)

// ringFreq is the first frequency of a tone zone's ringing tone, read from
// the zone as astconf writes it ("425/1000,0/4000" is 425 Hz).
func ringFreq(t *testing.T, zone string) float64 {
	t.Helper()
	z, ok := astconf.ToneZoneInfo(zone)
	if !ok {
		t.Fatalf("no tone zone %q", zone)
	}
	part, _, _ := strings.Cut(z.Ring, "/")
	part, _, _ = strings.Cut(part, "+")
	f, err := strconv.ParseFloat(strings.TrimPrefix(part, "!"), 64)
	if err != nil {
		t.Fatalf("ringing tone %q of %s: %v", z.Ring, zone, err)
	}
	return f
}

// putThrough is a phone system whose DID goes to a call flow that plays a
// menu and on 1 puts the caller through to dest, as package forwarding
// rings extensions in production; with a ring group g1 (600, bob) and a
// queue q1 (801, bob, with music). forward sets bob's rules. Alice is 1,
// bob 2 and carol 3.
func putThrough(t *testing.T, dest calling.Destination, forward func(*forwarding.Profile), zone string) *calls.PBX {
	t.Helper()
	cfg := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	d := callflows.Document{Format: callflows.Format, Version: callflows.FormatVersion,
		Nodes: []callflows.Node{
			{ID: "start", Type: callflows.TypeStart, Config: cfg(callflows.StartConfig{})},
			{ID: "menu", Type: callflows.TypeMenu, Config: cfg(callflows.MenuConfig{Prompts: []callflows.Item{{Prompt: "ivr.welcome"}},
				Options: []string{"1"}, TimeoutSeconds: 20, Repeats: 1, MaxInvalid: 2})},
			{ID: "put", Type: callflows.TypeTransfer, Config: cfg(callflows.TransferConfig{Target: "destination", Destination: &dest})},
			{ID: "bye", Type: callflows.TypeDisconnect, Config: cfg(callflows.DisconnectConfig{Prompts: []callflows.Item{{Prompt: "general.goodbye"}}})},
		},
		Edges: []callflows.Edge{
			{From: "start", Port: "next", To: "menu"},
			{From: "menu", Port: "1", To: "put"}, {From: "menu", Port: "timeout", To: "bye"}, {From: "menu", Port: "invalid", To: "bye"},
		}}
	prog, fs := callflows.Check(d, callflows.Env{})
	if callflows.HasErrors(fs) {
		t.Fatalf("the flow has problems: %+v", fs)
	}
	speaker := callflows.ToneSpeaker{Dir: flowToneDir, Tones: map[string]float64{"ivr.welcome": flowMenuTone, "general.goodbye": flowByeTone}}
	rt := &callflows.Runtime{Flows: flowStore{1: {Flow: callflows.Flow{ID: 1, Number: "700", DepartmentID: 1, PublishedVersion: 1}, Program: prog}},
		Speaker: speaker}
	src := forwarding.NewMemorySource()
	rules(src, "2", forwarding.Available, func(p *forwarding.Profile) {
		if forward != nil {
			forward(p)
		}
	})
	groups := &ringgroups.MemorySource{Ring: map[string]ringgroups.RingGroup{
		"g1": {ID: 1, Number: "600", Name: "Sales", Strategy: ringgroups.StrategyRingAll, RingSeconds: 30, Members: members(2)}}}
	m := queues.New(queues.Options{RetryPause: time.Second})
	s := flowOutsideSetup("")
	// Numeric ids, as ring group members name extensions
	s.Extensions = []calls.Extension{
		{ID: "1", Number: "201", Name: "Alice Example", Devices: []calls.Device{{ID: "a1"}}},
		{ID: "2", Number: "202", Name: "Bob Example", Devices: []calls.Device{{ID: "b1"}}},
		{ID: "3", Number: "203", Name: "Carol Example", Devices: []calls.Device{{ID: "c1"}}},
	}
	if zone != "" {
		s.Configure = func(_ *calls.PBX, c *astconf.Config) error {
			c.System.ToneZone = zone
			return nil
		}
	}
	s.RunInEngine = func(c *engine.Config) func(*engine.Engine) {
		dests := engine.NewDestinations(20 * time.Second)
		forwarding.Register(dests, forwarding.Options{Source: src})
		dests.Register(callflows.Kind, rt)
		gr := &ringgroups.Runtime{Source: groups, PageAnswerTimeout: 10 * time.Second}
		gr.Register(dests)
		m.Register(dests)
		c.Destinations = dests
		c.Directory = m.Directory(gr.Directory(c.Directory))
		return func(eng *engine.Engine) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err := m.Attach(ctx, eng); err != nil {
				t.Fatal(err)
			}
			q := support(func(q *queues.Queue) { q.Agents = []queues.Agent{{ExtensionID: "2", Skill: 1, LoggedIn: true}} })
			if err := m.Load(ctx, queues.Snapshot{Queues: []queues.Queue{q}}); err != nil {
				t.Fatal(err)
			}
		}
	}
	pbx := calls.Start(t, s)
	t.Cleanup(rt.Wait)
	files := map[string][]byte{}
	for _, hz := range speaker.Frequencies() {
		files[fmt.Sprintf("neopbx/flow-test/%d.wav", int(hz))] = sandbox.ToneWAV([]float64{hz}, 4*time.Second)
	}
	must(t, pbx.Asterisk.Put(pbx.Context(), sandbox.Upload{Dir: "/var/lib", Files: files}))
	return pbx
}

// keyOne calls the flow from outside and presses 1 after the menu.
func keyOne(t *testing.T, pbx *calls.PBX) (*phonefarm.Phone, *phonefarm.Call) {
	t.Helper()
	ctx := pbx.WaitRegistered()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	out, err := outside.Dial(ctx, flowDID)
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	must(t, out.Hears(ctx, flowMenuTone))
	must(t, out.SendDTMF(ctx, "1"))
	return outside, out
}

// hearsRinging waits for the ringing tone, which plays for a second in
// every five in Germany's cadence.
func hearsRinging(t *testing.T, out *phonefarm.Call, freq float64, what string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
	defer cancel()
	if err := out.Hears(ctx, freq); err != nil {
		t.Fatalf("%s: the caller does not hear the ringing tone (%.0f Hz): %v", what, freq, err)
	}
}

// A caller a flow answered and put through somewhere that rings hears the
// ringing tone of the server's tone zone while it rings, and the person
// alone once they answer: to an extension (rung by its status, as
// in production), to a ring group, and on to the extension bob's rule
// forwards to when bob does not answer.
func TestAnAnsweredCallerHearsTheRingingTone(t *testing.T) {
	t.Parallel()
	toCarol := func(p *forwarding.Profile) {
		p.NoAnswerSeconds = 4
		carol := &forwarding.Target{Kind: calling.KindExtension, ID: "3"}
		p.Forward.NoAnswer.Internal, p.Forward.NoAnswer.External = carol, carol
	}
	for _, c := range []struct {
		name    string
		dest    calling.Destination
		forward func(*forwarding.Profile)
		answer  string
	}{
		{"extension", calling.Destination{Kind: calling.KindExtension, ID: "2"}, nil, "b1"},
		{"ring group", calling.Destination{Kind: ringgroups.KindRingGroup, ID: "g1"}, nil, "b1"},
		{"forwarded after the flow", calling.Destination{Kind: calling.KindExtension, ID: "2"}, toCarol, "c1"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			pbx := putThrough(t, c.dest, c.forward, "")
			freq := ringFreq(t, "de")
			_, out := keyOne(t, pbx)
			ctx := pbx.Context()
			in, err := pbx.Phone(c.answer).WaitCall(ctx)
			must(t, err)
			must(t, in.Ring(ctx))
			hearsRinging(t, out, freq, c.name)
			must(t, in.Answer(ctx))
			must(t, out.HearsOnly(ctx, pbx.Phone(c.answer).Tone()))
			must(t, out.Hangup(ctx))
			pbx.AssertIdle(ctx)
		})
	}
}

// A queue plays its music: no ringing tone on top of it.
func TestAQueuesCallerHearsMusicAndNoRingingTone(t *testing.T) {
	t.Parallel()
	pbx := putThrough(t, calling.Destination{Kind: queues.Kind, ID: "q1"}, nil, "")
	_, out := keyOne(t, pbx)
	ctx := pbx.Context()
	in, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, in.Ring(ctx))
	must(t, out.HearsOtherAudio(ctx))
	short, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	if out.Hears(short, ringFreq(t, "de")) == nil {
		t.Fatal("the queue's caller hears the ringing tone over the music")
	}
	must(t, in.Answer(ctx))
	must(t, out.HearsOnly(ctx, pbx.Phone("b1").Tone()))
	must(t, out.Hangup(ctx))
	pbx.AssertIdle(ctx)
}

// The tone follows the server's tone zone: North America's ringing tone.
func TestTheRingingToneFollowsTheToneZone(t *testing.T) {
	t.Parallel()
	pbx := putThrough(t, calling.Destination{Kind: calling.KindExtension, ID: "2"}, nil, "us")
	freq := ringFreq(t, "us")
	_, out := keyOne(t, pbx)
	ctx := pbx.Context()
	in, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, in.Ring(ctx))
	hearsRinging(t, out, freq, "zone us")
	must(t, out.Hangup(ctx))
	must(t, in.WaitEnded(ctx))
	pbx.AssertIdle(ctx)
}

// A server restart while the phone rings: once the phone answers after
// it, the caller hears the person, not a tone left on the line.
func TestTheRingingToneStopsAfterARestart(t *testing.T) {
	t.Parallel()
	pbx := putThrough(t, calling.Destination{Kind: calling.KindExtension, ID: "2"}, nil, "")
	freq := ringFreq(t, "de")
	_, out := keyOne(t, pbx)
	ctx := pbx.Context()
	in, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, in.Ring(ctx))
	hearsRinging(t, out, freq, "before the restart")
	pbx.StopEngine()
	pbx.StartEngine()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	time.Sleep(2 * time.Second)
	must(t, in.Answer(ctx))
	must(t, out.HearsOnly(ctx, pbx.Phone("b1").Tone()))
	must(t, out.Hangup(ctx))
	pbx.AssertIdle(ctx)
}

// A caller a voice menu answered, who picks an extension, hears the
// ringing tone while it rings and the person once they answer.
func TestAMenusCallerHearsTheRingingTone(t *testing.T) {
	t.Parallel()
	pbx := startIVR(t, ivrSetup(menuStore{1: salesMenu()}, nil))
	ctx := pbx.WaitRegistered()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	out, err := outside.Dial(ctx, carriersim.RegistrationDID(1))
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	must(t, out.Hears(ctx, greetingTone))
	must(t, out.SendDTMF(ctx, "1"))
	in, err := pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, in.Ring(ctx))
	hearsRinging(t, out, ringFreq(t, "de"), "menu")
	must(t, in.Answer(ctx))
	must(t, out.HearsOnly(ctx, pbx.Phone("b1").Tone()))
	must(t, out.Hangup(ctx))
	pbx.AssertIdle(ctx)
}
