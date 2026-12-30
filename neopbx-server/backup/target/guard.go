package target

import (
	"context"
	"io"
	"net"
	"sync/atomic"
	"time"
)

// maxSilence is how long a file server or S3 storage may stand still while a
// request waits for it. Every block of a file counts, so also a slow line is
// not silent that long.
const maxSilence = 5 * time.Minute

// putGrace is how long a Put whose context ended may take to remove its half
// file, and a Get to notice that nobody reads on. The connection then stays for
// the next file.
const putGrace = 5 * time.Second

// guard ends a connection to a file server that a request waits on for ever.
type guard struct {
	conn io.Closer
	// heard is when the server last sent something, silence how long it may
	// send nothing (endWith)
	heard   atomic.Int64
	silence time.Duration
	// grace is the time a Put or Get has to end by itself once its context has
	grace time.Duration
	// writing counts the Gets that wait for whoever takes the file
	writing atomic.Int32
}

func newGuard(conn io.Closer) *guard { return &guard{conn: conn, silence: maxSilence, grace: putGrace} }

// endWith closes the connection when ctx ends or the server falls silent,
// until the function it answers is called: a request takes no context, and one
// the server does not answer waits for ever.
func (g *guard) endWith(ctx context.Context) func() { return g.endAfter(ctx, 0) }

// endAfter is endWith with some time for a last request once ctx has ended.
func (g *guard) endAfter(ctx context.Context, grace time.Duration) func() {
	done := make(chan struct{})
	start := time.Now()
	go func() {
		look := time.NewTicker(g.silence / 10)
		defer look.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				select {
				case <-done:
				case <-time.After(grace):
				}
				// Both can be there at once: what ended keeps the connection
				select {
				case <-done:
				default:
					g.conn.Close()
				}
				return
			case <-look.C:
				if g.writing.Load() == 0 && time.Since(start) > g.silence && time.Since(time.Unix(0, g.heard.Load())) > g.silence {
					g.conn.Close()
					return
				}
			}
		}
	}()
	return func() { close(done) }
}

// taker is where a Get writes to. The server has nothing to send while it is
// slow, so that time does not count as silence.
type taker struct {
	io.Writer
	g *guard
}

func (w taker) Write(p []byte) (int, error) {
	w.g.writing.Add(1)
	defer func() {
		w.g.heard.Store(time.Now().UnixNano())
		w.g.writing.Add(-1)
	}()
	return w.Writer.Write(p)
}

// heardConn notes when the server last sent something.
type heardConn struct {
	net.Conn
	at *atomic.Int64
}

func (c heardConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 {
		c.at.Store(time.Now().UnixNano())
	}
	return n, err
}
