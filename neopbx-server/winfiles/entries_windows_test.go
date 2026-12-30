package winfiles

import (
	"testing"

	"golang.org/x/sys/windows/registry"
)

func TestUninstallingTakesOutTheAppsOwnEntriesOnly(t *testing.T) {
	const root, app = `Software\NeoPBX entries test`, `C:\Program Files\NeoPBX\neopbx.exe`
	t.Cleanup(func() { _ = dropKey(root) })
	write := func(key, name, value string) {
		t.Helper()
		k, _, err := registry.CreateKey(registry.CURRENT_USER, root+`\`+key, registry.SET_VALUE)
		if err != nil {
			t.Fatal(err)
		}
		defer k.Close()
		if err := k.SetStringValue(name, value); err != nil {
			t.Fatal(err)
		}
	}
	const run = `Microsoft\Windows\CurrentVersion\Run`
	write(`Classes\tel\shell\open\command`, "", `"c:\program files\neopbx\NeoPBX.exe" "%1"`)
	write(`Classes\sip\shell\open\command`, "", `"C:\Other\phone.exe" "%1"`)
	write(run, "NeoPBX", `"`+app+`" --hidden`)
	write(run, "Other", `"C:\Other\phone.exe"`)
	const named = `Classes\AppUserModelId\org.neopbx.app`
	write(named, "IconUri", `C:\Program Files\NeoPBX\data\neopbx.ico`)
	if err := dropEntries(root, app); err != nil {
		t.Fatal(err)
	}
	if k, err := registry.OpenKey(registry.CURRENT_USER, root+`\Classes\tel`, registry.QUERY_VALUE); err == nil {
		_ = k.Close()
		t.Error("the app's phone links stayed")
	}
	if starts(root+`\`+named, "IconUri", "neopbx.ico") {
		t.Error("the app's name for notifications stayed")
	}
	if !starts(root+`\Classes\sip\shell\open\command`, "", "phone.exe") {
		t.Error("another program's links went")
	}
	if starts(root+`\`+run, "NeoPBX", app) || !starts(root+`\`+run, "Other", "phone.exe") {
		t.Error("the start at sign-in: the app's goes, another program's stays")
	}
}
