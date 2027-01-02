//go:build calls

package calls_test

import (
	"context"
	"math"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/ari"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
)

// keepsTime says of the Asterisk that runs what the server knows from its build.
func keepsTime(port any) func() bool {
	return func() bool {
		client, ok := port.(interface {
			Info(context.Context) (ari.Info, error)
		})
		if !ok {
			return false
		}
		ctx, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		info, err := client.Info(ctx)
		return err == nil && pbx.ParseAsteriskBuild("Asterisk built by "+info.BuildUser+" @ here").Level >= pbx.LevelRecorderTime
	}
}

// lateStop hands the stop of a recording to Asterisk late. onStop runs as it is
// asked for: what is said from then on must not be in the file.
type lateStop struct {
	asterisk.Port
	onStop func()
}

func (p lateStop) StopRecording(ctx context.Context, name string) error {
	p.onStop()
	time.Sleep(1500 * time.Millisecond)
	return p.Port.StopRecording(context.WithoutCancel(ctx), name)
}

// firstStart notes when the first recording began at the latest: Asterisk has
// confirmed it.
type firstStart struct {
	asterisk.Port
	began *atomic.Int64
}

func (p firstStart) Record(ctx context.Context, req asterisk.RecordRequest) error {
	err := p.Port.Record(ctx, req)
	if err == nil {
		p.began.CompareAndSwap(0, time.Now().UnixNano())
	}
	return err
}

const (
	step = 40  // samples in 5 ms
	win  = 160 // samples in 20 ms
)

// from is when a tone begins in a file, -1 when it is not in it.
func from(samples []int16, freq float64) time.Duration {
	for i := 0; i+win <= len(samples); i += step {
		if share(samples[i:i+win], freq) > 0.25 {
			return time.Duration(i) * time.Second / 8000
		}
	}
	return -1
}

// tones is for how long a file holds the two tones of a key.
func tones(samples []int16, keys string) (d time.Duration) {
	low, high := map[rune]float64{}, map[rune]float64{}
	for i, k := range "123456789*0#" {
		low[k], high[k] = []float64{697, 770, 852, 941}[i/3], []float64{1209, 1336, 1477}[i%3]
	}
	for i := 0; i+win <= len(samples); i += win {
		for _, k := range keys {
			if share(samples[i:i+win], low[k]) > 0.05 && share(samples[i:i+win], high[k]) > 0.05 {
				d += 20 * time.Millisecond
				break
			}
		}
	}
	return d
}

// The tones Bob plays one after the other.
const (
	beforeKeys, afterKeys   = 2900, 2300
	inPause, afterPause     = 2500, 1900
	afterTheCut             = 2700
	cardNumber              = "4929123456789014"
	exact                   = 45 * time.Millisecond // a phone changes its tone every 20 ms, Asterisk mixes every 20
	keyTonesBeforeDetection = 20 * time.Millisecond // of a key in the audio, until Asterisk knows it for one
)

// The file of a mixed recording keeps the time of the call whatever keys are
// pressed on it: a pause is where the entry says, and nothing from after the
// stop is in it, also when Asterisk stops late. The keys reach the other person,
// and their tones are not in the file (#2996).
func TestAMixedRecordingKeepsItsTimeWhileKeysArePressed(t *testing.T) {
	phones := func(sends phonefarm.DTMFMode, codecs ...phonefarm.Codec) calls.Device {
		return calls.Device{Codecs: codecs, Configure: func(c *phonefarm.Config) { c.DTMF = sends }}
	}
	for _, tc := range []struct {
		name  string
		phone calls.Device
		mode  string // the endpoint's dtmf_mode
		keys  string
		held  time.Duration
		// start and stop: the key is held as the recording starts or stops.
		start, stop bool
	}{
		{name: "no keys", phone: phones(phonefarm.DTMFRFC4733)},
		{name: "a card number", phone: phones(phonefarm.DTMFRFC4733), keys: cardNumber},
		{name: "a card number in wideband", phone: phones(phonefarm.DTMFRFC4733, phonefarm.G722), keys: cardNumber},
		{name: "a card number with Opus", phone: phones(phonefarm.DTMFRFC4733, phonefarm.Opus), keys: cardNumber},
		{name: "a card number in the audio", phone: phones(phonefarm.DTMFInband), mode: "inband", keys: cardNumber},
		{name: "a card number as SIP INFO", phone: phones(phonefarm.DTMFInfo), mode: "info", keys: cardNumber},
		{name: "a key held for two seconds", phone: phones(phonefarm.DTMFRFC4733), keys: "5", held: 2 * time.Second},
		{name: "a key held as it starts", phone: phones(phonefarm.DTMFRFC4733), keys: "5", held: 2 * time.Second, start: true},
		{name: "a key held as it stops", phone: phones(phonefarm.DTMFRFC4733), keys: "5", held: 2 * time.Second, stop: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var bob *phonefarm.Call
			setup, svc := recordingRestartSetup(t, []recording.RuleRow{{Name: "All", AppliesTo: recording.AppliesServer, Mode: recording.ModeAlways, AllowControl: true}},
				func(s *recording.Settings) { s.Stereo = false })
			for i, x := range setup.Extensions {
				if x.Devices[0].ID == "a1" {
					tc.phone.ID = "a1"
					setup.Extensions[i].Devices = []calls.Device{tc.phone}
				}
				if x.Devices[0].ID == "b1" {
					setup.Extensions[i].Devices = []calls.Device{{ID: "b1", Codecs: tc.phone.Codecs}}
				}
			}
			setup.Configure = func(_ *calls.PBX, cfg *astconf.Config) error {
				for i := range cfg.Devices {
					if cfg.Devices[i].ID == "a1" {
						cfg.Devices[i].DTMF = tc.mode
					}
				}
				return nil
			}
			run := setup.RunInEngine
			setup.RunInEngine = func(cfg *engine.Config) func(*engine.Engine) {
				cfg.Asterisk = lateStop{cfg.Asterisk, func() { bob.SetTone(afterTheCut) }}
				return run(cfg)
			}
			phone := calls.Start(t, setup)
			phone.WaitRegistered()
			ctx, done := context.WithTimeout(context.Background(), time.Minute)
			defer done()
			alice, err := phone.Phone("a1").Dial(ctx, "202")
			must(t, err)
			bob, err = phone.Phone("b1").WaitCall(ctx)
			must(t, err)
			alice.Mute(true)
			bob.Mute(true)
			must(t, bob.Answer(ctx))
			pressed := make(chan error, 1)
			press := func() {
				if tc.held > 0 {
					pressed <- alice.HoldDTMF(ctx, tc.keys, tc.held)
				} else {
					pressed <- alice.SendDTMF(ctx, tc.keys)
				}
			}
			if tc.start {
				must(t, alice.WaitAnswered(ctx))
				go press()
			}
			waitSegment(t, phone, "recording")
			if tc.start {
				must(t, <-pressed)
			}
			time.Sleep(time.Second)
			said := map[float64]time.Time{}
			say := func(freq float64) {
				said[freq] = time.Now()
				bob.SetTone(freq)
				bob.Mute(false)
			}
			say(beforeKeys)
			time.Sleep(500 * time.Millisecond)
			if tc.keys != "" && !tc.start && !tc.stop {
				go press()
				must(t, <-pressed)
				must(t, bob.WaitDTMF(ctx, tc.keys))
				time.Sleep(300 * time.Millisecond)
			}
			say(afterKeys)
			time.Sleep(500 * time.Millisecond)
			control := func(action string) {
				_, err := svc().Control(ctx, phone.Engine().WithCall, "c1", action, setup.Extensions[0].ID, 0)
				must(t, err)
			}
			control(recording.ActionPause)
			say(inPause)
			time.Sleep(time.Second)
			bob.SetTone(afterPause)
			time.Sleep(200 * time.Millisecond) // until nothing of the pause is on its way
			control(recording.ActionResume)
			time.Sleep(700 * time.Millisecond)
			if tc.stop {
				go press()
				time.Sleep(time.Second)
			}
			control(recording.ActionStop)
			if tc.stop {
				must(t, <-pressed)
			}
			time.Sleep(2 * time.Second)
			must(t, alice.Hangup(ctx))
			must(t, bob.WaitEnded(ctx))
			r := waitReady(t, svc(), "c1")
			file := channels(t, svc(), r)
			if len(file) != 1 || len(r.Pauses) != 1 {
				t.Fatalf("recording %+v", r)
			}
			s := file[0]
			for freq, at := range said {
				if freq == inPause {
					continue
				}
				in, clock := from(s, freq), at.Sub(r.StartedAt.Time)
				t.Logf("%.0f Hz: said at %v, in the file at %v, %v later", freq, clock.Round(time.Millisecond), in, (in - clock).Round(time.Millisecond))
				if late := in - clock; in < 0 || late > 2*exact || late < -exact {
					t.Errorf("%.0f Hz is in the file at %v and was said at %v", freq, in, clock)
				}
			}
			p := r.Pauses[0]
			end := time.Duration(len(s)) * time.Second / 8000
			stopped := r.EndedAt.Sub(r.StartedAt.Time)
			t.Logf("the file ends at %v, the recording was stopped at %v; pause %+v, goes on at %v; tones of keys %v",
				end, stopped, p, from(s, afterPause), tones(s, tc.keys))
			if at := from(s, afterTheCut); at >= 0 {
				t.Errorf("the file holds what was said after the stop, from %v", at)
			}
			if short := stopped - end; short < 0 || short > 2*exact {
				t.Errorf("the file ends %v before the stop", short)
			}
			if from(s, inPause) >= 0 {
				t.Error("the file holds what was said in the pause")
			}
			if off := from(s, afterPause) - time.Duration(p.ToMS)*time.Millisecond; math.Abs(float64(off)) > float64(2*exact) {
				t.Errorf("it goes on %v after the end of the pause in the entry", off)
			}
			allowed := time.Duration(0)
			if tc.mode == "inband" {
				allowed = time.Duration(len(tc.keys)) * keyTonesBeforeDetection
			}
			if d := tones(s, tc.keys); d > allowed {
				t.Errorf("the file holds the tones of the keys for %v", d)
			}
			phone.AssertIdle(ctx)
		})
	}
}

// Somebody who missed the notice of a conference's recording comes back after
// others pressed keys the room passes on, and Asterisk stops late: nothing they
// say is in the file, and it holds the others up to then (#2996).
func TestAConferencesFileEndsBeforeWhoMissedTheNoticeSpeaksWhateverKeysWerePressed(t *testing.T) {
	t.Parallel()
	var began atomic.Int64
	r := openRecordedRoomWith(t, nil, func(setup *calls.Setup, room *engine.ConferenceRoom) {
		room.DTMFPassthrough = true
		run := setup.RunInEngine
		setup.RunInEngine = func(cfg *engine.Config) func(*engine.Engine) {
			cfg.Asterisk = firstStart{lateStop{cfg.Asterisk, func() {}}, &began}
			return run(cfg)
		}
	})
	r.missNotice()
	ctx := r.ctx
	time.Sleep(time.Second)
	must(t, r.alice.SendDTMF(ctx, cardNumber))
	time.Sleep(time.Second)
	back := time.Now()
	must(t, r.bob.Resume(ctx))
	must(t, r.alice.Hears(ctx, r.b1.Tone()))
	must(t, r.bob.Hears(ctx, noticeTone))
	must(t, waitState(ctx, r.src, func(s engine.ConferenceState) bool { return s.Recording.Recording }))
	time.Sleep(time.Second)
	must(t, r.bob.Hangup(ctx))
	must(t, r.alice.Hangup(ctx))
	rows, files := r.files(2)
	if at := from(files[0], r.b1.Tone()); at >= 0 {
		t.Errorf("the first file holds bob from %v on, who had not heard the notice", at)
	}
	length, clock := time.Duration(rows[0].DurationMS)*time.Millisecond, back.Sub(rows[0].StartedAt.Time)
	// The entry begins when the server asked for the file. Asterisk begins it
	// a moment later, and from then on nothing is missing
	starting := time.Unix(0, began.Load()).Sub(rows[0].StartedAt.Time)
	t.Logf("the first file lasts %v, bob came back after %v, Asterisk began within %v", length, clock, starting)
	if length < clock-starting-2*exact || length > clock+500*time.Millisecond {
		t.Errorf("the first file lasts %v, bob came back after %v and Asterisk began within %v", length, clock, starting)
	}
	if !anyHeard(files[0], r.a1.Tone()) || tones(files[0], cardNumber) > 0 {
		t.Errorf("the first file holds alice: %v, tones of keys: %v", anyHeard(files[0], r.a1.Tone()), tones(files[0], cardNumber))
	}
	r.pbx.AssertIdle(ctx)
}
