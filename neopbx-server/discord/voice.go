package discord

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/disgoorg/godave"
	daveframe "github.com/thomas-vilte/dave-go/frame"
	davesession "github.com/thomas-vilte/dave-go/session"
)

// The voice gateway's opcodes (version 8). 21 to 31 are DAVE's; 25 to 30
// travel as binary messages.
const (
	vopIdentify             = 0
	vopSelectProtocol       = 1
	vopReady                = 2
	vopHeartbeat            = 3
	vopSessionDescription   = 4
	vopSpeaking             = 5
	vopHeartbeatACK         = 6
	vopResume               = 7
	vopHello                = 8
	vopResumed              = 9
	vopClientsConnect       = 11
	vopClientDisconnect     = 13
	vopDavePrepareTransit   = 21
	vopDaveExecuteTransit   = 22
	vopDaveTransitionReady  = 23
	vopDavePrepareEpoch     = 24
	vopDaveExternalSender   = 25
	vopDaveKeyPackage       = 26
	vopDaveProposals        = 27
	vopDaveCommitWelcome    = 28
	vopDaveAnnounceCommit   = 29
	vopDaveWelcome          = 30
	vopDaveInvalidCommitWel = 31
)

// VoiceGatewayVersion is the voice gateway version the bot speaks.
const VoiceGatewayVersion = 8

// The voice gateway's close codes after which the connection is gone for
// good: 4004 authentication failed, 4006 session no longer valid, 4009
// session timed out, 4011 server not found, 4014 disconnected (the bot was
// removed, the channel deleted or the voice server changed), 4016 unknown
// encryption mode, 4017 DAVE required, 4020 bad request, 4021 rate
// limited, 4022 call terminated. Others (4015 voice server crashed, a
// dropped socket) are resumed.
var voiceFinal = map[websocket.StatusCode]string{
	4004: "authentication failed",
	4006: "session no longer valid",
	4009: "session timed out",
	4011: "voice server not found",
	4014: "disconnected from the channel",
	4016: "unknown encryption mode",
	4017: "end-to-end encryption (DAVE) required",
	4020: "bad request",
	4021: "rate limited",
	4022: "call terminated",
}

// ErrVoiceUnreachable: the voice server's websocket or UDP side did not
// answer.
var ErrVoiceUnreachable = errors.New("discord: the voice server is not reachable")

// VoiceClosed is how a voice connection ended.
type VoiceClosed struct {
	Code   int
	Reason string
}

func (e *VoiceClosed) Error() string {
	return fmt.Sprintf("discord: voice connection closed (%d %s)", e.Code, e.Reason)
}

// voiceParams are what joining a channel gave: the voice server's address
// and the session's keys.
type voiceParams struct {
	Endpoint  string
	GuildID   string
	ChannelID string
	UserID    string
	SessionID string
	Token     string
	// HTTP and LocalOnly are the Manager's (Options).
	HTTP      *http.Client
	LocalOnly bool
}

// voiceFrame is one Opus frame a person in the channel sent, after both
// layers of encryption came off.
type voiceFrame struct {
	UserID    string
	SSRC      uint32
	Seq       uint16
	Timestamp uint32
	Opus      []byte
}

type voicePayload struct {
	Op  int             `json:"op"`
	D   json.RawMessage `json:"d"`
	Seq *int64          `json:"seq,omitempty"`
}

// voiceConn is the bot's connection to a voice server: the voice gateway
// (JSON and DAVE's binary messages) and the UDP socket for the audio.
type voiceConn struct {
	p    voiceParams
	log  *slog.Logger
	dave *dave

	// wsOpen: Discord accepted the socket (identified or resumed). Before
	// that it answers any other message with close code 4003, so DAVE's
	// messages wait in held and go out in order once it is open.
	wsMu   sync.Mutex
	ws     *websocket.Conn
	wsOpen bool
	held   []heldMessage

	seqAck  atomic.Int64
	nonce   atomic.Int64
	ackWait atomic.Bool

	ssrc uint32
	tr   *transport
	udp  *net.UDPConn
	mode string

	mu    sync.Mutex
	users map[uint32]string

	frames chan voiceFrame
	left   chan string

	sendMu   sync.Mutex
	seq      uint16
	ts       uint32
	speaking bool
	// respeak: the socket was resumed, so "speaking" goes out again before
	// the next frame.
	respeak atomic.Bool

	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}
	once   sync.Once
	err    error
}

// dialVoice connects to a voice server and returns once audio can flow:
// the session description has come and the address discovery worked.
// DAVE's handshake may still be running; send holds frames until it is
// ready.
//
// rep collects what the end-to-end encryption did, for the link's log;
// nil keeps it to the connection.
func dialVoice(ctx context.Context, p voiceParams, log *slog.Logger, rep *daveReport) (*voiceConn, error) {
	vctx, cancel := context.WithCancel(context.Background())
	v := &voiceConn{p: p, log: log, users: map[uint32]string{}, frames: make(chan voiceFrame, 512), left: make(chan string, 64),
		ctx: vctx, cancel: cancel, done: make(chan struct{})}
	v.seqAck.Store(-1)
	v.dave = newDave(v, log.With("part", "dave"), rep)
	if err := v.handshake(ctx, false); err != nil {
		v.shut(err)
		return nil, err
	}
	go v.readUDP()
	go v.keepAlive()
	go v.dave.guard()
	return v, nil
}

// handshake connects the websocket and, unless resuming, runs identify,
// address discovery and protocol selection up to the session
// description. On a resume it waits for RESUMED.
func (v *voiceConn) handshake(ctx context.Context, resume bool) (err error) {
	u, err := url.Parse(voiceEndpoint(v.p.Endpoint))
	if err != nil {
		return err
	}
	q := u.Query()
	q.Set("v", strconv.Itoa(VoiceGatewayVersion))
	u.RawQuery = q.Encode()
	dctx, dcancel := context.WithTimeout(ctx, 15*time.Second)
	defer dcancel()
	ws, _, err := websocket.Dial(dctx, u.String(), &websocket.DialOptions{HTTPClient: v.p.HTTP})
	if err != nil {
		return fmt.Errorf("%w: %v", ErrVoiceUnreachable, err)
	}
	ws.SetReadLimit(4 << 20)
	defer func() {
		if err != nil {
			ws.CloseNow()
		}
	}()
	v.wsMu.Lock()
	v.ws, v.wsOpen = ws, false
	v.wsMu.Unlock()
	// The handshake's own messages go out before the socket is open.
	write := func(op int, d any) error {
		data, err := json.Marshal(map[string]any{"op": op, "d": d})
		if err != nil {
			return err
		}
		return ws.Write(dctx, websocket.MessageText, data)
	}

	described := false
	for !described {
		op, d, bin, err := v.readWS(dctx, ws)
		if err != nil {
			return err
		}
		switch op {
		case vopHello:
			var h struct {
				HeartbeatInterval float64 `json:"heartbeat_interval"`
			}
			_ = json.Unmarshal(d, &h)
			// A beat the last socket never acknowledged says nothing
			// about this one.
			v.ackWait.Store(false)
			go v.heartbeat(ws, time.Duration(h.HeartbeatInterval*float64(time.Millisecond)))
			if resume {
				err = write(vopResume, map[string]any{"server_id": v.p.GuildID, "session_id": v.p.SessionID, "token": v.p.Token, "seq_ack": v.seqAck.Load()})
			} else {
				err = write(vopIdentify, map[string]any{"server_id": v.p.GuildID, "user_id": v.p.UserID, "session_id": v.p.SessionID,
					"token": v.p.Token, "max_dave_protocol_version": v.dave.session().MaxSupportedProtocolVersion()})
			}
			if err != nil {
				return err
			}
		case vopResumed:
			if err := v.openWS(ws, true); err != nil {
				return err
			}
			described = true
		case vopReady:
			if err := v.openWS(ws, false); err != nil {
				return err
			}
			var r struct {
				SSRC  uint32   `json:"ssrc"`
				IP    string   `json:"ip"`
				Port  int      `json:"port"`
				Modes []string `json:"modes"`
			}
			if err := json.Unmarshal(d, &r); err != nil {
				return err
			}
			mode, err := chooseMode(r.Modes)
			if err != nil {
				return err
			}
			v.ssrc, v.mode = r.SSRC, mode
			addr, port, err := v.discover(dctx, r.IP, r.Port)
			if err != nil {
				return err
			}
			if err := write(vopSelectProtocol, map[string]any{"protocol": "udp", "data": map[string]any{"address": addr, "port": port, "mode": mode}}); err != nil {
				return err
			}
		case vopSessionDescription:
			var s struct {
				Mode    string `json:"mode"`
				Key     []int  `json:"secret_key"`
				Version int    `json:"dave_protocol_version"`
			}
			if err := json.Unmarshal(d, &s); err != nil {
				return err
			}
			key := make([]byte, len(s.Key))
			for i, b := range s.Key {
				key[i] = byte(b)
			}
			tr, err := newTransport(s.Mode, key)
			if err != nil {
				return err
			}
			v.mu.Lock()
			v.tr = tr
			v.mu.Unlock()
			v.dave.selectProtocolAck(v.ssrc, uint16(s.Version))
			described = true
			v.log.Info("connected to a Discord voice server", "mode", s.Mode, "dave_protocol_version", s.Version)
		default:
			v.handle(op, d, bin)
		}
	}
	go v.readLoop(ws)
	return nil
}

// discover opens the UDP socket and learns the bot's address as the voice
// server sees it.
func (v *voiceConn) discover(ctx context.Context, ip string, port int) (string, int, error) {
	raddr, err := net.ResolveUDPAddr("udp", net.JoinHostPort(ip, strconv.Itoa(port)))
	if err != nil {
		return "", 0, fmt.Errorf("%w: %v", ErrVoiceUnreachable, err)
	}
	dialer := &net.Dialer{}
	if v.p.LocalOnly {
		dialer = localDialer()
	}
	c, err := dialer.DialContext(ctx, "udp", raddr.String())
	if err != nil {
		return "", 0, fmt.Errorf("%w: %v", ErrVoiceUnreachable, err)
	}
	conn := c.(*net.UDPConn)
	v.udp = conn
	buf := make([]byte, 128)
	for try := 0; try < 4; try++ {
		if _, err := conn.Write(discoveryRequest(v.ssrc)); err != nil {
			return "", 0, fmt.Errorf("%w: %v", ErrVoiceUnreachable, err)
		}
		_ = conn.SetReadDeadline(time.Now().Add(1500 * time.Millisecond))
		n, err := conn.Read(buf)
		if err != nil {
			if ctx.Err() != nil {
				return "", 0, ctx.Err()
			}
			continue
		}
		_ = conn.SetReadDeadline(time.Time{})
		return parseDiscovery(buf[:n], v.ssrc)
	}
	return "", 0, fmt.Errorf("%w: no answer over UDP", ErrVoiceUnreachable)
}

// readWS reads one message: JSON with op and d, or a binary DAVE message
// (a sequence number, the opcode, the payload).
func (v *voiceConn) readWS(ctx context.Context, ws *websocket.Conn) (int, json.RawMessage, []byte, error) {
	typ, data, err := ws.Read(ctx)
	if err != nil {
		return 0, nil, nil, err
	}
	if typ == websocket.MessageBinary {
		if len(data) < 3 {
			return -1, nil, nil, nil
		}
		v.seqAck.Store(int64(binary.BigEndian.Uint16(data[0:2])))
		return int(data[2]), nil, data[3:], nil
	}
	var p voicePayload
	if err := json.Unmarshal(data, &p); err != nil {
		return 0, nil, nil, err
	}
	if p.Seq != nil {
		v.seqAck.Store(*p.Seq)
	}
	return p.Op, p.D, nil, nil
}

// readLoop handles the websocket until it fails, then resumes or ends.
func (v *voiceConn) readLoop(ws *websocket.Conn) {
	for {
		op, d, bin, err := v.readWS(v.ctx, ws)
		if err != nil {
			if v.ctx.Err() != nil {
				return
			}
			code := websocket.CloseStatus(err)
			if reason, final := voiceFinal[code]; final {
				v.shut(&VoiceClosed{Code: int(code), Reason: reason})
				return
			}
			v.log.Info("the Discord voice connection dropped; resuming", "code", int(code), "err", err)
			v.resume()
			return
		}
		v.handle(op, d, bin)
	}
}

// resume connects the websocket again and resumes the session; after
// three failed tries the connection ends.
func (v *voiceConn) resume() {
	v.wsMu.Lock()
	v.wsOpen = false
	v.wsMu.Unlock()
	for try := 0; try < 3; try++ {
		if v.ctx.Err() != nil {
			return
		}
		ctx, cancel := context.WithTimeout(v.ctx, 15*time.Second)
		err := v.handshake(ctx, true)
		cancel()
		if err == nil {
			return
		}
		code := websocket.CloseStatus(err)
		if reason, final := voiceFinal[code]; final {
			v.shut(&VoiceClosed{Code: int(code), Reason: reason})
			return
		}
		select {
		case <-time.After(time.Duration(try+1) * time.Second):
		case <-v.ctx.Done():
			return
		}
	}
	v.shut(fmt.Errorf("%w: resuming failed", ErrVoiceUnreachable))
}

// handle acts on a message after the handshake.
func (v *voiceConn) handle(op int, d json.RawMessage, bin []byte) {
	switch op {
	case vopHeartbeatACK:
		v.ackWait.Store(false)
	case vopSpeaking:
		var s struct {
			UserID string `json:"user_id"`
			SSRC   uint32 `json:"ssrc"`
		}
		if json.Unmarshal(d, &s) == nil && s.UserID != "" {
			v.mu.Lock()
			v.users[s.SSRC] = s.UserID
			v.mu.Unlock()
		}
	case vopClientsConnect:
		var c struct {
			UserIDs []string `json:"user_ids"`
		}
		if json.Unmarshal(d, &c) == nil {
			v.dave.addUsers(c.UserIDs)
		}
	case vopClientDisconnect:
		var c struct {
			UserID string `json:"user_id"`
		}
		if json.Unmarshal(d, &c) == nil && c.UserID != "" {
			v.dave.removeUser(c.UserID)
			v.mu.Lock()
			for ssrc, id := range v.users {
				if id == c.UserID {
					delete(v.users, ssrc)
				}
			}
			v.mu.Unlock()
			select {
			case v.left <- c.UserID:
			default:
			}
		}
	case vopDavePrepareTransit:
		var t struct {
			TransitionID    uint16 `json:"transition_id"`
			ProtocolVersion uint16 `json:"protocol_version"`
		}
		if json.Unmarshal(d, &t) == nil {
			v.dave.prepareTransition(t.TransitionID, t.ProtocolVersion)
		}
	case vopDaveExecuteTransit:
		var t struct {
			TransitionID uint16 `json:"transition_id"`
		}
		if json.Unmarshal(d, &t) == nil {
			v.dave.executeTransition(t.TransitionID)
		}
	case vopDavePrepareEpoch:
		var e struct {
			Epoch           int    `json:"epoch"`
			ProtocolVersion uint16 `json:"protocol_version"`
		}
		if json.Unmarshal(d, &e) == nil {
			v.dave.prepareEpoch(e.Epoch, e.ProtocolVersion)
		}
	case vopDaveExternalSender:
		v.dave.externalSender(bin)
	case vopDaveProposals:
		v.dave.proposals(bin)
	case vopDaveAnnounceCommit:
		if len(bin) >= 2 {
			v.dave.commitOrWelcome(binary.BigEndian.Uint16(bin[:2]), bin[2:], false)
		}
	case vopDaveWelcome:
		if len(bin) >= 2 {
			v.dave.commitOrWelcome(binary.BigEndian.Uint16(bin[:2]), bin[2:], true)
		}
	}
}

func (v *voiceConn) heartbeat(ws *websocket.Conn, interval time.Duration) {
	if interval <= 0 {
		interval = 13750 * time.Millisecond
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-v.ctx.Done():
			return
		case <-t.C:
		}
		v.wsMu.Lock()
		current, open := v.ws == ws, v.wsOpen
		v.wsMu.Unlock()
		if !current {
			return
		}
		if !open {
			continue
		}
		if v.ackWait.Swap(true) {
			// No acknowledgement since the last beat.
			ws.Close(4000, "no heartbeat ack")
			return
		}
		nonce := time.Now().UnixMilli()
		v.nonce.Store(nonce)
		if err := v.writeNow(v.ctx, vopHeartbeat, map[string]any{"t": nonce, "seq_ack": v.seqAck.Load()}); err != nil {
			return
		}
	}
}

// heldMessage is a DAVE message that waits for the socket to open.
type heldMessage struct {
	typ  websocket.MessageType
	data []byte
}

// openWS lets messages out on a socket Discord accepted: first the held
// ones, in order. After a resume the bot says "speaking" again before its
// next frame.
func (v *voiceConn) openWS(ws *websocket.Conn, resumed bool) error {
	v.wsMu.Lock()
	defer v.wsMu.Unlock()
	for len(v.held) > 0 {
		if err := v.write(v.ctx, ws, v.held[0].typ, v.held[0].data); err != nil {
			return err
		}
		v.held = v.held[1:]
	}
	if resumed {
		v.respeak.Store(true)
	}
	v.wsOpen = true
	return nil
}

func (v *voiceConn) write(ctx context.Context, ws *websocket.Conn, typ websocket.MessageType, data []byte) error {
	wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return ws.Write(wctx, typ, data)
}

// writeNow sends a message that means nothing later (speaking, a
// heartbeat); while the socket is not open it fails.
func (v *voiceConn) writeNow(ctx context.Context, op int, d any) error {
	data, err := json.Marshal(map[string]any{"op": op, "d": d})
	if err != nil {
		return err
	}
	v.wsMu.Lock()
	defer v.wsMu.Unlock()
	if !v.wsOpen {
		return ErrVoiceUnreachable
	}
	return v.write(ctx, v.ws, websocket.MessageText, data)
}

// writeJSON sends a DAVE message, or holds it until the socket is open.
func (v *voiceConn) writeJSON(ctx context.Context, op int, d any) error {
	data, err := json.Marshal(map[string]any{"op": op, "d": d})
	if err != nil {
		return err
	}
	return v.writeWS(ctx, websocket.MessageText, data)
}

func (v *voiceConn) writeWS(ctx context.Context, typ websocket.MessageType, data []byte) error {
	v.wsMu.Lock()
	defer v.wsMu.Unlock()
	if !v.wsOpen {
		v.held = append(v.held, heldMessage{typ, data})
		return nil
	}
	return v.write(ctx, v.ws, typ, data)
}

// readUDP receives the channel's audio.
func (v *voiceConn) readUDP() {
	buf := make([]byte, 4096)
	for {
		n, err := v.udp.Read(buf)
		if err != nil {
			if v.ctx.Err() == nil {
				v.shut(fmt.Errorf("%w: %v", ErrVoiceUnreachable, err))
			}
			return
		}
		v.mu.Lock()
		tr := v.tr
		v.mu.Unlock()
		if tr == nil {
			continue
		}
		p, ok, err := tr.open(buf[:n])
		if err != nil || !ok || len(p.Payload) == 0 {
			continue
		}
		v.mu.Lock()
		user := v.users[p.SSRC]
		v.mu.Unlock()
		if user == "" {
			// Audio of someone whose SSRC was not announced yet.
			continue
		}
		flow := v.dave.rep.flow
		flow.add(user, func(c *flowCounts) { c.Arrived++ })
		m, out, err := v.dave.decrypt(godave.UserID(user), p.Payload)
		v.dave.decrypted(err == nil)
		if err != nil {
			flow.add(user, func(c *flowCounts) { c.NotDecrypted++ })
			continue
		}
		f := voiceFrame{UserID: user, SSRC: p.SSRC, Seq: p.Seq, Timestamp: p.Timestamp, Opus: out[:m]}
		select {
		case v.frames <- f:
		default:
			flow.add(user, func(c *flowCounts) { c.QueueFull++ })
		}
	}
}

// keepAlive sends a small packet every five seconds so a router on the
// way keeps the UDP mapping open while nobody on the phone speaks.
func (v *voiceConn) keepAlive() {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	var n uint64
	for {
		select {
		case <-v.ctx.Done():
			return
		case <-t.C:
		}
		b := make([]byte, 8)
		binary.LittleEndian.PutUint64(b, n)
		n++
		_, _ = v.udp.Write(b)
	}
}

// ready reports whether frames can be sent end-to-end encrypted.
func (v *voiceConn) ready() bool { return v.dave.session().Ready() }

// send sends one 20 ms Opus frame. Frames are dropped while DAVE's
// handshake runs: the bot never sends audio without end-to-end
// encryption.
func (v *voiceConn) send(opus []byte) error {
	if v.ctx.Err() != nil {
		return v.closedErr()
	}
	if !v.dave.session().Ready() {
		return nil
	}
	v.sendMu.Lock()
	defer v.sendMu.Unlock()
	if v.respeak.Swap(false) {
		v.speaking = false
	}
	if !v.speaking {
		if err := v.writeNow(v.ctx, vopSpeaking, map[string]any{"speaking": 1, "delay": 0, "ssrc": v.ssrc}); err != nil {
			return err
		}
		v.speaking = true
	}
	return v.sendLocked(opus)
}

func (v *voiceConn) sendLocked(opus []byte) error {
	v.mu.Lock()
	tr := v.tr
	v.mu.Unlock()
	if tr == nil {
		return nil
	}
	enc, err := daveSeal(v.dave.session(), v.ssrc, opus)
	if err != nil || enc == nil {
		return err
	}
	pkt := tr.seal(make([]byte, 0, rtpHeaderSize+len(enc)+32), rtpHeader(v.seq, v.ts, v.ssrc), enc)
	v.seq++
	v.ts += 960
	_, err = v.udp.Write(pkt)
	return err
}

// daveSeal encrypts one Opus frame end to end with sess. It returns nil
// for a frame the session would send without end-to-end encryption: a
// session without a key passes frames through as they are, and the
// session can be replaced by a fresh one between send's check and this
// call (dave.fresh). Only Opus silence may go out as it is (Discord's
// DAVE protocol, "Silence Packets").
func daveSeal(sess *davesession.Session, ssrc uint32, opus []byte) ([]byte, error) {
	silence := bytes.Equal(opus, silenceFrame)
	if !silence && !sess.Ready() {
		return nil, nil
	}
	enc := make([]byte, sess.MaxEncryptedFrameSize(len(opus)))
	n, err := sess.Encrypt(ssrc, opus, enc)
	if err != nil {
		return nil, err
	}
	enc = enc[:n]
	if !silence && !daveframe.LooksLikeDAVEFrame(enc) {
		return nil, nil
	}
	return enc, nil
}

// quiet ends a stretch of speech: five silence frames, then not speaking.
func (v *voiceConn) quiet() {
	v.sendMu.Lock()
	defer v.sendMu.Unlock()
	if !v.speaking {
		return
	}
	for i := 0; i < 5; i++ {
		_ = v.sendLocked(silenceFrame)
	}
	v.speaking = false
	_ = v.writeNow(v.ctx, vopSpeaking, map[string]any{"speaking": 0, "delay": 0, "ssrc": v.ssrc})
}

// skip moves the RTP clock on by one frame while the bot is silent, so
// the timestamps of the next speech match the time that passed.
func (v *voiceConn) skip() {
	v.sendMu.Lock()
	if !v.speaking {
		v.ts += 960
	}
	v.sendMu.Unlock()
}

// shut ends the connection once with err.
func (v *voiceConn) shut(err error) {
	v.once.Do(func() {
		v.err = err
		v.cancel()
		v.wsMu.Lock()
		if v.ws != nil {
			v.ws.Close(websocket.StatusNormalClosure, "")
		}
		v.wsMu.Unlock()
		if v.udp != nil {
			v.udp.Close()
		}
		v.dave.close()
		close(v.done)
	})
}

func (v *voiceConn) closedErr() error {
	select {
	case <-v.done:
		if v.err != nil {
			return v.err
		}
	default:
	}
	return errors.New("discord: the voice connection is closed")
}

// close ends the connection on the bot's side.
func (v *voiceConn) close() { v.shut(nil) }
