//go:build linux

package pluginhost

import (
	"fmt"
	"net"
	"os"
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

// applyHelperOSLimits lowers scheduling priority, disables core dumps and file
// writes, and tightens open file descriptors for the helper process.
func applyHelperOSLimits(nice int) error {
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
	return nil
}

// helperSysProcAttr configures the child helper to run in its own process group
// and receive SIGKILL automatically if the parent server process dies.
func helperSysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{
		Setpgid:   true,
		Pdeathsig: syscall.SIGKILL,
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

// ProcessStats captures live Linux process memory, CPU time, and nice value.
type ProcessStats struct {
	RSSBytes uint64
	CPUTime  time.Duration
	Nice     int
}

// ReadProcessStats reads RSS, cumulative CPU time (user+system), and nice value
// for pid from /proc. ok is false if the process no longer exists.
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
		RSSBytes: rssPages * uint64(os.Getpagesize()),
		CPUTime:  time.Duration(cpuNanos),
		Nice:     niceVal,
	}, true
}
