//go:build linux

package pluginhost

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// peerCreds returns the effective UID and PID of the peer connected to c.
func peerCreds(c *net.UnixConn) (uid, pid int, err error) {
	raw, err := c.SyscallConn()
	if err != nil {
		return -1, -1, err
	}
	var cred *unix.Ucred
	var sockErr error
	if err := raw.Control(func(fd uintptr) {
		cred, sockErr = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
	}); err != nil {
		return -1, -1, err
	}
	if sockErr != nil {
		return -1, -1, sockErr
	}
	return int(cred.Uid), int(cred.Pid), nil
}

// applyHelperOSLimits lowers scheduling priority, marks the helper as the
// first OOM-killer target (oom_score_adj=1000), disables core dumps and file
// writes, tightens file descriptors, and enforces a kernel RLIMIT_DATA cap.
func applyHelperOSLimits(nice int, helperMemBytes uint64) error {
	// PRIO_PGRP covers every OS thread in this process group (created with
	// Setpgid: true by the supervisor) so all Go worker threads run at the
	// lowered priority, not just the initial thread.
	if nice > 0 {
		if err := syscall.Setpriority(syscall.PRIO_PGRP, 0, nice); err != nil {
			// Fall back to PRIO_PROCESS if the helper was invoked outside its own pgrp.
			if err2 := syscall.Setpriority(syscall.PRIO_PROCESS, 0, nice); err2 != nil {
				return fmt.Errorf("setpriority(%d): %w", nice, err2)
			}
		}
	}
	// Raising oom_score_adj to 1000 requires no privileges and guarantees the
	// kernel kills the plugin helper before Asterisk or the NeoPBX server under
	// host memory pressure.
	_ = os.WriteFile("/proc/self/oom_score_adj", []byte("1000\n"), 0o644)

	_ = unix.Prctl(unix.PR_SET_DUMPABLE, 0, 0, 0, 0)
	lowerLimit := func(which int, want uint64) {
		var cur syscall.Rlimit
		if err := syscall.Getrlimit(which, &cur); err != nil {
			return
		}
		if cur.Max < want {
			want = cur.Max
		}
		_ = syscall.Setrlimit(which, &syscall.Rlimit{Cur: want, Max: want})
	}
	lowerLimit(syscall.RLIMIT_CORE, 0)
	lowerLimit(syscall.RLIMIT_FSIZE, 0)
	lowerLimit(syscall.RLIMIT_NOFILE, 128)

	// Enforce kernel RLIMIT_DATA (brk + writable anonymous mmap) outside -race
	// builds (the race detector reserves multi-terabyte shadow memory).
	// Anchor the limit above Go's current virtual data baseline (VmData) so
	// additional writable memory (Wasm linear memory mprotect + Go heap growth)
	// cannot exceed helperMemBytes.
	if !raceEnabled && helperMemBytes > 0 {
		baseData := readSelfVmDataBytes()
		if baseData == 0 {
			baseData = 160 << 20
		}
		lowerLimit(syscall.RLIMIT_DATA, baseData+helperMemBytes+(32<<20))
	}
	return nil
}

func readSelfVmDataBytes() uint64 {
	raw, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, "VmData:") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				if kb, err := strconv.ParseUint(fields[1], 10, 64); err == nil {
					return kb * 1024
				}
			}
			break
		}
	}
	return 0
}

// helperSysProcAttr configures the child helper to run in its own process group.
// Parent death is handled by the inherited death pipe rather than Pdeathsig.
func helperSysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{
		Setpgid: true,
	}
}

// killProcessGroup sends sig to the entire helper process group.
func killProcessGroup(pid int, sig syscall.Signal) {
	if pid <= 0 {
		return
	}
	_ = syscall.Kill(-pid, sig)
	_ = syscall.Kill(pid, sig)
}

// processAlive reports whether pid currently exists and has not exited as a
// zombie (for example when running under PID 1 inside a container).
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	if err != nil && !errors.Is(err, syscall.EPERM) {
		return false
	}
	if raw, rerr := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid)); rerr == nil {
		s := string(raw)
		if idx := strings.LastIndexByte(s, ')'); idx >= 0 && idx+2 < len(s) {
			if st := s[idx+2]; st == 'Z' || st == 'X' {
				return false
			}
		}
	}
	return true
}

var errPrivateDirMode = errors.New("directory mode is not 0700")

// verifyPrivateDir checks that dir is a real directory (not a symlink) owned
// by the current effective UID with exact permissions 0700.
func verifyPrivateDir(dir string) error {
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return errors.New("must not be a symlink")
	}
	if !fi.IsDir() {
		return errors.New("is not a directory")
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return errors.New("unable to inspect directory ownership")
	}
	if int(st.Uid) != os.Geteuid() {
		return fmt.Errorf("owned by uid %d, want %d", st.Uid, os.Geteuid())
	}
	if fi.Mode().Perm() != 0o700 {
		return fmt.Errorf("%w (%04o)", errPrivateDirMode, fi.Mode().Perm())
	}
	return nil
}

// isSIGSYS reports whether err represents a child process terminated by SIGSYS
// (for example when a host systemd SystemCallFilter blocks sandbox syscalls).
func isSIGSYS(err error) bool {
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		return false
	}
	ws, ok := ee.Sys().(syscall.WaitStatus)
	return ok && ws.Signaled() && ws.Signal() == syscall.SIGSYS
}

// ProcessStats captures live Linux process memory, CPU time, and nice value.
type ProcessStats struct {
	RSSBytes     uint64
	PrivateBytes uint64
	CPUTime      time.Duration
	Nice         int
}

func readProcessPrivateBytes(pid int) uint64 {
	raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, "RssAnon:") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				if kb, err := strconv.ParseUint(fields[1], 10, 64); err == nil {
					return kb * 1024
				}
			}
			break
		}
	}
	return 0
}

// ReadProcessStats reads RSS, private anonymous RSS (RssAnon), cumulative CPU
// time (user+system), and nice value for pid from /proc. ok is false if the
// process no longer exists.
func ReadProcessStats(pid int) (stats ProcessStats, ok bool) {
	if pid <= 0 {
		return ProcessStats{}, false
	}
	raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return ProcessStats{}, false
	}
	// Fields after the last ')' avoid spaces/parentheses in comm.
	s := string(raw)
	idx := strings.LastIndexByte(s, ')')
	if idx < 0 || idx+2 >= len(s) {
		return ProcessStats{}, false
	}
	fields := strings.Fields(s[idx+2:])
	// fields[0] is field 3 (state); utime=14 (idx 11), stime=15 (idx 12),
	// nice=19 (idx 16), rss=24 (idx 21).
	if len(fields) <= 21 {
		return ProcessStats{}, false
	}
	utime, err1 := strconv.ParseUint(fields[11], 10, 64)
	stime, err2 := strconv.ParseUint(fields[12], 10, 64)
	niceVal, err3 := strconv.Atoi(fields[16])
	rssPages, err4 := strconv.ParseUint(fields[21], 10, 64)
	if err1 != nil || err2 != nil || err3 != nil || err4 != nil {
		return ProcessStats{}, false
	}
	const hz = 100 // Linux USER_HZ on amd64/arm64
	cpuNanos := (utime + stime) * uint64(time.Second/hz)
	return ProcessStats{
		RSSBytes:     rssPages * uint64(os.Getpagesize()),
		PrivateBytes: readProcessPrivateBytes(pid),
		CPUTime:      time.Duration(cpuNanos),
		Nice:         niceVal,
	}, true
}
