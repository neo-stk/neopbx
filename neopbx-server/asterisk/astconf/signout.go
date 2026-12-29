package astconf

import (
	"bytes"
	"errors"
	"io/fs"
	"path/filepath"
	"regexp"
)

var (
	sectionStart = regexp.MustCompile(`(?m)^\[`)
	registration = regexp.MustCompile(`(?m)^type = registration$`)
)

// WithoutRegistrations is a written pjsip_trunks.conf without the sections by
// which its lines sign in at their providers.
func WithoutRegistrations(data []byte) []byte {
	starts := sectionStart.FindAllIndex(data, -1)
	if len(starts) == 0 {
		return data
	}
	out := append([]byte{}, data[:starts[0][0]]...)
	for i, at := range starts {
		end := len(data)
		if i+1 < len(starts) {
			end = starts[i+1][0]
		}
		if part := data[at[0]:end]; !registration.Match(part) {
			out = append(out, part...)
		}
	}
	return out
}

// SignLinesOut takes the sign-ins of the lines out of the configuration in dir
// and leaves the rest as it is: the lines still carry the calls Asterisk's
// failsafe sends to them. there says whether dir has lines at all. The next
// Apply writes the sign-ins back. Since when a line runs on its second server
// goes too (SecondServersSince): that is from this server's last time as the
// active one, and after a takeover the line begins at its first server.
func SignLinesOut(dir string) (there bool, err error) {
	return signLinesOut(osFS{}, dir)
}

func signLinesOut(fsys fileSystem, dir string) (there bool, err error) {
	path := filepath.Join(dir, FilePJSIPTrunks)
	data, err := fsys.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	out := WithoutRegistrations(data)
	if bytes.Equal(out, data) {
		return true, nil
	}
	tmp := path + tmpSuffix
	if err := fsys.Remove(tmp); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return true, err
	}
	if err := fsys.WriteFileSync(tmp, out, FilePerm); err != nil {
		_ = fsys.Remove(tmp)
		return true, err
	}
	if err := fsys.Rename(tmp, path); err != nil {
		_ = fsys.Remove(tmp)
		return true, err
	}
	return true, fsys.SyncDir(dir)
}
