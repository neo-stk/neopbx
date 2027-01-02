package engine

import (
	"context"
	"errors"
	"fmt"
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
		if s.SelfMuted && s.State != DiscordOver {
			w += "+self"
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
func (l *discordLink) Played()         {}
func (l *discordLink) GiveWay(on bool) { l.yields.Store(on) }

func (w *discordWorld) press(a DiscordAction) error {
	return w.pressAt(1, a)
}

// pressAt presses under the message of the call's visit to the channel.
func (w *discordWorld) pressAt(visit int64, a DiscordAction) error {
	return w.eng.DiscordPress(context.Background(), "c1", visit, a, "user1")
}

// written says that the message about the first ringing call is there.
func (w *discordWorld) written() {
	w.t.Helper()
	if err := w.eng.DiscordWritten(context.Background(), "c1", 1); err != nil {
		w.t.Fatal(err)
	}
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
	w.peer.chat, w.ring = h, 30*time.Second
	w.cfg.Discord.OnCall = func(d DiscordCall) {
		h.mu.Lock()
		h.states = append(h.states, d)
		h.mu.Unlock()
	}
	w.stepIs(DiscordStep{Ways: ways, Hears: func(x DiscordHears) DiscordHears { x.Waiting = DiscordRinging; return x },
		Change: func(ch *DiscordChannel) { ch.Ring, ch.Message = w.ring, true },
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
		{"nobody", []DiscordEnd{DiscordNoAnswer}, func(_ *testing.T, w *discordWorld) { w.written(); w.advance(31 * time.Second) }, "no_answer:no_answer", "ringing ended:no_answer"},
		{"nobody, no way", nil, func(_ *testing.T, w *discordWorld) { w.written(); w.advance(31 * time.Second) }, "", "ringing ended:no_answer"},
		{"no message", []DiscordEnd{DiscordUnavailable}, func(t *testing.T, w *discordWorld) {
			if err := w.eng.DiscordUnwritten(context.Background(), "c1", 1); err != nil {
				t.Fatal(err)
			}
		}, "unavailable:no_message", "ringing ended:no_message"},
		{"no word about the message", []DiscordEnd{DiscordUnavailable}, func(_ *testing.T, w *discordWorld) { w.advance(16 * time.Second) },
			"unavailable:no_message", "ringing ended:no_message"},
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

// The time to answer starts when the message is there: a short one is not over
// before anybody could press a button.
func TestTheTimeToAnswerStartsWithTheMessage(t *testing.T) {
	w, h, went := ringingWorld(t, DiscordNoAnswer, DiscordUnavailable)
	w.ring = 5 * time.Second
	w.a1.Dial("859")
	w.until("the message about a ringing call", func() bool { return h.last().State == DiscordRingingState })
	w.advance(6 * time.Second)
	w.written()
	w.written()
	w.advance(4 * time.Second)
	if h.last().State != DiscordRingingState {
		t.Fatalf("the call stopped ringing before its time: %s", h.words())
	}
	w.advance(2 * time.Second)
	w.until("the call to end", w.ended("c1"))
	if got := <-went; got != "no_answer:no_answer" {
		t.Fatalf("the call went %s", got)
	}
	w.assertClean()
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
		// The bot joins beside the loop, in a time the clock of the test knows
		// nothing about: the clock stands until the engine has it or knows that
		// it failed
		w.untilNow("the bot in the channel, or its failure", func() bool {
			w.peer.mu.Lock()
			asked := w.peer.opens == 1
			w.peer.mu.Unlock()
			rooms := -1
			_ = w.eng.Exec(t.Context(), func() { rooms = len(w.eng.discords().bridges) })
			return asked && (fails && rooms == 0 || !fails && len(h.heard()) > 0)
		})
		w.written()
		// At once, after 6 seconds and after 12
		w.advance(13 * time.Second)
		if n := len(h.heard()); fails && n != 0 || !fails && n != 3 {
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

// The message says that a caller waits once the last person left the channel,
// and since when they talk once somebody is back.
func TestTheMessageSaysWhenACallerIsLeftAlone(t *testing.T) {
	w, h := messageWorld(t, Ref{})
	w.a1.Dial("850")
	w.until("the talk", func() bool { return h.last().State == DiscordTalking })
	first := h.last().Since
	w.advance(time.Minute)
	w.peer.link(0).setPeople(0)
	w.until("the caller to be alone", func() bool { return h.last().State == DiscordWaiting })
	w.advance(time.Minute)
	w.peer.link(0).setPeople(1)
	w.until("the second talk", func() bool { return h.last().State == DiscordTalking })
	if got := h.last().Since.Sub(first); got < 2*time.Minute {
		t.Fatalf("the second talk began %s after the first", got)
	}
	w.a1.HangUp()
	w.until("the call to end", w.ended("c1"))
	wantSegments(t, w.call("c1"), "discord_channel:alice:left")
	w.assertClean()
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

// A caller Discord muted does not open the line with their own key, and one
// who muted themselves is not opened by Discord.
func TestAMuteIsTakenBackByWhoSetIt(t *testing.T) {
	w, h := messageWorld(t, Ref{})
	w.a1.Dial("850")
	w.until("the talk", func() bool { return h.last().State == DiscordTalking })
	heard := func(want bool, when string) {
		t.Helper()
		w.settle()
		if got := len(w.ast.ExternalHears(w.media())) == 1; got != want {
			t.Fatalf("%s the channel hears the caller: %v", when, got)
		}
	}
	press := func(a DiscordAction) {
		t.Helper()
		if err := w.press(a); err != nil {
			t.Fatal(a, err)
		}
	}
	press(DiscordMute)
	w.a1.SendDTMF(DiscordMuteKey)
	heard(false, "after the caller's key")
	press(DiscordUnmute)
	heard(true, "after Discord took its mute back")
	w.a1.SendDTMF(DiscordMuteKey)
	heard(false, "after the caller muted")
	press(DiscordMute)
	press(DiscordUnmute)
	heard(false, "after Discord took back only its own mute")
	w.a1.SendDTMF(DiscordMuteKey)
	heard(true, "after the caller unmuted")
	if got, want := h.words(), "waiting talking talking+muted talking talking+self talking+muted+self talking+self talking"; got != want {
		t.Fatalf("the message was told %q, want %q", got, want)
	}
	w.a1.HangUp()
	w.until("the call to end", w.ended("c1"))
	w.assertClean()
}

// messageWorld is a channel with a message about each call.
func messageWorld(t *testing.T, fallback Ref) (*discordWorld, *chat) {
	t.Helper()
	ch := supportChannel()
	ch.Message, ch.Answerable, ch.Fallback = true, true, fallback
	w, h := newDiscordWorld(t, ch), &chat{}
	w.cfg.Discord.OnCall = func(d DiscordCall) {
		h.mu.Lock()
		h.states = append(h.states, d)
		h.mu.Unlock()
	}
	return w, h
}

// A call that comes back to the channel has a message of its own; the buttons
// of the first one do nothing to it.
func TestAnOldButtonDoesNothingToACallThatCameBack(t *testing.T) {
	w, h := messageWorld(t, Ref{})
	var step DiscordStep
	step = DiscordStep{Ways: []DiscordEnd{DiscordSentOn}, Next: func(c *Call, _ DiscordEnd, _ string) {
		app, err := c.DiscordFlow("dc1", step)
		if err != nil {
			t.Error(err)
			return
		}
		c.Enter(app)
	}}
	w.stepIs(step)
	w.a1.Dial("859")
	w.until("the talk", func() bool { return h.last().State == DiscordTalking })
	if err := w.pressAt(1, DiscordSendOn); err != nil {
		t.Fatal(err)
	}
	w.until("the second talk", func() bool { return h.last().State == DiscordTalking && h.last().Visit == 2 })
	if err := w.pressAt(1, DiscordHangUp); !errors.Is(err, ErrDiscordTooLate) {
		t.Fatalf("a button of the first message: %v", err)
	}
	if err := w.pressAt(2, DiscordHangUp); err != nil {
		t.Fatal(err)
	}
	w.until("the call to end", w.ended("c1"))
	w.assertClean()
}

// Ending a channel's calls ends one that only rings there too.
func TestEndingTheCallsEndsARingingOne(t *testing.T) {
	w, h, _ := ringingWorld(t, DiscordNoAnswer)
	w.a1.Dial("859")
	w.until("the message about a ringing call", func() bool { return h.last().State == DiscordRingingState })
	if st := w.channels(); len(st) != 1 || st[0].ChannelID != "dc1" || st[0].Waiting != 1 {
		t.Fatalf("channels %+v", st)
	}
	if err := w.eng.DiscordEnd(context.Background(), "dc1"); err != nil {
		t.Fatal(err)
	}
	w.until("the call to end", w.ended("c1"))
	if got := h.last(); got.State != DiscordOver || got.Reason != "ended" {
		t.Fatalf("the message was told %+v", got)
	}
	w.assertClean()
}

// A ringing call whose end is being told, by an admin or because its message
// did not go out, ends: it neither enters the channel when the bot's
// connection for the sound comes up meanwhile, nor goes on when that fails.
func TestARingingCallThatEndsStaysOutOfTheRoom(t *testing.T) {
	end := func(w *discordWorld) error { return w.eng.DiscordEnd(context.Background(), "dc1") }
	unwritten := func(w *discordWorld) error { return w.eng.DiscordUnwritten(context.Background(), "c1", 1) }
	for name, tc := range map[string]struct {
		ways  []DiscordEnd
		end   func(*discordWorld) error
		fails bool
	}{
		"an admin ends it, the bot comes":       {[]DiscordEnd{DiscordUnavailable}, end, false},
		"an admin ends it, the bot cannot join": {[]DiscordEnd{DiscordUnavailable}, end, true},
		"no message, the bot comes":             {nil, unwritten, false},
	} {
		t.Run(name, func(t *testing.T) {
			w, h, went := ringingWorld(t, tc.ways...)
			ch := w.src.channels["dc1"]
			ch.Sounds.Ring = DiscordSoundRing
			w.src.channels["dc1"] = ch
			if tc.fails {
				w.peer.gate, w.peer.fail = make(chan struct{}), errBusyHere
			} else {
				w.ast.SetExternalEnterDelay(1500 * time.Millisecond)
			}
			w.a1.Dial("859")
			w.until("the bot to be on its way", func() bool {
				w.peer.mu.Lock()
				defer w.peer.mu.Unlock()
				return w.peer.opens == 1 && (tc.fails || w.media() != "")
			})
			if err := tc.end(w); err != nil {
				t.Fatal(err)
			}
			if tc.fails {
				close(w.peer.gate)
				waitTrue(t, "the failure to arrive", func() bool { return len(w.channels()) == 0 })
			}
			w.advance(3 * time.Second)
			if !w.ended("c1")() || len(went) != 0 || !w.call("c1").AnsweredAt.IsZero() {
				t.Fatalf("the caller was not disconnected unanswered: %s, went %d ways, hears %v", h.words(), len(went), w.a1.Audible())
			}
			w.assertClean()
		})
	}
}

// Who can answer is asked again when the call begins to ring: a role deleted
// while the caller is let in, or types the PIN, leaves nobody.
func TestACallDoesNotRingOnceNobodyCanAnswer(t *testing.T) {
	w, h, went := ringingWorld(t, DiscordUnavailable)
	w.src.admitting = func() {
		ch := w.src.channels["dc1"]
		ch.Answerable = false
		w.src.channels["dc1"] = ch
	}
	w.a1.Dial("859")
	w.until("the call to end", w.ended("c1"))
	if len(went) != 1 || h.words() != "" {
		t.Fatalf("went %d ways, the message says %q", len(went), h.words())
	}
	if got := <-went; got != "unavailable:no_message" {
		t.Fatalf("the call went %s", got)
	}
	w.assertClean()
}

// A caller in the channel who hears that an admin ended the call hears that to
// its end, also when the connection breaks meanwhile, and does not go on.
func TestAnEndedCallStaysEndedWhenTheConnectionBreaks(t *testing.T) {
	w, _, went := ringingWorld(t, DiscordUnavailable)
	w.ring = 0
	w.a1.Dial("859")
	w.connected()
	w.advance(5 * time.Second)
	if err := w.eng.DiscordEnd(context.Background(), "dc1"); err != nil {
		t.Fatal(err)
	}
	if w.ended("c1")() || len(w.channels()) != 1 {
		t.Fatal("the caller left the channel before the announcement was over")
	}
	w.peer.link(0).remove("discord.lost")
	waitTrue(t, "the room to close", func() bool { return len(w.channels()) == 0 })
	w.until("the call to end", w.ended("c1"))
	if said := w.said(); len(went) != 0 || !strings.HasSuffix(said, "discord.ended") {
		t.Fatalf("went %d ways, heard %s", len(went), said)
	}
	w.assertClean()
}

// The bot gives way while only ringing calls want it in the channel, and
// after the last caller left.
func TestTheBotGivesWayWhenItIsThereForASound(t *testing.T) {
	w, h, _ := ringingWorld(t)
	ch := w.src.channels["dc1"]
	ch.Sounds.Ring = DiscordSoundRing
	w.src.channels["dc1"] = ch
	w.a1.Dial("859")
	w.until("the bot to be there for the sound", func() bool { return w.peer.link(0) != nil && w.peer.link(0).yields.Load() })
	if !w.peer.onlySound.Load() {
		t.Error("the bot was not told that it comes for a sound")
	}
	if err := w.press(DiscordAccept); err != nil {
		t.Fatal(err)
	}
	w.until("the talk", func() bool { return h.last().State == DiscordTalking })
	if w.peer.link(0).yields.Load() {
		t.Fatal("the bot gives way though somebody talks")
	}
	w.a1.HangUp()
	w.until("the call to end", w.ended("c1"))
	waitTrue(t, "the bot to give way for the last sound", w.peer.link(0).yields.Load)
	w.assertClean()
}

// What the line sent as the caller's name is no name the phone system knows.
func TestTheNameTheLineSentStaysHere(t *testing.T) {
	w, h := messageWorld(t, Ref{})
	w.carrierA.CallIn("03023125002", asterisk.Party{Number: "04066969123", Name: "04066969123"}, nil)
	w.until("the message", func() bool { return h.last().State != "" })
	d := h.last()
	if d.Number != "+494066969123" {
		t.Fatalf("the number is %q", d.Number)
	}
	if d.Number = ""; strings.Contains(fmt.Sprintf("%+v", d), "4066969123") {
		t.Fatalf("the message is told the number as a name: %+v", d)
	}
	w.carrierA.HangUp()
	w.until("the call to end", w.ended("c1"))
	w.assertClean()
}
