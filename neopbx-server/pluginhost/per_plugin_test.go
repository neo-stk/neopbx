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

	// Each plugin has its own private 0700 random socket directory.
	dirA := sup.HelperSocketDirFor("org.example.alpha")
	dirB := sup.HelperSocketDirFor("org.example.beta")
	if dirA == "" || dirB == "" || dirA == dirB {
		t.Fatalf("expected distinct socket dirs, got alpha=%q beta=%q", dirA, dirB)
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
	dirIdle := sup.HelperSocketDirFor("org.example.idle")
	if dirIdle == "" {
		t.Fatal("expected live socket dir for idle helper")
	}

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

	// Holding one plugin leaves at least one helper slot reserved so holds alone
	// cannot lock out every other plugin or lookup.
	relTwo, ok := sup.TryHoldPlugin("org.example.two")
	if !ok {
		t.Fatal("expected first TryHoldPlugin on MaxHelpers=2 to succeed")
	}
	defer relTwo()
	if relThree, ok := sup.TryHoldPlugin("org.example.three"); ok {
		relThree()
		t.Fatal("second distinct hold on MaxHelpers=2 must be refused to reserve one slot")
	}

	// When one slot is held and the remaining reserved slot is running an active
	// invocation, a third plugin gets ErrHelperCapacity.
	started := make(chan struct{})
	releaseCall := make(chan struct{})
	doneCall := make(chan error, 1)
	go func() {
		_, callErr := sup.InvokeWithHost(context.Background(), InvokeRequest{
			PluginKey: "org.example.three",
			Wasm:      wasmHostCallModule(),
			Function:  "run",
			Input:     []byte("wait\n{}"),
			Timeout:   3 * time.Second,
		}, func(ctx context.Context, op string, payload []byte) ([]byte, error) {
			close(started)
			select {
			case <-releaseCall:
				return []byte(`{"ok":true}`), nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		})
		doneCall <- callErr
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for active call on plugin three")
	}

	_, err = sup.Invoke(context.Background(), InvokeRequest{PluginKey: "org.example.one", Wasm: wasm, Function: "run"})
	close(releaseCall)
	<-doneCall
	if !errors.Is(err, ErrHelperCapacity) {
		t.Fatalf("expected ErrHelperCapacity when all helpers are held or busy, got %v", err)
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
	sup.SetHostCallFloodRateLimit(40)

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
	// while blasting past the hard flood rate limit (40 frames/sec).
	go func() {
		for {
			if _, err := readFrame(cliConn); err != nil {
				return
			}
		}
	}()

	frame, _ := json.Marshal(hostCallReq{CallID: 1, InvokeID: "missing", Op: "ping"})
	for i := 0; i < 150; i++ {
		if err := writeFrame(cliConn, frame); err != nil {
			break
		}
	}

	select {
	case reason := <-termCh:
		if !strings.Contains(reason, "flood rate limit") {
			t.Fatalf("expected flood rate limit termination, got %q", reason)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("expected flood rate limit to terminate flooding bridge")
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("serveHostCalls did not exit after flood rate limit termination")
	}
}

func TestHighLoadHostCallsReturnRateLimitedWithoutKillingHelper(t *testing.T) {
	sup, err := NewSupervisor(SupervisorOptions{
		ConfigEnabled: true,
		LazyStart:     true,
		Limits: Limits{
			Concurrency: 4,
			IdleTimeout: time.Minute,
		},
	})
	if err != nil {
		t.Fatalf("NewSupervisor: %v", err)
	}
	t.Cleanup(func() { _ = sup.Close() })

	// Set soft frame limit low enough that 4 concurrent callers easily exceed it
	// under ordinary load, while keeping the hard flood limit high.
	sup.SetHostCallRateLimit(500)
	sup.SetHostCallFrameRateLimit(40)
	sup.SetHostCallFloodRateLimit(4000)

	wasm := wasmHostCallModule()
	if _, err := sup.InvokeWithHost(context.Background(), InvokeRequest{
		PluginKey: "org.example.busy",
		Wasm:      wasm,
		Function:  "run",
		Input:     []byte("ping\n{}"),
	}, func(ctx context.Context, op string, payload []byte) ([]byte, error) {
		return []byte(`{"ok":true}`), nil
	}); err != nil {
		t.Fatalf("warmup invoke: %v", err)
	}
	pidBefore := sup.HelperPIDFor("org.example.busy")
	if pidBefore <= 0 {
		t.Fatal("expected live helper PID after warmup")
	}

	var (
		wg          sync.WaitGroup
		mu          sync.Mutex
		okCount     int
		rateLimited int
		otherErr    int
	)
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 25 {
				res, err := sup.InvokeWithHost(context.Background(), InvokeRequest{
					PluginKey: "org.example.busy",
					Wasm:      wasm,
					Function:  "run",
					Input:     []byte("ping\n{}"),
				}, func(ctx context.Context, op string, payload []byte) ([]byte, error) {
					return []byte(`{"ok":true}`), nil
				})
				mu.Lock()
				if err != nil {
					otherErr++
				} else if strings.Contains(string(res.Output), `"code":"rate_limited"`) {
					rateLimited++
				} else if strings.Contains(string(res.Output), `"ok":true`) {
					okCount++
				} else {
					otherErr++
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	if otherErr > 0 {
		t.Fatalf("ordinary load caused %d unexpected errors (ok=%d rate_limited=%d)", otherErr, okCount, rateLimited)
	}
	if rateLimited == 0 {
		t.Fatalf("expected excess calls above soft frame limit to return rate_limited (ok=%d)", okCount)
	}
	if gotPID := sup.HelperPIDFor("org.example.busy"); gotPID != pidBefore {
		t.Fatalf("soft frame rate limit killed helper: pid changed %d -> %d", pidBefore, gotPID)
	}
	for _, h := range sup.Status().Helpers {
		if h.PluginKey == "org.example.busy" {
			if h.Disabled || h.BridgeFaults != 0 {
				t.Fatalf("ordinary load must not count bridge faults or disable plugin, got %+v", h)
			}
		}
	}
}

func TestPerPluginSocketDirsAreRandomAndNeverCollide(t *testing.T) {
	sup, err := NewSupervisor(SupervisorOptions{
		ConfigEnabled: true,
		LazyStart:     true,
		Limits: Limits{
			Concurrency: 2,
			MaxHelpers:  4,
			IdleTimeout: time.Minute,
		},
	})
	if err != nil {
		t.Fatalf("NewSupervisor: %v", err)
	}
	t.Cleanup(func() { _ = sup.Close() })

	// These two plugin IDs share the exact same 32-bit SHA-256 prefix (10714f78).
	const idA = "org.example.col-42052"
	const idB = "org.example.col-45062"
	wasm := wasmReturn42()

	if _, err := sup.Invoke(context.Background(), InvokeRequest{PluginKey: idA, Wasm: wasm, Function: "run"}); err != nil {
		t.Fatalf("invoke A: %v", err)
	}
	if _, err := sup.Invoke(context.Background(), InvokeRequest{PluginKey: idB, Wasm: wasm, Function: "run"}); err != nil {
		t.Fatalf("invoke B: %v", err)
	}
	dirA := sup.HelperSocketDirFor(idA)
	dirB := sup.HelperSocketDirFor(idB)
	if dirA == "" || dirB == "" || dirA == dirB {
		t.Fatalf("colliding-prefix plugin IDs must get distinct random socket dirs, got A=%q B=%q", dirA, dirB)
	}
	pidA := sup.HelperPIDFor(idA)
	pidB := sup.HelperPIDFor(idB)

	// Killing A removes only A's socket directory; B stays healthy in its own directory.
	killProcessGroup(pidA, syscall.SIGKILL)
	waitUntil(t, 2*time.Second, "plugin A exited and its socket dir removed", func() bool {
		if sup.HelperPIDFor(idA) != 0 {
			return false
		}
		_, err := os.Stat(dirA)
		return os.IsNotExist(err)
	})
	if _, err := os.Stat(dirB); err != nil {
		t.Fatalf("plugin B socket dir was disturbed by plugin A exit: %v", err)
	}
	if sup.HelperPIDFor(idB) != pidB {
		t.Fatalf("plugin B PID changed after plugin A exit: got %d want %d", sup.HelperPIDFor(idB), pidB)
	}
	if _, err := sup.Invoke(context.Background(), InvokeRequest{PluginKey: idB, Wasm: wasm, Function: "run"}); err != nil {
		t.Fatalf("plugin B invoke after plugin A exit failed: %v", err)
	}
}

func TestInvokeLookupReturnsAtDeadlineWhenHelperStartHangsOrEvictsFrozenHelpers(t *testing.T) {
	hangBin := filepath.Join(t.TempDir(), "hang-helper")
	if err := os.WriteFile(hangBin, []byte("#!/bin/sh\nexec sleep 30\n"), 0o700); err != nil {
		t.Fatal(err)
	}

	t.Run("hung_start", func(t *testing.T) {
		sup, err := NewSupervisor(SupervisorOptions{
			ConfigEnabled: true,
			LazyStart:     true,
			Limits: Limits{
				Concurrency:  2,
				StartTimeout: 5 * time.Second,
				IdleTimeout:  time.Minute,
			},
		})
		if err != nil {
			t.Fatalf("NewSupervisor: %v", err)
		}
		t.Cleanup(func() { _ = sup.Close() })
		sup.testBinaryForKey = func(key string) string {
			if key == "org.example.hung-start" {
				return hangBin
			}
			return ""
		}

		const budget = 250 * time.Millisecond
		start := time.Now()
		_, err = sup.InvokeLookup(context.Background(), InvokeRequest{
			PluginKey: "org.example.hung-start",
			Wasm:      wasmReturn42(),
			Function:  "run",
			Timeout:   budget,
		}, nil)
		elapsed := time.Since(start)
		if !errors.Is(err, ErrTimeout) {
			t.Fatalf("expected ErrTimeout for hung helper start, got %v", err)
		}
		if elapsed > budget+120*time.Millisecond {
			t.Fatalf("InvokeLookup exceeded its %v budget during hung start (took %v)", budget, elapsed)
		}
	})

	t.Run("evict_frozen_helpers", func(t *testing.T) {
		sup, err := NewSupervisor(SupervisorOptions{
			ConfigEnabled: true,
			LazyStart:     true,
			Limits: Limits{
				Concurrency:       2,
				HelperMemoryBytes: 128 << 20,
				TotalMemoryBytes:  256 << 20,
				MaxHelpers:        2,
				HealthInterval:    time.Minute, // disable watchdog kills so only eviction handles SIGSTOP
				IdleTimeout:       time.Minute,
			},
		})
		if err != nil {
			t.Fatalf("NewSupervisor: %v", err)
		}
		var frozenPIDs []int
		t.Cleanup(func() {
			for _, pid := range frozenPIDs {
				killProcessGroup(pid, syscall.SIGKILL)
			}
			_ = sup.Close()
		})

		wasm := wasmReturn42()
		if _, err := sup.Invoke(context.Background(), InvokeRequest{PluginKey: "org.example.frozen-1", Wasm: wasm, Function: "run"}); err != nil {
			t.Fatal(err)
		}
		if _, err := sup.Invoke(context.Background(), InvokeRequest{PluginKey: "org.example.frozen-2", Wasm: wasm, Function: "run"}); err != nil {
			t.Fatal(err)
		}
		pid1 := sup.HelperPIDFor("org.example.frozen-1")
		pid2 := sup.HelperPIDFor("org.example.frozen-2")
		frozenPIDs = append(frozenPIDs, pid1, pid2)
		killProcessGroup(pid1, syscall.SIGSTOP)
		killProcessGroup(pid2, syscall.SIGSTOP)

		// Lookup has a tight 120ms deadline while both running helpers are frozen with SIGSTOP.
		// It MUST return at its deadline while eviction completes asynchronously in the background.
		const budget = 120 * time.Millisecond
		start := time.Now()
		_, err = sup.InvokeLookup(context.Background(), InvokeRequest{
			PluginKey: "org.example.lookup-3",
			Wasm:      wasm,
			Function:  "run",
			Timeout:   budget,
		}, nil)
		elapsed := time.Since(start)
		if !errors.Is(err, ErrTimeout) {
			t.Fatalf("expected ErrTimeout while evicting frozen helper, got %v", err)
		}
		if elapsed > budget+120*time.Millisecond {
			t.Fatalf("InvokeLookup waited past its %v deadline while evicting frozen helper (took %v)", budget, elapsed)
		}

		// Background eviction finishes SIGKILLing the frozen victim so a later lookup succeeds.
		waitUntil(t, 2*time.Second, "frozen victim evicted in background", func() bool {
			return sup.HelperPIDFor("org.example.frozen-1") == 0
		})
		res, err := sup.InvokeLookup(context.Background(), InvokeRequest{
			PluginKey: "org.example.lookup-3",
			Wasm:      wasm,
			Function:  "run",
		}, nil)
		if err != nil || res.ExitCode != 42 {
			t.Fatalf("lookup after background eviction failed: res=%+v err=%v", res, err)
		}
	})
}

func TestRuntimeCrashesBackOffAndDisableOnlyFaultingPluginWithNotice(t *testing.T) {
	dataDir := t.TempDir()
	sup, err := NewSupervisor(SupervisorOptions{
		DataDir:       dataDir,
		ConfigEnabled: true,
		LazyStart:     true,
		Limits: Limits{
			Concurrency: 2,
			BackoffMin:  120 * time.Millisecond,
			BackoffMax:  1 * time.Second,
			IdleTimeout: time.Minute,
		},
	})
	if err != nil {
		t.Fatalf("NewSupervisor: %v", err)
	}
	t.Cleanup(func() { _ = sup.Close() })

	wasm := wasmReturn42()
	// Healthy sibling plugin must remain undisturbed throughout.
	if _, err := sup.Invoke(context.Background(), InvokeRequest{PluginKey: "org.example.healthy", Wasm: wasm, Function: "run"}); err != nil {
		t.Fatal(err)
	}
	healthyPID := sup.HelperPIDFor("org.example.healthy")

	for round := 1; round <= MaxRuntimeFaults; round++ {
		if _, err := sup.Invoke(context.Background(), InvokeRequest{PluginKey: "org.example.crasher", Wasm: wasm, Function: "run"}); err != nil {
			t.Fatalf("crasher start round %d failed: %v", round, err)
		}
		pid := sup.HelperPIDFor("org.example.crasher")
		if pid <= 0 {
			t.Fatalf("expected live pid on round %d", round)
		}
		killProcessGroup(pid, syscall.SIGKILL)
		waitUntil(t, 2*time.Second, "crasher exited", func() bool {
			return sup.HelperPIDFor("org.example.crasher") == 0
		})
		if round == 1 {
			// Immediately after the first crash, backoff prevents instant tight-loop restarts.
			shortCtx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
			_, bErr := sup.Invoke(shortCtx, InvokeRequest{PluginKey: "org.example.crasher", Wasm: wasm, Function: "run"})
			cancel()
			if !errors.Is(bErr, ErrTimeout) {
				t.Fatalf("expected restart backoff to hold off immediate retry after crash, got %v", bErr)
			}
		}
	}

	// After MaxRuntimeFaults unexpected exits, ONLY crasher is disabled with a clear notice.
	_, err = sup.Invoke(context.Background(), InvokeRequest{PluginKey: "org.example.crasher", Wasm: wasm, Function: "run"})
	if !errors.Is(err, ErrPluginDisabled) {
		t.Fatalf("expected ErrPluginDisabled after %d runtime faults, got %v", MaxRuntimeFaults, err)
	}
	if !strings.Contains(err.Error(), ReasonRuntimeFault) {
		t.Fatalf("expected error notice to mention %q, got %q", ReasonRuntimeFault, err.Error())
	}

	var found bool
	for _, h := range sup.Status().Helpers {
		if h.PluginKey == "org.example.crasher" {
			found = true
			if !h.Disabled || h.Reason != ReasonRuntimeFault || h.RuntimeFaults < MaxRuntimeFaults || h.LastFault == "" {
				t.Fatalf("expected disabled status with notice for crasher, got %+v", h)
			}
		}
	}
	if !found {
		t.Fatal("crasher missing from Status().Helpers")
	}
	if sup.HelperPIDFor("org.example.healthy") != healthyPID {
		t.Fatalf("healthy sibling plugin disturbed: pid %d != %d", sup.HelperPIDFor("org.example.healthy"), healthyPID)
	}

	// Re-enabling crasher clears the latch and backoff.
	if err := sup.EnablePlugin("org.example.crasher"); err != nil {
		t.Fatalf("EnablePlugin: %v", err)
	}
	if _, err := sup.Invoke(context.Background(), InvokeRequest{PluginKey: "org.example.crasher", Wasm: wasm, Function: "run"}); err != nil {
		t.Fatalf("crasher after EnablePlugin failed: %v", err)
	}
}

func TestHoldsReserveOneSlotAndExpireAutomatically(t *testing.T) {
	sup, err := NewSupervisor(SupervisorOptions{
		ConfigEnabled: true,
		LazyStart:     true,
		Limits: Limits{
			Concurrency:       2,
			HelperMemoryBytes: 128 << 20,
			TotalMemoryBytes:  256 << 20,
			MaxHelpers:        2,
			HealthInterval:    40 * time.Millisecond,
			IdleTimeout:       120 * time.Millisecond,
			MaxHoldDuration:   200 * time.Millisecond,
		},
	})
	if err != nil {
		t.Fatalf("NewSupervisor: %v", err)
	}
	t.Cleanup(func() { _ = sup.Close() })

	wasm := wasmReturn42()
	// First hold succeeds; second distinct hold on MaxHelpers=2 is refused so 1 slot stays free.
	_, ok1 := sup.TryHoldPlugin("org.example.one")
	if !ok1 {
		t.Fatal("expected first TryHoldPlugin to succeed")
	}
	if rel2, ok2 := sup.TryHoldPlugin("org.example.two"); ok2 {
		rel2()
		t.Fatal("second distinct hold on MaxHelpers=2 must be refused")
	}

	if _, err := sup.Invoke(context.Background(), InvokeRequest{PluginKey: "org.example.one", Wasm: wasm, Function: "run"}); err != nil {
		t.Fatal(err)
	}
	if _, err := sup.Invoke(context.Background(), InvokeRequest{PluginKey: "org.example.two", Wasm: wasm, Function: "run"}); err != nil {
		t.Fatal(err)
	}
	// A third plugin (e.g. caller lookup) still succeeds by evicting unheld plugin two.
	if _, err := sup.InvokeLookup(context.Background(), InvokeRequest{PluginKey: "org.example.three", Wasm: wasm, Function: "run"}, nil); err != nil {
		t.Fatalf("lookup on reserved slot failed while plugin one was held: %v", err)
	}

	// Never call release on plugin one: after MaxHoldDuration + IdleTimeout, the hold expires and one is reaped.
	waitUntil(t, 2*time.Second, "expired hold allows idle reaping of plugin one", func() bool {
		return sup.HelperPIDFor("org.example.one") == 0
	})
	// Once expired, plugin two can now acquire the hold slot.
	rel2, ok2 := sup.TryHoldPlugin("org.example.two")
	if !ok2 {
		t.Fatal("expected TryHoldPlugin to succeed after prior hold expired")
	}
	rel2()
}

func TestConcurrentLookupsQueueUntilDeadlineAndAllSucceed(t *testing.T) {
	sup, err := NewSupervisor(SupervisorOptions{
		ConfigEnabled: true,
		LazyStart:     true,
		Limits: Limits{
			Concurrency: 8,
			IdleTimeout: time.Minute,
		},
	})
	if err != nil {
		t.Fatalf("NewSupervisor: %v", err)
	}
	t.Cleanup(func() { _ = sup.Close() })

	wasm := wasmReturn42()
	// Warm up helper first so all 100 lookups contend on the 8 concurrency slots simultaneously.
	if _, err := sup.InvokeLookup(context.Background(), InvokeRequest{PluginKey: "org.example.burst", Wasm: wasm, Function: "run"}, nil); err != nil {
		t.Fatalf("warmup: %v", err)
	}

	const total = 100
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		errs []error
	)
	for range total {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := sup.InvokeLookup(context.Background(), InvokeRequest{
				PluginKey: "org.example.burst",
				Wasm:      wasm,
				Function:  "run",
			}, nil)
			if err != nil || res.ExitCode != 42 {
				mu.Lock()
				errs = append(errs, fmt.Errorf("res=%+v err=%v", res, err))
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if len(errs) > 0 {
		t.Fatalf("%d/%d concurrent lookups failed instead of queueing cleanly (first: %v)", len(errs), total, errs[0])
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

func TestFaultWindowExpiresAcrossRestartsAndClearsOnCleanIdleEnd(t *testing.T) {
	wasm := wasmReturn42()

	t.Run("spread_over_window_stays_enabled", func(t *testing.T) {
		dataDir := t.TempDir()
		sup, err := NewSupervisor(SupervisorOptions{
			DataDir:       dataDir,
			ConfigEnabled: true,
			LazyStart:     true,
			Limits: Limits{
				Concurrency: 2,
				BackoffMin:  20 * time.Millisecond,
				BackoffMax:  50 * time.Millisecond,
				FaultWindow: 350 * time.Millisecond,
				IdleTimeout: time.Minute,
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = sup.Close() })

		// Three crashes spread beyond the fault window with clean calls between leave the plugin ON.
		for round := 1; round <= 3; round++ {
			for range 3 {
				if _, err := sup.Invoke(context.Background(), InvokeRequest{PluginKey: "org.example.windowed", Wasm: wasm, Function: "run"}); err != nil {
					t.Fatalf("clean call round %d failed: %v", round, err)
				}
			}
			pid := sup.HelperPIDFor("org.example.windowed")
			killProcessGroup(pid, syscall.SIGKILL)
			waitUntil(t, 2*time.Second, "helper exited", func() bool {
				return sup.HelperPIDFor("org.example.windowed") == 0
			})
			if round < 3 {
				// Wait past FaultWindow before the next crash so older timestamps age out.
				time.Sleep(420 * time.Millisecond)
			}
		}
		if _, err := sup.Invoke(context.Background(), InvokeRequest{PluginKey: "org.example.windowed", Wasm: wasm, Function: "run"}); err != nil {
			t.Fatalf("plugin with 3 crashes spread past window must stay enabled, got %v", err)
		}
	})

	t.Run("window_persists_across_server_restart", func(t *testing.T) {
		dataDir := t.TempDir()
		newSup := func() *Supervisor {
			s, err := NewSupervisor(SupervisorOptions{
				DataDir:       dataDir,
				ConfigEnabled: true,
				LazyStart:     true,
				Limits: Limits{
					Concurrency: 2,
					BackoffMin:  20 * time.Millisecond,
					BackoffMax:  50 * time.Millisecond,
					FaultWindow: 5 * time.Second,
					IdleTimeout: time.Minute,
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			return s
		}

		// Two crashes before restart.
		sup1 := newSup()
		for range 2 {
			if _, err := sup1.Invoke(context.Background(), InvokeRequest{PluginKey: "org.example.persist-win", Wasm: wasm, Function: "run"}); err != nil {
				t.Fatal(err)
			}
			killProcessGroup(sup1.HelperPIDFor("org.example.persist-win"), syscall.SIGKILL)
			waitUntil(t, 2*time.Second, "helper exited", func() bool {
				return sup1.HelperPIDFor("org.example.persist-win") == 0
			})
		}
		_ = sup1.Close()

		// After restart, the third crash within the persisted window disables the plugin.
		sup2 := newSup()
		t.Cleanup(func() { _ = sup2.Close() })
		if _, err := sup2.Invoke(context.Background(), InvokeRequest{PluginKey: "org.example.persist-win", Wasm: wasm, Function: "run"}); err != nil {
			t.Fatalf("post-restart invoke before 3rd crash failed: %v", err)
		}
		killProcessGroup(sup2.HelperPIDFor("org.example.persist-win"), syscall.SIGKILL)
		waitUntil(t, 2*time.Second, "helper exited on 3rd crash", func() bool {
			return sup2.HelperPIDFor("org.example.persist-win") == 0
		})
		_, err := sup2.Invoke(context.Background(), InvokeRequest{PluginKey: "org.example.persist-win", Wasm: wasm, Function: "run"})
		if !errors.Is(err, ErrPluginDisabled) {
			t.Fatalf("expected ErrPluginDisabled after 3rd crash across restart within window, got %v", err)
		}
	})

	t.Run("clean_idle_end_clears_fault_count", func(t *testing.T) {
		dataDir := t.TempDir()
		sup, err := NewSupervisor(SupervisorOptions{
			DataDir:       dataDir,
			ConfigEnabled: true,
			LazyStart:     true,
			Limits: Limits{
				Concurrency:    2,
				BackoffMin:     20 * time.Millisecond,
				BackoffMax:     50 * time.Millisecond,
				HealthInterval: 40 * time.Millisecond,
				IdleTimeout:    150 * time.Millisecond,
				FaultWindow:    time.Hour,
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = sup.Close() })

		// Two crashes inside the 1-hour window.
		for range 2 {
			if _, err := sup.Invoke(context.Background(), InvokeRequest{PluginKey: "org.example.idle-reset", Wasm: wasm, Function: "run"}); err != nil {
				t.Fatal(err)
			}
			killProcessGroup(sup.HelperPIDFor("org.example.idle-reset"), syscall.SIGKILL)
			waitUntil(t, 2*time.Second, "helper exited", func() bool {
				return sup.HelperPIDFor("org.example.idle-reset") == 0
			})
		}

		// One clean run followed by a clean idle shutdown resets the fault history.
		if _, err := sup.Invoke(context.Background(), InvokeRequest{PluginKey: "org.example.idle-reset", Wasm: wasm, Function: "run"}); err != nil {
			t.Fatal(err)
		}
		waitUntil(t, 2*time.Second, "clean idle shutdown clears faults", func() bool {
			if sup.HelperPIDFor("org.example.idle-reset") != 0 {
				return false
			}
			for _, h := range sup.Status().Helpers {
				if h.PluginKey == "org.example.idle-reset" && h.RuntimeFaults > 0 {
					return false
				}
			}
			return true
		})
		st, err := ReadState(dataDir)
		if err != nil {
			t.Fatal(err)
		}
		if ps := st.Plugins["org.example.idle-reset"]; ps.RuntimeFaults != 0 || len(ps.RuntimeFaultTimes) != 0 {
			t.Fatalf("expected clean idle end to clear fault count, got %+v", ps)
		}

		// A subsequent crash is now fault #1, so the plugin stays enabled.
		if _, err := sup.Invoke(context.Background(), InvokeRequest{PluginKey: "org.example.idle-reset", Wasm: wasm, Function: "run"}); err != nil {
			t.Fatal(err)
		}
		killProcessGroup(sup.HelperPIDFor("org.example.idle-reset"), syscall.SIGKILL)
		waitUntil(t, 2*time.Second, "post-reset crash exited", func() bool {
			return sup.HelperPIDFor("org.example.idle-reset") == 0
		})
		if _, err := sup.Invoke(context.Background(), InvokeRequest{PluginKey: "org.example.idle-reset", Wasm: wasm, Function: "run"}); err != nil {
			t.Fatalf("plugin should remain enabled after clean idle reset + 1 crash, got %v", err)
		}
	})

	t.Run("bridge_faults_use_same_sliding_window", func(t *testing.T) {
		dataDir := t.TempDir()
		sup, err := NewSupervisor(SupervisorOptions{
			DataDir:       dataDir,
			ConfigEnabled: true,
			LazyStart:     true,
			Limits: Limits{
				Concurrency: 2,
				FaultWindow: 250 * time.Millisecond,
				IdleTimeout: time.Minute,
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = sup.Close() })

		sup.recordBridgeFault("org.example.bf", "broken 1")
		sup.recordBridgeFault("org.example.bf", "broken 2")
		time.Sleep(320 * time.Millisecond)
		sup.recordBridgeFault("org.example.bf", "broken 3")
		if _, err := sup.Invoke(context.Background(), InvokeRequest{PluginKey: "org.example.bf", Wasm: wasm, Function: "run"}); err != nil {
			t.Fatalf("bridge faults spread past window must not disable plugin, got %v", err)
		}
	})
}

func TestHoldsPerPluginAreBounded(t *testing.T) {
	sup, err := NewSupervisor(SupervisorOptions{
		ConfigEnabled: true,
		LazyStart:     true,
		Limits: Limits{
			Concurrency: 2,
			MaxHelpers:  2,
			IdleTimeout: time.Minute,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sup.Close() })

	granted := 0
	for range 1000 {
		if _, ok := sup.TryHoldPlugin("org.example.many-holds"); ok {
			granted++
		}
	}
	if granted != DefaultMaxHoldsPerPlugin {
		t.Fatalf("expected exactly %d holds granted out of 1000 without release, got %d", DefaultMaxHoldsPerPlugin, granted)
	}
}

func TestWaitQueueCapRejectsExcessCallsImmediately(t *testing.T) {
	sup, err := NewSupervisor(SupervisorOptions{
		ConfigEnabled: true,
		LazyStart:     true,
		Limits: Limits{
			Concurrency:        2, // 1 general + 1 lookup
			MaxQueuedCalls:     10,
			DefaultCallTimeout: 600 * time.Millisecond,
			MaxCallTimeout:     2 * time.Second,
			IdleTimeout:        time.Minute,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sup.Close() })

	// Warm up and occupy the single general slot with an endless loop.
	if _, err := sup.Invoke(context.Background(), InvokeRequest{PluginKey: "org.example.qcap", Wasm: wasmReturn42(), Function: "run"}); err != nil {
		t.Fatal(err)
	}
	loopDone := make(chan struct{})
	go func() {
		defer close(loopDone)
		_, _ = sup.Invoke(context.Background(), InvokeRequest{PluginKey: "org.example.qcap", Wasm: wasmEndlessLoop(), Timeout: 600 * time.Millisecond})
	}()
	waitUntil(t, 2*time.Second, "general slot occupied", func() bool {
		return sup.Status().ActiveCalls == 1
	})

	// Launch 40 extra general callers: at most 10 may queue; the rest must fail immediately.
	const total = 40
	var (
		wg          sync.WaitGroup
		mu          sync.Mutex
		fastRejects int
	)
	for range total {
		wg.Add(1)
		go func() {
			defer wg.Done()
			t0 := time.Now()
			_, err := sup.Invoke(context.Background(), InvokeRequest{
				PluginKey: "org.example.qcap",
				Wasm:      wasmReturn42(),
				Timeout:   500 * time.Millisecond,
			})
			if errors.Is(err, ErrConcurrencyLimit) && time.Since(t0) < 200*time.Millisecond {
				mu.Lock()
				fastRejects++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	<-loopDone
	if fastRejects < 20 {
		t.Fatalf("expected excess callers above MaxQueuedCalls=10 to fail immediately, got only %d fast rejects out of %d", fastRejects, total)
	}
}

func TestLookupReservedSlotSucceedsWhileGeneralSlotsAreBusy(t *testing.T) {
	sup, err := NewSupervisor(SupervisorOptions{
		ConfigEnabled: true,
		LazyStart:     true,
		Limits: Limits{
			Concurrency:        3, // 2 general + 1 reserved lookup
			DefaultCallTimeout: 600 * time.Millisecond,
			MaxCallTimeout:     2 * time.Second,
			IdleTimeout:        time.Minute,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sup.Close() })

	// Warm up helper and saturate all general slots with endless loops.
	if _, err := sup.Invoke(context.Background(), InvokeRequest{PluginKey: "org.example.busy-lookup", Wasm: wasmReturn42(), Function: "run"}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = sup.Invoke(context.Background(), InvokeRequest{
				PluginKey: "org.example.busy-lookup",
				Wasm:      wasmEndlessLoop(),
				Timeout:   600 * time.Millisecond,
			})
		}()
	}
	waitUntil(t, 2*time.Second, "both general slots busy", func() bool {
		return sup.Status().ActiveCalls == 2
	})

	// Lookup uses the reserved slot and succeeds immediately without waiting for the 600ms loops.
	start := time.Now()
	res, err := sup.InvokeLookup(context.Background(), InvokeRequest{
		PluginKey: "org.example.busy-lookup",
		Wasm:      wasmReturn42(),
		Function:  "run",
	}, nil)
	elapsed := time.Since(start)
	wg.Wait()

	if err != nil || res.ExitCode != 42 {
		t.Fatalf("InvokeLookup failed while general slots were busy: res=%+v err=%v", res, err)
	}
	if elapsed > 250*time.Millisecond {
		t.Fatalf("InvokeLookup waited too long (%v) instead of using reserved slot", elapsed)
	}
}
