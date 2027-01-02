package prompts

import (
	"bytes"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/prompts/pack"
)

// installPack writes a prompt pack of lang with every sound of the
// catalogue except skip, with placeholder bytes, and installs it in dir.
func installPack(t *testing.T, c *Catalogue, dir, lang string, skip ...string) *pack.Installed {
	t.Helper()
	m := &pack.Manifest{Format: pack.Format, Kind: pack.KindPrompts, Name: lang + "-test", Version: "0123456789ab", Language: lang, Formats: []string{"ulaw"}}
	files := map[string][]byte{}
	for _, s := range c.Sounds(lang) {
		if slices.Contains(skip, s.ID) {
			continue
		}
		m.Sounds = append(m.Sounds, pack.Sound{ID: s.ID, Key: s.Key, Text: s.Text, DurationMS: 100})
		files[m.FilePath(s.ID, "ulaw")] = []byte(s.ID)
	}
	var b bytes.Buffer
	if err := pack.Write(&b, m, files); err != nil {
		t.Fatal(err)
	}
	p, _, err := pack.Install(b.Bytes(), dir)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLanguagesFollowTheOrder(t *testing.T) {
	for _, tc := range []struct {
		call, ext, dep, server string
		want                   []string
	}{
		{"", "", "", "", []string{"en"}},
		{"", "de", "", "en", []string{"de", "en"}},
		{"en-GB", "de-AT", "fr", "de", []string{"en", "de", "fr"}},
		{"", "", "DE", "zh-TW", []string{"de", "zh", "en"}},
	} {
		if got := Languages(tc.call, tc.ext, tc.dep, tc.server); !slices.Equal(got, tc.want) {
			t.Errorf("Languages(%q, %q, %q, %q) = %v, want %v", tc.call, tc.ext, tc.dep, tc.server, got, tc.want)
		}
	}
}

func TestMediaResolvesInOneLanguageWithCustomRecordingsFirst(t *testing.T) {
	c := MustLoad()
	dir := t.TempDir()
	de := installPack(t, c, dir, "de", "queue.full")
	en := installPack(t, c, dir, "en")
	lib := NewLibrary(c)
	lib.SetPacks([]*pack.Installed{de, en})
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)

	media, lang, err := lib.Media(Request{
		Items:     []Item{Say("voicemail.new_messages", map[string]Value{"count": Number(1)})},
		Languages: Languages("", "de", "", "en"), Set: 1, Now: now,
	})
	if err != nil || lang != "de" {
		t.Fatal(lang, err)
	}
	want := []string{
		"sound:" + filepath.Join(de.Dir, "sounds/voicemail/new_messages-one-1"),
		"sound:" + filepath.Join(de.Dir, "sounds/say/number/one_feminine"),
		"sound:" + filepath.Join(de.Dir, "sounds/voicemail/new_messages-one-2"),
	}
	if !slices.Equal(media, want) {
		t.Errorf("media\n got %v\nwant %v", media, want)
	}

	// A custom recording of set 1 wins in set 1 and nowhere else
	lib.SetCustom(map[CustomKey]string{{Set: 1, Language: "de", Sound: "voicemail.new_messages-one-1"}: "/media/custom/7/sound"})
	media, _, _ = lib.Media(Request{Items: []Item{Say("voicemail.new_messages", map[string]Value{"count": Number(1)})}, Languages: []string{"de"}, Set: 1, Now: now})
	if media[0] != "sound:/media/custom/7/sound" {
		t.Errorf("custom recording not used: %v", media)
	}
	media, _, _ = lib.Media(Request{Items: []Item{Say("voicemail.new_messages", map[string]Value{"count": Number(1)})}, Languages: []string{"de"}, Set: 2, Now: now})
	if strings.HasPrefix(media[0], "sound:/media/custom") {
		t.Errorf("set 2 got set 1's recording: %v", media)
	}

	// The German pack lacks queue.full: the whole request plays in English
	media, lang, err = lib.Media(Request{Items: []Item{Say("queue.position", map[string]Value{"position": Number(2)}), Say("queue.full", nil)},
		Languages: []string{"de", "en"}, Now: now})
	if err != nil || lang != "en" {
		t.Fatalf("fallback: %s %v", lang, err)
	}
	for _, m := range media {
		if !strings.Contains(m, en.Dir) {
			t.Errorf("%s is not from the English pack", m)
		}
	}
	// ... unless a custom recording fills the gap
	lib.SetCustom(map[CustomKey]string{{Set: 3, Language: "de", Sound: "queue.full"}: "/media/custom/9/sound"})
	if _, lang, _ := lib.Media(Request{Items: []Item{Say("queue.full", nil)}, Languages: []string{"de", "en"}, Set: 3, Now: now}); lang != "de" {
		t.Errorf("the custom recording did not fill the gap: %s", lang)
	}

	// No language has it
	_, _, err = lib.Media(Request{Items: []Item{Say("queue.full", nil)}, Languages: []string{"de", "fr"}, Now: now})
	if !errors.Is(err, ErrNoSound) {
		t.Errorf("missing everywhere: %v", err)
	}
	// A key that does not exist is an error of the caller
	var perr *Error
	if _, _, err := lib.Media(Request{Items: []Item{Say("queue.lost", nil)}, Languages: []string{"de"}, Now: now}); !errors.As(err, &perr) {
		t.Errorf("unknown key: %v", err)
	}
	// A language-only prompt plays in its language
	_, lang, err = lib.Media(Request{Items: []Item{Say("ivr.option_language_de", map[string]Value{"key": Key("2")})}, Languages: []string{"en", "de"}, Now: now})
	if err != nil || lang != "de" {
		t.Errorf("German-only prompt: %s %v", lang, err)
	}
	if problems := lib.Check(); len(problems["de-test"]) != 1 || problems["de-test"][0] != "queue.full" {
		t.Errorf("check: %v", problems)
	}
}

// A sound plays as long as its pack's manifest says; anything else is no
// sound of a pack (item 5 of the #941/#947 review).
func TestALengthIsTheSoundsInItsPack(t *testing.T) {
	c := MustLoad()
	dir := t.TempDir()
	lib := NewLibrary(c)
	lib.SetPacks([]*pack.Installed{installPack(t, c, dir, "en")})
	media, _, err := lib.Media(Request{Items: []Item{Say("general.goodbye", nil)}, Languages: []string{"en"}})
	if err != nil || len(media) == 0 {
		t.Fatal(media, err)
	}
	if d, ok := lib.Length(media[0]); !ok || d != 100*time.Millisecond {
		t.Errorf("length %v %v", d, ok)
	}
	for _, m := range []string{"tone:1000", "sound:/elsewhere/x", "recording:callflows/1-c1-1"} {
		if _, ok := lib.Length(m); ok {
			t.Errorf("%s has a length", m)
		}
	}
}
