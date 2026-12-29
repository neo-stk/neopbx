package pluginhost

import (
	"container/list"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"
)

// Execution engine modes reported in HelperHealth and StatusSnapshot.
const (
	EngineModeCompiler    = "compiler"
	EngineModeInterpreter = "interpreter"
)

// InvokeRequest describes one isolated plugin execution.
type InvokeRequest struct {
	// ModuleID is the optional lowercase SHA-256 hex digest of Wasm. When Wasm
	// is omitted, the helper looks up a previously compiled module by ModuleID.
	ModuleID string `json:"module_id,omitempty"`
	// Wasm is the raw WebAssembly binary.
	Wasm []byte `json:"wasm,omitempty"`
	// Function is the exported Wasm function to call (defaults to "run").
	Function string `json:"function,omitempty"`
	// Input is an optional payload passed to functions taking (ptr, len) -> i64.
	Input []byte `json:"input,omitempty"`
	// Timeout overrides DefaultCallTimeout up to MaxCallTimeout.
	Timeout time.Duration `json:"timeout_ns,omitempty"`
	// MaxMemoryPages optionally lowers the per-call memory limit below
	// Limits.MaxMemoryPages (64 KiB pages). Values above the ceiling are clamped.
	MaxMemoryPages uint32 `json:"max_memory_pages,omitempty"`
}

// InvokeResult holds the output and accounting for one execution.
type InvokeResult struct {
	ModuleID    string        `json:"module_id"`
	ExitCode    int32         `json:"exit_code,omitempty"`
	Output      []byte        `json:"output,omitempty"`
	Duration    time.Duration `json:"duration_ns"`
	MemoryBytes uint64        `json:"memory_bytes"`
}

type cachedModule struct {
	id  string
	mod wazero.CompiledModule
}

// Engine executes WebAssembly modules inside the helper process under strict
// concurrency, compile-time, execution-time, and memory limits.
type Engine struct {
	limits     Limits
	engineMode string
	engineNote string
	rt         wazero.Runtime
	memPool    *memoryPool
	execSem    chan struct{}
	compileSem chan struct{}

	cacheMu    sync.Mutex
	cacheOrder *list.List
	cacheMap   map[string]*list.Element

	active atomic.Int64
	closed atomic.Bool
}

// NewEngine creates a new wazero-backed execution engine enforcing limits.
// It deliberately selects the compiler or interpreter based on whether
// executable anonymous memory is permitted (for example under systemd's
// MemoryDenyWriteExecute=yes), recording the choice and reason.
func NewEngine(ctx context.Context, limits Limits) *Engine {
	return NewEngineWithMode(ctx, limits, "auto")
}

// NewEngineWithMode creates an Engine with an explicit mode ("auto",
// "compiler", or "interpreter").
func NewEngineWithMode(ctx context.Context, limits Limits, requestedMode string) *Engine {
	limits = limits.Normalize()
	mode, note := selectEngineMode(requestedMode)
	rt := newRuntime(ctx, mode, limits.MaxMemoryPages)
	perInstBytes := uint64(limits.MaxMemoryPages) * WasmPageBytes
	return &Engine{
		limits:     limits,
		engineMode: mode,
		engineNote: note,
		rt:         rt,
		memPool:    newMemoryPool(limits.WasmPoolBytes, perInstBytes),
		execSem:    make(chan struct{}, limits.Concurrency),
		compileSem: make(chan struct{}, limits.CompileSlots),
		cacheOrder: list.New(),
		cacheMap:   make(map[string]*list.Element),
	}
}

func selectEngineMode(requested string) (mode, note string) {
	switch strings.ToLower(strings.TrimSpace(requested)) {
	case EngineModeInterpreter:
		return EngineModeInterpreter, "interpreter mode selected explicitly"
	case EngineModeCompiler:
		if err := probeExecutableMemory(); err != nil {
			return EngineModeInterpreter, fmt.Sprintf("interpreter mode chosen because %v", err)
		}
		return EngineModeCompiler, ""
	default:
		if err := probeExecutableMemory(); err != nil {
			return EngineModeInterpreter, fmt.Sprintf("interpreter mode chosen because %v", err)
		}
		return EngineModeCompiler, ""
	}
}

func newRuntime(ctx context.Context, mode string, maxMemoryPages uint32) wazero.Runtime {
	var cfg wazero.RuntimeConfig
	if mode == EngineModeInterpreter {
		cfg = wazero.NewRuntimeConfigInterpreter()
	} else {
		cfg = wazero.NewRuntimeConfigCompiler()
	}
	cfg = cfg.
		WithCoreFeatures(api.CoreFeaturesV2).
		WithCloseOnContextDone(true).
		WithMemoryLimitPages(maxMemoryPages).
		WithMemoryCapacityFromMax(false)
	return wazero.NewRuntimeWithConfig(ctx, cfg)
}

// EngineMode returns "compiler" or "interpreter".
func (e *Engine) EngineMode() string { return e.engineMode }

// EngineNote explains why the interpreter fallback was selected, or "" when
// running in compiler mode.
func (e *Engine) EngineNote() string { return e.engineNote }

// Active returns the number of currently executing plugin invocations.
func (e *Engine) Active() int64 { return e.active.Load() }

// WasmPoolUsed returns the bytes currently committed across all Wasm instances.
func (e *Engine) WasmPoolUsed() uint64 { return e.memPool.UsedBytes() }

// CompiledCount returns the number of compiled modules held in the LRU cache.
func (e *Engine) CompiledCount() int {
	e.cacheMu.Lock()
	defer e.cacheMu.Unlock()
	return len(e.cacheMap)
}

// Close shuts down the wazero runtime and frees all compiled modules.
func (e *Engine) Close(ctx context.Context) error {
	if !e.closed.CompareAndSwap(false, true) {
		return nil
	}
	e.cacheMu.Lock()
	for el := e.cacheOrder.Front(); el != nil; el = el.Next() {
		cm := el.Value.(*cachedModule)
		_ = cm.mod.Close(ctx)
	}
	e.cacheOrder.Init()
	clear(e.cacheMap)
	e.cacheMu.Unlock()
	return e.rt.Close(ctx)
}

// errCacheMiss signals to the HTTP handler that ModuleID was not cached.
var errCacheMiss = errors.New("compiled module not cached")

// scopedAllocator tracks allocations made during one InstantiateModule call so
// any failed initialization never leaks an mmap reservation.
type scopedAllocator struct {
	pool  *memoryPool
	mu    sync.Mutex
	alloc []experimental.LinearMemory
}

func (a *scopedAllocator) Allocate(cap, max uint64) experimental.LinearMemory {
	lm := a.pool.Allocate(cap, max)
	a.mu.Lock()
	a.alloc = append(a.alloc, lm)
	a.mu.Unlock()
	return lm
}

func (a *scopedAllocator) freeAll() {
	a.mu.Lock()
	items := a.alloc
	a.alloc = nil
	a.mu.Unlock()
	for _, lm := range items {
		lm.Free()
	}
}

// Invoke compiles (if needed) and runs one WebAssembly invocation.
func (e *Engine) Invoke(ctx context.Context, req InvokeRequest) (InvokeResult, error) {
	if e.closed.Load() {
		return InvokeResult{}, &Error{Code: CodeInternal, Message: "engine closed", Cause: ErrHelperUnavailable}
	}
	if len(req.Wasm) > e.limits.MaxModuleBytes {
		return InvokeResult{}, &Error{
			Code:    CodeModuleTooLarge,
			Message: fmt.Sprintf("module is %d bytes, max %d", len(req.Wasm), e.limits.MaxModuleBytes),
			Cause:   ErrModuleTooLarge,
		}
	}
	if len(req.Input) > e.limits.MaxPayloadBytes {
		return InvokeResult{}, &Error{
			Code:    CodePayloadTooLarge,
			Message: fmt.Sprintf("input is %d bytes, max %d", len(req.Input), e.limits.MaxPayloadBytes),
			Cause:   ErrPayloadTooLarge,
		}
	}
	fnName := req.Function
	if fnName == "" {
		fnName = "run"
	}
	timeout := req.Timeout
	if timeout <= 0 {
		timeout = e.limits.DefaultCallTimeout
	}
	if timeout > e.limits.MaxCallTimeout {
		timeout = e.limits.MaxCallTimeout
	}

	// Enforce concurrency limit without unbounded queueing so callers fall back immediately.
	select {
	case e.execSem <- struct{}{}:
		defer func() { <-e.execSem }()
	default:
		return InvokeResult{}, &Error{
			Code:    CodeConcurrencyLimit,
			Message: fmt.Sprintf("concurrency limit %d reached", e.limits.Concurrency),
			Cause:   ErrConcurrencyLimit,
		}
	}
	e.active.Add(1)
	defer e.active.Add(-1)

	useCustomPages := req.MaxMemoryPages > 0 && req.MaxMemoryPages < e.limits.MaxMemoryPages
	var (
		modID     string
		compiled  wazero.CompiledModule
		rt        = e.rt
		ephemeral wazero.Runtime
		err       error
	)

	if useCustomPages {
		if len(req.Wasm) == 0 {
			return InvokeResult{}, errCacheMiss
		}
		sum := sha256.Sum256(req.Wasm)
		modID = hex.EncodeToString(sum[:])
		ephemeral = newRuntime(context.Background(), e.engineMode, req.MaxMemoryPages)
		defer func() { _ = ephemeral.Close(context.Background()) }()
		rt = ephemeral
		compiled, err = e.compileBounded(ctx, rt, req.Wasm)
		if err != nil {
			return InvokeResult{}, err
		}
		defer func() { _ = compiled.Close(context.Background()) }()
	} else {
		modID, compiled, err = e.getOrCompile(ctx, req.ModuleID, req.Wasm)
		if err != nil {
			return InvokeResult{}, err
		}
	}

	if err := validateNoHostImports(compiled); err != nil {
		return InvokeResult{}, err
	}

	// Pre-check minimum exported memory against available pool capacity before
	// InstantiateModule so a saturated pool returns ErrOOM cleanly.
	var minMemBytes uint64
	for _, mdef := range compiled.ExportedMemories() {
		minMemBytes += uint64(mdef.Min()) * WasmPageBytes
	}
	if minMemBytes > 0 && e.memPool.UsedBytes()+minMemBytes > e.memPool.limitBytes {
		return InvokeResult{}, &Error{
			Code:    CodeOOM,
			Message: "helper memory pool ceiling reached",
			Cause:   ErrOOM,
		}
	}

	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	scoped := &scopedAllocator{pool: e.memPool}
	allocCtx := experimental.WithMemoryAllocator(callCtx, scoped)

	started := time.Now()
	modCfg := wazero.NewModuleConfig().WithName("")
	inst, err := instantiateSafely(allocCtx, rt, compiled, modCfg, scoped)
	if err != nil {
		return InvokeResult{}, classifyExecError(callCtx, err)
	}
	var peakMem uint64
	defer func() {
		if mem := inst.ExportedMemory("memory"); mem != nil {
			if sz := uint64(mem.Size()); sz > peakMem {
				peakMem = sz
			}
		}
		_ = inst.Close(context.Background())
		scoped.freeAll()
	}()

	fn := inst.ExportedFunction(fnName)
	if fn == nil {
		return InvokeResult{}, &Error{
			Code:    CodeInvalidModule,
			Message: fmt.Sprintf("exported function %q not found", fnName),
			Cause:   ErrInvalidModule,
		}
	}

	def := fn.Definition()
	params := def.ParamTypes()
	results := def.ResultTypes()

	res := InvokeResult{ModuleID: modID}

	switch {
	case len(params) == 0 && (len(results) == 0 || (len(results) == 1 && results[0] == api.ValueTypeI32)):
		if len(req.Input) > 0 {
			return InvokeResult{}, &Error{
				Code:    CodeInvalidModule,
				Message: fmt.Sprintf("function %q accepts no input payload", fnName),
				Cause:   ErrInvalidModule,
			}
		}
		vals, callErr := fn.Call(callCtx)
		if mem := inst.ExportedMemory("memory"); mem != nil {
			peakMem = uint64(mem.Size())
		}
		if callErr != nil {
			return InvokeResult{}, classifyExecError(callCtx, callErr)
		}
		if len(vals) == 1 {
			res.ExitCode = int32(vals[0])
		}

	case len(params) == 2 && params[0] == api.ValueTypeI32 && params[1] == api.ValueTypeI32 &&
		len(results) == 1 && results[0] == api.ValueTypeI64:
		out, callErr := e.callWithPayload(callCtx, inst, fn, req.Input)
		if mem := inst.ExportedMemory("memory"); mem != nil {
			peakMem = uint64(mem.Size())
		}
		if callErr != nil {
			return InvokeResult{}, callErr
		}
		res.Output = out

	default:
		return InvokeResult{}, &Error{
			Code:    CodeInvalidModule,
			Message: fmt.Sprintf("unsupported signature for function %q", fnName),
			Cause:   ErrInvalidModule,
		}
	}

	res.Duration = time.Since(started)
	res.MemoryBytes = peakMem
	return res, nil
}

// instantiateSafely wraps rt.InstantiateModule so that if a custom
// MemoryAllocator denies an initial allocation (for example when the shared
// pool fills concurrently between pre-check and allocation), wazero's bounds
// check panic is converted into ErrOOM and all mappings are freed.
func instantiateSafely(ctx context.Context, rt wazero.Runtime, compiled wazero.CompiledModule, cfg wazero.ModuleConfig, scoped *scopedAllocator) (inst api.Module, err error) {
	defer func() {
		if r := recover(); r != nil {
			scoped.freeAll()
			err = &Error{
				Code:    CodeOOM,
				Message: "helper memory pool ceiling reached during instantiation",
				Cause:   ErrOOM,
			}
		}
	}()
	inst, err = rt.InstantiateModule(ctx, compiled, cfg)
	if err != nil {
		scoped.freeAll()
	}
	return inst, err
}

func (e *Engine) callWithPayload(ctx context.Context, inst api.Module, fn api.Function, input []byte) ([]byte, error) {
	mem := inst.ExportedMemory("memory")
	if mem == nil {
		return nil, &Error{Code: CodeInvalidModule, Message: "module exports no memory", Cause: ErrInvalidModule}
	}
	var inPtr uint32
	if len(input) > 0 {
		allocFn := inst.ExportedFunction("alloc")
		if allocFn == nil {
			return nil, &Error{Code: CodeInvalidModule, Message: "module exports no alloc function", Cause: ErrInvalidModule}
		}
		vals, err := allocFn.Call(ctx, uint64(len(input)))
		if err != nil {
			return nil, classifyExecError(ctx, err)
		}
		if len(vals) != 1 {
			return nil, &Error{Code: CodeInvalidModule, Message: "alloc must return i32 pointer", Cause: ErrInvalidModule}
		}
		inPtr = uint32(vals[0])
		if !mem.Write(inPtr, input) {
			return nil, &Error{Code: CodeOOM, Message: "input write out of linear memory bounds", Cause: ErrOOM}
		}
	}
	vals, err := fn.Call(ctx, uint64(inPtr), uint64(len(input)))
	if err != nil {
		return nil, classifyExecError(ctx, err)
	}
	packed := vals[0]
	outPtr := uint32(packed >> 32)
	outLen := uint32(packed & 0xffffffff)
	if int(outLen) > e.limits.MaxPayloadBytes {
		return nil, &Error{
			Code:    CodePayloadTooLarge,
			Message: fmt.Sprintf("output is %d bytes, max %d", outLen, e.limits.MaxPayloadBytes),
			Cause:   ErrPayloadTooLarge,
		}
	}
	if outLen == 0 {
		return nil, nil
	}
	raw, ok := mem.Read(outPtr, outLen)
	if !ok {
		return nil, &Error{Code: CodeTrap, Message: "output slice out of linear memory bounds", Cause: ErrTrap}
	}
	out := make([]byte, len(raw))
	copy(out, raw)
	return out, nil
}

func (e *Engine) getOrCompile(ctx context.Context, modID string, wasm []byte) (string, wazero.CompiledModule, error) {
	if len(wasm) > 0 {
		sum := sha256.Sum256(wasm)
		modID = hex.EncodeToString(sum[:])
	}
	if modID == "" {
		return "", nil, &Error{Code: CodeInvalidModule, Message: "missing wasm bytes and module_id", Cause: ErrInvalidModule}
	}

	e.cacheMu.Lock()
	if el, ok := e.cacheMap[modID]; ok {
		e.cacheOrder.MoveToFront(el)
		cm := el.Value.(*cachedModule)
		e.cacheMu.Unlock()
		return modID, cm.mod, nil
	}
	e.cacheMu.Unlock()

	if len(wasm) == 0 {
		return "", nil, errCacheMiss
	}

	compiled, err := e.compileBounded(ctx, e.rt, wasm)
	if err != nil {
		return "", nil, err
	}

	e.cacheMu.Lock()
	defer e.cacheMu.Unlock()
	if el, ok := e.cacheMap[modID]; ok {
		// Another goroutine compiled the same module while we were compiling.
		_ = compiled.Close(context.Background())
		e.cacheOrder.MoveToFront(el)
		return modID, el.Value.(*cachedModule).mod, nil
	}
	el := e.cacheOrder.PushFront(&cachedModule{id: modID, mod: compiled})
	e.cacheMap[modID] = el
	for len(e.cacheMap) > e.limits.MaxCompiled {
		back := e.cacheOrder.Back()
		if back == nil {
			break
		}
		evicted := back.Value.(*cachedModule)
		e.cacheOrder.Remove(back)
		delete(e.cacheMap, evicted.id)
		_ = evicted.mod.Close(context.Background())
	}
	return modID, compiled, nil
}

func (e *Engine) compileBounded(ctx context.Context, rt wazero.Runtime, wasm []byte) (wazero.CompiledModule, error) {
	compileCtx, cancel := context.WithTimeout(ctx, e.limits.CompileTimeout)
	defer cancel()

	select {
	case e.compileSem <- struct{}{}:
		defer func() { <-e.compileSem }()
	case <-compileCtx.Done():
		return nil, &Error{Code: CodeCompileTimeout, Message: "timed out waiting for compile slot", Cause: ErrCompileTimeout}
	}

	type compileOut struct {
		mod wazero.CompiledModule
		err error
	}
	ch := make(chan compileOut, 1)
	go func() {
		mod, err := rt.CompileModule(compileCtx, wasm)
		ch <- compileOut{mod: mod, err: err}
	}()

	select {
	case out := <-ch:
		if out.err != nil {
			if compileCtx.Err() == context.DeadlineExceeded || errors.Is(out.err, context.DeadlineExceeded) {
				return nil, &Error{Code: CodeCompileTimeout, Message: "compilation exceeded deadline", Cause: ErrCompileTimeout}
			}
			low := strings.ToLower(out.err.Error())
			if strings.Contains(low, "memory") && (strings.Contains(low, "over limit") || strings.Contains(low, "exceed")) {
				return nil, &Error{Code: CodeOOM, Message: out.err.Error(), Cause: ErrOOM}
			}
			return nil, &Error{Code: CodeInvalidModule, Message: out.err.Error(), Cause: ErrInvalidModule}
		}
		return out.mod, nil
	case <-compileCtx.Done():
		return nil, &Error{Code: CodeCompileTimeout, Message: "compilation exceeded deadline", Cause: ErrCompileTimeout}
	}
}

func validateNoHostImports(mod wazero.CompiledModule) error {
	if len(mod.ImportedFunctions()) > 0 || len(mod.ImportedMemories()) > 0 {
		return &Error{
			Code:    CodeInvalidModule,
			Message: "host imports are not allowed in the isolated runtime",
			Cause:   ErrInvalidModule,
		}
	}
	return nil
}

func classifyExecError(callCtx context.Context, err error) error {
	if err == nil {
		return nil
	}
	var pe *Error
	if errors.As(err, &pe) {
		return pe
	}
	if errors.Is(callCtx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
		return &Error{Code: CodeTimeout, Message: "execution exceeded deadline", Cause: ErrTimeout}
	}
	if errors.Is(callCtx.Err(), context.Canceled) || errors.Is(err, context.Canceled) {
		return &Error{Code: CodeTimeout, Message: "execution canceled", Cause: ErrTimeout}
	}
	msg := err.Error()
	low := strings.ToLower(msg)
	if strings.Contains(low, "memory") && (strings.Contains(low, "limit") || strings.Contains(low, "min") || strings.Contains(low, "exceed") || strings.Contains(low, "out of memory")) {
		return &Error{Code: CodeOOM, Message: msg, Cause: ErrOOM}
	}
	return &Error{Code: CodeTrap, Message: msg, Cause: ErrTrap}
}
