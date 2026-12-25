//go:build windows

package winfiles

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	procSetFileSecurity = windows.NewLazySystemDLL("advapi32.dll").NewProc("SetFileSecurityW")
	procGroupMembers    = windows.NewLazySystemDLL("netapi32.dll").NewProc("NetLocalGroupGetMembers")
)

const (
	sidAdministrators   = "S-1-5-32-544"
	sidSystem           = "S-1-5-18"
	sidTrustedInstaller = "S-1-5-80-956008885-3418522649-1831038044-1853292631-2271478464"
)

// A file somebody has open for themselves is tried again this often, with this pause.
const (
	sharingTries = 5
	sharingPause = 100 * time.Millisecond
)

// readAccess reads who owns a path and its access list.
func readAccess(path string) (access, error) {
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return access{}, err
	}
	return accessOf(sd)
}

// handleAccess is readAccess of what a handle has open.
func handleAccess(h windows.Handle) (access, error) {
	sd, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return access{}, err
	}
	return accessOf(sd)
}

func accessOf(sd *windows.SECURITY_DESCRIPTOR) (access, error) {
	owner, _, err := sd.Owner()
	if err != nil {
		return access{}, err
	}
	control, _, err := sd.Control()
	if err != nil {
		return access{}, err
	}
	a := access{owner: owner.String(), protected: control&windows.SE_DACL_PROTECTED != 0}
	list, _, err := sd.DACL()
	if errors.Is(err, windows.ERROR_OBJECT_NOT_FOUND) || err == nil && list == nil {
		a.open = true
		return a, nil
	}
	if err != nil {
		return access{}, err
	}
	for i := range uint32(list.AceCount) {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(list, i, &ace); err != nil {
			return access{}, err
		}
		e := entry{kind: ace.Header.AceType, flags: ace.Header.AceFlags, rights: uint32(ace.Mask)}
		// Only the two plain kinds have the account right after the rights
		if e.kind == entryAllow || e.kind == entryDeny {
			e.sid = (*windows.SID)(unsafe.Pointer(&ace.SidStart)).String()
		}
		a.entries = append(a.entries, e)
	}
	return a, nil
}

// redirect tells a plain file or folder from a link, a junction or any other redirection; a cloud
// file's placeholder is plain.
func redirect(path string) (link, folder bool, err error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return false, false, err
	}
	var d windows.Win32finddata
	h, err := windows.FindFirstFile(name, &d)
	if err != nil {
		return false, false, err
	}
	_ = windows.FindClose(h)
	link = d.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 && d.Reserved0&0xFFFF0FFF != 0x9000001A
	return link, d.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0, nil
}

func me() (*windows.SID, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	return user.User.Sid, nil
}

func own(path string, sid *windows.SID) error {
	a, err := readAccess(path)
	if err != nil || a.owner == sid.String() {
		return err
	}
	return windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION, sid, nil, nil, nil)
}

// OwnerOnly makes the log's folder the account's alone, and the log's own files in it, and checks
// both after: "" when they are, else a code. The folder's list is written on the folder only, not
// passed on to what is in it; each file takes the folder's.
func OwnerOnly(dir string, files []string) string {
	sid, err := me()
	if err != nil {
		return "acl_error"
	}
	link, folder, err := redirect(dir)
	switch {
	case err != nil:
		return "acl_error"
	case link:
		return "folder_link"
	case !folder:
		return "folder_not_made"
	}
	if err := own(dir, sid); err != nil {
		return "acl_error"
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;" + sid.String() + ")")
	if err != nil {
		return "acl_error"
	}
	name, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return "acl_error"
	}
	const protectedList = windows.DACL_SECURITY_INFORMATION | windows.PROTECTED_DACL_SECURITY_INFORMATION
	if r, _, _ := procSetFileSecurity.Call(uintptr(unsafe.Pointer(name)), uintptr(uint32(protectedList)), uintptr(unsafe.Pointer(sd))); r == 0 {
		return "acl_error"
	}
	if a, err := readAccess(dir); err != nil {
		return "acl_error"
	} else if why := onlyMine(a, sid.String(), true); why != "" {
		return why
	}
	empty, err := windows.SecurityDescriptorFromString("D:")
	if err != nil {
		return "acl_error"
	}
	none, _, err := empty.DACL()
	if err != nil || none == nil {
		return "acl_error"
	}
	for _, path := range files {
		link, folder, err := redirect(path)
		if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
			continue
		}
		if err != nil {
			return "acl_error"
		}
		if link || folder {
			return "file_not_plain"
		}
		if err := own(path, sid); err != nil {
			return "acl_error"
		}
		if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
			windows.DACL_SECURITY_INFORMATION|windows.UNPROTECTED_DACL_SECURITY_INFORMATION, nil, nil, none, nil); err != nil {
			return "acl_error"
		}
		if a, err := readAccess(path); err != nil {
			return "acl_error"
		} else if why := onlyMine(a, sid.String(), false); why != "" {
			return why
		}
	}
	return ""
}

// administrators are the direct members of the computer's Administrators group: no names, no network.
func administrators() []string {
	group, err := windows.StringToSid(sidAdministrators)
	if err != nil {
		return nil
	}
	name, _, _, err := group.LookupAccount("")
	if err != nil {
		return nil
	}
	text, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil
	}
	var buf *byte
	var read, total uint32
	r, _, _ := procGroupMembers.Call(0, uintptr(unsafe.Pointer(text)), 0, uintptr(unsafe.Pointer(&buf)),
		uintptr(^uint32(0)), uintptr(unsafe.Pointer(&read)), uintptr(unsafe.Pointer(&total)), 0)
	if r != 0 || buf == nil {
		return nil
	}
	defer func() { _ = windows.NetApiBufferFree(buf) }()
	var out []string
	for _, sid := range unsafe.Slice((**windows.SID)(unsafe.Pointer(buf)), read) {
		out = append(out, sid.String())
	}
	return out
}

// Administrator reports whether the account is one of the computer's administrators, also one whose
// rights wait behind Windows' prompt.
func Administrator() bool {
	groups, err := windows.GetCurrentProcessToken().GetTokenGroups()
	if err != nil {
		return false
	}
	return slices.ContainsFunc(groups.AllGroups(), func(g windows.SIDAndAttributes) bool { return g.Sid.String() == sidAdministrators })
}

// ReadPolicy reads the policy file in ProgramData when only an administrator can have written it, no
// larger than most. The answer is "" and the file, "none" without one, or why it is not used:
// file_owner, file_writable and file_link say that it is not an administrator's, everything else that
// an administrator's could not be read.
func ReadPolicy(most int) (string, []byte) {
	root, err := windows.KnownFolderPath(windows.FOLDERID_ProgramData, 0)
	if err != nil || root == "" {
		return "file_unreadable", nil
	}
	return readPolicy(root, filepath.Join(root, "NeoPBX", "policy.json"), most)
}

// readPolicy is ReadPolicy for a file at path, with the folders checked up to root.
func readPolicy(root, path string, most int) (string, []byte) {
	trusted := append([]string{sidAdministrators, sidSystem, sidTrustedInstaller}, administrators()...)
	// Nobody may write, delete or rename it while this handle is open, and everything is read through it
	h, err := openAt(path, windows.GENERIC_READ, windows.FILE_SHARE_READ)
	for i := 1; errors.Is(err, windows.ERROR_SHARING_VIOLATION) && i < sharingTries; i++ {
		time.Sleep(sharingPause)
		h, err = openAt(path, windows.GENERIC_READ, windows.FILE_SHARE_READ)
	}
	if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
		return "none", nil
	}
	if err != nil {
		return whoseUnread(root, path, trusted), nil
	}
	f := os.NewFile(uintptr(h), path)
	defer f.Close()
	if why := handleProblem(h, false, trusted); why != "" {
		return why, nil
	}
	if why := foldersProblem(root, path, trusted); why != "" {
		return why, nil
	}
	b, err := io.ReadAll(io.LimitReader(f, int64(most)+1))
	switch {
	case err != nil:
		return "file_unreadable", nil
	case len(b) > most:
		return "file_too_large", nil
	}
	return "", b
}

// whoseUnread judges a policy file that cannot be opened for reading: anybody may make a folder in
// ProgramData, put a file there and keep the others from reading it. Such a file counts for nothing.
// Only one that nobody but an administrator can have put there is an administrator's that cannot be read.
func whoseUnread(root, path string, trusted []string) string {
	// Who owns it can be read also while somebody has it open for themselves
	if h, err := openAt(path, windows.READ_CONTROL|windows.FILE_READ_ATTRIBUTES, shareAll); err == nil {
		why := handleProblem(h, false, trusted)
		_ = windows.CloseHandle(h)
		if why == "" {
			why = foldersProblem(root, path, trusted)
		}
		if why == "" {
			why = "file_unreadable"
		}
		return why
	}
	if why := foldersProblem(root, path, trusted); why != "" {
		return why
	}
	h, err := openFolder(filepath.Dir(path))
	if err != nil {
		return "file_owner"
	}
	defer func() { _ = windows.CloseHandle(h) }()
	if a, err := handleAccess(h); err != nil || othersMayAdd(a, trusted) {
		return "file_owner"
	}
	return "file_unreadable"
}

const shareAll = windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE

// openAt opens a file itself, never what a link names.
func openAt(path string, rights, share uint32) (windows.Handle, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	return windows.CreateFile(name, rights, share, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
}

// openFolder is openAt for a folder, which Windows opens only with the backup flag. Files are
// opened without it, so that their access list counts whatever rights the account holds.
func openFolder(path string) (windows.Handle, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	return windows.CreateFile(name, windows.READ_CONTROL|windows.FILE_READ_ATTRIBUTES, shareAll, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
}

// handleProblem reports why what a handle has open is not an administrator's alone: "" when it is.
func handleProblem(h windows.Handle, folder bool, trusted []string) string {
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return "file_unreadable"
	}
	isFolder := info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0
	// A second name of a file could be in a folder anybody may change
	if info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 || isFolder != folder || !folder && info.NumberOfLinks != 1 {
		return "file_link"
	}
	a, err := handleAccess(h)
	if err != nil {
		return "file_unreadable"
	}
	return administratorsOnly(a, folder, trusted)
}

// foldersProblem checks the folders above a file up to, not including, root. One whose rights cannot
// be read is somebody else's: an administrator's lets everybody read them.
func foldersProblem(root, path string, trusted []string) string {
	for p := filepath.Dir(path); !strings.EqualFold(p, root); p = filepath.Dir(p) {
		if p == filepath.Dir(p) {
			return "file_unreadable"
		}
		h, err := openFolder(p)
		if err != nil {
			return "file_owner"
		}
		why := handleProblem(h, true, trusted)
		_ = windows.CloseHandle(h)
		if why != "" {
			return why
		}
	}
	return ""
}
