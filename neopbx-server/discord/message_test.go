package discord_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/discord"
	"github.com/neodeskapp/neopbx/neopbx-server/discord/discordfake"
)

// Text from outside is plain in a message: no formatting, no link, no
// mention, one line.
func TestTextFromOutsideIsPlain(t *testing.T) {
	for in, want := range map[string]string{
		"Alice Example":                "Alice Example",
		"**bold** _x_ `y` ~~z~~":       `\*\*bold\*\* \_x\_ \` + "`y\\`" + ` \~\~z\~\~`,
		"@everyone":                    "\\@\u200beveryone",
		"<@&1400000000000000002>":      "\\<\\@\u200b\\&1400000000000000002\\>",
		"[click](https://evil.test)":   `\[click\]\(https\:\/\/evil\.test\)`,
		"two\nlines\t\u202eand tricks": "two lines and tricks",
	} {
		if got := discord.EscapeText(in, 80); got != want {
			t.Errorf("%q became %q, want %q", in, got, want)
		}
	}
	if got := discord.EscapeText(strings.Repeat("a", 200), 80); len([]rune(got)) != 80 {
		t.Errorf("a long name has %d characters", len([]rune(got)))
	}
}

// The bot writes into the voice channel's chat, waits out a rate limit, and
// edits what it wrote; only the role named is notified, whatever the text
// says; a press comes back with the person's roles and is answered.
func TestTheBotWritesAndTakesButtons(t *testing.T) {
	f := startFake(t, discordfake.Options{})
	m := startManager(t, f, discordfake.Token)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	msg := discord.Message{Content: "<@&" + discordfake.RoleSupport + "> <@&" + discordfake.RoleSilent + "> @everyone calls", PingRole: discordfake.RoleSupport,
		Buttons: []discord.Button{{ID: "a", Label: "Answer", Style: discord.ButtonSuccess}}}
	f.LimitWrites(1)
	id, err := m.Write(ctx, 1, discordfake.ChannelSupport, msg)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.Messages(); len(got) != 1 || !slices.Equal(got[0].Pings, []string{discordfake.RoleSupport}) || len(got[0].Buttons) != 1 {
		t.Fatalf("messages %+v", got)
	}
	presses := make(chan discord.Press, 1)
	m.OnPress(func(p discord.Press) {
		presses <- p
		_ = p.Tell(ctx, "only you")
	})
	a, err := f.Press(id, "a", "1600000000000000009", discordfake.RoleSilent)
	if err != nil || !a.Private || a.Text != "only you" {
		t.Fatalf("answer %+v, %v", a, err)
	}
	if p := <-presses; p.MessageID != id || p.ButtonID != "a" || p.ChannelID != discordfake.ChannelSupport || p.HasRole(discordfake.RoleSupport) ||
		!p.HasRole(discordfake.RoleSilent) || !p.HasRole(discordfake.GuildID) || p.HasRole("") {
		t.Fatalf("press %+v", p)
	}
	if err := m.Edit(ctx, 1, discordfake.ChannelSupport, id, discord.Message{Content: "over"}); err != nil {
		t.Fatal(err)
	}
	if got := f.Messages(); got[0].Content != "over" || len(got[0].Buttons) != 0 {
		t.Fatalf("after the edit %+v", got)
	}
	roles, err := m.Bot(1).Roles(discordfake.GuildID)
	if err != nil || len(roles) != 2 || roles[0].Name != "Support team" || !roles[0].Mentionable || roles[1].Mentionable {
		t.Fatalf("roles %+v, %v", roles, err)
	}
	f.DenyInChannel(discordfake.GuildID, discordfake.ChannelSupport, discordfake.PermSendMessages)
	waitFor(t, "the permission to go", 5*time.Second, func() bool {
		missing, err := m.Bot(1).MissingToWrite(ctx, discordfake.GuildID, discordfake.ChannelSupport)
		return err == nil && slices.Equal(missing, []string{"send_messages"})
	})
}

// A sound goes into the voice channel without a caller's audio, and is no
// sound for the callers.
func TestASoundGoesIntoTheChannel(t *testing.T) {
	f := startFake(t, discordfake.Options{})
	m := startManager(t, f, discordfake.Token)
	s := f.AddSpeaker(discordfake.GuildID, discordfake.ChannelSupport, "1600000000000000001", 700)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	l, err := m.Open(ctx, discord.LinkRequest{BotID: 1, GuildID: discordfake.GuildID, ChannelID: discordfake.ChannelSupport, Nick: "Phone"})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	waitFor(t, "the encryption", 10*time.Second, l.Ready)
	l.Play(discord.StandardSound(discord.SoundRing))
	waitFor(t, "the person to hear it", 5*time.Second, func() bool {
		return discordfake.Level(s.Heard(200*time.Millisecond), discordfake.SampleRate, 587.33) > 0.01
	})
	l.Played(ctx)
	waitFor(t, "the bot to be silent again", 5*time.Second, func() bool { return !f.BotSpeaking(discordfake.GuildID) })
}

// When Asterisk stops sending in the middle of speech, as it does when the
// only caller is muted, Discord does not show the bot as speaking for good.
func TestTheBotIsSilentWhenTheAudioStops(t *testing.T) {
	f := startFake(t, discordfake.Options{})
	m := startManager(t, f, discordfake.Token)
	f.AddSpeaker(discordfake.GuildID, discordfake.ChannelSupport, "1600000000000000001", 700)
	l := open(t, m, discordfake.ChannelSupport)
	waitFor(t, "the encryption", 10*time.Second, l.Ready)
	p := newPhone(t, l, 1100)
	waitFor(t, "the bot to speak", 10*time.Second, func() bool { return f.BotSpeaking(discordfake.GuildID) })
	p.still.Store(true)
	waitFor(t, "the bot to be silent", 5*time.Second, func() bool { return !f.BotSpeaking(discordfake.GuildID) })
}
