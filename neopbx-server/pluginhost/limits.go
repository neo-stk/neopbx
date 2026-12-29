// Package pluginhost runs uploaded WebAssembly plugins in an isolated helper
// process started from the server's own binary.
//
// The helper runs at a lower scheduling priority, with a memory ceiling, no
// database access, and no server secrets in its environment. The server talks
// to it over a private Unix domain socket verified with SO_PEERCRED and kills
// and restarts it automatically if it crashes, hangs, or exceeds its memory
// ceiling. A persistent switch and local control socket allow disabling all
// plugins at once even when the console is unreachable, and three consecutive
// failed server starts latch plugins off until an operator re-enables them.
package pluginhost

import (
	"errors"
	"fmt"
	"runtime"
	"time"
)

// HelperArg is the first argument passed to the server's own binary to launch
// the isolated plugin helper process. main and tests' TestMain call
// MaybeHelperMain before loading any environment file or server configuration.
const HelperArg = "plugin-helper-exec"

// WasmPageBytes is the WebAssembly linear memory page size (64 KiB).
const WasmPageBytes = 64 * 1024

// Default resource and lifecycle limits.
const (
	// DefaultMaxConcurrencyCap bounds the default concurrency on large hosts so
	// concurrent instances stay within the helper memory ceiling.
	DefaultMaxConcurrencyCap = 8
	DefaultMaxModuleBytes    = 8 << 20   // 8 MiB
	DefaultMaxPayloadBytes   = 1 << 20   // 1 MiB
	DefaultMaxMemoryPages    = 1024      // 64 MiB per instance
	DefaultHelperMemoryBytes = 256 << 20 // 256 MiB total helper ceiling
	DefaultCompileTimeout    = 2 * time.Second
	DefaultCompileSlots      = 1
	DefaultMaxCompiled       = 32
	DefaultCallTimeout       = 1 * time.Second
	MaxCallTimeout           = 10 * time.Second
	DefaultNice              = 10
	DefaultHealthInterval    = 500 * time.Millisecond
	DefaultHealthTimeout     = 2 * time.Second
	DefaultStartTimeout      = 5 * time.Second
	DefaultBackoffMin        = 100 * time.Millisecond
	DefaultBackoffMax        = 5 * time.Second
)

// Error codes returned across the helper RPC boundary.
const (
	CodeTimeout          = "timeout"
	CodeCompileTimeout   = "compile_timeout"
	CodeOOM              = "oom"
	CodeModuleTooLarge   = "module_too_large"
	CodePayloadTooLarge  = "payload_too_large"
	CodeConcurrencyLimit = "concurrency_limit"
	CodeInvalidModule    = "invalid_module"
	CodeTrap             = "trap"
	CodeInternal         = "internal"
)

// Sentinel errors returned by Supervisor and Engine operations.
var (
	ErrDisabled          = errors.New("plugins are disabled")
	ErrHelperUnavailable = errors.New("plugin helper is unavailable")
	ErrTimeout           = errors.New("plugin execution timed out")
	ErrCompileTimeout    = errors.New("plugin compilation timed out")
	ErrOOM               = errors.New("plugin exceeded memory limit")
	ErrModuleTooLarge    = errors.New("plugin module exceeds size limit")
	ErrPayloadTooLarge   = errors.New("plugin payload exceeds size limit")
	ErrConcurrencyLimit  = errors.New("plugin concurrency limit reached")
	ErrInvalidModule     = errors.New("plugin module is invalid")
	ErrTrap              = errors.New("plugin trapped during execution")
)

// Error is a structured error returned by a plugin invocation.
type Error struct {
	Code    string
	Message string
	Cause   error
}

func (e *Error) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("plugin %s: %s", e.Code, e.Message)
	}
	return "plugin " + e.Code
}

func (e *Error) Unwrap() error { return e.Cause }

func sentinelForCode(code string) error {
	switch code {
	case CodeTimeout:
		return ErrTimeout
	case CodeCompileTimeout:
		return ErrCompileTimeout
	case CodeOOM:
		return ErrOOM
	case CodeModuleTooLarge:
		return ErrModuleTooLarge
	case CodePayloadTooLarge:
		return ErrPayloadTooLarge
	case CodeConcurrencyLimit:
		return ErrConcurrencyLimit
	case CodeInvalidModule:
		return ErrInvalidModule
	case CodeTrap:
		return ErrTrap
	default:
		return ErrHelperUnavailable
	}
}

// DefaultConcurrencyFor returns the default plugin concurrency for a machine
// with cpus processors: at most half of its processors, at least two, capped at
// DefaultMaxConcurrencyCap.
func DefaultConcurrencyFor(cpus int) int {
	n := cpus / 2
	if n < 2 {
		n = 2
	}
	if n > DefaultMaxConcurrencyCap {
		n = DefaultMaxConcurrencyCap
	}
	return n
}

// DefaultConcurrency returns the default plugin concurrency for this machine.
func DefaultConcurrency() int {
	cpus := runtime.NumCPU()
	if p := runtime.GOMAXPROCS(0); p > 0 && p < cpus {
		cpus = p
	}
	return DefaultConcurrencyFor(cpus)
}

// Limits configures the resource ceilings for the helper process and each
// plugin invocation. Zero fields take their defaults via Normalize.
type Limits struct {
	// Concurrency is the maximum number of plugins executing at once.
	Concurrency int `json:"concurrency"`
	// MaxModuleBytes is the largest WebAssembly module accepted.
	MaxModuleBytes int `json:"max_module_bytes"`
	// MaxPayloadBytes is the largest input or output payload accepted.
	MaxPayloadBytes int `json:"max_payload_bytes"`
	// MaxMemoryPages caps linear memory per plugin instance (64 KiB pages).
	MaxMemoryPages uint32 `json:"max_memory_pages"`
	// HelperMemoryBytes is the total memory ceiling for the helper process.
	HelperMemoryBytes uint64 `json:"helper_memory_bytes"`
	// CompileTimeout bounds Wasm compilation before execution starts.
	CompileTimeout time.Duration `json:"compile_timeout"`
	// CompileSlots bounds concurrent Wasm compilations in the helper.
	CompileSlots int `json:"compile_slots"`
	// MaxCompiled is the maximum number of compiled modules kept cached.
	MaxCompiled int `json:"max_compiled"`
	// DefaultCallTimeout is used when an invocation specifies no timeout.
	DefaultCallTimeout time.Duration `json:"default_call_timeout"`
	// MaxCallTimeout is the hard upper bound on per-invocation timeouts.
	MaxCallTimeout time.Duration `json:"max_call_timeout"`
	// Nice is the Unix scheduling priority delta applied to the helper (0..19).
	Nice int `json:"nice"`
	// HealthInterval is how often the supervisor probes the helper and checks RSS.
	HealthInterval time.Duration `json:"health_interval"`
	// HealthTimeout is how long a health probe may take before the helper is killed.
	HealthTimeout time.Duration `json:"health_timeout"`
	// StartTimeout is how long the supervisor waits for a newly started helper.
	StartTimeout time.Duration `json:"start_timeout"`
	// BackoffMin and BackoffMax bound restart backoff after unexpected exits.
	BackoffMin time.Duration `json:"backoff_min"`
	BackoffMax time.Duration `json:"backoff_max"`
}

// DefaultLimits returns the machine-derived default limits.
func DefaultLimits() Limits {
	return Limits{}.Normalize()
}

// Normalize fills zero fields with safe defaults and clamps invalid values.
func (l Limits) Normalize() Limits {
	if l.Concurrency <= 0 {
		l.Concurrency = DefaultConcurrency()
	}
	if l.MaxModuleBytes <= 0 {
		l.MaxModuleBytes = DefaultMaxModuleBytes
	}
	if l.MaxPayloadBytes <= 0 {
		l.MaxPayloadBytes = DefaultMaxPayloadBytes
	}
	if l.MaxMemoryPages == 0 {
		l.MaxMemoryPages = DefaultMaxMemoryPages
	}
	if l.HelperMemoryBytes == 0 {
		l.HelperMemoryBytes = DefaultHelperMemoryBytes
	}
	if l.CompileTimeout <= 0 {
		l.CompileTimeout = DefaultCompileTimeout
	}
	if l.CompileSlots <= 0 {
		l.CompileSlots = DefaultCompileSlots
	}
	if l.MaxCompiled <= 0 {
		l.MaxCompiled = DefaultMaxCompiled
	}
	if l.DefaultCallTimeout <= 0 {
		l.DefaultCallTimeout = DefaultCallTimeout
	}
	if l.MaxCallTimeout <= 0 {
		l.MaxCallTimeout = MaxCallTimeout
	}
	if l.DefaultCallTimeout > l.MaxCallTimeout {
		l.DefaultCallTimeout = l.MaxCallTimeout
	}
	if l.Nice <= 0 {
		l.Nice = DefaultNice
	}
	if l.Nice > 19 {
		l.Nice = 19
	}
	if l.HealthInterval <= 0 {
		l.HealthInterval = DefaultHealthInterval
	}
	if l.HealthTimeout <= 0 {
		l.HealthTimeout = DefaultHealthTimeout
	}
	if l.StartTimeout <= 0 {
		l.StartTimeout = DefaultStartTimeout
	}
	if l.BackoffMin <= 0 {
		l.BackoffMin = DefaultBackoffMin
	}
	if l.BackoffMax <= 0 {
		l.BackoffMax = DefaultBackoffMax
	}
	if l.BackoffMin > l.BackoffMax {
		l.BackoffMin = l.BackoffMax
	}
	return l
}
