//go:build calls

package calls_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
)

// The real Asterisk sends a door's code to the station alone, as telephone
// events or SIP INFO, when a listed person presses the door's key or asks
// through the API: nothing anybody presses reaches the station, a person
// who is not listed opens nothing, and the recording of the call holds
// silence while the code goes out (#1197).
func TestADoorStationGetsItsCodeFromTheEngineAlone(t *testing.T) {
	t.Parallel()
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
				longest := 0
				for _, q := range silences(ch) {
					longest = max(longest, q)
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

// With the server down a door station still rings as the fallback of inbound
// calls and still calls the emergency services, and both sides talk. Nothing
// the other side presses reaches the station, as telephone events or as SIP
// INFO, so nobody opens the door from such a call (#2783). The other phone
// of the fallback gets the keys as ever.
func TestWithTheServerDownNoKeyReachesADoorStation(t *testing.T) {
	t.Parallel()
	for _, tones := range []string{"rfc4733", "info"} {
		t.Run(tones, func(t *testing.T) {
			t.Parallel()
			const code = "7391"
			pbx := calls.Start(t, calls.Setup{
				Extensions: []calls.Extension{
					{ID: "1", Number: "201", Name: "Alice", Devices: []calls.Device{{ID: "a1"}}},
					{ID: "2", Number: "211", Name: "Front door", Devices: []calls.Device{{ID: "d1"}}},
				},
				Carrier:  &carriersim.Options{Phones: []carriersim.Phone{{User: "outside"}, {User: "operator"}, {User: "mobile"}}, EmergencyOperator: "operator"},
				Fallback: []string{"a1", "d1"},
				Configure: func(_ *calls.PBX, c *astconf.Config) error {
					for i := range c.Devices {
						if c.Devices[i].ID == "d1" {
							c.Devices[i].DTMF, c.Devices[i].DoorStation = tones, true
						}
					}
					if tones == "info" {
						// With an outside number too, which has a handler of
						// its own (FailsafeLoopContext)
						c.InboundFallback.Number, c.InboundFallback.TrunkID, c.InboundFallback.Mark = carriersim.PhoneNumber(3), calls.TrunkAddress, "40718263955104827361"
					}
					return nil
				},
			})
			ctx := pbx.Context()
			outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
			must(t, err)
			operator, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "operator")
			must(t, err)
			_, err = pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "mobile")
			must(t, err)
			alice, station := pbx.Phone("a1"), pbx.Phone("d1")
			pbx.StopEngine()

			inbound := func(answers, other *phonefarm.Phone) (out, in *phonefarm.Call) {
				out, err := outside.Dial(ctx, carriersim.AddressDID(0))
				must(t, err)
				in, err = answers.WaitCall(ctx)
				must(t, err)
				quiet, err := other.WaitCall(ctx)
				must(t, err)
				must(t, in.Answer(ctx))
				must(t, quiet.WaitEnded(ctx))
				must(t, out.HearsOnly(ctx, answers.Tone()))
				must(t, in.HearsOnly(ctx, outside.Tone()))
				must(t, out.SendDTMF(ctx, code))
				return out, in
			}
			out, in := inbound(alice, station)
			must(t, in.WaitDTMF(ctx, code))
			must(t, out.Hangup(ctx))
			must(t, in.WaitEnded(ctx))

			out, in = inbound(station, alice)
			time.Sleep(2500 * time.Millisecond)
			if got := in.DTMF(); got != "" {
				t.Errorf("a caller from outside reached the station with %q", got)
			}
			// Both still talk,
			must(t, out.HearsOnly(ctx, station.Tone()))
			must(t, in.HearsOnly(ctx, outside.Tone()))
			must(t, out.Hangup(ctx))
			must(t, in.WaitEnded(ctx))

			help, err := station.Dial(ctx, "112")
			must(t, err)
			at, err := operator.WaitCall(ctx)
			must(t, err)
			must(t, at.Answer(ctx))
			must(t, help.HearsOnly(ctx, operator.Tone()))
			must(t, at.HearsOnly(ctx, station.Tone()))
			must(t, at.SendDTMF(ctx, code))
			time.Sleep(2500 * time.Millisecond)
			if got := help.DTMF(); got != "" {
				t.Errorf("the far end of an emergency call reached the station with %q", got)
			}
			must(t, help.HearsOnly(ctx, operator.Tone()))
			must(t, at.HearsOnly(ctx, station.Tone()))
			must(t, help.Hangup(ctx))
			must(t, at.WaitEnded(ctx))
			pbx.AssertIdle(ctx)
		})
	}
}

// The server stops during a call with a door station: the call goes on, and
// the keys of the other party stay away from the station as before. Alice
// cannot put a caller from outside through to the station then either.
func TestACallWithADoorStationThatOutlivesTheServerPassesNoKeys(t *testing.T) {
	t.Parallel()
	const code = "7391"
	pbx := calls.Start(t, calls.Setup{
		Extensions: []calls.Extension{
			{ID: "1", Number: "201", Name: "Alice", Devices: []calls.Device{{ID: "a1"}}},
			{ID: "2", Number: "211", Name: "Front door", Devices: []calls.Device{{ID: "d1"}}},
		},
		Carrier:  &carriersim.Options{Phones: []carriersim.Phone{{User: "outside"}}},
		Fallback: []string{"a1"},
		Engine: func(_ *calls.PBX, c *engine.Config) {
			c.Doors = func(ext string) (engine.Door, bool) {
				return engine.Door{ExtensionID: "2", Code: code, Key: "#", People: map[string]bool{"1": true}}, ext == "2"
			}
		},
	})
	ctx := pbx.Context()
	outside, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	alice, station := pbx.Phone("a1"), pbx.Phone("d1")
	bell, err := station.Dial(ctx, "201")
	must(t, err)
	in, err := alice.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, bell.HearsOnly(ctx, alice.Tone()))
	pbx.StopEngine()
	must(t, in.SendDTMF(ctx, code+"#"))
	time.Sleep(2500 * time.Millisecond)
	must(t, bell.HearsOnly(ctx, alice.Tone()))

	out, err := outside.Dial(ctx, carriersim.AddressDID(0))
	must(t, err)
	second, err := alice.WaitCall(ctx)
	must(t, err)
	must(t, second.Answer(ctx))
	must(t, out.Hears(ctx, alice.Tone()))
	// Asterisk ends the caller's call. What it tells Alice's phone doesn't show
	// that: 500 or, when it notices a moment later, 200
	listening, stop := context.WithTimeout(ctx, 4*time.Second)
	defer stop()
	var ears sync.WaitGroup
	ears.Go(func() {
		if out.Hears(listening, station.Tone()) == nil {
			t.Error("the caller from outside hears the station with the server down")
		}
	})
	ears.Go(func() {
		if bell.Hears(listening, outside.Tone()) == nil {
			t.Error("the station hears the caller from outside with the server down")
		}
	})
	must(t, second.AttendedTransfer(ctx, in))
	status, err := second.WaitTransferResult(ctx)
	must(t, err)
	t.Logf("the transfer ended with %d", status)
	ears.Wait()
	must(t, out.WaitEnded(ctx))
	if got := bell.DTMF(); got != "" {
		t.Errorf("the station got %q with the server down", got)
	}
}

// silences are the silent stretches of a channel in tenths of a second, but
// for one at the end of the call, which is no pause.
func silences(ch []int16) (out []int) {
	quiet := 0
	for at := 0; at+800 <= len(ch)-8000; at += 800 {
		var loud int16
		for _, s := range ch[at : at+800] {
			loud = max(loud, s, -s)
		}
		if loud <= 200 {
			quiet++
			continue
		}
		if quiet > 0 {
			out = append(out, quiet)
		}
		quiet = 0
	}
	return out
}

// Alice puts the call on hold while the code goes out and opens the door
// again once she is back: the recording is silent both times, for as long as
// a code takes, and holds no tone of it. While she holds the call, neither
// her key nor the API opens the door.
func TestTheRecordingOfADoorCallOnHoldHoldsNoCode(t *testing.T) {
	t.Parallel()
	const code = "7391"
	pbx, svc := recordingPBXWith(t, []calls.Extension{
		{ID: "1", Number: "201", Name: "Alice", Devices: []calls.Device{{ID: "a1"}}},
		{ID: "2", Number: "211", Name: "Front door", Devices: []calls.Device{{ID: "d1"}}},
	}, []recording.RuleRow{{Name: "All", AppliesTo: recording.AppliesServer, Mode: recording.ModeAlways}}, nil, func(s *calls.Setup) {
		s.Engine = func(_ *calls.PBX, c *engine.Config) {
			c.Doors = func(ext string) (engine.Door, bool) {
				return engine.Door{ExtensionID: "2", Code: code, Key: "#", People: map[string]bool{"1": true}}, ext == "2"
			}
		}
	})
	ctx := pbx.Context()
	alice, station := pbx.Phone("a1"), pbx.Phone("d1")
	bell, err := station.Dial(ctx, "201")
	must(t, err)
	in, err := alice.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, bell.HearsOnly(ctx, alice.Tone()))
	waitSegment(t, pbx, "recording")
	talk(t, pbx, in, bell, alice.Tone(), station.Tone(), time.Second)

	must(t, in.SendDTMF(ctx, "#"))
	must(t, bell.WaitDTMF(ctx, code[:1]))
	must(t, in.Hold(ctx))
	must(t, bell.WaitDTMF(ctx, code))
	time.Sleep(3500 * time.Millisecond)
	if _, err := pbx.Engine().OpenDoor(ctx, "c1", "1"); !errors.Is(err, engine.ErrDoorOnHold) {
		t.Errorf("opened while the call is on hold: %v", err)
	}
	must(t, in.Resume(ctx))
	must(t, bell.HearsOnly(ctx, alice.Tone()))
	must(t, in.HearsOnly(ctx, station.Tone()))
	must(t, in.SendDTMF(ctx, "#"))
	must(t, bell.WaitDTMF(ctx, code+code))
	time.Sleep(2500 * time.Millisecond)
	must(t, in.HearsOnly(ctx, station.Tone()))
	must(t, in.Hangup(ctx))
	must(t, bell.WaitEnded(ctx))

	// The station talks all along, so its channel is silent for the codes alone
	var chs [2][]int16
	copy(chs[:], channels(t, svc, waitReady(t, svc, "c1")))
	found := false
	for i, ch := range chs {
		if !anyHeard(ch, station.Tone()) {
			continue
		}
		found = true
		long := 0
		for _, q := range silences(ch) {
			if q >= 14 {
				long++
			}
		}
		if long != 2 {
			t.Errorf("channel %d, the station's, has the silent stretches %v, want one per code", i, silences(ch))
		}
	}
	if !found {
		t.Error("no channel of the recording holds the station")
	}
	for i, ch := range chs {
		for _, f := range []float64{697, 770, 852, 1209, 1336, 1477} {
			if anyHeard(ch, f) {
				t.Errorf("channel %d of the recording holds a tone of %v Hz", i, f)
			}
		}
	}
	pbx.AssertIdle(ctx)
}

// Through the real Asterisk a phone outside opens the door only as the
// number a listed person sent the door on to, and only when the door lets
// it; a caller from outside who is put through never does, and nothing
// either of them presses reaches the station.
func TestAnOutsidePhoneOpensNoDoorThatDoesNotLetIt(t *testing.T) {
	t.Parallel()
	const code = "7391"
	var outside atomic.Bool
	setup := outsideSetup(nil)
	setup.Engine = func(_ *calls.PBX, c *engine.Config) {
		c.Doors = func(ext string) (engine.Door, bool) {
			return engine.Door{ExtensionID: "bob", Code: code, Key: "#", People: map[string]bool{"alice": true}, Outside: outside.Load()}, ext == "bob"
		}
	}
	pbx := calls.Start(t, setup)
	ctx := pbx.WaitRegistered()
	mobile, err := pbx.Carrier.RegisterPhone(ctx, pbx.Farm, "outside")
	must(t, err)
	alice, station := pbx.Phone("a1"), pbx.Phone("b1")

	bell, err := station.Dial(ctx, "201")
	must(t, err)
	in, err := alice.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, bell.HearsOnly(ctx, alice.Tone()))
	must(t, in.Transfer(ctx, carriersim.National(pbx.Carrier.Phones()[0].Number)))
	far, err := mobile.WaitCall(ctx)
	must(t, err)
	must(t, far.Answer(ctx))
	must(t, bell.HearsOnly(ctx, mobile.Tone()))
	must(t, far.SendDTMF(ctx, code+"#"))
	time.Sleep(2 * time.Second)
	if got := bell.DTMF(); got != "" {
		t.Fatalf("a phone outside reached the station with %q", got)
	}
	outside.Store(true)
	must(t, far.SendDTMF(ctx, "#"))
	must(t, bell.WaitDTMF(ctx, code))
	if got := bell.DTMF(); got != code {
		t.Errorf("the station got %q, want the code once", got)
	}
	must(t, far.Hangup(ctx))
	must(t, bell.WaitEnded(ctx))

	// The same phone calls Alice, who puts it through to the door
	out, err := mobile.Dial(ctx, carriersim.RegistrationDID(1))
	must(t, err)
	in, err = alice.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.HearsOnly(ctx, alice.Tone()))
	must(t, in.Transfer(ctx, "202"))
	at, err := station.WaitCall(ctx)
	must(t, err)
	must(t, at.Answer(ctx))
	must(t, out.HearsOnly(ctx, station.Tone()))
	must(t, out.SendDTMF(ctx, code+"#"))
	time.Sleep(2 * time.Second)
	if got := at.DTMF(); got != "" {
		t.Errorf("a caller from outside reached the station with %q", got)
	}
	must(t, out.Hangup(ctx))
	must(t, at.WaitEnded(ctx))
	pbx.AssertIdle(ctx)
}

// A conference room keeps keys from a door station in it, whether it passes
// them on to people or not, for those who were there before the station came
// and also when only one person is with it (#2768).
func TestKeysInARoomNeverReachADoorStation(t *testing.T) {
	t.Parallel()
	for name, passes := range map[string]bool{"a room that passes keys on": true, "an ordinary room": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			src := &roomSource{room: engine.ConferenceRoom{ID: "r1", Number: "800", Name: "Weekly call", Announce: engine.AnnounceNone, DTMFPassthrough: passes}}
			setup := conferenceSetup(src)
			rooms := setup.Engine
			setup.Engine = func(p *calls.PBX, c *engine.Config) {
				rooms(p, c)
				c.Doors = func(ext string) (engine.Door, bool) {
					return engine.Door{ExtensionID: "carol", Code: "7391", Key: "#", People: map[string]bool{"alice": true}}, ext == "carol"
				}
			}
			pbx := calls.Start(t, setup)
			ctx := pbx.Context()
			alice, station := pbx.Phone("a1"), pbx.Phone("c1")
			join := func(user string) *phonefarm.Call {
				c, err := pbx.Phone(user).Dial(ctx, "800")
				must(t, err)
				must(t, c.WaitAnswered(ctx))
				return c
			}
			a, b := join("a1"), join("b1")
			must(t, a.Hears(ctx, pbx.Phone("b1").Tone()))
			if passes {
				must(t, a.SendDTMF(ctx, "5"))
				must(t, b.WaitDTMF(ctx, "5"))
			}
			door := join("c1")
			must(t, door.Hears(ctx, alice.Tone()))
			must(t, a.Hears(ctx, station.Tone()))
			must(t, a.Hears(ctx, pbx.Phone("b1").Tone()))
			must(t, a.SendDTMF(ctx, "7394"))
			// Alone with the station
			must(t, b.Hangup(ctx))
			must(t, waitState(ctx, src, func(s engine.ConferenceState) bool { return len(s.Members) == 2 }))
			must(t, a.Hears(ctx, station.Tone()))
			must(t, a.SendDTMF(ctx, "7394"))
			time.Sleep(time.Second)
			if got := door.DTMF(); got != "" {
				t.Errorf("keys pressed in the room reached the door station: %q", got)
			}
			must(t, door.Hangup(ctx))
			b = join("b1")
			// An answered call may not be in the room yet
			must(t, b.Hears(ctx, alice.Tone()))
			if passes {
				must(t, a.SendDTMF(ctx, "6"))
				must(t, b.WaitDTMF(ctx, "6"))
			}
			must(t, a.Hangup(ctx))
			must(t, b.Hangup(ctx))
			pbx.AssertIdle(ctx)
		})
	}
}
