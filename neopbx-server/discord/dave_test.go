package discord_test

import (
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/discord"
	"github.com/neodeskapp/neopbx/neopbx-server/discord/discordfake"
)

// A voice gateway that delivers its DAVE messages late, twice, out of
// order or not at all, or changes the group while audio flows: the bot's
// end-to-end encryption falls back into step by itself and the audio
// flows both ways again within a few seconds (#1047).
func TestDAVEFallsBackIntoStep(t *testing.T) {
	const bob = "1600000000000000002"
	cases := []struct {
		name string
		// resyncs: the fault may cost the bot a resync (removed from the
		// group and added again, a gap for the callers). Faults the
		// bridge handles in place must not.
		resyncs bool
		// bends apply to the messages a second speaker's join causes.
		bends []discordfake.Bend
		// act changes the call instead of a second speaker joining.
		act func(f *discordfake.Fake)
		// early: the gateway sends the next epoch's proposals before the
		// transition in flight is executed, and two people join at once.
		early bool
	}{
		{name: "commit twice", bends: []discordfake.Bend{{Op: 29, Twice: true}}},
		{name: "commit late, after the transition", bends: []discordfake.Bend{{Op: 29, Delay: 2500 * time.Millisecond}}},
		{name: "commit lost", resyncs: true, bends: []discordfake.Bend{{Op: 29, Drop: true}}},
		{name: "execute lost", resyncs: true, bends: []discordfake.Bend{{Op: 22, Drop: true}}},
		{name: "execute twice", bends: []discordfake.Bend{{Op: 22, Twice: true}}},
		{name: "proposal lost", resyncs: true, bends: []discordfake.Bend{{Op: 27, Drop: true}}},
		{name: "proposals twice", bends: []discordfake.Bend{{Op: 27, Twice: true}}},
		{name: "proposal for someone the bot was not told about", resyncs: true, bends: []discordfake.Bend{{Op: 11, Delay: 1500 * time.Millisecond}}},
		{name: "next epoch's proposals before the transition is executed", early: true},
		{name: "group recreated while audio flows", act: func(f *discordfake.Fake) { f.RecreateGroup(discordfake.GuildID) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			audioSlot(t)
			f := startFake(t, discordfake.Options{})
			alice := f.AddSpeaker(discordfake.GuildID, discordfake.ChannelSupport, "1600000000000000001", 700)
			defer alice.Leave()
			m := startManager(t, f, discordfake.Token)
			l := open(t, m, discordfake.ChannelSupport)
			p := newPhone(t, l, 1100)
			speakers := []*discordfake.Speaker{alice}
			if _, err := bothWays(p, speakers, 10*time.Second, time.Second); err != nil {
				t.Fatalf("before the fault: %v", err)
			}
			for _, b := range tc.bends {
				f.BendBot(b)
			}
			f.ProposeEarly(tc.early)
			if tc.early {
				// Both joins wait for each other; then the first is
				// proposed, and the second while the first's transition
				// is announced but not executed.
				f.HoldProposals(true)
			}
			if tc.act != nil {
				tc.act(f)
			} else {
				s := f.AddSpeaker(discordfake.GuildID, discordfake.ChannelSupport, bob, 1500)
				defer s.Leave()
				speakers = append(speakers, s)
			}
			if tc.early {
				s := f.AddSpeaker(discordfake.GuildID, discordfake.ChannelSupport, "1600000000000000003", 1300)
				defer s.Leave()
				speakers = append(speakers, s)
				waitFor(t, "both key packages", 20*time.Second, func() bool { return f.Waiting(discordfake.GuildID) == 2 })
				f.HoldProposals(false)
			}
			took, err := bothWays(p, speakers, 8*time.Second, 3*time.Second)
			toPhone, toDiscord := l.Stats()
			if err != nil {
				t.Fatalf("after the fault: %v; bent %v; frames to the phone %d, to Discord %d; %s", err, f.Bent(), toPhone, toDiscord, f.Debug())
			}
			if len(tc.bends) > 0 && len(f.Bent()) == 0 {
				t.Fatalf("the fault %v never happened", tc.bends)
			}
			if n := f.BotInvalids(); n > 0 && !tc.resyncs {
				t.Fatalf("the bot resynced %d times for a fault it can take in place", n)
			}
			if log := logged(t); tc.early && log != "" && !strings.Contains(log, "proposals for the next epoch sent early") {
				t.Fatalf("the gateway never sent proposals early, so the case shows nothing")
			}
			t.Logf("audio both ways again after %v", took.Round(10*time.Millisecond))
		})
	}
}

// breakDAVE makes the bot's encryption fall out of step for good: the
// execution of a second speaker's join never reaches the bot, and the
// gateway ignores the bot's first two requests to be added again.
func breakDAVE(t *testing.T, f *discordfake.Fake) *discordfake.Speaker {
	t.Helper()
	f.BendBot(discordfake.Bend{Op: 22, Drop: true})
	f.IgnoreFromBot(31, 2)
	return f.AddSpeaker(discordfake.GuildID, discordfake.ChannelSupport, "1600000000000000002", 1500)
}

// When resyncing does not bring the encryption back into step, the bot
// leaves the channel and joins it again once, and the audio flows both
// ways again; the room's log line says what happened (#1047).
func TestDAVEThatResyncsCannotFixRejoinsOnce(t *testing.T) {
	f := startFake(t, discordfake.Options{})
	alice := f.AddSpeaker(discordfake.GuildID, discordfake.ChannelSupport, "1600000000000000001", 700)
	defer alice.Leave()
	m := startManager(t, f, discordfake.Token)
	l := open(t, m, discordfake.ChannelSupport)
	p := newPhone(t, l, 1100)
	if _, err := bothWays(p, []*discordfake.Speaker{alice}, 10*time.Second, time.Second); err != nil {
		t.Fatalf("before the fault: %v", err)
	}
	bob := breakDAVE(t, f)
	defer bob.Leave()
	took, err := bothWays(p, []*discordfake.Speaker{alice, bob}, 20*time.Second, 3*time.Second)
	if err != nil {
		t.Fatalf("after the fault: %v; %s", err, f.Debug())
	}
	if n := f.BotJoins(); n != 2 {
		t.Fatalf("the bot joined %d times, want once more", n)
	}
	// The engine was told when the rejoin started and when it was back,
	// to tell the callers.
	for _, want := range []bool{true, false} {
		select {
		case got := <-l.Rejoining():
			if got != want {
				t.Fatalf("Rejoining said %v, want %v", got, want)
			}
		default:
			t.Fatalf("Rejoining did not say %v", want)
		}
	}
	select {
	case <-l.Done():
		t.Fatalf("the link ended: %s %v", l.Reason(), l.Err())
	default:
	}
	t.Logf("audio both ways again after %v", took.Round(10*time.Millisecond))
	l.Close()
	if log := logged(t); log != "" {
		line := ""
		for _, ln := range strings.Split(log, "\n") {
			if strings.Contains(ln, "fell out of step during the call") {
				line = ln
			}
		}
		for _, want := range []string{"times=1", "recovered=0", "rejoins=1", "was never executed", "resynced 2 times", "leaving and joining again"} {
			if !strings.Contains(line, want) {
				t.Errorf("the room's log line lacks %q: %s", want, line)
			}
		}
	}
}

// When the bot cannot join again either, the link ends as lost, so the
// callers hear that the connection to Discord was lost instead of
// silence (#1047).
func TestDAVEThatCannotBeFixedEndsTheLinkAsLost(t *testing.T) {
	f := startFake(t, discordfake.Options{})
	alice := f.AddSpeaker(discordfake.GuildID, discordfake.ChannelSupport, "1600000000000000001", 700)
	defer alice.Leave()
	m := startManager(t, f, discordfake.Token)
	l := open(t, m, discordfake.ChannelSupport)
	p := newPhone(t, l, 1100)
	if _, err := bothWays(p, []*discordfake.Speaker{alice}, 10*time.Second, time.Second); err != nil {
		t.Fatalf("before the fault: %v", err)
	}
	bob := breakDAVE(t, f)
	defer bob.Leave()
	f.DenyInChannel(discordfake.GuildID, discordfake.ChannelSupport, discordfake.PermConnect)
	select {
	case <-l.Done():
	case <-time.After(40 * time.Second):
		t.Fatalf("the link stays open without end-to-end encryption; %s", f.Debug())
	}
	if l.Reason() != discord.ReasonLost {
		t.Fatalf("the link ended with %q (%v)", l.Reason(), l.Err())
	}
}

// Discord re-creates the group while someone talks, and the speaker hears
// of it later than the bot. What it still sends with the old group's keys
// is decrypted with the replaced session (receivers keep the old keys for
// up to ten seconds): no frame is lost to the encryption, and the bot sees
// no reason to resync.
func TestTheChannelStaysAudibleWhileTheGroupIsRecreated(t *testing.T) {
	t.Parallel()
	audioSlot(t)
	f := startFake(t, discordfake.Options{})
	alice := f.AddSpeaker(discordfake.GuildID, discordfake.ChannelSupport, "1600000000000000001", 700)
	defer alice.Leave()
	m := startManager(t, f, discordfake.Token)
	l := open(t, m, discordfake.ChannelSupport)
	p := newPhone(t, l, 1100)
	speakers := []*discordfake.Speaker{alice}
	if _, err := bothWays(p, speakers, 10*time.Second, time.Second); err != nil {
		t.Fatalf("before the re-creation: %v", err)
	}
	f.RecreateGroupLate(discordfake.GuildID, 1500*time.Millisecond)
	time.Sleep(1500 * time.Millisecond)
	if _, err := bothWays(p, speakers, 8*time.Second, 2*time.Second); err != nil {
		t.Fatalf("after the re-creation: %v", err)
	}
	l.Close()
	if n := discord.FramesNotDecrypted(l); n != 0 {
		t.Errorf("%d frames from the channel could not be decrypted", n)
	}
	if log := logged(t); strings.Contains(log, "fell out of step") {
		t.Errorf("the bot saw its encryption out of step: %s", log)
	}
}

// The server may log at debug level (NEOPBX_LOG_LEVEL): dave-go's debug
// lines, which carry prefixes of the sender keys and whole MLS messages,
// still stay out of the log.
func TestNoKeyMaterialInADebugLog(t *testing.T) {
	t.Parallel()
	audioSlot(t)
	f := startFake(t, discordfake.Options{})
	alice := f.AddSpeaker(discordfake.GuildID, discordfake.ChannelSupport, "1600000000000000001", 700)
	defer alice.Leave()
	buf := &logBuffer{}
	m := discord.NewManager(discord.Options{API: f.API(), Gateway: f.Gateway(), Version: "test",
		Log: slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug}))})
	m.SetBots([]discord.BotConfig{{ID: 1, Token: discordfake.Token}})
	t.Cleanup(m.Close)
	l := open(t, m, discordfake.ChannelSupport)
	p := newPhone(t, l, 1100)
	if _, err := bothWays(p, []*discordfake.Speaker{alice}, 10*time.Second, time.Second); err != nil {
		t.Fatal(err)
	}
	l.Close()
	log := buf.String()
	if !strings.Contains(log, "mls group created") {
		t.Fatalf("dave-go's lines do not reach this log, so the test shows nothing: %s", log)
	}
	for _, w := range []string{"secret", "key_prefix", "commit_hex", "wire_hex"} {
		if strings.Contains(log, w) {
			t.Errorf("the log has %q", w)
		}
	}
}

// One member's frames can never be decrypted (a broken client): the bot
// resyncs twice, then waits for a frame it can decrypt instead of having
// Discord rebuild the group every few seconds, which would cost every
// caller audio each time. The phone stays audible in the channel, and the
// member is heard again once its frames are fine.
func TestAMemberWhoseFramesNeverDecryptDoesNotMakeTheBotResyncForever(t *testing.T) {
	t.Parallel()
	audioSlot(t)
	f := startFake(t, discordfake.Options{})
	alice := f.AddSpeaker(discordfake.GuildID, discordfake.ChannelSupport, "1600000000000000001", 700)
	defer alice.Leave()
	m := startManager(t, f, discordfake.Token)
	l := open(t, m, discordfake.ChannelSupport)
	p := newPhone(t, l, 1100)
	speakers := []*discordfake.Speaker{alice}
	if _, err := bothWays(p, speakers, 10*time.Second, time.Second); err != nil {
		t.Fatalf("before: %v", err)
	}
	alice.SendUndecryptable(true)
	time.Sleep(15 * time.Second)
	resyncs := 0
	for _, ln := range strings.Split(logged(t), "\n") {
		if strings.Contains(ln, "discordfake: invalid commit or welcome") && strings.Contains(ln, "user="+discordfake.BotUserID) {
			resyncs++
		}
	}
	if resyncs > 2 {
		t.Errorf("the bot resynced %d times in 15 s for one member's frames", resyncs)
	}
	alice.Clear()
	time.Sleep(300 * time.Millisecond)
	if got := alice.Heard(300 * time.Millisecond); discordfake.Level(got, discordfake.SampleRate, 1100) < 0.2 {
		t.Errorf("the channel does not hear the phone (%d samples)", len(got))
	}
	alice.SendUndecryptable(false)
	if _, err := bothWays(p, speakers, 10*time.Second, time.Second); err != nil {
		t.Fatalf("after the member's frames are fine again: %v", err)
	}
	select {
	case <-l.Done():
		t.Fatalf("the link ended: %s %v", l.Reason(), l.Err())
	default:
	}
}

// Someone who leaves the channel is removed from the group, and the bot
// switches to the new key at once: what the callers say is no longer
// readable with the keys that person had, also if their frames still
// reached them (Discord's DAVE protocol, "Member Remove": about two
// seconds at most) (#1125).
func TestSomeoneWhoLeftCannotDecryptTheCallers(t *testing.T) {
	t.Parallel()
	audioSlot(t)
	f := startFake(t, discordfake.Options{})
	alice := f.AddSpeaker(discordfake.GuildID, discordfake.ChannelSupport, "1600000000000000001", 700)
	defer alice.Leave()
	bob := f.AddSpeaker(discordfake.GuildID, discordfake.ChannelSupport, "1600000000000000002", 1500)
	m := startManager(t, f, discordfake.Token)
	l := open(t, m, discordfake.ChannelSupport)
	p := newPhone(t, l, 1100)
	if _, err := bothWays(p, []*discordfake.Speaker{alice, bob}, 10*time.Second, time.Second); err != nil {
		t.Fatalf("before bob leaves: %v", err)
	}
	bob.LeaveButListen()
	// The removal is executed within the gateway's two seconds; a
	// moment more for frames in flight.
	time.Sleep(3 * time.Second)
	before := bob.Frames()
	time.Sleep(3 * time.Second)
	if n := bob.Frames() - before; n > 0 {
		t.Fatalf("bob decrypted %d of the callers' frames three seconds after leaving", n)
	}
	if _, err := bothWays(p, []*discordfake.Speaker{alice}, 10*time.Second, time.Second); err != nil {
		t.Fatalf("alice after bob left: %v", err)
	}
}

// Discord makes no group for one member, so a caller who is alone in the channel stays
// however long nobody comes, and the bot asks for nothing. Whoever joins and the
// caller hear each other, also after everybody left and somebody else came (#2704).
func TestACallerAloneInTheChannelWaits(t *testing.T) {
	t.Parallel()
	audioSlot(t)
	f := startFake(t, discordfake.Options{})
	m := startManager(t, f, discordfake.Token)
	if err := m.Test(t.Context(), 1, discordfake.GuildID, discordfake.ChannelSupport, 0); err != nil {
		t.Fatalf("the test of an empty channel: %v", err)
	}
	joins := f.BotJoins()
	l := open(t, m, discordfake.ChannelSupport)
	p := newPhone(t, l, 1100)
	time.Sleep(discord.DaveFirstReadyWait + time.Second)
	for i, id := range []string{"1600000000000000001", "1600000000000000002"} {
		if i > 0 {
			time.Sleep(discord.DaveReadyWait + 500*time.Millisecond)
		}
		s := f.AddSpeaker(discordfake.GuildID, discordfake.ChannelSupport, id, 700+400*float64(2*i))
		if _, err := bothWays(p, []*discordfake.Speaker{s}, 10*time.Second, time.Second); err != nil {
			t.Fatalf("person %d: %v; %s", i, err, f.Debug())
		}
		s.Leave()
	}
	if n, inv := f.BotJoins()-joins, f.BotInvalids(); n != 1 || inv != 0 || l.Err() != nil {
		t.Errorf("the bot joined %d times and asked %d times to be added again: %v", n, inv, l.Err())
	}
}
