//go:build linux

package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// updateLab is a computer with NeoPBX 1.3.0 from a deb and a signed 1.3.1.
type updateLab struct {
	*linuxUpdate
	t         *testing.T
	key       ed25519.PrivateKey
	pkg       []byte
	list      map[string]any
	installed string
	dpkg      string     // its state in dpkg
	calls     string     // what the package calls itself
	mu        sync.Mutex // around called, which a timer reads too
	called    [][]string
	fail      error // what the package manager ends with
	detached  [][]string
	finish    bool   // finish-update runs when it is started
	before    func() // right before finish-update
	unit      bool   // systemd runs
	stop      bool   // finish-update was told to end
	system    string // what systemd says of the computer
	cutOff    bool   // dpkg is killed while it sets the package up
}

// ended is a program that ended with it.
type ended int

func (e ended) Error() string { return "exit status " + strconv.Itoa(int(e)) }
func (e ended) ExitCode() int { return int(e) }

func newUpdateLab(t *testing.T) *updateLab {
	t.Helper()
	pub, key, _ := ed25519.GenerateKey(nil)
	mask := syscall.Umask(0o022)
	t.Cleanup(func() { syscall.Umask(mask) })
	root := t.TempDir()
	if err := os.Chmod(root, 0o755); err != nil {
		t.Fatal(err)
	}
	l := &updateLab{t: t, key: key, pkg: bytes.Repeat([]byte("package "), 40_000), installed: "1.3.0", dpkg: "installed", calls: "neopbx-desktop 1.3.1", finish: true, unit: true}
	l.linuxUpdate = &linuxUpdate{app: root + "/opt/neopbx", state: root + "/var/neopbx-desktop", policy: root + "/etc/neopbx/policy.json",
		proc: root + "/proc", root: root, owner: os.Getuid(), keys: []ed25519.PublicKey{pub},
		command: l.run, readlink: os.Readlink, locked: func(string) bool { return false }, detach: l.start,
		exists: func(string) bool { return false }, journal: root + "/updates", systemd: func() bool { return l.unit }, log: io.Discard, stopped: func() bool { return l.stop },
		receive: 5 * time.Second, goWait: 5 * time.Second, lockWait: 50 * time.Millisecond, appWait: 50 * time.Millisecond, poll: 5 * time.Millisecond}
	for _, dir := range []string{l.app, root + "/var", l.proc, l.journal, root + "/etc/neopbx"} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	l.write(l.app+"/package-kind", "deb\n")
	sum := sha256.Sum256(l.pkg)
	l.list = map[string]any{"schema_version": 1, "product": "neopbx-desktop", "version": "1.3.1", "prerelease": false,
		"files": []map[string]any{{"name": "neopbx-desktop-1.3.1-linux-" + runtime.GOARCH + ".deb", "os": "linux", "arch": runtime.GOARCH,
			"size_bytes": len(l.pkg), "sha256": hex.EncodeToString(sum[:])}}}
	return l
}

func (l *updateLab) write(path, text string) {
	l.t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		l.t.Fatal(err)
	}
}

func (l *updateLab) run(_ context.Context, name string, args ...string) (out, errs []byte, err error) {
	l.mu.Lock()
	l.called = append(l.called, append([]string{name}, args...))
	l.mu.Unlock()
	switch filepath.Base(name) {
	case "systemctl":
		if l.system != "" {
			return []byte(l.system + "\n"), nil, ended(1)
		}
		return []byte("running\n"), nil, nil
	case "dpkg-query":
		return []byte(l.dpkg + " " + l.installed), []byte("a warning"), nil
	case "dpkg-deb":
		return []byte(l.calls), nil, nil
	case "rpm":
		if args[0] == "-qp" {
			return []byte(l.calls), []byte("warning: header"), nil
		}
		return []byte("installed " + l.installed), nil, nil
	case "apt-get", "dnf", "zypper":
		if l.fail != nil {
			return nil, []byte("E: unmet dependencies"), l.fail
		}
		if filepath.Base(name) == "apt-get" && l.interrupted("deb") {
			return nil, []byte("E: dpkg was interrupted, you must manually run 'dpkg --configure -a' to correct the problem."), ended(100)
		}
		if l.cutOff {
			l.installed, l.dpkg = "1.3.1", "half-configured"
			l.write(l.journal+"/0003", "")
			return nil, []byte("E: Sub-process /usr/bin/dpkg received signal 9."), ended(100)
		}
		l.installed, l.dpkg = "1.3.1", "installed"
	}
	return nil, nil, nil
}

func (l *updateLab) start(args []string) error {
	l.detached = append(l.detached, args)
	if l.finish {
		if l.before != nil {
			l.before()
		}
		uid, _ := strconv.Atoi(args[6])
		app, _ := strconv.Atoi(args[8])
		l.linuxUpdate.finish(args[2], args[4], uid, app)
	}
	return nil
}

// appPid is the app that asks.
const appPid = 40

// stdin is what the app sends up to its "go".
func (l *updateLab) stdin() []byte {
	list, err := json.Marshal(l.list)
	if err != nil {
		l.t.Fatal(err)
	}
	var b bytes.Buffer
	for _, part := range [][]byte{list, ed25519.Sign(l.key, list)} {
		_ = binary.Write(&b, binary.BigEndian, uint32(len(part)))
		b.Write(part)
	}
	b.Write(l.pkg)
	return b.Bytes()
}

// send runs the step with data on stdin, held open when hold.
func (l *updateLab) send(data []byte, hold bool) (said []string) {
	l.t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		l.t.Fatal(err)
	}
	defer r.Close()
	go func() {
		_, _ = w.Write(data)
		if !hold {
			_ = w.Close()
		}
	}()
	if hold {
		defer w.Close()
	}
	var out bytes.Buffer
	l.install(r, &out, 1000, appPid)
	return strings.Split(strings.TrimSpace(out.String()), "\n")
}

func (l *updateLab) result() string {
	text, _ := os.ReadFile(l.state + "/result")
	_, rest, _ := strings.Cut(strings.TrimSpace(string(text)), " ")
	return rest
}

// installs reports whether the package manager was asked to change something.
func (l *updateLab) installs() (cmds [][]string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, c := range l.called {
		if slices.Contains([]string{"apt-get", "dnf", "zypper"}, filepath.Base(c[0])) {
			cmds = append(cmds, c)
		}
	}
	return cmds
}

func (l *updateLab) nothingLeft() {
	l.t.Helper()
	if left, _ := filepath.Glob(l.state + "/update-*"); len(left) != 0 {
		l.t.Errorf("left behind: %v", left)
	}
}

func TestInstallUpdateInstallsTheSignedPackage(t *testing.T) {
	l := newUpdateLab(t)
	// This step itself runs from the install folder as root
	l.process("50", "neopbx-fax-printer", 0)
	said := l.send(append(l.stdin(), "go\n"...), false)
	if len(said) != 2 || said[0] != "ready" || !strings.HasPrefix(said[1], "going ") {
		t.Fatalf("said %q", said)
	}
	if got := l.result(); got != "1.3.1 installed" {
		t.Errorf("the result is %q", got)
	}
	token := strings.TrimPrefix(said[1], "going ")
	cmds := l.installs()
	if len(cmds) != 1 {
		t.Fatalf("ran %v", cmds)
	}
	line := strings.Join(cmds[0], " ")
	if !strings.HasPrefix(line, "/usr/bin/apt-get ") || !strings.Contains(line, "--no-remove") ||
		!strings.HasSuffix(line, " install "+l.state+"/update-"+token+"/neopbx-desktop-1.3.1-linux-"+runtime.GOARCH+".deb") {
		t.Errorf("ran %s", line)
	}
	if st, err := os.Stat(l.state + "/result"); err != nil || st.Mode().Perm() != 0o644 {
		t.Errorf("the account cannot read the result: %v %v", st, err)
	}
	l.nothingLeft()
}

func TestInstallUpdateRepairsAnInstallThatBrokeOff(t *testing.T) {
	l := newUpdateLab(t)
	l.dpkg = "half-installed"
	l.send(append(l.stdin(), "go\n"...), false)
	if got := l.result(); got != "1.3.1 installed" {
		t.Errorf("the result is %q", got)
	}
	// The new version is there but was never set up: apt-get goes on with it, not with --reinstall
	for _, state := range []string{"unpacked", "half-configured"} {
		l = newUpdateLab(t)
		l.installed, l.dpkg = "1.3.1", state
		l.send(append(l.stdin(), "go\n"...), false)
		if got := l.result(); got != "1.3.1 installed" || slices.Contains(l.installs()[0], "--reinstall") {
			t.Errorf("%s: the result is %q, ran %v", state, got, l.installs())
		}
	}
}

// After a dpkg that was cut off apt-get installs nothing before
// "dpkg --configure -a", which finishes other people's packages too: this
// step says so and does not run it.
func TestInstallUpdateLeavesACutOffDpkgToTheAdministrator(t *testing.T) {
	cut := func(l *updateLab) { l.write(l.journal+"/0001", "Package: something-else") }
	l := newUpdateLab(t)
	cut(l)
	if said := l.send(append(l.stdin(), "go\n"...), false); len(said) != 1 || said[0] != string(refusedRepair) {
		t.Errorf("said %q", said)
	}
	l = newUpdateLab(t)
	l.before = func() { cut(l) }
	l.send(append(l.stdin(), "go\n"...), false)
	if got := l.result(); got != "1.3.1 interrupted" || len(l.installs()) != 0 {
		t.Errorf("the result is %q, ran %v", got, l.installs())
	}
	for _, c := range append(l.called, l.installs()...) {
		if filepath.Base(c[0]) == "dpkg" {
			t.Errorf("ran %v", c)
		}
	}
	// Cut off while it set up the new version, which the app comes back as
	l = newUpdateLab(t)
	l.cutOff = true
	l.send(append(l.stdin(), "go\n"...), false)
	if got := l.result(); got != "1.3.1 interrupted" {
		t.Errorf("the result is %q", got)
	}
	// What dpkg leaves there when it ended well is no such sign
	l = newUpdateLab(t)
	l.write(l.journal+"/tmp.i", "")
	if l.interrupted("deb") {
		t.Error("tmp.i counts as cut off")
	}
}

// Every refusal comes before "ready", and nothing is installed or left.
func TestInstallUpdateRefuses(t *testing.T) {
	entry := func(l *updateLab) map[string]any { return l.list["files"].([]map[string]any)[0] }
	for name, c := range map[string]struct {
		change func(l *updateLab)
		data   func(l *updateLab, data []byte) []byte
		want   updateRefused
	}{
		"a changed package":                    {data: func(_ *updateLab, d []byte) []byte { d[len(d)-1] ^= 1; return d }, want: refusedCheck},
		"a changed list":                       {data: func(_ *updateLab, d []byte) []byte { return bytes.Replace(d, []byte("1.3.1"), []byte("1.3.2"), 1) }, want: refusedCheck},
		"another key":                          {change: func(l *updateLab) { _, l.key, _ = ed25519.GenerateKey(nil) }, want: refusedCheck},
		"no key built in":                      {change: func(l *updateLab) { l.keys = nil }, want: refusedCheck},
		"another product":                      {change: func(l *updateLab) { l.list["product"] = "neopbx-server" }, want: refusedCheck},
		"another system":                       {change: func(l *updateLab) { entry(l)["os"] = "windows" }, want: refusedCheck},
		"another processor":                    {change: func(l *updateLab) { entry(l)["arch"] = "riscv64" }, want: refusedCheck},
		"the rpm for a deb":                    {change: func(l *updateLab) { entry(l)["name"] = "neopbx-desktop-1.3.1-linux-x86_64.rpm" }, want: refusedCheck},
		"a path as the name":                   {change: func(l *updateLab) { entry(l)["name"] = "../../etc/cron.d/neopbx-desktop-1.3.1-linux-amd64.deb" }, want: refusedCheck},
		"a huge size":                          {change: func(l *updateLab) { entry(l)["size_bytes"] = int64(1) << 50 }, want: refusedCheck},
		"no size":                              {change: func(l *updateLab) { entry(l)["size_bytes"] = -1 }, want: refusedCheck},
		"a huge list":                          {data: func(_ *updateLab, d []byte) []byte { return append([]byte{0xff, 0xff, 0xff, 0xff}, d[4:]...) }, want: refusedCheck},
		"a package that was removed":           {change: func(l *updateLab) { l.dpkg = "config-files" }, want: refusedFailed},
		"the installed version":                {change: func(l *updateLab) { l.installed = "1.3.1" }, want: refusedVersion},
		"an older version":                     {change: func(l *updateLab) { l.installed = "1.10.0" }, want: refusedVersion},
		"a candidate of the installed version": {change: func(l *updateLab) { l.installed = "1.3.1"; l.list["version"] = "1.3.1-rc.2" }, want: refusedVersion},
		"a pre-release on the stable channel":  {change: func(l *updateLab) { l.list["prerelease"] = true }, want: refusedPolicy},
		"a list that does not say":             {change: func(l *updateLab) { delete(l.list, "prerelease") }, want: refusedPolicy},
		"updates switched off":                 {change: func(l *updateLab) { l.write(l.policy, `{"updates": false}`) }, want: refusedPolicy},
		"a policy that does not read":          {change: func(l *updateLab) { l.write(l.policy, `{"updates": fal`) }, want: refusedPolicy},
		"a policy folder others can write":     {change: func(l *updateLab) { _ = os.Chmod(filepath.Dir(l.policy), 0o777) }, want: refusedPolicy},
		"no policy folder yet, and others can make it": {change: func(l *updateLab) {
			_ = os.Remove(filepath.Dir(l.policy))
			_ = os.Chmod(l.root+"/etc", 0o777)
		}, want: refusedPolicy},
		"a policy folder that is a link": {change: func(l *updateLab) {
			_ = os.Remove(filepath.Dir(l.policy))
			_ = os.Symlink(l.app, filepath.Dir(l.policy))
		}, want: refusedPolicy},
		"no systemd": {change: func(l *updateLab) { l.unit = false }, want: refusedImpossible},
		"a package that calls itself something else": {change: func(l *updateLab) { l.calls = "openssh-server 1.3.1" }, want: refusedCheck},
		"a package of another version":               {change: func(l *updateLab) { l.calls = "neopbx-desktop 1.2.0" }, want: refusedCheck},
		"an earlier install still going on": {change: func(l *updateLab) {
			_ = os.Mkdir(l.state, 0o755)
			f, err := os.Create(l.state + "/finish.lock")
			if err != nil || syscall.Flock(int(f.Fd()), syscall.LOCK_EX) != nil {
				l.t.Fatal(err)
			}
			l.t.Cleanup(func() { _ = f.Close() })
		}, want: refusedWaiting},
		"a policy others can write": {change: func(l *updateLab) {
			l.write(l.policy, `{"update_channel": "prerelease"}`)
			_ = os.Chmod(l.policy, 0o666)
		}, want: refusedPolicy},
		"software being installed": {change: func(l *updateLab) { l.locked = func(string) bool { return true } }, want: refusedLocked},
		"an AppImage":              {change: func(l *updateLab) { l.write(l.app+"/package-kind", "appimage") }, want: refusedImpossible},
		"another person's app":     {change: func(l *updateLab) { l.process("4711", "neopbx", 1002) }, want: refusedOthers},
		"another person's app, its program not to be read": {change: func(l *updateLab) {
			l.process("4712", "neopbx", 1002)
			l.readlink = func(string) (string, error) { return "", os.ErrPermission }
		}, want: refusedOthers},
		"stdin cut off": {data: func(_ *updateLab, d []byte) []byte { return d[:len(d)/2] }, want: refusedCancelled},
		"the state is a link": {change: func(l *updateLab) {
			_ = os.Mkdir(l.root+"/mine", 0o755)
			_ = os.Symlink(l.root+"/mine", l.state)
		}, want: refusedFailed},
		"the state made first, for all to write": {change: func(l *updateLab) {
			_ = os.Mkdir(l.state, 0o777)
			_ = os.Chmod(l.state, 0o777)
		}, want: refusedFailed},
		"a folder on the way for all to write": {change: func(l *updateLab) { _ = os.Chmod(l.root+"/var", 0o777) }, want: refusedFailed},
		"an install folder for all to write":   {change: func(l *updateLab) { _ = os.Chmod(l.app, 0o777) }, want: refusedFailed},
	} {
		t.Run(name, func(t *testing.T) {
			l := newUpdateLab(t)
			if c.change != nil {
				c.change(l)
			}
			data := append(l.stdin(), "go\n"...)
			if c.data != nil {
				data = c.data(l, l.stdin())
			}
			if said := l.send(data, false); len(said) != 1 || said[0] != string(c.want) {
				t.Errorf("said %q, not %q", said, c.want)
			}
			if len(l.detached) != 0 || len(l.installs()) != 0 {
				t.Errorf("went on: %v %v", l.detached, l.installs())
			}
			l.nothingLeft()
		})
	}
}

// process is a program of the install folder, started by account.
func (l *updateLab) process(pid, name string, account int) {
	_ = os.MkdirAll(l.proc+"/"+pid, 0o755)
	_ = os.Symlink(l.app+"/"+name, l.proc+"/"+pid+"/exe")
	l.write(l.proc+"/"+pid+"/cmdline", l.app+"/"+name+"\x00--hidden\x00")
	l.write(l.proc+"/"+pid+"/status", "Name:\t"+name+"\nUid:\t"+strconv.Itoa(account)+"\t0\t0\t0\n")
}

func TestInstallUpdateWaitsForTheGo(t *testing.T) {
	for name, c := range map[string]struct {
		more string
		hold bool
	}{"stdin closed": {}, "another word": {more: "no\n"}, "more than the signed size": {more: "xxxx" + "go\n"}, "silence": {hold: true}} {
		t.Run(name, func(t *testing.T) {
			l := newUpdateLab(t)
			l.goWait = 100 * time.Millisecond
			said := l.send(append(l.stdin(), c.more...), c.hold)
			if len(said) != 2 || said[0] != "ready" || said[1] != string(refusedCancelled) || len(l.detached) != 0 {
				t.Errorf("said %q, went on %v", said, l.detached)
			}
			l.nothingLeft()
		})
	}
}

func TestInstallUpdateEndsAStdinThatStandsStill(t *testing.T) {
	l := newUpdateLab(t)
	l.receive = 100 * time.Millisecond
	data := l.stdin()
	if said := l.send(data[:len(data)-1], true); len(said) != 1 || said[0] != string(refusedCancelled) {
		t.Errorf("said %q", said)
	}
	l.nothingLeft()
}

func TestInstallUpdateOnlyOneAtATime(t *testing.T) {
	l := newUpdateLab(t)
	r, w, _ := os.Pipe()
	defer r.Close()
	out, say, _ := os.Pipe()
	done := make(chan int)
	go func() { done <- l.install(r, say, 1000, appPid) }()
	data := l.stdin()
	go func() { _, _ = w.Write(data) }()
	ready := make([]byte, 6)
	if _, err := io.ReadFull(out, ready); err != nil || string(ready) != "ready\n" {
		t.Fatal(string(ready), err)
	}
	if said := l.send(append(l.stdin(), "go\n"...), false); len(said) != 1 || said[0] != string(refusedWaiting) {
		t.Errorf("the second one said %q", said)
	}
	_, _ = w.Write([]byte("go\n"))
	if code := <-done; code != 0 || l.result() != "1.3.1 installed" {
		t.Errorf("the first one ended with %d, %q", code, l.result())
	}
}

func TestFinishUpdateSaysWhyNothingWasInstalled(t *testing.T) {
	for name, c := range map[string]struct {
		change func(l *updateLab, dir string)
		want   string
		runs   int
	}{
		"the package manager fails":                  {func(l *updateLab, _ string) { l.fail = errors.New("exit status 100") }, "failed", 1},
		"the lock is taken again":                    {func(l *updateLab, _ string) { l.locked = func(string) bool { return true } }, "locked", 0},
		"another person opened NeoPBX":               {func(l *updateLab, _ string) { l.process("4711", "neopbx", 1002) }, "others_open", 0},
		"a newer one was installed meanwhile":        {func(l *updateLab, _ string) { l.installed = "1.4.0" }, "not_newer", 0},
		"updates were switched off meanwhile":        {func(l *updateLab, _ string) { l.write(l.policy, `{"updates": false}`) }, "policy", 0},
		"the step's folder can be written by others": {func(_ *updateLab, dir string) { _ = os.Chmod(dir, 0o777) }, "failed", 0},
		"the package changed":                        {func(l *updateLab, dir string) { l.write(dir+"/neopbx-desktop-1.3.1-linux-"+runtime.GOARCH+".deb", "x") }, "refused", 0},
	} {
		t.Run(name, func(t *testing.T) {
			l := newUpdateLab(t)
			detach := l.detach
			l.detach = func(args []string) error {
				c.change(l, l.state+"/update-"+args[2])
				return detach(args)
			}
			l.send(append(l.stdin(), "go\n"...), false)
			if got := l.result(); got != "1.3.1 "+c.want || len(l.installs()) != c.runs || l.installed == "1.3.1" {
				t.Errorf("the result is %q, ran %v, installed %s", got, l.installs(), l.installed)
			}
			l.nothingLeft()
		})
	}
	t.Run("a program of the app's does not end", func(t *testing.T) {
		l := newUpdateLab(t)
		l.before = func() { l.process("99", "neopbx-fax-printer", 1000) }
		l.send(append(l.stdin(), "go\n"...), false)
		if got := l.result(); got != "1.3.1 app_running" || len(l.installs()) != 0 {
			t.Errorf("the result is %q, ran %v", got, l.installs())
		}
	})
}

// A call that began after the app's "go" goes on: the install waits for that
// app as long as it runs, and not only appWait.
func TestFinishUpdateWaitsForTheAppsOwnEnd(t *testing.T) {
	l := newUpdateLab(t)
	var early atomic.Bool
	l.before = func() {
		l.process(strconv.Itoa(appPid), "neopbx", 1000)
		time.AfterFunc(6*l.appWait, func() {
			early.Store(len(l.installs()) != 0)
			_ = os.RemoveAll(l.proc + "/" + strconv.Itoa(appPid))
		})
	}
	l.send(append(l.stdin(), "go\n"...), false)
	if got := l.result(); got != "1.3.1 installed" || early.Load() {
		t.Errorf("the result is %q, installed while the app ran: %v", got, early.Load())
	}
}

// A shutdown while it waits for the app ends it, and nothing of it stays.
func TestFinishUpdateEndsAtAShutdownAndClearsUp(t *testing.T) {
	for _, waits := range []bool{true, false} {
		l := newUpdateLab(t)
		l.before = func() {
			if waits {
				l.process(strconv.Itoa(appPid), "neopbx", 1000)
			}
			l.stop = true
		}
		l.send(append(l.stdin(), "go\n"...), false)
		if got := l.result(); got != "1.3.1 cancelled" || len(l.installs()) != 0 {
			t.Errorf("waits: %v, the result is %q, ran %v", waits, got, l.installs())
		}
		l.nothingLeft()
	}
}

// A shutdown ends the person's session, and with it the app, before systemd
// tells finish-update to end. A computer with a failed unit still updates.
func TestFinishUpdateAsksWhetherTheComputerShutsDown(t *testing.T) {
	for system, want := range map[string]string{"stopping": "cancelled", "degraded": "installed"} {
		l := newUpdateLab(t)
		l.system = system
		l.send(append(l.stdin(), "go\n"...), false)
		if got := l.result(); got != "1.3.1 "+want || (len(l.installs()) != 0) != (want == "installed") {
			t.Errorf("%s: the result is %q, ran %v", system, got, l.installs())
		}
		l.nothingLeft()
	}
}

func TestInstallUpdateOfAnRpm(t *testing.T) {
	arch := map[string]string{"amd64": "x86_64", "arm64": "aarch64"}[runtime.GOARCH]
	for _, zypper := range []bool{false, true} {
		l := newUpdateLab(t)
		l.write(l.app+"/package-kind", "rpm\n")
		entry := l.list["files"].([]map[string]any)[0]
		entry["name"], entry["arch"] = "neopbx-desktop-1.3.1-linux-"+arch+".rpm", arch
		l.exists = func(name string) bool { return zypper && name == "/usr/bin/zypper" }
		// dpkg's journal says nothing about an rpm
		l.write(l.journal+"/0001", "")
		said := l.send(append(l.stdin(), "go\n"...), false)
		if len(l.installs()) != 1 {
			t.Fatalf("said %q, ran %v", said, l.installs())
		}
		cmd := l.installs()[0]
		want := []string{"/usr/bin/dnf", "-y", "--setopt=exit_on_lock=True", "--disablerepo=*", "install"}
		if zypper {
			want = []string{"/usr/bin/zypper", "--non-interactive", "--no-refresh", "install", "--allow-unsigned-rpm"}
		}
		if !slices.Equal(cmd[:len(cmd)-1], want) || !strings.HasSuffix(cmd[len(cmd)-1], "/neopbx-desktop-1.3.1-linux-"+arch+".rpm") {
			t.Errorf("ran %v", cmd)
		}
	}
}

// Another package manager at work is waited for, and only so long.
func TestInstallPackageWaitsForALockOnlySoLong(t *testing.T) {
	for kind, code := range map[string]ended{"dnf": 200, "zypper": 7} {
		l := newUpdateLab(t)
		l.exists = func(name string) bool { return kind == "zypper" && strings.HasSuffix(name, kind) }
		l.fail = code
		if err := l.installPackage("rpm", "/x.rpm"); !errors.Is(err, refusedLocked) || len(l.installs()) < 2 {
			t.Errorf("%s: %v after %d tries", kind, err, len(l.installs()))
		}
		// Anything else is a failure at once
		l.called, l.fail = nil, ended(1)
		if err := l.installPackage("rpm", "/x.rpm"); err == nil || errors.Is(err, refusedLocked) || len(l.installs()) != len(l.managers("rpm", "")) {
			t.Errorf("%s: %v after %d tries", kind, err, len(l.installs()))
		}
	}
}

func TestProveRefuses(t *testing.T) {
	l := newUpdateLab(t)
	dir := l.root + "/var"
	if err := l.prove(dir); err != nil {
		t.Fatal(err)
	}
	l.owner++
	if err := l.prove(dir); err == nil && os.Getuid() != 0 {
		t.Error("a folder of another account passes")
	}
	l.owner--
	for _, path := range []string{"var", dir + "/../var", dir + "/none"} {
		if l.prove(path) == nil {
			t.Errorf("%s passes", path)
		}
	}
	// user::rwx, user:1002:rwx, group::r-x, mask::rwx, other::r-x: the mode alone shows it as the group's right
	acl := []byte{2, 0, 0, 0}
	for _, e := range [][3]uint32{{1, 7, ^uint32(0)}, {2, 7, 1002}, {4, 5, ^uint32(0)}, {16, 5, ^uint32(0)}, {32, 5, ^uint32(0)}} {
		acl = binary.LittleEndian.AppendUint16(acl, uint16(e[0]))
		acl = binary.LittleEndian.AppendUint16(acl, uint16(e[1]))
		acl = binary.LittleEndian.AppendUint32(acl, e[2])
	}
	if err := syscall.Setxattr(dir, "system.posix_acl_access", acl, 0); err != nil {
		t.Skip("no access lists here:", err)
	}
	if err := l.prove(dir); err == nil {
		t.Error("a folder with an access list passes")
	}
}

func TestMayInstall(t *testing.T) {
	const exe = "/opt/neopbx/neopbx-fax-printer"
	if uid, refusal := mayInstall(nil, "1000", 0, exe, "/opt/neopbx"); uid != 1000 || refusal != "" {
		t.Errorf("the app's way in: %d %q", uid, refusal)
	}
	for name, c := range map[string]struct {
		args []string
		uid  string
		euid int
		exe  string
		say  string
	}{
		"an argument":         {[]string{"--version=9"}, "1000", 0, exe, "arguments"},
		"not through pkexec":  {nil, "", 0, exe, "pkexec"},
		"not a number":        {nil, "clara", 0, exe, "pkexec"},
		"not root":            {nil, "1000", 1000, exe, "pkexec"},
		"asked by root":       {nil, "0", 0, exe, "as root"},
		"a copy of its own":   {nil, "1000", 0, "/home/clara/neopbx-fax-printer", "installed one"},
		"a folder below that": {nil, "1000", 0, "/opt/neopbx/x/neopbx-fax-printer", "installed one"},
	} {
		if uid, refusal := mayInstall(c.args, c.uid, c.euid, c.exe, "/opt/neopbx"); uid != 0 || !strings.Contains(refusal, c.say) {
			t.Errorf("%s: %d %q", name, uid, refusal)
		}
	}
}

// Through pkexec the program does its two admin steps and nothing else of
// all it can do.
func TestOnlyTheAdminStepsRunThroughPkexec(t *testing.T) {
	source, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	_, body, _ := strings.Cut(string(source), "switch os.Args[1] {")
	body, _, _ = strings.Cut(body, "\n}\n")
	var allowed []string
	count := 0
	for _, line := range strings.Split(body, "\n") {
		if names, ok := strings.CutPrefix(strings.TrimSpace(line), "case "); ok {
			for _, name := range strings.Split(strings.TrimSuffix(names, ":"), ", ") {
				count++
				if name = strings.Trim(name, `"`); runsThroughPkexec(name) {
					allowed = append(allowed, name)
				}
			}
		}
	}
	slices.Sort(allowed)
	if count < 20 || !slices.Equal(allowed, []string{"cups-setup", "install-update"}) {
		t.Errorf("of %d commands these run: %v", count, allowed)
	}
}

// What the caller set for its own processes does not reach the root step.
func TestTheRootStepKeepsNothingOfTheCallers(t *testing.T) {
	if os.Getenv("NEOPBX_TEST_INHERITED") == "1" {
		closeInherited()
		if err := setLimits(map[int]unix.Rlimit{unix.RLIMIT_FSIZE: rootLimits[unix.RLIMIT_FSIZE]}); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(t.TempDir()+"/big", make([]byte, 1<<20), 0o600); err != nil {
			t.Error(err)
		}
		if _, err := unix.FcntlInt(9, unix.F_GETFD, 0); err == nil {
			t.Error("descriptor 9 is still open")
		}
		return
	}
	cmd := exec.Command("/bin/sh", "-c", `ulimit -S -f 100; exec 9</etc/passwd; exec "$0" -test.run '^TestTheRootStepKeepsNothingOfTheCallers$'`, os.Args[0])
	cmd.Env = append(os.Environ(), "NEOPBX_TEST_INHERITED=1", "GOCOVERDIR="+t.TempDir())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}

// An app that does not read what the step says must not keep it for ever.
func TestTimedWriterGivesUpOnAReaderThatStandsStill(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	out := timedWriter{w, 50 * time.Millisecond}
	if _, err := out.Write([]byte("ready\n")); err != nil {
		t.Fatal(err)
	}
	if _, err := out.Write(make([]byte, 1<<20)); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("gave %v", err)
	}
}

func TestNewerVersion(t *testing.T) {
	order := []string{"1.2.9", "1.3.0-rc.1", "1.3.0-rc.10", "1.3.0", "1.3.1-rc.1", "1.10.0", "27.1.0"}
	for i, a := range order {
		for j, b := range order {
			if got := newerVersion(a, b); got != (i > j) {
				t.Errorf("newerVersion(%s, %s) = %v", a, b, got)
			}
		}
	}
	if newerVersion("2.0.0", "unknown") || newerVersion("latest", "1.0.0") {
		t.Error("a version that does not read counts as newer")
	}
}

// The repositories' signature checks stay on, and nothing asks or removes.
func TestManagersKeepTheRepositoriesChecks(t *testing.T) {
	l := newUpdateLab(t)
	for _, kind := range []string{"deb", "rpm", "zypper"} {
		l.exists = func(name string) bool { return strings.HasSuffix(name, kind) }
		for _, cmd := range l.managers(strings.Replace(kind, "zypper", "rpm", 1), "/x") {
			line := strings.Join(cmd, " ")
			for _, never := range []string{"no-gpg-check", "nogpgcheck", "allow-unauthenticated", "allow-downgrades", "allow-remove", "allowerasing", "force-yes"} {
				if strings.Contains(line, never) {
					t.Errorf("%s has %s", line, never)
				}
			}
		}
	}
}

// The packages' polkit action: this one command, a password each time, and
// only at the computer itself; its question in every language of the app.
func TestPolkitActionStaysNarrow(t *testing.T) {
	text, err := os.ReadFile("../../../apps/mobile/linux/org.neopbx.app.policy")
	if err != nil {
		t.Fatal(err)
	}
	var p struct {
		Actions []struct {
			ID       string `xml:"id,attr"`
			Messages []struct {
				Lang string `xml:"lang,attr"`
			} `xml:"message"`
			Any      string `xml:"defaults>allow_any"`
			Inactive string `xml:"defaults>allow_inactive"`
			Active   string `xml:"defaults>allow_active"`
			Notes    []struct {
				Key  string `xml:"key,attr"`
				Text string `xml:",chardata"`
			} `xml:"annotate"`
		} `xml:"action"`
	}
	if err := xml.Unmarshal(text, &p); err != nil || len(p.Actions) != 1 {
		t.Fatalf("%d actions, %v", len(p.Actions), err)
	}
	a := p.Actions[0]
	if a.ID != installUpdateAction || a.Any != "no" || a.Inactive != "no" || a.Active != "auth_admin" {
		t.Errorf("the action is %+v", a)
	}
	notes := map[string]string{}
	for _, n := range a.Notes {
		notes[n.Key] = n.Text
	}
	if len(notes) != 2 || notes["org.freedesktop.policykit.exec.path"] != newLinuxUpdate().app+"/neopbx-fax-printer" ||
		notes["org.freedesktop.policykit.exec.argv1"] != "install-update" {
		t.Errorf("it covers %v", notes)
	}
	langs, _ := filepath.Glob("../../console/static/files/lang/*.json")
	if len(langs) == 0 || len(a.Messages) != len(langs) {
		t.Errorf("%d languages, the app has %d", len(a.Messages), len(langs))
	}
}
