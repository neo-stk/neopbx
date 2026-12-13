package faxprinter

import (
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Autostart starts the printer program at the account's sign-in (P94), so
// a printout while the app is closed opens the app: an XDG autostart entry
// on Linux, a launchd agent on macOS, a value of the account's Run key on
// Windows. It runs as the account, never elevated, and goes with the
// printer (turning it off, signing out of every phone system, uninstalling).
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

func (a *Autostart) plistFile() string {
	return filepath.Join(a.Home, "Library", "LaunchAgents", AutostartName+".plist")
}

// desktopQuote quotes an argument of a desktop entry's Exec key: the
// string's own escapes apply first, then the quoting, so a backslash is
// four and ", ` and $ take two (Desktop Entry Specification, Exec key).
func desktopQuote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\\\`, `"`, `\\"`, "`", "\\\\`", `$`, `\\$`).Replace(s) + `"`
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
		if err := writeOwn(a.plistFile(), a.Plist()); err != nil {
			return err
		}
		if a.Launchctl != nil {
			// Loaded for this session too; an agent loaded already stays as it is
			_ = a.Launchctl("bootstrap", fmt.Sprintf("gui/%d", os.Getuid()), a.plistFile())
		}
		return nil
	default:
		return writeOwn(a.desktopFile(), a.DesktopEntry())
	}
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
		if a.Launchctl != nil {
			_ = a.Launchctl("bootout", fmt.Sprintf("gui/%d/%s", os.Getuid(), AutostartName))
		}
		if err := os.Remove(a.plistFile()); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	default:
		if err := os.Remove(a.desktopFile()); err != nil && !os.IsNotExist(err) {
			return err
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
		_, err := os.Stat(a.desktopFile())
		return err == nil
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
