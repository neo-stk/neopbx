//go:build !windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"github.com/neodeskapp/neopbx/neopbx-server/faxprinter"
)

// detach starts a program in a session of its own: it outlives the app.
func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

func detachGUI(cmd *exec.Cmd) { detach(cmd) }

func hideWindow(*exec.Cmd) {}

func runKey() faxprinter.RunKey { return nil }

func canStartAgent() bool { return os.Geteuid() != 0 }

// lockFolder takes the printer folder's lock for the program at sign-in:
// nil when another program holds it. The system lets go of it when the
// program ends, however it ends.
func lockFolder(dir string) (*os.File, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, "agent.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if err == syscall.EWOULDBLOCK {
			return nil, nil
		}
		return nil, err
	}
	return f, nil
}

func openLink(string) error { return errors.New("Windows only") }
