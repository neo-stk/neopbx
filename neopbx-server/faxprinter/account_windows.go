//go:build windows

package faxprinter

import (
	"errors"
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

// MayChange reports whether this program may write and delete in path. A
// program without the administrators' rights may: it reaches only what its
// account may change anyway. One with them only inside the running
// account's own profile or AppData folders, with every folder from the top
// of the drive down a plain folder, each opened without following a link.
// So an administrator's program writes and deletes nothing in another
// account's folders, whoever owns them, and follows no link anybody put on
// the way; that account's own app keeps its printer's state.
func MayChange(path string) bool {
	if !runsElevated() {
		return true
	}
	var roots []string
	for _, id := range []*windows.KNOWNFOLDERID{windows.FOLDERID_Profile, windows.FOLDERID_RoamingAppData, windows.FOLDERID_LocalAppData} {
		if p, err := windows.KnownFolderPath(id, 0); err == nil && p != "" {
			if final, ok := finalPath(p, true); ok {
				roots = append(roots, final)
			}
		}
	}
	return placeIsOwn(path, roots, func(p string) (string, bool, bool) {
		h, err := openFolder(p, false)
		if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
			return "", false, false
		}
		if err != nil {
			return "", true, false
		}
		defer windows.CloseHandle(h)
		var info windows.ByHandleFileInformation
		if windows.GetFileInformationByHandle(h, &info) != nil ||
			info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 || info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
			return "", true, false
		}
		final, ok := handlePath(h)
		return final, true, ok
	})
}

// openFolder opens a folder to read its attributes and path, following a
// link only when asked.
func openFolder(path string, follow bool) (windows.Handle, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	flags := uint32(windows.FILE_FLAG_BACKUP_SEMANTICS)
	if !follow {
		flags |= windows.FILE_FLAG_OPEN_REPARSE_POINT
	}
	return windows.CreateFile(p, windows.FILE_READ_ATTRIBUTES, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, flags, 0)
}

// finalPath is a folder's full path as the system has it.
func finalPath(path string, follow bool) (string, bool) {
	h, err := openFolder(path, follow)
	if err != nil {
		return "", false
	}
	defer windows.CloseHandle(h)
	return handlePath(h)
}

func handlePath(h windows.Handle) (string, bool) {
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n, err := windows.GetFinalPathNameByHandle(h, &buf[0], uint32(len(buf)), 0) // FILE_NAME_NORMALIZED, VOLUME_NAME_DOS
	if err != nil || n == 0 || int(n) >= len(buf) {
		return "", false
	}
	p := windows.UTF16ToString(buf[:n])
	switch {
	case strings.HasPrefix(p, `\\?\UNC\`):
		p = `\\` + p[len(`\\?\UNC\`):]
	case strings.HasPrefix(p, `\\?\`):
		p = p[len(`\\?\`):]
	}
	return p, true
}
