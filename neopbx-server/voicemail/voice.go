package voicemail

import (
	"context"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts"
)

// OutcomeVoicemail is the outcome of a call that voicemail took: a caller
// who left a message or reached the menu.
const OutcomeVoicemail engine.Outcome = "voicemail"

// clip is a recording to play, by its media reference ("sound:/...",
// "recording:...").
type clip string

// voice plays prompts and recordings to the caller and collects keys. An
// application embeds it and passes it every event and timer.
type voice struct {
	player   prompts.Player
	playback asterisk.PlaybackID
	// then runs when the playback ends and no keys are wanted.
	then func(c *engine.Call)
	// Keys: want is how many digits end the input (0 takes none), term
	// lets # end it early, wait is how long the caller has after the
	// playback.
	want    int
	term    bool
	digits  string
	wait    time.Duration
	onInput func(c *engine.Call, digits string)
	// ahead are the keys pressed while nothing was asked, in order: the next questions take them.
	// Only an application that sets keepsAhead has them. They may be a PIN, so nothing logs them.
	keepsAhead bool
	ahead      []string
	// dropped says that keys which waited do not count: the next question begins by saying so.
	dropped bool
	// restUntil is until when no key counts at all, since what comes may be the rest of a number
	// whose beginning was dropped or cut off (rest).
	restUntil time.Time
	// full says that the last input ended with its last digit, so a # that follows belongs to it.
	full bool
	// settled runs once the leg of alone left the bridge.
	settled func(c *engine.Call)
}

// timerInput is the voice's timer for the caller's keys.
const timerInput = "voicemail.input"

// timerAlone gives up on the bridge events alone waits for.
const (
	timerAlone = "voicemail.alone"
	aloneLimit = 2 * time.Second
)

// alone runs then with a phone the server dialled to itself: such a leg
// loses about half of its audio and keys to Asterisk's own dial bridge
// until it was in a bridge of the call, so it goes through one first
// (measured on Asterisk 24, ASTERISK-BUGS.md).
func (v *voice) alone(c *engine.Call, then func(c *engine.Call)) {
	if err := c.BridgeLeg(c.Caller()); err != nil {
		c.Logger().Warn("the phone did not go through a bridge before it is recorded", "err", err)
		then(c)
		return
	}
	v.settled = then
	c.After(timerAlone, aloneLimit)
}

func (v *voice) settle(c *engine.Call) {
	then := v.settled
	v.settled = nil
	c.Cancel(timerAlone)
	then(c)
}

// interDigit is how long the caller has between two digits.
const interDigit = 5 * time.Second

// mostAhead is how many keys wait at most: a box, a PIN and a number.
const mostAhead = 64

// keysPause is how long the caller has to press nothing before a key counts again (rest).
const keysPause = 2 * time.Second

// resolve turns the parts into media references; a prompt the library
// lacks is left out with a warning, so a missing sound never strands a
// caller.
func (v *voice) resolve(c *engine.Call, parts []any) []string {
	var out []string
	var items []prompts.Item
	flush := func() {
		if len(items) == 0 {
			return
		}
		if v.player.Library != nil {
			refs, err := v.player.Media(items...)
			if err != nil {
				c.Logger().Warn("voicemail prompts do not resolve", "err", err)
			}
			out = append(out, refs...)
		}
		items = nil
	}
	for _, p := range parts {
		switch x := p.(type) {
		case prompts.Item:
			items = append(items, x)
		case clip:
			flush()
			if x != "" {
				out = append(out, string(x))
			}
		}
	}
	flush()
	return out
}

// play plays parts to the caller; then runs when they have played.
func (v *voice) say(c *engine.Call, then func(c *engine.Call), parts ...any) {
	v.stop(c)
	v.want, v.digits, v.onInput, v.then = 0, "", nil, then
	v.start(c, parts)
}

// ask plays parts and collects up to want digits; onInput gets them, or
// what came before the time ran out ("" for nothing). Keys that wait are
// the first ones: the parts do not play then, as when a key is pressed.
func (v *voice) ask(c *engine.Call, want int, term bool, wait time.Duration, onInput func(c *engine.Call, digits string), parts ...any) {
	v.stop(c)
	v.want, v.term, v.wait, v.digits, v.onInput, v.then = want, term, wait, "", onInput, nil
	if v.dropped {
		v.dropped = false
		parts = append([]any{say("general.invalid_choice")}, parts...)
	}
	if len(v.ahead) == 0 {
		v.start(c, parts)
		return
	}
	for more := true; more && len(v.ahead) > 0; {
		k := v.ahead[0]
		v.ahead = v.ahead[1:]
		more = v.press(c, k)
	}
}

// drop clears the keys that wait, and has the next question say that they do not count.
func (v *voice) drop() {
	if len(v.ahead) > 0 {
		v.ahead, v.dropped = nil, true
	}
}

// rest drops the keys that wait and those that follow, until the caller pressed none for keysPause:
// the end of a number may be another number, even an emergency one.
func (v *voice) rest(c *engine.Call) {
	v.ahead, v.dropped, v.full = nil, true, false
	v.restUntil = c.Now().Add(keysPause)
}

// press takes a key into the input that is asked for. It reports whether
// that goes on: with its last key onInput ran, and may have asked anew.
func (v *voice) press(c *engine.Call, k string) bool {
	ends := k == "#" && v.term
	if !ends {
		v.digits += k
	}
	if !ends && len(v.digits) < v.want {
		c.After(timerInput, interDigit)
		return true
	}
	if v.full = v.keepsAhead && v.term && !ends; v.full && len(v.ahead) > 0 {
		if v.full = false; v.ahead[0] == "#" {
			v.ahead = v.ahead[1:]
		}
	}
	v.finish(c)
	return false
}

func (v *voice) start(c *engine.Call, parts []any) {
	refs := v.resolve(c, parts)
	if len(refs) == 0 {
		v.played(c)
		return
	}
	id, err := c.Play(c.Caller(), refs...)
	if err != nil {
		c.Logger().Warn("voicemail playback failed", "err", err)
		v.played(c)
		return
	}
	v.playback = id
}

// played runs when a playback ended.
func (v *voice) played(c *engine.Call) {
	v.playback = ""
	if v.want > 0 {
		c.After(timerInput, v.wait)
		return
	}
	if f := v.then; f != nil {
		v.then = nil
		f(c)
	}
}

// stop ends the playback and the input.
func (v *voice) stop(c *engine.Call) {
	c.Cancel(timerInput)
	if v.playback != "" {
		id := v.playback
		v.playback = ""
		_ = c.Do("stop playback", func(ctx context.Context, p asterisk.Port) error { return p.StopPlayback(ctx, id) })
	}
}

// event handles the voice's events: it reports true for one it took.
func (v *voice) event(c *engine.Call, leg *engine.Leg, ev asterisk.Event) bool {
	switch e := ev.(type) {
	case asterisk.ChannelEnteredBridge:
		if v.settled == nil || leg != c.Caller() {
			return false
		}
		if err := c.LeaveBridge(leg); err != nil {
			c.Logger().Warn("the phone did not leave the bridge", "err", err)
		}
		return true
	case asterisk.ChannelLeftBridge:
		if v.settled == nil || leg != c.Caller() {
			return false
		}
		v.settle(c)
		return true
	case asterisk.PlaybackFinished:
		if e.Playback.ID == v.playback && v.playback != "" {
			v.played(c)
			return true
		}
		return false
	case asterisk.ChannelDTMF:
		if leg != c.Caller() || v.want == 0 && !v.keepsAhead {
			return false
		}
		if c.Now().Before(v.restUntil) {
			v.restUntil, v.dropped = c.Now().Add(keysPause), true
			return true
		}
		full := v.full
		if v.full = false; full && e.Digit == "#" {
			return true
		}
		if v.want == 0 {
			if len(v.ahead) == mostAhead {
				v.rest(c)
			} else {
				v.ahead = append(v.ahead, e.Digit)
			}
			return true
		}
		if v.playback != "" {
			v.stop(c)
		}
		v.dropped = false // this one counts
		v.press(c, e.Digit)
		return true
	}
	return false
}

// timer handles the voice's timer.
func (v *voice) timer(c *engine.Call, name string) bool {
	if name == timerAlone && v.settled != nil {
		v.settle(c)
		return true
	}
	if name != timerInput {
		return false
	}
	if v.want > 0 {
		v.finish(c)
	}
	return true
}

func (v *voice) finish(c *engine.Call) {
	c.Cancel(timerInput)
	digits, f := v.digits, v.onInput
	v.want, v.digits, v.onInput = 0, "", nil
	if f != nil {
		f(c, digits)
	}
}

// key is the value of a key placeholder.
func key(k string) prompts.Value { return prompts.Key(k) }

// say is a prompt without values.
func say(k string) prompts.Item { return prompts.Say(k, nil) }

// sayWith is a prompt with values.
func sayWith(k string, vars map[string]prompts.Value) prompts.Item { return prompts.Say(k, vars) }
