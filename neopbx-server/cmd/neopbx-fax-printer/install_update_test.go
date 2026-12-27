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
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// updateLab is a computer with NeoPBX 1.3.0 from a deb and a signed 1.3.1.
type updateLab struct {
	*linuxUpdate
	t         *testing.T
	key       ed25519.PrivateKey
	pkg       []byte
	list      map[string]any
	installed string
	dpkg      string // its state in dpkg
	called    [][]string
	fail      bool
	detached  [][]string
	finish    bool // finish-update runs when it is started
}

func newUpdateLab(t *testing.T) *updateLab {
	t.Helper()
	pub, key, _ := ed25519.GenerateKey(nil)
	mask := syscall.Umask(0o022)
	t.Cleanup(func() { syscall.Umask(mask) })
	root := t.TempDir()
	if err := os.Chmod(root, 0o755); err != nil {
		t.Fatal(err)
	}
	l := &updateLab{t: t, key: key, pkg: bytes.Repeat([]byte("package "), 40_000), installed: "1.3.0", dpkg: "installed", finish: true}
	l.linuxUpdate = &linuxUpdate{app: root + "/opt/neopbx", state: root + "/var/neopbx-desktop", policy: root + "/policy.json",
		proc: root + "/proc", root: root, owner: os.Getuid(), keys: []ed25519.PublicKey{pub},
		command: l.run, readlink: os.Readlink, locked: func(string) bool { return false }, detach: l.start,
		receive: 5 * time.Second, goWait: 5 * time.Second, lockWait: 50 * time.Millisecond, appWait: 50 * time.Millisecond, poll: 5 * time.Millisecond}
	for _, dir := range []string{l.app, root + "/var", l.proc} {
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
	l.called = append(l.called, append([]string{name}, args...))
	switch filepath.Base(name) {
	case "dpkg-query":
		return []byte(l.dpkg + " " + l.installed), []byte("a warning"), nil
	case "dpkg-deb":
		return []byte("neopbx-desktop 1.3.1"), nil, nil
	case "apt-get":
		if l.fail {
			return nil, []byte("E: unmet dependencies"), errors.New("exit status 100")
		}
		l.installed = "1.3.1"
	}
	return nil, nil, nil
}

func (l *updateLab) start(args []string) error {
	l.detached = append(l.detached, args)
	if l.finish {
		uid, _ := strconv.Atoi(args[6])
		l.linuxUpdate.finish(args[2], args[4], uid)
	}
	return nil
}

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
	l.install(r, &out, 1000)
	return strings.Split(strings.TrimSpace(out.String()), "\n")
}

func (l *updateLab) result() string {
	text, _ := os.ReadFile(l.state + "/result")
	_, rest, _ := strings.Cut(strings.TrimSpace(string(text)), " ")
	return rest
}

// installs reports whether the package manager was asked to change something.
func (l *updateLab) installs() (cmds [][]string) {
	for _, c := range l.called {
		if filepath.Base(c[0]) == "apt-get" {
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
	go func() { done <- l.install(r, say, 1000) }()
	data := l.stdin()
	go func() { _, _ = w.Write(data) }()
	ready := make([]byte, 6)
	if _, err := io.ReadFull(out, ready); err != nil || string(ready) != "ready\n" {
		t.Fatal(string(ready), err)
	}
	if said := l.send(append(l.stdin(), "go\n"...), false); len(said) != 1 || said[0] != string(refusedLocked) {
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
		"the package manager fails": {func(l *updateLab, _ string) { l.fail = true }, "failed", 1},
		"the lock is taken again":   {func(l *updateLab, _ string) { l.locked = func(string) bool { return true } }, "locked", 0},
		"the package changed":       {func(l *updateLab, dir string) { l.write(dir+"/neopbx-desktop-1.3.1-linux-"+runtime.GOARCH+".deb", "x") }, "refused", 0},
	} {
		t.Run(name, func(t *testing.T) {
			l := newUpdateLab(t)
			detach := l.detach
			l.detach = func(args []string) error {
				c.change(l, l.state+"/update-"+args[2])
				return detach(args)
			}
			l.send(append(l.stdin(), "go\n"...), false)
			if got := l.result(); got != "1.3.1 "+c.want || len(l.installs()) != c.runs || l.installed != "1.3.0" {
				t.Errorf("the result is %q, ran %v, installed %s", got, l.installs(), l.installed)
			}
			l.nothingLeft()
		})
	}
	t.Run("the app does not end", func(t *testing.T) {
		l := newUpdateLab(t)
		l.detach = func(args []string) error {
			l.process("99", "neopbx", 1000)
			l.linuxUpdate.finish(args[2], args[4], 1000)
			return nil
		}
		l.send(append(l.stdin(), "go\n"...), false)
		if got := l.result(); got != "1.3.1 app_running" || len(l.installs()) != 0 {
			t.Errorf("the result is %q, ran %v", got, l.installs())
		}
	})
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
	for _, kind := range []string{"deb", "rpm"} {
		for _, cmd := range managers(kind, "/x."+kind) {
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
