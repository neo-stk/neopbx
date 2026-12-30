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
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// SupervisorOptions configure a Supervisor.
type SupervisorOptions struct {
	// Binary overrides os.Executable() (primarily for tests).
	Binary string
	// DataDir is NEOPBX_DATA_DIR, used for state.json, control.json, and sockets.
	// Empty disables persistent state and the control socket.
	DataDir string
	// ConfigEnabled reflects NEOPBX_PLUGINS (true unless explicitly turned off).
	ConfigEnabled bool
	// LazyStart keeps the helper stopped until plugins are actually invoked
	// (or Start is called explicitly), so a server with no plugins starts no
	// helper process.
	LazyStart bool
	// EngineMode forces "auto", "compiler", or "interpreter" (empty = "auto").
	EngineMode string
	// Limits configures resource ceilings. Zero fields take defaults.
	Limits Limits
	// Logf logs lifecycle events; nil discards log lines.
	Logf func(format string, args ...any)
}

// StatusSnapshot describes the live state of the plugin host and helper.
type StatusSnapshot struct {
	ConfigEnabled bool          `json:"config_enabled"`
	Disabled      bool          `json:"disabled"`
	Reason        string        `json:"reason,omitempty"`
	DisabledAt    *time.Time    `json:"disabled_at,omitempty"`
	FailedStarts  int           `json:"failed_starts"`
	HelperRunning bool          `json:"helper_running"`
	StoppedHelper bool          `json:"stopped_helper,omitempty"`
	HelperPID     int           `json:"helper_pid,omitempty"`
	HelperNice    int           `json:"helper_nice,omitempty"`
	HelperRSS     uint64        `json:"helper_rss_bytes,omitempty"`
	HelperCPU     time.Duration `json:"helper_cpu_ns,omitempty"`
	EngineMode    string        `json:"engine_mode,omitempty"`
	EngineNote    string        `json:"engine_note,omitempty"`
	Sandbox       SandboxInfo   `json:"sandbox,omitempty"`
	SandboxError  string        `json:"sandbox_error,omitempty"`
	Restarts      int           `json:"restarts"`
	ActiveCalls   int           `json:"active_calls"`
	Limits        Limits        `json:"limits"`
}

type helperProc struct {
	pid        int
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

// Supervisor owns the isolated helper child process, monitors its health and
// memory footprint, restarts it after crashes or hangs, and enforces the live
// disable switch.
type Supervisor struct {
	binary          string
	dataDir         string
	configEnabled   bool
	lazyStart       bool
	engineMode      string
	testEnableMDWE  bool
	testFailSandbox bool
	limits          Limits
	logf            func(format string, args ...any)

	execSem chan struct{}
	startMu sync.Mutex

	lifeCtx    context.Context
	lifeCancel context.CancelFunc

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
	backoff      time.Duration
	gen          int
	proc         *helperProc
	activeCalls  int
	spawnCancel  context.CancelFunc
	restartWake  chan struct{}

	stopCh       chan struct{}
	watchdogDone chan struct{}
	restartCh    chan struct{}
	helperUpCh   chan struct{}

	invokesMu         sync.RWMutex
	activeInvokes     map[string]*activeInvoke
	hostRateLimiter   *hostCallRateLimiter
	pluginPanics      *pluginPanicTracker
	maxInFlightCalls  int
	hostWriteTimeout  time.Duration
	bridgeTerminateCb func(reason string)

	controlLn      *net.UnixListener
	controlSrv     *http.Server
	controlSock    string
	controlSockDir string
}

// NewSupervisor creates a Supervisor without starting the helper process yet.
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
		execSem:          make(chan struct{}, limits.Concurrency),
		lifeCtx:          lifeCtx,
		lifeCancel:       lifeCancel,
		socketDir:        sockDir,
		backoff:          limits.BackoffMin,
		restartWake:      make(chan struct{}, 1),
		stopCh:           make(chan struct{}),
		watchdogDone:     make(chan struct{}),
		restartCh:        make(chan struct{}, 1),
		helperUpCh:       make(chan struct{}, 1),
		activeInvokes:    make(map[string]*activeInvoke),
		hostRateLimiter:  newHostCallRateLimiter(MaxHostCallsPerPluginPerSecond),
		pluginPanics:     newPluginPanicTracker(MaxHostCallPanicsPerPlugin, time.Minute),
		maxInFlightCalls: MaxInFlightHostCalls,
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
		// Reserve ~24 chars for "/h-<pid>-<gen>.sock".
		if len(rt)+28 <= maxUnixSocketPathLen {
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
		// Reserve ~24 chars for "/srv-<pid>/h-<gen>.sock".
		if len(runDir)+32 <= maxUnixSocketPathLen {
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

// Start starts the helper process if plugins are enabled. When disabled by
// configuration or persistent state, Start returns nil without launching a
// helper process. If the initial start fails transiently, a background restart
// with backoff is scheduled so the helper can recover automatically.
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
	if s.proc != nil {
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()

	err := s.spawnAndVerify(ctx)
	if err != nil {
		s.mu.Lock()
		retry := !s.closed && s.configEnabled && !s.disabled && s.sandboxError == "" && s.proc == nil
		s.mu.Unlock()
		if retry {
			s.triggerRestart()
		}
	}
	return err
}

func (s *Supervisor) spawnAndVerify(ctx context.Context) error {
	s.startMu.Lock()
	defer s.startMu.Unlock()

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return ErrHelperUnavailable
	}
	if !s.configEnabled || s.disabled {
		s.mu.Unlock()
		return nil
	}
	if s.proc != nil {
		s.mu.Unlock()
		return nil
	}
	s.gen++
	gen := s.gen
	sockPath := filepath.Join(s.socketDir, fmt.Sprintf("h-%d.sock", gen))
	spawnCtx, spawnCancel := context.WithCancel(s.lifeCtx)
	s.spawnCancel = spawnCancel
	s.mu.Unlock()

	defer func() {
		spawnCancel()
		s.mu.Lock()
		s.spawnCancel = nil
		s.mu.Unlock()
	}()

	// Link caller ctx cancellation to spawnCancel as well.
	if ctx != nil && ctx.Done() != nil {
		stopLink := context.AfterFunc(ctx, spawnCancel)
		defer stopLink()
	}

	// Count only plugin/helper startup attempts toward the 3-failed-starts latch
	// (unrelated server startup failures such as an occupied port never touch this).
	counted := false
	if s.dataDir != "" {
		allow, st, latched, err := BeginStart(s.dataDir, s.configEnabled, time.Now())
		if err != nil {
			s.logf("[plugins] WARN: plugin state could not be read or updated: %v", err)
		}
		if latched {
			s.mu.Lock()
			s.disabled = true
			s.reason = ReasonFailedStarts
			s.disabledAt = st.DisabledAt
			s.failedStarts = st.FailedStarts
			s.mu.Unlock()
			s.logf("[plugins] WARN: plugins switched off automatically after %d failed helper starts; run `neopbx-server plugins enable` to re-enable", MaxFailedStarts)
			return ErrDisabled
		}
		if !allow {
			s.mu.Lock()
			s.disabled = st.Disabled || !s.configEnabled
			s.reason = st.Reason
			s.disabledAt = st.DisabledAt
			s.failedStarts = st.FailedStarts
			s.mu.Unlock()
			return ErrDisabled
		}
		counted = true
		s.mu.Lock()
		s.failedStarts = st.FailedStarts
		s.mu.Unlock()
	}

	cancelCount := func() {
		if !counted || s.dataDir == "" {
			return
		}
		counted = false
		_ = CancelStart(s.dataDir)
		if st, err := ReadState(s.dataDir); err == nil {
			s.mu.Lock()
			s.failedStarts = st.FailedStarts
			s.mu.Unlock()
		}
	}

	pipeR, pipeW, err := os.Pipe()
	if err != nil {
		cancelCount()
		return fmt.Errorf("create helper death pipe: %w", err)
	}

	cbParent, cbChild, err := makeCallbackSocketPair()
	if err != nil {
		_ = pipeR.Close()
		_ = pipeW.Close()
		cancelCount()
		return fmt.Errorf("create helper callback socketpair: %w", err)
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

	cmd := exec.Command(s.binary, args...)
	// Deliberately stripped environment: no server config, database URL, or secrets.
	// Wasm linear memories live in mmap outside the Go heap, so GOMEMLIMIT bounds
	// only the Go runtime and wazero metadata.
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
	stderrBuf.limit = 4096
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
		s.logf("[plugins] ERROR: failed to start plugin helper: %v", err)
		return fmt.Errorf("start plugin helper: %w", err)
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
		pid:        pid,
		socketPath: sockPath,
		cmd:        cmd,
		pipeW:      pipeW,
		cbParent:   cbParent,
		transport:  tr,
		client:     &http.Client{Transport: tr},
		stderr:     &stderrBuf,
		startedAt:  time.Now(),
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
		s.onHelperExit(proc, waitErr, stderrBuf.String())
	}()

	startCtx, cancel := context.WithTimeout(spawnCtx, s.limits.StartTimeout)
	defer cancel()
	health, err := waitForHelperHealth(startCtx, proc)
	if err != nil {
		killProcessGroup(pid, syscall.SIGKILL)
		<-proc.exited
		detail := strings.TrimSpace(stderrBuf.String())
		// If the server is shutting down or plugins were disabled mid-start,
		// do not count this as a failed start.
		s.mu.Lock()
		canceledCleanly := s.closed || s.disabled
		s.mu.Unlock()
		if canceledCleanly {
			cancelCount()
			return ErrHelperUnavailable
		}
		// Detect host syscall filter denial (SIGSYS, e.g. older systemd unit
		// with SystemCallFilter=@system-service missing @sandbox) or explicit
		// helper sandbox installation errors. Do NOT count as a failed start.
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
			return fmt.Errorf("plugin helper sandbox failed: %s", sandboxMsg)
		}
		if detail != "" {
			s.logf("[plugins] ERROR: helper start failed: %v (stderr: %s)", err, detail)
			return fmt.Errorf("plugin helper did not become ready: %w (stderr: %s)", err, detail)
		}
		if proc.waitErr != nil {
			s.logf("[plugins] ERROR: helper start failed: %v (exit: %v)", err, proc.waitErr)
			return fmt.Errorf("plugin helper did not become ready: %w (exit: %v)", err, proc.waitErr)
		}
		s.logf("[plugins] ERROR: helper start failed: %v", err)
		return fmt.Errorf("plugin helper did not become ready: %w", err)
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
		return fmt.Errorf("plugin helper sandbox inactive: %s", msg)
	}
	proc.engineMode = health.EngineMode
	proc.engineNote = health.EngineNote
	proc.sandbox = health.Sandbox

	s.mu.Lock()
	if s.closed || !s.configEnabled || s.disabled {
		s.mu.Unlock()
		killProcessGroup(pid, syscall.SIGKILL)
		<-proc.exited
		cancelCount()
		return nil
	}
	s.proc = proc
	s.everStarted = true
	s.sandboxError = ""
	s.mu.Unlock()

	if counted && s.dataDir != "" {
		if merr := MarkReady(s.dataDir); merr == nil {
			s.mu.Lock()
			s.failedStarts = 0
			s.mu.Unlock()
		}
	}
	s.signalHelperUp()

	s.logf("[plugins] helper started (pid %d, engine %s, sandbox seccomp=%s landlock=%s, concurrency %d, nice %d, pool %d MiB, ceiling %d MiB)",
		pid, proc.engineMode, proc.sandbox.Seccomp, proc.sandbox.Landlock, s.limits.Concurrency, s.limits.Nice, s.limits.WasmPoolBytes>>20, s.limits.HelperMemoryBytes>>20)
	if proc.engineNote != "" {
		s.logf("[plugins] %s", proc.engineNote)
	}
	return nil
}

func (s *Supervisor) signalHelperUp() {
	select {
	case s.helperUpCh <- struct{}{}:
	default:
	}
}

func (s *Supervisor) wakeRestartSleep() {
	select {
	case s.restartWake <- struct{}{}:
	default:
	}
}

func (s *Supervisor) onHelperExit(proc *helperProc, waitErr error, stderr string) {
	s.mu.Lock()
	isCurrent := s.proc == proc
	if isCurrent {
		s.proc = nil
	}
	shouldRestart := isCurrent && !s.closed && s.configEnabled && !s.disabled && s.sandboxError == ""
	if shouldRestart {
		s.restarts++
		if time.Since(proc.startedAt) >= 30*time.Second {
			s.backoff = s.limits.BackoffMin
		}
	}
	s.mu.Unlock()

	if shouldRestart {
		if stderr != "" {
			s.logf("[plugins] WARN: helper pid %d exited unexpectedly (%v; stderr: %s); restarting", proc.pid, waitErr, stderr)
		} else {
			s.logf("[plugins] WARN: helper pid %d exited unexpectedly (%v); restarting", proc.pid, waitErr)
		}
		s.triggerRestart()
	}
}

func (s *Supervisor) triggerRestart() {
	select {
	case s.restartCh <- struct{}{}:
	default:
	}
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
		// Ensure ticker is only active while a helper process is running so
		// an idle server with no plugins wakes zero times per second.
		s.mu.Lock()
		hasProc := s.proc != nil && !s.closed && !s.disabled && s.configEnabled
		s.mu.Unlock()
		if hasProc {
			startTicker()
		} else {
			stopTicker()
		}

		select {
		case <-s.stopCh:
			return
		case <-s.helperUpCh:
			// Re-evaluate at top of loop and arm ticker.
		case <-s.restartCh:
			stopTicker()
			s.handleRestart()
		case <-tickC:
			s.checkHelperHealth()
		}
	}
}

func (s *Supervisor) handleRestart() {
	for {
		s.mu.Lock()
		if s.closed || !s.configEnabled || s.disabled || s.proc != nil || s.sandboxError != "" {
			s.mu.Unlock()
			return
		}
		wait := s.backoff
		s.backoff *= 2
		if s.backoff > s.limits.BackoffMax {
			s.backoff = s.limits.BackoffMax
		}
		s.mu.Unlock()

		// Drain any stale wake signal before sleeping.
		select {
		case <-s.restartWake:
		default:
		}

		timer := time.NewTimer(wait)
		select {
		case <-s.stopCh:
			timer.Stop()
			return
		case <-s.restartWake:
			timer.Stop()
			// Re-check state at loop top (Disable/Enable woke us).
			continue
		case <-timer.C:
		}

		ctx, cancel := context.WithTimeout(s.lifeCtx, s.limits.StartTimeout)
		err := s.spawnAndVerify(ctx)
		cancel()
		if err == nil {
			return
		}
		if errors.Is(err, ErrDisabled) || s.lifeCtx.Err() != nil {
			return
		}
		s.logf("[plugins] WARN: helper restart failed: %v", err)
	}
}

func (s *Supervisor) checkHelperHealth() {
	s.mu.Lock()
	proc := s.proc
	if proc == nil || s.closed || s.disabled || !s.configEnabled {
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()

	if stats, ok := ReadProcessStats(proc.pid); ok && stats.RSSBytes > s.limits.HelperMemoryBytes {
		s.logf("[plugins] WARN: helper pid %d RSS %d MiB exceeded ceiling %d MiB; killing and restarting",
			proc.pid, stats.RSSBytes>>20, s.limits.HelperMemoryBytes>>20)
		killProcessGroup(proc.pid, syscall.SIGKILL)
		return
	}

	ctx, cancel := context.WithTimeout(s.lifeCtx, s.limits.HealthTimeout)
	_, err := fetchHelperHealth(ctx, proc)
	cancel()
	if err != nil {
		s.mu.Lock()
		stillCurrent := s.proc == proc && !s.closed && !s.disabled
		s.mu.Unlock()
		if stillCurrent {
			s.logf("[plugins] WARN: helper pid %d failed health probe (%v); killing and restarting", proc.pid, err)
			killProcessGroup(proc.pid, syscall.SIGKILL)
		}
	}
}

// Invoke runs a WebAssembly module in the isolated helper process.
// When plugins are disabled or the helper is unavailable/restarting, Invoke
// fails immediately so callers can take their fallback path without blocking.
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

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return InvokeResult{}, ErrHelperUnavailable
	}
	if !s.configEnabled || s.disabled {
		s.mu.Unlock()
		return InvokeResult{}, ErrDisabled
	}
	proc := s.proc
	needLazy := proc == nil && s.lazyStart && !s.everStarted
	s.mu.Unlock()

	if needLazy {
		if err := s.spawnAndVerify(ctx); err != nil {
			if errors.Is(err, ErrDisabled) {
				return InvokeResult{}, ErrDisabled
			}
			return InvokeResult{}, ErrHelperUnavailable
		}
		s.mu.Lock()
		proc = s.proc
		s.mu.Unlock()
	}

	if proc == nil {
		return InvokeResult{}, ErrHelperUnavailable
	}

	select {
	case s.execSem <- struct{}{}:
		defer func() { <-s.execSem }()
	default:
		return InvokeResult{}, &Error{
			Code:    CodeConcurrencyLimit,
			Message: fmt.Sprintf("concurrency limit %d reached", s.limits.Concurrency),
			Cause:   ErrConcurrencyLimit,
		}
	}

	s.mu.Lock()
	s.activeCalls++
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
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

	// Allow compile timeout + execution timeout + small IPC slack before the
	// HTTP client itself gives up, so structured timeout errors come back cleanly.
	httpDeadline := timeout + s.limits.CompileTimeout + 500*time.Millisecond
	httpCtx, cancel := context.WithTimeout(ctx, httpDeadline)
	defer cancel()

	// Send only the module hash first when Wasm is large and custom pages are not requested;
	// fall back to full bytes on cache miss.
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
// process while binding an unforgeable per-invocation HostCallHandler on the
// server side. Any host call from the plugin is authorized by handler.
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

	pluginKey := req.PluginKey
	if pluginKey == "" {
		pluginKey = req.ModuleID
	}
	if pluginKey == "" && len(req.Wasm) > 0 {
		sum := sha256.Sum256(req.Wasm)
		pluginKey = hex.EncodeToString(sum[:])
	}
	if pluginKey == "" {
		pluginKey = "unknown"
	}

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

// Disable immediately kills the helper process, stops all running plugins at
// once, cancels any pending restart or in-flight start, and persists the
// disabled state to state.json when DataDir is set.
func (s *Supervisor) Disable(reason string) (StatusSnapshot, error) {
	if reason == "" {
		reason = ReasonOperator
	}
	var persistErr error
	var st State
	if s.dataDir != "" {
		st, persistErr = SetDisabled(s.dataDir, true, reason, time.Now())
	} else {
		now := time.Now().UTC()
		st = State{Disabled: true, Reason: reason, DisabledAt: &now}
	}

	// Mark disabled and cancel any in-flight spawn or backoff sleep first, then
	// synchronize on startMu so no concurrent spawn can leave an untracked helper.
	s.mu.Lock()
	s.disabled = true
	s.reason = st.Reason
	s.disabledAt = st.DisabledAt
	s.failedStarts = st.FailedStarts
	if s.spawnCancel != nil {
		s.spawnCancel()
	}
	s.mu.Unlock()
	s.wakeRestartSleep()

	s.startMu.Lock()
	s.mu.Lock()
	proc := s.proc
	s.proc = nil
	s.mu.Unlock()
	stoppedHelper := false
	if proc != nil {
		stoppedHelper = true
		killProcessGroup(proc.pid, syscall.SIGKILL)
		<-proc.exited
		s.logf("[plugins] disabled (%s): stopped helper pid %d", reason, proc.pid)
	} else {
		s.logf("[plugins] disabled (%s): no helper was running", reason)
	}
	s.startMu.Unlock()

	snap := s.Status()
	snap.StoppedHelper = stoppedHelper
	return snap, persistErr
}

// Enable clears the persistent disabled switch and failed-start counter and
// starts the helper process unless NEOPBX_PLUGINS=off overrides it.
// Synchronized with any pending restart wait so a second helper can never be
// registered untracked.
func (s *Supervisor) Enable(ctx context.Context) (StatusSnapshot, error) {
	if s.dataDir != "" {
		if _, err := SetDisabled(s.dataDir, false, "", time.Now()); err != nil {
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
	s.backoff = s.limits.BackoffMin
	shouldStart := !s.lazyStart || s.everStarted
	s.mu.Unlock()

	// Cancel any sleeping backoff wait before starting under startMu.
	s.wakeRestartSleep()

	if shouldStart {
		if err := s.Start(ctx); err != nil {
			return s.Status(), err
		}
	}
	return s.Status(), nil
}

// HelperPID returns the current helper process PID, or 0 if not running.
func (s *Supervisor) HelperPID() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.proc == nil {
		return 0
	}
	return s.proc.pid
}

// Status returns a live snapshot of the supervisor and helper process.
func (s *Supervisor) Status() StatusSnapshot {
	s.mu.Lock()
	snap := StatusSnapshot{
		ConfigEnabled: s.configEnabled,
		Disabled:      s.disabled,
		Reason:        s.reason,
		DisabledAt:    s.disabledAt,
		FailedStarts:  s.failedStarts,
		SandboxError:  s.sandboxError,
		Restarts:      s.restarts,
		ActiveCalls:   s.activeCalls,
		Limits:        s.limits,
	}
	if s.sandboxError != "" {
		snap.Sandbox = SandboxInfo{Active: false, Error: s.sandboxError}
	}
	proc := s.proc
	s.mu.Unlock()

	if proc != nil {
		snap.HelperRunning = true
		snap.HelperPID = proc.pid
		snap.EngineMode = proc.engineMode
		snap.EngineNote = proc.engineNote
		snap.Sandbox = proc.sandbox
		if stats, ok := ReadProcessStats(proc.pid); ok {
			snap.HelperRSS = stats.RSSBytes
			snap.HelperCPU = stats.CPUTime
			snap.HelperNice = stats.Nice
		}
	}
	return snap
}

// Close shuts down the control socket, cancels any in-flight start or restart
// immediately, stops the watchdog, terminates the helper cleanly, and removes
// temporary socket files.
func (s *Supervisor) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	if s.spawnCancel != nil {
		s.spawnCancel()
	}
	ctrlSrv := s.controlSrv
	ctrlSock := s.controlSock
	ctrlSockDir := s.controlSockDir
	sockDir := s.socketDir
	s.mu.Unlock()

	s.lifeCancel()
	close(s.stopCh)
	<-s.watchdogDone

	// Acquire startMu so any in-flight spawn has exited before we clean up.
	s.startMu.Lock()
	s.mu.Lock()
	proc := s.proc
	s.proc = nil
	s.mu.Unlock()
	s.startMu.Unlock()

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

	if proc != nil {
		shutCtx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		req, _ := http.NewRequestWithContext(shutCtx, http.MethodPost, "http://plugin-helper/shutdown", nil)
		if req != nil {
			if resp, err := proc.client.Do(req); err == nil {
				_ = resp.Body.Close()
			}
		}
		cancel()
		select {
		case <-proc.exited:
		case <-time.After(time.Second):
			killProcessGroup(proc.pid, syscall.SIGKILL)
			<-proc.exited
		}
		if detail := proc.stderr.String(); detail != "" {
			s.logf("[plugins] helper stderr: %s", detail)
		}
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
			return HelperHealth{}, fmt.Errorf("%w: %v", ctx.Err(), lastErr)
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
