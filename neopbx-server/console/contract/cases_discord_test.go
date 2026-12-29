//go:build contract

package contract_test

import (
	"net/url"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/console/contract"
)

// Discord voice channels (docs/discord.md). The test stack's bot talks to
// the fake Discord devseed runs and never reaches Discord: the lists hold
// the seeded bot, its server and the channel 853. The other cases are ones
// the server answers by itself: a token that cannot be one and an account's
// token are refused before Discord is asked, and a bot or channel that does
// not exist answers 404. Bot changes need a step-up from a browser session; the owner makes
// them with an API token instead.
func init() {
	owner := contract.Roles("owner")
	bearer := map[string]string{"Authorization": "Bearer {secret:token}"}
	missing := "999999999"
	support := map[string]any{"bot_id": missing, "guild_id": "1200000000000000001", "channel_id": "1300000000000000001",
		"number": "859", "name": "Support"}
	contract.Group("discord",
		contract.Case{Name: "bots", Path: "/api/discord/bots"},
		contract.Case{Name: "connect-before-step-up", Method: "POST", Path: "/api/discord/bots", Body: map[string]any{"token": "not a token"}},
		contract.Case{
			Name: "token", Method: "POST", Path: "/api/tokens", StepUp: true,
			Body:  map[string]any{"name": "Discord script", "permissions": []string{"integration.view", "integration.edit", "discord.view", "discord.edit"}},
			Roles: owner, Capture: map[string]string{"token_id": "data.item.id"},
			CaptureSecret: map[string]string{"token": "data.token"},
		},
		contract.Case{
			Name: "connect-not-a-token", Method: "POST", Path: "/api/discord/bots", Body: map[string]any{"token": "not a token"},
			Roles: owner, Headers: bearer, NoCookies: true,
		},
		contract.Case{
			Name: "connect-account-token", Method: "POST", Path: "/api/discord/bots",
			Body:  map[string]any{"token": "mfa." + strings.Repeat("x", 80)},
			Roles: owner, Headers: bearer, NoCookies: true,
		},
		contract.Case{Name: "bot-missing", Path: "/api/discord/bots/" + missing},
		contract.Case{
			Name: "rename-missing", Method: "PATCH", Path: "/api/discord/bots/" + missing, Body: map[string]any{"name": "Fernhill"},
			Roles: owner, Headers: bearer, NoCookies: true,
		},
		contract.Case{Name: "remove-missing", Method: "DELETE", Path: "/api/discord/bots/" + missing, Roles: owner, Headers: bearer, NoCookies: true},
		contract.Case{
			Name: "test-missing", Method: "POST", Path: "/api/discord/bots/" + missing + "/test",
			Body: map[string]any{"guild_id": "1200000000000000001", "channel_id": "1300000000000000001"},
		},
		contract.Case{Name: "servers", Path: "/api/discord/servers"},
		contract.Case{Name: "voice-channels-without-bot", Path: "/api/discord/servers/" + missing + "/1200000000000000001/channels"},
		contract.Case{Name: "roles-without-bot", Path: "/api/discord/servers/" + missing + "/1200000000000000001/roles"},
		contract.Case{Name: "sound", Path: "/api/discord/sounds/join"},
		contract.Case{Name: "sound-unknown", Path: "/api/discord/sounds/loud"},
		contract.Case{Name: "channels", Path: "/api/discord/channels", Query: url.Values{"limit": {"10"}}},
		contract.Case{Name: "create-without-bot", Method: "POST", Path: "/api/discord/channels", Body: support},
		contract.Case{
			Name: "create-bad-pin", Method: "POST", Path: "/api/discord/channels",
			Body: map[string]any{"bot_id": missing, "guild_id": "1200000000000000001", "channel_id": "1300000000000000001",
				"number": "859", "name": "Support", "pin": "1111"},
			Roles: owner,
		},
		contract.Case{Name: "channel-missing", Path: "/api/discord/channels/" + missing},
		contract.Case{Name: "change-missing", Method: "PATCH", Path: "/api/discord/channels/" + missing, Body: map[string]any{"name": "Support"}},
		contract.Case{Name: "delete-missing", Method: "DELETE", Path: "/api/discord/channels/" + missing},
		contract.Case{Name: "calls-missing", Path: "/api/discord/channels/" + missing + "/calls"},
		contract.Case{Name: "end-missing", Method: "POST", Path: "/api/discord/channels/" + missing + "/end"},
		// The channels one may call: 853 for the people of Support.
		contract.Case{Name: "mine", Path: "/api/me/discord-channels"},
		contract.Case{Name: "token-revoke", Method: "DELETE", Path: "/api/tokens/{token_id}", Roles: owner},
	)
}
