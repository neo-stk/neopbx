package sbc

import (
	"net"
	"sync"
)

// Pipe is a tunnel in memory: two ends of a WebSocket-style link, for
// tests of both sides.
func Pipe() (gateway Link, server PendingLink) {
	a2b, b2a := make(chan []byte, 1024), make(chan []byte, 1024)
	done := make(chan struct{})
	var once sync.Once
	stop := func() { once.Do(func() { close(done) }) }
	a := &memConn{in: b2a, out: a2b, done: done, stop: stop}
	b := &memConn{in: a2b, out: b2a, done: done, stop: stop}
	return NewWSLink(a), AcceptWSLink(b)
}

type memConn struct {
	in, out chan []byte
	done    chan struct{}
	stop    func()
}

func (c *memConn) ReadMessage(limit int64) ([]byte, error) {
	select {
	case b := <-c.in:
		if int64(len(b)) > limit {
			return nil, ErrFrameTooLarge
		}
		return b, nil
	case <-c.done:
		return nil, net.ErrClosed
	}
}

func (c *memConn) WriteMessage(b []byte) error {
	select {
	case <-c.done:
		return net.ErrClosed
	case c.out <- append([]byte(nil), b...):
		return nil
	}
}

func (c *memConn) Close() error { c.stop(); return nil }
func (c *memConn) RemoteAddr() net.Addr {
	return &net.TCPAddr{IP: net.IPv4(192, 0, 2, 50), Port: 40000}
}
