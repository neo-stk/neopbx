// Package winfiles holds the desktop app's checks of files and folders on Windows, which its helper
// program does for it: the log folder only the account can read, and the policy file only an
// administrator can have written.
package winfiles

import "slices"

// The access rights that count, as Windows numbers them for files and folders.
const (
	rightWriteData       = 0x2
	rightAppendData      = 0x4
	rightWriteExtended   = 0x10
	rightDeleteChild     = 0x40
	rightWriteAttributes = 0x100
	rightDelete          = 0x10000
	rightWriteList       = 0x40000
	rightTakeOwnership   = 0x80000
	rightGenericAll      = 0x10000000
	rightGenericWrite    = 0x40000000
	rightsAll            = 0x1F01FF

	fileChanges = rightWriteData | rightAppendData | rightWriteAttributes | rightWriteExtended | rightDelete |
		rightWriteList | rightTakeOwnership | rightGenericAll | rightGenericWrite
	// Adding files to a folder is fine: it is how ProgramData's folders are
	folderChanges = rightDeleteChild | rightDelete | rightWriteList | rightTakeOwnership | rightGenericAll
)

// The entry types and flags of an access list.
const (
	entryAllow       = 0
	entryDeny        = 1
	entryInheritOnly = 0x8
)

// entry is one entry of an access list.
type entry struct {
	kind, flags byte
	rights      uint32
	sid         string
}

// access is who owns a file or folder and what its access list says. open: it has no list, which
// lets everybody do everything.
type access struct {
	owner     string
	protected bool
	open      bool
	entries   []entry
}

// administratorsOnly reports why somebody the computer's administrators do not control could change a
// file or a folder: "" when nobody can.
func administratorsOnly(a access, folder bool, trusted []string) string {
	if !slices.Contains(trusted, a.owner) {
		return "file_owner"
	}
	if a.open {
		return "file_writable"
	}
	changes := uint32(fileChanges)
	if folder {
		changes = folderChanges
	}
	for _, e := range a.entries {
		if e.kind == entryDeny || e.flags&entryInheritOnly != 0 || slices.Contains(trusted, e.sid) {
			continue
		}
		// An entry of a kind this does not read (a condition, an object's) counts as a change
		if e.kind != entryAllow || e.rights&changes != 0 {
			return "file_writable"
		}
	}
	return ""
}

// onlyMine reports why a file or folder is not the account's alone: "" when the account owns it and
// its full control is the list's one entry.
func onlyMine(a access, me string, protected bool) string {
	switch {
	case a.protected != protected:
		return "acl_inherited"
	case a.owner != me:
		return "acl_owner"
	case a.open || len(a.entries) != 1:
		return "acl_others"
	}
	if e := a.entries[0]; e.kind != entryAllow || e.sid != me || e.rights&rightsAll != rightsAll {
		return "acl_others"
	}
	return ""
}

// othersMayAdd reports whether somebody other than the administrators could put a file into a folder.
func othersMayAdd(a access, trusted []string) bool {
	if a.open || !slices.Contains(trusted, a.owner) {
		return true
	}
	for _, e := range a.entries {
		if e.kind == entryDeny || e.flags&entryInheritOnly != 0 || slices.Contains(trusted, e.sid) {
			continue
		}
		if e.kind != entryAllow || e.rights&(rightWriteData|folderChanges|rightGenericWrite) != 0 {
			return true
		}
	}
	return false
}
