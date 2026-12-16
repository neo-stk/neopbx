package main

import (
	"path/filepath"
	"slices"
	"testing"
)

// A raised program checks every folder it changes: on Windows also the
// spool and taken folders in the local AppData, which a link there could
// lead elsewhere.
func TestTheLocalSpoolFoldersAreCheckedWithThePrinterFolder(t *testing.T) {
	profile := filepath.Join(t.TempDir(), "Users", "admin")
	roaming := filepath.Join(profile, "AppData", "Roaming")
	local := filepath.Join(profile, "AppData", "Local")
	dir := filepath.Join(roaming, "NeoPBX", "fax-printer")
	localSpool := filepath.Join(local, "NeoPBX", "fax-printer", "spool")
	localTaken := filepath.Join(local, "NeoPBX", "fax-printer", "taken")

	paths := changePaths(dir, true, roaming, local)
	for _, want := range []string{dir, localSpool, localTaken} {
		if !slices.Contains(paths, want) {
			t.Errorf("%s is not checked: %q", want, paths)
		}
	}
	// A link at the local folder alone refuses the change
	for _, refused := range []string{localSpool, localTaken} {
		if allMayChange(paths, func(p string) bool { return p != refused }) {
			t.Errorf("changed with %s refused", refused)
		}
	}
	if !allMayChange(paths, func(string) bool { return true }) {
		t.Error("refused with every folder fine")
	}
	// Elsewhere only the folder itself
	if got := changePaths(dir, false, "", ""); !slices.Equal(got, []string{dir}) {
		t.Errorf("not Windows: %q", got)
	}
}
