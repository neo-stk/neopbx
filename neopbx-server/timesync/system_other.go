//go:build !linux

package timesync

// systemClock knows nothing here: only Linux is asked.
func systemClock() (name string, synced bool) { return "", false }
