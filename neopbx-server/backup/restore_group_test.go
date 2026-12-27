//go:build unix

package backup

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// Folders below the media folder hand Asterisk's group on (setgid), and what a
// restore copies there keeps it: without it callers hear no restored greeting.
func TestCopiedFoldersKeepTheGroupOfTheMediaFolder(t *testing.T) {
	src, media := filepath.Join(t.TempDir(), "voicemail"), filepath.Join(t.TempDir(), "media")
	if err := os.MkdirAll(filepath.Join(src, "7", "greetings"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "7", "greetings", "hello.wav"), []byte("hello"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(media, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(media, 0o750|fs.ModeSetgid); err != nil {
		t.Skipf("no setgid here: %v", err)
	}
	dst := filepath.Join(media, "voicemail"+stagedSuffix)
	if err := copyTree(src, dst); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{dst, filepath.Join(dst, "7"), filepath.Join(dst, "7", "greetings")} {
		st, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if st.Mode()&fs.ModeSetgid == 0 || st.Mode().Perm() != 0o750 {
			t.Errorf("%s has mode %v", p, st.Mode())
		}
	}
}
