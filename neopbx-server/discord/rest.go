// Package discord connects the phone system to Discord voice channels: a
// caller dials a number, the admin's bot joins a voice channel, and the
// caller and the people in the channel hear each other (docs/discord.md).
//
// The package holds the bot's REST client, its gateway connection, the
// voice connection with Discord's transport encryption and DAVE (the
// end-to-end encryption every voice channel requires), and the media
// bridge between a call's audio in Asterisk and the channel's Opus
// streams. Everything runs in the server's own process: DAVE and Opus are
// pure Go, so nothing here needs cgo or a second program.
package discord

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// DefaultAPI is Discord's REST address with the API version the bot speaks.
const DefaultAPI = "https://discord.com/api/v10"

// The permission bits the bot needs in a voice channel
// (docs.discord.com/developers/topics/permissions).
const (
	PermAdministrator  uint64 = 1 << 3
	PermViewChannel    uint64 = 1 << 10
	PermSendMessages   uint64 = 1 << 11
	PermConnect        uint64 = 1 << 20
	PermSpeak          uint64 = 1 << 21
	PermChangeNickname uint64 = 1 << 26
	// BotPermissions is what the invitation link asks for: see the
	// channel, connect, speak, and change its own nickname so people in
	// the channel see that a phone is listening.
	BotPermissions = PermViewChannel | PermConnect | PermSpeak | PermChangeNickname | PermSendMessages
)

// The channel types the bot can join.
const (
	ChannelGuildVoice = 2
	ChannelGuildStage = 13
)

// The errors of the REST client.
var (
	// ErrTokenRefused: Discord does not accept the token (401).
	ErrTokenRefused = errors.New("discord: the token was refused")
	// ErrForbidden: the bot may not do this (403).
	ErrForbidden = errors.New("discord: the bot has no permission for this")
	// ErrNotFound: no such server, channel or member, or the bot is not
	// in the server (404).
	ErrNotFound = errors.New("discord: not found")
	// ErrUnreachable: Discord did not answer.
	ErrUnreachable = errors.New("discord: Discord is not reachable")
	// ErrUserToken: the token is a person's account token, which Discord's
	// terms forbid for automation.
	ErrUserToken = errors.New("discord: this is an account's token, not a bot's")
	// ErrTokenFormat: the text is not a token.
	ErrTokenFormat = errors.New("discord: this does not look like a bot token")
)

// APIError is an answer of Discord's REST API that is not a success.
type APIError struct {
	Status  int
	Code    int
	Message string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("discord: HTTP %d, code %d: %s", e.Status, e.Code, e.Message)
}

// Unwrap maps the status to the package's errors.
func (e *APIError) Unwrap() error {
	switch e.Status {
	case http.StatusUnauthorized:
		return ErrTokenRefused
	case http.StatusForbidden:
		return ErrForbidden
	case http.StatusNotFound:
		return ErrNotFound
	}
	return nil
}

// CheckToken refuses text that cannot be a bot token before it goes to
// Discord: empty or too long text, whitespace inside, a "Bot " prefix is
// taken off, and the old account tokens that start with "mfa." are
// refused as account tokens. A token Discord does not know is refused
// later by Discord itself (ErrTokenRefused).
func CheckToken(token string) (string, error) {
	token = strings.TrimSpace(token)
	if len(token) > 4 && strings.EqualFold(token[:4], "bot ") {
		token = strings.TrimSpace(token[4:])
	}
	if strings.HasPrefix(token, "mfa.") {
		return "", ErrUserToken
	}
	if len(token) < 50 || len(token) > 200 || strings.ContainsAny(token, " \t\r\n\"'") {
		return "", ErrTokenFormat
	}
	if strings.Count(token, ".") != 2 {
		return "", ErrTokenFormat
	}
	return token, nil
}

// REST is the bot's client of Discord's REST API.
type REST struct {
	base    string
	token   string
	agent   string
	http    *http.Client
	retries int
}

// NewREST makes a client. base is DefaultAPI unless a test points it at a
// fake; version names NeoPBX's version in the User-Agent Discord asks for.
func NewREST(base, token, version string, client *http.Client) *REST {
	if base == "" {
		base = DefaultAPI
	}
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	if version == "" {
		version = "dev"
	}
	return &REST{base: strings.TrimRight(base, "/"), token: token, agent: "DiscordBot (https://neopbx.org, " + version + ")", http: client, retries: 2}
}

// do sends one request and reads the JSON answer into out. A 429 is
// retried after the time Discord names, up to five seconds, twice.
func (r *REST) do(ctx context.Context, method, path string, body, out any) error {
	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			return err
		}
	}
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, method, r.base+path, bytes.NewReader(payload))
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bot "+r.token)
		req.Header.Set("User-Agent", r.agent)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := r.http.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("%w: %s %s", ErrUnreachable, method, redactPath(path))
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		if err != nil {
			return fmt.Errorf("%w: %v", ErrUnreachable, err)
		}
		if resp.StatusCode == http.StatusTooManyRequests && attempt < r.retries {
			var rl struct {
				RetryAfter float64 `json:"retry_after"`
			}
			_ = json.Unmarshal(data, &rl)
			wait := time.Duration(rl.RetryAfter * float64(time.Second))
			if wait <= 0 {
				wait = time.Second
			}
			if wait > 5*time.Second {
				return &APIError{Status: resp.StatusCode, Message: "rate limited"}
			}
			select {
			case <-time.After(wait):
				continue
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		if resp.StatusCode/100 != 2 {
			e := &APIError{Status: resp.StatusCode}
			var m struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
			}
			if json.Unmarshal(data, &m) == nil {
				e.Code, e.Message = m.Code, m.Message
			}
			return e
		}
		if out == nil || len(data) == 0 {
			return nil
		}
		return json.Unmarshal(data, out)
	}
}

// redactPath keeps ids out of error texts that might reach a log.
func redactPath(p string) string {
	parts := strings.Split(p, "/")
	for i, s := range parts {
		if _, err := strconv.ParseUint(s, 10, 64); err == nil {
			parts[i] = "{id}"
		}
		if i == 3 && parts[1] == "interactions" {
			parts[i] = "{token}"
		}
	}
	return strings.Join(parts, "/")
}

// User is a Discord user.
type User struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Bot      bool   `json:"bot"`
}

// Application is the bot's application.
type Application struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Guild is a Discord server as the bot sees it.
type Guild struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	OwnerID string `json:"owner_id"`
	Roles   []Role `json:"roles"`
}

// Role is a role of a server.
type Role struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Permissions string `json:"permissions"`
	Position    int    `json:"position"`
	// Managed is a role of a bot or an integration.
	Managed     bool `json:"managed"`
	Mentionable bool `json:"mentionable"`
}

// Overwrite is a channel's permission overwrite for a role (type 0) or a
// member (type 1).
type Overwrite struct {
	ID    string `json:"id"`
	Type  int    `json:"type"`
	Allow string `json:"allow"`
	Deny  string `json:"deny"`
}

// Channel is a channel of a server.
type Channel struct {
	ID          string      `json:"id"`
	GuildID     string      `json:"guild_id"`
	Type        int         `json:"type"`
	Name        string      `json:"name"`
	Position    int         `json:"position"`
	ParentID    string      `json:"parent_id"`
	Overwrites  []Overwrite `json:"permission_overwrites"`
	UserLimit   int         `json:"user_limit"`
	RTCRegion   string      `json:"rtc_region"`
	Flags       uint64      `json:"flags"`
	VoiceStatus string      `json:"-"`
}

// ChannelObfuscated marks a channel the bot may not view. Discord still
// sends it over the gateway, but with a placeholder name and made-up
// permission overwrites, so nothing but its id, type and position is true.
const ChannelObfuscated uint64 = 1 << 17

// Voice reports whether people can talk in the channel.
func (c Channel) Voice() bool { return c.Type == ChannelGuildVoice }

// Hidden reports whether Discord hides the channel from the bot.
func (c Channel) Hidden() bool { return c.Flags&ChannelObfuscated != 0 }

// Member is a member of a server.
type Member struct {
	User  *User    `json:"user"`
	Nick  *string  `json:"nick"`
	Roles []string `json:"roles"`
}

// Me is the bot's own user.
func (r *REST) Me(ctx context.Context) (User, error) {
	var u User
	err := r.do(ctx, http.MethodGet, "/users/@me", nil, &u)
	return u, err
}

// Application is the bot's application, whose id the invitation link
// names.
func (r *REST) Application(ctx context.Context) (Application, error) {
	var a Application
	err := r.do(ctx, http.MethodGet, "/oauth2/applications/@me", nil, &a)
	return a, err
}

// Guilds are the servers the bot is in.
func (r *REST) Guilds(ctx context.Context) ([]Guild, error) {
	var out []Guild
	after := ""
	for {
		var page []Guild
		q := url.Values{"limit": {"200"}}
		if after != "" {
			q.Set("after", after)
		}
		if err := r.do(ctx, http.MethodGet, "/users/@me/guilds?"+q.Encode(), nil, &page); err != nil {
			return nil, err
		}
		out = append(out, page...)
		if len(page) < 200 {
			return out, nil
		}
		after = page[len(page)-1].ID
	}
}

// Guild is one server with its roles.
func (r *REST) Guild(ctx context.Context, id string) (Guild, error) {
	var g Guild
	err := r.do(ctx, http.MethodGet, "/guilds/"+url.PathEscape(id), nil, &g)
	return g, err
}

// Channels are a server's channels.
func (r *REST) Channels(ctx context.Context, guild string) ([]Channel, error) {
	var out []Channel
	err := r.do(ctx, http.MethodGet, "/guilds/"+url.PathEscape(guild)+"/channels", nil, &out)
	for i := range out {
		out[i].GuildID = guild
	}
	return out, err
}

// Member is one member of a server.
func (r *REST) Member(ctx context.Context, guild, user string) (Member, error) {
	var m Member
	err := r.do(ctx, http.MethodGet, "/guilds/"+url.PathEscape(guild)+"/members/"+url.PathEscape(user), nil, &m)
	return m, err
}

// SetNick changes the bot's nickname in a server; "" takes it away.
func (r *REST) SetNick(ctx context.Context, guild, nick string) error {
	body := map[string]any{"nick": nil}
	if nick != "" {
		body["nick"] = nick
	}
	return r.do(ctx, http.MethodPatch, "/guilds/"+url.PathEscape(guild)+"/members/@me", body, nil)
}

// GatewayURL is the address of Discord's gateway for bots.
func (r *REST) GatewayURL(ctx context.Context) (string, error) {
	var g struct {
		URL string `json:"url"`
	}
	if err := r.do(ctx, http.MethodGet, "/gateway/bot", nil, &g); err != nil {
		return "", err
	}
	if g.URL == "" {
		return "", fmt.Errorf("%w: no gateway address", ErrUnreachable)
	}
	return g.URL, nil
}

// InviteURL is the link that adds the bot to a server with exactly the
// permissions it needs.
func InviteURL(applicationID string) string {
	q := url.Values{"client_id": {applicationID}, "scope": {"bot"}, "permissions": {strconv.FormatUint(BotPermissions, 10)}}
	return "https://discord.com/oauth2/authorize?" + q.Encode()
}

// Permissions computes a member's permissions in a channel the way
// Discord does: the @everyone role and the member's roles, administrator
// gives everything, the owner has everything, then the channel's
// overwrites for @everyone, for the member's roles together, and for the
// member.
func Permissions(g Guild, m Member, userID string, ch Channel) uint64 {
	if g.OwnerID != "" && g.OwnerID == userID {
		return ^uint64(0)
	}
	roles := map[string]uint64{}
	for _, r := range g.Roles {
		p, _ := strconv.ParseUint(r.Permissions, 10, 64)
		roles[r.ID] = p
	}
	perms := roles[g.ID] // @everyone has the server's id
	for _, id := range m.Roles {
		perms |= roles[id]
	}
	if perms&PermAdministrator != 0 {
		return ^uint64(0)
	}
	parse := func(s string) uint64 { v, _ := strconv.ParseUint(s, 10, 64); return v }
	for _, o := range ch.Overwrites {
		if o.ID == g.ID {
			perms &^= parse(o.Deny)
			perms |= parse(o.Allow)
		}
	}
	var allow, deny uint64
	for _, o := range ch.Overwrites {
		if o.Type != 0 || o.ID == g.ID {
			continue
		}
		for _, id := range m.Roles {
			if id == o.ID {
				allow |= parse(o.Allow)
				deny |= parse(o.Deny)
			}
		}
	}
	perms &^= deny
	perms |= allow
	for _, o := range ch.Overwrites {
		if o.Type == 1 && o.ID == userID {
			perms &^= parse(o.Deny)
			perms |= parse(o.Allow)
		}
	}
	return perms
}
