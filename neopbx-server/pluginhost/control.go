package pluginhost

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// ListenControl opens a private Unix control socket so local CLI commands
// (neopbx-server plugins disable|enable|status) can control the running server
// even when the HTTP console is unreachable.
func (s *Supervisor) ListenControl(ctx context.Context) error {
	if s.dataDir == "" {
		return nil
	}
	sockPath := filepath.Join(s.socketDir, "control.sock")
	ln, err := listenPrivateUnix(sockPath)
	if err != nil {
		return fmt.Errorf("listen plugin control socket: %w", err)
	}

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
	s.mu.Unlock()

	if err := WriteControlEndpoint(s.dataDir, ControlEndpoint{Socket: sockPath, PID: os.Getpid()}); err != nil {
		_ = ln.Close()
		_ = os.Remove(sockPath)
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
// falling back to reading state.json directly when the server is stopped.
func ControlStatus(ctx context.Context, dataDir string, configEnabled bool) (snap StatusSnapshot, live bool, err error) {
	if ep, rerr := ReadControlEndpoint(dataDir); rerr == nil && ep.Socket != "" {
		if s, derr := callControl(ctx, ep.Socket, http.MethodGet, "/status"); derr == nil {
			return s, true, nil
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
	return StatusSnapshot{
		ConfigEnabled: configEnabled,
		Disabled:      disabled,
		Reason:        reason,
		DisabledAt:    st.DisabledAt,
		FailedStarts:  st.FailedStarts,
		Limits:        DefaultLimits(),
	}, false, nil
}

// ControlDisable persists the disabled switch to state.json and immediately
// stops the plugin helper in any running server via its control socket.
func ControlDisable(ctx context.Context, dataDir string, configEnabled bool) (snap StatusSnapshot, live bool, err error) {
	st, err := SetDisabled(dataDir, true, ReasonOperator, time.Now())
	if err != nil {
		return StatusSnapshot{}, false, err
	}
	if ep, rerr := ReadControlEndpoint(dataDir); rerr == nil && ep.Socket != "" {
		if s, derr := callControl(ctx, ep.Socket, http.MethodPost, "/disable"); derr == nil {
			return s, true, nil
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
// state.json and starts the plugin helper in any running server via its control
// socket (unless NEOPBX_PLUGINS=off overrides it).
func ControlEnable(ctx context.Context, dataDir string, configEnabled bool) (snap StatusSnapshot, live bool, err error) {
	st, err := SetDisabled(dataDir, false, "", time.Now())
	if err != nil {
		return StatusSnapshot{}, false, err
	}
	if ep, rerr := ReadControlEndpoint(dataDir); rerr == nil && ep.Socket != "" {
		if s, derr := callControl(ctx, ep.Socket, http.MethodPost, "/enable"); derr == nil {
			return s, true, nil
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
	var snap StatusSnapshot
	if err := json.NewDecoder(resp.Body).Decode(&snap); err != nil {
		return StatusSnapshot{}, err
	}
	return snap, nil
}
