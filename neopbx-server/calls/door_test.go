//go:build calls

package calls_test

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
)

// The real Asterisk sends a door's code to the station alone, as telephone
// events or SIP INFO, when a listed person presses the door's key or asks
// through the API: nothing anybody presses reaches the station, a person
// who is not listed opens nothing, and the recording of the call holds
// silence while the code goes out (#1197).
func TestADoorStationGetsItsCodeFromTheEngineAlone(t *testing.T) {
	for _, tones := range []string{"rfc4733", "info"} {
		t.Run(tones, func(t *testing.T) {
			t.Parallel()
			const code = "7391"
			pbx, svc := recordingPBXWith(t, []calls.Extension{
				{ID: "1", Number: "201", Name: "Alice", Devices: []calls.Device{{ID: "a1"}}},
				{ID: "2", Number: "211", Name: "Front door", Devices: []calls.Device{{ID: "d1"}}},
				{ID: "3", Number: "203", Name: "Carol", Devices: []calls.Device{{ID: "c1"}}},
			}, []recording.RuleRow{{Name: "All", AppliesTo: recording.AppliesServer, Mode: recording.ModeAlways}}, nil, func(s *calls.Setup) {
				s.Engine = func(_ *calls.PBX, c *engine.Config) {
					c.Doors = func(ext string) (engine.Door, bool) {
						return engine.Door{ExtensionID: "2", Code: code, Key: "#", People: map[string]bool{"1": true}}, ext == "2"
					}
				}
				s.Configure = func(_ *calls.PBX, c *astconf.Config) error {
					for i := range c.Devices {
						if c.Devices[i].ID == "d1" {
							c.Devices[i].DTMF = tones
						}
					}
					return nil
				}
			})
			ctx := pbx.Context()
			alice, station, carol := pbx.Phone("a1"), pbx.Phone("d1"), pbx.Phone("c1")

			// Somebody rings at the door and Alice answers
			bell, err := station.Dial(ctx, "201")
			must(t, err)
			in, err := alice.WaitCall(ctx)
			must(t, err)
			must(t, in.Answer(ctx))
			must(t, bell.HearsOnly(ctx, alice.Tone()))
			waitSegment(t, pbx, "recording")
			talk(t, pbx, in, bell, alice.Tone(), station.Tone(), time.Second)
			must(t, in.SendDTMF(ctx, code))
			time.Sleep(500 * time.Millisecond)
			if got := bell.DTMF(); got != "" {
				t.Fatalf("what Alice pressed reached the station: %q", got)
			}
			must(t, in.SendDTMF(ctx, "#"))
			must(t, bell.WaitDTMF(ctx, code))
			// Alice's own phone hears no code, and both go on talking
			if got := in.DTMF(); got != "" {
				t.Errorf("Alice's phone got %q", got)
			}
			time.Sleep(2500 * time.Millisecond)
			must(t, bell.HearsOnly(ctx, alice.Tone()))
			must(t, in.HearsOnly(ctx, station.Tone()))
			if got := bell.DTMF(); got != code {
				t.Errorf("the station got %q, want the code once", got)
			}
			must(t, in.Hangup(ctx))
			must(t, bell.WaitEnded(ctx))

			// Both channels talk on either side of the code and are silent
			// while it went out; a tone pair in them would be a digit
			row := waitReady(t, svc, "c1")
			for i, ch := range channels(t, svc, row) {
				quiet, longest := 0, 0
				for at := 0; at+800 <= len(ch); at += 800 {
					var loud int16
					for _, s := range ch[at : at+800] {
						loud = max(loud, s, -s)
					}
					if quiet++; loud > 200 {
						quiet = 0
					}
					// The end of the call is no pause
					if at < len(ch)-8000 {
						longest = max(longest, quiet)
					}
				}
				// Four tones take 1.1 s; the silence is half a second longer
				if longest < 14 {
					t.Errorf("channel %d is silent for %d ms at most while the code of %s went out", i, longest*100, tones)
				}
				for _, f := range []float64{697, 770, 852, 1209, 1336, 1477} {
					if anyHeard(ch, f) {
						t.Errorf("channel %d of the recording holds a tone of %v Hz", i, f)
					}
				}
			}

			// Carol calls the door. She is not on the list
			out, err := carol.Dial(ctx, "211")
			must(t, err)
			at, err := station.WaitCall(ctx)
			must(t, err)
			must(t, at.Answer(ctx))
			must(t, out.HearsOnly(ctx, station.Tone()))
			must(t, out.SendDTMF(ctx, code+"#"))
			time.Sleep(1500 * time.Millisecond)
			if got := at.DTMF(); got != "" {
				t.Errorf("a person who is not listed reached the station with %q", got)
			}
			// She hands the call to Alice, who opens it through the API
			must(t, out.Transfer(ctx, "201"))
			taken, err := alice.WaitCall(ctx)
			must(t, err)
			must(t, taken.Answer(ctx))
			must(t, at.HearsOnly(ctx, alice.Tone()))
			if _, err := pbx.Engine().OpenDoor(ctx, "c2", "3"); err == nil {
				t.Error("Carol opened the door after she left the call")
			}
			if _, err := pbx.Engine().OpenDoor(ctx, "c2", "1"); err != nil {
				t.Fatal(err)
			}
			must(t, at.WaitDTMF(ctx, code))
			must(t, taken.Hangup(ctx))
			must(t, at.WaitEnded(ctx))
			pbx.AssertIdle(ctx)
		})
	}
}
