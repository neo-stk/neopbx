package faxprinter

import (
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeRunKey map[string]string

func (f fakeRunKey) Set(name, value string) error { f[name] = value; return nil }
func (f fakeRunKey) Delete(name string) error     { delete(f, name); return nil }

// The program starts at sign-in with its folder, as the account, again
// whenever it dies on Linux and macOS (P145), and the entry goes with the
// printer.
func TestThePrinterStartsAtSignInAndStopsWithThePrinter(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, `Ada's "NeoPBX" $data 100%`, "fax-printer")
	for _, system := range []string{"linux", "linux-systemd", "darwin", "windows"} {
		var launched, systemctl [][]string
		goos, _, systemd := strings.Cut(system, "-")
		run := fakeRunKey{}
		a := &Autostart{Program: "/opt/NeoPBX/resources/fax-printer/neopbx-fax-printer", Dir: dir, Extra: []string{"--media=letter"}, Home: home, GOOS: goos, RunKey: run,
			Launchctl: func(args ...string) error { launched = append(launched, args); return nil }}
		if systemd {
			a.Systemctl = func(args ...string) error { systemctl = append(systemctl, args); return nil }
			// An entry from before systemd took over
			if err := writeOwn(a.desktopFile(), "[Desktop Entry]\n"); err != nil {
				t.Fatal(err)
			}
		}
		if err := a.Enable(); err != nil {
			t.Fatal(system, err)
		}
		started, err := a.Start()
		if err != nil {
			t.Fatal(system, err)
		}
		switch system {
		case "linux-systemd":
			b, err := os.ReadFile(filepath.Join(home, ".config", "systemd", "user", UnitName))
			if err != nil {
				t.Fatal(err)
			}
			// systemd's quoting: C escapes, and % and $ doubled
			want := `ExecStart="/opt/NeoPBX/resources/fax-printer/neopbx-fax-printer" "run" "--background" "--dir" "` +
				strings.NewReplacer(`"`, `\"`, `$`, `$$`, `%`, `%%`).Replace(dir) + `" "--media=letter"`
			if !strings.Contains(string(b), want+"\n") || !strings.Contains(string(b), "\nRestart=on-failure\n") || !strings.Contains(string(b), "\nWantedBy=default.target\n") {
				t.Fatalf("%s\nwant %s", b, want)
			}
			if _, err := os.Stat(a.desktopFile()); !os.IsNotExist(err) {
				t.Fatal("the autostart entry stayed beside the service")
			}
			if !started || fmt.Sprint(systemctl) != "[[daemon-reload] [enable "+UnitName+"] [restart "+UnitName+"]]" {
				t.Fatalf("started %v, systemctl %v", started, systemctl)
			}
		case "linux":
			b, err := os.ReadFile(filepath.Join(home, ".config", "autostart", AutostartName+".desktop"))
			if err != nil {
				t.Fatal(err)
			}
			// The folder's ", $, % and the program's path come back whole after the entry's two escape rules
			want := `Exec="/opt/NeoPBX/resources/fax-printer/neopbx-fax-printer" "run" "--background" "--dir" "` +
				strings.NewReplacer(`\`, `\\\\`, `"`, `\\"`, `$`, `\\$`, `%`, `%%`).Replace(dir) + `" "--media=letter"`
			if !strings.Contains(string(b), want+"\n") || !strings.Contains(string(b), "NoDisplay=true") {
				t.Fatalf("%s\nwant %s", b, want)
			}
			if started {
				t.Fatal("no systemd, yet started by the system")
			}
		case "darwin":
			b, err := os.ReadFile(filepath.Join(home, "Library", "LaunchAgents", AutostartName+".plist"))
			if err != nil {
				t.Fatal(err)
			}
			var v struct {
				Strings []string `xml:"dict>array>string"`
			}
			if err := xml.Unmarshal(b, &v); err != nil || strings.Join(v.Strings, "|") != a.Program+"|run|--background|--dir|"+dir+"|--media=letter" {
				t.Fatalf("%v %q", err, v.Strings)
			}
			// Kept alive: started again when it dies, never after it ended by itself
			if !strings.Contains(string(b), "<key>KeepAlive</key>\n\t<dict>\n\t\t<key>SuccessfulExit</key>\n\t\t<false/>\n\t</dict>") {
				t.Fatalf("not kept alive: %s", b)
			}
			if !started || len(launched) != 2 || launched[0][0] != "bootout" || launched[1][0] != "bootstrap" {
				t.Fatalf("started %v, launchctl %v", started, launched)
			}
		case "windows":
			if run["NeoPBX Fax"] != `"`+a.Program+`" run --background --dir "`+dir+`" --media=letter` {
				t.Fatalf("Run %q", run["NeoPBX Fax"])
			}
		}
		// The entry's file goes before the system ends the program, which may be the one asking
		if goos == "darwin" {
			a.Launchctl = func(args ...string) error {
				if _, err := os.Stat(a.plistFile()); args[0] == "bootout" && err == nil {
					t.Error("booted out with the agent's file still there")
				}
				return nil
			}
		}
		if err := a.Disable(); err != nil {
			t.Fatal(system, err)
		}
		if a.Enabled() || len(run) != 0 {
			t.Fatalf("%s: still there", system)
		}
		if systemd && !strings.HasSuffix(fmt.Sprint(systemctl), "[disable "+UnitName+"] [daemon-reload] [stop "+UnitName+"]]") {
			t.Fatalf("the service was not stopped: %v", systemctl)
		}
	}
}
