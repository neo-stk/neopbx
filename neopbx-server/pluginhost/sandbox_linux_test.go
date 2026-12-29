//go:build linux && (amd64 || arm64)

package pluginhost

import (
	"slices"
	"testing"

	"golang.org/x/sys/unix"
)

func TestBuildSeccompBPFStructure(t *testing.T) {
	allow := seccompAllowedSyscalls()
	if len(allow) == 0 || len(allow) > 200 {
		t.Fatalf("unexpected allowlist size %d", len(allow))
	}

	// Forbidden syscalls must never appear in the allowlist.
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
	}
	for _, f := range forbidden {
		if slices.Contains(allow, f.nr) {
			t.Errorf("forbidden syscall %s (%d) found in seccomp allowlist", f.name, f.nr)
		}
	}

	insns := buildSeccompBPF(seccompAuditArch, allow)
	if len(insns) != 4+len(allow)+7 {
		t.Fatalf("BPF len = %d, want %d", len(insns), 4+len(allow)+7)
	}
	if insns[1].K != seccompAuditArch || insns[2].K != seccompRetKillProcess {
		t.Fatalf("arch guard missing at top of BPF program: %+v", insns[:3])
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
