package pluginhost

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	maxControlRespBytes = 64 << 10
	// Linux sun_path holds 108 bytes including the trailing NUL byte.
	maxUnixSocketPathLen = 100
)

func firstRuntimeDir() string {
	raw := strings.TrimSpace(os.Getenv("RUNTIME_DIRECTORY"))
	if raw == "" {
		return ""
	}
	first, _, _ := strings.Cut(raw, ":")
	return strings.TrimSpace(first)
}

type controlBindAttempt struct {
	sockPath   string
	createdDir string
	ln         *net.UnixListener
}

func bindControlSocket(dataDir string) (controlBindAttempt, error) {
	var errs []string
	tryFixed := func(sockPath string) (controlBindAttempt, bool) {
		if sockPath == "" || len(sockPath) > maxUnixSocketPathLen {
			return controlBindAttempt{}, false
		}
		ln, err := listenPrivateUnix(sockPath)
		if err == nil {
			return controlBindAttempt{sockPath: sockPath, ln: ln}, true
		}
		errs = append(errs, fmt.Sprintf("%s (%v)", sockPath, err))
		return controlBindAttempt{}, false
	}
	tryRandomDir := func(parent string) (controlBindAttempt, bool) {
		if parent == "" {
			return controlBindAttempt{}, false
		}
		if st, err := os.Stat(parent); err != nil || !st.IsDir() {
			return controlBindAttempt{}, false
		}
		// Reserve space for "/np-ctl-XXXXXXXXXX/control.sock" (~32 bytes).
		if len(parent)+34 > maxUnixSocketPathLen {
			return controlBindAttempt{}, false
		}
		dir, err := os.MkdirTemp(parent, "np-ctl-*")
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s/np-ctl-* (%v)", parent, err))
			return controlBindAttempt{}, false
		}
		sockPath := filepath.Join(dir, "control.sock")
		ln, err := listenPrivateUnix(sockPath)
		if err == nil {
			return controlBindAttempt{sockPath: sockPath, createdDir: dir, ln: ln}, true
		}
		_ = os.RemoveAll(dir)
		errs = append(errs, fmt.Sprintf("%s (%v)", sockPath, err))
		return controlBindAttempt{}, false
	}

	// 1. systemd RuntimeDirectory (e.g. /run/neopbx): short, on tmpfs, visible
	//    to both the service and local operator CLI even with PrivateTmp=yes.
	if rt := firstRuntimeDir(); rt != "" {
		if got, ok := tryFixed(filepath.Join(rt, "plugin-control.sock")); ok {
			return got, nil
		}
	}
	// 2. DATA_DIR/plugins/control.sock when short enough for sun_path.
	if dataDir != "" {
		if got, ok := tryFixed(ControlSocketPath(dataDir)); ok {
			return got, nil
		}
	}
	// 3. Per-UID runtime directory (/run/user/<uid>/np-ctl-<rand>/control.sock)
	//    with unpredictable 0700 folder name (not hidden by PrivateTmp=yes).
	if got, ok := tryRandomDir(fmt.Sprintf("/run/user/%d", os.Getuid())); ok {
		return got, nil
	}
	// 4. Random private fallback inside os.TempDir().
	if got, ok := tryRandomDir(os.TempDir()); ok {
		return got, nil
	}
	return controlBindAttempt{}, fmt.Errorf("could not bind plugin control socket at any candidate path: %s", strings.Join(errs, "; "))
}

// ListenControl opens a private Unix control socket so local CLI commands
// (neopbx-server plugins disable|enable|status) can control the running server
// even when the HTTP console is unreachable. It prefers systemd's
// RuntimeDirectory, then DATA_DIR/plugins/control.sock when it fits sun_path,
// then random 0700 local runtime/temp fallbacks, recording the exact path (or
// error) in DATA_DIR/plugins/control.json so CLI commands always know the truth.
func (s *Supervisor) ListenControl(ctx context.Context) error {
	if s.dataDir == "" {
		return nil
	}
	CleanupStale(s.dataDir)

	bound, err := bindControlSocket(s.dataDir)
	if err != nil {
		_ = WriteControlEndpoint(s.dataDir, ControlEndpoint{PID: os.Getpid(), Error: err.Error()})
		return err
	}
	ln := bound.ln
	sockPath := bound.sockPath

	mux := http.NewServeMux()
	mux.HandleFunc("GET /status", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(s.Status())
	})
	mux.HandleFunc("POST /disable", func(w http.ResponseWriter, r *http.Request) {
		snap, err := s.Disable(ReasonOperator)
		w.Header().Set("Content-Type", "application/json")
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
		}
		_ = json.NewEncoder(w).Encode(snap)
	})
	mux.HandleFunc("POST /enable", func(w http.ResponseWriter, r *http.Request) {
		snap, err := s.Enable(r.Context())
		w.Header().Set("Content-Type", "application/json")
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
		}
		_ = json.NewEncoder(w).Encode(snap)
	})

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}

	s.mu.Lock()
	s.controlLn = ln
	s.controlSrv = srv
	s.controlSock = sockPath
	s.controlSockDir = bound.createdDir
	s.mu.Unlock()

	if err := WriteControlEndpoint(s.dataDir, ControlEndpoint{Socket: sockPath, PID: os.Getpid()}); err != nil {
		_ = ln.Close()
		_ = os.Remove(sockPath)
		if bound.createdDir != "" {
			_ = os.RemoveAll(bound.createdDir)
		}
		return fmt.Errorf("write plugin control endpoint: %w", err)
	}

	go func() {
		err := srv.Serve(strictPeerListener{UnixListener: ln, expectedUID: os.Getuid()})
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.logf("[plugins] WARN: control socket stopped: %v", err)
		}
	}()
	return nil
}

// ControlStatus queries the running server's control socket when available,
// falling back to reading state.json directly when no server is running.
// If control.json points at a live PID whose socket cannot be reached, it
// returns an explicit error instead of reporting that the server is stopped.
func ControlStatus(ctx context.Context, dataDir string, configEnabled bool) (snap StatusSnapshot, live bool, err error) {
	if ep, rerr := ReadControlEndpoint(dataDir); rerr == nil {
		if ep.Socket != "" {
			s, derr := callControl(ctx, ep.Socket, http.MethodGet, "/status")
			if derr == nil {
				return s, true, nil
			}
			if ep.PID > 0 && processAlive(ep.PID) {
				return StatusSnapshot{}, false, fmt.Errorf("server (pid %d) appears to be running, but its plugin control socket %s could not be reached: %w", ep.PID, ep.Socket, derr)
			}
		} else if ep.Error != "" && ep.PID > 0 && processAlive(ep.PID) {
			return StatusSnapshot{}, false, fmt.Errorf("server (pid %d) is running, but its plugin control socket is unavailable: %s", ep.PID, ep.Error)
		}
	}
	st, err := ReadState(dataDir)
	if err != nil {
		return StatusSnapshot{}, false, err
	}
	disabled := st.Disabled || !configEnabled
	reason := st.Reason
	if !configEnabled && reason == "" {
		reason = ReasonConfig
	}
	lim := DefaultLimits()
	var helpers []HelperStatus
	for k, ps := range st.Plugins {
		if ps.Disabled || ps.FailedStarts > 0 || ps.BridgeFaults > 0 {
			helpers = append(helpers, HelperStatus{
				PluginKey:        k,
				Running:          false,
				Disabled:         ps.Disabled,
				Reason:           ps.Reason,
				DisabledAt:       ps.DisabledAt,
				FailedStarts:     ps.FailedStarts,
				BridgeFaults:     ps.BridgeFaults,
				MemoryLimitBytes: lim.HelperMemoryBytes,
			})
		}
	}
	return StatusSnapshot{
		ConfigEnabled:         configEnabled,
		Disabled:              disabled,
		Reason:                reason,
		DisabledAt:            st.DisabledAt,
		FailedStarts:          st.FailedStarts,
		MaxHelpers:            lim.MaxHelpers,
		TotalMemoryLimitBytes: lim.TotalMemoryBytes,
		Helpers:               helpers,
		Limits:                lim,
	}, false, nil
}

// ControlDisable persists the disabled switch to state.json and immediately
// stops the plugin helper in any running server via its control socket.
// If a running server PID cannot be reached over its control socket, the state
// file is still updated and an error is returned so the caller exits non-zero.
func ControlDisable(ctx context.Context, dataDir string, configEnabled bool) (snap StatusSnapshot, live bool, err error) {
	st, err := SetDisabled(dataDir, true, ReasonOperator, time.Now())
	if err != nil {
		return StatusSnapshot{}, false, err
	}
	if ep, rerr := ReadControlEndpoint(dataDir); rerr == nil {
		if ep.Socket != "" {
			s, derr := callControl(ctx, ep.Socket, http.MethodPost, "/disable")
			if derr == nil {
				return s, true, nil
			}
			if ep.PID > 0 && processAlive(ep.PID) {
				return StatusSnapshot{
					ConfigEnabled: configEnabled,
					Disabled:      st.Disabled,
					Reason:        st.Reason,
					DisabledAt:    st.DisabledAt,
					FailedStarts:  st.FailedStarts,
					Limits:        DefaultLimits(),
				}, false, fmt.Errorf("saved disabled switch in state.json, but could not reach running server (pid %d) at %s to stop the live helper: %w", ep.PID, ep.Socket, derr)
			}
		} else if ep.Error != "" && ep.PID > 0 && processAlive(ep.PID) {
			return StatusSnapshot{
				ConfigEnabled: configEnabled,
				Disabled:      st.Disabled,
				Reason:        st.Reason,
				DisabledAt:    st.DisabledAt,
				FailedStarts:  st.FailedStarts,
				Limits:        DefaultLimits(),
			}, false, fmt.Errorf("saved disabled switch in state.json, but running server (pid %d) has no control socket: %s", ep.PID, ep.Error)
		}
	}
	return StatusSnapshot{
		ConfigEnabled: configEnabled,
		Disabled:      st.Disabled,
		Reason:        st.Reason,
		DisabledAt:    st.DisabledAt,
		FailedStarts:  st.FailedStarts,
		Limits:        DefaultLimits(),
	}, false, nil
}

// ControlEnable clears the disabled switch and failed-start counter in
// state.json and notifies any running server via its control socket.
// If a running server PID cannot be reached, an explicit error is returned.
func ControlEnable(ctx context.Context, dataDir string, configEnabled bool) (snap StatusSnapshot, live bool, err error) {
	st, err := SetDisabled(dataDir, false, "", time.Now())
	if err != nil {
		return StatusSnapshot{}, false, err
	}
	if ep, rerr := ReadControlEndpoint(dataDir); rerr == nil {
		if ep.Socket != "" {
			s, derr := callControl(ctx, ep.Socket, http.MethodPost, "/enable")
			if derr == nil {
				return s, true, nil
			}
			if ep.PID > 0 && processAlive(ep.PID) {
				return StatusSnapshot{}, false, fmt.Errorf("saved enabled state in state.json, but could not reach running server (pid %d) at %s: %w", ep.PID, ep.Socket, derr)
			}
		} else if ep.Error != "" && ep.PID > 0 && processAlive(ep.PID) {
			return StatusSnapshot{}, false, fmt.Errorf("saved enabled state in state.json, but running server (pid %d) has no control socket: %s", ep.PID, ep.Error)
		}
	}
	disabled := !configEnabled
	reason := ""
	if disabled {
		reason = ReasonConfig
	}
	return StatusSnapshot{
		ConfigEnabled: configEnabled,
		Disabled:      disabled,
		Reason:        reason,
		FailedStarts:  st.FailedStarts,
		Limits:        DefaultLimits(),
	}, false, nil
}

func callControl(ctx context.Context, socket, method, path string) (StatusSnapshot, error) {
	hc := &http.Client{
		Transport: &http.Transport{
			DialContext: dialPeerUnix(socket, os.Getuid(), 0),
		},
		Timeout: 5 * time.Second,
	}
	defer hc.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, method, "http://plugin-control"+path, nil)
	if err != nil {
		return StatusSnapshot{}, err
	}
	resp, err := hc.Do(req)
	if err != nil {
		return StatusSnapshot{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return StatusSnapshot{}, fmt.Errorf("control %s %s answered %d", method, path, resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxControlRespBytes+1))
	if err != nil {
		return StatusSnapshot{}, err
	}
	if len(raw) > maxControlRespBytes {
		return StatusSnapshot{}, fmt.Errorf("control %s %s response exceeded %d bytes", method, path, maxControlRespBytes)
	}
	var snap StatusSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return StatusSnapshot{}, err
	}
	return snap, nil
}
