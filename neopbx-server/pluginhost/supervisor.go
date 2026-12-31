package pluginhost

import (
	"bytes"
	"context"
	"crypto/rand"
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
	"sync/atomic"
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
// after repeated failed starts, bridge faults, or runtime faults).
type HelperStatus struct {
	PluginKey        string        `json:"plugin_key"`
	Running          bool          `json:"running"`
	PID              int           `json:"pid,omitempty"`
	Disabled         bool          `json:"disabled,omitempty"`
	Reason           string        `json:"reason,omitempty"`
	LastFault        string        `json:"last_fault,omitempty"`
	DisabledAt       *time.Time    `json:"disabled_at,omitempty"`
	FailedStarts     int           `json:"failed_starts,omitempty"`
	BridgeFaults     int           `json:"bridge_faults,omitempty"`
	RuntimeFaults    int           `json:"runtime_faults,omitempty"`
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
	killMu     sync.Mutex
	killKind   string
	killDetail string
}

func (p *helperProc) setKillReason(kind, detail string) {
	if p == nil {
		return
	}
	p.killMu.Lock()
	if p.killKind == "" {
		p.killKind = kind
		p.killDetail = detail
	}
	p.killMu.Unlock()
}

func (p *helperProc) getKillReason() (string, string) {
	if p == nil {
		return "", ""
	}
	p.killMu.Lock()
	defer p.killMu.Unlock()
	return p.killKind, p.killDetail
}

type pluginHold struct {
	id        uint64
	expiresAt time.Time
}

// pluginWorker owns the isolated helper process, private socket directory,
// host-call bridge, concurrency semaphore, idle timer, keep-alive holds, and
// fault latches for a single plugin.
type pluginWorker struct {
	pluginKey   string
	generalSem  chan struct{}
	lookupSem   chan struct{}
	queuedCalls atomic.Int32

	// All fields below are protected by Supervisor.mu.
	gen               int
	proc              *helperProc
	spawning          bool
	spawnDone         chan struct{}
	spawnCancel       context.CancelFunc
	lastSpawnErr      error
	stopping          bool
	stopDone          chan struct{}
	everStarted       bool
	activeCalls       int
	holds             []pluginHold
	nextHoldID        uint64
	lastUsed          time.Time
	restarts          int
	backoff           time.Duration
	nextStartAfter    time.Time
	failedStarts      int
	bridgeFaults      int
	bridgeFaultTimes  []time.Time
	runtimeFaults     int
	runtimeFaultTimes []time.Time
	lastFault         string
	disabled          bool
	reason            string
	disabledAt        *time.Time
	restartDue        time.Time
	wantRestart       bool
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

	invokesMu            sync.RWMutex
	activeInvokes        map[string]*activeInvoke
	hostRateLimiter      *hostCallRateLimiter
	pluginPanics         *pluginPanicTracker
	maxInFlightCalls     int
	maxFramesPerSec      int
	maxFloodFramesPerSec int
	hostWriteTimeout     time.Duration
	bridgeTerminateCb    func(reason string)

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
		binary:               bin,
		dataDir:              opts.DataDir,
		configEnabled:        opts.ConfigEnabled,
		lazyStart:            opts.LazyStart,
		engineMode:           opts.EngineMode,
		limits:               limits,
		logf:                 logf,
		now:                  time.Now,
		lifeCtx:              lifeCtx,
		lifeCancel:           lifeCancel,
		socketDir:            sockDir,
		workers:              make(map[string]*pluginWorker),
		stopCh:               make(chan struct{}),
		watchdogDone:         make(chan struct{}),
		wakeWatchCh:          make(chan struct{}, 1),
		activeInvokes:        make(map[string]*activeInvoke),
		hostRateLimiter:      newHostCallRateLimiter(MaxHostCallsPerPluginPerSecond),
		pluginPanics:         newPluginPanicTracker(MaxHostCallPanicsPerPlugin, time.Minute),
		maxInFlightCalls:     MaxInFlightHostCalls,
		maxFramesPerSec:      MaxHostCallFramesPerSecond,
		maxFloodFramesPerSec: MaxHostCallFloodFramesPerSecond,
		hostWriteTimeout:     HostCallWriteTimeout,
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
			now := s.now()
			for k, ps := range st.Plugins {
				w := s.getOrCreateWorkerLocked(k)
				w.disabled = ps.Disabled
				w.reason = ps.Reason
				w.lastFault = ps.LastFault
				w.disabledAt = ps.DisabledAt
				w.failedStarts = ps.FailedStarts
				w.bridgeFaultTimes = pruneFaultTimes(ps.BridgeFaultTimes, now, s.limits.FaultWindow)
				w.bridgeFaults = len(w.bridgeFaultTimes)
				if w.bridgeFaults == 0 && ps.Disabled && ps.Reason == ReasonBridgeFault {
					w.bridgeFaults = ps.BridgeFaults
				}
				w.runtimeFaultTimes = pruneFaultTimes(ps.RuntimeFaultTimes, now, s.limits.FaultWindow)
				w.runtimeFaults = len(w.runtimeFaultTimes)
				if w.runtimeFaults == 0 && ps.Disabled && ps.Reason == ReasonRuntimeFault {
					w.runtimeFaults = ps.RuntimeFaults
				}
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

func createWorkerSocketDir(parentDir string) (string, error) {
	for range 16 {
		var raw [8]byte
		if _, err := rand.Read(raw[:]); err != nil {
			return "", err
		}
		dir := filepath.Join(parentDir, "w-"+hex.EncodeToString(raw[:]))
		if err := os.Mkdir(dir, 0o700); err != nil {
			if errors.Is(err, os.ErrExist) {
				continue
			}
			return "", err
		}
		_ = os.Chmod(dir, 0o700)
		return dir, nil
	}
	return "", errors.New("could not allocate unique helper socket directory")
}

// HelperSocketDirFor returns the private socket directory of pluginKey's
// currently running helper, or "" if stopped.
func (s *Supervisor) HelperSocketDirFor(pluginKey string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := normalizePluginKey(pluginKey)
	if w, ok := s.workers[k]; ok && w.proc != nil {
		return w.proc.socketDir
	}
	return ""
}

func (s *Supervisor) getOrCreateWorkerLocked(pluginKey string) *pluginWorker {
	k := normalizePluginKey(pluginKey)
	if w, ok := s.workers[k]; ok {
		return w
	}
	generalSlots := s.limits.Concurrency
	var lookupSem chan struct{}
	if generalSlots >= 2 {
		// Reserve one execution slot for caller lookups so busy non-lookup
		// calls cannot starve caller identification.
		generalSlots--
		lookupSem = make(chan struct{}, 1)
	}
	w := &pluginWorker{
		pluginKey:  k,
		generalSem: make(chan struct{}, generalSlots),
		lookupSem:  lookupSem,
		backoff:    s.limits.BackoffMin,
		lastUsed:   s.now(),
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
		// Reserve ~48 chars for "/ph-<pid>-xxx/w-<16hex>/h.sock".
		if len(rt)+48 <= maxUnixSocketPathLen {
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
		// Reserve ~48 chars for "/srv-<pid>-xxx/w-<16hex>/h.sock".
		if len(runDir)+48 <= maxUnixSocketPathLen {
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

// Start starts the default helper when called explicitly. When plugins are
// disabled by configuration or persistent state, Start returns nil without
// launching any helper.
func (s *Supervisor) Start(ctx context.Context) error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return ErrHelperUnavailable
	}
	if !s.configEnabled || s.disabled {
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

// maxHeldPluginsLocked returns how many distinct plugins may hold keep-alive
// leases at once, always reserving at least one helper slot so open pages or
// timers cannot starve other plugins or caller lookups.
func (s *Supervisor) maxHeldPluginsLocked() int {
	if s.limits.MaxHelpers <= 1 {
		return 0
	}
	return s.limits.MaxHelpers - 1
}

// pruneHoldsLocked drops expired keep-alive holds from w and returns the active count.
func (s *Supervisor) pruneHoldsLocked(w *pluginWorker, now time.Time) int {
	if len(w.holds) == 0 {
		return 0
	}
	keep := w.holds[:0]
	for _, h := range w.holds {
		if h.expiresAt.After(now) {
			keep = append(keep, h)
		}
	}
	w.holds = keep
	return len(keep)
}

func (s *Supervisor) countHeldPluginsLocked(now time.Time) int {
	n := 0
	for _, w := range s.workers {
		if s.pruneHoldsLocked(w, now) > 0 {
			n++
		}
	}
	return n
}

// TryHoldPlugin requests a bounded keep-alive lease on pluginKey's helper so it
// stays exempt from idle shutdown and LRU eviction until released or until
// Limits.MaxHoldDuration elapses. At least one helper slot is always reserved
// for unheld plugins and lookups; when all holdable slots are taken by other
// plugins, TryHoldPlugin returns a no-op release function and ok=false.
func (s *Supervisor) TryHoldPlugin(pluginKey string) (release func(), ok bool) {
	s.mu.Lock()
	now := s.now()
	w := s.getOrCreateWorkerLocked(pluginKey)
	activeHolds := s.pruneHoldsLocked(w, now)
	if activeHolds >= s.limits.MaxHoldsPerPlugin {
		s.mu.Unlock()
		return func() {}, false
	}
	if activeHolds == 0 && s.countHeldPluginsLocked(now) >= s.maxHeldPluginsLocked() {
		s.mu.Unlock()
		return func() {}, false
	}
	w.nextHoldID++
	holdID := w.nextHoldID
	w.holds = append(w.holds, pluginHold{
		id:        holdID,
		expiresAt: now.Add(s.limits.MaxHoldDuration),
	})
	w.lastUsed = now
	s.mu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			s.mu.Lock()
			keep := w.holds[:0]
			for _, h := range w.holds {
				if h.id != holdID {
					keep = append(keep, h)
				}
			}
			w.holds = keep
			w.lastUsed = s.now()
			s.mu.Unlock()
		})
	}, true
}

// HoldPlugin keeps pluginKey's helper exempt from idle shutdown and LRU
// eviction while the returned release function has not been called and before
// Limits.MaxHoldDuration elapses, subject to reserving at least one unheld
// helper slot on the server.
func (s *Supervisor) HoldPlugin(pluginKey string) (release func()) {
	rel, _ := s.TryHoldPlugin(pluginKey)
	return rel
}

// EnablePlugin clears a single plugin's fault latch and backoff so it can start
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
	w.lastFault = ""
	w.disabledAt = nil
	w.failedStarts = 0
	w.bridgeFaults = 0
	w.bridgeFaultTimes = nil
	w.runtimeFaults = 0
	w.runtimeFaultTimes = nil
	w.backoff = s.limits.BackoffMin
	w.nextStartAfter = time.Time{}
	w.wantRestart = false
	w.restartDue = time.Time{}
	s.mu.Unlock()
	return nil
}

// recordBridgeFault records a host-call bridge violation against pluginKey
// inside Limits.FaultWindow and latches only that plugin off with
// ReasonBridgeFault after MaxBridgeFaults within the window.
func (s *Supervisor) recordBridgeFault(pluginKey, detail string) {
	k := normalizePluginKey(pluginKey)
	now := s.now()
	window := s.limits.FaultWindow
	var (
		latched bool
		faults  int
	)
	if s.dataDir != "" {
		ps, l, err := RecordPluginBridgeFault(s.dataDir, k, now, window)
		if err != nil {
			s.logf("[plugins] WARN: record bridge fault for %s: %v", k, err)
		}
		s.mu.Lock()
		w := s.getOrCreateWorkerLocked(k)
		if err == nil {
			w.bridgeFaultTimes = ps.BridgeFaultTimes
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
			w.bridgeFaultTimes = append(pruneFaultTimes(w.bridgeFaultTimes, now, window), now.UTC())
			w.bridgeFaults = len(w.bridgeFaultTimes)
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
		w.bridgeFaultTimes = append(pruneFaultTimes(w.bridgeFaultTimes, now, window), now.UTC())
		w.bridgeFaults = len(w.bridgeFaultTimes)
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

// applyRuntimeFaultLocked updates w's sliding-window runtime fault history,
// backoff, and auto-disable latch atomically under s.mu. Persistence to
// state.json is performed before taking s.mu and passed via hasPS/ps/persistedLatch.
func (s *Supervisor) applyRuntimeFaultLocked(w *pluginWorker, detail string, stable bool, hasPS bool, ps PluginFailureState, persistedLatch bool, now time.Time) (latched bool, faults int, backoffWait time.Duration) {
	if stable {
		w.backoff = s.limits.BackoffMin
	}
	if detail != "" {
		w.lastFault = detail
	}
	if hasPS {
		w.runtimeFaultTimes = ps.RuntimeFaultTimes
		w.runtimeFaults = ps.RuntimeFaults
		faults = ps.RuntimeFaults
		if ps.Disabled {
			w.disabled = true
			w.reason = ps.Reason
			w.disabledAt = ps.DisabledAt
			w.wantRestart = false
			latched = persistedLatch
		}
	} else {
		w.runtimeFaultTimes = append(pruneFaultTimes(w.runtimeFaultTimes, now, s.limits.FaultWindow), now.UTC())
		w.runtimeFaults = len(w.runtimeFaultTimes)
		faults = w.runtimeFaults
		// Track in-memory latching for named plugins even when DataDir is empty.
		if w.pluginKey != defaultPluginKey && w.runtimeFaults >= MaxRuntimeFaults && !w.disabled {
			ts := now.UTC()
			w.disabled = true
			w.reason = ReasonRuntimeFault
			w.disabledAt = &ts
			w.wantRestart = false
			latched = true
		}
	}

	wait := w.backoff
	if wait <= 0 {
		wait = s.limits.BackoffMin
	}
	w.backoff = wait * 2
	if w.backoff > s.limits.BackoffMax {
		w.backoff = s.limits.BackoffMax
	}
	if !w.disabled {
		w.nextStartAfter = now.Add(wait)
	}
	return latched, faults, wait
}

func pluginDisabledError(w *pluginWorker) error {
	reason := w.reason
	if reason == "" {
		reason = ReasonFailedStarts
	}
	msg := fmt.Sprintf("plugin %s is disabled (%s)", w.pluginKey, reason)
	if w.lastFault != "" {
		msg = fmt.Sprintf("plugin %s is disabled (%s: %s)", w.pluginKey, reason, w.lastFault)
	}
	return &Error{
		Code:    CodePluginDisabled,
		Message: msg,
		Cause:   ErrPluginDisabled,
	}
}

// ensureWorkerStarted returns a running helperProc for w, lazily starting it
// and evicting the longest-idle unheld helper if the global helper budget is
// full. Starts and evictions run in the background without holding blocking
// locks across I/O so callers always return at ctx.Done().
func (s *Supervisor) ensureWorkerStarted(ctx context.Context, w *pluginWorker) (*helperProc, error) {
	for {
		if ctx != nil && ctx.Err() != nil {
			return nil, &Error{Code: CodeTimeout, Message: "plugin helper start exceeded caller deadline", Cause: ErrTimeout}
		}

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
			err := pluginDisabledError(w)
			s.mu.Unlock()
			return nil, err
		}
		if w.proc != nil {
			w.lastUsed = s.now()
			proc := w.proc
			s.mu.Unlock()
			return proc, nil
		}

		// Respect runtime-fault backoff without holding any lock.
		if !w.nextStartAfter.IsZero() {
			if wait := w.nextStartAfter.Sub(s.now()); wait > 0 {
				s.mu.Unlock()
				timer := time.NewTimer(wait)
				select {
				case <-timer.C:
					continue
				case <-s.lifeCtx.Done():
					timer.Stop()
					return nil, ErrHelperUnavailable
				case <-ctx.Done():
					timer.Stop()
					return nil, &Error{Code: CodeTimeout, Message: "plugin helper is in restart backoff", Cause: ErrTimeout}
				}
			}
		}

		if w.stopping && w.stopDone != nil {
			waitCh := w.stopDone
			s.mu.Unlock()
			select {
			case <-waitCh:
				continue
			case <-ctx.Done():
				return nil, &Error{Code: CodeTimeout, Message: "waiting for plugin helper stop timed out", Cause: ErrTimeout}
			}
		}

		if w.spawning && w.spawnDone != nil {
			waitCh := w.spawnDone
			s.mu.Unlock()
			select {
			case <-waitCh:
				s.mu.Lock()
				proc := w.proc
				lastErr := w.lastSpawnErr
				s.mu.Unlock()
				if proc != nil {
					return proc, nil
				}
				if lastErr != nil {
					return nil, lastErr
				}
				continue
			case <-ctx.Done():
				return nil, &Error{Code: CodeTimeout, Message: "waiting for plugin helper start timed out", Cause: ErrTimeout}
			}
		}

		// Enforce global helper count and combined memory ceiling.
		if !s.hasCapacityLocked(w) {
			victim := s.pickLRUVictimLocked(w.pluginKey)
			if victim != nil {
				vProc := victim.proc
				victim.proc = nil
				if victim.pluginKey == defaultPluginKey {
					s.proc = nil
				}
				victim.stopping = true
				victim.wantRestart = false
				victim.restartDue = time.Time{}
				stopCh := make(chan struct{})
				victim.stopDone = stopCh
				s.mu.Unlock()

				go s.finishStopProc(victim, vProc, "evicted_lru", stopCh, false)

				select {
				case <-stopCh:
					continue
				case <-ctx.Done():
					return nil, &Error{Code: CodeTimeout, Message: "evicting idle plugin helper timed out", Cause: ErrTimeout}
				}
			}
			// Wait if another worker is already being evicted in the background.
			if stopCh := s.anyStoppingChanLocked(w.pluginKey); stopCh != nil {
				s.mu.Unlock()
				select {
				case <-stopCh:
					continue
				case <-ctx.Done():
					return nil, &Error{Code: CodeTimeout, Message: "waiting for plugin helper eviction timed out", Cause: ErrTimeout}
				}
			}
			s.mu.Unlock()
			return nil, &Error{
				Code:    CodeHelperCapacity,
				Message: ErrHelperCapacity.Error(),
				Cause:   ErrHelperCapacity,
			}
		}

		// Reserve this worker's slot and run startup in the background so a
		// short caller deadline returns immediately while startup finishes cleanly.
		doneCh := make(chan struct{})
		w.spawning = true
		w.spawnDone = doneCh
		w.lastSpawnErr = nil
		w.wantRestart = false
		w.restartDue = time.Time{}
		s.mu.Unlock()

		go s.runWorkerSpawn(w, doneCh)

		select {
		case <-doneCh:
			s.mu.Lock()
			proc := w.proc
			lastErr := w.lastSpawnErr
			s.mu.Unlock()
			if proc != nil {
				return proc, nil
			}
			if lastErr != nil {
				return nil, lastErr
			}
			return nil, ErrHelperUnavailable
		case <-ctx.Done():
			return nil, &Error{Code: CodeTimeout, Message: "plugin helper start exceeded caller deadline", Cause: ErrTimeout}
		}
	}
}

func (s *Supervisor) runWorkerSpawn(w *pluginWorker, doneCh chan struct{}) {
	_, err := s.spawnAndVerifyWorker(w)
	s.mu.Lock()
	w.lastSpawnErr = err
	w.spawning = false
	if w.spawnDone == doneCh {
		w.spawnDone = nil
	}
	close(doneCh)
	s.mu.Unlock()
}

func (s *Supervisor) hasCapacityLocked(target *pluginWorker) bool {
	runningOrBusy := 0
	for _, w := range s.workers {
		if w == target {
			continue
		}
		if w.proc != nil || w.spawning || w.stopping {
			runningOrBusy++
		}
	}
	if runningOrBusy >= s.limits.MaxHelpers {
		return false
	}
	usedBudget := uint64(runningOrBusy) * s.limits.HelperMemoryBytes
	return usedBudget+s.limits.HelperMemoryBytes <= s.limits.TotalMemoryBytes
}

func (s *Supervisor) anyStoppingChanLocked(excludeKey string) chan struct{} {
	for _, w := range s.workers {
		if w.pluginKey == excludeKey {
			continue
		}
		if w.stopping && w.stopDone != nil {
			return w.stopDone
		}
	}
	return nil
}

func (s *Supervisor) pickLRUVictimLocked(excludeKey string) *pluginWorker {
	now := s.now()
	var best *pluginWorker
	for _, w := range s.workers {
		if w.pluginKey == excludeKey {
			continue
		}
		if w.proc == nil || w.spawning || w.stopping || w.activeCalls > 0 || s.pruneHoldsLocked(w, now) > 0 {
			continue
		}
		if best == nil || w.lastUsed.Before(best.lastUsed) {
			best = w
		}
	}
	return best
}

func (s *Supervisor) spawnAndVerifyWorker(w *pluginWorker) (*helperProc, error) {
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
		err := pluginDisabledError(w)
		s.mu.Unlock()
		return nil, err
	}
	if w.proc != nil {
		w.lastUsed = s.now()
		proc := w.proc
		s.mu.Unlock()
		return proc, nil
	}
	w.gen++
	baseSockDir := s.socketDir
	spawnCtx, spawnCancel := context.WithCancel(s.lifeCtx)
	w.spawnCancel = spawnCancel
	s.mu.Unlock()

	defer func() {
		spawnCancel()
		s.mu.Lock()
		w.spawnCancel = nil
		s.mu.Unlock()
	}()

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

	workerDir, err := createWorkerSocketDir(baseSockDir)
	if err != nil {
		cancelCount()
		return nil, fmt.Errorf("create plugin helper dir for %s: %w", w.pluginKey, err)
	}
	sockPath := filepath.Join(workerDir, "h.sock")

	pipeR, pipeW, err := os.Pipe()
	if err != nil {
		_ = os.RemoveAll(workerDir)
		cancelCount()
		return nil, fmt.Errorf("create helper death pipe: %w", err)
	}

	cbParent, cbChild, err := makeCallbackSocketPair()
	if err != nil {
		_ = pipeR.Close()
		_ = pipeW.Close()
		_ = os.RemoveAll(workerDir)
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
		_ = os.RemoveAll(workerDir)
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

		// If the server is shutting down or plugins were disabled mid-start,
		// do not count this as a plugin failure.
		s.mu.Lock()
		canceledCleanly := s.closed || s.disabled
		s.mu.Unlock()
		if canceledCleanly {
			cancelCount()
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
	now := s.now()
	s.mu.Lock()
	isCurrent := w.proc == proc
	deliberate := w.stopping || s.closed || !s.configEnabled || s.disabled || w.disabled || s.sandboxError != ""
	if !isCurrent || deliberate {
		if isCurrent {
			w.proc = nil
			if w.pluginKey == defaultPluginKey {
				s.proc = nil
			}
		}
		s.mu.Unlock()
		if proc.socketDir != "" {
			_ = os.RemoveAll(proc.socketDir)
		}
		return
	}
	s.mu.Unlock()

	// Persist runtime fault state before clearing w.proc so any caller observing
	// HelperPIDFor == 0 immediately sees the updated backoff and disabled latch.
	killKind, killDetail := proc.getKillReason()
	stable := now.Sub(proc.startedAt) >= 30*time.Second
	detail := killDetail
	if detail == "" {
		if waitErr != nil {
			detail = fmt.Sprintf("helper exited unexpectedly (%v)", waitErr)
		} else {
			detail = "helper exited unexpectedly"
		}
	}

	var (
		hasPS          bool
		ps             PluginFailureState
		persistedLatch bool
	)
	if killKind != "bridge_fault" && s.dataDir != "" {
		var err error
		ps, persistedLatch, err = RecordPluginRuntimeFault(s.dataDir, w.pluginKey, detail, now, s.limits.FaultWindow)
		if err != nil {
			s.logf("[plugins] WARN: record runtime fault for %s: %v", w.pluginKey, err)
		} else {
			hasPS = true
		}
	}

	var (
		shouldRestart bool
		latched       bool
		faults        int
	)
	s.mu.Lock()
	if w.proc == proc {
		w.proc = nil
		if w.pluginKey == defaultPluginKey {
			s.proc = nil
		}
	}
	w.restarts++
	s.restarts++
	hasHolds := s.pruneHoldsLocked(w, now) > 0
	eager := w.pluginKey == defaultPluginKey && !s.lazyStart
	if killKind == "bridge_fault" {
		if !w.disabled && !s.closed && s.configEnabled && !s.disabled && s.sandboxError == "" && (eager || hasHolds) {
			s.scheduleWorkerRestartLocked(w)
			shouldRestart = true
		}
	} else {
		var backoffWait time.Duration
		latched, faults, backoffWait = s.applyRuntimeFaultLocked(w, detail, stable, hasPS, ps, persistedLatch, now)
		if !latched && !w.disabled && !s.closed && s.configEnabled && !s.disabled && s.sandboxError == "" && (eager || hasHolds) {
			w.wantRestart = true
			w.restartDue = now.Add(backoffWait)
			shouldRestart = true
		}
	}
	s.mu.Unlock()

	// Every helperProc owns a unique random socket directory, so removal is always safe.
	if proc.socketDir != "" {
		_ = os.RemoveAll(proc.socketDir)
	}

	if latched {
		s.logf("[plugins] WARN: plugin %s switched off automatically after %d runtime faults (last: %s)", w.pluginKey, faults, detail)
	}
	if stderr != "" {
		s.logf("[plugins] WARN: helper for %s (pid %d) exited unexpectedly (%v; stderr: %s)", w.pluginKey, proc.pid, waitErr, stderr)
	} else {
		s.logf("[plugins] WARN: helper for %s (pid %d) exited unexpectedly (%v)", w.pluginKey, proc.pid, waitErr)
	}
	if shouldRestart {
		s.wakeWatch()
	}
}

func (s *Supervisor) finishStopProc(w *pluginWorker, proc *helperProc, reason string, stopCh chan struct{}, forceKill bool) {
	defer func() {
		s.mu.Lock()
		w.stopping = false
		if w.stopDone == stopCh {
			w.stopDone = nil
		}
		close(stopCh)
		s.mu.Unlock()
	}()

	if proc == nil {
		return
	}

	cleanExit := false
	if forceKill {
		killProcessGroup(proc.pid, syscall.SIGKILL)
		<-proc.exited
	} else {
		shutCtx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		req, _ := http.NewRequestWithContext(shutCtx, http.MethodPost, "http://plugin-helper/shutdown", nil)
		if req != nil {
			if resp, err := proc.client.Do(req); err == nil {
				_, _ = io.Copy(io.Discard, resp.Body)
				_ = resp.Body.Close()
			}
		}
		cancel()
		// Close supervisor keep-alive connections so the helper's HTTP server
		// exits immediately during graceful Shutdown instead of waiting on them.
		if proc.transport != nil {
			proc.transport.CloseIdleConnections()
		}
		grace := 200 * time.Millisecond
		if reason == "idle" {
			grace = 1500 * time.Millisecond
		}
		select {
		case <-proc.exited:
			cleanExit = true
		case <-time.After(grace):
			killProcessGroup(proc.pid, syscall.SIGKILL)
			<-proc.exited
		}
	}
	if proc.socketDir != "" {
		_ = os.RemoveAll(proc.socketDir)
	}
	if reason == "idle" && cleanExit {
		// A clean idle end proves the helper finished its work cleanly, so clear
		// accumulated runtime and bridge fault history for this plugin.
		if s.dataDir != "" {
			_ = ClearPluginFaults(s.dataDir, w.pluginKey)
		}
		s.mu.Lock()
		w.runtimeFaults = 0
		w.runtimeFaultTimes = nil
		w.bridgeFaults = 0
		w.bridgeFaultTimes = nil
		w.lastFault = ""
		w.backoff = s.limits.BackoffMin
		w.nextStartAfter = time.Time{}
		s.mu.Unlock()
	}
	s.logf("[plugins] stopped helper for %s (pid %d, reason: %s)", w.pluginKey, proc.pid, reason)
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
		idleReap := s.limits.IdleTimeout > 0 && w.activeCalls == 0 && s.pruneHoldsLocked(w, now) == 0 && now.Sub(w.lastUsed) >= s.limits.IdleTimeout
		list = append(list, snapshot{w: w, proc: w.proc, idleReap: idleReap})
	}
	s.mu.Unlock()

	for _, item := range list {
		if item.idleReap {
			s.mu.Lock()
			stillIdle := item.w.proc == item.proc && !item.w.stopping && item.w.activeCalls == 0 && s.pruneHoldsLocked(item.w, s.now()) == 0 && s.now().Sub(item.w.lastUsed) >= s.limits.IdleTimeout
			var stopCh chan struct{}
			if stillIdle {
				item.w.proc = nil
				if item.w.pluginKey == defaultPluginKey {
					s.proc = nil
				}
				item.w.stopping = true
				item.w.wantRestart = false
				item.w.restartDue = time.Time{}
				stopCh = make(chan struct{})
				item.w.stopDone = stopCh
			}
			s.mu.Unlock()
			if stillIdle {
				go s.finishStopProc(item.w, item.proc, "idle", stopCh, false)
			}
			continue
		}

		if stats, ok := ReadProcessStats(item.proc.pid); ok && stats.RSSBytes > s.limits.HelperMemoryBytes {
			detail := fmt.Sprintf("memory limit exceeded (%d MiB > %d MiB)", stats.RSSBytes>>20, s.limits.HelperMemoryBytes>>20)
			item.proc.setKillReason("memory_limit", detail)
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
				item.proc.setKillReason("health_timeout", fmt.Sprintf("health probe failed (%v)", err))
				s.logf("[plugins] WARN: helper for %s (pid %d) failed health probe (%v); killing", item.w.pluginKey, item.proc.pid, err)
				killProcessGroup(item.proc.pid, syscall.SIGKILL)
			}
		}
	}
}

func (s *Supervisor) acquireExecSlot(ctx context.Context, w *pluginWorker, isLookup bool) (func(), error) {
	// Fast path: acquire an available slot without entering the wait queue.
	if isLookup && w.lookupSem != nil {
		select {
		case w.lookupSem <- struct{}{}:
			return func() { <-w.lookupSem }, nil
		case w.generalSem <- struct{}{}:
			return func() { <-w.generalSem }, nil
		default:
		}
	} else {
		select {
		case w.generalSem <- struct{}{}:
			return func() { <-w.generalSem }, nil
		default:
		}
	}

	// Bounded wait queue: reject immediately once MaxQueuedCalls waiters are queued.
	if w.queuedCalls.Add(1) > int32(s.limits.MaxQueuedCalls) {
		w.queuedCalls.Add(-1)
		return nil, &Error{
			Code:    CodeConcurrencyLimit,
			Message: fmt.Sprintf("queue limit %d reached for %s", s.limits.MaxQueuedCalls, w.pluginKey),
			Cause:   ErrConcurrencyLimit,
		}
	}
	defer w.queuedCalls.Add(-1)

	if isLookup && w.lookupSem != nil {
		select {
		case w.lookupSem <- struct{}{}:
			return func() { <-w.lookupSem }, nil
		case w.generalSem <- struct{}{}:
			return func() { <-w.generalSem }, nil
		case <-ctx.Done():
			return nil, &Error{
				Code:    CodeConcurrencyLimit,
				Message: fmt.Sprintf("concurrency limit %d reached for %s", s.limits.Concurrency, w.pluginKey),
				Cause:   ErrConcurrencyLimit,
			}
		}
	}
	select {
	case w.generalSem <- struct{}{}:
		return func() { <-w.generalSem }, nil
	case <-ctx.Done():
		return nil, &Error{
			Code:    CodeConcurrencyLimit,
			Message: fmt.Sprintf("concurrency limit %d reached for %s", s.limits.Concurrency, w.pluginKey),
			Cause:   ErrConcurrencyLimit,
		}
	}
}

// Invoke runs a WebAssembly module in the isolated helper process belonging to
// req.PluginKey (starting it lazily if needed). When plugins are disabled, the
// plugin is disabled after repeated failed starts, or capacity is exhausted,
// Invoke returns a typed error immediately so callers can take their fallback.
func (s *Supervisor) Invoke(ctx context.Context, req InvokeRequest) (InvokeResult, error) {
	return s.invokeInternal(ctx, req, false)
}

func (s *Supervisor) invokeInternal(ctx context.Context, req InvokeRequest, isLookup bool) (InvokeResult, error) {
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
		err := pluginDisabledError(w)
		s.mu.Unlock()
		return InvokeResult{}, err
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

	timeout := req.Timeout
	if timeout <= 0 {
		timeout = s.limits.DefaultCallTimeout
	}
	if timeout > s.limits.MaxCallTimeout {
		timeout = s.limits.MaxCallTimeout
	}
	req.Timeout = timeout

	// Queue on the per-plugin execution slots up to the caller's deadline
	// (capped at MaxQueuedCalls waiters). Lookups may also use the reserved
	// lookup slot so busy non-lookup calls cannot starve caller lookups.
	semCtx, semCancel := context.WithTimeout(ctx, timeout)
	releaseSlot, err := s.acquireExecSlot(semCtx, w, isLookup)
	semCancel()
	if err != nil {
		return InvokeResult{}, err
	}
	defer releaseSlot()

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
	return s.invokeWithHostInternal(ctx, req, handler, false)
}

func (s *Supervisor) invokeWithHostInternal(ctx context.Context, req InvokeRequest, handler HostCallHandler, isLookup bool) (InvokeResult, error) {
	if handler == nil {
		req.InvokeID = ""
		return s.invokeInternal(ctx, req, isLookup)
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
	return s.invokeInternal(callCtx, req, isLookup)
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
	return s.invokeWithHostInternal(lctx, req, handler, true)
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
	var (
		spawnWaits []chan struct{}
		stopWaits  []chan struct{}
		toKill     []struct {
			w      *pluginWorker
			proc   *helperProc
			stopCh chan struct{}
		}
	)
	for _, w := range s.workers {
		w.wantRestart = false
		w.restartDue = time.Time{}
		if w.spawnCancel != nil {
			w.spawnCancel()
		}
		if w.spawning && w.spawnDone != nil {
			spawnWaits = append(spawnWaits, w.spawnDone)
		}
		if w.stopping && w.stopDone != nil {
			stopWaits = append(stopWaits, w.stopDone)
		}
		if w.proc != nil {
			proc := w.proc
			w.proc = nil
			if w.pluginKey == defaultPluginKey {
				s.proc = nil
			}
			w.stopping = true
			stopCh := make(chan struct{})
			w.stopDone = stopCh
			toKill = append(toKill, struct {
				w      *pluginWorker
				proc   *helperProc
				stopCh chan struct{}
			}{w: w, proc: proc, stopCh: stopCh})
		}
	}
	s.mu.Unlock()
	s.wakeWatch()

	stoppedAny := len(toKill) > 0
	var wg sync.WaitGroup
	for _, item := range toKill {
		wg.Add(1)
		go func(w *pluginWorker, proc *helperProc, stopCh chan struct{}) {
			defer wg.Done()
			s.finishStopProc(w, proc, "disabled ("+reason+")", stopCh, true)
		}(item.w, item.proc, item.stopCh)
	}
	wg.Wait()
	for _, ch := range spawnWaits {
		<-ch
	}
	for _, ch := range stopWaits {
		<-ch
	}

	if !stoppedAny {
		s.logf("[plugins] disabled (%s): no plugin helper was running", reason)
	}

	snap := s.Status()
	snap.StoppedHelper = stoppedAny
	return snap, persistErr
}

// Enable clears the persistent disabled switch and fault counters across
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
		w.lastFault = ""
		w.disabledAt = nil
		w.failedStarts = 0
		w.bridgeFaults = 0
		w.bridgeFaultTimes = nil
		w.runtimeFaults = 0
		w.runtimeFaultTimes = nil
		w.backoff = s.limits.BackoffMin
		w.nextStartAfter = time.Time{}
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
		key           string
		proc          *helperProc
		disabled      bool
		reason        string
		lastFault     string
		disabledAt    *time.Time
		failedStarts  int
		bridgeFaults  int
		runtimeFaults int
		restarts      int
		activeCalls   int
		holds         int
		lastUsed      time.Time
	}

	now := s.now()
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
		holds := s.pruneHoldsLocked(w, now)
		if !w.disabled {
			w.bridgeFaultTimes = pruneFaultTimes(w.bridgeFaultTimes, now, s.limits.FaultWindow)
			w.bridgeFaults = len(w.bridgeFaultTimes)
			w.runtimeFaultTimes = pruneFaultTimes(w.runtimeFaultTimes, now, s.limits.FaultWindow)
			w.runtimeFaults = len(w.runtimeFaultTimes)
		}
		if w.proc == nil && !w.disabled && w.failedStarts == 0 && w.bridgeFaults == 0 && w.runtimeFaults == 0 {
			continue
		}
		wsnaps = append(wsnaps, workerSnap{
			key:           w.pluginKey,
			proc:          w.proc,
			disabled:      w.disabled,
			reason:        w.reason,
			lastFault:     w.lastFault,
			disabledAt:    w.disabledAt,
			failedStarts:  w.failedStarts,
			bridgeFaults:  w.bridgeFaults,
			runtimeFaults: w.runtimeFaults,
			restarts:      w.restarts,
			activeCalls:   w.activeCalls,
			holds:         holds,
			lastUsed:      w.lastUsed,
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
			LastFault:        ws.lastFault,
			DisabledAt:       ws.disabledAt,
			FailedStarts:     ws.failedStarts,
			BridgeFaults:     ws.bridgeFaults,
			RuntimeFaults:    ws.runtimeFaults,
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
	var (
		spawnWaits []chan struct{}
		stopWaits  []chan struct{}
		toStop     []struct {
			w      *pluginWorker
			proc   *helperProc
			stopCh chan struct{}
		}
	)
	for _, w := range s.workers {
		w.wantRestart = false
		if w.spawnCancel != nil {
			w.spawnCancel()
		}
		if w.spawning && w.spawnDone != nil {
			spawnWaits = append(spawnWaits, w.spawnDone)
		}
		if w.stopping && w.stopDone != nil {
			stopWaits = append(stopWaits, w.stopDone)
		}
		if w.proc != nil {
			proc := w.proc
			w.proc = nil
			if w.pluginKey == defaultPluginKey {
				s.proc = nil
			}
			w.stopping = true
			stopCh := make(chan struct{})
			w.stopDone = stopCh
			toStop = append(toStop, struct {
				w      *pluginWorker
				proc   *helperProc
				stopCh chan struct{}
			}{w: w, proc: proc, stopCh: stopCh})
		}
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

	var wg sync.WaitGroup
	for _, item := range toStop {
		wg.Add(1)
		go func(w *pluginWorker, proc *helperProc, stopCh chan struct{}) {
			defer wg.Done()
			s.finishStopProc(w, proc, "shutdown", stopCh, false)
		}(item.w, item.proc, item.stopCh)
	}
	wg.Wait()
	for _, ch := range spawnWaits {
		<-ch
	}
	for _, ch := range stopWaits {
		<-ch
	}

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
