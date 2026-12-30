package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/faxprinter"
)

// The desktop app's update on Windows (P155, P155a), as steps of this
// program rather than scripts: managed computers block hidden scripts.
//
//   - helper, as the account: started by the app, it hands the package over
//     and waits, with no time limit, until the app has ended or the app
//     cancels (a call or a fax started meanwhile). For the per-account
//     installer (exe) it then waits for the fax printer programs, runs the
//     installer and starts the app again. For the MSI it asks for the
//     system's prompt once and runs the raised step.
//   - raised, with an administrator's rights, from the install folder: it
//     makes its own folder inside the install folder and proves it (owner,
//     every entry, no link or junction on the way), copies the package and
//     its signed list there, checks them against the release key this
//     program carries, refuses while another person has NeoPBX open, and
//     hands over to a copy of itself in that folder.
//   - finish, raised, from that folder: it waits for the app and its fax
//     printer programs, checks the copy again, runs Windows' own msiexec on
//     it and writes the result where the helper reads it.
//   - wait, as the account, from that folder: the helper's second half for
//     the MSI; it starts the app again once the install is done.

// Exit codes of the raised step, read by the helper.
const (
	raisedOK         = 0
	raisedCheck      = 3 // the package is not the one the signed list names
	raisedOthersOpen = 4 // another person has NeoPBX open
	raisedFailed     = 5
	raisedFolder     = 6 // the folder could not be proven
	raisedCancelled  = 2 // the system's prompt was declined (the helper's own reading)
)

// updateSystem is what the update steps ask of Windows.
type updateSystem interface {
	// alive reports whether the process pid still runs.
	alive(pid int) bool
	// running counts the programs of dir by name (neopbx.exe,
	// neopbx-fax-printer.exe): in this session, and in other sessions.
	running(dir, name string) (here, others int, err error)
	// elevate runs exe with args through the system's prompt and gives its
	// exit code; errPromptDeclined when the person declined.
	elevate(exe string, args []string) (int, error)
	// makeAdminDir makes path with a descriptor that lets only
	// administrators and the system write, and the accounts read when
	// readable; it fails when path exists.
	makeAdminDir(path string, readable bool) error
	// letAccountsRead lets the accounts read path and what is in it.
	letAccountsRead(path string) error
	// proveAdminDir reads path's owner and every entry back and refuses
	// anything that lets another than administrators and the system write.
	proveAdminDir(path string, installFolder bool) error
	// noLinks refuses a link or junction anywhere on path, from its volume.
	noLinks(path string) error
	start(exe string, args []string) (int, error)
	startGUI(exe string, args []string) (int, error)
	run(exe string, args []string) (int, error)
	msiexec() string
	// holdStarts makes a start of the app end at once, until release or
	// holdStartsFor: its program would be in use when the installer comes, which
	// starts the app itself.
	holdStarts() (release func())
}

// holdStartsFor is the longest that starts are held back: an installer that
// hangs must not keep the person from their phone.
const holdStartsFor = 5 * time.Minute

var errPromptDeclined = errors.New("the system's prompt was declined")

// nonceRE is the name of the raised step's folder, chosen by the app.
var nonceRE = regexp.MustCompile(`^[0-9a-f]{32}$`)

// executablePath is this program's own path: the raised step's install
// folder is where it runs from.
var executablePath = os.Executable

// pollEvery is how often the steps look whether the app has ended or cancelled.
var pollEvery = 500 * time.Millisecond

// faxPrinterWait is how long the steps wait for the fax printer programs to
// end once the app has.
var faxPrinterWait = 60 * time.Second

func updateCmd(args []string) int {
	return runUpdate(args, newUpdateSystem())
}

func runUpdate(args []string, sys updateSystem) int {
	if len(args) == 0 {
		usage()
	}
	switch args[0] {
	case "helper":
		return updateHelper(args[1:], sys)
	case "raised":
		return updateRaised(args[1:], sys)
	case "finish":
		return updateFinish(args[1:], sys)
	case "wait":
		return updateWait(args[1:], sys)
	case "clean":
		return updateClean(args[1:])
	}
	usage()
	return 2
}

// updateClean removes the raised steps' folders at uninstall (the MSI runs
// it as the system before its files go; never at an upgrade, while an
// update's own step still runs from there). A link where the folder should
// be goes as a link: nothing is removed through it.
func updateClean(args []string) int {
	a := parseUpdate("clean", args)
	if a.dir == "" {
		usage()
	}
	updates := filepath.Join(filepath.Clean(a.dir), "updates")
	info, err := os.Lstat(updates)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return 0
	case err != nil:
		fmt.Fprintln(os.Stderr, "update clean:", err)
		return 1
	case !info.IsDir() || info.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0:
		err = os.Remove(updates)
	default:
		err = os.RemoveAll(updates)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "update clean:", err)
		return 1
	}
	return 0
}

// updateArgs are the flags the steps share.
type updateArgs struct {
	kind, dir, pkg, source, name, version, result, status, cancel, nonce, work string
	app                                                                        int
	hidden, behind                                                             bool
}

func parseUpdate(step string, args []string) updateArgs {
	var a updateArgs
	fs := flag.NewFlagSet("update "+step, flag.ExitOnError)
	fs.StringVar(&a.kind, "kind", "", "exe or msi")
	fs.StringVar(&a.dir, "dir", "", "the install folder")
	fs.StringVar(&a.pkg, "package", "", "the checked package")
	fs.StringVar(&a.source, "source", "", "the account's folder with the package and its signed list")
	fs.StringVar(&a.name, "name", "", "the package's file name")
	fs.StringVar(&a.version, "version", "", "the version it installs")
	fs.StringVar(&a.result, "result", "", "where the account's app reads what happened")
	fs.StringVar(&a.status, "status", "", "where the app reads that the hand-over is done")
	fs.StringVar(&a.cancel, "cancel", "", "a file the app makes to cancel the update")
	fs.StringVar(&a.nonce, "nonce", "", "the name of the raised step's folder")
	fs.StringVar(&a.work, "work", "", "the raised step's folder")
	fs.IntVar(&a.app, "app-pid", 0, "the app's process")
	fs.BoolVar(&a.hidden, "hidden", false, "start the app in the tray again")
	fs.BoolVar(&a.behind, "behind", false, "start the app without taking the keyboard")
	_ = fs.Parse(args)
	return a
}

func writeText(path, text string) {
	if path != "" {
		_ = os.WriteFile(path, []byte(text+"\n"), 0o600)
	}
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// waitForApp waits until the app has ended, with no time limit; false when
// the app cancelled the update meanwhile (it still runs then).
func waitForApp(sys updateSystem, app int, cancel string) bool {
	for {
		if cancel != "" && exists(cancel) {
			return false
		}
		if app <= 0 || !sys.alive(app) {
			return true
		}
		time.Sleep(pollEvery)
	}
}

// endFaxPrinter asks the account's printer at sign-in to end: it runs from the install folder, and its
// files are replaced next. One that holds printouts stays.
var endFaxPrinter = func() {
	if roaming, _ := faxprinter.AccountAppData(""); roaming != "" {
		_ = stopAgent(filepath.Join(roaming, "NeoPBX", "fax-printer"), false)
	}
}

// waitForFaxPrinters waits for this session's fax printer programs of dir to
// end; false when they did not within faxPrinterWait.
func waitForFaxPrinters(sys updateSystem, dir string) bool {
	until := time.Now().Add(faxPrinterWait)
	for {
		endFaxPrinter()
		here, _, err := sys.running(dir, "neopbx-fax-printer.exe")
		if err == nil && here == 0 {
			return true
		}
		if time.Now().After(until) {
			return false
		}
		time.Sleep(pollEvery)
	}
}

// othersOpen reports whether another person on the computer has NeoPBX or
// its fax printer at sign-in running from dir (P155 (4), P155a (4)).
func othersOpen(sys updateSystem, dir string) bool {
	for _, name := range []string{"neopbx.exe", "neopbx-fax-printer.exe"} {
		_, others, err := sys.running(dir, name)
		if err != nil || others > 0 {
			return true
		}
	}
	return false
}

func startApp(sys updateSystem, a updateArgs) {
	var args []string
	if a.hidden {
		args = append(args, "--hidden")
	}
	if a.behind {
		args = append(args, "--behind")
	}
	_, _ = sys.startGUI(filepath.Join(a.dir, "neopbx.exe"), args)
}

// installerInUse is the exit code of the per-account installer when a file of
// the app was in use and stayed the old one (apps/mobile/windows/packaging/neopbx.nsi).
const installerInUse = 6

// installTries is how often the installer runs when files are in use.
const installTries = 10

// installOnceFree runs the per-account installer, again while files of the app
// are in use: a start that holdStarts ends has them open for a moment.
func installOnceFree(sys updateSystem, a updateArgs) (code int, err error) {
	for range installTries {
		if here, _, err := sys.running(a.dir, "neopbx.exe"); err != nil || here == 0 {
			if code, err := sys.run(a.pkg, []string{"/S"}); err != nil || code != installerInUse {
				return code, err
			}
		}
		time.Sleep(pollEvery)
	}
	return installerInUse, nil
}

// updateHelper is the account's side (see the top of this file).
func updateHelper(args []string, sys updateSystem) int {
	a := parseUpdate("helper", args)
	if a.dir == "" || a.pkg == "" || a.version == "" || a.status == "" || a.cancel == "" || a.app <= 0 {
		usage()
	}
	switch a.kind {
	case "exe":
		release := sys.holdStarts()
		defer release()
		writeText(a.status, "ready")
		if !waitForApp(sys, a.app, a.cancel) {
			return 0
		}
		if !waitForFaxPrinters(sys, a.dir) {
			writeText(a.result, "failed fax_printer "+a.version)
			release()
			startApp(sys, a)
			return 1
		}
		code, err := installOnceFree(sys, a)
		if err != nil || code != 0 {
			writeText(a.result, "failed installer "+a.version)
		} else {
			writeText(a.result, "ok "+a.version)
		}
		release()
		startApp(sys, a)
		return 0
	case "msi":
		if !nonceRE.MatchString(a.nonce) {
			usage()
		}
		code, err := sys.elevate(filepath.Join(a.dir, "neopbx-fax-printer.exe"), []string{"update", "raised",
			"--source", filepath.Dir(a.pkg), "--name", filepath.Base(a.pkg), "--version", a.version,
			"--app-pid", strconv.Itoa(a.app), "--nonce", a.nonce, "--cancel", a.cancel})
		switch {
		case errors.Is(err, errPromptDeclined):
			writeText(a.status, "refused cancelled")
			return 0
		case err != nil:
			writeText(a.status, "refused failed")
			return 1
		case code == raisedCheck:
			writeText(a.status, "refused refused")
			return 0
		case code == raisedOthersOpen:
			writeText(a.status, "refused others_open")
			return 0
		case code != raisedOK:
			writeText(a.status, "refused failed")
			return 0
		}
		// The rest waits from the proven folder: nothing of this program runs from the install folder while
		// msiexec replaces it
		work := filepath.Join(a.dir, "updates", a.nonce)
		if _, err := sys.start(filepath.Join(work, "neopbx-update.exe"), []string{"update", "wait",
			"--work", work, "--dir", a.dir, "--version", a.version, "--app-pid", strconv.Itoa(a.app),
			"--result", a.result, "--cancel", a.cancel, hiddenFlag(a.hidden)}); err != nil {
			// Nothing would start the app again after the install: the raised step's finish stops at the cancel
			writeText(a.cancel, "")
			writeText(a.status, "refused failed")
			return 1
		}
		writeText(a.status, "ready")
		return 0
	}
	usage()
	return 2
}

func hiddenFlag(hidden bool) string {
	if hidden {
		return "--hidden"
	}
	return "--hidden=false"
}

// updateWait is the account's side for the MSI once the raised step took
// the package: it starts the app again when the install is done, and never
// while the app still runs (a cancelled update leaves it as it is).
func updateWait(args []string, sys updateSystem) int {
	a := parseUpdate("wait", args)
	if a.work == "" || a.dir == "" || a.version == "" {
		usage()
	}
	release := sys.holdStarts()
	defer release()
	if !waitForApp(sys, a.app, a.cancel) {
		return 0
	}
	// The raised step waits for the account's printer at sign-in, which only the account can ask to end
	endFaxPrinter()
	result := filepath.Join(a.work, "result")
	pid := readPid(filepath.Join(a.work, "pid"))
	for !exists(result) {
		if pid <= 0 || !sys.alive(pid) {
			time.Sleep(pollEvery)
			if !exists(result) {
				writeText(a.result, "failed no_result "+a.version)
				release()
				startApp(sys, a)
				return 1
			}
			break
		}
		time.Sleep(pollEvery)
	}
	if b, err := os.ReadFile(result); err == nil && strings.HasPrefix(strings.TrimSpace(string(b)), "failed") {
		writeText(a.result, strings.TrimSpace(string(b)))
	}
	release()
	startApp(sys, a)
	return 0
}

func readPid(path string) int {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	return pid
}

// copyInto is how the raised step copies what the asker names (the tests watch it).
var copyInto = copyNew

// copyNew copies src into a new file dst, at most max bytes.
func copyNew(src, dst string, max int64) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	n, err := io.Copy(out, io.LimitReader(in, max+1))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > max {
		err = fmt.Errorf("%s is larger than %d bytes", filepath.Base(src), max)
	}
	return err
}

// updateRaised is the administrator's step (see the top of this file).
func updateRaised(args []string, sys updateSystem) int {
	a := parseUpdate("raised", args)
	if a.source == "" || a.name == "" || a.version == "" || !nonceRE.MatchString(a.nonce) || a.app <= 0 {
		return raisedFailed
	}
	self, err := executablePath()
	if err != nil {
		return raisedFailed
	}
	// The install folder is where this program runs from, never one the account names
	dir := filepath.Dir(self)
	if kind, err := os.ReadFile(filepath.Join(dir, "package-kind")); err != nil || strings.TrimSpace(string(kind)) != "msi" {
		fmt.Fprintln(os.Stderr, "update raised: not an install for the whole computer")
		return raisedFailed
	}
	if err := sys.noLinks(dir); err != nil {
		fmt.Fprintln(os.Stderr, "update raised:", err)
		return raisedFolder
	}
	if err := sys.proveAdminDir(dir, true); err != nil {
		fmt.Fprintln(os.Stderr, "update raised: the install folder:", err)
		return raisedFolder
	}
	updates := filepath.Join(dir, "updates")
	if !exists(updates) {
		if err := sys.makeAdminDir(updates, true); err != nil {
			fmt.Fprintln(os.Stderr, "update raised:", err)
			return raisedFolder
		}
	}
	// Folders of earlier updates that are done go
	if entries, err := os.ReadDir(updates); err == nil {
		for _, e := range entries {
			if e.IsDir() && nonceRE.MatchString(e.Name()) && exists(filepath.Join(updates, e.Name(), "result")) {
				_ = os.RemoveAll(filepath.Join(updates, e.Name()))
			}
		}
	}
	work := filepath.Join(updates, a.nonce)
	// Made here, now, so nothing anyone made before can be it; then read back whole. Only administrators and
	// the system read it until what is in it is checked
	if err := sys.makeAdminDir(work, false); err != nil {
		fmt.Fprintln(os.Stderr, "update raised:", err)
		return raisedFolder
	}
	for _, p := range []string{updates, work} {
		if err := sys.proveAdminDir(p, false); err != nil {
			fmt.Fprintln(os.Stderr, "update raised:", err)
			_ = os.RemoveAll(work)
			return raisedFolder
		}
	}
	if err := sys.noLinks(work); err != nil {
		fmt.Fprintln(os.Stderr, "update raised:", err)
		_ = os.RemoveAll(work)
		return raisedFolder
	}
	refuse := func(err error) int {
		fmt.Fprintln(os.Stderr, "update raised:", err)
		_ = os.RemoveAll(work)
		return raisedCheck
	}
	if a.name != filepath.Base(a.name) || strings.ContainsAny(a.name, `\/:`) {
		return refuse(errors.New("not a file name"))
	}
	// The signed list first: only a package it names is copied, and no more of it than its signed size
	for name, max := range map[string]int64{"manifest.json": 64 << 10, "manifest.json.sig": 1 << 10} {
		if err := copyInto(filepath.Join(a.source, name), filepath.Join(work, name), max); err != nil {
			return refuse(err)
		}
	}
	entry, err := signedEntry(work, a.name, a.version, updateKeys())
	if err != nil {
		return refuse(err)
	}
	if err := copyInto(filepath.Join(a.source, a.name), filepath.Join(work, a.name), entry.Size); err != nil {
		return refuse(err)
	}
	if err := checkUpdate(work, a.name, a.version, updateKeys()); err != nil {
		return refuse(err)
	}
	if othersOpen(sys, dir) {
		_ = os.RemoveAll(work)
		return raisedOthersOpen
	}
	// Checked: the account's waiting program runs from here, and the account reads the result. Before the
	// hand-over, so a failure here leaves nothing running and this step writes nowhere but in its own folder
	if err := sys.letAccountsRead(work); err != nil {
		fmt.Fprintln(os.Stderr, "update raised:", err)
		_ = os.RemoveAll(work)
		return raisedFailed
	}
	// The rest runs from the proven folder: a copy of this program there, raised, and one for the account
	copyOfSelf := filepath.Join(work, "neopbx-update.exe")
	if err := copyNew(self, copyOfSelf, 256<<20); err != nil {
		fmt.Fprintln(os.Stderr, "update raised:", err)
		_ = os.RemoveAll(work)
		return raisedFailed
	}
	pid, err := sys.start(copyOfSelf, []string{"update", "finish", "--work", work, "--dir", dir, "--name", a.name,
		"--version", a.version, "--app-pid", strconv.Itoa(a.app), "--cancel", a.cancel})
	if err != nil {
		fmt.Fprintln(os.Stderr, "update raised:", err)
		_ = os.RemoveAll(work)
		return raisedFailed
	}
	writeText(filepath.Join(work, "pid"), strconv.Itoa(pid))
	return raisedOK
}

// updateFinish is the raised step's second half (see the top of this file).
func updateFinish(args []string, sys updateSystem) int {
	a := parseUpdate("finish", args)
	self, err := executablePath()
	if err != nil || a.work == "" || a.dir == "" || a.name == "" || a.version == "" {
		return raisedFailed
	}
	// Only from the raised step's own folder, inside the install folder
	if filepath.Dir(self) != filepath.Clean(a.work) || filepath.Dir(filepath.Clean(a.work)) != filepath.Join(filepath.Clean(a.dir), "updates") {
		return raisedFailed
	}
	result := filepath.Join(a.work, "result")
	done := func(text string) int {
		writeText(result, text)
		for _, f := range []string{a.name, "manifest.json", "manifest.json.sig"} {
			_ = os.Remove(filepath.Join(a.work, f))
		}
		return 0
	}
	if !waitForApp(sys, a.app, a.cancel) {
		return done("cancelled " + a.version)
	}
	if !waitForFaxPrinters(sys, a.dir) {
		return done("failed fax_printer " + a.version)
	}
	// Right before msiexec: nobody opened NeoPBX meanwhile, and the copy is still the checked one
	if othersOpen(sys, a.dir) {
		return done("failed others_open " + a.version)
	}
	if err := sys.proveAdminDir(a.work, false); err != nil {
		return done("failed refused " + a.version)
	}
	if err := sys.noLinks(filepath.Join(a.work, a.name)); err != nil {
		return done("failed refused " + a.version)
	}
	if err := checkUpdate(a.work, a.name, a.version, updateKeys()); err != nil {
		return done("failed refused " + a.version)
	}
	code, err := sys.run(sys.msiexec(), []string{"/i", filepath.Join(a.work, a.name), "/qn", "/norestart"})
	if err != nil || code != 0 && code != 3010 {
		return done("failed installer " + a.version)
	}
	return done("ok " + a.version)
}
