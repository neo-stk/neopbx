package speech

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// SettingsKey is the row of server_config that holds the settings as
// JSON, with the service's key sealed.
const SettingsKey = "speech.settings"

// Settings are the speech settings of the server. The zero value is not
// valid; DefaultSettings gives the defaults and Check fills what a saved
// value lacks.
type Settings struct {
	// Transcription is the engine of speech to text: off, local or
	// openai. The default is the local engine, which does nothing until
	// it and a model are installed.
	Transcription string `json:"transcription"`
	// TranscribeVoicemail and TranscribeRecordings say what gets a
	// transcript.
	TranscribeVoicemail  bool `json:"transcribe_voicemail"`
	TranscribeRecordings bool `json:"transcribe_recordings"`
	// Language is "" to take the language of the box or the server, or
	// "auto" to let the engine detect it.
	Language string `json:"language"`

	// TextGeneration is the engine of summaries: off or openai.
	TextGeneration      string `json:"text_generation"`
	SummarizeVoicemail  bool   `json:"summarize_voicemail"`
	SummarizeRecordings bool   `json:"summarize_recordings"`
	// ScoreSentiment scores the mood of recorded calls (#601), in the same
	// departments as summaries.
	ScoreSentiment bool `json:"score_sentiment"`
	// SummaryDepartmentIDs are the departments whose voicemail and
	// recordings get summaries. Empty means none: summaries are off until
	// an admin names a department.
	SummaryDepartmentIDs []string `json:"summary_department_ids"`
	// SummaryPrompt replaces the built-in instructions for a summary; ""
	// takes them.
	SummaryPrompt string `json:"summary_prompt"`

	// TextToSpeech is the engine that speaks texts at run time: off or
	// openai.
	TextToSpeech string `json:"text_to_speech"`

	Local   LocalSettings   `json:"local"`
	Service ServiceSettings `json:"service"`
}

// LocalSettings are the local engine's settings.
type LocalSettings struct {
	// Model is the name of the model to use (Models).
	Model string `json:"model"`
	// Threads is how many CPU threads one job uses; 0 takes half the
	// server's cores, at least one.
	Threads int `json:"threads"`
	// Nice is the helper's nice level, 0 to 19: the higher, the less it
	// takes from calls when the CPU is busy.
	Nice int `json:"nice"`
	// MaxJobs is how many jobs run at once.
	MaxJobs int `json:"max_jobs"`
	// TimeBudgetSeconds is the longest one job may run; it is stopped
	// after it.
	TimeBudgetSeconds int `json:"time_budget_seconds"`
	// MaxAudioSeconds is the longest audio that gets a transcript.
	MaxAudioSeconds int `json:"max_audio_seconds"`
}

// ServiceSettings are the settings of a service that speaks the OpenAI
// API: OpenAI itself or another provider, or a server in the admin's own
// network.
type ServiceSettings struct {
	// BaseURL is the API's address up to and including the version,
	// "https://api.openai.com/v1".
	BaseURL string `json:"base_url"`
	// APIKey is the key in memory; the store holds it sealed and the API
	// never answers it.
	APIKey string `json:"api_key,omitempty"`
	// Model names for each role.
	SpeechModel string `json:"speech_to_text_model"`
	TextModel   string `json:"text_model"`
	VoiceModel  string `json:"text_to_speech_model"`
	Voice       string `json:"voice"`
	// AllowPrivate lets the server connect to an address of a private
	// network or this host, for a model server in the admin's network.
	// Without it only public addresses are reached.
	AllowPrivate bool `json:"allow_private"`
	// TimeoutSeconds limits one request.
	TimeoutSeconds int `json:"timeout_seconds"`
	// MaxUploadBytes is the largest audio sent in one request.
	MaxUploadBytes int64 `json:"max_upload_bytes"`
	// Retries is how often a request that failed for a passing reason
	// (a timeout, 429, a 5xx) is sent again.
	Retries int `json:"retries"`
}

// MaxSummaryPrompt is the longest summary prompt, in characters.
const MaxSummaryPrompt = 8000

// DefaultSettings are the settings of a new server: the local engine for
// transcripts of voicemail once it is installed, nothing else, and
// nothing that leaves the server.
func DefaultSettings() Settings {
	return Settings{
		Transcription:        EngineLocal,
		TranscribeVoicemail:  true,
		TextGeneration:       EngineOff,
		TextToSpeech:         EngineOff,
		SummaryDepartmentIDs: []string{},
		Local: LocalSettings{Model: "base", Threads: 0, Nice: 10, MaxJobs: 1, TimeBudgetSeconds: 600,
			MaxAudioSeconds: 3600},
		Service: ServiceSettings{TimeoutSeconds: 120, MaxUploadBytes: 25 << 20, Retries: 2},
	}
}

// FieldError names the setting Check refused.
type FieldError struct {
	Field string
}

func (e *FieldError) Error() string { return "speech: setting " + e.Field + " is not valid" }

// Is makes errors.Is(err, ErrSetting) true.
func (e *FieldError) Is(target error) bool { return target == ErrSetting }

// ErrSetting is the error of every refused setting.
var ErrSetting = errors.New("speech: a setting is not valid")

var (
	languageRE = regexp.MustCompile(`^[a-z]{2,3}$`)
	modelRE    = regexp.MustCompile(`^[A-Za-z0-9._:/@+-]{0,128}$`)
)

// Check checks the settings and fills what a saved value lacks with the
// defaults. It does not check that the service's address is reachable.
func (s Settings) Check() (Settings, error) {
	def := DefaultSettings()
	bad := func(field string) (Settings, error) { return s, &FieldError{Field: field} }
	if s.Transcription == "" {
		s.Transcription = def.Transcription
	}
	if !slices.Contains([]string{EngineOff, EngineLocal, EngineOpenAI}, s.Transcription) {
		return bad("transcription")
	}
	if s.TextGeneration == "" {
		s.TextGeneration = EngineOff
	}
	if !slices.Contains([]string{EngineOff, EngineOpenAI}, s.TextGeneration) {
		return bad("text_generation")
	}
	if s.TextToSpeech == "" {
		s.TextToSpeech = EngineOff
	}
	if !slices.Contains([]string{EngineOff, EngineOpenAI}, s.TextToSpeech) {
		return bad("text_to_speech")
	}
	if s.Language != "" && s.Language != "auto" && !languageRE.MatchString(s.Language) {
		return bad("language")
	}
	if s.SummaryDepartmentIDs == nil {
		s.SummaryDepartmentIDs = []string{}
	}
	seen := map[string]bool{}
	ids := []string{}
	for _, id := range s.SummaryDepartmentIDs {
		if n, err := strconv.ParseInt(id, 10, 64); err != nil || n <= 0 {
			return bad("summary_department_ids")
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	s.SummaryDepartmentIDs = ids
	if utf8.RuneCountInString(s.SummaryPrompt) > MaxSummaryPrompt {
		return bad("summary_prompt")
	}
	s.SummaryPrompt = strings.TrimSpace(s.SummaryPrompt)

	l := &s.Local
	if l.Model == "" {
		l.Model = def.Local.Model
	}
	if _, ok := ModelByName(l.Model); !ok {
		return bad("local.model")
	}
	if l.Threads < 0 || l.Threads > 64 {
		return bad("local.threads")
	}
	if l.Nice < 0 || l.Nice > 19 {
		return bad("local.nice")
	}
	if l.MaxJobs == 0 {
		l.MaxJobs = def.Local.MaxJobs
	}
	if l.MaxJobs < 1 || l.MaxJobs > 4 {
		return bad("local.max_jobs")
	}
	if l.TimeBudgetSeconds == 0 {
		l.TimeBudgetSeconds = def.Local.TimeBudgetSeconds
	}
	if l.TimeBudgetSeconds < 30 || l.TimeBudgetSeconds > 6*3600 {
		return bad("local.time_budget_seconds")
	}
	if l.MaxAudioSeconds == 0 {
		l.MaxAudioSeconds = def.Local.MaxAudioSeconds
	}
	if l.MaxAudioSeconds < 10 || l.MaxAudioSeconds > 4*3600 {
		return bad("local.max_audio_seconds")
	}

	v := &s.Service
	v.BaseURL = strings.TrimRight(strings.TrimSpace(v.BaseURL), "/")
	if v.BaseURL != "" {
		u, err := url.Parse(v.BaseURL)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil ||
			u.RawQuery != "" || u.Fragment != "" || len(v.BaseURL) > 512 {
			return bad("service.base_url")
		}
		// Plain http only to a server in the admin's own network: the key
		// and the audio never cross the internet unencrypted.
		if u.Scheme == "http" && !v.AllowPrivate {
			return bad("service.base_url")
		}
	}
	if strings.ContainsAny(v.APIKey, "\r\n") || len(v.APIKey) > 4096 {
		return bad("service.api_key")
	}
	for name, m := range map[string]string{"service.speech_to_text_model": v.SpeechModel, "service.text_model": v.TextModel,
		"service.text_to_speech_model": v.VoiceModel, "service.voice": v.Voice} {
		if !modelRE.MatchString(m) {
			return bad(name)
		}
	}
	if v.TimeoutSeconds == 0 {
		v.TimeoutSeconds = def.Service.TimeoutSeconds
	}
	if v.TimeoutSeconds < 5 || v.TimeoutSeconds > 1800 {
		return bad("service.timeout_seconds")
	}
	if v.MaxUploadBytes == 0 {
		v.MaxUploadBytes = def.Service.MaxUploadBytes
	}
	if v.MaxUploadBytes < 1<<20 || v.MaxUploadBytes > 1<<30 {
		return bad("service.max_upload_bytes")
	}
	if v.Retries < 0 || v.Retries > 5 {
		return bad("service.retries")
	}

	// A role on the service needs its address and its model.
	if s.Transcription == EngineOpenAI && (v.BaseURL == "" || v.SpeechModel == "") {
		return bad("transcription")
	}
	if s.TextGeneration == EngineOpenAI && (v.BaseURL == "" || v.TextModel == "") {
		return bad("text_generation")
	}
	if s.TextToSpeech == EngineOpenAI && (v.BaseURL == "" || v.VoiceModel == "") {
		return bad("text_to_speech")
	}
	return s, nil
}

// EngineFor names the engine the settings chose for a role.
func (s Settings) EngineFor(role Role) string {
	switch role {
	case RoleSpeechToText:
		return s.Transcription
	case RoleTextGeneration:
		return s.TextGeneration
	case RoleTextToSpeech:
		return s.TextToSpeech
	}
	return EngineOff
}

// Leaving lists the roles whose data leaves the server with these
// settings: every role set to the service.
func (s Settings) Leaving() []Role {
	var out []Role
	for _, r := range Roles {
		if s.EngineFor(r) == EngineOpenAI {
			out = append(out, r)
		}
	}
	return out
}

// SummarizesDepartment reports whether a department's voicemail or
// recordings get summaries.
func (s Settings) SummarizesDepartment(id string) bool {
	return s.TextGeneration != EngineOff && slices.Contains(s.SummaryDepartmentIDs, id)
}

// ScoresDepartment reports whether a department's recorded calls get a
// sentiment score.
func (s Settings) ScoresDepartment(id string) bool {
	return s.ScoreSentiment && s.SummarizesDepartment(id)
}

// String names the settings for logs, without the key.
func (s Settings) String() string {
	return fmt.Sprintf("transcription=%s text=%s speech=%s model=%s", s.Transcription, s.TextGeneration, s.TextToSpeech, s.Local.Model)
}
