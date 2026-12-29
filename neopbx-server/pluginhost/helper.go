package pluginhost

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"runtime/debug"
	"sort"
	"strings"
	"syscall"
	"time"
)

// HelperHealth is returned by the helper's GET /health endpoint.
type HelperHealth struct {
	PID          int      `json:"pid"`
	EngineMode   string   `json:"engine_mode"`
	EngineNote   string   `json:"engine_note,omitempty"`
	Active       int64    `json:"active"`
	Compiled     int      `json:"compiled"`
	WasmPoolUsed uint64   `json:"wasm_pool_used_bytes"`
	RSSBytes     uint64   `json:"rss_bytes"`
	HeapBytes    uint64   `json:"heap_bytes"`
	Nice         int      `json:"nice"`
	UptimeMS     int64    `json:"uptime_ms"`
	EnvKeys      []string `json:"env_keys,omitempty"`
}

type invokeHTTPResponse struct {
	OK     bool          `json:"ok"`
	Result *InvokeResult `json:"result,omitempty"`
	Code   string        `json:"code,omitempty"`
	Error  string        `json:"error,omitempty"`
}

// MaybeHelperMain runs the isolated helper process and exits when the binary
// was invoked with HelperArg as its first argument. Otherwise it returns.
// Call this at the very start of main and in package tests' TestMain, before
// loading any environment files or server configuration.
func MaybeHelperMain() {
	if len(os.Args) > 1 && os.Args[1] == HelperArg {
		os.Exit(helperMain(os.Args[2:]))
	}
}

func helperMain(args []string) int {
	fs := flag.NewFlagSet(HelperArg, flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	socketPath := fs.String("socket", "", "private Unix socket path")
	peerUID := fs.Int("peer-uid", os.Getuid(), "expected server UID")
	peerPID := fs.Int("peer-pid", 0, "expected server PID (0 allows any PID of peer-uid)")
	concurrency := fs.Int("concurrency", DefaultConcurrency(), "maximum concurrent plugins")
	maxModuleBytes := fs.Int("max-module-bytes", DefaultMaxModuleBytes, "maximum Wasm module size in bytes")
	maxPayloadBytes := fs.Int("max-payload-bytes", DefaultMaxPayloadBytes, "maximum payload size in bytes")
	maxMemoryPages := fs.Uint("max-memory-pages", DefaultMaxMemoryPages, "maximum linear memory pages per plugin")
	helperMemBytes := fs.Uint64("helper-memory-bytes", DefaultHelperMemoryBytes, "helper memory ceiling in bytes")
	wasmPoolBytes := fs.Uint64("wasm-pool-bytes", 0, "shared Wasm linear memory pool ceiling in bytes")
	compileTimeoutMS := fs.Int64("compile-timeout-ms", DefaultCompileTimeout.Milliseconds(), "compile timeout in ms")
	compileSlots := fs.Int("compile-slots", DefaultCompileSlots, "concurrent compilations")
	maxCompiled := fs.Int("max-compiled", DefaultMaxCompiled, "compiled module LRU capacity")
	defaultTimeoutMS := fs.Int64("default-timeout-ms", DefaultCallTimeout.Milliseconds(), "default call timeout in ms")
	maxTimeoutMS := fs.Int64("max-timeout-ms", MaxCallTimeout.Milliseconds(), "maximum call timeout in ms")
	nice := fs.Int("nice", DefaultNice, "Unix nice priority delta")
	watchParentPipe := fs.Bool("watch-parent-pipe", false, "exit when inherited fd 3 closes")
	testMDWE := fs.Bool("test-enable-mdwe", false, "enable Linux PR_SET_MDWE before engine init (for tests)")

	if err := fs.Parse(args); err != nil || *socketPath == "" {
		fmt.Fprintln(os.Stderr, "plugin-helper-exec: missing or invalid flags")
		return 2
	}

	if *testMDWE {
		if err := enableMDWE(); err != nil {
			fmt.Fprintf(os.Stderr, "plugin-helper-exec: enable mdwe: %v\n", err)
			return 1
		}
	}

	limits := Limits{
		Concurrency:        *concurrency,
		MaxModuleBytes:     *maxModuleBytes,
		MaxPayloadBytes:    *maxPayloadBytes,
		MaxMemoryPages:     uint32(*maxMemoryPages),
		HelperMemoryBytes:  *helperMemBytes,
		WasmPoolBytes:      *wasmPoolBytes,
		CompileTimeout:     time.Duration(*compileTimeoutMS) * time.Millisecond,
		CompileSlots:       *compileSlots,
		MaxCompiled:        *maxCompiled,
		DefaultCallTimeout: time.Duration(*defaultTimeoutMS) * time.Millisecond,
		MaxCallTimeout:     time.Duration(*maxTimeoutMS) * time.Millisecond,
		Nice:               *nice,
	}.Normalize()

	if err := applyHelperOSLimits(limits.Nice); err != nil {
		fmt.Fprintf(os.Stderr, "plugin-helper-exec: %v\n", err)
		return 1
	}

	_, goHeapLimit := wasmPoolForHelperCeiling(limits.HelperMemoryBytes)
	debug.SetMemoryLimit(int64(goHeapLimit))

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	if *watchParentPipe {
		// FD 3 is the read end of the supervisor's death pipe. When the parent
		// exits or crashes for any reason, Read returns EOF and we exit.
		go func() {
			pipe := os.NewFile(3, "parent-death-pipe")
			if pipe == nil {
				return
			}
			var b [1]byte
			_, _ = pipe.Read(b[:])
			_ = pipe.Close()
			stop()
		}()
	}

	ln, err := listenPrivateUnix(*socketPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "plugin-helper-exec: listen %s: %v\n", *socketPath, err)
		return 1
	}
	defer func() {
		_ = ln.Close()
		_ = os.Remove(*socketPath)
	}()

	eng := NewEngine(ctx, limits)
	defer func() { _ = eng.Close(context.Background()) }()

	started := time.Now()
	maxBody := int64(limits.MaxModuleBytes*4/3 + limits.MaxPayloadBytes*4/3 + 64<<10)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		stats, _ := ReadProcessStats(os.Getpid())
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(HelperHealth{
			PID:          os.Getpid(),
			EngineMode:   eng.EngineMode(),
			EngineNote:   eng.EngineNote(),
			Active:       eng.Active(),
			Compiled:     eng.CompiledCount(),
			WasmPoolUsed: eng.WasmPoolUsed(),
			RSSBytes:     stats.RSSBytes,
			HeapBytes:    ms.HeapAlloc,
			Nice:         stats.Nice,
			UptimeMS:     time.Since(started).Milliseconds(),
			EnvKeys:      currentEnvKeys(),
		})
	})

	mux.HandleFunc("POST /invoke", func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
		if err != nil {
			writeInvokeErr(w, http.StatusBadRequest, CodeInvalidModule, "unreadable request body")
			return
		}
		if int64(len(raw)) > maxBody {
			writeInvokeErr(w, http.StatusRequestEntityTooLarge, CodeModuleTooLarge, "request exceeds size limit")
			return
		}
		var req InvokeRequest
		if err := json.Unmarshal(raw, &req); err != nil {
			writeInvokeErr(w, http.StatusBadRequest, CodeInvalidModule, "invalid request JSON")
			return
		}
		res, err := eng.Invoke(r.Context(), req)
		if errors.Is(err, errCacheMiss) {
			writeInvokeErr(w, http.StatusNotFound, "cache_miss", "module not cached")
			return
		}
		if err != nil {
			var pe *Error
			if errors.As(err, &pe) {
				writeInvokeErr(w, http.StatusOK, pe.Code, pe.Message)
				return
			}
			writeInvokeErr(w, http.StatusOK, CodeInternal, err.Error())
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(invokeHTTPResponse{OK: true, Result: &res})
	})

	mux.HandleFunc("POST /shutdown", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
		go stop()
	})

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()

	err = srv.Serve(strictPeerListener{UnixListener: ln, expectedUID: *peerUID, expectedPID: *peerPID})
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintf(os.Stderr, "plugin-helper-exec: serve: %v\n", err)
		return 1
	}
	return 0
}

func writeInvokeErr(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(invokeHTTPResponse{OK: false, Code: code, Error: msg})
}

func currentEnvKeys() []string {
	env := os.Environ()
	keys := make([]string, 0, len(env))
	for _, entry := range env {
		if k, _, ok := strings.Cut(entry, "="); ok {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	return keys
}

func listenPrivateUnix(path string) (*net.UnixListener, error) {
	_ = os.Remove(path)
	old := syscall.Umask(0o177)
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	syscall.Umask(old)
	if err != nil {
		return nil, err
	}
	_ = os.Chmod(path, 0o600)
	return ln, nil
}

type strictPeerListener struct {
	*net.UnixListener
	expectedUID int
	expectedPID int
}

func (l strictPeerListener) Accept() (net.Conn, error) {
	for {
		c, err := l.AcceptUnix()
		if err != nil {
			return nil, err
		}
		uid, pid, err := peerCreds(c)
		if err == nil && uid == l.expectedUID && (l.expectedPID <= 0 || pid == l.expectedPID) {
			return c, nil
		}
		_ = c.Close()
	}
}
