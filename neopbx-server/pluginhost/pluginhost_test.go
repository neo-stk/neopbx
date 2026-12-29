package pluginhost

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	MaybeHelperMain()
	os.Exit(m.Run())
}

func TestDefaultLimitsForHostSizes(t *testing.T) {
	cases := []struct {
		name      string
		cpus      int
		memBytes  uint64
		wantConc  int
		wantCeil  uint64
		wantPool  uint64
		wantPages uint32
	}{
		{"512MiB 2-CPU", 2, 512 << 20, 2, 64 << 20, 32 << 20, 256},
		{"1GiB 2-CPU", 2, 1 << 30, 2, 128 << 20, 80 << 20, 512},
		{"1GiB 8-CPU", 8, 1 << 30, 2, 128 << 20, 80 << 20, 512},
		{"2GiB 4-CPU", 4, 2 << 30, 2, 256 << 20, 192 << 20, 1024},
		{"43GiB 24-CPU", 24, 43 << 30, 8, 256 << 20, 192 << 20, 1024},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := DefaultLimitsFor(tc.cpus, tc.memBytes)
			if got.Concurrency != tc.wantConc ||
				got.HelperMemoryBytes != tc.wantCeil ||
				got.WasmPoolBytes != tc.wantPool ||
				got.MaxMemoryPages != tc.wantPages {
				t.Errorf("DefaultLimitsFor(%d, %d MiB) = conc:%d ceil:%dMiB pool:%dMiB pages:%d; want conc:%d ceil:%dMiB pool:%dMiB pages:%d",
					tc.cpus, tc.memBytes>>20,
					got.Concurrency, got.HelperMemoryBytes>>20, got.WasmPoolBytes>>20, got.MaxMemoryPages,
					tc.wantConc, tc.wantCeil>>20, tc.wantPool>>20, tc.wantPages)
			}
		})
	}
}

func TestDefaultConcurrencyFor(t *testing.T) {
	cases := []struct {
		cpus int
		want int
	}{
		{1, 2},
		{2, 2},
		{3, 2},
		{4, 2},
		{6, 3},
		{8, 4},
		{16, 8},
		{24, 8},
		{64, 8},
	}
	for _, tc := range cases {
		if got := DefaultConcurrencyFor(tc.cpus); got != tc.want {
			t.Errorf("DefaultConcurrencyFor(%d) = %d, want %d", tc.cpus, got, tc.want)
		}
	}
}

func startTestSupervisor(t *testing.T, opts SupervisorOptions) *Supervisor {
	t.Helper()
	if !opts.ConfigEnabled {
		opts.ConfigEnabled = true
	}
	if opts.Logf == nil {
		opts.Logf = t.Logf
	}
	sup, err := NewSupervisor(opts)
	if err != nil {
		t.Fatalf("NewSupervisor: %v", err)
	}
	t.Cleanup(func() { _ = sup.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := sup.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	return sup
}

func TestHelperIsolationAndBasicExecution(t *testing.T) {
	t.Setenv("NEOPBX_SECRET", "super-secret-value-must-not-leak")
	t.Setenv("NEOPBX_DATABASE_URL", "postgres://user:pass@localhost/neopbx")

	sup := startTestSupervisor(t, SupervisorOptions{
		ConfigEnabled: true,
		Limits: Limits{
			Concurrency:     2,
			MaxModuleBytes:  1 << 20,
			MaxPayloadBytes: 64 << 10,
			MaxMemoryPages:  256, // 16 MiB
			Nice:            10,
		},
	})

	pid := sup.HelperPID()
	if pid == 0 || pid == os.Getpid() {
		t.Fatalf("helper PID = %d, want distinct child process", pid)
	}

	if runtime.GOOS == "linux" {
		// PR_SET_DUMPABLE=0 prevents even same-UID reads of /proc/<pid>/environ.
		if _, err := os.ReadFile(fmt.Sprintf("/proc/%d/environ", pid)); err == nil {
			t.Errorf("expected /proc/%d/environ to be unreadable with PR_SET_DUMPABLE=0", pid)
		}
		stats, ok := ReadProcessStats(pid)
		if !ok {
			t.Fatal("ReadProcessStats returned false for running helper")
		}
		if stats.Nice < 10 {
			t.Errorf("helper nice = %d, want >= 10", stats.Nice)
		}
	}

	// Verify the helper's environment contains only the stripped allowlist keys.
	sup.mu.Lock()
	proc := sup.proc
	sup.mu.Unlock()
	health, err := fetchHelperHealth(context.Background(), proc)
	if err != nil {
		t.Fatalf("fetchHelperHealth: %v", err)
	}
	for _, k := range health.EnvKeys {
		if strings.HasPrefix(k, "NEOPBX_") {
			t.Errorf("helper environment leaked server variable %q", k)
		}
	}
	if !strings.Contains(strings.Join(health.EnvKeys, ","), "GOMEMLIMIT") {
		t.Errorf("helper env keys %v missing GOMEMLIMIT", health.EnvKeys)
	}

	ctx := context.Background()

	// Happy path: zero-arg function returning i32.
	res, err := sup.Invoke(ctx, InvokeRequest{Wasm: wasmReturn42()})
	if err != nil {
		t.Fatalf("Invoke return42: %v", err)
	}
	if res.ExitCode != 42 {
		t.Errorf("ExitCode = %d, want 42", res.ExitCode)
	}

	// Happy path: payload round-trip.
	payload := []byte("hello isolated plugin runtime")
	echoRes, err := sup.Invoke(ctx, InvokeRequest{Wasm: wasmEcho(), Input: payload})
	if err != nil {
		t.Fatalf("Invoke echo: %v", err)
	}
	if !bytes.Equal(echoRes.Output, payload) {
		t.Errorf("echo output = %q, want %q", echoRes.Output, payload)
	}

	// Host imports are refused.
	if _, err := sup.Invoke(ctx, InvokeRequest{Wasm: wasmWithHostImport()}); !errors.Is(err, ErrInvalidModule) {
		t.Errorf("host import error = %v, want ErrInvalidModule", err)
	}

	// Traps are caught cleanly without killing the helper.
	if _, err := sup.Invoke(ctx, InvokeRequest{Wasm: wasmTrapUnreachable()}); !errors.Is(err, ErrTrap) {
		t.Errorf("trap error = %v, want ErrTrap", err)
	}

	// Oversized module and payload are refused before execution.
	if _, err := sup.Invoke(ctx, InvokeRequest{Wasm: make([]byte, (1<<20)+1)}); !errors.Is(err, ErrModuleTooLarge) {
		t.Errorf("oversized module error = %v, want ErrModuleTooLarge", err)
	}
	if _, err := sup.Invoke(ctx, InvokeRequest{Wasm: wasmEcho(), Input: make([]byte, (64<<10)+1)}); !errors.Is(err, ErrPayloadTooLarge) {
		t.Errorf("oversized payload error = %v, want ErrPayloadTooLarge", err)
	}

	// Oversized initial linear memory is refused cleanly.
	if _, err := sup.Invoke(ctx, InvokeRequest{Wasm: wasmDeclareMemory(512)}); !errors.Is(err, ErrOOM) {
		t.Errorf("oversized initial memory error = %v, want ErrOOM", err)
	}

	// Helper survived every bad input with the same PID.
	if got := sup.HelperPID(); got != pid {
		t.Errorf("helper PID changed from %d to %d after rejected inputs", pid, got)
	}
}

func TestEndlessLoopTimesOutAndConcurrencyIsBounded(t *testing.T) {
	sup := startTestSupervisor(t, SupervisorOptions{
		ConfigEnabled: true,
		Limits: Limits{
			Concurrency:        2,
			DefaultCallTimeout: 250 * time.Millisecond,
			MaxCallTimeout:     2 * time.Second,
		},
	})

	loopMod := wasmEndlessLoop()
	ctx := context.Background()

	// Fill both concurrency slots with endless loops and verify a 3rd call is rejected immediately.
	var wg sync.WaitGroup
	loopErrs := make([]error, 2)
	for i := range 2 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, loopErrs[idx] = sup.Invoke(ctx, InvokeRequest{
				Wasm:    loopMod,
				Timeout: 350 * time.Millisecond,
			})
		}(i)
	}

	// Wait until both slots are active, then attempt a 3rd invocation.
	deadline := time.Now().Add(2 * time.Second)
	var rejected error
	for time.Now().Before(deadline) {
		if sup.Status().ActiveCalls == 2 {
			_, rejected = sup.Invoke(ctx, InvokeRequest{Wasm: wasmReturn42()})
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !errors.Is(rejected, ErrConcurrencyLimit) {
		t.Errorf("3rd concurrent call error = %v, want ErrConcurrencyLimit", rejected)
	}

	wg.Wait()
	for i, err := range loopErrs {
		if !errors.Is(err, ErrTimeout) {
			t.Errorf("loop %d error = %v, want ErrTimeout", i, err)
		}
	}

	// Helper remains healthy and answers immediately after interrupting endless loops.
	res, err := sup.Invoke(ctx, InvokeRequest{Wasm: wasmReturn42()})
	if err != nil || res.ExitCode != 42 {
		t.Fatalf("post-loop call: res=%+v err=%v", res, err)
	}
}

func TestMemoryHogCappedByInstanceLimit(t *testing.T) {
	const maxPages = 256 // 16 MiB
	sup := startTestSupervisor(t, SupervisorOptions{
		ConfigEnabled: true,
		Limits: Limits{
			Concurrency:       2,
			MaxMemoryPages:    maxPages,
			HelperMemoryBytes: 256 << 20,
		},
	})

	hog := wasmMemoryHogTouch(16, false) // 1 MiB per iteration, touches every 4 KiB page
	res, err := sup.Invoke(context.Background(), InvokeRequest{
		Wasm:    hog,
		Timeout: 2 * time.Second,
	})
	if err != nil {
		t.Fatalf("memory hog invoke: %v", err)
	}
	if res.ExitCode > maxPages {
		t.Errorf("memory hog grew to %d pages, max allowed %d", res.ExitCode, maxPages)
	}
	if res.MemoryBytes > uint64(maxPages)*WasmPageBytes {
		t.Errorf("memory hog reported %d bytes, max allowed %d", res.MemoryBytes, uint64(maxPages)*WasmPageBytes)
	}
}

func TestHelperKillReturnsFallbackAndRestarts(t *testing.T) {
	sup := startTestSupervisor(t, SupervisorOptions{
		ConfigEnabled: true,
		Limits: Limits{
			Concurrency: 2,
			BackoffMin:  50 * time.Millisecond,
			BackoffMax:  250 * time.Millisecond,
		},
	})

	firstPID := sup.HelperPID()
	if firstPID == 0 {
		t.Fatal("expected running helper PID")
	}

	// Start an endless loop in flight so we observe immediate fallback on SIGKILL.
	callDone := make(chan error, 1)
	go func() {
		_, err := sup.Invoke(context.Background(), InvokeRequest{
			Wasm:    wasmEndlessLoop(),
			Timeout: 5 * time.Second,
		})
		callDone <- err
	}()

	waitUntil(t, 2*time.Second, "active call", func() bool {
		return sup.Status().ActiveCalls == 1
	})

	killedAt := time.Now()
	killProcessGroup(firstPID, syscall.SIGKILL)

	select {
	case err := <-callDone:
		if !errors.Is(err, ErrHelperUnavailable) {
			t.Errorf("in-flight call after SIGKILL returned %v, want ErrHelperUnavailable", err)
		}
		if elapsed := time.Since(killedAt); elapsed > time.Second {
			t.Errorf("in-flight call took %v to fail after SIGKILL, want < 1s", elapsed)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("in-flight call did not fail promptly after SIGKILL")
	}

	// Supervisor automatically restarts a fresh helper with a new PID.
	waitUntil(t, 5*time.Second, "helper restart", func() bool {
		pid := sup.HelperPID()
		return pid != 0 && pid != firstPID
	})

	snap := sup.Status()
	if snap.Restarts < 1 {
		t.Errorf("restarts = %d, want >= 1", snap.Restarts)
	}

	res, err := sup.Invoke(context.Background(), InvokeRequest{Wasm: wasmReturn42()})
	if err != nil || res.ExitCode != 42 {
		t.Fatalf("call after restart: res=%+v err=%v", res, err)
	}
}

func TestWatchdogKillsHelperOverMemoryCeiling(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("RSS watchdog reads /proc on Linux")
	}
	// Configure WasmPoolBytes equal to HelperMemoryBytes (48 MiB) so Go runtime
	// overhead (~11-27 MiB) plus 48 MiB of touched Wasm pages exceeds the 48 MiB
	// ceiling and exercises the defense-in-depth RSS watchdog while staying above
	// idle RSS (including under -race).
	sup := startTestSupervisor(t, SupervisorOptions{
		ConfigEnabled: true,
		Limits: Limits{
			Concurrency:       2,
			MaxMemoryPages:    768, // 48 MiB
			WasmPoolBytes:     48 << 20,
			HelperMemoryBytes: 48 << 20,
			HealthInterval:    100 * time.Millisecond,
			BackoffMin:        50 * time.Millisecond,
			BackoffMax:        250 * time.Millisecond,
		},
	})

	firstPID := sup.HelperPID()
	_, err := sup.Invoke(context.Background(), InvokeRequest{
		Wasm:    wasmMemoryHogTouch(16, true),
		Timeout: 4 * time.Second,
	})
	if err == nil {
		t.Fatal("expected over-ceiling memory hog to be aborted")
	}

	waitUntil(t, 5*time.Second, "watchdog restart", func() bool {
		pid := sup.HelperPID()
		return pid != 0 && pid != firstPID && sup.Status().Restarts >= 1
	})

	res, err := sup.Invoke(context.Background(), InvokeRequest{Wasm: wasmReturn42()})
	if err != nil || res.ExitCode != 42 {
		t.Fatalf("call after watchdog restart: res=%+v err=%v", res, err)
	}
}

func TestSharedMemoryPoolCapsConcurrentHogsWithoutOvershoot(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("RSS verification reads /proc on Linux")
	}
	// 128 MiB ceiling (1 GiB server sizing): 80 MiB shared Wasm pool, 32 MiB/instance.
	sup := startTestSupervisor(t, SupervisorOptions{
		ConfigEnabled: true,
		Limits:        DefaultLimitsFor(4, 1<<30),
	})
	lim := sup.Status().Limits
	firstPID := sup.HelperPID()

	var peakRSS uint64
	stopSample := make(chan struct{})
	sampleDone := make(chan struct{})
	go func() {
		defer close(sampleDone)
		ticker := time.NewTicker(15 * time.Millisecond)
		defer ticker.Stop()
		for {
			if st, ok := ReadProcessStats(sup.HelperPID()); ok && st.RSSBytes > peakRSS {
				peakRSS = st.RSSBytes
			}
			select {
			case <-stopSample:
				return
			case <-ticker.C:
			}
		}
	}()

	var wg sync.WaitGroup
	hog := wasmMemoryHogTouch(16, true)
	for range lim.Concurrency {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = sup.Invoke(context.Background(), InvokeRequest{
				Wasm:    hog,
				Timeout: 500 * time.Millisecond,
			})
		}()
	}
	wg.Wait()
	close(stopSample)
	<-sampleDone

	if peakRSS > lim.HelperMemoryBytes {
		t.Errorf("peak RSS %d MiB exceeded ceiling %d MiB", peakRSS>>20, lim.HelperMemoryBytes>>20)
	}
	if sup.HelperPID() != firstPID {
		t.Errorf("helper restarted unexpectedly under bounded pool (old=%d new=%d)", firstPID, sup.HelperPID())
	}
}

func TestHelperRunsUnderMemoryDenyWriteExecute(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("PR_SET_MDWE is Linux-only")
	}
	sup, err := NewSupervisor(SupervisorOptions{
		ConfigEnabled: true,
		Limits: Limits{
			Concurrency:    2,
			MaxMemoryPages: 256, // 16 MiB
		},
		Logf: t.Logf,
	})
	if err != nil {
		t.Fatalf("NewSupervisor: %v", err)
	}
	sup.testEnableMDWE = true
	t.Cleanup(func() { _ = sup.Close() })

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := sup.Start(ctx); err != nil {
		t.Fatalf("Start under PR_SET_MDWE: %v", err)
	}

	snap := sup.Status()
	if snap.EngineMode != EngineModeInterpreter {
		t.Errorf("EngineMode under MDWE = %q, want %q", snap.EngineMode, EngineModeInterpreter)
	}
	if !strings.Contains(snap.EngineNote, "MemoryDenyWriteExecute=yes") {
		t.Errorf("EngineNote = %q, want explanation mentioning MemoryDenyWriteExecute=yes", snap.EngineNote)
	}

	res, err := sup.Invoke(context.Background(), InvokeRequest{Wasm: wasmReturn42()})
	if err != nil || res.ExitCode != 42 {
		t.Fatalf("return42 under MDWE: res=%+v err=%v", res, err)
	}
	echo, err := sup.Invoke(context.Background(), InvokeRequest{Wasm: wasmEcho(), Input: []byte("mdwe-ok")})
	if err != nil || string(echo.Output) != "mdwe-ok" {
		t.Fatalf("echo under MDWE: res=%+v err=%v", echo, err)
	}
	if _, err := sup.Invoke(context.Background(), InvokeRequest{
		Wasm:    wasmEndlessLoop(),
		Timeout: 200 * time.Millisecond,
	}); !errors.Is(err, ErrTimeout) {
		t.Errorf("endless loop under MDWE = %v, want ErrTimeout", err)
	}
	hogRes, err := sup.Invoke(context.Background(), InvokeRequest{
		Wasm:    wasmMemoryHogTouch(16, false),
		Timeout: 2 * time.Second,
	})
	if err != nil || hogRes.ExitCode > 256 {
		t.Fatalf("memory hog under MDWE: res=%+v err=%v", hogRes, err)
	}
}

func TestLazyStartSpawnsHelperOnlyOnFirstInvoke(t *testing.T) {
	sup, err := NewSupervisor(SupervisorOptions{
		ConfigEnabled: true,
		LazyStart:     true,
		Logf:          t.Logf,
	})
	if err != nil {
		t.Fatalf("NewSupervisor: %v", err)
	}
	t.Cleanup(func() { _ = sup.Close() })

	if sup.HelperPID() != 0 || sup.Status().HelperRunning {
		t.Fatalf("lazy supervisor must not spawn helper before first invoke: %+v", sup.Status())
	}

	res, err := sup.Invoke(context.Background(), InvokeRequest{Wasm: wasmReturn42()})
	if err != nil || res.ExitCode != 42 {
		t.Fatalf("first lazy Invoke: res=%+v err=%v", res, err)
	}
	if sup.HelperPID() == 0 || !sup.Status().HelperRunning {
		t.Fatalf("helper should be running after first Invoke: %+v", sup.Status())
	}
}

func TestCancelStartPreventsAdminRestartsFromLatching(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 29, 22, 0, 0, 0, time.UTC)

	for i := 1; i <= 5; i++ {
		allow, _, latched, err := BeginStart(dir, true, now)
		if err != nil || !allow || latched {
			t.Fatalf("admin restart %d: allow=%v latched=%v err=%v", i, allow, latched, err)
		}
		if err := CancelStart(dir); err != nil {
			t.Fatalf("CancelStart %d: %v", i, err)
		}
	}
	st, err := ReadState(dir)
	if err != nil || st.Disabled || st.FailedStarts != 0 {
		t.Fatalf("after 5 admin restarts: st=%+v err=%v", st, err)
	}
}

func TestControlSwitchDisablesRunningPluginsImmediately(t *testing.T) {
	dir := t.TempDir()
	sup := startTestSupervisor(t, SupervisorOptions{
		DataDir:       dir,
		ConfigEnabled: true,
		Limits: Limits{
			Concurrency: 2,
		},
	})
	if err := sup.ListenControl(context.Background()); err != nil {
		t.Fatalf("ListenControl: %v", err)
	}

	// Start an endless-loop plugin so disabling must interrupt it immediately.
	callDone := make(chan error, 1)
	go func() {
		_, err := sup.Invoke(context.Background(), InvokeRequest{
			Wasm:    wasmEndlessLoop(),
			Timeout: 5 * time.Second,
		})
		callDone <- err
	}()
	waitUntil(t, 2*time.Second, "active call before disable", func() bool {
		return sup.Status().ActiveCalls == 1
	})

	snap, live, err := ControlDisable(context.Background(), dir, true)
	if err != nil {
		t.Fatalf("ControlDisable: %v", err)
	}
	if !live || !snap.Disabled || snap.HelperRunning || snap.Reason != ReasonOperator {
		t.Fatalf("unexpected disable snapshot: live=%v snap=%+v", live, snap)
	}

	select {
	case err := <-callDone:
		if err == nil {
			t.Fatal("running plugin succeeded despite disable")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("running plugin was not terminated when disabled")
	}

	// New calls fail immediately with ErrDisabled.
	if _, err := sup.Invoke(context.Background(), InvokeRequest{Wasm: wasmReturn42()}); !errors.Is(err, ErrDisabled) {
		t.Errorf("invoke while disabled = %v, want ErrDisabled", err)
	}

	// State persisted on disk.
	st, err := ReadState(dir)
	if err != nil || !st.Disabled || st.Reason != ReasonOperator {
		t.Fatalf("persisted state = %+v err=%v", st, err)
	}

	// Re-enabling starts the helper again.
	snap, live, err = ControlEnable(context.Background(), dir, true)
	if err != nil {
		t.Fatalf("ControlEnable: %v", err)
	}
	if !live || snap.Disabled || !snap.HelperRunning || snap.HelperPID == 0 {
		t.Fatalf("unexpected enable snapshot: live=%v snap=%+v", live, snap)
	}
	res, err := sup.Invoke(context.Background(), InvokeRequest{Wasm: wasmReturn42()})
	if err != nil || res.ExitCode != 42 {
		t.Fatalf("call after enable: res=%+v err=%v", res, err)
	}
}

func TestThreeFailedStartsLatchPluginsOff(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 29, 22, 0, 0, 0, time.UTC)

	// Two failed starts followed by a clean start reset the counter.
	for i := 1; i <= 2; i++ {
		allow, st, latched, err := BeginStart(dir, true, now)
		if err != nil || !allow || latched || st.FailedStarts != i {
			t.Fatalf("pre-reset start %d: allow=%v latched=%v st=%+v err=%v", i, allow, latched, st, err)
		}
	}
	if err := MarkReady(dir); err != nil {
		t.Fatalf("MarkReady: %v", err)
	}

	// Three consecutive failed starts never call MarkReady.
	for i := 1; i <= MaxFailedStarts; i++ {
		allow, st, latched, err := BeginStart(dir, true, now)
		if err != nil || !allow || latched || st.FailedStarts != i {
			t.Fatalf("failed start %d: allow=%v latched=%v st=%+v err=%v", i, allow, latched, st, err)
		}
	}

	// The start after three failures latches plugins off automatically.
	allow, st, latched, err := BeginStart(dir, true, now)
	if err != nil || allow || !latched || !st.Disabled || st.Reason != ReasonFailedStarts {
		t.Fatalf("4th start: allow=%v latched=%v st=%+v err=%v", allow, latched, st, err)
	}

	// Re-enabling clears both the latch and the counter.
	st, err = SetDisabled(dir, false, "", now)
	if err != nil || st.Disabled || st.FailedStarts != 0 {
		t.Fatalf("re-enable: st=%+v err=%v", st, err)
	}
	allow, st, latched, err = BeginStart(dir, true, now)
	if err != nil || !allow || latched || st.FailedStarts != 1 {
		t.Fatalf("post-enable start: allow=%v latched=%v st=%+v err=%v", allow, latched, st, err)
	}
}

func TestCompileTimeoutWhenSlotBusy(t *testing.T) {
	eng := NewEngine(context.Background(), Limits{
		Concurrency:    2,
		CompileSlots:   1,
		CompileTimeout: 80 * time.Millisecond,
	})
	defer func() { _ = eng.Close(context.Background()) }()

	// Occupy the single compile slot to verify compileBounded respects CompileTimeout.
	eng.compileSem <- struct{}{}
	defer func() { <-eng.compileSem }()

	_, err := eng.Invoke(context.Background(), InvokeRequest{Wasm: wasmReturn42()})
	if !errors.Is(err, ErrCompileTimeout) {
		t.Fatalf("blocked compile error = %v, want ErrCompileTimeout", err)
	}
}

func waitUntil(t *testing.T, timeout time.Duration, desc string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", desc)
}
