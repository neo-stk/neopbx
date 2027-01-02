package discord_test

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/discord"
)

// lockedBuffer keeps log lines for a test to look at, also while other
// goroutines write.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
	t   *testing.T
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.t.Log(strings.TrimSpace(string(p)))
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// TestALiveDiscordChannel runs the bridge against the real Discord with a
// bot's token, server and voice channel from NEOPBX_DISCORD_LIVE_TOKEN,
// NEOPBX_DISCORD_LIVE_GUILD and NEOPBX_DISCORD_LIVE_CHANNEL
// (docs/discord.md, "Checking with a real bot"); without them it skips.
// The phone is played over AudioSocket as Asterisk does: two seconds of a
// quiet tone, five seconds muted, then Asterisk's hangup. The bot stays
// about ten seconds in the channel. The call tests cannot do this: their
// network has no way out.
func TestALiveDiscordChannel(t *testing.T) {
	token := os.Getenv("NEOPBX_DISCORD_LIVE_TOKEN")
	guild, channel := os.Getenv("NEOPBX_DISCORD_LIVE_GUILD"), os.Getenv("NEOPBX_DISCORD_LIVE_CHANNEL")
	if token == "" || guild == "" || channel == "" {
		t.Skip("no live Discord bot given")
	}
	logs := &lockedBuffer{t: t}
	m := discord.NewManager(discord.Options{Version: "live-test", Log: slog.New(slog.NewTextHandler(logs, nil))})
	m.SetBots([]discord.BotConfig{{ID: 1, Token: token}})
	token = ""
	t.Cleanup(m.Close)
	waitFor(t, "the gateway", 30*time.Second, func() bool { return m.Status(1).State == discord.StateConnected })
	bot := m.Bot(1)
	waitFor(t, "the server", 10*time.Second, func() bool {
		list, err := bot.VoiceChannels(guild)
		return err == nil && len(list) > 0
	})

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := m.Test(ctx, 1, guild, channel, 0); err != nil {
		t.Fatalf("the Test of the channel: %v", err)
	}
	waitFor(t, "the Test to leave", 15*time.Second, func() bool { return bot.InVoice(guild) == "" })

	l, err := m.Open(ctx, discord.LinkRequest{BotID: 1, GuildID: guild, ChannelID: channel, Nick: "Phone connected"})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(l.Close)
	p := newPhone(t, l, 440)
	p.mu.Lock()
	p.amp = 2000 // about -24 dBFS
	p.mu.Unlock()
	waitFor(t, "the bot in the channel", 15*time.Second, func() bool { return bot.InVoice(guild) == channel })
	if nick, err := bot.Nick(ctx, guild); err != nil || nick != "Phone connected" {
		t.Errorf("the bot's nickname in the call: %q, %v", nick, err)
	}
	t.Logf("people in the channel besides the bot: %d", bot.HumansIn(guild, channel))
	time.Sleep(2 * time.Second)
	p.setMuted(true)
	time.Sleep(5 * time.Second)
	select {
	case <-l.Done():
		t.Fatalf("the link ended while the phone was on")
	default:
	}
	// The caller hangs up: Asterisk ends the media channel with its hangup
	// frame, and the engine closes the link once no caller is left.
	if _, err := p.conn.Write([]byte{0x00, 0x00, 0x00}); err != nil {
		t.Fatal(err)
	}
	l.Close()
	select {
	case <-l.Done():
	case <-ctx.Done():
		t.Fatal("the link did not end after the hangup")
	}
	waitFor(t, "the bot to leave", 15*time.Second, func() bool { return bot.InVoice(guild) == "" })
	if nick, err := bot.Nick(ctx, guild); err != nil || nick != "" {
		t.Errorf("the bot's nickname after the call: %q, %v", nick, err)
	}

	out := logs.String()
	if strings.Contains(out, "connection dropped") {
		t.Error("a Discord connection dropped during the call")
	}
	mode := regexp.MustCompile(`msg="connected to a Discord voice server".* mode=(\S+) dave_protocol_version=(\d+)`).FindAllStringSubmatch(out, -1)
	if len(mode) == 0 {
		t.Fatal("no voice server connection logged")
	}
	for _, mm := range mode {
		if v, _ := strconv.Atoi(mm[2]); v == 0 {
			t.Errorf("Discord chose no DAVE (mode %s)", mm[1])
		}
	}
	// The last link is the call's; the one before is the Test's.
	ends := regexp.MustCompile(`msg="left a Discord voice channel".* frames_to_discord=(\d+)`).FindAllStringSubmatch(out, -1)
	if len(ends) == 0 {
		t.Fatal("no end of the link logged")
	}
	if n, _ := strconv.Atoi(ends[len(ends)-1][1]); n < 50 {
		t.Errorf("only %d frames went to Discord for two seconds of tone", n)
	}
}
