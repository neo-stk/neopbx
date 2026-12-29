package faxprinter

import (
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Autostart starts the printer program at the account's sign-in (P94,
// P145) and, on Linux and macOS, again when it dies, so the queue's port
// is the account's for the whole session: a launchd agent that is kept
// alive on macOS; a systemd user service that restarts on Linux, or an XDG
// autostart entry where there is no systemd for the account; a value of
// the account's Run key on Windows. It runs as the account, never
// elevated, and goes with the printer (turning it off, signing out of
// every phone system, uninstalling).
type Autostart struct {
	// Program is the program to start; Dir the printer's folder.
	Program, Dir string
	// Home is the account's home folder; GOOS the system.
	Home, GOOS string
	// ConfigHome is XDG_CONFIG_HOME on Linux ("" for ~/.config).
	ConfigHome string
	// Extra are the program's own settings after its folder (--media=letter, --icons=DIR).
	Extra []string
	// RunKey writes the Windows Run value; Launchctl loads a macOS agent.
	RunKey    RunKey
	Launchctl func(args ...string) error
	// Systemctl runs systemctl --user; nil where the account has no systemd user manager.
	Systemctl func(args ...string) error
}

// RunKey is the account's Run key on Windows.
type RunKey interface {
	Set(name, value string) error
	Delete(name string) error
}

// AutostartName names the entry in every system.
const AutostartName = "org.neopbx.fax-printer"

// Args are the program's arguments at sign-in.
func (a *Autostart) Args() []string {
	return append([]string{"run", "--background", "--dir", a.Dir}, a.Extra...)
}

func (a *Autostart) desktopFile() string {
	base := a.ConfigHome
	if base == "" {
		base = filepath.Join(a.Home, ".config")
	}
	return filepath.Join(base, "autostart", AutostartName+".desktop")
}

func (a *Autostart) unitFile() string {
	base := a.ConfigHome
	if base == "" {
		base = filepath.Join(a.Home, ".config")
	}
	return filepath.Join(base, "systemd", "user", AutostartName+".service")
}

// unitQuote quotes an argument of a unit's ExecStart: C-style escapes in
// double quotes, with systemd's own specifiers (%) and variables ($)
// doubled.
func unitQuote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`, `$`, `$$`, "\n", `\n`).Replace(s) + `"`
}

// Unit is the systemd user service: started with the account's user
// manager and again whenever it fails or is killed. It ends on its own
// only when the printer goes (exit 0), and at sign-out.
func (a *Autostart) Unit() string {
	exec := []string{unitQuote(a.Program)}
	for _, arg := range a.Args() {
		exec = append(exec, unitQuote(arg))
	}
	return strings.Join([]string{
		"[Unit]",
		"Description=NeoPBX Fax",
		"",
		"[Service]",
		"ExecStart=" + strings.Join(exec, " "),
		"Restart=on-failure",
		"RestartSec=5",
		"",
		"[Install]",
		"WantedBy=default.target",
		"",
	}, "\n")
}

// UnitName is the systemd user service's name.
const UnitName = AutostartName + ".service"

func (a *Autostart) plistFile() string {
	return filepath.Join(a.Home, "Library", "LaunchAgents", AutostartName+".plist")
}

// desktopQuote quotes an argument of a desktop entry's Exec key: the
// string's own escapes apply first, then the quoting, so a backslash is
// four and ", ` and $ take two, and a % is doubled, or it would start a field
// code (Desktop Entry Specification, Exec key).
func desktopQuote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\\\`, `"`, `\\"`, "`", "\\\\`", `$`, `\\$`, `%`, `%%`).Replace(s) + `"`
}

// DesktopEntry is the XDG autostart entry.
func (a *Autostart) DesktopEntry() string {
	exec := []string{desktopQuote(a.Program)}
	for _, arg := range a.Args() {
		exec = append(exec, desktopQuote(arg))
	}
	return strings.Join([]string{
		"[Desktop Entry]",
		"Type=Application",
		"Name=NeoPBX Fax",
		"Comment=Takes printouts to NeoPBX Fax while NeoPBX is closed",
		"Exec=" + strings.Join(exec, " "),
		"NoDisplay=true",
		"Terminal=false",
		"X-GNOME-Autostart-enabled=true",
		"",
	}, "\n")
}

// Plist is the launchd agent.
func (a *Autostart) Plist() string {
	var args strings.Builder
	for _, s := range append([]string{a.Program}, a.Args()...) {
		args.WriteString("\t\t<string>")
		_ = xml.EscapeText(&args, []byte(s))
		args.WriteString("</string>\n")
	}
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>` + AutostartName + `</string>
	<key>ProgramArguments</key>
	<array>
` + args.String() + `	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<dict>
		<key>SuccessfulExit</key>
		<false/>
	</dict>
	<key>ProcessType</key>
	<string>Background</string>
</dict>
</plist>
`
}

// RunValue is the command of the Windows Run value.
func (a *Autostart) RunValue() string {
	out := []string{`"` + a.Program + `"`}
	for _, arg := range a.Args() {
		if strings.ContainsAny(arg, " \t") {
			arg = `"` + arg + `"`
		}
		out = append(out, arg)
	}
	return strings.Join(out, " ")
}

// Enable starts the program at sign-in from now on.
func (a *Autostart) Enable() error {
	if a.Program == "" || a.Dir == "" {
		return errors.New("faxprinter: autostart needs the program and its folder")
	}
	switch a.GOOS {
	case "windows":
		if a.RunKey == nil {
			return errors.New("faxprinter: no Run key")
		}
		return a.RunKey.Set("NeoPBX Fax", a.RunValue())
	case "darwin":
		// launchd loads it at the next sign-in, or now through Start
		return writeOwn(a.plistFile(), a.Plist())
	default:
		if a.Systemctl == nil {
			return writeOwn(a.desktopFile(), a.DesktopEntry())
		}
		if err := writeOwn(a.unitFile(), a.Unit()); err != nil {
			return err
		}
		if err := a.Systemctl("daemon-reload"); err != nil {
			return err
		}
		if err := a.Systemctl("enable", UnitName); err != nil {
			return err
		}
		// One way to start it: an entry from before systemd took over goes
		if err := os.Remove(a.desktopFile()); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
}

// Start starts the program now the way the system starts it, so the
// system starts it again when it dies; false where nothing does that (the
// XDG entry, Windows' Run key), and the caller starts it.
func (a *Autostart) Start() (bool, error) {
	switch {
	case a.GOOS == "darwin" && a.Launchctl != nil:
		// Loaded afresh, so launchd runs the program the agent names now (RunAtLoad starts it)
		domain := fmt.Sprintf("gui/%d", os.Getuid())
		_ = a.Launchctl("bootout", domain+"/"+AutostartName)
		return true, a.Launchctl("bootstrap", domain, a.plistFile())
	case a.GOOS == "linux" && a.Systemctl != nil:
		return true, a.Systemctl("restart", UnitName)
	}
	return false, nil
}

// Disable stops starting the program at sign-in.
func (a *Autostart) Disable() error {
	switch a.GOOS {
	case "windows":
		if a.RunKey == nil {
			return nil
		}
		return a.RunKey.Delete("NeoPBX Fax")
	case "darwin":
		// The file first: the program at sign-in may be the one asking, and launchd ends it at bootout
		if err := os.Remove(a.plistFile()); err != nil && !os.IsNotExist(err) {
			return err
		}
		if a.Launchctl != nil {
			_ = a.Launchctl("bootout", fmt.Sprintf("gui/%d/%s", os.Getuid(), AutostartName))
		}
		return nil
	default:
		if a.Systemctl != nil {
			_ = a.Systemctl("disable", UnitName)
		}
		for _, f := range []string{a.desktopFile(), a.unitFile()} {
			if err := os.Remove(f); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
		// Stopped last: the program at sign-in may be the one asking, and systemd ends it here
		if a.Systemctl != nil {
			_ = a.Systemctl("daemon-reload")
			_ = a.Systemctl("stop", UnitName)
		}
		return nil
	}
}

// Enabled reports whether the program starts at sign-in.
func (a *Autostart) Enabled() bool {
	switch a.GOOS {
	case "windows":
		return false
	case "darwin":
		_, err := os.Stat(a.plistFile())
		return err == nil
	default:
		for _, f := range []string{a.desktopFile(), a.unitFile()} {
			if _, err := os.Stat(f); err == nil {
				return true
			}
		}
		return false
	}
}

func writeOwn(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(content), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
