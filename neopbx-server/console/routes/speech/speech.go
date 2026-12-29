// Package speech holds the routes of the speech features
// (docs/speech.md): the settings of the engines, the local engine's
// install, a check of the OpenAI-compatible service, transcripts and
// summaries of voicemail messages and recordings, and the search over
// them.
//
// The settings need server.config, and a change from a browser session a
// step-up. A transcript follows what it was made of: whoever may listen
// to a message or a recording may read its transcript, and nobody else
// learns that it exists (404).
package speech

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/limits"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/recordings"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	vmroutes "github.com/neodeskapp/neopbx/neopbx-server/console/routes/voicemail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
	sp "github.com/neodeskapp/neopbx/neopbx-server/speech"
	"github.com/neodeskapp/neopbx/neopbx-server/speech/openai"
	"github.com/neodeskapp/neopbx/neopbx-server/speech/whisper"
	"github.com/neodeskapp/neopbx/neopbx-server/transcripts"
)

type handlers struct {
	d        *kit.Deps
	svc      *transcripts.Service
	requests *limits.Limiter
	reads    *readLog
}

// readWindow is how long one person's reads of one transcript count as one
// read in the audit log. The transcript panel reads the result again every
// few seconds while a summary is made; each read would otherwise write an
// entry of its own (#631).
const readWindow = 10 * time.Minute

// readLog remembers when a person's read of a transcript was last written
// to the audit log. It lives in memory: after a restart the next read is
// written again.
type readLog struct {
	mu   sync.Mutex
	now  func() time.Time
	last map[string]time.Time
}

func newReadLog(now func() time.Time) *readLog {
	if now == nil {
		now = time.Now
	}
	return &readLog{now: now, last: map[string]time.Time{}}
}

// due tells whether a read under key must be written now.
func (l *readLog) due(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	at, ok := l.last[key]
	return !ok || l.now().Sub(at) >= readWindow
}

// readLogMax bounds the memory. Forgetting a read only writes the next one
// again, so a full log starts over instead of growing.
const readLogMax = 4096

// written notes a read that went into the audit log, and forgets the ones
// older than the window once the map grows, or all of them when it is
// still full.
func (l *readLog) written(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if len(l.last) >= readLogMax {
		for k, at := range l.last {
			if now.Sub(at) >= readWindow {
				delete(l.last, k)
			}
		}
		if len(l.last) >= readLogMax {
			clear(l.last)
		}
	}
	l.last[key] = now
}

// readKey is what counts as the same read: the person, the admin behind
// Sign in as, the session, app session or token, the address the entry
// records, and the transcript. A read from another session, token or
// address is written on its own.
func readKey(r *http.Request, actor auditlog.Actor, source, id string) string {
	cred := ""
	if p := authn.From(r); p != nil {
		switch {
		case p.Token != nil:
			cred = "token " + p.Token.ID
		case p.App != nil:
			cred = "app " + p.App.ID
		case p.Session != nil:
			cred = "session " + strconv.FormatInt(p.Session.ID, 10)
		}
	}
	return fmt.Sprintf("%d\x00%d\x00%s\x00%s\x00%s\x00%s\x00%s", actor.ID, actor.ImpersonatorID, actor.Via, cred, actor.IP, source, id)
}

// Register adds the group's routes.
func Register(d *kit.Deps, a *authn.Service) {
	if d.Speech == nil || d.Store == nil {
		return
	}
	requests := limits.New(limits.Config{
		Name: "speech_requests", WindowMs: (5 * time.Minute).Milliseconds(), Max: 5, Now: a.Now,
		KeyKind: "person", Key: func(r *http.Request) string { return routeutil.IDText(authn.From(r).Account.ID) },
		MessageFor: func(r *http.Request) any {
			return map[string]any{"success": false, "error": kit.T(r, "api_errors.speech_rate_limited", nil), "code": "speech_rate_limited"}
		},
	})
	h := &handlers{d: d, svc: d.Speech, requests: requests, reads: newReadLog(a.Now)}
	config := d.RequirePermission("server.config")
	auth := d.RequireAuth
	d.Router.Get("/api/speech/settings", h.getSettings, config)
	d.Router.Patch("/api/speech/settings", h.saveSettings, config, a.StepUpForSessions)
	d.Router.Get("/api/speech/status", h.status, config)
	d.Router.Get("/api/speech/models", h.models, config)
	d.Router.Post("/api/speech/models/{name}/install", h.install, config, a.StepUpForSessions)
	d.Router.Delete("/api/speech/models/{name}", h.removeModel, config, a.StepUpForSessions)
	d.Router.Post("/api/speech/check", h.check, config)
	d.Router.Post("/api/speech/speak", h.speak, config)
	d.Router.Get("/api/speech/search", h.search, auth)
	d.Router.Get("/api/speech/voicemail/{id}", h.voicemailResult, auth, a.NotSignedInAs)
	d.Router.Post("/api/speech/voicemail/{id}/transcribe", h.voicemailTranscribe, auth, a.NotSignedInAs)
	d.Router.Post("/api/speech/voicemail/{id}/summarize", h.voicemailSummarize, auth, a.NotSignedInAs)
	d.Router.Get("/api/speech/recordings/{id}", h.recordingResult, auth)
	d.Router.Post("/api/speech/recordings/{id}/transcribe", h.recordingTranscribe, auth)
	d.Router.Post("/api/speech/recordings/{id}/summarize", h.recordingSummarize, auth)
}

// ---- Settings ----

// view is the settings as the API answers them: the key never leaves the
// server; api_key_set says whether one is stored. leaving names the roles
// whose audio or text goes to the service.
type view struct {
	sp.Settings
	APIKeySet bool `json:"api_key_set"`
	// RecordingTranscriptsDiffer: a queue or an extension has a setting of
	// its own (#602).
	RecordingTranscriptsDiffer bool `json:"recording_transcripts_differ"`
	// VoicemailTranscriptsDiffer: a mailbox has one (#2843).
	VoicemailTranscriptsDiffer bool      `json:"voicemail_transcripts_differ"`
	Leaving                    []sp.Role `json:"leaving"`
}

func (h *handlers) viewOf(r *http.Request, set sp.Settings) (view, error) {
	recordings, voicemail, err := h.svc.Overrides(r.Context())
	v := view{RecordingTranscriptsDiffer: recordings, VoicemailTranscriptsDiffer: voicemail, Settings: set, APIKeySet: set.Service.APIKey != "", Leaving: set.Leaving()}
	v.Service.APIKey = ""
	if v.Leaving == nil {
		v.Leaving = []sp.Role{}
	}
	return v, err
}

func (h *handlers) answerSettings(w http.ResponseWriter, r *http.Request, set sp.Settings) {
	v, err := h.viewOf(r, set)
	if err != nil {
		routeutil.Internal(w, r, "settings", err)
		return
	}
	kit.OK(w, r, v)
}

func (h *handlers) getSettings(w http.ResponseWriter, r *http.Request) {
	h.answerSettings(w, r, h.svc.Settings())
}

// settingsIn is a change: what it leaves out keeps its value, nested
// members of local and service too; the key only when it changes.
type settingsIn struct {
	sp.Settings
	// APIKey: left out keeps the stored key, "" removes it.
	APIKey *string `json:"api_key"`
}

func failSetting(w http.ResponseWriter, r *http.Request, err error) bool {
	var fe *sp.FieldError
	if errors.As(err, &fe) {
		kit.FailCode(w, r, http.StatusBadRequest, kit.T(r, "api_errors.speech_setting_invalid", kit.Vars{"field": fe.Field}), "speech_setting_invalid")
		return true
	}
	return false
}

func host(raw string) string {
	if u, err := url.Parse(raw); err == nil {
		return u.Host
	}
	return ""
}

// saveSettings changes the settings: the body is read over the current
// ones. The stored key goes only to the address it was typed for: a
// change that moves the service to another address must bring the key
// again.
func (h *handlers) saveSettings(w http.ResponseWriter, r *http.Request) {
	old := h.svc.Settings()
	in := settingsIn{Settings: old}
	in.Settings.SummaryDepartmentIDs = append([]string(nil), old.SummaryDepartmentIDs...)
	if !kit.Bind(w, r, &in) {
		return
	}
	set := in.Settings
	set.Service.APIKey = old.Service.APIKey
	if in.APIKey != nil {
		set.Service.APIKey = strings.TrimSpace(*in.APIKey)
	}
	checked, err := set.Check()
	if err != nil {
		if failSetting(w, r, err) {
			return
		}
		routeutil.Internal(w, r, "check", err)
		return
	}
	if in.APIKey == nil && checked.Service.APIKey != "" && checked.Service.BaseURL != old.Service.BaseURL {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.speech_key_required", "speech_key_required")
		return
	}
	for _, id := range checked.SummaryDepartmentIDs {
		n, _ := strconv.ParseInt(id, 10, 64)
		var found int
		if err := h.d.Store.QueryRow(r.Context(), `SELECT COUNT(*) FROM departments WHERE id = ?`, n).Scan(&found); err != nil || found == 0 {
			kit.FailCode(w, r, http.StatusBadRequest, kit.T(r, "api_errors.speech_setting_invalid", kit.Vars{"field": "summary_department_ids"}), "speech_setting_invalid")
			return
		}
	}
	var saved sp.Settings
	err = h.d.Store.InTx(r.Context(), func(tx *store.Tx) error {
		var err error
		if saved, err = h.svc.SaveSettings(r.Context(), tx, checked); err != nil {
			return err
		}
		actor := authn.Actor(r)
		if err := auditlog.Write(r.Context(), tx, actor, auditlog.Entry{Action: "speech.settings_updated", TargetType: "settings",
			TargetID: "speech", Details: changes(old, saved, in.APIKey != nil)}); err != nil {
			return err
		}
		// The switch that lets audio or text leave the server has an
		// entry of its own for each role.
		before, after := old.Leaving(), saved.Leaving()
		for _, role := range after {
			if !slices.Contains(before, role) {
				if err := auditlog.Write(r.Context(), tx, actor, auditlog.Entry{Action: "speech.service_enabled", TargetType: "settings",
					TargetID: "speech", Details: map[string]any{"role": string(role), "service": host(saved.Service.BaseURL)}}); err != nil {
					return err
				}
			}
		}
		for _, role := range before {
			if !slices.Contains(after, role) {
				if err := auditlog.Write(r.Context(), tx, actor, auditlog.Entry{Action: "speech.service_disabled", TargetType: "settings",
					TargetID: "speech", Details: map[string]any{"role": string(role)}}); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		if failSetting(w, r, err) {
			return
		}
		routeutil.Internal(w, r, "save", err)
		return
	}
	h.svc.Apply(saved)
	h.answerSettings(w, r, saved)
}

// changes lists what a save changed, for the audit entry; the key only
// as changed or not.
func changes(a, b sp.Settings, keyChanged bool) map[string]any {
	out := map[string]any{}
	add := func(name string, x, y any) {
		if x != y {
			out[name] = y
		}
	}
	add("transcription", a.Transcription, b.Transcription)
	add("transcribe_voicemail", a.TranscribeVoicemail, b.TranscribeVoicemail)
	add("transcribe_recordings", a.TranscribeRecordings, b.TranscribeRecordings)
	add("language", a.Language, b.Language)
	add("text_generation", a.TextGeneration, b.TextGeneration)
	add("summarize_voicemail", a.SummarizeVoicemail, b.SummarizeVoicemail)
	add("summarize_recordings", a.SummarizeRecordings, b.SummarizeRecordings)
	add("score_sentiment", a.ScoreSentiment, b.ScoreSentiment)
	add("text_to_speech", a.TextToSpeech, b.TextToSpeech)
	add("local", a.Local, b.Local)
	if strings.Join(a.SummaryDepartmentIDs, ",") != strings.Join(b.SummaryDepartmentIDs, ",") {
		out["summary_department_ids"] = b.SummaryDepartmentIDs
	}
	if a.SummaryPrompt != b.SummaryPrompt {
		out["summary_prompt_changed"] = true
	}
	sa, sb := a.Service, b.Service
	sa.APIKey, sb.APIKey = "", ""
	if sa != sb {
		out["service"] = map[string]any{"base_url": sb.BaseURL, "speech_to_text_model": sb.SpeechModel, "text_model": sb.TextModel,
			"text_to_speech_model": sb.VoiceModel, "allow_private": sb.AllowPrivate}
	}
	if keyChanged {
		out["service_key_changed"] = true
	}
	return out
}

// ---- Status and the local engine ----

// statusView is the state of the engines and the queue.
type statusView struct {
	Roles   []roleState              `json:"roles"`
	Local   whisper.Status           `json:"local"`
	Install transcripts.InstallState `json:"install"`
	// SpeedPercent is the CPU time the local engine took on this server
	// per audio length, over its last jobs (SpeedJobs of them); 0 before
	// the first.
	SpeedPercent   int                     `json:"speed_percent"`
	SpeedJobs      int                     `json:"speed_jobs"`
	Queue          []transcripts.QueueItem `json:"queue"`
	Recent         []transcripts.Done      `json:"recent"`
	DefaultThreads int                     `json:"default_threads"`
}

// roleState says for each role which engine is set and whether it can
// run, with the reason when not.
type roleState struct {
	Role   sp.Role `json:"role"`
	Engine string  `json:"engine"`
	Ready  bool    `json:"ready"`
	Reason string  `json:"reason"`
	Model  string  `json:"model"`
}

func (h *handlers) status(w http.ResponseWriter, r *http.Request) {
	out := statusView{Local: h.svc.LocalStatus(), Install: h.svc.InstallStatus(), Roles: []roleState{}, DefaultThreads: whisper.DefaultThreads()}
	set := h.svc.Settings()
	for _, role := range sp.Roles {
		st := roleState{Role: role, Engine: set.EngineFor(role)}
		e, err := h.svc.Engine(role)
		switch {
		case err == nil:
			st.Ready, st.Model = true, e.Model
		case errors.Is(err, sp.ErrOff):
			st.Reason = "off"
		default:
			st.Reason = "not_ready"
		}
		out.Roles = append(out.Roles, st)
	}
	f, n, err := h.svc.Speed(r.Context())
	if err != nil {
		routeutil.Internal(w, r, "speed", err)
		return
	}
	out.SpeedPercent, out.SpeedJobs = int(f*100+0.5), n
	out.Queue, out.Recent = h.svc.QueueList()
	kit.OK(w, r, out)
}

// modelView is a model of the local engine with whether it is installed.
type modelView struct {
	sp.Model
	Installed bool   `json:"installed"`
	Licence   string `json:"licence"`
	Source    string `json:"source"`
}

func (h *handlers) models(w http.ResponseWriter, r *http.Request) {
	st := h.svc.LocalStatus()
	out := make([]modelView, 0, len(sp.Models))
	for _, m := range sp.Models {
		out = append(out, modelView{Model: m, Installed: slices.Contains(st.Models, m.Name), Licence: sp.ModelLicence, Source: m.URL()})
	}
	kit.OK(w, r, out)
}

func (h *handlers) install(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	actor := authn.Actor(r)
	err := h.svc.Install(name, func(err error) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		details := map[string]any{"model": name, "ok": err == nil}
		if err != nil {
			details["error"] = h.svc.InstallStatus().Error
		}
		if aerr := auditlog.Write(ctx, h.d.Store, actor, auditlog.Entry{Action: "speech.model_installed", TargetType: "speech_model",
			TargetID: name, Details: details}); aerr != nil {
			logging.Logf("speech", "WARN: the audit entry of an install: %v", aerr)
		}
	})
	switch {
	case errors.Is(err, transcripts.ErrUnknownModel):
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.speech_model_not_found", "speech_model_not_found")
		return
	case errors.Is(err, transcripts.ErrCPU):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.speech_cpu_unsupported", "speech_cpu_unsupported")
		return
	case errors.Is(err, transcripts.ErrInstallRunning):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.speech_install_running", "speech_install_running")
		return
	case err != nil:
		routeutil.Internal(w, r, "install", err)
		return
	}
	httpx.WriteJSON(w, r, http.StatusAccepted, map[string]any{"success": true, "data": h.svc.InstallStatus()})
}

func (h *handlers) removeModel(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	err := h.svc.RemoveModel(name)
	switch {
	case errors.Is(err, transcripts.ErrUnknownModel):
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.speech_model_not_found", "speech_model_not_found")
		return
	case errors.Is(err, transcripts.ErrInstallRunning):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.speech_install_running", "speech_install_running")
		return
	case err != nil:
		routeutil.Internal(w, r, "remove model", err)
		return
	}
	if err := auditlog.Write(r.Context(), h.d.Store, authn.Actor(r), auditlog.Entry{Action: "speech.model_removed", TargetType: "speech_model",
		TargetID: name}); err != nil {
		routeutil.Internal(w, r, "audit", err)
		return
	}
	kit.OK(w, r, h.svc.LocalStatus())
}

// check asks the configured service for its models: the address and the
// key work. It sends nothing but that request, and only on an admin's
// click.
func (h *handlers) check(w http.ResponseWriter, r *http.Request) {
	set := h.svc.Settings()
	if set.Service.BaseURL == "" {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.speech_service_not_set", "speech_service_not_set")
		return
	}
	c, err := openai.New(set.Service)
	if err != nil {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.speech_service_not_set", "speech_service_not_set")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	n, err := c.Check(ctx)
	if err != nil {
		var se *openai.StatusError
		status := 0
		if errors.As(err, &se) {
			status = se.Status
		}
		kit.FailCode(w, r, http.StatusBadGateway, kit.T(r, "api_errors.speech_service_failed", kit.Vars{"status": status}), "speech_service_failed")
		return
	}
	kit.OK(w, r, map[string]any{"models": n})
}

// speak answers a text spoken by the text-to-speech engine, to try it.
func (h *handlers) speak(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text     string `json:"text"`
		Language string `json:"language"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	in.Text = strings.TrimSpace(in.Text)
	if in.Text == "" || len([]rune(in.Text)) > 1000 {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.speech_text_invalid", "speech_text_invalid")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	wav, err := h.svc.Speak(ctx, in.Text, in.Language)
	if errors.Is(err, transcripts.ErrNotReady) {
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.speech_engine_not_ready", "speech_engine_not_ready")
		return
	}
	if err != nil {
		kit.FailCode(w, r, http.StatusBadGateway, kit.T(r, "api_errors.speech_service_failed", kit.Vars{"status": 0}), "speech_service_failed")
		return
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Content-Length", strconv.Itoa(len(wav)))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(wav)
}

// ---- Transcripts ----

func (h *handlers) search(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := kit.PageParams(w, r, 50, 200)
	if !ok {
		return
	}
	q := r.URL.Query()
	source := q.Get("source")
	if source != "" && source != transcripts.SourceVoicemail && source != transcripts.SourceRecording {
		routeutil.BadFilter(w, r, "source")
		return
	}
	// The person's voicemail messages are closed while an admin is signed in as them.
	if authn.From(r).Impersonator != nil {
		if source == transcripts.SourceVoicemail {
			routeutil.Fail(w, r, http.StatusForbidden, "api_errors.not_while_impersonating", "not_while_impersonating")
			return
		}
		source = transcripts.SourceRecording
	}
	g := authn.Grants(r)
	own, err := routeutil.OwnCalls(r, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "own recordings", err)
		return
	}
	x, _, err := routeutil.OwnExtension(r, h.d.Store)
	if err != nil {
		routeutil.Internal(w, r, "own extension", err)
		return
	}
	sc := transcripts.Scope{Own: own, OwnExtension: x.ID}
	if principal := authn.From(r); principal != nil && g.ActsForSelf() {
		sc.OwnAccount = principal.Account.ID
	}
	sc.RecordingCond, sc.RecordingArgs = g.Scope("recording.view").SQL("r.department_id")
	vc, va := g.Scope(vmroutes.PermView).SQL("b.department_id")
	ec, ea := g.Scope(vmroutes.PermEdit).SQL("b.department_id")
	sc.VoicemailCond, sc.VoicemailArgs = "("+vc+") OR ("+ec+")", append(va, ea...)
	hits, total, err := h.svc.Search(r.Context(), sc, transcripts.SearchQuery{Text: q.Get("q"), Source: source, Limit: limit, Offset: offset})
	if errors.Is(err, transcripts.ErrQuery) {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.speech_query_invalid", "speech_query_invalid")
		return
	}
	if err != nil {
		routeutil.Internal(w, r, "search", err)
		return
	}
	kit.OK(w, r, kit.Page[transcripts.Hit]{Items: hits, Total: total, Limit: limit, Offset: offset})
}

// message reads the message of the path when the person may listen to
// it; 404 otherwise.
func (h *handlers) message(w http.ResponseWriter, r *http.Request) (string, string, int64, bool) {
	id, ok := routeutil.ID(w, r, "id", "api_errors.voicemail_message_not_found", "voicemail_message_not_found")
	if !ok {
		return "", "", 0, false
	}
	_, b, ok := vmroutes.ReadableMessage(h.d, r, id)
	if !ok {
		routeutil.Fail(w, r, http.StatusNotFound, "api_errors.voicemail_message_not_found", "voicemail_message_not_found")
		return "", "", 0, false
	}
	return strconv.FormatInt(id, 10), strconv.FormatInt(b.DepartmentID, 10), b.DepartmentID, true
}

// recording reads the recording of the path when the person may see it;
// 404 otherwise.
func (h *handlers) recording(w http.ResponseWriter, r *http.Request) (recording.Row, bool) {
	row, err := recordings.Visible(h.d, r, r.PathValue("id"))
	if err != nil {
		if errors.Is(err, recording.ErrRecordingNotFound) {
			routeutil.Fail(w, r, http.StatusNotFound, "api_errors.recording_not_found", "recording_not_found")
		} else {
			routeutil.Internal(w, r, "read recording", err)
		}
		return row, false
	}
	return row, true
}

func (h *handlers) answer(w http.ResponseWriter, r *http.Request, source, id string, dept int64, audit bool, status int) {
	res, err := h.svc.Result(r.Context(), source, id)
	if err != nil {
		failRequest(w, r, err)
		return
	}
	// Reading a transcript is listening to the call: it is written down
	// like playing a recording, once per person, transcript and readWindow.
	if audit && res.Text != "" {
		actor := authn.Actor(r)
		key := readKey(r, actor, source, id)
		if h.reads.due(key) {
			if err := auditlog.Write(r.Context(), h.d.Store, actor, auditlog.Entry{Action: "speech.transcript_read",
				TargetType: source, TargetID: id, DepartmentID: dept}); err != nil {
				routeutil.Internal(w, r, "audit", err)
				return
			}
			h.reads.written(key)
		}
	}
	httpx.WriteJSON(w, r, status, map[string]any{"success": true, "data": res})
}

func (h *handlers) voicemailResult(w http.ResponseWriter, r *http.Request) {
	id, _, dept, ok := h.message(w, r)
	if !ok {
		return
	}
	h.answer(w, r, transcripts.SourceVoicemail, id, dept, true, http.StatusOK)
}

func (h *handlers) recordingResult(w http.ResponseWriter, r *http.Request) {
	row, ok := h.recording(w, r)
	if !ok {
		return
	}
	dept, _ := strconv.ParseInt(row.DepartmentID, 10, 64)
	h.answer(w, r, transcripts.SourceRecording, row.ID, dept, true, http.StatusOK)
}

// failRequest answers a refused request for a transcript or summary.
// admitted runs a manual request after the account's limit let it through.
// Only a request that queued a new job keeps its count: one the queue
// refused (no engine, a full queue), or that found the same job already
// waiting or running, costs nothing. It answers the refusal itself.
func (h *handlers) admitted(w http.ResponseWriter, r *http.Request, ask func() (bool, error)) bool {
	added, err := ask()
	if err != nil || !added {
		h.requests.Forgive(r)
	}
	if err != nil {
		failRequest(w, r, err)
		return false
	}
	return true
}

func failRequest(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, recording.ErrDecrypt):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.recording_unreadable", "recording_unreadable")
	case errors.Is(err, transcripts.ErrNotReady):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.speech_engine_not_ready", "speech_engine_not_ready")
	case errors.Is(err, transcripts.ErrQueueFull):
		routeutil.Fail(w, r, http.StatusServiceUnavailable, "api_errors.speech_queue_full", "speech_queue_full")
	case errors.Is(err, transcripts.ErrNoTranscript):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.speech_no_transcript", "speech_no_transcript")
	case errors.Is(err, transcripts.ErrDepartment):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.speech_summaries_off", "speech_summaries_off")
	case errors.Is(err, transcripts.ErrProtectedCall):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.speech_call_protected", "speech_call_protected")
	case errors.Is(err, transcripts.ErrSwitchedOff):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.speech_transcripts_off", "speech_transcripts_off")
	case errors.Is(err, transcripts.ErrBoxOff):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.speech_mailbox_off", "speech_mailbox_off")
	case errors.Is(err, transcripts.ErrObjected):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.speech_call_objected", "speech_call_objected")
	case errors.Is(err, transcripts.ErrCallUnknown):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.speech_call_unknown", "speech_call_unknown")
	case errors.Is(err, transcripts.ErrNotPlayable):
		routeutil.Fail(w, r, http.StatusConflict, "api_errors.speech_not_playable", "speech_not_playable")
	default:
		routeutil.Internal(w, r, "speech request", err)
	}
}

func (h *handlers) requested(w http.ResponseWriter, r *http.Request, action, source, id string, dept int64) {
	var err error
	switch action {
	case "speech.transcript_requested":
		err = auditlog.Write(r.Context(), h.d.Store, authn.Actor(r), auditlog.Entry{Action: "speech.transcript_requested",
			TargetType: source, TargetID: id, DepartmentID: dept})
	case "speech.summary_requested":
		err = auditlog.Write(r.Context(), h.d.Store, authn.Actor(r), auditlog.Entry{Action: "speech.summary_requested",
			TargetType: source, TargetID: id, DepartmentID: dept})
	}
	if err != nil {
		routeutil.Internal(w, r, "audit", err)
		return
	}
	if source == transcripts.SourceRecording && action == "speech.transcript_requested" {
		result := transcripts.Result{
			Source: source, SourceID: id, DepartmentID: strconv.FormatInt(dept, 10),
			TranscriptState: recording.TranscriptPending, SummaryState: transcripts.SummaryNone,
			SentimentState: transcripts.SummaryNone, Segments: []sp.Segment{}, Speakers: []transcripts.Speaker{},
		}
		httpx.WriteJSON(w, r, http.StatusAccepted, map[string]any{"success": true, "data": result})
		return
	}
	h.answer(w, r, source, id, dept, false, http.StatusAccepted)
}

func (h *handlers) voicemailTranscribe(w http.ResponseWriter, r *http.Request) {
	id, _, dept, ok := h.message(w, r)
	if !ok || !h.requests.Allow(w, r) {
		return
	}
	if !h.admitted(w, r, func() (bool, error) { return h.svc.AskTranscript(r.Context(), transcripts.SourceVoicemail, id) }) {
		return
	}
	h.requested(w, r, "speech.transcript_requested", transcripts.SourceVoicemail, id, dept)
}

func (h *handlers) voicemailSummarize(w http.ResponseWriter, r *http.Request) {
	id, deptText, dept, ok := h.message(w, r)
	if !ok || !h.requests.Allow(w, r) {
		return
	}
	if !h.admitted(w, r, func() (bool, error) { return h.svc.AskSummary(r.Context(), transcripts.SourceVoicemail, id, deptText) }) {
		return
	}
	h.requested(w, r, "speech.summary_requested", transcripts.SourceVoicemail, id, dept)
}

func (h *handlers) recordingTranscribe(w http.ResponseWriter, r *http.Request) {
	row, ok := h.recording(w, r)
	if !ok || !h.requests.Allow(w, r) {
		return
	}
	dept, _ := strconv.ParseInt(row.DepartmentID, 10, 64)
	if !h.admitted(w, r, func() (bool, error) { return h.svc.AskTranscript(r.Context(), transcripts.SourceRecording, row.ID) }) {
		return
	}
	h.requested(w, r, "speech.transcript_requested", transcripts.SourceRecording, row.ID, dept)
}

func (h *handlers) recordingSummarize(w http.ResponseWriter, r *http.Request) {
	row, ok := h.recording(w, r)
	if !ok || !h.requests.Allow(w, r) {
		return
	}
	dept, _ := strconv.ParseInt(row.DepartmentID, 10, 64)
	if !h.admitted(w, r, func() (bool, error) {
		return h.svc.AskSummary(r.Context(), transcripts.SourceRecording, row.ID, row.DepartmentID)
	}) {
		return
	}
	h.requested(w, r, "speech.summary_requested", transcripts.SourceRecording, row.ID, dept)
}
