package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The desktop app's update on macOS (docs/updates.md, "macOS"): the helper step with --kind dmg, as the
// account, for an app in a folder the account may change. The app has checked the disk image against the
// signed list by then, and the helper does it again itself: another image, or a version that is not newer than
// the app that runs, is refused.
//
//  1. The new app is taken out of the image into a folder beside the old one, and must be signed by our
//     team, be NeoPBX, and have the version it was announced as. Until then nothing is touched.
//  2. The helper waits until the app has ended, or cancels: a call or a fax that began meanwhile.
//  3. The two change places in one step, and the new one starts. It takes the file --result as its first
//     sign of life; only then the old one goes. Without that sign, or when it crashes before, the old one
//     comes back and starts.

// macSystem is what the steps ask of macOS.
type macSystem interface {
	// mount attaches a disk image, read only and unseen, at the folder at.
	mount(image, at string) error
	unmount(at string)
	// check refuses an app that is not signed by our team as NeoPBX, or was changed since.
	check(app string) error
	// version is the app's own, X.Y.Z.
	version(app string) (string, error)
	copy(app, to string) error
	// swap lets two folders of one volume change places.
	swap(a, b string) error
	// running are the processes of the app at that path, of this account and how many of others.
	running(app string) (own []int, others int, err error)
	alive(pid int) bool
	start(app string, args []string) error
	// watch starts it too, and says when it has ended; stop ends the watching.
	watch(app string, args []string) (ended <-chan struct{}, stop func(), err error)
	end(pid int)
}

const macStaging = ".NeoPBX-update-"

var (
	// How long the new app has to show that it started.
	macStartWait = 90 * time.Second
	macLooks     = 500 * time.Millisecond
)

func updateMac(a updateArgs, sys macSystem) int {
	refuse := func(reason string, err error) int {
		fmt.Fprintln(os.Stderr, "update:", err)
		writeText(a.status, "refused "+reason)
		return 1
	}
	app := filepath.Clean(a.dir)
	info, err := os.Lstat(app)
	if err != nil || !info.IsDir() || filepath.Ext(app) != ".app" {
		return refuse("failed", fmt.Errorf("%s is no app", app))
	}
	folder := filepath.Dir(app)
	// What an earlier update that was cut off left
	if left, err := filepath.Glob(filepath.Join(folder, macStaging+"*")); err == nil {
		for _, l := range left {
			_ = os.RemoveAll(l)
		}
	}
	if err := checkHelperUpdate(a.pkg, a.version, a.running); err != nil {
		return refuse("refused", err)
	}
	if _, others, err := sys.running(app); err != nil || others > 0 {
		return refuse("others_open", fmt.Errorf("%d others have it open: %v", others, err))
	}
	work, err := os.MkdirTemp(folder, macStaging)
	if err != nil {
		return refuse("failed", err)
	}
	next := filepath.Join(work, filepath.Base(app))
	if err := takeMacApp(a, sys, next); err != nil {
		_ = os.RemoveAll(work)
		return refuse("refused", err)
	}
	writeText(a.status, "ready")
	for a.app > 0 && sys.alive(a.app) {
		if a.cancel != "" && exists(a.cancel) {
			break
		}
		time.Sleep(macLooks)
	}
	if a.cancel != "" && exists(a.cancel) {
		_ = os.RemoveAll(work)
		return 0
	}
	failed := func(reason string) int {
		_ = os.RemoveAll(work)
		writeText(a.result, "failed "+reason+" "+a.version)
		_ = sys.start(app, macStartArgs(a))
		return 1
	}
	// Somebody may have opened it meanwhile, or changed what lies in the folder
	if own, others, err := sys.running(app); err != nil || others > 0 || len(own) > 0 {
		return failed("others_open")
	}
	if err := sys.check(next); err != nil {
		return failed("refused")
	}
	// The sign of life is that this file goes: without it nobody could tell
	_ = os.MkdirAll(filepath.Dir(a.result), 0o700)
	writeText(a.result, "ok "+a.version)
	if !exists(a.result) {
		fmt.Fprintln(os.Stderr, "update: the result can't be written to", a.result)
		return failed("installer")
	}
	if err := sys.swap(app, next); err != nil {
		fmt.Fprintln(os.Stderr, "update:", err)
		return failed("installer")
	}
	// next is the old one from here on
	if ended, stop, err := sys.watch(app, macStartArgs(a)); err == nil {
		started := macStarted(ended, a.result)
		stop()
		if started {
			_ = os.RemoveAll(work)
			return 0
		}
	}
	if own, _, err := sys.running(app); err == nil {
		for _, pid := range own {
			sys.end(pid)
		}
	}
	if err := sys.swap(app, next); err != nil {
		// Both are there: the new one stays in its place, and the old one is not deleted
		fmt.Fprintln(os.Stderr, "update: the old app could not be put back:", err)
		return 1
	}
	return failed("start")
}

// takeMacApp takes the new app out of the disk image, once it is proven.
func takeMacApp(a updateArgs, sys macSystem, next string) error {
	at, err := os.MkdirTemp("", "neopbx-image-")
	if err != nil {
		return err
	}
	defer os.Remove(at)
	if err := sys.mount(a.pkg, at); err != nil {
		return err
	}
	defer sys.unmount(at)
	if err := sys.copy(filepath.Join(at, "NeoPBX.app"), next); err != nil {
		return err
	}
	// The copy is what gets installed: it is the one that is checked
	if err := sys.check(next); err != nil {
		return err
	}
	have, err := sys.version(next)
	if err != nil {
		return err
	}
	if base, _, _ := strings.Cut(a.version, "-"); have != base {
		return errors.New("the app in the image is " + have + ", not " + a.version)
	}
	return nil
}

func macStartArgs(a updateArgs) []string {
	var args []string
	if a.hidden {
		args = append(args, "--hidden")
	}
	if a.behind {
		args = append(args, "--behind")
	}
	return args
}

// macStarted waits until the new app has taken the result. When it ends without that, it crashed or never
// started: nobody waits the whole time without a phone for it.
func macStarted(ended <-chan struct{}, result string) bool {
	for until := time.Now().Add(macStartWait); time.Now().Before(until); {
		if !exists(result) {
			return true
		}
		select {
		case <-ended:
			return !exists(result)
		case <-time.After(macLooks):
		}
	}
	return false
}
