//go:build pluginhost_probe

package pluginhost

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

// SandboxProbeRequest asks the running helper to attempt restricted operations
// from inside its OS sandbox to prove isolation end-to-end. Compiled only with
// -tags pluginhost_probe so shipped binaries never expose a probe endpoint.
type SandboxProbeRequest struct {
	FilePath string `json:"file_path"`
	DialAddr string `json:"dial_addr"`
	ExecPath string `json:"exec_path"`
	OtherPID int    `json:"other_pid"`
}

// SandboxProbeResult records the outcome of each breakout probe inside the
// helper. Every *Blocked field is true ONLY when the kernel returned EPERM or
// EACCES (never ENOENT or generic errors).
type SandboxProbeResult struct {
	FileBlocked          bool   `json:"file_blocked"`
	FileError            string `json:"file_error,omitempty"`
	NetBlocked           bool   `json:"net_blocked"`
	NetError             string `json:"net_error,omitempty"`
	ExecBlocked          bool   `json:"exec_blocked"`
	ExecError            string `json:"exec_error,omitempty"`
	TgkillOtherBlocked   bool   `json:"tgkill_other_blocked"`
	TgkillOtherError     string `json:"tgkill_other_error,omitempty"`
	TkillBlocked         bool   `json:"tkill_blocked"`
	TkillError           string `json:"tkill_error,omitempty"`
	FcntlSetownBlocked   bool   `json:"fcntl_setown_blocked"`
	FcntlSetownError     string `json:"fcntl_setown_error,omitempty"`
	FcntlSetownExBlocked bool   `json:"fcntl_setown_ex_blocked"`
	FcntlSetownExError   string `json:"fcntl_setown_ex_error,omitempty"`
	FcntlSetsigBlocked   bool   `json:"fcntl_setsig_blocked"`
	FcntlSetsigError     string `json:"fcntl_setsig_error,omitempty"`
	FcntlAsyncBlocked    bool   `json:"fcntl_async_blocked"`
	FcntlAsyncError      string `json:"fcntl_async_error,omitempty"`
}

func registerSandboxProbeRoute(mux *http.ServeMux) {
	mux.HandleFunc("POST /sandbox-probe", func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(io.LimitReader(r.Body, 8<<10))
		if err != nil {
			http.Error(w, "unreadable probe request", http.StatusBadRequest)
			return
		}
		var req SandboxProbeRequest
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &req); err != nil {
				http.Error(w, "invalid probe JSON", http.StatusBadRequest)
				return
			}
		}
		res := runSandboxProbe(req)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(res)
	})
}

// ProbeSandbox asks the running helper process to attempt file read, network
// dial, command execution, cross-process signals, and async fcntl from inside
// its OS sandbox.
func (s *Supervisor) ProbeSandbox(ctx context.Context, req SandboxProbeRequest) (SandboxProbeResult, error) {
	s.mu.Lock()
	proc := s.proc
	s.mu.Unlock()
	if proc == nil {
		return SandboxProbeResult{}, ErrHelperUnavailable
	}
	body, err := json.Marshal(req)
	if err != nil {
		return SandboxProbeResult{}, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://plugin-helper/sandbox-probe", bytes.NewReader(body))
	if err != nil {
		return SandboxProbeResult{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := proc.client.Do(httpReq)
	if err != nil {
		return SandboxProbeResult{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return SandboxProbeResult{}, fmt.Errorf("sandbox probe answered %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxControlRespBytes+1))
	if err != nil {
		return SandboxProbeResult{}, err
	}
	if len(raw) > maxControlRespBytes {
		return SandboxProbeResult{}, errors.New("sandbox probe response too large")
	}
	var out SandboxProbeResult
	if err := json.Unmarshal(raw, &out); err != nil {
		return SandboxProbeResult{}, err
	}
	return out, nil
}
