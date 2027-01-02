// Package speechtest makes speech samples for the tests of the speech
// engines from NeoPBX's own sound packs: the prompts are spoken by the
// packs' local voices, so no third-party recording is needed and the
// words are known exactly.
package speechtest

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/neo-stk/neopbx/neopbx-server/audio"
	"github.com/neo-stk/neopbx/neopbx-server/prompts/pack"
)

// Keys are the prompts a sample is made of: whole sentences without
// placeholders that exist in English and German.
var Keys = []string{"unavailable.person", "error.all_lines_busy", "hours.holiday", "queue.leave_message", "ivr.welcome"}

// Pack reads the sound pack archive of a language from a folder of
// archives (<name>-<version>.tar.gz, as docker/fetch-sounds.sh fetches
// them).
func Pack(dir, lang string) (*pack.Manifest, map[string][]byte, error) {
	matches, err := filepath.Glob(filepath.Join(dir, lang+"-*.tar.gz"))
	if err != nil || len(matches) == 0 {
		return nil, nil, fmt.Errorf("speechtest: no %s pack in %s", lang, dir)
	}
	f, err := os.Open(matches[0])
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	return pack.Read(f)
}

// Speech is one prompt's 16 kHz samples and text.
type Speech struct {
	PCM  []int16
	Text string
}

// Prompts reads the 16 kHz sounds of keys from a pack.
func Prompts(m *pack.Manifest, files map[string][]byte, keys ...string) ([]Speech, error) {
	var out []Speech
	for _, k := range keys {
		s := m.Sound(k)
		if s == nil {
			return nil, fmt.Errorf("speechtest: the pack has no %s", k)
		}
		data, ok := files[m.FilePath(k, "sln16")]
		if !ok {
			return nil, fmt.Errorf("speechtest: the pack has no 16 kHz file of %s", k)
		}
		out = append(out, Speech{PCM: audio.ReadSLN(data), Text: s.Text})
	}
	return out, nil
}

// Join puts prompts one after another with gap milliseconds of silence
// between them and returns the samples and the whole text.
func Join(list []Speech, gapMS int) ([]int16, string) {
	var pcm []int16
	var text []string
	gap := make([]int16, 16*gapMS)
	for i, s := range list {
		if i > 0 {
			pcm = append(pcm, gap...)
		}
		pcm = append(pcm, s.PCM...)
		text = append(text, s.Text)
	}
	return pcm, strings.Join(text, " ")
}

// Mono is a sample of keys from the pack of lang as a 16 kHz WAV file,
// with its text.
func Mono(dir, lang string, keys ...string) ([]byte, string, error) {
	m, files, err := Pack(dir, lang)
	if err != nil {
		return nil, "", err
	}
	list, err := Prompts(m, files, keys...)
	if err != nil {
		return nil, "", err
	}
	pcm, text := Join(list, 400)
	return audio.WAVFromPCM(16000, pcm), text, nil
}

// Downsample8k turns 16 kHz samples into 8 kHz ones, as a call's
// recording has them.
func Downsample8k(pcm []int16) []int16 {
	s := audio.Resample(audio.Signal{Rate: 16000, Samples: audio.Float(pcm)}, 8000)
	return audio.Int16(s.Samples)
}
