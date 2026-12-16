package calls

import (
	"context"
	"fmt"
	"io"
	"net"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// trace collects what the engine got from Asterisk and what it logged, in
// order, for the report of a failed test.
type trace struct {
	mu    sync.Mutex
	lines []string
}

func (t *trace) add(format string, args ...any) {
	line := time.Now().UTC().Format("15:04:05.000") + " " + fmt.Sprintf(format, args...)
	t.mu.Lock()
	t.lines = append(t.lines, line)
	t.mu.Unlock()
}

func (t *trace) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.Join(t.lines, "\n") + "\n"
}

// logWriter feeds the engine's and the ARI client's log into the trace.
type logWriter struct{ t *trace }

func (w logWriter) Write(p []byte) (int, error) {
	w.t.add("log: %s", strings.TrimRight(string(p), "\n"))
	return len(p), nil
}

// tracingPort is the ARI client with its event stream copied into the
// trace on the way to the engine.
type tracingPort struct {
	asterisk.Port
	// observe sees each event first (Setup.Observe).
	observe func(asterisk.Event)
	t       *trace
	events  chan asterisk.Event

	mu      sync.Mutex
	recent  []asterisk.Event
	twice   []string
	seen    []asterisk.Event
	changed chan struct{}
}

func newTracingPort(p asterisk.Port, t *trace) *tracingPort {
	return &tracingPort{Port: p, t: t, events: make(chan asterisk.Event, 1024), changed: make(chan struct{})}
}

func (p *tracingPort) Events() <-chan asterisk.Event { return p.events }

// Recordings is the ARI client's access to stored recordings, which the
// tracing port does not pass on as a port.
func (p *tracingPort) Recordings() asterisk.Recordings {
	r, _ := p.Port.(asterisk.Recordings)
	return r
}

// pump copies events until ctx ends.
func (p *tracingPort) pump(ctx context.Context) {
	in := p.Port.Events()
	for {
		select {
		case <-ctx.Done():
			return
		case ev := <-in:
			p.t.add("event: %s", describeEvent(ev))
			p.checkTwice(ev)
			if p.observe != nil {
				p.observe(ev)
			}
			select {
			case p.events <- ev:
			case <-ctx.Done():
				return
			}
		}
	}
}

// checkTwice notes an event that equals one of the last ones: the engine
// must get every event of Asterisk once. Not counted: a ChannelTransfer
// with a state. Asterisk sends one for each report of the transfer's
// progress, and two reports in the same millisecond look the same to the
// engine, which ignores them (#1875); a transfer request (no state) twice
// still counts.
func (p *tracingPort) checkTwice(ev asterisk.Event) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, r := range p.recent {
		if t, ok := ev.(asterisk.ChannelTransfer); ok && t.State != "" {
			break
		}
		if reflect.DeepEqual(r, ev) {
			p.twice = append(p.twice, describeEvent(ev))
			break
		}
	}
	// As wide as the ARI client's own window, so the check sees a copy
	// that slipped past it (#139).
	p.recent = append(p.recent, ev)
	if len(p.recent) > 4096 {
		p.recent = p.recent[1:]
	}
	p.seen = append(p.seen, ev)
	close(p.changed)
	p.changed = make(chan struct{})
}

// wait waits for an event that match accepts among all events so far and
// the ones to come.
func (p *tracingPort) wait(ctx context.Context, match func(asterisk.Event) bool) (asterisk.Event, error) {
	next := 0
	for {
		p.mu.Lock()
		for ; next < len(p.seen); next++ {
			if match(p.seen[next]) {
				ev := p.seen[next]
				p.mu.Unlock()
				return ev, nil
			}
		}
		ch := p.changed
		p.mu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			return nil, fmt.Errorf("calls: no such event: %w", ctx.Err())
		}
	}
}

// Twice returns the events that reached the engine twice.
func (p *tracingPort) Twice() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.twice...)
}

func describeEvent(ev asterisk.Event) string {
	var b strings.Builder
	b.WriteString(ev.Kind())
	if ch, ok := asterisk.ChannelOf(ev); ok {
		fmt.Fprintf(&b, " %s (%s, %s)", ch.ID, ch.Name, ch.State)
	}
	switch e := ev.(type) {
	case asterisk.StasisStart:
		fmt.Fprintf(&b, " args=%v exten=%s", e.Args, e.Channel.Dialplan.Extension)
	case asterisk.ChannelHangupRequest:
		fmt.Fprintf(&b, " cause=%d soft=%v", e.Cause, e.Soft)
	case asterisk.ChannelDestroyed:
		fmt.Fprintf(&b, " cause=%d", e.Cause)
	case asterisk.Dial:
		fmt.Fprintf(&b, " status=%s", e.Status)
	case asterisk.ChannelTransfer:
		if e.State != "" {
			fmt.Fprintf(&b, " state=%s", e.State)
		}
	case asterisk.ChannelEnteredBridge:
		fmt.Fprintf(&b, " bridge=%s", e.Bridge.ID)
	case asterisk.ChannelLeftBridge:
		fmt.Fprintf(&b, " bridge=%s", e.Bridge.ID)
	case asterisk.ConnectionLost:
		fmt.Fprintf(&b, " err=%v", e.Err)
	}
	return b.String()
}

// liveLog is the engine's sink: it keeps every live event and lets tests
// wait for one.
type liveLog struct {
	mu      sync.Mutex
	events  []engine.LiveEvent
	changed chan struct{}
}

func newLiveLog() *liveLog { return &liveLog{changed: make(chan struct{})} }

// Publish keeps the event. It does not block.
func (l *liveLog) Publish(ev engine.LiveEvent) {
	l.mu.Lock()
	l.events = append(l.events, ev)
	close(l.changed)
	l.changed = make(chan struct{})
	l.mu.Unlock()
}

func (l *liveLog) all() []engine.LiveEvent {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]engine.LiveEvent(nil), l.events...)
}

// mark returns the number of events so far, for wait.
func (l *liveLog) mark() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.events)
}

// wait waits for an event after the mark that match accepts.
func (l *liveLog) wait(ctx context.Context, since int, match func(engine.LiveEvent) bool) (engine.LiveEvent, error) {
	for {
		l.mu.Lock()
		for _, ev := range l.events[since:] {
			if match(ev) {
				l.mu.Unlock()
				return ev, nil
			}
		}
		since = len(l.events)
		ch := l.changed
		l.mu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			return engine.LiveEvent{}, ctx.Err()
		}
	}
}

// proxy forwards TCP connections to one address and can cut them all, so a
// test can take ARI away from the engine while Asterisk goes on.
type proxy struct {
	ln     net.Listener
	target string

	mu    sync.Mutex
	cut   bool
	conns map[net.Conn]struct{}
	wg    sync.WaitGroup
}

func newProxy(target string) (*proxy, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	p := &proxy{ln: ln, target: target, conns: map[net.Conn]struct{}{}}
	p.wg.Add(1)
	go p.accept()
	return p, nil
}

func (p *proxy) Addr() string { return p.ln.Addr().String() }

func (p *proxy) accept() {
	defer p.wg.Done()
	for {
		c, err := p.ln.Accept()
		if err != nil {
			return
		}
		p.mu.Lock()
		if p.cut {
			p.mu.Unlock()
			c.Close()
			continue
		}
		p.conns[c] = struct{}{}
		p.wg.Add(1)
		p.mu.Unlock()
		go p.serve(c)
	}
}

func (p *proxy) serve(c net.Conn) {
	defer p.wg.Done()
	up, err := net.DialTimeout("tcp", p.target, 5*time.Second)
	if err != nil {
		p.drop(c)
		return
	}
	p.mu.Lock()
	if p.cut {
		p.mu.Unlock()
		up.Close()
		p.drop(c)
		return
	}
	p.conns[up] = struct{}{}
	p.mu.Unlock()
	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(up, c); done <- struct{}{} }()
	go func() { _, _ = io.Copy(c, up); done <- struct{}{} }()
	<-done
	p.drop(c)
	p.drop(up)
	<-done
}

func (p *proxy) drop(c net.Conn) {
	p.mu.Lock()
	delete(p.conns, c)
	p.mu.Unlock()
	c.Close()
}

// Cut closes every connection and refuses new ones.
func (p *proxy) Cut() {
	p.mu.Lock()
	p.cut = true
	conns := make([]net.Conn, 0, len(p.conns))
	for c := range p.conns {
		conns = append(conns, c)
	}
	p.mu.Unlock()
	for _, c := range conns {
		c.Close()
	}
}

// Restore lets new connections through again.
func (p *proxy) Restore() {
	p.mu.Lock()
	p.cut = false
	p.mu.Unlock()
}

// Close stops the proxy and waits for its goroutines.
func (p *proxy) Close() {
	p.ln.Close()
	p.Cut()
	p.wg.Wait()
}
