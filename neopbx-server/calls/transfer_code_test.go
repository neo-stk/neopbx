//go:build calls

package calls_test

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
)

func withTransferCode(code string) *engine.Features {
	f := engine.DefaultFeatures()
	f.TransferCode = code
	return &f
}

// An attended transfer with the keys alone, as each kind of phone sends them: as events, by
// SIP INFO and in the sound, where the device is set to it. Bob presses #, dials Carol and
// talks to her, apart from Alice. When he hangs up, Alice and Carol talk and see each other.
func TestATransferWithTheCodeByKeysOfEachKind(t *testing.T) {
	t.Parallel()
	for name, send := range map[string]func(*phonefarm.Call, context.Context, string) error{
		"rfc4733": (*phonefarm.Call).SendDTMF, "info": (*phonefarm.Call).SendDTMFInfo, "inband": (*phonefarm.Call).SendDTMFInband} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pbx := calls.Start(t, calls.Setup{Extensions: aliceBobCarol(), Features: withTransferCode("#"), PhoneTimeout: 40 * time.Second,
				Configure: func(_ *calls.PBX, cfg *astconf.Config) error {
					for i := range cfg.Devices {
						if cfg.Devices[i].ID == "b1" {
							cfg.Devices[i].DTMF = name
						}
					}
					return nil
				}})
			ctx := pbx.Context()
			out, in := answered(t, pbx)
			a1, b1, c1 := pbx.Phone("a1"), pbx.Phone("b1"), pbx.Phone("c1")
			must(t, out.HearsOnly(ctx, b1.Tone()))
			press := func(keys string) {
				t.Helper()
				must(t, send(in, ctx, keys))
			}
			press("#")
			must(t, in.HearsOtherAudio(ctx)) // the dial tone
			press("203#")
			target, err := c1.WaitCall(ctx)
			must(t, err)
			if got := target.Remote(); got.User != "202" {
				t.Errorf("carol's phone shows %+v, want bob", got)
			}
			must(t, target.Answer(ctx))
			must(t, in.HearsOnly(ctx, c1.Tone()))
			must(t, target.HearsOnly(ctx, b1.Tone()))
			must(t, in.Hangup(ctx))
			must(t, out.HearsOnly(ctx, c1.Tone()))
			must(t, target.HearsOnly(ctx, a1.Tone()))
			must(t, out.WaitIdentity(ctx, "203"))
			must(t, target.WaitIdentity(ctx, "201"))
			if got := out.DTMF() + target.DTMF(); got != "" {
				t.Errorf("the others got the keys %q", got)
			}
			must(t, out.Hangup(ctx))
			rec, err := pbx.WaitEnded(ctx, "c1")
			must(t, err)
			wantSegments(t, rec, "ring:bob:answered", "talk:bob:held", "hold:bob:transferred", "talk:carol:answered")
			pbx.AssertIdle(ctx)
		})
	}
}

// Keys beside the code reach the other side, and * brings the caller back.
func TestTheTransferCodeLeavesOtherKeysAlone(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{Extensions: aliceBobCarol(), Features: withTransferCode("**9")})
	ctx := pbx.Context()
	out, in := answered(t, pbx)
	b1 := pbx.Phone("b1")
	must(t, in.SendDTMF(ctx, "1*2#*"))
	must(t, out.WaitDTMF(ctx, "1*2#*"))
	must(t, out.HearsOnly(ctx, b1.Tone()))
	must(t, in.SendDTMF(ctx, "**9"))
	must(t, in.HearsOtherAudio(ctx))
	must(t, in.SendDTMF(ctx, "*"))
	must(t, out.HearsOnly(ctx, b1.Tone()))
	must(t, in.HearsOnly(ctx, pbx.Phone("a1").Tone()))
	if got := out.DTMF(); got != "1*2#*" {
		t.Errorf("alice got the keys %q", got)
	}
	must(t, out.Hangup(ctx))
	_, err := pbx.WaitEnded(ctx, "c1")
	must(t, err)
	pbx.AssertIdle(ctx)
}

// The server restarts while Bob asks Carol: the caller is back with him.
func TestARestartWhileBobAsksCarolBringsTheCallerBack(t *testing.T) {
	t.Parallel()
	pbx := calls.Start(t, calls.Setup{Extensions: aliceBobCarol(), Features: withTransferCode("#"), PhoneTimeout: 40 * time.Second})
	ctx := pbx.Context()
	out, in := answered(t, pbx)
	b1, c1 := pbx.Phone("b1"), pbx.Phone("c1")
	must(t, in.SendDTMF(ctx, "#203#"))
	target, err := c1.WaitCall(ctx)
	must(t, err)
	must(t, target.Answer(ctx))
	must(t, in.HearsOnly(ctx, c1.Tone()))
	pbx.StopEngine()
	pbx.StartEngine()
	must(t, target.WaitEnded(ctx))
	must(t, out.HearsOnly(ctx, b1.Tone()))
	must(t, in.HearsOnly(ctx, pbx.Phone("a1").Tone()))
	must(t, in.SendDTMF(ctx, "#"))
	must(t, in.HearsOtherAudio(ctx))
	must(t, out.Hangup(ctx))
	must(t, in.WaitEnded(ctx))
	_, err = pbx.WaitEnded(ctx, "c1")
	must(t, err)
	pbx.AssertIdle(ctx)
}

// A recording holds nothing of what Bob says to Carol: he sounds different while he asks her,
// and that is in no channel of the file. It goes on once Alice is back.
func TestARecordingHoldsNothingOfWhatBobAsksCarol(t *testing.T) {
	t.Parallel()
	pbx, svc := recordingPBXWith(t, []calls.Extension{
		{ID: "1", Number: "201", Name: "Alice", Devices: []calls.Device{{ID: "a1"}}},
		{ID: "2", Number: "202", Name: "Bob", Devices: []calls.Device{{ID: "b1"}}},
		{ID: "3", Number: "203", Name: "Carol", Devices: []calls.Device{{ID: "c1"}}},
	}, []recording.RuleRow{{Name: "All", AppliesTo: recording.AppliesServer, Mode: recording.ModeAlways}}, nil, func(s *calls.Setup) {
		s.Features, s.PhoneTimeout = withTransferCode("#"), 40*time.Second
	})
	ctx := pbx.Context()
	alice, bob, carol := pbx.Phone("a1"), pbx.Phone("b1"), pbx.Phone("c1")
	out, err := alice.Dial(ctx, "202")
	must(t, err)
	in, err := bob.WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	must(t, out.HearsOnly(ctx, bob.Tone()))
	talk(t, pbx, out, in, alice.Tone(), bob.Tone(), 2*time.Second)
	must(t, in.SendDTMF(ctx, "#"))
	must(t, in.HearsOtherAudio(ctx))
	const asks = 2600
	in.SetTone(asks)
	must(t, in.SendDTMF(ctx, "203#"))
	target, err := carol.WaitCall(ctx)
	must(t, err)
	must(t, target.Answer(ctx))
	must(t, target.HearsOnly(ctx, asks))
	time.Sleep(3 * time.Second)
	in.SetTone(bob.Tone())
	must(t, target.HearsOnly(ctx, bob.Tone()))
	must(t, in.SendDTMF(ctx, "*"))
	must(t, out.HearsOnly(ctx, bob.Tone()))
	talk(t, pbx, out, in, alice.Tone(), bob.Tone(), 2*time.Second)
	must(t, out.Hangup(ctx))
	_, err = pbx.WaitEnded(ctx, "c1")
	must(t, err)
	r := waitReady(t, svc, "c1")
	ch := channels(t, svc, r)
	for i, tone := range []float64{alice.Tone(), bob.Tone()} {
		if !heard(ch[i][:8000], tone) || !heard(ch[i][len(ch[i])-8000:], tone) {
			t.Errorf("channel %d lacks its party at the beginning or the end", i)
		}
		if anyHeard(ch[i], asks) || anyHeard(ch[i], carol.Tone()) {
			t.Errorf("channel %d holds what Bob asked Carol", i)
		}
	}
	if len(ch[1]) < 7*8000 {
		t.Errorf("the file has %d samples: the time of the question is missing", len(ch[1]))
	}
	pbx.AssertIdle(pbx.Context())
}
