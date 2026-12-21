// Command soundpack builds NeoPBX's sound packs: every prompt of the
// catalogue spoken by a local text-to-speech voice, levelled and written in
// the formats Asterisk plays, and the default music on hold. docs/prompts.md
// describes the steps and the workflow that runs them.
//
//	soundpack fetch   -dir DIR                  voices and music, checked against sources.json
//	soundpack render  -lang de -dir DIR -out RAW  speak every text with Piper (needs its venv)
//	soundpack build   -lang de -raw RAW -out OUT  level, trim and encode, write the archive
//	soundpack music   -dir DIR -out OUT           the music on hold pack
//	soundpack check   ARCHIVE...                  the archive is whole and covers the catalogue
//	soundpack samples -out DIR ARCHIVE...         ten prompts per language as WAV, to listen to
//	soundpack version -lang de | -music           the version a build of the inputs gets
//	soundpack pin     -lock FILE ARCHIVE...       write the archives into the lock file
//	soundpack names                               the pack names, one per line
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/audio"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts/pack"

	_ "embed"
)

//go:embed sources.json
var sourcesJSON []byte

//go:embed piper/requirements.txt
var requirements []byte

// pipeline names the processing of this tool. Raise it when a change here
// changes the sound of a pack, so the pack gets a new version.
const pipeline = "1"

// Sources is sources.json: the engine, the voices and the music, pinned.
type Sources struct {
	Engine struct {
		Name            string  `json:"name"`
		Version         string  `json:"version"`
		Licence         string  `json:"licence"`
		Requirements    string  `json:"requirements"`
		Seed            int     `json:"seed"`
		SentenceSilence float64 `json:"sentence_silence_seconds"`
	} `json:"engine"`
	Loudness struct {
		PromptsLUFS float64 `json:"prompts_lufs"`
		MusicLUFS   float64 `json:"music_lufs"`
		CeilingDBFS float64 `json:"ceiling_dbfs"`
	} `json:"loudness"`
	Voices []Voice `json:"voices"`
	Music  []Track `json:"music"`
}

// Voice is one language's voice.
type Voice struct {
	Language       string  `json:"language"`
	Pack           string  `json:"pack"`
	Name           string  `json:"name"`
	Model          string  `json:"model"`
	ModelURL       string  `json:"model_url"`
	ModelSHA256    string  `json:"model_sha256"`
	ConfigURL      string  `json:"config_url"`
	ConfigSHA256   string  `json:"config_sha256"`
	Licence        string  `json:"licence"`
	Dataset        string  `json:"dataset"`
	DatasetURL     string  `json:"dataset_url"`
	DatasetLicence string  `json:"dataset_licence"`
	LengthScale    float64 `json:"length_scale"`
	NoiseScale     float64 `json:"noise_scale"`
	NoiseW         float64 `json:"noise_w"`
}

// Track is one piece of music on hold.
type Track struct {
	Pack    string `json:"pack"`
	ID      string `json:"id"`
	Title   string `json:"title"`
	Artist  string `json:"artist"`
	Source  string `json:"source"`
	URL     string `json:"url"`
	SHA256  string `json:"sha256"`
	File    string `json:"file"`
	Licence string `json:"licence"`
}

func loadSources() (*Sources, error) {
	var s Sources
	dec := json.NewDecoder(bytes.NewReader(sourcesJSON))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s); err != nil {
		return nil, fmt.Errorf("sources.json: %w", err)
	}
	return &s, nil
}

func (s *Sources) voice(lang string) (*Voice, error) {
	for i := range s.Voices {
		if s.Voices[i].Language == lang {
			return &s.Voices[i], nil
		}
	}
	return nil, fmt.Errorf("no voice for language %q in sources.json", lang)
}

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	var err error
	switch os.Args[1] {
	case "fetch":
		err = cmdFetch(os.Args[2:])
	case "render":
		err = cmdRender(os.Args[2:])
	case "build":
		err = cmdBuild(os.Args[2:])
	case "music":
		err = cmdMusic(os.Args[2:])
	case "check":
		err = cmdCheck(os.Args[2:])
	case "samples":
		err = cmdSamples(os.Args[2:])
	case "version":
		err = cmdVersion(os.Args[2:])
	case "pin":
		err = cmdPin(os.Args[2:])
	case "names":
		err = cmdNames()
	default:
		usage()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "soundpack:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: soundpack fetch|render|build|music|check|samples|version|pin|names ... (see the package comment)")
	os.Exit(2)
}

// ---- Fetch ----

func cmdFetch(args []string) error {
	fs := flag.NewFlagSet("fetch", flag.ExitOnError)
	dir := fs.String("dir", "", "folder for the voices and the music")
	_ = fs.Parse(args)
	if *dir == "" {
		return errors.New("fetch needs -dir")
	}
	src, err := loadSources()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(*dir, 0o755); err != nil {
		return err
	}
	for _, v := range src.Voices {
		if err := download(v.ModelURL, v.ModelSHA256, filepath.Join(*dir, v.Model)); err != nil {
			return err
		}
		if err := download(v.ConfigURL, v.ConfigSHA256, filepath.Join(*dir, v.Model+".json")); err != nil {
			return err
		}
	}
	for _, t := range src.Music {
		if err := download(t.URL, t.SHA256, filepath.Join(*dir, t.File)); err != nil {
			return err
		}
	}
	return nil
}

// download fetches url into path unless path already has the checksum,
// and fails when what arrives has another one.
func download(url, sum, path string) error {
	if b, err := os.ReadFile(path); err == nil && pack.Hash(b) == sum {
		return nil
	}
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "neopbx-soundpack/1")
	client := &http.Client{Timeout: 10 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: HTTP %d", url, resp.StatusCode)
	}
	h := sha256.New()
	tmp := path + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	_, err = io.Copy(io.MultiWriter(f, h), resp.Body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != sum {
		_ = os.Remove(tmp)
		return fmt.Errorf("%s: SHA-256 %s, sources.json pins %s", url, got, sum)
	}
	fmt.Fprintf(os.Stderr, "fetched %s\n", filepath.Base(path))
	return os.Rename(tmp, path)
}

// ---- What a pack holds ----

// job is one sound to speak: its id and the text the voice reads (after
// the lexicon).
type job struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// jobs lists the spoken sounds of lang with the lexicon applied, and the
// tones by their key.
func jobs(c *prompts.Catalogue, lang string) ([]job, map[string]*prompts.ToneSpec) {
	var out []job
	tones := map[string]*prompts.ToneSpec{}
	lex := c.Lexicon(lang)
	for _, s := range c.Sounds(lang) {
		if p := c.Prompt(s.Key); p.Tone != nil {
			tones[s.ID] = p.Tone
			continue
		}
		out = append(out, job{ID: s.ID, Text: applyLexicon(s.Text, lex)})
	}
	return out, tones
}

var reWord = regexp.MustCompile(`[\p{L}\p{N}]+`)

// applyLexicon replaces each whole word the lexicon names.
func applyLexicon(text string, lex map[string]string) string {
	return reWord.ReplaceAllStringFunc(text, func(w string) string {
		if r, ok := lex[w]; ok {
			return r
		}
		return w
	})
}

// promptVersion is the version a prompt pack of lang gets: the hash of
// everything that goes into it.
func promptVersion(src *Sources, c *prompts.Catalogue, lang string) (string, error) {
	v, err := src.voice(lang)
	if err != nil {
		return "", err
	}
	js, tones := jobs(c, lang)
	toneIDs := make([]string, 0, len(tones))
	for id := range tones {
		toneIDs = append(toneIDs, id)
	}
	sort.Strings(toneIDs)
	toneList := make([]any, 0, len(toneIDs))
	for _, id := range toneIDs {
		toneList = append(toneList, []any{id, tones[id]})
	}
	return versionOf(map[string]any{
		"format": pack.Format, "pipeline": pipeline, "kind": pack.KindPrompts, "language": lang,
		"voice": v, "engine": src.Engine, "requirements": pack.Hash(requirements),
		"loudness": []float64{src.Loudness.PromptsLUFS, src.Loudness.CeilingDBFS},
		"sounds":   js, "tones": toneList,
	})
}

func musicVersion(src *Sources, name string) (string, error) {
	var tracks []Track
	for _, t := range src.Music {
		if t.Pack == name {
			tracks = append(tracks, t)
		}
	}
	if len(tracks) == 0 {
		return "", fmt.Errorf("no music for pack %q", name)
	}
	return versionOf(map[string]any{
		"format": pack.Format, "pipeline": pipeline, "kind": pack.KindMusic, "tracks": tracks,
		"loudness": []float64{src.Loudness.MusicLUFS, src.Loudness.CeilingDBFS},
	})
}

func versionOf(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return pack.Hash(b)[:12], nil
}

// ---- Render ----

func cmdRender(args []string) error {
	fs := flag.NewFlagSet("render", flag.ExitOnError)
	lang := fs.String("lang", "", "language")
	dir := fs.String("dir", "", "folder with the voices (soundpack fetch)")
	out := fs.String("out", "", "folder for the rendered WAV files")
	python := fs.String("python", "python3", "the Python with piper-tts from piper/requirements.txt")
	script := fs.String("script", "", "render.py (default: next to this source file)")
	workers := fs.Int("jobs", runtime.NumCPU(), "processes at once")
	only := fs.String("only", "", "render only the sounds whose id matches this regular expression")
	_ = fs.Parse(args)
	if *lang == "" || *dir == "" || *out == "" {
		return errors.New("render needs -lang, -dir and -out")
	}
	src, err := loadSources()
	if err != nil {
		return err
	}
	v, err := src.voice(*lang)
	if err != nil {
		return err
	}
	c, err := prompts.Load()
	if err != nil {
		return err
	}
	js, _ := jobs(c, *lang)
	if *only != "" {
		re, err := regexp.Compile(*only)
		if err != nil {
			return err
		}
		var some []job
		for _, j := range js {
			if re.MatchString(j.ID) {
				some = append(some, j)
			}
		}
		js = some
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		return err
	}
	list, err := json.Marshal(js)
	if err != nil {
		return err
	}
	jobsFile := filepath.Join(*out, ".jobs.json")
	if err := os.WriteFile(jobsFile, list, 0o644); err != nil {
		return err
	}
	if *script == "" {
		*script = "cmd/soundpack/piper/render.py"
	}
	n := max(1, min(*workers, len(js)))
	errs := make([]error, n)
	var wg sync.WaitGroup
	start := time.Now()
	for w := range n {
		wg.Go(func() {
			cmd := exec.Command(*python, "-I", *script,
				"--model", filepath.Join(*dir, v.Model), "--config", filepath.Join(*dir, v.Model+".json"),
				"--jobs", jobsFile, "--out", *out, "--worker", fmt.Sprint(w), "--workers", fmt.Sprint(n),
				"--seed", fmt.Sprint(src.Engine.Seed), "--length-scale", fmt.Sprint(v.LengthScale),
				"--noise-scale", fmt.Sprint(v.NoiseScale), "--noise-w", fmt.Sprint(v.NoiseW),
				"--sentence-silence", fmt.Sprint(src.Engine.SentenceSilence))
			cmd.Stdout = io.Discard
			cmd.Stderr = os.Stderr
			errs[w] = cmd.Run()
		})
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return err
	}
	_ = os.Remove(jobsFile)
	fmt.Fprintf(os.Stderr, "rendered %d %s sounds in %s\n", len(js), *lang, time.Since(start).Round(time.Second))
	return nil
}

// ---- Build ----

// Trimming and level settings of spoken prompts.
const (
	trimThresholdDBFS = -50
	trimLeadMS        = 25
	trimTailMS        = 40
)

func cmdBuild(args []string) error {
	fs := flag.NewFlagSet("build", flag.ExitOnError)
	lang := fs.String("lang", "", "language")
	raw := fs.String("raw", "", "folder of the rendered WAV files")
	out := fs.String("out", "", "folder for the archive")
	_ = fs.Parse(args)
	if *lang == "" || *raw == "" || *out == "" {
		return errors.New("build needs -lang, -raw and -out")
	}
	src, err := loadSources()
	if err != nil {
		return err
	}
	v, err := src.voice(*lang)
	if err != nil {
		return err
	}
	c, err := prompts.Load()
	if err != nil {
		return err
	}
	version, err := promptVersion(src, c, *lang)
	if err != nil {
		return err
	}
	m := &pack.Manifest{
		Format: pack.Format, Kind: pack.KindPrompts, Name: v.Pack, Version: version, Language: *lang,
		Voice: &pack.Voice{
			Name: v.Name, Model: v.Model, ModelURL: v.ModelURL, ModelSHA256: v.ModelSHA256, ConfigSHA256: v.ConfigSHA256,
			Licence: v.Licence, Dataset: v.Dataset, DatasetURL: v.DatasetURL, DatasetLicence: v.DatasetLicence,
		},
		Engine: &pack.Engine{
			Name: src.Engine.Name, Version: src.Engine.Version, Licence: src.Engine.Licence, Seed: src.Engine.Seed,
			NoiseScale: v.NoiseScale, NoiseW: v.NoiseW, Length: v.LengthScale,
		},
		Loudness: &pack.Loudness{TargetLUFS: src.Loudness.PromptsLUFS, CeilingDBFS: src.Loudness.CeilingDBFS},
		Formats:  audio.Formats,
	}
	files := map[string][]byte{}
	texts := map[string]string{}
	keys := map[string]string{}
	for _, s := range c.Sounds(*lang) {
		texts[s.ID] = s.Text
		keys[s.ID] = s.Key
	}
	js, tones := jobs(c, *lang)
	var ids []string
	for _, j := range js {
		ids = append(ids, j.ID)
	}
	for id := range tones {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		var sig audio.Signal
		if t, ok := tones[id]; ok {
			sig = tone(t)
		} else {
			b, err := os.ReadFile(filepath.Join(*raw, id+".wav"))
			if err != nil {
				return fmt.Errorf("%s: %w (run soundpack render first)", id, err)
			}
			if sig, err = audio.ReadWAV(b, time.Minute); err != nil {
				return fmt.Errorf("%s: %w", id, err)
			}
			sig = audio.Trim(sig, trimThresholdDBFS, trimLeadMS, trimTailMS)
			if len(sig.Samples) == 0 {
				return fmt.Errorf("%s: the voice said nothing", id)
			}
		}
		sig = audio.Normalize(sig, src.Loudness.PromptsLUFS, src.Loudness.CeilingDBFS)
		enc := audio.Encode(sig)
		for f, b := range enc.Files {
			files[m.FilePath(id, f)] = b
		}
		m.Sounds = append(m.Sounds, pack.Sound{ID: id, Key: keys[id], Text: texts[id], DurationMS: enc.DurationMS})
	}
	files["NOTICE.md"] = []byte(promptNotice(m))
	return writeArchive(*out, m, files)
}

// tone makes a tone at the voice's rate: each part a sum of sines, with
// 5 ms ramps so the parts do not click.
func tone(t *prompts.ToneSpec) audio.Signal {
	const rate = 16000
	var out []float64
	for _, p := range t.Parts {
		n := rate * p.MS / 1000
		part := make([]float64, n)
		for i := range part {
			for _, hz := range p.Hz {
				part[i] += 0.4 / float64(len(p.Hz)) * math.Sin(2*math.Pi*hz*float64(i)/rate)
			}
		}
		if len(p.Hz) > 0 {
			audio.Fade(part, rate, 5)
		}
		out = append(out, part...)
	}
	return audio.Signal{Rate: rate, Samples: out}
}

func promptNotice(m *pack.Manifest) string {
	v, e := m.Voice, m.Engine
	return fmt.Sprintf(`# %s, version %s

NeoPBX's prompts in %s, spoken by the voice %s and made with
%s %s.

- Voice model: %s (%s, SHA-256 %s)
- Voice licence: %s
- Trained on: %s (%s), licence: %s
- Engine: %s, %s. It ran at build time only; this pack holds its output.

The texts are NeoPBX's prompt catalogue (AGPL-3.0, neopbx-server/prompts in
https://github.com/neo-stk/neopbx). manifest.json lists every sound with
its text and checksums.
`, m.Name, m.Version, m.Language, v.Name, e.Name, e.Version, v.Model, v.ModelURL, v.ModelSHA256,
		v.Licence, v.Dataset, v.DatasetURL, v.DatasetLicence, e.Name, e.Licence)
}

func writeArchive(dir string, m *pack.Manifest, files map[string][]byte) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	var buf bytes.Buffer
	if err := pack.Write(&buf, m, files); err != nil {
		return err
	}
	path := filepath.Join(dir, m.Dir()+".tar.gz")
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		return err
	}
	total := int64(0)
	for _, s := range m.Sounds {
		total += s.DurationMS
	}
	fmt.Printf("%s\t%d sounds\t%s of audio\t%d bytes\tsha256:%s\n", path, len(m.Sounds),
		(time.Duration(total) * time.Millisecond).Round(time.Second), buf.Len(), pack.Hash(buf.Bytes()))
	return nil
}

// ---- Music ----

func cmdMusic(args []string) error {
	fs := flag.NewFlagSet("music", flag.ExitOnError)
	dir := fs.String("dir", "", "folder with the music (soundpack fetch)")
	out := fs.String("out", "", "folder for the archive")
	_ = fs.Parse(args)
	if *dir == "" || *out == "" {
		return errors.New("music needs -dir and -out")
	}
	src, err := loadSources()
	if err != nil {
		return err
	}
	byPack := map[string][]Track{}
	for _, t := range src.Music {
		byPack[t.Pack] = append(byPack[t.Pack], t)
	}
	for name, tracks := range byPack {
		version, err := musicVersion(src, name)
		if err != nil {
			return err
		}
		m := &pack.Manifest{Format: pack.Format, Kind: pack.KindMusic, Name: name, Version: version, Formats: audio.Formats,
			Loudness: &pack.Loudness{TargetLUFS: src.Loudness.MusicLUFS, CeilingDBFS: src.Loudness.CeilingDBFS}}
		files := map[string][]byte{}
		notice := fmt.Sprintf("# %s, version %s\n\nMusic on hold for NeoPBX. Each piece may be shared and used freely:\n\n", name, version)
		for _, t := range tracks {
			b, err := os.ReadFile(filepath.Join(*dir, t.File))
			if err != nil {
				return err
			}
			if pack.Hash(b) != t.SHA256 {
				return fmt.Errorf("%s does not have the checksum sources.json pins", t.File)
			}
			sig, err := audio.Read(b, 20*time.Minute)
			if err != nil {
				return fmt.Errorf("%s: %w", t.File, err)
			}
			sig = audio.Trim(sig, -60, 0, 500)
			audio.Fade(sig.Samples, sig.Rate, 1500)
			sig = audio.Normalize(sig, src.Loudness.MusicLUFS, src.Loudness.CeilingDBFS)
			enc := audio.Encode(sig)
			for f, b := range enc.Files {
				files[m.FilePath(t.ID, f)] = b
			}
			m.Sounds = append(m.Sounds, pack.Sound{ID: t.ID, DurationMS: enc.DurationMS, Title: t.Title, Artist: t.Artist, Source: t.Source, Licence: t.Licence})
			notice += fmt.Sprintf("- %s, %s. Source: %s. Licence: %s.\n", t.Title, t.Artist, t.Source, t.Licence)
		}
		files["NOTICE.md"] = []byte(notice)
		if err := writeArchive(*out, m, files); err != nil {
			return err
		}
	}
	return nil
}

// ---- Check ----

func cmdCheck(args []string) error {
	if len(args) == 0 {
		return errors.New("check needs archives")
	}
	c, err := prompts.Load()
	if err != nil {
		return err
	}
	var problems []string
	for _, path := range args {
		m, err := readArchive(path)
		if err != nil {
			return err
		}
		for _, p := range Coverage(c, m) {
			problems = append(problems, fmt.Sprintf("%s: %s", filepath.Base(path), p))
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("%d problems:\n%s", len(problems), strings.Join(problems, "\n"))
	}
	return nil
}

func readArchive(path string) (*pack.Manifest, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	m, _, err := pack.Read(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return m, nil
}

// Coverage lists what a prompt pack lacks against the catalogue: a sound
// of its language without a file, a sound the catalogue does not have, a
// text that differs, a sound shorter than 40 ms or longer than a minute.
func Coverage(c *prompts.Catalogue, m *pack.Manifest) []string {
	if m.Kind != pack.KindPrompts {
		var out []string
		for _, s := range m.Sounds {
			if s.Licence == "" || s.Source == "" || s.Title == "" {
				out = append(out, fmt.Sprintf("music %s: no title, source or licence", s.ID))
			}
		}
		return out
	}
	var out []string
	want := map[string]prompts.Sound{}
	for _, s := range c.Sounds(m.Language) {
		want[s.ID] = s
	}
	if len(want) == 0 {
		return []string{fmt.Sprintf("language %q is not in the catalogue", m.Language)}
	}
	have := map[string]bool{}
	for _, s := range m.Sounds {
		have[s.ID] = true
		w, ok := want[s.ID]
		switch {
		case !ok:
			out = append(out, fmt.Sprintf("sound %s is not in the catalogue", s.ID))
		case w.Text != s.Text:
			out = append(out, fmt.Sprintf("sound %s says %q, the catalogue %q", s.ID, s.Text, w.Text))
		}
		if s.DurationMS < 40 || s.DurationMS > 60000 {
			out = append(out, fmt.Sprintf("sound %s lasts %d ms", s.ID, s.DurationMS))
		}
	}
	for id := range want {
		if !have[id] {
			out = append(out, fmt.Sprintf("sound %s is missing", id))
		}
	}
	sort.Strings(out)
	return out
}

// ---- Version, names, pin ----

func cmdVersion(args []string) error {
	fs := flag.NewFlagSet("version", flag.ExitOnError)
	lang := fs.String("lang", "", "language of a prompt pack")
	music := fs.String("music", "", "name of a music pack")
	_ = fs.Parse(args)
	src, err := loadSources()
	if err != nil {
		return err
	}
	var v string
	switch {
	case *lang != "":
		c, err := prompts.Load()
		if err != nil {
			return err
		}
		v, err = promptVersion(src, c, *lang)
		if err != nil {
			return err
		}
	case *music != "":
		if v, err = musicVersion(src, *music); err != nil {
			return err
		}
	default:
		return errors.New("version needs -lang or -music")
	}
	fmt.Println(v)
	return nil
}

func cmdNames() error {
	src, err := loadSources()
	if err != nil {
		return err
	}
	c, err := prompts.Load()
	if err != nil {
		return err
	}
	for _, v := range src.Voices {
		ver, err := promptVersion(src, c, v.Language)
		if err != nil {
			return err
		}
		fmt.Printf("prompts\t%s\t%s\t%s\n", v.Language, v.Pack, ver)
	}
	seen := map[string]bool{}
	for _, t := range src.Music {
		if seen[t.Pack] {
			continue
		}
		seen[t.Pack] = true
		ver, err := musicVersion(src, t.Pack)
		if err != nil {
			return err
		}
		fmt.Printf("music\t-\t%s\t%s\n", t.Pack, ver)
	}
	return nil
}

// Lock is sounds/packs.json: the published archives the image build and
// the installers fetch, by the digest of the file.
type Lock struct {
	About    string      `json:"about"`
	Registry string      `json:"registry"`
	Packs    []LockEntry `json:"packs"`
}

// LockEntry is one published archive.
type LockEntry struct {
	Name      string `json:"name"`
	Version   string `json:"version"`
	Kind      string `json:"kind"`
	Language  string `json:"language,omitempty"`
	Tag       string `json:"tag"`
	Digest    string `json:"digest"`
	SizeBytes int64  `json:"size_bytes"`
}

func cmdPin(args []string) error {
	fs := flag.NewFlagSet("pin", flag.ExitOnError)
	lockPath := fs.String("lock", "", "the lock file")
	_ = fs.Parse(args)
	if *lockPath == "" || fs.NArg() == 0 {
		return errors.New("pin needs -lock and archives")
	}
	var lock Lock
	b, err := os.ReadFile(*lockPath)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, &lock); err != nil {
		return fmt.Errorf("%s: %w", *lockPath, err)
	}
	for _, path := range fs.Args() {
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		m, _, err := pack.Read(bytes.NewReader(raw))
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		e := LockEntry{Name: m.Name, Version: m.Version, Kind: m.Kind, Language: m.Language,
			Tag: "sounds-" + m.Name + "-" + m.Version, Digest: "sha256:" + pack.Hash(raw), SizeBytes: int64(len(raw))}
		replaced := false
		for i := range lock.Packs {
			if lock.Packs[i].Name == m.Name {
				lock.Packs[i], replaced = e, true
			}
		}
		if !replaced {
			lock.Packs = append(lock.Packs, e)
		}
	}
	sort.Slice(lock.Packs, func(i, j int) bool { return lock.Packs[i].Name < lock.Packs[j].Name })
	out, err := json.MarshalIndent(lock, "", " ")
	if err != nil {
		return err
	}
	return os.WriteFile(*lockPath, append(out, '\n'), 0o644)
}

// ---- Samples ----

// sample is one listening sample: prompts played one after the other.
type sample struct {
	name  string
	parts []sampleItem
}

type sampleItem struct {
	key  string
	vars map[string]prompts.Value
}

func samplesFor() []sample {
	at := time.Date(2026, 11, 28, 14, 35, 0, 0, time.UTC)
	one := func(name, key string, vars map[string]prompts.Value) sample {
		return sample{name: name, parts: []sampleItem{{key, vars}}}
	}
	return []sample{
		{name: "01-menu", parts: []sampleItem{
			{"ivr.welcome", nil},
			{"ivr.option_sales", map[string]prompts.Value{"key": prompts.Key("1")}},
			{"ivr.option_support", map[string]prompts.Value{"key": prompts.Key("2")}},
			{"ivr.dial_extension", nil},
		}},
		one("02-queue-welcome", "queue.welcome", nil),
		{name: "03-queue-position-and-wait", parts: []sampleItem{
			{"queue.position", map[string]prompts.Value{"position": prompts.Number(3)}},
			{"queue.wait_minutes", map[string]prompts.Value{"minutes": prompts.Number(1)}},
		}},
		one("04-voicemail-greeting", "voicemail.greeting_unavailable", nil),
		{name: "05-voicemail-count", parts: []sampleItem{
			{"voicemail.new_messages", map[string]prompts.Value{"count": prompts.Number(1)}},
			{"voicemail.saved_messages", map[string]prompts.Value{"count": prompts.Number(21)}},
		}},
		{name: "06-voicemail-envelope", parts: []sampleItem{
			{"voicemail.message_number", map[string]prompts.Value{"number": prompts.Number(1)}},
			{"voicemail.envelope_received", map[string]prompts.Value{"date": prompts.Date(at), "time": prompts.Time(at)}},
			{"voicemail.envelope_from", map[string]prompts.Value{"number": prompts.Phone("+49 30 23125012")}},
			{"voicemail.envelope_length", map[string]prompts.Value{"duration": prompts.Duration(83 * time.Second)}},
		}},
		one("07-recording-notice", "recording.notice_key", map[string]prompts.Value{"key": prompts.Key("1")}),
		{name: "08-not-in-service", parts: []sampleItem{{"tone.error", nil}, {"error.not_in_service", nil}}},
		one("09-emergency-failsafe", "emergency.failsafe", nil),
		{name: "10-callback", parts: []sampleItem{
			{"queue.callback_number", map[string]prompts.Value{"number": prompts.Phone("030 23125099"), "key_yes": prompts.Key("1"), "key_other": prompts.Key("2")}},
		}},
	}
}

func cmdSamples(args []string) error {
	fs := flag.NewFlagSet("samples", flag.ExitOnError)
	out := fs.String("out", "", "folder for the samples")
	_ = fs.Parse(args)
	if *out == "" || fs.NArg() == 0 {
		return errors.New("samples needs -out and archives")
	}
	c, err := prompts.Load()
	if err != nil {
		return err
	}
	now := time.Date(2026, 12, 5, 18, 0, 0, 0, time.UTC)
	for _, path := range fs.Args() {
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		m, files, err := pack.Read(f)
		f.Close()
		if err != nil {
			return err
		}
		if m.Kind != pack.KindPrompts {
			continue
		}
		dir := filepath.Join(*out, m.Language)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		var index strings.Builder
		fmt.Fprintf(&index, "# %s %s (%s)\n\n", m.Name, m.Version, m.Voice.Name)
		for _, s := range samplesFor() {
			var pcm []float64
			var said []string
			for i, item := range s.parts {
				parts, err := c.Expand(m.Language, item.key, item.vars, now)
				if err != nil {
					return err
				}
				if i > 0 {
					pcm = append(pcm, audio.Silence(16000, 350).Samples...)
				}
				for j, p := range parts {
					if j > 0 {
						pcm = append(pcm, audio.Silence(16000, 40).Samples...)
					}
					b, ok := files[m.FilePath(p.Sound, audio.FormatSLN16)]
					if !ok {
						return fmt.Errorf("%s: no sound %s", m.Name, p.Sound)
					}
					pcm = append(pcm, audio.DecodeSLN16(b).Samples...)
					if snd := m.Sound(p.Sound); snd != nil && snd.Text != "" {
						said = append(said, snd.Text)
					}
				}
			}
			name := s.name + ".wav"
			if err := os.WriteFile(filepath.Join(dir, name), audio.WAV(audio.Signal{Rate: 16000, Samples: pcm}), 0o644); err != nil {
				return err
			}
			fmt.Fprintf(&index, "- %s: %s\n", name, strings.Join(said, " / "))
		}
		if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte(index.String()), 0o644); err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "samples of %s in %s\n", m.Name, dir)
	}
	return nil
}
