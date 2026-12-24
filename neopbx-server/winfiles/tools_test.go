package winfiles

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Windows' command-line tools: antivirus programs watch who starts them, and an app that does can be
// taken for a harmful one and removed (#3060).
var toolRE = regexp.MustCompile(`(?i)\b(powershell|pwsh|csc|certutil|rundll32|whoami|schtasks|bitsadmin|mshta|wscript|cscript|(cmd|sc|reg|net|icacls|taskkill|explorer)\.exe)\b`)

// Nothing of the desktop app's own starts one: not the app, not its helper, not the installers.
func TestNoPartOfTheDesktopAppStartsWindowsTools(t *testing.T) {
	mobile := filepath.Join("..", "..", "apps", "mobile")
	seen := 0
	for _, root := range []string{
		filepath.Join("..", "faxprinter"), filepath.Join("..", "cmd", "neopbx-fax-printer"), ".",
		filepath.Join(mobile, "lib"), filepath.Join(mobile, "windows", "runner"), filepath.Join(mobile, "windows", "packaging"),
	} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			switch {
			case d.IsDir() || strings.HasSuffix(path, "_test.go") || strings.Contains(path, "l10n"):
				return nil
			case !strings.Contains(".go.dart.cpp.h.nsi.wxs", filepath.Ext(path)) || filepath.Ext(path) == "":
				return nil
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			seen++
			for i, line := range strings.Split(string(b), "\n") {
				code := strings.TrimSpace(line)
				if strings.HasPrefix(code, "//") || strings.HasPrefix(code, ";") || strings.HasPrefix(code, "*") {
					continue
				}
				if tool := toolRE.FindString(code); tool != "" {
					t.Errorf("%s:%d names %s: %s", path, i+1, tool, code)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if seen < 100 {
		t.Fatalf("only %d files looked at", seen)
	}
}

// Both Windows uninstallers take the fax printer out with the printouts it holds: without --discard the program
// at sign-in stays with them, and with it the app's folder, the start entry and the printer.
func TestBothUninstallersTakeAPrinterWithPrintouts(t *testing.T) {
	for _, name := range []string{"neopbx.nsi", "neopbx.wxs"} {
		b, err := os.ReadFile(filepath.Join("..", "..", "apps", "mobile", "windows", "packaging", name))
		if err != nil {
			t.Fatal(err)
		}
		if !regexp.MustCompile(`neopbx-fax-printer\.exe(&quot;|") remove --discard --dir `).Match(b) {
			t.Errorf("%s does not remove the fax printer with --discard", name)
		}
	}
}
