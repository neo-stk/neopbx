//go:build !windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"github.com/neodeskapp/neopbx/neopbx-server/faxprinter"
)

// detach starts a program in a session of its own: it outlives the app.
func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

func hideWindow(*exec.Cmd) {}

func runKey() faxprinter.RunKey { return nil }

func canStartAgent() bool { return os.Geteuid() != 0 }

// lockAgent takes the printer folder's lock for the program at sign-in:
// false when another program holds it. The system lets go of it when the
// program ends, however it ends.
func lockAgent(dir string) (bool, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return false, err
	}
	f, err := os.OpenFile(filepath.Join(dir, "agent.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return false, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if err == syscall.EWOULDBLOCK {
			return false, nil
		}
		return false, err
	}
	agentLock = f
	return true, nil
}
