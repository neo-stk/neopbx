//go:build !linux || (linux && !amd64 && !arm64)

package pluginhost

import (
	"errors"
	"fmt"
	"runtime"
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
// from inside its OS sandbox.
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

func installHelperSandbox(_ bool) (SandboxInfo, error) {
	msg := fmt.Sprintf("OS seccomp sandbox is not available on %s/%s; refusing to run plugins", runtime.GOOS, runtime.GOARCH)
	return SandboxInfo{Error: msg}, errors.New(msg)
}

func runSandboxProbe(_ SandboxProbeRequest) SandboxProbeResult {
	return SandboxProbeResult{}
}
