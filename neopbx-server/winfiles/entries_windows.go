package winfiles

import (
	"errors"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// linkSchemes are the links the desktop app takes for the account (desktop_integration.dart).
var linkSchemes = []string{"neopbx", "org.neopbx.app", "neopbx-fax", "tel", "callto", "sip"}

// DropEntries takes out what the desktop app wrote for this account outside its own folders: its links, its
// start at sign-in and its name for notifications. Only entries that point to app or into its folder go;
// another phone program's stay.
func DropEntries(app string) error { return dropEntries(`Software`, app) }

func dropEntries(root, app string) error {
	var failed error
	for _, scheme := range linkSchemes {
		key := root + `\Classes\` + scheme
		if starts(key+`\shell\open\command`, "", app) {
			failed = errors.Join(failed, dropKey(key))
		}
	}
	run := root + `\Microsoft\Windows\CurrentVersion\Run`
	if starts(run, "NeoPBX", app) {
		k, err := registry.OpenKey(registry.CURRENT_USER, run, registry.SET_VALUE)
		if err == nil {
			err = k.DeleteValue("NeoPBX")
			_ = k.Close()
		}
		failed = errors.Join(failed, err)
	}
	if named := root + `\Classes\AppUserModelId\org.neopbx.app`; starts(named, "IconUri", filepath.Dir(app)+`\`) {
		failed = errors.Join(failed, dropKey(named))
	}
	return failed
}

func starts(key, value, app string) bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, key, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	command, _, err := k.GetStringValue(value)
	return err == nil && strings.Contains(strings.ToLower(command), strings.ToLower(app))
}

// dropKey deletes a key with everything under it.
func dropKey(key string) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, key, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return err
	}
	names, err := k.ReadSubKeyNames(-1)
	_ = k.Close()
	if err != nil {
		return err
	}
	for _, name := range names {
		if err := dropKey(key + `\` + name); err != nil {
			return err
		}
	}
	return registry.DeleteKey(registry.CURRENT_USER, key)
}
