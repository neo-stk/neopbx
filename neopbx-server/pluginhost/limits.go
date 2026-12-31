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
	// DefaultMaxConcurrencyCap bounds default concurrency on large hosts so
	// concurrent instances stay within the helper memory ceiling.
	DefaultMaxConcurrencyCap = 8
	DefaultMaxModuleBytes    = 8 << 20   // 8 MiB
	DefaultMaxPayloadBytes   = 1 << 20   // 1 MiB
	DefaultMaxMemoryPages    = 1024      // 64 MiB per instance on >= 2 GiB hosts
	MinMaxMemoryPages        = 256       // 16 MiB minimum per-instance ceiling
	MinHelperMemoryBytes     = 64 << 20  // 64 MiB minimum helper ceiling
	DefaultHelperMemoryBytes = 256 << 20 // 256 MiB helper ceiling on >= 2 GiB hosts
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
	DefaultIdleTimeout       = 5 * time.Minute
	DefaultMaxHoldDuration   = 15 * time.Minute
	DefaultMaxHoldsPerPlugin = 32
	DefaultMaxQueuedCalls    = 100
	DefaultFaultWindow       = time.Hour
	DefaultLookupTimeout     = 750 * time.Millisecond
	DefaultMaxHelpersCap     = 8
)

// Error codes returned across the helper RPC boundary.
const (
	CodeTimeout          = "timeout"
	CodeCompileTimeout   = "compile_timeout"
	CodeOOM              = "oom"
	CodeModuleTooLarge   = "module_too_large"
	CodePayloadTooLarge  = "payload_too_large"
	CodeConcurrencyLimit = "concurrency_limit"
	CodeHelperCapacity   = "helper_capacity"
	CodePluginDisabled   = "plugin_disabled"
	CodeInvalidModule    = "invalid_module"
	CodeTrap             = "trap"
	CodeInternal         = "internal"
)

// Sentinel errors returned by Supervisor and Engine operations.
var (
	ErrDisabled          = errors.New("plugins are disabled")
	ErrPluginDisabled    = errors.New("plugin is disabled after failed starts")
	ErrHelperUnavailable = errors.New("plugin helper is unavailable")
	ErrHelperCapacity    = errors.New("plugin memory limit reached; all active plugin helpers are busy")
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
	case CodeHelperCapacity:
		return ErrHelperCapacity
	case CodePluginDisabled:
		return ErrPluginDisabled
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

// wasmPoolForHelperCeiling derives the synchronous Wasm linear-memory pool cap
// and Go heap reserve from the total helper memory ceiling so combined Wasm
// mmap pages plus Go runtime overhead stay strictly below helperCeiling.
func wasmPoolForHelperCeiling(helperCeiling uint64) (poolBytes, goHeapLimit uint64) {
	switch {
	case helperCeiling <= 64<<20:
		// 512 MiB host: 32 MiB Wasm pool + 20 MiB Go heap soft limit <= 64 MiB.
		return 32 << 20, 20 << 20
	case helperCeiling <= 96<<20:
		// 1 GiB / 1-core host: 48 MiB Wasm pool + 28 MiB Go heap soft limit <= 96 MiB.
		return 48 << 20, 28 << 20
	case helperCeiling <= 128<<20:
		// 1 GiB / multi-core host: 64 MiB Wasm pool + 36 MiB Go heap soft limit <= 128 MiB.
		return 64 << 20, 36 << 20
	default:
		// Reserve 64 MiB for Go runtime, wazero code cache, and IPC buffers;
		// cap Go heap softly at 48 MiB so total RSS stays below helperCeiling.
		pool := helperCeiling - (64 << 20)
		return pool, 48 << 20
	}
}

// perInstancePagesForPool computes the default per-instance Wasm linear memory
// ceiling for a given combined pool size: 64 MiB on 2+ GiB hosts, 32 MiB on
// 1 GiB multi-core hosts, 16 MiB on 1 GiB 1-core and 512 MiB hosts, rounded
// down to 16 MiB multiples so at least two concurrent instances fit in the pool.
func perInstancePagesForPool(poolBytes uint64) uint32 {
	perInstBytes := uint64(DefaultMaxMemoryPages) * WasmPageBytes
	if halfPool := poolBytes / 2; halfPool < perInstBytes {
		const step = 16 << 20
		perInstBytes = (halfPool / step) * step
		if perInstBytes < MinMaxMemoryPages*WasmPageBytes {
			perInstBytes = MinMaxMemoryPages * WasmPageBytes
		}
	}
	if perInstBytes > poolBytes && poolBytes >= WasmPageBytes {
		perInstBytes = poolBytes
	}
	return uint32(perInstBytes / WasmPageBytes)
}

// DefaultLimitsFor returns machine-sized limits for a host or container with
// cpus processors and totalMemBytes of RAM (0 uses DefaultHelperMemoryBytes).
//
// Sizing examples:
//   - 1 GiB host (1 CPU): 96 MiB helper ceiling, 48 MiB combined Wasm pool,
//     16 MiB per instance, concurrency 2.
//   - 1 GiB host (2+ CPUs): 128 MiB helper ceiling, 64 MiB combined Wasm pool,
//     32 MiB per instance, concurrency 2.
//   - 2 GiB+ host (8 CPUs): 256 MiB helper ceiling, 192 MiB combined Wasm pool,
//     64 MiB per instance, concurrency 4.
//   - 24-CPU host: 256 MiB helper ceiling, 192 MiB combined Wasm pool, 64 MiB
//     per instance, concurrency 8.
func DefaultLimitsFor(cpus int, totalMemBytes uint64) Limits {
	helperMem := uint64(DefaultHelperMemoryBytes)
	if totalMemBytes > 0 {
		share := totalMemBytes / 8 // 12.5% of machine/container memory
		if cpus <= 1 && totalMemBytes <= 1<<30 && share > 96<<20 {
			share = 96 << 20
		}
		if share < MinHelperMemoryBytes {
			share = MinHelperMemoryBytes
		}
		if share > DefaultHelperMemoryBytes {
			share = DefaultHelperMemoryBytes
		}
		helperMem = share
	}
	poolBytes, _ := wasmPoolForHelperCeiling(helperMem)
	maxPages := perInstancePagesForPool(poolBytes)
	perInstBytes := uint64(maxPages) * WasmPageBytes

	conc := DefaultConcurrencyFor(cpus)
	// On small-RAM hosts keep concurrency bounded by the memory pool as well.
	if memSlots := int(poolBytes / perInstBytes); memSlots >= 2 && totalMemBytes > 0 && totalMemBytes < 2<<30 && conc > memSlots {
		conc = memSlots
	}

	totalMem, maxHelpers := defaultPoolBudget(totalMemBytes, helperMem)

	return Limits{
		Concurrency:       conc,
		MaxMemoryPages:    maxPages,
		HelperMemoryBytes: helperMem,
		WasmPoolBytes:     poolBytes,
		TotalMemoryBytes:  totalMem,
		MaxHelpers:        maxHelpers,
		IdleTimeout:       DefaultIdleTimeout,
	}.Normalize()
}

// defaultPoolBudget sizes the combined memory ceiling and maximum count of
// simultaneously running per-plugin helpers from machine/container RAM so
// multiple plugins can never starve calls on small servers.
func defaultPoolBudget(totalMemBytes, perHelper uint64) (totalBudget uint64, maxHelpers int) {
	if perHelper == 0 {
		perHelper = DefaultHelperMemoryBytes
	}
	if totalMemBytes == 0 {
		return 4 * perHelper, 4
	}
	switch {
	case totalMemBytes <= 1536<<20: // <= 1.5 GiB (1 GB servers)
		maxHelpers = 2
		totalBudget = 2 * perHelper
	case totalMemBytes <= 3<<30: // 2 GB servers
		maxHelpers = 4
		totalBudget = 4 * perHelper
	case totalMemBytes <= 6<<30: // 4 GB servers
		maxHelpers = 6
		totalBudget = 6 * perHelper
	default:
		maxHelpers = DefaultMaxHelpersCap
		// Cap total helper budget at 25% of host RAM or 2 GiB, whichever is smaller.
		totalBudget = totalMemBytes / 4
		if totalBudget > 2<<30 {
			totalBudget = 2 << 30
		}
		if capByMem := int(totalBudget / perHelper); capByMem < maxHelpers {
			maxHelpers = capByMem
		}
	}
	if maxHelpers < 1 {
		maxHelpers = 1
	}
	if totalBudget < perHelper {
		totalBudget = perHelper
	}
	return totalBudget, maxHelpers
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
	// HelperMemoryBytes is the total memory ceiling for one helper process.
	HelperMemoryBytes uint64 `json:"helper_memory_bytes"`
	// WasmPoolBytes is the synchronous byte ceiling shared across all
	// concurrent Wasm linear memories in one helper process.
	WasmPoolBytes uint64 `json:"wasm_pool_bytes"`
	// TotalMemoryBytes is the combined memory ceiling across all running
	// per-plugin helpers on this server.
	TotalMemoryBytes uint64 `json:"total_memory_bytes"`
	// MaxHelpers caps how many per-plugin helper processes may run at once.
	MaxHelpers int `json:"max_helpers"`
	// IdleTimeout stops an idle plugin helper after this duration with no
	// active calls or open keep-alive holds.
	IdleTimeout time.Duration `json:"idle_timeout"`
	// MaxHoldDuration caps how long a single keep-alive hold on a plugin helper
	// stays active before expiring automatically.
	MaxHoldDuration time.Duration `json:"max_hold_duration"`
	// MaxHoldsPerPlugin caps how many concurrent holds may be tracked on a
	// single plugin at once.
	MaxHoldsPerPlugin int `json:"max_holds_per_plugin"`
	// MaxQueuedCalls caps how many invocations may wait for an execution slot
	// on one plugin before excess callers get concurrency_limit immediately.
	MaxQueuedCalls int `json:"max_queued_calls"`
	// FaultWindow is the sliding time window over which runtime and bridge
	// faults accumulate toward a plugin's auto-disable threshold.
	FaultWindow time.Duration `json:"fault_window"`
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

// DefaultLimits returns the machine-derived default limits for this host.
func DefaultLimits() Limits {
	cpus := runtime.NumCPU()
	if p := runtime.GOMAXPROCS(0); p > 0 && p < cpus {
		cpus = p
	}
	return DefaultLimitsFor(cpus, ReadSystemMemoryBytes())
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
	if l.HelperMemoryBytes == 0 {
		l.HelperMemoryBytes = DefaultLimits().HelperMemoryBytes
	}
	if l.WasmPoolBytes == 0 {
		l.WasmPoolBytes, _ = wasmPoolForHelperCeiling(l.HelperMemoryBytes)
	}
	if l.WasmPoolBytes > l.HelperMemoryBytes {
		l.WasmPoolBytes = l.HelperMemoryBytes
	}
	if l.MaxMemoryPages == 0 {
		l.MaxMemoryPages = perInstancePagesForPool(l.WasmPoolBytes)
	}
	// Never let a single instance exceed the combined pool.
	if maxPoolPages := uint32(l.WasmPoolBytes / WasmPageBytes); maxPoolPages > 0 && l.MaxMemoryPages > maxPoolPages {
		l.MaxMemoryPages = maxPoolPages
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
	if l.TotalMemoryBytes == 0 {
		l.TotalMemoryBytes, _ = defaultPoolBudget(ReadSystemMemoryBytes(), l.HelperMemoryBytes)
	}
	if l.TotalMemoryBytes < l.HelperMemoryBytes {
		l.TotalMemoryBytes = l.HelperMemoryBytes
	}
	if l.MaxHelpers <= 0 {
		_, l.MaxHelpers = defaultPoolBudget(ReadSystemMemoryBytes(), l.HelperMemoryBytes)
		if capByMem := int(l.TotalMemoryBytes / l.HelperMemoryBytes); capByMem > 0 && capByMem < l.MaxHelpers {
			l.MaxHelpers = capByMem
		}
	}
	if l.MaxHelpers < 1 {
		l.MaxHelpers = 1
	}
	if l.IdleTimeout == 0 {
		l.IdleTimeout = DefaultIdleTimeout
	}
	if l.MaxHoldDuration <= 0 {
		l.MaxHoldDuration = DefaultMaxHoldDuration
	}
	if l.MaxHoldsPerPlugin <= 0 {
		l.MaxHoldsPerPlugin = DefaultMaxHoldsPerPlugin
	}
	if l.MaxQueuedCalls <= 0 {
		l.MaxQueuedCalls = DefaultMaxQueuedCalls
	}
	if l.FaultWindow <= 0 {
		l.FaultWindow = DefaultFaultWindow
	}
	return l
}
