package main

// Steps of the Android emulator test that need the emulator itself (adb):
// ring-back, the route Android really uses, a call that stays up while the
// app is in the background, and incoming calls answered from the
// notification and from the locked screen. docs/mobile.md lists what the
// emulator cannot show and how to check it on a phone.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

const (
	ringbackHz = 425.0
	// A ring-back burst of 300 ms; its cadence is 1 s on, 4 s off.
	ringbackBlocks = 15
	// A ring tone heard for half a second.
	ringBlocks = 25
)

func (c *controlServer) addAndroidSteps(mux *http.ServeMux) {
	mux.HandleFunc("POST /step/ring-answer-b", c.ringAnswerB)
	mux.HandleFunc("POST /step/verify-route", c.verifyRoute)
	mux.HandleFunc("POST /step/background", c.background)
	mux.HandleFunc("POST /step/incoming-in-background", c.incomingInBackground)
	mux.HandleFunc("POST /step/hangup-from-notification", c.hangupFromNotification)
}

func fail(w http.ResponseWriter, step string, err error) {
	fmt.Printf("asterisk_test: %s failed: %v\n", step, err)
	writeJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("%s: %v", step, err)})
}

// ringAnswerB lets phone B ring for the app's outgoing call, checks that the
// app plays ring-back while it rings, then answers.
func (c *controlServer) ringAnswerB(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*stepTimeout)
	defer cancel()
	call, err := c.phoneB.WaitCall(ctx)
	if err != nil {
		fail(w, "ring-answer-b", fmt.Errorf("phone B wait call: %w", err))
		return
	}
	since := time.Now()
	if err := call.Ring(ctx); err != nil {
		fail(w, "ring-answer-b", err)
		return
	}
	ringCtx, ringCancel := context.WithTimeout(ctx, 12*time.Second)
	err = c.speaker.HearsToneBurst(ringCtx, since, ringbackHz, ringbackBlocks)
	ringCancel()
	sBlocks, sRate := speakerBlocks(c.speaker)
	c.audio.keep("ring-back", err == nil, party{name: "speaker", blocks: sBlocks, rate: sRate, want: ringbackHz})
	if err != nil {
		_ = call.Reject(ctx, 486)
		fail(w, "ring-answer-b", fmt.Errorf("no ring-back while phone B rings: %w", err))
		return
	}
	if err := call.Answer(ctx); err != nil {
		fail(w, "ring-answer-b", fmt.Errorf("phone B answer: %w", err))
		return
	}
	c.mu.Lock()
	c.activeCallB = call
	c.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// verifyRoute checks the device Android routes call audio to.
func (c *controlServer) verifyRoute(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Want string `json:"want"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	if err := waitRoute(ctx, in.Want); err != nil {
		fail(w, "verify-route", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func waitRoute(ctx context.Context, want string) error {
	var got, lines string
	for {
		kind, l, err := communicationDevice(ctx)
		if err == nil {
			got, lines = kind, l
			if kind == want {
				adbLog("communication device is %s (%s)", kind, lines)
				return nil
			}
		}
		if sleepCtx(ctx, 500*time.Millisecond) != nil {
			return fmt.Errorf("communication device is %q, want %q (dumpsys audio: %s)", got, want, lines)
		}
	}
}

// background leaves the app in every way a person does during a call and
// checks two-way audio after each: the home button, another app in front,
// the screen off, a minute in the background, the activity destroyed
// ("Don't keep activities"), and back.
func (c *controlServer) background(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Seconds int `json:"seconds"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	if in.Seconds <= 0 {
		in.Seconds = 60
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Duration(in.Seconds)*time.Second+4*time.Minute)
	defer cancel()
	// The app is brought back whatever happens: the test on the device
	// cannot draw frames while it is in the background.
	defer func() { _ = bringAppBack(context.Background()) }()

	check := func(what string) error {
		sctx, scancel := context.WithTimeout(ctx, stepTimeout)
		defer scancel()
		if err := c.checkTwoWay(sctx); err != nil {
			return fmt.Errorf("%s: %w", what, err)
		}
		adbLog("two-way audio %s", what)
		return nil
	}
	started := time.Now()
	steps := []struct {
		what string
		do   func(context.Context) error
	}{
		{"after the home button", pressHome},
		{"with another app in front", openOtherApp},
		{"with the screen off", screenOff},
	}
	for _, s := range steps {
		if err := s.do(ctx); err != nil {
			fail(w, "background", err)
			return
		}
		_ = sleepCtx(ctx, 2*time.Second)
		if err := check(s.what); err != nil {
			fail(w, "background", err)
			return
		}
	}
	locks, err := heldWakeLocks(ctx)
	if err != nil {
		fail(w, "background", err)
		return
	}
	if !hasPartialLock(locks) {
		fail(w, "background", fmt.Errorf("no partial wake lock of the app with the screen off during a call (held: %v)", locks))
		return
	}
	for time.Since(started) < time.Duration(in.Seconds)*time.Second {
		_ = sleepCtx(ctx, 15*time.Second)
		if err := check(fmt.Sprintf("after %d s in the background", int(time.Since(started).Seconds()))); err != nil {
			fail(w, "background", err)
			return
		}
	}
	if err := screenOn(ctx); err != nil {
		fail(w, "background", err)
		return
	}
	if err := bringAppBack(ctx); err != nil {
		fail(w, "background", err)
		return
	}
	if err := check("back in the app"); err != nil {
		fail(w, "background", err)
		return
	}
	// The activity destroyed while the call goes on, as Android does to a
	// background app it needs the memory of.
	if err := setFinishActivities(ctx, true); err != nil {
		fail(w, "background", err)
		return
	}
	err = func() error {
		defer func() { _ = setFinishActivities(context.Background(), false) }()
		if err := pressHome(ctx); err != nil {
			return err
		}
		_ = sleepCtx(ctx, 3*time.Second)
		return check("with the app's activity destroyed")
	}()
	if err != nil {
		fail(w, "background", err)
		return
	}
	if err := bringAppBack(ctx); err != nil {
		fail(w, "background", err)
		return
	}
	if err := check("back in the app after its activity was destroyed"); err != nil {
		fail(w, "background", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func hasPartialLock(locks []string) bool {
	for _, l := range locks {
		if strings.HasPrefix(l, "PARTIAL_WAKE_LOCK ") {
			return true
		}
	}
	return false
}

// incomingInBackground lets phone B call the app while another app is in
// front ("other-app") or the phone is locked with the screen off
// ("locked"), checks that it rings out loud, answers from the notification
// or the screen over the lock screen, and checks two-way audio.
func (c *controlServer) incomingInBackground(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Where  string `json:"where"`
		Target string `json:"target"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	if in.Target == "" {
		in.Target = "200"
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()
	defer func() {
		bg := context.Background()
		collapseShade(bg)
		_, _ = adbShell(bg, "cmd", "audio", "set-ringer-mode", "SILENT")
		_ = screenOn(bg)
		_ = bringAppBack(bg)
	}()

	if _, err := adbShell(ctx, "cmd", "audio", "set-ringer-mode", "NORMAL"); err != nil {
		fail(w, "incoming-in-background", err)
		return
	}
	switch in.Where {
	case "locked":
		if err := screenOff(ctx); err != nil {
			fail(w, "incoming-in-background", err)
			return
		}
	default:
		if err := openOtherApp(ctx); err != nil {
			fail(w, "incoming-in-background", err)
			return
		}
	}
	_ = sleepCtx(ctx, 2*time.Second)

	since := time.Now()
	done := c.dialFromB(in.Target)
	ringCtx, ringCancel := context.WithTimeout(ctx, 15*time.Second)
	err := c.speaker.HearsAudio(ringCtx, since, ringBlocks)
	ringCancel()
	if err != nil {
		fail(w, "incoming-in-background", fmt.Errorf("the incoming call does not ring out loud (%s): %w", in.Where, err))
		return
	}
	adbLog("the incoming call rings (%s)", in.Where)
	// It keeps ringing: a ring tone played once as a notification sound stops
	// after a few seconds while the call still rings.
	later := since.Add(9 * time.Second)
	if err := sleepCtx(ctx, time.Until(later)); err != nil {
		fail(w, "incoming-in-background", err)
		return
	}
	loopCtx, loopCancel := context.WithTimeout(ctx, 6*time.Second)
	err = c.speaker.HearsAudio(loopCtx, later, ringBlocks)
	loopCancel()
	if err != nil {
		fail(w, "incoming-in-background", fmt.Errorf("the ring stopped while the call still rings (%s): %w", in.Where, err))
		return
	}

	if in.Where == "locked" {
		awake := false
		for range 20 {
			if ok, err := screenAwake(ctx); err == nil && ok {
				awake = true
				break
			}
			_ = sleepCtx(ctx, 500*time.Millisecond)
		}
		if !awake {
			fail(w, "incoming-in-background", errors.New("the incoming call did not turn the screen on"))
			return
		}
	}
	tapCtx, tapCancel := context.WithTimeout(ctx, 20*time.Second)
	err = tapLabel(tapCtx, "Answer", in.Where != "locked")
	tapCancel()
	if err != nil {
		fail(w, "incoming-in-background", err)
		return
	}
	select {
	case err := <-done:
		if err != nil {
			fail(w, "incoming-in-background", fmt.Errorf("phone B call not answered: %w", err))
			return
		}
	case <-ctx.Done():
		fail(w, "incoming-in-background", fmt.Errorf("phone B call not answered: %w", ctx.Err()))
		return
	}
	c.mu.Lock()
	c.pendingDialDone = nil
	c.mu.Unlock()
	collapseShade(ctx)
	twoCtx, twoCancel := context.WithTimeout(ctx, stepTimeout)
	err = c.checkTwoWay(twoCtx)
	twoCancel()
	if err != nil {
		fail(w, "incoming-in-background", fmt.Errorf("answered (%s): %w", in.Where, err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// dialFromB starts a call from phone B. The channel tells when it is
// answered, or why it is not.
func (c *controlServer) dialFromB(target string) <-chan error {
	done := make(chan error, 1)
	c.mu.Lock()
	c.activeCallB = nil
	c.pendingDialDone = done
	c.mu.Unlock()
	go func() {
		dialCtx, cancel := context.WithTimeout(c.runCtx, 2*time.Minute)
		defer cancel()
		call, err := c.phoneB.Dial(dialCtx, target)
		if err == nil {
			c.mu.Lock()
			c.activeCallB = call
			c.mu.Unlock()
			// Dial returns at once: without this, a call the no-answer rule
			// took away counted as answered and only its audio was missing
			// (#1930).
			err = call.WaitAnswered(dialCtx)
		}
		done <- err
		close(done)
	}()
	return done
}

// hangupFromNotification ends the call with the Hang up button of the
// ongoing call's notification, with the app in the background.
func (c *controlServer) hangupFromNotification(w http.ResponseWriter, r *http.Request) {
	callB := c.getCallB()
	if callB == nil {
		fail(w, "hangup-from-notification", errors.New("no active phone B call"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
	defer cancel()
	defer func() {
		collapseShade(context.Background())
		_ = bringAppBack(context.Background())
	}()
	if err := pressHome(ctx); err != nil {
		fail(w, "hangup-from-notification", err)
		return
	}
	tapCtx, tapCancel := context.WithTimeout(ctx, 20*time.Second)
	err := tapLabel(tapCtx, "Hang up", true)
	tapCancel()
	if err != nil {
		fail(w, "hangup-from-notification", err)
		return
	}
	endCtx, endCancel := context.WithTimeout(ctx, stepTimeout)
	err = callB.WaitEnded(endCtx)
	endCancel()
	if err != nil {
		fail(w, "hangup-from-notification", fmt.Errorf("phone B call did not end: %w", err))
		return
	}
	c.mu.Lock()
	c.activeCallB = nil
	c.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
