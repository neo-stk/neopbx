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

// errAccountsToo is a folder that the account of the data folder has a say
// in: it works there itself, with its own rights.
var errAccountsToo = errors.New("the server's account may write there too")

// rootFolder is an open folder that the account of the data folder cannot
// write to, nor to any folder on the way to it. Links on the way are root's.
type rootFolder struct {
	*os.File
	made []madeFolder // the folders that were not there before, the deepest last
}

type madeFolder struct {
	parent int // its open folder
	name   string
}

// openRootFolder opens dir for root, and makes what is missing of it, or gives
// errAccountsToo. It goes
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
			r.release()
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
	defer func() {
		if err != nil || target != "" {
			unix.Close(fd)
			fd = 0
		}
	}()
	var here unix.Stat_t
	if err := unix.Fstat(fd, &here); err != nil {
		return fd, "", "", err
	}
	parts := strings.FieldsFunc(filepath.Clean(path), func(c rune) bool { return c == '/' })
	for i, name := range parts {
		writes := a.writes(fd, &here)
		// Of a folder like /tmp the account can take nothing away that is root's
		sticky := here.Uid == 0 && here.Mode&unix.S_ISVTX != 0
		if writes && !sticky {
			return fd, "", "", errAccountsToo
		}
		next := filepath.Join(at, name)
		down, err := unix.Openat(fd, name, unix.O_PATH|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if errors.Is(err, unix.ENOENT) {
			if err = unix.Mkdirat(fd, name, 0o700); err == nil {
				if parent, err := unix.FcntlInt(uintptr(fd), unix.F_DUPFD_CLOEXEC, 0); err == nil {
					r.made = append(r.made, madeFolder{parent, name})
				}
			}
			if err == nil || errors.Is(err, unix.EEXIST) {
				down, err = unix.Openat(fd, name, unix.O_PATH|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
			}
		}
		if err != nil {
			return fd, "", "", &fs.PathError{Op: "open", Path: next, Err: err}
		}
		unix.Close(fd)
		fd = down
		if err := unix.Fstat(fd, &here); err != nil {
			return fd, "", "", err
		}
		if writes && here.Uid != 0 {
			return fd, "", "", errAccountsToo
		}
		switch here.Mode & unix.S_IFMT {
		case unix.S_IFDIR:
		case unix.S_IFLNK:
			if here.Uid != 0 {
				return fd, "", "", errAccountsToo
			}
			buf := make([]byte, unix.PathMax)
			n, err := unix.Readlinkat(fd, "", buf)
			if err != nil {
				return fd, "", "", &fs.PathError{Op: "readlink", Path: next, Err: err}
			}
			to := string(buf[:n])
			if !filepath.IsAbs(to) {
				to = filepath.Join(at, to)
			}
			return fd, "", filepath.Join(append([]string{to}, parts[i+1:]...)...), nil
		default:
			return fd, "", "", &fs.PathError{Op: "open", Path: next, Err: unix.ENOTDIR}
		}
		at = next
	}
	if a.writes(fd, &here) {
		return fd, "", "", errAccountsToo
	}
	// Open for reading: what follows lists it and writes its names to the disk
	open, err := unix.Openat(fd, ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return fd, "", "", &fs.PathError{Op: "open", Path: at, Err: err}
	}
	unix.Close(fd)
	return open, at, "", nil
}

// writes reports whether the account can write to an open folder, or allow
// itself to.
func (a *ownerAccount) writes(fd int, st *unix.Stat_t) bool {
	if int(st.Uid) == a.uid || st.Mode&0o002 != 0 {
		return true
	}
	if st.Mode&0o020 == 0 {
		return false
	}
	// With an access list these bits are the most it gives anybody
	n, err := unix.Getxattr(fdPath(fd), "system.posix_acl_access", nil)
	return err == nil && n > 0 || int(st.Gid) == a.gid || slices.Contains(a.groups, int(st.Gid))
}

// fdPath is an open file or folder by its descriptor: whatever takes its name
// meanwhile, this is the one that was looked at.
func fdPath(fd int) string { return "/proc/self/fd/" + strconv.Itoa(fd) }

func (r *rootFolder) openPath() string { return fdPath(int(r.Fd())) }

// undo takes away the folders that openRootFolder made, as far as they are
// empty.
func (r *rootFolder) undo() {
	for _, m := range slices.Backward(r.made) {
		_ = unix.Unlinkat(m.parent, m.name, unix.AT_REMOVEDIR)
	}
}

func (r *rootFolder) release() {
	for _, m := range r.made {
		unix.Close(m.parent)
	}
	if r.File != nil {
		_ = r.Close()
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
