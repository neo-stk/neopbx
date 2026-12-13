package transcripts

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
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
	if err := service.recordingKey.ProtectExisting(env.ctx, env.db); err != nil {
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
		if err := db.DeleteConfig(env.ctx, "recording.speech.v1"); err != nil {
			t.Fatal(err)
		}
		id := env.encryptedRecording(1)
		const original = recording.SpeechPrefix + " invoice"
		if err := recording.SaveTranscript(env.ctx, db, id, recording.TranscriptDone, original); err != nil {
			t.Fatal(err)
		}
		env.svc = env.reopen(secret)
		check := func() {
			t.Helper()
			result, err := env.svc.Result(env.ctx, SourceRecording, id)
			if err != nil || result.Text != original {
				t.Fatalf("legacy transcript: %q, %v", result.Text, err)
			}
			hits, total, err := env.svc.Search(env.ctx, Scope{RecordingCond: "1=1"}, SearchQuery{Text: "invoice"})
			if err != nil || total != 1 || len(hits) != 1 || hits[0].Snippet != original {
				t.Fatalf("legacy search: %+v, total %d, %v", hits, total, err)
			}
		}
		check()
		env.start()
		env.waitForProtection()
		env.close()
		check()
		var stored string
		if err := db.QueryRow(env.ctx, `SELECT transcript FROM recordings WHERE id = ?`, id).Scan(&stored); err != nil || strings.Contains(stored, "invoice") {
			t.Fatalf("legacy speech was not protected: %v", err)
		}
		if err := recording.SaveTranscript(env.ctx, db, id, recording.TranscriptDone, original); err != nil {
			t.Fatal(err)
		}
		if _, err := env.reopen(secret).Result(env.ctx, SourceRecording, id); !errors.Is(err, recording.ErrDecrypt) {
			t.Errorf("invalid value after conversion: %v", err)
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
		own := Scope{OwnExtension: owner}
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
