package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// appPackage is the phone app on the emulator.
const appPackage = "org.neopbx.app"

// adbShell runs one command in the emulator's shell and returns its output.
func adbShell(ctx context.Context, args ...string) (string, error) {
	cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, "adb", append([]string{"shell"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("adb shell %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

func adbLog(format string, args ...any) {
	fmt.Fprintf(os.Stdout, "asterisk_test: adb: "+format+"\n", args...)
}

// sleepCtx waits d or until ctx ends.
func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func pressHome(ctx context.Context) error {
	_, err := adbShell(ctx, "input", "keyevent", "KEYCODE_HOME")
	return err
}

// openOtherApp puts the system settings in front of the phone app.
func openOtherApp(ctx context.Context) error {
	_, err := adbShell(ctx, "am", "start", "-W", "-a", "android.settings.SETTINGS")
	return err
}

func screenOff(ctx context.Context) error {
	_, err := adbShell(ctx, "input", "keyevent", "KEYCODE_SLEEP")
	return err
}

func screenOn(ctx context.Context) error {
	if _, err := adbShell(ctx, "input", "keyevent", "KEYCODE_WAKEUP"); err != nil {
		return err
	}
	_, err := adbShell(ctx, "wm", "dismiss-keyguard")
	return err
}

// bringAppBack opens the phone app the way the launcher does.
func bringAppBack(ctx context.Context) error {
	_, err := adbShell(ctx, "am", "start", "-W",
		"-a", "android.intent.action.MAIN",
		"-c", "android.intent.category.LAUNCHER",
		"-n", appPackage+"/.MainActivity")
	return err
}

// setFinishActivities switches the developer option "Don't keep activities".
func setFinishActivities(ctx context.Context, on bool) error {
	v := "0"
	if on {
		v = "1"
	}
	_, err := adbShell(ctx, "settings", "put", "global", "always_finish_activities", v)
	return err
}

// screenAwake tells whether the display is on (dumpsys power).
func screenAwake(ctx context.Context) (bool, error) {
	out, err := adbShell(ctx, "dumpsys", "power")
	if err != nil {
		return false, err
	}
	return parseWakefulness(out) == "Awake", nil
}

var wakefulnessRe = regexp.MustCompile(`mWakefulness=(\w+)`)

func parseWakefulness(dump string) string {
	m := wakefulnessRe.FindStringSubmatch(dump)
	if m == nil {
		return ""
	}
	return m[1]
}

// heldWakeLocks lists the tags of the app's wake locks that dumpsys power
// shows as held.
func heldWakeLocks(ctx context.Context) ([]string, error) {
	out, err := adbShell(ctx, "dumpsys", "power")
	if err != nil {
		return nil, err
	}
	return parseAppWakeLocks(out), nil
}

var wakeLockLineRe = regexp.MustCompile(`(?m)^\s*(PARTIAL_WAKE_LOCK|FULL_WAKE_LOCK|SCREEN_BRIGHT_WAKE_LOCK|SCREEN_DIM_WAKE_LOCK|PROXIMITY_SCREEN_OFF_WAKE_LOCK)\s+'([^']*)'.*$`)

func parseAppWakeLocks(dump string) []string {
	// Only the section of held locks counts, not the history.
	section := dump
	if i := strings.Index(dump, "Wake Locks: size="); i >= 0 {
		section = dump[i:]
		if j := strings.Index(section, "\n\n"); j >= 0 {
			section = section[:j]
		}
	}
	var tags []string
	for _, m := range wakeLockLineRe.FindAllStringSubmatch(section, -1) {
		if strings.Contains(m[0], appPackage) || strings.HasPrefix(m[2], "org.neopbx") {
			tags = append(tags, m[1]+" "+m[2])
		}
	}
	return tags
}

// communicationDevice reads the device that Android routes call audio to
// (dumpsys audio): speaker, earpiece, bluetooth, wired or "" when none.
func communicationDevice(ctx context.Context) (string, string, error) {
	out, err := adbShell(ctx, "dumpsys", "audio")
	if err != nil {
		return "", "", err
	}
	kind, lines := parseCommunicationDevice(out)
	return kind, lines, nil
}

var deviceTypeRe = regexp.MustCompile(`type:\s*([A-Za-z0-9_]+)`)

// parseCommunicationDevice picks the communication device from dumpsys
// audio. The active device is what plays now; the preferred one is what
// the mode owner asked for.
func parseCommunicationDevice(dump string) (string, string) {
	var picked []string
	for _, line := range strings.Split(dump, "\n") {
		l := strings.ToLower(line)
		if strings.Contains(l, "communication device:") {
			picked = append(picked, strings.TrimSpace(line))
		}
	}
	order := []string{"active communication device:", "applied preferred communication device:", "computed preferred communication device:", "communication device:"}
	for _, key := range order {
		for _, line := range picked {
			l := strings.ToLower(line)
			if !strings.Contains(l, key) {
				continue
			}
			m := deviceTypeRe.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			return deviceKind(m[1]), strings.Join(picked, " | ")
		}
	}
	return "", strings.Join(picked, " | ")
}

func deviceKind(t string) string {
	t = strings.ToLower(t)
	switch {
	case strings.Contains(t, "speaker"):
		return "speaker"
	case strings.Contains(t, "earpiece"):
		return "earpiece"
	case strings.Contains(t, "sco"), strings.Contains(t, "ble"), strings.Contains(t, "bluetooth"), strings.Contains(t, "hearing"):
		return "bluetooth"
	case strings.Contains(t, "headset"), strings.Contains(t, "headphone"), strings.Contains(t, "usb"):
		return "wired"
	}
	return t
}

var (
	uiNodeRe   = regexp.MustCompile(`<node [^>]*>`)
	uiAttrRe   = regexp.MustCompile(`([a-z-]+)="([^"]*)"`)
	uiBoundsRe = regexp.MustCompile(`^\[(\d+),(\d+)\]\[(\d+),(\d+)\]$`)
)

// findUINode returns the centre of the first node of a uiautomator dump
// whose text or content description is label (ignoring case).
func findUINode(xml, label string) (int, int, bool) {
	for _, node := range uiNodeRe.FindAllString(xml, -1) {
		attrs := map[string]string{}
		for _, m := range uiAttrRe.FindAllStringSubmatch(node, -1) {
			attrs[m[1]] = m[2]
		}
		if !strings.EqualFold(strings.TrimSpace(attrs["text"]), label) &&
			!strings.EqualFold(strings.TrimSpace(attrs["content-desc"]), label) {
			continue
		}
		b := uiBoundsRe.FindStringSubmatch(attrs["bounds"])
		if b == nil {
			continue
		}
		x1, _ := strconv.Atoi(b[1])
		y1, _ := strconv.Atoi(b[2])
		x2, _ := strconv.Atoi(b[3])
		y2, _ := strconv.Atoi(b[4])
		if x2 <= x1 || y2 <= y1 {
			continue
		}
		return (x1 + x2) / 2, (y1 + y2) / 2, true
	}
	return 0, 0, false
}

// dumpLimit ends a hung dump on the emulator, in seconds; one that works takes
// about two in CI, and more than five on a machine under load.
const dumpLimit = 7

// dumpUI reads the screen's elements. Now and then uiautomator never returns
// on a busy emulator, and one hung dump took a step's whole time (#1850). The
// emulator ends it itself: ended here only, it would go on there and keep the
// next one from starting (#3163). An older screen is never read for this one.
func dumpUI(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, (dumpLimit+3)*time.Second)
	defer cancel()
	const file = "/sdcard/neopbx-ui.xml"
	return adbShell(ctx, fmt.Sprintf("rm -f %s; timeout -s KILL %d uiautomator dump %s >/dev/null && cat %s", file, dumpLimit, file, file))
}

// callScreen is the window of a ringing call over the lock screen.
const callScreen = appPackage + "/org.neopbx.telecom.IncomingCallActivity"

// onCallScreen reports whether the ringing call's window has the focus. It
// needs no uiautomator.
func onCallScreen(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := adbShell(ctx, "dumpsys window | grep mCurrentFocus")
	return err == nil && strings.Contains(out, callScreen)
}

// tappedAt keeps where tapLabel found a label on the call screen in this run.
var tappedAt sync.Map // label -> [2]int

// tapLabel taps the first element on screen labelled label, waiting up to
// the context's end for it to appear. Notifications count: the shade is
// opened first when shade is true. When the screen cannot be read but the
// call screen is there, it taps where it found the label there before.
func tapLabel(ctx context.Context, label string, shade bool) error {
	var lastErr error
	for {
		if shade {
			_, _ = adbShell(ctx, "cmd", "statusbar", "expand-notifications")
			_ = sleepCtx(ctx, 700*time.Millisecond)
		}
		if xml, err := dumpUI(ctx); err != nil {
			lastErr = err
			if at, ok := tappedAt.Load(label); ok && !shade && onCallScreen(ctx) {
				x, y := at.([2]int)[0], at.([2]int)[1]
				adbLog("the screen cannot be read; tap %q at %d,%d, where it was before", label, x, y)
				_, err := adbShell(ctx, "input", "tap", strconv.Itoa(x), strconv.Itoa(y))
				return err
			}
		} else if x, y, ok := findUINode(xml, label); ok {
			adbLog("tap %q at %d,%d", label, x, y)
			if !shade && onCallScreen(ctx) {
				tappedAt.Store(label, [2]int{x, y})
			}
			_, err := adbShell(ctx, "input", "tap", strconv.Itoa(x), strconv.Itoa(y))
			return err
		} else {
			lastErr = fmt.Errorf("no element labelled %q on screen", label)
		}
		if err := sleepCtx(ctx, time.Second); err != nil {
			if lastErr == nil {
				lastErr = err
			}
			return fmt.Errorf("tap %q: %w", label, errors.Join(lastErr, err))
		}
	}
}

func collapseShade(ctx context.Context) {
	_, _ = adbShell(ctx, "cmd", "statusbar", "collapse")
}
