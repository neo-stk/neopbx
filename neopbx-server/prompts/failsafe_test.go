package prompts

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk/astconf"
	"github.com/neodeskapp/neopbx/neopbx-server/pbx"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts/pack"
)

// The failsafe's prompts are the sound files of the server's language,
// an admin's recording before the pack's, English when the language has no
// pack, and none without any pack; a change of the packs or recordings
// says so, so the configuration is applied again (#232).
func TestTheFailsafePlaysTheServersLanguage(t *testing.T) {
	c := MustLoad()
	for _, key := range []string{PromptFailsafe, PromptNoRoute} {
		if !c.Has(key, "de") || !c.Has(key, "en") {
			t.Fatalf("the catalogue has no prompt %s", key)
		}
	}
	dir := t.TempDir()
	lib := NewLibrary(c)
	changes := 0
	lib.OnChange(func() { changes++ })
	fill := func(lang string) astconf.FailsafeSounds {
		t.Helper()
		m := pbx.Model{}
		if err := (FailsafePart{Library: lib, Language: func() string { return lang }}).Fill(context.Background(), &m); err != nil {
			t.Fatal(err)
		}
		return m.Asterisk.Emergency.Sounds
	}
	if got := fill("de"); len(got.Refused) != 0 || len(got.NoRoute) != 0 {
		t.Errorf("without a pack: %+v", got)
	}
	de, en := installPack(t, c, dir, "de"), installPack(t, c, dir, "en")
	lib.SetPacks([]*pack.Installed{de, en})
	if changes != 1 {
		t.Errorf("%d changes after the packs were set, want 1", changes)
	}
	in := func(files []string, p *pack.Installed) bool {
		if len(files) == 0 {
			return false
		}
		for _, f := range files {
			if !filepath.IsAbs(f) || !strings.HasPrefix(f, p.Dir) || filepath.Ext(f) != "" {
				return false
			}
		}
		return true
	}
	got := fill("de")
	if !in(got.Refused, de) || !in(got.NoRoute, de) {
		t.Errorf("German server: %+v, want the German pack's files", got)
	}
	if got := fill("fr"); !in(got.Refused, en) || !in(got.NoRoute, en) {
		t.Errorf("French server without a French pack: %+v, want English", got)
	}
	// An admin's recording of the first sound wins over the pack's
	sound := c.PromptSounds(PromptFailsafe, "de")[0].ID
	recording := writeRecording(t, 10*time.Second)
	lib.SetCustom(map[CustomKey]string{{Language: "de", Sound: sound}: recording})
	if changes != 2 {
		t.Errorf("%d changes after the recordings were set, want 2", changes)
	}
	if got := fill("de"); len(got.Refused) == 0 || got.Refused[0] != recording {
		t.Errorf("with a recording: %+v", got.Refused)
	}
	// What Fill writes is what the configuration takes
	cfg := astconf.Defaults()
	cfg.Emergency.Sounds = fill("de")
	if err := astconf.Validate(cfg); err != nil && strings.Contains(err.Error(), "emergency.sounds") {
		t.Errorf("the configuration refuses the sounds: %v", err)
	}
}

// A sound file the failsafe cannot play (a media folder with a + or @ in
// its path, which the server works with) leaves the prompt out, with a log
// line, and the configuration still applies: one prompt never stops every
// change from reaching Asterisk (#232).
func TestAPromptTheFailsafeCannotPlayIsLeftOutAndTheConfigurationApplies(t *testing.T) {
	c := MustLoad()
	dir := filepath.Join(t.TempDir(), "neopbx+lab", "sounds")
	lib := NewLibrary(c)
	lib.SetPacks([]*pack.Installed{installPack(t, c, dir, "de")})
	var logged bytes.Buffer
	m := pbx.Model{Asterisk: astconf.Defaults()}
	m.Asterisk.System.ARIPassword = "test-only-ari-password"
	m.Asterisk.Modules = pbx.Modules()
	part := FailsafePart{Library: lib, Language: func() string { return "de" }, Log: slog.New(slog.NewTextHandler(&logged, nil))}
	if err := part.Fill(context.Background(), &m); err != nil {
		t.Fatal(err)
	}
	if s := m.Asterisk.Emergency.Sounds; len(s.Refused) != 0 || len(s.NoRoute) != 0 {
		t.Errorf("the prompts with paths the failsafe cannot play are in: %+v", s)
	}
	if _, err := astconf.Render(m.Asterisk); err != nil {
		t.Fatalf("the configuration does not apply: %v", err)
	}
	for _, key := range []string{PromptFailsafe, PromptNoRoute} {
		if !strings.Contains(logged.String(), "prompt="+key) || !strings.Contains(logged.String(), "neopbx+lab") {
			t.Errorf("no log line names %s and its path:\n%s", key, logged.String())
		}
	}
}

// writeRecording writes a recording's G.711 file of length d, as the
// console stores it, and returns its path without the extension.
func writeRecording(t *testing.T, d time.Duration) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sound")
	if err := os.WriteFile(path+".ulaw", make([]byte, int(d/time.Second)*8000), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// A failsafe prompt plays for a minute at most: a longer one, a recording
// of minutes, or one whose length is unknown, is left out with a log line,
// as a refused call would hear all of it before it ends (#232).
func TestALongFailsafePromptIsLeftOut(t *testing.T) {
	c := MustLoad()
	lib := NewLibrary(c)
	lib.SetPacks([]*pack.Installed{installPack(t, c, t.TempDir(), "de")})
	sound := c.PromptSounds(PromptFailsafe, "de")[0].ID
	for _, tc := range []struct {
		name string
		path string
		in   bool
	}{
		{"a short recording", writeRecording(t, 20*time.Second), true},
		{"a recording longer than a minute", writeRecording(t, FailsafeMaxLength+time.Second), false},
		{"a recording without its file", filepath.Join(t.TempDir(), "sound"), false},
	} {
		lib.SetCustom(map[CustomKey]string{{Language: "de", Sound: sound}: tc.path})
		var logged bytes.Buffer
		m := pbx.Model{}
		part := FailsafePart{Library: lib, Language: func() string { return "de" }, Log: slog.New(slog.NewTextHandler(&logged, nil))}
		if err := part.Fill(context.Background(), &m); err != nil {
			t.Fatal(err)
		}
		got := m.Asterisk.Emergency.Sounds
		if in := len(got.Refused) > 0; in != tc.in {
			t.Errorf("%s: the prompt is in %v, want %v: %+v", tc.name, in, tc.in, got.Refused)
		}
		if logs := strings.Contains(logged.String(), "prompt="+PromptFailsafe); logs == tc.in {
			t.Errorf("%s: logged %v:\n%s", tc.name, logs, logged.String())
		}
		if len(got.NoRoute) == 0 {
			t.Errorf("%s: the other prompt is left out too", tc.name)
		}
	}
}
