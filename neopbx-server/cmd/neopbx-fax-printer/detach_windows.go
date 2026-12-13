//go:build windows

package main

import (
	"os/exec"
	"syscall"
	"unsafe"

	"github.com/neodeskapp/neopbx/neopbx-server/faxprinter"
	"golang.org/x/sys/windows"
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

func canStartAgent() bool {
	var elevated, length uint32
	size := uint32(unsafe.Sizeof(elevated))
	err := windows.GetTokenInformation(windows.GetCurrentProcessToken(), windows.TokenElevation, (*byte)(unsafe.Pointer(&elevated)), size, &length)
	return err == nil && length == size && elevated == 0
}
