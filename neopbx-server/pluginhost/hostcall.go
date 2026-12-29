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
	"sync"
	"sync/atomic"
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
				code = "host_error"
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
	ctx      context.Context
	handler  HostCallHandler
	maxCalls int64
	calls    atomic.Int64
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

// serveHostCalls runs on the server side of the callback socketpair and
// dispatches plugin host calls strictly against server-registered active
// invocations.
func (s *Supervisor) serveHostCalls(rw io.ReadWriteCloser) {
	defer func() { _ = rw.Close() }()
	var writeMu sync.Mutex
	send := func(resp hostCallResp) {
		raw, err := json.Marshal(resp)
		if err != nil {
			return
		}
		writeMu.Lock()
		_ = writeFrame(rw, raw)
		writeMu.Unlock()
	}

	for {
		raw, err := readFrame(rw)
		if err != nil {
			return
		}
		var req hostCallReq
		if err := json.Unmarshal(raw, &req); err != nil {
			continue
		}
		go func(r hostCallReq) {
			resp := s.dispatchHostCall(r)
			send(resp)
		}(req)
	}
}

func (s *Supervisor) dispatchHostCall(req hostCallReq) hostCallResp {
	if req.InvokeID == "" || len(req.Op) == 0 || len(req.Op) > MaxHostCallOpBytes {
		return hostCallResp{CallID: req.CallID, OK: false, Code: "invalid_request", Error: "invalid host call request"}
	}
	s.invokesMu.RLock()
	inv, ok := s.activeInvokes[req.InvokeID]
	s.invokesMu.RUnlock()
	if !ok || inv == nil || inv.handler == nil {
		return hostCallResp{CallID: req.CallID, OK: false, Code: "invalid_invoke", Error: "invocation is not active"}
	}
	if inv.ctx.Err() != nil {
		return hostCallResp{CallID: req.CallID, OK: false, Code: "timeout", Error: "invocation ended"}
	}
	if inv.calls.Add(1) > inv.maxCalls {
		return hostCallResp{CallID: req.CallID, OK: false, Code: "call_limit", Error: "host call budget exceeded"}
	}
	data, err := inv.handler(inv.ctx, req.Op, []byte(req.Payload))
	if err != nil {
		var hce *HostCallError
		if errors.As(err, &hce) {
			return hostCallResp{CallID: req.CallID, OK: false, Code: hce.Code, Error: hce.Message}
		}
		return hostCallResp{CallID: req.CallID, OK: false, Code: "host_error", Error: err.Error()}
	}
	if len(data) > MaxHostCallPayloadBytes {
		return hostCallResp{CallID: req.CallID, OK: false, Code: "payload_too_large", Error: "host call response exceeds limit"}
	}
	out := hostCallResp{CallID: req.CallID, OK: true}
	if len(data) > 0 {
		out.Data = json.RawMessage(data)
	}
	return out
}
