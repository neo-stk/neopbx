package main

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/faxprinter"
)

// The test binary is the program too, for the tests that start it.
func TestMain(m *testing.M) {
	if os.Getenv("NEOPBX_FAX_PRINTER_AS_PROGRAM") == "1" {
		os.Args = append([]string{"neopbx-fax-printer"}, os.Args[1:]...)
		main()
		return
	}
	os.Exit(m.Run())
}

// Two programs at sign-in that start at once (launchd's agent and the one
// "background on" starts, on macOS) find the port taken by the other before
// it says it runs: the second one ends, and the printer stays at its port,
// which CUPS's queue has in its address.
func TestASecondProgramAtSignInLeavesThePrinterAtItsPort(t *testing.T) {
	if !canStartAgent() {
		t.Skip("the background printer requires an unelevated account")
	}
	dir := t.TempDir()
	// The first copy holds the printer's port and has not written agent.json yet
	hold, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer hold.Close()
	port := hold.Addr().(*net.TCPAddr).Port
	if err := faxprinter.SaveState(dir, faxprinter.State{Port: port}); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "run", "--background", "--manage=false", "--dir", dir)
	cmd.Env = append(os.Environ(), "NEOPBX_FAX_PRINTER_AS_PROGRAM=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	// ... and says so a moment later
	time.Sleep(300 * time.Millisecond)
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer first" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"state":"ready"}`))
	}))
	defer first.Close()
	fp, _ := strconv.Atoi(first.URL[len("http://127.0.0.1:"):])
	info, _ := json.Marshal(agentInfo{PID: 1, Port: fp, Token: "first"})
	if err := faxprinter.WriteOwnFile(filepath.Join(dir, "agent.json"), info); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("the second program: %v", err)
		}
	case <-time.After(20 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("the second program still runs")
	}
	st, err := faxprinter.LoadState(dir)
	if err != nil || st.Port != port {
		t.Fatalf("the printer moved from %d to %d (%v)", port, st.Port, err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "agent.json"))
	if string(b) != string(info) {
		t.Fatalf("agent.json was replaced: %s", b)
	}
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

// A program at sign-in that finds another one answering for its folder
// ends at once and leaves the running one alone.
func TestTheProgramAtSignInLeavesARunningOneAlone(t *testing.T) {
	if !canStartAgent() {
		t.Skip("the background printer requires an unelevated account")
	}
	dir := t.TempDir()
	running := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer running" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`[]`))
	}))
	defer running.Close()
	port, _ := strconv.Atoi(running.URL[len("http://127.0.0.1:"):])
	info, _ := json.Marshal(agentInfo{PID: 1, Port: port, Token: "running"})
	if err := faxprinter.WriteOwnFile(filepath.Join(dir, "agent.json"), info); err != nil {
		t.Fatal(err)
	}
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
		t.Fatal("a second program runs for the folder")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "agent.json")); string(b) != string(info) {
		t.Fatalf("agent.json was replaced: %s", b)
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
