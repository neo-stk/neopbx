package faxprinter

import (
	"path/filepath"
	"testing"
)

// folders is a computer's folders for placeIsOwn: a path as given, its full
// path, and whether it is a link.
type folders map[string]struct {
	final string
	link  bool
}

func (f folders) look(p string) (string, bool, bool) {
	e, ok := f[filepath.Clean(p)]
	if !ok {
		return "", false, false
	}
	final := e.final
	if final == "" {
		final = p
	}
	return final, true, !e.link
}

func TestAFolderIsTheProgramsToChangeOnlyInsideItsOwnAccountsFoldersWithNoLinkOnTheWay(t *testing.T) {
	j := filepath.Join
	root := string(filepath.Separator)
	users := j(root, "Users")
	admin := j(users, "admin")
	bob := j(users, "bob")
	adminRoaming := j(admin, "AppData", "Roaming")
	bobRoaming := j(bob, "AppData", "Roaming")
	plain := func(paths ...string) folders {
		f := folders{}
		for _, p := range paths {
			f[p] = struct {
				final string
				link  bool
			}{}
		}
		return f
	}
	chain := func(to string) []string {
		var out []string
		for p := to; ; p = filepath.Dir(p) {
			out = append(out, p)
			if filepath.Dir(p) == p {
				return out
			}
		}
	}
	roots := []string{admin, adminRoaming}
	own := j(adminRoaming, "NeoPBX", "fax-printer")
	other := j(bobRoaming, "NeoPBX", "fax-printer")

	cases := []struct {
		name string
		fs   folders
		path string
		want bool
	}{
		{"its own folder, every folder plain", plain(chain(own)...), own, true},
		{"its own folder not made yet", plain(chain(adminRoaming)...), own, true},
		{"another account's folder", plain(chain(other)...), other, false},
		{"another account's folder not made yet", plain(chain(bobRoaming)...), other, false},
		{"its own folder through a link in a parent", func() folders {
			f := plain(chain(own)...)
			f[j(adminRoaming, "NeoPBX")] = struct {
				final string
				link  bool
			}{link: true}
			return f
		}(), own, false},
		{"its own folder through a link above its profile", func() folders {
			f := plain(chain(own)...)
			f[users] = struct {
				final string
				link  bool
			}{link: true}
			return f
		}(), own, false},
		{"its own folder that is a link", func() folders {
			f := plain(chain(own)...)
			f[own] = struct {
				final string
				link  bool
			}{link: true}
			return f
		}(), own, false},
		{"its own folder under a short name", func() folders {
			short := j(users, "ADMIN~1")
			f := plain(chain(own)...)
			f[short] = struct {
				final string
				link  bool
			}{final: admin}
			for _, p := range []string{j(short, "AppData"), j(short, "AppData", "Roaming"), j(short, "AppData", "Roaming", "NeoPBX"), j(short, "AppData", "Roaming", "NeoPBX", "fax-printer")} {
				rel, _ := filepath.Rel(short, p)
				f[p] = struct {
					final string
					link  bool
				}{final: j(admin, rel)}
			}
			return f
		}(), j(users, "ADMIN~1", "AppData", "Roaming", "NeoPBX", "fax-printer"), true},
		{"an account whose name starts with the administrator's", plain(chain(j(users, "admin2", "AppData", "Roaming", "NeoPBX", "fax-printer"))...), j(users, "admin2", "AppData", "Roaming", "NeoPBX", "fax-printer"), false},
		{"a folder elsewhere on the computer", plain(chain(j(root, "ProgramData", "NeoPBX"))...), j(root, "ProgramData", "NeoPBX"), false},
	}
	for _, c := range cases {
		if got := placeIsOwn(c.path, roots, c.fs.look); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	// Without its roots the program changes nothing
	if placeIsOwn(own, nil, plain(chain(own)...).look) {
		t.Error("a folder counted as the program's own without any root")
	}
}

// A folder that another account swaps for a junction between two looks of
// the check is not the program's own: every folder is plain at the moment
// it is opened, but the one after the swap is no longer inside the one
// opened before it.
func TestAFolderSwappedForAJunctionBetweenTwoLooksIsNotTheProgramsOwn(t *testing.T) {
	j := filepath.Join
	root := string(filepath.Separator)
	admin := j(root, "Users", "admin")
	adminRoaming := j(admin, "AppData", "Roaming")
	swapped := j(root, "Users", "bob", "Desktop", "a")
	dir := j(swapped, "Roaming", "NeoPBX", "fax-printer")
	f := folders{}
	for p := dir; ; p = filepath.Dir(p) {
		f[p] = struct {
			final string
			link  bool
		}{}
		if filepath.Dir(p) == p {
			break
		}
	}
	// Opened after the swap, through the junction: each a plain folder in the administrator's profile
	for _, rel := range []string{"Roaming", j("Roaming", "NeoPBX"), j("Roaming", "NeoPBX", "fax-printer")} {
		f[j(swapped, rel)] = struct {
			final string
			link  bool
		}{final: j(admin, "AppData", rel)}
	}
	if placeIsOwn(dir, []string{admin, adminRoaming}, f.look) {
		t.Errorf("%s counts as the program's own after a swap on the way", dir)
	}
}
