package main

import (
	"bufio"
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

func stopAgent(dir string, discard bool) error {
	a := liveAgent(dir)
	if a == nil {
		return nil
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
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return errors.New("the printer did not stop")
}

// stableProgram is the program as the system starts it at sign-in: a copy
// in the account's folder where the app's own files move under it (an
// AppImage's mount, Windows' install folder that an update writes), so an
// update never finds it in use; the app's own program elsewhere.
func stableProgram(dir string) string {
	self, err := os.Executable()
	if err != nil {
		return ""
	}
	if runtime.GOOS != "windows" && os.Getenv("APPIMAGE") == "" {
		return self
	}
	name := "neopbx-fax-printer"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	to := filepath.Join(dir, "agent", name)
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
	return &faxprinter.Autostart{Dir: dir, Extra: extra, Home: home, GOOS: runtime.GOOS,
		ConfigHome: os.Getenv("XDG_CONFIG_HOME"), RunKey: runKey(),
		Launchctl: func(args ...string) error { return exec.Command("/bin/launchctl", args...).Run() }}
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
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("/usr/bin/open", wakeURL)
	case "windows":
		cmd = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", wakeURL)
	default:
		cmd = exec.Command("xdg-open", wakeURL)
	}
	hideWindow(cmd)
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
	go func() {
		_, _ = io.Copy(log, r)
	}()
	os.Stderr = w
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

// startAgent starts the program at sign-in's way now, apart from the caller.
func startAgent(a *faxprinter.Autostart, debug bool) error {
	args := a.Args()
	if debug {
		args = append(args, "--debug")
	}
	dir := a.Dir
	cmd := exec.Command(a.Program, args...)
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	_ = cmd.Process.Release()
	for range 50 {
		if liveAgent(dir) != nil {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return errors.New("the printer did not start")
}

// backgroundCmd turns the printer at sign-in on or off for a folder.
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
		if icons := stableIcons(*dir, *iconDir); icons != "" {
			extra = append(extra, "--icons="+icons)
		}
	}
	a := autostart(*dir, extra...)
	if args[0] == "off" {
		if err := stopAgent(*dir, false); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		if runtime.GOOS != "windows" && a.Enabled() {
			if err := keyStore(*dir).Delete(); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
		}
		if err := a.Disable(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Println(`{"background":"off"}`)
		return 0
	}
	a.Program = stableProgram(*dir)
	if err := a.Enable(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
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
