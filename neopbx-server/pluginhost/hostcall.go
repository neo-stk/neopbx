package pluginhost

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

const (
	// MaxHostCallOpBytes caps the operation name length passed by a plugin.
	MaxHostCallOpBytes = 64
	// MaxHostCallPayloadBytes caps one host-call request or response payload.
	// Sized to hold a 64 KiB base64-encoded KV value plus JSON envelope overhead.
	MaxHostCallPayloadBytes = 96 << 10
	// MaxHostCallFrameBytes caps a full framed IPC message on FD 4.
	MaxHostCallFrameBytes = 128 << 10
	// MaxHostCallsPerInvoke bounds how many host calls a single plugin
	// invocation may make so a plugin cannot spin against the server DB.
	MaxHostCallsPerInvoke = 64
	// MaxInFlightHostCalls caps concurrent host-call frames in progress per
	// helper process. Exceeding it terminates the helper so a misbehaving
	// helper cannot exhaust server memory or goroutines.
	MaxInFlightHostCalls = 64
	// HostCallWriteTimeout bounds how long writing a response frame back to
	// the helper may block before the helper is terminated.
	HostCallWriteTimeout = 2 * time.Second
	// MaxHostCallsPerPluginPerSecond caps total host calls per plugin across
	// all concurrent and sequential invocations in any 1-second window.
	MaxHostCallsPerPluginPerSecond = 200
	// MaxHostCallFramesPerSecond is the soft raw IPC frame rate cap per helper
	// per second. Valid frames above this rate receive a rate_limited response
	// without terminating the helper or counting a bridge fault.
	MaxHostCallFramesPerSecond = 500
	// MaxHostCallFloodFramesPerSecond is the hard flood ceiling per helper per
	// second. A helper that keeps flooding past this rate even after receiving
	// rate_limited responses is terminated and counted as a bridge fault.
	MaxHostCallFloodFramesPerSecond = 4000
	// MaxHostCallPanicsPerPlugin caps recovered host-handler panics per plugin
	// within one minute before further host calls from that plugin are refused.
	MaxHostCallPanicsPerPlugin = 5

	fixedHostErrorCode    = "host_error"
	fixedHostErrorMessage = "host call failed"
)

// HostCallError lets a HostCallHandler return a structured error code to the
// plugin without leaking internal server details.
type HostCallError struct {
	Code    string
	Message string
}

func (e *HostCallError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return e.Code
}

// HostCallHandler handles one server-side host call for an active invocation.
// The server binds permissions, plugin ID, department scope, and user identity
// to this handler via the server-generated InvokeID; the helper cannot forge them.
type HostCallHandler func(ctx context.Context, op string, payload []byte) ([]byte, error)

// HostCaller dispatches a host call from inside the helper process back to the
// server over the inherited callback socketpair.
type HostCaller interface {
	Call(ctx context.Context, invokeID, op string, payload []byte) []byte
}

type hostCallReq struct {
	CallID   uint64          `json:"call_id"`
	InvokeID string          `json:"invoke_id"`
	Op       string          `json:"op"`
	Payload  json.RawMessage `json:"payload,omitempty"`
}

type hostCallResp struct {
	CallID uint64          `json:"call_id"`
	OK     bool            `json:"ok"`
	Code   string          `json:"code,omitempty"`
	Error  string          `json:"error,omitempty"`
	Data   json.RawMessage `json:"data,omitempty"`
}

type hostCallWireEnvelope struct {
	OK    bool            `json:"ok"`
	Code  string          `json:"code,omitempty"`
	Error string          `json:"error,omitempty"`
	Data  json.RawMessage `json:"data,omitempty"`
}

func encodeHostErrorEnvelope(code, msg string) []byte {
	b, _ := json.Marshal(hostCallWireEnvelope{OK: false, Code: code, Error: msg})
	return b
}

func encodeHostOKEnvelope(data []byte) []byte {
	env := hostCallWireEnvelope{OK: true}
	if len(data) > 0 && json.Valid(data) {
		env.Data = json.RawMessage(data)
	}
	b, _ := json.Marshal(env)
	return b
}

func newInvokeID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}

func writeFrame(w io.Writer, body []byte) error {
	if len(body) > MaxHostCallFrameBytes {
		return fmt.Errorf("host call frame exceeds %d bytes", MaxHostCallFrameBytes)
	}
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], uint32(len(body)))
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	_, err := w.Write(body)
	return err
}

func readFrame(r io.Reader) ([]byte, error) {
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, err
	}
	n := binary.BigEndian.Uint32(hdr[:])
	if n == 0 || n > MaxHostCallFrameBytes {
		return nil, fmt.Errorf("invalid host call frame length %d", n)
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, err
	}
	return buf, nil
}

// hostCallRateLimiter enforces a sliding 1-second cap on host calls per plugin.
type hostCallRateLimiter struct {
	mu      sync.Mutex
	limit   int
	entries map[string][]time.Time
}

func newHostCallRateLimiter(limit int) *hostCallRateLimiter {
	if limit <= 0 {
		limit = MaxHostCallsPerPluginPerSecond
	}
	return &hostCallRateLimiter{
		limit:   limit,
		entries: make(map[string][]time.Time),
	}
}

func (l *hostCallRateLimiter) SetLimit(limit int) {
	if l == nil || limit <= 0 {
		return
	}
	l.mu.Lock()
	l.limit = limit
	l.mu.Unlock()
}

func (l *hostCallRateLimiter) Allow(pluginKey string, now time.Time) bool {
	if l == nil {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	cutoff := now.Add(-time.Second)
	ts := l.entries[pluginKey]
	keep := ts[:0]
	for _, t := range ts {
		if t.After(cutoff) {
			keep = append(keep, t)
		}
	}
	if len(keep) >= l.limit {
		l.entries[pluginKey] = keep
		return false
	}
	keep = append(keep, now)
	l.entries[pluginKey] = keep

	// Periodically prune idle keys to keep the map bounded.
	if len(l.entries) > 256 {
		for k, v := range l.entries {
			if len(v) == 0 || !v[len(v)-1].After(cutoff) {
				delete(l.entries, k)
			}
		}
	}
	return true
}

// pluginPanicTracker records recovered host-call panics per plugin.
type pluginPanicTracker struct {
	mu       sync.Mutex
	maxInWin int
	window   time.Duration
	total    map[string]int64
	recent   map[string][]time.Time
}

func newPluginPanicTracker(maxInWin int, window time.Duration) *pluginPanicTracker {
	return &pluginPanicTracker{
		maxInWin: maxInWin,
		window:   window,
		total:    make(map[string]int64),
		recent:   make(map[string][]time.Time),
	}
}

func (p *pluginPanicTracker) Record(pluginKey string, now time.Time) int64 {
	if p == nil {
		return 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.total[pluginKey]++
	cutoff := now.Add(-p.window)
	ts := p.recent[pluginKey]
	keep := ts[:0]
	for _, t := range ts {
		if t.After(cutoff) {
			keep = append(keep, t)
		}
	}
	keep = append(keep, now)
	p.recent[pluginKey] = keep
	return p.total[pluginKey]
}

func (p *pluginPanicTracker) Tripped(pluginKey string, now time.Time) bool {
	if p == nil || p.maxInWin <= 0 {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	cutoff := now.Add(-p.window)
	ts := p.recent[pluginKey]
	count := 0
	for _, t := range ts {
		if t.After(cutoff) {
			count++
		}
	}
	return count >= p.maxInWin
}

func (p *pluginPanicTracker) Count(pluginKey string) int64 {
	if p == nil {
		return 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.total[pluginKey]
}

// SetHostCallRateLimit sets the per-plugin host-calls-per-second ceiling.
func (s *Supervisor) SetHostCallRateLimit(perSecond int) {
	if s.hostRateLimiter != nil {
		s.hostRateLimiter.SetLimit(perSecond)
	}
}

// SetHostCallFrameRateLimit sets the soft raw per-helper frames-per-second
// ceiling enforced by serveHostCalls (answers rate_limited without ending the
// helper).
func (s *Supervisor) SetHostCallFrameRateLimit(perSecond int) {
	s.mu.Lock()
	s.maxFramesPerSec = perSecond
	s.mu.Unlock()
}

// SetHostCallFloodRateLimit sets the hard raw per-helper flood frames-per-second
// ceiling that terminates a continuously flooding helper and counts a bridge fault.
func (s *Supervisor) SetHostCallFloodRateLimit(perSecond int) {
	s.mu.Lock()
	s.maxFloodFramesPerSec = perSecond
	s.mu.Unlock()
}

// CancelTestReporter is satisfied by *testing.T and *testing.B without pulling
// package testing into non-test binaries.
type CancelTestReporter interface {
	Helper()
	Fatalf(format string, args ...any)
}

// AssertHandlerRespectsCancel verifies that a HostCallHandler stops promptly
// and returns a context error when its invocation context is already canceled.
// Every server-side host function should pass this check so database or I/O
// work never outlives a canceled invocation.
func AssertHandlerRespectsCancel(t CancelTestReporter, handler HostCallHandler, op string, payload []byte) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	done := make(chan struct{})
	var (
		data []byte
		err  error
	)
	go func() {
		defer close(done)
		data, err = handler(ctx, op, payload)
	}()

	select {
	case <-done:
	case <-time.After(250 * time.Millisecond):
		t.Fatalf("host handler %q ignored canceled context (still running after 250ms)", op)
	}
	if err == nil {
		t.Fatalf("host handler %q succeeded with canceled context (returned %q); must fail on ctx.Err()", op, string(data))
	}
}

// PluginPanicCount returns how many host-call handler panics have been recorded
// against pluginKey.
func (s *Supervisor) PluginPanicCount(pluginKey string) int64 {
	if s.pluginPanics == nil {
		return 0
	}
	return s.pluginPanics.Count(pluginKey)
}

// hostCallClient runs inside the sandboxed helper process and multiplexes host
// calls over the inherited callback socketpair (FD 4). It uses only read/write
// on the already-open descriptor, requiring no new syscalls after seccomp.
type hostCallClient struct {
	rw      io.ReadWriteCloser
	writeMu sync.Mutex

	nextID atomic.Uint64

	mu      sync.Mutex
	closed  bool
	pending map[uint64]chan hostCallResp
}

func newHostCallClient(rw io.ReadWriteCloser) *hostCallClient {
	c := &hostCallClient{
		rw:      rw,
		pending: make(map[uint64]chan hostCallResp),
	}
	go c.readLoop()
	return c
}

func (c *hostCallClient) Close() error {
	c.failAll()
	return c.rw.Close()
}

func (c *hostCallClient) failAll() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	for id, ch := range c.pending {
		close(ch)
		delete(c.pending, id)
	}
	c.mu.Unlock()
}

func (c *hostCallClient) readLoop() {
	defer c.failAll()
	for {
		raw, err := readFrame(c.rw)
		if err != nil {
			return
		}
		var resp hostCallResp
		if err := json.Unmarshal(raw, &resp); err != nil {
			continue
		}
		c.mu.Lock()
		ch, ok := c.pending[resp.CallID]
		if ok {
			delete(c.pending, resp.CallID)
		}
		c.mu.Unlock()
		if ok {
			ch <- resp
			close(ch)
		}
	}
}

func (c *hostCallClient) Call(ctx context.Context, invokeID, op string, payload []byte) []byte {
	if invokeID == "" {
		return encodeHostErrorEnvelope("host_unavailable", "no active host context")
	}
	if len(payload) > MaxHostCallPayloadBytes {
		return encodeHostErrorEnvelope("payload_too_large", "host call payload exceeds limit")
	}
	id := c.nextID.Add(1)
	ch := make(chan hostCallResp, 1)

	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return encodeHostErrorEnvelope("host_unavailable", "host callback channel closed")
	}
	c.pending[id] = ch
	c.mu.Unlock()

	req := hostCallReq{
		CallID:   id,
		InvokeID: invokeID,
		Op:       op,
	}
	if len(payload) > 0 {
		if !json.Valid(payload) {
			c.cancelPending(id)
			return encodeHostErrorEnvelope("invalid_payload", "host call payload must be valid JSON")
		}
		req.Payload = json.RawMessage(payload)
	}
	raw, err := json.Marshal(req)
	if err != nil {
		c.cancelPending(id)
		return encodeHostErrorEnvelope("invalid_payload", "marshal host call failed")
	}

	c.writeMu.Lock()
	werr := writeFrame(c.rw, raw)
	c.writeMu.Unlock()
	if werr != nil {
		c.cancelPending(id)
		return encodeHostErrorEnvelope("host_unavailable", "host callback write failed")
	}

	select {
	case resp, ok := <-ch:
		if !ok {
			return encodeHostErrorEnvelope("host_unavailable", "host callback channel closed")
		}
		if !resp.OK {
			code := resp.Code
			if code == "" {
				code = fixedHostErrorCode
			}
			return encodeHostErrorEnvelope(code, resp.Error)
		}
		return encodeHostOKEnvelope(resp.Data)
	case <-ctx.Done():
		c.cancelPending(id)
		return encodeHostErrorEnvelope("timeout", "host call canceled or timed out")
	}
}

func (c *hostCallClient) cancelPending(id uint64) {
	c.mu.Lock()
	delete(c.pending, id)
	c.mu.Unlock()
}

type activeInvoke struct {
	ctx       context.Context
	pluginKey string
	handler   HostCallHandler
	maxCalls  int64
	calls     atomic.Int64
}

type invokeContextKey struct{}

type invokeHostBinding struct {
	invokeID string
	caller   HostCaller
}

func withInvokeHostBinding(ctx context.Context, b invokeHostBinding) context.Context {
	return context.WithValue(ctx, invokeContextKey{}, b)
}

func invokeHostBindingFrom(ctx context.Context) (invokeHostBinding, bool) {
	b, ok := ctx.Value(invokeContextKey{}).(invokeHostBinding)
	return b, ok
}

type writeDeadliner interface {
	SetWriteDeadline(time.Time) error
}

func procHasExited(proc *helperProc) bool {
	if proc == nil || proc.exited == nil {
		return false
	}
	select {
	case <-proc.exited:
		return true
	default:
		return false
	}
}

func waitForProcExit(proc *helperProc, wait time.Duration) bool {
	if proc == nil || proc.exited == nil {
		return false
	}
	select {
	case <-proc.exited:
		return true
	case <-time.After(wait):
		return false
	}
}

func isBridgeCloseErr(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, net.ErrClosed) || errors.Is(err, os.ErrClosed)
}

func (s *Supervisor) terminateBridgeHelper(proc *helperProc, rw io.ReadWriteCloser, reason string, countFault bool) {
	_ = rw.Close()
	if proc != nil {
		proc.killOnce.Do(func() {
			if procHasExited(proc) {
				return
			}
			if countFault {
				proc.setKillReason("bridge_fault", reason)
				s.recordBridgeFault(proc.pluginKey, reason)
			}
			s.logf("[plugins] WARN: terminating helper for %s (pid %d, %s)", proc.pluginKey, proc.pid, reason)
			killProcessGroup(proc.pid, syscall.SIGKILL)
		})
	} else {
		s.logf("[plugins] WARN: closing host call bridge (%s)", reason)
	}
	s.mu.Lock()
	cb := s.bridgeTerminateCb
	s.mu.Unlock()
	if cb != nil {
		cb(reason)
	}
}

// serveHostCalls runs on the server side of the callback socketpair and
// dispatches plugin host calls strictly against server-registered active
// invocations, bounding frame rate, concurrent frames in flight, and write
// latency.
func (s *Supervisor) serveHostCalls(proc *helperProc, rw io.ReadWriteCloser) {
	defer func() { _ = rw.Close() }()

	maxInFlight := s.maxInFlightCalls
	if maxInFlight <= 0 {
		maxInFlight = MaxInFlightHostCalls
	}
	writeTimeout := s.hostWriteTimeout
	if writeTimeout <= 0 {
		writeTimeout = HostCallWriteTimeout
	}
	s.mu.Lock()
	maxFramesPerSec := s.maxFramesPerSec
	maxFloodFramesPerSec := s.maxFloodFramesPerSec
	s.mu.Unlock()
	if maxFramesPerSec <= 0 {
		maxFramesPerSec = MaxHostCallFramesPerSecond
	}
	if maxFloodFramesPerSec <= 0 {
		maxFloodFramesPerSec = MaxHostCallFloodFramesPerSecond
	}
	if maxFloodFramesPerSec < maxFramesPerSec {
		maxFloodFramesPerSec = maxFramesPerSec
	}
	frameLimiter := newHostCallRateLimiter(maxFramesPerSec)
	floodLimiter := newHostCallRateLimiter(maxFloodFramesPerSec)

	sem := make(chan struct{}, maxInFlight)
	var termOnce sync.Once
	terminate := func(reason string, countFault bool) {
		termOnce.Do(func() {
			s.terminateBridgeHelper(proc, rw, reason, countFault)
		})
	}

	var writeMu sync.Mutex
	wd, hasWriteDeadline := rw.(writeDeadliner)
	send := func(resp hostCallResp) {
		raw, err := json.Marshal(resp)
		if err != nil {
			s.logf("[plugins] ERROR: marshal host call response %d: %v", resp.CallID, err)
			raw, err = json.Marshal(hostCallResp{
				CallID: resp.CallID,
				OK:     false,
				Code:   fixedHostErrorCode,
				Error:  fixedHostErrorMessage,
			})
			if err != nil {
				return
			}
		}
		writeMu.Lock()
		if hasWriteDeadline {
			_ = wd.SetWriteDeadline(time.Now().Add(writeTimeout))
		}
		werr := writeFrame(rw, raw)
		if hasWriteDeadline {
			_ = wd.SetWriteDeadline(time.Time{})
		}
		writeMu.Unlock()
		if werr != nil {
			// If the helper already exited, its real exit cause is logged by onHelperExit.
			if proc != nil && waitForProcExit(proc, 100*time.Millisecond) {
				_ = rw.Close()
				return
			}
			terminate("host call response write failed: "+werr.Error(), true)
		}
	}

	bridgePluginKey := ""
	if proc != nil {
		bridgePluginKey = proc.pluginKey
	}

	for {
		raw, err := readFrame(rw)
		if err != nil {
			// When a helper dies (killed, OOM, crash, shutdown), the OS closes
			// FD 4 slightly before cmd.Wait() closes proc.exited. Wait briefly
			// on EOF/close so onHelperExit logs the real exit reason instead of
			// falsely reporting "broken host call frame: EOF".
			if proc != nil && isBridgeCloseErr(err) {
				if waitForProcExit(proc, 150*time.Millisecond) {
					return
				}
			} else if proc != nil && procHasExited(proc) {
				return
			}
			s.mu.Lock()
			stopping := s.closed || s.disabled
			s.mu.Unlock()
			if !stopping {
				if isBridgeCloseErr(err) {
					terminate("helper closed host call bridge while still running", true)
				} else {
					terminate("broken host call frame: "+err.Error(), true)
				}
			}
			return
		}
		var req hostCallReq
		if err := json.Unmarshal(raw, &req); err != nil {
			terminate("malformed host call JSON", true)
			return
		}
		now := time.Now()
		if !floodLimiter.Allow(bridgePluginKey, now) {
			terminate(fmt.Sprintf("host call flood rate limit (%d/s) exceeded", maxFloodFramesPerSec), true)
			return
		}
		select {
		case sem <- struct{}{}:
		default:
			terminate(fmt.Sprintf("host call in-flight limit (%d) exceeded", maxInFlight), true)
			return
		}
		if !frameLimiter.Allow(bridgePluginKey, now) {
			go func(callID uint64) {
				defer func() { <-sem }()
				send(hostCallResp{
					CallID: callID,
					OK:     false,
					Code:   "rate_limited",
					Error:  "plugin host call rate limit exceeded",
				})
			}(req.CallID)
			continue
		}
		go func(r hostCallReq) {
			defer func() { <-sem }()
			resp := s.dispatchHostCallFor(bridgePluginKey, r)
			send(resp)
		}(req)
	}
}

func callHostHandlerSafe(ctx context.Context, handler HostCallHandler, op string, payload []byte) (data []byte, err error, panicVal any, stack []byte) {
	defer func() {
		if r := recover(); r != nil {
			panicVal = r
			stack = debug.Stack()
		}
	}()
	data, err = handler(ctx, op, payload)
	return data, err, nil, nil
}

func (s *Supervisor) dispatchHostCall(req hostCallReq) hostCallResp {
	return s.dispatchHostCallFor("", req)
}

func (s *Supervisor) dispatchHostCallFor(bridgePluginKey string, req hostCallReq) hostCallResp {
	if req.InvokeID == "" || len(req.Op) == 0 || len(req.Op) > MaxHostCallOpBytes {
		return hostCallResp{CallID: req.CallID, OK: false, Code: "invalid_request", Error: "invalid host call request"}
	}
	s.invokesMu.RLock()
	inv, ok := s.activeInvokes[req.InvokeID]
	s.invokesMu.RUnlock()
	if !ok || inv == nil || inv.handler == nil {
		return hostCallResp{CallID: req.CallID, OK: false, Code: "invalid_invoke", Error: "invocation is not active"}
	}
	// A per-plugin helper bridge may only invoke host calls belonging to its own plugin.
	if bridgePluginKey != "" && inv.pluginKey != bridgePluginKey {
		s.logf("[plugins] WARN: helper bridge for %s attempted to use invoke_id belonging to %s", bridgePluginKey, inv.pluginKey)
		return hostCallResp{CallID: req.CallID, OK: false, Code: "invalid_invoke", Error: "invocation is not active"}
	}
	if inv.ctx.Err() != nil {
		return hostCallResp{CallID: req.CallID, OK: false, Code: "timeout", Error: "invocation ended"}
	}
	now := time.Now()
	if s.pluginPanics != nil && s.pluginPanics.Tripped(inv.pluginKey, now) {
		return hostCallResp{CallID: req.CallID, OK: false, Code: "plugin_faulted", Error: fixedHostErrorMessage}
	}
	if inv.calls.Add(1) > inv.maxCalls {
		return hostCallResp{CallID: req.CallID, OK: false, Code: "call_limit", Error: "host call budget exceeded"}
	}
	if s.hostRateLimiter != nil && !s.hostRateLimiter.Allow(inv.pluginKey, now) {
		return hostCallResp{CallID: req.CallID, OK: false, Code: "rate_limited", Error: "plugin host call rate limit exceeded"}
	}

	data, err, panicVal, stack := callHostHandlerSafe(inv.ctx, inv.handler, req.Op, []byte(req.Payload))
	if inv.ctx.Err() != nil && panicVal == nil {
		return hostCallResp{CallID: req.CallID, OK: false, Code: "timeout", Error: "invocation ended"}
	}
	if panicVal != nil {
		total := s.pluginPanics.Record(inv.pluginKey, now)
		s.logf("[plugins] ERROR: host call %q (plugin %s, panic #%d) panicked: %v\n%s", req.Op, inv.pluginKey, total, panicVal, string(stack))
		return hostCallResp{CallID: req.CallID, OK: false, Code: fixedHostErrorCode, Error: fixedHostErrorMessage}
	}
	if err != nil {
		var hce *HostCallError
		if errors.As(err, &hce) {
			code := hce.Code
			if code == "" {
				code = fixedHostErrorCode
			}
			msg := hce.Message
			if msg == "" {
				msg = fixedHostErrorMessage
			}
			return hostCallResp{CallID: req.CallID, OK: false, Code: code, Error: msg}
		}
		s.logf("[plugins] ERROR: host call %q (plugin %s) failed: %v", req.Op, inv.pluginKey, err)
		return hostCallResp{CallID: req.CallID, OK: false, Code: fixedHostErrorCode, Error: fixedHostErrorMessage}
	}
	if len(data) > MaxHostCallPayloadBytes {
		return hostCallResp{CallID: req.CallID, OK: false, Code: "payload_too_large", Error: "host call response exceeds limit"}
	}
	if len(data) > 0 && !json.Valid(data) {
		s.logf("[plugins] ERROR: host call %q (plugin %s) returned invalid JSON payload", req.Op, inv.pluginKey)
		return hostCallResp{CallID: req.CallID, OK: false, Code: fixedHostErrorCode, Error: fixedHostErrorMessage}
	}
	out := hostCallResp{CallID: req.CallID, OK: true}
	if len(data) > 0 {
		out.Data = json.RawMessage(data)
	}
	return out
}
