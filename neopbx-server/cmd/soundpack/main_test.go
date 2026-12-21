package main

import (
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/prompts"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts/pack"
)

func TestSourcesPinEveryVoiceAndPiece(t *testing.T) {
	src, err := loadSources()
	if err != nil {
		t.Fatal(err)
	}
	c := prompts.MustLoad()
	sha := regexp.MustCompile(`^[0-9a-f]{64}$`)
	for _, lang := range c.Languages {
		v, err := src.voice(lang)
		if err != nil {
			t.Errorf("%s: %v", lang, err)
			continue
		}
		if !sha.MatchString(v.ModelSHA256) || !sha.MatchString(v.ConfigSHA256) {
			t.Errorf("%s: the voice is not pinned by checksum", lang)
		}
		// A URL that names a branch could change under the pin's feet
		if !strings.Contains(v.ModelURL, "/resolve/0e65c26a78e9a841beb05f417d0240aca74d38cb/") {
			t.Errorf("%s: %s does not name the pinned revision", lang, v.ModelURL)
		}
		if v.Licence == "" || v.DatasetLicence == "" || !strings.HasPrefix(v.Pack, lang+"-") {
			t.Errorf("%s: licence, dataset licence or pack name missing", lang)
		}
	}
	for _, m := range src.Music {
		if !sha.MatchString(m.SHA256) || m.Licence == "" || m.Source == "" || m.Title == "" {
			t.Errorf("music %s: not pinned or not described", m.ID)
		}
	}
}

func TestLexiconChangesWholeWordsOnly(t *testing.T) {
	lex := map[string]string{"PIN": "Pinn", "NeoPBX": "Neo Pe Be Ix"}
	for in, want := range map[string]string{
		"Bitte geben Sie Ihre PIN ein.": "Bitte geben Sie Ihre Pinn ein.",
		"Die PINs stimmen.":             "Die PINs stimmen.",
		"Willkommen bei NeoPBX.":        "Willkommen bei Neo Pe Be Ix.",
		"SPINNE":                        "SPINNE",
	} {
		if got := applyLexicon(in, lex); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestThePackVersionFollowsItsInputs(t *testing.T) {
	src, err := loadSources()
	if err != nil {
		t.Fatal(err)
	}
	c := prompts.MustLoad()
	a, err := promptVersion(src, c, "de")
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := promptVersion(src, c, "de"); a != b {
		t.Fatal("the version is not stable")
	}
	if en, _ := promptVersion(src, c, "en"); en == a {
		t.Error("English and German packs have the same version")
	}
	src.Voices[0].LengthScale += 0.01
	src.Voices[1].LengthScale += 0.01
	if b, _ := promptVersion(src, c, "de"); b == a {
		t.Error("a new speed keeps the version")
	}
	src.Voices[0].LengthScale -= 0.01
	src.Voices[1].LengthScale -= 0.01
	src.Loudness.PromptsLUFS--
	if b, _ := promptVersion(src, c, "de"); b == a {
		t.Error("a new loudness keeps the version")
	}
}

func TestCoverageNamesWhatAPackLacks(t *testing.T) {
	c := prompts.MustLoad()
	m := &pack.Manifest{Kind: pack.KindPrompts, Language: "de"}
	for _, s := range c.Sounds("de") {
		if s.ID == "queue.full" {
			continue
		}
		text := s.Text
		if s.ID == "general.goodbye" {
			text = "Tschüss."
		}
		m.Sounds = append(m.Sounds, pack.Sound{ID: s.ID, Text: text, DurationMS: 500})
	}
	m.Sounds = append(m.Sounds, pack.Sound{ID: "queue.lost", Text: "Weg.", DurationMS: 500}, pack.Sound{ID: "say.number.1", Text: "eins", DurationMS: 10})
	got := strings.Join(Coverage(c, m), "\n")
	for _, want := range []string{"sound queue.full is missing", "sound queue.lost is not in the catalogue",
		`sound general.goodbye says "Tschüss.", the catalogue "Auf Wiederhören."`, "sound say.number.1 lasts 10 ms"} {
		if !strings.Contains(got, want) {
			t.Errorf("coverage lacks %q:\n%s", want, got)
		}
	}
	full := &pack.Manifest{Kind: pack.KindPrompts, Language: "en"}
	for _, s := range c.Sounds("en") {
		full.Sounds = append(full.Sounds, pack.Sound{ID: s.ID, Text: s.Text, DurationMS: 500})
	}
	if p := Coverage(c, full); len(p) != 0 {
		t.Errorf("a whole pack: %v", p)
	}
}

func TestTheLockReads(t *testing.T) {
	b, err := os.ReadFile("../../prompts/packs.json")
	if err != nil {
		t.Fatal(err)
	}
	var lock Lock
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&lock); err != nil {
		t.Fatal(err)
	}
	if lock.Registry != "ghcr.io/neo-stk/neopbx" {
		t.Errorf("registry %q", lock.Registry)
	}
	digest := regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	var names []string
	for _, p := range lock.Packs {
		names = append(names, p.Name)
		if p.Tag != "sounds-"+p.Name+"-"+p.Version || !digest.MatchString(p.Digest) || p.SizeBytes <= 0 {
			t.Errorf("pack %+v", p)
		}
	}
	if !slices.IsSorted(names) {
		t.Error("the packs are not sorted by name")
	}
}
