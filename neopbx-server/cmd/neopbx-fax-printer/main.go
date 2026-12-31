// Command neopbx-fax-printer is the printer "NeoPBX Fax" of the desktop
// app (docs/desktop-fax.md, package faxprinter). The app starts it, reads
// one line from its standard output (the port and the token of the app's
// channel) and talks to it on the loopback address; it ends when its
// standard input closes, that is when the app is gone. Printouts made
// while it is not running wait in the system's print queue.
//
//	neopbx-fax-printer run --dir <the app's data>/fax-printer [--manage=false] [--media=letter] [--icons=DIR]
//	neopbx-fax-printer serve --port=8631 --secret=<32 or more characters>   (the conformance tests)
//	neopbx-fax-printer paper-printers --dir DIR --for WHOM                    (this computer's printers, as JSON)
//	neopbx-fax-printer paper-print --dir DIR --for WHOM --job N --printer NAME < PDF (prints a fax, one line of JSON a change)
//	neopbx-fax-printer paper-drop --dir DIR --for WHOM --job N                (takes a fax back that is not printed yet)
//	neopbx-fax-printer remove --dir <the app's data>/fax-printer            (the uninstallers)
package main

import (
	"bufio"
	"cmp"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/faxprinter"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	// pkexec's prompt names the admin steps (the polkit actions of the deb and rpm), and polkit cannot
	// limit the arguments: as root from pkexec this program does those steps and nothing else
	if os.Getenv("PKEXEC_UID") != "" && os.Geteuid() == 0 && !runsThroughPkexec(os.Args[1]) {
		fmt.Fprintln(os.Stderr, "from the admin prompt this program only runs cups-setup and install-update")
		os.Exit(2)
	}
	switch os.Args[1] {
	case "run":
		code := runCmd(os.Args[2:])
		flushLog()
		os.Exit(code)
	case "serve":
		os.Exit(serveCmd(os.Args[2:]))
	case "remove":
		os.Exit(removeCmd(os.Args[2:]))
	case "admin-step":
		// Windows: the administrator's step, which the program starts itself with raised rights
		os.Exit(faxprinter.RunAdminStep(os.Args[2:]))
	case "dnd":
		os.Exit(dndCmd())
	case "add":
		os.Exit(addCmd(os.Args[2:]))
	case "cups-setup":
		os.Exit(cupsSetupCmd(os.Args[2:]))
	case "background":
		os.Exit(backgroundCmd(os.Args[2:]))
	case "release-build":
		os.Exit(releaseBuildCmd())
	case "check-update":
		os.Exit(checkUpdateCmd(os.Args[2:]))
	case "update":
		os.Exit(updateCmd(os.Args[2:]))
	case "can-install-update":
		os.Exit(canInstallUpdateCmd())
	case "install-update":
		os.Exit(installUpdateCmd(os.Args[2:]))
	case "finish-update":
		os.Exit(finishUpdateCmd(os.Args[2:]))
	case "paper-printers":
		os.Exit(paperPrintersCmd(os.Args[2:]))
	case "paper-print":
		os.Exit(paperPrintCmd(os.Args[2:]))
	case "paper-drop":
		os.Exit(paperDropCmd(os.Args[2:]))
	case "proxy":
		os.Exit(proxyCmd(os.Args[2:]))
	case "render":
		// Windows: draws one printout's pages, started by the printer itself
		faxprinter.ServeRender(os.Stdin, os.Stdout)
		return
	case "log-folder", "policy", "administrator", "drop-entries":
		os.Exit(windowsCmd(os.Args[1], os.Args[2:]))
	}
	usage()
}

func runsThroughPkexec(command string) bool {
	return command == "cups-setup" || command == "install-update"
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: neopbx-fax-printer run --dir DIR | add --dir DIR [--admin] [--account NAME] | remove --dir DIR [--admin] [--discard] | dnd | serve --port N --secret S | background on|off --dir DIR | cups-setup add|remove --dir DIR (as root, from the admin prompt) | check-update --dir DIR --name FILE --version V | update helper|raised|finish|wait ... | proxy (Windows: the desktop app's update) | can-install-update | install-update (as root, from the admin prompt) | finish-update ... (Linux: the update of a deb or rpm)")
	os.Exit(2)
}

// control keeps the printer of a folder in the system. On Linux and macOS
// CUPS's queue carries the secret in its address: a new one each time the
// queue goes in, none while it is out.
func control(dir string, st *faxprinter.State, reg faxprinter.Registration, manage bool, serve func(string), fresh func() string) *faxprinter.Control {
	c := &faxprinter.Control{Setup: setup(dir, reg.SID), Reg: reg, Manage: manage,
		Log: func(line string) { fmt.Fprintf(os.Stderr, "%s %s\n", time.Now().UTC().Format(time.RFC3339), line) },
		OnRegistered: func(in bool, queue string) error {
			if st.Registered == in && st.Queue == queue && (!in || faxprinter.HasState(dir)) {
				return nil
			}
			next := *st
			next.Registered, next.Queue = in, queue
			if err := faxprinter.SaveState(dir, next); err != nil {
				return err
			}
			*st = next
			return nil
		}}
	if runtime.GOOS == "windows" || !manage {
		return c
	}
	c.Fresh = fresh
	c.SetSecret = serve
	if !st.Registered {
		c.Reg.Secret = ""
	}
	return c
}

// readSecretLine reads the app's first line, {"secret": "..."}: "" when
// there is none or it is not a secret.
func readSecretLine(r *bufio.Reader) string {
	line, err := r.ReadString('\n')
	if err != nil && line == "" {
		return ""
	}
	var v struct {
		Secret string `json:"secret"`
	}
	if json.Unmarshal([]byte(line), &v) != nil {
		// A plain line, as a person types it for add
		v.Secret = strings.TrimSpace(line)
	}
	if !faxprinter.SecretOK(v.Secret) {
		return ""
	}
	return v.Secret
}

// addCmd puts the printer of a folder into the system, as the app does at
// sign-in. An administrator may set it up for another Windows account
// (--account) with that account's folder: what the admin prompt of the
// account's own app does.
func addCmd(args []string) int {
	fs := flag.NewFlagSet("add", flag.ExitOnError)
	dir := fs.String("dir", "", "the printer's folder in the app's data")
	admin := fs.Bool("admin", false, "ask for the system's admin prompt")
	acct := fs.String("account", "", "Windows: the account the printer is for (run as an administrator)")
	_ = fs.Parse(args)
	if *dir == "" {
		usage()
	}
	// The account the printer is for: the running one, or another one an administrator sets it up for
	forUser, forSID := "", ""
	if *acct != "" {
		if runtime.GOOS != "windows" {
			fmt.Fprintln(os.Stderr, "--account is for Windows")
			return 2
		}
		sid, err := faxprinter.AccountSID(*acct)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		forUser, forSID = *acct, sid
	}
	other := forSID != "" && forSID != faxprinter.WindowsSID()
	// Another account's folder is read, never written: that account's app keeps its state
	st := faxprinter.ReadState(*dir)
	if !other {
		if !mayChange(*dir) {
			fmt.Fprintln(os.Stderr, notMine)
			return 2
		}
		var err error
		if st, err = faxprinter.LoadState(*dir); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	// CUPS's queue takes the secret the app keeps, on standard input; Windows' printer has none
	secret := ""
	if runtime.GOOS != "windows" {
		if secret = readSecretLine(bufio.NewReader(os.Stdin)); secret == "" {
			fmt.Fprintln(os.Stderr, "add: the secret the app keeps for the printer, on standard input")
			return 2
		}
	}
	reg := registration(st, secret)
	if forSID != "" {
		reg.User, reg.SID = forUser, forSID
	}
	c := control(*dir, &st, reg, true, func(string) {}, func() string { return secret })
	if other {
		fmt.Fprintln(os.Stderr, "printer: another account's folder: nothing is written there, that account's app keeps its state")
		c.OnRegistered = func(bool, string) error { return nil }
	}
	return report(c.Apply(true, *admin), faxprinter.StateReady)
}

// notMine is why a program with the administrators' rights changes nothing in a folder.
const notMine = "printer: the folder is not in this account's own folders, or a link is on its way: nothing is changed"

// mayChange says whether this program may write and delete in a printer
// folder and, on Windows, in the spool folders in the local AppData that go
// with it (P140): a program with the administrators' rights only in its own
// account's folders, with no link on the way.
func mayChange(dir string) bool {
	var roaming, local string
	if runtime.GOOS == "windows" {
		roaming, local = faxprinter.AccountAppData(faxprinter.WindowsSID())
	}
	return allMayChange(changePaths(dir, runtime.GOOS == "windows", roaming, local), faxprinter.MayChange)
}

// changePaths are the folders a printer folder's commands write and delete
// in: the folder and, on Windows, the spool and taken folders of its spool
// file, which may be in the local AppData (P140).
func changePaths(dir string, windows bool, roaming, local string) []string {
	paths := []string{dir}
	if windows {
		spool := faxprinter.LocalSpoolFile(dir, roaming, local)
		paths = append(paths, filepath.Dir(spool), faxprinter.SpoolTaken(spool))
	}
	return paths
}

func allMayChange(paths []string, may func(string) bool) bool {
	for _, p := range paths {
		if !may(p) {
			return false
		}
	}
	return true
}

// report prints the printer's state as JSON; the exit code is 0 for the wanted state, 3 otherwise.
func report(st faxprinter.Status, want string) int {
	b, _ := json.Marshal(st)
	fmt.Println(string(b))
	if st.State != want {
		return 3
	}
	return 0
}

// account is the person who runs the printer: the name without a Windows domain.
func account() string {
	u, err := user.Current()
	if err != nil {
		return "user"
	}
	name := u.Username
	if i := strings.LastIndexByte(name, '\\'); i >= 0 {
		name = name[i+1:]
	}
	return name
}

func setup(dir, sid string) faxprinter.Setup {
	if runtime.GOOS == "windows" {
		current, target := windowsSpools(dir, sid)
		return faxprinter.Windows{Spool: current, Target: target}
	}
	return &faxprinter.CUPS{Socket: faxprinter.FindCUPSSocket(), Darwin: runtime.GOOS == "darwin",
		Program: func() (string, error) { return adminProgram(dir) }, Dir: dir}
}

// windowsSpools are the Windows printer's spool files for a printer
// folder and an account (P140, P140b): the one it writes to now, and the
// one in the local AppData that an administrator's step points it at. A
// printer set up under the earlier folder goes on writing there until then.
func windowsSpools(dir, sid string) (current, target string) {
	roaming, local := faxprinter.AccountAppData(sid)
	target = faxprinter.LocalSpoolFile(dir, roaming, local)
	place := faxprinter.SpoolPlace{Dir: dir, New: target, Printers: faxprinter.Windows{}.Printers, Redirected: faxprinter.RoamingRedirected(sid)}
	return place.Current(), target
}

// adminProgram is this program as the admin step runs it as root. An
// AppImage's files sit in a mount only its account may read, so the
// program goes into the account's folder first: a new copy for each step,
// never one that lay there.
func adminProgram(dir string) (string, error) {
	self, err := os.Executable()
	if err != nil || os.Getenv("APPIMAGE") == "" {
		return self, err
	}
	b, err := os.ReadFile(self)
	if err != nil {
		return "", err
	}
	to := filepath.Join(dir, "admin", "neopbx-fax-printer")
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(filepath.Dir(to), "new-*")
	if err != nil {
		return "", err
	}
	_, err = f.Write(b)
	if err = errors.Join(err, f.Chmod(0o700), f.Close()); err == nil {
		err = os.Rename(f.Name(), to)
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return "", err
	}
	return to, nil
}

func registration(st faxprinter.State, secret string) faxprinter.Registration {
	r := faxprinter.Registration{User: account(), Port: st.Port, Secret: secret, Queue: st.Queue}
	if runtime.GOOS == "windows" {
		r.SID = faxprinter.WindowsSID()
	}
	return r
}

func icons(dir string) map[int][]byte {
	out := map[int][]byte{}
	for _, size := range []int{48, 128, 512} {
		if b, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf("%dx%d.png", size, size))); err == nil && dir != "" {
			out[size] = b
		}
	}
	return out
}

func newServer(st faxprinter.State, secret, media, iconDir string, jobs *faxprinter.Jobs, onDoc func(faxprinter.Document)) *faxprinter.Server {
	s := &faxprinter.Server{Jobs: jobs, Secret: secret, AppToken: faxprinter.NewSecret(), User: account(),
		MaxBody: 520 << 20, Icons: icons(iconDir), Log: func(line string) { fmt.Fprintln(os.Stderr, line) }}
	defaultMedia := faxprinter.MediaA4
	if media == "letter" {
		defaultMedia = faxprinter.MediaLetter
	}
	s.Printer = faxprinter.NewPrinter(faxprinter.PrinterOptions{Info: faxprinter.PrinterName, UUID: st.UUID, MaxBytes: 512 << 20,
		DefaultMedia: defaultMedia, OnDocument: onDoc,
		IconURI: func(size int) string { return fmt.Sprintf("http://127.0.0.1:%d/icon-%d.png", s.Port(), size) }})
	return s
}

func runCmd(args []string) int {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	dir := fs.String("dir", "", "the printer's folder in the app's data")
	manage := fs.Bool("manage", true, "put the printer into the system and take it out")
	media := fs.String("media", "a4", "a4 or letter: the paper the printer starts with")
	iconDir := fs.String("icons", "", "a folder with the printer's icons 48x48.png, 128x128.png and 512x512.png")
	debug := fs.Bool("debug", false, "log every request the printer gets, without its secret")
	background := fs.Bool("background", false, "run from the account's sign-in, apart from the app (P94)")
	_ = fs.Parse(args)
	if *dir == "" {
		usage()
	}
	if *background && !canStartAgent() {
		return refuseElevatedStart()
	}
	if !mayChange(*dir) {
		fmt.Fprintln(os.Stderr, notMine)
		return 2
	}
	if *background {
		// One program at sign-in a folder, decided by the folder's lock alone: launchd's and the one the
		// app starts can start at once, and whatever answers on a port says nothing about who runs
		locked, err := lockAgent(*dir)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		if !locked {
			return 0
		}
		// No program of the account runs: an agent.json left behind (a crash, a sign-out) goes
		_ = os.Remove(agentFile(*dir))
		// The copy an update put aside while the earlier program still ran goes once that program has ended:
		// this one holds the folder's lock, so none of an earlier build runs from there any more
		if self, err := os.Executable(); err == nil && strings.EqualFold(filepath.Dir(self), filepath.Join(*dir, "agent")) {
			_ = os.Remove(self + ".old")
		}
		logToFolder(*dir)
		// The app went without its uninstaller (moved to the bin, deleted) and stayed away: the printer
		// goes with it. Missing at one start (an update, a renamed AppImage, a disk not mounted yet) is
		// not gone (P149)
		if appUninstalled(*dir) && leaveWithApp(*dir) {
			return 0
		}
		if days, gone := appMissingDays(*dir, time.Now()); gone && days >= appGoneDays && leaveWithApp(*dir) {
			return 0
		}
	}
	st, err := faxprinter.LoadState(*dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	stdin := bufio.NewReader(os.Stdin)
	secret := ""
	if !*background {
		secret = readSecretLine(stdin)
	} else if st.Registered && runtime.GOOS != "windows" {
		secret = keyStore(*dir).Load()
	}
	if !st.Registered {
		secret = ""
	}
	// A program that ends cleanly takes its mark away: one left behind means the program before ended
	// without its cleanup
	mark := runningMark(*dir)
	_, markErr := os.Stat(mark)
	unclean := markErr == nil
	if err := faxprinter.WriteOwnFile(mark, []byte(strconv.Itoa(os.Getpid()))); err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
	quit := make(chan struct{})
	jobs := faxprinter.NewJobs()
	// Printouts an earlier program held when it ended are lost: the app says how many
	lost := jobs.KeepHeld(*dir, func(err error) { fmt.Fprintln(os.Stderr, err) })
	var s *faxprinter.Server
	var port int
	for attempt := 0; ; attempt++ {
		s = newServer(st, secret, *media, *iconDir, jobs, jobs.Add)
		s.Debug = *debug
		s.Control = control(*dir, &st, registration(st, secret), *manage, s.SetSecret, faxprinter.NewSecret)
		s.Dir = *dir
		if *background {
			s.Background = true
			s.Wake = wakeApp
			var once sync.Once
			s.Quit = func() { once.Do(func() { close(quit) }) }
			if s.Control.Fresh != nil {
				keepForSignIn(s.Control, keyStore(*dir))
			}
		}
		port, err = s.Listen(st.Port)
		if err == nil {
			break
		}
		if attempt >= 5 || !errors.Is(err, syscall.EADDRINUSE) && !strings.Contains(err.Error(), "address already in use") && !strings.Contains(err.Error(), "Only one usage") {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		if *background && st.Registered && runtime.GOOS != "windows" {
			// The queue sends to this port: what waits in it stays held, and nothing is released until the
			// queue sends to the port this program moves to, which the set-up step does (P149)
			if err := s.Control.HoldWaiting(); err != nil {
				fmt.Fprintln(os.Stderr, "the waiting prints were not held:", err)
			}
			fmt.Fprintf(os.Stderr, "%s the printer's port %d is taken by another program; the printer moves to another port\n", time.Now().UTC().Format(time.RFC3339), st.Port)
		}
		// Another program took the port: the printer moves, and the system learns the new address at the next set-up
		st.Port = faxprinter.RandomPort()
		if err := faxprinter.SaveState(*dir, st); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	// The program before this one ended without its cleanup (a crash, a kill): a print on its way then
	// could take the queue's secret to another program, so the queue gets a new one where the account
	// may change it itself (P149a)
	s.Control.Rotate = unclean
	// Before the program ends, however it was asked to, CUPS holds what waits: no print goes to the port
	// while nothing of the account answers on it (P149)
	holdWaiting := func() {
		if err := s.Control.HoldWaiting(); err != nil {
			fmt.Fprintln(os.Stderr, "the waiting prints were not held:", err)
		}
	}
	// Linux and macOS: CUPS sends the account's prints one at a time, only to this program, only for an app (P149)
	stopGate := func() {}
	if runtime.GOOS != "windows" {
		stop, done := make(chan struct{}), make(chan struct{})
		go func() { s.RunGate(stop); close(done) }()
		stopGate = func() { close(stop); <-done }
	}
	stopSpool := func() {}
	if runtime.GOOS == "windows" {
		// Windows' printer writes PDFs into the account's folder, one job at a time (faxprinter.Spool)
		var name atomic.Value
		name.Store(cmp.Or(st.Queue, faxprinter.PrinterName))
		var mu sync.Mutex
		var sp *faxprinter.Spool
		var stop, done chan struct{}
		// One renderer waits loaded for the next print, from the program's start on, unless the person
		// turned "Keep the fax preview ready" off
		renderer := faxprinter.NewWarmRenderer()
		renderer.SetReady(!s.Mode().PreviewOff)
		s.Preview = renderer.SetReady
		// With milliseconds: the steps from a print to the window are seconds apart
		spoolLog := func(line string) {
			fmt.Fprintf(os.Stderr, "%s %s\n", time.Now().UTC().Format("2006-01-02T15:04:05.000Z"), line)
		}
		renderer.Log = spoolLog
		run := func(file string) {
			sp = &faxprinter.Spool{File: file, Dir: faxprinter.SpoolTaken(file), Jobs: jobs,
				Render: renderer.Render, Log: spoolLog,
				Queue: faxprinter.WindowsQueue(func() string { return name.Load().(string) })}
			s.Control.AttachSpool(sp)
			if *background {
				// Jobs stay held in the spooler until an app shows them; meanwhile the app is opened
				sp.Ready, sp.Knock = s.AppConnected, s.Knock
			}
			stop, done = make(chan struct{}), make(chan struct{})
			go func(sp *faxprinter.Spool, stop, done chan struct{}) { sp.Run(stop); close(done) }(sp, stop, done)
		}
		// Already on the local file: a printout or folder an earlier move left in the old place goes along now
		if w := s.Control.Setup.(faxprinter.Windows); !w.MovePending() {
			faxprinter.SettleSpool(*dir, w.Spool, func(line string) { fmt.Fprintln(os.Stderr, line) })
		}
		run(s.Control.Setup.(faxprinter.Windows).Spool)
		told := s.Control.OnRegistered
		s.Control.OnRegistered = func(in bool, queue string) error {
			if queue != "" {
				name.Store(queue)
			}
			mu.Lock()
			sp.Tidy()
			mu.Unlock()
			return told(in, queue)
		}
		// An administrator pointed the printer at the local folder (P140b): the spool follows it there
		s.Control.OnMoved = func(setup faxprinter.Setup) {
			mu.Lock()
			defer mu.Unlock()
			close(stop)
			<-done
			file := setup.(faxprinter.Windows).Spool
			faxprinter.SettleSpool(*dir, file, func(line string) { fmt.Fprintln(os.Stderr, line) })
			run(file)
		}
		// The spool folder goes when the program does, so the spooler keeps what is printed meanwhile
		stopSpool = func() {
			defer renderer.Close()
			mu.Lock()
			defer mu.Unlock()
			close(stop)
			<-done
		}
	}
	if *background {
		// Listening for the end before anyone can find the program: a signal right after it is found
		// ends it with a failure too, which systemd and launchd start again
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, endSignals(runtime.GOOS)...)
		// Found by the app in the account's own folder
		info, _ := json.Marshal(agentInfo{PID: os.Getpid(), Port: port, Token: s.AppToken, Version: selfVersion()})
		if err := faxprinter.WriteOwnFile(agentFile(*dir), info); err != nil {
			fmt.Fprintln(os.Stderr, err)
			stopGate()
			stopSpool()
			s.Close()
			return 1
		}
		s.Lost.Store(int64(lost))
		fmt.Fprintf(os.Stderr, "%s the printer at sign-in takes printouts on port %d\n", time.Now().UTC().Format(time.RFC3339), port)
		code := 0
		// The app's package removed while this program runs: it goes after its cleanup (#2494)
		uninstalled := make(chan struct{})
		watchDone := make(chan struct{})
		defer close(watchDone)
		go func() {
			t := time.NewTicker(appCheckEvery)
			defer t.Stop()
			for {
				select {
				case <-watchDone:
					return
				case <-t.C:
					if !appUninstalled(*dir) {
						continue
					}
					// Prints that wait stay with their printer: this program keeps them, and the next
					// sign-in looks again
					if st, err := faxprinter.LoadState(*dir); err == nil && jobsWait(*dir, st) {
						fmt.Fprintln(os.Stderr, time.Now().UTC().Format(time.RFC3339), "NeoPBX was removed; its fax printer stays while prints wait in it")
						return
					}
					close(uninstalled)
					return
				}
			}
		}()
		leave := false
		select {
		case <-quit:
		case <-sig:
			// Ended from outside (sign-out, shutdown, a kill): the system starts it again unless the session ends
			code = signalExit
		case <-uninstalled:
			leave = true
		}
		stopGate()
		holdWaiting()
		stopSpool()
		s.Close()
		_ = os.Remove(agentFile(*dir))
		_ = os.Remove(mark)
		if leave {
			// systemd ends this program when leaveWithApp stops its service: the default action again
			signal.Reset(endSignals(runtime.GOOS)...)
			// False when only an administrator may take the queue out: the program ends anyway, and the
			// next sign-in tries again
			_ = leaveWithApp(*dir)
		}
		return code
	}
	fmt.Println(hello(port, s.AppToken, st.Registered, s.Control.Waiting(), lost))
	_, _ = io.Copy(io.Discard, stdin)
	jobs.WaitForDecision()
	stopGate()
	holdWaiting()
	stopSpool()
	s.Close()
	_ = os.Remove(mark)
	return 0
}

// runningMark is the file a running program keeps in the printer's folder
// and takes away when it ends cleanly.
func runningMark(dir string) string { return filepath.Join(dir, "running") }

// signalExit is the program at sign-in's code when something ended it
// from outside: not 0, so systemd's Restart=on-failure and launchd's
// KeepAlive SuccessfulExit=false start it again.
const signalExit = 1

// endSignals are the signals the program at sign-in ends on, holding what
// waits first. Not on Windows: Go's runtime answers a log-off or shutdown
// for a program that waits for SIGTERM by holding Windows until it ends,
// and the session's end must never wait (P141). Without it Windows ends
// the program at once, and the Windows spooler keeps what waits anyway.
func endSignals(goos string) []os.Signal {
	if goos == "windows" {
		return []os.Signal{os.Interrupt}
	}
	return []os.Signal{os.Interrupt, syscall.SIGTERM, syscall.SIGHUP}
}

func hello(port int, token string, registered bool, waiting *faxprinter.Waiting, lost int) string {
	response := map[string]any{"port": port, "token": token, "registered": registered}
	if registered && waiting != nil {
		response["waiting"] = waiting
	}
	if lost > 0 {
		response["lost"] = lost
	}
	raw, _ := json.Marshal(response)
	return string(raw)
}

func serveCmd(args []string) int {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	port := fs.Int("port", 8631, "the port on 127.0.0.1")
	secret := fs.String("secret", "", "the secret in the printer's address")
	_ = fs.Parse(args)
	if !faxprinter.SecretOK(*secret) {
		fmt.Fprintln(os.Stderr, "--secret: 32 to 128 characters of A-Z, a-z, 0-9, _ and -")
		return 2
	}
	enc := json.NewEncoder(os.Stdout)
	s := newServer(faxprinter.State{UUID: "urn:uuid:00000000-0000-4000-8000-000000000001"}, *secret, "a4", "", faxprinter.NewJobs(),
		func(d faxprinter.Document) {
			p, err := faxprinter.Convert(d)
			if err != nil {
				_ = enc.Encode(map[string]any{"name": d.Name, "format": d.Format, "error": err.Error()})
				return
			}
			_ = enc.Encode(map[string]any{"name": d.Name, "format": d.Format, "media": d.Media, "pages": len(p.Pages)})
		})
	got, err := s.Listen(*port)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	_ = enc.Encode(map[string]any{"listening": fmt.Sprintf("ipp://127.0.0.1:%d/ipp/print/%s", got, *secret)})
	select {}
}

func removeCmd(args []string) int {
	fs := flag.NewFlagSet("remove", flag.ExitOnError)
	dir := fs.String("dir", "", "the printer's folder in the app's data")
	admin := fs.Bool("admin", false, "ask for the system's admin prompt")
	discard := fs.Bool("discard", false, "also end the printer at sign-in when it holds printouts (the uninstaller)")
	_ = fs.Parse(args)
	if *dir == "" {
		usage()
	}
	// The printer never ran for this account: there is nothing to remove
	if !faxprinter.HasState(*dir) {
		return 0
	}
	// The removal acts for the running account: in another account's folder it writes, deletes and ends
	// nothing (an administrator takes that account's printer out with admin-step remove --sid)
	if !mayChange(*dir) {
		fmt.Fprintln(os.Stderr, notMine)
		return 2
	}
	st, err := faxprinter.LoadState(*dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	// The printer at sign-in goes with the printer. The uninstaller (--discard) goes on whatever it finds: a
	// program at sign-in that does not answer (an agent.json from another start) is ended by its path, and the
	// printer and its start at sign-in go all the same; the exit code says what could not be done
	incomplete := false
	if err := stopAgent(*dir, *discard); err != nil {
		fmt.Fprintln(os.Stderr, err)
		if !*discard {
			return 1
		}
		if n, err := endAgentPrograms(*dir); err != nil || n == 0 {
			fmt.Fprintln(os.Stderr, "the printer at sign-in could not be ended:", err)
			incomplete = true
		} else {
			fmt.Fprintf(os.Stderr, "ended %d program(s) at sign-in that did not answer\n", n)
			_ = os.Remove(agentFile(*dir))
		}
	}
	if err := autostart(*dir).Disable(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		if !*discard {
			return 1
		}
		incomplete = true
	}
	c := control(*dir, &st, registration(st, ""), true, func(string) {}, faxprinter.NewSecret)
	out := c.Apply(false, *admin)
	if out.State != faxprinter.StateOff {
		return report(out, faxprinter.StateOff)
	}
	// The printer is out: its secret and spool go too
	if runtime.GOOS != "windows" {
		if err := keyStore(*dir).Delete(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	if err := faxprinter.Forget(*dir); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if w, ok := c.Setup.(faxprinter.Windows); ok {
		// Both folders: the one it wrote to, and the local one it was to move to
		for _, spool := range []string{w.Spool, w.Target} {
			if spool == "" {
				continue
			}
			if err := faxprinter.ForgetSpool(spool); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
		}
	}
	// The uninstaller takes the copy of the program at sign-in and its files too (#1985)
	if *discard && !incomplete {
		for _, name := range []string{"agent", "agent.host", "agent.lock", "agent.log", "agent.log.1"} {
			if err := os.RemoveAll(filepath.Join(*dir, name)); err != nil {
				fmt.Fprintln(os.Stderr, err)
				incomplete = true
			}
		}
	}
	if incomplete {
		fmt.Fprintln(os.Stderr, "printer: the removal is not complete, see above")
		report(out, faxprinter.StateOff)
		return 4
	}
	return report(out, faxprinter.StateOff)
}
