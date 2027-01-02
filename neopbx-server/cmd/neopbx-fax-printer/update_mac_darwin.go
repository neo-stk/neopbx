package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// macRequirement is what the new app must fulfil: NeoPBX, signed by our team with Apple's certificate
// (tool/mac_sign.sh of the app names the same team).
const macRequirement = `identifier "org.neopbx.app" and anchor apple generic and certificate leaf[subject.OU] = "8ZANF9LQ39"`

type realMac struct{}

func newMacSystem() macSystem { return realMac{} }

func runMac(limit time.Duration, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	timer := time.AfterFunc(limit, func() { _ = cmd.Process.Kill() })
	defer timer.Stop()
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%s: %w: %s", filepath.Base(name), err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

func (realMac) mount(image, at string) error {
	_, err := runMac(5*time.Minute, "/usr/bin/hdiutil", "attach", "-nobrowse", "-readonly", "-noautoopen", "-mountpoint", at, image)
	return err
}

func (realMac) unmount(at string) {
	_, _ = runMac(time.Minute, "/usr/bin/hdiutil", "detach", "-force", at)
}

func (realMac) check(app string) error {
	requirement := macRequirement
	if testReleaseKey != "" {
		// CI's own signed test update: it is signed ad hoc, which has no team
		requirement = `identifier "org.neopbx.app"`
	}
	_, err := runMac(5*time.Minute, "/usr/bin/codesign", "--verify", "--deep", "--strict", "-R="+requirement, app)
	return err
}

func (realMac) version(app string) (string, error) {
	return runMac(time.Minute, "/usr/bin/plutil", "-extract", "CFBundleShortVersionString", "raw", "-o", "-",
		filepath.Join(app, "Contents", "Info.plist"))
}

func (realMac) copy(app, to string) error {
	_, err := runMac(10*time.Minute, "/usr/bin/ditto", app, to)
	return err
}

func (realMac) swap(a, b string) error {
	err := unix.RenamexNp(a, b, unix.RENAME_SWAP)
	if !errors.Is(err, unix.ENOTSUP) && !errors.Is(err, unix.EINVAL) {
		return err
	}
	// A volume that can't swap: one after the other, and back when the second step fails
	aside := b + ".aside"
	if err := os.Rename(a, aside); err != nil {
		return err
	}
	if err := os.Rename(b, a); err != nil {
		return errors.Join(err, os.Rename(aside, a))
	}
	return os.Rename(aside, b)
}

func (realMac) running(app string) (own []int, others int, err error) {
	out, err := runMac(time.Minute, "/bin/ps", "-axww", "-o", "pid=,uid=,comm=")
	if err != nil {
		return nil, 0, err
	}
	program := filepath.Join(app, "Contents", "MacOS", "NeoPBX")
	for line := range strings.Lines(out) {
		f := strings.Fields(line)
		if len(f) < 3 || !strings.HasSuffix(strings.TrimSpace(line), program) {
			continue
		}
		pid, _ := strconv.Atoi(f[0])
		if f[1] == strconv.Itoa(os.Getuid()) {
			own = append(own, pid)
		} else {
			others++
		}
	}
	return own, others, nil
}

func (realMac) alive(pid int) bool { return syscall.Kill(pid, 0) == nil }

func macOpen(app string, args []string) []string {
	open := []string{"-n", app}
	if len(args) > 0 {
		open = append(append(open, "--args"), args...)
	}
	return open
}

func (realMac) start(app string, args []string) error {
	_, err := runMac(time.Minute, "/usr/bin/open", macOpen(app, args)...)
	return err
}

// watch leaves open running beside the app: with -W it ends when the app does, or at once when macOS
// could not start it.
func (realMac) watch(app string, args []string) (<-chan struct{}, func(), error) {
	cmd := exec.Command("/usr/bin/open", append([]string{"-W"}, macOpen(app, args)...)...)
	if err := cmd.Start(); err != nil {
		return nil, nil, err
	}
	ended := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(ended)
	}()
	return ended, func() { _ = cmd.Process.Kill() }, nil
}

func (m realMac) end(pid int) {
	_ = syscall.Kill(pid, syscall.SIGTERM)
	for range 20 {
		if !m.alive(pid) {
			return
		}
		time.Sleep(macLooks)
	}
	_ = syscall.Kill(pid, syscall.SIGKILL)
}
