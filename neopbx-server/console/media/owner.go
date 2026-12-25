package media

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// The modes of the media folder's contents: Asterisk reads them through
// the group of the media folder (docs/prompts.md).
const (
	dirMode  = 0o750 | os.ModeSetgid
	fileMode = 0o640
)

// chmod is os.Chmod; a test stands in for the sandbox with it.
var chmod = os.Chmod

// repair gives every folder and file of the media folder that the server
// owns the folder's group and the modes Asterisk reads them with. A sound
// pack unpacked before #359, or a folder a restore or a hand made, can
// hold a folder of the server's own group with mode 0750, which Asterisk
// cannot list: music on hold then stays silent (#1885). It reports how
// many it put right and the first it could not.
func repair(dir string) (fixed int, err error) {
	top, err := os.Stat(dir)
	if err != nil {
		return 0, err
	}
	gid := int(top.Sys().(*syscall.Stat_t).Gid)
	me := os.Geteuid()
	walkErr := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&fs.ModeSymlink != 0 || path == dir {
			return nil
		}
		st, err := os.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) && strings.HasSuffix(path, remakeSuffix) {
			// Left by a start that was killed, and in its place by now
			return fs.SkipDir
		}
		if err != nil {
			return err
		}
		sys := st.Sys().(*syscall.Stat_t)
		if int(sys.Uid) != me {
			// Not the server's to change; MusicProblem names it when it
			// keeps Asterisk from the music
			return nil
		}
		want := os.FileMode(fileMode)
		if st.IsDir() {
			want = dirMode
		}
		changed := false
		if int(sys.Gid) != gid {
			if err := os.Lchown(path, -1, gid); err != nil {
				return fmt.Errorf("give %s the group %d: %w", path, gid, err)
			}
			changed = true
		}
		if have := st.Mode() & (fs.ModePerm | os.ModeSetgid); have != want {
			err := chmod(path, want)
			if errors.Is(err, fs.ErrPermission) && st.IsDir() {
				// The native server's sandbox (RestrictSUIDSGID) sets no
				// setgid, but a folder made below one that has it gets it
				if remake(path) == nil {
					fixed++
					return nil
				}
				// Asterisk reads the folder without it too; what is made in
				// it later gets its group at the next start
				want = dirMode.Perm()
				if err = nil; have != want {
					err = chmod(path, want)
				}
			}
			if err != nil {
				return err
			}
			changed = changed || have != want
		}
		if changed {
			fixed++
		}
		return nil
	})
	return fixed, walkErr
}

// remakeSuffix names the folder remake moves a folder's contents into.
const remakeSuffix = ".neopbx-group"

// remake puts a new folder in the place of dir, with all that is in it. Made
// below a folder that hands its group on (setgid), the new one does so too,
// which the sandbox lets nobody ask for. A start that ended in the middle left
// a part of the contents beside dir; they come along.
func remake(dir string) error {
	parent, err := os.Stat(filepath.Dir(dir))
	if err != nil {
		return err
	}
	if parent.Mode()&os.ModeSetgid == 0 {
		return fmt.Errorf("%s hands no group on", filepath.Dir(dir))
	}
	made := dir + remakeSuffix
	if _, err := os.Lstat(made); err == nil {
		if err := errors.Join(moveAll(made, dir), os.Remove(made)); err != nil {
			return err
		}
	}
	if err := os.Mkdir(made, dirMode.Perm()); err != nil {
		return err
	}
	err = moveAll(dir, made)
	if err == nil {
		// It takes the place of the folder that is empty now in one step
		// (os.Rename refuses a folder that is there)
		err = syscall.Rename(made, dir)
	}
	if err != nil {
		// As it was: a folder that is a disk of its own, for example
		if back := moveAll(made, dir); back != nil {
			return errors.Join(err, back)
		}
		_ = os.Remove(made)
	}
	return err
}

// moveAll moves everything in one folder to another.
func moveAll(from, to string) error {
	entries, err := os.ReadDir(from)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := os.Rename(filepath.Join(from, e.Name()), filepath.Join(to, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

// readable reports whether Asterisk, through the group gid, reads the
// file or lists the folder.
func readable(st fs.FileInfo, gid int) bool {
	need := fs.FileMode(0o004)
	if st.IsDir() {
		need = 0o005
	}
	perm := st.Mode().Perm()
	if perm&need == need {
		return true
	}
	return int(st.Sys().(*syscall.Stat_t).Gid) == gid && perm&(need<<3) == need<<3
}

// musicProblem names the first folder or file of the default music on
// hold that Asterisk cannot read through the media folder's group, "" when
// it reads them all.
func (s *Service) musicProblem() (string, error) {
	top, err := os.Stat(s.dir)
	if err != nil {
		return "", err
	}
	gid := int(top.Sys().(*syscall.Stat_t).Gid)
	music, err := filepath.EvalSymlinks(s.MusicOnHoldDir())
	if errors.Is(err, fs.ErrNotExist) {
		return s.MusicOnHoldDir(), nil
	}
	if err != nil {
		return "", err
	}
	// Every folder from the media folder down to the music, then the
	// music's files
	base, err := filepath.EvalSymlinks(s.dir)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(base, music)
	if err != nil {
		return "", err
	}
	path, steps := base, []string{base}
	for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
		if part == "." || part == "" {
			continue
		}
		path = filepath.Join(path, part)
		steps = append(steps, path)
	}
	for _, p := range steps {
		st, err := os.Stat(p)
		if err != nil {
			return p, nil
		}
		if !readable(st, gid) {
			return p, nil
		}
	}
	entries, err := os.ReadDir(music)
	if err != nil {
		return music, nil
	}
	files := 0
	for _, e := range entries {
		st, err := os.Stat(filepath.Join(music, e.Name()))
		if err != nil || st.IsDir() {
			continue
		}
		files++
		if !readable(st, gid) {
			return filepath.Join(music, e.Name()), nil
		}
	}
	if files == 0 {
		return music, nil
	}
	return "", nil
}
