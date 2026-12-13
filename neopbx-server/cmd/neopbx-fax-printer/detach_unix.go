//go:build !windows

package main

import (
	"os/exec"
	"syscall"

	"github.com/neodeskapp/neopbx/neopbx-server/faxprinter"
)

// detach starts a program in a session of its own: it outlives the app.
func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

func hideWindow(*exec.Cmd) {}

func runKey() faxprinter.RunKey { return nil }
