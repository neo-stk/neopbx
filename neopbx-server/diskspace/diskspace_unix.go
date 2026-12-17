//go:build unix

// Package diskspace measures the disk a folder is on.
package diskspace

import "golang.org/x/sys/unix"

// Measure is the size and the free space for unprivileged users of the
// file system path is on, and its device.
func Measure(path string) (total, free int64, device uint64, err error) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return 0, 0, 0, err
	}
	var s unix.Stat_t
	if err := unix.Stat(path, &s); err != nil {
		return 0, 0, 0, err
	}
	return int64(st.Blocks) * int64(st.Bsize), int64(st.Bavail) * int64(st.Bsize), uint64(s.Dev), nil
}
