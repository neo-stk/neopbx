package console

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/discord"
	"github.com/neodeskapp/neopbx/neopbx-server/discord/discordfake"
	"github.com/neodeskapp/neopbx/neopbx-server/discordcalls"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// discordServer is a console with the Discord service against a fake
// Discord.
func discordServer(t *testing.T, db *store.DB) (*server, *discordfake.Fake) {
	t.Helper()
	f, err := discordfake.New(discordfake.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	m := discord.NewManager(discord.Options{API: f.API(), Gateway: f.Gateway(), Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	t.Cleanup(m.Close)
	svc, err := discordcalls.New(discordcalls.Options{DB: db, Secret: "a-test-secret-of-length", Manager: m, API: f.API()})
	if err != nil {
		t.Fatal(err)
	}
	return newServerWith(t, db, nil, func(o *Options) { o.Discord = svc }), f
}

// connectBot saves the fake's bot and waits until it sees its server.
func connectBot(t *testing.T, owner *client) string {
	t.Helper()
	owner.stepUp(ownerPassword)
	id := owner.do("POST", "/api/discord/bots", map[string]any{"name": "Fernhill bot", "token": discordfake.Token}).
		want(t, 201, "connect").data()["id"].(string)
	deadline := time.Now().Add(10 * time.Second)
	for {
		a := owner.do("GET", "/api/discord/bots/"+id, nil).want(t, 200, "bot").data()
		if servers, _ := a["servers"].([]any); a["state"] == "connected" && len(servers) == 1 {
			return id
		}
		if time.Now().After(deadline) {
			t.Fatalf("the bot did not connect: %v", a)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func supportInput(bot, dept, number string) map[string]any {
	return map[string]any{"bot_id": bot, "guild_id": discordfake.GuildID, "channel_id": discordfake.ChannelSupport,
		"number": number, "name": "Support on Discord", "department_id": dept}
}

// The bot's token is accepted only from someone with integration.edit
// after a step-up, is never answered or written to the audit log, and is
// stored sealed. An account's token and a token Discord refuses are
// refused.
func TestADiscordBotsTokenIsWriteOnly(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, f := discordServer(t, db)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		s.addUser(owner, "mia", main, "manager")
		mia := s.login("mia", "mia-password", "192.0.2.181")
		if a := mia.do("GET", "/api/discord/bots", nil); a.status != 403 {
			t.Errorf("a manager lists the bots: %d %s", a.status, a.raw)
		}
		if a := owner.do("POST", "/api/discord/bots", map[string]any{"token": discordfake.Token}); a.status != 403 || a.code() != "step_up_required" {
			t.Fatalf("connect without a step-up: %d %s", a.status, a.raw)
		}
		owner.stepUp(ownerPassword)
		if a := owner.do("POST", "/api/discord/bots", map[string]any{"token": "mfa." + strings.Repeat("x", 80)}); a.code() != "discord_user_token" {
			t.Errorf("an account's token: %d %s", a.status, a.raw)
		}
		if a := owner.do("POST", "/api/discord/bots", map[string]any{"token": "not a token"}); a.code() != "discord_token_invalid" {
			t.Errorf("not a token: %d %s", a.status, a.raw)
		}
		f.RefuseToken(true)
		if a := owner.do("POST", "/api/discord/bots", map[string]any{"token": discordfake.Token}); a.code() != "discord_token_refused" {
			t.Errorf("a refused token: %d %s", a.status, a.raw)
		}
		f.RefuseToken(false)
		id := connectBot(t, owner)
		for _, path := range []string{"/api/discord/bots", "/api/discord/bots/" + id} {
			if raw := string(owner.do("GET", path, nil).want(t, 200, path).raw); strings.Contains(raw, discordfake.Token) || strings.Contains(raw, "token") {
				t.Errorf("%s shows the token: %s", path, raw)
			}
		}
		b := owner.do("GET", "/api/discord/bots/"+id, nil).data()
		if !strings.Contains(b["invite_url"].(string), "permissions=70257664") || b["application_id"] != discordfake.AppID {
			t.Errorf("bot %v", b)
		}
		var n int
		if err := db.QueryRow(context.Background(), `SELECT COUNT(*) FROM audit_log WHERE details LIKE ?`, "%"+discordfake.Token[:20]+"%").Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Error("the audit log holds the token")
		}
		if err := db.QueryRow(context.Background(), `SELECT COUNT(*) FROM discord_bots WHERE token LIKE ?`, "%"+discordfake.Token[:20]+"%").Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Error("the token is stored in plain text")
		}
		if err := db.QueryRow(context.Background(), `SELECT COUNT(*) FROM audit_log WHERE action = 'discord_bot.connected'`).Scan(&n); err != nil || n != 1 {
			t.Errorf("connected entries: %d %v", n, err)
		}
		owner.do("DELETE", "/api/discord/bots/"+id, nil).want(t, 200, "remove")
		if a := owner.do("GET", "/api/discord/bots/"+id, nil); a.status != 404 {
			t.Errorf("a removed bot: %d %s", a.status, a.raw)
		}
	})
}

// A manager of one department sets up and sees channels of that
// department only; another department's channel answers like a missing
// one, and a person without discord.edit cannot change one.
func TestDiscordChannelsStayInTheirDepartment(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, _ := discordServer(t, db)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		sales := s.department(owner, "Sales")
		bot := connectBot(t, owner)
		s.addUser(owner, "mia", sales, "manager")
		s.addUser(owner, "uma", sales, "user")
		mia := s.login("mia", "mia-password", "192.0.2.181")
		uma := s.login("uma", "uma-password", "192.0.2.182")

		if a := mia.do("POST", "/api/discord/channels", supportInput(bot, main, "850")); a.status != 403 {
			t.Errorf("a sales manager makes a channel in the main department: %d %s", a.status, a.raw)
		}
		if a := uma.do("POST", "/api/discord/channels", supportInput(bot, sales, "850")); a.status != 403 {
			t.Errorf("a user makes a channel: %d %s", a.status, a.raw)
		}
		ch := mia.do("POST", "/api/discord/channels", supportInput(bot, sales, "850")).want(t, 201, "create").data()
		if ch["channel_name"] != "Support" || ch["guild_name"] != "Fernhill IT" || ch["outside_people"] != true ||
			ch["has_pin"] != false || ch["max_minutes"] != float64(180) || ch["show_caller_name"] != false {
			t.Errorf("channel %v", ch)
		}
		id := ch["id"].(string)
		if a := owner.do("POST", "/api/discord/channels", map[string]any{"bot_id": bot, "guild_id": discordfake.GuildID,
			"channel_id": discordfake.ChannelSupport, "number": "851", "name": "Again"}); a.code() != "discord_channel_taken" {
			t.Errorf("the same Discord channel twice: %d %s", a.status, a.raw)
		}
		lounge := owner.do("POST", "/api/discord/channels", map[string]any{"bot_id": bot, "guild_id": discordfake.GuildID,
			"channel_id": discordfake.ChannelLounge, "number": "852", "name": "Lounge", "department_id": main}).want(t, 201, "lounge").data()["id"].(string)

		list := mia.do("GET", "/api/discord/channels", nil).want(t, 200, "list").data()
		if items := list["items"].([]any); len(items) != 1 || items[0].(map[string]any)["id"] != id {
			t.Errorf("the sales manager sees %v", list)
		}
		missing := mia.do("GET", "/api/discord/channels/999999", nil)
		foreign := mia.do("GET", "/api/discord/channels/"+lounge, nil)
		if missing.status != 404 || foreign.status != 404 || string(missing.raw) != string(foreign.raw) {
			t.Errorf("another department's channel: %d %s, a missing one: %d %s", foreign.status, foreign.raw, missing.status, missing.raw)
		}
		if a := mia.do("PATCH", "/api/discord/channels/"+lounge, map[string]any{"name": "Mine"}); a.status != 404 {
			t.Errorf("a change to another department's channel: %d %s", a.status, a.raw)
		}
		if a := uma.do("PATCH", "/api/discord/channels/"+id, map[string]any{"name": "Mine"}); a.status != 403 {
			t.Errorf("a user changes a channel: %d %s", a.status, a.raw)
		}
		// Who gets in: a PIN, a caller list, and the audit says who changed it.
		upd := mia.do("PATCH", "/api/discord/channels/"+id, map[string]any{"pin": "582946", "callers": []string{"+49 30 23125 123"},
			"outside_people": false}).want(t, 200, "access").data()
		if upd["has_pin"] != true || upd["outside_people"] != false || len(upd["callers"].([]any)) != 1 || upd["callers"].([]any)[0] != "+493023125123" {
			t.Errorf("after the change %v", upd)
		}
		if a := mia.do("PATCH", "/api/discord/channels/"+id, map[string]any{"pin": "1234"}); a.code() != "pin_too_simple" {
			t.Errorf("a simple PIN: %d %s", a.status, a.raw)
		}
		if a := mia.do("PATCH", "/api/discord/channels/"+id, map[string]any{"callers": []string{"call me"}}); a.code() != "discord_caller_invalid" {
			t.Errorf("a caller that is no number: %d %s", a.status, a.raw)
		}
		var n int
		if err := db.QueryRow(context.Background(), `SELECT COUNT(*) FROM audit_log WHERE action = 'discord_channel.access_changed' AND details LIKE '%582946%'`).Scan(&n); err != nil || n != 0 {
			t.Errorf("the audit log holds the PIN: %d %v", n, err)
		}
		if err := db.QueryRow(context.Background(), `SELECT COUNT(*) FROM audit_log WHERE action = 'discord_channel.access_changed'`).Scan(&n); err != nil || n != 1 {
			t.Errorf("access changes in the audit log: %d %v", n, err)
		}
		mia.do("DELETE", "/api/discord/channels/"+id, nil).want(t, 200, "delete")
		// The number is free again.
		mia.do("POST", "/api/discord/channels", supportInput(bot, sales, "850")).want(t, 201, "again")
	})
}

// A channel's fallback is a destination like any other: it exists, is not the
// channel itself, goes with what it points at, and the audit log keeps it. A
// published flow that sends calls into the channel holds it.
func TestADiscordChannelsFallback(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, _ := discordServer(t, db)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		bot := connectBot(t, owner)
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Front desk", "department_id": main}).
			want(t, 201, "extension").data()["id"].(string)
		ch := owner.do("POST", "/api/discord/channels", supportInput(bot, main, "850")).want(t, 201, "create").data()
		if ch["fallback"] != nil || ch["alone_seconds"] != float64(0) {
			t.Errorf("a new channel has %v and %v", ch["fallback"], ch["alone_seconds"])
		}
		path := "/api/discord/channels/" + ch["id"].(string)
		to := func(kind, id string) map[string]any {
			return map[string]any{"fallback": map[string]any{"kind": kind, "id": id}}
		}
		for what, d := range map[string]map[string]any{"nothing": to("extension", "999999"), "an outside number": to("external_number", "+493023125017"),
			"112": to("external_number", "112"), "itself": to("discord_channel", ch["id"].(string))} {
			if a := owner.do("PATCH", path, d); a.code() != "destination_invalid" {
				t.Errorf("%s as the fallback: %d %s", what, a.status, a.raw)
			}
		}
		if a := owner.do("PATCH", path, map[string]any{"alone_seconds": 4000}); a.code() != "discord_alone_seconds_invalid" {
			t.Errorf("more than an hour alone: %d %s", a.status, a.raw)
		}
		in := to("extension", ext)
		in["alone_seconds"] = 45
		if got := owner.do("PATCH", path, in).want(t, 200, "fallback").data(); got["alone_seconds"] != float64(45) || got["fallback"].(map[string]any)["id"] != ext {
			t.Errorf("after the change %v", got)
		}
		if got := owner.do("PATCH", path, map[string]any{"name": "Voice"}).want(t, 200, "rename").data(); got["fallback"] == nil {
			t.Error("a change of the name took the fallback away")
		}
		var n int
		if err := db.QueryRow(context.Background(), `SELECT COUNT(*) FROM audit_log WHERE action = 'discord_channel.updated' AND details LIKE '%"fallback":{"kind":"extension"%'`).
			Scan(&n); err != nil || n != 2 {
			t.Errorf("%d audit entries with the fallback, %v", n, err)
		}
		if got := owner.do("PATCH", path, map[string]any{"fallback": nil}).want(t, 200, "no fallback").data(); got["fallback"] != nil {
			t.Errorf("null leaves %v", got["fallback"])
		}
		owner.do("PATCH", path, in).want(t, 200, "fallback again")
		owner.do("DELETE", "/api/extensions/"+ext, nil).want(t, 200, "delete the extension")
		if got := owner.do("GET", path, nil).want(t, 200, "read").data(); got["fallback"] != nil {
			t.Errorf("the fallback points at a deleted extension: %v", got["fallback"])
		}

		doc := map[string]any{"format": "neopbx.call_flow", "version": 1, "time_zone": "", "language": "", "variables": []any{}, "fallback": nil,
			"limits": map[string]any{"max_steps": 0, "max_seconds": 0, "max_requests": 0, "max_mails": 0, "max_calls": 0},
			"nodes": []any{map[string]any{"id": "start", "type": "start", "label": "", "x": 0, "y": 0, "config": map[string]any{}},
				map[string]any{"id": "talk", "type": "discord", "label": "", "x": 0, "y": 0, "config": map[string]any{"channel_id": ch["id"]}},
				map[string]any{"id": "bye", "type": "disconnect", "label": "", "x": 0, "y": 0, "config": map[string]any{"prompts": []any{}}}},
			"edges": []any{map[string]any{"from": "start", "port": "next", "to": "talk"},
				map[string]any{"from": "talk", "port": "no_answer", "to": "bye"}, map[string]any{"from": "talk", "port": "unavailable", "to": "bye"}}}
		flow := owner.do("POST", "/api/call-flows", map[string]any{"number": "700", "name": "Voice", "department_id": main, "document": doc}).
			want(t, 201, "flow").data()["id"].(string)
		owner.do("POST", "/api/call-flows/"+flow+"/publish", map[string]any{"note": ""}).want(t, 200, "publish")
		if a := owner.do("DELETE", path, nil); a.code() != "destination_in_use" {
			t.Errorf("deleting a channel a published flow uses: %d %s", a.status, a.raw)
		}
	})
}

// What callers of a channel hear: only an announcement that exists is a
// welcome, and one a channel plays is not deleted under it.
func TestWhatADiscordChannelsCallersHear(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, _ := discordServer(t, db)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		bot := connectBot(t, owner)
		ch := owner.do("POST", "/api/discord/channels", supportInput(bot, main, "850")).want(t, 201, "create").data()
		if ch["welcome"] != "standard" || ch["waiting"] != "music" || ch["mute_hint"] != true {
			t.Errorf("a new channel's callers hear %v, %v, %v", ch["welcome"], ch["waiting"], ch["mute_hint"])
		}
		path := "/api/discord/channels/" + ch["id"].(string)
		ann := owner.do("POST", "/api/announcements", map[string]any{"name": "Welcome to the voice chat", "department_id": main}).want(t, 201, "announcement").data()
		for in, code := range map[string]string{"announcement.999999": "announcement_invalid", "ivr.welcome": "announcement_invalid"} {
			if a := owner.do("PATCH", path, map[string]any{"welcome": in}); a.code() != code {
				t.Errorf("%s as the welcome: %d %s", in, a.status, a.raw)
			}
		}
		if a := owner.do("PATCH", path, map[string]any{"waiting": "loud"}); a.code() != "discord_waiting_invalid" {
			t.Errorf("an unknown sound while waiting: %d %s", a.status, a.raw)
		}
		if got := owner.do("PATCH", path, map[string]any{"welcome": ann["key"], "waiting": "ringing", "mute_hint": false}).want(t, 200, "own welcome").data(); got["welcome"] != ann["key"] || got["waiting"] != "ringing" || got["mute_hint"] != false {
			t.Errorf("after the change %v", got)
		}
		if a := owner.do("DELETE", "/api/announcements/"+ann["id"].(string), nil); a.code() != "announcement_in_use" {
			t.Errorf("deleting an announcement a channel plays: %d %s", a.status, a.raw)
		}
	})
}

// What happens in Discord: a new channel writes messages and plays the
// joining and leaving sounds; its roles are the server's, and who may press
// the buttons goes into the audit log as access.
func TestWhatHappensInDiscordIsTheChannels(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, f := discordServer(t, db)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		bot := connectBot(t, owner)
		ch := owner.do("POST", "/api/discord/channels", supportInput(bot, main, "850")).want(t, 201, "create").data()
		if ch["message"] != true || ch["show_number"] != false || ch["sound_join"] != "standard" || ch["sound_leave"] != "standard" || ch["sound_ring"] != "none" {
			t.Errorf("a new channel: %v", ch)
		}
		roles := owner.do("GET", "/api/discord/servers/"+bot+"/"+discordfake.GuildID+"/roles", nil).want(t, 200, "roles").data()["items"].([]any)
		if len(roles) != 2 || roles[0].(map[string]any)["name"] != "Support team" || roles[1].(map[string]any)["mentionable"] != false {
			t.Errorf("the server's roles: %v", roles)
		}
		path := "/api/discord/channels/" + ch["id"].(string)
		for _, in := range []map[string]any{{"ping_role": "1400000000000000099"}, {"control_role": "1400000000000000099"}, {"ping_role": discordfake.GuildID}, {"control_role": "everyone"}} {
			if a := owner.do("PATCH", path, in); a.code() != "discord_role_invalid" {
				t.Errorf("%v: %d %s", in, a.status, a.raw)
			}
		}
		if a := owner.do("PATCH", path, map[string]any{"sound_ring": "announcement.999999"}); a.code() != "announcement_invalid" {
			t.Errorf("an announcement that is not there as a sound: %d %s", a.status, a.raw)
		}
		owner.do("PATCH", path, map[string]any{"control_role": discordfake.GuildID, "ping_role": discordfake.RoleSupport}).want(t, 200, "roles")
		var n int
		if err := db.QueryRow(context.Background(), `SELECT COUNT(*) FROM audit_log WHERE action = 'discord_channel.access_changed' AND details LIKE ?`,
			`%"control_role":"`+discordfake.GuildID+`"%`).Scan(&n); err != nil || n != 1 {
			t.Errorf("%d audit entries for who may press the buttons, %v", n, err)
		}

		// The designer says why a call cannot ring there: nobody may answer it,
		// the role is gone, or the bot may not write
		check := func(code, when string) {
			t.Helper()
			doc := map[string]any{"format": "neopbx.call_flow", "version": 1, "time_zone": "", "language": "", "variables": []any{}, "fallback": nil,
				"limits": map[string]any{"max_steps": 0, "max_seconds": 0, "max_requests": 0, "max_mails": 0, "max_calls": 0},
				"nodes": []any{map[string]any{"id": "start", "type": "start", "label": "", "x": 0, "y": 0, "config": map[string]any{}},
					map[string]any{"id": "talk", "type": "discord", "label": "", "x": 0, "y": 0, "config": map[string]any{"channel_id": ch["id"], "enter": "ring"}},
					map[string]any{"id": "bye", "type": "disconnect", "label": "", "x": 0, "y": 0, "config": map[string]any{"prompts": []any{}}}},
				"edges": []any{map[string]any{"from": "start", "port": "next", "to": "talk"},
					map[string]any{"from": "talk", "port": "no_answer", "to": "bye"}, map[string]any{"from": "talk", "port": "unavailable", "to": "bye"}}}
			for end := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
				var got []string
				for _, f := range owner.do("POST", "/api/call-flows/check", map[string]any{"document": doc, "department_id": main}).want(t, 200, "check").data()["findings"].([]any) {
					if m := f.(map[string]any); m["field"] == "enter" {
						got = append(got, m["code"].(string))
					}
				}
				if strings.Join(got, " ") == code {
					return
				}
				if time.Now().After(end) {
					t.Fatalf("%s the check says %v, want %q", when, got, code)
				}
			}
		}
		check("", "with everyone")
		owner.do("PATCH", path, map[string]any{"control_role": discordfake.RoleSupport}).want(t, 200, "a role")
		check("", "with a role")
		f.RemoveRole(discordfake.GuildID, discordfake.RoleSupport)
		check("discord_answers", "without the role")
		owner.do("PATCH", path, map[string]any{"control_role": discordfake.GuildID, "ping_role": ""}).want(t, 200, "everyone again")

		test := map[string]any{"guild_id": discordfake.GuildID, "channel_id": discordfake.ChannelSupport}
		f.DenyInChannel(discordfake.GuildID, discordfake.ChannelSupport, discordfake.PermSendMessages)
		check("discord_writes", "for a bot that may not write")
		got := owner.do("POST", "/api/discord/bots/"+bot+"/test", test).want(t, 200, "test").data()
		if missing, _ := got["missing"].([]any); got["ok"] != true || len(missing) != 1 || missing[0] != "send_messages" {
			t.Errorf("a bot that may not write: %v", got)
		}
	})
}

// In multi-company mode a channel lets in people of its own company only.
func TestADiscordChannelKeepsToItsCompany(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, _ := discordServer(t, db)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		other := s.department(owner, "Other company")
		bot := connectBot(t, owner)
		if _, err := db.Exec(context.Background(), `INSERT INTO server_config (key, value, updated_at) VALUES (?, '1', ?)`,
			access.MultiCompanyKey, store.TimeValue(time.Now())); err != nil {
			t.Fatal(err)
		}
		in := supportInput(bot, main, "850")
		in["inside_everyone"] = true
		if a := owner.do("POST", "/api/discord/channels", in); a.code() != "discord_departments_invalid" {
			t.Errorf("everyone in multi-company mode: %d %s", a.status, a.raw)
		}
		in = supportInput(bot, main, "850")
		in["inside_department_ids"] = []string{other}
		if a := owner.do("POST", "/api/discord/channels", in); a.code() != "discord_departments_invalid" {
			t.Errorf("another company's department: %d %s", a.status, a.raw)
		}
		in["inside_department_ids"] = []string{main}
		owner.do("POST", "/api/discord/channels", in).want(t, 201, "own company")
	})
}

// With several companies on this server a Discord server is a company's own:
// whoever may connect bots makes the company's first channel in it, and from
// then on its own admin lists its voice channels and roles and adds more. In
// single-company mode every department uses every one.
func TestADiscordServerBelongsToTheCompaniesItWasSetUpFor(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, _ := discordServer(t, db)
		owner := s.setup()
		fernhill, birch := s.department(owner, "Fernhill IT"), s.department(owner, "Birch Dental")
		s.addUser(owner, "fay", fernhill, "manager")
		s.addUser(owner, "bea", birch, "manager")
		fay, bea := s.login("fay", "fay-password", "192.0.2.188"), s.login("bea", "bea-password", "192.0.2.189")
		bot := connectBot(t, owner)
		server := "/api/discord/servers/" + bot + "/" + discordfake.GuildID
		sees := func(c *client) bool {
			t.Helper()
			listed := len(c.do("GET", "/api/discord/servers", nil).want(t, 200, "servers").items()) == 1
			for _, what := range []string{"channels", "roles"} {
				a := c.do("GET", server+"/"+what, nil)
				if a.status != 200 && a.code() != "discord_channel_invalid" {
					t.Errorf("its %s: %d %s", what, a.status, a.raw)
				}
				if listed != (a.status == 200) {
					t.Errorf("the server is listed: %v, its %s: %d", listed, what, a.status)
				}
			}
			return listed
		}
		lounge := func(dept, number string) map[string]any {
			in := supportInput(bot, dept, number)
			in["channel_id"], in["name"] = discordfake.ChannelLounge, "Lounge on Discord"
			return in
		}
		if !sees(fay) || !sees(bea) {
			t.Error("in single-company mode a department's admin does not see the server")
		}
		if _, err := db.Exec(t.Context(), `INSERT INTO server_config (key, value, updated_at) VALUES (?, '1', ?)`,
			access.MultiCompanyKey, store.TimeValue(time.Now())); err != nil {
			t.Fatal(err)
		}

		if sees(fay) || sees(bea) {
			t.Error("the companies' admins list the Discord server before its first channel")
		}
		if a := fay.do("POST", "/api/discord/channels", supportInput(bot, fernhill, "850")); a.status != 403 || a.code() != "permission_denied" {
			t.Errorf("the company's first channel by its own admin: %d %s", a.status, a.raw)
		}
		first := owner.do("POST", "/api/discord/channels", supportInput(bot, fernhill, "850")).want(t, 201, "the first channel").data()["id"].(string)
		if !sees(fay) || sees(bea) {
			t.Error("the Discord server is not Fernhill IT's alone")
		}
		if a := bea.do("POST", "/api/discord/channels", lounge(birch, "860")); a.status != 403 || a.code() != "permission_denied" {
			t.Errorf("a channel of Birch Dental in Fernhill IT's Discord server: %d %s", a.status, a.raw)
		}
		second := fay.do("POST", "/api/discord/channels", lounge(fernhill, "851")).want(t, 201, "the second channel").data()["id"].(string)
		fay.do("PATCH", "/api/discord/channels/"+first, map[string]any{"name": "Help on Discord"}).want(t, 200, "a new name")
		fay.do("DELETE", "/api/discord/channels/"+second, nil).want(t, 200, "delete")

		// The same for a channel that is changed
		if _, err := db.Exec(t.Context(), `INSERT INTO discord_channels (department_id, bot_id, guild_id, channel_id, number, name, created_at, updated_at)
			VALUES (?, ?, '1200000000000000009', '1300000000000000009', '861', 'Birch on Discord', ?, ?)`, birch, bot,
			store.TimeValue(time.Now()), store.TimeValue(time.Now())); err != nil {
			t.Fatal(err)
		}
		own := bea.do("GET", "/api/discord/channels", nil).want(t, 200, "her channels").items()[0].(map[string]any)["id"].(string)
		if a := bea.do("PATCH", "/api/discord/channels/"+own, map[string]any{"guild_id": discordfake.GuildID, "channel_id": discordfake.ChannelLounge}); a.status != 403 || a.code() != "permission_denied" {
			t.Errorf("Birch Dental's channel changed to it: %d %s", a.status, a.raw)
		}
		owner.do("PATCH", "/api/discord/channels/"+first, map[string]any{"department_id": birch}).want(t, 200, "the owner gives it to the other company")
		if sees(fay) || !sees(bea) {
			t.Error("the Discord server did not go with its channel")
		}
	})
}

// A person lists the channels they may dial from their extension without
// discord.view (#945): the channels whose inside rules let the
// extension's department in, when the person has discord.use there. In
// multi-company mode a channel stays in its company.
func TestAPersonListsTheDiscordChannelsTheyMayCall(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, _ := discordServer(t, db)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		sales := s.department(owner, "Sales")
		bot := connectBot(t, owner)
		support := owner.do("POST", "/api/discord/channels", supportInput(bot, main, "850")).want(t, 201, "support").data()["id"].(string)
		lounge := owner.do("POST", "/api/discord/channels", map[string]any{"bot_id": bot, "guild_id": discordfake.GuildID,
			"channel_id": discordfake.ChannelLounge, "number": "851", "name": "Sales room", "department_id": sales}).want(t, 201, "lounge").data()["id"].(string)
		// A role without discord.use: its people may not dial a channel.
		owner.do("POST", "/api/roles", map[string]any{"key": "no_discord", "name": "No Discord", "base_role": "user",
			"permissions": []string{"presence.view"}}).want(t, 201, "role")
		extOf := map[string]string{}
		person := func(name, member, extDept, number string) *client {
			role := "user"
			if name == "una" {
				role = "no_discord"
			}
			id := s.addUser(owner, name, member, role)
			if extDept != "" {
				extOf[name] = owner.do("POST", "/api/extensions", map[string]any{"number": number, "name": name, "department_id": extDept, "account_id": id}).
					want(t, 201, "extension of "+name).data()["id"].(string)
			}
			return s.login(name, name+"-password", "192.0.2.19"+number[len(number)-1:])
		}
		uma := person("uma", main, main, "201")
		sam := person("sam", sales, sales, "202")
		// una is in Sales without discord.use.
		una := person("una", sales, sales, "203")
		ned := person("ned", main, "", "204")
		mine := func(c *client, who string) []string {
			t.Helper()
			d := c.do("GET", "/api/me/discord-channels", nil).want(t, 200, who).data()
			var out []string
			for _, it := range d["items"].([]any) {
				m := it.(map[string]any)
				if len(m) != 3 || m["bot_id"] != nil || m["guild_id"] != nil {
					t.Errorf("%s gets %v", who, m)
				}
				out = append(out, m["number"].(string)+" "+m["name"].(string))
			}
			if int(d["total"].(float64)) != len(out) {
				t.Errorf("%s: total %v for %v", who, d["total"], out)
			}
			return out
		}
		// The list and a call agree: a channel is listed exactly when a call
		// from the person's extension gets in.
		admitting, err := discordcalls.New(discordcalls.Options{DB: db, Secret: "a-test-secret-of-length"})
		if err != nil {
			t.Fatal(err)
		}
		agree := func(stage string, people map[string]*client) {
			t.Helper()
			admitting.Invalidate()
			for who, c := range people {
				listed := map[string]bool{}
				for _, it := range c.do("GET", "/api/me/discord-channels", nil).want(t, 200, who).items() {
					listed[it.(map[string]any)["id"].(string)] = true
				}
				for _, ch := range []string{support, lounge} {
					ok, _, err := admitting.Admit(context.Background(), engine.DiscordChannel{ID: ch},
						engine.DiscordCaller{Internal: true, ExtensionID: extOf[who]})
					if err != nil {
						t.Fatal(err)
					}
					if ok != listed[ch] {
						t.Errorf("%s: %s may call channel %s: %v, listed: %v", stage, who, ch, ok, listed[ch])
					}
				}
			}
		}
		want := func(got []string, want ...string) {
			t.Helper()
			if strings.Join(got, ", ") != strings.Join(want, ", ") {
				t.Errorf("got %q, want %q", got, want)
			}
		}
		want(mine(uma, "uma"), "850 Support on Discord")
		want(mine(sam, "sam"), "851 Sales room")
		want(mine(una, "una"))
		want(mine(ned, "ned"))
		agree("at first", map[string]*client{"uma": uma, "sam": sam, "una": una})
		if a := uma.do("GET", "/api/discord/channels", nil); a.status != 403 {
			t.Errorf("a user lists the channels with their settings: %d %s", a.status, a.raw)
		}
		owner.do("PATCH", "/api/discord/channels/"+support, map[string]any{"inside_department_ids": []string{main, sales}}).want(t, 200, "inside")
		want(mine(sam, "sam"), "850 Support on Discord", "851 Sales room")
		want(mine(uma, "uma"), "850 Support on Discord")
		want(mine(una, "una"))
		agree("with two departments inside", map[string]*client{"uma": uma, "sam": sam, "una": una})
		if a := s.client("192.0.2.199").do("GET", "/api/me/discord-channels", nil); a.status != 401 {
			t.Errorf("nobody signed in: %d %s", a.status, a.raw)
		}
		// The owner may use every channel but has no extension to call
		// from, not even a channel open to everyone.
		owner.do("PATCH", "/api/discord/channels/"+support, map[string]any{"inside_everyone": true}).want(t, 200, "everyone")
		want(mine(owner, "the owner without an extension"))
		want(mine(una, "una"))
		ownerID := owner.do("GET", "/api/me", nil).want(t, 200, "me").data()["id"].(string)
		owner.do("POST", "/api/extensions", map[string]any{"number": "205", "name": "owner", "department_id": main, "account_id": ownerID}).
			want(t, 201, "extension of the owner")
		want(mine(owner, "the owner"), "850 Support on Discord")
		// The list follows one's own extension, which a scoped token has
		// not, whatever it carries (#2539)
		owner.stepUp(ownerPassword)
		token := func(perms ...string) *client {
			tok := owner.do("POST", "/api/tokens", map[string]any{"name": "car " + strings.ReplaceAll(strings.Join(perms, " "), ".", " "), "permissions": perms}).
				want(t, 201, "token").data()["token"].(string)
			c := s.client("192.0.2.198")
			c.bearer = tok
			return c
		}
		for _, perm := range []string{"presence.view", "discord.use"} {
			if a := token(perm).do("GET", "/api/me/discord-channels", nil); a.status != 403 || a.code() != "token_not_for_self" {
				t.Errorf("a token with %s: %d %s", perm, a.status, a.raw)
			}
		}
		owner.do("PATCH", "/api/discord/channels/"+support, map[string]any{"inside_everyone": false}).want(t, 200, "not everyone")

		// Multi-company mode: Support lets in its own company only.
		if _, err := db.Exec(context.Background(), `INSERT INTO server_config (key, value, updated_at) VALUES (?, '1', ?)`,
			access.MultiCompanyKey, store.TimeValue(time.Now())); err != nil {
			t.Fatal(err)
		}
		want(mine(sam, "sam in multi-company mode"), "851 Sales room")
		want(mine(uma, "uma in multi-company mode"), "850 Support on Discord")
		agree("in multi-company mode", map[string]*client{"uma": uma, "sam": sam, "una": una})
	})
}
