package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/embedfs"
)

func TestRunCopiesABuildAndStampsTheConsoleFiles(t *testing.T) {
	root := t.TempDir()
	from := filepath.Join(root, "web-ui", "build")
	to := filepath.Join(root, "neopbx-server", "console", "webui", "dist")
	static := filepath.Join(root, "neopbx-server", "console", "static", "files")
	for _, dir := range []string{filepath.Join(from, "_ui"), filepath.Dir(to), filepath.Join(static, "lang")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for name, content := range map[string]string{"index.html": "<html>", "_ui/a.js": "a"} {
		if err := os.WriteFile(filepath.Join(from, filepath.FromSlash(name)), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	en := filepath.Join(static, "lang", "en.json")
	at := time.Date(2025, 11, 10, 1, 59, 3, 123456700, time.UTC)
	if err := os.WriteFile(en, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(en, at, at); err != nil {
		t.Fatal(err)
	}
	if err := run(from, to, static, time.Time{}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"index.html", "_ui/a.js", embedfs.StampFile} {
		if _, err := os.Stat(filepath.Join(to, filepath.FromSlash(name))); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	raw, err := os.ReadFile(filepath.Join(static, embedfs.StampFile))
	if err != nil {
		t.Fatal(err)
	}
	var stamp map[string]int64
	if err := json.Unmarshal(raw, &stamp); err != nil {
		t.Fatal(err)
	}
	if len(stamp) != 1 || stamp["lang/en.json"] != at.UnixNano() {
		t.Errorf("stamp of the console files: %v", stamp)
	}
}

// Two builds of the same files at different times embed the same bytes when
// they are given the commit's time (#2585).
func TestTheSameFilesAndDateEmbedTheSameBytes(t *testing.T) {
	date := time.Date(2026, 12, 22, 4, 42, 18, 0, time.UTC)
	var stamps []string
	for _, built := range []time.Time{date.Add(time.Hour), date.Add(2 * time.Hour)} {
		root := t.TempDir()
		from, to, static := filepath.Join(root, "build"), filepath.Join(root, "dist"), filepath.Join(root, "files")
		for name, content := range map[string]string{"build/index.html": "<html>", "build/_ui/a.js": "a", "files/lang/en.json": "{}"} {
			path := filepath.Join(root, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(path, built, built); err != nil {
				t.Fatal(err)
			}
		}
		if err := run(from, to, static, date); err != nil {
			t.Fatal(err)
		}
		both := ""
		for _, dir := range []string{to, static} {
			raw, err := os.ReadFile(filepath.Join(dir, embedfs.StampFile))
			if err != nil {
				t.Fatal(err)
			}
			both += string(raw)
		}
		stamps = append(stamps, both)
	}
	if stamps[0] != stamps[1] || strings.Count(stamps[0], strconv.FormatInt(date.UnixNano(), 10)) != 3 {
		t.Errorf("the embedded times differ or are not the date: %s and %s", stamps[0], stamps[1])
	}
}

func TestRunRefuses(t *testing.T) {
	root := t.TempDir()
	noBuild := filepath.Join(root, "empty")
	static := filepath.Join(root, "static")
	for _, dir := range []string{noBuild, static} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := run(noBuild, filepath.Join(root, "dist"), static, time.Time{}); err == nil || !strings.Contains(err.Error(), "npm run build") {
		t.Errorf("a folder without index.html: %v", err)
	}
	if err := os.WriteFile(filepath.Join(noBuild, "index.html"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := run(noBuild, filepath.Join(root, "no", "such", "dist"), static, time.Time{}); err == nil || !strings.Contains(err.Error(), "run this in neopbx-server") {
		t.Errorf("outside the module: %v", err)
	}
	if err := run(noBuild, filepath.Join(root, "dist"), filepath.Join(root, "no-static"), time.Time{}); err == nil || !strings.Contains(err.Error(), "run this in neopbx-server") {
		t.Errorf("without the console files: %v", err)
	}
	for _, dir := range []string{"no", "dist"} {
		if _, err := os.Stat(filepath.Join(root, dir)); err == nil {
			t.Errorf("the step made %s before it checked its folders", dir)
		}
	}
}
