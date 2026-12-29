package transcripts

import (
	"context"
	"errors"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
	"github.com/neodeskapp/neopbx/neopbx-server/recording/storage"
	"github.com/neodeskapp/neopbx/neopbx-server/speech"
	"github.com/neodeskapp/neopbx/neopbx-server/voicemail"
)

// voicemailSeam is the service as voicemail's Transcriber.
type voicemailSeam struct{ s *Service }

// Takes implements voicemail.Transcriber: the mailbox, or the server for
// one that follows it, has transcripts on and the engine can run.
func (v voicemailSeam) Takes(b voicemail.Box) bool {
	return v.s.boxAuto(b) && v.s.Ready(speech.RoleSpeechToText)
}

// Queue implements voicemail.Transcriber.
func (v voicemailSeam) Queue(m voicemail.Message, b voicemail.Box, language string) {
	v.s.queueVoicemail(m, b, language)
}

// queueVoicemail queues a message's transcript. A full queue gives the
// message up at once, so its mail goes out without the text.
func (s *Service) queueVoicemail(m voicemail.Message, b voicemail.Box, boxLanguage string) {
	lang := s.language(boxLanguage)
	id := strconv.FormatInt(m.ID, 10)
	if !s.add(&job{Kind: JobTranscript, Source: SourceVoicemail, SourceID: id, Language: lang, Priority: 0, Auto: m.TranscriptAuto}) {
		s.log.Warn("the speech queue is full; a voicemail message goes without a transcript", "message", m.ID)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = s.o.Voicemail.FinishTranscript(ctx, m.ID, "", voicemail.TranscriptNone)
	}
}

// recordingSeam is the service as recording's Transcriber.
type recordingSeam struct{ s *Service }

// Queue implements recording.Transcriber: a ready recording gets a
// transcript when its call may have one (allowed) and the engine can run.
// While the call goes on the job waits for its end.
func (r recordingSeam) Queue(row recording.Row) {
	s := r.s
	if !s.Ready(speech.RoleSpeechToText) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	auto, err := s.allowed(ctx, s.o.Store, row)
	if err != nil && !refuses(err) && !errors.Is(err, errCallGoesOn) {
		s.log.Warn("could not tell whether a recording gets a transcript; it gets none", "id", row.ID, "err", err)
	}
	if auto && !refuses(err) {
		ok, _, err := s.queueRecording(row.ID, true)
		switch {
		case err != nil:
			s.log.Warn("could not queue the transcript of a recording; it gets none", "id", row.ID, "err", err)
		case !ok:
			s.log.Warn("the speech queue is full; a recording goes without a transcript", "id", row.ID)
		}
	}
}

func (s *Service) queueRecording(id string, auto bool) (ok, added bool, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	mark := 0
	if auto {
		mark = 1
	}
	return s.addMarked(&job{Kind: JobTranscript, Source: SourceRecording, SourceID: id, Priority: 1, Auto: auto}, func() error {
		_, err := s.o.Store.Exec(ctx, `UPDATE recordings SET transcript_state = ?, transcript_auto = ? WHERE id = ?`,
			recording.TranscriptPending, mark, id)
		return err
	})
}

// language is the language a transcript expects: the settings' language,
// "" to detect it with "auto", else the box's or the server's.
func (s *Service) language(fallback string) string {
	set := s.Settings()
	switch set.Language {
	case "auto":
		return ""
	case "":
		if fallback == "" && s.o.DefaultLanguage != nil {
			return s.o.DefaultLanguage()
		}
		return fallback
	}
	return set.Language
}

// Errors of a request on demand.
var (
	// ErrNotReady says the role has no engine that can run.
	ErrNotReady = errors.New("transcripts: the engine is not ready")
	// ErrQueueFull says the queue takes no more jobs.
	ErrQueueFull = errors.New("transcripts: the queue is full")
	// ErrNoTranscript says a summary needs a transcript first.
	ErrNoTranscript = errors.New("transcripts: there is no transcript to summarise")
	// ErrDepartment says the department gets no summaries.
	ErrDepartment = errors.New("transcripts: the department gets no summaries")
	// ErrNotPlayable says a recording has no file to transcribe.
	ErrNotPlayable = errors.New("transcripts: the recording has no file")
)

// RequestTranscript queues a new transcript of a message or a recording,
// on someone's request.
func (s *Service) RequestTranscript(ctx context.Context, source, id string) error {
	_, err := s.AskTranscript(ctx, source, id)
	return err
}

// AskTranscript is RequestTranscript that also reports whether a new job
// was queued: false when the same one already waits or runs.
func (s *Service) AskTranscript(ctx context.Context, source, id string) (bool, error) {
	if !s.Ready(speech.RoleSpeechToText) {
		return false, ErrNotReady
	}
	switch source {
	case SourceVoicemail:
		n, _ := strconv.ParseInt(id, 10, 64)
		m, err := voicemail.GetMessage(ctx, s.o.Store, n)
		if err != nil {
			return false, err
		}
		b, err := voicemail.GetBox(ctx, s.o.Store, m.BoxID)
		if err != nil {
			return false, err
		}
		if _, err := s.voicemailAllowed(ctx, s.o.Store, m, b); err != nil {
			return false, err
		}
		ok, added, err := s.addMarked(&job{Kind: JobTranscript, Source: source, SourceID: id, Language: s.language(b.Language), Priority: 0}, func() error {
			_, err := s.o.Store.Exec(ctx, `UPDATE voicemail_messages SET transcript_status = ?, transcript_auto = 0 WHERE id = ?`, voicemail.TranscriptPending, n)
			return err
		})
		if err != nil {
			return false, err
		}
		if !ok {
			return false, ErrQueueFull
		}
		if s.o.Voicemail != nil {
			s.o.Voicemail.PublishMessageUpdated(ctx, b.ID, n)
		}
		return added, nil
	case SourceRecording:
		row, err := recording.Get(ctx, s.o.Store, id)
		if err != nil {
			return false, err
		}
		if row.State != recording.StateReady {
			return false, ErrNotPlayable
		}
		if _, err := s.allowed(ctx, s.o.Store, row); err != nil && !errors.Is(err, errCallGoesOn) {
			return false, err
		}
		ok, added, err := s.queueRecording(id, false)
		if err != nil {
			return false, err
		}
		if !ok {
			return false, ErrQueueFull
		}
		return added, nil
	}
	return false, errors.New("transcripts: unknown source")
}

// RequestSummary queues a summary of a message or a recording that has a
// transcript, in a department that gets summaries.
func (s *Service) RequestSummary(ctx context.Context, source, id, department string) error {
	_, err := s.AskSummary(ctx, source, id, department)
	return err
}

// AskSummary is RequestSummary that also reports whether a new job was
// queued: false when the same one already waits or runs.
func (s *Service) AskSummary(ctx context.Context, source, id, department string) (bool, error) {
	if !s.Ready(speech.RoleTextGeneration) {
		return false, ErrNotReady
	}
	if !s.Settings().SummarizesDepartment(department) {
		return false, ErrDepartment
	}
	if err := s.summaryAllowed(ctx, source, id); err != nil {
		return false, err
	}
	result, err := s.Result(ctx, source, id)
	if err != nil {
		return false, err
	}
	if strings.TrimSpace(result.Text) == "" {
		return false, ErrNoTranscript
	}
	return s.addSummary(ctx, source, id)
}

// summaryAllowed says why a message or a recording gets no summary as
// things are now, nil when it may have one: its department gets summaries,
// and its call is known and none that is protected or was objected to. A
// transcript from an older version of such a call stays, and goes nowhere.
// Transcripts switched off since keep nobody from a summary of one that is
// there, and neither does a call that goes on.
func (s *Service) summaryAllowed(ctx context.Context, source, id string) error {
	department := ""
	switch source {
	case SourceVoicemail:
		n, _ := strconv.ParseInt(id, 10, 64)
		m, err := voicemail.GetMessage(ctx, s.o.Store, n)
		if err != nil {
			return err
		}
		b, err := voicemail.GetBox(ctx, s.o.Store, m.BoxID)
		if err != nil {
			return err
		}
		if _, err := s.voicemailAllowed(ctx, s.o.Store, m, b); err != nil && !errors.Is(err, ErrBoxOff) {
			return err
		}
		department = strconv.FormatInt(b.DepartmentID, 10)
	case SourceRecording:
		row, err := recording.Get(ctx, s.o.Store, id)
		if err != nil {
			return err
		}
		if _, err := s.allowed(ctx, s.o.Store, row); err != nil && !errors.Is(err, ErrSwitchedOff) && !errors.Is(err, errCallGoesOn) {
			return err
		}
		department = row.DepartmentID
	default:
		return errors.New("transcripts: unknown source")
	}
	if !s.Settings().SummarizesDepartment(department) {
		return ErrDepartment
	}
	return nil
}

func (s *Service) queueSummary(ctx context.Context, source, id string) error {
	_, err := s.addSummary(ctx, source, id)
	return err
}

func (s *Service) addSummary(ctx context.Context, source, id string) (bool, error) {
	ok, added, err := s.addMarked(&job{Kind: JobSummary, Source: source, SourceID: id, Priority: 2}, func() error {
		return setSummary(ctx, s.o.Store, source, id, SummaryPending, "", "", "", "", s.o.Now())
	})
	if err != nil {
		return false, err
	}
	if !ok {
		return false, ErrQueueFull
	}
	return added, nil
}

// sourceText is the transcript text of a message or a recording.
func (s *Service) sourceText(ctx context.Context, source, id string) (string, bool, error) {
	switch source {
	case SourceVoicemail:
		n, _ := strconv.ParseInt(id, 10, 64)
		m, err := voicemail.GetMessage(ctx, s.o.Store, n)
		return m.Transcript, false, err
	case SourceRecording:
		return recording.Transcript(ctx, s.o.Store, id, s.recordingKey)
	}
	return "", false, errors.New("transcripts: unknown source")
}

// run runs one job.
func (s *Service) run(ctx context.Context, j *job) {
	start := s.o.Now()
	d := Done{Kind: j.Kind, Source: j.Source, SourceID: j.SourceID, OK: true}
	var err error
	switch {
	case j.Kind == JobTranscript && j.Source == SourceVoicemail:
		d.Engine, err = s.transcribeVoicemail(ctx, j)
	case j.Kind == JobTranscript && j.Source == SourceRecording:
		d.Engine, err = s.transcribeRecording(ctx, j)
	case j.Kind == JobSummary:
		d.Engine, err = s.summarize(ctx, j)
	case j.Kind == JobSentiment:
		d.Engine, err = s.score(ctx, j)
	}
	if errors.Is(err, errCallGoesOn) {
		s.putBack(j, callWait)
		return
	}
	if err != nil && !errors.Is(err, ErrGone) {
		d.OK, d.Error = false, errReason(err)
		s.log.Warn("a speech job failed", "kind", j.Kind, "source", j.Source, "id", j.SourceID, "err", err)
	}
	d.DurationMS = s.o.Now().Sub(start).Milliseconds()
	d.FinishedAt = httpx.TimeOf(s.o.Now())
	s.finish(j, d)
}

// maxAudio is the longest audio the settings take.
func (s *Service) maxAudio() time.Duration {
	return time.Duration(s.Settings().Local.MaxAudioSeconds) * time.Second
}

func (s *Service) transcribeVoicemail(ctx context.Context, j *job) (string, error) {
	n, _ := strconv.ParseInt(j.SourceID, 10, 64)
	m, err := voicemail.GetMessage(ctx, s.o.Store, n)
	if errors.Is(err, voicemail.ErrMessageNotFound) {
		return "", ErrGone
	}
	if err != nil {
		return "", err
	}
	fail := func(engine string, err error) (string, error) {
		_ = saveTranscriptError(ctx, s.o.Store, SourceVoicemail, j.SourceID, errReason(err), engine, s.o.Now())
		state := voicemail.TranscriptFailed
		if errors.Is(err, speech.ErrOff) || errors.Is(err, speech.ErrNotReady) {
			state = voicemail.TranscriptNone
		}
		if ferr := s.o.Voicemail.FinishTranscript(ctx, n, "", state); ferr != nil {
			s.log.Warn("could not finish a voicemail transcript", "message", n, "err", ferr)
		}
		return engine, err
	}
	// Switched off since it was queued: no transcript, the mail that waits
	// goes out, and a text from before stays as it was
	may := func(q store.Querier) error {
		auto, err := s.messageAllowed(ctx, q, n)
		if err == nil && j.Auto && !auto {
			return ErrBoxOff
		}
		return err
	}
	none := func() (string, error) {
		state := voicemail.TranscriptNone
		if m.Transcript != "" {
			state = voicemail.TranscriptDone
		}
		return "", s.o.Voicemail.FinishTranscript(ctx, n, m.Transcript, state)
	}
	if err := may(s.o.Store); refuses(err) {
		return none()
	} else if errors.Is(err, voicemail.ErrMessageNotFound) {
		return "", ErrGone
	} else if err != nil {
		return fail("", err)
	}
	eng, err := s.reg.Engine(s.Settings(), speech.RoleSpeechToText)
	if err != nil {
		return fail("", err)
	}
	f, err := s.o.Voicemail.ReadMessageFile(ctx, m)
	if err != nil {
		return fail(eng.Name, err)
	}
	data, err := io.ReadAll(io.LimitReader(f, 512<<20))
	f.Close()
	if err != nil {
		return fail(eng.Name, err)
	}
	ch, err := speech.PrepareMono(data, s.maxAudio())
	if err != nil {
		return fail(eng.Name, err)
	}
	start := time.Now()
	t := speech.Transcript{Language: j.Language, Segments: []speech.Segment{}}
	if !ch.Silent {
		if t, err = eng.STT.Transcribe(ctx, speech.TranscribeRequest{WAV: ch.WAV, DurationMS: ch.DurationMS, Language: j.Language}); err != nil {
			return fail(eng.Name, err)
		}
	}
	err = s.o.Store.InTx(ctx, func(tx *store.Tx) error {
		// The engine may have taken minutes: ask again
		if err := may(tx); err != nil {
			return err
		}
		return saveTranscript(ctx, tx, nil, SourceVoicemail, j.SourceID, t, eng.Name, eng.Model, time.Since(start), ch.DurationMS, s.o.Now())
	})
	if refuses(err) {
		return none()
	}
	if errors.Is(err, voicemail.ErrMessageNotFound) {
		return "", ErrGone
	}
	if err != nil {
		return eng.Name, err
	}
	if err := s.o.Voicemail.FinishTranscript(ctx, n, t.Text, voicemail.TranscriptDone); err != nil {
		return eng.Name, err
	}
	if t.Text != "" && s.Settings().SummarizeVoicemail {
		if b, err := voicemail.GetBox(ctx, s.o.Store, m.BoxID); err == nil && s.Settings().SummarizesDepartment(strconv.FormatInt(b.DepartmentID, 10)) {
			_ = s.queueSummary(ctx, SourceVoicemail, j.SourceID)
		}
	}
	return eng.Name, nil
}

func (s *Service) transcribeRecording(ctx context.Context, j *job) (string, error) {
	row, err := recording.Get(ctx, s.o.Store, j.SourceID)
	if errors.Is(err, recording.ErrRecordingNotFound) {
		return "", ErrGone
	}
	if err != nil {
		return "", err
	}
	fail := func(engine string, err error) (string, error) {
		_ = saveTranscriptError(ctx, s.o.Store, SourceRecording, j.SourceID, errReason(err), engine, s.o.Now())
		state := recording.TranscriptFailed
		if errors.Is(err, speech.ErrOff) || errors.Is(err, speech.ErrNotReady) {
			state = recording.TranscriptNone
		}
		_ = recording.SaveTranscript(ctx, s.o.Store, j.SourceID, state, "")
		return engine, err
	}
	// Switched off since it was queued: no transcript, and one from before
	// stays as it was
	may := func(q store.Querier) error {
		auto, err := s.allowed(ctx, q, row)
		if err == nil && j.Auto && !auto {
			return ErrSwitchedOff
		}
		return err
	}
	none := func() (string, error) {
		_, err := s.o.Store.Exec(ctx, `UPDATE recordings SET transcript_state = CASE WHEN transcript <> '' THEN ? ELSE ? END WHERE id = ?`,
			recording.TranscriptDone, recording.TranscriptNone, j.SourceID)
		return "", err
	}
	if err := may(s.o.Store); refuses(err) {
		return none()
	} else if errors.Is(err, errCallGoesOn) {
		return "", err
	} else if err != nil {
		return fail("", err)
	}
	eng, err := s.reg.Engine(s.Settings(), speech.RoleSpeechToText)
	if err != nil {
		return fail("", err)
	}
	if row.State != recording.StateReady || s.o.Recording == nil {
		return fail(eng.Name, ErrNotPlayable)
	}
	if time.Duration(row.DurationMS)*time.Millisecond > s.maxAudio() {
		return fail(eng.Name, speech.ErrTooLong)
	}
	rc, _, err := s.o.Recording.Open(ctx, row)
	if err != nil {
		return fail(eng.Name, err)
	}
	data, err := io.ReadAll(io.LimitReader(rc, 2<<30))
	rc.Close()
	if err != nil {
		return fail(eng.Name, err)
	}
	chans, err := speech.SplitChannels(data, s.maxAudio())
	if err != nil {
		return fail(eng.Name, err)
	}
	lang := s.language("")
	start := time.Now()
	parts := map[int]speech.Transcript{}
	var audioMS int64
	for _, c := range chans {
		audioMS += c.DurationMS
		if c.Silent {
			parts[c.Number] = speech.Transcript{}
			continue
		}
		t, err := eng.STT.Transcribe(ctx, speech.TranscribeRequest{WAV: c.WAV, DurationMS: c.DurationMS, Language: lang})
		if err != nil {
			return fail(eng.Name, err)
		}
		parts[c.Number] = t
	}
	merged := speech.MergeChannels(parts)
	if merged.Language == "" {
		merged.Language = lang
	}
	text := speech.JoinSegments(merged.Segments, func(ch int) string {
		if ch == 1 {
			return label(row.From, "1")
		}
		return label(row.To, strconv.Itoa(ch))
	})
	var key *recording.Key
	if row.Encrypted {
		key = s.recordingKey
		text, err = key.SealSpeech(j.SourceID, "transcript", text)
		if err != nil {
			return fail(eng.Name, err)
		}
	}
	save := func(tx *store.Tx) error {
		// The engine may have taken minutes: ask again
		if err := may(tx); err != nil {
			return err
		}
		if err := recording.SaveTranscript(ctx, tx, j.SourceID, recording.TranscriptDone, text); err != nil {
			return err
		}
		if err := saveTranscript(ctx, tx, key, SourceRecording, j.SourceID, merged, eng.Name, eng.Model, time.Since(start), audioMS, s.o.Now()); err != nil {
			return err
		}
		if key != nil {
			return clearUnreadableSummary(ctx, tx, key, j.SourceID)
		}
		return nil
	}
	for attempt := 0; attempt < 3; attempt++ {
		err = s.o.Store.InTx(ctx, save)
		if !abortedSave(err) || ctx.Err() != nil {
			break
		}
	}
	if refuses(err) {
		return none()
	}
	if err != nil {
		_, markErr := s.o.Store.Exec(ctx, `UPDATE recordings SET transcript_state = ? WHERE id = ? AND transcript_state = ?`,
			recording.TranscriptFailed, j.SourceID, recording.TranscriptPending)
		return eng.Name, errors.Join(err, markErr)
	}
	if text != "" && s.Settings().SummarizeRecordings && s.Settings().SummarizesDepartment(row.DepartmentID) {
		_ = s.queueSummary(ctx, SourceRecording, j.SourceID)
	}
	if text != "" {
		s.scoreAfter(ctx, row)
	}
	return eng.Name, nil
}

// DefaultSummaryPrompt is what text generation is told when the
// settings name no prompt of their own.
const DefaultSummaryPrompt = `You summarise phone calls and voicemail messages for the staff of a company.
Write in the language of the transcript. Start with a summary of two or three sentences.
Then name what the caller wants, and list the action items, if there are any, one per line starting with "- ".
Use only what the transcript says. Do not add greetings or comments of your own.`

// MaxSummary is the longest summary kept, in characters.
const MaxSummary = 8000

func (s *Service) summarize(ctx context.Context, j *job) (string, error) {
	fail := func(engine string, err error) (string, error) {
		_ = setSummary(ctx, s.o.Store, j.Source, j.SourceID, SummaryFailed, "", engine, "", errReason(err), s.o.Now())
		return engine, err
	}
	// Refused since it was queued: no summary
	may := func(engine string) (ok bool, _ string, _ error) {
		err := s.summaryAllowed(ctx, j.Source, j.SourceID)
		switch {
		case err == nil:
			return true, engine, nil
		case refuses(err), errors.Is(err, ErrDepartment):
			return false, engine, setSummary(ctx, s.o.Store, j.Source, j.SourceID, SummaryNone, "", "", "", "", s.o.Now())
		case errors.Is(err, recording.ErrRecordingNotFound), errors.Is(err, voicemail.ErrMessageNotFound):
			return false, engine, ErrGone
		}
		engine, err = fail(engine, err)
		return false, engine, err
	}
	if ok, engine, err := may(""); !ok {
		return engine, err
	}
	text, encrypted, err := s.sourceText(ctx, j.Source, j.SourceID)
	if errors.Is(err, recording.ErrDecrypt) {
		return fail("", err)
	}
	if err != nil {
		return "", ErrGone
	}
	if strings.TrimSpace(text) == "" {
		return fail("", ErrNoTranscript)
	}
	set := s.Settings()
	eng, err := s.reg.Engine(set, speech.RoleTextGeneration)
	if err != nil {
		return fail("", err)
	}
	prompt := set.SummaryPrompt
	if prompt == "" {
		prompt = DefaultSummaryPrompt
	}
	what := "Transcript of a voicemail message:\n"
	if j.Source == SourceRecording {
		what = "Transcript of a phone call; each line starts with who spoke when the parties are known:\n"
	}
	out, err := eng.Text.Generate(ctx, speech.GenerateRequest{System: prompt, Input: what + text, MaxTokens: 800})
	if err != nil {
		return fail(eng.Name, err)
	}
	// The engine may have taken a while: ask again
	if ok, engine, err := may(eng.Name); !ok {
		return engine, err
	}
	if r := []rune(out); len(r) > MaxSummary {
		out = string(r[:MaxSummary])
	}
	if encrypted {
		out, err = s.recordingKey.SealSpeech(j.SourceID, "summary", out)
		if err != nil {
			return fail(eng.Name, err)
		}
	}
	if err := setSummary(ctx, s.o.Store, j.Source, j.SourceID, SummaryDone, out, eng.Name, eng.Model, "", s.o.Now()); err != nil {
		return eng.Name, err
	}
	return eng.Name, nil
}

// Speak turns a text into speech with the text-to-speech engine: a mono
// 16 kHz WAV file.
func (s *Service) Speak(ctx context.Context, text, language string) ([]byte, error) {
	eng, err := s.Engine(speech.RoleTextToSpeech)
	if err != nil {
		return nil, ErrNotReady
	}
	return eng.TTS.Speak(ctx, speech.SpeakRequest{Text: text, Language: language})
}

// Result reads what the engines made of a message or a recording. The
// caller checks that the person may see it.
func (s *Service) Result(ctx context.Context, source, id string) (Result, error) {
	var result Result
	err := s.o.Store.InSnapshot(ctx, func(tx *store.Tx) error {
		var err error
		result, err = s.result(ctx, tx, source, id)
		return err
	})
	return result, err
}

func (s *Service) result(ctx context.Context, db store.Querier, source, id string) (Result, error) {
	out := Result{Source: source, SourceID: id, Speakers: []Speaker{}}
	r, err := readRow(ctx, db, source, id)
	if err != nil {
		return out, err
	}
	switch source {
	case SourceVoicemail:
		n, _ := strconv.ParseInt(id, 10, 64)
		m, err := voicemail.GetMessage(ctx, db, n)
		if err != nil {
			return out, err
		}
		b, err := voicemail.GetBox(ctx, db, m.BoxID)
		if err != nil {
			return out, err
		}
		out.Text, out.TranscriptState = m.Transcript, m.TranscriptStatus
		out.DepartmentID = strconv.FormatInt(b.DepartmentID, 10)
	case SourceRecording:
		row, err := recording.Get(ctx, db, id)
		if err != nil {
			return out, err
		}
		text, encrypted, err := recording.Transcript(ctx, db, id, s.recordingKey)
		if err != nil {
			return out, err
		}
		if encrypted {
			progress, err := storage.ReadProgress(ctx, db)
			if err != nil {
				return out, err
			}
			if r.segments, err = s.recordingKey.ReadSpeech(progress, id, "segments", r.segments); err != nil {
				return out, err
			}
			if r.summary, err = s.recordingKey.ReadSpeech(progress, id, "summary", r.summary); err != nil {
				return out, err
			}
		}
		out.Text, out.TranscriptState, out.DepartmentID = text, row.TranscriptState, row.DepartmentID
		if row.Stereo {
			out.Speakers = []Speaker{{Channel: 1, Name: row.From.Name, Number: row.From.Number},
				{Channel: 2, Name: row.To.Name, Number: row.To.Number}}
		}
	}
	r.fill(&out)
	set := s.Settings()
	out.SummaryAvailable = set.TextGeneration != speech.EngineOff && set.SummarizesDepartment(out.DepartmentID)
	return out, nil
}
