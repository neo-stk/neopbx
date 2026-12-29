//go:build linux && amd64

package pluginhost

import "golang.org/x/sys/unix"

const seccompAuditArch = unix.AUDIT_ARCH_X86_64

// seccompAllowedSyscalls returns the minimal Linux/amd64 syscall allowlist
// required by the Go runtime, wazero, and the already-open private IPC socket.
// File opens, new sockets, connect/bind/listen, execve, ptrace, and fork are
// intentionally absent.
func seccompAllowedSyscalls() []uint32 {
	return []uint32{
		// I/O on already-open file descriptors (IPC Unix socket, stderr, death pipe).
		unix.SYS_READ,
		unix.SYS_WRITE,
		unix.SYS_READV,
		unix.SYS_WRITEV,
		unix.SYS_PREAD64,
		unix.SYS_PWRITE64,
		unix.SYS_CLOSE,
		unix.SYS_FSTAT,
		unix.SYS_LSEEK,
		unix.SYS_FCNTL,
		unix.SYS_ACCEPT,
		unix.SYS_ACCEPT4,
		unix.SYS_SHUTDOWN,
		unix.SYS_GETSOCKNAME,
		unix.SYS_GETPEERNAME,
		unix.SYS_GETSOCKOPT,
		unix.SYS_SETSOCKOPT,

		// Go netpoller and event loop.
		unix.SYS_EPOLL_CREATE1,
		unix.SYS_EPOLL_CTL,
		unix.SYS_EPOLL_WAIT,
		unix.SYS_EPOLL_PWAIT,
		unix.SYS_EPOLL_PWAIT2,
		unix.SYS_PIPE2,
		unix.SYS_EVENTFD2,
		unix.SYS_POLL,
		unix.SYS_PPOLL,
		unix.SYS_PSELECT6,

		// Memory management (Go heap and wazero mmap linear memories / JIT pages).
		unix.SYS_BRK,
		unix.SYS_MMAP,
		unix.SYS_MUNMAP,
		unix.SYS_MPROTECT,
		unix.SYS_MADVISE,
		unix.SYS_MREMAP,

		// Go runtime synchronization, timers, signals, and thread lifecycle.
		unix.SYS_FUTEX,
		unix.SYS_SCHED_YIELD,
		unix.SYS_SCHED_GETAFFINITY,
		unix.SYS_NANOSLEEP,
		unix.SYS_CLOCK_NANOSLEEP,
		unix.SYS_CLOCK_GETTIME,
		unix.SYS_GETTIMEOFDAY,
		unix.SYS_GETPID,
		unix.SYS_GETTID,
		unix.SYS_GETUID,
		unix.SYS_GETEUID,
		unix.SYS_GETGID,
		unix.SYS_GETEGID,
		unix.SYS_TGKILL,
		unix.SYS_TKILL,
		unix.SYS_RT_SIGACTION,
		unix.SYS_RT_SIGPROCMASK,
		unix.SYS_RT_SIGRETURN,
		unix.SYS_SIGALTSTACK,
		unix.SYS_RESTART_SYSCALL,
		unix.SYS_SET_ROBUST_LIST,
		unix.SYS_RSEQ,
		unix.SYS_GETRANDOM,
		unix.SYS_ARCH_PRCTL,
		unix.SYS_EXIT,
		unix.SYS_EXIT_GROUP,
	}
}
