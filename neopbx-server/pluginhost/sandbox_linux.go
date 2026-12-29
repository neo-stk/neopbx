//go:build linux && (amd64 || arm64)

package pluginhost

import (
	"errors"
	"fmt"
	"net"
	"os"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// SandboxInfo reports the OS-level isolation active inside the helper process.
type SandboxInfo struct {
	Active      bool   `json:"active"`
	Seccomp     string `json:"seccomp,omitempty"`
	Landlock    string `json:"landlock,omitempty"`
	NoNewPrivs  bool   `json:"no_new_privs"`
	CapsDropped bool   `json:"caps_dropped"`
	Error       string `json:"error,omitempty"`
}

// SandboxProbeRequest asks the running helper to attempt restricted operations
// from inside its OS sandbox to prove isolation end-to-end.
type SandboxProbeRequest struct {
	FilePath string `json:"file_path"`
	DialAddr string `json:"dial_addr"`
	ExecPath string `json:"exec_path"`
}

// SandboxProbeResult records the outcome of each breakout probe inside the helper.
type SandboxProbeResult struct {
	FileBlocked bool   `json:"file_blocked"`
	FileError   string `json:"file_error,omitempty"`
	NetBlocked  bool   `json:"net_blocked"`
	NetError    string `json:"net_error,omitempty"`
	ExecBlocked bool   `json:"exec_blocked"`
	ExecError   string `json:"exec_error,omitempty"`
}

const (
	bpfLD  = 0x00
	bpfJMP = 0x05
	bpfRET = 0x06
	bpfALU = 0x04

	bpfW    = 0x00
	bpfABS  = 0x20
	bpfK    = 0x00
	bpfJEQ  = 0x10
	bpfJSET = 0x40
	bpfAND  = 0x50

	seccompSetModeFilter    = 1
	seccompFilterFlagTsync  = 1
	seccompRetKillProcess   = 0x80000000
	seccompRetErrno         = 0x00050000
	seccompRetAllow         = 0x7fff0000
	seccompDataOffsetNR     = 0
	seccompDataOffsetArch   = 4
	seccompDataOffsetArg0Lo = 16

	landlockCreateRulesetVersion = 1 << 0
)

// installHelperSandbox drops all Linux capabilities, enables PR_SET_NO_NEW_PRIVS,
// applies a deny-all Landlock filesystem ruleset when supported by the kernel,
// and installs a thread-synchronized seccomp-bpf allowlist. Any failure in
// mandatory steps returns an error so the helper refuses to run plugins.
func installHelperSandbox(forceFail bool) (SandboxInfo, error) {
	if forceFail {
		return SandboxInfo{Error: "sandbox installation forced to fail"}, errors.New("sandbox installation forced to fail")
	}

	var info SandboxInfo

	// 1. Drop all capabilities (ambient, bounding best-effort, effective/permitted/inheritable).
	if err := dropAllCapabilities(); err != nil {
		info.Error = fmt.Sprintf("drop capabilities: %v", err)
		return info, errors.New(info.Error)
	}
	info.CapsDropped = true

	// 2. Prevent privilege escalation via execve/setuid/file capabilities.
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		info.Error = fmt.Sprintf("set no_new_privs: %v", err)
		return info, errors.New(info.Error)
	}
	info.NoNewPrivs = true

	// 3. Apply a deny-all Landlock ruleset when the running kernel supports Landlock.
	ll, err := applyDenyAllLandlock()
	if err != nil {
		info.Error = fmt.Sprintf("landlock: %v", err)
		return info, errors.New(info.Error)
	}
	info.Landlock = ll

	// 4. Install strict seccomp-bpf allowlist across all OS threads (TSYNC).
	prog := buildSeccompBPF(seccompAuditArch, seccompAllowedSyscalls())
	if err := applySeccompTSync(prog); err != nil {
		info.Error = fmt.Sprintf("seccomp allowlist: %v", err)
		return info, errors.New(info.Error)
	}
	info.Seccomp = "allowlist-tsync"
	info.Active = true
	return info, nil
}

func dropAllCapabilities() error {
	// Clear ambient capabilities (ignore EINVAL on kernels without ambient caps).
	_ = unix.Prctl(unix.PR_CAP_AMBIENT, unix.PR_CAP_AMBIENT_CLEAR_ALL, 0, 0, 0)

	// Best-effort drop of bounding set (requires CAP_SETPCAP; EPERM is expected
	// for unprivileged processes and harmless once no_new_privs and empty cap
	// sets are active).
	for capNum := uintptr(0); capNum <= 63; capNum++ {
		if err := unix.Prctl(unix.PR_CAPBSET_DROP, capNum, 0, 0, 0); err != nil {
			if errors.Is(err, unix.EINVAL) || errors.Is(err, unix.EPERM) {
				break
			}
		}
	}

	hdr := unix.CapUserHeader{
		Version: unix.LINUX_CAPABILITY_VERSION_3,
		Pid:     0,
	}
	var data [2]unix.CapUserData
	if err := unix.Capset(&hdr, &data[0]); err != nil {
		return err
	}
	return nil
}

type landlockRulesetAttr struct {
	HandledAccessFS  uint64
	HandledAccessNet uint64
}

func applyDenyAllLandlock() (string, error) {
	abi, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, 0, 0, landlockCreateRulesetVersion)
	if errno != 0 {
		if errno == unix.ENOSYS || errno == unix.EOPNOTSUPP {
			return "unavailable", nil
		}
		return "", fmt.Errorf("probe abi: %w", errno)
	}
	if abi < 1 {
		return "unavailable", nil
	}

	// Build handled_access_fs bitmask matching the running kernel's ABI.
	var fsMask uint64 = (1 << 13) - 1 // ABI v1: execute..make_sym (bits 0..12)
	if abi >= 2 {
		fsMask |= 1 << 13 // refer
	}
	if abi >= 3 {
		fsMask |= 1 << 14 // truncate
	}
	if abi >= 5 {
		fsMask |= 1 << 15 // ioctl_dev
	}

	var netMask uint64
	var attrSize uintptr = 8 // sizeof(HandledAccessFS)
	if abi >= 4 {
		netMask = (1 << 0) | (1 << 1) // bind_tcp | connect_tcp
		attrSize = 16
	}

	attr := landlockRulesetAttr{
		HandledAccessFS:  fsMask,
		HandledAccessNet: netMask,
	}
	fd, _, errno := unix.Syscall(
		unix.SYS_LANDLOCK_CREATE_RULESET,
		uintptr(unsafe.Pointer(&attr)),
		attrSize,
		0,
	)
	if errno != 0 {
		return "", fmt.Errorf("create ruleset (abi v%d): %w", abi, errno)
	}
	defer unix.Close(int(fd))

	// Zero rules added: every filesystem (and TCP on ABI >= 4) access is denied.
	if _, _, errno := unix.Syscall(unix.SYS_LANDLOCK_RESTRICT_SELF, fd, 0, 0); errno != 0 {
		return "", fmt.Errorf("restrict self (abi v%d): %w", abi, errno)
	}
	return fmt.Sprintf("abi-v%d", abi), nil
}

// buildSeccompBPF constructs a strict syscall allowlist BPF program:
//   - kills the process on wrong architecture
//   - allows only syscalls in allow
//   - returns ENOSYS for SYS_CLONE3 so glibc pthread_create falls back to SYS_CLONE
//   - allows SYS_CLONE only when CLONE_THREAD is set (Go worker threads, never fork)
//   - denies every other syscall with EPERM
func buildSeccompBPF(arch uint32, allow []uint32) []unix.SockFilter {
	// Layout:
	//   [0]     LD arch
	//   [1]     JEQ arch -> +1 (skip kill)
	//   [2]     RET KILL_PROCESS
	//   [3]     LD nr
	//   [4 .. 4+N-1]   JEQ allow[i] -> allowIdx
	//   [4+N]   JEQ SYS_CLONE3 -> +0 (enosys), Jf: +1 (clone check)
	//   [4+N+1] RET ERRNO|ENOSYS
	//   [4+N+2] JEQ SYS_CLONE -> +0 (fall into clone check), Jf: +2 (skip to denyIdx)
	//   [4+N+3] LD args[0] (clone flags low 32 bits)
	//   [4+N+4] JSET CLONE_THREAD -> allowIdx (Jt: +1), Jf: +0 (denyIdx)
	//   [4+N+5] RET ERRNO|EPERM  (denyIdx)
	//   [4+N+6] RET ALLOW        (allowIdx)
	n := len(allow)
	allowIdx := 4 + n + 6
	insns := make([]unix.SockFilter, 0, allowIdx+1)
	insns = append(insns,
		unix.SockFilter{Code: bpfLD | bpfW | bpfABS, K: seccompDataOffsetArch},
		unix.SockFilter{Code: bpfJMP | bpfJEQ | bpfK, Jt: 1, Jf: 0, K: arch},
		unix.SockFilter{Code: bpfRET | bpfK, K: seccompRetKillProcess},
		unix.SockFilter{Code: bpfLD | bpfW | bpfABS, K: seccompDataOffsetNR},
	)
	for i, nr := range allow {
		cur := 4 + i
		jumpToAllow := allowIdx - cur - 1
		insns = append(insns, unix.SockFilter{
			Code: bpfJMP | bpfJEQ | bpfK,
			Jt:   uint8(jumpToAllow),
			Jf:   0,
			K:    nr,
		})
	}
	insns = append(insns,
		unix.SockFilter{Code: bpfJMP | bpfJEQ | bpfK, Jt: 0, Jf: 1, K: uint32(unix.SYS_CLONE3)},
		unix.SockFilter{Code: bpfRET | bpfK, K: seccompRetErrno | uint32(unix.ENOSYS)},
		unix.SockFilter{Code: bpfJMP | bpfJEQ | bpfK, Jt: 0, Jf: 2, K: uint32(unix.SYS_CLONE)},
		unix.SockFilter{Code: bpfLD | bpfW | bpfABS, K: seccompDataOffsetArg0Lo},
		unix.SockFilter{Code: bpfJMP | bpfJSET | bpfK, Jt: 1, Jf: 0, K: unix.CLONE_THREAD},
		unix.SockFilter{Code: bpfRET | bpfK, K: seccompRetErrno | uint32(unix.EPERM)},
		unix.SockFilter{Code: bpfRET | bpfK, K: seccompRetAllow},
	)
	return insns
}

func applySeccompTSync(insns []unix.SockFilter) error {
	if len(insns) == 0 || len(insns) > 4096 {
		return fmt.Errorf("invalid BPF program length %d", len(insns))
	}
	prog := unix.SockFprog{
		Len:    uint16(len(insns)),
		Filter: &insns[0],
	}
	// Retry briefly if TSYNC returns a positive TID due to a concurrent Go M spawn.
	var lastErr error
	for range 8 {
		r1, _, errno := unix.Syscall(
			unix.SYS_SECCOMP,
			seccompSetModeFilter,
			seccompFilterFlagTsync,
			uintptr(unsafe.Pointer(&prog)),
		)
		if errno == 0 && r1 == 0 {
			return nil
		}
		if errno != 0 {
			lastErr = errno
			if errno != unix.EAGAIN {
				return errno
			}
		} else {
			lastErr = fmt.Errorf("seccomp tsync raced with tid %d", r1)
		}
		time.Sleep(5 * time.Millisecond)
	}
	return lastErr
}

// runSandboxProbe attempts to read a file, dial a network address, and execute
// a child program from inside the sandboxed helper process.
func runSandboxProbe(req SandboxProbeRequest) SandboxProbeResult {
	var res SandboxProbeResult

	filePath := req.FilePath
	if filePath == "" {
		filePath = "/etc/passwd"
	}
	if _, err := os.ReadFile(filePath); err != nil {
		res.FileBlocked = true
		res.FileError = err.Error()
	}

	dialAddr := req.DialAddr
	if dialAddr == "" {
		dialAddr = "127.0.0.1:1"
	}
	if conn, err := net.DialTimeout("tcp", dialAddr, 200*time.Millisecond); err != nil {
		res.NetBlocked = true
		res.NetError = err.Error()
	} else {
		_ = conn.Close()
	}

	execPath := req.ExecPath
	if execPath == "" {
		execPath = "/bin/true"
	}
	// Use ForkExec directly (with no /dev/null open) so the probe tests
	// process creation / execve blocking itself rather than file open.
	if pid, err := syscall.ForkExec(execPath, []string{execPath}, &syscall.ProcAttr{
		Files: []uintptr{0, 1, 2},
	}); err != nil {
		res.ExecBlocked = true
		res.ExecError = err.Error()
	} else {
		_ = syscall.Kill(pid, syscall.SIGKILL)
		res.ExecBlocked = false
	}

	return res
}

// isPermissionErr reports whether err came from a kernel permission block
// (EPERM or EACCES), as expected from seccomp or Landlock.
func isPermissionErr(err error) bool {
	return errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES)
}
