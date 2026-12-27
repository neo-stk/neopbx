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
	"strings"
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

// keepFilesToItself keeps what is open beside the three standard files, such
// as what root's shell or the first process passed on, out of the programs
// this process starts.
func keepFilesToItself() error {
	open, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		return fmt.Errorf("see which files are open: %w", err)
	}
	for _, e := range open {
		if fd, err := strconv.Atoi(e.Name()); err == nil && fd > 2 {
			unix.CloseOnExec(fd)
		}
	}
	return nil
}

// numbers are the account as arguments of the second process, none for nil.
func (a *ownerAccount) numbers() []string {
	if a == nil {
		return nil
	}
	groups := make([]string, len(a.groups))
	for i, g := range a.groups {
		groups[i] = strconv.Itoa(g)
	}
	return []string{strconv.Itoa(a.uid), strconv.Itoa(a.gid), strings.Join(groups, ",")}
}

func accountOf(numbers []string) (*ownerAccount, error) {
	if len(numbers) != 3 {
		return nil, errors.New("not an account")
	}
	a := &ownerAccount{}
	var err error
	if a.uid, err = strconv.Atoi(numbers[0]); err != nil || a.uid <= 0 {
		return nil, errors.New("not an account")
	}
	if a.gid, err = strconv.Atoi(numbers[1]); err != nil {
		return nil, err
	}
	for _, g := range strings.FieldsFunc(numbers[2], func(c rune) bool { return c == ',' }) {
		n, err := strconv.Atoi(g)
		if err != nil {
			return nil, err
		}
		a.groups = append(a.groups, n)
	}
	return a, nil
}

// become gives up root's rights for the account's, for the rest of this
// process, and lets no other process of the account look into it.
func (a *ownerAccount) become() error {
	keepToItself()
	err := syscall.Setgroups(a.groups)
	if err == nil {
		err = syscall.Setgid(a.gid)
	}
	if err == nil {
		err = syscall.Setuid(a.uid)
	}
	keepToItself()
	return err
}

// asDataOwner gives up root's rights for those of the data folder's owner, for
// the rest of this process, and with them root's folder and what is in its
// environment for others: the programs this process starts are the account's.
// A command opens the files that only root may read before it calls this, makes
// its paths whole, and changes nothing before it.
func asDataOwner(cfg *config.Config) error {
	a, err := dataOwner(cfg)
	if a == nil || err != nil {
		return err
	}
	if !mayTakeRights() {
		return a.refused(cfg, fs.ErrPermission)
	}
	environ := accountEnviron(os.Environ(), a.environ(cfg))
	os.Clearenv()
	for _, kv := range environ {
		k, v, _ := strings.Cut(kv, "=")
		if err := os.Setenv(k, v); err != nil {
			return err
		}
	}
	if err := os.Chdir("/"); err != nil {
		return err
	}
	if err := keepFilesToItself(); err != nil {
		return err
	}
	if err := a.become(); err != nil {
		return a.refused(cfg, err)
	}
	return nil
}

// given counts what giveToOwner did.
type given struct {
	files int
	// left are entries of root's that stay as they are: on another disk or a
	// folder mounted there, or neither a file, a folder nor a link.
	left int
	// unseen are folders that root of a container may not look into. What is
	// root's in them stays as it is.
	unseen int
}

// secondName is a file of root's that has another name somewhere else.
type secondName struct{ path string }

func (e secondName) Error() string { return e.path + " has another name too" }

// giveToOwner gives the account what is root's in the data folder, as a
// restore by root left it up to 1.2.0: the server could not start on it. It
// follows no link, enters nothing that is mounted there, and stops at a file
// that has another name somewhere else.
func giveToOwner(cfg *config.Config, a *ownerAccount) (given, error) {
	var g given
	root, err := os.Open(cfg.DataDir)
	if errors.Is(err, fs.ErrPermission) {
		g.unseen++
		return g, nil // the account may look into it
	}
	if err != nil {
		return g, err
	}
	defer root.Close()
	mount, err := mountOf(int(root.Fd()))
	if err != nil {
		return g, err
	}
	err = g.inside(root, mount, a)
	var second secondName
	if errors.As(err, &second) {
		return g, fmt.Errorf("%s belongs to root and has another name somewhere else, so it may be no file of the server's, and it was not given to the account %s. Nothing was restored. Look at it, and remove this name when it does not belong here",
			second.path, a.name)
	}
	if err != nil {
		return g, fmt.Errorf("files of root's lie in %s, and this command could not give them to the account %s (%w). Nothing was restored. Do it first: sudo chown -hR %s: %s",
			cfg.DataDir, a.name, err, a.name, cfg.DataDir)
	}
	return g, nil
}

// mountOf tells what an open file or folder is mounted with: a folder mounted
// from the same disk has another one.
func mountOf(fd int) (string, error) {
	text, err := os.ReadFile("/proc/self/fdinfo/" + strconv.Itoa(fd))
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(text), "\n") {
		if id, ok := strings.CutPrefix(line, "mnt_id:"); ok {
			return strings.TrimSpace(id), nil
		}
	}
	return "", errors.New("the system does not say what is mounted")
}

func (g *given) inside(dir *os.File, mount string, a *ownerAccount) error {
	names, err := dir.Readdirnames(-1)
	if err != nil {
		return err
	}
	for _, name := range names {
		if err := g.one(dir, name, mount, a); err != nil {
			return err
		}
	}
	return nil
}

func (g *given) one(dir *os.File, name, mount string, a *ownerAccount) error {
	path := filepath.Join(dir.Name(), name)
	fail := func(err error) error {
		if errors.Is(err, unix.ENOENT) {
			return nil // gone meanwhile
		}
		return &fs.PathError{Op: "chown", Path: path, Err: err}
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
	at, err := mountOf(fd)
	if err != nil {
		return fail(err)
	}
	kind := st.Mode & unix.S_IFMT
	if at != mount || kind != unix.S_IFDIR && kind != unix.S_IFREG && kind != unix.S_IFLNK {
		if st.Uid == 0 {
			g.left++
		}
		return nil
	}
	if kind == unix.S_IFDIR {
		// What is in it first: afterwards root of a container may not enter it
		if err := g.enter(fd, path, mount, a); err != nil {
			return err
		}
	}
	if st.Uid == 0 {
		if kind != unix.S_IFDIR && st.Nlink > 1 {
			return secondName{path}
		}
		gid := -1 // a group of the server's stays
		if st.Gid == 0 {
			gid = a.gid
		}
		if err := unix.Fchownat(fd, "", a.uid, gid, unix.AT_EMPTY_PATH); err != nil {
			return fail(err)
		}
		g.files++
	}
	return nil
}

// enter goes through a folder. One that root of a container may not look into
// is counted and passed.
func (g *given) enter(fd int, path, mount string, a *ownerAccount) error {
	open, err := unix.Openat(fd, ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if errors.Is(err, unix.EACCES) {
		g.unseen++
		return nil
	}
	if errors.Is(err, unix.ENOENT) {
		return nil
	}
	if err != nil {
		return &fs.PathError{Op: "open", Path: path, Err: err}
	}
	inside := os.NewFile(uintptr(open), path)
	defer inside.Close()
	return g.inside(inside, mount, a)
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
