package faxprinter

import (
	"path/filepath"
	"strings"
)

// placeLook tells about one folder on a path, opened without following a
// link: whether it is there, whether it is a plain folder (no link,
// junction or other reparse point) and its full path as the system has it
// (long names, the volume's own spelling).
type placeLook func(path string) (final string, exists, plain bool)

// placeIsOwn reports whether path is inside one of the roots (the running
// account's profile and AppData folders, as full paths) with every folder
// from the top of the volume down a plain folder. A part of the path that is
// not there yet is fine below a root: the program makes it under plain
// folders. Above or at a root nothing may be missing.
func placeIsOwn(path string, roots []string, look placeLook) bool {
	var chain []string
	for p := filepath.Clean(path); ; p = filepath.Dir(p) {
		chain = append(chain, p)
		if filepath.Dir(p) == p {
			break
		}
	}
	below, prev := false, ""
	for i := len(chain) - 1; i >= 0; i-- {
		final, exists, plain := look(chain[i])
		if !exists {
			return below
		}
		if !plain {
			return false
		}
		// Each folder's own path is its parent's, as opened a moment before: nothing was swapped on the way
		if prev != "" && !strings.EqualFold(filepath.Dir(filepath.Clean(final)), filepath.Clean(prev)) {
			return false
		}
		prev = final
		for _, r := range roots {
			if r != "" && strings.EqualFold(filepath.Clean(final), filepath.Clean(r)) {
				below = true
			}
		}
	}
	return below
}
