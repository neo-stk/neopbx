//go:build !linux

package pluginhost

import (
	"sync"
	"sync/atomic"

	"github.com/tetratelabs/wazero/experimental"
)

// ReadSystemMemoryBytes returns 0 on platforms without Linux /proc and cgroups.
func ReadSystemMemoryBytes() uint64 { return 0 }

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
	return &sliceLinearMemory{pool: p, max: max}
}

type sliceLinearMemory struct {
	mu       sync.Mutex
	pool     *memoryPool
	buf      []byte
	max      uint64
	reserved uint64
	freed    bool
}

func (m *sliceLinearMemory) Reallocate(size uint64) []byte {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.freed || size > m.max {
		return nil
	}
	if size <= uint64(len(m.buf)) {
		return m.buf[:size]
	}
	if size > m.reserved {
		delta := size - m.reserved
		if !m.pool.tryReserve(delta) {
			return nil
		}
		m.reserved = size
	}
	if size <= uint64(cap(m.buf)) {
		m.buf = m.buf[:size]
		return m.buf
	}
	next := make([]byte, size)
	copy(next, m.buf)
	m.buf = next
	return m.buf
}

func (m *sliceLinearMemory) Free() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.freed {
		return
	}
	m.freed = true
	if m.reserved > 0 {
		m.pool.release(m.reserved)
		m.reserved = 0
	}
	m.buf = nil
}
