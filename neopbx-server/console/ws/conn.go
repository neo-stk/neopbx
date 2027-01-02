package ws

import (
	"context"
	"errors"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"
)

// Close codes the server's sockets use besides the service's own.
const (
	// CloseNormal is a normal end (1000).
	CloseNormal = 1000
	// CloseInvalidPayload is a text message that is not UTF-8 (1007).
	CloseInvalidPayload = 1007
	// CloseTooBig is a message over the socket's limit (1009).
	CloseTooBig = 1009
)

// DefaultMaxPayload is the largest message a socket takes when its
// handler set no limit: 1 MiB.
const DefaultMaxPayload = 1 << 20

// sendQueue and sendQueueBytes bound what may wait for a client that does
// not read: 1,024 messages and 16 MiB, one message of any size when
// nothing else waits. A client that lets more pile up is closed.
const (
	sendQueue      = 1024
	sendQueueBytes = 16 << 20
)

// writeTimeout is how long one message may take to go out.
const writeTimeout = 30 * time.Second

// ErrTooBig is returned by Read for a message over the limit. The socket is
// then being closed with 1009 and no reason.
var ErrTooBig = errors.New("ws: message over the size limit")

// ErrInvalidText is returned by Read for a text message that is not UTF-8.
// The socket is then being closed with 1007 and no reason.
var ErrInvalidText = errors.New("ws: text message that is not UTF-8")

// Conn is an accepted socket. Messages go out in the order they were
// given, through a queue, so a client that reads slowly holds up nobody
// else. Every goroutine of the socket ends when it ends.
type Conn struct {
	ws     *websocket.Conn
	server context.Context
	ctx    context.Context
	cancel context.CancelFunc
	// reads end only once the writer is done: a read ended with the
	// server's context would drop the socket before its close goes out
	readCtx    context.Context
	readCancel context.CancelFunc
	// stopCode and stopReason are the close the client gets when the server
	// stops: going away (1001) unless the handler named another (SetStopClose)
	stopCode   int
	stopReason string
	out        chan outgoing
	maxPayload int64
	protocol   string

	// silent is set when Heartbeat gave up on the peer
	silent atomic.Bool

	// reg and session are where Rest finds the other sockets of the phone
	// app; turned and checked wake the pings (rest.go)
	reg     *Registry
	session string
	resting atomic.Bool
	turned  chan struct{}
	checked chan struct{}

	mu      sync.Mutex
	closing bool
	// queued is the bytes of the messages in out
	queued int
	// ended is closed when the writer is done and the connection is gone.
	ended chan struct{}
	// room is signalled when a message has left the queue (SendWait)
	room chan struct{}
	wg   sync.WaitGroup
}

// outgoing is one message, or a close when isClose is set.
type outgoing struct {
	typ     websocket.MessageType
	data    []byte
	isClose bool
	code    int
	reason  string
}

func newConn(parent context.Context, c *websocket.Conn, maxPayload int64, protocol string) *Conn {
	if maxPayload <= 0 {
		maxPayload = DefaultMaxPayload
	}
	c.SetReadLimit(-1)
	ctx, cancel := context.WithCancel(parent)
	readCtx, readCancel := context.WithCancel(context.Background())
	conn := &Conn{
		ws: c, server: parent, ctx: ctx, cancel: cancel, readCtx: readCtx, readCancel: readCancel,
		out:        make(chan outgoing, sendQueue),
		maxPayload: maxPayload, protocol: protocol, ended: make(chan struct{}),
		room: make(chan struct{}, 1), turned: make(chan struct{}, 1), checked: make(chan struct{}, 1),
	}
	conn.wg.Add(1)
	go conn.writer()
	return conn
}

// ServerStopping reports whether the socket ends because the server
// stops, for a handler whose other side should outlive the server (the
// web caller's connection to the SIP keeper, #2016).
func (c *Conn) ServerStopping() bool { return c.server.Err() != nil }

// ServerDone is closed when the server stops.
func (c *Conn) ServerDone() <-chan struct{} { return c.server.Done() }

// Context ends when the socket ends or the server stops.
func (c *Conn) Context() context.Context { return c.ctx }

// Subprotocol is the subprotocol the handshake named, "" for none.
func (c *Conn) Subprotocol() string { return c.protocol }

// writer sends what the queue holds until a close goes out, the socket
// fails, or the server stops.
func (c *Conn) writer() {
	defer c.wg.Done()
	defer close(c.ended)
	defer c.readCancel()
	defer c.cancel()
	for {
		select {
		case m := <-c.out:
			if m.isClose {
				_ = c.ws.Close(websocket.StatusCode(m.code), m.reason)
				return
			}
			c.mu.Lock()
			c.queued -= len(m.data)
			c.mu.Unlock()
			select {
			case c.room <- struct{}{}:
			default:
			}
			ctx, cancel := context.WithTimeout(c.ctx, writeTimeout)
			err := c.ws.Write(ctx, m.typ, m.data)
			cancel()
			if err != nil {
				_ = c.ws.CloseNow()
				return
			}
		case <-c.ctx.Done():
			if c.server.Err() != nil {
				c.goingAway()
				return
			}
			_ = c.ws.CloseNow()
			return
		}
	}
}

// SendText queues a text message. On a socket that is not open (closing or
// ended) it does nothing.
func (c *Conn) SendText(text string) { c.send(websocket.MessageText, []byte(text)) }

// Send queues a message of the given kind, like SendText.
func (c *Conn) Send(binary bool, data []byte) {
	typ := websocket.MessageText
	if binary {
		typ = websocket.MessageBinary
	}
	c.send(typ, data)
}

func (c *Conn) send(typ websocket.MessageType, data []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.openLocked() || c.queueLocked(typ, data) {
		return
	}
	// The client has not read for a long time: give up on it.
	c.closing = true
	c.cancel()
}

// SendWait queues a message like Send, but waits for room when the queue
// is full instead of giving up on the client. It is for a socket that
// carries the messages of one other connection, which is then not read
// until the client has caught up. A client that stops reading still
// ends: a message that cannot go out within writeTimeout drops the
// connection. It returns false when the socket is not open.
func (c *Conn) SendWait(binary bool, data []byte) bool {
	typ := websocket.MessageText
	if binary {
		typ = websocket.MessageBinary
	}
	for {
		c.mu.Lock()
		if !c.openLocked() {
			c.mu.Unlock()
			return false
		}
		queued := c.queueLocked(typ, data)
		c.mu.Unlock()
		if queued {
			return true
		}
		select {
		case <-c.room:
		case <-c.ctx.Done():
		}
	}
}

// queueLocked puts a message into the queue when it has room for it.
func (c *Conn) queueLocked(typ websocket.MessageType, data []byte) bool {
	if c.queued > 0 && c.queued+len(data) > sendQueueBytes {
		return false
	}
	select {
	case c.out <- outgoing{typ: typ, data: data}:
		c.queued += len(data)
		return true
	default:
		return false
	}
}

// Open reports whether the socket can still take messages: it is not
// closing and has not ended.
func (c *Conn) Open() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.openLocked()
}

func (c *Conn) openLocked() bool { return !c.closing && c.ctx.Err() == nil }

// Close starts the closing handshake with a code and a reason, after the
// messages already queued. On a socket that is not open (a second Close,
// or one that ended) it does nothing.
func (c *Conn) Close(code int, reason string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.openLocked() {
		return
	}
	c.closing = true
	select {
	case c.out <- outgoing{isClose: true, code: code, reason: reason}:
	default:
		c.cancel()
	}
}

// SetStopClose names the close the client gets when the server stops,
// instead of going away (1001): the SIP socket says when the SIP keeper
// holds the client's connection to the phone system (#2311).
func (c *Conn) SetStopClose(code int, reason string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stopCode, c.stopReason = code, reason
}

// goingAwayWait is how long a socket waits for its client to answer the
// close when the server stops: the server's stop waits for every socket.
const goingAwayWait = 500 * time.Millisecond

// goingAway tells the client that the server stops (1001): the desktop and
// phone apps then reconnect within half a second and keep the phone ready,
// as after a restart, instead of taking it for a lost network (#2311). A
// client that does not answer the close within goingAwayWait is dropped:
// its read ends, and with it the connection.
func (c *Conn) goingAway() {
	c.mu.Lock()
	code, reason := websocket.StatusCode(c.stopCode), c.stopReason
	c.mu.Unlock()
	if code == 0 {
		code, reason = websocket.StatusGoingAway, "the server stops"
	}
	done := make(chan struct{})
	go func() {
		_ = c.ws.Close(code, reason)
		close(done)
	}()
	select {
	case <-done:
		return
	case <-time.After(goingAwayWait):
	}
	c.readCancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		_ = c.ws.CloseNow()
	}
}

// CloseNow ends the socket without a closing handshake.
func (c *Conn) CloseNow() {
	c.mu.Lock()
	c.closing = true
	c.mu.Unlock()
	c.cancel()
}

// Read returns the next message: whether it is binary, and its bytes. A
// message over the socket's limit is ErrTooBig and a text message that is
// not UTF-8 is ErrInvalidText; the socket is then closed (1009, 1007). Any
// other error means the socket has ended: the client closed it
// (CloseStatus tells the code), the connection broke, or the server
// stops.
func (c *Conn) Read() (binary bool, data []byte, err error) {
	return c.ReadLimit(c.maxPayload)
}

func (c *Conn) ReadLimit(limit int64) (binary bool, data []byte, err error) {
	limit = min(c.maxPayload, max(0, limit))
	typ, r, err := c.ws.Reader(c.readCtx)
	if err != nil {
		return false, nil, err
	}
	data, err = io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return false, nil, err
	}
	if int64(len(data)) > limit {
		c.Close(CloseTooBig, "")
		return false, nil, ErrTooBig
	}
	if typ == websocket.MessageText && !utf8.Valid(data) {
		c.Close(CloseInvalidPayload, "")
		return false, nil, ErrInvalidText
	}
	return typ == websocket.MessageBinary, data, nil
}

// Discard reads and drops every message until the socket ends: control
// frames are still answered and the size limit still applies. It returns
// how the socket ended.
func (c *Conn) Discard() error {
	for {
		if _, _, err := c.Read(); err != nil {
			return err
		}
	}
}

// KeepAlive sends a ping every interval until the socket ends. A missing
// answer is not acted on; Heartbeat drops such a peer.
func (c *Conn) KeepAlive(interval time.Duration) { c.ping(interval, interval, false) }

// Heartbeat sends a ping every interval until the socket ends, like
// KeepAlive, and drops the connection when two pings in a row got no
// answer within an interval each: a peer that is gone ends after two to
// three intervals, not when TCP gives up. The socket must be read
// meanwhile, since the answers arrive through Read.
func (c *Conn) Heartbeat(interval time.Duration) { c.ping(interval, interval, true) }

// HeartbeatFrom is Heartbeat with its first ping after first.
func (c *Conn) HeartbeatFrom(first, interval time.Duration) { c.ping(first, interval, true) }

// HeartbeatLost reports whether Heartbeat dropped the connection: the
// peer went quiet, it did not leave.
func (c *Conn) HeartbeatLost() bool { return c.silent.Load() }

func (c *Conn) ping(first, interval time.Duration, drop bool) {
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		t := time.NewTicker(first)
		defer t.Stop()
		missed, resting := 0, false
		for {
			select {
			case <-t.C:
				if first != interval {
					first = interval
					t.Reset(interval)
				}
			case <-c.turned:
				if on := c.resting.Load(); on != resting {
					resting, first = on, interval
					t.Reset(pause(interval, on))
				}
				continue
			case <-c.checked:
				if !c.resting.Load() {
					continue
				}
				// Also when turned is still to be read
				resting, first = true, interval
				t.Reset(pause(interval, true))
			case <-c.ctx.Done():
				return
			}
			// A resting app is asked once more at once, not a minute later
			for again := true; again; again = resting && missed > 0 {
				ctx, cancel := context.WithTimeout(c.ctx, interval)
				err := c.ws.Ping(ctx)
				cancel()
				switch {
				case err == nil:
					missed = 0
				case c.ctx.Err() != nil:
					return
				default:
					if missed++; drop && missed >= 2 {
						c.silent.Store(true)
						c.CloseNow()
						return
					}
				}
			}
		}
	}()
}

// Wait ends the socket's goroutines: it lets a closing handshake the
// server started finish (the library gives it at most ten seconds), then
// drops the connection. Handlers call it before they return.
func (c *Conn) Wait() {
	c.mu.Lock()
	closing := c.closing
	c.mu.Unlock()
	if closing {
		select {
		case <-c.ended:
		case <-time.After(15 * time.Second):
		}
	}
	c.cancel()
	c.wg.Wait()
}

// CloseStatus is the code of the close frame the client sent, or -1 when
// err is not one.
func CloseStatus(err error) int {
	return int(websocket.CloseStatus(err))
}

// ProtocolError reports whether a socket ended by err broke the protocol
// or a limit: a message over the limit, text that is not UTF-8, a frame
// that could not be read. A close frame, the connection going away and the
// server stopping are not errors.
func ProtocolError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrTooBig) || errors.Is(err, ErrInvalidText) {
		return true
	}
	if websocket.CloseStatus(err) != -1 {
		return false
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, net.ErrClosed) ||
		errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return false
	}
	return true
}
