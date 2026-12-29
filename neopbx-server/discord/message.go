package discord

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
	"unicode"
)

// Messages in a voice channel's own chat, whose id is the voice channel's,
// with buttons under them. A press comes over the gateway as
// INTERACTION_CREATE, so nothing has to reach the server from outside;
// it is answered over REST within three seconds (docs/discord.md).

// Button is a button under a message. ID comes back with a press, at most
// 100 characters.
type Button struct {
	ID, Label string
	Style     ButtonStyle
}

// ButtonStyle is how Discord draws a button.
type ButtonStyle int

// The styles, by Discord's numbers.
const (
	ButtonSecondary ButtonStyle = 2
	ButtonSuccess   ButtonStyle = 3
	ButtonDanger    ButtonStyle = 4
)

// Message is what the bot writes. Content is Discord's markdown: text from
// outside goes in through EscapeText only.
type Message struct {
	Content string
	// PingRole is the one role the message may notify; every other mention
	// in it, whoever wrote it, notifies nobody.
	PingRole string
	Buttons  []Button
	// Nonce names a message being created, at most 25 characters: a second
	// try with the same one within some minutes makes no second message.
	Nonce string
}

const flagSuppressEmbeds = 1 << 2

func allowedMentions(role string) map[string]any {
	m := map[string]any{"parse": []string{}}
	if role != "" {
		m["roles"] = []string{role}
	}
	return m
}

func (m Message) body() map[string]any {
	rows := []map[string]any{}
	if len(m.Buttons) > 0 {
		row := make([]map[string]any, 0, len(m.Buttons))
		for _, b := range m.Buttons {
			row = append(row, map[string]any{"type": 2, "style": b.Style, "label": cutRunes(b.Label, 80), "custom_id": b.ID})
		}
		rows = append(rows, map[string]any{"type": 1, "components": row})
	}
	b := map[string]any{"content": cutRunes(m.Content, 2000), "allowed_mentions": allowedMentions(m.PingRole), "components": rows, "flags": flagSuppressEmbeds}
	if m.Nonce != "" {
		b["nonce"], b["enforce_nonce"] = m.Nonce, true
	}
	return b
}

func cutRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// EscapeText makes text from outside (a caller's name) plain in a message:
// one line of at most n characters, every sign of Discord's markdown
// escaped, so it is no formatting, no link and no mention.
func EscapeText(s string, n int) string {
	s = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case !unicode.IsPrint(r):
			// Control characters, and the marks that turn the writing
			// direction of the rest of the line
			return -1
		}
		return r
	}, s)), " ")
	var b strings.Builder
	for _, r := range cutRunes(s, n) {
		if r < unicode.MaxASCII && (unicode.IsPunct(r) || unicode.IsSymbol(r)) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
		if r == '@' {
			// "@everyone" stays a word even where a backslash is shown
			b.WriteRune('\u200b')
		}
	}
	return b.String()
}

// CreateMessage writes a message and answers its id.
func (r *REST) CreateMessage(ctx context.Context, channel string, m Message) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	err := r.do(ctx, http.MethodPost, "/channels/"+url.PathEscape(channel)+"/messages", m.body(), &out)
	return out.ID, err
}

// EditMessage replaces a message of the bot, its buttons too.
func (r *REST) EditMessage(ctx context.Context, channel, id string, m Message) error {
	return r.do(ctx, http.MethodPatch, "/channels/"+url.PathEscape(channel)+"/messages/"+url.PathEscape(id), m.body(), nil)
}

// Press is a button somebody pressed under a message of the bot. What it
// says of the message and the person is Discord's word.
type Press struct {
	BotID int64
	// ApplicationID, GuildID, ChannelID and MessageID are where it was
	// pressed, ButtonID the button's.
	ApplicationID, GuildID, ChannelID, MessageID, ButtonID string
	UserID                                                 string
	// Roles are the person's roles in the server.
	Roles []string

	id, token string
	rest      *REST
}

// The answers to a press, by Discord's numbers.
const (
	answerMessage  = 4
	answerNothing  = 6
	answerUpdate   = 7
	flagOnlyForOne = 1 << 6
)

func (p Press) answer(ctx context.Context, kind int, data any) error {
	if p.rest == nil {
		return nil
	}
	body := map[string]any{"type": kind}
	if data != nil {
		body["data"] = data
	}
	// The token in the address is a secret of its own: it stays out of
	// every error
	if err := p.rest.do(ctx, http.MethodPost, "/interactions/"+url.PathEscape(p.id)+"/"+url.PathEscape(p.token)+"/callback", body, nil); err != nil {
		return fmt.Errorf("answering a button in Discord: %w", err)
	}
	return nil
}

// Accept says the press was taken; the message changes by itself.
func (p Press) Accept(ctx context.Context) error { return p.answer(ctx, answerNothing, nil) }

// Tell answers the person who pressed, and nobody else sees it.
func (p Press) Tell(ctx context.Context, text string) error {
	return p.answer(ctx, answerMessage, map[string]any{"content": cutRunes(text, 2000), "flags": flagOnlyForOne, "allowed_mentions": allowedMentions("")})
}

// TakeButtons removes the buttons of the message that was pressed.
func (p Press) TakeButtons(ctx context.Context) error {
	return p.answer(ctx, answerUpdate, map[string]any{"components": []any{}})
}

// HasRole reports whether the person has a role of the server. The role
// with the server's id is everyone's.
func (p Press) HasRole(role string) bool {
	return role != "" && (role == p.GuildID || slices.Contains(p.Roles, role))
}

// maxPresses is how many presses of a bot are handled at a time; more are
// dropped, and Discord tells whoever pressed that nothing happened.
const maxPresses = 16

// interaction handles an INTERACTION_CREATE.
func (b *Bot) interaction(d json.RawMessage) {
	var i struct {
		ID            string `json:"id"`
		ApplicationID string `json:"application_id"`
		Type          int    `json:"type"`
		Token         string `json:"token"`
		GuildID       string `json:"guild_id"`
		ChannelID     string `json:"channel_id"`
		Member        struct {
			User  User     `json:"user"`
			Roles []string `json:"roles"`
		} `json:"member"`
		Message struct {
			ID string `json:"id"`
		} `json:"message"`
		Data struct {
			ComponentType int    `json:"component_type"`
			CustomID      string `json:"custom_id"`
		} `json:"data"`
	}
	const component, button = 3, 2
	if json.Unmarshal(d, &i) != nil || i.Type != component || i.Data.ComponentType != button || i.GuildID == "" || i.Member.User.ID == "" {
		return
	}
	onPress := b.m.onPress.Load()
	if onPress == nil {
		return
	}
	p := Press{BotID: b.id, ApplicationID: i.ApplicationID, GuildID: i.GuildID, ChannelID: i.ChannelID, MessageID: i.Message.ID,
		ButtonID: i.Data.CustomID, UserID: i.Member.User.ID, Roles: i.Member.Roles, id: i.ID, token: i.Token, rest: b.rest}
	select {
	case b.presses <- struct{}{}:
	default:
		b.log.Warn("too many buttons pressed at once in Discord; one is ignored")
		return
	}
	go func() {
		defer func() { <-b.presses }()
		(*onPress)(p)
	}()
}

// RoleInfo is a role of a server for picking one.
type RoleInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Mentionable: a message of the bot may notify the role.
	Mentionable bool `json:"mentionable"`
}

// Roles lists the server's roles people can have, the highest first as
// Discord shows them: without @everyone and the roles of bots.
func (b *Bot) Roles(guild string) ([]RoleInfo, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	gs := b.guilds[guild]
	if gs == nil {
		return nil, ErrNotInServer
	}
	roles := slices.Clone(gs.guild.Roles)
	sort.SliceStable(roles, func(i, j int) bool { return roles[i].Position > roles[j].Position })
	out := []RoleInfo{}
	for _, r := range roles {
		if r.ID != guild && !r.Managed {
			out = append(out, RoleInfo{ID: r.ID, Name: r.Name, Mentionable: r.Mentionable})
		}
	}
	return out, nil
}

// roleChanged keeps the server's roles as the gateway tells them.
func (b *Bot) roleChanged(t string, d json.RawMessage) {
	var ev struct {
		GuildID string `json:"guild_id"`
		RoleID  string `json:"role_id"`
		Role    Role   `json:"role"`
	}
	if json.Unmarshal(d, &ev) != nil {
		return
	}
	id := ev.Role.ID
	if t == "GUILD_ROLE_DELETE" {
		id = ev.RoleID
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	gs := b.guilds[ev.GuildID]
	if gs == nil || id == "" {
		return
	}
	roles := slices.DeleteFunc(slices.Clone(gs.guild.Roles), func(r Role) bool { return r.ID == id })
	if t != "GUILD_ROLE_DELETE" {
		roles = append(roles, ev.Role)
	}
	gs.guild.Roles = roles
	if t == "GUILD_ROLE_DELETE" {
		b.m.gone(Gone{BotID: b.id, GuildID: ev.GuildID, RoleID: id})
	}
}

// MissingToWrite names the permissions the bot lacks to write into a voice
// channel's chat, none when it may.
func (b *Bot) MissingToWrite(ctx context.Context, guild, channel string) ([]string, error) {
	g, ch, err := b.channelInfo(guild, channel)
	if err != nil {
		return nil, err
	}
	if ch.Hidden() {
		return []string{"view_channel"}, nil
	}
	b.mu.Lock()
	me := b.user.ID
	b.mu.Unlock()
	member, err := b.rest.Member(ctx, guild, me)
	if err != nil {
		return nil, err
	}
	b.mu.Lock()
	b.setMine(guild, member.Roles)
	b.mu.Unlock()
	perms := Permissions(g, member, me, ch)
	out := missingPermissions(perms&^PermChangeNickname&(PermViewChannel|PermConnect) | PermSpeak | PermChangeNickname)
	if perms&PermSendMessages == 0 {
		out = append(out, "send_messages")
	}
	return out, nil
}

// CannotWrite reports whether the bot is known not to be able to write into a
// voice channel's chat, from what Discord told it, without asking.
func (b *Bot) CannotWrite(guild, channel string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	gs := b.guilds[guild]
	if gs == nil || !gs.knowsMe {
		return false
	}
	ch, ok := gs.channels[channel]
	if !ok {
		return false
	}
	const need = PermViewChannel | PermConnect | PermSendMessages
	return ch.Hidden() || Permissions(gs.guild, Member{Roles: gs.mine}, b.user.ID, ch)&need != need
}

// Write writes a message into a voice channel's chat with one of the phone
// system's bots; Edit changes it with the same bot.
func (m *Manager) Write(ctx context.Context, botID int64, channel string, msg Message) (string, error) {
	b := m.Bot(botID)
	if b == nil {
		return "", ErrBotOff
	}
	return b.rest.CreateMessage(ctx, channel, msg)
}

// Edit replaces a message the bot wrote.
func (m *Manager) Edit(ctx context.Context, botID int64, channel, id string, msg Message) error {
	b := m.Bot(botID)
	if b == nil {
		return ErrBotOff
	}
	return b.rest.EditMessage(ctx, channel, id, msg)
}
