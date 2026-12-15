//go:build linux

package whisper

import (
	"fmt"
	"os"
	"runtime"
	"strconv"
	"syscall"
	"unsafe"
)

// LimitedExecArg is the first argument that makes the server's binary
// lower its own priority, set its resource limits and then become the
// helper (exec): the limits are in place before the helper runs its
// first instruction. main and the tests' TestMain call MaybeLimitedExec.
const LimitedExecArg = "speech-limited-exec"

// afterNice runs right after the nice level is set. The tests' helper
// process uses it to move to another thread there, as a busy runtime may.
var afterNice func()

// limitedArgs are the arguments that run program with args at the nice
// level, with cpu seconds of CPU time and files of at most fileBytes.
func limitedArgs(nice int, cpu, fileBytes uint64, program string, args ...string) []string {
	out := []string{LimitedExecArg, strconv.Itoa(nice), strconv.FormatUint(cpu, 10), strconv.FormatUint(fileBytes, 10), program}
	return append(out, args...)
}

// LimitedExecMain handles LimitedExecArg: args are the arguments after
// it. It returns only on an error, with the exit status to use.
func LimitedExecMain(args []string) int {
	// On Linux the nice level belongs to one thread, and the helper keeps
	// that of the thread that calls exec. Without the lock the runtime may
	// move this goroutine to another thread in between, and the helper ran
	// at nice 0 next to the calls.
	runtime.LockOSThread()
	if len(args) < 4 {
		fmt.Fprintln(os.Stderr, "speech-limited-exec: NICE CPU-SECONDS FILE-BYTES PROGRAM [ARGS...]")
		return 2
	}
	nice, err := strconv.Atoi(args[0])
	if err != nil || nice < 0 || nice > 19 {
		fmt.Fprintf(os.Stderr, "speech-limited-exec: %q is no nice level\n", args[0])
		return 2
	}
	var vals [2]uint64
	for i := range vals {
		v, err := strconv.ParseUint(args[1+i], 10, 64)
		if err != nil || v == 0 {
			fmt.Fprintf(os.Stderr, "speech-limited-exec: %q is no limit\n", args[1+i])
			return 2
		}
		vals[i] = v
	}
	pathp, err := syscall.BytePtrFromString(args[3])
	if err != nil {
		return 126
	}
	argv, err := syscall.SlicePtrFromStrings(args[3:])
	if err != nil {
		return 126
	}
	envv, err := syscall.SlicePtrFromStrings([]string{"PATH=/usr/local/bin:/usr/bin:/bin", "LANG=C"})
	if err != nil {
		return 126
	}
	// The nice level of the whole process: the helper's threads inherit
	// it. A process may always lower its own priority.
	if err := syscall.Setpriority(syscall.PRIO_PROCESS, 0, nice); err != nil {
		fmt.Fprintf(os.Stderr, "speech-limited-exec: nice: %v\n", err)
		return 1
	}
	if afterNice != nil {
		afterNice()
	}
	limits := [...]struct {
		which int
		value uint64
	}{
		{syscall.RLIMIT_CPU, vals[0]},
		{syscall.RLIMIT_FSIZE, vals[1]},
		{syscall.RLIMIT_CORE, 0},
	}
	for _, l := range limits {
		if err := syscall.Setrlimit(l.which, &syscall.Rlimit{Cur: l.value, Max: l.value}); err != nil {
			fmt.Fprintf(os.Stderr, "speech-limited-exec: limit %d: %v\n", l.which, err)
			return 1
		}
	}
	_, _, errno := syscall.RawSyscall(syscall.SYS_EXECVE, uintptr(unsafe.Pointer(pathp)),
		uintptr(unsafe.Pointer(&argv[0])), uintptr(unsafe.Pointer(&envv[0])))
	fmt.Fprintf(os.Stderr, "speech-limited-exec: %v\n", errno)
	return 126
}

// MaybeLimitedExec runs LimitedExecMain and exits when the process was
// started with LimitedExecArg; otherwise it returns.
func MaybeLimitedExec() {
	if len(os.Args) > 1 && os.Args[1] == LimitedExecArg {
		os.Exit(LimitedExecMain(os.Args[2:]))
	}
}
