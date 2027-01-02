package transcripts

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/audio"
	"github.com/neo-stk/neopbx/neopbx-server/speech"
)

// FlowSpeech is the speech engine of call flows (callflows.Speech): text
// to speech for the text items of play, menu and input, and recognition
// for the speech input component. It uses the engines Settings › Speech
// chose; a role that is off or not ready answers an error, so a text item
// is left out and speech input takes its error port.
type FlowSpeech struct {
	Service *Service
	// MediaDir is the media folder Asterisk reads: spoken texts are kept
	// in its folder speech-cache, by a hash of the language, the voice and
	// the text, so a text is synthesized once.
	MediaDir string
	// SpoolDir is Asterisk's spool folder: the recordings speech input
	// makes are in its folder recording.
	SpoolDir string

	mu     sync.Mutex
	pruned time.Time
}

// Errors of the call flow speech.
var (
	ErrNoRecording = errors.New("transcripts: the recording is not there")
	ErrNoText      = errors.New("transcripts: no text to speak")
)

// FlowCacheKept is how long a spoken text stays in the cache after it was
// last used.
const FlowCacheKept = 30 * 24 * time.Hour

// MaxFlowText is the longest text a flow may have spoken, in characters.
const MaxFlowText = 1000

// MaxFlowInput is the longest speech input that is recognized.
const MaxFlowInput = 2 * time.Minute

// CanRecognize reports whether speech input can work now: an engine for
// speech to text is chosen and ready.
func (f *FlowSpeech) CanRecognize() bool { return f.Service.Ready(speech.RoleSpeechToText) }

// Synthesize speaks a text and answers the media reference Asterisk plays
// it by ("sound:" and the path without the extension).
func (f *FlowSpeech) Synthesize(ctx context.Context, language, text string) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", ErrNoText
	}
	if len([]rune(text)) > MaxFlowText {
		text = string([]rune(text)[:MaxFlowText])
	}
	eng, err := f.Service.Engine(speech.RoleTextToSpeech)
	if err != nil {
		return "", err
	}
	set := f.Service.Settings()
	sum := sha256.Sum256([]byte(eng.Name + "\x00" + eng.Model + "\x00" + set.Service.Voice + "\x00" + language + "\x00" + text))
	dir := filepath.Join(f.MediaDir, "speech-cache")
	base := filepath.Join(dir, hex.EncodeToString(sum[:16]))
	ref := "sound:" + base
	now := time.Now()
	if _, err := os.Stat(base + ".wav"); err == nil {
		_ = os.Chtimes(base+".wav", now, now)
		return ref, nil
	}
	wav, err := eng.TTS.Speak(ctx, speech.SpeakRequest{Text: text, Language: language})
	if err != nil {
		return "", err
	}
	// Asterisk's "wav" is 8 kHz mono, which every call codec plays.
	s, err := audio.ReadWAV(wav, 10*time.Minute)
	if err != nil {
		return "", fmt.Errorf("transcripts: the spoken text is no WAV file: %w", err)
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(dir, ".speak-")
	if err != nil {
		return "", err
	}
	_, werr := tmp.Write(audio.WAV(audio.Resample(s, 8000)))
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr, os.Chmod(tmp.Name(), 0o640)); err != nil {
		os.Remove(tmp.Name())
		return "", err
	}
	if err := os.Rename(tmp.Name(), base+".wav"); err != nil {
		os.Remove(tmp.Name())
		return "", err
	}
	f.prune(dir, now)
	return ref, nil
}

// prune deletes cached texts not used for FlowCacheKept, at most once an
// hour.
func (f *FlowSpeech) prune(dir string, now time.Time) {
	f.mu.Lock()
	if now.Sub(f.pruned) < time.Hour {
		f.mu.Unlock()
		return
	}
	f.pruned = now
	f.mu.Unlock()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		info, err := e.Info()
		if err == nil && info.Mode().IsRegular() && now.Sub(info.ModTime()) > FlowCacheKept {
			os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

// Recognize turns a recording speech input made (a name in Asterisk's
// recording folder, recorded as WAV) into text.
func (f *FlowSpeech) Recognize(ctx context.Context, language, recording string) (string, error) {
	clean := filepath.Clean(filepath.FromSlash(recording))
	if recording == "" || filepath.IsAbs(clean) || strings.HasPrefix(clean, "..") {
		return "", ErrNoRecording
	}
	eng, err := f.Service.Engine(speech.RoleSpeechToText)
	if err != nil {
		return "", err
	}
	raw, err := os.ReadFile(filepath.Join(f.SpoolDir, "recording", clean+".wav"))
	if err != nil {
		return "", ErrNoRecording
	}
	ch, err := speech.PrepareMono(raw, MaxFlowInput)
	if err != nil {
		return "", err
	}
	t, err := eng.STT.Transcribe(ctx, speech.TranscribeRequest{WAV: ch.WAV, DurationMS: ch.DurationMS, Language: language})
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(t.Text), nil
}
