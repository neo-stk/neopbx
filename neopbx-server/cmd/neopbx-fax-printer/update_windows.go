//go:build windows

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type winUpdate struct{}

func newUpdateSystem() updateSystem { return winUpdate{} }

func (winUpdate) alive(pid int) bool {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		// Gone; a process this account may not open is not the account's app
		return false
	}
	defer windows.CloseHandle(h)
	ev, _ := windows.WaitForSingleObject(h, 0)
	return ev == uint32(windows.WAIT_TIMEOUT)
}

// updateUnderWay is the event a start of the app looks for
// (apps/mobile/windows/runner/single_instance.cpp).
const updateUnderWay = `Local\org.neopbx.app.update`

func (winUpdate) holdStarts() func() {
	name, err := windows.UTF16PtrFromString(updateUnderWay)
	if err != nil {
		return func() {}
	}
	h, err := windows.CreateEvent(nil, 1, 0, name)
	if h == 0 {
		fmt.Fprintln(os.Stderr, "update: starts are not held back:", err)
		return func() {}
	}
	var once sync.Once
	release := func() { once.Do(func() { _ = windows.CloseHandle(h) }) }
	time.AfterFunc(holdStartsFor, release)
	return release
}

// imagePath is a process's program, or "" when it cannot be read.
func imagePath(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n := uint32(len(buf))
	if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

func (winUpdate) running(dir, name string) (here, others int, err error) {
	var mine uint32
	if err := windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &mine); err != nil {
		return 0, 0, err
	}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return 0, 0, err
	}
	defer windows.CloseHandle(snap)
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	prefix := strings.ToLower(filepath.Clean(dir)) + `\`
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if !strings.EqualFold(windows.UTF16ToString(e.ExeFile[:]), name) || e.ProcessID == windows.GetCurrentProcessId() {
			continue
		}
		// One whose program cannot be read counts: better a refused update than files replaced under it
		if path := imagePath(e.ProcessID); path != "" && !strings.HasPrefix(strings.ToLower(path), prefix) {
			continue
		}
		var session uint32
		if windows.ProcessIdToSessionId(e.ProcessID, &session) == nil && session == mine {
			here++
		} else {
			others++
		}
	}
	return here, others, nil
}

// shellExecuteInfo is SHELLEXECUTEINFOW.
type shellExecuteInfo struct {
	size       uint32
	mask       uint32
	hwnd       windows.Handle
	verb       *uint16
	file       *uint16
	parameters *uint16
	directory  *uint16
	show       int32
	instApp    windows.Handle
	idList     uintptr
	class      *uint16
	keyClass   windows.Handle
	hotKey     uint32
	icon       windows.Handle
	process    windows.Handle
}

var procShellExecuteEx = windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")

func (winUpdate) elevate(exe string, args []string) (int, error) {
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = syscall.EscapeArg(a)
	}
	verb, _ := windows.UTF16PtrFromString("runas")
	file, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return 0, err
	}
	params, err := windows.UTF16PtrFromString(strings.Join(quoted, " "))
	if err != nil {
		return 0, err
	}
	const seeMaskNoCloseProcess, seeMaskNoAsync, seeMaskFlagNoUI = 0x40, 0x100, 0x400
	info := shellExecuteInfo{mask: seeMaskNoCloseProcess | seeMaskNoAsync | seeMaskFlagNoUI, verb: verb, file: file, parameters: params}
	info.size = uint32(unsafe.Sizeof(info))
	if r, _, e := procShellExecuteEx.Call(uintptr(unsafe.Pointer(&info))); r == 0 {
		if errors.Is(e, windows.ERROR_CANCELLED) {
			return 0, errPromptDeclined
		}
		return 0, e
	}
	defer windows.CloseHandle(info.process)
	if _, err := windows.WaitForSingleObject(info.process, windows.INFINITE); err != nil {
		return 0, err
	}
	var code uint32
	if err := windows.GetExitCodeProcess(info.process, &code); err != nil {
		return 0, err
	}
	return int(code), nil
}

// adminDirSDDL lets administrators and the system do everything and the
// accounts read (they read the result, and the account's waiting program
// runs from there); nothing is inherited from the parent. privateDirSDDL
// leaves the accounts out, until what is in the folder is checked.
const (
	adminDirSDDL   = "O:BAD:P(A;OICI;FA;;;BA)(A;OICI;FA;;;SY)(A;OICI;0x1200a9;;;BU)"
	privateDirSDDL = "O:BAD:P(A;OICI;FA;;;BA)(A;OICI;FA;;;SY)"
)

func (winUpdate) makeAdminDir(path string, readable bool) error {
	sddl := privateDirSDDL
	if readable {
		sddl = adminDirSDDL
	}
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return err
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	// Fails when the folder exists: only a folder made now can be this step's
	return windows.CreateDirectory(p, &sa)
}

// letAccountsRead gives the folder adminDirSDDL's access list; Windows
// carries the accounts' read on to what is in it.
func (winUpdate) letAccountsRead(path string) error {
	sd, err := windows.SecurityDescriptorFromString(adminDirSDDL)
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil)
}

// The rights that change a folder or what is in it.
const folderWrite = 0x2 | 0x4 | 0x10 | 0x40 | 0x100 | windows.DELETE | windows.WRITE_DAC | windows.WRITE_OWNER |
	windows.GENERIC_ALL | windows.GENERIC_WRITE

// trustedInstaller may change the install folder, which Windows' own folders give it.
const trustedInstaller = "S-1-5-80-956008885-3418522649-1831038044-1853292631-2271478464"

func (winUpdate) proveAdminDir(path string, installFolder bool) error {
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	allowed := func(sid *windows.SID) bool {
		s := sid.String()
		return s == "S-1-5-32-544" || s == "S-1-5-18" || installFolder && s == trustedInstaller
	}
	owner, _, err := sd.Owner()
	if err != nil {
		return err
	}
	if !allowed(owner) {
		return fmt.Errorf("%s belongs to %s", path, owner)
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	if dacl == nil {
		return fmt.Errorf("%s has no access list: everyone may change it", path)
	}
	for i := uint32(0); i < uint32(dacl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(dacl, i, &ace); err != nil {
			return err
		}
		switch ace.Header.AceType {
		case windows.ACCESS_DENIED_ACE_TYPE:
			continue
		case windows.ACCESS_ALLOWED_ACE_TYPE:
		default:
			return fmt.Errorf("%s has an entry of type %d", path, ace.Header.AceType)
		}
		// Only for what is made inside: this step makes its folders with their own descriptor
		if ace.Header.AceFlags&windows.INHERIT_ONLY_ACE != 0 {
			continue
		}
		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
		if uint32(ace.Mask)&folderWrite != 0 && !allowed(sid) {
			return fmt.Errorf("%s lets %s change it", path, sid)
		}
	}
	return nil
}

func (winUpdate) noLinks(path string) error {
	path = filepath.Clean(path)
	vol := filepath.VolumeName(path)
	if vol == "" || len(vol) > 2 {
		// Only a drive's path: no network share or device path
		return fmt.Errorf("%s is not on a drive", path)
	}
	at := vol + `\`
	for _, part := range strings.Split(strings.TrimPrefix(path[len(vol):], `\`), `\`) {
		if part == "" {
			continue
		}
		at = filepath.Join(at, part)
		p, err := windows.UTF16PtrFromString(at)
		if err != nil {
			return err
		}
		attrs, err := windows.GetFileAttributes(p)
		if err != nil {
			return err
		}
		if attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return fmt.Errorf("%s is a link or junction", at)
		}
	}
	return nil
}

func startDetached(exe string, args []string, configure func(*exec.Cmd)) (int, error) {
	cmd := exec.Command(exe, args...)
	configure(cmd)
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	pid := cmd.Process.Pid
	_ = cmd.Process.Release()
	return pid, nil
}

func (winUpdate) start(exe string, args []string) (int, error) {
	return startDetached(exe, args, detach)
}

func (winUpdate) startGUI(exe string, args []string) (int, error) {
	return startDetached(exe, args, detachGUI)
}

func (winUpdate) run(exe string, args []string) (int, error) {
	cmd := exec.Command(exe, args...)
	hideWindow(cmd)
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode(), nil
	}
	if err != nil {
		return 0, err
	}
	return 0, nil
}

func (winUpdate) msiexec() string {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		dir = `C:\Windows\System32`
	}
	return filepath.Join(dir, "msiexec.exe")
}
