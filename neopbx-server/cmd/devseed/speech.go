package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
	"github.com/neodeskapp/neopbx/neopbx-server/speech"
	"github.com/neodeskapp/neopbx/neopbx-server/voicemail"
)

// seededTranscript is the transcript of a seeded message or recording.
type seededTranscript struct {
	language string
	segments []speech.Segment
	summary  string
	// score is the sentiment score of a call, 0 for none
	score int
}

func seg(channel int, startMS, endMS int64, text string) speech.Segment {
	return speech.Segment{Channel: channel, StartMS: startMS, EndMS: endMS, Text: text, Words: []speech.Word{}}
}

// seedSpeech saves speech settings that transcribe voicemail and
// recordings with the local engine (which the test stack does not
// install, so the console shows how to install it), and transcripts of
// some seeded messages and recordings, with a summary each for
// Support and the sentiment score of a call.
// Nothing in it reaches an outside service.
func seedSpeech(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	set := speech.DefaultSettings()
	set.TranscribeRecordings = true
	set.Local.Model = "small"
	set.SummaryDepartmentIDs = []string{fmt.Sprint(s.departments["Support"])}
	set.SummarizeVoicemail, set.SummarizeRecordings, set.ScoreSentiment = true, true, true
	set, err := set.Check()
	if err != nil {
		return "", err
	}
	raw, err := jsonText(set)
	if err != nil {
		return "", err
	}
	if err := store.PutConfig(ctx, tx, speech.SettingsKey, string(raw), s.now); err != nil {
		return "", err
	}
	messages := map[string]seededTranscript{
		"Lena Brandt": {language: "en", segments: []speech.Segment{
			seg(0, 400, 6800, "Hello, this is Lena Brandt from Brandt Logistics. The invoice for October has the old address on it."),
			seg(0, 7000, 13200, "Could you send a corrected one? You can reach me on my mobile until five. Thanks.")}},
		"Malte Ostermann": {language: "de", segments: []speech.Segment{
			seg(0, 300, 9500, "Guten Tag, hier ist Malte Ostermann. Unser Drucker im zweiten Stock zeigt wieder einen Papierstau."),
			seg(0, 9800, 20500, "Bitte rufen Sie mich zurück, wenn jemand vorbeikommen kann. Vielen Dank.")}},
		"Tobias Reuter": {language: "en", segments: []speech.Segment{
			seg(0, 500, 8200, "Hi, Tobias Reuter here. Since this morning nobody in our office can sign in to the VPN."),
			seg(0, 8400, 16600, "We have ticket 4711 open already. Please call back as soon as you can, it is urgent.")},
			summary: "Tobias Reuter reports that nobody in his office can sign in to the VPN since this morning.\n" +
				"He wants an urgent call back about ticket 4711.\n- Call Tobias Reuter back\n- Check the VPN sign-ins of his office"},
	}
	n := 0
	for name, t := range messages {
		var id int64
		if err := tx.QueryRow(ctx, `SELECT id FROM voicemail_messages WHERE caller_name = ? ORDER BY id LIMIT 1`, name).Scan(&id); err != nil {
			return "", fmt.Errorf("the message of %s: %w", name, err)
		}
		text := speech.JoinSegments(t.segments, nil)
		if _, err := tx.Exec(ctx, `UPDATE voicemail_messages SET transcript = ?, transcript_status = ? WHERE id = ?`, text,
			voicemail.TranscriptDone, id); err != nil {
			return "", err
		}
		if err := s.speechResult(ctx, tx, "voicemail_message_id", id, t); err != nil {
			return "", err
		}
		n++
	}
	recordings := map[string]seededTranscript{
		"5eed000000000001": {language: "en", segments: []speech.Segment{
			seg(2, 600, 3100, "Fernhill IT support, Mira Novak speaking."),
			seg(1, 3600, 9800, "Hello, our new laptop does not find the printer on the second floor."),
			seg(2, 10200, 15400, "Is the laptop on the office network or on the guest network?"),
			seg(1, 15900, 19800, "On the guest network, I think."),
			seg(2, 20300, 30100, "Then please switch it to the office network. The printer should show up in a minute. I will stay on the line.")},
			summary: "The caller's new laptop did not find the printer on the second floor. It was on the guest network.\n" +
				"Mira Novak asked to move it to the office network.\n- Check that the printer shows up", score: 4},
		"5eed000000000003": {language: "en", segments: []speech.Segment{
			seg(0, 300, 8000, "Mira, can you take the call from Spreeblick this afternoon? I am at a customer until four."),
			seg(0, 8500, 16800, "Yes, I will take it. Send me the ticket number and I will call them back.")}},
	}
	for id, t := range recordings {
		row, err := recording.Get(ctx, tx, id)
		if err != nil {
			return "", err
		}
		text := speech.JoinSegments(t.segments, func(ch int) string {
			if ch == 1 {
				return partyName(row.From)
			}
			return partyName(row.To)
		})
		if err := recording.SaveTranscript(ctx, tx, id, recording.TranscriptDone, text); err != nil {
			return "", err
		}
		if err := s.speechResult(ctx, tx, "recording_id", id, t); err != nil {
			return "", err
		}
		n++
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.speech_seeded", TargetType: "settings", TargetID: "speech",
		Details: map[string]any{"transcripts": n}}); err != nil {
		return "", err
	}
	return strconv.Itoa(n) + " transcripts, summaries for Support", nil
}

func partyName(p recording.CallParty) string {
	if p.Name != "" {
		return p.Name
	}
	return p.Number
}

// speechResult stores the segments and summary of a seeded transcript as
// the local engine would have made them.
func (s *seeder) speechResult(ctx context.Context, tx *store.Tx, column string, id any, t seededTranscript) error {
	segs, err := jsonText(t.segments)
	if err != nil {
		return err
	}
	var audio int64
	for _, sg := range t.segments {
		audio = max(audio, sg.EndMS)
	}
	at := store.TimeValue(s.now.Add(-10 * time.Minute))
	state, engine, model := "none", "", ""
	var summarized any
	if t.summary != "" {
		state, engine, model, summarized = "done", "openai", "gpt-4o-mini", at
	}
	scored, score := "none", any(nil)
	if t.score > 0 {
		scored, score = "done", t.score
	}
	_, err = tx.Exec(ctx, `INSERT INTO speech_results (`+column+`, language, segments, transcript_engine, transcript_model, transcribed_at,
		processing_ms, audio_ms, summary, summary_state, summary_engine, summary_model, summarized_at, sentiment_state, sentiment_score,
		created_at, updated_at) VALUES (?, ?, ?, 'local', 'small', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, t.language, segs, at, audio*35/100, audio,
		t.summary, state, engine, model, summarized, scored, score, at, at)
	return err
}

func jsonText(v any) (string, error) {
	raw, err := json.Marshal(v)
	return string(raw), err
}
