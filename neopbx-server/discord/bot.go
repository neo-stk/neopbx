package discord

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

// The reasons a bot cannot put a caller into a channel. Each has a spoken
// prompt (Reason) and a sentence on the console.
var (
	// ErrBotOff: no bot is connected (no token, or Discord refused it).
	ErrBotOff = errors.New("discord: the bot is not connected")
	// ErrNotInServer: the bot is not a member of the channel's server.
	ErrNotInServer = errors.New("discord: the bot is not in this Discord server")
	// ErrNoChannel: the channel does not exist or is not a voice channel.
	ErrNoChannel = errors.New("discord: no such voice channel")
	// ErrChannelBusy: the bot is in another voice channel of the same
	// server, and no other bot of the phone system is free there.
	ErrChannelBusy = errors.New("discord: the bot is in another voice channel of this server")
	// ErrChannelFull: the channel has a user limit and it is reached.
	ErrChannelFull = errors.New("discord: the voice channel is full")
	// ErrJoinTimeout: Discord did not let the bot into the channel in time.
	ErrJoinTimeout = errors.New("discord: Discord did not let the bot into the voice channel")
)

// PermissionError names the permissions the bot lacks in a channel.
type PermissionError struct{ Missing []string }

func (e *PermissionError) Error() string {
	return fmt.Sprintf("discord: the bot lacks these permissions in the channel: %v", e.Missing)
}

// missingPermissions names what of BotPermissions is not in perms.
func missingPermissions(perms uint64) []string {
	var out []string
	for _, p := range []struct {
		bit  uint64
		name string
	}{{PermViewChannel, "view_channel"}, {PermConnect, "connect"}, {PermSpeak, "speak"}, {PermChangeNickname, "change_nickname"}} {
		if perms&p.bit == 0 {
			out = append(out, p.name)
		}
	}
	return out
}

// BotState is how a bot's gateway connection is.
type BotState string

// The states.
const (
	StateConnecting BotState = "connecting"
	StateConnected  BotState = "connected"
	StateRefused    BotState = "refused"
	StateOffline    BotState = "offline"
)

// GuildInfo is a server the bot is in.
type GuildInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// BotStatus is what the console shows about a bot.
type BotStatus struct {
	State         BotState    `json:"state"`
	UserID        string      `json:"user_id"`
	Username      string      `json:"username"`
	ApplicationID string      `json:"application_id"`
	Guilds        []GuildInfo `json:"guilds"`
	// Error is the last reason the connection failed, in English for the
	// log; the console says it with its own words by State.
	Error string `json:"-"`
}

type guildState struct {
	guild    Guild
	channels map[string]Channel
	// voice maps a user id to the voice channel the user is in.
	voice map[string]string
	// mine are the bot's own roles, known once Discord told them: with the
	// server, with a change of them, or in answer to a question.
	mine    []string
	knowsMe bool
}

// setMine notes the bot's own roles in a server. The caller holds b.mu.
func (b *Bot) setMine(guild string, roles []string) {
	if gs := b.guilds[guild]; gs != nil {
		gs.mine, gs.knowsMe = roles, true
	}
}

// joining is a voice join under way: the two halves Discord sends.
type joining struct {
	channel   string
	sessionID string
	token     string
	endpoint  string
	done      chan struct{}
	closed    bool
}

// Bot is one Discord bot of the phone system.
type Bot struct {
	id    int64
	token string
	rest  *REST
	gw    *gateway
	log   *slog.Logger
	m     *Manager

	mu      sync.Mutex
	state   BotState
	lastErr error
	user    User
	app     Application
	guilds  map[string]*guildState
	joins   map[string]*joining
	links   map[string]*Link // by guild: the channel link the bot is in
	// leaving is the link of a guild that ended and is still leaving
	// Discord; the next link of the guild waits for it.
	leaving map[string]*Link
	// leftVoice is closed when Discord confirms that the bot left the
	// guild's voice channel.
	leftVoice map[string]chan struct{}
	// lateLeaves counts, per guild, leaves the bot asked for whose
	// confirmation was not waited for: one Discord did not confirm in
	// time, or the leave after a join that failed. Discord answers voice state requests in order, so their
	// confirmation can only come before the bot's next voice state with a
	// channel: until then, a voice state without a channel is that
	// confirmation and not a removal of a link that joined since.
	lateLeaves map[string]int
	// bots are the users known to be bots, by id.
	bots map[string]bool
	// presses holds a place for each button press handled now.
	presses  chan struct{}
	ready    chan struct{}
	readyHit bool
	// pending are the servers READY named that have not arrived yet.
	pending map[string]bool

	cancel context.CancelFunc
	done   chan struct{}
}

func newBot(m *Manager, id int64, token string) *Bot {
	log := m.o.Log.With("discord_bot", id)
	rest := NewREST(m.o.API, token, m.o.Version, m.o.HTTP)
	b := &Bot{id: id, token: token, rest: rest, log: log, m: m, state: StateConnecting,
		guilds: map[string]*guildState{}, joins: map[string]*joining{}, links: map[string]*Link{}, leaving: map[string]*Link{}, leftVoice: map[string]chan struct{}{}, lateLeaves: map[string]int{}, bots: map[string]bool{}, presses: make(chan struct{}, maxPresses), ready: make(chan struct{}), done: make(chan struct{})}
	b.gw = &gateway{rest: rest, token: token, handler: b, log: log, url: m.o.Gateway, http: m.o.HTTP}
	return b
}

func (b *Bot) start() {
	ctx, cancel := context.WithCancel(context.Background())
	b.cancel = cancel
	go func() {
		defer close(b.done)
		if u, err := b.rest.Me(ctx); err == nil {
			b.mu.Lock()
			b.user = u
			b.mu.Unlock()
		}
		if a, err := b.rest.Application(ctx); err == nil {
			b.mu.Lock()
			b.app = a
			b.mu.Unlock()
		}
		err := b.gw.run(ctx)
		if errors.Is(err, ErrGatewayClosed) {
			b.mu.Lock()
			b.state, b.lastErr = StateRefused, err
			b.mu.Unlock()
			b.log.Warn("Discord refused the bot; it stays off until its token is replaced", "err", err)
			b.m.gone(Gone{BotID: b.id})
		}
	}()
}

func (b *Bot) stop() {
	b.mu.Lock()
	links := make([]*Link, 0, len(b.links))
	for _, l := range b.links {
		links = append(links, l)
	}
	b.mu.Unlock()
	for _, l := range links {
		l.end(ReasonBotRemoved)
	}
	if b.cancel != nil {
		b.cancel()
		b.gw.close()
		<-b.done
	}
}

// connected implements gatewayHandler.
func (b *Bot) connected(up bool, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch {
	case up:
		b.state, b.lastErr = StateConnected, nil
	case errors.Is(err, ErrGatewayClosed):
		b.state, b.lastErr = StateRefused, err
	default:
		if b.state != StateRefused {
			b.state = StateOffline
		}
		b.lastErr = err
	}
}

// dispatch implements gatewayHandler.
func (b *Bot) dispatch(t string, d json.RawMessage) {
	switch t {
	case "READY":
		var r struct {
			User   User `json:"user"`
			Guilds []struct {
				ID string `json:"id"`
			} `json:"guilds"`
		}
		if json.Unmarshal(d, &r) == nil {
			b.mu.Lock()
			b.user = r.User
			// The servers follow READY one by one; the bot is ready for
			// calls when they are all there, or after five seconds.
			b.pending = map[string]bool{}
			for _, g := range r.Guilds {
				if _, have := b.guilds[g.ID]; !have {
					b.pending[g.ID] = true
				}
			}
			b.checkReady()
			b.mu.Unlock()
			time.AfterFunc(5*time.Second, func() {
				b.mu.Lock()
				b.pending = nil
				b.checkReady()
				b.mu.Unlock()
			})
		}
	case "GUILD_CREATE", "GUILD_UPDATE":
		var g struct {
			Guild
			Unavailable bool      `json:"unavailable"`
			Channels    []Channel `json:"channels"`
			VoiceStates []struct {
				UserID    string `json:"user_id"`
				ChannelID string `json:"channel_id"`
			} `json:"voice_states"`
			Members []member `json:"members"`
		}
		if json.Unmarshal(d, &g) != nil || g.Unavailable {
			return
		}
		b.mu.Lock()
		gs := b.guilds[g.ID]
		if gs == nil {
			gs = &guildState{channels: map[string]Channel{}, voice: map[string]string{}}
			b.guilds[g.ID] = gs
		}
		if t == "GUILD_UPDATE" {
			gs.guild.Name, gs.guild.OwnerID, gs.guild.Roles = g.Name, g.OwnerID, g.Roles
		} else {
			gs.guild = g.Guild
			gs.guild.ID = g.ID
			// The list is whole: who left while the gateway was away is
			// not in it
			clear(gs.voice)
			for _, ch := range g.Channels {
				ch.GuildID = g.ID
				gs.channels[ch.ID] = ch
			}
			for _, vs := range g.VoiceStates {
				gs.voice[vs.UserID] = vs.ChannelID
			}
		}
		for _, m := range g.Members {
			b.sawUser(m)
			if m.User.ID == b.user.ID {
				b.setMine(g.ID, m.Roles)
			}
		}
		delete(b.pending, g.ID)
		b.checkReady()
		l := b.links[g.ID]
		b.mu.Unlock()
		if l != nil {
			l.peopleChanged()
		}
	case "GUILD_MEMBER_UPDATE":
		// Without the intent for members it comes for the bot itself only
		var m struct {
			member
			GuildID string `json:"guild_id"`
		}
		if json.Unmarshal(d, &m) != nil {
			return
		}
		b.mu.Lock()
		if m.User.ID == b.user.ID {
			b.setMine(m.GuildID, m.Roles)
		}
		b.mu.Unlock()
	case "INTERACTION_CREATE":
		b.interaction(d)
	case "GUILD_ROLE_CREATE", "GUILD_ROLE_UPDATE", "GUILD_ROLE_DELETE":
		b.roleChanged(t, d)
	case "GUILD_DELETE":
		var g struct {
			ID          string `json:"id"`
			Unavailable bool   `json:"unavailable"`
		}
		if json.Unmarshal(d, &g) != nil || g.Unavailable {
			return
		}
		b.mu.Lock()
		delete(b.guilds, g.ID)
		l := b.links[g.ID]
		b.mu.Unlock()
		if l != nil {
			l.end(ReasonBotRemoved)
		}
		b.m.gone(Gone{BotID: b.id, GuildID: g.ID})
	case "CHANNEL_CREATE", "CHANNEL_UPDATE", "CHANNEL_DELETE":
		var ch Channel
		if json.Unmarshal(d, &ch) != nil || ch.GuildID == "" {
			return
		}
		b.mu.Lock()
		gs := b.guilds[ch.GuildID]
		var l *Link
		if gs != nil {
			if t == "CHANNEL_DELETE" {
				delete(gs.channels, ch.ID)
				if cur := b.links[ch.GuildID]; cur != nil && cur.channel == ch.ID {
					l = cur
				}
			} else {
				gs.channels[ch.ID] = ch
			}
		}
		b.mu.Unlock()
		if l != nil {
			l.end(ReasonBotRemoved)
		}
		if t == "CHANNEL_DELETE" {
			b.m.gone(Gone{BotID: b.id, GuildID: ch.GuildID, ChannelID: ch.ID})
		}
	case "VOICE_STATE_UPDATE":
		var vs struct {
			GuildID   string  `json:"guild_id"`
			ChannelID *string `json:"channel_id"`
			UserID    string  `json:"user_id"`
			SessionID string  `json:"session_id"`
			Member    member  `json:"member"`
		}
		if json.Unmarshal(d, &vs) != nil || vs.GuildID == "" {
			return
		}
		channel := ""
		if vs.ChannelID != nil {
			channel = *vs.ChannelID
		}
		b.mu.Lock()
		if gs := b.guilds[vs.GuildID]; gs != nil {
			if channel == "" {
				delete(gs.voice, vs.UserID)
			} else {
				gs.voice[vs.UserID] = channel
			}
		}
		b.sawUser(vs.Member)
		here := b.links[vs.GuildID]
		var lost *Link
		if vs.UserID == b.user.ID {
			// asked: the bot left because it asked to.
			asked := false
			switch {
			case channel != "":
				delete(b.lateLeaves, vs.GuildID)
			case b.lateLeaves[vs.GuildID] > 0:
				b.lateLeaves[vs.GuildID]--
				asked = true
			case b.leftVoice[vs.GuildID] != nil:
				close(b.leftVoice[vs.GuildID])
				delete(b.leftVoice, vs.GuildID)
				asked = true
			}
			if j := b.joins[vs.GuildID]; j != nil && channel == j.channel {
				j.sessionID = vs.SessionID
				b.joinComplete(j)
			}
			if l := b.links[vs.GuildID]; l != nil && channel != l.channel && !asked {
				// Someone disconnected or moved the bot.
				lost = l
			}
		}
		b.mu.Unlock()
		if lost != nil {
			lost.end(ReasonBotRemoved)
		} else if here != nil {
			here.peopleChanged()
		}
	case "VOICE_SERVER_UPDATE":
		var vs struct {
			GuildID  string  `json:"guild_id"`
			Token    string  `json:"token"`
			Endpoint *string `json:"endpoint"`
		}
		if json.Unmarshal(d, &vs) != nil || vs.GuildID == "" {
			return
		}
		b.mu.Lock()
		var moved *Link
		if j := b.joins[vs.GuildID]; j != nil {
			j.token = vs.Token
			if vs.Endpoint != nil {
				j.endpoint = *vs.Endpoint
			}
			b.joinComplete(j)
		} else if l := b.links[vs.GuildID]; l != nil && vs.Endpoint != nil {
			moved = l
		}
		b.mu.Unlock()
		if moved != nil && vs.Endpoint != nil {
			// The channel moved to another voice server: connect there.
			go moved.moveTo(*vs.Endpoint, vs.Token)
		}
	}
}

// checkReady closes ready once READY came and its servers arrived. The
// caller holds b.mu.
func (b *Bot) checkReady() {
	if b.pending != nil && len(b.pending) == 0 || b.pending == nil && b.state == StateConnected {
		if !b.readyHit {
			b.readyHit = true
			close(b.ready)
		}
	}
}

// joinComplete closes the join's wait once both halves are there. The
// caller holds b.mu.
func (b *Bot) joinComplete(j *joining) {
	if !j.closed && j.sessionID != "" && j.token != "" && j.endpoint != "" {
		j.closed = true
		close(j.done)
	}
}

// waitReady waits for the gateway's first READY.
func (b *Bot) waitReady(ctx context.Context) error {
	b.mu.Lock()
	state, ready := b.state, b.ready
	b.mu.Unlock()
	if state == StateRefused {
		return ErrBotOff
	}
	select {
	case <-ready:
		return nil
	case <-ctx.Done():
		return ErrBotOff
	}
}

// Status reports the bot's connection and servers.
func (b *Bot) Status() BotStatus {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := BotStatus{State: b.state, UserID: b.user.ID, Username: b.user.Username, ApplicationID: b.app.ID, Guilds: []GuildInfo{}}
	if b.lastErr != nil {
		s.Error = b.lastErr.Error()
	}
	for id, g := range b.guilds {
		s.Guilds = append(s.Guilds, GuildInfo{ID: id, Name: g.guild.Name})
	}
	sort.Slice(s.Guilds, func(i, j int) bool { return s.Guilds[i].Name < s.Guilds[j].Name })
	return s
}

// VoiceChannels lists a server's voice channels, sorted as Discord shows
// them.
func (b *Bot) VoiceChannels(guild string) ([]Channel, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	gs := b.guilds[guild]
	if gs == nil {
		return nil, ErrNotInServer
	}
	out := []Channel{}
	for _, ch := range gs.channels {
		if ch.Voice() {
			out = append(out, ch)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Position != out[j].Position {
			return out[i].Position < out[j].Position
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

// channelInfo returns a channel and its server from the cache.
func (b *Bot) channelInfo(guild, channel string) (Guild, Channel, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	gs := b.guilds[guild]
	if gs == nil {
		return Guild{}, Channel{}, ErrNotInServer
	}
	ch, ok := gs.channels[channel]
	if !ok || !ch.Voice() {
		return Guild{}, Channel{}, ErrNoChannel
	}
	return gs.guild, ch, nil
}

// member is a member of a server as voice states carry it.
type member struct {
	User struct {
		ID  string `json:"id"`
		Bot bool   `json:"bot"`
	} `json:"user"`
	Roles []string `json:"roles"`
}

// sawUser keeps which users are bots. The caller holds b.mu.
func (b *Bot) sawUser(m member) {
	if m.User.ID != "" && m.User.Bot {
		b.bots[m.User.ID] = true
	}
}

// PeopleIn counts the people in a voice channel, without this bot and any
// other one, such as a bot that plays music there.
func (b *Bot) PeopleIn(guild, channel string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	gs := b.guilds[guild]
	if gs == nil {
		return 0
	}
	n := 0
	for user, ch := range gs.voice {
		if ch == channel && user != b.user.ID && !b.bots[user] {
			n++
		}
	}
	return n
}

// HumansIn counts the users besides the bot in a voice channel, who take
// its places.
func (b *Bot) HumansIn(guild, channel string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	gs := b.guilds[guild]
	if gs == nil {
		return 0
	}
	n := 0
	for user, ch := range gs.voice {
		if ch == channel && user != b.user.ID {
			n++
		}
	}
	return n
}

// InVoice is the voice channel Discord has the bot in on a server, ""
// for none, as the gateway last told it.
func (b *Bot) InVoice(guild string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if gs := b.guilds[guild]; gs != nil {
		return gs.voice[b.user.ID]
	}
	return ""
}

// Nick asks Discord for the bot's nickname on a server, "" for none.
func (b *Bot) Nick(ctx context.Context, guild string) (string, error) {
	b.mu.Lock()
	me := b.user.ID
	b.mu.Unlock()
	m, err := b.rest.Member(ctx, guild, me)
	if err != nil || m.Nick == nil {
		return "", err
	}
	return *m.Nick, nil
}

// check finds out whether the bot can join a channel: it is in the
// server, the channel is a voice channel, it has the permissions, and the
// channel has room.
func (b *Bot) check(ctx context.Context, guild, channel string) error {
	g, ch, err := b.channelInfo(guild, channel)
	if err != nil {
		return err
	}
	if ch.Hidden() {
		return &PermissionError{Missing: []string{"view_channel"}}
	}
	b.mu.Lock()
	me := b.user.ID
	b.mu.Unlock()
	member, err := b.rest.Member(ctx, guild, me)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return ErrNotInServer
		}
		return err
	}
	b.mu.Lock()
	b.setMine(guild, member.Roles)
	b.mu.Unlock()
	if missing := missingPermissions(Permissions(g, member, me, ch)); len(missing) > 0 {
		return &PermissionError{Missing: missing}
	}
	if ch.UserLimit > 0 && b.HumansIn(guild, channel) >= ch.UserLimit {
		return ErrChannelFull
	}
	return nil
}

// joinVoice puts the bot into a voice channel and connects to its voice
// server.
//
// rep collects what the end-to-end encryption does (the link's report).
func (b *Bot) joinVoice(ctx context.Context, guild, channel string, rep *daveReport) (*voiceConn, error) {
	b.mu.Lock()
	if b.joins[guild] != nil {
		b.mu.Unlock()
		return nil, ErrChannelBusy
	}
	j := &joining{channel: channel, done: make(chan struct{})}
	b.joins[guild] = j
	me := b.user.ID
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		if b.joins[guild] == j {
			delete(b.joins, guild)
		}
		b.mu.Unlock()
	}()
	if err := b.gw.voiceState(ctx, guild, channel); err != nil {
		return nil, err
	}
	wait, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	select {
	case <-j.done:
	case <-wait.Done():
		b.leaveUnwatched(guild)
		return nil, ErrJoinTimeout
	}
	b.mu.Lock()
	p := voiceParams{Endpoint: j.endpoint, GuildID: guild, ChannelID: channel, UserID: me, SessionID: j.sessionID, Token: j.token, HTTP: b.m.o.HTTP, LocalOnly: b.m.o.LocalOnly}
	b.mu.Unlock()
	vc, err := dialVoice(ctx, p, b.log.With("guild", guild), rep)
	if err != nil {
		b.leaveUnwatched(guild)
		return nil, err
	}
	return vc, nil
}

// leaveUnwatched asks Discord to take the bot out of the guild's voice
// channel without waiting: its confirmation then counts as the bot's own
// leave and not as a removal of the guild's link (a link that tried to
// join again ends as lost, not as removed).
func (b *Bot) leaveUnwatched(guild string) {
	b.mu.Lock()
	b.lateLeaves[guild]++
	b.mu.Unlock()
	_ = b.gw.voiceState(context.Background(), guild, "")
}

// leaveVoice takes the bot out of the server's voice channel and waits
// until Discord confirms it, so that confirmation cannot reach a link of
// the guild that joins after this one.
func (b *Bot) leaveVoice(guild string) {
	left := make(chan struct{})
	b.mu.Lock()
	b.leftVoice[guild] = left
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		if b.leftVoice[guild] == left {
			delete(b.leftVoice, guild)
		}
		b.mu.Unlock()
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := b.gw.voiceState(ctx, guild, ""); err != nil {
		b.log.Info("could not tell Discord that the bot leaves the voice channel", "err", err)
		return
	}
	select {
	case <-left:
	case <-ctx.Done():
		b.log.Info("Discord did not confirm that the bot left the voice channel", "guild", guild)
		b.mu.Lock()
		if b.leftVoice[guild] == left {
			b.lateLeaves[guild]++
		}
		b.mu.Unlock()
	}
}

// Manager runs the phone system's bots and the links of channels with
// callers in them.
type Manager struct {
	o Options

	// setting lets one change of the bots at a time end and start them, so
	// none is stopped before it started.
	setting sync.Mutex

	mu    sync.Mutex
	bots  map[int64]*Bot
	links map[string]*Link // by channel id
	// onPress gets the buttons pressed under the bots' messages (OnPress).
	onPress atomic.Pointer[func(Press)]
	// onGone hears what the bots lost in Discord (OnGone).
	onGone atomic.Pointer[func(Gone)]
}

// OnPress sets who gets the buttons pressed in Discord. It runs on a
// goroutine of its own for each press and may block; Discord waits three
// seconds for an answer.
func (m *Manager) OnPress(fn func(Press)) { m.onPress.Store(&fn) }

// Gone is something a bot has no more: a role or a voice channel of a server,
// the whole server when neither is named, everything without a server. A server
// Discord calls unavailable is still there.
type Gone struct {
	BotID                      int64
	GuildID, ChannelID, RoleID string
}

// OnGone has fn called, in a goroutine of its own, when a bot lost something.
func (m *Manager) OnGone(fn func(Gone)) { m.onGone.Store(&fn) }

func (m *Manager) gone(g Gone) {
	if fn := m.onGone.Load(); fn != nil {
		go (*fn)(g)
	}
}

// Options configure a Manager.
type Options struct {
	// API is Discord's REST address, DefaultAPI when "". Tests point it
	// and Gateway at discordfake.
	API string
	// Gateway is the gateway's address; "" asks the REST API.
	Gateway string
	// Version is NeoPBX's version for the User-Agent.
	Version string
	Log     *slog.Logger
	HTTP    *http.Client
	// LocalOnly keeps the bots on this machine (a test stack with a fake
	// Discord): the REST API, the gateway and the voice servers with their
	// audio, whatever addresses the answers name.
	LocalOnly bool
	// JoinTimeout limits how long joining a channel may take; zero is 20
	// seconds.
	JoinTimeout time.Duration
}

// NewManager makes a manager without bots.
func NewManager(o Options) *Manager {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.JoinTimeout <= 0 {
		o.JoinTimeout = 20 * time.Second
	}
	if o.LocalOnly {
		o.HTTP = LocalClient()
	}
	return &Manager{o: o, bots: map[int64]*Bot{}, links: map[string]*Link{}}
}

// BotConfig is a bot as the store holds it.
type BotConfig struct {
	ID    int64
	Token string
}

// SetBots runs exactly the bots given: new ones start, removed ones stop
// (their channels' calls end), and a bot whose token changed starts over.
func (m *Manager) SetBots(cfgs []BotConfig) {
	for _, id := range m.setBots(cfgs) {
		m.gone(Gone{BotID: id})
	}
}

// setBots is SetBots; it names the bots that are no more.
func (m *Manager) setBots(cfgs []BotConfig) (removed []int64) {
	m.setting.Lock()
	defer m.setting.Unlock()
	want := map[int64]string{}
	for _, c := range cfgs {
		want[c.ID] = c.Token
	}
	m.mu.Lock()
	var stop []*Bot
	var start []*Bot
	for id, b := range m.bots {
		if tok, ok := want[id]; !ok || tok != b.token {
			stop = append(stop, b)
			delete(m.bots, id)
			if !ok {
				removed = append(removed, id)
			}
		}
	}
	for id, tok := range want {
		if _, ok := m.bots[id]; !ok {
			b := newBot(m, id, tok)
			m.bots[id] = b
			start = append(start, b)
		}
	}
	m.mu.Unlock()
	for _, b := range stop {
		b.stop()
	}
	for _, b := range start {
		b.start()
	}
	return removed
}

// Close stops every bot.
func (m *Manager) Close() { m.setBots(nil) }

// Bot returns a running bot.
func (m *Manager) Bot(id int64) *Bot {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.bots[id]
}

// Running reports whether any bot runs.
func (m *Manager) Running() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.bots) > 0
}

// Status reports a bot's state; a bot that does not run is offline.
func (m *Manager) Status(id int64) BotStatus {
	if b := m.Bot(id); b != nil {
		return b.Status()
	}
	return BotStatus{State: StateOffline, Guilds: []GuildInfo{}}
}

// candidates lists the bots that can serve a channel: the one the
// channel names first, then every other bot in the same server.
func (m *Manager) candidates(botID int64, guild string) []*Bot {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []*Bot
	if b := m.bots[botID]; b != nil {
		out = append(out, b)
	}
	ids := make([]int64, 0, len(m.bots))
	for id := range m.bots {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		b := m.bots[id]
		if id == botID {
			continue
		}
		b.mu.Lock()
		_, in := b.guilds[guild]
		b.mu.Unlock()
		if in {
			out = append(out, b)
		}
	}
	return out
}

// Test joins a channel for a few seconds and says what failed, if
// anything: the steps a real call takes, without a caller.
func (m *Manager) Test(ctx context.Context, botID int64, guild, channel string, stay time.Duration) error {
	b := m.Bot(botID)
	if b == nil {
		return ErrBotOff
	}
	if _, err := b.rest.Me(ctx); err != nil {
		return err
	}
	l, err := m.Open(ctx, LinkRequest{BotID: botID, GuildID: guild, ChannelID: channel, Nick: "Test"})
	if err != nil {
		return err
	}
	defer l.Close()
	wait, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	for !l.Ready() && !l.alone() {
		select {
		case <-wait.Done():
			return fmt.Errorf("%w: end-to-end encryption did not start", ErrVoiceUnreachable)
		case <-l.Done():
			return l.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	select {
	case <-time.After(stay):
	case <-l.Done():
		return l.Err()
	case <-ctx.Done():
	}
	return nil
}
