//go:build linux

package whisper

import (
	"runtime"
	"syscall"
)

// moveToAnotherThread tries to take this goroutine to another OS thread:
// it blocks in a system call while two other goroutines keep the
// processors busy, so the runtime gives it back to another thread. A
// goroutine locked to its thread stays where it is.
func moveToAnotherThread() {
	runtime.GOMAXPROCS(2)
	stop := make(chan struct{})
	defer close(stop)
	for range 2 {
		go func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
			}
		}()
	}
	start := syscall.Gettid()
	for range 200 {
		ts := syscall.Timespec{Nsec: 2_000_000}
		syscall.Nanosleep(&ts, nil)
		if syscall.Gettid() != start {
			return
		}
	}
}

func init() {
	afterNice = moveToAnotherThread
}
