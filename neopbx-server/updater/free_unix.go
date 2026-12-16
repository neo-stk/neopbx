package updater

import "golang.org/x/sys/unix"

// statFree is the bytes free for an unprivileged account on the file
// system that holds dir, and the file system's id. Root may use the
// reserved blocks too; an update leaves them to the system.
func statFree(dir string) (int64, uint64, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return 0, 0, err
	}
	var s unix.Stat_t
	if err := unix.Stat(dir, &s); err != nil {
		return 0, 0, err
	}
	return int64(st.Bavail) * int64(st.Bsize), uint64(s.Dev), nil
}
