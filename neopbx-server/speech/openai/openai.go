// Package openai is NeoPBX's engine for any service that speaks the
// OpenAI API: OpenAI itself, another provider, or a model server in the
// admin's own network (a local language model behind an OpenAI-compatible
// server). It fills all three roles: speech to text through
// /audio/transcriptions, text generation through /chat/completions and
// text to speech through /audio/speech.
//
// It is the only engine that sends audio or text off the server, and the
// registry makes it only for a role an admin set to it. Every connection
// goes through the SSRF guard: public addresses only, unless the admin
// allowed private networks for a server of their own. Requests have a
// timeout, uploads and answers a size limit, and a request that failed
// for a passing reason is tried again a few times.
package openai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/audio"
	"github.com/neo-stk/neopbx/neopbx-server/console/ssrfguard"
	"github.com/neo-stk/neopbx/neopbx-server/speech"
)

// Answer limits: what the service may send back.
const (
	maxTranscriptAnswer = 8 << 20
	maxTextAnswer       = 1 << 20
	maxSpeechAnswer     = 32 << 20
	maxErrorAnswer      = 16 << 10
)

// privateNetworks are the networks "allow private addresses" opens: the
// private ranges, this host and the shared range VPNs use. Link-local
// addresses and the cloud metadata services stay closed.
var privateNetworks = []netip.Prefix{
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("::1/128"),
	netip.MustParsePrefix("fc00::/7"),
}

// Client talks to one service.
type Client struct {
	set  speech.ServiceSettings
	base string
	http *http.Client
	// Sleep waits between tries; tests replace it.
	Sleep func(ctx context.Context, d time.Duration) error
}

// ErrService is a refusal of the service that trying again does not fix
// (a wrong key, an unknown model, a bad request).
var ErrService = errors.New("openai: the service refused the request")

// StatusError is an answer of the service that is not a success.
type StatusError struct {
	Status  int
	Message string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("openai: the service answered %d: %s", e.Status, e.Message)
}

// Is makes errors.Is(err, ErrService) true for refusals not worth a retry.
func (e *StatusError) Is(target error) bool {
	return target == ErrService && !retryable(e.Status)
}

// New makes a client for the settings.
func New(set speech.ServiceSettings) (*Client, error) {
	if set.BaseURL == "" {
		return nil, fmt.Errorf("%w: the service has no address", speech.ErrNotReady)
	}
	u, err := ssrfguard.CheckURL(set.BaseURL, set.AllowPrivate)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", speech.ErrNotReady, err)
	}
	p := ssrfguard.Policy{}
	if set.AllowPrivate {
		p.Allowed = privateNetworks
	}
	timeout := time.Duration(set.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 2 * time.Minute
	}
	return &Client{set: set, base: strings.TrimRight(u.String(), "/"), http: p.HTTPClient(timeout), Sleep: sleep}, nil
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Factory is the registry's factory of the service's engine.
func Factory() speech.Factory {
	return func(set speech.Settings, role speech.Role) (speech.Engine, error) {
		c, err := New(set.Service)
		if err != nil {
			return speech.Engine{}, err
		}
		e := speech.Engine{Name: speech.EngineOpenAI, Leaves: true}
		switch role {
		case speech.RoleSpeechToText:
			e.STT, e.Model = c, set.Service.SpeechModel
		case speech.RoleTextGeneration:
			e.Text, e.Model = c, set.Service.TextModel
		case speech.RoleTextToSpeech:
			e.TTS, e.Model = c, set.Service.VoiceModel
		}
		return e, nil
	}
}

func retryable(status int) bool {
	return status == http.StatusTooManyRequests || status == http.StatusRequestTimeout || (status >= 500 && status <= 599)
}

// do sends a request made by mk, tries again on a passing failure and
// returns the answer's body, read up to limit bytes.
func (c *Client) do(ctx context.Context, limit int64, mk func() (*http.Request, error)) ([]byte, error) {
	var last error
	for attempt := 0; attempt <= c.set.Retries; attempt++ {
		if attempt > 0 {
			wait := time.Duration(1<<(attempt-1)) * time.Second
			var se *StatusError
			if errors.As(last, &se) && se.Status == http.StatusTooManyRequests {
				wait = max(wait, 5*time.Second)
			}
			if err := c.Sleep(ctx, wait); err != nil {
				return nil, err
			}
		}
		req, err := mk()
		if err != nil {
			return nil, err
		}
		if c.set.APIKey != "" {
			req.Header.Set("Authorization", "Bearer "+c.set.APIKey)
		}
		req.Header.Set("User-Agent", "NeoPBX")
		res, err := c.http.Do(req)
		if err != nil {
			if errors.Is(err, ssrfguard.ErrBlocked) || ctx.Err() != nil {
				return nil, err
			}
			last = err
			continue
		}
		body, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
		res.Body.Close()
		if err != nil {
			last = err
			continue
		}
		if res.StatusCode/100 != 2 {
			last = &StatusError{Status: res.StatusCode, Message: errorMessage(body)}
			if !retryable(res.StatusCode) {
				return nil, last
			}
			continue
		}
		if int64(len(body)) > limit {
			return nil, speech.ErrTooLarge
		}
		return body, nil
	}
	return nil, last
}

// errorMessage takes the message of an OpenAI error answer, cut short.
func errorMessage(body []byte) string {
	var e struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	msg := ""
	if json.Unmarshal(body, &e) == nil {
		msg = e.Error.Message
	}
	if msg == "" {
		msg = string(body)
	}
	if len(msg) > 300 {
		msg = msg[:300]
	}
	return strings.TrimSpace(strings.ToValidUTF8(msg, ""))
}

// transcription is the verbose answer of /audio/transcriptions; a service
// that answers only {"text"} fills Text alone.
type transcription struct {
	Text     string `json:"text"`
	Language string `json:"language"`
	Segments []struct {
		Start float64 `json:"start"`
		End   float64 `json:"end"`
		Text  string  `json:"text"`
	} `json:"segments"`
	Words []struct {
		Word  string  `json:"word"`
		Start float64 `json:"start"`
		End   float64 `json:"end"`
	} `json:"words"`
}

// Transcribe implements speech.Transcriber.
func (c *Client) Transcribe(ctx context.Context, req speech.TranscribeRequest) (speech.Transcript, error) {
	if int64(len(req.WAV)) > c.set.MaxUploadBytes {
		return speech.Transcript{}, speech.ErrTooLarge
	}
	format := "verbose_json"
	var body []byte
	var err error
	for {
		body, err = c.do(ctx, maxTranscriptAnswer, func() (*http.Request, error) {
			var b bytes.Buffer
			w := multipart.NewWriter(&b)
			_ = w.WriteField("model", c.set.SpeechModel)
			_ = w.WriteField("response_format", format)
			if format == "verbose_json" {
				_ = w.WriteField("timestamp_granularities[]", "segment")
				_ = w.WriteField("timestamp_granularities[]", "word")
			}
			if req.Language != "" {
				_ = w.WriteField("language", req.Language)
			}
			fw, err := w.CreateFormFile("file", "audio.wav")
			if err != nil {
				return nil, err
			}
			if _, err := fw.Write(req.WAV); err != nil {
				return nil, err
			}
			if err := w.Close(); err != nil {
				return nil, err
			}
			r, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/audio/transcriptions", &b)
			if err != nil {
				return nil, err
			}
			r.Header.Set("Content-Type", w.FormDataContentType())
			return r, nil
		})
		// Some models answer only "json": ask once more in that form.
		var se *StatusError
		if format == "verbose_json" && errors.As(err, &se) && se.Status == http.StatusBadRequest &&
			strings.Contains(strings.ToLower(se.Message), "response_format") {
			format = "json"
			continue
		}
		break
	}
	if err != nil {
		return speech.Transcript{}, err
	}
	var tr transcription
	if err := json.Unmarshal(body, &tr); err != nil {
		return speech.Transcript{}, fmt.Errorf("openai: the transcription is not JSON")
	}
	return toTranscript(tr, req.Language), nil
}

func ms(s float64) int64 { return int64(s*1000 + 0.5) }

func toTranscript(tr transcription, lang string) speech.Transcript {
	t := speech.Transcript{Language: languageCode(tr.Language), Segments: []speech.Segment{}}
	if t.Language == "" {
		t.Language = lang
	}
	for _, s := range tr.Segments {
		text := strings.TrimSpace(s.Text)
		if text == "" {
			continue
		}
		t.Segments = append(t.Segments, speech.Segment{StartMS: ms(s.Start), EndMS: ms(s.End), Text: text, Words: []speech.Word{}})
	}
	if len(t.Segments) == 0 && strings.TrimSpace(tr.Text) != "" {
		end := int64(0)
		if n := len(tr.Words); n > 0 {
			end = ms(tr.Words[n-1].End)
		}
		t.Segments = append(t.Segments, speech.Segment{EndMS: end, Text: strings.TrimSpace(tr.Text), Words: []speech.Word{}})
	}
	// Words go to the segment they fall in.
	for _, w := range tr.Words {
		start := ms(w.Start)
		for i := range t.Segments {
			s := &t.Segments[i]
			last := i == len(t.Segments)-1
			if start >= s.StartMS && (start < s.EndMS || last) {
				s.Words = append(s.Words, speech.Word{Text: strings.TrimSpace(w.Word), StartMS: start, EndMS: ms(w.End)})
				break
			}
		}
	}
	t.Text = speech.JoinSegments(t.Segments, nil)
	return t
}

// languageCode turns OpenAI's language names ("german") into codes; a
// code stays as it is.
func languageCode(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	names := map[string]string{"english": "en", "german": "de", "french": "fr", "spanish": "es", "italian": "it",
		"dutch": "nl", "polish": "pl", "portuguese": "pt", "turkish": "tr", "arabic": "ar", "russian": "ru",
		"ukrainian": "uk", "czech": "cs", "danish": "da", "swedish": "sv", "norwegian": "no", "finnish": "fi",
		"greek": "el", "hungarian": "hu", "romanian": "ro", "japanese": "ja", "chinese": "zh", "korean": "ko",
		"hebrew": "he", "persian": "fa", "croatian": "hr", "serbian": "sr", "bulgarian": "bg", "slovak": "sk"}
	if c, ok := names[s]; ok {
		return c
	}
	if len(s) == 2 || len(s) == 3 {
		return s
	}
	return ""
}

// Generate implements speech.Generator.
func (c *Client) Generate(ctx context.Context, req speech.GenerateRequest) (string, error) {
	payload := map[string]any{"model": c.set.TextModel, "messages": []map[string]string{
		{"role": "system", "content": req.System},
		{"role": "user", "content": req.Input},
	}}
	if req.MaxTokens > 0 {
		payload["max_tokens"] = req.MaxTokens
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	if int64(len(raw)) > c.set.MaxUploadBytes {
		return "", speech.ErrTooLarge
	}
	body, err := c.do(ctx, maxTextAnswer, func() (*http.Request, error) {
		r, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/chat/completions", bytes.NewReader(raw))
		if err == nil {
			r.Header.Set("Content-Type", "application/json")
		}
		return r, err
	})
	if err != nil {
		return "", err
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(body, &out); err != nil || len(out.Choices) == 0 {
		return "", errors.New("openai: the answer holds no text")
	}
	return strings.TrimSpace(out.Choices[0].Message.Content), nil
}

// Speak implements speech.Speaker: the service's WAV (or MP3) as mono
// 16-bit PCM at 16 kHz.
func (c *Client) Speak(ctx context.Context, req speech.SpeakRequest) ([]byte, error) {
	voice := req.Voice
	if voice == "" {
		voice = c.set.Voice
	}
	if voice == "" {
		voice = "alloy"
	}
	raw, err := json.Marshal(map[string]any{"model": c.set.VoiceModel, "input": req.Text, "voice": voice, "response_format": "wav"})
	if err != nil {
		return nil, err
	}
	body, err := c.do(ctx, maxSpeechAnswer, func() (*http.Request, error) {
		r, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/audio/speech", bytes.NewReader(raw))
		if err == nil {
			r.Header.Set("Content-Type", "application/json")
		}
		return r, err
	})
	if err != nil {
		return nil, err
	}
	s, err := audio.Read(body, 10*time.Minute)
	if err != nil {
		return nil, fmt.Errorf("openai: the speech is no audio this server reads")
	}
	if s.Rate != speech.SampleRate {
		s = audio.Resample(s, speech.SampleRate)
	}
	return audio.WAV(s), nil
}

// Check asks the service for its models, to see that the address and the
// key work. It answers the number of models it lists.
func (c *Client) Check(ctx context.Context) (int, error) {
	body, err := c.do(ctx, maxTextAnswer, func() (*http.Request, error) {
		return http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/models", nil)
	})
	if err != nil {
		return 0, err
	}
	var out struct {
		Data []json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return 0, errors.New("openai: the model list is not JSON")
	}
	return len(out.Data), nil
}
