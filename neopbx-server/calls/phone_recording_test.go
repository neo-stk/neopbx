//go:build calls

package calls_test

import (
	"bytes"
	"context"
	"math"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/audio"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
	"github.com/neodeskapp/neopbx/neopbx-server/voicemail"
)

// Bob records a prompt by phone: his own phone rings, he answers and
// speaks, and what the console gets is what he said (#234).
func TestAPromptRecordedByPhoneIsWhatThePersonSaid(t *testing.T) {
	t.Parallel()
	o := startVoicemail(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	must(t, o.pbx.WaitOnline(ctx, "b1"))
	o.svc.SetCalls(o.pbx.Engine())

	take, err := o.svc.RequestTake(ctx, 7, o.bob)
	must(t, err)
	in, err := o.pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	state := func(want string) []byte {
		t.Helper()
		wait, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		for {
			now, wav, _ := o.svc.TakeOf(7)
			if now.ID == take.ID && now.State == want {
				return wav
			}
			select {
			case <-wait.Done():
				t.Fatalf("the recording is %+v, want %s", now, want)
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	state(voicemail.TakeRecording)
	time.Sleep(3 * time.Second) // he speaks: his phone's own tone
	must(t, in.SendDTMF(ctx, "#"))
	wav := state(voicemail.TakeReady)
	sig, err := audio.Read(wav, time.Minute)
	must(t, err)
	if d := float64(len(sig.Samples)) / float64(sig.Rate); d < 2 || d > 6 {
		t.Errorf("the recording is %.1f s long", d)
	}
	if !bytes.HasPrefix(wav, []byte("RIFF")) || !tonal(sig, o.pbx.Phone("b1").Tone()) {
		t.Error("the recording is not what the phone said")
	}
	must(t, in.WaitEnded(ctx))

	// A voicemail greeting recorded by phone keeps every second too
	b, err := voicemail.BoxOfExtension(ctx, o.db, o.bob)
	must(t, err)
	_, err = o.svc.RequestGreeting(ctx, b.ID, voicemail.GreetingBusy, 0, o.bob)
	must(t, err)
	in, err = o.pbx.Phone("b1").WaitCall(ctx)
	must(t, err)
	must(t, in.Answer(ctx))
	time.Sleep(3 * time.Second)
	must(t, in.SendDTMF(ctx, "#"))
	must(t, in.WaitEnded(ctx))
	g, err := voicemail.GetGreeting(ctx, o.db, b.ID, voicemail.GreetingBusy)
	must(t, err)
	if g.DurationMS < 2000 || g.DurationMS > 6000 {
		t.Errorf("the greeting is %d ms long", g.DurationMS)
	}
	o.pbx.AssertIdle(ctx)
}

// tonal reports whether hz is the loudest of the farm's tones in the middle
// of a signal.
func tonal(s audio.Signal, hz float64) bool {
	mid := s.Samples[len(s.Samples)/4 : len(s.Samples)*3/4]
	own := power(mid, s.Rate, hz)
	for _, other := range phonefarm.Tones {
		if other != hz && power(mid, s.Rate, other)*10 > own {
			return false
		}
	}
	return own > 0
}

// power is how much of hz a signal holds (Goertzel).
func power(samples []float64, rate int, hz float64) float64 {
	k := 2 * math.Cos(2*math.Pi*hz/float64(rate))
	var a, b float64
	for _, x := range samples {
		a, b = x+k*a-b, a
	}
	return a*a + b*b - k*a*b
}
