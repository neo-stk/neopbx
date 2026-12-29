//go:build linux

package pluginhost

import (
	"bufio"
	"math"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"

	"github.com/tetratelabs/wazero/experimental"
)

// ReadSystemMemoryBytes returns the host or container memory limit in bytes,
// taking the smallest valid limit from cgroup v2, cgroup v1, and /proc/meminfo.
// Returns 0 if unreadable.
func ReadSystemMemoryBytes() uint64 {
	var limit uint64
	take := func(v uint64) {
		if v == 0 || v >= 1<<50 { // ignore "max" sentinel values (~8 EiB)
			return
		}
		if limit == 0 || v < limit {
			limit = v
		}
	}

	// cgroup v2
	if raw, err := os.ReadFile("/sys/fs/cgroup/memory.max"); err == nil {
		s := strings.TrimSpace(string(raw))
		if s != "" && s != "max" {
			if v, err := strconv.ParseUint(s, 10, 64); err == nil {
				take(v)
			}
		}
	}
	// cgroup v1
	if raw, err := os.ReadFile("/sys/fs/cgroup/memory/memory.limit_in_bytes"); err == nil {
		if v, err := strconv.ParseUint(strings.TrimSpace(string(raw)), 10, 64); err == nil {
			take(v)
		}
	}
	// Host MemTotal
	if f, err := os.Open("/proc/meminfo"); err == nil {
		defer f.Close()
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			line := sc.Text()
			if strings.HasPrefix(line, "MemTotal:") {
				fields := strings.Fields(line)
				if len(fields) >= 2 {
					if kb, err := strconv.ParseUint(fields[1], 10, 64); err == nil {
						take(kb * 1024)
					}
				}
				break
			}
		}
	}
	return limit
}

// memoryPool enforces a hard synchronous byte ceiling across all concurrent
// Wasm linear memories in the helper process. Each linear memory is backed by
// an anonymous mmap reserved with PROT_NONE and grown in place with mprotect
// (PROT_READ|PROT_WRITE), eliminating Go heap copies during memory.grow and
// returning pages immediately via munmap on Free.
type memoryPool struct {
	limitBytes   uint64
	perInstBytes uint64
	usedBytes    atomic.Uint64
	peakBytes    atomic.Uint64
}

func newMemoryPool(poolLimitBytes, perInstanceBytes uint64) *memoryPool {
	return &memoryPool{
		limitBytes:   poolLimitBytes,
		perInstBytes: perInstanceBytes,
	}
}

func (p *memoryPool) UsedBytes() uint64 { return p.usedBytes.Load() }
func (p *memoryPool) PeakBytes() uint64 { return p.peakBytes.Load() }

func (p *memoryPool) tryReserve(delta uint64) bool {
	if delta == 0 {
		return true
	}
	for {
		cur := p.usedBytes.Load()
		if cur > p.limitBytes || delta > p.limitBytes-cur {
			return false
		}
		next := cur + delta
		if p.usedBytes.CompareAndSwap(cur, next) {
			for {
				pk := p.peakBytes.Load()
				if next <= pk || p.peakBytes.CompareAndSwap(pk, next) {
					break
				}
			}
			return true
		}
	}
}

func (p *memoryPool) release(delta uint64) {
	if delta == 0 {
		return
	}
	p.usedBytes.Add(^(delta - 1))
}

func (p *memoryPool) Allocate(_, max uint64) experimental.LinearMemory {
	if max == 0 || max > p.perInstBytes {
		max = p.perInstBytes
	}
	if max > math.MaxInt {
		max = p.perInstBytes
	}
	// Reserve virtual address space with PROT_NONE (0 bytes RSS until grown).
	buf, err := syscall.Mmap(-1, 0, int(max), syscall.PROT_NONE, syscall.MAP_PRIVATE|syscall.MAP_ANONYMOUS)
	if err != nil {
		return &mmapLinearMemory{pool: p}
	}
	return &mmapLinearMemory{
		pool: p,
		buf:  buf,
		max:  max,
	}
}

type mmapLinearMemory struct {
	mu        sync.Mutex
	pool      *memoryPool
	buf       []byte
	max       uint64
	committed uint64
	freed     bool
}

func (m *mmapLinearMemory) Reallocate(size uint64) []byte {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.freed || len(m.buf) == 0 || size > m.max {
		return nil
	}
	if size == 0 {
		return m.buf[:0]
	}
	if size <= m.committed {
		return m.buf[:size]
	}
	delta := size - m.committed
	if !m.pool.tryReserve(delta) {
		return nil
	}
	if err := syscall.Mprotect(m.buf[m.committed:size], syscall.PROT_READ|syscall.PROT_WRITE); err != nil {
		m.pool.release(delta)
		return nil
	}
	m.committed = size
	return m.buf[:size]
}

func (m *mmapLinearMemory) Free() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.freed {
		return
	}
	m.freed = true
	if m.committed > 0 {
		m.pool.release(m.committed)
		m.committed = 0
	}
	if len(m.buf) > 0 {
		_ = syscall.Munmap(m.buf)
		m.buf = nil
	}
}
