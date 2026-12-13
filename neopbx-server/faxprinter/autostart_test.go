package faxprinter

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeRunKey map[string]string

func (f fakeRunKey) Set(name, value string) error { f[name] = value; return nil }
func (f fakeRunKey) Delete(name string) error     { delete(f, name); return nil }

// The program starts at sign-in with its folder, as the account, and the
// entry goes with the printer.
func TestThePrinterStartsAtSignInAndStopsWithThePrinter(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, `Ada's "NeoPBX" $data`, "fax-printer")
	var launched [][]string
	for _, goos := range []string{"linux", "darwin", "windows"} {
		run := fakeRunKey{}
		a := &Autostart{Program: "/opt/NeoPBX/resources/fax-printer/neopbx-fax-printer", Dir: dir, Extra: []string{"--media=letter"}, Home: home, GOOS: goos, RunKey: run,
			Launchctl: func(args ...string) error { launched = append(launched, args); return nil }}
		if err := a.Enable(); err != nil {
			t.Fatal(goos, err)
		}
		switch goos {
		case "linux":
			b, err := os.ReadFile(filepath.Join(home, ".config", "autostart", AutostartName+".desktop"))
			if err != nil {
				t.Fatal(err)
			}
			// The folder's ", $ and the program's path come back whole after the entry's two escape rules
			want := `Exec="/opt/NeoPBX/resources/fax-printer/neopbx-fax-printer" "run" "--background" "--dir" "` +
				strings.NewReplacer(`\`, `\\\\`, `"`, `\\"`, `$`, `\\$`).Replace(dir) + `" "--media=letter"`
			if !strings.Contains(string(b), want+"\n") || !strings.Contains(string(b), "NoDisplay=true") {
				t.Fatalf("%s\nwant %s", b, want)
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
			if len(launched) != 1 || launched[0][0] != "bootstrap" {
				t.Fatalf("launchctl %v", launched)
			}
		case "windows":
			if run["NeoPBX Fax"] != `"`+a.Program+`" run --background --dir "`+dir+`" --media=letter` {
				t.Fatalf("Run %q", run["NeoPBX Fax"])
			}
		}
		if err := a.Disable(); err != nil {
			t.Fatal(goos, err)
		}
		if a.Enabled() || len(run) != 0 {
			t.Fatalf("%s: still there", goos)
		}
	}
}
