package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeUpdate is Windows for the update steps.
type fakeUpdate struct {
	mu         sync.Mutex
	alivePid   func(pid int) bool
	here       map[string]int
	others     map[string]int
	code       int
	err        error
	runCode    int
	prove      func(path string) error
	links      func(path string) error
	elevated   [][]string
	started    [][]string
	startedGUI [][]string
	ran        [][]string
	startErr   error
	openErr    error
	// folders: what was done to folders, in order ("private <path>", "readable <path>", "open <path>")
	folders []string
}

func (f *fakeUpdate) alive(pid int) bool {
	if f.alivePid == nil {
		return false
	}
	return f.alivePid(pid)
}

func (f *fakeUpdate) running(_, name string) (int, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.here[name], f.others[name], nil
}

func (f *fakeUpdate) elevate(exe string, args []string) (int, error) {
	f.elevated = append(f.elevated, append([]string{exe}, args...))
	return f.code, f.err
}

func (f *fakeUpdate) makeAdminDir(path string, readable bool) error {
	f.folders = append(f.folders, map[bool]string{true: "readable ", false: "private "}[readable]+path)
	return os.Mkdir(path, 0o755)
}

func (f *fakeUpdate) letAccountsRead(path string) error {
	f.folders = append(f.folders, "open "+path)
	return f.openErr
}

func (f *fakeUpdate) proveAdminDir(path string, _ bool) error {
	if f.prove != nil {
		return f.prove(path)
	}
	return nil
}

func (f *fakeUpdate) noLinks(path string) error {
	if f.links != nil {
		return f.links(path)
	}
	return nil
}

func (f *fakeUpdate) start(exe string, args []string) (int, error) {
	f.started = append(f.started, append([]string{exe}, args...))
	return 4242, f.startErr
}

func (f *fakeUpdate) startGUI(exe string, args []string) (int, error) {
	f.startedGUI = append(f.startedGUI, append([]string{exe}, args...))
	return 4243, f.startErr
}

func (f *fakeUpdate) run(exe string, args []string) (int, error) {
	f.ran = append(f.ran, append([]string{exe}, args...))
	return f.runCode, nil
}

func (f *fakeUpdate) msiexec() string { return "msiexec.exe" }

const testMSI = "neopbx-desktop-1.1.0-windows-x64.msi"

// signedRelease writes a package, its list and the list's signature with a
// key the build takes as the test key, and gives their folder.
func signedRelease(t *testing.T, body []byte) string {
	t.Helper()
	return signedReleaseSum(t, body, asItIs)
}

// signedReleaseSum is signedRelease with the list's hash as sum makes it.
func signedReleaseSum(t *testing.T, body []byte, sum func(string) string) string {
	t.Helper()
	dir := t.TempDir()
	signedList(t, dir, testMSI, "1.1.0", body, sum)
	return dir
}

// signedList writes the package name with body into dir, and beside it the signed list that names it for version.
func signedList(t *testing.T, dir, name, version string, body []byte, sum func(string) string) {
	t.Helper()
	pub, priv, _ := ed25519.GenerateKey(nil)
	old := testReleaseKey
	testReleaseKey = hex.EncodeToString(pub)
	t.Cleanup(func() { testReleaseKey = old })
	digest := sha256.Sum256(body)
	manifest, _ := json.Marshal(map[string]any{"schema_version": 1, "product": "neopbx-desktop", "version": version, "prerelease": strings.Contains(version, "-"),
		"files": []map[string]any{{"name": name, "os": "windows", "arch": "x64", "size_bytes": len(body), "sha256": sum(hex.EncodeToString(digest[:]))}}})
	for file, b := range map[string][]byte{"manifest.json": manifest, "manifest.json.sig": ed25519.Sign(priv, manifest), name: body} {
		if err := os.WriteFile(filepath.Join(dir, file), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func asItIs(sum string) string { return sum }

// installFolder is an install folder for the whole computer with this
// program in it, which the raised step takes as its own.
func installFolder(t *testing.T, kind string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "package-kind"), []byte(kind+"\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	self := filepath.Join(dir, "neopbx-fax-printer.exe")
	if err := os.WriteFile(self, []byte("this program"), 0o755); err != nil {
		t.Fatal(err)
	}
	old := executablePath
	executablePath = func() (string, error) { return self, nil }
	t.Cleanup(func() { executablePath = old })
	return dir
}

func fastUpdates(t *testing.T) {
	poll, fax := pollEvery, faxPrinterWait
	pollEvery, faxPrinterWait = time.Millisecond, 30*time.Millisecond
	t.Cleanup(func() { pollEvery, faxPrinterWait = poll, fax })
}

const nonce = "0123456789abcdef0123456789abcdef"

func raisedArgs(source string) []string {
	return []string{"raised", "--source", source, "--name", testMSI, "--version", "1.1.0", "--app-pid", "77", "--nonce", nonce, "--cancel", filepath.Join(source, "cancel")}
}

// P155a (1): the raised step works only in a folder it made itself inside
// the install folder and proved, copies and checks the package there, and
// hands over to a copy of itself there; a folder anyone made first, one it
// cannot prove, a link on the way, a package the list does not name or
// another person's NeoPBX make it refuse with nothing started.
func TestTheRaisedStepWorksOnlyInAFolderItMadeAndProved(t *testing.T) {
	fastUpdates(t)
	source := signedRelease(t, []byte("the msi of 1.1.0"))

	dir := installFolder(t, "msi")
	f := &fakeUpdate{}
	if code := runUpdate(raisedArgs(source), f); code != raisedOK {
		t.Fatalf("the signed package: %d", code)
	}
	work := filepath.Join(dir, "updates", nonce)
	for _, name := range []string{testMSI, "manifest.json", "manifest.json.sig", "neopbx-update.exe"} {
		if !exists(filepath.Join(work, name)) {
			t.Errorf("%s not in the raised step's folder", name)
		}
	}
	if len(f.started) != 1 || len(f.startedGUI) != 0 || f.started[0][0] != filepath.Join(work, "neopbx-update.exe") || f.started[0][2] != "finish" {
		t.Fatalf("started %q startedGUI %q", f.started, f.startedGUI)
	}
	if readPid(filepath.Join(work, "pid")) != 4242 {
		t.Error("the finishing step's process is not written down")
	}

	refused := func(why string, want int, prepare func(dir string, f *fakeUpdate), args ...string) {
		t.Helper()
		dir := installFolder(t, "msi")
		f := &fakeUpdate{}
		prepare(dir, f)
		if len(args) == 0 {
			args = raisedArgs(source)
		}
		if code := runUpdate(args, f); code != want {
			t.Errorf("%s: %d, want %d", why, code, want)
		}
		if len(f.started) != 0 || len(f.startedGUI) != 0 {
			t.Errorf("%s: started %q startedGUI %q", why, f.started, f.startedGUI)
		}
		if exists(filepath.Join(dir, "updates", nonce, testMSI)) {
			t.Errorf("%s: the package stayed", why)
		}
	}
	// The attack of P155a (1): the folder made first by someone else
	refused("a folder made first", raisedFolder, func(dir string, _ *fakeUpdate) {
		_ = os.MkdirAll(filepath.Join(dir, "updates", nonce), 0o777)
	})
	refused("a folder it cannot prove", raisedFolder, func(dir string, f *fakeUpdate) {
		f.prove = func(path string) error {
			if strings.HasSuffix(path, nonce) {
				return errors.New("lets S-1-5-21-9 change it")
			}
			return nil
		}
	})
	refused("an install folder others may change", raisedFolder, func(dir string, f *fakeUpdate) {
		f.prove = func(path string) error {
			if path == dir {
				return errors.New("lets S-1-5-32-545 change it")
			}
			return nil
		}
	})
	refused("a junction on the way", raisedFolder, func(dir string, f *fakeUpdate) {
		f.links = func(string) error { return errors.New("a junction") }
	})
	refused("another person's fax printer at sign-in", raisedOthersOpen, func(_ string, f *fakeUpdate) {
		f.others = map[string]int{"neopbx-fax-printer.exe": 1}
	})
	refused("another person's NeoPBX", raisedOthersOpen, func(_ string, f *fakeUpdate) {
		f.others = map[string]int{"neopbx.exe": 1}
	})
	changed := signedRelease(t, []byte("the msi of 1.1.0"))
	_ = os.WriteFile(filepath.Join(changed, testMSI), []byte("the msi of 6.6.6"), 0o600)
	refused("a package the list does not name", raisedCheck, func(string, *fakeUpdate) {}, raisedArgs(changed)...)
	refused("an install for one account", raisedFailed, func(dir string, _ *fakeUpdate) {
		_ = os.WriteFile(filepath.Join(dir, "package-kind"), []byte("exe"), 0o644)
	})
	refused("a junction in the install folder", raisedFolder, func(dir string, f *fakeUpdate) {
		f.links = func(path string) error {
			if path == dir {
				return errors.New("a junction")
			}
			return nil
		}
	})
	// The whole hash: one that differs only in its last digit is another package
	lastDigit := signedReleaseSum(t, []byte("the msi of 1.1.0"), func(sum string) string {
		return sum[:len(sum)-1] + map[bool]string{true: "1", false: "0"}[sum[len(sum)-1] == '0']
	})
	refused("a hash that differs in its last digit", raisedCheck, func(string, *fakeUpdate) {}, raisedArgs(lastDigit)...)
}

// The raised step reads the signed list before it takes anything else the
// asker names: only a package the list names is copied, no more of it than
// its signed size, into a folder only administrators and the system read
// until all of it is checked.
func TestTheRaisedStepCopiesOnlyWhatTheSignedListNames(t *testing.T) {
	fastUpdates(t)
	var copied []string
	old := copyInto
	copyInto = func(src, dst string, max int64) error {
		copied = append(copied, fmt.Sprintf("%s %d", filepath.Base(src), max))
		return copyNew(src, dst, max)
	}
	t.Cleanup(func() { copyInto = old })
	body := []byte("the msi of 1.1.0")
	source := signedRelease(t, body)
	dir := installFolder(t, "msi")
	f := &fakeUpdate{}
	if code := runUpdate(raisedArgs(source), f); code != raisedOK {
		t.Fatalf("the signed package: %d", code)
	}
	if want := fmt.Sprintf("%s %d", testMSI, len(body)); len(copied) != 3 || copied[2] != want {
		t.Fatalf("copied %q, the package last and at its signed size %q", copied, want)
	}
	work := filepath.Join(dir, "updates", nonce)
	if len(f.folders) == 0 || f.folders[len(f.folders)-1] != "open "+work || !slices.Contains(f.folders, "private "+work) {
		t.Fatalf("folders %q: private until checked, open last", f.folders)
	}
	// The folder cannot be opened to the accounts: nothing is handed over, the folder is gone, and the step
	// has written nothing at the cancel path the asker names
	closed := signedRelease(t, body)
	closedDir := installFolder(t, "msi")
	f = &fakeUpdate{openErr: errors.New("no access list")}
	if code := runUpdate(raisedArgs(closed), f); code != raisedFailed {
		t.Fatalf("a folder that cannot be opened to the accounts: %d", code)
	}
	if len(f.started) != 0 || len(f.startedGUI) != 0 || exists(filepath.Join(closed, "cancel")) {
		t.Fatalf("started %q startedGUI %q, cancel file written %v", f.started, f.startedGUI, exists(filepath.Join(closed, "cancel")))
	}
	if entries, err := os.ReadDir(filepath.Join(closedDir, "updates")); err != nil || len(entries) != 0 {
		t.Fatalf("the step's folder was left behind: %v", entries)
	}
	// A list not signed with the release key: the package is never opened, the folder never opened to accounts
	unsigned := signedRelease(t, body)
	_ = os.WriteFile(filepath.Join(unsigned, "manifest.json.sig"), make([]byte, 64), 0o600)
	copied, f = nil, &fakeUpdate{}
	installFolder(t, "msi")
	if code := runUpdate(raisedArgs(unsigned), f); code != raisedCheck {
		t.Fatalf("an unsigned list: %d", code)
	}
	for _, c := range copied {
		if strings.HasPrefix(c, testMSI) {
			t.Fatalf("the package was copied before its list was checked: %q", copied)
		}
	}
	for _, d := range f.folders {
		if strings.HasPrefix(d, "open ") {
			t.Fatalf("a folder was opened to the accounts: %q", f.folders)
		}
	}
}

// finishing prepares the raised step's folder as the raised step leaves it
// and makes this program the copy in it.
func finishing(t *testing.T, body []byte) (dir, work string) {
	t.Helper()
	fastUpdates(t)
	source := signedRelease(t, body)
	dir = installFolder(t, "msi")
	work = filepath.Join(dir, "updates", nonce)
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{testMSI, "manifest.json", "manifest.json.sig"} {
		if err := copyNew(filepath.Join(source, name), filepath.Join(work, name), 1<<20); err != nil {
			t.Fatal(err)
		}
	}
	self := filepath.Join(work, "neopbx-update.exe")
	executablePath = func() (string, error) { return self, nil }
	return dir, work
}

func finishArgs(dir, work, cancel string) []string {
	return []string{"finish", "--work", work, "--dir", dir, "--name", testMSI, "--version", "1.1.0", "--app-pid", "77", "--cancel", cancel}
}

func resultOf(t *testing.T, path string) string {
	t.Helper()
	b, _ := os.ReadFile(path)
	return strings.TrimSpace(string(b))
}

// P155a (3), F7: the finishing step waits for the app with no limit, is
// cancelled by the app while it runs, checks again right before msiexec
// (nobody opened NeoPBX, the copy is the checked one) and runs msiexec only
// on that copy.
func TestTheRaisedStepFinishesOnlyWhatItCheckedOnceTheAppEnded(t *testing.T) {
	body := []byte("the msi of 1.1.0")

	dir, work := finishing(t, body)
	polls := 0
	f := &fakeUpdate{alivePid: func(int) bool { polls++; return polls < 50 }}
	if code := runUpdate(finishArgs(dir, work, filepath.Join(t.TempDir(), "cancel")), f); code != 0 {
		t.Fatal(code)
	}
	if got := resultOf(t, filepath.Join(work, "result")); got != "ok 1.1.0" {
		t.Fatalf("result %q", got)
	}
	want := []string{"msiexec.exe", "/i", filepath.Join(work, testMSI), "/qn", "/norestart"}
	if len(f.ran) != 1 || !slices.Equal(f.ran[0], want) {
		t.Fatalf("ran %q", f.ran)
	}
	if polls < 50 {
		t.Error("installed while the app ran")
	}
	if exists(filepath.Join(work, testMSI)) {
		t.Error("the package stayed after the install")
	}

	for _, c := range []struct {
		why, result string
		prepare     func(work, cancel string, f *fakeUpdate)
	}{
		{"cancelled by the app while it runs", "cancelled 1.1.0", func(_, cancel string, f *fakeUpdate) {
			_ = os.WriteFile(cancel, nil, 0o600)
			f.alivePid = func(int) bool { return true }
		}},
		{"another person opened NeoPBX meanwhile", "failed others_open 1.1.0", func(_, _ string, f *fakeUpdate) {
			f.others = map[string]int{"neopbx.exe": 1}
		}},
		{"the copy changed after the check", "failed refused 1.1.0", func(work, _ string, _ *fakeUpdate) {
			_ = os.WriteFile(filepath.Join(work, testMSI), []byte("the msi of 6.6.6"), 0o600)
		}},
		{"the folder is no longer the step's", "failed refused 1.1.0", func(_, _ string, f *fakeUpdate) {
			f.prove = func(string) error { return errors.New("lets S-1-5-21-9 change it") }
		}},
		{"a fax printer that does not end", "failed fax_printer 1.1.0", func(_, _ string, f *fakeUpdate) {
			f.here = map[string]int{"neopbx-fax-printer.exe": 1}
		}},
	} {
		dir, work := finishing(t, body)
		cancel := filepath.Join(t.TempDir(), "cancel")
		f := &fakeUpdate{}
		c.prepare(work, cancel, f)
		_ = runUpdate(finishArgs(dir, work, cancel), f)
		if got := resultOf(t, filepath.Join(work, "result")); got != c.result {
			t.Errorf("%s: %q", c.why, got)
		}
		if len(f.ran) != 0 {
			t.Errorf("%s: ran %q", c.why, f.ran)
		}
	}

	dir, work = finishing(t, body)
	f = &fakeUpdate{runCode: 1603}
	_ = runUpdate(finishArgs(dir, work, filepath.Join(t.TempDir(), "cancel")), f)
	if got := resultOf(t, filepath.Join(work, "result")); got != "failed installer 1.1.0" {
		t.Errorf("msiexec failed: %q", got)
	}

	// Started from anywhere else than the step's own folder, it does nothing
	dir, work = finishing(t, body)
	executablePath = func() (string, error) { return filepath.Join(dir, "neopbx-fax-printer.exe"), nil }
	f = &fakeUpdate{}
	if code := runUpdate(finishArgs(dir, work, filepath.Join(t.TempDir(), "cancel")), f); code != raisedFailed || len(f.ran) != 0 {
		t.Errorf("from the install folder: %d, ran %q", code, f.ran)
	}
}

func helperArgs(kind, dir, pkg, folder string, hidden bool) []string {
	args := []string{"helper", "--kind", kind, "--dir", dir, "--package", pkg, "--version", "1.1.0", "--running", "1.0.0", "--app-pid", "77",
		"--result", filepath.Join(folder, "result"), "--status", filepath.Join(folder, "status"),
		"--cancel", filepath.Join(folder, "cancel"), "--nonce", nonce}
	if hidden {
		args = append(args, "--hidden")
	}
	return args
}

// P155 (1), P155a (3): the account's helper for the per-account installer
// waits for the app with no limit, gives up when the app cancels (a call or
// a fax), installs only once the app and its fax printer programs ended,
// and always starts the app again the way it was.
func TestTheAccountsHelperInstallsOnlyOnceTheAppEndedAndStartsItAgain(t *testing.T) {
	fastUpdates(t)
	dir, folder := t.TempDir(), t.TempDir()
	pkg := filepath.Join(t.TempDir(), "neopbx-desktop-1.1.0-windows-x64.exe")
	signedList(t, filepath.Dir(pkg), filepath.Base(pkg), "1.1.0", []byte("the installer"), asItIs)
	polls := 0
	f := &fakeUpdate{alivePid: func(int) bool { polls++; return polls < 200 }}
	if code := runUpdate(helperArgs("exe", dir, pkg, folder, true), f); code != 0 {
		t.Fatal(code)
	}
	if resultOf(t, filepath.Join(folder, "status")) != "ready" || resultOf(t, filepath.Join(folder, "result")) != "ok 1.1.0" {
		t.Fatalf("status %q result %q", resultOf(t, filepath.Join(folder, "status")), resultOf(t, filepath.Join(folder, "result")))
	}
	if len(f.ran) != 1 || !slices.Equal(f.ran[0], []string{pkg, "/S"}) {
		t.Fatalf("ran %q", f.ran)
	}
	if len(f.started) != 0 || len(f.startedGUI) != 1 || !slices.Equal(f.startedGUI[0], []string{filepath.Join(dir, "neopbx.exe"), "--hidden"}) {
		t.Fatalf("started %q startedGUI %q", f.started, f.startedGUI)
	}

	// Nobody asked for it (#3228): the window comes back without the keyboard
	f = &fakeUpdate{}
	_ = runUpdate(append(helperArgs("exe", dir, pkg, t.TempDir(), false), "--behind"), f)
	if len(f.startedGUI) != 1 || !slices.Equal(f.startedGUI[0], []string{filepath.Join(dir, "neopbx.exe"), "--behind"}) {
		t.Fatalf("startedGUI %q", f.startedGUI)
	}

	// Cancelled while the app runs: nothing installed, the app is not started a second time
	folder = t.TempDir()
	_ = os.WriteFile(filepath.Join(folder, "cancel"), nil, 0o600)
	f = &fakeUpdate{alivePid: func(int) bool { return true }}
	_ = runUpdate(helperArgs("exe", dir, pkg, folder, false), f)
	if len(f.ran) != 0 || len(f.started) != 0 || len(f.startedGUI) != 0 {
		t.Fatalf("after a cancel: ran %q started %q startedGUI %q", f.ran, f.started, f.startedGUI)
	}

	// A fax printer that does not end: nothing installed, the app back
	folder = t.TempDir()
	f = &fakeUpdate{here: map[string]int{"neopbx-fax-printer.exe": 1}}
	_ = runUpdate(helperArgs("exe", dir, pkg, folder, false), f)
	if len(f.ran) != 0 || len(f.started) != 0 || len(f.startedGUI) != 1 || !slices.Equal(f.startedGUI[0], []string{filepath.Join(dir, "neopbx.exe")}) || resultOf(t, filepath.Join(folder, "result")) != "failed fax_printer 1.1.0" {
		t.Fatalf("a fax printer that stays: ran %q started %q startedGUI %q", f.ran, f.started, f.startedGUI)
	}

	// The installer fails: said, the app back
	folder = t.TempDir()
	f = &fakeUpdate{runCode: 2}
	_ = runUpdate(helperArgs("exe", dir, pkg, folder, false), f)
	if len(f.started) != 0 || len(f.startedGUI) != 1 || !slices.Equal(f.startedGUI[0], []string{filepath.Join(dir, "neopbx.exe")}) || resultOf(t, filepath.Join(folder, "result")) != "failed installer 1.1.0" {
		t.Fatalf("a failed installer: started %q startedGUI %q", f.started, f.startedGUI)
	}
}

// P155a (4): for the MSI the helper asks for the system's prompt once and
// says why the raised step did not go ahead; once it did, the rest waits
// from the proven folder.
func TestTheAccountsHelperForTheMSIRaisesTheStepAndSaysWhy(t *testing.T) {
	fastUpdates(t)
	dir, source := t.TempDir(), signedRelease(t, []byte("the msi of 1.1.0"))
	pkg := filepath.Join(source, testMSI)
	for _, c := range []struct {
		code   int
		err    error
		status string
	}{
		{0, errPromptDeclined, "refused cancelled"},
		{raisedCheck, nil, "refused refused"},
		{raisedOthersOpen, nil, "refused others_open"},
		{raisedFolder, nil, "refused failed"},
		{0, errors.New("no shell"), "refused failed"},
	} {
		folder := t.TempDir()
		f := &fakeUpdate{code: c.code, err: c.err}
		_ = runUpdate(helperArgs("msi", dir, pkg, folder, false), f)
		if got := resultOf(t, filepath.Join(folder, "status")); got != c.status || len(f.started) != 0 || len(f.startedGUI) != 0 {
			t.Errorf("%d %v: %q, started %q startedGUI %q", c.code, c.err, got, f.started, f.startedGUI)
		}
	}
	// The raised step went well but the account's waiting step does not start: nothing would start the app
	// again after the install, so the hand-over is cancelled and the raised step's finish stops at it
	stuck := t.TempDir()
	g := &fakeUpdate{startErr: errors.New("no program")}
	_ = runUpdate(helperArgs("msi", dir, pkg, stuck, false), g)
	if resultOf(t, filepath.Join(stuck, "status")) != "refused failed" || !exists(filepath.Join(stuck, "cancel")) {
		t.Fatalf("a waiting step that did not start: %q, cancelled %v", resultOf(t, filepath.Join(stuck, "status")), exists(filepath.Join(stuck, "cancel")))
	}
	folder := t.TempDir()
	f := &fakeUpdate{}
	_ = runUpdate(helperArgs("msi", dir, pkg, folder, true), f)
	if len(f.elevated) != 1 || f.elevated[0][0] != filepath.Join(dir, "neopbx-fax-printer.exe") || f.elevated[0][2] != "raised" ||
		!slices.Contains(f.elevated[0], nonce) || !slices.Contains(f.elevated[0], source) {
		t.Fatalf("elevated %q", f.elevated)
	}
	work := filepath.Join(dir, "updates", nonce)
	if len(f.started) != 1 || len(f.startedGUI) != 0 || f.started[0][0] != filepath.Join(work, "neopbx-update.exe") || f.started[0][2] != "wait" ||
		!slices.Contains(f.started[0], "--hidden") || resultOf(t, filepath.Join(folder, "status")) != "ready" {
		t.Fatalf("started %q startedGUI %q", f.started, f.startedGUI)
	}
}

// P155a (3): the account's waiting step starts the app again once the MSI
// is done, never while the old app still runs, and keeps a failure for the
// app's next start.
func TestTheAccountsWaitStartsTheAppAgainOnlyOnceTheOldOneEnded(t *testing.T) {
	fastUpdates(t)
	dir, folder := t.TempDir(), t.TempDir()
	work := filepath.Join(dir, "updates", nonce)
	_ = os.MkdirAll(work, 0o755)
	args := []string{"wait", "--work", work, "--dir", dir, "--version", "1.1.0", "--app-pid", "77",
		"--result", filepath.Join(folder, "result"), "--cancel", filepath.Join(folder, "cancel"), "--hidden"}

	_ = os.WriteFile(filepath.Join(work, "result"), []byte("failed installer 1.1.0\n"), 0o644)
	f := &fakeUpdate{}
	_ = runUpdate(args, f)
	if len(f.started) != 0 || len(f.startedGUI) != 1 || !slices.Equal(f.startedGUI[0], []string{filepath.Join(dir, "neopbx.exe"), "--hidden"}) || resultOf(t, filepath.Join(folder, "result")) != "failed installer 1.1.0" {
		t.Fatalf("started %q startedGUI %q", f.started, f.startedGUI)
	}

	// Cancelled while the app runs: the app is not started a second time
	_ = os.WriteFile(filepath.Join(folder, "cancel"), nil, 0o600)
	f = &fakeUpdate{alivePid: func(int) bool { return true }}
	_ = runUpdate(args, f)
	if len(f.started) != 0 || len(f.startedGUI) != 0 {
		t.Fatalf("after a cancel: started %q startedGUI %q", f.started, f.startedGUI)
	}
	_ = os.Remove(filepath.Join(folder, "cancel"))

	// The finishing step gone without a result: said, the app back
	_ = os.Remove(filepath.Join(work, "result"))
	_ = os.Remove(filepath.Join(folder, "result"))
	f = &fakeUpdate{}
	_ = runUpdate(args, f)
	if len(f.started) != 0 || len(f.startedGUI) != 1 || !slices.Equal(f.startedGUI[0], []string{filepath.Join(dir, "neopbx.exe"), "--hidden"}) || resultOf(t, filepath.Join(folder, "result")) != "failed no_result 1.1.0" {
		t.Fatalf("no result: started %q startedGUI %q, %q", f.started, f.startedGUI, resultOf(t, filepath.Join(folder, "result")))
	}
}

// A build without the CI's test key checks updates against the release key
// alone; a test key that is not one adds nothing.
func TestOnlyTheReleaseKeyChecksUpdatesInABuildWithoutTheTestKey(t *testing.T) {
	old := testReleaseKey
	t.Cleanup(func() { testReleaseKey = old })
	for _, key := range []string{"", "abcd", strings.Repeat("zz", 32)} {
		testReleaseKey = key
		if got, want := len(updateKeys()), len(releaseKeys(releaseKeyPEM)); got != want {
			t.Errorf("test key %q: %d keys, want %d", key, got, want)
		}
	}
}

// At uninstall the raised steps' folders go with the install folder; a link
// where the folder should be goes as a link, and what it points to stays.
func TestTheUninstallTakesTheUpdateFoldersAndNothingThroughALink(t *testing.T) {
	dir := t.TempDir()
	work := filepath.Join(dir, "updates", "0123456789abcdef0123456789abcdef")
	if err := os.MkdirAll(work, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "result"), []byte("ok 1.1.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := updateClean([]string{"--dir", dir}); code != 0 || exists(filepath.Join(dir, "updates")) {
		t.Fatalf("code %d, the folder is still there: %v", code, exists(filepath.Join(dir, "updates")))
	}
	if code := updateClean([]string{"--dir", dir}); code != 0 {
		t.Fatalf("nothing to remove: code %d", code)
	}
	elsewhere := t.TempDir()
	kept := filepath.Join(elsewhere, "kept")
	if err := os.WriteFile(kept, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, filepath.Join(dir, "updates")); err != nil {
		t.Skip("no links here:", err)
	}
	if code := updateClean([]string{"--dir", dir + string(filepath.Separator) + "."}); code != 0 {
		t.Fatalf("a link: code %d", code)
	}
	if _, err := os.Lstat(filepath.Join(dir, "updates")); err == nil {
		t.Error("the link is still there")
	}
	if !exists(kept) {
		t.Error("a file was removed through the link")
	}
}

// What the account's helper is handed is checked by the helper itself, before it says ready and again before it
// installs: another file than the signed list names, a list of another key and an older version are refused.
func TestTheAccountsHelperRefusesAnotherPackageAndAnOlderVersion(t *testing.T) {
	fastUpdates(t)
	for _, kind := range []string{"exe", "msi"} {
		name := "neopbx-desktop-1.1.0-windows-x64." + kind
		try := func(why, running, status, result string, prepare func(pkg string, f *fakeUpdate)) {
			t.Helper()
			source, folder := t.TempDir(), t.TempDir()
			pkg := filepath.Join(source, name)
			signedList(t, source, name, "1.1.0", []byte("the package"), asItIs)
			f := &fakeUpdate{}
			prepare(pkg, f)
			args := helperArgs(kind, t.TempDir(), pkg, folder, false)
			args[slices.Index(args, "--running")+1] = running
			_ = runUpdate(args, f)
			if got := resultOf(t, filepath.Join(folder, "status")); got != status {
				t.Errorf("%s, %s: status %q, want %q", kind, why, got, status)
			}
			if got := resultOf(t, filepath.Join(folder, "result")); got != result {
				t.Errorf("%s, %s: result %q, want %q", kind, why, got, result)
			}
			if len(f.ran) != 0 || len(f.elevated) != 0 {
				t.Errorf("%s, %s: ran %q, raised %q", kind, why, f.ran, f.elevated)
			}
		}
		swap := func(pkg string) { _ = os.WriteFile(pkg, []byte("not the package"), 0o600) }
		try("another file", "1.0.0", "refused refused", "", func(pkg string, _ *fakeUpdate) { swap(pkg) })
		try("no list", "1.0.0", "refused refused", "", func(pkg string, _ *fakeUpdate) {
			_ = os.Remove(filepath.Join(filepath.Dir(pkg), "manifest.json"))
		})
		try("a list of another key", "1.0.0", "refused refused", "", func(string, *fakeUpdate) { testReleaseKey = strings.Repeat("ab", 32) })
		for _, running := range []string{"1.1.0", "1.2.0", "2.0.0-rc.1", ""} {
			try("running "+running, running, "refused refused", "", func(string, *fakeUpdate) {})
		}
		if kind == "exe" {
			try("another file while it waits", "1.0.0", "ready", "failed refused 1.1.0", func(pkg string, f *fakeUpdate) {
				f.alivePid = func(int) bool { swap(pkg); return false }
			})
		}
	}
}

// A build between releases counts as the app counts it (AppVersion).
func TestTheRunningVersionComparesAsInTheApp(t *testing.T) {
	for _, c := range []struct {
		version, running string
		newer            bool
	}{
		{"1.5.0", "1.4.9", true}, {"1.5.0", "1.5.0-rc.2", true}, {"1.5.0", "1.5.0-dev.4", true}, {"1.5.0-rc.1", "1.5.0-dev.4", true},
		{"1.5.0-rc.2", "1.5.0-rc.1.dev.3", true}, {"1.5.1", "1.5.0+7", true},
		{"1.5.0", "1.5.0", false}, {"1.5.0-rc.1", "1.5.0-rc.1.dev.3", false}, {"1.5.0-rc.1", "1.5.0", false}, {"1.4.9", "1.5.0-dev.4", false},
		{"1.5.0", "", false}, {"1.5.0", "newest", false}, {"1.5.0-dev.4", "1.4.0", false},
	} {
		if got := newerVersion(c.version, runningVersion(c.running)); got != c.newer {
			t.Errorf("%s over %s: %v", c.version, c.running, got)
		}
	}
}
