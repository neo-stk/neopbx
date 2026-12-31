package pluginhost

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	MaybeHelperMain()
	if os.Getenv("NEOPBX_TEST_PARENT_HELPER_EXIT") == "1" {
		runParentHelperExitChild()
		os.Exit(0)
	}
	if sock := os.Getenv("NEOPBX_TEST_DIAL_HELPER_SOCKET"); sock != "" {
		runDialHelperSocketChild(sock)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// runDialHelperSocketChild connects to a live helper's Unix socket from a
// different PID (same UID) and attempts GET /health. The helper's
// strictPeerListener must reject the connection because peer PID != server PID.
func runDialHelperSocketChild(sock string) {
	hc := &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", sock)
			},
		},
		Timeout: 2 * time.Second,
	}
	resp, err := hc.Get("http://plugin-helper/health")
	if err != nil {
		fmt.Printf("REJECTED=%v\n", err)
		return
	}
	_ = resp.Body.Close()
	fmt.Fprintf(os.Stderr, "unexpected HTTP %d from live helper socket as wrong PID\n", resp.StatusCode)
	os.Exit(2)
}

// runParentHelperExitChild starts a real Supervisor+helper, prints the helper
// PID to stdout, and then blocks forever so the parent test can SIGKILL this
// process and prove the helper exits on death-pipe EOF.
func runParentHelperExitChild() {
	sup, err := NewSupervisor(SupervisorOptions{
		ConfigEnabled: true,
		Limits:        Limits{Concurrency: 2},
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "NewSupervisor: %v\n", err)
		os.Exit(2)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := sup.Start(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "Start: %v\n", err)
		os.Exit(3)
	}
	fmt.Printf("HELPER_PID=%d\n", sup.HelperPID())
	select {}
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
		{"1GiB 1-CPU", 1, 1 << 30, 2, 96 << 20, 48 << 20, 256},
		{"1GiB 2-CPU", 2, 1 << 30, 2, 128 << 20, 64 << 20, 512},
		{"1GiB 8-CPU", 8, 1 << 30, 2, 128 << 20, 64 << 20, 512},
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

func TestNormalizeSmallServerPerInstanceMemoryPages(t *testing.T) {
	cases := []struct {
		name      string
		in        Limits
		wantPool  uint64
		wantPages uint32
	}{
		{"1GiB 1-CPU ceiling", Limits{HelperMemoryBytes: 96 << 20}, 48 << 20, 256},
		{"512MiB ceiling", Limits{HelperMemoryBytes: 64 << 20}, 32 << 20, 256},
		{"1GiB 2-CPU ceiling", Limits{HelperMemoryBytes: 128 << 20}, 64 << 20, 512},
		{"2GiB ceiling", Limits{HelperMemoryBytes: 256 << 20}, 192 << 20, 1024},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.in.Normalize()
			if got.WasmPoolBytes != tc.wantPool || got.MaxMemoryPages != tc.wantPages {
				t.Errorf("Normalize(%d MiB) = pool:%dMiB pages:%d; want pool:%dMiB pages:%d",
					tc.in.HelperMemoryBytes>>20, got.WasmPoolBytes>>20, got.MaxMemoryPages,
					tc.wantPool>>20, tc.wantPages)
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
			// 2 general slots + 1 reserved lookup slot = 3 total.
			Concurrency:        3,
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

	// Wait until both slots are active, then attempt a 3rd invocation with a
	// shorter deadline than the running loops so queueing expires cleanly.
	deadline := time.Now().Add(2 * time.Second)
	var rejected error
	for time.Now().Before(deadline) {
		if sup.Status().ActiveCalls == 2 {
			_, rejected = sup.Invoke(ctx, InvokeRequest{Wasm: wasmReturn42(), Timeout: 100 * time.Millisecond})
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
	// Configure WasmPoolBytes equal to HelperMemoryBytes (96 MiB) so idle RSS
	// (~11-40 MiB even under -race) stays comfortably below the ceiling while
	// touching 96 MiB of Wasm pages pushes total RSS well above 96 MiB and
	// exercises the defense-in-depth RSS watchdog deterministically regardless
	// of host load.
	sup := startTestSupervisor(t, SupervisorOptions{
		ConfigEnabled: true,
		Limits: Limits{
			Concurrency:       2,
			MaxMemoryPages:    1536, // 96 MiB
			WasmPoolBytes:     96 << 20,
			HelperMemoryBytes: 96 << 20,
			MaxCallTimeout:    15 * time.Second,
			StartTimeout:      10 * time.Second,
			HealthInterval:    50 * time.Millisecond,
			BackoffMin:        50 * time.Millisecond,
			BackoffMax:        250 * time.Millisecond,
		},
	})

	firstPID := sup.HelperPID()
	_, err := sup.Invoke(context.Background(), InvokeRequest{
		Wasm:    wasmMemoryHogTouch(16, true),
		Timeout: 15 * time.Second,
	})
	if !errors.Is(err, ErrHelperUnavailable) {
		t.Fatalf("expected watchdog SIGKILL (ErrHelperUnavailable), got %v", err)
	}

	waitUntil(t, 15*time.Second, "watchdog restart", func() bool {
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

func TestHelperSandboxSIGSYSDisablesWithoutCountingFailedStart(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("SIGSYS test requires Unix signals")
	}
	dir := t.TempDir()
	wrapper := filepath.Join(dir, "sigsys-helper.sh")
	if err := os.WriteFile(wrapper, []byte("#!/bin/sh\nkill -SYS $$\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	sup, err := NewSupervisor(SupervisorOptions{
		Binary:        wrapper,
		DataDir:       dir,
		ConfigEnabled: true,
		Limits:        Limits{Concurrency: 2, StartTimeout: 2 * time.Second},
		Logf: func(format string, args ...any) {
			fmt.Fprintf(&logs, format+"\n", args...)
		},
	})
	if err != nil {
		t.Fatalf("NewSupervisor: %v", err)
	}
	t.Cleanup(func() { _ = sup.Close() })

	if err := sup.Start(context.Background()); err == nil {
		t.Fatal("expected Start to fail when helper receives SIGSYS")
	}
	snap := sup.Status()
	if !snap.Disabled || snap.Reason != ReasonSandbox || snap.HelperRunning {
		t.Fatalf("expected disabled (sandbox), got %+v", snap)
	}
	if !strings.Contains(snap.SandboxError, "@sandbox") {
		t.Errorf("SandboxError = %q, want guidance mentioning @sandbox", snap.SandboxError)
	}
	if snap.FailedStarts != 0 {
		t.Errorf("snap.FailedStarts = %d, want 0 (SIGSYS must not count as a failed start)", snap.FailedStarts)
	}
	st, err := ReadState(dir)
	if err != nil || st.FailedStarts != 0 || st.Disabled {
		t.Fatalf("state.json after SIGSYS = %+v err=%v, want FailedStarts=0 Disabled=false", st, err)
	}
	if !strings.Contains(logs.String(), "disabled (sandbox)") {
		t.Errorf("logs = %q, want explicit sandbox error log", logs.String())
	}
}

func TestHelperSandboxFailClosedRefusesPlugins(t *testing.T) {
	sup, err := NewSupervisor(SupervisorOptions{
		ConfigEnabled: true,
		Limits:        Limits{Concurrency: 2, StartTimeout: 2 * time.Second},
		Logf:          t.Logf,
	})
	if err != nil {
		t.Fatalf("NewSupervisor: %v", err)
	}
	sup.testFailSandbox = true
	t.Cleanup(func() { _ = sup.Close() })

	if err := sup.Start(context.Background()); err == nil {
		t.Fatal("expected Start to fail closed when sandbox installation fails")
	}
	snap := sup.Status()
	if snap.HelperRunning || snap.HelperPID != 0 {
		t.Fatalf("helper must not run when sandbox failed: %+v", snap)
	}
	if !snap.Disabled || snap.Reason != ReasonSandbox || snap.SandboxError == "" {
		t.Fatalf("expected Disabled=true reason=%q with SandboxError, got %+v", ReasonSandbox, snap)
	}
	if _, err := sup.Invoke(context.Background(), InvokeRequest{Wasm: wasmReturn42()}); !errors.Is(err, ErrDisabled) {
		t.Fatalf("Invoke after sandbox failure = %v, want ErrDisabled", err)
	}
}

func TestPeerCredsRejectWrongUIDOrPIDOnBothSockets(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("SO_PEERCRED is Linux-only")
	}
	dir := t.TempDir()
	sock := filepath.Join(dir, "peer.sock")
	ln, err := listenPrivateUnix(sock)
	if err != nil {
		t.Fatalf("listenPrivateUnix: %v", err)
	}
	defer func() {
		_ = ln.Close()
		_ = os.Remove(sock)
	}()

	// 1a. Helper-side strictPeerListener rejects a peer whose UID does not match.
	wrongUIDListener := strictPeerListener{UnixListener: ln, expectedUID: os.Getuid() + 1}
	accepted := make(chan error, 1)
	go func() {
		c, err := wrongUIDListener.Accept()
		if err == nil {
			_ = c.Close()
		}
		accepted <- err
	}()
	c, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatalf("dial unix: %v", err)
	}
	_ = c.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	var buf [1]byte
	if _, rerr := c.Read(buf[:]); rerr == nil {
		t.Fatal("expected strictPeerListener to close connection from mismatched UID")
	}
	_ = c.Close()
	_ = ln.Close()
	<-accepted

	// 1b. Helper-side strictPeerListener rejects a peer whose PID does not match,
	// and accepts when both UID and PID match.
	sockPID := filepath.Join(dir, "peer-pid.sock")
	lnPID, err := listenPrivateUnix(sockPID)
	if err != nil {
		t.Fatalf("listenPrivateUnix pid: %v", err)
	}
	defer func() {
		_ = lnPID.Close()
		_ = os.Remove(sockPID)
	}()
	wrongPIDListener := strictPeerListener{UnixListener: lnPID, expectedUID: os.Getuid(), expectedPID: os.Getpid() + 1}
	pidDone := make(chan error, 1)
	go func() {
		c, err := wrongPIDListener.Accept()
		if err == nil {
			_ = c.Close()
		}
		pidDone <- err
	}()
	cWrongPID, err := net.Dial("unix", sockPID)
	if err != nil {
		t.Fatalf("dial unix pid: %v", err)
	}
	_ = cWrongPID.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	if _, rerr := cWrongPID.Read(buf[:]); rerr == nil {
		t.Fatal("expected strictPeerListener to close connection from mismatched PID")
	}
	_ = cWrongPID.Close()
	_ = lnPID.Close()
	<-pidDone

	sockOK := filepath.Join(dir, "peer-ok.sock")
	lnOK, err := listenPrivateUnix(sockOK)
	if err != nil {
		t.Fatalf("listenPrivateUnix ok: %v", err)
	}
	defer func() {
		_ = lnOK.Close()
		_ = os.Remove(sockOK)
	}()
	okListener := strictPeerListener{UnixListener: lnOK, expectedUID: os.Getuid(), expectedPID: os.Getpid()}
	okCh := make(chan error, 1)
	go func() {
		c, err := okListener.Accept()
		if err == nil {
			_, _ = c.Write([]byte("ok"))
			_ = c.Close()
		}
		okCh <- err
	}()
	cOK, err := net.Dial("unix", sockOK)
	if err != nil {
		t.Fatalf("dial unix ok: %v", err)
	}
	_ = cOK.SetReadDeadline(time.Now().Add(time.Second))
	var okBuf [2]byte
	if _, err := cOK.Read(okBuf[:]); err != nil || string(okBuf[:]) != "ok" {
		t.Fatalf("matching UID+PID strictPeerListener read = %q err=%v", string(okBuf[:]), err)
	}
	_ = cOK.Close()
	if err := <-okCh; err != nil {
		t.Fatalf("matching UID+PID strictPeerListener Accept err = %v", err)
	}

	// 2. Client-side dialPeerUnix rejects a server whose PID or UID does not match.
	sock2 := filepath.Join(dir, "peer2.sock")
	ln2, err := listenPrivateUnix(sock2)
	if err != nil {
		t.Fatalf("listenPrivateUnix 2: %v", err)
	}
	defer func() {
		_ = ln2.Close()
		_ = os.Remove(sock2)
	}()
	go func() {
		for {
			conn, err := ln2.Accept()
			if err != nil {
				return
			}
			_ = conn.Close()
		}
	}()

	// Wrong UID rejected.
	if conn, err := dialPeerUnix(sock2, os.Getuid()+1, 0)(context.Background(), "unix", sock2); err == nil {
		_ = conn.Close()
		t.Fatal("expected dialPeerUnix to reject wrong expectedUID")
	}
	// Wrong PID rejected.
	if conn, err := dialPeerUnix(sock2, os.Getuid(), os.Getpid()+1)(context.Background(), "unix", sock2); err == nil {
		_ = conn.Close()
		t.Fatal("expected dialPeerUnix to reject wrong expectedPID")
	}
	// Matching UID + PID accepted.
	conn, err := dialPeerUnix(sock2, os.Getuid(), os.Getpid())(context.Background(), "unix", sock2)
	if err != nil {
		t.Fatalf("expected matching peer to succeed, got %v", err)
	}
	_ = conn.Close()
}

func TestWatchdogKillsHungHelperOnSIGSTOP(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("SIGSTOP watchdog test requires Unix signals")
	}
	sup := startTestSupervisor(t, SupervisorOptions{
		ConfigEnabled: true,
		Limits: Limits{
			Concurrency:    2,
			HealthInterval: 80 * time.Millisecond,
			HealthTimeout:  200 * time.Millisecond,
			BackoffMin:     40 * time.Millisecond,
			BackoffMax:     200 * time.Millisecond,
		},
	})
	firstPID := sup.HelperPID()
	if firstPID == 0 {
		t.Fatal("expected running helper PID")
	}

	// Freeze the helper without killing it so it stops answering /health probes.
	killProcessGroup(firstPID, syscall.SIGSTOP)

	// Watchdog must detect the hung probe, SIGKILL the frozen helper, and restart a new one.
	waitUntil(t, 5*time.Second, "replacement helper after SIGSTOP", func() bool {
		pid := sup.HelperPID()
		return pid != 0 && pid != firstPID && sup.Status().Restarts >= 1
	})
	res, err := sup.Invoke(context.Background(), InvokeRequest{Wasm: wasmReturn42()})
	if err != nil || res.ExitCode != 42 {
		t.Fatalf("Invoke after hung helper restart: res=%+v err=%v", res, err)
	}
}

func TestRestartBackoffDoublesAndCaps(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("shell wrapper test requires Unix")
	}
	dir := t.TempDir()
	wrapper := filepath.Join(dir, "fail-helper.sh")
	if err := os.WriteFile(wrapper, []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}

	var (
		mu         sync.Mutex
		timestamps []int64
	)
	sup, err := NewSupervisor(SupervisorOptions{
		Binary:        wrapper,
		ConfigEnabled: true,
		Limits: Limits{
			Concurrency:  2,
			StartTimeout: 500 * time.Millisecond,
			BackoffMin:   60 * time.Millisecond,
			BackoffMax:   240 * time.Millisecond,
		},
		Logf: func(format string, args ...any) {
			msg := fmt.Sprintf(format, args...)
			if strings.Contains(msg, "helper start failed") {
				mu.Lock()
				timestamps = append(timestamps, time.Now().UnixMilli())
				mu.Unlock()
			}
			t.Logf(format, args...)
		},
	})
	if err != nil {
		t.Fatalf("NewSupervisor: %v", err)
	}
	defer func() { _ = sup.Close() }()

	// Initial Start fails and triggers background backoff retries.
	_ = sup.Start(context.Background())

	waitUntil(t, 3*time.Second, "at least 4 helper launch attempts", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(timestamps) >= 4
	})
	_ = sup.Close()

	mu.Lock()
	ts := append([]int64(nil), timestamps...)
	mu.Unlock()
	if len(ts) < 4 {
		t.Fatalf("got %d attempts, want >= 4", len(ts))
	}
	d1 := ts[1] - ts[0] // ~60ms
	d2 := ts[2] - ts[1] // ~120ms
	d3 := ts[3] - ts[2] // ~240ms
	t.Logf("backoff deltas (ms): d1=%d d2=%d d3=%d", d1, d2, d3)
	if d2 <= d1 || d3 <= d2 {
		t.Errorf("expected growing backoff delays, got d1=%dms d2=%dms d3=%dms", d1, d2, d3)
	}
	if d3 < 180 {
		t.Errorf("expected 3rd retry delay near BackoffMax (240ms), got %dms", d3)
	}
}

func TestHelperExitsWhenParentServerDies(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("process death test requires Linux /proc")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^$")
	cmd.Env = append(os.Environ(), "NEOPBX_TEST_PARENT_HELPER_EXIT=1")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderrBuf bytes.Buffer
	cmd.Stderr = &stderrBuf
	if err := cmd.Start(); err != nil {
		t.Fatalf("start parent test process: %v", err)
	}
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	})

	lineCh := make(chan string, 1)
	go func() {
		buf := make([]byte, 256)
		n, _ := stdout.Read(buf)
		lineCh <- string(buf[:n])
	}()

	var line string
	select {
	case line = <-lineCh:
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for parent child to print HELPER_PID (stderr: %s)", stderrBuf.String())
	}
	var helperPID int
	if _, err := fmt.Sscanf(strings.TrimSpace(line), "HELPER_PID=%d", &helperPID); err != nil || helperPID <= 0 {
		t.Fatalf("unexpected child output %q (stderr: %s)", line, stderrBuf.String())
	}
	if !processAlive(helperPID) {
		t.Fatalf("helper pid %d was not alive before parent SIGKILL", helperPID)
	}

	// Hard-kill the parent process; helper must detect death-pipe EOF and exit.
	if err := cmd.Process.Kill(); err != nil {
		t.Fatalf("SIGKILL parent: %v", err)
	}
	_ = cmd.Wait()

	waitUntil(t, 3*time.Second, "helper exit after parent SIGKILL", func() bool {
		return !processAlive(helperPID)
	})
}

func TestTimeLimitEnforcedInsideHelper(t *testing.T) {
	sup := startTestSupervisor(t, SupervisorOptions{
		ConfigEnabled: true,
		Limits: Limits{
			Concurrency:        2,
			DefaultCallTimeout: 5 * time.Second,
			MaxCallTimeout:     5 * time.Second,
		},
	})
	// Pass a generous 5s outer context while requesting a 150ms execution timeout:
	// the helper itself must cancel the endless loop internally in ~150ms.
	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := sup.Invoke(ctx, InvokeRequest{
		Wasm:    wasmEndlessLoop(),
		Timeout: 150 * time.Millisecond,
	})
	elapsed := time.Since(start)
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("error = %v, want ErrTimeout", err)
	}
	if elapsed > 1200*time.Millisecond {
		t.Fatalf("helper took %v to enforce 150ms timeout (should be enforced inside helper)", elapsed)
	}
}

func TestCloseCancelsHangingRestartPromptly(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("shell wrapper test requires Unix")
	}
	dir := t.TempDir()
	hanging := filepath.Join(dir, "hang-helper.sh")
	if err := os.WriteFile(hanging, []byte("#!/bin/sh\nsleep 30\n"), 0o700); err != nil {
		t.Fatal(err)
	}

	sup, err := NewSupervisor(SupervisorOptions{
		Binary:        hanging,
		ConfigEnabled: true,
		Limits: Limits{
			Concurrency:  2,
			StartTimeout: 5 * time.Second,
			BackoffMin:   20 * time.Millisecond,
			BackoffMax:   100 * time.Millisecond,
		},
		Logf: t.Logf,
	})
	if err != nil {
		t.Fatalf("NewSupervisor: %v", err)
	}
	// Kick off a hanging restart in the background.
	sup.triggerRestart()
	time.Sleep(150 * time.Millisecond)

	start := time.Now()
	if err := sup.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("Close took %v while a restart was hanging, want < 1s", elapsed)
	}
}

func TestEnableDuringRestartBackoffSpawnsOnlyOneHelper(t *testing.T) {
	sup := startTestSupervisor(t, SupervisorOptions{
		ConfigEnabled: true,
		Limits: Limits{
			Concurrency: 2,
			BackoffMin:  400 * time.Millisecond,
			BackoffMax:  800 * time.Millisecond,
		},
	})
	firstPID := sup.HelperPID()
	killProcessGroup(firstPID, syscall.SIGKILL)

	// Wait until the supervisor notices exit and enters the 400ms backoff sleep.
	waitUntil(t, 2*time.Second, "helper cleared after kill", func() bool {
		return sup.HelperPID() == 0
	})

	// Enable during the restart wait must spawn a single helper and cancel the sleeping retry.
	snap, err := sup.Enable(context.Background())
	if err != nil {
		t.Fatalf("Enable during restart wait: %v", err)
	}
	if !snap.HelperRunning || snap.HelperPID == 0 || snap.HelperPID == firstPID {
		t.Fatalf("unexpected snap after Enable: %+v", snap)
	}
	pidAfterEnable := snap.HelperPID

	// Wait past the original 400ms backoff timer and confirm the same single helper is still tracked.
	time.Sleep(600 * time.Millisecond)
	if got := sup.HelperPID(); got != pidAfterEnable {
		t.Fatalf("helper PID changed from %d to %d after backoff window elapsed", pidAfterEnable, got)
	}
}

func TestFailedFirstStartRetriesAutomatically(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("shell wrapper test requires Unix")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	marker := filepath.Join(dir, "failed-once")
	wrapper := filepath.Join(dir, "flaky-helper.sh")
	script := fmt.Sprintf("#!/bin/sh\nif [ ! -f %q ]; then\n  touch %q\n  exit 1\nfi\nexec %q \"$@\"\n", marker, marker, exe)
	if err := os.WriteFile(wrapper, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}

	sup, err := NewSupervisor(SupervisorOptions{
		Binary:        wrapper,
		ConfigEnabled: true,
		Limits: Limits{
			Concurrency:  2,
			StartTimeout: 5 * time.Second,
			BackoffMin:   50 * time.Millisecond,
			BackoffMax:   200 * time.Millisecond,
		},
		Logf: t.Logf,
	})
	if err != nil {
		t.Fatalf("NewSupervisor: %v", err)
	}
	defer func() { _ = sup.Close() }()

	if err := sup.Start(context.Background()); err == nil {
		t.Fatal("expected first start to fail")
	}
	// Supervisor must automatically retry and bring the helper up.
	waitUntil(t, 5*time.Second, "helper recovers after failed first start", func() bool {
		return sup.HelperPID() != 0
	})
	res, err := sup.Invoke(context.Background(), InvokeRequest{Wasm: wasmReturn42()})
	if err != nil || res.ExitCode != 42 {
		t.Fatalf("Invoke after first-start recovery: res=%+v err=%v", res, err)
	}
}

func TestCleanupStaleAndControlSocketUnderDataDir(t *testing.T) {
	dir := t.TempDir()
	staleRun := filepath.Join(HelperRunDir(dir), "srv-999999")
	if err := os.MkdirAll(staleRun, 0o700); err != nil {
		t.Fatal(err)
	}
	staleSock := filepath.Join(StateDir(dir), "stale.sock")
	if err := os.WriteFile(staleSock, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := WriteControlEndpoint(dir, ControlEndpoint{Socket: staleSock, PID: 999999}); err != nil {
		t.Fatal(err)
	}

	sup, err := NewSupervisor(SupervisorOptions{
		DataDir:       dir,
		ConfigEnabled: true,
		LazyStart:     true,
		Logf:          t.Logf,
	})
	if err != nil {
		t.Fatalf("NewSupervisor: %v", err)
	}
	defer func() { _ = sup.Close() }()

	if _, err := os.Stat(staleRun); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("stale helper run dir was not cleaned up: %v", err)
	}
	if _, err := os.Stat(staleSock); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("stale control socket was not cleaned up: %v", err)
	}

	if err := sup.ListenControl(context.Background()); err != nil {
		t.Fatalf("ListenControl: %v", err)
	}
	ep, err := ReadControlEndpoint(dir)
	if err != nil {
		t.Fatalf("ReadControlEndpoint: %v", err)
	}
	if len(ControlSocketPath(dir)) <= maxUnixSocketPathLen && ep.Socket != ControlSocketPath(dir) {
		t.Errorf("control socket = %q, want %q under DATA_DIR/plugins", ep.Socket, ControlSocketPath(dir))
	}
}

func TestControlSocketPrefersRuntimeDirectoryAndHandlesLongDataDir(t *testing.T) {
	// 1. RUNTIME_DIRECTORY is preferred even when DATA_DIR exceeds sun_path.
	rtDir := t.TempDir()
	longBase := t.TempDir()
	longData := filepath.Join(longBase, strings.Repeat("a", 50), strings.Repeat("b", 50))
	if err := os.MkdirAll(longData, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RUNTIME_DIRECTORY", rtDir)

	sup, err := NewSupervisor(SupervisorOptions{
		DataDir:       longData,
		ConfigEnabled: true,
		LazyStart:     true,
		Logf:          t.Logf,
	})
	if err != nil {
		t.Fatalf("NewSupervisor: %v", err)
	}
	defer func() { _ = sup.Close() }()
	if err := sup.ListenControl(context.Background()); err != nil {
		t.Fatalf("ListenControl with RUNTIME_DIRECTORY: %v", err)
	}
	ep, err := ReadControlEndpoint(longData)
	if err != nil {
		t.Fatalf("ReadControlEndpoint: %v", err)
	}
	wantSock := filepath.Join(rtDir, "plugin-control.sock")
	if ep.Socket != wantSock {
		t.Errorf("control socket = %q, want %q", ep.Socket, wantSock)
	}
	snap, live, err := ControlStatus(context.Background(), longData, true)
	if err != nil || !live || snap.FailedStarts != 0 {
		t.Fatalf("ControlStatus over RUNTIME_DIRECTORY = live:%v snap:%+v err:%v", live, snap, err)
	}
	_ = sup.Close()

	// 2. Without RUNTIME_DIRECTORY and with a >100-char DATA_DIR, a short
	//    fallback path is written to control.json and works cleanly.
	t.Setenv("RUNTIME_DIRECTORY", "")
	sup2, err := NewSupervisor(SupervisorOptions{
		DataDir:       longData,
		ConfigEnabled: true,
		LazyStart:     true,
		Logf:          t.Logf,
	})
	if err != nil {
		t.Fatalf("NewSupervisor 2: %v", err)
	}
	defer func() { _ = sup2.Close() }()
	if err := sup2.ListenControl(context.Background()); err != nil {
		t.Fatalf("ListenControl long DATA_DIR: %v", err)
	}
	ep2, err := ReadControlEndpoint(longData)
	if err != nil {
		t.Fatalf("ReadControlEndpoint 2: %v", err)
	}
	if ep2.Socket == "" || len(ep2.Socket) > maxUnixSocketPathLen {
		t.Errorf("fallback control socket = %q (len %d), want short path <= %d", ep2.Socket, len(ep2.Socket), maxUnixSocketPathLen)
	}
	snap2, live2, err := ControlStatus(context.Background(), longData, true)
	if err != nil || !live2 || snap2.FailedStarts != 0 {
		t.Fatalf("ControlStatus over short fallback = live:%v snap:%+v err:%v", live2, snap2, err)
	}
	fallbackDir := filepath.Dir(ep2.Socket)
	if !strings.HasPrefix(filepath.Base(fallbackDir), "np-ctl-") {
		t.Errorf("expected random np-ctl-* fallback dir, got %q", fallbackDir)
	}
	if fi, err := os.Lstat(fallbackDir); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("fallback dir %q mode = %v err=%v, want 0700", fallbackDir, fi, err)
	}
	_ = sup2.Close()
	if _, err := os.Stat(fallbackDir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("fallback control socket dir %q was not removed on Close (err=%v)", fallbackDir, err)
	}

	// 2b. listenPrivateUnix refuses symlinked parent directories.
	if runtime.GOOS == "linux" {
		symBase := t.TempDir()
		realDir := filepath.Join(symBase, "real")
		if err := os.MkdirAll(realDir, 0o700); err != nil {
			t.Fatal(err)
		}
		symDir := filepath.Join(symBase, "link")
		if err := os.Symlink(realDir, symDir); err != nil {
			t.Fatal(err)
		}
		if ln, err := listenPrivateUnix(filepath.Join(symDir, "s.sock")); err == nil {
			_ = ln.Close()
			t.Fatal("expected listenPrivateUnix to refuse symlinked parent directory")
		}
	}

	// 3. When no control socket could be bound (recorded as Error in control.json),
	//    status and disable report the live server bind error instead of "not running".
	errDir := t.TempDir()
	if err := WriteControlEndpoint(errDir, ControlEndpoint{
		PID:   os.Getpid(),
		Error: "filesystem does not support Unix sockets",
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ControlStatus(context.Background(), errDir, true); err == nil || !strings.Contains(err.Error(), "filesystem does not support Unix sockets") {
		t.Errorf("ControlStatus with bind error = %v, want explicit bind error", err)
	}
	if _, _, err := ControlDisable(context.Background(), errDir, true); err == nil || !strings.Contains(err.Error(), "filesystem does not support Unix sockets") {
		t.Errorf("ControlDisable with bind error = %v, want explicit bind error", err)
	}
	if st, err := ReadState(errDir); err != nil || st.FailedStarts != 0 {
		t.Errorf("state after control bind error = %+v err=%v, want FailedStarts=0", st, err)
	}
}

func TestHelperStartsAfterListenControlWithoutRuntimeDir(t *testing.T) {
	t.Setenv("RUNTIME_DIRECTORY", "")
	dir := t.TempDir()

	sup, err := NewSupervisor(SupervisorOptions{
		DataDir:       dir,
		ConfigEnabled: true,
		LazyStart:     true,
		Limits:        Limits{Concurrency: 2},
		Logf:          t.Logf,
	})
	if err != nil {
		t.Fatalf("NewSupervisor: %v", err)
	}
	defer func() { _ = sup.Close() }()

	// ListenControl runs CleanupStale; it must NOT delete this supervisor's own
	// srv-<pid>-* socket dir before the helper starts (both CGO_ENABLED=0 and 1).
	if err := sup.ListenControl(context.Background()); err != nil {
		t.Fatalf("ListenControl: %v", err)
	}
	if err := sup.Start(context.Background()); err != nil {
		t.Fatalf("Start after ListenControl without RUNTIME_DIRECTORY: %v", err)
	}
	res, err := sup.Invoke(context.Background(), InvokeRequest{Wasm: wasmReturn42()})
	if err != nil || res.ExitCode != 42 {
		t.Fatalf("Invoke = %+v err=%v", res, err)
	}
}

func TestLiveHelperRejectsConnectionFromWrongPID(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("SO_PEERCRED is Linux-only")
	}
	sup := startTestSupervisor(t, SupervisorOptions{
		ConfigEnabled: true,
		Limits:        Limits{Concurrency: 2},
	})
	sup.mu.Lock()
	proc := sup.proc
	sup.mu.Unlock()
	if proc == nil || proc.socketPath == "" {
		t.Fatal("expected running helper with socket path")
	}

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "-test.run=^$")
	cmd.Env = append(os.Environ(), "NEOPBX_TEST_DIAL_HELPER_SOCKET="+proc.socketPath)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("wrong-PID peer check failed: %v (output: %s)", err, string(out))
	}
	if !strings.Contains(string(out), "REJECTED=") {
		t.Fatalf("expected child with wrong PID to be rejected by live helper, got %q", string(out))
	}

	// The owning server process itself still invokes the helper cleanly.
	res, err := sup.Invoke(context.Background(), InvokeRequest{Wasm: wasmReturn42()})
	if err != nil || res.ExitCode != 42 {
		t.Fatalf("owner Invoke after wrong-PID probe = %+v err=%v", res, err)
	}
}

func TestUnreachableLiveServerControlReturnsError(t *testing.T) {
	dir := t.TempDir()
	// Record our own live PID with a non-existent control socket path to simulate
	// an unreachable running server (for example a broken path or PrivateTmp mismatch).
	badSock := filepath.Join(dir, "missing.sock")
	if err := WriteControlEndpoint(dir, ControlEndpoint{Socket: badSock, PID: os.Getpid()}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ControlStatus(context.Background(), dir, true); err == nil {
		t.Error("ControlStatus: expected error when recorded PID is alive and socket is unreachable")
	}
	if _, _, err := ControlDisable(context.Background(), dir, true); err == nil {
		t.Error("ControlDisable: expected error when recorded PID is alive and socket is unreachable")
	}
	// Disabled switch must still be persisted to state.json even when live server was unreachable.
	st, err := ReadState(dir)
	if err != nil || !st.Disabled {
		t.Fatalf("expected state.json disabled=true despite unreachable server: st=%+v err=%v", st, err)
	}
	if _, _, err := ControlEnable(context.Background(), dir, true); err == nil {
		t.Error("ControlEnable: expected error when recorded PID is alive and socket is unreachable")
	}
}

func TestCallerLookupWasmRunsInCompilerAndInterpreter(t *testing.T) {
	mod := wasmCallerLookup(128)
	input := []byte(`{"number":"+49 (30) 23125-417"}`)
	for _, mode := range []string{EngineModeCompiler, EngineModeInterpreter} {
		t.Run(mode, func(t *testing.T) {
			eng := NewEngineWithMode(context.Background(), Limits{Concurrency: 2}, mode)
			defer func() { _ = eng.Close(context.Background()) }()
			res, err := eng.Invoke(context.Background(), InvokeRequest{
				Wasm:  mod,
				Input: input,
			})
			if err != nil {
				t.Fatalf("Invoke(%s): %v", mode, err)
			}
			want := `{"name":"Nordlicht Baeckerei","source":"crm"}`
			if string(res.Output) != want {
				t.Fatalf("Output = %q, want %q", string(res.Output), want)
			}
		})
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
