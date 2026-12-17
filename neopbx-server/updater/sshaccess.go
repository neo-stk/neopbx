package updater

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The files SSH on the VM image uses. sshd reads the keys from a folder
// only root may write (the drop-in in /etc/ssh/sshd_config.d names it), so
// nothing in the account's home decides who gets in.
const (
	SSHKeysDir  = "/etc/ssh/neopbx-authorized-keys"
	SSHSudoers  = "/etc/sudoers.d/neopbx-admin"
	sshService  = "ssh.service"
	sudoersLine = SSHUser + " ALL=(ALL:ALL) NOPASSWD: ALL\n"
)

// SSHAccess carries out a request as root on the VM image: on makes the
// account (no password, sudo without one), writes its keys and starts
// SSH; off stops SSH, removes the keys and sudo, expires the account and
// ends its sessions. A step that fails leaves SSH off.
type SSHAccess struct {
	// Run runs a command and returns what it printed.
	Run func(ctx context.Context, name string, args ...string) (string, error)
	// Root is prefixed to the files it writes; "" on the VM, a scratch
	// folder in tests.
	Root string
	Now  func() time.Time
}

// Apply carries out r and returns the state to record.
func (a SSHAccess) Apply(ctx context.Context, r SSHRequest) SSHState {
	now := time.Now
	if a.Now != nil {
		now = a.Now
	}
	st := SSHState{By: r.By, At: now().UTC()}
	if !r.Enabled {
		if err := a.off(ctx); err != nil {
			st.Error = err.Error()
		}
		return st
	}
	// The keys file holds the parsed, re-written lines, never what came in
	lines, keys, err := ParseSSHKeys(strings.Join(r.Keys, "\n"))
	if err == nil && len(keys) == 0 {
		err = fmt.Errorf("%w: no key", ErrSSHBadKey)
	}
	if err == nil {
		err = a.on(ctx, lines)
	}
	if err != nil {
		st.Error = err.Error()
		if offErr := a.off(ctx); offErr != nil {
			st.Error += "; switching SSH off again: " + offErr.Error()
		}
		return st
	}
	st.Enabled, st.User, st.Keys = true, SSHUser, keys
	return st
}

func (a SSHAccess) on(ctx context.Context, keys []string) error {
	if _, err := a.Run(ctx, "id", "-u", SSHUser); err != nil {
		if _, err := a.Run(ctx, "useradd", "--create-home", "--user-group", "--shell", "/bin/bash", SSHUser); err != nil {
			return fmt.Errorf("make the account %s: %w", SSHUser, err)
		}
	}
	// Off expired the account; it has no password either way
	if _, err := a.Run(ctx, "chage", "--expiredate", "-1", SSHUser); err != nil {
		return fmt.Errorf("open the account %s: %w", SSHUser, err)
	}
	if err := a.writeFile(filepath.Join(SSHKeysDir, SSHUser), strings.Join(keys, "\n")+"\n", 0o644); err != nil {
		return fmt.Errorf("write the keys: %w", err)
	}
	sudoers := a.Root + SSHSudoers
	if err := a.writeFile(SSHSudoers+".new", sudoersLine, 0o440); err != nil {
		return fmt.Errorf("write sudo's rule: %w", err)
	}
	if _, err := a.Run(ctx, "visudo", "-c", "-q", "-f", sudoers+".new"); err != nil {
		_ = os.Remove(sudoers + ".new")
		return fmt.Errorf("sudo refuses its rule: %w", err)
	}
	if err := os.Rename(sudoers+".new", sudoers); err != nil {
		return err
	}
	if _, err := a.Run(ctx, "systemctl", "enable", "--now", sshService); err != nil {
		return fmt.Errorf("start SSH: %w", err)
	}
	return nil
}

func (a SSHAccess) off(ctx context.Context) error {
	var errs []error
	if _, err := a.Run(ctx, "systemctl", "disable", "--now", sshService); err != nil {
		errs = append(errs, fmt.Errorf("stop SSH: %w", err))
	}
	for _, f := range []string{filepath.Join(SSHKeysDir, SSHUser), SSHSudoers, SSHSudoers + ".new"} {
		if err := os.Remove(a.Root + f); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	if _, err := a.Run(ctx, "id", "-u", SSHUser); err == nil {
		if _, err := a.Run(ctx, "chage", "--expiredate", "0", SSHUser); err != nil {
			errs = append(errs, fmt.Errorf("expire the account %s: %w", SSHUser, err))
		}
		// Sessions that are open end; none is no error
		_, _ = a.Run(ctx, "loginctl", "terminate-user", SSHUser)
		_, _ = a.Run(ctx, "pkill", "-KILL", "-u", SSHUser)
	}
	return errors.Join(errs...)
}

// writeFile writes a root-owned file through a new file and a rename, in
// a folder it makes for root alone to write.
func (a SSHAccess) writeFile(path, content string, mode os.FileMode) error {
	full := a.Root + path
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return err
	}
	tmp := full + ".tmp"
	_ = os.Remove(tmp)
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	_, err = f.WriteString(content)
	if err == nil {
		err = f.Chmod(mode)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, full)
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}
