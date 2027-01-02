package transcripts

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/audio"
	"github.com/neo-stk/neopbx/neopbx-server/console/store/storetest"
	"github.com/neo-stk/neopbx/neopbx-server/speech"
)

// toneTTS speaks every text as a 16 kHz tone of 300 ms and counts the
// calls.
type toneTTS struct{ calls atomic.Int32 }

func (f *toneTTS) Speak(ctx context.Context, req speech.SpeakRequest) ([]byte, error) {
	f.calls.Add(1)
	pcm := make([]int16, 16000*3/10)
	for i := range pcm {
		pcm[i] = int16((i % 40) * 500)
	}
	return audio.WAVFromPCM(16000, pcm), nil
}

func TestCallFlowsSpeakAndListenThroughTheSpeechSettings(t *testing.T) {
	e := newEnv(t, storetest.Migrated(t), nil)
	tts := &toneTTS{}
	e.svc.reg.Add("fake-tts", func(set speech.Settings, role speech.Role) (speech.Engine, error) {
		return speech.Engine{Name: "fake-tts", Model: "tone", TTS: tts}, nil
	})
	spool := t.TempDir()
	f := &FlowSpeech{Service: e.svc, MediaDir: e.media, SpoolDir: spool}
	ctx := context.Background()

	// Text to speech is off by default: nothing is spoken.
	if _, err := f.Synthesize(ctx, "en", "Your order has shipped."); !errors.Is(err, speech.ErrOff) {
		t.Fatalf("with text to speech off: %v", err)
	}
	set := e.svc.Settings()
	set.TextToSpeech = "fake-tts"
	e.svc.Apply(set)

	ref, err := f.Synthesize(ctx, "en", "Your order has shipped.")
	if err != nil {
		t.Fatal(err)
	}
	path, ok := strings.CutPrefix(ref, "sound:")
	if !ok || !strings.HasPrefix(path, filepath.Join(e.media, "speech-cache")+string(filepath.Separator)) {
		t.Fatalf("media reference %q", ref)
	}
	raw, err := os.ReadFile(path + ".wav")
	if err != nil {
		t.Fatal(err)
	}
	s, err := audio.ReadWAV(raw, 0)
	if err != nil || s.Rate != 8000 || s.Duration() < 250*time.Millisecond {
		t.Fatalf("the spoken file: rate %d, %v, %v", s.Rate, s.Duration(), err)
	}
	// The same text again comes from the cache; another one is spoken.
	if again, err := f.Synthesize(ctx, "en", "Your order has shipped."); err != nil || again != ref {
		t.Fatalf("again: %q, %v", again, err)
	}
	if other, err := f.Synthesize(ctx, "de", "Your order has shipped."); err != nil || other == ref {
		t.Fatalf("in another language: %q, %v", other, err)
	}
	if n := tts.calls.Load(); n != 2 {
		t.Fatalf("the engine spoke %d times, want 2", n)
	}

	// Speech input: the local engine (tones here) hears the recording.
	if !f.CanRecognize() {
		t.Fatal("speech to text is ready")
	}
	dir := filepath.Join(spool, "recording", "callflows")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "7-call-1.wav"), audio.WAVFromPCM(8000, tone(900, time.Second)), 0o640); err != nil {
		t.Fatal(err)
	}
	if text, err := f.Recognize(ctx, "en", "callflows/7-call-1"); err != nil || text != "high" {
		t.Fatalf("recognized %q, %v", text, err)
	}
	// A file next to the recording folder is never read.
	if err := os.WriteFile(filepath.Join(spool, "other.wav"), audio.WAVFromPCM(8000, tone(900, time.Second)), 0o640); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "../other", "/etc/passwd", "callflows/missing"} {
		if _, err := f.Recognize(ctx, "en", bad); !errors.Is(err, ErrNoRecording) {
			t.Errorf("recording %q: %v", bad, err)
		}
	}
	set.Transcription = speech.EngineOff
	e.svc.Apply(set)
	if f.CanRecognize() {
		t.Fatal("speech to text is off")
	}
}
