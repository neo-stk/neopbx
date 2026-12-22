package discord_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/discord"
	"github.com/neodeskapp/neopbx/neopbx-server/discord/discordfake"
)

// windowFrames is an audio check's window: 300 ms of audio, counted in the
// bridge's own 20 ms frames and not by the wall clock. A bridge that gets a
// fifth of a CPU (the race detector, a busy runner) takes a frame every
// 100 ms and keeps its delay down by dropping the rest: a window of
// wall-clock time then holds hardly any audio although all the bridge took
// arrived, and says how busy the machine is, not whether the audio flows
// (#1136).
const windowFrames = 15

const frameTime = discord.FrameMillis * time.Millisecond

// bridgeStuck is how long a window may take before the bridge counts as
// standing still.
const bridgeStuck = 20 * time.Second

// window waits until the bridge took windowFrames from the phone and gave
// the phone as many, and returns what the phone heard in it. It is false
// when the bridge stands still.
func (p *phone) window() ([]int16, bool) {
	p.clear()
	from, _ := p.uplink()
	start := time.Now()
	for {
		took, _ := p.uplink()
		heard := p.last(time.Second)
		if took-from >= windowFrames && len(heard) >= windowFrames*discord.FrameLen {
			return heard, true
		}
		if time.Since(start) > bridgeStuck {
			return heard, false
		}
		time.Sleep(frameTime / 2)
	}
}

// carries reports whether pcm, what arrived in one window, carries hz: a
// third of the window's audio at least (the rest may still be on its way),
// and the tone a clear part of it.
func carries(pcm []int16, rate int, hz, level float64) bool {
	return len(pcm) >= windowFrames*rate/50/3 && discordfake.Level(pcm, rate, hz) > level
}

// bothWays waits until, within d, a phone and the speakers carry audio
// both ways for hold without a break: the phone hears every speaker's
// tone and every speaker hears the phone. A break is two windows in a row
// without that. d and hold are the bridge's time: the audio it passed on.
// It returns how long it took until the audio was up.
func bothWays(p *phone, speakers []*discordfake.Speaker, d, hold time.Duration) (time.Duration, error) {
	const window = windowFrames * frameTime
	began := time.Now()
	var up time.Time
	var waited, held time.Duration
	bad := 0
	for {
		var before []int
		for _, s := range speakers {
			s.Clear()
			before = append(before, s.Frames(), s.Undecrypted())
		}
		sent0 := p.sent.Load()
		from0, to0 := p.uplink()
		start := time.Now()
		heard, moves := p.window()
		from1, to1 := p.uplink()
		// What happened in this window, for a failure.
		note := fmt.Sprintf("in the window of %v the phone sent %d frames, the link took %d and sent %d to Discord", time.Since(start).Round(time.Millisecond), p.sent.Load()-sent0, from1-from0, to1-to0)
		for i, s := range speakers {
			note += fmt.Sprintf(", %s decoded %d of the bot's frames and failed to decrypt %d", s.UserID, s.Frames()-before[2*i], s.Undecrypted()-before[2*i+1])
		}
		if !moves {
			return 0, fmt.Errorf("the bridge stands still: %s; %s", note, flowNote(p, speakers))
		}
		missing := ""
		for _, s := range speakers {
			if !carries(heard, discord.SampleRate, s.Hz, 0.05) {
				missing = fmt.Sprintf("the phone does not hear %s (%d samples, level %.3f)", s.UserID, len(heard), discordfake.Level(heard, discord.SampleRate, s.Hz))
				break
			}
			if got := s.Heard(time.Second); !carries(got, discordfake.SampleRate, p.hz, 0.2) {
				missing = fmt.Sprintf("%s does not hear the phone (%d samples, level %.3f)", s.UserID, len(got), discordfake.Level(got, discordfake.SampleRate, p.hz))
				break
			}
		}
		if missing == "" {
			bad = 0
		} else {
			bad++
		}
		if up.IsZero() {
			if missing == "" {
				up = time.Now()
			} else if waited += window; waited > d {
				return 0, fmt.Errorf("no audio both ways within %v: %s; %s; %s", d, missing, note, flowNote(p, speakers))
			}
			continue
		}
		if bad >= 2 {
			return 0, fmt.Errorf("audio broke off after %v: %s; %s; %s", held, missing, note, flowNote(p, speakers))
		}
		if held += window; held >= hold {
			return up.Sub(began), nil
		}
	}
}

// flowNote says what each speaker sent and heard and what the bridge did
// with their frames, for a failure.
func flowNote(p *phone, speakers []*discordfake.Speaker) string {
	var b strings.Builder
	for _, s := range speakers {
		fmt.Fprintf(&b, "%s sent %d heard %d; ", s.UserID, s.Sent(), s.Frames())
	}
	from, to := p.uplink()
	fmt.Fprintf(&b, "in all the phone sent %d frames, the link took %d and sent %d to Discord; ", p.sent.Load(), from, to)
	return b.String() + p.diag()
}

// roomAudio watches a room for its whole life: audio must start both ways
// within start, and from then on every window (life and start count the
// bridge's time, as in bothWays) must bring new audio with
// the speaker's tone to the phone and new audio with the phone's tone to
// the speaker. What arrived before a window does not count, so audio that
// stops is seen at once.
func roomAudio(p *phone, s *discordfake.Speaker, life, start time.Duration) error {
	const window = windowFrames * frameTime
	up, bad := false, 0
	var waited, held time.Duration
	for {
		s.Clear()
		heard, moves := p.window()
		if !moves {
			return errors.New("the bridge stands still")
		}
		toPhone := carries(heard, discord.SampleRate, 700, 0.2)
		toSpeaker := carries(s.Heard(time.Second), discordfake.SampleRate, 1100, 0.2)
		if toPhone && toSpeaker {
			up, bad = true, 0
		} else {
			bad++
		}
		if !up {
			if waited += window; waited > start {
				return fmt.Errorf("no audio after %v (to the phone %v, to the channel %v)", start, toPhone, toSpeaker)
			}
			continue
		}
		if bad >= 2 {
			return fmt.Errorf("audio stopped %v after it started (to the phone %v, to the channel %v)", held, toPhone, toSpeaker)
		}
		if held += window; held >= life {
			return nil
		}
	}
}

// The bot leaves and joins the same channel again right away, room after
// room: every room carries audio both ways for its whole life (#1047).
// NEOPBX_DISCORD_REJOIN_MINUTES runs the loop for that long.
func TestQuickRejoinsKeepTheAudio(t *testing.T) {
	f := startFake(t, discordfake.Options{})
	alice := f.AddSpeaker(discordfake.GuildID, discordfake.ChannelSupport, "1600000000000000001", 700)
	defer alice.Leave()
	m := startManager(t, f, discordfake.Token)
	rooms, until := 6, time.Time{}
	if v := os.Getenv("NEOPBX_DISCORD_REJOIN_MINUTES"); v != "" {
		d, err := time.ParseDuration(v + "m")
		if err != nil {
			t.Fatal(err)
		}
		rooms, until = 1<<30, time.Now().Add(d)
	}
	req := discord.LinkRequest{BotID: 1, GuildID: discordfake.GuildID, ChannelID: discordfake.ChannelSupport, Nick: "Phone connected"}
	n := 0
	for ; n < rooms && (until.IsZero() || time.Now().Before(until)); n++ {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		l, err := m.Open(ctx, req)
		cancel()
		if err != nil {
			t.Fatalf("room %d: %v", n, err)
		}
		p := newPhone(t, l, 1100)
		life := time.Duration(1500+n%5*500) * time.Millisecond
		if err := roomAudio(p, alice, life, 5*time.Second); err != nil {
			toPhone, toDiscord := l.Stats()
			t.Fatalf("room %d: %v; frames to the phone %d, to Discord %d; %s", n, err, toPhone, toDiscord, f.Debug())
		}
		p.hangup()
		l.Close()
	}
	t.Logf("%d rooms carried audio both ways for their whole life", n)
}

// People come into and leave the channel while a phone talks, in four
// channels one after the other: every new person is added to the group,
// and the audio keeps flowing both ways (#1047; under load the fake once
// locked up a speaker's DAVE session and the call's group with it). The
// channels do not run at once: four of them on a CI runner with the race
// detector starve each other's audio for longer than a window.
func TestPeopleComingAndGoingKeepTheAudio(t *testing.T) {
	for i := 0; i < 4; i++ {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			f := startFake(t, discordfake.Options{})
			alice := f.AddSpeaker(discordfake.GuildID, discordfake.ChannelSupport, "1600000000000000001", 700)
			defer alice.Leave()
			m := startManager(t, f, discordfake.Token)
			l := open(t, m, discordfake.ChannelSupport)
			p := newPhone(t, l, 1100)
			for n := 0; n < 4; n++ {
				bob := f.AddSpeaker(discordfake.GuildID, discordfake.ChannelSupport, fmt.Sprintf("16000000000000001%02d", n), 1500)
				if _, err := bothWays(p, []*discordfake.Speaker{alice, bob}, 10*time.Second, 1500*time.Millisecond); err != nil {
					t.Fatalf("person %d: %v; %s", n, err, f.Debug())
				}
				bob.Leave()
			}
		})
	}
}
