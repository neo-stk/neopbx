//go:build unix

package pbx

import "syscall"

// fileLimit is the hard limit of open files of this process.
func fileLimit() uint64 {
	var l syscall.Rlimit
	if syscall.Getrlimit(syscall.RLIMIT_NOFILE, &l) != nil {
		return 0
	}
	return uint64(l.Max)
}
