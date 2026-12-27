package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/faxprinter"
)

// The test binary is the program too, for the tests that start it.
func TestMain(m *testing.M) {
	if os.Getenv("NEOPBX_FAX_PRINTER_AS_PROGRAM") == "1" {
		// The package database of a computer whose deb or rpm of the app was removed
		if os.Getenv("NEOPBX_FAX_PRINTER_TEST_PACKAGE") == "removed" {
			packageInstalled = func(kind string) (bool, bool) { return false, kind == "deb" || kind == "rpm" }
			appCheckEvery = 100 * time.Millisecond
		}
		os.Args = append([]string{"neopbx-fax-printer"}, os.Args[1:]...)
		main()
		return
	}
	os.Exit(m.Run())
}

func TestSignInStoreRetriesAfterRegistrationAndStoreFailures(t *testing.T) {
	dir := t.TempDir()
	store := &faxprinter.KeyStore{Dir: dir, LookPath: func(string) (string, error) { return "", os.ErrNotExist }}
	var failRegistration bool
	control := &faxprinter.Control{OnRegistered: func(bool, string) error {
		if failRegistration {
			return os.ErrPermission
		}
		return nil
	}}
	keepForSignIn(control, store)
	control.Reg.Secret = faxprinter.NewSecret()
	failRegistration = true
	if control.OnRegistered(true, "queue") == nil || store.Load() != "" {
		t.Fatal("saved before registration succeeded")
	}
	failRegistration = false
	blocked := filepath.Join(dir, "secret")
	if err := os.Mkdir(blocked, 0o700); err != nil {
		t.Fatal(err)
	}
	if control.OnRegistered(true, "queue") == nil {
		t.Fatal("a failed save was reported as success")
	}
	if err := os.Remove(blocked); err != nil {
		t.Fatal(err)
	}
	if control.OnRegistered(true, "queue") != nil || store.Load() != control.Reg.Secret {
		t.Fatal("did not retry saving the registered queue")
	}
	if control.OnRegistered(false, "queue") != nil || store.Load() != "" {
		t.Fatal("kept the removed queue")
	}
}

// Removing the printer (the uninstaller's step) also takes away its start at sign-in.
func TestRemovingThePrinterTakesItsSignInEntry(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the sign-in entry of another system is the system's own (Run key, launchd)")
	}
	home, dir := t.TempDir(), t.TempDir()
	if err := faxprinter.SaveState(dir, faxprinter.State{Port: 23456}); err != nil {
		t.Fatal(err)
	}
	a := &faxprinter.Autostart{Program: os.Args[0], Dir: dir, Home: home, GOOS: "linux"}
	if err := a.Enable(); err != nil || !a.Enabled() {
		t.Fatalf("entry: %v", err)
	}
	cmd := exec.Command(os.Args[0], "remove", "--dir", dir)
	// No print system: the test leaves the computer's own queues alone
	cmd.Env = append(os.Environ(), "NEOPBX_FAX_PRINTER_AS_PROGRAM=1", "HOME="+home, "XDG_CONFIG_HOME=", "CUPS_SERVER="+filepath.Join(home, "no-cups"))
	out, _ := cmd.CombinedOutput()
	if a.Enabled() {
		t.Fatalf("the sign-in entry stayed: %s", out)
	}
}

// The program at sign-in runs with nothing reading its standard error: what
// it says goes into agent.log in the printer's folder, the account's only.
func TestTheProgramAtSignInLogsIntoItsFolder(t *testing.T) {
	if !canStartAgent() {
		t.Skip("the background printer requires an unelevated account")
	}
	dir := t.TempDir()
	cmd := exec.Command(os.Args[0], "run", "--background", "--manage=false", "--dir", dir)
	cmd.Env = append(os.Environ(), "NEOPBX_FAX_PRINTER_AS_PROGRAM=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	defer func() {
		_ = cmd.Process.Kill()
		<-done
	}()
	var a *agentInfo
	for deadline := time.Now().Add(10 * time.Second); a == nil && time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		a = liveAgent(dir)
	}
	if a == nil {
		t.Fatal("the program did not start")
	}
	path := filepath.Join(dir, "agent.log")
	b, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(b), "takes printouts on port "+strconv.Itoa(a.Port)) {
		t.Fatalf("agent.log: %q, %v", b, err)
	}
	if fi, _ := os.Stat(path); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("agent.log is %v", fi.Mode().Perm())
	}
}

// Two programs at sign-in for one folder (launchd's and the one the app
// starts): the one that comes second while the first holds the folder ends
// at once and touches nothing.
func TestOnlyOneProgramAtSignInRunsForAFolder(t *testing.T) {
	if !canStartAgent() {
		t.Skip("the background printer requires an unelevated account")
	}
	dir := t.TempDir()
	if err := faxprinter.SaveState(dir, faxprinter.State{Port: 23456}); err != nil {
		t.Fatal(err)
	}
	// The first program holds the folder and has not answered yet
	if locked, err := lockAgent(dir); err != nil || !locked {
		t.Fatalf("lock: %v %v", locked, err)
	}
	defer func() { agentLock.Close(); agentLock = nil }()
	cmd := exec.Command(os.Args[0], "run", "--background", "--manage=false", "--dir", dir)
	cmd.Env = append(os.Environ(), "NEOPBX_FAX_PRINTER_AS_PROGRAM=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("the second program: %v", err)
		}
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		<-done
		t.Fatal("a second program runs for the folder")
	}
	if _, err := os.Stat(filepath.Join(dir, "agent.json")); !os.IsNotExist(err) {
		t.Fatalf("the second program wrote agent.json: %v", err)
	}
	if st, err := faxprinter.LoadState(dir); err != nil || st.Port != 23456 {
		t.Fatalf("the printer moved to %d (%v)", st.Port, err)
	}
}

// startProgram starts the program at sign-in for a folder, as the sign-in
// entry does, and stops it when the test ends.
func startProgram(t *testing.T, dir string) (*exec.Cmd, chan error) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "run", "--background", "--manage=false", "--dir", dir)
	cmd.Env = append(os.Environ(), "NEOPBX_FAX_PRINTER_AS_PROGRAM=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
	})
	return cmd, done
}

func waitLive(t *testing.T, dir string) *agentInfo {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if a := liveAgent(dir); a != nil {
			return a
		}
	}
	t.Fatal("no program at sign-in answers")
	return nil
}

// An agent.json left behind (the program ended without its cleanup) names
// a port another program may listen on. Neither the next program nor a
// look for the running one gives that listener the token: the next program
// starts, since no program holds the folder's lock, and moves the printer
// off the taken port.
func TestAStaleAgentFileAndAStrangerOnItsPortGetNoToken(t *testing.T) {
	if !canStartAgent() {
		t.Skip("the background printer requires an unelevated account")
	}
	var mu sync.Mutex
	var seen []string
	stranger := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.URL.String()+" "+r.Header.Get("Authorization"))
		mu.Unlock()
		// Says yes to everything, as a listener that wants the token would
		_, _ = w.Write([]byte(`{"proof":"00","state":"ready"}`))
	}))
	defer stranger.Close()
	port, _ := strconv.Atoi(stranger.URL[len("http://127.0.0.1:"):])
	dir := t.TempDir()
	if err := faxprinter.SaveState(dir, faxprinter.State{Port: port}); err != nil {
		t.Fatal(err)
	}
	stale, _ := json.Marshal(agentInfo{PID: 1, Port: port, Token: "left-behind-token"})
	if err := faxprinter.WriteOwnFile(filepath.Join(dir, "agent.json"), stale); err != nil {
		t.Fatal(err)
	}
	if liveAgent(dir) != nil {
		t.Fatal("the stranger passed as the program at sign-in")
	}
	startProgram(t, dir)
	a := waitLive(t, dir)
	if a.Port == port {
		t.Fatal("the program answers on the stranger's port")
	}
	if st, err := faxprinter.LoadState(dir); err != nil || st.Port == port {
		t.Fatalf("the printer stayed on the taken port %d (%v)", st.Port, err)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, line := range seen {
		if strings.Contains(line, "left-behind-token") || strings.Contains(line, a.Token) || strings.Contains(line, "Bearer") {
			t.Fatalf("the stranger got a token: %q", line)
		}
	}
}

// A second program for a folder whose program runs ends at once and
// leaves the first and its agent.json alone.
func TestASecondProgramForTheFolderLeavesTheFirstAlone(t *testing.T) {
	if !canStartAgent() {
		t.Skip("the background printer requires an unelevated account")
	}
	dir := t.TempDir()
	startProgram(t, dir)
	first := waitLive(t, dir)
	info, _ := os.ReadFile(filepath.Join(dir, "agent.json"))
	_, done := startProgram(t, dir)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("the second program: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("a second program runs for the folder")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "agent.json")); string(b) != string(info) {
		t.Fatalf("agent.json was replaced: %s", b)
	}
	if a := liveAgent(dir); a == nil || a.Port != first.Port {
		t.Fatal("the first program no longer answers")
	}
}

// The copy of the program that runs at sign-in (Windows, AppImage) is
// replaced by another build even when that build has the same size and an
// older time, as two Windows builds often do.
func TestTheCopyAtSignInIsReplacedByContentNotBySizeOrTime(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the running test binary cannot be copied over on Windows")
	}
	t.Setenv("APPIMAGE", "/tmp/NeoPBX.AppImage")
	dir := t.TempDir()
	to := stableProgram(dir)
	self, _ := os.Executable()
	if to == self || fileHash(to) != fileHash(self) {
		t.Fatalf("not copied: %s", to)
	}
	// Another build of the same size, newer than this one
	fi, _ := os.Stat(to)
	other := make([]byte, fi.Size())
	if err := os.WriteFile(to, other, 0o700); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(to, later, later); err != nil {
		t.Fatal(err)
	}
	if got := stableProgram(dir); got != to || fileHash(got) != fileHash(self) {
		t.Fatal("the other build stayed at sign-in")
	}
}

// The administrator's step from an AppImage runs the build that is open,
// also when something else lies in the account's folder by then.
func TestTheAdminStepRunsThisBuild(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("only an AppImage's program is copied for the step")
	}
	t.Setenv("APPIMAGE", "/tmp/NeoPBX.AppImage")
	dir := t.TempDir()
	c := setup(dir, "").(*faxprinter.CUPS)
	self, _ := os.Executable()
	fi, err := os.Stat(self)
	if err != nil {
		t.Fatal(err)
	}
	// Of the same size and newer than this build
	to := filepath.Join(dir, "admin", "neopbx-fax-printer")
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, make([]byte, fi.Size()), 0o700); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(to, later, later); err != nil {
		t.Fatal(err)
	}
	got, err := c.Program()
	if err != nil || got != to || fileHash(got) != fileHash(self) {
		t.Fatalf("the step runs another program: %s %v", got, err)
	}
	if left, _ := os.ReadDir(filepath.Dir(to)); len(left) != 1 {
		t.Fatalf("left beside it: %v", left)
	}
	// No copy, no step: never what lies there
	if err := os.RemoveAll(filepath.Dir(to)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Dir(to), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := c.Program(); err == nil {
		t.Fatalf("a step without its program: %s", got)
	}
}

// agent.log keeps its limit while the program runs, the earlier part kept once.
func TestTheSignInLogKeepsItsLimitWhileRunning(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent.log")
	l, err := openCappedLog(path, 1000)
	if err != nil {
		t.Fatal(err)
	}
	for range 30 {
		if _, err := l.Write([]byte(strings.Repeat("y", 99) + "\n")); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{path, path + ".1"} {
		fi, err := os.Stat(p)
		if err != nil || fi.Size() > 1000 {
			t.Fatalf("%s: %v %v", p, fi, err)
		}
	}
}

// The channel's token goes into no log of the program at sign-in, also
// with every request logged (--debug).
func TestTheTokenNeverReachesTheSignInLog(t *testing.T) {
	if !canStartAgent() {
		t.Skip("the background printer requires an unelevated account")
	}
	dir := t.TempDir()
	cmd := exec.Command(os.Args[0], "run", "--background", "--manage=false", "--debug", "--dir", dir)
	cmd.Env = append(os.Environ(), "NEOPBX_FAX_PRINTER_AS_PROGRAM=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	defer func() {
		_ = cmd.Process.Kill()
		<-done
	}()
	a := waitLive(t, dir)
	for _, path := range []string{"/app/printer", "/app/printouts", "/app/jobs", "/ipp/print"} {
		req, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d%s", a.Port, path), nil)
		req.Header.Set("Authorization", "Bearer "+a.Token)
		req.Header.Set("User-Agent", "agent "+a.Token)
		if res, err := http.DefaultClient.Do(req); err == nil {
			res.Body.Close()
		}
	}
	// A request on another path with the token in it
	if res, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/%s", a.Port, a.Token)); err == nil {
		res.Body.Close()
	}
	time.Sleep(200 * time.Millisecond)
	b, err := os.ReadFile(filepath.Join(dir, "agent.log"))
	if err != nil || len(b) == 0 {
		t.Fatalf("nothing logged: %v", err)
	}
	if strings.Contains(string(b), a.Token) {
		t.Fatalf("the token is in agent.log: %s", b)
	}
}

// The program at sign-in prints no first line: it says how many printouts
// the program before it held when it ended (a shutdown, a sign-out, a
// crash) in GET /app/printer until the app took the count.
func TestTheProgramAtSignInSaysHowManyPrintoutsWereLost(t *testing.T) {
	if !canStartAgent() {
		t.Skip("the background printer requires an unelevated account")
	}
	dir := t.TempDir()
	if err := faxprinter.SaveHeld(dir, 3); err != nil {
		t.Fatal(err)
	}
	startProgram(t, dir)
	a := waitLive(t, dir)
	lost := func() int {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/app/printer", a.Port), nil)
		req.Header.Set("Authorization", "Bearer "+a.Token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var st struct{ Lost int }
		if err := json.NewDecoder(res.Body).Decode(&st); err != nil {
			t.Fatal(err)
		}
		return st.Lost
	}
	if n := lost(); n != 3 {
		t.Fatalf("lost %d, want 3", n)
	}
	req, _ := http.NewRequest(http.MethodPost, fmt.Sprintf("http://127.0.0.1:%d/app/lost", a.Port), nil)
	req.Header.Set("Authorization", "Bearer "+a.Token)
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != 204 {
		t.Fatalf("taking the count: %v %v", res, err)
	}
	res.Body.Close()
	if n := lost(); n != 0 {
		t.Fatalf("lost %d after the app took it", n)
	}
}

// Removing the printer ends the program at sign-in.
func TestRemovingThePrinterEndsTheProgramAtSignIn(t *testing.T) {
	if !canStartAgent() || runtime.GOOS != "linux" {
		t.Skip("the background printer on Linux, unelevated")
	}
	home, dir := t.TempDir(), t.TempDir()
	if err := faxprinter.SaveState(dir, faxprinter.State{Port: faxprinter.RandomPort()}); err != nil {
		t.Fatal(err)
	}
	_, done := startProgram(t, dir)
	waitLive(t, dir)
	cmd := exec.Command(os.Args[0], "remove", "--dir", dir)
	// No print system: the test leaves the computer's own queues alone
	cmd.Env = append(os.Environ(), "NEOPBX_FAX_PRINTER_AS_PROGRAM=1", "HOME="+home, "XDG_CONFIG_HOME=", "CUPS_SERVER="+filepath.Join(home, "no-cups"))
	out, _ := cmd.CombinedOutput()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatalf("the program at sign-in still runs after remove: %s", out)
	}
	if liveAgent(dir) != nil {
		t.Fatal("a program still answers")
	}
}

// macOS: only a program in an installed app gets a sign-in entry.
func TestOnlyAnInstalledMacAppGetsTheSignInEntry(t *testing.T) {
	home := "/Users/clara"
	for program, want := range map[string]bool{
		"/Applications/NeoPBX.app/Contents/Resources/fax-printer/neopbx-fax-printer":                                     true,
		"/Users/clara/Applications/NeoPBX.app/Contents/Resources/fax-printer/neopbx-fax-printer":                         true,
		"/Volumes/NeoPBX/NeoPBX.app/Contents/Resources/fax-printer/neopbx-fax-printer":                                   false,
		"/private/var/folders/x1/T/AppTranslocation/1234/d/NeoPBX.app/Contents/Resources/fax-printer/neopbx-fax-printer": false,
		"/Applications/../tmp/NeoPBX.app/Contents/Resources/fax-printer/neopbx-fax-printer":                              false,
		"/Users/clara/Downloads/NeoPBX.app/Contents/Resources/fax-printer/neopbx-fax-printer":                            false,
	} {
		if got := installedOnMac(program, home); got != want {
			t.Errorf("%s: %v, want %v", program, got, want)
		}
	}
}

// When another program holds the queue's port, the program at sign-in
// moves to another port and keeps running, without ending in a loop that
// the system restarts (P149): the queue's jobs stay held until the set-up
// step points the queue at the new port, and the stranger gets nothing of
// the account's.
func TestAProgramAtSignInWhosePortIsTakenMovesAndSendsNothingThere(t *testing.T) {
	if !canStartAgent() {
		t.Skip("the background printer requires an unelevated account")
	}
	var mu sync.Mutex
	var seen []string
	stranger := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.URL.String()+" "+r.Header.Get("Authorization"))
		mu.Unlock()
	}))
	defer stranger.Close()
	port, _ := strconv.Atoi(stranger.URL[len("http://127.0.0.1:"):])
	dir := t.TempDir()
	if err := faxprinter.SaveState(dir, faxprinter.State{Port: port, Registered: true, Queue: "NeoPBX_Fax"}); err != nil {
		t.Fatal(err)
	}
	_, done := startProgram(t, dir)
	a := waitLive(t, dir)
	if a.Port == port {
		t.Fatal("agent.json names the stranger's port")
	}
	if st, err := faxprinter.LoadState(dir); err != nil || st.Port != a.Port {
		t.Fatalf("the printer's state names port %d, the program listens on %d (%v)", st.Port, a.Port, err)
	}
	select {
	case err := <-done:
		t.Fatalf("the program ended with %d", exitCode(err))
	case <-time.After(3 * time.Second):
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 0 {
		t.Fatalf("the stranger got %q", seen)
	}
}

// Something that ends the program at sign-in from outside (a kill, the
// system at a sign-out) makes it end with a failure, so systemd's
// Restart=on-failure and launchd's KeepAlive start it again; on Windows it
// waits for no signal that would hold the session's end (P141).
func TestAProgramAtSignInEndedFromOutsideEndsWithAFailure(t *testing.T) {
	if !canStartAgent() || runtime.GOOS == "windows" {
		t.Skip("signals on Linux and macOS, unelevated")
	}
	dir := t.TempDir()
	if err := faxprinter.SaveState(dir, faxprinter.State{Port: faxprinter.RandomPort()}); err != nil {
		t.Fatal(err)
	}
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGHUP} {
		cmd, done := startProgram(t, dir)
		waitLive(t, dir)
		_ = cmd.Process.Signal(sig)
		select {
		case err := <-done:
			if code := exitCode(err); code != 1 {
				t.Fatalf("%v: the program ended with %d", sig, code)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("%v: the program runs on", sig)
		}
	}
	if got := endSignals("windows"); len(got) != 1 || got[0] != os.Interrupt {
		t.Fatalf("Windows: the program waits for %v", got)
	}
}

func exitCode(err error) int {
	if err == nil {
		return 0
	}
	if e, ok := err.(*exec.ExitError); ok {
		return e.ExitCode()
	}
	return -1
}

// A folder that roams (a network home, a redirected AppData) is shared by
// the account's computers, and one of them runs the printer at sign-in:
// turning it on or off on another computer says which one, and does not
// report success.
func TestAnotherComputerRunningThePrinterIsNamed(t *testing.T) {
	if !canStartAgent() {
		t.Skip("the background printer requires an unelevated account")
	}
	dir := t.TempDir()
	if err := faxprinter.SaveState(dir, faxprinter.State{Port: faxprinter.RandomPort()}); err != nil {
		t.Fatal(err)
	}
	if held, _ := lockHeldElsewhere(dir); held {
		t.Fatal("a free folder counts as held")
	}
	// The other computer's program: its lock, its name, and no program that answers here
	if locked, err := lockAgent(dir); err != nil || !locked {
		t.Fatalf("lock: %v %v", locked, err)
	}
	defer func() { agentLock.Close(); agentLock = nil }()
	if held, host := lockHeldElsewhere(dir); !held || host != "" {
		t.Fatalf("this computer's own lock: %v %q", held, host)
	}
	if err := stopAgent(dir, false); err == nil || errors.As(err, new(errElsewhere)) {
		t.Fatalf("off with a program that does not answer: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "agent.host"), []byte("frontdesk-02\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var e errElsewhere
	if err := stopAgent(dir, false); !errors.As(err, &e) || e.host != "frontdesk-02" {
		t.Fatalf("off: %v", err)
	}
	home := t.TempDir()
	for _, verb := range []string{"on", "off"} {
		cmd := exec.Command(os.Args[0], "background", verb, "--dir", dir)
		cmd.Env = append(os.Environ(), "NEOPBX_FAX_PRINTER_AS_PROGRAM=1", "HOME="+home, "XDG_CONFIG_HOME="+filepath.Join(home, ".config"))
		cmd.Stdin = strings.NewReader("")
		out, err := cmd.Output()
		if code := exitCode(err); code != 6 || strings.TrimSpace(string(out)) != `{"background":"elsewhere","host":"frontdesk-02"}` {
			t.Fatalf("%s: %d %s", verb, code, out)
		}
	}
	if entries, _ := os.ReadDir(filepath.Join(home, ".config")); len(entries) != 0 {
		t.Fatalf("an entry at sign-in was written beside the other computer's: %v", entries)
	}
}

// The app went without its uninstaller (moved to the bin on a Mac, deleted
// by hand): at its next start the program at sign-in takes the printer
// out, its entry at sign-in and its own copy too, and ends.
func TestTheProgramAtSignInGoesWithItsApp(t *testing.T) {
	if !canStartAgent() || runtime.GOOS == "windows" {
		t.Skip("the background printer on Linux and macOS, unelevated")
	}
	home := t.TempDir()
	dir := filepath.Join(home, ".config", "NeoPBX", "fax-printer")
	if err := faxprinter.SaveState(dir, faxprinter.State{Port: faxprinter.RandomPort()}); err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(home, "Applications", "NeoPBX.app", "Contents", "MacOS", "NeoPBX")
	if err := faxprinter.WriteOwnFile(appFile(dir), []byte(app)); err != nil {
		t.Fatal(err)
	}
	// Starts found it missing on 13 days before: this one is the 14th
	if err := faxprinter.WriteOwnFile(appMissingFile(dir), []byte(missingDays(13))); err != nil {
		t.Fatal(err)
	}
	a := &faxprinter.Autostart{Program: os.Args[0], Dir: dir, Home: home, GOOS: runtime.GOOS}
	if err := a.Enable(); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "run", "--background", "--dir", dir)
	cmd.Env = append(os.Environ(), "NEOPBX_FAX_PRINTER_AS_PROGRAM=1", "HOME="+home, "XDG_CONFIG_HOME=")
	done := make(chan error, 1)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("the program: %v", err)
		}
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("the program runs on without its app")
	}
	if a.Enabled() {
		t.Fatal("the entry at sign-in stayed")
	}
	for _, gone := range []string{"agent", "state.json", "agent.json"} {
		if _, err := os.Stat(filepath.Join(dir, gone)); !os.IsNotExist(err) {
			t.Fatalf("%s stayed: %v", gone, err)
		}
	}
	log, _ := os.ReadFile(filepath.Join(dir, "agent.log"))
	if !strings.Contains(string(log), "NeoPBX is gone: its fax printer was taken out") {
		t.Fatalf("agent.log: %s", log)
	}
}

// The deb or rpm of the app is removed while the program at sign-in runs
// (#2494): the package's removal cannot reach the account's home, so the
// program notices its app's program is gone and the package database no
// longer has it, takes the printer out with its entry at sign-in and its
// own copy, and ends, without waiting 14 days.
func TestTheProgramAtSignInGoesWhenItsPackageIsRemoved(t *testing.T) {
	if !canStartAgent() || runtime.GOOS != "linux" {
		t.Skip("deb and rpm packages are Linux only")
	}
	home := t.TempDir()
	dir := filepath.Join(home, ".config", "NeoPBX", "fax-printer")
	if err := faxprinter.SaveState(dir, faxprinter.State{Port: faxprinter.RandomPort()}); err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(home, "opt", "neopbx", "neopbx-fax-printer")
	if err := os.MkdirAll(filepath.Dir(app), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(app, nil, 0o700); err != nil {
		t.Fatal(err)
	}
	for file, content := range map[string]string{appFile(dir): app, appKindFile(dir): "deb"} {
		if err := faxprinter.WriteOwnFile(file, []byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	a := &faxprinter.Autostart{Program: os.Args[0], Dir: dir, Home: home, GOOS: runtime.GOOS}
	if err := a.Enable(); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "run", "--background", "--dir", dir)
	cmd.Env = append(os.Environ(), "NEOPBX_FAX_PRINTER_AS_PROGRAM=1", "NEOPBX_FAX_PRINTER_TEST_PACKAGE=removed", "HOME="+home, "XDG_CONFIG_HOME=")
	done := make(chan error, 1)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { done <- cmd.Wait() }()
	t.Cleanup(func() { _ = cmd.Process.Kill(); <-done })
	waitLive(t, dir)
	// The program is still there: the printer stays
	select {
	case err := <-done:
		t.Fatalf("the program ended with its app still there: %d", exitCode(err))
	case <-time.After(500 * time.Millisecond):
	}
	if err := os.Remove(app); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		done <- err
		if err != nil {
			t.Fatalf("the program: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the program runs on after its package was removed")
	}
	if a.Enabled() {
		t.Fatal("the entry at sign-in stayed")
	}
	for _, gone := range []string{"agent", "state.json", "agent.json"} {
		if _, err := os.Stat(filepath.Join(dir, gone)); !os.IsNotExist(err) {
			t.Fatalf("%s stayed: %v", gone, err)
		}
	}
	log, _ := os.ReadFile(filepath.Join(dir, "agent.log"))
	if !strings.Contains(string(log), "NeoPBX is gone: its fax printer was taken out") {
		t.Fatalf("agent.log: %s", log)
	}
}

// Only a deb or rpm that the package database no longer has counts as
// removed: an AppImage, an app without a kind, a package still installed
// and an app still there keep the rule of 14 days (P149).
func TestOnlyARemovedPackageTakesThePrinterAtOnce(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("deb and rpm packages are Linux only")
	}
	installed := true
	before := packageInstalled
	t.Cleanup(func() { packageInstalled = before })
	packageInstalled = func(kind string) (bool, bool) { return installed, kind == "deb" || kind == "rpm" }
	dir := t.TempDir()
	app := filepath.Join(dir, "app", "neopbx-fax-printer")
	_ = os.MkdirAll(filepath.Dir(app), 0o700)
	_ = os.WriteFile(app, nil, 0o700)
	_ = faxprinter.WriteOwnFile(appFile(dir), []byte(app))
	for _, tc := range []struct {
		name, kind       string
		there, installed bool
		want             bool
	}{
		{"a removed deb", "deb", false, false, true},
		{"a removed rpm", "rpm", false, false, true},
		{"a deb still installed", "deb", false, true, false},
		{"a deb whose program is there", "deb", true, false, false},
		{"an AppImage", "appimage", false, false, false},
		{"an app without a kind", "", false, false, false},
	} {
		_ = faxprinter.WriteOwnFile(appKindFile(dir), []byte(tc.kind))
		if tc.there {
			_ = os.WriteFile(app, nil, 0o700)
		} else {
			_ = os.Remove(app)
		}
		installed = tc.installed
		if got := appUninstalled(dir); got != tc.want {
			t.Errorf("%s: uninstalled %v, want %v", tc.name, got, tc.want)
		}
	}
}

// An app missing at one start (an update by hand, a renamed AppImage, a
// disk not mounted yet) is not gone: the printer and its entry stay, and a
// start that finds the app again forgets (P149).
func TestAnAppMissingAtOneStartKeepsThePrinter(t *testing.T) {
	if !canStartAgent() || runtime.GOOS == "windows" {
		t.Skip("the background printer on Linux and macOS, unelevated")
	}
	home := t.TempDir()
	dir := filepath.Join(home, ".config", "NeoPBX", "fax-printer")
	if err := faxprinter.SaveState(dir, faxprinter.State{Port: faxprinter.RandomPort()}); err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(home, "Apps", "NeoPBX-1.0.0.AppImage")
	if err := faxprinter.WriteOwnFile(appFile(dir), []byte(app)); err != nil {
		t.Fatal(err)
	}
	a := &faxprinter.Autostart{Program: os.Args[0], Dir: dir, Home: home, GOOS: runtime.GOOS}
	if err := a.Enable(); err != nil {
		t.Fatal(err)
	}
	// Missing on 12 days before: this start is the 13th, and it stays
	if err := faxprinter.WriteOwnFile(appMissingFile(dir), []byte(missingDays(12))); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "run", "--background", "--dir", dir)
	cmd.Env = append(os.Environ(), "NEOPBX_FAX_PRINTER_AS_PROGRAM=1", "HOME="+home, "XDG_CONFIG_HOME=")
	done := make(chan error, 1)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { done <- cmd.Wait() }()
	t.Cleanup(func() { _ = cmd.Process.Kill(); <-done })
	waitLive(t, dir)
	select {
	case err := <-done:
		t.Fatalf("the program ended with %d", exitCode(err))
	case <-time.After(2 * time.Second):
	}
	if !a.Enabled() {
		t.Fatal("the entry at sign-in went")
	}
	if _, err := os.Stat(filepath.Join(dir, "state.json")); err != nil {
		t.Fatalf("the printer's state went: %v", err)
	}
	if m := faxprinter.LoadAgentMode(dir); !m.OpenApp || m.SignedOut {
		t.Fatalf("the mode changed to %+v", m)
	}
	// The app is back: the count starts again
	if err := os.MkdirAll(filepath.Dir(app), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(app, nil, 0o700); err != nil {
		t.Fatal(err)
	}
	if days, gone := appMissingDays(dir, time.Now()); gone || days != 0 {
		t.Fatalf("the app is there: missing %v %v", days, gone)
	}
	if _, err := os.Stat(appMissingFile(dir)); !os.IsNotExist(err) {
		t.Fatalf("the count stayed: %v", err)
	}
	// Missing again: from today; more starts on the same day count once, and a start with a clock 20 days
	// off adds one day, not 20
	_ = os.Remove(app)
	now := time.Now()
	for range 3 {
		if days, gone := appMissingDays(dir, now); !gone || days != 1 {
			t.Fatalf("missing again today: %v %v", days, gone)
		}
	}
	if days, _ := appMissingDays(dir, now.AddDate(0, 0, -20)); days != 2 {
		t.Fatalf("a start with the clock 20 days back: %d days", days)
	}
	for i := 1; i < appGoneDays-1; i++ {
		if days, _ := appMissingDays(dir, now.AddDate(0, 0, i)); days != 2+i {
			t.Fatalf("day %d: %d days", i, days)
		}
	}
	if days, _ := appMissingDays(dir, now.AddDate(0, 0, appGoneDays)); days < appGoneDays {
		t.Fatalf("on the 14th day: %d", days)
	}
}

// missingDays is the count file of starts that found the app missing on n days before today.
func missingDays(n int) string {
	var b strings.Builder
	for i := n; i >= 1; i-- {
		b.WriteString(time.Now().AddDate(0, 0, -i).Format(time.DateOnly) + "\n")
	}
	return b.String()
}

// #1766: the program at sign-in writes what it says into agent.log through
// the size limit, not around it: a program logging every request keeps the
// log at 1 MB and starts it again.
func TestTheProgramAtSignInKeepsItsLogWithinItsLimit(t *testing.T) {
	if !canStartAgent() || runtime.GOOS == "windows" {
		t.Skip("the background printer on Linux and macOS, unelevated")
	}
	dir := t.TempDir()
	if err := faxprinter.SaveState(dir, faxprinter.State{Port: faxprinter.RandomPort()}); err != nil {
		t.Fatal(err)
	}
	// Started as at sign-in: nothing reads its standard error, so it logs into its folder
	cmd := exec.Command(os.Args[0], "run", "--background", "--manage=false", "--debug", "--dir", dir)
	cmd.Env = append(os.Environ(), "NEOPBX_FAX_PRINTER_AS_PROGRAM=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	a := waitLive(t, dir)
	client := &http.Client{Timeout: 5 * time.Second}
	url := fmt.Sprintf("http://127.0.0.1:%d/", a.Port)
	log := filepath.Join(dir, "agent.log")
	for i := 0; ; i++ {
		res, err := client.Get(url)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if i%500 == 0 {
			if _, err := os.Stat(log + ".1"); err == nil {
				break
			}
			if i > 60000 {
				t.Fatal("the log never started again")
			}
		}
	}
	for _, p := range []string{log, log + ".1"} {
		fi, err := os.Stat(p)
		if err != nil || fi.Size() > agentLogMax {
			t.Fatalf("%s: %v %v", p, fi, err)
		}
	}
}

// #1766: removing the printer with --discard (the uninstaller) asks the
// program at sign-in to end with its printouts; without it, only when it
// holds none.
func TestRemoveWithDiscardEndsTheProgramAtSignInWithItsPrintouts(t *testing.T) {
	for _, discard := range []bool{true, false} {
		dir := t.TempDir()
		if err := faxprinter.SaveState(dir, faxprinter.State{Port: faxprinter.RandomPort()}); err != nil {
			t.Fatal(err)
		}
		const token = "agent-token-for-the-tests-0123456789abcdef"
		var mu sync.Mutex
		var asked []string
		agent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/app/proof":
				_ = json.NewEncoder(w).Encode(map[string]string{"proof": faxprinter.TokenProof(token, r.URL.Query().Get("nonce"))})
			case "/app/agent/quit":
				mu.Lock()
				asked = append(asked, r.URL.RawQuery)
				mu.Unlock()
				_ = os.Remove(filepath.Join(dir, "agent.json"))
				w.WriteHeader(http.StatusNoContent)
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		port, _ := strconv.Atoi(agent.URL[len("http://127.0.0.1:"):])
		info, _ := json.Marshal(agentInfo{PID: 1, Port: port, Token: token})
		if err := faxprinter.WriteOwnFile(filepath.Join(dir, "agent.json"), info); err != nil {
			t.Fatal(err)
		}
		args := []string{"remove", "--dir", dir}
		if discard {
			args = append(args, "--discard")
		}
		home := t.TempDir()
		cmd := exec.Command(os.Args[0], args...)
		cmd.Env = append(os.Environ(), "NEOPBX_FAX_PRINTER_AS_PROGRAM=1", "HOME="+home, "XDG_CONFIG_HOME="+filepath.Join(home, ".config"))
		_ = cmd.Run()
		agent.Close()
		mu.Lock()
		want := `[""]`
		if discard {
			want = `["discard=1"]`
		}
		if fmt.Sprintf("%q", asked) != want {
			t.Fatalf("discard %v: the program at sign-in was asked %q", discard, asked)
		}
		mu.Unlock()
	}
}
