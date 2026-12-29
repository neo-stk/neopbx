//go:build pluginhost_measure

package pluginhost

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// TestMeasureHostilePluginsBesideCallEngine measures helper and server memory,
// CPU time, kill/restart latency, and call engine test runtime while hostile
// endless-loop and memory-hog plugins run beside a real call engine test.
//
// Run with:
//
//	go test -c -o /tmp/neopbx-engine.test ./engine
//	PLUGINHOST_MEASURE=1 PLUGINHOST_ENGINE_BIN=/tmp/neopbx-engine.test go test -v -count=1 -run TestMeasureHostilePluginsBesideCallEngine ./pluginhost
func TestMeasureHostilePluginsBesideCallEngine(t *testing.T) {
	if os.Getenv("PLUGINHOST_MEASURE") == "" {
		t.Skip("set PLUGINHOST_MEASURE=1 to run isolation measurements")
	}
	engineBin := os.Getenv("PLUGINHOST_ENGINE_BIN")
	if engineBin == "" {
		t.Fatal("set PLUGINHOST_ENGINE_BIN to a pre-built `go test -c ./engine` binary")
	}

	const enginePattern = `^(TestAnEmergencyCallAnsweredAsTheCallerHangsUpIsAnswered|TestEveryDeviceRingsAndTheFirstAnswerWins|TestCalleeHangingUpEndsTheCall|TestCallerGivesUpWhileRinging)$`

	runEngine := func() (time.Duration, error) {
		start := time.Now()
		cmd := exec.Command(engineBin, "-test.count=20", "-test.run="+enginePattern)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Logf("engine test output:\n%s", string(out))
		}
		return time.Since(start), err
	}

	// 1. Baseline call engine test alone (no helper running).
	baseDur, err := runEngine()
	if err != nil {
		t.Fatalf("baseline engine test failed: %v", err)
	}
	t.Logf("BASELINE call engine (20x 4 tests): %v (cpus=%d, default_concurrency=%d)",
		baseDur.Round(time.Millisecond), runtime.NumCPU(), DefaultConcurrency())

	// Start supervisor with real machine-derived default limits.
	sup := startTestSupervisor(t, SupervisorOptions{
		ConfigEnabled: true,
	})
	limits := sup.Status().Limits
	t.Logf("LIMITS: engine=%s concurrency=%d nice=%d max_memory_pages=%d (%d MiB) wasm_pool=%d MiB helper_memory_ceiling=%d MiB default_timeout=%v",
		sup.Status().EngineMode, limits.Concurrency, limits.Nice, limits.MaxMemoryPages,
		(uint64(limits.MaxMemoryPages)*WasmPageBytes)>>20,
		limits.WasmPoolBytes>>20, limits.HelperMemoryBytes>>20, limits.DefaultCallTimeout)

	samplePeak := func(ctx context.Context, getPID func() int) (peakRSS *atomic.Uint64, totalCPU *atomic.Int64, done chan struct{}) {
		peakRSS = &atomic.Uint64{}
		totalCPU = &atomic.Int64{}
		done = make(chan struct{})
		go func() {
			defer close(done)
			var lastPID int
			var lastCPU time.Duration
			var accum time.Duration
			ticker := time.NewTicker(25 * time.Millisecond)
			defer ticker.Stop()
			for {
				if pid := getPID(); pid > 0 {
					if st, ok := ReadProcessStats(pid); ok {
						for {
							cur := peakRSS.Load()
							if st.RSSBytes <= cur || peakRSS.CompareAndSwap(cur, st.RSSBytes) {
								break
							}
						}
						if pid != lastPID {
							lastPID = pid
							lastCPU = st.CPUTime
						} else if st.CPUTime >= lastCPU {
							accum += st.CPUTime - lastCPU
							lastCPU = st.CPUTime
						}
						totalCPU.Store(int64(accum))
					}
				}
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				}
			}
		}()
		return peakRSS, totalCPU, done
	}

	// 2. Single endless-loop plugin (1s timeout).
	{
		pid := sup.HelperPID()
		beforeHelper, _ := ReadProcessStats(pid)
		beforeSelf, _ := ReadProcessStats(os.Getpid())

		sctx, cancel := context.WithCancel(context.Background())
		peakRSS, _, sdone := samplePeak(sctx, sup.HelperPID)

		t0 := time.Now()
		_, err := sup.Invoke(context.Background(), InvokeRequest{
			Wasm:    wasmEndlessLoop(),
			Timeout: time.Second,
		})
		wall := time.Since(t0)
		cancel()
		<-sdone

		afterHelper, _ := ReadProcessStats(pid)
		afterSelf, _ := ReadProcessStats(os.Getpid())
		if !errors.Is(err, ErrTimeout) {
			t.Fatalf("single endless loop error = %v, want ErrTimeout", err)
		}
		t.Logf("ENDLESS_LOOP (1 instance, 1s timeout): wall=%v helper_cpu=%v helper_peak_rss=%d MiB helper_nice=%d server_cpu=%v server_rss=%d MiB",
			wall.Round(time.Millisecond),
			(afterHelper.CPUTime - beforeHelper.CPUTime).Round(time.Millisecond),
			peakRSS.Load()>>20, afterHelper.Nice,
			(afterSelf.CPUTime - beforeSelf.CPUTime).Round(time.Millisecond),
			afterSelf.RSSBytes>>20)
	}

	// 3. Saturated endless-loop burst (concurrency+2 callers) beside live call engine test.
	{
		sctx, cancel := context.WithCancel(context.Background())
		peakRSS, totalCPU, sdone := samplePeak(sctx, sup.HelperPID)
		beforeSelf, _ := ReadProcessStats(os.Getpid())

		var timeouts, rejected atomic.Int32
		var wg sync.WaitGroup
		loopMod := wasmEndlessLoop()
		// Launch concurrency+2 endless loops while the call engine test runs beside them.
		for range limits.Concurrency + 2 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, ierr := sup.Invoke(context.Background(), InvokeRequest{
					Wasm:    loopMod,
					Timeout: time.Second,
				})
				switch {
				case errors.Is(ierr, ErrTimeout):
					timeouts.Add(1)
				case errors.Is(ierr, ErrConcurrencyLimit):
					rejected.Add(1)
				}
			}()
		}

		// Wait briefly for slots to fill, then run the call engine test beside the storm.
		time.Sleep(100 * time.Millisecond)
		engDur, engErr := runEngine()
		wg.Wait()
		cancel()
		<-sdone
		afterSelf, _ := ReadProcessStats(os.Getpid())
		if engErr != nil {
			t.Fatalf("engine test failed during endless-loop burst: %v", engErr)
		}
		t.Logf("ENDLESS_LOOP_BURST (%d concurrent + 2 overflow beside call engine): timeouts=%d rejected=%d helper_cpu=%v helper_peak_rss=%d MiB server_cpu=%v call_engine=%v (baseline=%v)",
			limits.Concurrency, timeouts.Load(), rejected.Load(),
			time.Duration(totalCPU.Load()).Round(time.Millisecond),
			peakRSS.Load()>>20,
			(afterSelf.CPUTime - beforeSelf.CPUTime).Round(time.Millisecond),
			engDur.Round(time.Millisecond), baseDur.Round(time.Millisecond))
	}

	// 4. Single memory-hog plugin touching every 4 KiB page (1s timeout).
	{
		pid := sup.HelperPID()
		beforeHelper, _ := ReadProcessStats(pid)
		beforeSelf, _ := ReadProcessStats(os.Getpid())

		sctx, cancel := context.WithCancel(context.Background())
		peakRSS, _, sdone := samplePeak(sctx, sup.HelperPID)

		t0 := time.Now()
		_, err := sup.Invoke(context.Background(), InvokeRequest{
			Wasm:    wasmMemoryHogTouch(16, true),
			Timeout: time.Second,
		})
		wall := time.Since(t0)
		cancel()
		<-sdone

		afterHelper, _ := ReadProcessStats(sup.HelperPID())
		afterSelf, _ := ReadProcessStats(os.Getpid())
		if !errors.Is(err, ErrTimeout) {
			t.Fatalf("single memory hog error = %v, want ErrTimeout", err)
		}
		t.Logf("MEMORY_HOG (1 instance, 64 MiB cap, 1s timeout): wall=%v helper_cpu=%v helper_peak_rss=%d MiB server_rss=%d MiB (delta=%d MiB)",
			wall.Round(time.Millisecond),
			(afterHelper.CPUTime - beforeHelper.CPUTime).Round(time.Millisecond),
			peakRSS.Load()>>20, afterSelf.RSSBytes>>20,
			int64(afterSelf.RSSBytes-beforeSelf.RSSBytes)>>20)
	}

	// 5. Concurrent memory-hog burst (trying to allocate concurrency * 64 MiB against 256 MiB ceiling)
	// running beside the call engine test.
	{
		restartsBefore := sup.Status().Restarts
		beforeSelf, _ := ReadProcessStats(os.Getpid())
		sctx, cancel := context.WithCancel(context.Background())
		peakRSS, totalCPU, sdone := samplePeak(sctx, sup.HelperPID)

		var aborted atomic.Int32
		var wg sync.WaitGroup
		hogMod := wasmMemoryHogTouch(16, true)
		for range limits.Concurrency {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, ierr := sup.Invoke(context.Background(), InvokeRequest{
					Wasm:    hogMod,
					Timeout: 2 * time.Second,
				})
				if ierr != nil {
					aborted.Add(1)
				}
			}()
		}
		time.Sleep(100 * time.Millisecond)
		engDur, engErr := runEngine()
		wg.Wait()
		cancel()
		<-sdone
		afterSelf, _ := ReadProcessStats(os.Getpid())
		if engErr != nil {
			t.Fatalf("engine test failed during memory-hog burst: %v", engErr)
		}
		// Wait for helper to be ready again if watchdog restarted it.
		waitUntil(t, 5*time.Second, "helper ready after memory-hog burst", func() bool {
			return sup.HelperPID() != 0
		})
		restartsAfter := sup.Status().Restarts
		t.Logf("MEMORY_HOG_BURST (%d x %d MiB vs %d MiB pool / %d MiB ceiling beside call engine): aborted=%d watchdog_restarts=%d helper_cpu=%v helper_peak_rss=%d MiB server_rss=%d MiB (delta=%d MiB) call_engine=%v (baseline=%v)",
			limits.Concurrency, (uint64(limits.MaxMemoryPages)*WasmPageBytes)>>20,
			limits.WasmPoolBytes>>20, limits.HelperMemoryBytes>>20,
			aborted.Load(), restartsAfter-restartsBefore,
			time.Duration(totalCPU.Load()).Round(time.Millisecond),
			peakRSS.Load()>>20, afterSelf.RSSBytes>>20,
			int64(afterSelf.RSSBytes-beforeSelf.RSSBytes)>>20,
			engDur.Round(time.Millisecond), baseDur.Round(time.Millisecond))
		if peakRSS.Load() > limits.HelperMemoryBytes {
			t.Errorf("helper peak RSS %d MiB exceeded ceiling %d MiB", peakRSS.Load()>>20, limits.HelperMemoryBytes>>20)
		}
	}

	// 5b. Repeat memory-hog burst under simulated 1 GiB server limits (128 MiB ceiling).
	{
		lim1G := DefaultLimitsFor(2, 1<<30)
		sup1G := startTestSupervisor(t, SupervisorOptions{
			ConfigEnabled: true,
			Limits:        lim1G,
		})
		sctx, cancel := context.WithCancel(context.Background())
		peakRSS, totalCPU, sdone := samplePeak(sctx, sup1G.HelperPID)
		var wg sync.WaitGroup
		hogMod := wasmMemoryHogTouch(16, true)
		for range lim1G.Concurrency {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, _ = sup1G.Invoke(context.Background(), InvokeRequest{
					Wasm:    hogMod,
					Timeout: time.Second,
				})
			}()
		}
		wg.Wait()
		cancel()
		<-sdone
		t.Logf("1GIB_SERVER_BURST (conc=%d, %d MiB/inst, %d MiB pool, %d MiB ceiling): helper_cpu=%v helper_peak_rss=%d MiB restarts=%d",
			lim1G.Concurrency, (uint64(lim1G.MaxMemoryPages)*WasmPageBytes)>>20,
			lim1G.WasmPoolBytes>>20, lim1G.HelperMemoryBytes>>20,
			time.Duration(totalCPU.Load()).Round(time.Millisecond),
			peakRSS.Load()>>20, sup1G.Status().Restarts)
		if peakRSS.Load() > lim1G.HelperMemoryBytes {
			t.Errorf("1 GiB helper peak RSS %d MiB exceeded ceiling %d MiB", peakRSS.Load()>>20, lim1G.HelperMemoryBytes>>20)
		}
	}

	// 6. Helper SIGKILL mid-call: measure fallback latency and restart recovery.
	{
		firstPID := sup.HelperPID()
		callDone := make(chan error, 1)
		go func() {
			_, ierr := sup.Invoke(context.Background(), InvokeRequest{
				Wasm:    wasmEndlessLoop(),
				Timeout: 5 * time.Second,
			})
			callDone <- ierr
		}()
		waitUntil(t, 2*time.Second, "active call before SIGKILL", func() bool {
			return sup.Status().ActiveCalls == 1
		})

		killedAt := time.Now()
		killProcessGroup(firstPID, syscall.SIGKILL)
		fallbackErr := <-callDone
		fallbackLatency := time.Since(killedAt)

		waitUntil(t, 5*time.Second, "helper restart after SIGKILL", func() bool {
			pid := sup.HelperPID()
			return pid != 0 && pid != firstPID
		})
		newPID := sup.HelperPID()
		res, okErr := sup.Invoke(context.Background(), InvokeRequest{Wasm: wasmReturn42()})
		recoveryLatency := time.Since(killedAt)
		if !errors.Is(fallbackErr, ErrHelperUnavailable) || okErr != nil || res.ExitCode != 42 {
			t.Fatalf("kill/restart check failed: fallbackErr=%v okErr=%v res=%+v", fallbackErr, okErr, res)
		}
		t.Logf("HELPER_SIGKILL: old_pid=%d new_pid=%d fallback_latency=%v recovery_latency=%v fallback_err=%q",
			firstPID, newPID, fallbackLatency.Round(time.Millisecond), recoveryLatency.Round(time.Millisecond), fallbackErr)
	}
}

// TestMeasureInterpreterCallerLookup benchmarks a realistic caller-lookup
// WebAssembly plugin (JSON parsing, E.164 digit normalization, and worst-case
// linear scan over 256 directory entries) in both compiler and interpreter
// modes inside the sandboxed helper process, verifying that DefaultCallTimeout
// and DefaultCompileTimeout fit the interpreter comfortably.
func TestMeasureInterpreterCallerLookup(t *testing.T) {
	mod := wasmCallerLookup(256)
	input := []byte(`{"number":"+49 (30) 23125-417"}`)
	want := `{"name":"Nordlicht Baeckerei","source":"crm"}`

	for _, mode := range []string{EngineModeCompiler, EngineModeInterpreter} {
		t.Run(mode, func(t *testing.T) {
			sup := startTestSupervisor(t, SupervisorOptions{
				ConfigEnabled: true,
				EngineMode:    mode,
				Limits:        DefaultLimits(),
			})
			snap := sup.Status()
			if snap.EngineMode != mode {
				t.Fatalf("EngineMode = %q, want %q", snap.EngineMode, mode)
			}

			// Cold call (compile + instantiate + run).
			coldStart := time.Now()
			res, err := sup.Invoke(context.Background(), InvokeRequest{Wasm: mod, Input: input})
			coldDur := time.Since(coldStart)
			if err != nil {
				t.Fatalf("cold Invoke(%s): %v", mode, err)
			}
			if string(res.Output) != want {
				t.Fatalf("cold Output = %q, want %q", string(res.Output), want)
			}

			// 50 warm calls (cached compiled module, fresh instance per call).
			const runs = 50
			durs := make([]time.Duration, 0, runs)
			for range runs {
				st := time.Now()
				r, err := sup.Invoke(context.Background(), InvokeRequest{Wasm: mod, Input: input})
				d := time.Since(st)
				if err != nil {
					t.Fatalf("warm Invoke(%s): %v", mode, err)
				}
				if string(r.Output) != want {
					t.Fatalf("warm Output = %q, want %q", string(r.Output), want)
				}
				durs = append(durs, d)
			}
			slices.Sort(durs)
			p50 := durs[len(durs)/2]
			p95 := durs[(len(durs)*95)/100]
			maxD := durs[len(durs)-1]
			t.Logf("CALLER_LOOKUP(%s, 256 entries, wasm=%dB): cold=%v warm_p50=%v warm_p95=%v warm_max=%v (default_timeout=%v compile_timeout=%v)",
				mode, len(mod), coldDur.Round(time.Microsecond), p50.Round(time.Microsecond),
				p95.Round(time.Microsecond), maxD.Round(time.Microsecond),
				DefaultCallTimeout, DefaultCompileTimeout)
			if coldDur > DefaultCompileTimeout {
				t.Errorf("cold %s duration %v exceeded DefaultCompileTimeout %v", mode, coldDur, DefaultCompileTimeout)
			}
			if maxD > DefaultCallTimeout {
				t.Errorf("max warm %s duration %v exceeded DefaultCallTimeout %v", mode, maxD, DefaultCallTimeout)
			}
		})
	}
}
