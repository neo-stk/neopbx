//go:build linux && (amd64 || arm64)

package pluginhost

import (
	"errors"
	"fmt"
	"net"
	"os"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Hooks overridden by sandbox_cgo_linux.go when cgo is linked. Keeping the
// default pure-Go definitions in this non-cgo file ensures tools that parse
// GoFiles without cgo preprocessing always see every symbol.
var (
	preboundHelperListener  = defaultPreboundHelperListener
	installPerThreadSandbox = installPerThreadSandboxAllThreads
)

func defaultPreboundHelperListener() (*net.UnixListener, error) {
	return nil, nil
}

func installPerThreadSandboxAllThreads() (capsDropped, noNewPrivs bool, landlock string, err error) {
	if err := dropAllCapabilitiesAllThreads(); err != nil {
		return false, false, "", fmt.Errorf("drop capabilities: %w", err)
	}
	capsDropped = true

	if _, _, errno := syscall.AllThreadsSyscall6(unix.SYS_PRCTL, unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0, 0); errno != 0 {
		return capsDropped, false, "", fmt.Errorf("set no_new_privs: %w", errno)
	}
	noNewPrivs = true

	ll, err := applyDenyAllLandlockAllThreads()
	if err != nil {
		return capsDropped, noNewPrivs, "", fmt.Errorf("landlock: %w", err)
	}
	return capsDropped, noNewPrivs, ll, nil
}

func dropAllCapabilitiesAllThreads() error {
	_, _, _ = syscall.AllThreadsSyscall6(unix.SYS_PRCTL, unix.PR_CAP_AMBIENT, unix.PR_CAP_AMBIENT_CLEAR_ALL, 0, 0, 0, 0)
	for capNum := uintptr(0); capNum <= 63; capNum++ {
		_, _, errno := syscall.AllThreadsSyscall6(unix.SYS_PRCTL, unix.PR_CAPBSET_DROP, capNum, 0, 0, 0, 0)
		if errno == unix.EINVAL || errno == unix.EPERM {
			break
		}
	}
	hdr := unix.CapUserHeader{
		Version: unix.LINUX_CAPABILITY_VERSION_3,
		Pid:     0,
	}
	var data [2]unix.CapUserData
	_, _, errno := syscall.AllThreadsSyscall(
		unix.SYS_CAPSET,
		uintptr(unsafe.Pointer(&hdr)),
		uintptr(unsafe.Pointer(&data[0])),
		0,
	)
	runtime.KeepAlive(&hdr)
	runtime.KeepAlive(&data)
	if errno != 0 {
		return errno
	}
	return nil
}

type landlockRulesetAttr struct {
	HandledAccessFS  uint64
	HandledAccessNet uint64
}

func applyDenyAllLandlockAllThreads() (string, error) {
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

	var fsMask uint64 = (1 << 13) - 1
	if abi >= 2 {
		fsMask |= 1 << 13
	}
	if abi >= 3 {
		fsMask |= 1 << 14
	}
	if abi >= 5 {
		fsMask |= 1 << 15
	}

	var netMask uint64
	var attrSize uintptr = 8
	if abi >= 4 {
		netMask = (1 << 0) | (1 << 1)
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

	if _, _, errno := syscall.AllThreadsSyscall(unix.SYS_LANDLOCK_RESTRICT_SELF, fd, 0, 0); errno != 0 {
		if errors.Is(errno, syscall.ENOSYS) {
			return "unavailable", nil
		}
		return "", fmt.Errorf("restrict self (abi v%d): %w", abi, errno)
	}
	return fmt.Sprintf("abi-v%d", abi), nil
}

// SandboxInfo reports the OS-level isolation active inside the helper process.
type SandboxInfo struct {
	Active      bool   `json:"active"`
	Seccomp     string `json:"seccomp,omitempty"`
	Landlock    string `json:"landlock,omitempty"`
	NoNewPrivs  bool   `json:"no_new_privs"`
	CapsDropped bool   `json:"caps_dropped"`
	Error       string `json:"error,omitempty"`
}

const (
	bpfLD  = 0x00
	bpfJMP = 0x05
	bpfRET = 0x06

	bpfW    = 0x00
	bpfABS  = 0x20
	bpfK    = 0x00
	bpfJEQ  = 0x10
	bpfJSET = 0x40

	seccompSetModeFilter    = 1
	seccompFilterFlagTsync  = 1
	seccompRetKillProcess   = 0x80000000
	seccompRetErrno         = 0x00050000
	seccompRetAllow         = 0x7fff0000
	seccompDataOffsetNR     = 0
	seccompDataOffsetArch   = 4
	seccompDataOffsetArg0Lo = 16
	seccompDataOffsetArg0Hi = 20
	seccompDataOffsetArg1Lo = 24
	seccompDataOffsetArg1Hi = 28
	seccompDataOffsetArg2Lo = 32

	landlockCreateRulesetVersion = 1 << 0
)

// installHelperSandbox drops all Linux capabilities, enables PR_SET_NO_NEW_PRIVS,
// applies a deny-all Landlock filesystem/network ruleset when supported by the
// kernel, and installs a thread-synchronized seccomp-bpf allowlist across EVERY
// OS thread in the process. Any failure in mandatory steps returns an error so
// the helper refuses to run plugins.
func installHelperSandbox(forceFail bool) (SandboxInfo, error) {
	if forceFail {
		return SandboxInfo{Error: "sandbox installation forced to fail"}, errors.New("sandbox installation forced to fail")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	var info SandboxInfo

	// 1-3. Drop all capabilities, set PR_SET_NO_NEW_PRIVS, and apply deny-all
	// Landlock across every OS thread (via AllThreadsSyscall in static builds,
	// or before Go spawns threads in cgo builds).
	capsDropped, noNewPrivs, ll, err := installPerThreadSandbox()
	info.CapsDropped = capsDropped
	info.NoNewPrivs = noNewPrivs
	info.Landlock = ll
	if err != nil {
		info.Error = err.Error()
		return info, err
	}

	// 4. Install strict seccomp-bpf allowlist across all OS threads (TSYNC).
	prog := buildSeccompBPF(seccompAuditArch, uint32(os.Getpid()), seccompAllowedSyscalls())
	if err := applySeccompTSync(prog); err != nil {
		info.Error = fmt.Sprintf("seccomp allowlist: %v", err)
		return info, errors.New(info.Error)
	}
	info.Seccomp = "allowlist-tsync"
	info.Active = true
	return info, nil
}

// buildSeccompBPF constructs a strict syscall allowlist BPF program:
//   - kills the process on wrong architecture
//   - allows only syscalls in allow
//   - returns ENOSYS for SYS_CLONE3 so glibc pthread_create falls back to SYS_CLONE
//   - allows SYS_CLONE only when CLONE_THREAD is set (Go worker threads, never fork)
//   - allows SYS_TGKILL only when arg0 (tgid) == ownPID (cannot signal other processes)
//   - drops SYS_TKILL completely
//   - filters SYS_FCNTL to deny F_SETOWN, F_SETOWN_EX, F_SETSIG, and F_SETFL with O_ASYNC
//   - denies every other syscall with EPERM
func buildSeccompBPF(arch uint32, ownPID uint32, allow []uint32) []unix.SockFilter {
	n := len(allow)
	// Fixed tail layout starting at base = 4 + n:
	//   base+0:  JEQ SYS_CLONE3 -> +0 (enosys), Jf: +1 (clone)
	//   base+1:  RET ERRNO|ENOSYS
	//   base+2:  JEQ SYS_CLONE -> +0, Jf: +2 (tgkill)
	//   base+3:  LD args[0]_lo
	//   base+4:  JSET CLONE_THREAD -> allowIdx, Jf: denyIdx
	//   base+5:  JEQ SYS_TGKILL -> +0, Jf: +4 (fcntl)
	//   base+6:  LD args[0]_hi
	//   base+7:  JEQ 0 -> +0, Jf: denyIdx
	//   base+8:  LD args[0]_lo
	//   base+9:  JEQ ownPID -> allowIdx, Jf: denyIdx
	//   base+10: JEQ SYS_FCNTL -> +0, Jf: denyIdx
	//   base+11: LD args[1]_hi
	//   base+12: JEQ 0 -> +0, Jf: denyIdx
	//   base+13: LD args[1]_lo (cmd)
	//   base+14: JEQ F_SETOWN -> denyIdx, Jf: +0
	//   base+15: JEQ F_SETOWN_EX -> denyIdx, Jf: +0
	//   base+16: JEQ F_SETSIG -> denyIdx, Jf: +0
	//   base+17: JEQ F_SETFL -> +0, Jf: allowIdx
	//   base+18: LD args[2]_lo (flags)
	//   base+19: JSET O_ASYNC -> denyIdx, Jf: allowIdx
	//   base+20: RET ERRNO|EPERM (denyIdx)
	//   base+21: RET ALLOW       (allowIdx)
	base := 4 + n
	denyIdx := base + 20
	allowIdx := base + 21

	jump := func(from, to int) uint8 {
		d := to - from - 1
		if d < 0 || d > 255 {
			panic(fmt.Sprintf("seccomp BPF jump out of range: %d -> %d (delta %d)", from, to, d))
		}
		return uint8(d)
	}

	insns := make([]unix.SockFilter, 0, allowIdx+1)
	insns = append(insns,
		unix.SockFilter{Code: bpfLD | bpfW | bpfABS, K: seccompDataOffsetArch},
		unix.SockFilter{Code: bpfJMP | bpfJEQ | bpfK, Jt: 1, Jf: 0, K: arch},
		unix.SockFilter{Code: bpfRET | bpfK, K: seccompRetKillProcess},
		unix.SockFilter{Code: bpfLD | bpfW | bpfABS, K: seccompDataOffsetNR},
	)
	for i, nr := range allow {
		cur := 4 + i
		insns = append(insns, unix.SockFilter{
			Code: bpfJMP | bpfJEQ | bpfK,
			Jt:   jump(cur, allowIdx),
			Jf:   0,
			K:    nr,
		})
	}
	insns = append(insns,
		// base+0: SYS_CLONE3 -> ENOSYS
		unix.SockFilter{Code: bpfJMP | bpfJEQ | bpfK, Jt: 0, Jf: 1, K: uint32(unix.SYS_CLONE3)},
		// base+1
		unix.SockFilter{Code: bpfRET | bpfK, K: seccompRetErrno | uint32(unix.ENOSYS)},
		// base+2: SYS_CLONE -> allow only CLONE_THREAD
		unix.SockFilter{Code: bpfJMP | bpfJEQ | bpfK, Jt: 0, Jf: 2, K: uint32(unix.SYS_CLONE)},
		// base+3
		unix.SockFilter{Code: bpfLD | bpfW | bpfABS, K: seccompDataOffsetArg0Lo},
		// base+4
		unix.SockFilter{Code: bpfJMP | bpfJSET | bpfK, Jt: jump(base+4, allowIdx), Jf: jump(base+4, denyIdx), K: unix.CLONE_THREAD},
		// base+5: SYS_TGKILL -> allow only ownPID (arg0_hi == 0 && arg0_lo == ownPID)
		unix.SockFilter{Code: bpfJMP | bpfJEQ | bpfK, Jt: 0, Jf: 4, K: uint32(unix.SYS_TGKILL)},
		// base+6
		unix.SockFilter{Code: bpfLD | bpfW | bpfABS, K: seccompDataOffsetArg0Hi},
		// base+7
		unix.SockFilter{Code: bpfJMP | bpfJEQ | bpfK, Jt: 0, Jf: jump(base+7, denyIdx), K: 0},
		// base+8
		unix.SockFilter{Code: bpfLD | bpfW | bpfABS, K: seccompDataOffsetArg0Lo},
		// base+9
		unix.SockFilter{Code: bpfJMP | bpfJEQ | bpfK, Jt: jump(base+9, allowIdx), Jf: jump(base+9, denyIdx), K: ownPID},
		// base+10: SYS_FCNTL -> block F_SETOWN, F_SETOWN_EX, F_SETSIG, and F_SETFL|O_ASYNC
		unix.SockFilter{Code: bpfJMP | bpfJEQ | bpfK, Jt: 0, Jf: jump(base+10, denyIdx), K: uint32(unix.SYS_FCNTL)},
		// base+11
		unix.SockFilter{Code: bpfLD | bpfW | bpfABS, K: seccompDataOffsetArg1Hi},
		// base+12
		unix.SockFilter{Code: bpfJMP | bpfJEQ | bpfK, Jt: 0, Jf: jump(base+12, denyIdx), K: 0},
		// base+13
		unix.SockFilter{Code: bpfLD | bpfW | bpfABS, K: seccompDataOffsetArg1Lo},
		// base+14
		unix.SockFilter{Code: bpfJMP | bpfJEQ | bpfK, Jt: jump(base+14, denyIdx), Jf: 0, K: uint32(unix.F_SETOWN)},
		// base+15
		unix.SockFilter{Code: bpfJMP | bpfJEQ | bpfK, Jt: jump(base+15, denyIdx), Jf: 0, K: uint32(unix.F_SETOWN_EX)},
		// base+16
		unix.SockFilter{Code: bpfJMP | bpfJEQ | bpfK, Jt: jump(base+16, denyIdx), Jf: 0, K: uint32(unix.F_SETSIG)},
		// base+17
		unix.SockFilter{Code: bpfJMP | bpfJEQ | bpfK, Jt: 0, Jf: jump(base+17, allowIdx), K: uint32(unix.F_SETFL)},
		// base+18
		unix.SockFilter{Code: bpfLD | bpfW | bpfABS, K: seccompDataOffsetArg2Lo},
		// base+19
		unix.SockFilter{Code: bpfJMP | bpfJSET | bpfK, Jt: jump(base+19, denyIdx), Jf: jump(base+19, allowIdx), K: uint32(unix.O_ASYNC)},
		// base+20: denyIdx
		unix.SockFilter{Code: bpfRET | bpfK, K: seccompRetErrno | uint32(unix.EPERM)},
		// base+21: allowIdx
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

// isPermissionErr reports whether err came from a kernel permission block
// (EPERM or EACCES), as expected from seccomp or Landlock.
func isPermissionErr(err error) bool {
	return errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES)
}
