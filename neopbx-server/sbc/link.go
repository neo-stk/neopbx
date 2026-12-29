package sbc

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/quic-go/quic-go"
)

type PendingLink interface {
	RemoteAddr() net.Addr
	ReadHello() (Frame, error)
	Activate() Link
	Close(reason string) error
}

// Link is one tunnel between a gateway and the server, over QUIC or a
// WebSocket. Frames are reliable and in order; media is not (a QUIC
// datagram, or a frame on the WebSocket); streams carry provisioning
// connections. The gateway opens streams, the server accepts them.
type Link interface {
	// Transport is "quic" or "websocket".
	Transport() string
	RemoteAddr() net.Addr
	ReadFrame() (Frame, error)
	// WriteFrame may be called from many goroutines.
	WriteFrame(Frame) error
	SendMedia(datagram []byte) error
	ReadMedia(ctx context.Context) ([]byte, error)
	OpenStream(ctx context.Context, kind byte) (net.Conn, error)
	AcceptStream(ctx context.Context) (byte, net.Conn, error)
	// Close ends the link; a reason goes to the other end, whose ReadFrame
	// returns it as an EndedError.
	Close(reason string) error
	// Done is closed when the link has ended.
	Done() <-chan struct{}
	// Heard counts what came from the other end, whatever it was: while it
	// stands still, nothing comes.
	Heard() uint64
}

// EndedError is a link the other end closed with a reason.
type EndedError struct{ Reason string }

func (e EndedError) Error() string { return "the other end closed the tunnel: " + e.Reason }

// ReasonStopping is the goodbye of a server that stops.
const ReasonStopping = "server_stopping"

// ReasonUnknownGateway refuses a gateway whose secret no site has: its site was
// deleted or paired anew. Nothing else is refused so, since the gateway forgets the
// site's emergency line then.
const ReasonUnknownGateway = "site_auth_failed"

// goodbyeLimit is how long the WebSocket gets to take the reason.
const goodbyeLimit = time.Second

// The timeouts of the QUIC tunnel: a keep-alive every 10 seconds keeps
// NAT bindings open, and 30 seconds of silence end the link.
const (
	quicKeepAlive = 10 * time.Second
	quicIdle      = 30 * time.Second
)

// QUICConfig is the QUIC configuration of both ends.
func QUICConfig() *quic.Config {
	return &quic.Config{
		EnableDatagrams:      true,
		KeepAlivePeriod:      quicKeepAlive,
		MaxIdleTimeout:       quicIdle,
		HandshakeIdleTimeout: 5 * time.Second,
	}
}

type quicLink struct {
	conn    *quic.Conn
	control *quic.Stream
	reader  *bufio.Reader
	wmu     sync.Mutex
}

// DialQUIC opens the tunnel over QUIC and its control stream.
func DialQUIC(ctx context.Context, addr string, tlsConf *tls.Config) (Link, error) {
	tc := tlsConf.Clone()
	tc.NextProtos = []string{ALPN}
	tc.MinVersion = tls.VersionTLS13
	conn, err := quic.DialAddr(ctx, addr, tc, QUICConfig())
	if err != nil {
		return nil, err
	}
	st, err := conn.OpenStreamSync(ctx)
	if err != nil {
		conn.CloseWithError(0, "")
		return nil, err
	}
	if _, err := st.Write([]byte{KindControl}); err != nil {
		conn.CloseWithError(0, "")
		return nil, err
	}
	return &quicLink{conn: conn, control: st, reader: bufio.NewReader(st)}, nil
}

// AcceptQUIC takes a QUIC connection of a gateway and waits for its
// control stream.
func AcceptQUIC(ctx context.Context, conn *quic.Conn) (PendingLink, error) {
	st, err := conn.AcceptStream(ctx)
	if err != nil {
		return nil, err
	}
	var kind [1]byte
	if _, err := io.ReadFull(st, kind[:]); err != nil || kind[0] != KindControl {
		conn.CloseWithError(1, "control stream expected")
		return nil, errors.New("sbc: the first stream is not the control stream")
	}
	return &quicLink{conn: conn, control: st, reader: bufio.NewReader(st)}, nil
}

func (l *quicLink) Transport() string         { return "quic" }
func (l *quicLink) RemoteAddr() net.Addr      { return l.conn.RemoteAddr() }
func (l *quicLink) Done() <-chan struct{}     { return l.conn.Context().Done() }
func (l *quicLink) ReadHello() (Frame, error) { return ReadFrame(l.reader, MaxHello) }
func (l *quicLink) Activate() Link            { return l }
func (l *quicLink) Heard() uint64             { return l.conn.ConnectionStats().PacketsReceived }

func (l *quicLink) ReadFrame() (Frame, error) {
	f, err := ReadFrame(l.reader, MaxFrame)
	var ended *quic.ApplicationError
	if errors.As(err, &ended) && ended.Remote && ended.ErrorMessage != "" {
		return f, EndedError{ended.ErrorMessage}
	}
	return f, err
}

func (l *quicLink) WriteFrame(f Frame) error {
	l.wmu.Lock()
	defer l.wmu.Unlock()
	return WriteFrame(l.control, f)
}

func (l *quicLink) SendMedia(d []byte) error {
	err := l.conn.SendDatagram(d)
	var tooLarge *quic.DatagramTooLargeError
	if errors.As(err, &tooLarge) {
		return nil // dropped, as a router drops a packet that is too big
	}
	return err
}

func (l *quicLink) ReadMedia(ctx context.Context) ([]byte, error) { return l.conn.ReceiveDatagram(ctx) }

func (l *quicLink) OpenStream(ctx context.Context, kind byte) (net.Conn, error) {
	st, err := l.conn.OpenStreamSync(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := st.Write([]byte{kind}); err != nil {
		st.CancelRead(0)
		st.Close()
		return nil, err
	}
	return &quicStreamConn{Stream: st, local: l.conn.LocalAddr(), remote: l.conn.RemoteAddr()}, nil
}

func (l *quicLink) AcceptStream(ctx context.Context) (byte, net.Conn, error) {
	st, err := l.conn.AcceptStream(ctx)
	if err != nil {
		return 0, nil, err
	}
	var kind [1]byte
	if _, err := io.ReadFull(st, kind[:]); err != nil {
		st.CancelRead(0)
		st.Close()
		return 0, nil, err
	}
	return kind[0], &quicStreamConn{Stream: st, local: l.conn.LocalAddr(), remote: l.conn.RemoteAddr()}, nil
}

func (l *quicLink) Close(reason string) error { return l.conn.CloseWithError(0, reason) }

// quicStreamConn is a QUIC stream as a net.Conn. Close ends both
// directions.
type quicStreamConn struct {
	*quic.Stream
	local, remote net.Addr
}

func (c *quicStreamConn) LocalAddr() net.Addr  { return c.local }
func (c *quicStreamConn) RemoteAddr() net.Addr { return c.remote }
func (c *quicStreamConn) Close() error {
	c.Stream.CancelRead(0)
	return c.Stream.Close()
}

// MessageConn is a WebSocket as the link needs it: whole binary messages.
type MessageConn interface {
	ReadMessage(limit int64) ([]byte, error)
	WriteMessage([]byte) error
	Close() error
	RemoteAddr() net.Addr
}

type pendingWS struct{ MessageConn }

func AcceptWSLink(conn MessageConn) PendingLink { return pendingWS{conn} }

func (pending pendingWS) ReadHello() (Frame, error) {
	msg, err := pending.ReadMessage(MaxHello + 4)
	if err != nil {
		return Frame{}, err
	}
	return DecodeFrame(msg)
}

func (pending pendingWS) Activate() Link { return NewWSLink(pending.MessageConn) }
func (pending pendingWS) Close(reason string) error {
	sayWhy(pending.MessageConn, reason)
	return pending.MessageConn.Close()
}

// sayWhy tells the other end of a WebSocket why it ends.
func sayWhy(c MessageConn, reason string) {
	if reason == "" {
		return
	}
	said := make(chan struct{})
	go func() {
		defer close(said)
		_ = c.WriteMessage(EncodeFrame(Frame{Type: FrameEnd, Body: []byte(reason)}))
	}()
	select {
	case <-said:
	case <-time.After(goodbyeLimit):
	}
}

// wsLink carries frames, media and streams over one WebSocket.
type wsLink struct {
	conn MessageConn

	frames chan Frame
	media  chan []byte
	accept chan wsAccepted

	// one for each stream that this end has not closed: those it opened and
	// those of the other end
	open, taken chan struct{}

	refusing chan struct{} // one for each refusal on its way
	heard    atomic.Uint64
	held     atomic.Int64 // bytes of all streams, received and not read

	mu      sync.Mutex
	streams map[uint32]*wsStream
	nextID  uint32
	err     error
	done    chan struct{}
	once    sync.Once
	wmu     sync.Mutex
}

type wsAccepted struct {
	kind byte
	s    *wsStream
}

// NewWSLink runs the link over a WebSocket. Only the gateway opens
// streams, so one counter numbers them.
func NewWSLink(conn MessageConn) Link {
	l := &wsLink{
		conn: conn, frames: make(chan Frame, 64), media: make(chan []byte, 256), accept: make(chan wsAccepted, 2*linkStreams),
		open: make(chan struct{}, linkStreams), taken: make(chan struct{}, 2*linkStreams), refusing: make(chan struct{}, linkStreams),
		streams: map[uint32]*wsStream{}, done: make(chan struct{}),
	}
	go l.readLoop()
	return l
}

func (l *wsLink) Transport() string     { return "websocket" }
func (l *wsLink) RemoteAddr() net.Addr  { return l.conn.RemoteAddr() }
func (l *wsLink) Done() <-chan struct{} { return l.done }
func (l *wsLink) Heard() uint64         { return l.heard.Load() }

func (l *wsLink) fail(err error) {
	l.once.Do(func() {
		l.mu.Lock()
		l.err = err
		streams := l.streams
		l.streams = map[uint32]*wsStream{}
		l.mu.Unlock()
		for _, s := range streams {
			s.closeRemote()
		}
		close(l.done)
		l.conn.Close()
	})
}

func (l *wsLink) readLoop() {
	for {
		msg, err := l.conn.ReadMessage(MaxFrame + 4)
		if err != nil {
			l.fail(err)
			return
		}
		l.heard.Add(1)
		f, err := DecodeFrame(msg)
		if err != nil {
			l.fail(err)
			return
		}
		switch f.Type {
		case FrameEnd:
			l.fail(EndedError{string(f.Body[:min(len(f.Body), 64)])})
			return
		case FrameMedia:
			select {
			case l.media <- f.Body:
			default: // a reader that falls behind loses audio, not the link
			}
		case FrameStreamOpen, FrameStreamData, FrameStreamClose, FrameStreamWindow:
			l.streamFrame(f)
		default:
			select {
			case l.frames <- f:
			case <-l.done:
				return
			}
		}
	}
}

// streamFrame takes a frame of a stream. It runs in the read loop, which also
// carries the site's SIP and audio, so it never waits for a stream's reader or
// for the tunnel to take a frame.
func (l *wsLink) streamFrame(f Frame) {
	if len(f.Body) < 4 {
		return
	}
	id := binary.BigEndian.Uint32(f.Body)
	rest := f.Body[4:]
	l.mu.Lock()
	s := l.streams[id]
	l.mu.Unlock()
	switch f.Type {
	case FrameStreamOpen:
		if s != nil || len(rest) != 1 {
			return
		}
		select {
		case l.taken <- struct{}{}:
		default:
			l.refuse(id)
			return
		}
		s = newWSStream(l, id, l.taken)
		l.mu.Lock()
		l.streams[id] = s
		l.mu.Unlock()
		select {
		case l.accept <- wsAccepted{kind: rest[0], s: s}:
		default: // only while closed ones wait there too
			go s.Close()
		}
	case FrameStreamData:
		if s != nil && !s.deliver(rest) {
			l.mu.Lock()
			delete(l.streams, id)
			l.mu.Unlock()
			go s.Close()
		}
	case FrameStreamWindow:
		if s != nil && len(rest) == 4 {
			s.credit(binary.BigEndian.Uint32(rest))
		}
	case FrameStreamClose:
		if s != nil {
			s.closeRemote()
			l.mu.Lock()
			delete(l.streams, id)
			l.mu.Unlock()
		}
	}
}

// refuse closes a stream of the other end that this one has no room for. When
// the other end takes no frames either, the stream is only forgotten.
func (l *wsLink) refuse(id uint32) {
	select {
	case l.refusing <- struct{}{}:
	default:
		return
	}
	go func() {
		_ = l.closeFrame(id)
		<-l.refusing
	}()
}

func (l *wsLink) closeFrame(id uint32) error {
	return l.WriteFrame(Frame{Type: FrameStreamClose, Body: binary.BigEndian.AppendUint32(nil, id)})
}

func (l *wsLink) ReadFrame() (Frame, error) {
	select {
	case f := <-l.frames:
		return f, nil
	case <-l.done:
		select {
		case f := <-l.frames:
			return f, nil
		default:
		}
		l.mu.Lock()
		defer l.mu.Unlock()
		if l.err == nil {
			return Frame{}, net.ErrClosed
		}
		return Frame{}, l.err
	}
}

func (l *wsLink) WriteFrame(f Frame) error {
	if len(f.Body) > MaxFrame {
		return ErrFrameTooLarge
	}
	select {
	case <-l.done:
		return net.ErrClosed
	default:
	}
	l.wmu.Lock()
	defer l.wmu.Unlock()
	return l.conn.WriteMessage(EncodeFrame(f))
}

func (l *wsLink) SendMedia(d []byte) error { return l.WriteFrame(Frame{Type: FrameMedia, Body: d}) }

func (l *wsLink) ReadMedia(ctx context.Context) ([]byte, error) {
	select {
	case d := <-l.media:
		return d, nil
	case <-l.done:
		return nil, net.ErrClosed
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// OpenStream waits for its turn while linkStreams are open, as QUIC does.
func (l *wsLink) OpenStream(ctx context.Context, kind byte) (net.Conn, error) {
	select {
	case l.open <- struct{}{}:
	case <-l.done:
		return nil, net.ErrClosed
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	l.mu.Lock()
	l.nextID++
	id := l.nextID
	s := newWSStream(l, id, l.open)
	l.streams[id] = s
	l.mu.Unlock()
	body := make([]byte, 5)
	binary.BigEndian.PutUint32(body, id)
	body[4] = kind
	if err := l.WriteFrame(Frame{Type: FrameStreamOpen, Body: body}); err != nil {
		return nil, err
	}
	if err := s.grant(streamWindow); err != nil {
		return nil, err
	}
	return s, nil
}

func (l *wsLink) AcceptStream(ctx context.Context) (byte, net.Conn, error) {
	select {
	case a := <-l.accept:
		if err := a.s.grant(streamWindow); err != nil {
			return 0, nil, err
		}
		return a.kind, a.s, nil
	case <-l.done:
		return 0, nil, net.ErrClosed
	case <-ctx.Done():
		return 0, nil, ctx.Err()
	}
}

func (l *wsLink) Close(reason string) error {
	select {
	case <-l.done:
	default:
		sayWhy(l.conn, reason)
	}
	l.fail(net.ErrClosed)
	return nil
}

// The room of a stream on the WebSocket. Its reader grants streamWindow bytes
// at the start and more as it reads, and the writer waits for them, so a slow
// reader holds up only its own stream. The other end may be from before the
// grants and send on: what is over streamMost ends the stream.
//
// All streams of a link share linkMost, so what nobody reads stays small
// beside the site's calls. An end opens at most linkStreams at once. The other
// takes twice as many, as it closes its side of each a moment later.
const (
	streamWindow = 256 << 10
	streamMost   = 4 << 20
	linkMost     = 16 << 20
	linkStreams  = 256
)

// wsStream is a stream on the WebSocket link as a net.Conn.
type wsStream struct {
	l    *wsLink
	id   uint32
	slot chan struct{} // gives its place back when it closes

	mu      sync.Mutex
	changed *sync.Cond // any change of what follows
	in      []byte     // received and not read
	read    uint32     // read since the last grant
	granted bool       // the other end grants room: sent stays under room
	sent    uint64
	room    uint64
	closed  bool // by this end
	remote  bool // by the other end, or with the link
	rd, wd  streamDeadline
}

func newWSStream(l *wsLink, id uint32, slot chan struct{}) *wsStream {
	s := &wsStream{l: l, id: id, slot: slot}
	s.changed = sync.NewCond(&s.mu)
	return s
}

// deliver keeps what arrived for the reader; false when it is more than the
// stream or all of the link may hold.
func (s *wsStream) deliver(b []byte) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return true
	}
	if len(s.in)+len(b) > streamMost {
		return false
	}
	if s.l.held.Add(int64(len(b))) > linkMost {
		s.l.held.Add(-int64(len(b)))
		return false
	}
	s.in = append(s.in, b...)
	s.changed.Broadcast()
	return true
}

// credit takes a grant of the other end.
func (s *wsStream) credit(n uint32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.granted = true
	s.room += uint64(n)
	s.changed.Broadcast()
}

// grant tells the other end how much more it may send.
func (s *wsStream) grant(n uint32) error {
	body := make([]byte, 8)
	binary.BigEndian.PutUint32(body, s.id)
	binary.BigEndian.PutUint32(body[4:], n)
	return s.l.WriteFrame(Frame{Type: FrameStreamWindow, Body: body})
}

func (s *wsStream) closeRemote() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.remote = true
	s.changed.Broadcast()
}

func (s *wsStream) Read(p []byte) (int, error) {
	s.mu.Lock()
	for len(s.in) == 0 || s.closed {
		var err error
		switch {
		case s.closed:
			err = net.ErrClosed
		case s.remote:
			err = io.EOF
		case s.rd.over:
			err = timeoutError{}
		default:
			s.changed.Wait()
			continue
		}
		s.mu.Unlock()
		return 0, err
	}
	n := copy(p, s.in)
	s.l.held.Add(-int64(n))
	s.in = s.in[n:]
	if len(s.in) == 0 {
		s.in = nil
	}
	s.read += uint32(n)
	more := uint32(0)
	if s.read >= streamWindow/4 && !s.remote {
		more, s.read = s.read, 0
	}
	s.mu.Unlock()
	if more > 0 {
		_ = s.grant(more) // a link that is gone ends the next read
	}
	return n, nil
}

func (s *wsStream) Write(p []byte) (int, error) {
	written := 0
	for len(p) > 0 {
		n, err := s.reserve(min(len(p), 16<<10))
		if err != nil {
			return written, err
		}
		body := make([]byte, 4+n)
		binary.BigEndian.PutUint32(body, s.id)
		copy(body[4:], p[:n])
		if err := s.l.WriteFrame(Frame{Type: FrameStreamData, Body: body}); err != nil {
			return written, err
		}
		written += n
		p = p[n:]
	}
	return written, nil
}

// reserve waits until the other end has room and takes up to n bytes of it.
func (s *wsStream) reserve(n int) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for {
		switch {
		case s.closed, s.remote:
			return 0, net.ErrClosed
		case s.wd.over:
			return 0, timeoutError{}
		case !s.granted:
			s.sent += uint64(n)
			return n, nil
		case s.sent < s.room:
			n = int(min(uint64(n), s.room-s.sent))
			s.sent += uint64(n)
			return n, nil
		}
		s.changed.Wait()
	}
}

func (s *wsStream) Close() error {
	s.mu.Lock()
	first := !s.closed
	s.l.held.Add(-int64(len(s.in)))
	s.closed, s.in = true, nil
	s.rd.stop()
	s.wd.stop()
	s.changed.Broadcast()
	s.mu.Unlock()
	if first {
		s.l.mu.Lock()
		delete(s.l.streams, s.id)
		s.l.mu.Unlock()
		_ = s.l.closeFrame(s.id)
		<-s.slot
	}
	return nil
}

func (s *wsStream) LocalAddr() net.Addr  { return wsAddr{} }
func (s *wsStream) RemoteAddr() net.Addr { return s.l.RemoteAddr() }
func (s *wsStream) SetDeadline(t time.Time) error {
	s.SetReadDeadline(t)
	return s.SetWriteDeadline(t)
}
func (s *wsStream) SetReadDeadline(t time.Time) error  { return s.setDeadline(&s.rd, t) }
func (s *wsStream) SetWriteDeadline(t time.Time) error { return s.setDeadline(&s.wd, t) }

// streamDeadline is a deadline of a stream; over says it passed.
type streamDeadline struct {
	timer *time.Timer
	over  bool
}

func (d *streamDeadline) stop() {
	if d.timer != nil {
		d.timer.Stop()
		d.timer = nil
	}
}

func (s *wsStream) setDeadline(d *streamDeadline, t time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return net.ErrClosed
	}
	d.stop()
	left := time.Until(t)
	d.over = !t.IsZero() && left <= 0
	if !t.IsZero() && left > 0 {
		var timer *time.Timer
		timer = time.AfterFunc(left, func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			if d.timer == timer { // not one a newer deadline replaced
				d.over = true
				s.changed.Broadcast()
			}
		})
		d.timer = timer
	}
	s.changed.Broadcast()
	return nil
}

type wsAddr struct{}

func (wsAddr) Network() string { return "websocket" }
func (wsAddr) String() string  { return "websocket" }

type timeoutError struct{}

func (timeoutError) Error() string   { return "i/o timeout" }
func (timeoutError) Timeout() bool   { return true }
func (timeoutError) Temporary() bool { return true }
