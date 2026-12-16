//go:build windows

package faxprinter

import (
	"fmt"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// AccountSID is a Windows account's security identifier.
func AccountSID(name string) (string, error) {
	sid, _, _, err := windows.LookupSID("", name)
	if err != nil {
		return "", fmt.Errorf("faxprinter: the account %q: %w", name, err)
	}
	return sid.String(), nil
}

// RoamingRedirected reports whether the account's roaming AppData is not
// in its profile on this computer (folder redirection to a share): the
// account's own only, as only its own known folders say so.
func RoamingRedirected(sid string) bool {
	if sid != "" && sid != WindowsSID() {
		return false
	}
	roaming, err := windows.KnownFolderPath(windows.FOLDERID_RoamingAppData, 0)
	if err != nil || roaming == "" {
		return false
	}
	profile, err := windows.KnownFolderPath(windows.FOLDERID_Profile, 0)
	if err != nil || profile == "" {
		return false
	}
	return !strings.EqualFold(filepath.Clean(roaming), filepath.Join(profile, "AppData", "Roaming"))
}

// AccountAppData is an account's roaming AppData folder and the local
// AppData folder in its profile: the account's own roaming one from the
// system's known folders (also a redirected one, where the app keeps its
// data), another account's from its profile in the machine's registry.
// The local one is always the profile's own AppData\Local, the folder the
// elevated step takes from the profile, also where the system's known
// folder for it was moved elsewhere (#1765).
func AccountAppData(sid string) (roaming, local string) {
	if sid == "" || sid == WindowsSID() {
		roaming, _ = windows.KnownFolderPath(windows.FOLDERID_RoamingAppData, 0)
		if profile, err := windows.KnownFolderPath(windows.FOLDERID_Profile, 0); err == nil && profile != "" {
			local = filepath.Join(profile, "AppData", "Local")
		}
		return roaming, local
	}
	if !sidRE.MatchString(sid) {
		return "", ""
	}
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows NT\CurrentVersion\ProfileList\`+sid, registry.QUERY_VALUE)
	if err != nil {
		return "", ""
	}
	defer k.Close()
	profile, _, err := k.GetStringValue("ProfileImagePath")
	if err != nil || profile == "" {
		return "", ""
	}
	// As the administrator's step reads it: no variable but %SystemDrive%, from Windows' own folder
	if profile, err = expandProfile(profile); err != nil {
		return "", ""
	}
	return filepath.Join(profile, "AppData", "Roaming"), filepath.Join(profile, "AppData", "Local")
}
