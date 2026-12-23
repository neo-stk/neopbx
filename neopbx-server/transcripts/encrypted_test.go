package transcripts

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
	"github.com/neodeskapp/neopbx/neopbx-server/recording/storage"
)

func (env *env) encryptedRecording(department int64, parties ...int64) string {
	env.t.Helper()
	id := env.recording(department, parties...)
	row, err := recording.Get(env.ctx, env.db, id)
	if err != nil {
		env.t.Fatal(err)
	}
	plain, err := os.ReadFile(filepath.Join(env.media, row.File))
	if err != nil {
		env.t.Fatal(err)
	}
	var sealed bytes.Buffer
	if err := env.rec.Key().Encrypt(&sealed, bytes.NewReader(plain), int64(len(plain))); err != nil {
		env.t.Fatal(err)
	}
	env.write(row.File, sealed.Bytes())
	if _, err := env.db.Exec(env.ctx, `UPDATE recordings SET encrypted = 1, size_bytes = ? WHERE id = ?`, sealed.Len(), id); err != nil {
		env.t.Fatal(err)
	}
	return id
}

func (env *env) storedSpeech(id string) [3]string {
	env.t.Helper()
	var values [3]string
	if err := env.db.QueryRow(env.ctx, `SELECT r.transcript, s.segments, s.summary FROM recordings r
		JOIN speech_results s ON s.recording_id = r.id WHERE r.id = ?`, id).Scan(&values[0], &values[1], &values[2]); err != nil {
		env.t.Fatal(err)
	}
	return values
}

func (env *env) reopen(serverSecret string) *Service {
	env.t.Helper()
	service, err := New(Options{Store: env.db, Secret: serverSecret, Dir: env.t.TempDir()})
	if err != nil {
		env.t.Fatal(err)
	}
	return service
}

func (env *env) protectRestoredSpeech() *Service {
	env.t.Helper()
	if err := env.db.DeleteConfig(env.ctx, "recording.speech.v1"); err != nil {
		env.t.Fatal(err)
	}
	service := env.reopen(secret)
	if err := service.recordingKey.ProtectExisting(env.ctx, env.db, service.log); err != nil {
		env.t.Fatal(err)
	}
	return service
}

func (env *env) waitForProtection() {
	env.t.Helper()
	env.until("speech protection", func() bool {
		value, _, err := env.db.GetConfig(env.ctx, "recording.speech.v1")
		return err == nil && value == "done"
	})
}

func TestEncryptedRecordingProtectsSpeech(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		env := newEnv(t, db, nil)
		env.waitForProtection()
		id := env.encryptedRecording(1)
		settings := env.svc.Settings()
		settings.TextGeneration = "fake-text"
		settings.SummarizeRecordings = true
		settings.SummaryDepartmentIDs = []string{"1"}
		env.svc.Apply(settings)
		if err := env.svc.RequestTranscript(env.ctx, SourceRecording, id); err != nil {
			t.Fatal(err)
		}
		env.until("summary", func() bool {
			result, err := readRow(env.ctx, db, SourceRecording, id)
			return err == nil && result.summaryState == SummaryDone
		})
		env.close()
		const text = "Clara Caller: low\nAnna Agent: high"
		if len(env.text.inputs) != 1 || !strings.HasSuffix(env.text.inputs[0], text) {
			t.Fatal("the summary engine did not get the transcript")
		}
		stored := env.storedSpeech(id)
		for index, fragment := range []string{"Clara Caller", `"low"`, "call back"} {
			if stored[index] == "" || strings.Contains(stored[index], fragment) {
				t.Errorf("speech field %d is missing or readable without the key", index)
			}
		}
		if _, err := env.reopen(secret+"-other").Result(env.ctx, SourceRecording, id); err == nil {
			t.Error("a different server secret opened the result")
		}
		service := env.reopen(secret)
		result, err := service.Result(env.ctx, SourceRecording, id)
		if err != nil || result.Text != text || result.Summary != "The caller asks for a call back." || len(result.Segments) != 2 ||
			len(result.Segments[1].Words) != 1 || result.Segments[1].Words[0].Text != "high" {
			t.Fatalf("result after restart: %+v, %v", result, err)
		}
		if env.storedSpeech(id) != stored {
			t.Error("restart changed encrypted speech")
		}
		if _, err := db.Exec(env.ctx, `UPDATE speech_results SET summary = ? WHERE recording_id = ?`, stored[0], id); err != nil {
			t.Fatal(err)
		}
		if _, err := service.Result(env.ctx, SourceRecording, id); err == nil {
			t.Error("a transcript opened as a summary")
		}
		other := env.encryptedRecording(1)
		if err := recording.SaveTranscript(env.ctx, db, other, recording.TranscriptDone, stored[0]); err != nil {
			t.Fatal(err)
		}
		if _, err := service.Result(env.ctx, SourceRecording, other); !errors.Is(err, recording.ErrDecrypt) {
			t.Errorf("a transcript opened for another recording: %v", err)
		}
	})
}

func TestLegacyTranscriptBeginningWithTheMarker(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		env := newEnv(t, db, nil)
		env.close()
		if err := db.DeleteConfig(env.ctx, storage.ProgressSetting); err != nil {
			t.Fatal(err)
		}
		other := env.reopen(secret + "-other")
		fields := []string{"transcript", "segments", "summary"}
		originals := map[string][3]string{}
		for index, field := range append(fields, "literal") {
			id := env.encryptedRecording(1)
			values := [3]string{"invoice", `[{"text":"invoice"}]`, "invoice summary"}
			if field == "literal" {
				values[0] = recording.SpeechPrefix + " invoice"
			} else {
				sealed, err := other.recordingKey.SealSpeech(id, field, values[index])
				if err != nil {
					t.Fatal(err)
				}
				values[index] = sealed
			}
			if err := recording.SaveTranscript(env.ctx, db, id, recording.TranscriptDone, values[0]); err != nil {
				t.Fatal(err)
			}
			if err := setSummary(env.ctx, db, SourceRecording, id, SummaryDone, values[2], "fake-text", "", "", time.Now()); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(env.ctx, `UPDATE speech_results SET segments = ? WHERE recording_id = ?`, values[1], id); err != nil {
				t.Fatal(err)
			}
			originals[id] = values
		}
		check := func() {
			t.Helper()
			for id := range originals {
				if _, err := env.svc.Result(env.ctx, SourceRecording, id); !errors.Is(err, recording.ErrDecrypt) {
					t.Errorf("unreadable result %s returned %v", id, err)
				}
			}
			hits, total, err := env.svc.Search(env.ctx, Scope{RecordingCond: "1=1"}, SearchQuery{Text: "invoice"})
			if err != nil || total != 0 || len(hits) != 0 {
				t.Errorf("unreadable results in search: total %d, %v", total, err)
			}
		}
		check()
		var logs bytes.Buffer
		env.svc.log = slog.New(slog.NewTextHandler(&logs, nil))
		env.start()
		env.waitForProtection()
		env.close()
		if !strings.Contains(logs.String(), "count=4") || strings.Contains(logs.String(), "invoice") {
			t.Error("conversion must count unreadable recordings without logging their content")
		}
		check()
		for id, original := range originals {
			for index, stored := range env.storedSpeech(id) {
				if strings.HasPrefix(original[index], recording.SpeechPrefix) {
					if stored != original[index] {
						t.Errorf("conversion rewrote unreadable %s", fields[index])
					}
				} else if plain, err := env.rec.Key().OpenSpeech(id, fields[index], stored); err != nil || plain != original[index] {
					t.Errorf("conversion did not protect neighbouring %s: %v", fields[index], err)
				}
			}
		}
	})
}

func TestSearchKeepsCountAndHitsInOneSnapshot(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		env := newEnv(t, db, nil)
		env.close()
		plain := env.recording(1)
		other := env.encryptedRecording(1)
		if err := recording.SaveTranscript(env.ctx, db, plain, recording.TranscriptDone, "invoice"); err != nil {
			t.Fatal(err)
		}
		sealed, err := env.rec.Key().SealSpeech(other, "transcript", "unrelated")
		if err != nil {
			t.Fatal(err)
		}
		changed := false
		defer db.SetQueryHook(func(ctx context.Context, query string) {
			if !changed && strings.Contains(query, "ORDER BY at DESC") {
				changed = true
				if err := recording.SaveTranscript(ctx, db, other, recording.TranscriptDone, sealed); err != nil {
					t.Fatal(err)
				}
			}
		})()
		hits, total, err := env.svc.Search(env.ctx, Scope{RecordingCond: "1=1"}, SearchQuery{Text: "invoice", Limit: 1})
		if !changed || err != nil || total != 1 || len(hits) != 1 || hits[0].SourceID != plain {
			t.Fatalf("search during a write: %+v, total %d, changed %t, %v", hits, total, changed, err)
		}
	})
}

func TestConversionRereadsChangedSpeech(t *testing.T) {
	db := storetest.PostgresMigrated(t)
	env := newEnv(t, db, nil)
	env.close()
	id := env.encryptedRecording(1)
	if err := setSummary(env.ctx, db, SourceRecording, id, SummaryDone, "old summary", "fake-text", "", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(env.ctx, `UPDATE speech_results SET segments = '[{"text":"invoice"}]' WHERE recording_id = ?`, id); err != nil {
		t.Fatal(err)
	}
	changed := false
	defer db.SetQueryHook(func(ctx context.Context, query string) {
		if !changed && strings.Contains(query, "UPDATE speech_results SET segments =") {
			changed = true
			if _, err := db.Exec(ctx, `UPDATE speech_results SET summary = 'new summary' WHERE recording_id = ?`, id); err != nil {
				t.Fatal(err)
			}
		}
	})()
	service := env.protectRestoredSpeech()
	result, err := service.Result(env.ctx, SourceRecording, id)
	if !changed || err != nil || result.Summary != "new summary" || len(result.Segments) != 1 || result.Segments[0].Text != "invoice" {
		t.Fatalf("concurrent summary change: %+v, changed %t, %v", result, changed, err)
	}
}

func TestConversionAndRetranscriptionLockInTheSameOrder(t *testing.T) {
	db := storetest.PostgresMigrated(t)
	env := newEnv(t, db, nil)
	env.close()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	id := env.encryptedRecording(1)
	if err := db.DeleteConfig(ctx, storage.ProgressSetting); err != nil {
		t.Fatal(err)
	}
	if err := recording.SaveTranscript(ctx, db, id, recording.TranscriptDone, "old transcript"); err != nil {
		t.Fatal(err)
	}
	if err := setSummary(ctx, db, SourceRecording, id, SummaryDone, "old summary", "fake-text", "", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := env.svc.RequestTranscript(ctx, SourceRecording, id); err != nil {
		t.Fatal(err)
	}
	conversionHasRecording := make(chan struct{})
	jobWantsRecording := make(chan struct{})
	var conversionOnce, jobOnce sync.Once
	defer db.SetQueryHook(func(ctx context.Context, query string) {
		switch {
		case strings.Contains(query, "UPDATE speech_results SET segments ="):
			conversionOnce.Do(func() {
				close(conversionHasRecording)
				select {
				case <-jobWantsRecording:
				case <-ctx.Done():
				}
			})
		case strings.Contains(query, "UPDATE recordings SET transcript_state ="):
			jobOnce.Do(func() { close(jobWantsRecording) })
		case strings.Contains(query, "UPDATE speech_results SET language ="):
			select {
			case <-jobWantsRecording:
			default:
				t.Error("the job locks speech results before the recording")
			}
		}
	})()
	finished := make(chan error, 1)
	go func() { finished <- env.svc.recordingKey.ProtectExisting(ctx, db, env.svc.log) }()
	select {
	case <-conversionHasRecording:
	case err := <-finished:
		t.Fatalf("conversion never reached the speech row: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	env.svc.run(ctx, env.svc.next())
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
	result, err := env.svc.Result(ctx, SourceRecording, id)
	if err != nil || result.TranscriptState != recording.TranscriptDone || len(result.Segments) != 2 || !strings.Contains(result.Text, "low") {
		t.Errorf("repeat during conversion: state %s, segments %d, %v", result.TranscriptState, len(result.Segments), err)
	}
}

func TestAbortedTranscriptSaveRetriesWithoutRunningTheEngineAgain(t *testing.T) {
	db := storetest.PostgresMigrated(t)
	env := newEnv(t, db, nil)
	env.close()
	id := env.encryptedRecording(1)
	for _, query := range []string{
		`CREATE SEQUENCE save_attempt`,
		`CREATE FUNCTION abort_first_save() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			IF nextval('save_attempt') = 1 THEN RAISE EXCEPTION 'abort save' USING ERRCODE = '40P01'; END IF;
			RETURN NEW;
		END $$`,
		`CREATE TRIGGER abort_save BEFORE UPDATE OF segments ON speech_results FOR EACH ROW EXECUTE FUNCTION abort_first_save()`,
	} {
		if _, err := db.Exec(env.ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	if err := env.svc.RequestTranscript(env.ctx, SourceRecording, id); err != nil {
		t.Fatal(err)
	}
	env.svc.run(t.Context(), env.svc.next())
	result, err := env.svc.Result(env.ctx, SourceRecording, id)
	pending, done := env.svc.QueueList()
	if err != nil || result.TranscriptState != recording.TranscriptDone || len(result.Segments) != 2 || env.stt.calls != 2 || len(pending) != 0 || len(done) != 1 || !done[0].OK {
		t.Errorf("state %s, %d segments, %d channel requests, %d pending, done %+v, %v", result.TranscriptState, len(result.Segments), env.stt.calls, len(pending), done, err)
	}
	previous := env.storedSpeech(id)
	if _, err := db.Exec(env.ctx, `CREATE OR REPLACE FUNCTION abort_first_save() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			PERFORM nextval('save_attempt');
			RAISE EXCEPTION 'abort every save' USING ERRCODE = '40001';
		END $$`); err != nil {
		t.Fatal(err)
	}
	if err := env.svc.RequestTranscript(env.ctx, SourceRecording, id); err != nil {
		t.Fatal(err)
	}
	env.svc.run(t.Context(), env.svc.next())
	var attempts int
	if err := db.QueryRow(env.ctx, `SELECT last_value FROM save_attempt`).Scan(&attempts); err != nil {
		t.Fatal(err)
	}
	state, _ := env.recordingState(id)
	if state != recording.TranscriptFailed || attempts != 5 || env.stt.calls != 4 || env.storedSpeech(id) != previous {
		t.Errorf("persistent abort: state %s, total attempts %d, channel requests %d", state, attempts, env.stt.calls)
	}
}

func TestExistingEncryptedRecordingsKeepTheirSpeech(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		env := newEnv(t, db, nil)
		env.close()
		plain := env.recording(1)
		sealed := env.encryptedRecording(1)
		original := [3]string{"Please send an invoice", `[{"text":"invoice"}]`, "Customer asks for a receipt"}
		for _, id := range []string{plain, sealed} {
			if err := recording.SaveTranscript(env.ctx, db, id, recording.TranscriptDone, original[0]); err != nil {
				t.Fatal(err)
			}
			if err := setSummary(env.ctx, db, SourceRecording, id, SummaryDone, original[2], "fake-text", "", "", time.Now()); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(env.ctx, `UPDATE speech_results SET segments = ? WHERE recording_id = ?`, original[1], id); err != nil {
				t.Fatal(err)
			}
		}
		service := env.protectRestoredSpeech()
		if env.storedSpeech(plain) != original {
			t.Fatal("changed speech for an unencrypted recording")
		}
		for index, field := range env.storedSpeech(sealed) {
			if field == "" || field == original[index] {
				t.Errorf("old field %d is missing or still readable", index)
			}
		}
		result, err := service.Result(env.ctx, SourceRecording, sealed)
		if err != nil || result.Text != original[0] || result.Summary != original[2] || len(result.Segments) != 1 || result.Segments[0].Text != "invoice" {
			t.Fatalf("old result: %+v, %v", result, err)
		}
	})
}

func TestSearchOpensOnlyVisibleRecordingSpeech(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		env := newEnv(t, db, nil)
		env.close()
		sales := env.department("Sales")
		owner := env.extension("201", 1)
		plain := env.recording(1, owner)
		protected := env.encryptedRecording(1, owner)
		unrelated := env.encryptedRecording(1, owner)
		other := env.encryptedRecording(sales)
		for id, text := range map[string]string{plain: "Invoice one", protected: "Invoice two", unrelated: "No order", other: "Invoice three"} {
			if err := recording.SaveTranscript(env.ctx, db, id, recording.TranscriptDone, text); err != nil {
				t.Fatal(err)
			}
		}
		if err := setSummary(env.ctx, db, SourceRecording, protected, SummaryDone, "Send the receipt", "fake-text", "", "", time.Now()); err != nil {
			t.Fatal(err)
		}
		service := env.protectRestoredSpeech()
		own := Scope{OwnExtension: owner, Own: calling.Own{Held: []calling.Held{{ExtensionID: owner}}}}
		department := Scope{RecordingCond: "r.department_id = ?", RecordingArgs: []any{sales}}
		check := func(service *Service, scope Scope, text string, offset, wantTotal int, wantID, snippet string) {
			t.Helper()
			hits, total, err := service.Search(env.ctx, scope, SearchQuery{Text: text, Limit: 1, Offset: offset})
			if err != nil || total != wantTotal || (wantID == "" && len(hits) != 0) ||
				(wantID != "" && (len(hits) != 1 || hits[0].SourceID != wantID || hits[0].Snippet != snippet)) {
				t.Errorf("search %q offset %d: %+v, total %d, %v; want %s of %d", text, offset, hits, total, err, wantID, wantTotal)
			}
		}
		check(service, own, "invoice", 0, 2, protected, "Invoice two")
		check(service, own, "invoice", 1, 2, plain, "Invoice one")
		check(service, own, "invoice", 2, 2, "", "")
		check(service, own, "RECEIPT", 0, 1, protected, "Send the receipt")
		check(service, department, "receipt", 0, 0, "", "")
		check(service, department, "invoice", 0, 1, other, "Invoice three")
		check(service, Scope{}, "invoice", 0, 0, "", "")
		wrong := env.reopen(secret + "-other")
		var logs bytes.Buffer
		wrong.log = slog.New(slog.NewTextHandler(&logs, nil))
		check(wrong, own, "invoice", 0, 1, plain, "Invoice one")
		if !strings.Contains(logs.String(), "count=2") || strings.Contains(strings.ToLower(logs.String()), "invoice") {
			t.Errorf("search should log only the number of skipped rows: %s", logs.String())
		}
	})
}
