package discord_test

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/discord"
	"github.com/neodeskapp/neopbx/neopbx-server/discord/discordfake"
)

// testLogs are the tests' logs: the bridge's and the fake's in one, so a
// failure shows both sides of the DAVE group in order.
var testLogs sync.Map // *testing.T -> *slog.Logger

// testLog is a test's log. It is printed when the test fails;
// DISCORD_TEST_LOG prints it as it comes, with the bridge's debug lines.
func testLog(t *testing.T) *slog.Logger {
	if l, ok := testLogs.Load(t); ok {
		return l.(*slog.Logger)
	}
	var l *slog.Logger
	if os.Getenv("DISCORD_TEST_LOG") != "" {
		l = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug}))
	} else {
		buf := &logBuffer{}
		testBuffers.Store(t, buf)
		t.Cleanup(func() { testBuffers.Delete(t) })
		l = slog.New(slog.NewTextHandler(buf, nil))
		t.Cleanup(func() {
			if t.Failed() {
				t.Logf("the bridge's and the fake's log:\n%s", buf.String())
			}
		})
	}
	t.Cleanup(func() { testLogs.Delete(t) })
	testLogs.Store(t, l)
	return l
}

// testBuffers hold the tests' logs while DISCORD_TEST_LOG is unset.
var testBuffers sync.Map // *testing.T -> *logBuffer

// logged is what a test logged so far; "" with DISCORD_TEST_LOG set.
func logged(t *testing.T) string {
	if b, ok := testBuffers.Load(t); ok {
		return b.(*logBuffer).String()
	}
	return ""
}

type logBuffer struct {
	mu  sync.Mutex
	buf strings.Builder
}

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *logBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// audioSlots limits how many tests that measure audio in real time run at
// once: each runs a fake Discord, a bridge and Opus coders that must keep
// up with 20 ms frames, so on a small or busy runner too many at once
// measure the machine instead of the bridge. Half the CPUs, at least one.
var audioSlots = make(chan struct{}, max(1, runtime.GOMAXPROCS(0)/2))

// audioSlot waits for a slot and gives it back when the test ends. Call it
// right after t.Parallel.
func audioSlot(t *testing.T) {
	audioSlots <- struct{}{}
	t.Cleanup(func() { <-audioSlots })
}

func startFake(t *testing.T, o discordfake.Options) *discordfake.Fake {
	t.Helper()
	if o.Log == nil {
		o.Log = testLog(t)
	}
	f, err := discordfake.New(o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	return f
}

func startManager(t *testing.T, f *discordfake.Fake, token string) *discord.Manager {
	t.Helper()
	m := discord.NewManager(discord.Options{API: f.API(), Gateway: f.Gateway(), Log: testLog(t), Version: "test"})
	m.SetBots([]discord.BotConfig{{ID: 1, Token: token}})
	t.Cleanup(m.Close)
	return m
}

func waitFor(t *testing.T, what string, d time.Duration, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("waited %v for %s", d, what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// phone plays Asterisk's part: it connects to the link over AudioSocket,
// names the link's UUID, sends a tone as 16 kHz linear audio and keeps
// what comes back.
type phone struct {
	diag  func() string
	conn  net.Conn
	mu    sync.Mutex
	heard []int16
	hz    float64
	amp   float64 // the tone's peak, 8000 when 0
	muted bool
	// still sends nothing at all, as Asterisk does while its only caller is
	// muted.
	still atomic.Bool
	stop  chan struct{}
	once  sync.Once
	// sent counts the 20 ms frames the phone sent; uplink reads the
	// link's frames from the phone and to Discord.
	sent   atomic.Int64
	uplink func() (fromPhone, toDiscord int64)
}

func newPhone(t *testing.T, l *discord.Link, hz float64) *phone {
	t.Helper()
	conn, err := net.Dial("tcp", l.Address())
	if err != nil {
		t.Fatal(err)
	}
	id, err := hex.DecodeString(strings.ReplaceAll(l.Session(), "-", ""))
	if err != nil || len(id) != 16 {
		t.Fatalf("session %q", l.Session())
	}
	if _, err := conn.Write(append([]byte{0x01, 0x00, 0x10}, id...)); err != nil {
		t.Fatal(err)
	}
	p := &phone{conn: conn, hz: hz, stop: make(chan struct{}), diag: func() string { return "flow: " + discord.Flow(l) },
		uplink: func() (int64, int64) { _, toDiscord := l.Stats(); return discord.FromPhone(l), toDiscord }}
	go p.send()
	go p.recv()
	t.Cleanup(p.hangup)
	return p
}

// hangup ends the phone's call, as Asterisk does when the media channel
// goes.
func (p *phone) hangup() {
	p.once.Do(func() {
		close(p.stop)
		p.conn.Close()
	})
}

// setTone changes the phone's tone.
func (p *phone) setTone(hz float64) {
	p.mu.Lock()
	p.hz = hz
	p.mu.Unlock()
}

func (p *phone) setMuted(m bool) {
	p.mu.Lock()
	p.muted = m
	p.mu.Unlock()
}

func (p *phone) send() {
	tk := time.NewTicker(20 * time.Millisecond)
	defer tk.Stop()
	phase := 0.0
	for {
		select {
		case <-p.stop:
			return
		case <-tk.C:
		}
		if p.still.Load() {
			continue
		}
		p.mu.Lock()
		muted, amp, hz := p.muted, p.amp, p.hz
		p.mu.Unlock()
		if amp == 0 {
			amp = 8000
		}
		msg := make([]byte, 3+discord.FrameLen*2)
		msg[0] = 0x12
		binary.BigEndian.PutUint16(msg[1:3], uint16(discord.FrameLen*2))
		for i := 0; i < discord.FrameLen; i++ {
			v := 0.0
			if !muted {
				v = amp * math.Sin(phase)
			}
			phase += 2 * math.Pi * hz / discord.SampleRate
			binary.LittleEndian.PutUint16(msg[3+2*i:], uint16(int16(v)))
		}
		if _, err := p.conn.Write(msg); err != nil {
			return
		}
		p.sent.Add(1)
	}
}

func (p *phone) recv() {
	var h [3]byte
	for {
		if _, err := io.ReadFull(p.conn, h[:]); err != nil {
			return
		}
		buf := make([]byte, binary.BigEndian.Uint16(h[1:3]))
		if _, err := io.ReadFull(p.conn, buf); err != nil {
			return
		}
		if h[0] != 0x12 {
			continue
		}
		p.mu.Lock()
		for i := 0; i+1 < len(buf); i += 2 {
			p.heard = append(p.heard, int16(binary.LittleEndian.Uint16(buf[i:])))
		}
		if len(p.heard) > 3*discord.SampleRate {
			p.heard = append([]int16(nil), p.heard[len(p.heard)-3*discord.SampleRate:]...)
		}
		p.mu.Unlock()
	}
}

func (p *phone) last(d time.Duration) []int16 {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := int(d.Seconds() * discord.SampleRate)
	if n > len(p.heard) {
		n = len(p.heard)
	}
	return append([]int16(nil), p.heard[len(p.heard)-n:]...)
}

func (p *phone) clear() {
	p.mu.Lock()
	p.heard = nil
	p.mu.Unlock()
}

// hears waits until the last half second of what the phone got holds hz.
func phoneHears(t *testing.T, p *phone, hz float64) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		heard := p.last(500 * time.Millisecond)
		level := discordfake.Level(heard, discord.SampleRate, hz)
		if level > 0.2 {
			return
		}
		if time.Now().After(deadline) {
			var peak int16
			for _, v := range heard {
				peak = max(peak, v, -v)
			}
			t.Fatalf("the phone does not hear %v Hz: level %.3f in %d samples, peak %d, link %s", hz, level, len(heard), peak, p.diag())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func speakerHears(t *testing.T, s *discordfake.Speaker, hz float64) {
	t.Helper()
	waitFor(t, "the speaker to hear the phone's tone", 10*time.Second, func() bool {
		return discordfake.Level(s.Heard(500*time.Millisecond), discordfake.SampleRate, hz) > 0.2
	})
}

func open(t *testing.T, m *discord.Manager, channel string) *discord.Link {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	l, err := m.Open(ctx, discord.LinkRequest{BotID: 1, GuildID: discordfake.GuildID, ChannelID: channel, Nick: "Phone connected"})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(l.Close)
	return l
}

// A phone's tone reaches a person in the channel, and two people's tones
// reach the phone, both through DAVE and the transport encryption; the
// bot shows a nickname while it is there and takes it back after.
func TestAudioFlowsBothWaysThroughDAVE(t *testing.T) {
	for _, mode := range []string{"aead_aes256_gcm_rtpsize", "aead_xchacha20_poly1305_rtpsize"} {
		t.Run(mode, func(t *testing.T) {
			f := startFake(t, discordfake.Options{Modes: []string{mode}})
			alice := f.AddSpeaker(discordfake.GuildID, discordfake.ChannelSupport, "1600000000000000001", 700)
			defer alice.Leave()
			m := startManager(t, f, discordfake.Token)
			l := open(t, m, discordfake.ChannelSupport)
			if got := f.BotNick(discordfake.GuildID); got != "Phone connected" {
				t.Fatalf("the bot's nickname is %q while it is in the channel", got)
			}
			waitFor(t, "end-to-end encryption", 10*time.Second, l.Ready)
			p := newPhone(t, l, 1100)
			p.diag = func() string {
				toPhone, toDiscord := l.Stats()
				return fmt.Sprintf("to phone %d, to Discord %d, alice sent %d heard %d", toPhone, toDiscord, alice.Sent(), alice.Frames())
			}
			phoneHears(t, p, 700)
			speakerHears(t, alice, 1100)

			bob := f.AddSpeaker(discordfake.GuildID, discordfake.ChannelSupport, "1600000000000000002", 1500)
			defer bob.Leave()
			alt := p.diag
			p.diag = func() string {
				return fmt.Sprintf("%s, bob ready %v sent %d heard %d, %s", alt(), bob.Ready(), bob.Sent(), bob.Frames(), f.Debug())
			}
			phoneHears(t, p, 1500)
			phoneHears(t, p, 700)
			speakerHears(t, bob, 1100)
			speakerHears(t, alice, 1100)

			l.Close()
			waitFor(t, "the bot to leave", 5*time.Second, func() bool { return f.BotChannel(discordfake.GuildID) == "" })
			if got := f.BotNick(discordfake.GuildID); got != "" {
				t.Fatalf("the bot kept the nickname %q after leaving", got)
			}
		})
	}
}

// While the phone is silent the bot sends nothing, so Discord shows it as
// silent; it speaks again when the phone does.
func TestSilenceOnThePhoneSendsNothing(t *testing.T) {
	f := startFake(t, discordfake.Options{})
	alice := f.AddSpeaker(discordfake.GuildID, discordfake.ChannelSupport, "1600000000000000001", 700)
	defer alice.Leave()
	m := startManager(t, f, discordfake.Token)
	l := open(t, m, discordfake.ChannelSupport)
	waitFor(t, "end-to-end encryption", 10*time.Second, l.Ready)
	p := newPhone(t, l, 1100)
	speakerHears(t, alice, 1100)
	p.setMuted(true)
	time.Sleep(800 * time.Millisecond)
	before := alice.Frames()
	time.Sleep(600 * time.Millisecond)
	if got := alice.Frames() - before; got > 0 {
		t.Fatalf("the bot sent %d frames while the phone was silent", got)
	}
	p.setMuted(false)
	speakerHears(t, alice, 1100)
}

// While nobody in the channel speaks the phone still gets audio every
// 20 ms, silence: Asterisk passes on only what it gets, and a provider
// ends a call that brings it nothing for a while.
func TestSilenceInTheChannelStillReachesThePhone(t *testing.T) {
	f := startFake(t, discordfake.Options{})
	alice := f.AddSpeaker(discordfake.GuildID, discordfake.ChannelSupport, "1600000000000000001", 700)
	defer alice.Leave()
	m := startManager(t, f, discordfake.Token)
	l := open(t, m, discordfake.ChannelSupport)
	waitFor(t, "end-to-end encryption", 10*time.Second, l.Ready)
	p := newPhone(t, l, 1100)
	phoneHears(t, p, 700)
	alice.Talk(false)
	// What she said last leaves the jitter buffer.
	time.Sleep(time.Second)
	p.clear()
	time.Sleep(time.Second)
	heard := p.last(time.Second)
	if len(heard) < discord.SampleRate*8/10 {
		t.Fatalf("the phone got %d samples in a second of silence in the channel, want about %d", len(heard), discord.SampleRate)
	}
	for _, v := range heard {
		if v != 0 {
			t.Fatalf("the phone got sample %d while nobody in the channel spoke", v)
		}
	}
	alice.Talk(true)
	phoneHears(t, p, 700)
}

// A voice server that stops answering is resumed once. The heartbeat it
// left unanswered does not count against the new socket: the bot would
// close that one at its first beat, and every one after it.
func TestAStalledVoiceServerIsResumedOnce(t *testing.T) {
	f := startFake(t, discordfake.Options{HeartbeatMillis: 300})
	alice := f.AddSpeaker(discordfake.GuildID, discordfake.ChannelSupport, "1600000000000000001", 700)
	defer alice.Leave()
	m := startManager(t, f, discordfake.Token)
	l := open(t, m, discordfake.ChannelSupport)
	waitFor(t, "end-to-end encryption", 10*time.Second, l.Ready)
	p := newPhone(t, l, 1100)
	phoneHears(t, p, 700)
	f.StallVoice(discordfake.GuildID)
	waitFor(t, "a resume of the voice connection", 10*time.Second, func() bool { return f.VoiceResumes() >= 1 })
	// Six heartbeats on the resumed socket.
	time.Sleep(1800 * time.Millisecond)
	if got := f.VoiceResumes(); got != 1 {
		t.Fatalf("the bot resumed the voice connection %d times after one stall", got)
	}
	p.clear()
	alice.Clear()
	phoneHears(t, p, 700)
	speakerHears(t, alice, 1100)
	select {
	case <-l.Done():
		t.Fatalf("the link ended after the stall: %s %v", l.Reason(), l.Err())
	default:
	}
}

// Discord closes a voice socket that gets a message before the bot resumed
// the session on it. While the resume runs, a caller who starts to talk
// causes no "speaking" there and DAVE's messages wait; both go out once the
// session is resumed (#1186).
func TestNothingGoesOutOnAVoiceSocketBeforeTheResume(t *testing.T) {
	f := startFake(t, discordfake.Options{HeartbeatMillis: 300})
	alice := f.AddSpeaker(discordfake.GuildID, discordfake.ChannelSupport, "1600000000000000001", 700)
	defer alice.Leave()
	m := startManager(t, f, discordfake.Token)
	l := open(t, m, discordfake.ChannelSupport)
	waitFor(t, "end-to-end encryption", 10*time.Second, l.Ready)
	p := newPhone(t, l, 1100)
	speakerHears(t, alice, 1100)
	p.setMuted(true)
	waitFor(t, "the bot to stop speaking", 10*time.Second, func() bool { return !f.BotSpeaking(discordfake.GuildID) })
	f.DelayVoiceHello(time.Second)
	f.StallVoice(discordfake.GuildID)
	waitFor(t, "a new voice socket", 10*time.Second, func() bool { return f.VoiceHellosHeld() == 1 })
	p.setMuted(false)
	time.Sleep(300 * time.Millisecond)
	discord.ResyncDAVE(l)
	waitFor(t, "the resume", 10*time.Second, func() bool { return f.VoiceResumes() == 1 })
	waitFor(t, "speaking after the resume", 10*time.Second, func() bool { return f.BotSpeaking(discordfake.GuildID) })
	waitFor(t, "the bot's request to be added again", 10*time.Second, func() bool { return f.BotInvalids() == 1 })
	if _, err := bothWays(p, []*discordfake.Speaker{alice}, 10*time.Second, time.Second); err != nil {
		t.Fatalf("after the resume: %v; %s", err, f.Debug())
	}
	if n := f.VoiceEarly(); n != 0 {
		t.Fatalf("the bot sent %d messages on a voice socket before the resume", n)
	}
	// A bot that spoke when the socket broke says so again on the new one.
	f.DelayVoiceHello(0)
	f.StallVoice(discordfake.GuildID)
	waitFor(t, "the second resume", 10*time.Second, func() bool { return f.VoiceResumes() == 2 })
	waitFor(t, "speaking after the second resume", 10*time.Second, func() bool { return f.BotSpeaking(discordfake.GuildID) })
}

// The bot follows a channel to another voice server and the audio goes on.
func TestTheBotFollowsAMovedVoiceServer(t *testing.T) {
	f := startFake(t, discordfake.Options{})
	alice := f.AddSpeaker(discordfake.GuildID, discordfake.ChannelSupport, "1600000000000000001", 700)
	defer alice.Leave()
	m := startManager(t, f, discordfake.Token)
	l := open(t, m, discordfake.ChannelSupport)
	waitFor(t, "end-to-end encryption", 10*time.Second, l.Ready)
	p := newPhone(t, l, 1100)
	phoneHears(t, p, 700)
	f.MoveVoiceServer(discordfake.GuildID)
	p.clear()
	alice.Clear()
	phoneHears(t, p, 700)
	speakerHears(t, alice, 1100)
	select {
	case <-l.Done():
		t.Fatalf("the link ended after the move: %s %v", l.Reason(), l.Err())
	default:
	}
}

// A dropped gateway is resumed, and the call in the channel goes on.
func TestADroppedGatewayIsResumed(t *testing.T) {
	f := startFake(t, discordfake.Options{})
	alice := f.AddSpeaker(discordfake.GuildID, discordfake.ChannelSupport, "1600000000000000001", 700)
	defer alice.Leave()
	m := startManager(t, f, discordfake.Token)
	l := open(t, m, discordfake.ChannelSupport)
	waitFor(t, "end-to-end encryption", 10*time.Second, l.Ready)
	p := newPhone(t, l, 1100)
	phoneHears(t, p, 700)
	f.DropGateway()
	waitFor(t, "a resume", 15*time.Second, func() bool { return f.Resumes() >= 1 })
	p.clear()
	phoneHears(t, p, 700)
	if f.Identifies() != 1 {
		t.Fatalf("the bot identified %d times; a drop must resume", f.Identifies())
	}
	if s := m.Status(1); s.State != discord.StateConnected {
		t.Fatalf("after the resume the bot is %s", s.State)
	}
}

// Removing the bot from the channel ends the link with that reason.
func TestRemovingTheBotEndsTheLink(t *testing.T) {
	f := startFake(t, discordfake.Options{})
	m := startManager(t, f, discordfake.Token)
	l := open(t, m, discordfake.ChannelSupport)
	f.KickBot(discordfake.GuildID)
	select {
	case <-l.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the link did not end after the bot was removed")
	}
	if l.Reason() != discord.ReasonBotRemoved {
		t.Fatalf("the link ended with %q", l.Reason())
	}
}

// A refused token, a missing permission and a second channel of the same
// server each fail with their own error.
func TestRefusals(t *testing.T) {
	t.Run("token", func(t *testing.T) {
		f := startFake(t, discordfake.Options{})
		f.RefuseToken(true)
		m := startManager(t, f, discordfake.Token)
		waitFor(t, "the bot to be refused", 10*time.Second, func() bool { return m.Status(1).State == discord.StateRefused })
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := m.Test(ctx, 1, discordfake.GuildID, discordfake.ChannelSupport, 0); !errors.Is(err, discord.ErrTokenRefused) && !errors.Is(err, discord.ErrBotOff) {
			t.Fatalf("a refused token tested as %v", err)
		}
	})
	t.Run("connect permission", func(t *testing.T) {
		f := startFake(t, discordfake.Options{})
		f.DenyInChannel(discordfake.GuildID, discordfake.ChannelSupport, discordfake.PermConnect)
		m := startManager(t, f, discordfake.Token)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		err := m.Test(ctx, 1, discordfake.GuildID, discordfake.ChannelSupport, 0)
		var pe *discord.PermissionError
		if !errors.As(err, &pe) || len(pe.Missing) != 1 || pe.Missing[0] != "connect" {
			t.Fatalf("a channel without the connect permission tested as %v", err)
		}
		// The other channel still works.
		if err := m.Test(ctx, 1, discordfake.GuildID, discordfake.ChannelLounge, 100*time.Millisecond); err != nil {
			t.Fatalf("the lounge: %v", err)
		}
	})
	t.Run("nickname permission", func(t *testing.T) {
		f := startFake(t, discordfake.Options{})
		f.SetBotPerms(discordfake.GuildID, discordfake.PermViewChannel|discordfake.PermConnect|discordfake.PermSpeak)
		m := startManager(t, f, discordfake.Token)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		err := m.Test(ctx, 1, discordfake.GuildID, discordfake.ChannelSupport, 0)
		var pe *discord.PermissionError
		if !errors.As(err, &pe) || len(pe.Missing) != 1 || pe.Missing[0] != "change_nickname" {
			t.Fatalf("a bot that cannot show it is a phone tested as %v", err)
		}
		if f.BotChannel(discordfake.GuildID) != "" {
			t.Fatal("the bot joined although nobody could see that a phone listens")
		}
	})
	t.Run("hidden channel", func(t *testing.T) {
		// Since November 2026 Discord sends a channel the bot may not view
		// with a placeholder name and the obfuscated flag; the live test
		// against Discord showed exactly that.
		f := startFake(t, discordfake.Options{})
		f.DenyInChannel(discordfake.GuildID, discordfake.ChannelSupport, discordfake.PermViewChannel)
		m := startManager(t, f, discordfake.Token)
		support := func() discord.Channel {
			list, _ := m.Bot(1).VoiceChannels(discordfake.GuildID)
			for _, c := range list {
				if c.ID == discordfake.ChannelSupport {
					return c
				}
			}
			return discord.Channel{}
		}
		waitFor(t, "the hidden channel", 10*time.Second, func() bool { return support().ID != "" })
		if c := support(); !c.Hidden() {
			t.Fatalf("a channel Discord hides is listed as %+v", c)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		err := m.Test(ctx, 1, discordfake.GuildID, discordfake.ChannelSupport, 0)
		var pe *discord.PermissionError
		if !errors.As(err, &pe) || len(pe.Missing) != 1 || pe.Missing[0] != "view_channel" {
			t.Fatalf("a hidden channel tested as %v", err)
		}
		if f.BotJoins() != 0 {
			t.Fatal("the bot tried a channel it may not view")
		}
		// Given View Channel, Discord sends the whole channel again.
		f.DenyInChannel(discordfake.GuildID, discordfake.ChannelSupport, 0)
		waitFor(t, "the channel to show", 10*time.Second, func() bool { return support().Name == "Support" && !support().Hidden() })
		if err := m.Test(ctx, 1, discordfake.GuildID, discordfake.ChannelSupport, 100*time.Millisecond); err != nil {
			t.Fatalf("the channel after View Channel came back: %v", err)
		}
	})
	t.Run("busy", func(t *testing.T) {
		f := startFake(t, discordfake.Options{})
		m := startManager(t, f, discordfake.Token)
		open(t, m, discordfake.ChannelSupport)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, err := m.Open(ctx, discord.LinkRequest{BotID: 1, GuildID: discordfake.GuildID, ChannelID: discordfake.ChannelLounge})
		if !errors.Is(err, discord.ErrChannelBusy) {
			t.Fatalf("a second channel of the same server opened with %v", err)
		}
	})
}

// A link opened while the last link of the same server is still leaving
// waits for that leave to finish: the old leave must neither reset the new
// link's nickname nor take the bot out of the channel (#959).
func TestALinkOpenedWhileTheLastLeavesWaitsForIt(t *testing.T) {
	f := startFake(t, discordfake.Options{})
	m := startManager(t, f, discordfake.Token)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	req := discord.LinkRequest{BotID: 1, GuildID: discordfake.GuildID, ChannelID: discordfake.ChannelSupport, Nick: "Phone connected"}
	first, err := m.Open(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	release := f.HoldNickResets()
	defer release()
	go first.Close()
	waitFor(t, "the first link to start leaving", 5*time.Second, func() bool { return f.HeldNickResets() == 1 })

	type result struct {
		l   *discord.Link
		err error
	}
	opened := make(chan result, 1)
	go func() {
		l, err := m.Open(ctx, req)
		opened <- result{l, err}
	}()
	var second result
	select {
	case second = <-opened:
	case <-time.After(time.Second):
	}
	release()
	if second.l == nil && second.err == nil {
		second = <-opened
	}
	if second.err != nil {
		t.Fatalf("the second link: %v", second.err)
	}
	defer second.l.Close()
	<-first.Done()
	waitFor(t, "the bot to be in the channel", 5*time.Second, func() bool {
		return f.BotChannel(discordfake.GuildID) == discordfake.ChannelSupport
	})
	time.Sleep(200 * time.Millisecond)
	if got := f.BotNick(discordfake.GuildID); got != "Phone connected" {
		t.Errorf("the bot's nickname is %q while the second link is in the channel", got)
	}
	if got := f.BotChannel(discordfake.GuildID); got != discordfake.ChannelSupport {
		t.Errorf("the bot is in %q while the second link is open", got)
	}
	select {
	case <-second.l.Done():
		t.Errorf("the second link ended: %s", second.l.Reason())
	default:
	}
}

// Discord confirms a leave only after the bot gave up waiting for it, and
// the confirmation comes while the channel's next link joins: it is the
// old leave's, not a removal of the new link (#1048).
func TestALateLeaveConfirmationDoesNotEndTheNextLink(t *testing.T) {
	f := startFake(t, discordfake.Options{})
	m := startManager(t, f, discordfake.Token)
	first := open(t, m, discordfake.ChannelSupport)
	f.DelayLeaveConfirmations(6 * time.Second)
	first.Close()
	f.DelayLeaveConfirmations(0)
	second := open(t, m, discordfake.ChannelSupport)
	waitFor(t, "the bot to be in the channel", 5*time.Second, func() bool {
		return f.BotChannel(discordfake.GuildID) == discordfake.ChannelSupport
	})
	time.Sleep(500 * time.Millisecond)
	select {
	case <-second.Done():
		t.Fatalf("the next link ended: %s %v", second.Reason(), second.Err())
	default:
	}
	// A removal after the next link joined still ends it.
	f.KickBot(discordfake.GuildID)
	select {
	case <-second.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the link did not end after the bot was removed")
	}
	if second.Reason() != discord.ReasonBotRemoved {
		t.Fatalf("the link ended with %q", second.Reason())
	}
}

// When the uplink cannot keep up (a busy server), the callers' voice
// reaches the channel late by a bounded delay: the oldest audio gives way
// instead of the delay growing for the rest of the call (#1136).
func TestASlowUplinkKeepsTheDelayDown(t *testing.T) {
	f := startFake(t, discordfake.Options{})
	alice := f.AddSpeaker(discordfake.GuildID, discordfake.ChannelSupport, "1600000000000000001", 700)
	defer alice.Leave()
	m := startManager(t, f, discordfake.Token)
	l := open(t, m, discordfake.ChannelSupport)
	waitFor(t, "end-to-end encryption", 10*time.Second, l.Ready)
	p := newPhone(t, l, 1100)
	speakerHears(t, alice, 1100)
	// Each frame now takes 30 ms to go out, for three seconds.
	discord.SlowUplink(l, 30*time.Millisecond)
	time.Sleep(3 * time.Second)
	p.setTone(1300)
	switched := time.Now()
	waitFor(t, "the speaker to hear the new tone", 5*time.Second, func() bool {
		return discordfake.Level(alice.Heard(200*time.Millisecond), discordfake.SampleRate, 1300) > 0.2
	})
	if d := time.Since(switched); d > 800*time.Millisecond {
		t.Fatalf("the channel heard the phone %v late (dropped %d frames to keep up)", d.Round(10*time.Millisecond), discord.PhoneDropped(l))
	}
	if discord.PhoneDropped(l) == 0 {
		t.Fatal("the uplink dropped nothing although it could not keep up")
	}
}

// A join that fails (here the bot may no longer connect) ends with the bot
// asking Discord to take it out of the channel. Discord's confirmation is
// then the bot's own leave and not a removal, so a link that joins again
// to repair its connection and fails ends as lost: its callers hear that
// the connection broke, not that the phone was removed (#1047).
func TestTheLeaveAfterAFailedJoinIsNotARemoval(t *testing.T) {
	f := startFake(t, discordfake.Options{})
	alice := f.AddSpeaker(discordfake.GuildID, discordfake.ChannelSupport, "1600000000000000001", 700)
	defer alice.Leave()
	m := startManager(t, f, discordfake.Token)
	l := open(t, m, discordfake.ChannelSupport)
	waitFor(t, "end-to-end encryption", 10*time.Second, l.Ready)
	f.DenyInChannel(discordfake.GuildID, discordfake.ChannelSupport, discordfake.PermConnect)
	if err := discord.JoinAgain(l, time.Second); err == nil {
		t.Fatal("the bot joined without the permission to connect")
	}
	waitFor(t, "Discord to take the bot out", 5*time.Second, func() bool { return f.BotChannel(discordfake.GuildID) == "" })
	// The link itself waits two seconds before it reacts to its voice
	// connection closing; a removal would end it at once.
	select {
	case <-l.Done():
		if l.Reason() == discord.ReasonBotRemoved {
			t.Fatalf("the leave after the failed join ended the link as %q", l.Reason())
		}
	case <-time.After(time.Second):
	}
}

// A bot that is in a channel for a sound only leaves it for a call in another
// channel of the server; one that callers need there does not.
func TestABotThereForASoundGivesWay(t *testing.T) {
	f := startFake(t, discordfake.Options{})
	m := startManager(t, f, discordfake.Token)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	first, err := m.Open(ctx, discord.LinkRequest{BotID: 1, GuildID: discordfake.GuildID, ChannelID: discordfake.ChannelSupport, Nick: "Phone connected", GivesWay: true})
	if err != nil {
		t.Fatal(err)
	}
	lounge := discord.LinkRequest{BotID: 1, GuildID: discordfake.GuildID, ChannelID: discordfake.ChannelLounge, Nick: "Phone connected"}
	first.GiveWay(false)
	if _, err := m.Open(ctx, lounge); !errors.Is(err, discord.ErrChannelBusy) {
		t.Fatalf("a bot callers need left its channel: %v", err)
	}
	first.GiveWay(true)
	second, err := m.Open(ctx, lounge)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	if got := first.Reason(); got != discord.ReasonGaveWay {
		t.Fatalf("the first link ended as %q", got)
	}
	if got := f.BotChannel(discordfake.GuildID); got != discordfake.ChannelLounge {
		t.Fatalf("the bot is in %q", got)
	}
}
