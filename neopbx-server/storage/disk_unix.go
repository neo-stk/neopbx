//go:build unix

package storage

import "github.com/neodeskapp/neopbx/neopbx-server/diskspace"

// diskSpace is the size and the free space for unprivileged users of the
// file system path is on, and its device.
func diskSpace(path string) (total, free int64, device uint64, err error) {
	return diskspace.Measure(path)
}
