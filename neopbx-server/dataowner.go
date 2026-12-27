package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
)

// ownerAccount is one of this machine's accounts, with its groups: Asterisk's
// lets the server write Asterisk's folders.
type ownerAccount struct {
	name, home string
	uid, gid   int
	groups     []int
}

// dataOwner is the account that owns the data folder, when this process is
// root's and has to give its rights up to write there: what a command writes
// has to be the server's, which runs as that account. It is nil when the
// process is not root's, or the folder is root's or not there yet.
func dataOwner(cfg *config.Config) (*ownerAccount, error) {
	if os.Geteuid() != 0 {
		return nil, nil
	}
	info, err := os.Stat(cfg.DataDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Uid == 0 {
		return nil, nil
	}
	a := &ownerAccount{name: strconv.Itoa(int(st.Uid)), home: "/", uid: int(st.Uid), gid: int(st.Gid)}
	u, err := user.LookupId(a.name)
	if err != nil {
		return a, nil // an account of another machine or container: only its number
	}
	a.name, a.home = u.Username, u.HomeDir
	if n, err := strconv.Atoi(u.Gid); err == nil {
		a.gid = n
	}
	ids, err := u.GroupIds()
	if err != nil {
		return nil, fmt.Errorf("the groups of the account %s: %w", a.name, err)
	}
	for _, id := range ids {
		if n, err := strconv.Atoi(id); err == nil {
			a.groups = append(a.groups, n)
		}
	}
	return a, nil
}

// environ is what differs for the account: the default data folder depends on
// who asks, and pg_dump looks for its files in the home folder.
func (a *ownerAccount) environ(cfg *config.Config) map[string]string {
	return map[string]string{"NEOPBX_DATA_DIR": cfg.DataDir, "HOME": a.home}
}

// refused is the error when the account's rights cannot be taken.
func (a *ownerAccount) refused(cfg *config.Config, err error) error {
	return fmt.Errorf("%s belongs to the account %s, and this command could not take its rights (%w). Nothing changed. Run it as that account; on a native install put sudo neopbx local in front of it, as in: sudo neopbx local restore FILE --yes",
		cfg.DataDir, a.name, err)
}

// mayTakeRights reports whether this process may become another account: root
// of a container may have lost that right.
func mayTakeRights() bool {
	header := unix.CapUserHeader{Version: unix.LINUX_CAPABILITY_VERSION_3}
	var sets [2]unix.CapUserData
	if err := unix.Capget(&header, &sets[0]); err != nil {
		return true // the attempt says it
	}
	const both = 1<<unix.CAP_SETUID | 1<<unix.CAP_SETGID
	return sets[0].Effective&both == both
}

// keepToItself keeps the other processes of this account out of this one's
// memory, which holds what only root could read.
func keepToItself() { _ = unix.Prctl(unix.PR_SET_DUMPABLE, 0, 0, 0, 0) }

// asDataOwner gives up root's rights for those of the data folder's owner, for
// the rest of this process. A command opens the files that only root may read
// before it calls this, and changes nothing before it.
func asDataOwner(cfg *config.Config) error {
	a, err := dataOwner(cfg)
	if a == nil || err != nil {
		return err
	}
	if !mayTakeRights() {
		return a.refused(cfg, fs.ErrPermission)
	}
	for k, v := range a.environ(cfg) {
		if err := os.Setenv(k, v); err != nil {
			return err
		}
	}
	err = syscall.Setgroups(a.groups)
	if err == nil {
		err = syscall.Setgid(a.gid)
	}
	if err == nil {
		err = syscall.Setuid(a.uid)
	}
	if err != nil {
		return a.refused(cfg, err)
	}
	keepToItself()
	return nil
}

// giveToOwner gives the account what is root's in the data folder, as a
// restore by root left it up to 1.2.0: the server could not start on it. It
// follows no link, stays on the folder's disk, and leaves a file alone that
// has another name somewhere else.
func giveToOwner(cfg *config.Config, a *ownerAccount) (int, error) {
	root, err := os.Open(cfg.DataDir)
	if err != nil {
		return 0, err
	}
	defer root.Close()
	var st unix.Stat_t
	if err := unix.Fstat(int(root.Fd()), &st); err != nil {
		return 0, err
	}
	n, err := giveInside(root, st.Dev, a)
	if err != nil {
		return n, fmt.Errorf("files of root's lie in %s, and this command could not give them to the account %s (%w). Nothing was restored. Do it first: sudo chown -hR %s: %s",
			cfg.DataDir, a.name, err, a.name, cfg.DataDir)
	}
	return n, nil
}

func giveInside(dir *os.File, disk uint64, a *ownerAccount) (given int, err error) {
	names, err := dir.Readdirnames(-1)
	if err != nil {
		return 0, err
	}
	for _, name := range names {
		n, err := giveOne(dir, name, disk, a)
		given += n
		if err != nil {
			return given, err
		}
	}
	return given, nil
}

func giveOne(dir *os.File, name string, disk uint64, a *ownerAccount) (given int, err error) {
	path := filepath.Join(dir.Name(), name)
	fail := func(err error) (int, error) {
		if errors.Is(err, unix.ENOENT) {
			return given, nil // gone meanwhile
		}
		return given, &fs.PathError{Op: "chown", Path: path, Err: err}
	}
	// The entry itself, whatever takes its name afterwards
	fd, err := unix.Openat(int(dir.Fd()), name, unix.O_PATH|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return fail(err)
	}
	defer unix.Close(fd)
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return fail(err)
	}
	kind := st.Mode & unix.S_IFMT
	if st.Dev != disk || kind != unix.S_IFDIR && kind != unix.S_IFREG && kind != unix.S_IFLNK {
		return 0, nil
	}
	if st.Uid == 0 {
		if kind != unix.S_IFDIR && st.Nlink > 1 {
			return fail(errors.New("it has another name too"))
		}
		gid := -1 // a group of the server's stays
		if st.Gid == 0 {
			gid = a.gid
		}
		if err := unix.Fchownat(fd, "", a.uid, gid, unix.AT_EMPTY_PATH); err != nil {
			return fail(err)
		}
		given++
	}
	if kind != unix.S_IFDIR {
		return given, nil
	}
	open, err := unix.Openat(fd, ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return fail(err)
	}
	inside := os.NewFile(uintptr(open), path)
	defer inside.Close()
	n, err := giveInside(inside, disk, a)
	return given + n, err
}

// openForOwner opens a file that the account of the data folder may not be
// able to read, before asDataOwner. Root of a container may not read the
// files of others: nil then, and the account opens it by its path.
func openForOwner(path string) (*os.File, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrPermission) && os.Geteuid() == 0 {
		return nil, nil
	}
	return f, err
}

// loadToRead is loadAsDataOwner for a command that only reads files of the
// data folder: root that cannot take the account's rights goes on as root.
func loadToRead(stderr io.Writer) bool {
	return os.Geteuid() == 0 && !mayTakeRights() || loadAsDataOwner(stderr)
}

// loadAsDataOwner is asDataOwner with the settings the environment names. It
// says what stops the command.
func loadAsDataOwner(stderr io.Writer) bool {
	cfg, err := config.Load(os.Getenv, nil)
	if err == nil {
		err = asDataOwner(cfg)
	}
	if err != nil {
		fmt.Fprintf(stderr, "neopbx-server: %v\n", err)
	}
	return err == nil
}
