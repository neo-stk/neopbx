package discordfake

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/crypto/chacha20poly1305"
)

func ctxTimeout() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 5*time.Second)
}

// voiceServer is one of Discord's voice servers: a voice gateway and a
// UDP port.
type voiceServer struct {
	f    *Fake
	idx  int
	http *httptest.Server
	udp  *net.UDPConn

	mu     sync.Mutex
	tokens map[string]string // token -> guild
	calls  map[string]*call  // guild -> the call in its channel
	bots   map[uint32]*botConn
	ssrc   uint32
}

func newVoiceServer(f *Fake, idx int) (*voiceServer, error) {
	v := &voiceServer{f: f, idx: idx, tokens: map[string]string{}, calls: map[string]*call{}, bots: map[uint32]*botConn{}, ssrc: uint32(1000 * (idx + 1))}
	ln, err := net.Listen("tcp", net.JoinHostPort(f.o.Host, "0"))
	if err != nil {
		return nil, err
	}
	v.http = httptest.NewUnstartedServer(http.HandlerFunc(v.serveWS))
	v.http.Listener.Close()
	v.http.Listener = ln
	v.http.Start()
	udp, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP(f.o.Host)})
	if err != nil {
		v.http.Close()
		return nil, err
	}
	v.udp = udp
	go v.readUDP()
	return v, nil
}

func (v *voiceServer) close() {
	v.mu.Lock()
	for _, c := range v.calls {
		c.stop()
	}
	v.mu.Unlock()
	v.http.Close()
	v.udp.Close()
}

// endpoint is the address VOICE_SERVER_UPDATE names.
func (v *voiceServer) endpoint() string { return "ws" + strings.TrimPrefix(v.http.URL, "http") }

func (v *voiceServer) issueToken(guild string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	t := hex.EncodeToString(b)
	v.mu.Lock()
	v.tokens[t] = guild
	v.mu.Unlock()
	return t
}

func (v *voiceServer) nextSSRC() uint32 {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.ssrc++
	return v.ssrc
}

// callFor returns the call of a guild's channel, making it.
func (v *voiceServer) callFor(guild, channel string) *call {
	v.mu.Lock()
	defer v.mu.Unlock()
	c := v.calls[guild]
	if c != nil && c.channel != channel {
		c.stop()
		c = nil
	}
	if c == nil {
		c = newCall(v, guild, channel)
		v.calls[guild] = c
	}
	return c
}

// expect prepares the call before the bot connects.
func (v *voiceServer) expect(guild, channel string) { v.callFor(guild, channel) }

func (v *voiceServer) call(guild string) *call {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.calls[guild]
}

// kickBot closes the bot's voice connection with 4014 (disconnected).
func (v *voiceServer) kickBot(guild string) { v.kickBotCode(guild, 4014) }

func (v *voiceServer) kickBotCode(guild string, code websocket.StatusCode) {
	c := v.call(guild)
	if c == nil {
		return
	}
	if b := c.bot(); b != nil {
		c.leaveSession(b)
		b.mu.Lock()
		ws := b.ws
		b.mu.Unlock()
		ws.Close(code, "Disconnected.")
	}
}

// stallBot leaves the bot's next heartbeat unanswered and cuts its
// socket without a close frame.
func (v *voiceServer) stallBot(guild string) {
	c := v.call(guild)
	if c == nil {
		return
	}
	if b := c.bot(); b != nil {
		b.mu.Lock()
		b.stalled = true
		b.mu.Unlock()
	}
}

// botLeft runs when the bot asked the gateway to leave.
func (v *voiceServer) botLeft(guild string) {
	c := v.call(guild)
	if c == nil {
		return
	}
	if b := c.bot(); b != nil {
		c.leaveSession(b)
		b.mu.Lock()
		ws := b.ws
		b.mu.Unlock()
		ws.Close(4014, "Disconnected.")
	}
}

// moveSpeakers puts the speakers of a guild's call into another voice
// server's call of the same channel.
func (v *voiceServer) moveSpeakers(guild string, to *voiceServer) {
	c := v.call(guild)
	if c == nil {
		return
	}
	for _, s := range c.speakerList() {
		c.leave(s.UserID)
		nc := to.callFor(guild, c.channel)
		s.rejoin(nc)
	}
}

// botConn is the bot's connection to this voice server.
type botConn struct {
	v      *voiceServer
	ws     *websocket.Conn
	mu     sync.Mutex
	seq    int64
	guild  string
	ssrc   uint32
	mode   string
	aead   cipher.AEAD
	nonce  uint32
	addr   *net.UDPAddr
	call   *call
	sess   string
	frames int
	// speaking is the bot's last speaking state.
	speaking int
	// stalled: the next heartbeat gets no answer and the socket is cut.
	stalled bool
}

func (b *botConn) sendJSON(op int, d any) {
	b.mu.Lock()
	b.seq++
	data, _ := json.Marshal(map[string]any{"op": op, "d": d, "seq": b.seq})
	ws := b.ws
	b.mu.Unlock()
	b.deliver(op, ws, websocket.MessageText, data)
}

func (b *botConn) sendBinary(op int, payload []byte) {
	b.mu.Lock()
	b.seq++
	msg := make([]byte, 3, 3+len(payload))
	binary.BigEndian.PutUint16(msg, uint16(b.seq))
	msg[2] = byte(op)
	msg = append(msg, payload...)
	ws := b.ws
	b.mu.Unlock()
	b.deliver(op, ws, websocket.MessageBinary, msg)
}

// deliver writes a message to the bot, bent when a test asked for it
// (Fake.BendBot).
func (b *botConn) deliver(op int, ws *websocket.Conn, typ websocket.MessageType, data []byte) {
	write := func() {
		ctx, cancel := ctxTimeout()
		defer cancel()
		_ = ws.Write(ctx, typ, data)
	}
	bend, ok := b.v.f.takeBend(op)
	if !ok {
		write()
		return
	}
	n := 1
	if bend.Twice {
		n = 2
	}
	switch {
	case bend.Drop:
	case bend.Delay > 0:
		time.AfterFunc(bend.Delay, func() {
			for i := 0; i < n; i++ {
				write()
			}
		})
	default:
		for i := 0; i < n; i++ {
			write()
		}
	}
}

func (b *botConn) userID() string { return BotUserID }

func (b *botConn) theCall() *call {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.call
}

// seal encrypts a packet for the bot with the session's key: the RTP
// header and a one-word header extension as authenticated data, the
// extension's body and the payload encrypted, the 32-bit nonce at the end.
func (b *botConn) seal(ssrc uint32, seq uint16, ts uint32, payload []byte) []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.aead == nil {
		return nil
	}
	header := make([]byte, 16)
	header[0], header[1] = 0x90, 0x78 // version 2 with an extension
	binary.BigEndian.PutUint16(header[2:], seq)
	binary.BigEndian.PutUint32(header[4:], ts)
	binary.BigEndian.PutUint32(header[8:], ssrc)
	binary.BigEndian.PutUint16(header[12:], 0xBEDE)
	binary.BigEndian.PutUint16(header[14:], 1)
	plain := append([]byte{0x10, 0xff, 0, 0}, payload...) // audio level extension, padded
	nonce := make([]byte, b.aead.NonceSize())
	binary.BigEndian.PutUint32(nonce, b.nonce)
	b.nonce++
	out := b.aead.Seal(append([]byte(nil), header...), nonce, plain, header)
	return append(out, nonce[:4]...)
}

// open decrypts a packet the bot sent.
func (b *botConn) open(pkt []byte) ([]byte, error) {
	b.mu.Lock()
	aead := b.aead
	b.mu.Unlock()
	if aead == nil || len(pkt) < 12+4+aead.Overhead() {
		return nil, errors.New("short")
	}
	if pkt[0] != 0x80 || pkt[1] != 0x78 {
		return nil, errors.New("not the bot's plain RTP header")
	}
	nonce := make([]byte, aead.NonceSize())
	copy(nonce, pkt[len(pkt)-4:])
	return aead.Open(nil, nonce, pkt[12:len(pkt)-4], pkt[:12])
}

func (v *voiceServer) serveWS(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("v") != "8" {
		http.Error(w, "voice gateway version 8 only", http.StatusBadRequest)
		return
	}
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	ws.SetReadLimit(1 << 20)
	defer ws.CloseNow()
	b := &botConn{v: v, ws: ws}
	hello := func() { b.sendJSON(8, map[string]any{"heartbeat_interval": v.f.o.HeartbeatMillis}) }
	if d := time.Duration(v.f.helloDelay.Load()); d > 0 {
		v.f.helloWait.Add(1)
		time.AfterFunc(d, hello)
	} else {
		hello()
	}
	ctx := r.Context()
	accepted := false // identified or resumed
	early := func() {
		v.f.voiceEarly.Add(1)
		ws.Close(4003, "Not authenticated.")
	}
	for {
		typ, data, err := ws.Read(ctx)
		if err != nil {
			if c := b.theCall(); c != nil {
				c.botGone(b, ws)
			}
			return
		}
		if typ == websocket.MessageBinary {
			if !accepted {
				early()
				return
			}
			c := b.theCall()
			if len(data) < 1 || c == nil || v.f.ignored(int(data[0])) {
				continue
			}
			switch data[0] {
			case 26:
				c.keyPackage(BotUserID, data[1:])
			case 28:
				c.commitWelcome(BotUserID, data[1:])
			}
			continue
		}
		var p struct {
			Op int             `json:"op"`
			D  json.RawMessage `json:"d"`
		}
		if json.Unmarshal(data, &p) != nil {
			continue
		}
		if !accepted && p.Op != 0 && p.Op != 7 {
			early()
			return
		}
		if (p.Op == 23 || p.Op == 31) && v.f.ignored(p.Op) {
			continue
		}
		switch p.Op {
		case 0:
			var id struct {
				ServerID string `json:"server_id"`
				UserID   string `json:"user_id"`
				Session  string `json:"session_id"`
				Token    string `json:"token"`
				MaxDave  int    `json:"max_dave_protocol_version"`
			}
			_ = json.Unmarshal(p.D, &id)
			v.mu.Lock()
			guild, ok := v.tokens[id.Token]
			v.mu.Unlock()
			if !ok || guild != id.ServerID || id.UserID != BotUserID {
				ws.Close(4004, "Authentication failed.")
				return
			}
			if id.MaxDave < 1 {
				ws.Close(4017, "E2EE/DAVE protocol required")
				return
			}
			accepted = true
			b.guild, b.sess = guild, id.Session
			b.ssrc = v.nextSSRC()
			v.mu.Lock()
			v.bots[b.ssrc] = b
			v.mu.Unlock()
			ua := v.udp.LocalAddr().(*net.UDPAddr)
			b.sendJSON(2, map[string]any{"ssrc": b.ssrc, "ip": ua.IP.String(), "port": ua.Port, "modes": v.f.o.Modes})
		case 1:
			var sel struct {
				Protocol string `json:"protocol"`
				Data     struct {
					Address string `json:"address"`
					Port    int    `json:"port"`
					Mode    string `json:"mode"`
				} `json:"data"`
			}
			_ = json.Unmarshal(p.D, &sel)
			key := make([]byte, 32)
			_, _ = rand.Read(key)
			var aead cipher.AEAD
			switch sel.Data.Mode {
			case "aead_aes256_gcm_rtpsize":
				blk, _ := aes.NewCipher(key)
				aead, _ = cipher.NewGCM(blk)
			case "aead_xchacha20_poly1305_rtpsize":
				aead, _ = chacha20poly1305.NewX(key)
			}
			if aead == nil || !contains(v.f.o.Modes, sel.Data.Mode) {
				ws.Close(4016, "Unknown encryption mode.")
				return
			}
			b.mu.Lock()
			b.aead, b.mode = aead, sel.Data.Mode
			b.mu.Unlock()
			ints := make([]int, 32)
			for i, k := range key {
				ints[i] = int(k)
			}
			b.sendJSON(4, map[string]any{"mode": sel.Data.Mode, "secret_key": ints, "dave_protocol_version": 1})
			c := v.call(b.guild)
			if c == nil {
				ws.Close(4006, "Session is no longer valid.")
				return
			}
			b.mu.Lock()
			b.call = c
			b.mu.Unlock()
			c.join(b)
		case 3:
			var hb struct {
				T int64 `json:"t"`
			}
			_ = json.Unmarshal(p.D, &hb)
			b.mu.Lock()
			stalled := b.stalled
			b.stalled = false
			b.mu.Unlock()
			if stalled {
				// The next read fails and ends this connection.
				ws.CloseNow()
				continue
			}
			b.sendJSON(6, map[string]any{"t": hb.T})
		case 5:
			var s struct {
				Speaking int `json:"speaking"`
			}
			_ = json.Unmarshal(p.D, &s)
			b.mu.Lock()
			b.speaking = s.Speaking
			b.mu.Unlock()
		case 7:
			var res struct {
				ServerID string `json:"server_id"`
				Session  string `json:"session_id"`
				Token    string `json:"token"`
			}
			_ = json.Unmarshal(p.D, &res)
			v.mu.Lock()
			var old *botConn
			for _, ob := range v.bots {
				if ob.sess == res.Session && ob.guild == res.ServerID {
					old = ob
				}
			}
			v.mu.Unlock()
			if old == nil {
				ws.Close(4006, "Session is no longer valid.")
				return
			}
			old.mu.Lock()
			old.ws, old.speaking = ws, 0
			old.mu.Unlock()
			b, accepted = old, true
			v.f.voiceResumes.Add(1)
			b.sendJSON(9, nil)
		case 23:
			var t struct {
				TransitionID uint16 `json:"transition_id"`
			}
			_ = json.Unmarshal(p.D, &t)
			if c := b.theCall(); c != nil {
				c.transitionReady(BotUserID, t.TransitionID)
			}
		case 31:
			var t struct {
				TransitionID uint16 `json:"transition_id"`
			}
			_ = json.Unmarshal(p.D, &t)
			v.f.invalids.Add(1)
			if c := b.theCall(); c != nil {
				c.invalid(BotUserID, t.TransitionID)
			}
		}
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// readUDP answers address discovery and takes the bot's audio.
func (v *voiceServer) readUDP() {
	buf := make([]byte, 4096)
	for {
		n, from, err := v.udp.ReadFromUDP(buf)
		if err != nil {
			return
		}
		pkt := buf[:n]
		if n == 74 && binary.BigEndian.Uint16(pkt[0:2]) == 1 {
			ssrc := binary.BigEndian.Uint32(pkt[4:8])
			v.mu.Lock()
			b := v.bots[ssrc]
			v.mu.Unlock()
			if b == nil {
				continue
			}
			b.mu.Lock()
			b.addr = from
			b.mu.Unlock()
			resp := make([]byte, 74)
			binary.BigEndian.PutUint16(resp[0:2], 2)
			binary.BigEndian.PutUint16(resp[2:4], 70)
			binary.BigEndian.PutUint32(resp[4:8], ssrc)
			copy(resp[8:72], from.IP.String())
			binary.BigEndian.PutUint16(resp[72:74], uint16(from.Port))
			_, _ = v.udp.WriteToUDP(resp, from)
			continue
		}
		if n < 12+4 {
			continue // keepalive
		}
		ssrc := binary.BigEndian.Uint32(pkt[8:12])
		v.mu.Lock()
		b := v.bots[ssrc]
		v.mu.Unlock()
		if b == nil {
			continue
		}
		frame, err := b.open(pkt)
		if err != nil {
			continue
		}
		b.mu.Lock()
		b.frames++
		c := b.call
		b.mu.Unlock()
		if c != nil {
			c.botAudio(frame)
		}
	}
}
