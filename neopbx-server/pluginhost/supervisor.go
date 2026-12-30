package pluginhost

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// defaultPluginKey is the key used when callers invoke without setting
// InvokeRequest.PluginKey (or start an eager helper via Start).
const defaultPluginKey = "default"

// SupervisorOptions configure a Supervisor.
type SupervisorOptions struct {
	// Binary overrides os.Executable() (primarily for tests).
	Binary string
	// DataDir is NEOPBX_DATA_DIR, used for state.json, control.json, and sockets.
	// Empty disables persistent state and the control socket.
	DataDir string
	// ConfigEnabled reflects NEOPBX_PLUGINS (true unless explicitly turned off).
	ConfigEnabled bool
	// LazyStart keeps helpers stopped until a plugin is actually invoked, so a
	// server with no active plugins runs zero helper processes.
	LazyStart bool
	// EngineMode forces "auto", "compiler", or "interpreter" (empty = "auto").
	EngineMode string
	// Limits configures resource ceilings. Zero fields take defaults.
	Limits Limits
	// Logf logs lifecycle events; nil discards log lines.
	Logf func(format string, args ...any)
}

// HelperStatus describes one per-plugin helper process (running or disabled
// after repeated failed starts).
type HelperStatus struct {
	PluginKey        string        `json:"plugin_key"`
	Running          bool          `json:"running"`
	PID              int           `json:"pid,omitempty"`
	Disabled         bool          `json:"disabled,omitempty"`
	Reason           string        `json:"reason,omitempty"`
	DisabledAt       *time.Time    `json:"disabled_at,omitempty"`
	FailedStarts     int           `json:"failed_starts,omitempty"`
	BridgeFaults     int           `json:"bridge_faults,omitempty"`
	Nice             int           `json:"nice,omitempty"`
	RSSBytes         uint64        `json:"rss_bytes,omitempty"`
	PrivateBytes     uint64        `json:"private_bytes,omitempty"`
	MemoryLimitBytes uint64        `json:"memory_limit_bytes,omitempty"`
	CPUTime          time.Duration `json:"cpu_ns,omitempty"`
	EngineMode       string        `json:"engine_mode,omitempty"`
	EngineNote       string        `json:"engine_note,omitempty"`
	Sandbox          SandboxInfo   `json:"sandbox,omitempty"`
	Restarts         int           `json:"restarts,omitempty"`
	ActiveCalls      int           `json:"active_calls,omitempty"`
	Holds            int           `json:"holds,omitempty"`
	StartedAt        *time.Time    `json:"started_at,omitempty"`
	LastUsedAt       *time.Time    `json:"last_used_at,omitempty"`
}

// StatusSnapshot describes the live state of the plugin host and all per-plugin
// helper processes.
type StatusSnapshot struct {
	ConfigEnabled         bool           `json:"config_enabled"`
	Disabled              bool           `json:"disabled"`
	Reason                string         `json:"reason,omitempty"`
	DisabledAt            *time.Time     `json:"disabled_at,omitempty"`
	FailedStarts          int            `json:"failed_starts"`
	HelperRunning         bool           `json:"helper_running"`
	StoppedHelper         bool           `json:"stopped_helper,omitempty"`
	HelperPID             int            `json:"helper_pid,omitempty"`
	HelperNice            int            `json:"helper_nice,omitempty"`
	HelperRSS             uint64         `json:"helper_rss_bytes,omitempty"`
	HelperCPU             time.Duration  `json:"helper_cpu_ns,omitempty"`
	RunningHelpers        int            `json:"running_helpers"`
	MaxHelpers            int            `json:"max_helpers"`
	TotalRSSBytes         uint64         `json:"total_rss_bytes,omitempty"`
	TotalPrivateBytes     uint64         `json:"total_private_bytes,omitempty"`
	TotalMemoryLimitBytes uint64         `json:"total_memory_limit_bytes,omitempty"`
	Helpers               []HelperStatus `json:"helpers,omitempty"`
	EngineMode            string         `json:"engine_mode,omitempty"`
	EngineNote            string         `json:"engine_note,omitempty"`
	Sandbox               SandboxInfo    `json:"sandbox,omitempty"`
	SandboxError          string         `json:"sandbox_error,omitempty"`
	Restarts              int            `json:"restarts"`
	ActiveCalls           int            `json:"active_calls"`
	Limits                Limits         `json:"limits"`
}

type helperProc struct {
	pluginKey  string
	pid        int
	socketDir  string
	socketPath string
	cmd        *exec.Cmd
	pipeW      *os.File
	cbParent   *os.File
	client     *http.Client
	transport  *http.Transport
	stderr     *limitedBuffer
	engineMode string
	engineNote string
	sandbox    SandboxInfo
	startedAt  time.Time
	exited     chan struct{}
	waitErr    error
	killOnce   sync.Once
}

// pluginWorker owns the isolated helper process, private socket directory,
// host-call bridge, concurrency semaphore, idle timer, keep-alive holds, and
// failed-start latch for a single plugin.
type pluginWorker struct {
	pluginKey string
	startMu   sync.Mutex
	execSem   chan struct{}

	// All fields below are protected by Supervisor.mu.
	gen          int
	proc         *helperProc
	spawning     bool
	spawnDone    chan struct{}
	spawnCancel  context.CancelFunc
	stopping     bool
	everStarted  bool
	activeCalls  int
	holds        int
	lastUsed     time.Time
	restarts     int
	backoff      time.Duration
	failedStarts int
	bridgeFaults int
	disabled     bool
	reason       string
	disabledAt   *time.Time
	restartDue   time.Time
	wantRestart  bool
}

// Supervisor owns the pool of per-plugin isolated helper processes, enforces
// per-plugin and global memory budgets with longest-idle eviction, monitors
// health and idle timeouts, and enforces the live disable switch.
type Supervisor struct {
	binary           string
	dataDir          string
	configEnabled    bool
	lazyStart        bool
	engineMode       string
	testEnableMDWE   bool
	testFailSandbox  bool
	testBinaryForKey func(pluginKey string) string
	limits           Limits
	logf             func(format string, args ...any)
	now              func() time.Time
	lifeCtx          context.Context
	lifeCancel       context.CancelFunc

	// Lock ordering: poolMu -> worker.startMu -> mu. Never invert.
	poolMu sync.Mutex

	mu           sync.Mutex
	socketDir    string
	disabled     bool
	reason       string
	disabledAt   *time.Time
	failedStarts int
	sandboxError string
	closed       bool
	everStarted  bool
	restarts     int
	activeCalls  int
	// proc mirrors workers[defaultPluginKey].proc for backwards-compatible
	// package tests that inspect the single default helper directly.
	proc    *helperProc
	workers map[string]*pluginWorker

	stopCh       chan struct{}
	watchdogDone chan struct{}
	wakeWatchCh  chan struct{}

	invokesMu         sync.RWMutex
	activeInvokes     map[string]*activeInvoke
	hostRateLimiter   *hostCallRateLimiter
	pluginPanics      *pluginPanicTracker
	maxInFlightCalls  int
	maxFramesPerSec   int
	hostWriteTimeout  time.Duration
	bridgeTerminateCb func(reason string)

	controlLn      *net.UnixListener
	controlSrv     *http.Server
	controlSock    string
	controlSockDir string
}

// NewSupervisor creates a Supervisor without starting any helper process yet.
func NewSupervisor(opts SupervisorOptions) (*Supervisor, error) {
	bin := opts.Binary
	if bin == "" {
		var err error
		bin, err = os.Executable()
		if err != nil {
			return nil, fmt.Errorf("locate server binary: %w", err)
		}
	}
	limits := opts.Limits.Normalize()
	logf := opts.Logf
	if logf == nil {
		logf = func(string, ...any) {}
	}
	if opts.DataDir != "" {
		CleanupStale(opts.DataDir)
	}
	sockDir, err := createHelperSocketDir(opts.DataDir)
	if err != nil {
		return nil, fmt.Errorf("create plugin helper socket dir: %w", err)
	}

	lifeCtx, lifeCancel := context.WithCancel(context.Background())
	s := &Supervisor{
		binary:           bin,
		dataDir:          opts.DataDir,
		configEnabled:    opts.ConfigEnabled,
		lazyStart:        opts.LazyStart,
		engineMode:       opts.EngineMode,
		limits:           limits,
		logf:             logf,
		now:              time.Now,
		lifeCtx:          lifeCtx,
		lifeCancel:       lifeCancel,
		socketDir:        sockDir,
		workers:          make(map[string]*pluginWorker),
		stopCh:           make(chan struct{}),
		watchdogDone:     make(chan struct{}),
		wakeWatchCh:      make(chan struct{}, 1),
		activeInvokes:    make(map[string]*activeInvoke),
		hostRateLimiter:  newHostCallRateLimiter(MaxHostCallsPerPluginPerSecond),
		pluginPanics:     newPluginPanicTracker(MaxHostCallPanicsPerPlugin, time.Minute),
		maxInFlightCalls: MaxInFlightHostCalls,
		maxFramesPerSec:  MaxHostCallFramesPerSecond,
		hostWriteTimeout: HostCallWriteTimeout,
	}
	if opts.DataDir != "" {
		st, err := ReadState(opts.DataDir)
		if err != nil {
			s.disabled = true
			s.reason = ReasonFailedStarts
		} else {
			s.disabled = st.Disabled
			s.reason = st.Reason
			s.disabledAt = st.DisabledAt
			s.failedStarts = st.FailedStarts
			for k, ps := range st.Plugins {
				w := s.getOrCreateWorkerLocked(k)
				w.disabled = ps.Disabled
				w.reason = ps.Reason
				w.disabledAt = ps.DisabledAt
				w.failedStarts = ps.FailedStarts
				w.bridgeFaults = ps.BridgeFaults
			}
		}
	}
	if !opts.ConfigEnabled {
		s.disabled = true
		if s.reason == "" {
			s.reason = ReasonConfig
		}
	}
	go s.watchLoop()
	return s, nil
}

func normalizePluginKey(key string) string {
	k := strings.TrimSpace(key)
	if k == "" {
		return defaultPluginKey
	}
	return k
}

func workerDirName(pluginKey string) string {
	sum := sha256.Sum256([]byte(pluginKey))
	return "p-" + hex.EncodeToString(sum[:4])
}

func (s *Supervisor) getOrCreateWorkerLocked(pluginKey string) *pluginWorker {
	k := normalizePluginKey(pluginKey)
	if w, ok := s.workers[k]; ok {
		return w
	}
	w := &pluginWorker{
		pluginKey: k,
		execSem:   make(chan struct{}, s.limits.Concurrency),
		backoff:   s.limits.BackoffMin,
		lastUsed:  s.now(),
	}
	s.workers[k] = w
	return w
}

func (s *Supervisor) getOrCreateWorker(pluginKey string) *pluginWorker {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.getOrCreateWorkerLocked(pluginKey)
}

func (s *Supervisor) wakeWatch() {
	select {
	case s.wakeWatchCh <- struct{}{}:
	default:
	}
}

func (s *Supervisor) triggerRestart() {
	s.mu.Lock()
	w := s.getOrCreateWorkerLocked(defaultPluginKey)
	s.scheduleWorkerRestartLocked(w)
	s.mu.Unlock()
	s.wakeWatch()
}

func probeUnixSocketDir(dir string) bool {
	p := filepath.Join(dir, fmt.Sprintf(".probe-%d.sock", os.Getpid()))
	_ = os.Remove(p)
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: p, Net: "unix"})
	if err != nil {
		return false
	}
	_ = ln.Close()
	_ = os.Remove(p)
	return true
}

func createHelperSocketDir(dataDir string) (string, error) {
	if rt := firstRuntimeDir(); rt != "" {
		// Reserve ~40 chars for "/ph-<pid>-xxx/p-12345678/h-123.sock".
		if len(rt)+42 <= maxUnixSocketPathLen {
			if err := os.MkdirAll(rt, 0o700); err == nil {
				dir, err := os.MkdirTemp(rt, fmt.Sprintf("ph-%d-", os.Getpid()))
				if err == nil {
					_ = os.Chmod(dir, 0o700)
					if probeUnixSocketDir(dir) {
						return dir, nil
					}
					_ = os.RemoveAll(dir)
				}
			}
		}
	}
	if dataDir != "" {
		runDir := HelperRunDir(dataDir)
		// Reserve ~42 chars for "/srv-<pid>-xxx/p-12345678/h-123.sock".
		if len(runDir)+42 <= maxUnixSocketPathLen {
			if err := os.MkdirAll(runDir, 0o700); err == nil {
				_ = os.Chmod(runDir, 0o700)
				dir, err := os.MkdirTemp(runDir, fmt.Sprintf("srv-%d-", os.Getpid()))
				if err == nil {
					_ = os.Chmod(dir, 0o700)
					if probeUnixSocketDir(dir) {
						return dir, nil
					}
					_ = os.RemoveAll(dir)
				}
			}
		}
	}
	dir, err := os.MkdirTemp("", "np-ph-*")
	if err != nil {
		return "", err
	}
	_ = os.Chmod(dir, 0o700)
	return dir, nil
}

// Start starts the default helper eagerly when LazyStart is false. When
// LazyStart is true or plugins are disabled, Start returns nil without launching
// any helper; helpers start lazily on each plugin's first use.
func (s *Supervisor) Start(ctx context.Context) error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return ErrHelperUnavailable
	}
	if !s.configEnabled || s.disabled || s.lazyStart {
		s.mu.Unlock()
		return nil
	}
	w := s.getOrCreateWorkerLocked(defaultPluginKey)
	if w.proc != nil {
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()

	_, err := s.ensureWorkerStarted(ctx, w)
	if err != nil {
		s.mu.Lock()
		retry := !s.closed && s.configEnabled && !s.disabled && s.sandboxError == "" && w.proc == nil && !w.disabled
		if retry {
			s.scheduleWorkerRestartLocked(w)
		}
		s.mu.Unlock()
		if retry {
			s.wakeWatch()
		}
	}
	return err
}

// TouchPlugin marks pluginKey as recently used so its helper is not reaped or
// evicted ahead of older idle plugins (for example while a scheduled timer is
// due or a plugin page is active).
func (s *Supervisor) TouchPlugin(pluginKey string) {
	s.mu.Lock()
	w := s.getOrCreateWorkerLocked(pluginKey)
	w.lastUsed = s.now()
	s.mu.Unlock()
}

// HoldPlugin keeps pluginKey's helper exempt from idle shutdown and LRU
// eviction while the returned release function has not been called (for example
// while a user has the plugin's UI page open or a timer is due).
func (s *Supervisor) HoldPlugin(pluginKey string) (release func()) {
	s.mu.Lock()
	w := s.getOrCreateWorkerLocked(pluginKey)
	w.holds++
	w.lastUsed = s.now()
	s.mu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			s.mu.Lock()
			if w.holds > 0 {
				w.holds--
			}
			w.lastUsed = s.now()
			s.mu.Unlock()
		})
	}
}

// EnablePlugin clears a single plugin's failed-start latch so it can start
// again without affecting other plugins.
func (s *Supervisor) EnablePlugin(pluginKey string) error {
	k := normalizePluginKey(pluginKey)
	if s.dataDir != "" {
		if err := EnablePluginState(s.dataDir, k); err != nil {
			return err
		}
	}
	s.mu.Lock()
	w := s.getOrCreateWorkerLocked(k)
	w.disabled = false
	w.reason = ""
	w.disabledAt = nil
	w.failedStarts = 0
	w.bridgeFaults = 0
	w.backoff = s.limits.BackoffMin
	w.wantRestart = false
	w.restartDue = time.Time{}
	s.mu.Unlock()
	return nil
}

// recordBridgeFault records a host-call bridge violation against pluginKey and
// latches only that plugin off with ReasonBridgeFault after MaxBridgeFaults.
func (s *Supervisor) recordBridgeFault(pluginKey, detail string) {
	k := normalizePluginKey(pluginKey)
	now := s.now()
	var (
		latched bool
		faults  int
	)
	if s.dataDir != "" {
		ps, l, err := RecordPluginBridgeFault(s.dataDir, k, now)
		if err != nil {
			s.logf("[plugins] WARN: record bridge fault for %s: %v", k, err)
		}
		s.mu.Lock()
		w := s.getOrCreateWorkerLocked(k)
		if err == nil {
			w.bridgeFaults = ps.BridgeFaults
			faults = ps.BridgeFaults
			if ps.Disabled {
				w.disabled = true
				w.reason = ps.Reason
				w.disabledAt = ps.DisabledAt
				w.wantRestart = false
				latched = l
			}
		} else {
			w.bridgeFaults++
			faults = w.bridgeFaults
			if w.bridgeFaults >= MaxBridgeFaults && !w.disabled {
				ts := now.UTC()
				w.disabled = true
				w.reason = ReasonBridgeFault
				w.disabledAt = &ts
				w.wantRestart = false
				latched = true
			}
		}
		s.mu.Unlock()
	} else {
		s.mu.Lock()
		w := s.getOrCreateWorkerLocked(k)
		w.bridgeFaults++
		faults = w.bridgeFaults
		if w.bridgeFaults >= MaxBridgeFaults && !w.disabled {
			ts := now.UTC()
			w.disabled = true
			w.reason = ReasonBridgeFault
			w.disabledAt = &ts
			w.wantRestart = false
			latched = true
		}
		s.mu.Unlock()
	}
	if latched {
		s.logf("[plugins] WARN: plugin %s switched off automatically after %d bridge faults (last: %s)", k, faults, detail)
	}
}

// ensureWorkerStarted returns a running helperProc for w, lazily starting it
// and evicting the longest-idle unheld helper if the global helper budget is
// full. Returns ErrHelperCapacity when all running helpers are busy or held.
func (s *Supervisor) ensureWorkerStarted(ctx context.Context, w *pluginWorker) (*helperProc, error) {
	for {
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			return nil, ErrHelperUnavailable
		}
		if !s.configEnabled || s.disabled {
			s.mu.Unlock()
			return nil, ErrDisabled
		}
		if w.disabled {
			s.mu.Unlock()
			return nil, ErrPluginDisabled
		}
		if w.proc != nil {
			w.lastUsed = s.now()
			proc := w.proc
			s.mu.Unlock()
			return proc, nil
		}
		s.mu.Unlock()

		// Reserve capacity under poolMu (evicting longest-idle unheld helpers
		// if needed) before releasing poolMu to spawn the child process.
		s.poolMu.Lock()
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			s.poolMu.Unlock()
			return nil, ErrHelperUnavailable
		}
		if !s.configEnabled || s.disabled {
			s.mu.Unlock()
			s.poolMu.Unlock()
			return nil, ErrDisabled
		}
		if w.disabled {
			s.mu.Unlock()
			s.poolMu.Unlock()
			return nil, ErrPluginDisabled
		}
		if w.proc != nil {
			w.lastUsed = s.now()
			proc := w.proc
			s.mu.Unlock()
			s.poolMu.Unlock()
			return proc, nil
		}
		if w.spawning {
			waitCh := w.spawnDone
			s.mu.Unlock()
			s.poolMu.Unlock()
			select {
			case <-waitCh:
				continue
			case <-ctx.Done():
				return nil, &Error{Code: CodeTimeout, Message: "waiting for plugin helper start timed out", Cause: ErrTimeout}
			}
		}

		// Enforce global helper count and combined memory ceiling.
		for !s.hasCapacityLocked(w) {
			victim := s.pickLRUVictimLocked(w.pluginKey)
			if victim == nil {
				s.mu.Unlock()
				s.poolMu.Unlock()
				return nil, &Error{
					Code:    CodeHelperCapacity,
					Message: ErrHelperCapacity.Error(),
					Cause:   ErrHelperCapacity,
				}
			}
			victim.stopping = true
			victim.wantRestart = false
			s.mu.Unlock()
			s.stopWorkerUnderPoolMu(victim, "evicted_lru")
			s.mu.Lock()
			if s.closed {
				s.mu.Unlock()
				s.poolMu.Unlock()
				return nil, ErrHelperUnavailable
			}
			if !s.configEnabled || s.disabled {
				s.mu.Unlock()
				s.poolMu.Unlock()
				return nil, ErrDisabled
			}
		}

		doneCh := make(chan struct{})
		w.spawning = true
		w.spawnDone = doneCh
		w.stopping = false
		w.wantRestart = false
		w.restartDue = time.Time{}
		s.mu.Unlock()
		s.poolMu.Unlock()

		proc, err := s.spawnAndVerifyWorker(ctx, w)

		s.mu.Lock()
		w.spawning = false
		w.spawnDone = nil
		close(doneCh)
		s.mu.Unlock()

		return proc, err
	}
}

func (s *Supervisor) hasCapacityLocked(target *pluginWorker) bool {
	runningOrSpawning := 0
	for _, w := range s.workers {
		if w == target {
			continue
		}
		if w.proc != nil || w.spawning {
			runningOrSpawning++
		}
	}
	if runningOrSpawning >= s.limits.MaxHelpers {
		return false
	}
	usedBudget := uint64(runningOrSpawning) * s.limits.HelperMemoryBytes
	return usedBudget+s.limits.HelperMemoryBytes <= s.limits.TotalMemoryBytes
}

func (s *Supervisor) pickLRUVictimLocked(excludeKey string) *pluginWorker {
	var best *pluginWorker
	for _, w := range s.workers {
		if w.pluginKey == excludeKey {
			continue
		}
		if w.proc == nil || w.spawning || w.stopping || w.activeCalls > 0 || w.holds > 0 {
			continue
		}
		if best == nil || w.lastUsed.Before(best.lastUsed) {
			best = w
		}
	}
	return best
}

func (s *Supervisor) spawnAndVerifyWorker(ctx context.Context, w *pluginWorker) (*helperProc, error) {
	w.startMu.Lock()
	defer w.startMu.Unlock()

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, ErrHelperUnavailable
	}
	if !s.configEnabled || s.disabled {
		s.mu.Unlock()
		return nil, ErrDisabled
	}
	if w.disabled {
		s.mu.Unlock()
		return nil, ErrPluginDisabled
	}
	if w.proc != nil {
		w.lastUsed = s.now()
		proc := w.proc
		s.mu.Unlock()
		return proc, nil
	}
	w.gen++
	gen := w.gen
	workerDir := filepath.Join(s.socketDir, workerDirName(w.pluginKey))
	sockPath := filepath.Join(workerDir, fmt.Sprintf("h-%d.sock", gen))
	spawnCtx, spawnCancel := context.WithCancel(s.lifeCtx)
	w.spawnCancel = spawnCancel
	s.mu.Unlock()

	defer func() {
		spawnCancel()
		s.mu.Lock()
		w.spawnCancel = nil
		s.mu.Unlock()
	}()

	if ctx != nil && ctx.Done() != nil {
		stopLink := context.AfterFunc(ctx, spawnCancel)
		defer stopLink()
	}

	// Count startup attempts per plugin toward its 3-failed-starts latch.
	counted := false
	if s.dataDir != "" {
		allow, ps, globalDis, latched, err := BeginPluginStart(s.dataDir, w.pluginKey, s.configEnabled, s.now())
		if err != nil {
			s.logf("[plugins] WARN: plugin state could not be read or updated: %v", err)
		}
		if globalDis {
			s.mu.Lock()
			s.disabled = true
			if ps.Reason != "" {
				s.reason = ps.Reason
			}
			s.disabledAt = ps.DisabledAt
			s.failedStarts = ps.FailedStarts
			s.mu.Unlock()
			if latched {
				s.logf("[plugins] WARN: plugins switched off automatically after %d failed helper starts; run `neopbx-server plugins enable` to re-enable", MaxFailedStarts)
			}
			return nil, ErrDisabled
		}
		if latched || !allow {
			s.mu.Lock()
			w.disabled = true
			w.reason = ps.Reason
			if w.reason == "" {
				w.reason = ReasonFailedStarts
			}
			w.disabledAt = ps.DisabledAt
			w.failedStarts = ps.FailedStarts
			s.mu.Unlock()
			if latched {
				s.logf("[plugins] WARN: plugin %s switched off automatically after %d failed helper starts", w.pluginKey, MaxFailedStarts)
			}
			return nil, ErrPluginDisabled
		}
		counted = true
		s.mu.Lock()
		w.failedStarts = ps.FailedStarts
		if w.pluginKey == defaultPluginKey {
			s.failedStarts = ps.FailedStarts
		}
		s.mu.Unlock()
	} else if w.pluginKey != defaultPluginKey {
		// Track per-plugin failed starts in memory when no DataDir is configured.
		// The default worker without a DataDir stays unlatched for backoff tests.
		s.mu.Lock()
		if w.failedStarts >= MaxFailedStarts {
			ts := s.now().UTC()
			w.disabled = true
			w.reason = ReasonFailedStarts
			w.disabledAt = &ts
			s.mu.Unlock()
			s.logf("[plugins] WARN: plugin %s switched off automatically after %d failed helper starts", w.pluginKey, MaxFailedStarts)
			return nil, ErrPluginDisabled
		}
		w.failedStarts++
		counted = true
		s.mu.Unlock()
	}

	cancelCount := func() {
		if !counted {
			return
		}
		counted = false
		if s.dataDir != "" {
			_ = CancelPluginStart(s.dataDir, w.pluginKey)
			if st, err := ReadState(s.dataDir); err == nil {
				s.mu.Lock()
				if w.pluginKey == defaultPluginKey {
					s.failedStarts = st.FailedStarts
					w.failedStarts = st.FailedStarts
				} else {
					w.failedStarts = st.Plugins[w.pluginKey].FailedStarts
				}
				s.mu.Unlock()
			}
		} else {
			s.mu.Lock()
			if w.failedStarts > 0 {
				w.failedStarts--
			}
			s.mu.Unlock()
		}
	}

	if err := os.MkdirAll(workerDir, 0o700); err != nil {
		cancelCount()
		return nil, fmt.Errorf("create plugin helper dir for %s: %w", w.pluginKey, err)
	}
	_ = os.Chmod(workerDir, 0o700)

	pipeR, pipeW, err := os.Pipe()
	if err != nil {
		cancelCount()
		return nil, fmt.Errorf("create helper death pipe: %w", err)
	}

	cbParent, cbChild, err := makeCallbackSocketPair()
	if err != nil {
		_ = pipeR.Close()
		_ = pipeW.Close()
		cancelCount()
		return nil, fmt.Errorf("create helper callback socketpair: %w", err)
	}

	engineArg := s.engineMode
	if engineArg == "" {
		engineArg = "auto"
	}
	args := []string{
		HelperArg,
		"--socket", sockPath,
		"--peer-uid", strconv.Itoa(os.Getuid()),
		"--peer-pid", strconv.Itoa(os.Getpid()),
		"--concurrency", strconv.Itoa(s.limits.Concurrency),
		"--max-module-bytes", strconv.Itoa(s.limits.MaxModuleBytes),
		"--max-payload-bytes", strconv.Itoa(s.limits.MaxPayloadBytes),
		"--max-memory-pages", strconv.FormatUint(uint64(s.limits.MaxMemoryPages), 10),
		"--helper-memory-bytes", strconv.FormatUint(s.limits.HelperMemoryBytes, 10),
		"--wasm-pool-bytes", strconv.FormatUint(s.limits.WasmPoolBytes, 10),
		"--compile-timeout-ms", strconv.FormatInt(s.limits.CompileTimeout.Milliseconds(), 10),
		"--compile-slots", strconv.Itoa(s.limits.CompileSlots),
		"--max-compiled", strconv.Itoa(s.limits.MaxCompiled),
		"--default-timeout-ms", strconv.FormatInt(s.limits.DefaultCallTimeout.Milliseconds(), 10),
		"--max-timeout-ms", strconv.FormatInt(s.limits.MaxCallTimeout.Milliseconds(), 10),
		"--nice", strconv.Itoa(s.limits.Nice),
		"--engine", engineArg,
		"--watch-parent-pipe",
	}
	if cbChild != nil {
		args = append(args, "--host-call-fd")
	}
	if s.testEnableMDWE {
		args = append(args, "--test-enable-mdwe")
	}
	if s.testFailSandbox {
		args = append(args, "--test-fail-sandbox")
	}

	bin := s.binary
	if s.testBinaryForKey != nil {
		if override := s.testBinaryForKey(w.pluginKey); override != "" {
			bin = override
		}
	}
	cmd := exec.Command(bin, args...)
	_, goHeapLimit := wasmPoolForHelperCeiling(s.limits.HelperMemoryBytes)
	cmd.Env = []string{
		fmt.Sprintf("GOMEMLIMIT=%d", goHeapLimit),
		"GOGC=25",
		fmt.Sprintf("GOMAXPROCS=%d", s.limits.Concurrency),
		"TZ=UTC",
		"LANG=C",
	}
	if cbChild != nil {
		cmd.ExtraFiles = []*os.File{pipeR, cbChild}
	} else {
		cmd.ExtraFiles = []*os.File{pipeR}
	}
	cmd.SysProcAttr = helperSysProcAttr()
	var stderrBuf limitedBuffer
	stderrBuf.limit = 8192
	cmd.Stderr = &stderrBuf

	if err := cmd.Start(); err != nil {
		_ = pipeR.Close()
		_ = pipeW.Close()
		if cbChild != nil {
			_ = cbChild.Close()
		}
		if cbParent != nil {
			_ = cbParent.Close()
		}
		s.logf("[plugins] ERROR: failed to start helper for %s: %v", w.pluginKey, err)
		return nil, fmt.Errorf("start plugin helper (%s): %w", w.pluginKey, err)
	}
	_ = pipeR.Close()
	if cbChild != nil {
		_ = cbChild.Close()
	}

	pid := cmd.Process.Pid
	tr := &http.Transport{
		DialContext:         dialPeerUnix(sockPath, os.Getuid(), pid),
		MaxIdleConns:        s.limits.Concurrency * 2,
		MaxIdleConnsPerHost: s.limits.Concurrency * 2,
		IdleConnTimeout:     30 * time.Second,
	}
	proc := &helperProc{
		pluginKey:  w.pluginKey,
		pid:        pid,
		socketDir:  workerDir,
		socketPath: sockPath,
		cmd:        cmd,
		pipeW:      pipeW,
		cbParent:   cbParent,
		transport:  tr,
		client:     &http.Client{Transport: tr},
		stderr:     &stderrBuf,
		startedAt:  s.now(),
		exited:     make(chan struct{}),
	}
	if cbParent != nil {
		go s.serveHostCalls(proc, cbParent)
	}

	go func() {
		waitErr := cmd.Wait()
		proc.waitErr = waitErr
		close(proc.exited)
		_ = pipeW.Close()
		if cbParent != nil {
			_ = cbParent.Close()
		}
		tr.CloseIdleConnections()
		_ = os.Remove(sockPath)
		s.onHelperExit(w, proc, waitErr, stderrBuf.String())
	}()

	startCtx, cancel := context.WithTimeout(spawnCtx, s.limits.StartTimeout)
	defer cancel()
	health, err := waitForHelperHealth(startCtx, proc)
	if err != nil {
		killProcessGroup(pid, syscall.SIGKILL)
		<-proc.exited
		detail := strings.TrimSpace(stderrBuf.String())

		// If the server is shutting down, plugins were disabled mid-start, or a
		// short caller context (e.g. a caller lookup) timed out before startup
		// finished, do not count this as a plugin crash.
		s.mu.Lock()
		canceledCleanly := s.closed || s.disabled || (ctx != nil && ctx.Err() != nil)
		s.mu.Unlock()
		if canceledCleanly {
			cancelCount()
			if ctx != nil && ctx.Err() != nil {
				return nil, &Error{Code: CodeTimeout, Message: "plugin helper start exceeded caller deadline", Cause: ErrTimeout}
			}
			return nil, ErrHelperUnavailable
		}

		// Detect host syscall filter denial (SIGSYS, e.g. older systemd unit
		// missing @sandbox) or explicit helper sandbox installation errors.
		var sandboxMsg string
		if idx := strings.Index(detail, sandboxFailurePrefix); idx >= 0 {
			sandboxMsg = strings.TrimSpace(detail[idx+len(sandboxFailurePrefix):])
			if nl := strings.IndexByte(sandboxMsg, '\n'); nl >= 0 {
				sandboxMsg = strings.TrimSpace(sandboxMsg[:nl])
			}
		} else if isSIGSYS(proc.waitErr) || strings.Contains(strings.ToLower(detail), "bad system call") {
			sandboxMsg = "host syscall filter blocked sandbox setup (SIGSYS); add @sandbox to SystemCallFilter in the service unit"
		}
		if sandboxMsg != "" {
			cancelCount()
			s.mu.Lock()
			s.sandboxError = sandboxMsg
			s.disabled = true
			s.reason = ReasonSandbox
			s.mu.Unlock()
			s.logf("[plugins] ERROR: helper OS sandbox could not be installed (%s); plugins disabled (sandbox)", sandboxMsg)
			return nil, fmt.Errorf("plugin helper sandbox failed: %s", sandboxMsg)
		}
		if detail != "" {
			s.logf("[plugins] ERROR: helper start failed for %s: %v (stderr: %s)", w.pluginKey, err, detail)
			return nil, fmt.Errorf("plugin helper (%s) did not become ready: %w (stderr: %s)", w.pluginKey, err, detail)
		}
		if proc.waitErr != nil {
			s.logf("[plugins] ERROR: helper start failed for %s: %v (exit: %v)", w.pluginKey, err, proc.waitErr)
			return nil, fmt.Errorf("plugin helper (%s) did not become ready: %w (exit: %v)", w.pluginKey, err, proc.waitErr)
		}
		s.logf("[plugins] ERROR: helper start failed for %s: %v", w.pluginKey, err)
		return nil, fmt.Errorf("plugin helper (%s) did not become ready: %w", w.pluginKey, err)
	}
	if !health.Sandbox.Active {
		killProcessGroup(pid, syscall.SIGKILL)
		<-proc.exited
		cancelCount()
		msg := health.Sandbox.Error
		if msg == "" {
			msg = "helper reported inactive OS sandbox"
		}
		s.mu.Lock()
		s.sandboxError = msg
		s.disabled = true
		s.reason = ReasonSandbox
		s.mu.Unlock()
		return nil, fmt.Errorf("plugin helper sandbox inactive: %s", msg)
	}
	proc.engineMode = health.EngineMode
	proc.engineNote = health.EngineNote
	proc.sandbox = health.Sandbox

	s.mu.Lock()
	if s.closed || !s.configEnabled || s.disabled || w.disabled {
		s.mu.Unlock()
		killProcessGroup(pid, syscall.SIGKILL)
		<-proc.exited
		cancelCount()
		return nil, ErrHelperUnavailable
	}
	w.proc = proc
	w.everStarted = true
	w.lastUsed = s.now()
	s.everStarted = true
	s.sandboxError = ""
	if w.pluginKey == defaultPluginKey {
		s.proc = proc
	}
	s.mu.Unlock()

	if counted {
		if s.dataDir != "" {
			if merr := MarkPluginReady(s.dataDir, w.pluginKey); merr == nil {
				s.mu.Lock()
				w.failedStarts = 0
				if w.pluginKey == defaultPluginKey {
					s.failedStarts = 0
				}
				s.mu.Unlock()
			}
		} else {
			s.mu.Lock()
			w.failedStarts = 0
			s.mu.Unlock()
		}
	}
	s.wakeWatch()

	s.logf("[plugins] helper started for %s (pid %d, engine %s, sandbox seccomp=%s landlock=%s, concurrency %d, nice %d, pool %d MiB, ceiling %d MiB)",
		w.pluginKey, pid, proc.engineMode, proc.sandbox.Seccomp, proc.sandbox.Landlock, s.limits.Concurrency, s.limits.Nice, s.limits.WasmPoolBytes>>20, s.limits.HelperMemoryBytes>>20)
	if proc.engineNote != "" {
		s.logf("[plugins] %s", proc.engineNote)
	}
	return proc, nil
}

func (s *Supervisor) scheduleWorkerRestartLocked(w *pluginWorker) {
	wait := w.backoff
	if wait <= 0 {
		wait = s.limits.BackoffMin
	}
	w.backoff = wait * 2
	if w.backoff > s.limits.BackoffMax {
		w.backoff = s.limits.BackoffMax
	}
	w.wantRestart = true
	w.restartDue = s.now().Add(wait)
}

func (s *Supervisor) onHelperExit(w *pluginWorker, proc *helperProc, waitErr error, stderr string) {
	s.mu.Lock()
	isCurrent := w.proc == proc
	if isCurrent {
		w.proc = nil
		if w.pluginKey == defaultPluginKey {
			s.proc = nil
		}
	}
	deliberate := w.stopping || s.closed || !s.configEnabled || s.disabled || w.disabled || s.sandboxError != ""
	// Restart automatically when the helper was eager (default worker with
	// LazyStart=false) or has active keep-alive holds (open page / due timer).
	// Lazy idle workers that crash stay stopped until next use, avoiding
	// runaway restarts of idle plugins while still counting restarts cleanly.
	shouldRestart := isCurrent && !deliberate && ((w.pluginKey == defaultPluginKey && !s.lazyStart) || w.holds > 0)
	if isCurrent && !deliberate {
		w.restarts++
		s.restarts++
		if s.now().Sub(proc.startedAt) >= 30*time.Second {
			w.backoff = s.limits.BackoffMin
		}
		if shouldRestart {
			s.scheduleWorkerRestartLocked(w)
		}
	}
	s.mu.Unlock()

	// Remove the per-plugin socket directory when no helper is active for it.
	s.mu.Lock()
	noReplacement := w.proc == nil && !w.spawning
	s.mu.Unlock()
	if noReplacement && proc.socketDir != "" {
		_ = os.RemoveAll(proc.socketDir)
	}

	if isCurrent && !deliberate {
		if stderr != "" {
			s.logf("[plugins] WARN: helper for %s (pid %d) exited unexpectedly (%v; stderr: %s)", w.pluginKey, proc.pid, waitErr, stderr)
		} else {
			s.logf("[plugins] WARN: helper for %s (pid %d) exited unexpectedly (%v)", w.pluginKey, proc.pid, waitErr)
		}
		if shouldRestart {
			s.wakeWatch()
		}
	}
}

func (s *Supervisor) stopWorkerUnderPoolMu(w *pluginWorker, reason string) bool {
	w.startMu.Lock()
	defer w.startMu.Unlock()

	s.mu.Lock()
	proc := w.proc
	w.proc = nil
	w.stopping = true
	w.wantRestart = false
	w.restartDue = time.Time{}
	if w.pluginKey == defaultPluginKey {
		s.proc = nil
	}
	s.mu.Unlock()

	if proc == nil {
		return false
	}

	shutCtx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	req, _ := http.NewRequestWithContext(shutCtx, http.MethodPost, "http://plugin-helper/shutdown", nil)
	if req != nil {
		if resp, err := proc.client.Do(req); err == nil {
			_ = resp.Body.Close()
		}
	}
	cancel()
	select {
	case <-proc.exited:
	case <-time.After(500 * time.Millisecond):
		killProcessGroup(proc.pid, syscall.SIGKILL)
		<-proc.exited
	}
	if proc.socketDir != "" {
		_ = os.RemoveAll(proc.socketDir)
	}
	s.logf("[plugins] stopped helper for %s (pid %d, reason: %s)", w.pluginKey, proc.pid, reason)

	s.mu.Lock()
	w.stopping = false
	s.mu.Unlock()
	return true
}

func (s *Supervisor) watchLoop() {
	defer close(s.watchdogDone)
	var (
		ticker *time.Ticker
		tickC  <-chan time.Time
	)
	stopTicker := func() {
		if ticker != nil {
			ticker.Stop()
			ticker = nil
			tickC = nil
		}
	}
	startTicker := func() {
		if ticker == nil {
			ticker = time.NewTicker(s.limits.HealthInterval)
			tickC = ticker.C
		}
	}
	defer stopTicker()

	for {
		// Arm the ticker only while at least one helper is running or awaiting
		// a scheduled restart; an idle server with no running helpers wakes zero
		// times per second.
		s.mu.Lock()
		active := false
		if !s.closed && !s.disabled && s.configEnabled {
			for _, w := range s.workers {
				if w.proc != nil || w.wantRestart {
					active = true
					break
				}
			}
		}
		var nextRestart <-chan time.Time
		var restartTimer *time.Timer
		if !s.closed && !s.disabled && s.configEnabled {
			var earliest time.Time
			for _, w := range s.workers {
				if w.wantRestart && w.proc == nil && !w.disabled && !w.spawning {
					if earliest.IsZero() || w.restartDue.Before(earliest) {
						earliest = w.restartDue
					}
				}
			}
			if !earliest.IsZero() {
				d := time.Until(earliest)
				if d < 0 {
					d = 0
				}
				restartTimer = time.NewTimer(d)
				nextRestart = restartTimer.C
			}
		}
		s.mu.Unlock()

		if active {
			startTicker()
		} else {
			stopTicker()
		}

		select {
		case <-s.stopCh:
			if restartTimer != nil {
				restartTimer.Stop()
			}
			return
		case <-s.wakeWatchCh:
			if restartTimer != nil {
				restartTimer.Stop()
			}
		case <-nextRestart:
			s.runDueRestarts()
		case <-tickC:
			if restartTimer != nil {
				restartTimer.Stop()
			}
			s.checkAllHelpers()
			s.runDueRestarts()
		}
	}
}

func (s *Supervisor) runDueRestarts() {
	now := s.now()
	var due []*pluginWorker
	s.mu.Lock()
	if s.closed || !s.configEnabled || s.disabled || s.sandboxError != "" {
		s.mu.Unlock()
		return
	}
	for _, w := range s.workers {
		if w.wantRestart && w.proc == nil && !w.spawning && !w.disabled && !now.Before(w.restartDue) {
			due = append(due, w)
		}
	}
	s.mu.Unlock()

	for _, w := range due {
		// Pass s.lifeCtx directly; spawnAndVerifyWorker applies StartTimeout
		// itself so a start timeout is logged and counted rather than treated
		// as an external caller cancellation.
		_, err := s.ensureWorkerStarted(s.lifeCtx, w)
		if err == nil {
			continue
		}
		if errors.Is(err, ErrDisabled) || errors.Is(err, ErrPluginDisabled) || s.lifeCtx.Err() != nil {
			continue
		}
		s.logf("[plugins] WARN: helper restart failed for %s: %v", w.pluginKey, err)
		s.mu.Lock()
		if !s.closed && s.configEnabled && !s.disabled && s.sandboxError == "" && !w.disabled && w.proc == nil {
			s.scheduleWorkerRestartLocked(w)
		}
		s.mu.Unlock()
	}
}

func (s *Supervisor) checkAllHelpers() {
	now := s.now()
	type snapshot struct {
		w        *pluginWorker
		proc     *helperProc
		idleReap bool
	}
	var list []snapshot
	s.mu.Lock()
	if s.closed || s.disabled || !s.configEnabled {
		s.mu.Unlock()
		return
	}
	for _, w := range s.workers {
		if w.proc == nil || w.stopping {
			continue
		}
		idleReap := s.limits.IdleTimeout > 0 && w.activeCalls == 0 && w.holds == 0 && now.Sub(w.lastUsed) >= s.limits.IdleTimeout
		list = append(list, snapshot{w: w, proc: w.proc, idleReap: idleReap})
	}
	s.mu.Unlock()

	for _, item := range list {
		if item.idleReap {
			s.poolMu.Lock()
			s.mu.Lock()
			stillIdle := item.w.proc == item.proc && item.w.activeCalls == 0 && item.w.holds == 0 && s.now().Sub(item.w.lastUsed) >= s.limits.IdleTimeout
			if stillIdle {
				item.w.stopping = true
			}
			s.mu.Unlock()
			if stillIdle {
				s.stopWorkerUnderPoolMu(item.w, "idle")
			}
			s.poolMu.Unlock()
			continue
		}

		if stats, ok := ReadProcessStats(item.proc.pid); ok && stats.RSSBytes > s.limits.HelperMemoryBytes {
			s.logf("[plugins] WARN: helper for %s (pid %d) RSS %d MiB exceeded ceiling %d MiB; killing",
				item.w.pluginKey, item.proc.pid, stats.RSSBytes>>20, s.limits.HelperMemoryBytes>>20)
			killProcessGroup(item.proc.pid, syscall.SIGKILL)
			continue
		}

		ctx, cancel := context.WithTimeout(s.lifeCtx, s.limits.HealthTimeout)
		_, err := fetchHelperHealth(ctx, item.proc)
		cancel()
		if err != nil {
			s.mu.Lock()
			stillCurrent := item.w.proc == item.proc && !s.closed && !s.disabled && !item.w.stopping
			s.mu.Unlock()
			if stillCurrent {
				s.logf("[plugins] WARN: helper for %s (pid %d) failed health probe (%v); killing", item.w.pluginKey, item.proc.pid, err)
				killProcessGroup(item.proc.pid, syscall.SIGKILL)
			}
		}
	}
}

// Invoke runs a WebAssembly module in the isolated helper process belonging to
// req.PluginKey (starting it lazily if needed). When plugins are disabled, the
// plugin is disabled after repeated failed starts, or capacity is exhausted,
// Invoke returns a typed error immediately so callers can take their fallback.
func (s *Supervisor) Invoke(ctx context.Context, req InvokeRequest) (InvokeResult, error) {
	if len(req.Wasm) > s.limits.MaxModuleBytes {
		return InvokeResult{}, &Error{
			Code:    CodeModuleTooLarge,
			Message: fmt.Sprintf("module is %d bytes, max %d", len(req.Wasm), s.limits.MaxModuleBytes),
			Cause:   ErrModuleTooLarge,
		}
	}
	if len(req.Input) > s.limits.MaxPayloadBytes {
		return InvokeResult{}, &Error{
			Code:    CodePayloadTooLarge,
			Message: fmt.Sprintf("input is %d bytes, max %d", len(req.Input), s.limits.MaxPayloadBytes),
			Cause:   ErrPayloadTooLarge,
		}
	}

	pluginKey := normalizePluginKey(req.PluginKey)
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return InvokeResult{}, ErrHelperUnavailable
	}
	if !s.configEnabled || s.disabled {
		s.mu.Unlock()
		return InvokeResult{}, ErrDisabled
	}
	w := s.getOrCreateWorkerLocked(pluginKey)
	if w.disabled {
		reason := w.reason
		if reason == "" {
			reason = ReasonFailedStarts
		}
		s.mu.Unlock()
		return InvokeResult{}, &Error{
			Code:    CodePluginDisabled,
			Message: fmt.Sprintf("plugin %s is disabled (%s)", pluginKey, reason),
			Cause:   ErrPluginDisabled,
		}
	}
	proc := w.proc
	// For eager default helpers (LazyStart=false) that are mid-restart after a
	// crash, keep the fast-fail contract so callers take their fallback without
	// blocking on restart backoff. Named per-plugin workers start lazily on use.
	fastFail := proc == nil && pluginKey == defaultPluginKey && !s.lazyStart && w.everStarted
	if proc != nil {
		w.lastUsed = s.now()
	}
	s.mu.Unlock()

	if fastFail {
		return InvokeResult{}, ErrHelperUnavailable
	}
	if proc == nil {
		var err error
		proc, err = s.ensureWorkerStarted(ctx, w)
		if err != nil {
			if errors.Is(err, ErrDisabled) || errors.Is(err, ErrPluginDisabled) || errors.Is(err, ErrHelperCapacity) || errors.Is(err, ErrTimeout) {
				return InvokeResult{}, err
			}
			return InvokeResult{}, ErrHelperUnavailable
		}
	}

	select {
	case w.execSem <- struct{}{}:
		defer func() { <-w.execSem }()
	default:
		return InvokeResult{}, &Error{
			Code:    CodeConcurrencyLimit,
			Message: fmt.Sprintf("concurrency limit %d reached for %s", s.limits.Concurrency, pluginKey),
			Cause:   ErrConcurrencyLimit,
		}
	}

	s.mu.Lock()
	w.activeCalls++
	w.lastUsed = s.now()
	s.activeCalls++
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		w.activeCalls--
		w.lastUsed = s.now()
		s.activeCalls--
		s.mu.Unlock()
	}()

	timeout := req.Timeout
	if timeout <= 0 {
		timeout = s.limits.DefaultCallTimeout
	}
	if timeout > s.limits.MaxCallTimeout {
		timeout = s.limits.MaxCallTimeout
	}
	req.Timeout = timeout

	httpDeadline := timeout + s.limits.CompileTimeout + 500*time.Millisecond
	httpCtx, cancel := context.WithTimeout(ctx, httpDeadline)
	defer cancel()

	if len(req.Wasm) > 0 && req.ModuleID == "" {
		sum := sha256.Sum256(req.Wasm)
		req.ModuleID = hex.EncodeToString(sum[:])
	}
	useCacheProbe := len(req.Wasm) > 4096 && (req.MaxMemoryPages == 0 || req.MaxMemoryPages >= s.limits.MaxMemoryPages)
	if useCacheProbe {
		probe := req
		probe.Wasm = nil
		res, cacheMiss, err := s.doInvoke(httpCtx, proc, probe)
		if !cacheMiss {
			return res, err
		}
	}

	res, _, err := s.doInvoke(httpCtx, proc, req)
	return res, err
}

// InvokeWithHost executes a WebAssembly invocation inside the isolated helper
// process of req.PluginKey while binding an unforgeable per-invocation
// HostCallHandler strictly to that plugin's helper bridge.
func (s *Supervisor) InvokeWithHost(ctx context.Context, req InvokeRequest, handler HostCallHandler) (InvokeResult, error) {
	if handler == nil {
		req.InvokeID = ""
		return s.Invoke(ctx, req)
	}
	invokeID, err := newInvokeID()
	if err != nil {
		return InvokeResult{}, err
	}
	timeout := req.Timeout
	if timeout <= 0 {
		timeout = s.limits.DefaultCallTimeout
	}
	if timeout > s.limits.MaxCallTimeout {
		timeout = s.limits.MaxCallTimeout
	}
	callCtx, cancel := context.WithTimeout(ctx, timeout+s.limits.CompileTimeout+500*time.Millisecond)
	defer cancel()

	pluginKey := normalizePluginKey(req.PluginKey)

	s.invokesMu.Lock()
	s.activeInvokes[invokeID] = &activeInvoke{
		ctx:       callCtx,
		pluginKey: pluginKey,
		handler:   handler,
		maxCalls:  MaxHostCallsPerInvoke,
	}
	s.invokesMu.Unlock()
	defer func() {
		s.invokesMu.Lock()
		delete(s.activeInvokes, invokeID)
		s.invokesMu.Unlock()
	}()

	req.InvokeID = invokeID
	return s.Invoke(callCtx, req)
}

// InvokeLookup executes a caller-lookup plugin within a strict time budget
// (defaulting to DefaultLookupTimeout if ctx has no shorter deadline) so a cold
// helper starts in time when possible and falls back immediately without ever
// delaying a ringing call.
func (s *Supervisor) InvokeLookup(ctx context.Context, req InvokeRequest, handler HostCallHandler) (InvokeResult, error) {
	budget := req.Timeout
	if budget <= 0 || budget > DefaultLookupTimeout {
		budget = DefaultLookupTimeout
	}
	if deadline, ok := ctx.Deadline(); ok {
		if rem := time.Until(deadline); rem < budget {
			budget = rem
		}
	}
	if budget <= 0 {
		return InvokeResult{}, &Error{Code: CodeTimeout, Message: "caller lookup budget expired", Cause: ErrTimeout}
	}
	lctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	req.Timeout = budget
	return s.InvokeWithHost(lctx, req, handler)
}

func (s *Supervisor) doInvoke(ctx context.Context, proc *helperProc, req InvokeRequest) (InvokeResult, bool, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return InvokeResult{}, false, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://plugin-helper/invoke", bytes.NewReader(body))
	if err != nil {
		return InvokeResult{}, false, err
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := proc.client.Do(httpReq)
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return InvokeResult{}, false, &Error{Code: CodeTimeout, Message: "invocation timed out", Cause: ErrTimeout}
		}
		if errors.Is(ctx.Err(), context.Canceled) {
			return InvokeResult{}, false, &Error{Code: CodeTimeout, Message: "invocation canceled", Cause: ErrTimeout}
		}
		return InvokeResult{}, false, &Error{Code: CodeInternal, Message: err.Error(), Cause: ErrHelperUnavailable}
	}
	defer resp.Body.Close()

	maxResp := int64(s.limits.MaxPayloadBytes*4/3 + 64<<10)
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResp))
	if err != nil {
		return InvokeResult{}, false, &Error{Code: CodeInternal, Message: err.Error(), Cause: ErrHelperUnavailable}
	}
	var wire invokeHTTPResponse
	if err := json.Unmarshal(raw, &wire); err != nil {
		return InvokeResult{}, false, &Error{Code: CodeInternal, Message: "malformed helper response", Cause: ErrHelperUnavailable}
	}
	if resp.StatusCode == http.StatusNotFound && wire.Code == "cache_miss" {
		return InvokeResult{}, true, nil
	}
	if !wire.OK || wire.Result == nil {
		return InvokeResult{}, false, &Error{
			Code:    wire.Code,
			Message: wire.Error,
			Cause:   sentinelForCode(wire.Code),
		}
	}
	return *wire.Result, false, nil
}

// Disable immediately kills every running per-plugin helper process, stops all
// running plugins at once, cancels any pending starts or restarts, and persists
// the disabled state to state.json when DataDir is set.
func (s *Supervisor) Disable(reason string) (StatusSnapshot, error) {
	if reason == "" {
		reason = ReasonOperator
	}
	var persistErr error
	var st State
	if s.dataDir != "" {
		st, persistErr = SetDisabled(s.dataDir, true, reason, s.now())
	} else {
		now := s.now().UTC()
		st = State{Disabled: true, Reason: reason, DisabledAt: &now}
	}

	s.mu.Lock()
	s.disabled = true
	s.reason = st.Reason
	s.disabledAt = st.DisabledAt
	s.failedStarts = st.FailedStarts
	var workers []*pluginWorker
	for _, w := range s.workers {
		w.wantRestart = false
		w.restartDue = time.Time{}
		if w.spawnCancel != nil {
			w.spawnCancel()
		}
		workers = append(workers, w)
	}
	s.mu.Unlock()
	s.wakeWatch()

	s.poolMu.Lock()
	stoppedAny := false
	for _, w := range workers {
		w.startMu.Lock()
		s.mu.Lock()
		proc := w.proc
		w.proc = nil
		if w.pluginKey == defaultPluginKey {
			s.proc = nil
		}
		s.mu.Unlock()
		if proc != nil {
			stoppedAny = true
			killProcessGroup(proc.pid, syscall.SIGKILL)
			<-proc.exited
			if proc.socketDir != "" {
				_ = os.RemoveAll(proc.socketDir)
			}
			s.logf("[plugins] disabled (%s): stopped helper for %s (pid %d)", reason, w.pluginKey, proc.pid)
		}
		w.startMu.Unlock()
	}
	s.poolMu.Unlock()

	if !stoppedAny {
		s.logf("[plugins] disabled (%s): no plugin helper was running", reason)
	}

	snap := s.Status()
	snap.StoppedHelper = stoppedAny
	return snap, persistErr
}

// Enable clears the persistent disabled switch and failed-start counters across
// plugins and restarts the eager default helper when LazyStart is false.
func (s *Supervisor) Enable(ctx context.Context) (StatusSnapshot, error) {
	if s.dataDir != "" {
		if _, err := SetDisabled(s.dataDir, false, "", s.now()); err != nil {
			return s.Status(), err
		}
	}
	s.mu.Lock()
	if !s.configEnabled {
		s.disabled = true
		s.reason = ReasonConfig
		s.disabledAt = nil
		s.failedStarts = 0
		s.sandboxError = ""
		s.mu.Unlock()
		return s.Status(), nil
	}
	s.disabled = false
	s.reason = ""
	s.disabledAt = nil
	s.failedStarts = 0
	s.sandboxError = ""
	for _, w := range s.workers {
		w.disabled = false
		w.reason = ""
		w.disabledAt = nil
		w.failedStarts = 0
		w.bridgeFaults = 0
		w.backoff = s.limits.BackoffMin
		w.wantRestart = false
		w.restartDue = time.Time{}
	}
	shouldStart := !s.lazyStart
	s.mu.Unlock()

	s.wakeWatch()

	if shouldStart {
		if err := s.Start(ctx); err != nil {
			return s.Status(), err
		}
	}
	return s.Status(), nil
}

// HelperPID returns the PID of the default helper (or the first running plugin
// helper), or 0 if no helper is running.
func (s *Supervisor) HelperPID() int {
	return s.HelperPIDFor(defaultPluginKey)
}

// HelperPIDFor returns the live helper PID for pluginKey, or 0 if stopped.
func (s *Supervisor) HelperPIDFor(pluginKey string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := normalizePluginKey(pluginKey)
	if w, ok := s.workers[k]; ok && w.proc != nil {
		return w.proc.pid
	}
	if k == defaultPluginKey {
		for _, w := range s.workers {
			if w.proc != nil {
				return w.proc.pid
			}
		}
	}
	return 0
}

// Status returns a live snapshot of the supervisor and every per-plugin helper
// process with its memory and active state.
func (s *Supervisor) Status() StatusSnapshot {
	type workerSnap struct {
		key          string
		proc         *helperProc
		disabled     bool
		reason       string
		disabledAt   *time.Time
		failedStarts int
		bridgeFaults int
		restarts     int
		activeCalls  int
		holds        int
		lastUsed     time.Time
	}

	s.mu.Lock()
	snap := StatusSnapshot{
		ConfigEnabled:         s.configEnabled,
		Disabled:              s.disabled,
		Reason:                s.reason,
		DisabledAt:            s.disabledAt,
		FailedStarts:          s.failedStarts,
		MaxHelpers:            s.limits.MaxHelpers,
		TotalMemoryLimitBytes: s.limits.TotalMemoryBytes,
		SandboxError:          s.sandboxError,
		Restarts:              s.restarts,
		ActiveCalls:           s.activeCalls,
		Limits:                s.limits,
	}
	if s.sandboxError != "" {
		snap.Sandbox = SandboxInfo{Active: false, Error: s.sandboxError}
	}
	wsnaps := make([]workerSnap, 0, len(s.workers))
	for _, w := range s.workers {
		if w.proc == nil && !w.disabled && w.failedStarts == 0 && w.bridgeFaults == 0 {
			continue
		}
		wsnaps = append(wsnaps, workerSnap{
			key:          w.pluginKey,
			proc:         w.proc,
			disabled:     w.disabled,
			reason:       w.reason,
			disabledAt:   w.disabledAt,
			failedStarts: w.failedStarts,
			bridgeFaults: w.bridgeFaults,
			restarts:     w.restarts,
			activeCalls:  w.activeCalls,
			holds:        w.holds,
			lastUsed:     w.lastUsed,
		})
	}
	s.mu.Unlock()

	sort.Slice(wsnaps, func(i, j int) bool { return wsnaps[i].key < wsnaps[j].key })

	for _, ws := range wsnaps {
		hs := HelperStatus{
			PluginKey:        ws.key,
			Running:          ws.proc != nil,
			Disabled:         ws.disabled,
			Reason:           ws.reason,
			DisabledAt:       ws.disabledAt,
			FailedStarts:     ws.failedStarts,
			BridgeFaults:     ws.bridgeFaults,
			MemoryLimitBytes: s.limits.HelperMemoryBytes,
			Restarts:         ws.restarts,
			ActiveCalls:      ws.activeCalls,
			Holds:            ws.holds,
		}
		if !ws.lastUsed.IsZero() {
			t := ws.lastUsed
			hs.LastUsedAt = &t
		}
		if ws.proc != nil {
			hs.PID = ws.proc.pid
			hs.EngineMode = ws.proc.engineMode
			hs.EngineNote = ws.proc.engineNote
			hs.Sandbox = ws.proc.sandbox
			t := ws.proc.startedAt
			hs.StartedAt = &t
			if stats, ok := ReadProcessStats(ws.proc.pid); ok {
				hs.RSSBytes = stats.RSSBytes
				hs.PrivateBytes = stats.PrivateBytes
				hs.CPUTime = stats.CPUTime
				hs.Nice = stats.Nice
				snap.TotalRSSBytes += stats.RSSBytes
				snap.TotalPrivateBytes += stats.PrivateBytes
				snap.HelperCPU += stats.CPUTime
				if snap.HelperNice == 0 {
					snap.HelperNice = stats.Nice
				}
			}
			snap.RunningHelpers++
			if !snap.HelperRunning {
				snap.HelperRunning = true
				snap.HelperPID = ws.proc.pid
				snap.EngineMode = ws.proc.engineMode
				snap.EngineNote = ws.proc.engineNote
				snap.Sandbox = ws.proc.sandbox
			}
		}
		snap.Helpers = append(snap.Helpers, hs)
	}
	snap.HelperRSS = snap.TotalRSSBytes
	return snap
}

// Close shuts down the control socket, cancels any in-flight starts or
// restarts, stops the watchdog, terminates every per-plugin helper cleanly,
// and removes all temporary socket folders.
func (s *Supervisor) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	var workers []*pluginWorker
	for _, w := range s.workers {
		w.stopping = true
		w.wantRestart = false
		if w.spawnCancel != nil {
			w.spawnCancel()
		}
		workers = append(workers, w)
	}
	ctrlSrv := s.controlSrv
	ctrlSock := s.controlSock
	ctrlSockDir := s.controlSockDir
	sockDir := s.socketDir
	s.mu.Unlock()

	s.lifeCancel()
	close(s.stopCh)
	<-s.watchdogDone

	if ctrlSrv != nil {
		cctx, cancel := context.WithTimeout(context.Background(), time.Second)
		_ = ctrlSrv.Shutdown(cctx)
		cancel()
	}
	if ctrlSock != "" {
		_ = os.Remove(ctrlSock)
	}
	if ctrlSockDir != "" {
		_ = os.RemoveAll(ctrlSockDir)
	}
	if s.dataDir != "" {
		RemoveControlEndpoint(s.dataDir, os.Getpid())
	}

	s.poolMu.Lock()
	for _, w := range workers {
		s.stopWorkerUnderPoolMu(w, "shutdown")
	}
	s.poolMu.Unlock()

	if sockDir != "" {
		_ = os.RemoveAll(sockDir)
	}
	return nil
}

func waitForHelperHealth(ctx context.Context, proc *helperProc) (HelperHealth, error) {
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	var lastErr error
	for {
		select {
		case <-proc.exited:
			return HelperHealth{}, errors.New("helper exited during startup")
		case <-ctx.Done():
			if lastErr != nil {
				return HelperHealth{}, fmt.Errorf("%w: %v", ctx.Err(), lastErr)
			}
			return HelperHealth{}, ctx.Err()
		default:
		}
		probeCtx, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
		h, err := fetchHelperHealth(probeCtx, proc)
		cancel()
		if err == nil {
			return h, nil
		}
		lastErr = err
		select {
		case <-proc.exited:
			return HelperHealth{}, errors.New("helper exited during startup")
		case <-ctx.Done():
			return HelperHealth{}, ctx.Err()
		case <-ticker.C:
		}
	}
}

func fetchHelperHealth(ctx context.Context, proc *helperProc) (HelperHealth, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://plugin-helper/health", nil)
	if err != nil {
		return HelperHealth{}, err
	}
	resp, err := proc.client.Do(req)
	if err != nil {
		return HelperHealth{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return HelperHealth{}, fmt.Errorf("health status %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxControlRespBytes+1))
	if err != nil {
		return HelperHealth{}, err
	}
	if len(raw) > maxControlRespBytes {
		return HelperHealth{}, fmt.Errorf("health response exceeded %d bytes", maxControlRespBytes)
	}
	var h HelperHealth
	if err := json.Unmarshal(raw, &h); err != nil {
		return HelperHealth{}, err
	}
	return h, nil
}

func dialPeerUnix(socket string, expectedUID, expectedPID int) func(ctx context.Context, _, _ string) (net.Conn, error) {
	return func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		c, err := d.DialContext(ctx, "unix", socket)
		if err != nil {
			return nil, err
		}
		uc, ok := c.(*net.UnixConn)
		if !ok {
			_ = c.Close()
			return nil, errors.New("unexpected non-unix connection")
		}
		uid, pid, err := peerCreds(uc)
		if err != nil || uid != expectedUID || (expectedPID > 0 && pid != expectedPID) {
			_ = uc.Close()
			return nil, fmt.Errorf("peer credentials mismatch (got uid=%d pid=%d)", uid, pid)
		}
		return uc, nil
	}
}

type limitedBuffer struct {
	mu    sync.Mutex
	buf   bytes.Buffer
	limit int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	rem := b.limit - b.buf.Len()
	if rem > 0 {
		if len(p) > rem {
			b.buf.Write(p[:rem])
		} else {
			b.buf.Write(p)
		}
	}
	return len(p), nil
}

func (b *limitedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
