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

// asDataOwner gives up root's rights for those of the account that owns the
// data folder, for the rest of this process: what a command writes there has
// to be the server's, which runs as that account. It does nothing when the
// process is not root's, or the folder is root's or not there yet. A command
// opens the files that only root may read before it calls this, and changes
// nothing before it.
func asDataOwner(cfg *config.Config) error {
	if os.Geteuid() != 0 {
		return nil
	}
	info, err := os.Stat(cfg.DataDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Uid == 0 {
		return nil
	}
	uid, gid, home, groups := int(st.Uid), int(st.Gid), "/", []int{}
	name := strconv.Itoa(uid)
	// With its own groups: Asterisk's lets it write Asterisk's folders
	if u, err := user.LookupId(name); err == nil {
		name, home = u.Username, u.HomeDir
		if n, err := strconv.Atoi(u.Gid); err == nil {
			gid = n
		}
		ids, err := u.GroupIds()
		if err != nil {
			return fmt.Errorf("the groups of the account %s: %w", name, err)
		}
		for _, id := range ids {
			if n, err := strconv.Atoi(id); err == nil {
				groups = append(groups, n)
			}
		}
	}
	// The default folder depends on who asks
	if err := os.Setenv("NEOPBX_DATA_DIR", cfg.DataDir); err != nil {
		return err
	}
	// pg_dump looks for its files there
	if err := os.Setenv("HOME", home); err != nil {
		return err
	}
	err = syscall.Setgroups(groups)
	if err == nil {
		err = syscall.Setgid(gid)
	}
	if err == nil {
		err = syscall.Setuid(uid)
	}
	if err != nil {
		return fmt.Errorf("%s belongs to the account %s, and this command could not take its rights (%w). Nothing changed. Run it as that account; on a native install put sudo neopbx local in front of it, as in: sudo neopbx local restore FILE --yes",
			cfg.DataDir, name, err)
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
