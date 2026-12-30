//go:build !linux || (linux && !amd64 && !arm64)

package pluginhost

import (
	"errors"
	"fmt"
	"net"
	"runtime"
)

func preboundHelperListener() (*net.UnixListener, error) {
	return nil, nil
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

func installHelperSandbox(_ bool) (SandboxInfo, error) {
	msg := fmt.Sprintf("OS seccomp sandbox is not available on %s/%s; refusing to run plugins", runtime.GOOS, runtime.GOARCH)
	return SandboxInfo{Error: msg}, errors.New(msg)
}
