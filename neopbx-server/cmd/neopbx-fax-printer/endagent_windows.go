//go:build windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// endAgentPrograms ends every other process of this account that runs this
// program from its install folder, or from the copy 1.0.0 kept in dir
// (agent\): the uninstaller's way when the program does not answer.
// It says how many it ended.
func endAgentPrograms(dir string) (int, error) {
	folder := filepath.Clean(filepath.Join(dir, "agent")) + `\`
	self, err := os.Executable()
	if err != nil {
		return 0, err
	}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(snap)
	me := windows.GetCurrentProcessId()
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	ended := 0
	for err = windows.Process32First(snap, &entry); err == nil; err = windows.Process32Next(snap, &entry) {
		if entry.ProcessID == me || entry.ProcessID == 0 {
			continue
		}
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.PROCESS_TERMINATE|windows.SYNCHRONIZE, false, entry.ProcessID)
		if err != nil {
			continue
		}
		buf := make([]uint16, windows.MAX_LONG_PATH)
		n := uint32(len(buf))
		if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) == nil &&
			ofAgent(windows.UTF16ToString(buf[:n]), self, folder) &&
			windows.TerminateProcess(h, 1) == nil {
			_, _ = windows.WaitForSingleObject(h, 5000)
			ended++
		}
		windows.CloseHandle(h)
	}
	return ended, nil
}

func ofAgent(image, self, oldFolder string) bool {
	return strings.EqualFold(image, self) || strings.HasPrefix(strings.ToLower(image), strings.ToLower(oldFolder))
}
