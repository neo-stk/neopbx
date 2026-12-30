//go:build !linux

package pluginhost

import (
	"net"
	"os"
	"syscall"
	"time"
)

func peerCreds(_ *net.UnixConn) (uid, pid int, err error) {
	return os.Getuid(), 0, nil
}

func applyHelperOSLimits(_ int, _ uint64) error {
	return nil
}

func helperSysProcAttr() *syscall.SysProcAttr {
	return nil
}

func killProcessGroup(pid int, sig syscall.Signal) {
	if pid <= 0 {
		return
	}
	if p, err := os.FindProcess(pid); err == nil {
		_ = p.Signal(sig)
	}
}

func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return p.Signal(syscall.Signal(0)) == nil
}

var errPrivateDirMode = os.ErrPermission

func verifyPrivateDir(dir string) error {
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return os.ErrInvalid
	}
	if !fi.IsDir() {
		return os.ErrInvalid
	}
	return nil
}

func isSIGSYS(_ error) bool {
	return false
}

// ProcessStats captures live process memory, CPU time, and nice value.
type ProcessStats struct {
	RSSBytes     uint64
	PrivateBytes uint64
	CPUTime      time.Duration
	Nice         int
}

// ReadProcessStats returns false on platforms without /proc.
func ReadProcessStats(_ int) (ProcessStats, bool) {
	return ProcessStats{}, false
}
