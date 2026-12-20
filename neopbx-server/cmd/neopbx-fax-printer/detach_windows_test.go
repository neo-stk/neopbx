//go:build windows

package main

import (
	"os/exec"
	"testing"
)

func TestDetachAndDetachGUI(t *testing.T) {
	wantFlags := uint32(detachedProcess | createNewProcessGroup)

	guiCmd := exec.Command("neopbx.exe")
	detachGUI(guiCmd)
	if guiCmd.SysProcAttr == nil {
		t.Fatal("detachGUI left SysProcAttr nil")
	}
	if guiCmd.SysProcAttr.CreationFlags != wantFlags {
		t.Errorf("detachGUI CreationFlags = %#x, want %#x", guiCmd.SysProcAttr.CreationFlags, wantFlags)
	}
	if guiCmd.SysProcAttr.HideWindow {
		t.Error("detachGUI set HideWindow = true, want false")
	}

	bgCmd := exec.Command("neopbx-update.exe")
	detach(bgCmd)
	if bgCmd.SysProcAttr == nil {
		t.Fatal("detach left SysProcAttr nil")
	}
	if bgCmd.SysProcAttr.CreationFlags != wantFlags {
		t.Errorf("detach CreationFlags = %#x, want %#x", bgCmd.SysProcAttr.CreationFlags, wantFlags)
	}
	if !bgCmd.SysProcAttr.HideWindow {
		t.Error("detach set HideWindow = false, want true")
	}
}
