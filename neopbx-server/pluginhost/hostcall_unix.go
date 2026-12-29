//go:build !windows

package pluginhost

import (
	"os"
	"syscall"
)

// makeCallbackSocketPair creates an unnamed connected Unix socketpair for
// helper-to-server host callbacks. The child end is handed to the helper via
// exec.Cmd.ExtraFiles so no socket() or connect() syscall is needed after
// seccomp is installed.
func makeCallbackSocketPair() (parent, child *os.File, err error) {
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		return nil, nil, err
	}
	syscall.CloseOnExec(fds[0])
	syscall.CloseOnExec(fds[1])
	return os.NewFile(uintptr(fds[0]), "plugin-hostcall-parent"),
		os.NewFile(uintptr(fds[1]), "plugin-hostcall-child"),
		nil
}
