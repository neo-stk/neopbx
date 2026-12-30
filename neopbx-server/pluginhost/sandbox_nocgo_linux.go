//go:build linux && (amd64 || arm64) && !cgo

package pluginhost

import (
	"errors"
	"fmt"
	"net"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

const cgoEnabled = false

func preboundHelperListener() (*net.UnixListener, error) {
	return nil, nil
}

func installPerThreadSandbox() (capsDropped, noNewPrivs bool, landlock string, err error) {
	// 1. Drop all capabilities across every OS thread (AllThreadsSyscall).
	if err := dropAllCapabilitiesAllThreads(); err != nil {
		return false, false, "", fmt.Errorf("drop capabilities: %w", err)
	}
	capsDropped = true

	// 2. Prevent privilege escalation via execve/setuid/file capabilities on every OS thread.
	if _, _, errno := syscall.AllThreadsSyscall6(unix.SYS_PRCTL, unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0, 0); errno != 0 {
		return capsDropped, false, "", fmt.Errorf("set no_new_privs: %w", errno)
	}
	noNewPrivs = true

	// 3. Apply a deny-all Landlock ruleset across every OS thread when supported by the kernel.
	ll, err := applyDenyAllLandlockAllThreads()
	if err != nil {
		return capsDropped, noNewPrivs, "", fmt.Errorf("landlock: %w", err)
	}
	return capsDropped, noNewPrivs, ll, nil
}

func dropAllCapabilitiesAllThreads() error {
	// Clear ambient capabilities on every thread (ignore EINVAL on kernels without ambient caps).
	_, _, _ = syscall.AllThreadsSyscall6(unix.SYS_PRCTL, unix.PR_CAP_AMBIENT, unix.PR_CAP_AMBIENT_CLEAR_ALL, 0, 0, 0, 0)

	// Best-effort drop of bounding set across all threads (requires CAP_SETPCAP;
	// EPERM is expected for unprivileged processes).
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
	var attrSize uintptr = 8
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

	// Zero rules added: every filesystem (and TCP on ABI >= 4) access is denied
	// on every OS thread in the process.
	if _, _, errno := syscall.AllThreadsSyscall(unix.SYS_LANDLOCK_RESTRICT_SELF, fd, 0, 0); errno != 0 {
		if errors.Is(errno, syscall.ENOSYS) {
			return "unavailable", nil
		}
		return "", fmt.Errorf("restrict self (abi v%d): %w", abi, errno)
	}
	return fmt.Sprintf("abi-v%d", abi), nil
}
