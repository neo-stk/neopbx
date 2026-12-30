//go:build linux && (amd64 || arm64)

package pluginhost

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func init() {
	if os.Getenv("NEOPBX_TEST_RLIMIT_DATA") == "1" {
		runRLimitDataChild()
		os.Exit(0)
	}
}

func runRLimitDataChild() {
	var before syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_DATA, &before); err != nil {
		fmt.Fprintf(os.Stderr, "getrlimit before: %v\n", err)
		os.Exit(2)
	}
	const ceiling = 96 << 20
	if err := applyHelperOSLimits(10, ceiling); err != nil {
		fmt.Fprintf(os.Stderr, "applyHelperOSLimits: %v\n", err)
		os.Exit(3)
	}
	var after syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_DATA, &after); err != nil {
		fmt.Fprintf(os.Stderr, "getrlimit after: %v\n", err)
		os.Exit(4)
	}
	fmt.Printf("BEFORE=%d AFTER=%d MAX=%d\n", before.Cur, after.Cur, after.Max)
}

func TestBuildSeccompBPFStructure(t *testing.T) {
	allow := seccompAllowedSyscalls()
	if len(allow) == 0 || len(allow) > 200 {
		t.Fatalf("unexpected allowlist size %d", len(allow))
	}

	// Forbidden or argument-filtered syscalls must never appear in the unconditional allowlist.
	forbidden := []struct {
		name string
		nr   uint32
	}{
		{"openat", uint32(unix.SYS_OPENAT)},
		{"openat2", uint32(unix.SYS_OPENAT2)},
		{"socket", uint32(unix.SYS_SOCKET)},
		{"connect", uint32(unix.SYS_CONNECT)},
		{"bind", uint32(unix.SYS_BIND)},
		{"listen", uint32(unix.SYS_LISTEN)},
		{"execve", uint32(unix.SYS_EXECVE)},
		{"execveat", uint32(unix.SYS_EXECVEAT)},
		{"ptrace", uint32(unix.SYS_PTRACE)},
		{"clone", uint32(unix.SYS_CLONE)},
		{"clone3", uint32(unix.SYS_CLONE3)},
		{"mount", uint32(unix.SYS_MOUNT)},
		{"bpf", uint32(unix.SYS_BPF)},
		{"unshare", uint32(unix.SYS_UNSHARE)},
		{"capset", uint32(unix.SYS_CAPSET)},
		{"tkill", uint32(unix.SYS_TKILL)},
		{"tgkill", uint32(unix.SYS_TGKILL)},
		{"fcntl", uint32(unix.SYS_FCNTL)},
	}
	for _, f := range forbidden {
		if slices.Contains(allow, f.nr) {
			t.Errorf("syscall %s (%d) must not be unconditionally allowed", f.name, f.nr)
		}
	}

	const testPID = 42424
	insns := buildSeccompBPF(seccompAuditArch, testPID, allow)
	wantLen := 4 + len(allow) + 22
	if len(insns) != wantLen {
		t.Fatalf("BPF len = %d, want %d", len(insns), wantLen)
	}
	if insns[1].K != seccompAuditArch || insns[2].K != seccompRetKillProcess {
		t.Fatalf("arch guard missing at top of BPF program: %+v", insns[:3])
	}
	base := 4 + len(allow)
	if insns[base+5].K != uint32(unix.SYS_TGKILL) || insns[base+9].K != testPID {
		t.Fatalf("tgkill own-PID guard missing: %+v", insns[base+5:base+10])
	}
	if insns[base+10].K != uint32(unix.SYS_FCNTL) ||
		insns[base+14].K != uint32(unix.F_SETOWN) ||
		insns[base+15].K != uint32(unix.F_SETOWN_EX) ||
		insns[base+16].K != uint32(unix.F_SETSIG) ||
		insns[base+19].K != uint32(unix.O_ASYNC) {
		t.Fatalf("fcntl signal/async guard missing: %+v", insns[base+10:base+20])
	}
	last := insns[len(insns)-1]
	prev := insns[len(insns)-2]
	if last.K != seccompRetAllow {
		t.Fatalf("final instruction = %#x, want SECCOMP_RET_ALLOW", last.K)
	}
	if prev.K != seccompRetErrno|uint32(unix.EPERM) {
		t.Fatalf("default deny = %#x, want SECCOMP_RET_ERRNO|EPERM", prev.K)
	}
}

func TestIsPermissionErrRejectsNonPermissionErrors(t *testing.T) {
	if !isPermissionErr(syscall.EPERM) || !isPermissionErr(syscall.EACCES) {
		t.Fatal("expected EPERM and EACCES to count as permission errors")
	}
	for _, err := range []error{syscall.ENOENT, syscall.ECONNREFUSED, syscall.ESRCH, errors.New("other")} {
		if isPermissionErr(err) {
			t.Errorf("isPermissionErr(%v) = true, want false", err)
		}
	}
}

func TestSandboxAppliedToEveryThreadInProcTask(t *testing.T) {
	sup := startTestSupervisor(t, SupervisorOptions{
		ConfigEnabled: true,
		Limits:        Limits{Concurrency: 4},
	})
	// Drive concurrent work so the helper has multiple live OS worker threads.
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = sup.Invoke(context.Background(), InvokeRequest{Wasm: wasmEcho(), Input: []byte("threads")})
		}()
	}
	wg.Wait()

	pid := sup.HelperPID()
	taskDir := fmt.Sprintf("/proc/%d/task", pid)
	entries, err := os.ReadDir(taskDir)
	if err != nil {
		t.Fatalf("ReadDir %s: %v", taskDir, err)
	}
	if len(entries) < 2 {
		t.Fatalf("expected multiple helper OS threads in %s, got %d", taskDir, len(entries))
	}

	required := []string{
		"NoNewPrivs:\t1",
		"Seccomp:\t2",
		"CapEff:\t0000000000000000",
		"CapPrm:\t0000000000000000",
		"CapInh:\t0000000000000000",
		"CapAmb:\t0000000000000000",
	}
	checked := 0
	for _, e := range entries {
		statusPath := filepath.Join(taskDir, e.Name(), "status")
		raw, err := os.ReadFile(statusPath)
		if err != nil {
			// A short-lived thread may exit between ReadDir and ReadFile.
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			t.Fatalf("read %s: %v", statusPath, err)
		}
		checked++
		text := string(raw)
		for _, want := range required {
			if !strings.Contains(text, want) {
				t.Errorf("%s missing %q", statusPath, want)
			}
		}
	}
	if checked < 2 {
		t.Fatalf("checked only %d thread status files in %s", checked, taskDir)
	}
}

func TestSandboxDropsRealCapabilitiesOnAllThreads(t *testing.T) {
	if os.Getenv("NEOPBX_EXPECT_PARENT_CAPS") == "1" {
		selfRaw, err := os.ReadFile("/proc/self/status")
		if err != nil {
			t.Fatalf("read /proc/self/status: %v", err)
		}
		if strings.Contains(string(selfRaw), "CapEff:\t0000000000000000") {
			t.Fatal("NEOPBX_EXPECT_PARENT_CAPS=1 set, but parent process started with zero effective capabilities")
		}
	}
	TestSandboxAppliedToEveryThreadInProcTask(t)
}

func TestMemoryPoolEnforcesCeilingLinux(t *testing.T) {
	const page = WasmPageBytes
	pool := newMemoryPool(4*page, 3*page) // 256 KiB pool, 192 KiB per instance

	m1 := pool.Allocate(page, 3*page)
	defer m1.Free()
	m2 := pool.Allocate(page, 3*page)
	defer m2.Free()

	if b := m1.Reallocate(2 * page); len(b) != 2*page {
		t.Fatalf("m1 first Reallocate(2 pages) = %d bytes, want %d", len(b), 2*page)
	}
	if pool.UsedBytes() != 2*page {
		t.Fatalf("UsedBytes = %d, want %d", pool.UsedBytes(), 2*page)
	}
	if b := m2.Reallocate(2 * page); len(b) != 2*page {
		t.Fatalf("m2 Reallocate(2 pages) = %d bytes, want %d", len(b), 2*page)
	}
	if pool.UsedBytes() != 4*page || pool.PeakBytes() != 4*page {
		t.Fatalf("pool used=%d peak=%d, want %d", pool.UsedBytes(), pool.PeakBytes(), 4*page)
	}

	// Pool is full (4/4 pages): growing either instance by 1 page must fail.
	if b := m1.Reallocate(3 * page); b != nil {
		t.Fatalf("expected m1 growth past pool ceiling to fail, got %d bytes", len(b))
	}
	if b := m2.Reallocate(3 * page); b != nil {
		t.Fatalf("expected m2 growth past pool ceiling to fail, got %d bytes", len(b))
	}

	// Freeing m2 releases its 2 pages so m1 can grow to its 3-page per-instance cap.
	m2.Free()
	if pool.UsedBytes() != 2*page {
		t.Fatalf("UsedBytes after m2.Free = %d, want %d", pool.UsedBytes(), 2*page)
	}
	if b := m1.Reallocate(3 * page); len(b) != 3*page {
		t.Fatalf("m1 growth after m2.Free = %d bytes, want %d", len(b), 3*page)
	}
	// Per-instance cap (3 pages) still holds even with 1 page left in the pool.
	if b := m1.Reallocate(4 * page); b != nil {
		t.Fatalf("expected m1 growth past per-instance cap to fail, got %d bytes", len(b))
	}
	m1.Free()
	if pool.UsedBytes() != 0 {
		t.Fatalf("UsedBytes after both Free = %d, want 0", pool.UsedBytes())
	}
}

func TestHelperRLimitDataApplied(t *testing.T) {
	if raceEnabled {
		t.Skip("RLIMIT_DATA is skipped under -race because of shadow memory")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "-test.run=^$")
	cmd.Env = append(os.Environ(), "NEOPBX_TEST_RLIMIT_DATA=1")
	var out, errOut bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	if err := cmd.Run(); err != nil {
		t.Fatalf("RLIMIT_DATA subprocess failed: %v (stderr=%q)", err, errOut.String())
	}
	fields := strings.Fields(strings.TrimSpace(out.String()))
	if len(fields) != 3 {
		t.Fatalf("unexpected output %q", out.String())
	}
	parse := func(kv string) uint64 {
		_, v, _ := strings.Cut(kv, "=")
		n, err := strconv.ParseUint(v, 10, 64)
		if err != nil {
			t.Fatalf("parse %q: %v", kv, err)
		}
		return n
	}
	before := parse(fields[0])
	after := parse(fields[1])
	maxLim := parse(fields[2])
	if after == ^uint64(0) || after == 0 {
		t.Fatalf("RLIMIT_DATA after applyHelperOSLimits = %d, want finite limit", after)
	}
	if after != maxLim {
		t.Errorf("RLIMIT_DATA soft=%d != hard=%d", after, maxLim)
	}
	if before != ^uint64(0) && after > before {
		t.Errorf("RLIMIT_DATA increased from %d to %d", before, after)
	}
	if after > 2<<30 {
		t.Errorf("RLIMIT_DATA = %d MiB, unexpectedly high for 96 MiB helper ceiling", after>>20)
	}
}
