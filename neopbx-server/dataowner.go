package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/user"
	"strconv"
	"syscall"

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

// asDataOwner gives up root's rights for those of the data folder's owner, for
// the rest of this process. A command opens the files that only root may read
// before it calls this, and changes nothing before it.
func asDataOwner(cfg *config.Config) error {
	a, err := dataOwner(cfg)
	if a == nil || err != nil {
		return err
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
	return nil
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
