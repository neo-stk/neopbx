//go:build calls

package calls_test

import (
	"context"
	"math"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/audio"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/music"
)

// lobbyHz is the tone of the uploaded class: no tone of the phone farm and
// not in the default class's chord, so the other side hears which class
// plays.
const lobbyHz = 1000

// An upload converted the way the music routes do it plays as the class
// of the phone that holds, not the default class.
func TestHoldPlaysTheUploadedClassOfTheHoldingPhone(t *testing.T) {
	t.Parallel()
	const rate = 16000
	tone := make([]float64, 4*rate)
	for i := range tone {
		tone[i] = 0.4 * math.Sin(2*math.Pi*lobbyHz*float64(i)/rate)
	}
	enc, err := music.Convert(context.Background(), audio.WAV(audio.Signal{Rate: rate, Samples: tone}))
	must(t, err)
	files := map[string][]byte{}
	for format, data := range enc.Files {
		files["neopbx/moh/class-1/001-lobby."+format] = data
	}
	pbx := calls.Start(t, calls.Setup{
		Extensions: aliceAndBob(),
		Uploads:    []sandbox.Upload{{Dir: "/var/lib", Files: files}},
		Configure: func(p *calls.PBX, cfg *astconf.Config) error {
			cfg.MusicOnHold = append(cfg.MusicOnHold, astconf.MusicOnHoldClass{Name: "lobby", Directory: "/var/lib/neopbx/moh/class-1", Sort: "alpha"})
			for i := range cfg.Devices {
				if cfg.Devices[i].ID == "a1" {
					cfg.Devices[i].MusicOnHold = "lobby"
				}
			}
			return nil
		},
	})
	ctx := pbx.Context()
	out, in := answered(t, pbx)
	must(t, out.Hold(ctx))
	must(t, in.Hears(ctx, lobbyHz))
	must(t, out.Resume(ctx))
	must(t, in.HearsOnly(ctx, pbx.Phone("a1").Tone()))
	must(t, in.Hangup(ctx))
	must(t, out.WaitEnded(ctx))
	_, err = pbx.WaitEnded(ctx, "c1")
	must(t, err)
	pbx.AssertIdle(ctx)
}

// A device that cannot meet a required media setting is held to emergency
// calls (package mediaconf): its endpoint sits in the failsafe's context,
// so an emergency call still reaches the emergency services and every
// other number is refused, with the engine running.
func TestDeviceHeldToEmergencyCallsStillReachesTheEmergencySink(t *testing.T) {
	t.Parallel()
	setup := outsideSetup(nil)
	setup.Extensions[0].Devices[0].EmergencyCallerID = aliceEmergencyCallerID
	setup.Configure = func(p *calls.PBX, cfg *astconf.Config) error {
		for i := range cfg.Devices {
			if cfg.Devices[i].ID == "a1" {
				cfg.Devices[i].EmergencyOnly = true
			}
		}
		return nil
	}
	pbx := calls.Start(t, setup)
	ctx := pbx.Context()
	a1 := pbx.Phone("a1")
	refused, err := a1.Dial(ctx, "202")
	must(t, err)
	if code, err := refused.WaitFailed(ctx); err != nil || code < 400 {
		t.Fatalf("a call to an extension: %d %v", code, err)
	}
	out, err := a1.Dial(ctx, "112")
	must(t, err)
	must(t, out.WaitAnswered(ctx))
	sim, err := pbx.Carrier.WaitRecord(ctx, func(r carriersim.Record) bool { return r.Emergency() })
	must(t, err)
	if sim.Number != "112" || sim.CallerNumber != aliceEmergencyCallerID {
		t.Errorf("the emergency sink saw %+v", sim)
	}
	must(t, out.HearsOnly(ctx, carriersim.EmergencyTone))
	must(t, out.Hangup(ctx))
	// Neither call entered the engine: no journal record.
	if recs := pbx.Journal.All(); len(recs) != 0 {
		t.Errorf("the engine saw %d calls", len(recs))
	}
	pbx.AssertIdle(ctx)
}
