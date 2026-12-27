package main

import (
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
)

// errNotRootsAlone is a folder that the account of the data folder has a say
// in: it works there itself, with its own rights.
var errNotRootsAlone = errors.New("not a folder of root's alone")

// rootFolder is an open folder that root alone decides about: it and every
// folder and link on the way to it are root's, and the account cannot write
// to any of them.
type rootFolder struct {
	*os.File
	made []string // the folders that were not there before, the deepest last
}

// openRootFolder opens dir for root, and makes what is missing of it. It goes
// down step by step and looks at each open folder itself, so nothing on the
// way can be another one than the one that was checked.
func openRootFolder(dir string, a *ownerAccount) (_ *rootFolder, err error) {
	path, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	r := &rootFolder{}
	defer func() {
		if err != nil {
			r.undo()
		}
	}()
	links := 0
	for {
		fd, at, target, err := r.walk(path, a)
		if err != nil {
			return nil, err
		}
		if target == "" {
			r.File = os.NewFile(uintptr(fd), at)
			return r, nil
		}
		if links++; links > 40 {
			return nil, &fs.PathError{Op: "open", Path: dir, Err: unix.ELOOP}
		}
		path = target
	}
}

// walk goes down path from the root folder. At a link it stops and gives the
// path to go on with instead.
func (r *rootFolder) walk(path string, a *ownerAccount) (fd int, at, target string, err error) {
	at = "/"
	fd, err = unix.Open(at, unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return 0, "", "", &fs.PathError{Op: "open", Path: at, Err: err}
	}
	if err := rootsAlone(fd, a); err != nil {
		unix.Close(fd)
		return 0, "", "", err
	}
	parts := strings.Split(strings.Trim(filepath.Clean(path), "/"), "/")
	for i, name := range parts {
		if name == "" {
			break
		}
		next := filepath.Join(at, name)
		down, err := unix.Openat(fd, name, unix.O_PATH|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if errors.Is(err, unix.ENOENT) {
			if err = unix.Mkdirat(fd, name, 0o700); err == nil {
				r.made = append(r.made, next)
				down, err = unix.Openat(fd, name, unix.O_PATH|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
			}
		}
		unix.Close(fd)
		if err != nil {
			return 0, "", "", &fs.PathError{Op: "open", Path: next, Err: err}
		}
		fd = down
		var st unix.Stat_t
		if err = unix.Fstat(fd, &st); err == nil {
			err = rootsAlone(fd, a)
		}
		if err != nil {
			unix.Close(fd)
			return 0, "", "", err
		}
		switch st.Mode & unix.S_IFMT {
		case unix.S_IFDIR:
		case unix.S_IFLNK:
			buf := make([]byte, unix.PathMax)
			n, err := unix.Readlinkat(fd, "", buf)
			unix.Close(fd)
			if err != nil {
				return 0, "", "", &fs.PathError{Op: "readlink", Path: next, Err: err}
			}
			to := string(buf[:n])
			if !filepath.IsAbs(to) {
				to = filepath.Join(at, to)
			}
			return 0, "", filepath.Join(append([]string{to}, parts[i+1:]...)...), nil
		default:
			unix.Close(fd)
			return 0, "", "", &fs.PathError{Op: "open", Path: next, Err: unix.ENOTDIR}
		}
		at = next
	}
	// Open for reading: what follows lists it and writes its names to the disk
	open, err := unix.Openat(fd, ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	unix.Close(fd)
	if err != nil {
		return 0, "", "", &fs.PathError{Op: "open", Path: at, Err: err}
	}
	return open, at, "", nil
}

// rootsAlone refuses what is not root's or can be written by the account.
func rootsAlone(fd int, a *ownerAccount) error {
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return err
	}
	if st.Uid != 0 {
		return errNotRootsAlone
	}
	if st.Mode&unix.S_IFMT == unix.S_IFLNK {
		return nil // has no rights of its own
	}
	if st.Mode&0o002 != 0 {
		return errNotRootsAlone
	}
	if st.Mode&0o020 != 0 {
		// With an access list these bits are the most it gives anybody
		n, err := unix.Getxattr("/proc/self/fd/"+strconv.Itoa(fd), "system.posix_acl_access", nil)
		if err == nil && n > 0 || int(st.Gid) == a.gid || slices.Contains(a.groups, int(st.Gid)) {
			return errNotRootsAlone
		}
	}
	return nil
}

// undo takes away the folders that openRootFolder made, as far as they are
// empty.
func (r *rootFolder) undo() {
	for _, path := range slices.Backward(r.made) {
		_ = os.Remove(path)
	}
}

// work makes a folder in r for a backup under way.
func (r *rootFolder) work() (*os.File, error) {
	for range 100 {
		name := backup.WorkPrefix + strconv.FormatUint(uint64(rand.Uint32()), 10)
		err := unix.Mkdirat(int(r.Fd()), name, 0o700)
		if errors.Is(err, unix.EEXIST) {
			continue
		}
		path := filepath.Join(r.Name(), name)
		if err != nil {
			return nil, &fs.PathError{Op: "mkdir", Path: path, Err: err}
		}
		fd, err := unix.Openat(int(r.Fd()), name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if err != nil {
			return nil, &fs.PathError{Op: "open", Path: path, Err: err}
		}
		return os.NewFile(uintptr(fd), path), nil
	}
	return nil, fmt.Errorf("no free name for a work folder in %s", r.Name())
}
