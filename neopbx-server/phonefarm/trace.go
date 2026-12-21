package phonefarm

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/emiago/sipgo/sip"
)

// sipgo reports every SIP message it reads or writes to one process-wide
// tracer. The farm installs a tracer that hands each message to the phone
// it belongs to, so a failing test shows each phone's own SIP trace.
//
// A message belongs to the phone whose SIP socket address is the local
// address of the connection. Outgoing TCP and TLS connections have a local
// port of their own; the tracer learns it from the top Via of the first
// request a phone writes on it.
//
// UDP and TCP sockets have ports of their own: a UDP phone and a TCP, TLS
// or WebSocket phone of a parallel test can hold the same address and
// port. The table keys each address by the kind of socket, so neither
// phone takes the other's messages or, when it closes, its entry (#589).

var (
	traceMu   sync.Mutex
	traceAddr = map[traceKey]*Phone{}
)

// traceKey is a local address with the kind of socket it belongs to.
type traceKey struct {
	udp  bool
	addr string
}

// sipgo names the transport of a traced message UDP, TCP or WS; TLS and
// WSS are carried over TCP like the others but UDP.
func traceKeyOf(transport, addr string) traceKey {
	return traceKey{udp: strings.EqualFold(transport, "udp"), addr: addr}
}

// init turns on sipgo's message tracing for the whole process and
// silences its process-wide fallback logger; each phone passes its own
// logger to its sipgo parts instead. Both are plain variables in sipgo, so
// they are set here, before any test starts a goroutine. Importing this
// package therefore changes sipgo's logging for the whole test binary.
//
// The tracing costs about 14 µs and 6 KB of garbage for each message of a
// phone and about 3 µs for one that belongs to no phone (measured with an
// INVITE with SDP on a 2.4 GHz Xeon). A call between two phones is 14
// messages, so 200 calls come to some 40 ms of CPU and the tracing stays on
// for the load tests.
func init() {
	sip.SIPDebugTracer(farmTracer{})
	sip.SIPDebug = true
	sip.SetDefaultLogger(slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func registerTrace(addr string, p *Phone) {
	traceMu.Lock()
	traceAddr[traceKeyOf(p.network, addr)] = p
	traceMu.Unlock()
}

func unregisterTrace(p *Phone) {
	traceMu.Lock()
	for a, q := range traceAddr {
		if q == p {
			delete(traceAddr, a)
		}
	}
	traceMu.Unlock()
}

type farmTracer struct{}

// The trace names the phone's own transport: sipgo reports TLS as TCP.

func (farmTracer) SIPTraceRead(transport, laddr, raddr string, msg []byte) {
	if p := tracePhone(transport, laddr, nil); p != nil {
		p.logf("sip: received over %s from %s\n%s", strings.ToUpper(p.network), raddr, indent(msg))
	}
}

func (farmTracer) SIPTraceWrite(transport, laddr, raddr string, msg []byte) {
	if p := tracePhone(transport, laddr, msg); p != nil {
		p.logf("sip: sent over %s to %s\n%s", strings.ToUpper(p.network), raddr, indent(msg))
	}
}

// A request a phone writes names the phone in its top Via, and wins over
// what the tracer knew of the local address: a closed connection's port
// can come back as another phone's outgoing connection (#784).
func tracePhone(transport, laddr string, written []byte) *Phone {
	traceMu.Lock()
	defer traceMu.Unlock()
	local := traceKeyOf(transport, laddr)
	if sentBy := topVia(written); sentBy != "" && sentBy != laddr {
		if p, ok := traceAddr[traceKeyOf(transport, sentBy)]; ok {
			traceAddr[local] = p
			return p
		}
	}
	return traceAddr[local]
}

// topVia returns the sent-by host:port of the first Via header of a raw
// request, or "" for a response or a message without Via.
func topVia(msg []byte) string {
	if bytes.HasPrefix(msg, []byte("SIP/2.0 ")) {
		return ""
	}
	for _, line := range strings.Split(string(msg), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			return ""
		}
		name, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		name = strings.TrimSpace(name)
		if !strings.EqualFold(name, "via") && !strings.EqualFold(name, "v") {
			continue
		}
		f := strings.Fields(val)
		if len(f) < 2 {
			return ""
		}
		return strings.SplitN(f[1], ";", 2)[0]
	}
	return ""
}

func indent(msg []byte) string {
	s := strings.TrimRight(strings.ReplaceAll(string(msg), "\r\n", "\n"), "\n")
	return "    " + strings.ReplaceAll(s, "\n", "\n    ")
}

// logHandler sends sipgo's log records of warning level and above to a
// phone's log.
type logHandler struct {
	p     *Phone
	attrs []slog.Attr
}

// debugLogHook, when set, runs whenever sipgo asks a phone's logger whether
// it wants a record below warning level. sipgo asks right before some of
// its steps, such as opening a socket, so tests use it to hold a sipgo
// goroutine at a known point.
var debugLogHook atomic.Pointer[func(p *Phone)]

func (h logHandler) Enabled(_ context.Context, l slog.Level) bool {
	if l < slog.LevelWarn {
		if f := debugLogHook.Load(); f != nil {
			(*f)(h.p)
		}
	}
	return l >= slog.LevelWarn
}

func (h logHandler) Handle(_ context.Context, r slog.Record) error {
	var b strings.Builder
	b.WriteString("sipgo: ")
	b.WriteString(r.Message)
	add := func(a slog.Attr) bool {
		b.WriteString(" ")
		b.WriteString(a.String())
		return true
	}
	for _, a := range h.attrs {
		add(a)
	}
	r.Attrs(add)
	h.p.logf("%s", b.String())
	return nil
}

func (h logHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return logHandler{p: h.p, attrs: append(append([]slog.Attr(nil), h.attrs...), attrs...)}
}

func (h logHandler) WithGroup(string) slog.Handler { return h }
