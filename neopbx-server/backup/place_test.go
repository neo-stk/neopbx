package backup

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A finished backup never takes the place of a file that is there.
func TestRenameNewReplacesNothing(t *testing.T) {
	from, to := t.TempDir(), t.TempDir()
	open := func(path string) *os.File {
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = f.Close() })
		return f
	}
	a, b := open(from), open(to)
	write := func(path, text string) {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(from+"/new", "new")
	write(to+"/there", "there")
	if err := renameNew(a, "new", b, "there"); !errors.Is(err, fs.ErrExist) {
		t.Errorf("gave %v", err)
	}
	if text, _ := os.ReadFile(to + "/there"); string(text) != "there" {
		t.Errorf("replaced by %q", text)
	}
	if err := renameNew(a, "new", b, "free"); err != nil {
		t.Error(err)
	}
	if text, _ := os.ReadFile(to + "/free"); string(text) != "new" {
		t.Errorf("moved %q", text)
	}
}

func TestRemoveStaleWork(t *testing.T) {
	dir, now := t.TempDir(), time.Now()
	make := func(name string, folder, inside time.Duration) {
		path := filepath.Join(dir, name)
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path+"/payload", nil, 0o600); err != nil {
			t.Fatal(err)
		}
		for p, age := range map[string]time.Duration{path + "/payload": inside, path: folder} {
			if err := os.Chtimes(p, now.Add(-age), now.Add(-age)); err != nil {
				t.Fatal(err)
			}
		}
	}
	make(".work-123", 48*time.Hour, 48*time.Hour)
	make(".work-456", 48*time.Hour, time.Minute) // still written to
	make(".work-789", time.Hour, time.Hour)
	make(".work-notes", 48*time.Hour, 48*time.Hour)
	make("work-123", 48*time.Hour, 48*time.Hour)
	RemoveStaleWork(dir, now)
	entries, _ := os.ReadDir(dir)
	var left []string
	for _, e := range entries {
		left = append(left, e.Name())
	}
	if len(left) != 4 || left[0] != ".work-456" {
		t.Errorf("left %v", left)
	}
}

// Root looks at the finished file once more, when the process that wrote it
// has ended.
func TestCheckFindsWhatWasChangedAfterwards(t *testing.T) {
	env := newInstall(t, "sqlite").env
	info, err := Create(t.Context(), env, CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	whole, err := os.ReadFile(info.Path)
	if err != nil {
		t.Fatal(err)
	}
	check := func(content []byte) error {
		path := filepath.Join(t.TempDir(), "x")
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		return (&Files{Archive: f}).Check(info.Manifest)
	}
	if err := check(whole); err != nil {
		t.Errorf("a whole one: %v", err)
	}
	changed := append([]byte{}, whole...)
	changed[len(changed)*3/4] ^= 1
	if check(changed) == nil {
		t.Error("a changed one passes")
	}
	if check(whole[:len(whole)/2]) == nil {
		t.Error("half of one passes")
	}
}
