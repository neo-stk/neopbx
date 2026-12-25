package media

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// twoGroups are two groups the test may give its files: the media
// folder's (Asterisk's) and another, as the server's own group.
func twoGroups(t *testing.T) (asterisk, server int) {
	t.Helper()
	groups, err := os.Getgroups()
	if err != nil || len(groups) < 2 {
		t.Skip("the test user needs two groups")
	}
	return groups[0], groups[1]
}

func group(t *testing.T, path string) int {
	t.Helper()
	st, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	return int(st.Sys().(*syscall.Stat_t).Gid)
}

// A pack unpacked as before #359: the music folder with the server's own
// group and mode 0750, under a media folder of Asterisk's group.
func brokenPack(t *testing.T, asterisk, server int) (dir, music string) {
	t.Helper()
	dir = t.TempDir()
	if err := os.Chown(dir, -1, asterisk); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, dirMode); err != nil {
		t.Fatal(err)
	}
	packDir := filepath.Join(dir, SoundsDir, "music-default-1")
	music = filepath.Join(packDir, "music")
	if err := os.MkdirAll(music, 0o750); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(dir, SoundsDir), packDir} {
		if err := os.Chown(p, -1, asterisk); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(p, dirMode); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chown(music, -1, server); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(music, 0o750); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(music, "calm.ulaw")
	if err := os.WriteFile(file, []byte("music"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chown(file, -1, server); err != nil {
		t.Fatal(err)
	}
	moh := filepath.Join(dir, MOHDir)
	if err := os.MkdirAll(moh, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Chown(moh, -1, asterisk); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("..", SoundsDir, "music-default-1", "music"), filepath.Join(moh, "default")); err != nil {
		t.Fatal(err)
	}
	return dir, music
}

// A start puts a pack's folder of the server's own group right: every
// folder and file the server owns gets the media folder's group and the
// modes Asterisk reads with, and the home page's check then finds nothing
// (#1885).
func TestAStartGivesAPacksFoldersAsterisksGroup(t *testing.T) {
	asterisk, server := twoGroups(t)
	dir, music := brokenPack(t, asterisk, server)
	s := &Service{dir: dir}
	if p, err := s.MusicProblem(); err != nil || p != music {
		t.Fatalf("before the start, the check names %q, %v; want the music folder", p, err)
	}

	fixed, err := repair(dir)
	if err != nil {
		t.Fatal(err)
	}
	if fixed != 2 {
		t.Errorf("put right %d folders and files, want the music folder and its file", fixed)
	}
	file := filepath.Join(music, "calm.ulaw")
	for _, p := range []string{music, file} {
		if g := group(t, p); g != asterisk {
			t.Errorf("%s has the group %d, want %d", p, g, asterisk)
		}
	}
	if st, _ := os.Stat(music); st.Mode()&(os.ModePerm|os.ModeSetgid) != dirMode {
		t.Errorf("the music folder's mode is %v", st.Mode())
	}
	if st, _ := os.Stat(file); st.Mode().Perm() != fileMode {
		t.Errorf("the file's mode is %v", st.Mode())
	}
	if p, err := s.MusicProblem(); err != nil || p != "" {
		t.Errorf("after the start the check names %q, %v", p, err)
	}
	// A second start has nothing to do
	if fixed, err := repair(dir); err != nil || fixed != 0 {
		t.Errorf("a second start put right %d, %v", fixed, err)
	}
}

// The home page's check names a file of the music Asterisk cannot read,
// and a music folder without files.
func TestTheMusicCheckNamesWhatAsteriskCannotRead(t *testing.T) {
	asterisk, server := twoGroups(t)
	dir, music := brokenPack(t, asterisk, server)
	if _, err := repair(dir); err != nil {
		t.Fatal(err)
	}
	s := &Service{dir: dir}
	file := filepath.Join(music, "calm.ulaw")
	if err := os.Chmod(file, 0o600); err != nil {
		t.Fatal(err)
	}
	if p, _ := s.MusicProblem(); p != file {
		t.Errorf("a file Asterisk cannot read: the check names %q", p)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if p, _ := s.MusicProblem(); p != music {
		t.Errorf("a music folder without files: the check names %q", p)
	}
}

// The native server's sandbox refuses to set the setgid bit. The folders a
// restore made without it hand Asterisk's group on again all the same, with all
// that is in them, also when the start before ended in the middle of it.
func TestTheMediaFolderHandsItsGroupOnWhereNoSetgidMayBeSet(t *testing.T) {
	asterisk, server := twoGroups(t)
	dir, music := brokenPack(t, asterisk, server)
	box := filepath.Join(dir, CustomDir, "7")
	greeting := filepath.Join(box, "greeting")
	if err := os.MkdirAll(greeting, 0o700); err != nil {
		t.Fatal(err)
	}
	sound, moved := filepath.Join(greeting, "sound.wav"), filepath.Join(greeting, "sound.ulaw")
	if err := os.WriteFile(sound, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Dir(box), box, greeting, sound} {
		if err := os.Chown(p, -1, server); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{filepath.Dir(box), box, greeting} {
		if err := os.Chmod(p, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	// What a start that was killed had moved already
	if err := os.Mkdir(greeting+remakeSuffix, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(greeting+remakeSuffix, "sound.ulaw"), []byte("hello"), 0o640); err != nil {
		t.Fatal(err)
	}
	chmod = func(path string, mode os.FileMode) error {
		if mode&os.ModeSetgid != 0 {
			return &os.PathError{Op: "chmod", Path: path, Err: syscall.EPERM}
		}
		return os.Chmod(path, mode)
	}
	t.Cleanup(func() { chmod = os.Chmod })
	if fixed, err := repair(dir); err != nil || fixed == 0 {
		t.Fatalf("%d put right, %v", fixed, err)
	}
	// Uploaded afterwards
	late := filepath.Join(box, "late")
	if err := os.Mkdir(late, 0o750); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{music, filepath.Join(music, "calm.ulaw"), filepath.Dir(box), box, greeting, sound, moved, late} {
		st, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if group(t, p) != asterisk || !readable(st, asterisk) || st.IsDir() && st.Mode()&os.ModeSetgid == 0 {
			t.Errorf("%s: group %d, mode %v", p, group(t, p), st.Mode())
		}
	}
	if _, err := os.Stat(greeting + remakeSuffix); err == nil {
		t.Error("the folder for the move is still there")
	}
	if fixed, err := repair(dir); err != nil || fixed != 0 {
		t.Errorf("the next start put %d right, %v", fixed, err)
	}
}
