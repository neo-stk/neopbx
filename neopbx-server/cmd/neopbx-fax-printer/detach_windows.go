//go:build windows

package main

import (
	"os/exec"
	"syscall"

	"github.com/neodeskapp/neopbx/neopbx-server/faxprinter"
)

const (
	detachedProcess       = 0x00000008
	createNewProcessGroup = 0x00000200
	createNoWindow        = 0x08000000
)

// detach starts a program apart from the app, without a window: it outlives the app.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: detachedProcess | createNewProcessGroup, HideWindow: true}
}

func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow, HideWindow: true}
}

func runKey() faxprinter.RunKey { return faxprinter.AccountRunKey{} }
