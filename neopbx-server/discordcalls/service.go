package discordcalls

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/i18n"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/discord"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/refresh"
	"github.com/neodeskapp/neopbx/neopbx-server/phonebook"
	"github.com/neodeskapp/neopbx/neopbx-server/pinhash"
)

// UsePermission is what a person of the phone system needs to dial a
// channel, in the department of their extension.
const UsePermission = "discord.use"

// The PIN lockout: this many wrong PINs from one number within the window
// end that number's calls at once until the window has passed; this many
// from all numbers together hold the channel's PIN prompt for everyone.
const (
	pinFailures        = 5
	channelPINFailures = 20
	pinWindow          = 15 * time.Minute
)

// TokenPurpose is the key the bots' tokens are sealed with
// (auth.NewSealerFor).
const TokenPurpose = "discord bot token"

// Options configure the service.
type Options struct {
	DB     *store.DB
	Secret string
	// Manager runs the bots; nil turns the service into a store only.
	Manager *discord.Manager
	// API is Discord's REST address for checking tokens; "" is Discord.
	API string
	// Version is NeoPBX's version for the User-Agent.
	Version string
	// I18n and Language give the texts of the bot's nickname in the
	// server's language.
	I18n     *i18n.Bundle
	Language func() string
	// Sound reads the recording of an announcement, 16 kHz mono
	// (discord.SampleRate).
	Sound func(key string) ([]int16, error)
	// MediaHost is the address the bridge listens on for Asterisk's
	// audio; "" is 127.0.0.1.
	MediaHost string
	Log       *slog.Logger
	Now       func() time.Time
	HTTP      *http.Client
}

// Service keeps the channels for the engine, decides who gets in, and
// connects the bots.
type Service struct {
	o      Options
	sealer *auth.Sealer
	pins   *pinhash.Hasher

	// cache is the channels, read again in the background after each change
	// (KeepCurrent), so the engine never waits for the database.
	cache *refresh.Cache[map[string]Channel]

	// reloading lets the last Reload read the bots last.
	reloading sync.Mutex

	mu       sync.Mutex
	failures map[string][]time.Time

	msgs messages
}

// New makes the service. It runs no bot until Start.
func New(o Options) (*Service, error) {
	if o.Secret == "" {
		return nil, ErrSecretMissing
	}
	sealer, err := auth.NewSealerFor(o.Secret, TokenPurpose)
	if err != nil {
		return nil, err
	}
	pins, err := pinhash.New(o.Secret)
	if err != nil {
		return nil, err
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Language == nil {
		o.Language = func() string { return "en" }
	}
	s := &Service{o: o, sealer: sealer, pins: pins, failures: map[string][]time.Time{}}
	s.cache = refresh.New("discord", s.readChannels)
	return s, nil
}

// DB is the store the service reads.
func (s *Service) DB() *store.DB { return s.o.DB }

// Manager is the bots' manager, nil when the service runs none.
func (s *Service) Manager() *discord.Manager { return s.o.Manager }

// Start runs the saved bots. Without a saved token nothing runs, no port
// opens and nothing is sent to Discord.
func (s *Service) Start(ctx context.Context) error {
	if err := s.Reload(ctx); err != nil || s.o.Manager == nil {
		return err
	}
	go s.closeOld(ctx)
	return nil
}

// Reload runs exactly the saved bots, with their current tokens.
func (s *Service) Reload(ctx context.Context) error {
	if s.o.Manager == nil {
		return nil
	}
	s.reloading.Lock()
	defer s.reloading.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	bots, err := ListBots(ctx, s.o.DB)
	if err != nil {
		return err
	}
	cfgs := make([]discord.BotConfig, 0, len(bots))
	for _, b := range bots {
		tok, err := s.sealer.Open(b.token)
		if err != nil {
			s.o.Log.Warn("a Discord bot's token cannot be read; connect the bot again", "bot", b.ID)
			continue
		}
		id, _ := parseID(b.ID)
		cfgs = append(cfgs, discord.BotConfig{ID: id, Token: tok})
	}
	s.o.Manager.SetBots(cfgs)
	return nil
}

// Invalidate says the channels changed: KeepCurrent reads them again in the
// background, or without it the next question does.
func (s *Service) Invalidate() { s.cache.Invalidate() }

// KeepCurrent keeps the engine's reading current until ctx ends; the server
// runs it as a job.
func (s *Service) KeepCurrent(ctx context.Context) { s.cache.Run(ctx) }

// Behind is since when the engine's reading lacks a change, and why.
func (s *Service) Behind() (since time.Time, err error) { return s.cache.Behind() }

// CheckedToken is a token Discord accepted, with what it said about the
// bot.
type CheckedToken struct {
	Sealed        string
	UserID        string
	Username      string
	ApplicationID string
}

// CheckToken refuses what is not a bot token, asks Discord whether it
// accepts it and seals it. A person's account token is refused: Discord's
// terms allow automation only with bot tokens.
func (s *Service) CheckToken(ctx context.Context, raw string) (CheckedToken, error) {
	tok, err := discord.CheckToken(raw)
	switch {
	case errors.Is(err, discord.ErrUserToken):
		return CheckedToken{}, ErrUserToken
	case err != nil:
		return CheckedToken{}, ErrTokenInvalid
	}
	rest := discord.NewREST(s.o.API, tok, s.o.Version, s.o.HTTP)
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	me, err := rest.Me(ctx)
	switch {
	case errors.Is(err, discord.ErrTokenRefused):
		return CheckedToken{}, ErrTokenRefused
	case err != nil:
		return CheckedToken{}, ErrUnreachable
	case !me.Bot:
		return CheckedToken{}, ErrUserToken
	}
	app, err := rest.Application(ctx)
	if err != nil {
		return CheckedToken{}, ErrUnreachable
	}
	sealed, err := s.sealer.Seal(tok)
	if err != nil {
		return CheckedToken{}, err
	}
	return CheckedToken{Sealed: sealed, UserID: me.ID, Username: me.Username, ApplicationID: app.ID}, nil
}

// HashPIN hashes a channel's PIN; "" stays "".
func (s *Service) HashPIN(channelID int64, pin *string) *string {
	if pin == nil || *pin == "" {
		return pin
	}
	h := s.pins.Hash(pinScope(channelID), *pin)
	return &h
}

func pinScope(channelID int64) string { return "discord-channel:" + idText(channelID) }

// loadChannels is the channels for the engine, from memory.
func (s *Service) loadChannels(ctx context.Context) (map[string]Channel, error) {
	return s.cache.Get(ctx)
}

func (s *Service) readChannels(ctx context.Context) (map[string]Channel, error) {
	list, _, err := List(ctx, s.o.DB, access.Scope{All: true}, 1_000_000, 0)
	if err != nil {
		return nil, err
	}
	m := make(map[string]Channel, len(list))
	for _, c := range list {
		m[c.ID] = c
	}
	return m, nil
}

func (s *Service) channel(ctx context.Context, id string) (Channel, error) {
	m, err := s.loadChannels(ctx)
	if err != nil {
		return Channel{}, err
	}
	ch, ok := m[id]
	if !ok {
		return Channel{}, errChannelNotLoaded
	}
	return ch, nil
}

func (s *Service) engineChannel(c Channel) engine.DiscordChannel {
	fallback := fallbackOf(c)
	ch := engine.DiscordChannel{ID: c.ID, Number: c.Number, Name: c.Name, DepartmentID: c.DepartmentID, AskPIN: c.HasPIN,
		MaxDuration: time.Duration(c.MaxMinutes) * time.Minute, Alone: time.Duration(c.AloneSeconds) * time.Second,
		Fallback: engine.Ref{Kind: engine.DestinationKind(fallback.Kind), ID: fallback.ID},
		Hears:    Hears(c.Welcome, c.Waiting, c.MusicClass, c.MuteHint),
		Message:  c.Message, Answerable: s.Unanswerable(c) == ""}
	ch.Sounds.Set(c.SoundJoin, c.SoundLeave, c.SoundRing)
	return ch
}

// DiscordChannel implements engine.DiscordSource.
func (s *Service) DiscordChannel(ctx context.Context, id string) (engine.DiscordChannel, bool, error) {
	ch, err := s.channel(ctx, id)
	if errors.Is(err, errChannelNotLoaded) {
		return engine.DiscordChannel{}, false, nil
	}
	if err != nil {
		return engine.DiscordChannel{}, false, err
	}
	return s.engineChannel(ch), true, nil
}

// Admit implements engine.DiscordSource. Inside, a person gets in with
// the permission discord.use in the department of their extension when
// the channel lets that department in; an extension of nobody never does.
// From outside, a withheld number never gets in; a number on the
// channel's list does, and so does the mobile number of a person who
// could get in from inside, when the channel lets people's own numbers
// in. A caller's number can be forged: the PIN is what holds. The name is the
// person's, or the one the company phonebook has for the number; what the
// line sent as a name is nobody the phone system knows.
func (s *Service) Admit(ctx context.Context, ech engine.DiscordChannel, c engine.DiscordCaller) (bool, string, error) {
	ch, err := s.channel(ctx, ech.ID)
	if err != nil {
		return false, "", err
	}
	db := s.o.DB
	multi, err := access.MultiCompany(ctx, db)
	if err != nil {
		return false, "", err
	}
	if c.Internal {
		id, ok := parseID(c.ExtensionID)
		if !ok {
			return false, "", nil
		}
		ext, err := calling.GetExtension(ctx, db, id)
		if errors.Is(err, calling.ErrExtensionNotFound) {
			return false, "", nil
		}
		if err != nil {
			return false, "", err
		}
		ok, err = s.personMay(ctx, ch, ext.AccountID, ext.DepartmentID, multi)
		if err != nil || !ok {
			return false, "", err
		}
		return true, ext.Name, nil
	}
	if c.Anonymous {
		return false, "", nil
	}
	if c.Number == "" {
		// The line sent a number that is somebody else's here (#3580): it is
		// not hidden, and it is none of the numbers the channel knows
		return ch.OutsideAnyone, "", nil
	}
	ok, name := ch.OutsideAnyone || slices.Contains(ch.Callers, c.Number), ""
	if !ok && ch.OutsidePeople {
		if ok, name, err = s.mobileOf(ctx, ch, c.Number, multi); err != nil {
			return false, "", err
		}
	}
	if !ok || name != "" || !ch.ShowCallerName {
		return ok, name, nil
	}
	dept, _ := parseID(ch.DepartmentID)
	m, found, err := phonebook.CompanyLookup(ctx, db, dept, c.Number)
	if err != nil {
		// The call goes on without a name
		s.o.Log.Warn("the phonebook could not be asked who calls a Discord channel", "channel", ch.Number, "err", err)
		return true, "", nil
	}
	if found {
		name = m.Entry.Name()
	}
	return true, name, nil
}

// personMay reports whether the account of an extension in dept may use
// the channel.
func (s *Service) personMay(ctx context.Context, ch Channel, account *int64, dept int64, multi bool) (bool, error) {
	if account == nil || !ch.insideAllowed(dept, multi) {
		return false, nil
	}
	g, err := access.Load(ctx, s.o.DB, *account)
	if err != nil {
		return false, err
	}
	return g.HasIn(UsePermission, dept), nil
}

// Callable lists the channels a person whose extension is in dept may
// dial, by the inside rules Admit applies to such a call (the channel's
// department, its list of departments or everyone, and in multi-company
// mode its own company only), sorted by number. Whether the person has
// UsePermission in dept is the caller's to check.
func (s *Service) Callable(ctx context.Context, dept int64) ([]Channel, error) {
	multi, err := access.MultiCompany(ctx, s.o.DB)
	if err != nil {
		return nil, err
	}
	m, err := s.loadChannels(ctx)
	if err != nil {
		return nil, err
	}
	out := []Channel{}
	for _, ch := range m {
		if ch.insideAllowed(dept, multi) {
			out = append(out, ch)
		}
	}
	slices.SortFunc(out, func(a, b Channel) int {
		if d := len(a.Number) - len(b.Number); d != 0 {
			return d
		}
		return strings.Compare(a.Number, b.Number)
	})
	return out, nil
}

// mobileOf finds a person whose own mobile number (the one their
// forwarding uses) is number and who may use the channel. A person whose
// extension is off can't call from inside either.
func (s *Service) mobileOf(ctx context.Context, ch Channel, number string, multi bool) (bool, string, error) {
	db := s.o.DB
	plan, err := calling.Plan(ctx, db)
	if err != nil {
		return false, "", err
	}
	type person struct {
		account *int64
		dept    int64
		name    string
	}
	var found []person
	rows, err := db.Query(ctx, `SELECT s.mobile_number, e.department_id, e.account_id, e.name FROM extension_status s
		JOIN extensions e ON e.id = s.extension_id WHERE s.mobile_number <> '' AND e.enabled = 1`)
	if err != nil {
		return false, "", err
	}
	for rows.Next() {
		var mobile, name string
		var dept int64
		var account *int64
		if err := rows.Scan(&mobile, &dept, &account, &name); err != nil {
			rows.Close()
			return false, "", err
		}
		if e, err := plan.Dialled(mobile, ""); err == nil && e == number {
			found = append(found, person{account, dept, name})
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return false, "", err
	}
	for _, p := range found {
		ok, err := s.personMay(ctx, ch, p.account, p.dept, multi)
		if err != nil {
			return false, "", err
		}
		if ok {
			return true, p.name, nil
		}
	}
	return false, "", nil
}

func (s *Service) recent(key string, now time.Time) int {
	var keep []time.Time
	for _, t := range s.failures[key] {
		if now.Sub(t) < pinWindow {
			keep = append(keep, t)
		}
	}
	if len(keep) == 0 {
		delete(s.failures, key)
	} else {
		s.failures[key] = keep
	}
	return len(keep)
}

func callerKey(ch engine.DiscordChannel, c engine.DiscordCaller) string {
	who := cmp.Or(c.Number, c.Name)
	if c.Internal {
		who = "ext:" + c.ExtensionID
	}
	return ch.ID + "|" + who
}

// PINLocked implements engine.DiscordSource.
func (s *Service) PINLocked(ch engine.DiscordChannel, c engine.DiscordCaller) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.o.Now()
	return s.recent(ch.ID, now) >= channelPINFailures || s.recent(callerKey(ch, c), now) >= pinFailures
}

// CheckPIN implements engine.DiscordSource.
func (s *Service) CheckPIN(ctx context.Context, ech engine.DiscordChannel, c engine.DiscordCaller, pin string) (bool, bool, error) {
	if s.PINLocked(ech, c) {
		return false, true, nil
	}
	ch, err := s.channel(ctx, ech.ID)
	if err != nil {
		return false, false, err
	}
	id, _ := parseID(ch.ID)
	if ch.pin != "" && s.pins.Match(pinScope(id), pin, ch.pin) {
		return true, false, nil
	}
	s.mu.Lock()
	now := s.o.Now()
	for key := range s.failures {
		s.recent(key, now)
	}
	s.failures[callerKey(ech, c)] = append(s.failures[callerKey(ech, c)], now)
	s.failures[ech.ID] = append(s.failures[ech.ID], now)
	locked := s.recent(ech.ID, now) >= channelPINFailures || s.recent(callerKey(ech, c), now) >= pinFailures
	s.mu.Unlock()
	if locked {
		s.o.Log.Warn("too many wrong PINs for a Discord channel", "channel", ch.Number)
	}
	return false, locked, nil
}

// Open implements engine.DiscordPeer.
func (s *Service) Open(ctx context.Context, ech engine.DiscordChannel) (engine.DiscordLink, error) {
	if s.o.Manager == nil {
		return nil, discord.ErrBotOff
	}
	ch, err := s.channel(ctx, ech.ID)
	if err != nil {
		return nil, err
	}
	bot, _ := parseID(ch.BotID)
	l, err := s.o.Manager.Open(ctx, discord.LinkRequest{BotID: bot, GuildID: ch.GuildID, ChannelID: ch.ChannelID,
		Nick: s.Nick(ch, nil), AsteriskHost: s.o.MediaHost, GivesWay: ech.OnlySound})
	if err != nil {
		return nil, err
	}
	return &link{l: l, s: s, ch: ch}, nil
}

// RefusalPrompt implements engine.DiscordPeer.
func (s *Service) RefusalPrompt(err error) string {
	switch {
	case errors.Is(err, discord.ErrChannelBusy):
		return "discord.busy"
	case errors.Is(err, discord.ErrChannelFull):
		return "discord.full"
	}
	return "discord.unavailable"
}

// Nick is the bot's nickname while callers are in a channel: it always
// says that a phone is connected, and with the channel's setting the
// name of a caller the phone system knows, never a number.
func (s *Service) Nick(ch Channel, names []string) string {
	lang := s.o.Language()
	text := func(key string, vars i18n.Vars) string {
		if s.o.I18n == nil {
			return ""
		}
		return s.o.I18n.T(lang, key, vars)
	}
	var nick string
	switch {
	case len(names) > 1:
		if s.o.I18n != nil {
			nick = s.o.I18n.Plural(lang, "discord.nick_phones", int64(len(names)), nil)
		}
	case len(names) == 1 && ch.ShowCallerName && strings.TrimSpace(names[0]) != "":
		nick = text("discord.nick_person", i18n.Vars{"name": strings.TrimSpace(names[0])})
	default:
		nick = text("discord.nick_phone", nil)
	}
	if nick == "" {
		nick = "Phone connected"
	}
	if r := []rune(nick); len(r) > 32 {
		nick = string(r[:31]) + "…"
	}
	return nick
}

// link is the bot in a channel as the engine sees it.
type link struct {
	l  *discord.Link
	s  *Service
	ch Channel
	// loading are own sounds being read.
	loading sync.WaitGroup
}

func (l *link) Address() string       { return l.l.Address() }
func (l *link) Session() string       { return l.l.Session() }
func (l *link) Done() <-chan struct{} { return l.l.Done() }
func (l *link) Humans() int           { return l.l.Humans() }
func (l *link) Close()                { l.l.Close() }
func (l *link) Callers(names []string) {
	l.l.SetNick(l.s.Nick(l.ch, names))
}

func (l *link) Rejoining() <-chan bool { return l.l.Rejoining() }

// Play plays a sound to the people in the channel: a standard one, or an
// announcement's recording, read outside the engine's loop.
func (l *link) Play(sound string) {
	if pcm := discord.StandardSound(sound); pcm != nil {
		l.l.Play(pcm)
		return
	}
	if l.s.o.Sound == nil {
		return
	}
	l.loading.Add(1)
	go func() {
		defer l.loading.Done()
		pcm, err := l.s.o.Sound(sound)
		if err != nil {
			l.s.o.Log.Warn("a sound in a Discord channel did not play", "channel", l.ch.Number, "sound", sound, "err", err)
			return
		}
		l.l.Play(pcm)
	}()
}

// Played waits until the sounds are over, as long as the longest one takes.
func (l *link) Played() {
	ctx, cancel := context.WithTimeout(context.Background(), discord.MaxSound+time.Second)
	defer cancel()
	loaded := make(chan struct{})
	go func() {
		l.loading.Wait()
		close(loaded)
	}()
	select {
	case <-loaded:
		l.l.Played(ctx)
	case <-ctx.Done():
	}
}

func (l *link) GiveWay(on bool) { l.l.GiveWay(on) }

func (l *link) PeopleChanged() <-chan struct{} { return l.l.PeopleChanged() }

func (l *link) EndPrompt() string {
	switch l.l.Reason() {
	case discord.ReasonLost:
		return "discord.lost"
	case discord.ReasonGaveWay:
		return "discord.busy"
	}
	return "discord.removed"
}

// Directory wraps the engine's directory: a channel's number resolves to
// the channel.
func (s *Service) Directory(inner engine.Directory) engine.Directory {
	return directory{Directory: inner, s: s}
}

type directory struct {
	engine.Directory
	s *Service
}

func (d directory) ResolveNumber(ctx context.Context, number string) (engine.Destination, error) {
	if m, err := d.s.loadChannels(ctx); err == nil {
		for _, c := range m {
			if c.Number == number {
				return engine.Destination{Kind: engine.DestinationDiscordChannel, ID: c.ID, Number: number}, nil
			}
		}
	}
	return d.Directory.ResolveNumber(ctx, number)
}

// Engine is the engine's Discord channels: the service as source and
// peer, the prompts, and an audit entry for each call into a channel.
func (s *Service) Engine(speak engine.Speaker) *engine.Discord {
	return &engine.Discord{Source: s, Peer: s, Speak: speak, OnCall: s.onCall, OnJoin: func(ch engine.DiscordChannel, callID string, from engine.Party) {
		dept, _ := parseID(ch.DepartmentID)
		who := from.Extension
		if who == "" {
			who = from.Number
		}
		go s.audit("discord_channel.called", ch.ID, dept, who, map[string]any{"call_id": callID, "name": ch.Name, "number": ch.Number, "from": who})
	}}
}

// TestResult says how a test of a channel went.
type TestResult struct {
	OK bool `json:"ok"`
	// Reason is why it failed: token_refused, bot_off, not_in_server,
	// no_channel, missing_permissions, channel_busy, channel_full,
	// join_timeout or voice_unreachable. A test that went well with
	// send_messages in Missing says that calls come without a message.
	Reason  string   `json:"reason"`
	Missing []string `json:"missing"`
}

// Test joins a channel for a few seconds and says what failed.
func (s *Service) Test(ctx context.Context, botID int64, guild, channel string) TestResult {
	if s.o.Manager == nil {
		return TestResult{Reason: "bot_off", Missing: []string{}}
	}
	err := s.o.Manager.Test(ctx, botID, guild, channel, 3*time.Second)
	if err != nil {
		s.o.Log.Info("a test of a Discord channel failed", "bot", botID, "err", err)
	}
	r := testResult(err)
	if b := s.o.Manager.Bot(botID); err == nil && b != nil {
		if missing, err := b.MissingToWrite(ctx, guild, channel); err == nil && len(missing) > 0 {
			r.Missing = missing
		}
	}
	return r
}

func testResult(err error) TestResult {
	r := TestResult{OK: err == nil, Missing: []string{}}
	var pe *discord.PermissionError
	switch {
	case err == nil:
	case errors.Is(err, discord.ErrTokenRefused):
		r.Reason = "token_refused"
	case errors.Is(err, discord.ErrBotOff):
		r.Reason = "bot_off"
	case errors.Is(err, discord.ErrNotInServer):
		r.Reason = "not_in_server"
	case errors.Is(err, discord.ErrNoChannel):
		r.Reason = "no_channel"
	case errors.As(err, &pe):
		r.Reason, r.Missing = "missing_permissions", pe.Missing
	case errors.Is(err, discord.ErrChannelBusy):
		r.Reason = "channel_busy"
	case errors.Is(err, discord.ErrChannelFull):
		r.Reason = "channel_full"
	case errors.Is(err, discord.ErrJoinTimeout):
		r.Reason = "join_timeout"
	default:
		r.Reason = "voice_unreachable"
	}
	return r
}

// Status is a bot's connection and servers.
func (s *Service) Status(id string) discord.BotStatus {
	if s.o.Manager == nil {
		return discord.BotStatus{State: discord.StateOffline, Guilds: []discord.GuildInfo{}}
	}
	n, _ := strconv.ParseInt(id, 10, 64)
	return s.o.Manager.Status(n)
}

// VoiceChannels lists a server's voice channels as the bot sees them.
func (s *Service) VoiceChannels(botID string, guild string) ([]discord.Channel, error) {
	if s.o.Manager == nil {
		return nil, ErrBotOff
	}
	n, _ := strconv.ParseInt(botID, 10, 64)
	b := s.o.Manager.Bot(n)
	if b == nil {
		return nil, ErrBotOff
	}
	list, err := b.VoiceChannels(guild)
	if errors.Is(err, discord.ErrNotInServer) {
		return nil, ErrChannelInvalid
	}
	return list, err
}

// Roles lists a server's roles for the message and its buttons.
func (s *Service) Roles(botID, guild string) ([]discord.RoleInfo, error) {
	if s.o.Manager == nil {
		return nil, ErrBotOff
	}
	n, _ := strconv.ParseInt(botID, 10, 64)
	b := s.o.Manager.Bot(n)
	if b == nil {
		return nil, ErrBotOff
	}
	list, err := b.Roles(guild)
	if errors.Is(err, discord.ErrNotInServer) {
		return nil, ErrChannelInvalid
	}
	return list, err
}

// Unanswerable says why nobody can answer a call that rings in a channel:
// AnswersNobody, AnswersNoMessage, or "" when somebody can or it is not known.
// It asks Discord nothing: the bot keeps what Discord tells it.
func (s *Service) Unanswerable(x Channel) string {
	if x.ControlRole == "" {
		return AnswersNobody
	}
	if s.o.Manager == nil {
		return ""
	}
	n, _ := strconv.ParseInt(x.BotID, 10, 64)
	b := s.o.Manager.Bot(n)
	if b == nil {
		return ""
	}
	if list, err := b.Roles(x.GuildID); err == nil && x.ControlRole != x.GuildID &&
		!slices.ContainsFunc(list, func(r discord.RoleInfo) bool { return r.ID == x.ControlRole }) {
		return AnswersNobody
	}
	if b.CannotWrite(x.GuildID, x.ChannelID) {
		return AnswersNoMessage
	}
	return ""
}

// What Unanswerable says.
const (
	AnswersNobody    = "nobody"
	AnswersNoMessage = "no_message"
)

// CheckRoles refuses roles the channel's server does not have.
func (s *Service) CheckRoles(x Channel) error {
	if x.PingRole == "" && (x.ControlRole == "" || x.ControlRole == x.GuildID) {
		return nil
	}
	list, err := s.Roles(x.BotID, x.GuildID)
	if err != nil {
		return err
	}
	has := func(id string) bool {
		return id == "" || slices.ContainsFunc(list, func(r discord.RoleInfo) bool { return r.ID == id })
	}
	if !has(x.PingRole) || x.ControlRole != x.GuildID && !has(x.ControlRole) {
		return ErrRole
	}
	return nil
}

// Describe names a channel's server and channel as the bot sees them now,
// for a channel being saved; it refuses a channel the bot does not see.
func (s *Service) Describe(x *Channel) error {
	list, err := s.VoiceChannels(x.BotID, x.GuildID)
	if err != nil {
		return err
	}
	for _, c := range list {
		if c.ID == x.ChannelID {
			if c.Hidden() {
				return ErrChannelInvalid
			}
			x.ChannelName = c.Name
			if st := s.Status(x.BotID); st.State != "" {
				for _, g := range st.Guilds {
					if g.ID == x.GuildID {
						x.GuildName = g.Name
					}
				}
			}
			return nil
		}
	}
	return ErrChannelInvalid
}

// String is for logs.
func (c Channel) String() string { return fmt.Sprintf("discord channel %s (%s)", c.ID, c.Number) }
