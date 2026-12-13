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
	// Close ends the link; reason goes to the peer where the transport can
	// carry one.
	Close(reason string) error
	// Done is closed when the link has ended.
	Done() <-chan struct{}
}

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
func (l *quicLink) ReadFrame() (Frame, error) { return ReadFrame(l.reader, MaxFrame) }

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

func (pending pendingWS) Activate() Link     { return NewWSLink(pending.MessageConn) }
func (pending pendingWS) Close(string) error { return pending.MessageConn.Close() }

// wsLink carries frames, media and streams over one WebSocket.
type wsLink struct {
	conn MessageConn

	frames chan Frame
	media  chan []byte
	accept chan wsAccepted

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
		conn: conn, frames: make(chan Frame, 64), media: make(chan []byte, 256), accept: make(chan wsAccepted, 16),
		streams: map[uint32]*wsStream{}, done: make(chan struct{}),
	}
	go l.readLoop()
	return l
}

func (l *wsLink) Transport() string     { return "websocket" }
func (l *wsLink) RemoteAddr() net.Addr  { return l.conn.RemoteAddr() }
func (l *wsLink) Done() <-chan struct{} { return l.done }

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
		f, err := DecodeFrame(msg)
		if err != nil {
			l.fail(err)
			return
		}
		switch f.Type {
		case FrameMedia:
			select {
			case l.media <- f.Body:
			default: // a reader that falls behind loses audio, not the link
			}
		case FrameStreamOpen, FrameStreamData, FrameStreamClose:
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
		s = newWSStream(l, id)
		l.mu.Lock()
		l.streams[id] = s
		l.mu.Unlock()
		select {
		case l.accept <- wsAccepted{kind: rest[0], s: s}:
		default:
			s.Close()
		}
	case FrameStreamData:
		if s != nil {
			s.deliver(rest)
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

func (l *wsLink) OpenStream(ctx context.Context, kind byte) (net.Conn, error) {
	l.mu.Lock()
	l.nextID++
	id := l.nextID
	s := newWSStream(l, id)
	l.streams[id] = s
	l.mu.Unlock()
	body := make([]byte, 5)
	binary.BigEndian.PutUint32(body, id)
	body[4] = kind
	if err := l.WriteFrame(Frame{Type: FrameStreamOpen, Body: body}); err != nil {
		return nil, err
	}
	return s, nil
}

func (l *wsLink) AcceptStream(ctx context.Context) (byte, net.Conn, error) {
	select {
	case a := <-l.accept:
		return a.kind, a.s, nil
	case <-l.done:
		return 0, nil, net.ErrClosed
	case <-ctx.Done():
		return 0, nil, ctx.Err()
	}
}

func (l *wsLink) Close(string) error {
	l.fail(net.ErrClosed)
	return nil
}

// wsStream is a stream on the WebSocket link as a net.Conn.
type wsStream struct {
	l       *wsLink
	id      uint32
	in      chan []byte
	pending []byte
	closed  chan struct{}
	once    sync.Once
	rclosed chan struct{}
	ronce   sync.Once
	dmu     sync.Mutex
	rd, wd  time.Time
}

func newWSStream(l *wsLink, id uint32) *wsStream {
	return &wsStream{l: l, id: id, in: make(chan []byte, 64), closed: make(chan struct{}), rclosed: make(chan struct{})}
}

func (s *wsStream) deliver(b []byte) {
	select {
	case s.in <- b:
	case <-s.closed:
	case <-s.l.done:
	}
}

func (s *wsStream) closeRemote() { s.ronce.Do(func() { close(s.rclosed) }) }

func (s *wsStream) Read(p []byte) (int, error) {
	if len(s.pending) == 0 {
		s.dmu.Lock()
		dl := s.rd
		s.dmu.Unlock()
		var timer <-chan time.Time
		if !dl.IsZero() {
			t := time.NewTimer(time.Until(dl))
			defer t.Stop()
			timer = t.C
		}
		select {
		case b := <-s.in:
			s.pending = b
		case <-s.rclosed:
			select {
			case b := <-s.in:
				s.pending = b
			default:
				return 0, io.EOF
			}
		case <-s.closed:
			return 0, net.ErrClosed
		case <-timer:
			return 0, timeoutError{}
		}
	}
	n := copy(p, s.pending)
	s.pending = s.pending[n:]
	return n, nil
}

func (s *wsStream) Write(p []byte) (int, error) {
	select {
	case <-s.closed:
		return 0, net.ErrClosed
	default:
	}
	written := 0
	for len(p) > 0 {
		chunk := p
		if len(chunk) > 16<<10 {
			chunk = chunk[:16<<10]
		}
		body := make([]byte, 4+len(chunk))
		binary.BigEndian.PutUint32(body, s.id)
		copy(body[4:], chunk)
		if err := s.l.WriteFrame(Frame{Type: FrameStreamData, Body: body}); err != nil {
			return written, err
		}
		written += len(chunk)
		p = p[len(chunk):]
	}
	return written, nil
}

func (s *wsStream) Close() error {
	s.once.Do(func() {
		close(s.closed)
		s.l.mu.Lock()
		delete(s.l.streams, s.id)
		s.l.mu.Unlock()
		body := make([]byte, 4)
		binary.BigEndian.PutUint32(body, s.id)
		_ = s.l.WriteFrame(Frame{Type: FrameStreamClose, Body: body})
	})
	return nil
}

func (s *wsStream) LocalAddr() net.Addr  { return wsAddr{} }
func (s *wsStream) RemoteAddr() net.Addr { return s.l.RemoteAddr() }
func (s *wsStream) SetDeadline(t time.Time) error {
	s.SetReadDeadline(t)
	return s.SetWriteDeadline(t)
}
func (s *wsStream) SetReadDeadline(t time.Time) error {
	s.dmu.Lock()
	s.rd = t
	s.dmu.Unlock()
	return nil
}
func (s *wsStream) SetWriteDeadline(t time.Time) error {
	s.dmu.Lock()
	s.wd = t
	s.dmu.Unlock()
	return nil
}

type wsAddr struct{}

func (wsAddr) Network() string { return "websocket" }
func (wsAddr) String() string  { return "websocket" }

type timeoutError struct{}

func (timeoutError) Error() string   { return "i/o timeout" }
func (timeoutError) Timeout() bool   { return true }
func (timeoutError) Temporary() bool { return true }
