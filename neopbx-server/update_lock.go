package main

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// managerLock is the lock install/neopbx.sh holds while one of its commands
// changes something (one_at_a_time).
var managerLock = "/run/neopbx-manager.lock"

// errManagerBusy: neopbx.sh is at work.
var errManagerBusy = errors.New("neopbx.sh is at work on this server. Wait until it is through, then update again")

// lockManager takes the lock without waiting. It ends with the process.
func lockManager() (release func(), err error) {
	f, err := os.OpenFile(managerLock, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, unix.EWOULDBLOCK) {
			return nil, errManagerBusy
		}
		return nil, err
	}
	return func() { f.Close() }, nil
}
