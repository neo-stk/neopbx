//go:build windows

package faxprinter

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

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

// elevatedStep runs the administrator's step as this program, asking
// Windows once for an administrator's rights. Its arguments go on the
// command line as data (each quoted by Windows' own rules), and the step
// says why it failed over a pipe this side made: its exit code is the cause,
// the words are for the log.
func elevatedStep(s AdminStep) stepOutcome {
	exe, err := os.Executable()
	if err != nil {
		return failed(err)
	}
	nonce := make([]byte, 16)
	if _, err := rand.Read(nonce); err != nil {
		return failed(err)
	}
	name := `\\.\pipe\neopbx-step-` + hex.EncodeToString(nonce)
	words, closePipe, err := listenForWords(name)
	if err != nil {
		return failed(err)
	}
	defer closePipe()
	code, err := runAs(exe, append(s.Args(), "--report", name))
	if errors.Is(err, windows.ERROR_CANCELLED) {
		return stepOutcome{Code: stepCancelled, Words: err.Error()}
	}
	if err != nil {
		return failed(fmt.Errorf("asking Windows for an administrator's rights: %w", err))
	}
	o := stepOutcome{Code: code}
	select {
	case w := <-words:
		o.Words = w
	case <-time.After(2 * time.Second):
	}
	return o
}

// listenForWords makes the pipe the raised step writes its words to, read
// once; only this program makes such a pipe (FILE_FLAG_FIRST_PIPE_INSTANCE).
func listenForWords(name string) (<-chan string, func(), error) {
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, nil, err
	}
	const pipeAccessInbound, firstInstance, rejectRemote = 0x1, 0x00080000, 0x8
	h, err := windows.CreateNamedPipe(p, pipeAccessInbound|firstInstance, rejectRemote, 1, 0, 4096, 0, nil)
	if err != nil {
		return nil, nil, err
	}
	out := make(chan string, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := windows.ConnectNamedPipe(h, nil); err != nil && !errors.Is(err, windows.ERROR_PIPE_CONNECTED) {
			return
		}
		var b strings.Builder
		buf := make([]byte, 1024)
		for b.Len() < 4096 {
			var n uint32
			if windows.ReadFile(h, buf, &n, nil) != nil || n == 0 {
				break
			}
			b.Write(buf[:n])
		}
		out <- b.String()
	}()
	// A step that went well says nothing and never connects: the wait for it ends with a connection of
	// this side's own before the pipe closes (closing it under a waiting call would wait as well)
	closePipe := func() {
		if c, err := windows.CreateFile(p, windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING,
			windows.SECURITY_SQOS_PRESENT|windows.SECURITY_IDENTIFICATION, 0); err == nil {
			windows.CloseHandle(c)
		}
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
		windows.CloseHandle(h)
	}
	return out, closePipe, nil
}

// runAs starts exe with args through Windows' prompt for an administrator's
// rights and waits for its exit code.
func runAs(exe string, args []string) (int, error) {
	verb, _ := windows.UTF16PtrFromString("runas")
	file, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return 0, err
	}
	params, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(args))
	if err != nil {
		return 0, err
	}
	const seeMaskNoCloseProcess, seeMaskNoAsync, seeMaskFlagNoUI = 0x40, 0x100, 0x400
	info := shellExecuteInfo{mask: seeMaskNoCloseProcess | seeMaskNoAsync | seeMaskFlagNoUI, verb: verb, file: file, parameters: params}
	info.size = uint32(unsafe.Sizeof(info))
	if r, _, e := procShellExecuteEx.Call(uintptr(unsafe.Pointer(&info))); r == 0 {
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

// RunAdminStep is the raised side: `admin-step add|remove --sid … [--queue
// …] [--report PIPE]`. It checks its arguments, does the step, says its
// words on the pipe and ends with the step's code.
func RunAdminStep(args []string) int {
	s, report, err := ParseAdminStep(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return StepRefused
	}
	if err := askerMayAct(startedBy(), s.SID); err != nil {
		fmt.Fprintln(os.Stderr, err)
		if report != "" {
			sayWords(report, err.Error())
		}
		return StepRefused
	}
	o := runAdminStep(newSpooler(), newStepAccount(), s)
	if o.Words != "" {
		fmt.Fprintln(os.Stderr, o.Words)
		if report != "" {
			sayWords(report, o.Words)
		}
	}
	return o.Code
}

// sayWords writes the step's words to the pipe the asking side made. The
// pipe's other end only identifies this program, it cannot act as it
// (SECURITY_IDENTIFICATION).
func sayWords(pipe, words string) {
	p, err := windows.UTF16PtrFromString(pipe)
	if err != nil {
		return
	}
	h, err := windows.CreateFile(p, windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING,
		windows.SECURITY_SQOS_PRESENT|windows.SECURITY_IDENTIFICATION, 0)
	if err != nil {
		return
	}
	defer windows.CloseHandle(h)
	if len(words) > 2000 {
		words = words[:2000]
	}
	var n uint32
	_ = windows.WriteFile(h, []byte(words), &n, nil)
}

// startedBy reads the account and the rights of the process that started
// this one. The asking program waits for the step, so it is still there; a
// process that took its number after it ended is told apart by its start.
func startedBy() asker {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return asker{}
	}
	defer windows.CloseHandle(snap)
	me := windows.GetCurrentProcessId()
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	parent := uint32(0)
	for err = windows.Process32First(snap, &entry); err == nil; err = windows.Process32Next(snap, &entry) {
		if entry.ProcessID == me {
			parent = entry.ParentProcessID
			break
		}
	}
	if parent == 0 {
		return asker{}
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, parent)
	if err != nil {
		return asker{}
	}
	defer windows.CloseHandle(h)
	// The process now under that number, compared by its start with this one's: what opened is what is read
	parentStart, selfStart := startOf(windows.CurrentProcess()), startOf(windows.CurrentProcess())
	var token windows.Token
	if windows.OpenProcessToken(h, windows.TOKEN_QUERY, &token) != nil {
		return asker{}
	}
	defer token.Close()
	user, err := token.GetTokenUser()
	if err != nil {
		return asker{}
	}
	admin := false
	if groups, err := token.GetTokenGroups(); err == nil {
		for _, g := range groups.AllGroups() {
			if g.Sid.String() == "S-1-5-32-544" && g.Attributes&windows.SE_GROUP_ENABLED != 0 {
				admin = true
			}
		}
	}
	return parentAsker(parentStart, selfStart, user.User.Sid.String(), admin)
}

// startOf reads a process's start: processStart, or a test's own.
var startOf = processStart

// processStart is when a process started; zero when it cannot be read.
func processStart(h windows.Handle) time.Time {
	var created, exited, kernel, user windows.Filetime
	if windows.GetProcessTimes(h, &created, &exited, &kernel, &user) != nil {
		return time.Time{}
	}
	return time.Unix(0, created.Nanoseconds())
}
