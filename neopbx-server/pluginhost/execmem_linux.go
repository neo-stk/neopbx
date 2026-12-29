//go:build linux

package pluginhost

import (
	"fmt"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

// probeExecutableMemory checks whether anonymous memory mapped read-write can
// be switched to read-execute. Under systemd's MemoryDenyWriteExecute=yes (or
// Linux PR_SET_MDWE), mprotect(..., PROT_EXEC) fails with EPERM/EACCES.
func probeExecutableMemory() error {
	pageSize := os.Getpagesize()
	buf, err := syscall.Mmap(-1, 0, pageSize, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_PRIVATE|syscall.MAP_ANONYMOUS)
	if err != nil {
		return fmt.Errorf("mmap rw: %w", err)
	}
	defer func() { _ = syscall.Munmap(buf) }()
	if err := syscall.Mprotect(buf, syscall.PROT_READ|syscall.PROT_EXEC); err != nil {
		return fmt.Errorf("mprotect rx denied (%w): executable memory is blocked by the service sandbox (MemoryDenyWriteExecute=yes)", err)
	}
	return nil
}

// enableMDWE enables Linux's PR_SET_MDWE (Memory-Deny-Write-Execute, Linux 6.3+)
// on the current process. Used by tests to reproduce systemd's
// MemoryDenyWriteExecute=yes hardening in a real helper subprocess.
func enableMDWE() error {
	const (
		prSetMDWE            = 65 // PR_SET_MDWE
		prMDWERefuseExecGain = 1  // PR_MDWE_REFUSE_EXEC_GAIN
	)
	return unix.Prctl(prSetMDWE, prMDWERefuseExecGain, 0, 0, 0)
}
