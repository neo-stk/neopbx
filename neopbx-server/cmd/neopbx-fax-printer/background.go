package main

import (
	"bufio"
	"cmp"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/faxprinter"
)

// The printer at sign-in (P94): with "Take printouts while NeoPBX is
// closed" on, the program runs from the account's sign-in, as the account.
// While no app follows its channel it takes no printout: a job is answered
// busy and waits in the system's queue, and the program opens the app
// through its registered link (wakeURL), which carries nothing a printout
// or another account could steer. The app finds the running program by
// agent.json in the printer's folder (the account's only).

// wakeURL is the app's link for printouts that wait: the Electron app
// registers it today, the native app later.
const wakeURL = "neopbx-fax://printouts"

// agentLock is the printer folder's lock while this program runs at sign-in.
var agentLock *os.File

// installedOnMac reports whether a program is in an installed app: under
// /Applications or ~/Applications, not translocated (macOS runs a
// downloaded app from a random read-only path until it is moved).
func installedOnMac(program, home string) bool {
	if strings.Contains(program, "/AppTranslocation/") {
		return false
	}
	for _, root := range []string{"/Applications/", filepath.Join(home, "Applications") + "/"} {
		if home == "" && root != "/Applications/" {
			continue
		}
		if strings.HasPrefix(filepath.Clean(program), root) {
			return true
		}
	}
	return false
}

func refuseElevatedStart() int {
	fmt.Fprintln(os.Stderr, "start the background printer without administrator rights")
	return 4
}

// lockAgent takes the printer folder's lock for this program's life:
// false when another program holds it. The lock's computer is noted in
// agent.host: a folder that roams with the account (a network home, a
// redirected AppData) is shared by its computers, and only one of them
// runs the printer at sign-in.
func lockAgent(dir string) (bool, error) {
	f, err := lockFolder(dir)
	if f == nil {
		return false, err
	}
	agentLock = f
	if host, err := os.Hostname(); err == nil {
		_ = faxprinter.WriteOwnFile(filepath.Join(dir, "agent.host"), []byte(host))
	}
	return true, nil
}

// lockHeldElsewhere reports whether a program holds the folder's lock
// that does not answer here, and the computer it noted: another computer
// of the account when the folder roams.
func lockHeldElsewhere(dir string) (held bool, host string) {
	f, err := lockFolder(dir)
	if err != nil {
		return false, ""
	}
	if f != nil {
		f.Close()
		return false, ""
	}
	b, _ := os.ReadFile(filepath.Join(dir, "agent.host"))
	host = strings.TrimSpace(string(b))
	if mine, err := os.Hostname(); err == nil && strings.EqualFold(host, mine) {
		host = ""
	}
	return true, host
}

// inUseElsewhere is the answer when another computer of the account runs
// the printer at sign-in with this folder: the app says where.
func inUseElsewhere(host string) int {
	out, _ := json.Marshal(map[string]string{"background": "elsewhere", "host": host})
	fmt.Println(string(out))
	return 6
}

// appFile notes where the app is whose program turned the printer at
// sign-in on: when it is gone (moved to the bin, removed by hand), the
// program at sign-in takes the printer out and goes too.
func appFile(dir string) string { return filepath.Join(dir, "agent", "app") }

// appPath is the app this program belongs to: the AppImage it runs from,
// or the program itself inside the app.
func appPath() string {
	if p := os.Getenv("APPIMAGE"); p != "" {
		return p
	}
	self, err := os.Executable()
	if err != nil {
		return ""
	}
	return self
}

// appKindFile notes how the app was installed: the package-kind file next
// to its program (deb, rpm, appimage), empty for an app without one.
func appKindFile(dir string) string { return filepath.Join(dir, "agent", "app-kind") }

// appKind is how this program's app was installed.
func appKind() string {
	self, err := os.Executable()
	if err != nil {
		return ""
	}
	b, _ := os.ReadFile(filepath.Join(filepath.Dir(self), "package-kind"))
	return strings.TrimSpace(string(b))
}

// desktopPackage is the desktop app's deb and rpm package.
const desktopPackage = "neopbx-desktop"

// packageInstalled says whether the system's package database has the
// desktop app's package of that kind installed; known is false when it
// cannot tell (no such database, another kind).
var packageInstalled = func(kind string) (installed, known bool) {
	switch kind {
	case "deb":
		out, err := exec.Command("dpkg-query", "-W", "-f=${db:Status-Status}", desktopPackage).Output()
		var exit *exec.ExitError
		switch {
		case err == nil:
			// config-files after a remove, not-installed after a purge
			status := strings.TrimSpace(string(out))
			return status != "config-files" && status != "not-installed", true
		case errors.As(err, &exit):
			// dpkg-query names no such package
			return false, true
		}
	case "rpm":
		err := exec.Command("rpm", "-q", "--quiet", desktopPackage).Run()
		var exit *exec.ExitError
		switch {
		case err == nil:
			return true, true
		case errors.As(err, &exit):
			return false, true
		}
	}
	return false, false
}

// appUninstalled reports whether the app the printer at sign-in belongs to
// was a deb or rpm package that the package manager removed: its program
// is gone and the package database no longer has the package. That is an
// uninstall, as on Windows and macOS, and the printer goes at once
// (#2494); an update never leaves the program missing, and an AppImage or
// an app moved by hand keeps the rule of 14 days (P149).
func appUninstalled(dir string) bool {
	if runtime.GOOS != "linux" || !appGone(dir) {
		return false
	}
	b, _ := os.ReadFile(appKindFile(dir))
	installed, known := packageInstalled(strings.TrimSpace(string(b)))
	return known && !installed
}

// appCheckEvery is how often the program at sign-in looks whether its
// package was removed while it runs.
var appCheckEvery = 10 * time.Second

// appGone reports whether the app the printer at sign-in belongs to is no
// longer where it was.
func appGone(dir string) bool {
	b, err := os.ReadFile(appFile(dir))
	app := strings.TrimSpace(string(b))
	if err != nil || app == "" {
		return false
	}
	_, err = os.Stat(app)
	return os.IsNotExist(err)
}

// appGoneDays is on how many different days a start of the program at
// sign-in must have found the app missing, with no start finding it in
// between, before the printer goes with it (P149, P149a): a start with a
// wrong clock adds one day at most.
const appGoneDays = 14

func appMissingFile(dir string) string { return filepath.Join(dir, "agent", "app-missing") }

// appMissingDays reports whether the app is missing now, and on how many
// different days a start found it missing since a start last found it: a
// start that finds it forgets. The days are the computer's calendar days.
func appMissingDays(dir string, now time.Time) (int, bool) {
	if !appGone(dir) {
		_ = os.Remove(appMissingFile(dir))
		return 0, false
	}
	b, _ := os.ReadFile(appMissingFile(dir))
	days := []string{}
	for _, line := range strings.Split(string(b), "\n") {
		if _, err := time.Parse(time.DateOnly, strings.TrimSpace(line)); err == nil && !slices.Contains(days, strings.TrimSpace(line)) {
			days = append(days, strings.TrimSpace(line))
		}
	}
	if today := now.Format(time.DateOnly); !slices.Contains(days, today) {
		days = append(days, today)
	}
	// Enough to decide: the newest days only
	if len(days) > 2*appGoneDays {
		days = days[len(days)-2*appGoneDays:]
	}
	_ = faxprinter.WriteOwnFile(appMissingFile(dir), []byte(strings.Join(days, "\n")+"\n"))
	return len(days), true
}

// jobsWait reports whether prints wait in the printer's queue, or whether
// that cannot be told: either way the printer stays.
func jobsWait(dir string, st faxprinter.State) bool {
	if !st.Registered && st.Queue == "" {
		return false
	}
	if runtime.GOOS == "windows" {
		ids, err := faxprinter.WindowsQueue(func() string { return cmp.Or(st.Queue, faxprinter.PrinterName) }).Waiting()
		return err != nil || len(ids) > 0
	}
	c := control(dir, &st, registration(st, ""), true, func(string) {}, faxprinter.NewSecret)
	// A queue CUPS no longer has holds nothing: a package's removal takes it out with its prints
	if c.QueueGone() {
		return false
	}
	w := c.Waiting()
	return w == nil || w.Count > 0
}

type agentInfo struct {
	PID     int    `json:"pid"`
	Port    int    `json:"port"`
	Token   string `json:"token"`
	Version string `json:"version"`
}

func agentFile(dir string) string { return filepath.Join(dir, "agent.json") }

// selfVersion tells this program's build apart from another: the app
// replaces a running program of another build when it holds no printout.
func selfVersion() string {
	self, err := os.Executable()
	if err != nil {
		return ""
	}
	if sum := fileHash(self); sum != "" {
		return sum[:16]
	}
	return ""
}

// fileHash is a file's SHA-256, "" when it cannot be read.
func fileHash(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}

// liveAgent is the program running at sign-in for a folder, nil when none
// answers. The token goes only to a program that first proved it knows it
// (/app/proof): whatever else may listen on the port of an old agent.json
// gets a nonce and nothing more.
func liveAgent(dir string) *agentInfo {
	b, err := os.ReadFile(agentFile(dir))
	if err != nil {
		return nil
	}
	var a agentInfo
	if json.Unmarshal(b, &a) != nil || a.Port < 1 || a.Port > 65535 || a.Token == "" {
		return nil
	}
	if !proves(a) {
		return nil
	}
	return &a
}

// proves asks the program in agent.json to show it knows the token.
func proves(a agentInfo) bool {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return false
	}
	nonce := hex.EncodeToString(raw)
	c := &http.Client{Timeout: 3 * time.Second}
	res, err := c.Get(fmt.Sprintf("http://127.0.0.1:%d/app/proof?nonce=%s", a.Port, nonce))
	if err != nil {
		return false
	}
	defer res.Body.Close()
	var answer struct {
		Proof string `json:"proof"`
	}
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&answer) != nil {
		return false
	}
	return hmac.Equal([]byte(answer.Proof), []byte(faxprinter.TokenProof(a.Token, nonce)))
}

// errElsewhere is stopAgent's answer when another computer of the account runs the printer at sign-in.
type errElsewhere struct{ host string }

func (e errElsewhere) Error() string { return "the printer at sign-in runs on " + e.host }

func stopAgent(dir string, discard bool) error {
	a := liveAgent(dir)
	if a == nil {
		// Nothing answers: done, unless a program holds the folder and does not answer here. One that was
		// just asked to quit lets go of it as it ends
		for range 50 {
			held, host := lockHeldElsewhere(dir)
			if !held {
				return nil
			}
			if host != "" {
				return errElsewhere{host}
			}
			time.Sleep(100 * time.Millisecond)
		}
		return errors.New("the printer at sign-in does not answer")
	}
	url := fmt.Sprintf("http://127.0.0.1:%d/app/agent/quit", a.Port)
	if discard {
		url += "?discard=1"
	}
	req, _ := http.NewRequest(http.MethodPost, url, nil)
	req.Header.Set("Authorization", "Bearer "+a.Token)
	c := &http.Client{Timeout: 5 * time.Second}
	res, err := c.Do(req)
	if err != nil {
		return err
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		return errors.New("the printer still holds printouts")
	}
	for range 100 {
		if _, err := os.Stat(agentFile(dir)); os.IsNotExist(err) {
			// And it lets go of the folder as it ends, so a next one can start
			for range 50 {
				if held, _ := lockHeldElsewhere(dir); !held {
					break
				}
				time.Sleep(100 * time.Millisecond)
			}
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return errors.New("the printer did not stop")
}

// stableProgram is the program as the system starts it at sign-in. On Windows the installed one: a
// program that copies itself into the account's data is what harmful ones do, and an update waits for
// it to end (update helper). On Linux and macOS a copy
// in the account's folder, so an update of the app never finds it in use,
// an AppImage's mount moving does not lose it, and it is still there to
// take the printer out when the app went without its uninstaller.
func stableProgram(dir string) string {
	self, err := os.Executable()
	if err != nil {
		return ""
	}
	if runtime.GOOS == "windows" {
		return self
	}
	to := filepath.Join(dir, "agent", "neopbx-fax-printer")
	if to == self {
		return to
	}
	// The copy stays only when it is this build, byte for byte: two builds can have the same size, and
	// an installer keeps a file's build time
	if mine := fileHash(self); mine != "" && fileHash(to) == mine {
		return to
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return self
	}
	b, err := os.ReadFile(self)
	if err != nil || os.WriteFile(to+".new", b, 0o700) != nil {
		return self
	}
	// A running copy can be renamed aside (on Windows too), never overwritten
	_ = os.Remove(to + ".old")
	_ = os.Rename(to, to+".old")
	if os.Rename(to+".new", to) != nil {
		return self
	}
	return to
}

func autostart(dir string, extra ...string) *faxprinter.Autostart {
	home, _ := os.UserHomeDir()
	a := &faxprinter.Autostart{Dir: dir, Extra: extra, Home: home, GOOS: runtime.GOOS,
		ConfigHome: os.Getenv("XDG_CONFIG_HOME"), RunKey: runKey(),
		Launchctl: func(args ...string) error { return exec.Command("/bin/launchctl", args...).Run() }}
	if runtime.GOOS == "linux" && userManagerReads(home, a.ConfigHome) {
		a.Systemctl = systemctl
	}
	return a
}

// userManagerReads reports whether the account's systemd user manager
// runs and reads its services from this home's configuration folder (not
// so for a program started with another HOME, as tests and sudo do).
func userManagerReads(home, configHome string) bool {
	out, err := exec.Command("systemctl", "--user", "show-environment").Output()
	if err != nil || home == "" {
		return false
	}
	env := map[string]string{}
	for _, line := range strings.Split(string(out), "\n") {
		if k, v, ok := strings.Cut(line, "="); ok {
			env[k] = v
		}
	}
	if env["HOME"] != home {
		return false
	}
	theirs := cmp.Or(env["XDG_CONFIG_HOME"], filepath.Join(home, ".config"))
	return cmp.Or(configHome, filepath.Join(home, ".config")) == theirs
}

// systemctl runs systemctl for the account's user manager.
func systemctl(args ...string) error {
	out, err := exec.Command("systemctl", append([]string{"--user"}, args...)...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("systemctl --user %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

// sessionEnv is what an opener needs to reach the person's screen, from
// the user manager when systemd started this program before the desktop
// session said where it is.
func sessionEnv() []string {
	if runtime.GOOS != "linux" || os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != "" {
		return nil
	}
	out, err := exec.Command("systemctl", "--user", "show-environment").Output()
	if err != nil {
		return nil
	}
	env := os.Environ()
	for _, line := range strings.Split(string(out), "\n") {
		key, _, _ := strings.Cut(line, "=")
		switch key {
		case "DISPLAY", "WAYLAND_DISPLAY", "XAUTHORITY", "DBUS_SESSION_BUS_ADDRESS", "XDG_CURRENT_DESKTOP", "XDG_SESSION_TYPE", "XDG_DATA_DIRS":
			env = append(env, line)
		}
	}
	return env
}

func keyStore(dir string) *faxprinter.KeyStore {
	h := sha256.Sum256([]byte(dir))
	return &faxprinter.KeyStore{Dir: dir, Account: account() + "-" + hex.EncodeToString(h[:])[:8], Darwin: runtime.GOOS == "darwin"}
}

func keepForSignIn(control *faxprinter.Control, store *faxprinter.KeyStore) {
	registered := control.OnRegistered
	saved := control.Reg.Secret
	control.OnRegistered = func(in bool, queue string) error {
		if err := registered(in, queue); err != nil {
			return err
		}
		if !in {
			if err := store.Delete(); err != nil {
				return err
			}
			saved = ""
		} else if saved != control.Reg.Secret {
			if err := store.Save(control.Reg.Secret); err != nil {
				return err
			}
			saved = control.Reg.Secret
		}
		return nil
	}
}

// wakeApp opens the app's link with the system's own opener.
func wakeApp() {
	if runtime.GOOS == "windows" {
		if err := openLink(wakeURL); err != nil {
			fmt.Fprintln(os.Stderr, "NeoPBX could not be opened:", err)
		}
		return
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("/usr/bin/open", wakeURL)
	default:
		cmd = exec.Command("xdg-open", wakeURL)
	}
	hideWindow(cmd)
	if env := sessionEnv(); env != nil {
		cmd.Env = env
	}
	stamp := time.Now().UTC().Format(time.RFC3339)
	if err := cmd.Run(); err != nil {
		fmt.Fprintln(os.Stderr, stamp, "the app did not open for a printout that waits:", err)
		return
	}
	fmt.Fprintln(os.Stderr, stamp, "opened the app for a printout that waits")
}

// agentLogMax is how large the log of the program at sign-in grows before
// it starts again (the earlier one kept as agent.log.1).
const agentLogMax = 1 << 20

// logToFolder writes what the program at sign-in says into agent.log in
// the printer's folder (the account's only) when nothing reads its
// standard error, as when the system starts it at sign-in or the app
// detached it: a failure there is never silent. Like every line of the
// program it holds no secret and nothing of a printout. The size limit
// holds while the program runs.
func logToFolder(dir string) {
	if fi, err := os.Stderr.Stat(); err == nil && (fi.Mode().IsRegular() || fi.Mode()&os.ModeNamedPipe != 0) {
		return
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	log, err := openCappedLog(filepath.Join(dir, "agent.log"), agentLogMax)
	if err != nil {
		return
	}
	r, w, err := os.Pipe()
	if err != nil {
		return
	}
	done := make(chan struct{})
	go func() {
		_, _ = io.Copy(log, r)
		close(done)
	}()
	os.Stderr = w
	// Every line is in the log before the program ends
	flushLog = func() {
		_ = w.Close()
		<-done
	}
}

// flushLog waits until what the program said is in agent.log.
var flushLog = func() {}

// leaveWithApp takes the printer out when the app it belongs to is gone:
// its queue (when the account may), the secret's copy, this program's copy
// and, last, the entry at sign-in. False when the queue stays because only
// an administrator may take it out: the program then keeps its port, and
// prints wait in the queue.
func leaveWithApp(dir string) bool {
	stamp := time.Now().UTC().Format(time.RFC3339)
	st, err := faxprinter.LoadState(dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, stamp, "NeoPBX is gone, and the printer's state cannot be read:", err)
		return false
	}
	// Prints that wait stay with their printer, for the app when it comes back
	if jobsWait(dir, st) {
		fmt.Fprintln(os.Stderr, stamp, "NeoPBX is gone; its fax printer stays while prints wait in it")
		return false
	}
	// A printer that never went into the system has nothing there to take out
	if st.Registered || st.Queue != "" {
		out := control(dir, &st, registration(st, ""), true, func(string) {}, faxprinter.NewSecret).Apply(false, false)
		if out.State != faxprinter.StateOff {
			fmt.Fprintln(os.Stderr, stamp, "NeoPBX is gone; its fax queue stays until an administrator removes it:", out.State)
			return false
		}
	}
	if runtime.GOOS != "windows" {
		_ = keyStore(dir).Delete()
	}
	_ = faxprinter.Forget(dir)
	_ = os.Remove(agentFile(dir))
	_ = os.RemoveAll(filepath.Join(dir, "agent"))
	fmt.Fprintln(os.Stderr, stamp, "NeoPBX is gone: its fax printer was taken out")
	// launchd and systemd end this program here
	_ = autostart(dir).Disable()
	return true
}

// cappedLog is a log file that starts again past max bytes, keeping the
// one before as <path>.1.
type cappedLog struct {
	path string
	max  int64
	f    *os.File
	size int64
}

func openCappedLog(path string, max int64) (*cappedLog, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	l := &cappedLog{path: path, max: max, f: f}
	if fi, err := f.Stat(); err == nil {
		l.size = fi.Size()
	}
	return l, nil
}

func (l *cappedLog) Write(p []byte) (int, error) {
	if l.size+int64(len(p)) > l.max {
		l.f.Close()
		_ = os.Rename(l.path, l.path+".1")
		f, err := os.OpenFile(l.path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			return 0, err
		}
		l.f, l.size = f, 0
	}
	if int64(len(p)) > l.max {
		p = p[:l.max]
	}
	n, err := l.f.Write(p)
	l.size += int64(n)
	return n, err
}

// stableIcons copies the printer's icons next to the program at sign-in:
// the app's own folder moves (an AppImage's mount) or is rewritten by an
// update. "" when there are none.
func stableIcons(dir, from string) string {
	if from == "" {
		return ""
	}
	to := filepath.Join(dir, "agent", "icons")
	n := 0
	for _, size := range []int{48, 128, 512} {
		name := fmt.Sprintf("%dx%d.png", size, size)
		b, err := os.ReadFile(filepath.Join(from, name))
		if err != nil {
			continue
		}
		if os.MkdirAll(to, 0o700) != nil || faxprinter.WriteOwnFile(filepath.Join(to, name), b) != nil {
			return ""
		}
		n++
	}
	if n == 0 {
		return ""
	}
	return to
}

// startAgent starts the program at sign-in's way now, apart from the
// caller: through launchd or systemd where they keep it running, else on
// its own.
func startAgent(a *faxprinter.Autostart, debug bool) error {
	dir := a.Dir
	byTheSystem := false
	if !debug {
		started, err := a.Start()
		if err != nil {
			return err
		}
		byTheSystem = started
	}
	if !byTheSystem {
		args := a.Args()
		if debug {
			args = append(args, "--debug")
		}
		cmd := exec.Command(a.Program, args...)
		detach(cmd)
		if err := cmd.Start(); err != nil {
			return err
		}
		_ = cmd.Process.Release()
	}
	for range 50 {
		if liveAgent(dir) != nil {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return errors.New("the printer did not start")
}

// backgroundCmd turns the printer at sign-in on or off for a folder. On Windows it starts and ends the
// program alone; the app itself makes and removes the entry that starts it at sign-in.
func backgroundCmd(args []string) int {
	if len(args) < 1 || (args[0] != "on" && args[0] != "off") {
		usage()
	}
	fs := flag.NewFlagSet("background", flag.ExitOnError)
	dir := fs.String("dir", "", "the printer's folder in the app's data")
	media := fs.String("media", "a4", "a4 or letter: the paper the printer starts with")
	iconDir := fs.String("icons", "", "a folder with the printer's icons, copied for the program at sign-in")
	debug := fs.Bool("debug", false, "log every request the printer gets, without its secret (this start only)")
	seed := fs.Bool("from-stdin", false, "read the app's saved queue value on standard input")
	_ = fs.Parse(args[1:])
	if *dir == "" || *media != "a4" && *media != "letter" {
		usage()
	}
	if !mayChange(*dir) {
		fmt.Fprintln(os.Stderr, notMine)
		return 2
	}
	var extra []string
	if args[0] == "on" {
		if !canStartAgent() {
			return refuseElevatedStart()
		}
		// macOS: the sign-in entry names the program where it is; one on a disk image, translocated or in a
		// temporary folder is gone or someone else's later. The entry comes at a start from Applications
		if self, err := os.Executable(); err == nil && runtime.GOOS == "darwin" && !installedOnMac(self, os.Getenv("HOME")) {
			fmt.Fprintln(os.Stderr, "the printer at sign-in waits for NeoPBX in Applications")
			return 5
		}
		if *seed {
			secret := readSecretLine(bufio.NewReader(os.Stdin))
			if runtime.GOOS != "windows" && secret != "" {
				if err := keyStore(*dir).Save(secret); err != nil {
					fmt.Fprintln(os.Stderr, err)
					return 1
				}
			}
		}
		if *media != "a4" {
			extra = append(extra, "--media="+*media)
		}
		if runtime.GOOS == "windows" {
			// Windows shows its own driver's icon
			*iconDir = ""
		}
		if icons := stableIcons(*dir, *iconDir); icons != "" {
			extra = append(extra, "--icons="+icons)
		}
	}
	a := autostart(*dir, extra...)
	if args[0] == "off" {
		if err := stopAgent(*dir, false); err != nil {
			if e, ok := err.(errElsewhere); ok {
				return inUseElsewhere(e.host)
			}
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		if runtime.GOOS != "windows" && a.Enabled() {
			if err := keyStore(*dir).Delete(); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
		}
		// Windows: the app made the entry, and takes it out
		if runtime.GOOS != "windows" {
			if err := a.Disable(); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
		}
		fmt.Println(`{"background":"off"}`)
		return 0
	}
	if liveAgent(*dir) == nil {
		if held, host := lockHeldElsewhere(*dir); held && host != "" {
			return inUseElsewhere(host)
		}
	}
	a.Program = stableProgram(*dir)
	if runtime.GOOS == "windows" {
		// 1.0.0 ran a copy of the program from this folder. One that still runs holds printouts: it stays
		// until the next start
		_ = os.RemoveAll(filepath.Join(*dir, "agent"))
	} else {
		// Where the app is and how it was installed, so the program at sign-in knows when it went
		if err := faxprinter.WriteOwnFile(appFile(*dir), []byte(appPath())); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		if err := faxprinter.WriteOwnFile(appKindFile(*dir), []byte(appKind())); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		if err := a.Enable(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	if liveAgent(*dir) == nil {
		if err := startAgent(a, *debug); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	fmt.Println(`{"background":"on"}`)
	return 0
}
