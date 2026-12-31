package pluginhost

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// MaxFailedStarts is how many consecutive helper/plugin starts may fail before
// plugins stay switched off automatically until an operator re-enables them.
const MaxFailedStarts = 3

// MaxBridgeFaults is how many host-call bridge violations (broken frames,
// floods, write timeouts) a single plugin may trigger before only that plugin
// is switched off automatically.
const MaxBridgeFaults = 3

// MaxRuntimeFaults is how many unexpected runtime exits (crashes, health-probe
// hangs, or memory-ceiling kills) a single plugin may hit before only that
// plugin is switched off automatically with a notice.
const MaxRuntimeFaults = 3

// Reasons stored in State.Reason or PluginFailureState.Reason when disabled.
const (
	ReasonOperator     = "operator"
	ReasonFailedStarts = "failed_starts"
	ReasonBridgeFault  = "bridge_fault"
	ReasonRuntimeFault = "repeated_faults"
	ReasonConfig       = "config"
	ReasonSandbox      = "sandbox"
)

// PluginFailureState tracks consecutive failed helper starts, sliding-window
// bridge faults, and sliding-window runtime faults for one plugin.
type PluginFailureState struct {
	Disabled          bool        `json:"disabled"`
	Reason            string      `json:"reason,omitempty"`
	LastFault         string      `json:"last_fault,omitempty"`
	DisabledAt        *time.Time  `json:"disabled_at,omitempty"`
	FailedStarts      int         `json:"failed_starts"`
	BridgeFaults      int         `json:"bridge_faults,omitempty"`
	BridgeFaultTimes  []time.Time `json:"bridge_fault_times,omitempty"`
	RuntimeFaults     int         `json:"runtime_faults,omitempty"`
	RuntimeFaultTimes []time.Time `json:"runtime_fault_times,omitempty"`
}

func pruneFaultTimes(times []time.Time, now time.Time, window time.Duration) []time.Time {
	if window <= 0 {
		window = DefaultFaultWindow
	}
	cutoff := now.Add(-window)
	var out []time.Time
	for _, t := range times {
		if t.After(cutoff) {
			out = append(out, t)
		}
	}
	return out
}

// State is the persistent switch and startup-crash tracker stored in
// DATA_DIR/plugins/state.json.
type State struct {
	Disabled     bool                          `json:"disabled"`
	Reason       string                        `json:"reason,omitempty"`
	DisabledAt   *time.Time                    `json:"disabled_at,omitempty"`
	FailedStarts int                           `json:"failed_starts"`
	Plugins      map[string]PluginFailureState `json:"plugins,omitempty"`
}

// ControlEndpoint records the running server's live control socket in
// DATA_DIR/plugins/control.json so CLI commands can reach it even when the HTTP
// console does not load. Error is set when the running server could not bind a
// control socket (for example on a filesystem without Unix sockets).
type ControlEndpoint struct {
	Socket string `json:"socket,omitempty"`
	PID    int    `json:"pid"`
	Error  string `json:"error,omitempty"`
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

// ControlSocketPath returns DATA_DIR/plugins/control.sock, which is visible to
// both the server (even under systemd PrivateTmp=yes) and local CLI commands.
func ControlSocketPath(dataDir string) string {
	return filepath.Join(StateDir(dataDir), "control.sock")
}

// HelperRunDir returns DATA_DIR/plugins/run for per-server helper sockets.
func HelperRunDir(dataDir string) string {
	return filepath.Join(StateDir(dataDir), "run")
}

// CleanupStale removes leftover control.json entries, control sockets, and
// helper socket folders left behind by a previously crashed server process.
// It leaves files untouched if the PID recorded in control.json is still alive.
func CleanupStale(dataDir string) {
	if dataDir == "" {
		return
	}
	ep, err := ReadControlEndpoint(dataDir)
	if err == nil {
		if ep.PID > 0 && ep.PID != os.Getpid() && processAlive(ep.PID) {
			// Another server instance is currently running against this dataDir.
			return
		}
		if ep.Socket != "" {
			_ = os.Remove(ep.Socket)
			sockDir := filepath.Dir(ep.Socket)
			base := filepath.Base(sockDir)
			if strings.HasPrefix(base, "np-ctl-") || strings.HasPrefix(base, "np-") {
				_ = os.RemoveAll(sockDir)
			}
		}
		_ = os.Remove(ControlPath(dataDir))
	} else if !errors.Is(err, fs.ErrNotExist) {
		// Corrupt control.json left behind by a crash.
		_ = os.Remove(ControlPath(dataDir))
	}

	// Clean up stale control.sock and helper run subdirs from dead processes,
	// leaving the current process's own socket folder untouched.
	_ = os.Remove(ControlSocketPath(dataDir))
	runDir := HelperRunDir(dataDir)
	entries, rerr := os.ReadDir(runDir)
	if rerr == nil {
		ownPID := os.Getpid()
		for _, e := range entries {
			name := e.Name()
			if strings.HasPrefix(name, "srv-") || strings.HasPrefix(name, "ph-") {
				if pid, ok := parseRunDirPID(name); ok && (pid == ownPID || processAlive(pid)) {
					continue
				}
				_ = os.RemoveAll(filepath.Join(runDir, name))
			} else if strings.HasPrefix(name, "h-") {
				_ = os.RemoveAll(filepath.Join(runDir, name))
			}
		}
	}
}

func parseRunDirPID(name string) (int, bool) {
	rest := name
	switch {
	case strings.HasPrefix(name, "srv-"):
		rest = strings.TrimPrefix(name, "srv-")
	case strings.HasPrefix(name, "ph-"):
		rest = strings.TrimPrefix(name, "ph-")
	default:
		return 0, false
	}
	pidStr, _, _ := strings.Cut(rest, "-")
	pid, err := strconv.Atoi(pidStr)
	if err != nil || pid <= 0 {
		return 0, false
	}
	return pid, true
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

// BeginStart records a plugin helper start attempt when plugins are configured
// on. If three prior attempts failed before MarkReady ran, BeginStart latches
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

// MarkReady resets FailedStarts to zero once the plugin helper has started
// cleanly. It preserves Disabled if plugins were switched off in the meantime.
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

// CancelStart rolls back the in-flight start increment when a helper start is
// canceled cleanly (for example on server shutdown or operator disable), so
// quick admin restarts never count as failed starts.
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
// the failed-start counters and disabled reasons across plugins.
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
		st.Plugins = nil
	}
	if err := WriteState(dataDir, st); err != nil {
		return st, err
	}
	return st, nil
}

// BeginPluginStart records a start attempt for pluginKey in state.json. Three
// consecutive failed starts latch only that plugin off without disabling other
// plugins on the server. When pluginKey is defaultPluginKey, it delegates to
// BeginStart for backwards compatibility.
func BeginPluginStart(dataDir, pluginKey string, configEnabled bool, now time.Time) (allow bool, pstate PluginFailureState, globalDisabled bool, latched bool, err error) {
	if pluginKey == "" || pluginKey == defaultPluginKey {
		ok, st, l, err := BeginStart(dataDir, configEnabled, now)
		return ok, PluginFailureState{
			Disabled:     st.Disabled,
			Reason:       st.Reason,
			DisabledAt:   st.DisabledAt,
			FailedStarts: st.FailedStarts,
		}, st.Disabled, l, err
	}
	st, err := ReadState(dataDir)
	if err != nil {
		return false, PluginFailureState{Disabled: true, Reason: ReasonFailedStarts}, true, false, err
	}
	if !configEnabled || st.Disabled {
		return false, PluginFailureState{}, true, false, nil
	}
	if st.Plugins == nil {
		st.Plugins = make(map[string]PluginFailureState)
	}
	ps := st.Plugins[pluginKey]
	if ps.Disabled {
		return false, ps, false, false, nil
	}
	if ps.FailedStarts >= MaxFailedStarts {
		ts := now.UTC()
		ps.Disabled = true
		ps.Reason = ReasonFailedStarts
		ps.DisabledAt = &ts
		st.Plugins[pluginKey] = ps
		if werr := WriteState(dataDir, st); werr != nil {
			return false, ps, false, true, werr
		}
		return false, ps, false, true, nil
	}
	ps.FailedStarts++
	st.Plugins[pluginKey] = ps
	if werr := WriteState(dataDir, st); werr != nil {
		return false, ps, false, false, werr
	}
	return true, ps, false, false, nil
}

// MarkPluginReady resets the failed-start counter for pluginKey once its helper
// is healthy.
func MarkPluginReady(dataDir, pluginKey string) error {
	if dataDir == "" {
		return nil
	}
	if pluginKey == "" || pluginKey == defaultPluginKey {
		return MarkReady(dataDir)
	}
	st, err := ReadState(dataDir)
	if err != nil {
		return err
	}
	ps, ok := st.Plugins[pluginKey]
	if !ok || ps.FailedStarts == 0 {
		return nil
	}
	ps.FailedStarts = 0
	if !ps.Disabled && ps.BridgeFaults == 0 && ps.RuntimeFaults == 0 {
		delete(st.Plugins, pluginKey)
	} else {
		st.Plugins[pluginKey] = ps
	}
	return WriteState(dataDir, st)
}

// RecordPluginBridgeFault records a bridge fault timestamp for pluginKey in
// state.json within window and latches only that plugin off with
// ReasonBridgeFault once it reaches MaxBridgeFaults inside the window.
func RecordPluginBridgeFault(dataDir, pluginKey string, now time.Time, window time.Duration) (pstate PluginFailureState, latched bool, err error) {
	if dataDir == "" {
		return PluginFailureState{}, false, nil
	}
	st, err := ReadState(dataDir)
	if err != nil {
		return PluginFailureState{}, false, err
	}
	if st.Plugins == nil {
		st.Plugins = make(map[string]PluginFailureState)
	}
	ps := st.Plugins[pluginKey]
	ps.BridgeFaultTimes = append(pruneFaultTimes(ps.BridgeFaultTimes, now, window), now.UTC())
	ps.BridgeFaults = len(ps.BridgeFaultTimes)
	if ps.BridgeFaults >= MaxBridgeFaults && !ps.Disabled {
		ts := now.UTC()
		ps.Disabled = true
		ps.Reason = ReasonBridgeFault
		ps.DisabledAt = &ts
		latched = true
	}
	st.Plugins[pluginKey] = ps
	if werr := WriteState(dataDir, st); werr != nil {
		return ps, latched, werr
	}
	return ps, latched, nil
}

// RecordPluginRuntimeFault records a runtime fault timestamp for pluginKey in
// state.json (for crashes, hangs, or memory-ceiling kills) within window and
// latches only that plugin off with ReasonRuntimeFault once it reaches
// MaxRuntimeFaults inside the window.
func RecordPluginRuntimeFault(dataDir, pluginKey, detail string, now time.Time, window time.Duration) (pstate PluginFailureState, latched bool, err error) {
	if dataDir == "" {
		return PluginFailureState{}, false, nil
	}
	st, err := ReadState(dataDir)
	if err != nil {
		return PluginFailureState{}, false, err
	}
	if st.Plugins == nil {
		st.Plugins = make(map[string]PluginFailureState)
	}
	ps := st.Plugins[pluginKey]
	ps.RuntimeFaultTimes = append(pruneFaultTimes(ps.RuntimeFaultTimes, now, window), now.UTC())
	ps.RuntimeFaults = len(ps.RuntimeFaultTimes)
	if detail != "" {
		ps.LastFault = detail
	}
	if ps.RuntimeFaults >= MaxRuntimeFaults && !ps.Disabled {
		ts := now.UTC()
		ps.Disabled = true
		ps.Reason = ReasonRuntimeFault
		ps.DisabledAt = &ts
		latched = true
	}
	st.Plugins[pluginKey] = ps
	if werr := WriteState(dataDir, st); werr != nil {
		return ps, latched, werr
	}
	return ps, latched, nil
}

// ClearPluginFaults resets runtime and bridge fault history for pluginKey in
// state.json after a clean idle shutdown.
func ClearPluginFaults(dataDir, pluginKey string) error {
	if dataDir == "" {
		return nil
	}
	st, err := ReadState(dataDir)
	if err != nil {
		return err
	}
	ps, ok := st.Plugins[pluginKey]
	if !ok || (ps.RuntimeFaults == 0 && len(ps.RuntimeFaultTimes) == 0 && ps.BridgeFaults == 0 && len(ps.BridgeFaultTimes) == 0) {
		return nil
	}
	ps.RuntimeFaults = 0
	ps.RuntimeFaultTimes = nil
	ps.BridgeFaults = 0
	ps.BridgeFaultTimes = nil
	ps.LastFault = ""
	if !ps.Disabled && ps.FailedStarts == 0 {
		delete(st.Plugins, pluginKey)
	} else {
		st.Plugins[pluginKey] = ps
	}
	return WriteState(dataDir, st)
}

// CancelPluginStart rolls back an in-flight start increment for pluginKey when
// a start is canceled cleanly.
func CancelPluginStart(dataDir, pluginKey string) error {
	if dataDir == "" {
		return nil
	}
	if pluginKey == "" || pluginKey == defaultPluginKey {
		return CancelStart(dataDir)
	}
	st, err := ReadState(dataDir)
	if err != nil {
		return err
	}
	ps, ok := st.Plugins[pluginKey]
	if !ok || ps.FailedStarts <= 0 {
		return nil
	}
	ps.FailedStarts--
	if ps.FailedStarts == 0 && !ps.Disabled {
		delete(st.Plugins, pluginKey)
	} else {
		st.Plugins[pluginKey] = ps
	}
	return WriteState(dataDir, st)
}

// EnablePluginState clears a single plugin's failed-start latch in state.json.
func EnablePluginState(dataDir, pluginKey string) error {
	if dataDir == "" {
		return nil
	}
	if pluginKey == "" || pluginKey == defaultPluginKey {
		_, err := SetDisabled(dataDir, false, "", time.Now())
		return err
	}
	st, err := ReadState(dataDir)
	if err != nil {
		return err
	}
	if _, ok := st.Plugins[pluginKey]; !ok {
		return nil
	}
	delete(st.Plugins, pluginKey)
	return WriteState(dataDir, st)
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
