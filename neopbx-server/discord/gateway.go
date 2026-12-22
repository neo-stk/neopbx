package discord

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// The gateway's opcodes the bot uses
// (docs.discord.com/developers/topics/opcodes-and-status-codes).
const (
	opDispatch       = 0
	opHeartbeat      = 1
	opIdentify       = 2
	opVoiceState     = 4
	opResume         = 6
	opReconnect      = 7
	opInvalidSession = 9
	opHello          = 10
	opHeartbeatACK   = 11
)

// The intents: servers (with their channels) and voice states. Neither is
// privileged, so the bot needs no approval in the developer portal.
const (
	intentGuilds           = 1 << 0
	intentGuildVoiceStates = 1 << 7
	gatewayIntents         = intentGuilds | intentGuildVoiceStates
)

// ErrGatewayClosed: Discord ended the gateway session for a reason that
// another try does not fix (token refused, intents not allowed).
var ErrGatewayClosed = errors.New("discord: the gateway refused the bot")

// fatalClose are the gateway's close codes after which the bot stops:
// 4004 authentication failed, 4010 invalid shard, 4011 sharding required,
// 4012 invalid API version, 4013 invalid intents, 4014 disallowed intents.
var fatalClose = map[websocket.StatusCode]string{
	4004: "the token was refused",
	4010: "invalid shard",
	4011: "sharding required",
	4012: "invalid API version",
	4013: "invalid intents",
	4014: "intents not allowed",
}

// freshClose are close codes after which the session cannot be resumed:
// 4007 invalid sequence, 4009 session timed out.
var freshClose = map[websocket.StatusCode]bool{4007: true, 4009: true}

type gatewayPayload struct {
	Op int             `json:"op"`
	D  json.RawMessage `json:"d,omitempty"`
	S  *int64          `json:"s,omitempty"`
	T  string          `json:"t,omitempty"`
}

// gatewayHandler gets what the gateway receives. The methods run on the
// gateway's reading goroutine one at a time and must not block long.
type gatewayHandler interface {
	dispatch(t string, d json.RawMessage)
	connected(up bool, err error)
}

// gateway is the bot's connection to Discord's gateway: it identifies,
// keeps the heartbeat, resumes after a drop and identifies again when a
// session cannot be resumed.
type gateway struct {
	rest    *REST
	token   string
	handler gatewayHandler
	log     *slog.Logger
	// url is the gateway's address; "" asks the REST API for it.
	url string
	// http makes the connection; nil is the default client.
	http *http.Client

	mu         sync.Mutex
	conn       *websocket.Conn
	sessionID  string
	resumeURL  string
	seq        int64
	hasSeq     bool
	ackPending bool
	// backoff is the wait before the next try after a failed connection.
	backoff time.Duration
}

// run connects and reconnects until ctx ends or Discord refuses the bot
// for good.
func (g *gateway) run(ctx context.Context) error {
	for {
		err := g.session(ctx)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, ErrGatewayClosed) {
			g.handler.connected(false, err)
			return err
		}
		g.handler.connected(false, err)
		g.mu.Lock()
		if g.backoff == 0 {
			g.backoff = time.Second
		} else if g.backoff < time.Minute {
			g.backoff *= 2
		}
		wait := g.backoff + time.Duration(rand.Int64N(int64(time.Second)))
		g.mu.Unlock()
		g.log.Info("the Discord gateway connection dropped; connecting again", "wait", wait.Round(time.Second), "err", err)
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// session runs one websocket connection.
func (g *gateway) session(ctx context.Context) error {
	g.mu.Lock()
	addr := g.resumeURL
	resuming := g.sessionID != "" && addr != ""
	g.mu.Unlock()
	if !resuming {
		addr = g.url
		if addr == "" {
			u, err := g.rest.GatewayURL(ctx)
			if err != nil {
				if errors.Is(err, ErrTokenRefused) {
					return fmt.Errorf("%w: %v", ErrGatewayClosed, err)
				}
				return err
			}
			addr = u
		}
	}
	u, err := url.Parse(addr)
	if err != nil {
		return err
	}
	q := u.Query()
	q.Set("v", "10")
	q.Set("encoding", "json")
	u.RawQuery = q.Encode()
	dctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	conn, _, err := websocket.Dial(dctx, u.String(), &websocket.DialOptions{HTTPClient: g.http})
	cancel()
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnreachable, err)
	}
	conn.SetReadLimit(64 << 20)
	defer conn.CloseNow()
	sctx, stop := context.WithCancel(ctx)
	defer stop()

	// Hello comes first and names the heartbeat interval.
	var hello struct {
		HeartbeatInterval float64 `json:"heartbeat_interval"`
	}
	p, err := g.read(sctx, conn)
	if err != nil {
		return err
	}
	if p.Op != opHello || json.Unmarshal(p.D, &hello) != nil || hello.HeartbeatInterval <= 0 {
		return errors.New("discord: the gateway did not say hello")
	}
	g.mu.Lock()
	g.conn = conn
	g.ackPending = false
	g.mu.Unlock()
	defer func() {
		g.mu.Lock()
		if g.conn == conn {
			g.conn = nil
		}
		g.mu.Unlock()
	}()

	if resuming {
		g.mu.Lock()
		d := map[string]any{"token": g.token, "session_id": g.sessionID, "seq": g.seq}
		g.mu.Unlock()
		if err := g.write(sctx, conn, opResume, d); err != nil {
			return err
		}
	} else if err := g.identify(sctx, conn); err != nil {
		return err
	}

	interval := time.Duration(hello.HeartbeatInterval * float64(time.Millisecond))
	beatErr := make(chan error, 1)
	go func() { beatErr <- g.heartbeat(sctx, conn, interval) }()

	for {
		p, err := g.read(sctx, conn)
		if err != nil {
			select {
			case herr := <-beatErr:
				if herr != nil {
					return herr
				}
			default:
			}
			return err
		}
		if p.S != nil {
			g.mu.Lock()
			g.seq, g.hasSeq = *p.S, true
			g.mu.Unlock()
		}
		switch p.Op {
		case opDispatch:
			switch p.T {
			case "READY":
				var r struct {
					SessionID string `json:"session_id"`
					ResumeURL string `json:"resume_gateway_url"`
				}
				_ = json.Unmarshal(p.D, &r)
				g.mu.Lock()
				g.sessionID, g.resumeURL, g.backoff = r.SessionID, r.ResumeURL, 0
				g.mu.Unlock()
				g.handler.connected(true, nil)
			case "RESUMED":
				g.mu.Lock()
				g.backoff = 0
				g.mu.Unlock()
				g.handler.connected(true, nil)
			}
			g.handler.dispatch(p.T, p.D)
		case opHeartbeat:
			if err := g.beat(sctx, conn); err != nil {
				return err
			}
		case opHeartbeatACK:
			g.mu.Lock()
			g.ackPending = false
			g.mu.Unlock()
		case opReconnect:
			conn.Close(4000, "reconnect")
			return errors.New("discord: the gateway asked to reconnect")
		case opInvalidSession:
			var resumable bool
			_ = json.Unmarshal(p.D, &resumable)
			if !resumable {
				g.forget()
			}
			conn.Close(4000, "invalid session")
			return errors.New("discord: the gateway session is no longer valid")
		}
	}
}

func (g *gateway) identify(ctx context.Context, conn *websocket.Conn) error {
	return g.write(ctx, conn, opIdentify, map[string]any{
		"token":      g.token,
		"intents":    gatewayIntents,
		"properties": map[string]string{"os": "linux", "browser": "neopbx", "device": "neopbx"},
	})
}

// forget drops the session so the next connection identifies again.
func (g *gateway) forget() {
	g.mu.Lock()
	g.sessionID, g.resumeURL, g.seq, g.hasSeq = "", "", 0, false
	g.mu.Unlock()
}

func (g *gateway) heartbeat(ctx context.Context, conn *websocket.Conn, interval time.Duration) error {
	// The first beat waits a random part of the interval, as Discord asks.
	first := time.Duration(rand.Float64() * float64(interval))
	t := time.NewTimer(first)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
		g.mu.Lock()
		zombie := g.ackPending
		g.mu.Unlock()
		if zombie {
			// No acknowledgement since the last beat: the connection is
			// dead although the socket is open.
			conn.Close(4000, "no heartbeat ack")
			return errors.New("discord: the gateway stopped answering heartbeats")
		}
		if err := g.beat(ctx, conn); err != nil {
			return err
		}
		t.Reset(interval)
	}
}

func (g *gateway) beat(ctx context.Context, conn *websocket.Conn) error {
	g.mu.Lock()
	var d any
	if g.hasSeq {
		d = g.seq
	}
	g.ackPending = true
	g.mu.Unlock()
	return g.write(ctx, conn, opHeartbeat, d)
}

func (g *gateway) read(ctx context.Context, conn *websocket.Conn) (gatewayPayload, error) {
	_, data, err := conn.Read(ctx)
	if err != nil {
		code := websocket.CloseStatus(err)
		if reason, ok := fatalClose[code]; ok {
			g.forget()
			return gatewayPayload{}, fmt.Errorf("%w: %s (%d)", ErrGatewayClosed, reason, code)
		}
		if freshClose[code] {
			g.forget()
		}
		return gatewayPayload{}, err
	}
	var p gatewayPayload
	if err := json.Unmarshal(data, &p); err != nil {
		return gatewayPayload{}, err
	}
	return p, nil
}

func (g *gateway) write(ctx context.Context, conn *websocket.Conn, op int, d any) error {
	data, err := json.Marshal(map[string]any{"op": op, "d": d})
	if err != nil {
		return err
	}
	wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return conn.Write(wctx, websocket.MessageText, data)
}

// send writes a payload on the current connection.
func (g *gateway) send(ctx context.Context, op int, d any) error {
	g.mu.Lock()
	conn := g.conn
	g.mu.Unlock()
	if conn == nil {
		return fmt.Errorf("%w: the gateway is not connected", ErrUnreachable)
	}
	return g.write(ctx, conn, op, d)
}

// voiceState asks to join a voice channel of a server, or to leave the
// server's voice when channel is "".
func (g *gateway) voiceState(ctx context.Context, guild, channel string) error {
	var ch any
	if channel != "" {
		ch = channel
	}
	return g.send(ctx, opVoiceState, map[string]any{"guild_id": guild, "channel_id": ch, "self_mute": false, "self_deaf": false})
}

// close ends the current connection without a resume.
func (g *gateway) close() {
	g.mu.Lock()
	conn := g.conn
	g.mu.Unlock()
	if conn != nil {
		conn.Close(websocket.StatusNormalClosure, "")
	}
}

// voiceEndpoint makes the voice gateway's address of a VOICE_SERVER_UPDATE
// endpoint, which comes without a scheme.
func voiceEndpoint(endpoint string) string {
	if strings.Contains(endpoint, "://") {
		return endpoint
	}
	return "wss://" + endpoint
}
