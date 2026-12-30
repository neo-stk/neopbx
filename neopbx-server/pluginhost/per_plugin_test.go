package pluginhost

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func TestPerPluginHelpersIsolateProcessFolderBridgeAndCrashes(t *testing.T) {
	var logMu sync.Mutex
	var logs []string
	sup, err := NewSupervisor(SupervisorOptions{
		ConfigEnabled: true,
		LazyStart:     true,
		Limits: Limits{
			Concurrency:    2,
			HealthInterval: 50 * time.Millisecond,
			IdleTimeout:    time.Minute,
		},
		Logf: func(format string, args ...any) {
			logMu.Lock()
			logs = append(logs, fmt.Sprintf(format, args...))
			logMu.Unlock()
		},
	})
	if err != nil {
		t.Fatalf("NewSupervisor: %v", err)
	}
	t.Cleanup(func() { _ = sup.Close() })

	// LazyStart starts zero helpers until a plugin is actually used.
	if st := sup.Status(); st.HelperRunning || st.RunningHelpers != 0 {
		t.Fatalf("expected 0 helpers at idle start, got %+v", st)
	}

	wasm := wasmHostCallModule()
	resA, err := sup.InvokeWithHost(context.Background(), InvokeRequest{
		PluginKey: "org.example.alpha",
		Wasm:      wasm,
		Function:  "run",
		Input:     []byte("ping\n{}"),
	}, func(ctx context.Context, op string, payload []byte) ([]byte, error) {
		return []byte(`{"who":"alpha"}`), nil
	})
	if err != nil || !strings.Contains(string(resA.Output), `"who":"alpha"`) {
		t.Fatalf("alpha invoke failed: res=%q err=%v", string(resA.Output), err)
	}

	resB, err := sup.InvokeWithHost(context.Background(), InvokeRequest{
		PluginKey: "org.example.beta",
		Wasm:      wasm,
		Function:  "run",
		Input:     []byte("ping\n{}"),
	}, func(ctx context.Context, op string, payload []byte) ([]byte, error) {
		return []byte(`{"who":"beta"}`), nil
	})
	if err != nil || !strings.Contains(string(resB.Output), `"who":"beta"`) {
		t.Fatalf("beta invoke failed: res=%q err=%v", string(resB.Output), err)
	}

	pidA := sup.HelperPIDFor("org.example.alpha")
	pidB := sup.HelperPIDFor("org.example.beta")
	if pidA <= 0 || pidB <= 0 || pidA == pidB {
		t.Fatalf("expected distinct live helper PIDs, got alpha=%d beta=%d", pidA, pidB)
	}

	// Each plugin has its own private 0700 socket directory.
	dirA := filepath.Join(sup.socketDir, workerDirName("org.example.alpha"))
	dirB := filepath.Join(sup.socketDir, workerDirName("org.example.beta"))
	if dirA == dirB {
		t.Fatalf("expected distinct socket dirs, both %s", dirA)
	}
	for _, dir := range []string{dirA, dirB} {
		fi, err := os.Stat(dir)
		if err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o700 {
			t.Fatalf("expected 0700 dir at %s, got fi=%v err=%v", dir, fi, err)
		}
	}

	// Status lists both helpers with their live PIDs and memory stats.
	st := sup.Status()
	if st.RunningHelpers != 2 || len(st.Helpers) != 2 {
		t.Fatalf("expected 2 helpers in Status, got RunningHelpers=%d len=%d", st.RunningHelpers, len(st.Helpers))
	}
	for _, h := range st.Helpers {
		if !h.Running || h.PID <= 0 || h.RSSBytes == 0 || h.MemoryLimitBytes == 0 {
			t.Fatalf("expected populated helper status with memory, got %+v", h)
		}
	}

	// Cross-plugin bridge isolation: alpha's bridge MUST refuse beta's active invoke_id.
	betaInvID := "beta-secret-invoke"
	sup.invokesMu.Lock()
	sup.activeInvokes[betaInvID] = &activeInvoke{
		ctx:       context.Background(),
		pluginKey: "org.example.beta",
		handler: func(ctx context.Context, op string, payload []byte) ([]byte, error) {
			return []byte(`{"leaked":true}`), nil
		},
		maxCalls: MaxHostCallsPerInvoke,
	}
	sup.invokesMu.Unlock()
	defer func() {
		sup.invokesMu.Lock()
		delete(sup.activeInvokes, betaInvID)
		sup.invokesMu.Unlock()
	}()
	crossResp := sup.dispatchHostCallFor("org.example.alpha", hostCallReq{CallID: 1, InvokeID: betaInvID, Op: "kv.get"})
	if crossResp.OK || crossResp.Code != "invalid_invoke" {
		t.Fatalf("alpha bridge must reject beta invoke_id, got %+v", crossResp)
	}

	// Killing alpha's helper must NOT disturb beta's helper and must log the real
	// exit cause (not "broken host call frame: EOF") without counting a bridge fault.
	killProcessGroup(pidA, syscall.SIGKILL)
	waitUntil(t, 2*time.Second, "alpha exited after SIGKILL", func() bool {
		return sup.HelperPIDFor("org.example.alpha") == 0
	})
	if got := sup.HelperPIDFor("org.example.beta"); got != pidB {
		t.Fatalf("beta helper PID changed after alpha crash: got %d, want %d", got, pidB)
	}
	// Beta continues answering invocations on its same helper.
	if _, err := sup.InvokeWithHost(context.Background(), InvokeRequest{
		PluginKey: "org.example.beta",
		Wasm:      wasm,
		Function:  "run",
		Input:     []byte("ping\n{}"),
	}, func(ctx context.Context, op string, payload []byte) ([]byte, error) {
		return []byte(`{"ok":true}`), nil
	}); err != nil {
		t.Fatalf("beta invoke after alpha kill failed: %v", err)
	}

	time.Sleep(100 * time.Millisecond)
	logMu.Lock()
	joinedLogs := strings.Join(logs, "\n")
	logMu.Unlock()
	if strings.Contains(joinedLogs, "broken host call frame: EOF") {
		t.Fatalf("normal helper kill must not be logged as broken host call frame EOF:\n%s", joinedLogs)
	}
	if !strings.Contains(joinedLogs, "exited unexpectedly") {
		t.Fatalf("expected real helper exit cause in logs:\n%s", joinedLogs)
	}
	for _, h := range sup.Status().Helpers {
		if h.PluginKey == "org.example.alpha" && h.BridgeFaults != 0 {
			t.Fatalf("SIGKILL must not count as a bridge fault, got %+v", h)
		}
	}
}

func TestPerPluginIdleShutdownAndKeepAliveHold(t *testing.T) {
	sup, err := NewSupervisor(SupervisorOptions{
		ConfigEnabled: true,
		LazyStart:     true,
		Limits: Limits{
			Concurrency:    2,
			HealthInterval: 40 * time.Millisecond,
			IdleTimeout:    250 * time.Millisecond,
		},
	})
	if err != nil {
		t.Fatalf("NewSupervisor: %v", err)
	}
	t.Cleanup(func() { _ = sup.Close() })

	wasm := wasmReturn42()
	releaseA := sup.HoldPlugin("org.example.held")
	if _, err := sup.Invoke(context.Background(), InvokeRequest{PluginKey: "org.example.held", Wasm: wasm, Function: "run"}); err != nil {
		t.Fatalf("held invoke: %v", err)
	}
	if _, err := sup.Invoke(context.Background(), InvokeRequest{PluginKey: "org.example.idle", Wasm: wasm, Function: "run"}); err != nil {
		t.Fatalf("idle invoke: %v", err)
	}
	pidHeld := sup.HelperPIDFor("org.example.held")
	dirIdle := filepath.Join(sup.socketDir, workerDirName("org.example.idle"))

	// Unheld idle helper shuts down and cleans up its folder; held helper stays running.
	waitUntil(t, 2*time.Second, "idle helper reaped and socket dir removed", func() bool {
		if sup.HelperPIDFor("org.example.idle") != 0 {
			return false
		}
		_, err := os.Stat(dirIdle)
		return os.IsNotExist(err)
	})
	if got := sup.HelperPIDFor("org.example.held"); got != pidHeld {
		t.Fatalf("held helper should stay running with pid %d, got %d", pidHeld, got)
	}

	// Releasing the hold allows the previously held helper to reap cleanly when idle.
	releaseA()
	waitUntil(t, 2*time.Second, "released helper reaped", func() bool {
		return sup.HelperPIDFor("org.example.held") == 0 && sup.Status().RunningHelpers == 0
	})
}

func TestPerPluginGlobalMemoryBudgetLRUEvictionAndCapacityError(t *testing.T) {
	// Verify 1 GB machine sizing caps concurrent helpers to protect calls.
	lim1G := DefaultLimitsFor(1, 1<<30)
	if lim1G.MaxHelpers != 2 || lim1G.TotalMemoryBytes > 256<<20 {
		t.Fatalf("expected 1 GB server cap of 2 helpers / <=256 MiB total, got MaxHelpers=%d Total=%d MiB",
			lim1G.MaxHelpers, lim1G.TotalMemoryBytes>>20)
	}

	sup, err := NewSupervisor(SupervisorOptions{
		ConfigEnabled: true,
		LazyStart:     true,
		Limits: Limits{
			Concurrency:       2,
			HelperMemoryBytes: 128 << 20,
			TotalMemoryBytes:  256 << 20,
			MaxHelpers:        2,
			IdleTimeout:       time.Minute,
		},
	})
	if err != nil {
		t.Fatalf("NewSupervisor: %v", err)
	}
	t.Cleanup(func() { _ = sup.Close() })

	wasm := wasmReturn42()
	if _, err := sup.Invoke(context.Background(), InvokeRequest{PluginKey: "org.example.one", Wasm: wasm, Function: "run"}); err != nil {
		t.Fatalf("invoke one: %v", err)
	}
	time.Sleep(20 * time.Millisecond)
	if _, err := sup.Invoke(context.Background(), InvokeRequest{PluginKey: "org.example.two", Wasm: wasm, Function: "run"}); err != nil {
		t.Fatalf("invoke two: %v", err)
	}
	pidTwo := sup.HelperPIDFor("org.example.two")

	// Starting a third plugin evicts longest-idle plugin "one" while keeping "two".
	if _, err := sup.Invoke(context.Background(), InvokeRequest{PluginKey: "org.example.three", Wasm: wasm, Function: "run"}); err != nil {
		t.Fatalf("invoke three: %v", err)
	}
	if sup.HelperPIDFor("org.example.one") != 0 {
		t.Fatalf("expected longest-idle plugin one evicted, still pid %d", sup.HelperPIDFor("org.example.one"))
	}
	if sup.HelperPIDFor("org.example.two") != pidTwo {
		t.Fatalf("expected plugin two retained at pid %d, got %d", pidTwo, sup.HelperPIDFor("org.example.two"))
	}
	if sup.Status().RunningHelpers != 2 {
		t.Fatalf("expected 2 running helpers after LRU eviction, got %d", sup.Status().RunningHelpers)
	}

	// When every running helper is held (open page / due timer), a new plugin gets ErrHelperCapacity.
	relTwo := sup.HoldPlugin("org.example.two")
	relThree := sup.HoldPlugin("org.example.three")
	defer relTwo()
	defer relThree()

	_, err = sup.Invoke(context.Background(), InvokeRequest{PluginKey: "org.example.one", Wasm: wasm, Function: "run"})
	if !errors.Is(err, ErrHelperCapacity) {
		t.Fatalf("expected ErrHelperCapacity when all helpers are held, got %v", err)
	}
	if sup.HelperPIDFor("org.example.two") != pidTwo {
		t.Fatalf("held plugin two must remain running after capacity refusal")
	}
}

func TestPerPluginFailedStartsAndBridgeFaultLatchIsolateOnePlugin(t *testing.T) {
	dataDir := t.TempDir()
	failBin := filepath.Join(t.TempDir(), "fail-helper")
	if err := os.WriteFile(failBin, []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}

	sup, err := NewSupervisor(SupervisorOptions{
		DataDir:       dataDir,
		ConfigEnabled: true,
		LazyStart:     true,
		Limits: Limits{
			Concurrency:  2,
			StartTimeout: time.Second,
			IdleTimeout:  time.Minute,
		},
	})
	if err != nil {
		t.Fatalf("NewSupervisor: %v", err)
	}
	t.Cleanup(func() { _ = sup.Close() })

	sup.testBinaryForKey = func(key string) string {
		if key == "org.example.broken-start" {
			return failBin
		}
		return ""
	}

	wasm := wasmReturn42()
	// Good plugin starts cleanly first.
	if _, err := sup.Invoke(context.Background(), InvokeRequest{PluginKey: "org.example.good", Wasm: wasm, Function: "run"}); err != nil {
		t.Fatalf("good plugin invoke: %v", err)
	}
	goodPID := sup.HelperPIDFor("org.example.good")

	// Three failed starts latch ONLY org.example.broken-start off.
	for i := 0; i < MaxFailedStarts; i++ {
		if _, err := sup.Invoke(context.Background(), InvokeRequest{PluginKey: "org.example.broken-start", Wasm: wasm, Function: "run"}); err == nil {
			t.Fatalf("broken-start attempt %d unexpectedly succeeded", i+1)
		}
	}
	_, err = sup.Invoke(context.Background(), InvokeRequest{PluginKey: "org.example.broken-start", Wasm: wasm, Function: "run"})
	if !errors.Is(err, ErrPluginDisabled) {
		t.Fatalf("expected ErrPluginDisabled after %d failed starts, got %v", MaxFailedStarts, err)
	}

	// Good plugin is completely unaffected and keeps its PID.
	if sup.HelperPIDFor("org.example.good") != goodPID {
		t.Fatalf("good plugin PID changed: got %d, want %d", sup.HelperPIDFor("org.example.good"), goodPID)
	}
	if _, err := sup.Invoke(context.Background(), InvokeRequest{PluginKey: "org.example.good", Wasm: wasm, Function: "run"}); err != nil {
		t.Fatalf("good plugin failed while broken-start was latched: %v", err)
	}

	// Status reports broken-start as disabled with reason failed_starts.
	foundDisabled := false
	for _, h := range sup.Status().Helpers {
		if h.PluginKey == "org.example.broken-start" && h.Disabled && h.Reason == ReasonFailedStarts {
			foundDisabled = true
		}
	}
	if !foundDisabled {
		t.Fatalf("expected broken-start disabled with reason %q in Status, got %+v", ReasonFailedStarts, sup.Status().Helpers)
	}

	// Re-enabling just broken-start with a working binary recovers it cleanly.
	sup.testBinaryForKey = nil
	if err := sup.EnablePlugin("org.example.broken-start"); err != nil {
		t.Fatalf("EnablePlugin: %v", err)
	}
	if _, err := sup.Invoke(context.Background(), InvokeRequest{PluginKey: "org.example.broken-start", Wasm: wasm, Function: "run"}); err != nil {
		t.Fatalf("broken-start after EnablePlugin failed: %v", err)
	}

	// Repeated broken bridge frames latch ONLY the offending plugin off with reason bridge_fault.
	for i := 0; i < MaxBridgeFaults; i++ {
		if _, err := sup.Invoke(context.Background(), InvokeRequest{PluginKey: "org.example.flaky-bridge", Wasm: wasm, Function: "run"}); err != nil {
			t.Fatalf("flaky-bridge start %d failed: %v", i+1, err)
		}
		sup.mu.Lock()
		proc := sup.workers["org.example.flaky-bridge"].proc
		sup.mu.Unlock()
		if proc == nil {
			t.Fatalf("expected live proc for flaky-bridge on round %d", i+1)
		}
		srvConn, cliConn := net.Pipe()
		go sup.serveHostCalls(proc, srvConn)
		var zeroHdr [4]byte
		binary.BigEndian.PutUint32(zeroHdr[:], 0)
		_, _ = cliConn.Write(zeroHdr[:])
		waitUntil(t, 2*time.Second, "flaky-bridge killed on broken frame", func() bool {
			return sup.HelperPIDFor("org.example.flaky-bridge") == 0
		})
		_ = cliConn.Close()
		_ = srvConn.Close()
	}

	_, err = sup.Invoke(context.Background(), InvokeRequest{PluginKey: "org.example.flaky-bridge", Wasm: wasm, Function: "run"})
	if !errors.Is(err, ErrPluginDisabled) {
		t.Fatalf("expected ErrPluginDisabled after %d bridge faults, got %v", MaxBridgeFaults, err)
	}
	foundBridgeLatch := false
	for _, h := range sup.Status().Helpers {
		if h.PluginKey == "org.example.flaky-bridge" && h.Disabled && h.Reason == ReasonBridgeFault && h.BridgeFaults >= MaxBridgeFaults {
			foundBridgeLatch = true
		}
	}
	if !foundBridgeLatch {
		t.Fatalf("expected flaky-bridge disabled with reason %q in Status, got %+v", ReasonBridgeFault, sup.Status().Helpers)
	}
	// Good plugin still holds its exact same PID.
	if sup.HelperPIDFor("org.example.good") != goodPID {
		t.Fatalf("good plugin disturbed by flaky-bridge faults: got %d, want %d", sup.HelperPIDFor("org.example.good"), goodPID)
	}
}

func TestHostCallFrameRateLimitKillsFloodingHelperEvenWhenReadingResponses(t *testing.T) {
	sup, err := NewSupervisor(SupervisorOptions{ConfigEnabled: false})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sup.Close() })
	sup.SetHostCallFrameRateLimit(15)

	termCh := make(chan string, 1)
	sup.bridgeTerminateCb = func(reason string) {
		select {
		case termCh <- reason:
		default:
		}
	}

	srvConn, cliConn := net.Pipe()
	defer func() {
		_ = srvConn.Close()
		_ = cliConn.Close()
	}()
	done := make(chan struct{})
	go func() {
		sup.serveHostCalls(nil, srvConn)
		close(done)
	}()

	// Actively drain every response on cliConn so write buffers NEVER block,
	// while sending rejected frames faster than the 15 frames/sec limit.
	go func() {
		for {
			if _, err := readFrame(cliConn); err != nil {
				return
			}
		}
	}()

	frame, _ := json.Marshal(hostCallReq{CallID: 1, InvokeID: "missing", Op: "ping"})
	for i := 0; i < 100; i++ {
		if err := writeFrame(cliConn, frame); err != nil {
			break
		}
	}

	select {
	case reason := <-termCh:
		if !strings.Contains(reason, "frame rate limit") {
			t.Fatalf("expected frame rate limit termination, got %q", reason)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("expected frame rate limit to terminate flooding bridge")
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("serveHostCalls did not exit after frame rate limit termination")
	}
}

func TestInvokeLookupStartsColdHelperInTimeAndFallsBackWithoutBlocking(t *testing.T) {
	sup, err := NewSupervisor(SupervisorOptions{
		ConfigEnabled: true,
		LazyStart:     true,
		Limits: Limits{
			Concurrency: 2,
			IdleTimeout: time.Minute,
		},
	})
	if err != nil {
		t.Fatalf("NewSupervisor: %v", err)
	}
	t.Cleanup(func() { _ = sup.Close() })

	// 1. Cold start + lookup completes well within DefaultLookupTimeout.
	start := time.Now()
	res, err := sup.InvokeLookup(context.Background(), InvokeRequest{
		PluginKey: "org.example.crm-lookup",
		Wasm:      wasmHostCallModule(),
		Function:  "run",
		Input:     []byte("lookup\n{\"number\":\"+493023125001\"}"),
	}, func(ctx context.Context, op string, payload []byte) ([]byte, error) {
		return []byte(`{"name":"Ada Lovelace"}`), nil
	})
	if err != nil {
		t.Fatalf("cold InvokeLookup failed: %v", err)
	}
	if !strings.Contains(string(res.Output), "Ada Lovelace") {
		t.Fatalf("unexpected lookup output: %s", string(res.Output))
	}
	if elapsed := time.Since(start); elapsed > DefaultLookupTimeout {
		t.Fatalf("cold InvokeLookup took %v, expected <= %v", elapsed, DefaultLookupTimeout)
	}

	// 2. Hanging lookup plugin falls back promptly at deadline without stalling calls.
	hangStart := time.Now()
	_, err = sup.InvokeLookup(context.Background(), InvokeRequest{
		PluginKey: "org.example.hanging-lookup",
		Wasm:      wasmEndlessLoop(),
		Function:  "run",
		Timeout:   250 * time.Millisecond,
	}, nil)
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("expected ErrTimeout for hanging lookup plugin, got %v", err)
	}
	if elapsed := time.Since(hangStart); elapsed > 1200*time.Millisecond {
		t.Fatalf("hanging InvokeLookup took too long (%v)", elapsed)
	}
}

func TestAssertHandlerRespectsCancelHelper(t *testing.T) {
	AssertHandlerRespectsCancel(t, func(ctx context.Context, op string, payload []byte) ([]byte, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return []byte(`{"ok":true}`), nil
	}, "kv.get", []byte(`{"key":"k"}`))
}
