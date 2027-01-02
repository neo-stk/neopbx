package openai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/audio"
	"github.com/neo-stk/neopbx/neopbx-server/console/ssrfguard"
	"github.com/neo-stk/neopbx/neopbx-server/speech"
)

// fake is a service that speaks the OpenAI API, as far as NeoPBX uses
// it, and keeps what it was sent.
type fake struct {
	mu       sync.Mutex
	requests []*http.Request
	forms    []map[string][]string
	bodies   []map[string]any
	// fail answers the first n requests with this status.
	failStatus int
	failCount  int
	verbose    bool
}

func (f *fake) handler(t *testing.T) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.requests = append(f.requests, r)
		fail := f.failCount > 0
		if fail {
			f.failCount--
		}
		f.mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer sk-test" {
			w.WriteHeader(401)
			_, _ = io.WriteString(w, `{"error":{"message":"Incorrect API key provided"}}`)
			return
		}
		if fail {
			w.WriteHeader(f.failStatus)
			_, _ = io.WriteString(w, `{"error":{"message":"try later"}}`)
			return
		}
		switch r.URL.Path {
		case "/v1/audio/transcriptions":
			if err := r.ParseMultipartForm(32 << 20); err != nil {
				t.Errorf("not multipart: %v", err)
			}
			f.mu.Lock()
			f.forms = append(f.forms, r.MultipartForm.Value)
			f.mu.Unlock()
			if r.FormValue("response_format") == "verbose_json" && !f.verbose {
				w.WriteHeader(400)
				_, _ = io.WriteString(w, `{"error":{"message":"response_format 'verbose_json' is not compatible with this model"}}`)
				return
			}
			if r.FormValue("response_format") == "json" {
				_, _ = io.WriteString(w, `{"text":"Hallo, hier ist Anna."}`)
				return
			}
			_, _ = io.WriteString(w, `{"text":"Hallo, hier ist Anna. Bitte ruf zurück.","language":"german","segments":[
				{"start":0.0,"end":1.5,"text":" Hallo, hier ist Anna."},{"start":1.8,"end":3.2,"text":" Bitte ruf zurück."}],
				"words":[{"word":"Hallo","start":0.0,"end":0.4},{"word":"hier","start":0.5,"end":0.7},{"word":"Bitte","start":1.8,"end":2.1}]}`)
		case "/v1/chat/completions":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			f.mu.Lock()
			f.bodies = append(f.bodies, body)
			f.mu.Unlock()
			_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":" Anna bittet um Rückruf. "}}]}`)
		case "/v1/audio/speech":
			s := audio.Signal{Rate: 24000, Samples: make([]float64, 24000)}
			w.Header().Set("Content-Type", "audio/wav")
			_, _ = w.Write(audio.WAV(s))
		case "/v1/models":
			_, _ = io.WriteString(w, `{"data":[{"id":"whisper-1"},{"id":"gpt-4o-mini"}]}`)
		default:
			w.WriteHeader(404)
		}
	})
}

func settings(base string) speech.ServiceSettings {
	return speech.ServiceSettings{BaseURL: base + "/v1", APIKey: "sk-test", SpeechModel: "whisper-1", TextModel: "gpt-4o-mini",
		VoiceModel: "tts-1", AllowPrivate: true, TimeoutSeconds: 10, MaxUploadBytes: 1 << 20, Retries: 2}
}

func client(t *testing.T, set speech.ServiceSettings) *Client {
	t.Helper()
	c, err := New(set)
	if err != nil {
		t.Fatal(err)
	}
	c.Sleep = func(ctx context.Context, d time.Duration) error { return nil }
	return c
}

func TestTranscribeReadsSegmentsAndWords(t *testing.T) {
	f := &fake{verbose: true}
	srv := httptest.NewServer(f.handler(t))
	defer srv.Close()
	c := client(t, settings(srv.URL))
	got, err := c.Transcribe(context.Background(), speech.TranscribeRequest{WAV: []byte("RIFF...."), Language: "de"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Language != "de" || len(got.Segments) != 2 || got.Text != "Hallo, hier ist Anna. Bitte ruf zurück." {
		t.Fatalf("transcript %+v", got)
	}
	if len(got.Segments[0].Words) != 2 || len(got.Segments[1].Words) != 1 || got.Segments[1].StartMS != 1800 {
		t.Fatalf("words: %+v", got.Segments)
	}
	form := f.forms[0]
	if form["model"][0] != "whisper-1" || form["language"][0] != "de" || len(form["timestamp_granularities[]"]) != 2 {
		t.Fatalf("form %v", form)
	}
}

func TestTranscribeFallsBackToPlainJSON(t *testing.T) {
	f := &fake{}
	srv := httptest.NewServer(f.handler(t))
	defer srv.Close()
	got, err := client(t, settings(srv.URL)).Transcribe(context.Background(), speech.TranscribeRequest{WAV: []byte("RIFF"), Language: "de"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Text != "Hallo, hier ist Anna." || got.Language != "de" || len(f.forms) != 2 || f.forms[1]["response_format"][0] != "json" {
		t.Fatalf("got %+v after %d requests", got, len(f.forms))
	}
}

func TestRetriesPassingFailuresOnly(t *testing.T) {
	f := &fake{verbose: true, failStatus: 503, failCount: 2}
	srv := httptest.NewServer(f.handler(t))
	defer srv.Close()
	set := settings(srv.URL)
	if _, err := client(t, set).Transcribe(context.Background(), speech.TranscribeRequest{WAV: []byte("RIFF")}); err != nil {
		t.Fatalf("two 503 then a success: %v", err)
	}
	if len(f.requests) != 3 {
		t.Fatalf("%d requests, want 3", len(f.requests))
	}
	f.failCount, f.requests = 3, nil
	_, err := client(t, set).Transcribe(context.Background(), speech.TranscribeRequest{WAV: []byte("RIFF")})
	var se *StatusError
	if !errors.As(err, &se) || se.Status != 503 || len(f.requests) != 3 {
		t.Fatalf("three 503: %v after %d requests", err, len(f.requests))
	}
	// A wrong key is not tried again.
	f.requests = nil
	set.APIKey = "sk-wrong"
	_, err = client(t, set).Generate(context.Background(), speech.GenerateRequest{System: "s", Input: "i"})
	if !errors.Is(err, ErrService) || len(f.requests) != 1 || !strings.Contains(err.Error(), "Incorrect API key") {
		t.Fatalf("wrong key: %v after %d requests", err, len(f.requests))
	}
}

func TestLimits(t *testing.T) {
	f := &fake{verbose: true}
	srv := httptest.NewServer(f.handler(t))
	defer srv.Close()
	set := settings(srv.URL)
	set.MaxUploadBytes = 1 << 20
	big := make([]byte, 1<<20+1)
	if _, err := client(t, set).Transcribe(context.Background(), speech.TranscribeRequest{WAV: big}); !errors.Is(err, speech.ErrTooLarge) {
		t.Fatalf("too large: %v", err)
	}
	if len(f.requests) != 0 {
		t.Fatal("an upload over the limit was sent")
	}
	// A service that does not answer in time.
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(3 * time.Second):
		}
	}))
	defer slow.Close()
	set = settings(slow.URL)
	set.TimeoutSeconds = 1
	set.Retries = 0
	start := time.Now()
	if _, err := client(t, set).Generate(context.Background(), speech.GenerateRequest{}); err == nil {
		t.Fatal("no error from a service that never answers")
	}
	if time.Since(start) > 2500*time.Millisecond {
		t.Fatalf("the timeout did not end the request: %v", time.Since(start))
	}
}

func TestPrivateAddressesNeedTheAdminsAllow(t *testing.T) {
	f := &fake{verbose: true}
	srv := httptest.NewServer(f.handler(t)) // on 127.0.0.1
	defer srv.Close()
	set := settings(srv.URL)
	set.AllowPrivate = false
	set.BaseURL = strings.Replace(set.BaseURL, "http://", "https://", 1)
	c, err := New(set)
	if err != nil {
		t.Fatal(err)
	}
	c.Sleep = func(context.Context, time.Duration) error { return nil }
	_, err = c.Generate(context.Background(), speech.GenerateRequest{System: "s", Input: "i"})
	if !errors.Is(err, ssrfguard.ErrBlocked) {
		t.Fatalf("a local address without the allow: %v", err)
	}
	if len(f.requests) != 0 {
		t.Fatal("the request reached the local server")
	}
	// Plain http needs the allow too.
	set.BaseURL = srv.URL + "/v1"
	if _, err := New(set); !errors.Is(err, speech.ErrNotReady) {
		t.Fatalf("http without the allow: %v", err)
	}
}

func TestGenerateAndSpeak(t *testing.T) {
	f := &fake{verbose: true}
	srv := httptest.NewServer(f.handler(t))
	defer srv.Close()
	c := client(t, settings(srv.URL))
	text, err := c.Generate(context.Background(), speech.GenerateRequest{System: "Summarise.", Input: "Anna: Bitte ruf zurück.", MaxTokens: 300})
	if err != nil || text != "Anna bittet um Rückruf." {
		t.Fatalf("generate: %q %v", text, err)
	}
	b := f.bodies[0]
	msgs := b["messages"].([]any)
	if b["model"] != "gpt-4o-mini" || len(msgs) != 2 || msgs[0].(map[string]any)["role"] != "system" || b["max_tokens"].(float64) != 300 {
		t.Fatalf("chat body %v", b)
	}
	wav, err := c.Speak(context.Background(), speech.SpeakRequest{Text: "Hallo"})
	if err != nil {
		t.Fatal(err)
	}
	s, err := audio.ReadWAV(wav, 0)
	if err != nil || s.Rate != speech.SampleRate || s.DurationMS() != 1000 {
		t.Fatalf("speech: rate %d, %d ms, %v", s.Rate, s.DurationMS(), err)
	}
	n, err := c.Check(context.Background())
	if err != nil || n != 2 {
		t.Fatalf("check: %d %v", n, err)
	}
}

func TestFactoryMarksTheEngineAsLeaving(t *testing.T) {
	set := speech.DefaultSettings()
	set.Service = settings("https://api.example.org")
	set.TextGeneration = speech.EngineOpenAI
	reg := speech.NewRegistry()
	reg.Add(speech.EngineOpenAI, Factory())
	e, err := reg.Engine(set, speech.RoleTextGeneration)
	if err != nil || !e.Leaves || e.Text == nil || e.Model != "gpt-4o-mini" {
		t.Fatalf("engine %+v %v", e, err)
	}
}
