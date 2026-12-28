package discord

import (
	"context"
	crand "crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/darui3018823/opus"
)

// Reason says why a link ended.
type Reason string

// The reasons.
const (
	// ReasonClosed: the phone system closed it (the last caller left).
	ReasonClosed Reason = "closed"
	// ReasonBotRemoved: someone took the bot out of the channel or the
	// server, deleted the channel, or the admin removed the bot.
	ReasonBotRemoved Reason = "bot_removed"
	// ReasonGaveWay: it was there for a sound only, and a call needed the
	// bot in another channel of the server.
	ReasonGaveWay Reason = "gave_way"
	// ReasonLost: the connection to Discord's voice server broke and
	// joining again failed.
	ReasonLost Reason = "lost"
)

// LinkRequest names the channel to join.
type LinkRequest struct {
	BotID     int64
	GuildID   string
	ChannelID string
	// Nick is the bot's nickname in the server while it is in the
	// channel: it says that a phone is connected.
	Nick string
	// AsteriskHost is the address the bridge listens on for Asterisk's
	// audio; "" is 127.0.0.1.
	AsteriskHost string
	// GivesWay is GiveWay from the start.
	GivesWay bool
}

// Link is the bot in one voice channel, bridged to a mixing bridge in
// Asterisk through one external media channel: Asterisk sends the mix of
// the callers there and plays what the bridge sends back to all of them.
// The channel speaks AudioSocket over TCP (Asterisk connects to the
// link's listener and names the link's UUID first) with 16 kHz 16-bit
// linear audio (slin16), 20 ms per message. AudioSocket instead of RTP:
// Asterisk drops slin16 that comes back over RTP, as slin16 has no fixed
// payload type there (ASTERISK-28751).
type Link struct {
	m       *Manager
	bot     *Bot
	guild   string
	channel string

	vc   atomic.Pointer[voiceConn]
	swap chan struct{}

	media net.Listener
	// session is the AudioSocket UUID Asterisk must name.
	session string
	// conn is Asterisk's AudioSocket connection, nil before it connects.
	connMu sync.Mutex
	conn   net.Conn

	nickMu  sync.Mutex
	nick    string
	nickSet chan struct{}

	stats struct {
		toPhone, toDiscord, fromPhone, fromDiscord atomic.Int64
		// phoneDropped counts the callers' frames dropped because the
		// uplink fell behind.
		phoneDropped atomic.Int64
	}
	// uplinkWork, when set, makes the uplink take that much longer per
	// frame (tests stand in a busy server with it).
	uplinkWork atomic.Int64

	once   sync.Once
	reason Reason
	err    error
	done   chan struct{}
	ctx    context.Context
	cancel context.CancelFunc
	moving atomic.Bool
	// dave is what the end-to-end encryption did, logged when the link
	// ends; rejoined is when the link last left and joined again to
	// bring it back into step.
	dave     *daveReport
	rejoined time.Time
	// rejoining says true when the link starts leaving and joining the
	// channel again, false when it is back (Rejoining).
	rejoining chan bool
	// people is PeopleChanged.
	people chan struct{}
	// joined is set once the link is in the channel, givesWay by GiveWay.
	joined, givesWay atomic.Bool
	// sound are the sounds for the channel; upMu keeps the frames that go up
	// one after the other, with the encoder and the gate.
	sound  sounds
	upMu   sync.Mutex
	enc    *opus.Encoder
	gate   gate
	stereo []int16
}

// Open joins a voice channel for callers. It tries the channel's own bot
// first and then any other bot of the phone system in the same server
// that is not in another of its channels.
func (m *Manager) Open(ctx context.Context, req LinkRequest) (*Link, error) {
	ctx, cancel := context.WithTimeout(ctx, m.o.JoinTimeout)
	defer cancel()
	m.mu.Lock()
	if m.links[req.ChannelID] != nil {
		m.mu.Unlock()
		return nil, ErrChannelBusy
	}
	m.mu.Unlock()
	bots := m.candidates(req.BotID, req.GuildID)
	if len(bots) == 0 {
		return nil, ErrBotOff
	}
	var firstErr error
	for _, b := range bots {
		l, err := m.openWith(ctx, b, req)
		if err == nil {
			return l, nil
		}
		if firstErr == nil || (errors.Is(firstErr, ErrChannelBusy) && !errors.Is(err, ErrChannelBusy)) {
			firstErr = err
		}
		if ctx.Err() != nil {
			break
		}
	}
	return nil, firstErr
}

func (m *Manager) openWith(ctx context.Context, b *Bot, req LinkRequest) (*Link, error) {
	if err := b.waitReady(ctx); err != nil {
		return nil, err
	}
	if err := b.waitLeft(ctx, req.GuildID); err != nil {
		return nil, err
	}
	if err := b.waitGivesWay(ctx, req.GuildID); err != nil {
		return nil, err
	}
	if err := b.check(ctx, req.GuildID, req.ChannelID); err != nil {
		return nil, err
	}
	host := req.AsteriskHost
	if host == "" {
		host = "127.0.0.1"
	}
	media, err := net.Listen("tcp", net.JoinHostPort(host, "0"))
	if err != nil {
		return nil, err
	}
	lctx, lcancel := context.WithCancel(context.Background())
	l := &Link{m: m, bot: b, guild: req.GuildID, channel: req.ChannelID, swap: make(chan struct{}, 1), media: media, session: newUUID(),
		nick: req.Nick, nickSet: make(chan struct{}, 1), done: make(chan struct{}), ctx: lctx, cancel: lcancel, dave: newDaveReport(),
		rejoining: make(chan bool, 8), people: make(chan struct{}, 1)}
	l.givesWay.Store(req.GivesWay)
	// Claim the server's voice slot of this bot before joining, so a
	// second channel of the same server waits for it.
	b.mu.Lock()
	if b.links[req.GuildID] != nil {
		b.mu.Unlock()
		media.Close()
		lcancel()
		return nil, ErrChannelBusy
	}
	b.links[req.GuildID] = l
	b.mu.Unlock()
	m.mu.Lock()
	if m.links[req.ChannelID] != nil {
		m.mu.Unlock()
		l.unregister()
		media.Close()
		lcancel()
		return nil, ErrChannelBusy
	}
	m.links[req.ChannelID] = l
	m.mu.Unlock()

	// The nickname first: people see who joins as soon as the bot shows.
	if req.Nick != "" {
		if err := b.rest.SetNick(ctx, req.GuildID, req.Nick); err != nil {
			l.fail()
			if errors.Is(err, ErrForbidden) {
				return nil, &PermissionError{Missing: []string{"change_nickname"}}
			}
			return nil, err
		}
	}
	vc, err := b.joinVoice(ctx, req.GuildID, req.ChannelID, l.dave)
	if err != nil {
		l.fail()
		return nil, err
	}
	l.vc.Store(vc)
	if l.enc, err = newEncoder(); err != nil {
		l.fail()
		return nil, err
	}
	l.stereo = make([]int16, FrameLen*2)
	l.joined.Store(true)
	go l.soundClock()
	go l.uplink()
	go l.downlink()
	go l.watch()
	go l.nicknames()
	b.log.Info("joined a Discord voice channel for a call", "guild", req.GuildID, "channel", req.ChannelID)
	return l, nil
}

// waitGivesWay answers ErrChannelBusy while callers need the bot in another
// channel of the guild. A link that is there for a sound only (GiveWay) ends,
// once it has joined.
func (b *Bot) waitGivesWay(ctx context.Context, guild string) error {
	for {
		b.mu.Lock()
		l := b.links[guild]
		b.mu.Unlock()
		switch {
		case l == nil:
			return b.waitLeft(ctx, guild)
		case !l.givesWay.Load():
			return ErrChannelBusy
		case l.joined.Load():
			l.end(ReasonGaveWay)
			return b.waitLeft(ctx, guild)
		}
		select {
		case <-ctx.Done():
			return ErrChannelBusy
		case <-time.After(FrameMillis * time.Millisecond):
		}
	}
}

// GiveWay says whether the link ends at once when a call for another channel
// of the server needs its bot.
func (l *Link) GiveWay(on bool) { l.givesWay.Store(on) }

// waitLeft waits until the bot's last link in the guild has left Discord:
// its leave would otherwise take the bot out of the channel, and reset its
// nickname, after a new link joined.
func (b *Bot) waitLeft(ctx context.Context, guild string) error {
	for {
		b.mu.Lock()
		l := b.leaving[guild]
		b.mu.Unlock()
		if l == nil {
			return nil
		}
		select {
		case <-l.done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// fail undoes a link that did not get to the channel.
func (l *Link) fail() {
	l.unregister()
	l.media.Close()
	l.cancel()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = l.bot.rest.SetNick(ctx, l.guild, "")
}

func (l *Link) unregister() {
	l.bot.mu.Lock()
	if l.bot.links[l.guild] == l {
		delete(l.bot.links, l.guild)
	}
	l.bot.mu.Unlock()
	l.m.mu.Lock()
	if l.m.links[l.channel] == l {
		delete(l.m.links, l.channel)
	}
	l.m.mu.Unlock()
}

// Address is where Asterisk sends the callers' audio (the external
// media channel's host).
func (l *Link) Address() string { return l.media.Addr().String() }

// Session is the UUID Asterisk names when its AudioSocket connects.
func (l *Link) Session() string { return l.session }

// alone reports whether the bot is in the channel with nobody else, where the
// end-to-end encryption starts once somebody joins.
func (l *Link) alone() bool {
	vc := l.vc.Load()
	return vc != nil && vc.dave.waitsAlone()
}

// Ready reports whether audio flows end-to-end encrypted.
func (l *Link) Ready() bool {
	vc := l.vc.Load()
	return vc != nil && vc.ready()
}

// Done is closed when the link ended.
func (l *Link) Done() <-chan struct{} { return l.done }

// Reason says why the link ended.
func (l *Link) Reason() Reason {
	select {
	case <-l.done:
		return l.reason
	default:
		return ""
	}
}

// Err is the error that ended the link, if any.
func (l *Link) Err() error {
	select {
	case <-l.done:
		return l.err
	default:
		return nil
	}
}

// Humans counts the people in the channel, bots left out.
func (l *Link) Humans() int { return l.bot.PeopleIn(l.guild, l.channel) }

// PeopleChanged gets a value after somebody joined or left the channel, or
// another one of the server.
func (l *Link) PeopleChanged() <-chan struct{} { return l.people }

func (l *Link) peopleChanged() {
	select {
	case l.people <- struct{}{}:
	default:
	}
}

// SetNick changes the bot's nickname while it is in the channel.
func (l *Link) SetNick(nick string) {
	l.nickMu.Lock()
	changed := l.nick != nick
	l.nick = nick
	l.nickMu.Unlock()
	if changed {
		select {
		case l.nickSet <- struct{}{}:
		default:
		}
	}
}

// nicknames sends nickname changes, at most one every two seconds
// (Discord limits how often a member may change it).
func (l *Link) nicknames() {
	for {
		select {
		case <-l.ctx.Done():
			return
		case <-l.nickSet:
		}
		l.nickMu.Lock()
		nick := l.nick
		l.nickMu.Unlock()
		ctx, cancel := context.WithTimeout(l.ctx, 10*time.Second)
		if err := l.bot.rest.SetNick(ctx, l.guild, nick); err != nil {
			l.bot.log.Info("could not change the bot's nickname", "err", err)
		}
		cancel()
		select {
		case <-time.After(2 * time.Second):
		case <-l.ctx.Done():
			return
		}
	}
}

// Close leaves the channel: the last caller hung up.
func (l *Link) Close() { l.end(ReasonClosed) }

// end leaves the channel once, for a reason.
func (l *Link) end(r Reason) { l.endErr(r, nil) }

func (l *Link) endErr(r Reason, err error) {
	l.once.Do(func() {
		l.reason, l.err = r, err
		l.cancel()
		l.bot.mu.Lock()
		l.bot.leaving[l.guild] = l
		l.bot.mu.Unlock()
		l.unregister()
		if vc := l.vc.Load(); vc != nil {
			vc.quiet()
			vc.close()
		}
		l.media.Close()
		l.connMu.Lock()
		if l.conn != nil {
			l.conn.Close()
		}
		l.connMu.Unlock()
		if r != ReasonBotRemoved {
			l.bot.leaveVoice(l.guild)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if err := l.bot.rest.SetNick(ctx, l.guild, ""); err != nil && r != ReasonBotRemoved {
			l.bot.log.Info("could not take the bot's nickname back", "err", err)
		}
		cancel()
		l.dave.log(l.bot.log, l.guild, l.channel)
		l.bot.log.Info("left a Discord voice channel", "guild", l.guild, "channel", l.channel, "reason", string(r), "err", err,
			"frames_from_asterisk", l.stats.fromPhone.Load(), "frames_to_discord", l.stats.toDiscord.Load(),
			"frames_from_discord", l.stats.fromDiscord.Load(), "frames_to_asterisk", l.stats.toPhone.Load(),
			"frames_from_asterisk_dropped", l.stats.phoneDropped.Load(), "speakers", l.dave.flow.String())
		l.bot.mu.Lock()
		if l.bot.leaving[l.guild] == l {
			delete(l.bot.leaving, l.guild)
		}
		l.bot.mu.Unlock()
		close(l.done)
	})
}

// moveTo connects to the voice server the channel moved to.
func (l *Link) moveTo(endpoint, token string) {
	old := l.vc.Load()
	if old == nil || l.ctx.Err() != nil {
		return
	}
	l.moving.Store(true)
	defer l.moving.Store(false)
	p := old.p
	p.Endpoint, p.Token = endpoint, token
	ctx, cancel := context.WithTimeout(l.ctx, 15*time.Second)
	defer cancel()
	vc, err := dialVoice(ctx, p, l.bot.log.With("guild", l.guild), l.dave)
	if err != nil {
		l.endErr(ReasonLost, err)
		return
	}
	l.vc.Store(vc)
	old.close()
	select {
	case l.swap <- struct{}{}:
	default:
	}
	l.bot.log.Info("followed the Discord voice channel to another voice server", "guild", l.guild)
}

// watch rejoins when the voice connection ends on its own, unless Discord
// says the bot was removed or the channel moved. A connection whose
// end-to-end encryption could not be brought back into step leaves the
// channel and joins it again, once in daveRejoinEvery; when that fails,
// or it is needed again sooner, the link ends as lost.
func (l *Link) watch() {
	for {
		vc := l.vc.Load()
		select {
		case <-l.ctx.Done():
			return
		case <-vc.done:
		}
		if errors.Is(vc.err, errDAVEOutOfStep) {
			if !l.rejoinForDAVE(vc) {
				return
			}
			continue
		}
		// Give Discord's gateway two seconds to say why: a move swaps
		// the connection, a removal ends the link.
		select {
		case <-l.ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
		if l.vc.Load() != vc || l.moving.Load() {
			continue
		}
		ctx, cancel := context.WithTimeout(l.ctx, 20*time.Second)
		nvc, err := l.bot.joinVoice(ctx, l.guild, l.channel, l.dave)
		cancel()
		if err != nil {
			l.endErr(ReasonLost, fmt.Errorf("joining again after %v: %w", vc.err, err))
			return
		}
		l.vc.Store(nvc)
		select {
		case l.swap <- struct{}{}:
		default:
		}
	}
}

// daveRejoinEvery limits leaving and joining again for the end-to-end
// encryption to once in that time; needed sooner, the link ends.
const daveRejoinEvery = 2 * time.Minute

// rejoinForDAVE leaves the channel and joins it again with a new voice
// connection and a new DAVE session. It reports false when the link ended.
func (l *Link) rejoinForDAVE(vc *voiceConn) bool {
	if !l.rejoined.IsZero() && time.Since(l.rejoined) < daveRejoinEvery {
		l.endErr(ReasonLost, fmt.Errorf("%w again within %v of joining again", errDAVEOutOfStep, daveRejoinEvery))
		return false
	}
	l.rejoined = time.Now()
	l.moving.Store(true)
	defer l.moving.Store(false)
	l.tellRejoining(true)
	l.bot.log.Warn("leaving and joining a Discord voice channel again to bring its end-to-end encryption back into step", "guild", l.guild, "channel", l.channel)
	l.bot.leaveVoice(l.guild)
	ctx, cancel := context.WithTimeout(l.ctx, 20*time.Second)
	nvc, err := l.bot.joinVoice(ctx, l.guild, l.channel, l.dave)
	cancel()
	if err != nil {
		l.endErr(ReasonLost, fmt.Errorf("joining again for the end-to-end encryption: %w", err))
		return false
	}
	l.vc.Store(nvc)
	select {
	case l.swap <- struct{}{}:
	default:
	}
	l.tellRejoining(false)
	return true
}

// Rejoining says true when the link starts leaving and joining the
// channel again to repair its end-to-end encryption, and false once it is
// back; the callers hear nothing from the channel in between. When the
// rejoin fails the link ends (Done).
func (l *Link) Rejoining() <-chan bool { return l.rejoining }

func (l *Link) tellRejoining(on bool) {
	select {
	case l.rejoining <- on:
	default:
	}
}

// uplink carries the callers' audio to Discord: AudioSocket from
// Asterisk, the speech gate, Opus, DAVE, the voice server.
func (l *Link) uplink() {
	pcm := make([]int16, 0, FrameLen*4)
	frame := make([]int16, FrameLen)
	for {
		conn, err := l.media.Accept()
		if err != nil {
			return
		}
		if !l.hello(conn) {
			conn.Close()
			continue
		}
		l.connMu.Lock()
		if l.conn != nil {
			l.conn.Close()
		}
		l.conn = conn
		l.connMu.Unlock()
		l.bot.log.Info("Asterisk's audio for a Discord channel connected", "guild", l.guild, "from", conn.RemoteAddr().String())
		pcm = pcm[:0]
		for m := range l.readPhone(conn) {
			kind, payload := m.kind, m.payload
			switch kind {
			case audioSocketHangup:
				conn.Close()
			case audioSocketError:
				l.bot.log.Warn("Asterisk reported an error on a Discord channel's audio", "guild", l.guild, "code", payload)
			case audioSocketSlin16:
				l.stats.fromPhone.Add(1)
				for i := 0; i+1 < len(payload); i += 2 {
					pcm = append(pcm, int16(binary.LittleEndian.Uint16(payload[i:])))
				}
			}
			for len(pcm) >= FrameLen {
				copy(frame, pcm[:FrameLen])
				pcm = append(pcm[:0], pcm[FrameLen:]...)
				if d := l.uplinkWork.Load(); d > 0 {
					time.Sleep(time.Duration(d))
				}
				l.sound.phone()
				l.up(frame)
			}
		}
		conn.Close()
		l.connMu.Lock()
		if l.conn == conn {
			l.conn = nil
		}
		l.connMu.Unlock()
	}
}

// up sends one frame of the callers' audio, with the sounds that play, to
// Discord through the speech gate. A sound opens the gate, however soft. It
// reports whether the gate is open.
func (l *Link) up(frame []int16) (open bool) {
	l.upMu.Lock()
	defer l.upMu.Unlock()
	loud := rms(frame)
	if l.sound.mix(frame) {
		loud = max(loud, gateLevel+1)
	}
	for i, v := range frame {
		l.stereo[2*i], l.stereo[2*i+1] = v, v
	}
	opusFrame, err := l.enc.Encode(l.stereo, FrameLen)
	if err != nil {
		return l.gate.open
	}
	out := l.gate.feed(append([]byte(nil), opusFrame...), loud)
	vc := l.vc.Load()
	if vc == nil {
		return l.gate.open
	}
	if len(out) == 0 {
		if !l.gate.open {
			vc.quiet()
			vc.skip()
		}
		return l.gate.open
	}
	for _, f := range out {
		if err := vc.send(f); err == nil {
			l.stats.toDiscord.Add(1)
		}
	}
	return l.gate.open
}

// uplinkQueue is how many of Asterisk's messages wait for the uplink:
// 200 ms of audio. When the uplink falls behind (a busy server), the
// oldest audio is dropped, so the callers' voice reaches Discord late by
// at most that much instead of later and later.
const uplinkQueue = 10

type phoneMsg struct {
	kind    byte
	payload []byte
}

// readPhone reads Asterisk's messages into a queue the uplink takes them
// from; it is closed when the connection ends.
func (l *Link) readPhone(conn net.Conn) <-chan phoneMsg {
	q := make(chan phoneMsg, uplinkQueue)
	go func() {
		defer close(q)
		for {
			kind, payload, err := readAudioSocket(conn)
			if err != nil {
				return
			}
			m := phoneMsg{kind, payload}
			select {
			case q <- m:
				continue
			default:
			}
			// Full: the oldest message gives way.
			select {
			case old := <-q:
				if old.kind == audioSocketSlin16 {
					l.stats.phoneDropped.Add(1)
				}
			default:
			}
			select {
			case q <- m:
			default:
			}
		}
	}()
	return q
}

// hello reads the UUID Asterisk sends first and checks it is the link's.
func (l *Link) hello(conn net.Conn) bool {
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	defer conn.SetReadDeadline(time.Time{})
	kind, payload, err := readAudioSocket(conn)
	if err != nil || kind != audioSocketUUID || len(payload) != 16 {
		return false
	}
	return formatUUID(payload) == l.session
}

// downlink carries the channel's audio to the callers: frames from the
// voice connection, a jitter buffer and decoder per speaker, the mix, a
// message to Asterisk every 20 ms. While nobody in the channel speaks the
// message is silence: Asterisk passes on only what it gets, and a
// provider ends a call that brings it no audio for a while.
func (l *Link) downlink() {
	mix := newMixer(l.dave.flow)
	t := time.NewTicker(FrameMillis * time.Millisecond)
	defer t.Stop()
	msg := make([]byte, 3+FrameLen*2)
	msg[0] = audioSocketSlin16
	binary.BigEndian.PutUint16(msg[1:3], uint16(FrameLen*2))
	ssrcs := map[string]uint32{}
	for {
		vc := l.vc.Load()
		select {
		case <-l.ctx.Done():
			return
		case <-l.swap:
			// Another voice server: the speakers' SSRCs start over.
			mix = newMixer(l.dave.flow)
			ssrcs = map[string]uint32{}
		case f := <-vc.frames:
			if l.stats.fromDiscord.Add(1) == 1 {
				l.bot.log.Info("the Discord channel's audio arrived", "guild", l.guild, "user", f.UserID)
			}
			ssrcs[f.UserID] = f.SSRC
			mix.push(f.UserID, f.SSRC, f.Seq, f.Opus)
		case user := <-vc.left:
			if s, ok := ssrcs[user]; ok {
				mix.drop(s)
				delete(ssrcs, user)
			}
		case <-t.C:
			pcm := mix.next()
			l.connMu.Lock()
			conn := l.conn
			l.connMu.Unlock()
			if conn == nil {
				continue
			}
			clear(msg[3:])
			for i, v := range pcm {
				binary.LittleEndian.PutUint16(msg[3+2*i:], uint16(v))
			}
			_ = conn.SetWriteDeadline(time.Now().Add(time.Second))
			if _, err := conn.Write(msg); err == nil && pcm != nil {
				l.stats.toPhone.Add(1)
			}
		}
	}
}

// The AudioSocket messages: a kind, a 16-bit big-endian length, the
// payload; audio is 16-bit little-endian samples.
const (
	audioSocketHangup = 0x00
	audioSocketUUID   = 0x01
	audioSocketSlin16 = 0x12
	audioSocketError  = 0xff
)

func readAudioSocket(conn net.Conn) (byte, []byte, error) {
	var h [3]byte
	if _, err := io.ReadFull(conn, h[:]); err != nil {
		return 0, nil, err
	}
	n := int(binary.BigEndian.Uint16(h[1:3]))
	payload := make([]byte, n)
	if _, err := io.ReadFull(conn, payload); err != nil {
		return 0, nil, err
	}
	return h[0], payload, nil
}

// newUUID makes a random UUID (version 4) in its text form.
func newUUID() string {
	b := make([]byte, 16)
	_, _ = crand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return formatUUID(b)
}

func formatUUID(b []byte) string {
	h := hex.EncodeToString(b)
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}

// Stats counts the frames that went to the phone and to Discord.
func (l *Link) Stats() (toPhone, toDiscord int64) {
	return l.stats.toPhone.Load(), l.stats.toDiscord.Load()
}
