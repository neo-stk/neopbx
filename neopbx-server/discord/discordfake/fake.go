// Package discordfake is a Discord for tests: the REST calls the bot
// uses, the gateway, voice servers with the voice gateway (version 8),
// the UDP side with the transport encryption the real one requires, and
// DAVE, with the fake in the voice gateway's role of the MLS external
// sender. People in a channel are fake speakers: real DAVE sessions that
// send a tone as Opus and decode what the bot sends, so a test measures
// audio both ways by frequency.
//
// It can also refuse the token, deny a permission, drop the gateway,
// move a channel to another voice server and remove the bot from a
// channel. Everything listens on 127.0.0.1 unless Options say otherwise;
// nothing leaves the machine.
package discordfake

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

// The ids of the fake's world.
const (
	BotUserID = "1100000000000000001"
	AppID     = "1100000000000000002"
	// Token is the bot token the fake accepts. It has the shape of a
	// real one and no meaning anywhere.
	Token = "MTEwMDAwMDAwMDAwMDAwMDAwMQ.fakefk.discordfake-token-for-tests-only-0000000000"
)

// The permission bits the fake checks.
const (
	PermViewChannel    = 1 << 10
	PermConnect        = 1 << 20
	PermSpeak          = 1 << 21
	PermChangeNickname = 1 << 26
	permBot            = PermViewChannel | PermConnect | PermSpeak | PermChangeNickname | PermSendMessages
)

// Options configure a fake.
type Options struct {
	// Host is the address the fake listens on; "" is 127.0.0.1.
	Host string
	// Addr is the REST API's and gateway's address and port, for a server
	// that is started with it (cmd/devseed); "" is a free port of Host.
	Addr string
	// Modes are the encryption modes the voice servers offer; nil offers
	// both.
	Modes []string
	// HeartbeatMillis is the gateways' heartbeat interval; zero is 1000.
	HeartbeatMillis int
	// Log takes the fake's account of each voice channel's DAVE group
	// (proposals, commits, welcomes, transitions) and its speakers' DAVE
	// sessions' warnings; nil logs nothing.
	Log *slog.Logger
}

// Fake is a running fake Discord.
type Fake struct {
	o      Options
	http   *httptest.Server
	voices []*voiceServer

	mu         sync.Mutex
	refused    bool
	guilds     map[string]*Guild
	gateways   map[*gwConn]bool
	sessionSeq int
	nicks      []NickChange
	speakers   []*Speaker
	voiceOf    map[string]int // guild -> index of its voice server
	identifies atomic.Int64
	resumes    atomic.Int64
	joins      atomic.Int64
	// voiceResumes counts the resumes on the voice gateways.
	voiceResumes atomic.Int64
	// voiceEarly counts the bot's messages on a voice socket before its
	// identify or resume; helloDelay holds the hello of new voice sockets
	// back and helloWait counts the sockets that wait for theirs.
	voiceEarly atomic.Int64
	helloDelay atomic.Int64
	helloWait  atomic.Int64
	// nickHold, when set, holds the bot's requests to clear its nickname.
	nickHold chan struct{}
	nickHeld int
	// bends change how the next voice gateway messages reach the bot.
	bends []Bend
	bent  []Bend
	// leaveDelay holds the confirmations of the bot's leaves; voiceQ
	// keeps a guild's voice events in order behind them.
	leaveDelay time.Duration
	voiceQ     map[string]chan struct{}
	// ignore counts the bot's voice gateway messages to ignore, by
	// opcode.
	ignore map[int]int
	// invalids counts the bot's invalid_commit_welcome messages.
	invalids atomic.Int64
	// early sends the next epoch's proposals before the announced
	// transition is executed (ProposeEarly).
	early atomic.Bool
	// held holds the proposals back (HoldProposals).
	held atomic.Bool
	// chat are the bot's messages (messages.go), roles the server's.
	chat  chat
	roles []Role
}

// HoldProposals holds the voice gateway's proposals (on) until it is
// called with false, which sends what waited; key packages that come
// meanwhile queue up. Waiting counts them.
func (f *Fake) HoldProposals(on bool) {
	f.held.Store(on)
	if on {
		return
	}
	for _, v := range f.voices {
		v.mu.Lock()
		calls := make([]*call, 0, len(v.calls))
		for _, c := range v.calls {
			calls = append(calls, c)
		}
		v.mu.Unlock()
		for _, c := range calls {
			c.post(c.process)
		}
	}
}

// Waiting counts the members of a server's call whose key packages wait
// to be proposed.
func (f *Fake) Waiting(guild string) int {
	f.mu.Lock()
	idx := f.voiceOf[guild]
	f.mu.Unlock()
	c := f.voices[idx].call(guild)
	if c == nil {
		return 0
	}
	done := make(chan int, 1)
	c.post(func() {
		n := 0
		for _, u := range c.queue {
			if c.kps[u] != nil {
				n++
			}
		}
		done <- n
	})
	select {
	case n := <-done:
		return n
	case <-time.After(time.Second):
		return 0
	}
}

// ProposeEarly makes the voice gateway send the proposals for the next
// epoch while the transition before is announced but not executed, as
// Discord may; the members hold them until the transition is executed.
func (f *Fake) ProposeEarly(on bool) { f.early.Store(on) }

// BotInvalids counts the times the bot told the voice gateway a commit or
// welcome was invalid, each of which has it removed from the group and
// added again: a resync.
func (f *Fake) BotInvalids() int { return int(f.invalids.Load()) }

// Bend changes how the voice gateway delivers one message to the bot, to
// stage what a slow or confused gateway does to its DAVE messages: a
// commit or welcome that comes late, twice or after the transition it
// belongs to, a proposal for someone the bot was not told about.
type Bend struct {
	// Op is the voice gateway opcode of the message: 11 clients
	// connect, 21 prepare transition, 22 execute transition, 24 prepare
	// epoch, 25 external sender, 27 proposals, 29 announce commit, 30
	// welcome.
	Op int
	// Skip lets that many messages with the opcode pass first.
	Skip int
	// Delay holds the message back; the messages after it overtake it.
	Delay time.Duration
	// Twice sends it twice.
	Twice bool
	// Drop does not send it.
	Drop bool
}

// BendBot bends the next message with b.Op the voice gateway sends the
// bot (after b.Skip of them). Bends wait in order, one per message.
func (f *Fake) BendBot(b Bend) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.bends = append(f.bends, b)
}

// Bent lists the bends that were applied, in order.
func (f *Fake) Bent() []Bend {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Bend(nil), f.bent...)
}

func (f *Fake) takeBend(op int) (Bend, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, b := range f.bends {
		if b.Op != op {
			continue
		}
		if b.Skip > 0 {
			f.bends[i].Skip--
			return Bend{}, false
		}
		f.bends = append(f.bends[:i], f.bends[i+1:]...)
		f.bent = append(f.bent, b)
		return b, true
	}
	return Bend{}, false
}

// RecreateGroup makes the voice server of a server's channel start a new
// DAVE group while the call goes on, as Discord does when the protocol
// version changes: every member resets, sends a new key package and is
// added again.
func (f *Fake) RecreateGroup(guild string) { f.RecreateGroupLate(guild, 0) }

// RecreateGroupLate is RecreateGroup where the speakers hear of the new
// group lag after the bot and go on talking in the old one until then.
func (f *Fake) RecreateGroupLate(guild string, lag time.Duration) {
	f.mu.Lock()
	idx := f.voiceOf[guild]
	f.mu.Unlock()
	if c := f.voices[idx].call(guild); c != nil {
		c.recreate(lag)
	}
}

// Guild is a server of the fake.
type Guild struct {
	ID   string
	Name string
	// BotPerms are the bot's permissions through its role; the default
	// is what the invitation asks for.
	BotPerms uint64
	Channels []*Channel
	// botNick is the bot's current nickname.
	botNick string
	voice   map[string]string // user -> channel
}

// Channel is a voice channel.
type Channel struct {
	ID   string
	Name string
	// DenyBot are permissions the channel's overwrite takes from the bot.
	DenyBot   uint64
	UserLimit int
}

// NickChange is a nickname the bot set.
type NickChange struct {
	Guild string
	Nick  string
	At    time.Time
}

// New starts a fake with one server "Fernhill IT" (id 1200000000000000001)
// and two voice channels, "Support" (1300000000000000001) and "Lounge"
// (1300000000000000002), and two voice servers.
func New(o Options) (*Fake, error) {
	if o.Host == "" {
		o.Host = "127.0.0.1"
	}
	if o.HeartbeatMillis == 0 {
		o.HeartbeatMillis = 1000
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.Modes == nil {
		o.Modes = []string{"aead_aes256_gcm_rtpsize", "aead_xchacha20_poly1305_rtpsize"}
	}
	f := &Fake{o: o, guilds: map[string]*Guild{}, gateways: map[*gwConn]bool{}, voiceOf: map[string]int{}, voiceQ: map[string]chan struct{}{},
		chat: chat{presses: map[string]*press{}}, roles: defaultRoles()}
	f.guilds[GuildID] = &Guild{ID: GuildID, Name: "Fernhill IT", BotPerms: permBot, voice: map[string]string{},
		Channels: []*Channel{{ID: ChannelSupport, Name: "Support"}, {ID: ChannelLounge, Name: "Lounge"}}}
	if o.Addr == "" {
		o.Addr = net.JoinHostPort(o.Host, "0")
	}
	ln, err := net.Listen("tcp", o.Addr)
	if err != nil {
		return nil, err
	}
	f.http = httptest.NewUnstartedServer(f.handler())
	f.http.Listener.Close()
	f.http.Listener = ln
	f.http.Start()
	for i := 0; i < 2; i++ {
		v, err := newVoiceServer(f, i)
		if err != nil {
			f.Close()
			return nil, err
		}
		f.voices = append(f.voices, v)
	}
	return f, nil
}

// AddChannel adds a voice channel to a server, before a bot connects.
func (f *Fake) AddChannel(guild string, ch Channel) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if g := f.guilds[guild]; g != nil {
		g.Channels = append(g.Channels, &ch)
	}
}

// URL is the fake's address, for NEOPBX_TEST_DISCORD_URL.
func (f *Fake) URL() string { return f.http.URL }

// The fake's server and channels.
const (
	GuildID        = "1200000000000000001"
	ChannelSupport = "1300000000000000001"
	ChannelLounge  = "1300000000000000002"
)

// Close stops the fake.
func (f *Fake) Close() {
	for _, v := range f.voices {
		v.close()
	}
	f.mu.Lock()
	for g := range f.gateways {
		g.ws.CloseNow()
	}
	f.mu.Unlock()
	f.http.Close()
}

// API is the REST address to give the bot.
func (f *Fake) API() string { return f.http.URL + "/api/v10" }

// Gateway is the gateway's address.
func (f *Fake) Gateway() string { return "ws" + strings.TrimPrefix(f.http.URL, "http") + "/gateway" }

// RefuseToken makes the REST API and the gateway refuse the token.
func (f *Fake) RefuseToken(on bool) {
	f.mu.Lock()
	f.refused = on
	f.mu.Unlock()
}

// SetBotPerms sets the bot's permissions in the server.
func (f *Fake) SetBotPerms(guild string, perms uint64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if g := f.guilds[guild]; g != nil {
		g.BotPerms = perms
	}
}

// DenyInChannel takes permissions from the bot in one channel. Like
// Discord, it tells the bot's gateways with a CHANNEL_UPDATE; a channel
// the bot may no longer view goes out obfuscated.
func (f *Fake) DenyInChannel(guild, channel string, deny uint64) {
	f.mu.Lock()
	var update map[string]any
	if g := f.guilds[guild]; g != nil {
		for i, ch := range g.Channels {
			if ch.ID == channel {
				ch.DenyBot = deny
				update = f.channelJSON(g, i, ch)
				update["guild_id"] = guild
			}
		}
	}
	gws := f.gatewaysLocked()
	f.mu.Unlock()
	if update != nil {
		for _, g := range gws {
			g.dispatch("CHANNEL_UPDATE", update)
		}
	}
}

// RemoveBotFromServer makes the bot leave the server, as when an admin of
// the server kicks it.
func (f *Fake) RemoveBotFromServer(guild string) {
	f.mu.Lock()
	delete(f.guilds, guild)
	gws := f.gatewaysLocked()
	f.mu.Unlock()
	for _, g := range gws {
		g.dispatch("GUILD_DELETE", map[string]any{"id": guild})
	}
	for _, v := range f.voices {
		v.kickBot(guild)
	}
}

// DeleteChannel deletes a channel of a server.
func (f *Fake) DeleteChannel(guild, channel string) {
	f.mu.Lock()
	if g := f.guilds[guild]; g != nil {
		g.Channels = slices.DeleteFunc(g.Channels, func(c *Channel) bool { return c.ID == channel })
	}
	gws := f.gatewaysLocked()
	f.mu.Unlock()
	for _, g := range gws {
		g.dispatch("CHANNEL_DELETE", map[string]any{"id": channel, "guild_id": guild, "type": 2})
	}
}

// ServerUnavailable tells the bots that Discord cannot reach a server for now.
func (f *Fake) ServerUnavailable(guild string) {
	f.mu.Lock()
	gws := f.gatewaysLocked()
	f.mu.Unlock()
	for _, g := range gws {
		g.dispatch("GUILD_DELETE", map[string]any{"id": guild, "unavailable": true})
	}
}

// Speakers are the people in a server's channels, in the order they
// came.
func (f *Fake) Speakers(guild string) []*Speaker {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*Speaker
	for _, s := range f.speakers {
		if s.guild == guild {
			out = append(out, s)
		}
	}
	return out
}

// Nicks are the nicknames the bot set, in order.
func (f *Fake) Nicks() []NickChange {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]NickChange(nil), f.nicks...)
}

// BotNick is the bot's nickname in a server now.
func (f *Fake) BotNick(guild string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if g := f.guilds[guild]; g != nil {
		return g.botNick
	}
	return ""
}

// BotChannel is the voice channel the bot is in, "" for none.
func (f *Fake) BotChannel(guild string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if g := f.guilds[guild]; g != nil {
		return g.voice[BotUserID]
	}
	return ""
}

// BotJoins counts the bot's requests to join a voice channel that the
// fake let through.
func (f *Fake) BotJoins() int64 { return f.joins.Load() }

// Identifies counts the gateway identifies, Resumes the resumes.
func (f *Fake) Identifies() int64 { return f.identifies.Load() }
func (f *Fake) Resumes() int64    { return f.resumes.Load() }

// DropGateway cuts every gateway connection without a close frame, as a
// network failure would.
func (f *Fake) DropGateway() {
	f.mu.Lock()
	gws := f.gatewaysLocked()
	f.mu.Unlock()
	for _, g := range gws {
		g.ws.CloseNow()
	}
}

// StallVoice makes the voice server of the bot's call hang: the bot's next
// heartbeat gets no answer and its socket is cut without a close frame.
// The session stays, so the bot can resume it.
func (f *Fake) StallVoice(guild string) {
	for _, v := range f.voices {
		v.stallBot(guild)
	}
}

// VoiceResumes counts the resumes on the voice gateways.
func (f *Fake) VoiceResumes() int64 { return f.voiceResumes.Load() }

// VoiceEarly counts the bot's messages on a voice socket before it
// identified or resumed there; each closed the socket with 4003.
func (f *Fake) VoiceEarly() int64 { return f.voiceEarly.Load() }

// DelayVoiceHello makes the voice gateways greet new sockets d late, so
// the bot cannot identify or resume before.
func (f *Fake) DelayVoiceHello(d time.Duration) { f.helloDelay.Store(int64(d)) }

// VoiceHellosHeld counts the voice sockets whose hello was held back.
func (f *Fake) VoiceHellosHeld() int64 { return f.helloWait.Load() }

// BotSpeaking is the bot's speaking state on its voice socket: false after
// a resume until the bot says it again.
func (f *Fake) BotSpeaking(guild string) bool {
	for _, v := range f.voices {
		c := v.call(guild)
		if c == nil {
			continue
		}
		if b := c.bot(); b != nil {
			b.mu.Lock()
			defer b.mu.Unlock()
			return b.speaking != 0
		}
	}
	return false
}

// KickBot disconnects the bot from its voice channel, as a moderator
// would.
func (f *Fake) KickBot(guild string) {
	f.setVoice(guild, BotUserID, "", "")
	for _, v := range f.voices {
		v.kickBot(guild)
	}
}

// MoveVoiceServer moves a server's voice to the other voice server: the
// bot gets a new VOICE_SERVER_UPDATE and its connection to the old one
// closes.
func (f *Fake) MoveVoiceServer(guild string) {
	f.mu.Lock()
	old := f.voiceOf[guild]
	next := (old + 1) % len(f.voices)
	f.voiceOf[guild] = next
	gws := f.gatewaysLocked()
	f.mu.Unlock()
	v := f.voices[next]
	for _, g := range gws {
		g.dispatch("VOICE_SERVER_UPDATE", map[string]any{"guild_id": guild, "token": v.issueToken(guild), "endpoint": v.endpoint()})
	}
	// The speakers follow the channel to the new server.
	f.voices[old].moveSpeakers(guild, v)
	f.voices[old].kickBotCode(guild, 4014)
}

func (f *Fake) gatewaysLocked() []*gwConn {
	out := make([]*gwConn, 0, len(f.gateways))
	for g := range f.gateways {
		out = append(out, g)
	}
	return out
}

func (f *Fake) channel(guild, channel string) *Channel {
	g := f.guilds[guild]
	if g == nil {
		return nil
	}
	for _, ch := range g.Channels {
		if ch.ID == channel {
			return ch
		}
	}
	return nil
}

// botPerms are the bot's permissions in a channel.
func (f *Fake) botPerms(guild, channel string) uint64 {
	g := f.guilds[guild]
	ch := f.channel(guild, channel)
	if g == nil || ch == nil {
		return 0
	}
	return g.BotPerms &^ ch.DenyBot
}

// setVoice records a user's voice state and tells the gateways.
func (f *Fake) setVoice(guild, user, channel, session string) {
	f.storeVoice(guild, user, channel, session)()
}

// storeVoice changes a voice state and returns the function that tells
// the gateways.
func (f *Fake) storeVoice(guild, user, channel, session string) func() {
	f.mu.Lock()
	g := f.guilds[guild]
	if g == nil {
		f.mu.Unlock()
		return func() {}
	}
	if channel == "" {
		delete(g.voice, user)
	} else {
		g.voice[user] = channel
	}
	gws := f.gatewaysLocked()
	f.mu.Unlock()
	var ch any
	if channel != "" {
		ch = channel
	}
	return func() {
		for _, gw := range gws {
			gw.dispatch("VOICE_STATE_UPDATE", map[string]any{"guild_id": guild, "channel_id": ch, "user_id": user, "session_id": session})
		}
	}
}

func (f *Fake) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/gateway", f.serveGateway)
	mux.HandleFunc("/api/v10/", f.serveREST)
	return mux
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// HoldNickResets holds the bot's requests to clear its nickname, which it
// sends last when it leaves a channel, until release is called: a bot that
// takes a moment to leave.
func (f *Fake) HoldNickResets() (release func()) {
	hold := make(chan struct{})
	f.mu.Lock()
	f.nickHold = hold
	f.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			f.mu.Lock()
			if f.nickHold == hold {
				f.nickHold = nil
			}
			f.mu.Unlock()
			close(hold)
		})
	}
}

// HeldNickResets counts the requests to clear the nickname that waited
// for HoldNickResets' release.
func (f *Fake) HeldNickResets() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.nickHeld
}

// holdNickReset makes a request to clear the nickname wait while
// HoldNickResets holds them.
func (f *Fake) holdNickReset(r *http.Request) {
	if r.Method != http.MethodPatch || !strings.HasSuffix(r.URL.Path, "/members/@me") {
		return
	}
	body, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(body))
	var b struct {
		Nick *string `json:"nick"`
	}
	if json.Unmarshal(body, &b) != nil || b.Nick != nil && *b.Nick != "" {
		return
	}
	f.mu.Lock()
	hold := f.nickHold
	if hold != nil {
		f.nickHeld++
	}
	f.mu.Unlock()
	if hold != nil {
		select {
		case <-hold:
		case <-r.Context().Done():
		}
	}
}

func (f *Fake) serveREST(w http.ResponseWriter, r *http.Request) {
	f.holdNickReset(r)
	f.mu.Lock()
	refused := f.refused
	f.mu.Unlock()
	if refused || r.Header.Get("Authorization") != "Bot "+Token {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"code": 0, "message": "401: Unauthorized"})
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/api/v10")
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if f.serveChat(w, r, parts) {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case path == "/users/@me":
		writeJSON(w, 200, map[string]any{"id": BotUserID, "username": "NeoPBX test bot", "bot": true})
	case path == "/oauth2/applications/@me":
		writeJSON(w, 200, map[string]any{"id": AppID, "name": "NeoPBX test"})
	case path == "/gateway/bot":
		writeJSON(w, 200, map[string]any{"url": f.Gateway()})
	case path == "/users/@me/guilds":
		out := []map[string]any{}
		for _, g := range f.guilds {
			out = append(out, map[string]any{"id": g.ID, "name": g.Name})
		}
		writeJSON(w, 200, out)
	case len(parts) == 2 && parts[0] == "guilds":
		g := f.guilds[parts[1]]
		if g == nil {
			writeJSON(w, 404, map[string]any{"code": 10004, "message": "Unknown Guild"})
			return
		}
		writeJSON(w, 200, f.guildJSON(g))
	case len(parts) == 3 && parts[0] == "guilds" && parts[2] == "channels":
		g := f.guilds[parts[1]]
		if g == nil {
			writeJSON(w, 404, map[string]any{"code": 10004, "message": "Unknown Guild"})
			return
		}
		writeJSON(w, 200, f.channelsJSON(g))
	case len(parts) == 4 && parts[0] == "guilds" && parts[2] == "members" && r.Method == http.MethodGet:
		g := f.guilds[parts[1]]
		if g == nil || (parts[3] != BotUserID && parts[3] != "@me") {
			writeJSON(w, 404, map[string]any{"code": 10007, "message": "Unknown Member"})
			return
		}
		writeJSON(w, 200, map[string]any{"user": map[string]any{"id": BotUserID}, "roles": []string{botRoleID}, "nick": nilIfEmpty(g.botNick)})
	case len(parts) == 4 && parts[0] == "guilds" && parts[2] == "members" && parts[3] == "@me" && r.Method == http.MethodPatch:
		g := f.guilds[parts[1]]
		if g == nil {
			writeJSON(w, 404, map[string]any{"code": 10004, "message": "Unknown Guild"})
			return
		}
		if g.BotPerms&PermChangeNickname == 0 {
			writeJSON(w, 403, map[string]any{"code": 50013, "message": "Missing Permissions"})
			return
		}
		var body struct {
			Nick *string `json:"nick"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		nick := ""
		if body.Nick != nil {
			nick = *body.Nick
		}
		if len([]rune(nick)) > 32 {
			writeJSON(w, 400, map[string]any{"code": 50035, "message": "Invalid Form Body"})
			return
		}
		g.botNick = nick
		f.nicks = append(f.nicks, NickChange{Guild: g.ID, Nick: nick, At: time.Now()})
		writeJSON(w, 200, map[string]any{"nick": nilIfEmpty(nick)})
	default:
		writeJSON(w, 404, map[string]any{"code": 0, "message": "404: Not Found"})
	}
}

const botRoleID = "1400000000000000001"

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func (f *Fake) guildJSON(g *Guild) map[string]any {
	return map[string]any{"id": g.ID, "name": g.Name, "owner_id": "1500000000000000001",
		"roles": f.rolesJSON(g)}
}

func (f *Fake) channelsJSON(g *Guild) []map[string]any {
	out := []map[string]any{{"id": "1300000000000000099", "type": 0, "name": "general", "position": 0}}
	for i, ch := range g.Channels {
		out = append(out, f.channelJSON(g, i, ch))
	}
	return out
}

// channelObfuscated is Discord's flag for a channel hidden from the bot.
const channelObfuscated = 1 << 17

// channelJSON is a voice channel as the gateway sends it. One the bot
// may not view goes out the way Discord sends those since November 2026:
// the placeholder name, the obfuscated flag and a single overwrite that
// denies View Channel to everyone, with only id, type and position true.
func (f *Fake) channelJSON(g *Guild, i int, ch *Channel) map[string]any {
	if g.BotPerms&PermViewChannel == 0 || ch.DenyBot&PermViewChannel != 0 {
		return map[string]any{"id": ch.ID, "type": 2, "name": "___hidden___", "position": i + 1,
			"flags":                 channelObfuscated,
			"permission_overwrites": []map[string]any{{"id": g.ID, "type": 0, "allow": "0", "deny": strconv.Itoa(PermViewChannel)}}}
	}
	c := map[string]any{"id": ch.ID, "type": 2, "name": ch.Name, "position": i + 1, "user_limit": ch.UserLimit, "flags": 0}
	if ch.DenyBot != 0 {
		c["permission_overwrites"] = []map[string]any{{"id": BotUserID, "type": 1, "allow": "0", "deny": strconv.FormatUint(ch.DenyBot, 10)}}
	}
	return c
}

// gwConn is one gateway connection of the bot.
type gwConn struct {
	f       *Fake
	ws      *websocket.Conn
	mu      sync.Mutex
	seq     int64
	session string
}

func (g *gwConn) send(v map[string]any) {
	data, _ := json.Marshal(v)
	g.mu.Lock()
	defer g.mu.Unlock()
	ctx, cancel := ctxTimeout()
	defer cancel()
	_ = g.ws.Write(ctx, websocket.MessageText, data)
}

func (g *gwConn) dispatch(t string, d any) {
	g.mu.Lock()
	g.seq++
	s := g.seq
	g.mu.Unlock()
	g.send(map[string]any{"op": 0, "t": t, "s": s, "d": d})
}

func (f *Fake) serveGateway(w http.ResponseWriter, r *http.Request) {
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	ws.SetReadLimit(1 << 20)
	g := &gwConn{f: f, ws: ws}
	defer ws.CloseNow()
	g.send(map[string]any{"op": 10, "d": map[string]any{"heartbeat_interval": f.o.HeartbeatMillis}})
	ctx := r.Context()
	for {
		_, data, err := ws.Read(ctx)
		if err != nil {
			f.mu.Lock()
			delete(f.gateways, g)
			f.mu.Unlock()
			return
		}
		var p struct {
			Op int             `json:"op"`
			D  json.RawMessage `json:"d"`
		}
		if json.Unmarshal(data, &p) != nil {
			continue
		}
		switch p.Op {
		case 1:
			g.send(map[string]any{"op": 11})
		case 2:
			var id struct {
				Token   string `json:"token"`
				Intents int    `json:"intents"`
			}
			_ = json.Unmarshal(p.D, &id)
			f.mu.Lock()
			refused := f.refused
			f.mu.Unlock()
			if refused || id.Token != Token {
				ws.Close(4004, "Authentication failed.")
				return
			}
			f.identifies.Add(1)
			f.mu.Lock()
			f.sessionSeq++
			g.session = fmt.Sprintf("fake-session-%d", f.sessionSeq)
			f.gateways[g] = true
			guilds := []map[string]any{}
			var creates []map[string]any
			for _, gu := range f.guilds {
				guilds = append(guilds, map[string]any{"id": gu.ID, "unavailable": true})
				c := f.guildJSON(gu)
				c["channels"] = f.channelsJSON(gu)
				vs := []map[string]any{}
				for u, ch := range gu.voice {
					vs = append(vs, map[string]any{"user_id": u, "channel_id": ch})
				}
				c["voice_states"] = vs
				c["members"] = []map[string]any{{"user": map[string]any{"id": BotUserID, "bot": true}, "roles": []string{botRoleID}}}
				creates = append(creates, c)
			}
			f.mu.Unlock()
			g.dispatch("READY", map[string]any{"v": 10, "user": map[string]any{"id": BotUserID, "username": "NeoPBX test bot", "bot": true},
				"session_id": g.session, "resume_gateway_url": f.Gateway(), "guilds": guilds})
			for _, c := range creates {
				g.dispatch("GUILD_CREATE", c)
			}
		case 6:
			var res struct {
				Token     string `json:"token"`
				SessionID string `json:"session_id"`
				Seq       int64  `json:"seq"`
			}
			_ = json.Unmarshal(p.D, &res)
			f.mu.Lock()
			refused := f.refused
			f.mu.Unlock()
			if refused || res.Token != Token {
				ws.Close(4004, "Authentication failed.")
				return
			}
			f.resumes.Add(1)
			g.session = res.SessionID
			g.seq = res.Seq
			f.mu.Lock()
			f.gateways[g] = true
			f.mu.Unlock()
			g.dispatch("RESUMED", nil)
		case 4:
			var vs struct {
				GuildID   string  `json:"guild_id"`
				ChannelID *string `json:"channel_id"`
			}
			_ = json.Unmarshal(p.D, &vs)
			f.voiceState(g, vs.GuildID, vs.ChannelID)
		}
	}
}

// voiceState handles the bot's request to join or leave a channel. Like
// Discord, it ignores a join the bot has no permission for.
func (f *Fake) voiceState(g *gwConn, guild string, channel *string) {
	if channel == nil || *channel == "" {
		f.mu.Lock()
		idx := f.voiceOf[guild]
		delay := f.leaveDelay
		f.mu.Unlock()
		send := f.storeVoice(guild, BotUserID, "", g.session)
		f.voices[idx].botLeft(guild)
		f.inOrder(guild, delay, send)
		return
	}
	f.mu.Lock()
	perms := f.botPerms(guild, *channel)
	idx := f.voiceOf[guild]
	f.mu.Unlock()
	if perms&(PermViewChannel|PermConnect) != PermViewChannel|PermConnect {
		return
	}
	v := f.voices[idx]
	f.joins.Add(1)
	v.expect(guild, *channel)
	send := f.storeVoice(guild, BotUserID, *channel, g.session)
	token := v.issueToken(guild)
	f.inOrder(guild, 0, func() {
		send()
		g.dispatch("VOICE_SERVER_UPDATE", map[string]any{"guild_id": guild, "token": token, "endpoint": v.endpoint()})
	})
}

// inOrder sends a guild's voice events after the ones still held, d
// later; like Discord, the answers to the bot's voice requests keep their
// order.
func (f *Fake) inOrder(guild string, d time.Duration, send func()) {
	f.mu.Lock()
	prev := f.voiceQ[guild]
	if prev == nil && d <= 0 {
		f.mu.Unlock()
		send()
		return
	}
	mine := make(chan struct{})
	f.voiceQ[guild] = mine
	f.mu.Unlock()
	go func() {
		if prev != nil {
			<-prev
		}
		if d > 0 {
			time.Sleep(d)
		}
		send()
		f.mu.Lock()
		if f.voiceQ[guild] == mine {
			delete(f.voiceQ, guild)
		}
		f.mu.Unlock()
		close(mine)
	}()
}

// DelayLeaveConfirmations makes Discord confirm the bot's leaves (the
// VOICE_STATE_UPDATE without a channel) d late; the bot is out of the
// channel at once, and later answers to its voice requests wait behind
// the confirmation.
func (f *Fake) DelayLeaveConfirmations(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.leaveDelay = d
}

// IgnoreFromBot makes the voice gateway ignore the next n messages with
// opcode op from the bot (23 ready for transition, 26 key package, 28
// commit and welcome, 31 invalid commit or welcome).
func (f *Fake) IgnoreFromBot(op, n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.ignore == nil {
		f.ignore = map[int]int{}
	}
	f.ignore[op] += n
}

func (f *Fake) ignored(op int) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.ignore[op] > 0 {
		f.ignore[op]--
		return true
	}
	return false
}
