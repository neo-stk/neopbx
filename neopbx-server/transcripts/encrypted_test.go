package transcripts

import (
	"bytes"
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

func TestEncryptedRecordingProtectsSpeech(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		env := newEnv(t, db, nil)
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
	})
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
		service := env.reopen(secret)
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
		service := env.reopen(secret)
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
		check(env.reopen(secret+"-other"), own, "invoice", 0, 1, plain, "Invoice one")
	})
}
