package pluginhost

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// MaxFailedStarts is how many consecutive server starts may fail before plugins
// stay switched off automatically on the next start.
const MaxFailedStarts = 3

// Reasons stored in State.Reason when plugins are switched off.
const (
	ReasonOperator     = "operator"
	ReasonFailedStarts = "failed_starts"
	ReasonConfig       = "config"
)

// State is the persistent switch and startup-crash tracker stored in
// DATA_DIR/plugins/state.json.
type State struct {
	Disabled     bool       `json:"disabled"`
	Reason       string     `json:"reason,omitempty"`
	DisabledAt   *time.Time `json:"disabled_at,omitempty"`
	FailedStarts int        `json:"failed_starts"`
}

// ControlEndpoint records the running server's live control socket in
// DATA_DIR/plugins/control.json so CLI commands can reach it even when the HTTP
// console does not load.
type ControlEndpoint struct {
	Socket string `json:"socket"`
	PID    int    `json:"pid"`
}

// StateDir returns DATA_DIR/plugins.
func StateDir(dataDir string) string {
	return filepath.Join(dataDir, "plugins")
}

// StatePath returns DATA_DIR/plugins/state.json.
func StatePath(dataDir string) string {
	return filepath.Join(StateDir(dataDir), "state.json")
}

// ControlPath returns DATA_DIR/plugins/control.json.
func ControlPath(dataDir string) string {
	return filepath.Join(StateDir(dataDir), "control.json")
}

// ReadState reads state.json; a missing file returns a zero (enabled) State.
func ReadState(dataDir string) (State, error) {
	if dataDir == "" {
		return State{}, nil
	}
	raw, err := os.ReadFile(StatePath(dataDir))
	if errors.Is(err, fs.ErrNotExist) {
		return State{}, nil
	}
	if err != nil {
		return State{}, fmt.Errorf("read plugin state: %w", err)
	}
	var st State
	if err := json.Unmarshal(raw, &st); err != nil {
		return State{}, fmt.Errorf("decode plugin state: %w", err)
	}
	return st, nil
}

func writeJSONAtomic(path string, v any) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	ok = true
	return nil
}

// WriteState persists st atomically into DATA_DIR/plugins/state.json.
func WriteState(dataDir string, st State) error {
	if dataDir == "" {
		return nil
	}
	return writeJSONAtomic(StatePath(dataDir), st)
}

// BeginStart records a server start attempt when plugins are configured on.
// If three prior starts failed before MarkReady ran, BeginStart latches
// plugins off with ReasonFailedStarts and returns allow=false.
func BeginStart(dataDir string, configEnabled bool, now time.Time) (allow bool, st State, latched bool, err error) {
	st, err = ReadState(dataDir)
	if err != nil {
		// A corrupt state file must never stop the server; keep plugins off safely.
		return false, State{Disabled: true, Reason: ReasonFailedStarts}, false, err
	}
	if !configEnabled {
		return false, st, false, nil
	}
	if st.Disabled {
		return false, st, false, nil
	}
	if st.FailedStarts >= MaxFailedStarts {
		ts := now.UTC()
		st.Disabled = true
		st.Reason = ReasonFailedStarts
		st.DisabledAt = &ts
		if werr := WriteState(dataDir, st); werr != nil {
			return false, st, true, werr
		}
		return false, st, true, nil
	}
	st.FailedStarts++
	if werr := WriteState(dataDir, st); werr != nil {
		return false, st, false, werr
	}
	return true, st, false, nil
}

// MarkReady resets FailedStarts to zero once the server has completed startup.
// It preserves Disabled if plugins were switched off in the meantime.
func MarkReady(dataDir string) error {
	if dataDir == "" {
		return nil
	}
	st, err := ReadState(dataDir)
	if err != nil {
		return err
	}
	if st.FailedStarts == 0 {
		return nil
	}
	st.FailedStarts = 0
	return WriteState(dataDir, st)
}

// CancelStart rolls back the in-flight start increment when the server stops
// cleanly before becoming ready (for example on SIGTERM, SIGINT, or an
// operator-requested restart), so quick admin restarts never count as failed
// starts.
func CancelStart(dataDir string) error {
	if dataDir == "" {
		return nil
	}
	st, err := ReadState(dataDir)
	if err != nil {
		return err
	}
	if st.FailedStarts <= 0 {
		return nil
	}
	st.FailedStarts--
	return WriteState(dataDir, st)
}

// SetDisabled updates the persistent switch in state.json. Enabling also clears
// the failed-start counter and disabled reason.
func SetDisabled(dataDir string, disabled bool, reason string, now time.Time) (State, error) {
	st, err := ReadState(dataDir)
	if err != nil {
		st = State{}
	}
	if disabled {
		ts := now.UTC()
		if reason == "" {
			reason = ReasonOperator
		}
		st.Disabled = true
		st.Reason = reason
		st.DisabledAt = &ts
	} else {
		st.Disabled = false
		st.Reason = ""
		st.DisabledAt = nil
		st.FailedStarts = 0
	}
	if err := WriteState(dataDir, st); err != nil {
		return st, err
	}
	return st, nil
}

// WriteControlEndpoint writes control.json so CLI commands can find the running
// server's control socket.
func WriteControlEndpoint(dataDir string, ep ControlEndpoint) error {
	if dataDir == "" {
		return nil
	}
	return writeJSONAtomic(ControlPath(dataDir), ep)
}

// ReadControlEndpoint reads control.json; returns fs.ErrNotExist when absent.
func ReadControlEndpoint(dataDir string) (ControlEndpoint, error) {
	if dataDir == "" {
		return ControlEndpoint{}, fs.ErrNotExist
	}
	raw, err := os.ReadFile(ControlPath(dataDir))
	if err != nil {
		return ControlEndpoint{}, err
	}
	var ep ControlEndpoint
	if err := json.Unmarshal(raw, &ep); err != nil {
		return ControlEndpoint{}, err
	}
	return ep, nil
}

// RemoveControlEndpoint removes control.json when it belongs to expectedPID
// (or unconditionally when expectedPID <= 0).
func RemoveControlEndpoint(dataDir string, expectedPID int) {
	if dataDir == "" {
		return
	}
	if expectedPID > 0 {
		ep, err := ReadControlEndpoint(dataDir)
		if err != nil || ep.PID != expectedPID {
			return
		}
	}
	_ = os.Remove(ControlPath(dataDir))
}
