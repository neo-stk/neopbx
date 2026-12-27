package engine

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/fake"
)

// people sets how many people Discord has in the channel and says so.
func (l *discordLink) setPeople(n int) {
	l.mu.Lock()
	l.humans = n
	l.mu.Unlock()
	l.people <- struct{}{}
}

func (l *discordLink) PeopleChanged() <-chan struct{} { return l.people }

func toBob() Ref { return Ref{Kind: DestinationExtension, ID: "bob"} }

// A call that cannot get into the channel rings the channel's fallback, is
// recorded there like any other call, and leaves nothing in the channel.
func TestACallTheChannelCannotTakeGoesToItsFallback(t *testing.T) {
	ch := supportChannel()
	ch.Fallback = toBob()
	w := newDiscordWorld(t, ch)
	w.peer.fail = errBusyHere
	w.a1.Dial("850")
	w.until("bob to ring", w.b1.Ringing)
	if got := w.companionCount(); got != 0 {
		t.Fatalf("the call got %d companions before anyone answered", got)
	}
	w.b1.Answer()
	w.until("the two to talk", func() bool { return w.a1.TalksTo(w.b1) })
	w.settle()
	if got := w.companionCount(); got != 1 {
		t.Fatalf("the talk with bob got %d companions, want the recorder as on any call", got)
	}
	if strings.Contains(w.said(), "discord.busy") {
		t.Fatalf("alice heard that the channel is busy though the call goes on: %s", w.said())
	}
	w.a1.HangUp()
	w.until("the call to end", w.ended("c1"))
	rec := w.call("c1")
	wantSegments(t, rec, "discord_channel:alice:busy", "ring:bob:answered", "talk:bob:answered")
	if rec.AnsweredBy == nil || rec.AnsweredBy.ExtensionID != "bob" || rec.To.ExtensionID != "bob" {
		t.Fatalf("record %+v", rec)
	}
	w.assertClean()
}

// Somebody who may not enter the channel does not reach its fallback.
func TestAStrangerDoesNotReachTheChannelsFallback(t *testing.T) {
	ch := supportChannel()
	ch.Fallback = toBob()
	w := newDiscordWorld(t, ch)
	delete(w.src.allowExt, "alice")
	w.a1.Dial("850")
	w.until("the call to end", w.ended("c1"))
	if !strings.Contains(w.said(), "discord.not_allowed") || w.b1.Calls() != 0 {
		t.Fatalf("alice heard %s, bob's phone has %d calls", w.said(), w.b1.Calls())
	}
	w.assertClean()
}

// A caller stays alone in the channel for its time only: somebody who joins
// in time keeps the call there, its time over sends
// it on, out of the channel's bridge and heard again.
func TestACallerAloneInTheChannelGoesOnAfterItsTime(t *testing.T) {
	ch := supportChannel()
	ch.Fallback, ch.Alone = toBob(), 30*time.Second
	t.Run("nobody comes", func(t *testing.T) {
		w := newDiscordWorld(t, ch)
		w.peer.empty = true
		w.a1.Dial("850")
		w.connected()
		w.settle()
		if !w.call("c1").AnsweredAt.IsZero() {
			t.Fatal("an empty channel answered the call")
		}
		w.a1.SendDTMF(DiscordMuteKey)
		w.settle()
		w.advance(29 * time.Second)
		if w.b1.Ringing() {
			t.Fatal("the call went on before its time")
		}
		w.advance(2 * time.Second)
		w.until("bob to ring", w.b1.Ringing)
		waitTrue(t, "the bot to leave", w.peer.link(0).isClosed)
		w.b1.Answer()
		w.until("the two to talk, alice unmuted", func() bool { return w.a1.TalksTo(w.b1) })
		w.a1.HangUp()
		w.until("the call to end", w.ended("c1"))
		wantSegments(t, w.call("c1"), "discord_channel:alice:no_answer", "ring:bob:answered", "talk:bob:answered")
		w.assertClean()
	})
	t.Run("somebody comes", func(t *testing.T) {
		w := newDiscordWorld(t, ch)
		w.peer.empty = true
		w.a1.Dial("850")
		w.connected()
		w.settle()
		w.advance(20 * time.Second)
		w.peer.link(0).setPeople(1)
		w.until("the channel to answer", func() bool { return !w.call("c1").AnsweredAt.IsZero() })
		w.advance(time.Hour)
		if len(w.channels()) != 1 || w.b1.Ringing() {
			t.Fatal("the call left the channel though somebody was there")
		}
		// They leave again: the talk is over after the same time
		w.peer.link(0).setPeople(0)
		w.settle()
		w.advance(31 * time.Second)
		w.until("the call to end", w.ended("c1"))
		if w.b1.Ringing() {
			t.Fatal("a call that was answered went to the fallback")
		}
		wantSegments(t, w.call("c1"), "discord_channel:alice:over")
		w.assertClean()
	})
	t.Run("the caller hangs up", func(t *testing.T) {
		w := newDiscordWorld(t, ch)
		w.peer.empty = true
		w.a1.Dial("850")
		w.connected()
		w.a1.HangUp()
		w.until("the call to end", w.ended("c1"))
		waitTrue(t, "the bot to leave", w.peer.link(0).isClosed)
		w.advance(time.Minute)
		if w.b1.Ringing() {
			t.Fatal("the call went on without its caller")
		}
		w.assertClean()
	})
}

// A connection that breaks sends everyone in the channel on.
func TestCallersGoOnWhenTheBotIsRemoved(t *testing.T) {
	ch := supportChannel()
	ch.Fallback = Ref{Kind: DestinationExtension, ID: "carol"}
	w := newDiscordWorld(t, ch)
	w.dir.AddExtension(Extension{ID: "carol", Number: "203", Name: "Carol", DepartmentID: "d1"})
	w.dir.AddDevice(Device{ID: "c1", ExtensionID: "carol"})
	carol := w.ast.AddPhone("dev-c1", asterisk.Party{Name: "Carol", Number: "203"}, fake.Behaviour{})
	w.a1.Dial("850")
	w.connected()
	w.b1.Dial("850")
	w.until("bob to join", func() bool { st := w.channels(); return len(st) == 1 && len(st[0].Members) == 2 })
	w.peer.link(0).remove("discord.lost")
	w.until("both calls to ring carol", func() bool { return carol.Calls() == 2 })
	if strings.Contains(w.said(), "discord.lost") {
		t.Fatalf("they heard a goodbye though their calls go on: %s", w.said())
	}
	for _, id := range []string{"c1", "c2"} {
		if got := segmentKinds(w.call(id)); !strings.HasSuffix(got[0], ":lost") {
			t.Fatalf("call %s: %v", id, got)
		}
	}
	w.a1.HangUp()
	w.b1.HangUp()
	w.until("the calls to end", func() bool { return w.ended("c1")() && w.ended("c2")() })
	w.assertClean()
}

// Channels that are each other's fallback do not send a call round for good.
func TestChannelsThatAreEachOthersFallbackEndTheCall(t *testing.T) {
	ch := supportChannel()
	ch.Fallback = Ref{Kind: DestinationDiscordChannel, ID: "dc2"}
	w := newDiscordWorld(t, ch)
	w.src.mu.Lock()
	w.src.channels["dc2"] = DiscordChannel{ID: "dc2", Number: "851", Name: "Other", DepartmentID: "d1", Fallback: Ref{Kind: DestinationDiscordChannel, ID: ch.ID}}
	w.src.mu.Unlock()
	w.peer.fail = errBusyHere
	w.a1.Dial("850")
	w.until("the call to end", w.ended("c1"))
	if !strings.Contains(w.said(), "discord.unavailable") {
		t.Fatalf("alice heard %s", w.said())
	}
	w.assertClean()
}

// discordStep runs a call into a channel by a flow's step.
type discordStep struct {
	step DiscordStep
	fail func(error)
}

func (discordStep) Name() string { return "test_step" }
func (s discordStep) Enter(c *Call) {
	app, err := c.DiscordFlow("dc1", s.step)
	if err != nil {
		s.fail(err)
		c.End(OutcomeFailed, EndedBySystem, asterisk.CauseFailure)
		return
	}
	c.Enter(app)
}
func (discordStep) Event(*Call, *Leg, asterisk.Event) {}
func (discordStep) Timer(*Call, string)               {}
func (discordStep) Leave(*Call)                       {}

// A flow's step gets every end of a caller's time in the channel it has a
// way for, a refused caller's too; the channel's fallback is not asked.
func TestAFlowsStepGetsTheEnd(t *testing.T) {
	for _, tc := range []struct {
		name string
		ways []DiscordEnd
		do   func(w *discordWorld)
		want string
		says string
	}{
		{"refused", []DiscordEnd{DiscordUnavailable}, func(w *discordWorld) { w.src.allowExt = nil }, "unavailable:not_allowed", ""},
		{"busy", []DiscordEnd{DiscordUnavailable}, func(w *discordWorld) { w.peer.fail = errBusyHere }, "unavailable:busy", ""},
		{"alone", []DiscordEnd{DiscordNoAnswer}, func(w *discordWorld) { w.peer.empty = true }, "no_answer:no_answer", ""},
		{"time up", []DiscordEnd{DiscordTimeUp}, nil, "time_up:time_up", ""},
		{"time up without a way", []DiscordEnd{DiscordNoAnswer}, nil, "left:time_up", "discord.time_up"},
		{"hangs up", []DiscordEnd{DiscordTimeUp}, nil, "left:left", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ch := supportChannel()
			ch.Fallback = toBob()
			w := newDiscordWorld(t, ch)
			if tc.do != nil {
				tc.do(w)
			}
			got := make(chan string, 4)
			w.eng.dests.Register("test_step", ResolverFunc(func(*Call, Ref) (Application, error) {
				return discordStep{fail: func(err error) { got <- err.Error() }, step: DiscordStep{Alone: 20 * time.Second, MaxDuration: time.Minute, Ways: tc.ways,
					Next: func(c *Call, end DiscordEnd, reason string) {
						got <- string(end) + ":" + reason
						c.End(OutcomeAnswered, EndedBySystem, asterisk.CauseNormal)
					},
					Left: func(_ *Call, result string) { got <- "left:" + result }}}, nil
			}))
			w.a1.Dial("859")
			if tc.name == "hangs up" {
				w.connected()
				w.a1.HangUp()
			}
			w.until("the call to end", w.ended("c1"))
			close(got)
			var all []string
			for s := range got {
				all = append(all, s)
			}
			if !slices.Equal(all, []string{tc.want}) {
				t.Fatalf("the step got %v, want %s", all, tc.want)
			}
			if tc.says != "" && !strings.Contains(w.said(), tc.says) {
				t.Fatalf("alice heard %s", w.said())
			}
			if tc.name == "refused" {
				wantSegments(t, w.call("c1"), "discord_channel:alice:not_allowed")
			}
			if w.b1.Calls() != 0 {
				t.Fatal("the channel's fallback rang")
			}
			w.assertClean()
		})
	}
}

// What a caller hears is the channel's to say: an own welcome plays to its
// end before they enter, also when the bot is there already; the mute hint
// and the music go one by one, and nothing at all is silence.
func TestWhatACallerOfAChannelHears(t *testing.T) {
	for _, tc := range []struct {
		name  string
		hears DiscordHears
		wait  string
		said  string
	}{
		{"standard", DiscordHears{}, "moh", "discord.connecting discord.joined"},
		{"own welcome", DiscordHears{Welcome: "announcement.7", Waiting: DiscordRinging}, "ringback", "announcement.7 discord.mute_hint"},
		{"no hint", DiscordHears{NoMuteHint: true, MusicClass: "jazz"}, "moh", "discord.connecting discord.entered"},
		{"nothing", DiscordHears{Welcome: DiscordSilent, Waiting: DiscordSilent, NoMuteHint: true}, "silence", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ch := supportChannel()
			ch.Hears = tc.hears
			w := newDiscordWorld(t, ch)
			w.peer.gate = make(chan struct{})
			w.a1.Dial("850")
			w.until("the bot to be asked for", func() bool { w.peer.mu.Lock(); defer w.peer.mu.Unlock(); return w.peer.opens == 1 })
			w.advance(3 * time.Second)
			if got := w.a1.Hears(); got != tc.wait {
				t.Errorf("alice hears %q while the bot joins, want %q", got, tc.wait)
			}
			close(w.peer.gate)
			w.connected()
			w.advance(3 * time.Second)
			if got := w.said(); got != tc.said {
				t.Errorf("alice heard %q, want %q", got, tc.said)
			}
			w.a1.HangUp()
			w.until("the call to end", w.ended("c1"))
			w.assertClean()
		})
	}
	t.Run("the bot is there first", func(t *testing.T) {
		ch := supportChannel()
		ch.Hears.Welcome = "announcement.7"
		w := newDiscordWorld(t, ch)
		w.a1.Dial("850")
		w.connected()
		w.settle()
		if n := len(w.channels()[0].Members); n != 0 {
			t.Fatalf("%d callers entered during the welcome", n)
		}
		w.advance(3 * time.Second)
		if n := len(w.channels()[0].Members); n != 1 {
			t.Fatalf("%d callers entered after the welcome", n)
		}
		// Bob hears it too, while alice hangs up: the room stays for him
		w.b1.Dial("850")
		w.until("bob to hear the welcome", func() bool { return strings.Count(w.said(), "announcement.7") == 2 })
		w.a1.HangUp()
		w.settle()
		w.advance(3 * time.Second)
		if st := w.channels(); len(st) != 1 || len(st[0].Members) != 1 || w.peer.opens != 1 {
			t.Fatalf("after alice left: %+v, %d joins", st, w.peer.opens)
		}
		w.b1.HangUp()
		w.until("the calls to end", func() bool { return w.ended("c1")() && w.ended("c2")() })
		w.assertClean()
	})
}
