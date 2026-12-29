// Package discord holds the routes of Discord voice channels
// (docs/discord.md): the bots an admin connects in Settings, the channels
// callers can dial, a test of a channel, and the calls in a channel now.
//
// A bot is a setting of the whole server: integration.view reads it,
// integration.edit connects, replaces and removes it, and a browser
// session needs a step-up for that. Its token is write-only. Channels
// belong to a department: discord.view reads them, discord.edit changes
// them and ends their calls. In multi-company mode the first channel of a
// company in a Discord server also takes integration.edit (mayUse). Every
// change writes an audit entry.
package discord

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/audio"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	dc "github.com/neodeskapp/neopbx/neopbx-server/discord"
	"github.com/neodeskapp/neopbx/neopbx-server/discordcalls"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/music"
)

type handlers struct {
	d   *kit.Deps
	svc *discordcalls.Service
	now func() time.Time
}

// Register adds the group's routes.
func Register(d *kit.Deps, a *authn.Service, svc *discordcalls.Service) {
	if d.Store == nil || svc == nil || a == nil {
		return
	}
	h := &handlers{d: d, svc: svc, now: time.Now}
	iview, iedit := d.RequirePermission("integration.view"), d.RequirePermission("integration.edit")
	d.Router.Get("/api/discord/bots", h.listBots, iview)
	d.Router.Post("/api/discord/bots", h.createBot, iedit, a.StepUpForSessions)
	d.Router.Get("/api/discord/bots/{id}", h.getBot, iview)
	d.Router.Patch("/api/discord/bots/{id}", h.updateBot, iedit, a.StepUpForSessions)
	d.Router.Delete("/api/discord/bots/{id}", h.deleteBot, iedit, a.StepUpForSessions)
	d.Router.Post("/api/discord/bots/{id}/test", h.testBot, iedit)
	view, edit := d.RequirePermission("discord.view"), d.RequirePermission("discord.edit")
	d.Router.Get("/api/discord/servers", h.servers, edit)
	d.Router.Get("/api/discord/servers/{bot_id}/{guild_id}/channels", h.voiceChannels, edit)
	d.Router.Get("/api/discord/servers/{bot_id}/{guild_id}/roles", h.roles, edit)
	// What a standard sound sounds like, for the channel's settings and the
	// call flow designer
	d.Router.Get("/api/discord/sounds/{sound}", h.sound, d.RequireAuth)
	d.Router.Get("/api/discord/channels", h.listChannels, view)
	d.Router.Post("/api/discord/channels", h.createChannel, edit)
	d.Router.Get("/api/discord/channels/{id}", h.getChannel, view)
	d.Router.Patch("/api/discord/channels/{id}", h.updateChannel, edit)
	d.Router.Delete("/api/discord/channels/{id}", h.deleteChannel, edit)
	d.Router.Get("/api/discord/channels/{id}/calls", h.channelCalls, view)
	d.Router.Post("/api/discord/channels/{id}/end", h.endChannel, edit)
	// The channels the signed-in person may dial, for the phone app and
	// the car: discord.use and the channel's inside rules, not
	// discord.view.
	d.Router.Get("/api/me/discord-channels", h.myChannels, d.RequireAuth)
}

// myChannel is a channel the signed-in person may dial.
type myChannel struct {
	ID     string `json:"id"`
	Number string `json:"number"`
	Name   string `json:"name"`
}

// myChannels lists the channels the signed-in person may dial from their
// extension, by the rules a call from it meets. A person without an
// extension or without discord.use in its department gets an empty list.
func (h *handlers) myChannels(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	page := kit.Page[myChannel]{Items: []myChannel{}, Limit: limit, Offset: offset}
	// The channels follow one's own extension, which a scoped token does
	// not have (#1051)
	if routeutil.RefuseTokenNotForSelf(w, r) {
		return
	}
	p := authn.From(r)
	ext, found, err := routeutil.OwnExtension(r, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "extension", err)
		return
	}
	if !found || !p.Grants.HasIn(discordcalls.UsePermission, ext.DepartmentID) {
		kit.OK(w, r, page)
		return
	}
	list, err := h.svc.Callable(r.Context(), ext.DepartmentID)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	page.Total = len(list)
	for i := offset; i < len(list) && i < offset+limit; i++ {
		page.Items = append(page.Items, myChannel{ID: list[i].ID, Number: list[i].Number, Name: list[i].Name})
	}
	kit.OK(w, r, page)
}

func fail(w http.ResponseWriter, r *http.Request, where string, err error) {
	if p, ok := calling.AsProblem(err); ok {
		routeutil.Fail(w, r, p.Status, "api_errors."+p.Code, p.Code)
		return
	}
	routeutil.Internal(w, r, where, err)
}

func pathID(w http.ResponseWriter, r *http.Request, name string, missing error) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil || id <= 0 {
		fail(w, r, "", missing)
		return 0, false
	}
	return id, true
}

func parseID(v string) int64 {
	id, _ := routeutil.ParseID(v)
	return id
}

func audit(r *http.Request, tx *store.Tx, e auditlog.Entry) error {
	return auditlog.Write(r.Context(), tx, authn.Actor(r), e)
}

// write runs fn in a transaction and tells the engine's caches.
func (h *handlers) write(w http.ResponseWriter, r *http.Request, where string, fn func(tx *store.Tx) error) bool {
	if err := h.d.Store.InTx(r.Context(), fn); err != nil {
		fail(w, r, where, err)
		return false
	}
	h.svc.Invalidate()
	if h.d.Calling != nil {
		h.d.Calling.Changed()
	}
	return true
}

func (h *handlers) engineOf() *engine.Engine {
	if h.d.PBX == nil {
		return nil
	}
	return h.d.PBX.Engine()
}

// botView is a bot as the API answers it: never its token.
type botView struct {
	ID            string         `json:"id"`
	Name          string         `json:"name"`
	State         string         `json:"state"`
	Username      string         `json:"username"`
	UserID        string         `json:"user_id"`
	ApplicationID string         `json:"application_id"`
	InviteURL     string         `json:"invite_url"`
	Servers       []dc.GuildInfo `json:"servers"`
	CreatedAt     httpx.Time     `json:"created_at"`
	UpdatedAt     httpx.Time     `json:"updated_at"`
}

func (h *handlers) view(b discordcalls.Bot) botView {
	st := h.svc.Status(b.ID)
	v := botView{ID: b.ID, Name: b.Name, State: string(st.State), Username: st.Username, UserID: b.UserID, ApplicationID: b.ApplicationID,
		Servers: st.Guilds, CreatedAt: b.CreatedAt, UpdatedAt: b.UpdatedAt}
	if v.Servers == nil {
		v.Servers = []dc.GuildInfo{}
	}
	if b.ApplicationID != "" {
		v.InviteURL = dc.InviteURL(b.ApplicationID)
	}
	return v
}

func (h *handlers) listBots(w http.ResponseWriter, r *http.Request) {
	bots, err := discordcalls.ListBots(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "bots", err)
		return
	}
	out := make([]botView, 0, len(bots))
	for _, b := range bots {
		out = append(out, h.view(b))
	}
	kit.OK(w, r, kit.Page[botView]{Items: out, Total: len(out), Limit: len(out), Offset: 0})
}

func (h *handlers) bot(w http.ResponseWriter, r *http.Request) (discordcalls.Bot, bool) {
	id, ok := pathID(w, r, "id", discordcalls.ErrBotNotFound)
	if !ok {
		return discordcalls.Bot{}, false
	}
	b, err := discordcalls.GetBot(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "bot", err)
		return b, false
	}
	return b, true
}

func (h *handlers) getBot(w http.ResponseWriter, r *http.Request) {
	if b, ok := h.bot(w, r); ok {
		kit.OK(w, r, h.view(b))
	}
}

type botInput struct {
	Name  *string `json:"name"`
	Token *string `json:"token"`
}

// reload runs the saved bots after a change, outside the request.
func (h *handlers) reload() {
	go func() { _ = h.svc.Reload(context.Background()) }()
}

func (h *handlers) createBot(w http.ResponseWriter, r *http.Request) {
	var in botInput
	if !kit.Bind(w, r, &in) {
		return
	}
	if in.Token == nil {
		fail(w, r, "", discordcalls.ErrTokenInvalid)
		return
	}
	checked, err := h.svc.CheckToken(r.Context(), *in.Token)
	if err != nil {
		fail(w, r, "token", err)
		return
	}
	b := discordcalls.Bot{Name: checked.Username, UserID: checked.UserID, ApplicationID: checked.ApplicationID}
	if in.Name != nil {
		b.Name = strings.TrimSpace(*in.Name)
	}
	if b.Name == "" {
		b.Name = "Discord"
	}
	var id int64
	if !h.write(w, r, "create", func(tx *store.Tx) error {
		var err error
		if id, err = discordcalls.CreateBot(r.Context(), tx, b, checked.Sealed, h.now()); err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "discord_bot.connected", TargetType: "discord_bot", TargetID: routeutil.IDText(id),
			Details: map[string]any{"name": b.Name, "bot_user_id": b.UserID, "application_id": b.ApplicationID}})
	}) {
		return
	}
	h.reload()
	b, err = discordcalls.GetBot(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "bot", err)
		return
	}
	kit.Created(w, r, h.view(b))
}

func (h *handlers) updateBot(w http.ResponseWriter, r *http.Request) {
	var in botInput
	if !kit.Bind(w, r, &in) {
		return
	}
	b, ok := h.bot(w, r)
	if !ok {
		return
	}
	sealed := ""
	if in.Token != nil {
		checked, err := h.svc.CheckToken(r.Context(), *in.Token)
		if err != nil {
			fail(w, r, "token", err)
			return
		}
		sealed, b.UserID, b.ApplicationID = checked.Sealed, checked.UserID, checked.ApplicationID
	}
	if in.Name != nil {
		b.Name = strings.TrimSpace(*in.Name)
	}
	if !h.write(w, r, "update", func(tx *store.Tx) error {
		if err := discordcalls.UpdateBot(r.Context(), tx, b, sealed, h.now()); err != nil {
			return err
		}
		action := "discord_bot.renamed"
		if sealed != "" {
			action = "discord_bot.token_replaced"
		}
		return audit(r, tx, auditlog.Entry{Action: action, TargetType: "discord_bot", TargetID: b.ID,
			Details: map[string]any{"name": b.Name, "bot_user_id": b.UserID}})
	}) {
		return
	}
	if sealed != "" {
		h.reload()
	}
	b, err := discordcalls.GetBot(r.Context(), h.d.Store, parseID(b.ID))
	if err != nil {
		fail(w, r, "bot", err)
		return
	}
	kit.OK(w, r, h.view(b))
}

func (h *handlers) deleteBot(w http.ResponseWriter, r *http.Request) {
	b, ok := h.bot(w, r)
	if !ok {
		return
	}
	if !h.write(w, r, "delete", func(tx *store.Tx) error {
		gone, err := discordcalls.DeleteBot(r.Context(), tx, parseID(b.ID))
		if err != nil {
			return err
		}
		names := []string{}
		for _, c := range gone {
			names = append(names, c.Name)
		}
		return audit(r, tx, auditlog.Entry{Action: "discord_bot.removed", TargetType: "discord_bot", TargetID: b.ID,
			Details: map[string]any{"name": b.Name, "channels_removed": names}})
	}) {
		return
	}
	h.reload()
	kit.OK(w, r, nil)
}

func (h *handlers) testBot(w http.ResponseWriter, r *http.Request) {
	var in struct {
		GuildID   string `json:"guild_id"`
		ChannelID string `json:"channel_id"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	b, ok := h.bot(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	res := h.svc.Test(ctx, parseID(b.ID), in.GuildID, in.ChannelID)
	routeutil.AuditAfter(r, h.d, "discord_bot.tested", b.ID, func(tx *store.Tx) error {
		return audit(r, tx, auditlog.Entry{Action: "discord_bot.tested", TargetType: "discord_bot", TargetID: b.ID,
			Details: map[string]any{"guild_id": in.GuildID, "channel_id": in.ChannelID, "ok": res.OK, "reason": res.Reason}})
	})
	kit.OK(w, r, res)
}

// mayUse reports whether the person may use the Discord server guild for
// channels of the departments: any of the bots' in single-company mode; with
// several companies on this server whoever may connect bots, and a
// department's own admin where the company has a channel already.
func (h *handlers) mayUse(r *http.Request, guild string, departments access.Scope) (bool, error) {
	multi, err := access.MultiCompany(r.Context(), h.d.Store)
	if err != nil || !multi || authn.Grants(r).HasSystem("integration.edit") {
		return err == nil, err
	}
	return discordcalls.UsesServer(r.Context(), h.d.Store, guild, departments)
}

// mayPlace refuses a channel of a department in a Discord server the person
// may not use for it, and reports whether the request may go on.
func (h *handlers) mayPlace(w http.ResponseWriter, r *http.Request, x discordcalls.Channel) bool {
	ok, err := h.mayUse(r, x.GuildID, access.Scope{IDs: []int64{parseID(x.DepartmentID)}})
	if err != nil {
		routeutil.Internal(w, r, "discord server", err)
		return false
	}
	if !ok {
		routeutil.ForbiddenServer(w, r, "integration.edit")
	}
	return ok
}

// serverView is a Discord server one of the bots is in.
type serverView struct {
	BotID   string `json:"bot_id"`
	BotName string `json:"bot_name"`
	ID      string `json:"id"`
	Name    string `json:"name"`
}

func (h *handlers) servers(w http.ResponseWriter, r *http.Request) {
	bots, err := discordcalls.ListBots(r.Context(), h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "bots", err)
		return
	}
	out := []serverView{}
	for _, b := range bots {
		for _, g := range h.svc.Status(b.ID).Guilds {
			ok, err := h.mayUse(r, g.ID, authn.Grants(r).Scope("discord.edit"))
			if err != nil {
				routeutil.Internal(w, r, "discord servers", err)
				return
			}
			if !ok {
				continue
			}
			out = append(out, serverView{BotID: b.ID, BotName: b.Name, ID: g.ID, Name: g.Name})
		}
	}
	kit.OK(w, r, kit.Page[serverView]{Items: out, Total: len(out), Limit: len(out), Offset: 0})
}

// voiceChannelView is a voice channel of a server.
type voiceChannelView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// ConfiguredID is the phone system's channel that dials it, "" for
	// none.
	ConfiguredID string `json:"configured_id"`
	// Hidden is a channel Discord hides from the bot because it may not
	// view it; its name is then "".
	Hidden bool `json:"hidden"`
}

// mayRead refuses a Discord server the person may not use, as one no bot is
// in, and reports whether the request may go on.
func (h *handlers) mayRead(w http.ResponseWriter, r *http.Request) bool {
	ok, err := h.mayUse(r, r.PathValue("guild_id"), authn.Grants(r).Scope("discord.edit"))
	if err != nil {
		routeutil.Internal(w, r, "discord server", err)
		return false
	}
	if !ok {
		fail(w, r, "", discordcalls.ErrChannelInvalid)
	}
	return ok
}

func (h *handlers) voiceChannels(w http.ResponseWriter, r *http.Request) {
	if !h.mayRead(w, r) {
		return
	}
	list, err := h.svc.VoiceChannels(r.PathValue("bot_id"), r.PathValue("guild_id"))
	if err != nil {
		fail(w, r, "channels", err)
		return
	}
	configured, _, err := discordcalls.List(r.Context(), h.d.Store, access.Scope{All: true}, 1_000_000, 0)
	if err != nil {
		routeutil.Internal(w, r, "channels", err)
		return
	}
	scope := authn.Grants(r).Scope("discord.view")
	out := []voiceChannelView{}
	for _, c := range list {
		v := voiceChannelView{ID: c.ID, Name: c.Name, Hidden: c.Hidden()}
		if v.Hidden {
			v.Name = ""
		}
		for _, x := range configured {
			if x.ChannelID == c.ID && scope.Contains(parseID(x.DepartmentID)) {
				v.ConfiguredID = x.ID
			}
		}
		out = append(out, v)
	}
	kit.OK(w, r, kit.Page[voiceChannelView]{Items: out, Total: len(out), Limit: len(out), Offset: 0})
}

func (h *handlers) roles(w http.ResponseWriter, r *http.Request) {
	if !h.mayRead(w, r) {
		return
	}
	list, err := h.svc.Roles(r.PathValue("bot_id"), r.PathValue("guild_id"))
	if err != nil {
		fail(w, r, "roles", err)
		return
	}
	kit.OK(w, r, kit.Page[dc.RoleInfo]{Items: list, Total: len(list), Limit: len(list), Offset: 0})
}

func (h *handlers) sound(w http.ResponseWriter, r *http.Request) {
	pcm := dc.StandardSound(r.PathValue("sound"))
	if pcm == nil {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.not_found", "not_found")
		return
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	_, _ = w.Write(audio.WAVFromPCM(dc.SampleRate, pcm))
}

// channelView is a channel with how many callers are in it, wait for it or
// ring there now.
type channelView struct {
	discordcalls.Channel
	Calls     int  `json:"calls"`
	Connected bool `json:"connected"`
}

func (h *handlers) withLive(r *http.Request, list []discordcalls.Channel) []channelView {
	out := make([]channelView, 0, len(list))
	var live []engine.DiscordState
	if eng := h.engineOf(); eng != nil {
		live, _ = eng.DiscordChannels(r.Context())
	}
	for _, c := range list {
		v := channelView{Channel: c}
		for _, s := range live {
			if s.ChannelID == c.ID {
				v.Calls, v.Connected = len(s.Members)+s.Waiting, s.Connected
			}
		}
		out = append(out, v)
	}
	return out
}

func (h *handlers) listChannels(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 500)
	if !ok {
		return
	}
	items, total, err := discordcalls.List(r.Context(), h.d.Store, authn.Grants(r).Scope("discord.view"), limit, offset)
	if err != nil {
		routeutil.Internal(w, r, "list", err)
		return
	}
	kit.OK(w, r, kit.Page[channelView]{Items: h.withLive(r, items), Total: total, Limit: limit, Offset: offset})
}

// channel reads a channel the person may see; another department's
// answers 404.
func (h *handlers) channel(w http.ResponseWriter, r *http.Request, need string) (discordcalls.Channel, bool) {
	id, ok := pathID(w, r, "id", discordcalls.ErrChannelNotFound)
	if !ok {
		return discordcalls.Channel{}, false
	}
	x, err := discordcalls.Get(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return x, false
	}
	g := authn.Grants(r)
	dept := parseID(x.DepartmentID)
	if !g.HasIn("discord.view", dept) && !g.HasIn("discord.edit", dept) {
		fail(w, r, "", discordcalls.ErrChannelNotFound)
		return x, false
	}
	if need != "" && !g.HasIn(need, dept) {
		routeutil.Forbidden(w, r, need)
		return x, false
	}
	return x, true
}

func (h *handlers) getChannel(w http.ResponseWriter, r *http.Request) {
	if x, ok := h.channel(w, r, ""); ok {
		kit.OK(w, r, h.withLive(r, []discordcalls.Channel{x})[0])
	}
}

func pinSet(in discordcalls.ChannelInput) bool {
	return in.PIN != nil && strings.TrimSpace(*in.PIN) != ""
}

func (h *handlers) createChannel(w http.ResponseWriter, r *http.Request) {
	var in discordcalls.ChannelInput
	if !kit.Bind(w, r, &in) {
		return
	}
	x := discordcalls.NewChannel()
	if in.DepartmentID == nil || *in.DepartmentID == "" {
		dept, err := access.DefaultDepartment(r.Context(), h.d.Store)
		if err != nil {
			routeutil.Internal(w, r, "department", err)
			return
		}
		x.DepartmentID = routeutil.IDText(dept)
		in.DepartmentID = nil
	}
	pin, err := discordcalls.Apply(r.Context(), h.d.Store, &x, in)
	if err != nil {
		fail(w, r, "", err)
		return
	}
	if !authn.Grants(r).HasIn("discord.edit", parseID(x.DepartmentID)) {
		routeutil.Forbidden(w, r, "discord.edit")
		return
	}
	if !h.mayPlace(w, r, x) {
		return
	}
	if err := h.svc.Describe(&x); err != nil {
		fail(w, r, "describe", err)
		return
	}
	if err := h.svc.CheckRoles(x); err != nil {
		fail(w, r, "roles", err)
		return
	}
	var id int64
	if !h.write(w, r, "create", func(tx *store.Tx) error {
		if err := music.CheckClass(r.Context(), h.d.Store, h.d.Media, tx, x.MusicClass); err != nil {
			return err
		}
		var err error
		if id, err = discordcalls.CreateChannel(r.Context(), tx, x, nil, h.now()); err != nil {
			return err
		}
		if pin != nil && *pin != "" {
			x.ID = routeutil.IDText(id)
			if err := discordcalls.UpdateChannel(r.Context(), tx, x, h.svc.HashPIN(id, pin), h.now()); err != nil {
				return err
			}
		}
		return audit(r, tx, auditlog.Entry{Action: "discord_channel.created", TargetType: "discord_channel", TargetID: routeutil.IDText(id),
			DepartmentID: parseID(x.DepartmentID), Details: accessDetails(x, pinSet(in))})
	}) {
		return
	}
	h.answer(w, r, id, http.StatusCreated)
}

// accessDetails is what the audit log keeps of a channel's access: who
// gets in, never the PIN.
func accessDetails(x discordcalls.Channel, pinSet bool) map[string]any {
	return map[string]any{"number": x.Number, "name": x.Name, "guild_id": x.GuildID, "channel_id": x.ChannelID,
		"inside_everyone": x.InsideEveryone, "inside_department_ids": x.InsideDepartmentIDs, "outside_anyone": x.OutsideAnyone, "outside_people": x.OutsidePeople,
		"callers": x.Callers, "pin_set": pinSet || x.HasPIN, "show_caller_name": x.ShowCallerName, "max_minutes": x.MaxMinutes,
		"alone_seconds": x.AloneSeconds, "fallback": x.Fallback,
		"welcome": x.Welcome, "waiting": x.Waiting, "music_class": x.MusicClass, "mute_hint": x.MuteHint,
		"message": x.Message, "ping_role": x.PingRole, "control_role": x.ControlRole, "show_number": x.ShowNumber,
		"sound_join": x.SoundJoin, "sound_leave": x.SoundLeave, "sound_ring": x.SoundRing}
}

func (h *handlers) answer(w http.ResponseWriter, r *http.Request, id int64, status int) {
	x, err := discordcalls.Get(r.Context(), h.d.Store, id)
	if err != nil {
		fail(w, r, "read", err)
		return
	}
	v := h.withLive(r, []discordcalls.Channel{x})[0]
	if status == http.StatusCreated {
		kit.Created(w, r, v)
		return
	}
	kit.OK(w, r, v)
}

func (h *handlers) updateChannel(w http.ResponseWriter, r *http.Request) {
	var in discordcalls.ChannelInput
	if !kit.Bind(w, r, &in) {
		return
	}
	x, ok := h.channel(w, r, "discord.edit")
	if !ok {
		return
	}
	before := x
	pin, err := discordcalls.Apply(r.Context(), h.d.Store, &x, in)
	if err != nil {
		fail(w, r, "", err)
		return
	}
	if !authn.Grants(r).HasIn("discord.edit", parseID(x.DepartmentID)) {
		routeutil.Forbidden(w, r, "discord.edit")
		return
	}
	if (x.GuildID != before.GuildID || x.DepartmentID != before.DepartmentID) && !h.mayPlace(w, r, x) {
		return
	}
	if x.BotID != before.BotID || x.GuildID != before.GuildID || x.ChannelID != before.ChannelID {
		if err := h.svc.Describe(&x); err != nil {
			fail(w, r, "describe", err)
			return
		}
	}
	if x.PingRole != before.PingRole || x.ControlRole != before.ControlRole {
		if err := h.svc.CheckRoles(x); err != nil {
			fail(w, r, "roles", err)
			return
		}
	}
	id := parseID(x.ID)
	accessChanged := x.InsideEveryone != before.InsideEveryone || !slices.Equal(x.InsideDepartmentIDs, before.InsideDepartmentIDs) ||
		x.OutsideAnyone != before.OutsideAnyone || x.OutsidePeople != before.OutsidePeople || !slices.Equal(x.Callers, before.Callers) || pin != nil || x.ControlRole != before.ControlRole
	if !h.write(w, r, "update", func(tx *store.Tx) error {
		if x.MusicClass != before.MusicClass {
			if err := music.CheckClass(r.Context(), h.d.Store, h.d.Media, tx, x.MusicClass); err != nil {
				return err
			}
		}
		if err := discordcalls.UpdateChannel(r.Context(), tx, x, h.svc.HashPIN(id, pin), h.now()); err != nil {
			return err
		}
		action := "discord_channel.updated"
		if accessChanged {
			action = "discord_channel.access_changed"
		}
		details := accessDetails(x, pinSet(in))
		if pin != nil {
			details["pin_set"] = *pin != ""
		}
		return audit(r, tx, auditlog.Entry{Action: action, TargetType: "discord_channel", TargetID: x.ID,
			DepartmentID: parseID(x.DepartmentID), Details: details})
	}) {
		return
	}
	h.answer(w, r, id, http.StatusOK)
}

func (h *handlers) deleteChannel(w http.ResponseWriter, r *http.Request) {
	x, ok := h.channel(w, r, "discord.edit")
	if !ok {
		return
	}
	if !h.write(w, r, "delete", func(tx *store.Tx) error {
		rel, err := discordcalls.DeleteChannel(r.Context(), tx, parseID(x.ID))
		if err != nil {
			return err
		}
		return audit(r, tx, auditlog.Entry{Action: "discord_channel.deleted", TargetType: "discord_channel", TargetID: x.ID,
			DepartmentID: parseID(x.DepartmentID), Details: map[string]any{"number": x.Number, "name": x.Name, "released": rel}})
	}) {
		return
	}
	kit.OK(w, r, nil)
}

// callView is a caller in a channel now.
type callView struct {
	CallID      string     `json:"call_id"`
	Name        string     `json:"name"`
	Number      string     `json:"number"`
	ExtensionID string     `json:"extension_id"`
	Muted       bool       `json:"muted"`
	JoinedAt    httpx.Time `json:"joined_at"`
}

func (h *handlers) channelCalls(w http.ResponseWriter, r *http.Request) {
	x, ok := h.channel(w, r, "")
	if !ok {
		return
	}
	out := struct {
		Connected bool       `json:"connected"`
		Waiting   int        `json:"waiting"`
		Calls     []callView `json:"calls"`
	}{Calls: []callView{}}
	if eng := h.engineOf(); eng != nil {
		live, err := eng.DiscordChannels(r.Context())
		if err != nil && !errors.Is(err, engine.ErrStopped) {
			routeutil.Internal(w, r, "live", err)
			return
		}
		for _, s := range live {
			if s.ChannelID != x.ID {
				continue
			}
			out.Connected, out.Waiting = s.Connected, s.Waiting
			for _, m := range s.Members {
				number := m.Party.Number
				if m.Party.Extension != "" {
					number = m.Party.Extension
				}
				out.Calls = append(out.Calls, callView{CallID: m.CallID, Name: m.Party.Name, Number: number,
					ExtensionID: m.Party.ExtensionID, Muted: m.Muted, JoinedAt: httpx.TimeOf(m.JoinedAt)})
			}
		}
	}
	kit.OK(w, r, out)
}

func (h *handlers) endChannel(w http.ResponseWriter, r *http.Request) {
	x, ok := h.channel(w, r, "discord.edit")
	if !ok {
		return
	}
	eng := h.engineOf()
	if eng == nil {
		fail(w, r, "", discordcalls.ErrNobodyInChannel)
		return
	}
	if err := eng.DiscordEnd(r.Context(), x.ID); err != nil {
		if errors.Is(err, engine.ErrDiscordNotFound) || errors.Is(err, engine.ErrDiscordOff) {
			fail(w, r, "", discordcalls.ErrNobodyInChannel)
			return
		}
		routeutil.Internal(w, r, "end", err)
		return
	}
	routeutil.AuditAfter(r, h.d, "discord_channel.ended", x.ID, func(tx *store.Tx) error {
		return audit(r, tx, auditlog.Entry{Action: "discord_channel.ended", TargetType: "discord_channel", TargetID: x.ID,
			DepartmentID: parseID(x.DepartmentID), Details: map[string]any{"number": x.Number, "name": x.Name}})
	})
	kit.OK(w, r, nil)
}
