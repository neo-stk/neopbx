package whisper

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/audio"
	"github.com/neo-stk/neopbx/neopbx-server/speech"
	"github.com/neo-stk/neopbx/neopbx-server/speech/speechtest"
)

// realEngine is the installed engine the Speech engine workflow points
// the tests at: NEOPBX_TEST_SPEECH_DIR is a speech folder with the
// helper and a model, NEOPBX_TEST_SPEECH_MODEL the model's name (tiny by
// default), NEOPBX_TEST_SOUND_PACKS a folder with the English and German
// sound packs. Without them the tests are skipped.
//
// NEOPBX_TEST_SPEECH_ARCHIVE instead of the folder names an engine
// archive as docker/whisper/build.sh makes it: the test installs it the
// way the server does and downloads the model from its pinned source, so
// the run also proves the archive's layout and the model's pin.
func realEngine(t *testing.T) (*Engine, string) {
	t.Helper()
	dir, packs := os.Getenv("NEOPBX_TEST_SPEECH_DIR"), os.Getenv("NEOPBX_TEST_SOUND_PACKS")
	archive := os.Getenv("NEOPBX_TEST_SPEECH_ARCHIVE")
	if (dir == "" && archive == "") || packs == "" {
		t.Skip("NEOPBX_TEST_SPEECH_DIR or NEOPBX_TEST_SPEECH_ARCHIVE, and NEOPBX_TEST_SOUND_PACKS, are not set")
	}
	set := speech.DefaultSettings()
	set.Local.Model = "tiny"
	if m := os.Getenv("NEOPBX_TEST_SPEECH_MODEL"); m != "" {
		set.Local.Model = m
	}
	if dir == "" {
		installed.Do(func() { installed.dir, installed.err = installForTest(archive, set.Local.Model) })
		if installed.err != nil {
			t.Fatal(installed.err)
		}
		dir = installed.dir
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	e, err := New(dir, self, set)
	if err != nil {
		t.Fatal(err)
	}
	return e, packs
}

var installed struct {
	sync.Once
	dir string
	err error
}

// installForTest installs an engine archive and a model into a new
// folder. NEOPBX_TEST_SPEECH_MODELS may name a folder that holds the
// model's file already, to save the download.
func installForTest(archive, model string) (string, error) {
	m, ok := speech.ModelByName(model)
	if !ok {
		return "", fmt.Errorf("no model %q", model)
	}
	dir, err := os.MkdirTemp("", "neopbx-speech-test-")
	if err != nil {
		return "", err
	}
	f, err := os.Open(archive)
	if err != nil {
		return "", err
	}
	defer f.Close()
	l, err := ReadLock()
	if err != nil {
		return "", err
	}
	if err := InstallArchive(dir, f, l.Source.Tag); err != nil {
		return "", fmt.Errorf("install %s: %w", archive, err)
	}
	if cache := os.Getenv("NEOPBX_TEST_SPEECH_MODELS"); cache != "" {
		if _, err := os.Stat(filepath.Join(cache, m.File)); err == nil {
			return dir, InstallModelFile(dir, m, filepath.Join(cache, m.File))
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	return dir, InstallModel(ctx, http.DefaultClient, dir, m, nil)
}

// maxWER is the word error rate a model may reach on the packs' voices:
// the small models make mistakes, but a broken pipeline (wrong sample
// rate, wrong channel, wrong language) gives far worse.
func maxWER(t *testing.T, lang string) float64 {
	if v := os.Getenv("NEOPBX_TEST_SPEECH_MAX_WER_" + lang); v != "" {
		f, err := strconv.ParseFloat(v, 64)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	return map[string]float64{"en": 0.2, "de": 0.25}[lang]
}

func TestLocalEngineTranscribesEnglishAndGerman(t *testing.T) {
	e, packs := realEngine(t)
	for _, lang := range []string{"en", "de"} {
		wav, text, err := speechtest.Mono(packs, lang, speechtest.Keys...)
		if err != nil {
			t.Fatal(err)
		}
		// The way a voicemail arrives: 8 kHz from the call, then the
		// server's own preparation back to 16 kHz.
		s, _ := audio.ReadWAV(wav, 0)
		call := audio.WAV(audio.Resample(s, 8000))
		ch, err := speech.PrepareMono(call, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		for _, mode := range []string{lang, ""} {
			start := time.Now()
			got, err := e.Transcribe(context.Background(), speech.TranscribeRequest{WAV: ch.WAV, DurationMS: ch.DurationMS, Language: mode})
			if err != nil {
				t.Fatalf("%s (language %q): %v", lang, mode, err)
			}
			wer := speech.WordErrorRate(text, got.Text)
			t.Logf("%s, language %q, model %s, %d ms of audio in %v: WER %.2f, heard %s: %q", lang, mode, e.Model.Name,
				ch.DurationMS, time.Since(start).Round(time.Millisecond), wer, got.Language, got.Text)
			if wer > maxWER(t, lang) {
				t.Errorf("%s: word error rate %.2f over %.2f\nsaid:  %s\nheard: %s", lang, wer, maxWER(t, lang), text, got.Text)
			}
			if got.Language != lang {
				t.Errorf("%s: language %q", lang, got.Language)
			}
			words := 0
			for _, s := range got.Segments {
				words += len(s.Words)
				for _, w := range s.Words {
					if w.EndMS < w.StartMS || w.EndMS > ch.DurationMS+1000 {
						t.Errorf("%s: word %+v out of the audio", lang, w)
					}
				}
			}
			if words < len(speech.Words(text))/2 {
				t.Errorf("%s: only %d words with times", lang, words)
			}
		}
	}
}

func TestLocalEngineKeepsTheChannelsOfAStereoRecording(t *testing.T) {
	e, packs := realEngine(t)
	m, files, err := speechtest.Pack(packs, "en")
	if err != nil {
		t.Fatal(err)
	}
	list, err := speechtest.Prompts(m, files, "unavailable.person", "queue.leave_message")
	if err != nil {
		t.Fatal(err)
	}
	// The first party speaks, then the second, as in a call.
	first := speechtest.Downsample8k(list[0].PCM)
	second := append(make([]int16, len(first)+4000), speechtest.Downsample8k(list[1].PCM)...)
	wav := speech.StereoWAV(8000, first, second)
	chans, err := speech.SplitChannels(wav, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	parts := map[int]speech.Transcript{}
	for _, c := range chans {
		got, err := e.Transcribe(context.Background(), speech.TranscribeRequest{WAV: c.WAV, DurationMS: c.DurationMS, Language: "en"})
		if err != nil {
			t.Fatal(err)
		}
		parts[c.Number] = got
	}
	merged := speech.MergeChannels(parts)
	if len(merged.Segments) < 2 || merged.Segments[0].Channel != 1 || merged.Segments[len(merged.Segments)-1].Channel != 2 {
		t.Fatalf("segments: %+v", merged.Segments)
	}
	// Each channel is one short sentence, where a single misheard word
	// already costs a tenth; a channel with the other party's words or
	// none comes near 1. So the bound here is looser than for the long
	// sample above.
	for ch, want := range map[int]string{1: list[0].Text, 2: list[1].Text} {
		if wer := speech.WordErrorRate(want, parts[ch].Text); wer > max(maxWER(t, "en"), 0.4) {
			t.Errorf("channel %d: WER %.2f, heard %q", ch, wer, parts[ch].Text)
		}
	}
}
