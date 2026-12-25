//go:build calls

package calls_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/calls"
	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// The times without media of the web device in this test. A browser has 45
// and 300 seconds (astconf.WebRTCRTPTimeoutSeconds).
const (
	webTimeout     = 5 * time.Second
	webTimeoutHold = 40 * time.Second
)

// A web phone that sends nothing while it holds: a call that is resumed
// after longer than the time without media goes on, also when its audio
// takes a moment to come back; one whose phone is gone after the resume ends
// as fast as one that was never held; and one that stays on hold ends only
// after the longer time for a hold (#3016).
func TestAWebCallsTimeWithoutAudioCountsFromTheResume(t *testing.T) {
	t.Parallel()
	exts := []calls.Extension{{ID: "web", Number: "201", Name: "Web Example", Devices: []calls.Device{{ID: "w1", WebRTC: true, FarmPhone: true}}}}
	for i := range 5 {
		exts = append(exts, calls.Extension{ID: fmt.Sprintf("desk%d", i), Number: fmt.Sprint(202 + i), Name: fmt.Sprintf("Desk %d", i),
			Devices: []calls.Device{{ID: fmt.Sprintf("d%d", i)}}})
	}
	pbx := calls.Start(t, calls.Setup{Extensions: exts, PhoneTimeout: 100 * time.Second, Uploads: []sandbox.Upload{{Dir: sandbox.ConfigDir,
		Files: map[string][]byte{"custom/pjsip_web_timeout.conf": fmt.Appendf(nil, "[%s](+type=endpoint)\nrtp_timeout = %d\nrtp_timeout_hold = %d\n",
			astconf.DeviceEndpoint("w1"), int(webTimeout.Seconds()), int(webTimeoutHold.Seconds()))}}}})
	ctx, cancel := context.WithTimeout(pbx.Context(), 100*time.Second)
	defer cancel()
	web := pbx.Phone("w1")

	var wg sync.WaitGroup
	check := func(name string, i int, run func(out, in *phonefarm.Call) error) {
		desk := pbx.Phone(fmt.Sprintf("d%d", i))
		out, err := web.Dial(ctx, fmt.Sprint(202+i))
		must(t, err)
		in, err := desk.WaitCall(ctx)
		must(t, err)
		must(t, in.Answer(ctx))
		must(t, out.HearsOnly(ctx, desk.Tone()))
		wg.Go(func() {
			if err := run(out, in); err != nil {
				t.Errorf("%s: %v", name, err)
			}
		})
	}

	// Three calls, so that Asterisk looks at one of them between the resume
	// and the first audio after it
	for i, hold := range []time.Duration{17 * time.Second, 18500 * time.Millisecond, 20 * time.Second} {
		check(fmt.Sprintf("held for %s", hold), i, func(out, in *phonefarm.Call) error {
			if err := out.Hold(ctx); err != nil {
				return err
			}
			time.Sleep(hold)
			out.PauseRTP(true)
			if err := out.Resume(ctx); err != nil {
				return err
			}
			time.Sleep(webTimeout - 2*time.Second)
			out.PauseRTP(false)
			time.Sleep(2 * webTimeout)
			if err := in.HearsOnly(ctx, web.Tone()); err != nil {
				return err
			}
			return in.Hangup(ctx)
		})
	}
	check("gone after the resume", 3, func(out, in *phonefarm.Call) error {
		if err := out.Hold(ctx); err != nil {
			return err
		}
		time.Sleep(webTimeout + 3*time.Second) // Asterisk looked at it on hold
		if err := out.Resume(ctx); err != nil {
			return err
		}
		out.PauseRTP(true)
		start := time.Now()
		if err := in.WaitEnded(ctx); err != nil {
			return err
		}
		took := time.Since(start)
		if took < webTimeout-2*time.Second || took > 2*webTimeout+2*time.Second {
			return fmt.Errorf("ended after %s", took)
		}
		t.Logf("gone after the resume: ended after %s", took)
		return nil
	})
	check("stays on hold", 4, func(out, in *phonefarm.Call) error {
		if err := out.Hold(ctx); err != nil {
			return err
		}
		start := time.Now()
		if err := in.WaitEnded(ctx); err != nil {
			return err
		}
		took := time.Since(start)
		if took < webTimeoutHold-3*time.Second || took > webTimeoutHold+webTimeout+5*time.Second {
			return fmt.Errorf("ended after %s", took)
		}
		t.Logf("on hold: ended after %s", took)
		return nil
	})
	wg.Wait()
	pbx.AssertIdle(ctx)
}
