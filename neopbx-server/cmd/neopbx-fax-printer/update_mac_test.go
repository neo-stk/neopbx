package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeMac is a Mac whose apps are folders with a file that names their version.
type fakeMac struct {
	image    string // the version in the disk image
	forged   bool   // the image's app is not signed by our team
	tampered bool   // it is changed while the helper waits
	noSwap   bool
	mute     bool // the new version starts without a sign of life
	crash    bool // and ends at once
	watched  int
	others   int
	own      []int
	app      int // looks until the app has ended
	atLook   func()
	result   string
	started  []string
	read     []string // what the app that started found of the update
	ended    []int
	mounted  int
	checks   int
}

func (m *fakeMac) mount(_, at string) error {
	m.mounted++
	return macApp(filepath.Join(at, "NeoPBX.app"), m.image)
}
func (m *fakeMac) unmount(at string) {
	m.mounted--
	_ = os.RemoveAll(filepath.Join(at, "NeoPBX.app"))
}
func (m *fakeMac) check(string) error {
	m.checks++
	if m.forged || m.tampered && m.checks > 1 {
		return errors.New("not signed by our team")
	}
	return nil
}
func (m *fakeMac) version(app string) (string, error) {
	b, err := os.ReadFile(filepath.Join(app, "version"))
	return string(b), err
}
func (m *fakeMac) copy(app, to string) error {
	v, err := m.version(app)
	return errors.Join(err, macApp(to, v))
}
func (m *fakeMac) swap(a, b string) error {
	if m.noSwap {
		return errors.New("no")
	}
	return errors.Join(os.Rename(a, a+".x"), os.Rename(b, a), os.Rename(a+".x", b))
}
func (m *fakeMac) running(string) ([]int, int, error) { return m.own, m.others, nil }
func (m *fakeMac) watch(app string, args []string) (<-chan struct{}, func(), error) {
	m.watched++
	ended := make(chan struct{})
	err := m.start(app, args)
	if m.crash {
		m.own = nil
		close(ended)
	}
	return ended, func() { m.watched-- }, err
}
func (m *fakeMac) alive(int) bool {
	m.app--
	if m.atLook != nil {
		m.atLook()
	}
	return m.app > 0
}
func (m *fakeMac) start(app string, args []string) error {
	v, _ := m.version(app)
	m.started = append(m.started, strings.TrimSpace(v+" "+strings.Join(args, " ")))
	if v == m.image && m.mute {
		m.own = []int{77}
		return nil
	}
	b, err := os.ReadFile(m.result)
	m.read = append(m.read, strings.TrimSpace(string(b)))
	return errors.Join(err, os.Remove(m.result))
}
func (m *fakeMac) end(pid int) { m.ended, m.own = append(m.ended, pid), nil }

func macApp(path, version string) error {
	return errors.Join(os.MkdirAll(path, 0o755), os.WriteFile(filepath.Join(path, "version"), []byte(version), 0o600))
}

// macImage is a disk image with its signed list beside it.
func macImage(t *testing.T, version string) string {
	t.Helper()
	pkg := filepath.Join(t.TempDir(), "neopbx-desktop-"+version+"-macos-universal.dmg")
	signedList(t, filepath.Dir(pkg), filepath.Base(pkg), version, []byte("the image of "+version), asItIs)
	return pkg
}

// Without a place for the new app's sign of life nothing is replaced.
func TestTheMacsUpdateNeedsAPlaceForTheResult(t *testing.T) {
	dir := t.TempDir()
	app, blocked := filepath.Join(dir, "NeoPBX.app"), filepath.Join(t.TempDir(), "file")
	if err := errors.Join(macApp(app, "1.5.0"), os.WriteFile(blocked, nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	m := &fakeMac{image: "1.6.0"}
	updateMac(updateArgs{kind: "dmg", dir: app, pkg: macImage(t, "1.6.0"), version: "1.6.0", running: "1.5.0", status: filepath.Join(t.TempDir(), "status"), result: filepath.Join(blocked, "result")}, m)
	if v, _ := m.version(app); v != "1.5.0" || !slices.Equal(m.started, []string{"1.5.0"}) {
		t.Errorf("the app is %s, started %q", v, m.started)
	}
}

// A new app that crashes at its start is noticed at once: the old one is back long before the time is over.
func TestTheMacsUpdateNoticesACrash(t *testing.T) {
	oldLooks := macLooks
	macLooks = time.Millisecond
	t.Cleanup(func() { macLooks = oldLooks })
	app, say := filepath.Join(t.TempDir(), "NeoPBX.app"), t.TempDir()
	if err := macApp(app, "1.5.0"); err != nil {
		t.Fatal(err)
	}
	a := updateArgs{kind: "dmg", dir: app, pkg: macImage(t, "1.6.0"), version: "1.6.0", running: "1.5.0", status: filepath.Join(say, "status"), result: filepath.Join(say, "result")}
	m := &fakeMac{image: "1.6.0", mute: true, crash: true, result: a.result}
	from := time.Now()
	updateMac(a, m)
	if v, _ := m.version(app); v != "1.5.0" || !slices.Equal(m.started, []string{"1.6.0", "1.5.0"}) || !slices.Equal(m.read, []string{"failed start 1.6.0"}) {
		t.Errorf("the app is %s, started %q, read %q", v, m.started, m.read)
	}
	if took := time.Since(from); took > macStartWait/3 || m.watched != 0 {
		t.Errorf("it took %s, %d still watched", took, m.watched)
	}
}

// Whatever happens, the folder holds one app that works, and nothing beside it.
func TestTheMacsUpdateLeavesAnAppThatStarts(t *testing.T) {
	oldLooks, oldWait := macLooks, macStartWait
	macLooks, macStartWait = time.Millisecond, 30*time.Millisecond
	t.Cleanup(func() { macLooks, macStartWait = oldLooks, oldWait })
	for name, tc := range map[string]struct {
		mac            fakeMac
		cancel         bool
		version        string
		running        string
		otherFile      bool
		have           string
		status, result string
		started        []string
		ended          []int
	}{
		"the new one takes its place":          {mac: fakeMac{image: "1.6.0"}, have: "1.6.0", status: "ready", started: []string{"1.6.0 --hidden"}},
		"a candidate":                          {mac: fakeMac{image: "1.6.0"}, version: "1.6.0-rc.2", have: "1.6.0", status: "ready", started: []string{"1.6.0 --hidden"}},
		"a call began":                         {mac: fakeMac{image: "1.6.0"}, cancel: true, have: "1.5.0", status: "ready"},
		"not signed by our team":               {mac: fakeMac{image: "1.6.0", forged: true}, have: "1.5.0", status: "refused refused"},
		"another version than the one offered": {mac: fakeMac{image: "1.4.0"}, have: "1.5.0", status: "refused refused"},
		"another image than the list names":    {mac: fakeMac{image: "1.6.0"}, otherFile: true, have: "1.5.0", status: "refused refused"},
		"an older version":                     {mac: fakeMac{image: "1.6.0"}, running: "1.6.1", have: "1.5.0", status: "refused refused"},
		"another person has it open":           {mac: fakeMac{image: "1.6.0", others: 1}, have: "1.5.0", status: "refused others_open"},
		"changed while it waited":              {mac: fakeMac{image: "1.6.0", tampered: true}, have: "1.5.0", status: "ready", result: "failed refused 1.6.0", started: []string{"1.5.0 --hidden"}},
		"it can't change places":               {mac: fakeMac{image: "1.6.0", noSwap: true}, have: "1.5.0", status: "ready", result: "failed installer 1.6.0", started: []string{"1.5.0 --hidden"}},
		"the new one does not start":           {mac: fakeMac{image: "1.6.0", mute: true}, have: "1.5.0", status: "ready", result: "failed start 1.6.0", started: []string{"1.6.0 --hidden", "1.5.0 --hidden"}, ended: []int{77}},
	} {
		t.Run(name, func(t *testing.T) {
			dir, say := t.TempDir(), t.TempDir()
			app := filepath.Join(dir, "NeoPBX.app")
			// An earlier update that was cut off left something
			if err := errors.Join(macApp(app, "1.5.0"), macApp(filepath.Join(dir, macStaging+"1", "NeoPBX.app"), "1.4.9")); err != nil {
				t.Fatal(err)
			}
			a := updateArgs{kind: "dmg", dir: app, version: "1.6.0", running: "1.5.0", app: 42, hidden: true,
				status: filepath.Join(say, "status"), result: filepath.Join(say, "result"), cancel: filepath.Join(say, "cancel")}
			if tc.version != "" {
				a.version = tc.version
			}
			a.pkg = macImage(t, a.version)
			if tc.running != "" {
				a.running = tc.running
			}
			if tc.otherFile {
				writeText(a.pkg, "another image")
			}
			m := &tc.mac
			m.app, m.result = 4, a.result
			m.atLook = func() {
				if v, _ := m.version(app); v != "1.5.0" {
					t.Error("replaced while the app still ran")
				}
				if tc.cancel {
					writeText(a.cancel, "")
				}
			}
			updateMac(a, m)
			if tc.result != "" && !slices.Equal(m.read, []string{tc.result}) {
				t.Errorf("the old one read %q, want %q", m.read, tc.result)
			}
			if v, _ := m.version(app); v != tc.have {
				t.Errorf("the app is %s, want %s", v, tc.have)
			}
			if b, _ := os.ReadFile(a.status); strings.TrimSpace(string(b)) != tc.status {
				t.Errorf("status %q, want %q", b, tc.status)
			}
			if !slices.Equal(m.started, tc.started) || !slices.Equal(m.ended, tc.ended) || m.mounted != 0 {
				t.Errorf("started %q, ended %v, %d images left; want %q, %v", m.started, m.ended, m.mounted, tc.started, tc.ended)
			}
			if list, _ := os.ReadDir(dir); len(list) != 1 {
				t.Errorf("left beside the app: %v", list)
			}
		})
	}
}
