package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// chat is what the message about each call is told, and the sounds the
// channel hears.
type chat struct {
	mu     sync.Mutex
	states []DiscordCall
	sounds []string
}

func (h *chat) words() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []string
	for _, s := range h.states {
		w := string(s.State)
		if s.Muted && s.State != DiscordOver {
			w += "+muted"
		}
		if s.State == DiscordOver {
			w += ":" + s.Reason
		}
		out = append(out, w)
	}
	return strings.Join(out, " ")
}

func (h *chat) last() DiscordCall {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.states) == 0 {
		return DiscordCall{}
	}
	return h.states[len(h.states)-1]
}

func (h *chat) heard() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.sounds)
}

func (l *discordLink) Play(sound string) {
	if l.chat != nil {
		l.chat.mu.Lock()
		l.chat.sounds = append(l.chat.sounds, sound)
		l.chat.mu.Unlock()
	}
}
func (l *discordLink) Played() {}

func (w *discordWorld) press(a DiscordAction) error {
	return w.eng.DiscordPress(context.Background(), "c1", "dc1", a, "user1")
}

// ringingWorld has the flow's step at 859 that rings for 30 seconds in the
// channel first; went gets the way the call took.
func ringingWorld(t *testing.T, ways ...DiscordEnd) (w *discordWorld, h *chat, went chan string) {
	t.Helper()
	ch := supportChannel()
	ch.Answerable = true
	ch.Sounds = DiscordSounds{Join: DiscordSoundJoin, Leave: DiscordSoundLeave}
	h, went = &chat{}, make(chan string, 4)
	w = newDiscordWorld(t, ch)
	w.peer.chat = h
	w.cfg.Discord.OnCall = func(d DiscordCall) {
		h.mu.Lock()
		h.states = append(h.states, d)
		h.mu.Unlock()
	}
	w.stepIs(DiscordStep{Ways: ways, Hears: func(x DiscordHears) DiscordHears { x.Waiting = DiscordRinging; return x },
		Change: func(ch *DiscordChannel) { ch.Ring, ch.Message = 30*time.Second, true },
		Next: func(c *Call, end DiscordEnd, reason string) {
			went <- string(end) + ":" + reason
			c.End(OutcomeAnswered, EndedBySystem, asterisk.CauseNormal)
		}})
	return w, h, went
}

// A call that rings in Discord first enters when somebody accepts it, once:
// until then the caller hears ringing and the bot stays away. The people
// there mute the caller and hang up; a button for a state that is over does
// nothing.
func TestACallRingsInDiscordUntilSomebodyAccepts(t *testing.T) {
	w, h, _ := ringingWorld(t)
	w.a1.Dial("859")
	w.until("the message about a ringing call", func() bool { return h.last().State == DiscordRingingState })
	if got := w.a1.Hears(); got != "ringback" {
		t.Errorf("alice hears %q, want ringing", got)
	}
	if w.peer.opens != 0 || !w.call("c1").AnsweredAt.IsZero() {
		t.Fatalf("the bot joined %d times before anybody accepted", w.peer.opens)
	}
	if err := w.press(DiscordHangUp); !errors.Is(err, ErrDiscordTooLate) {
		t.Fatalf("hanging up a ringing call: %v", err)
	}
	if err := w.press(DiscordAccept); err != nil {
		t.Fatal(err)
	}
	if err := w.press(DiscordAccept); !errors.Is(err, ErrDiscordTooLate) {
		t.Fatalf("accepting twice: %v", err)
	}
	if err := w.press(DiscordDecline); !errors.Is(err, ErrDiscordTooLate) {
		t.Fatalf("declining an accepted call: %v", err)
	}
	w.connected()
	w.until("the talk", func() bool { return h.last().State == DiscordTalking })
	if d := h.last(); d.AcceptedBy != "user1" || d.Number == "" || d.SendOn {
		t.Fatalf("told %+v", d)
	}
	if err := w.press(DiscordMute); err != nil {
		t.Fatal(err)
	}
	if err := w.press(DiscordMute); !errors.Is(err, ErrDiscordTooLate) {
		t.Fatalf("muting twice: %v", err)
	}
	if got := w.ast.ExternalHears(w.media()); len(got) != 0 {
		t.Fatalf("the channel hears %v though the caller is muted", got)
	}
	if err := w.press(DiscordHangUp); err != nil {
		t.Fatal(err)
	}
	w.until("the call to end", w.ended("c1"))
	if got, want := h.words(), "ringing waiting talking talking+muted ended:hung_up"; got != want {
		t.Fatalf("the message was told %q, want %q", got, want)
	}
	if got := h.heard(); !slices.Equal(got, []string{"join", "leave"}) {
		t.Fatalf("the channel heard %v", got)
	}
	if got := w.companionCount(); got != 0 {
		t.Fatalf("the call got %d companions", got)
	}
	wantSegments(t, w.call("c1"), "discord_channel:alice:hung_up")
	w.assertClean()
}

// A call nobody accepts takes the step's way for how it ended, and one whose
// caller hangs up or whose message never went out leaves nothing behind.
func TestACallThatRingsInDiscordInVain(t *testing.T) {
	for _, tc := range []struct {
		name string
		ways []DiscordEnd
		do   func(t *testing.T, w *discordWorld)
		want string
		told string
	}{
		{"declined", []DiscordEnd{DiscordDeclined}, func(t *testing.T, w *discordWorld) {
			if err := w.press(DiscordDecline); err != nil {
				t.Fatal(err)
			}
		}, "declined:declined", "ringing ended:declined"},
		{"nobody", []DiscordEnd{DiscordNoAnswer}, func(_ *testing.T, w *discordWorld) { w.advance(31 * time.Second) }, "no_answer:no_answer", "ringing ended:no_answer"},
		{"nobody, no way", nil, func(_ *testing.T, w *discordWorld) { w.advance(31 * time.Second) }, "", "ringing ended:no_answer"},
		{"no message", []DiscordEnd{DiscordUnavailable}, func(t *testing.T, w *discordWorld) {
			if err := w.eng.DiscordUnwritten(context.Background(), "c1", "dc1"); err != nil {
				t.Fatal(err)
			}
		}, "unavailable:no_message", "ringing ended:no_message"},
		{"the caller hangs up", []DiscordEnd{DiscordNoAnswer}, func(_ *testing.T, w *discordWorld) { w.a1.HangUp() }, "", "ringing ended:left"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, h, went := ringingWorld(t, tc.ways...)
			w.a1.Dial("859")
			w.until("the message about a ringing call", func() bool { return h.last().State == DiscordRingingState })
			tc.do(t, w)
			w.until("the call to end", w.ended("c1"))
			got := ""
			if len(went) > 0 {
				got = <-went
			}
			if got != tc.want || h.words() != tc.told {
				t.Fatalf("the call went %q, want %q; the message was told %q, want %q", got, tc.want, h.words(), tc.told)
			}
			if err := w.press(DiscordAccept); !errors.Is(err, ErrDiscordTooLate) {
				t.Fatalf("accepting a call that is over: %v", err)
			}
			if w.peer.opens != 0 {
				t.Fatal("the bot joined for a call nobody accepted")
			}
			w.assertClean()
		})
	}
}

// With a sound for ringing calls the bot is in the channel for it. When it
// cannot join, the call rings on without the sound.
func TestTheSoundOfARingingCall(t *testing.T) {
	for _, fails := range []bool{false, true} {
		w, h, went := ringingWorld(t, DiscordNoAnswer)
		if fails {
			w.peer.fail = errBusyHere
		}
		ch := w.src.channels["dc1"]
		ch.Sounds.Ring = DiscordSoundRing
		w.src.channels["dc1"] = ch
		w.a1.Dial("859")
		w.until("the bot to be asked for", func() bool { w.peer.mu.Lock(); defer w.peer.mu.Unlock(); return w.peer.opens == 1 })
		w.settle()
		w.advance(13 * time.Second)
		if n := len(h.heard()); fails && n != 0 || !fails && n < 2 {
			t.Fatalf("fails %v: the channel heard %v", fails, h.heard())
		}
		if h.last().State != DiscordRingingState || w.a1.Hears() != "ringback" {
			t.Fatalf("fails %v: the call is %s, alice hears %s", fails, h.last().State, w.a1.Hears())
		}
		w.advance(20 * time.Second)
		w.until("the call to end", w.ended("c1"))
		if got := <-went; got != "no_answer:no_answer" {
			t.Fatalf("the call went %s", got)
		}
		w.assertClean()
	}
}

// The people in Discord send a caller on: over the step's way, or to the
// channel's fallback, and only when there is one.
func TestDiscordSendsACallerOn(t *testing.T) {
	ch := supportChannel()
	ch.Message, ch.Answerable = true, true
	for _, fallback := range []Ref{{}, toBob()} {
		ch.Fallback = fallback
		w := newDiscordWorld(t, ch)
		h := &chat{}
		w.cfg.Discord.OnCall = func(d DiscordCall) {
			h.mu.Lock()
			h.states = append(h.states, d)
			h.mu.Unlock()
		}
		w.a1.Dial("850")
		w.until("the talk", func() bool { return h.last().State == DiscordTalking })
		if h.last().SendOn == fallback.IsZero() {
			t.Fatalf("fallback %v: send on is %v", fallback, h.last().SendOn)
		}
		err := w.press(DiscordSendOn)
		if fallback.IsZero() {
			if !errors.Is(err, ErrDiscordTooLate) {
				t.Fatalf("sending on to nowhere: %v", err)
			}
			// Hanging up ends the call: nothing takes it
			if err := w.press(DiscordHangUp); err != nil {
				t.Fatal(err)
			}
		} else {
			w.until("bob to ring", w.b1.Ringing)
			if err := w.press(DiscordHangUp); !errors.Is(err, ErrDiscordTooLate) {
				t.Fatalf("Discord hangs up a call that went on: %v", err)
			}
			w.a1.HangUp()
		}
		w.until("the call to end", w.ended("c1"))
		w.assertClean()
	}
}

// A call the channel does not let in is no message at all.
func TestARefusedCallerIsNotTold(t *testing.T) {
	w, h, _ := ringingWorld(t, DiscordNotAllowed)
	w.src.allowExt = nil
	w.a1.Dial("859")
	w.until("the call to end", w.ended("c1"))
	if h.words() != "" {
		t.Fatalf("the message was told %q", h.words())
	}
	w.assertClean()
}
