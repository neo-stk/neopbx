package pluginhost

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// wasmHostCallModule builds a minimal valid WebAssembly v1 module that:
//   - imports (import "neopbx" "host_call" (func (param i32 i32 i32 i32) (result i64)))
//   - exports memory (1 page)
//   - exports alloc(len i32) -> i32 (bump allocator starting at 4096)
//   - exports run(in_ptr i32, in_len i32) -> i64 which parses the input as
//     "<op>\n<payload>" and forwards it to neopbx.host_call, returning the
//     host response directly.
//   - exports spin_calls(n i32) -> i32 which calls neopbx.host_call("ping", "{}")
//     n times and returns how many calls returned ok:true.
func wasmHostCallModule() []byte {
	var mod bytes.Buffer
	mod.Write([]byte{0x00, 'a', 's', 'm', 0x01, 0x00, 0x00, 0x00})

	sec := func(id byte, payload []byte) {
		mod.WriteByte(id)
		mod.Write(uleb128(uint32(len(payload))))
		mod.Write(payload)
	}

	// Type section:
	//   0: (i32, i32, i32, i32) -> (i64)   [host_call]
	//   1: (i32) -> (i32)                  [alloc, spin_calls]
	//   2: (i32, i32) -> (i64)             [run]
	sec(1, []byte{
		3,
		0x60, 4, 0x7f, 0x7f, 0x7f, 0x7f, 1, 0x7e,
		0x60, 1, 0x7f, 1, 0x7f,
		0x60, 2, 0x7f, 0x7f, 1, 0x7e,
	})

	// Import section: neopbx.host_call (func index 0, type 0)
	var imp bytes.Buffer
	imp.WriteByte(1)
	imp.Write(wasmStr("neopbx"))
	imp.Write(wasmStr("host_call"))
	imp.WriteByte(0x00) // func
	imp.WriteByte(0)    // type 0
	sec(2, imp.Bytes())

	// Function section:
	//   func 1: alloc (type 1)
	//   func 2: run (type 2)
	//   func 3: spin_calls (type 1)
	sec(3, []byte{3, 1, 2, 1})

	// Memory section: 1 memory, min 2 pages, max 4 pages
	sec(5, []byte{1, 0x01, 2, 4})

	// Global section: global 0 = bump allocator pointer (mutable i32 = 4096)
	var glob bytes.Buffer
	glob.WriteByte(1)
	glob.WriteByte(0x7f) // i32
	glob.WriteByte(0x01) // mutable
	glob.WriteByte(0x41) // i32.const
	glob.Write(sleb128(4096))
	glob.WriteByte(0x0b)
	sec(6, glob.Bytes())

	// Export section: memory, alloc, run, spin_calls
	var exp bytes.Buffer
	exp.WriteByte(4)
	exp.Write(wasmStr("memory"))
	exp.WriteByte(0x02)
	exp.WriteByte(0)
	exp.Write(wasmStr("alloc"))
	exp.WriteByte(0x00)
	exp.WriteByte(1)
	exp.Write(wasmStr("run"))
	exp.WriteByte(0x00)
	exp.WriteByte(2)
	exp.Write(wasmStr("spin_calls"))
	exp.WriteByte(0x00)
	exp.WriteByte(3)
	sec(7, exp.Bytes())

	// Code section:
	// func 1 (alloc): local 0 = n, local 1 = ptr
	var allocBody bytes.Buffer
	allocBody.Write([]byte{1, 1, 0x7f}) // 1 local i32
	allocBody.Write([]byte{
		0x23, 0, // global.get 0
		0x22, 1, // local.tee 1
		0x20, 0, // local.get 0
		0x6a,    // i32.add
		0x24, 0, // global.set 0
		0x20, 1, // local.get 1
		0x0b, // end
	})

	// func 2 (run): local 0 = in_ptr, local 1 = in_len, local 2 = idx (newline pos)
	// Finds first '\n' (0x0a) in [in_ptr, in_ptr+in_len):
	//   op = [in_ptr, idx), payload = [in_ptr+idx+1, in_len-idx-1)
	// Calls host_call(in_ptr, idx, in_ptr+idx+1, in_len-idx-1).
	var runBody bytes.Buffer
	runBody.Write([]byte{1, 1, 0x7f}) // local 2: idx
	runBody.Write([]byte{
		0x41, 0, // i32.const 0
		0x21, 2, // local.set 2
		0x02, 0x40, // block
		0x03, 0x40, // loop
		0x20, 2, // local.get 2 (idx)
		0x20, 1, // local.get 1 (in_len)
		0x4f,    // i32.ge_u
		0x0d, 1, // br_if 1 (break)
		0x20, 0, // local.get 0
		0x20, 2, // local.get 2
		0x6a,       // i32.add
		0x2d, 0, 0, // i32.load8_u
		0x41, 0x0a, // i32.const '\n'
		0x46,    // i32.eq
		0x0d, 1, // br_if 1 (found)
		0x20, 2,
		0x41, 1,
		0x6a,
		0x21, 2,
		0x0c, 0, // br 0 (continue)
		0x0b, // end loop
		0x0b, // end block
		// host_call(in_ptr, idx, in_ptr+idx+1, in_len-idx-1)
		0x20, 0, // op_ptr = in_ptr
		0x20, 2, // op_len = idx
		0x20, 0,
		0x20, 2,
		0x6a,
		0x41, 1,
		0x6a, // req_ptr = in_ptr + idx + 1
		0x20, 1,
		0x20, 2,
		0x6b,
		0x41, 1,
		0x6b,    // req_len = in_len - idx - 1
		0x10, 0, // call 0 (host_call)
		0x0b, // end
	})

	// func 3 (spin_calls): local 0 = n, local 1 = i
	// Calls host_call("ping", "{}") n times (stored in static data at 0..6).
	var spinBody bytes.Buffer
	spinBody.Write([]byte{1, 1, 0x7f}) // local 1: i
	spinBody.Write([]byte{
		0x41, 0,
		0x21, 1,
		0x02, 0x40, // block
		0x03, 0x40, // loop
		0x20, 1,
		0x20, 0,
		0x4f,    // i32.ge_u
		0x0d, 1, // br_if 1
		0x41, 0, // op_ptr = 0 ("ping")
		0x41, 4, // op_len = 4
		0x41, 4, // req_ptr = 4 ("{}")
		0x41, 2, // req_len = 2
		0x10, 0, // call host_call
		0x1a, // drop i64
		0x20, 1,
		0x41, 1,
		0x6a,
		0x21, 1,
		0x0c, 0,
		0x0b, // end loop
		0x0b, // end block
		0x20, 1,
		0x0b, // end
	})

	var code bytes.Buffer
	code.WriteByte(3)
	for _, b := range [][]byte{allocBody.Bytes(), runBody.Bytes(), spinBody.Bytes()} {
		code.Write(uleb128(uint32(len(b))))
		code.Write(b)
	}
	sec(10, code.Bytes())

	// Data section: "ping{}" at offset 0
	var data bytes.Buffer
	data.WriteByte(1)    // 1 segment
	data.WriteByte(0)    // memory 0
	data.WriteByte(0x41) // i32.const 0
	data.WriteByte(0)
	data.WriteByte(0x0b)
	raw := []byte("ping{}")
	data.Write(uleb128(uint32(len(raw))))
	data.Write(raw)
	sec(11, data.Bytes())

	return mod.Bytes()
}

func uleb128(v uint32) []byte {
	var out []byte
	for {
		b := byte(v & 0x7f)
		v >>= 7
		if v != 0 {
			b |= 0x80
		}
		out = append(out, b)
		if v == 0 {
			return out
		}
	}
}

func wasmStr(s string) []byte {
	var b bytes.Buffer
	b.Write(uleb128(uint32(len(s))))
	b.WriteString(s)
	return b.Bytes()
}

func sleb128(v int32) []byte {
	var out []byte
	for {
		b := byte(v & 0x7f)
		v >>= 7
		if (v == 0 && b&0x40 == 0) || (v == -1 && b&0x40 != 0) {
			out = append(out, b)
			return out
		}
		out = append(out, b|0x80)
	}
}

func TestHostCallBridgeInsideSandbox(t *testing.T) {
	sup := startTestSupervisor(t, SupervisorOptions{
		ConfigEnabled: true,
		Limits: Limits{
			Concurrency:        2,
			DefaultCallTimeout: 3 * time.Second,
			MaxCallTimeout:     5 * time.Second,
		},
	})

	wasm := wasmHostCallModule()
	var seenOp string
	var seenPayload string
	res, err := sup.InvokeWithHost(context.Background(), InvokeRequest{
		Wasm:     wasm,
		Function: "run",
		Input:    []byte("kv.get\n{\"key\":\"greeting\"}"),
	}, func(ctx context.Context, op string, payload []byte) ([]byte, error) {
		seenOp = op
		seenPayload = string(payload)
		return []byte(`{"found":true,"value":"aGVsbG8="}`), nil
	})
	if err != nil {
		t.Fatalf("InvokeWithHost failed: %v", err)
	}
	if seenOp != "kv.get" || seenPayload != `{"key":"greeting"}` {
		t.Fatalf("unexpected host call args: op=%q payload=%q", seenOp, seenPayload)
	}
	var env struct {
		OK   bool `json:"ok"`
		Data struct {
			Found bool   `json:"found"`
			Value string `json:"value"`
		} `json:"data"`
	}
	if err := json.Unmarshal(res.Output, &env); err != nil {
		t.Fatalf("unmarshal response %q: %v", string(res.Output), err)
	}
	if !env.OK || !env.Data.Found || env.Data.Value != "aGVsbG8=" {
		t.Fatalf("unexpected host response: %+v", env)
	}

	// Structured HostCallError must surface cleanly to the plugin.
	resErr, err := sup.InvokeWithHost(context.Background(), InvokeRequest{
		Wasm:     wasm,
		Function: "run",
		Input:    []byte("kv.set\n{\"key\":\"k\"}"),
	}, func(ctx context.Context, op string, payload []byte) ([]byte, error) {
		return nil, &HostCallError{Code: "permission_denied", Message: "storage.kv not granted"}
	})
	if err != nil {
		t.Fatalf("InvokeWithHost error case failed: %v", err)
	}
	if !strings.Contains(string(resErr.Output), `"code":"permission_denied"`) {
		t.Fatalf("expected permission_denied envelope, got %s", string(resErr.Output))
	}
}

func TestHostCallRejectsForgedInvokeIDAndEnforcesBudget(t *testing.T) {
	sup := startTestSupervisor(t, SupervisorOptions{
		ConfigEnabled: true,
		Limits: Limits{
			Concurrency:        2,
			DefaultCallTimeout: 3 * time.Second,
		},
	})

	// 1. Forged/unregistered invoke_id on direct Invoke must be refused by the server.
	wasm := wasmHostCallModule()
	res, err := sup.Invoke(context.Background(), InvokeRequest{
		InvokeID: "forged-invoke-id-0000",
		Wasm:     wasm,
		Function: "run",
		Input:    []byte("kv.get\n{\"key\":\"secret\"}"),
	})
	if err != nil {
		t.Fatalf("Invoke with forged ID returned transport error: %v", err)
	}
	if !strings.Contains(string(res.Output), `"code":"invalid_invoke"`) {
		t.Fatalf("expected invalid_invoke for forged invoke_id, got %s", string(res.Output))
	}

	// 2. Host call budget caps a single invocation at MaxHostCallsPerInvoke (64).
	var handlerCalls atomic.Int64
	_, err = sup.InvokeWithHost(context.Background(), InvokeRequest{
		Wasm:     wasm,
		Function: "run",
		Input:    []byte("ping\n{}"),
	}, func(ctx context.Context, op string, payload []byte) ([]byte, error) {
		handlerCalls.Add(1)
		return []byte(`{"pong":true}`), nil
	})
	if err != nil {
		t.Fatalf("single ping failed: %v", err)
	}
	if handlerCalls.Load() != 1 {
		t.Fatalf("expected 1 call, got %d", handlerCalls.Load())
	}

	// Directly invoke dispatchHostCall with an active invocation to prove exact cap.
	invID := "budget-test-id"
	sup.invokesMu.Lock()
	sup.activeInvokes[invID] = &activeInvoke{
		ctx: context.Background(),
		handler: func(ctx context.Context, op string, payload []byte) ([]byte, error) {
			return []byte(`{}`), nil
		},
		maxCalls: MaxHostCallsPerInvoke,
	}
	sup.invokesMu.Unlock()
	defer func() {
		sup.invokesMu.Lock()
		delete(sup.activeInvokes, invID)
		sup.invokesMu.Unlock()
	}()

	for i := 0; i < MaxHostCallsPerInvoke; i++ {
		resp := sup.dispatchHostCall(hostCallReq{CallID: uint64(i + 1), InvokeID: invID, Op: "kv.get"})
		if !resp.OK {
			t.Fatalf("call %d unexpectedly failed: %+v", i+1, resp)
		}
	}
	over := sup.dispatchHostCall(hostCallReq{CallID: 999, InvokeID: invID, Op: "kv.get"})
	if over.OK || over.Code != "call_limit" {
		t.Fatalf("expected call_limit on call %d, got %+v", MaxHostCallsPerInvoke+1, over)
	}
}

func TestHostCallRejectsUnauthorizedWasmImports(t *testing.T) {
	// Build a module trying to import wasi_snapshot_preview1.fd_write.
	var mod bytes.Buffer
	mod.Write([]byte{0x00, 'a', 's', 'm', 0x01, 0x00, 0x00, 0x00})
	sec := func(id byte, payload []byte) {
		mod.WriteByte(id)
		mod.Write(uleb128(uint32(len(payload))))
		mod.Write(payload)
	}
	sec(1, []byte{1, 0x60, 0, 0})
	var imp bytes.Buffer
	imp.WriteByte(1)
	imp.Write(wasmStr("wasi_snapshot_preview1"))
	imp.Write(wasmStr("fd_write"))
	imp.WriteByte(0x00)
	imp.WriteByte(0)
	sec(2, imp.Bytes())

	eng := NewEngine(context.Background(), Limits{})
	defer func() { _ = eng.Close(context.Background()) }()
	_, err := eng.Invoke(context.Background(), InvokeRequest{Wasm: mod.Bytes()})
	if !errors.Is(err, ErrInvalidModule) {
		t.Fatalf("expected ErrInvalidModule for WASI import, got %v", err)
	}
}

func TestHostCallRedactsErrorsRecoversPanicsAndRejectsInvalidJSON(t *testing.T) {
	var logMu sync.Mutex
	var logs []string
	sup := startTestSupervisor(t, SupervisorOptions{
		ConfigEnabled: true,
		Limits: Limits{
			Concurrency:        2,
			DefaultCallTimeout: 3 * time.Second,
			MaxCallTimeout:     5 * time.Second,
		},
		Logf: func(format string, args ...any) {
			logMu.Lock()
			logs = append(logs, fmt.Sprintf(format, args...))
			logMu.Unlock()
		},
	})
	getLogs := func() string {
		logMu.Lock()
		defer logMu.Unlock()
		return strings.Join(logs, "\n")
	}

	wasm := wasmHostCallModule()

	// 1. Raw Go / database errors must never leak to the plugin; fixed code + text returned, real error logged.
	resRaw, err := sup.InvokeWithHost(context.Background(), InvokeRequest{
		PluginKey: "org.example.errtest",
		Wasm:      wasm,
		Function:  "run",
		Input:     []byte("db.query\n{}"),
	}, func(ctx context.Context, op string, payload []byte) ([]byte, error) {
		return nil, errors.New("pq: password authentication failed for secret_db_user")
	})
	if err != nil {
		t.Fatalf("InvokeWithHost raw error failed: %v", err)
	}
	var env struct {
		OK    bool   `json:"ok"`
		Code  string `json:"code"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(resRaw.Output, &env); err != nil {
		t.Fatalf("unmarshal raw error response %q: %v", string(resRaw.Output), err)
	}
	if env.OK || env.Code != "host_error" || env.Error != "host call failed" {
		t.Fatalf("expected fixed host_error/host call failed, got %+v", env)
	}
	if strings.Contains(string(resRaw.Output), "secret_db_user") || strings.Contains(string(resRaw.Output), "pq:") {
		t.Fatalf("raw error leaked into plugin response: %s", string(resRaw.Output))
	}
	if !strings.Contains(getLogs(), "secret_db_user") {
		t.Fatalf("expected real error logged on server, got logs:\n%s", getLogs())
	}

	// 2. Handler returning non-JSON must immediately return fixed host_error (never hang until timeout).
	start := time.Now()
	resBadJSON, err := sup.InvokeWithHost(context.Background(), InvokeRequest{
		PluginKey: "org.example.badjson",
		Wasm:      wasm,
		Function:  "run",
		Input:     []byte("broken.json\n{}"),
		Timeout:   2 * time.Second,
	}, func(ctx context.Context, op string, payload []byte) ([]byte, error) {
		return []byte("<<<not-json>>>"), nil
	})
	if err != nil {
		t.Fatalf("InvokeWithHost invalid JSON failed: %v", err)
	}
	if time.Since(start) > 1500*time.Millisecond {
		t.Fatalf("invalid JSON response waited too long (%v), expected immediate fixed error", time.Since(start))
	}
	env = struct {
		OK    bool   `json:"ok"`
		Code  string `json:"code"`
		Error string `json:"error"`
	}{}
	if err := json.Unmarshal(resBadJSON.Output, &env); err != nil {
		t.Fatalf("unmarshal bad JSON response %q: %v", string(resBadJSON.Output), err)
	}
	if env.OK || env.Code != "host_error" || env.Error != "host call failed" {
		t.Fatalf("expected fixed host_error for invalid JSON handler output, got %+v", env)
	}

	// 3. Handler panic must be recovered, logged, answered with fixed error, and counted against the plugin.
	resPanic, err := sup.InvokeWithHost(context.Background(), InvokeRequest{
		PluginKey: "org.example.panicker",
		Wasm:      wasm,
		Function:  "run",
		Input:     []byte("boom\n{}"),
	}, func(ctx context.Context, op string, payload []byte) ([]byte, error) {
		panic("internal secret panic value 9981")
	})
	if err != nil {
		t.Fatalf("InvokeWithHost panic failed: %v", err)
	}
	env = struct {
		OK    bool   `json:"ok"`
		Code  string `json:"code"`
		Error string `json:"error"`
	}{}
	if err := json.Unmarshal(resPanic.Output, &env); err != nil {
		t.Fatalf("unmarshal panic response %q: %v", string(resPanic.Output), err)
	}
	if env.OK || env.Code != "host_error" || env.Error != "host call failed" {
		t.Fatalf("expected fixed host_error after panic, got %+v", env)
	}
	if strings.Contains(string(resPanic.Output), "9981") {
		t.Fatalf("panic detail leaked into plugin response: %s", string(resPanic.Output))
	}
	if !strings.Contains(getLogs(), "internal secret panic value 9981") {
		t.Fatalf("expected panic logged on server, got logs:\n%s", getLogs())
	}
	if got := sup.PluginPanicCount("org.example.panicker"); got != 1 {
		t.Fatalf("expected panic count 1 for org.example.panicker, got %d", got)
	}
	// Trigger remaining panics up to MaxHostCallPanicsPerPlugin, then verify plugin_faulted refuses further calls.
	for i := 1; i < MaxHostCallPanicsPerPlugin; i++ {
		_, err := sup.InvokeWithHost(context.Background(), InvokeRequest{
			PluginKey: "org.example.panicker",
			Wasm:      wasm,
			Function:  "run",
			Input:     []byte("boom\n{}"),
		}, func(ctx context.Context, op string, payload []byte) ([]byte, error) {
			panic("repeat panic")
		})
		if err != nil {
			t.Fatalf("panic %d invoke error: %v", i+1, err)
		}
	}
	if got := sup.PluginPanicCount("org.example.panicker"); got != MaxHostCallPanicsPerPlugin {
		t.Fatalf("expected panic count %d, got %d", MaxHostCallPanicsPerPlugin, got)
	}
	var calledAfterFault atomic.Bool
	resFaulted, err := sup.InvokeWithHost(context.Background(), InvokeRequest{
		PluginKey: "org.example.panicker",
		Wasm:      wasm,
		Function:  "run",
		Input:     []byte("ok\n{}"),
	}, func(ctx context.Context, op string, payload []byte) ([]byte, error) {
		calledAfterFault.Store(true)
		return []byte(`{"ok":true}`), nil
	})
	if err != nil {
		t.Fatalf("faulted invoke error: %v", err)
	}
	if calledAfterFault.Load() {
		t.Fatal("handler should not run after plugin panic cap was exceeded")
	}
	if !strings.Contains(string(resFaulted.Output), `"code":"plugin_faulted"`) {
		t.Fatalf("expected plugin_faulted response, got %s", string(resFaulted.Output))
	}
}

func TestHostCallPerPluginRateLimit(t *testing.T) {
	sup := startTestSupervisor(t, SupervisorOptions{
		ConfigEnabled: true,
		Limits: Limits{
			Concurrency:        2,
			DefaultCallTimeout: 3 * time.Second,
		},
	})
	sup.SetHostCallRateLimit(5)

	invA := "rate-a"
	invB := "rate-b"
	sup.invokesMu.Lock()
	sup.activeInvokes[invA] = &activeInvoke{
		ctx:       context.Background(),
		pluginKey: "org.example.plugin-a",
		handler:   func(ctx context.Context, op string, payload []byte) ([]byte, error) { return []byte(`{}`), nil },
		maxCalls:  MaxHostCallsPerInvoke,
	}
	sup.activeInvokes[invB] = &activeInvoke{
		ctx:       context.Background(),
		pluginKey: "org.example.plugin-b",
		handler:   func(ctx context.Context, op string, payload []byte) ([]byte, error) { return []byte(`{}`), nil },
		maxCalls:  MaxHostCallsPerInvoke,
	}
	sup.invokesMu.Unlock()
	defer func() {
		sup.invokesMu.Lock()
		delete(sup.activeInvokes, invA)
		delete(sup.activeInvokes, invB)
		sup.invokesMu.Unlock()
	}()

	for i := 0; i < 5; i++ {
		resp := sup.dispatchHostCall(hostCallReq{CallID: uint64(i + 1), InvokeID: invA, Op: "kv.get"})
		if !resp.OK {
			t.Fatalf("plugin A call %d failed unexpectedly: %+v", i+1, resp)
		}
	}
	limited := sup.dispatchHostCall(hostCallReq{CallID: 6, InvokeID: invA, Op: "kv.get"})
	if limited.OK || limited.Code != "rate_limited" {
		t.Fatalf("expected rate_limited on plugin A call 6, got %+v", limited)
	}
	// Separate plugin B keeps its own per-second budget.
	respB := sup.dispatchHostCall(hostCallReq{CallID: 1, InvokeID: invB, Op: "kv.get"})
	if !respB.OK {
		t.Fatalf("plugin B should not be affected by plugin A rate limit: %+v", respB)
	}
}

func TestHostCallBridgeFloodAndWriteTimeoutTerminateHelper(t *testing.T) {
	// 1. Flood test on a socketpair where the helper side NEVER reads responses:
	// server must cap in-flight goroutines and terminate the bridge promptly.
	sup, err := NewSupervisor(SupervisorOptions{ConfigEnabled: false})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sup.Close() }()

	sup.maxInFlightCalls = 16
	sup.hostWriteTimeout = 200 * time.Millisecond

	termCh := make(chan string, 1)
	sup.bridgeTerminateCb = func(reason string) {
		select {
		case termCh <- reason:
		default:
		}
	}

	parent, child, err := makeCallbackSocketPair()
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = parent.Close()
		_ = child.Close()
	}()

	done := make(chan struct{})
	go func() {
		sup.serveHostCalls(nil, parent)
		close(done)
	}()

	goroutinesBefore := runtime.NumGoroutine()
	frame, _ := json.Marshal(hostCallReq{CallID: 1, InvokeID: "missing", Op: "ping"})
	// Flood frames continuously without ever reading from child.
	floodDone := make(chan int, 1)
	go func() {
		sent := 0
		for i := 0; i < 50000; i++ {
			if err := writeFrame(child, frame); err != nil {
				break
			}
			sent++
		}
		floodDone <- sent
	}()

	select {
	case reason := <-termCh:
		t.Logf("flood bridge terminated cleanly: %s", reason)
	case <-time.After(3 * time.Second):
		t.Fatal("serveHostCalls did not terminate during unread frame flood")
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("serveHostCalls did not exit after termination")
	}
	sent := <-floodDone
	goroutinesAfter := runtime.NumGoroutine()
	if goroutinesAfter > goroutinesBefore+64 {
		t.Fatalf("goroutine leak during flood: before=%d after=%d sent=%d", goroutinesBefore, goroutinesAfter, sent)
	}

	// 2. Write-timeout test with a single frame over an unbuffered net.Pipe whose
	// reader never drains: write deadline must fire and terminate the bridge.
	sup2, err := NewSupervisor(SupervisorOptions{ConfigEnabled: false})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sup2.Close() }()
	sup2.maxInFlightCalls = 16
	sup2.hostWriteTimeout = 150 * time.Millisecond
	term2 := make(chan string, 1)
	sup2.bridgeTerminateCb = func(reason string) {
		select {
		case term2 <- reason:
		default:
		}
	}
	srvConn, cliConn := net.Pipe()
	defer func() {
		_ = srvConn.Close()
		_ = cliConn.Close()
	}()
	done2 := make(chan struct{})
	go func() {
		sup2.serveHostCalls(nil, srvConn)
		close(done2)
	}()
	if err := writeFrame(cliConn, frame); err != nil {
		t.Fatalf("write single frame: %v", err)
	}
	select {
	case reason := <-term2:
		if !strings.Contains(reason, "write failed") {
			t.Fatalf("expected write timeout termination, got %q", reason)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("expected write timeout to terminate bridge")
	}
	select {
	case <-done2:
	case <-time.After(2 * time.Second):
		t.Fatal("serveHostCalls did not exit after write timeout")
	}
}

func TestHostCallBrokenFrameRestartsHelper(t *testing.T) {
	sup := startTestSupervisor(t, SupervisorOptions{
		ConfigEnabled: true,
		Limits: Limits{
			Concurrency:        2,
			DefaultCallTimeout: 3 * time.Second,
			BackoffMin:         50 * time.Millisecond,
			BackoffMax:         200 * time.Millisecond,
		},
	})
	firstPID := sup.Status().HelperPID
	if firstPID <= 0 {
		t.Fatalf("expected running helper, got status %+v", sup.Status())
	}

	// Simulate a broken frame directly on a serveHostCalls attached to the live proc:
	// reading a 0-length frame must terminate the live helper so the supervisor restarts it.
	sup.mu.Lock()
	liveProc := sup.proc
	sup.mu.Unlock()
	if liveProc == nil {
		t.Fatal("expected live helperProc")
	}

	srvConn, cliConn := net.Pipe()
	defer func() {
		_ = srvConn.Close()
		_ = cliConn.Close()
	}()
	go sup.serveHostCalls(liveProc, srvConn)

	// Send invalid 0-length frame header.
	var zeroHdr [4]byte
	binary.BigEndian.PutUint32(zeroHdr[:], 0)
	_, _ = cliConn.Write(zeroHdr[:])

	waitUntil(t, 5*time.Second, "helper restarted after broken bridge frame", func() bool {
		st := sup.Status()
		return st.HelperRunning && st.HelperPID > 0 && st.HelperPID != firstPID
	})

	// Confirm the restarted helper has a working host call bridge.
	res, err := sup.InvokeWithHost(context.Background(), InvokeRequest{
		Wasm:     wasmHostCallModule(),
		Function: "run",
		Input:    []byte("ping\n{}"),
	}, func(ctx context.Context, op string, payload []byte) ([]byte, error) {
		return []byte(`{"pong":true}`), nil
	})
	if err != nil {
		t.Fatalf("InvokeWithHost after restart failed: %v", err)
	}
	if !strings.Contains(string(res.Output), `"pong":true`) {
		t.Fatalf("unexpected post-restart response: %s", string(res.Output))
	}
}
