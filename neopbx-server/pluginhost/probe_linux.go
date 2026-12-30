//go:build linux && (amd64 || arm64) && pluginhost_probe

package pluginhost

import (
	"net"
	"os"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// runSandboxProbe attempts restricted operations from inside the sandboxed
// helper process. Only EPERM or EACCES counts as blocked so missing files or
// closed ports can never produce a false positive.
func runSandboxProbe(req SandboxProbeRequest) SandboxProbeResult {
	var res SandboxProbeResult

	filePath := req.FilePath
	if filePath == "" {
		filePath = "/etc/passwd"
	}
	if _, err := os.ReadFile(filePath); err != nil {
		res.FileError = err.Error()
		res.FileBlocked = isPermissionErr(err)
	}

	dialAddr := req.DialAddr
	if dialAddr == "" {
		dialAddr = "127.0.0.1:1"
	}
	if conn, err := net.DialTimeout("tcp", dialAddr, 200*time.Millisecond); err != nil {
		res.NetError = err.Error()
		res.NetBlocked = isPermissionErr(err)
	} else {
		_ = conn.Close()
	}

	execPath := req.ExecPath
	if execPath == "" {
		execPath = "/bin/true"
	}
	if pid, err := syscall.ForkExec(execPath, []string{execPath}, &syscall.ProcAttr{
		Files: []uintptr{0, 1, 2},
	}); err != nil {
		res.ExecError = err.Error()
		res.ExecBlocked = isPermissionErr(err)
	} else {
		_ = syscall.Kill(pid, syscall.SIGKILL)
	}

	// Cross-process tgkill targeting another PID (for example the parent server).
	otherPID := req.OtherPID
	if otherPID <= 0 {
		otherPID = os.Getppid()
	}
	if _, _, errno := unix.Syscall(unix.SYS_TGKILL, uintptr(otherPID), uintptr(otherPID), 0); errno != 0 {
		res.TgkillOtherError = errno.Error()
		res.TgkillOtherBlocked = isPermissionErr(errno)
	}

	// Dropped tkill syscall.
	if _, _, errno := unix.Syscall(unix.SYS_TKILL, uintptr(unix.Gettid()), 0, 0); errno != 0 {
		res.TkillError = errno.Error()
		res.TkillBlocked = isPermissionErr(errno)
	}

	// fcntl signal-owner / O_ASYNC primitives on stderr (fd 2, always open).
	if _, _, errno := unix.Syscall(unix.SYS_FCNTL, 2, unix.F_SETOWN, uintptr(otherPID)); errno != 0 {
		res.FcntlSetownError = errno.Error()
		res.FcntlSetownBlocked = isPermissionErr(errno)
	}
	ownerEx := struct {
		Type int32
		Pid  int32
	}{Type: 1, Pid: int32(otherPID)} // F_OWNER_PID = 1
	if _, _, errno := unix.Syscall(unix.SYS_FCNTL, 2, unix.F_SETOWN_EX, uintptr(unsafe.Pointer(&ownerEx))); errno != 0 {
		res.FcntlSetownExError = errno.Error()
		res.FcntlSetownExBlocked = isPermissionErr(errno)
	}
	if _, _, errno := unix.Syscall(unix.SYS_FCNTL, 2, unix.F_SETSIG, uintptr(syscall.SIGUSR1)); errno != 0 {
		res.FcntlSetsigError = errno.Error()
		res.FcntlSetsigBlocked = isPermissionErr(errno)
	}
	if _, _, errno := unix.Syscall(unix.SYS_FCNTL, 2, unix.F_SETFL, uintptr(unix.O_ASYNC)); errno != 0 {
		res.FcntlAsyncError = errno.Error()
		res.FcntlAsyncBlocked = isPermissionErr(errno)
	}

	return res
}
