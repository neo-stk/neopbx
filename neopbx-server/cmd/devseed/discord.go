package main

import (
	"context"
	"fmt"
	"os"
	"strconv"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/discord"
	"github.com/neodeskapp/neopbx/neopbx-server/discord/discordfake"
	"github.com/neodeskapp/neopbx/neopbx-server/discordcalls"
)

// FakeDiscordTokenFile holds the bot token the fake Discord takes.
const FakeDiscordTokenFile = "fake_discord_token"

// The fake Discord's further voice channels: one the bot may not connect
// to and one it may not view.
const (
	discordStaffChannel  = "1300000000000000003"
	discordHiddenChannel = "1300000000000000004"
)

// fakeDiscord runs the fake Discord of the test stack (docs/discord.md).
func fakeDiscord(addr string) (*discordfake.Fake, error) {
	f, err := discordfake.New(discordfake.Options{Addr: addr})
	if err != nil {
		return nil, fmt.Errorf("the fake Discord: %w", err)
	}
	f.AddChannel(discordfake.GuildID, discordfake.Channel{ID: discordStaffChannel, Name: "Staff", DenyBot: discordfake.PermConnect})
	f.AddChannel(discordfake.GuildID, discordfake.Channel{ID: discordHiddenChannel, Name: "Management", DenyBot: discordfake.PermViewChannel})
	return f, nil
}

// seedDiscord connects a bot at the fake Discord and sets up the channel
// "Support voice chat" (853). Without the fake it adds nothing: a saved
// bot would talk to Discord itself.
func seedDiscord(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	if os.Getenv(discord.TestURLEnv) == "" {
		return "no fake Discord, so no bot", auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.discord_seeded",
			TargetType: "discord_channel", Details: map[string]any{"bots": 0, "channels": 0}})
	}
	sealer, err := auth.NewSealerFor(s.serverSecret, discordcalls.TokenPurpose)
	if err != nil {
		return "", err
	}
	token, err := sealer.Seal(discordfake.Token)
	if err != nil {
		return "", err
	}
	bot, err := discordcalls.CreateBot(ctx, tx, discordcalls.Bot{Name: "Fernhill bot", UserID: discordfake.BotUserID, ApplicationID: discordfake.AppID}, token, s.now)
	if err != nil {
		return "", err
	}
	ch := discordcalls.NewChannel()
	ch.DepartmentID, ch.BotID = strconv.FormatInt(s.departments["Support"], 10), strconv.FormatInt(bot, 10)
	ch.GuildID, ch.GuildName, ch.ChannelID, ch.ChannelName = discordfake.GuildID, "Fernhill IT", discordfake.ChannelSupport, "Support"
	ch.Number, ch.Name = "853", "Support voice chat"
	ch.PingRole, ch.ControlRole = discordfake.RoleSupport, discordfake.RoleSupport
	id, err := discordcalls.CreateChannel(ctx, tx, ch, nil, s.now)
	if err != nil {
		return "", err
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.discord_seeded", TargetType: "discord_channel",
		TargetID: strconv.FormatInt(id, 10), Details: map[string]any{"bots": 1, "channels": 1}}); err != nil {
		return "", err
	}
	return "1 bot, 1 channel", nil
}
