package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/console/config"
)

// A restore of the server's own backup keeps what every folder with people's
// files got since: voicemail, faxes, recordings of calls and meetings, also
// those that wait for their drive, prompts, music and chat files (#2755).
func TestARestoreKeepsWhatEachFolderGotSince(t *testing.T) {
	isolate(t)
	t.Setenv("NEOPBX_MEDIA_DIR", t.TempDir())
	startFromMigrated(t)
	cfg, err := config.Load(os.Getenv, nil)
	if err != nil {
		t.Fatal(err)
	}
	dirs := map[string]string{}
	for _, it := range backup.Items() {
		if it.Dir && strings.HasPrefix(it.Path(cfg), cfg.MediaDir+"/") || it.KeepNewer {
			dirs[it.Name] = it.Path(cfg)
		}
	}
	for _, name := range []string{"voicemail", "voicemail_waiting", "faxes", "faxes_waiting", "call_recordings", "call_recordings_waiting", "prompt_recordings", "chat_files", "music_on_hold", "meeting_recordings", "meeting_recordings_waiting"} {
		if dirs[name] == "" {
			t.Errorf("no item %s", name)
		}
	}
	write := func(name, content string) {
		t.Helper()
		for _, dir := range dirs {
			if err := os.MkdirAll(filepath.Join(dir, "2026"), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "2026", name), []byte(content), 0o640); err != nil {
				t.Fatal(err)
			}
		}
	}
	command := func(args ...string) string {
		t.Helper()
		var out, errOut bytes.Buffer
		if code := run(args, &out, &errOut); code != 0 {
			t.Fatalf("%v: %d %s %s", args, code, out.String(), errOut.String())
		}
		return out.String()
	}
	write("before.wav", "before")
	file := regexp.MustCompile(`Wrote (\S+\.tar) `).FindStringSubmatch(command("backup"))
	if file == nil {
		t.Fatal("no backup")
	}
	write("since.wav", "since")
	command("restore", file[1], "--yes")
	for name, dir := range dirs {
		var have []string
		entries, _ := os.ReadDir(filepath.Join(dir, "2026"))
		for _, e := range entries {
			have = append(have, e.Name())
		}
		if !slices.Equal(have, []string{"before.wav", "since.wav"}) {
			t.Errorf("%s holds %v after the restore", name, have)
		}
	}
}
