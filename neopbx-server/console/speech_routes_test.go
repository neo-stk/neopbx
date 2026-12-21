package console

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
	"github.com/neodeskapp/neopbx/neopbx-server/recording/storage"
	"github.com/neodeskapp/neopbx/neopbx-server/speech"
	"github.com/neodeskapp/neopbx/neopbx-server/transcripts"
)

// The routes of the speech features, through the whole pipeline.

// wordsSTT hears the same words in every audio.
type wordsSTT struct{ text string }

func (w wordsSTT) Transcribe(ctx context.Context, req speech.TranscribeRequest) (speech.Transcript, error) {
	return speech.Transcript{Text: w.text, Language: "en", Segments: []speech.Segment{{StartMS: 0, EndMS: 900, Text: w.text,
		Words: []speech.Word{}}}}, nil
}

// readyLocalEngine replaces the local engine with one that is always
// ready and starts the speech jobs.
func readyLocalEngine(t *testing.T, s *server, text string) {
	t.Helper()
	svc := s.srv.deps.Speech
	svc.Registry().Add(speech.EngineLocal, func(set speech.Settings, role speech.Role) (speech.Engine, error) {
		if role != speech.RoleSpeechToText {
			return speech.Engine{}, speech.ErrUnsupported
		}
		return speech.Engine{Name: speech.EngineLocal, Model: "test", STT: wordsSTT{text}}, nil
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		svc.Run(ctx)
	}()
	t.Cleanup(func() { cancel(); <-done })
}

func waitForSpeech(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestSpeechSettingsAreCheckedAuditedAndKeepTheKey(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		s.addUser(owner, "gina", main, "group_admin")
		gina := s.login("gina", "gina-password", "192.0.2.181")
		got := owner.do("GET", "/api/speech/settings", nil).want(t, 200, "settings").data()
		if got["transcription"] != "local" || got["transcribe_voicemail"] != true || got["text_generation"] != "off" ||
			got["api_key_set"] != false || len(got["leaving"].([]any)) != 0 {
			t.Fatalf("defaults %v", got)
		}
		if a := gina.do("GET", "/api/speech/settings", nil); a.status != 403 {
			t.Errorf("a group admin reads the speech settings: %d", a.status)
		}
		cloud := map[string]any{"transcription": "openai", "service": map[string]any{"base_url": "https://api.example.org/v1",
			"speech_to_text_model": "whisper-1"}, "api_key": "sk-route-test-key"}
		if a := owner.do("PATCH", "/api/speech/settings", cloud); a.status != 403 || a.code() != "step_up_required" {
			t.Fatalf("a save without a step-up: %d %s", a.status, a.raw)
		}
		owner.stepUp(ownerPassword)
		saved := owner.do("PATCH", "/api/speech/settings", cloud).want(t, 200, "to the service")
		if strings.Contains(string(saved.raw), "sk-route-test-key") {
			t.Fatal("the answer holds the key")
		}
		d := saved.data()
		if d["api_key_set"] != true || fmt.Sprint(d["leaving"]) != "[speech_to_text]" || d["transcribe_voicemail"] != true {
			t.Fatalf("saved %v", d)
		}
		// Members left out keep their value, nested ones too.
		d = owner.do("PATCH", "/api/speech/settings", map[string]any{"local": map[string]any{"nice": 15}}).want(t, 200, "nice").data()
		if loc := d["local"].(map[string]any); loc["nice"].(float64) != 15 || loc["model"] != "base" || d["transcription"] != "openai" {
			t.Fatalf("a partial change: %v", d)
		}
		if a := owner.do("PATCH", "/api/speech/settings", map[string]any{"service": map[string]any{"base_url": "https://other.example.org/v1"}}); a.code() != "speech_key_required" {
			t.Errorf("a new address without the key: %d %s", a.status, a.raw)
		}
		if a := owner.do("PATCH", "/api/speech/settings", map[string]any{"local": map[string]any{"nice": 25}}); a.code() != "speech_setting_invalid" ||
			!strings.Contains(string(a.raw), "local.nice") {
			t.Errorf("a nice level out of range: %d %s", a.status, a.raw)
		}
		if a := owner.do("PATCH", "/api/speech/settings", map[string]any{"summary_department_ids": []string{"999999"}}); a.code() != "speech_setting_invalid" {
			t.Errorf("an unknown department: %d %s", a.status, a.raw)
		}
		owner.do("PATCH", "/api/speech/settings", map[string]any{"transcription": "local"}).want(t, 200, "back to local")
		var raw string
		if err := db.QueryRow(context.Background(), `SELECT value FROM server_config WHERE key = 'speech.settings'`).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(raw, "sk-route-test-key") {
			t.Fatal("the key is stored in plain text")
		}
		log := owner.do("GET", "/api/audit-log?limit=50", nil).want(t, 200, "audit")
		for _, action := range []string{"speech.settings_updated", "speech.service_enabled", "speech.service_disabled"} {
			if !strings.Contains(string(log.raw), `"`+action+`"`) {
				t.Errorf("no audit entry %s", action)
			}
		}
		// An API token with server.config needs no step-up.
		tok := owner.do("POST", "/api/tokens", map[string]any{"name": "speech script", "permissions": []string{"server.config"}}).
			want(t, 201, "token").data()["token"].(string)
		script := s.client("192.0.2.182")
		script.bearer = tok
		script.do("PATCH", "/api/speech/settings", map[string]any{"transcribe_recordings": true}).want(t, 200, "a token saves")
	})
}

func TestSpeechStatusModelsAndEngines(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		st := owner.do("GET", "/api/speech/status", nil).want(t, 200, "status").data()
		roles := st["roles"].([]any)
		stt := roles[0].(map[string]any)
		// No local engine is installed in the test's data folder.
		if len(roles) != 3 || stt["role"] != "speech_to_text" || stt["engine"] != "local" || stt["ready"] != false || stt["reason"] != "not_ready" {
			t.Fatalf("roles %v", roles)
		}
		if roles[1].(map[string]any)["reason"] != "off" || st["local"].(map[string]any)["engine_installed"] != false {
			t.Fatalf("status %v", st)
		}
		models := owner.do("GET", "/api/speech/models", nil).want(t, 200, "models")
		list := models.body["data"].([]any)
		if len(list) != len(speech.Models) || list[0].(map[string]any)["licence"] != "MIT" || list[0].(map[string]any)["installed"] != false {
			t.Fatalf("models %v", list)
		}
		owner.stepUp(ownerPassword)
		if a := owner.do("POST", "/api/speech/models/huge/install", map[string]any{}); a.code() != "speech_model_not_found" {
			t.Errorf("an unknown model: %d %s", a.status, a.raw)
		}
		if a := owner.do("DELETE", "/api/speech/models/huge", nil); a.code() != "speech_model_not_found" {
			t.Errorf("removing an unknown model: %d %s", a.status, a.raw)
		}
		owner.do("DELETE", "/api/speech/models/tiny", nil).want(t, 200, "remove a model that is not there")
		if a := owner.do("POST", "/api/speech/speak", map[string]any{"text": "Hallo"}); a.code() != "speech_engine_not_ready" {
			t.Errorf("speaking with text to speech off: %d %s", a.status, a.raw)
		}
		if a := owner.do("POST", "/api/speech/check", map[string]any{}); a.code() != "speech_service_not_set" {
			t.Errorf("a check without a service: %d %s", a.status, a.raw)
		}
		log := owner.do("GET", "/api/audit-log?limit=50", nil).want(t, 200, "audit")
		if !strings.Contains(string(log.raw), `"speech.model_removed"`) {
			t.Error("no audit entry speech.model_removed")
		}
	})
}

// TestTranscriptsFollowTheRightsOfTheirRecording: a transcript is read,
// asked for and found by whoever may play the recording, and by nobody
// else.
func TestTranscriptsFollowTheRightsOfTheirRecording(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		sales := s.department(owner, "Sales")
		benID := s.addUser(owner, "ben", main, "user")
		s.addUser(owner, "mara", sales, "manager")
		ben := s.login("ben", "ben-password", "192.0.2.183")
		mara := s.login("mara", "mara-password", "192.0.2.184")
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Ben", "account_id": benID}).
			want(t, 201, "extension").data()["id"].(string)
		addRecording(t, s, "00000000000000d1", main, ext)
		addRecording(t, s, "00000000000000d3", sales)
		readyLocalEngine(t, s, "please send the invoice")

		if a := ben.do("POST", "/api/speech/recordings/00000000000000d3/transcribe", map[string]any{}); a.status != 404 {
			t.Errorf("ben asks for another department's transcript: %d", a.status)
		}
		got := ben.do("POST", "/api/speech/recordings/00000000000000d1/transcribe", map[string]any{}).want(t, 202, "own recording").data()
		if got["source"] != "recording" || got["source_id"] != "00000000000000d1" {
			t.Fatalf("answer %v", got)
		}
		mara.do("POST", "/api/speech/recordings/00000000000000d3/transcribe", map[string]any{}).want(t, 202, "sales recording")
		waitForSpeech(t, "the transcripts", func() bool {
			a := ben.do("GET", "/api/speech/recordings/00000000000000d1", nil)
			b := mara.do("GET", "/api/speech/recordings/00000000000000d3", nil)
			return a.status == 200 && a.data()["transcript_state"] == "done" && b.status == 200 && b.data()["transcript_state"] == "done"
		})
		r := ben.do("GET", "/api/speech/recordings/00000000000000d1", nil).want(t, 200, "read").data()
		if r["text"] != "please send the invoice" || r["engine"] != "local" || len(r["segments"].([]any)) != 1 || r["summary_available"] != false {
			t.Fatalf("transcript %v", r)
		}
		if a := mara.do("GET", "/api/speech/recordings/00000000000000d1", nil); a.status != 404 {
			t.Errorf("the sales manager reads the head office's transcript: %d", a.status)
		}
		// The search finds only what each may play.
		find := func(c *client) string {
			var out []string
			for _, it := range c.do("GET", "/api/speech/search?q=INVOICE", nil).want(t, 200, "search").items() {
				out = append(out, it.(map[string]any)["source_id"].(string))
			}
			return strings.Join(out, ",")
		}
		if got := find(ben); got != "00000000000000d1" {
			t.Errorf("ben finds %s", got)
		}
		if got := find(mara); got != "00000000000000d3" {
			t.Errorf("the sales manager finds %s", got)
		}
		if a := ben.do("GET", "/api/speech/search?q=x", nil); a.code() != "speech_query_invalid" {
			t.Errorf("a one-letter search: %d %s", a.status, a.raw)
		}
		if a := ben.do("GET", "/api/speech/search?q=invoice&source=fax", nil); a.code() != "filter_invalid" {
			t.Errorf("an unknown source: %d %s", a.status, a.raw)
		}
		// Summaries are off until a department is named.
		if a := ben.do("POST", "/api/speech/recordings/00000000000000d1/summarize", map[string]any{}); a.code() != "speech_engine_not_ready" {
			t.Errorf("a summary with text generation off: %d %s", a.status, a.raw)
		}
		log := owner.do("GET", "/api/audit-log?limit=100", nil).want(t, 200, "audit")
		for _, action := range []string{"speech.transcript_requested", "speech.transcript_read"} {
			if !strings.Contains(string(log.raw), `"`+action+`"`) {
				t.Errorf("no audit entry %s", action)
			}
		}
		// Deleting the recording deletes its transcript.
		owner.do("DELETE", "/api/recordings/00000000000000d1", nil).want(t, 200, "delete")
		var n int
		if err := db.QueryRow(context.Background(), `SELECT COUNT(*) FROM speech_results WHERE recording_id = '00000000000000d1'`).Scan(&n); err != nil || n != 0 {
			t.Fatalf("%d results left, %v", n, err)
		}
	})
}

// A transcript panel reads the result again every few seconds while a
// summary is made: one person's reads of one transcript in one session
// write one audit entry per ten minutes, not one per read (#631).
func TestTranscriptReadsAreAuditedOncePerWindow(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		addRecording(t, s, "00000000000000e1", main)
		readyLocalEngine(t, s, "please call back")
		owner.do("POST", "/api/speech/recordings/00000000000000e1/transcribe", map[string]any{}).want(t, 202, "transcribe")
		waitForSpeech(t, "the transcript", func() bool {
			a := owner.do("GET", "/api/speech/recordings/00000000000000e1", nil)
			return a.status == 200 && a.data()["transcript_state"] == "done"
		})
		reads := func() int {
			var n int
			if err := db.QueryRow(context.Background(), `SELECT COUNT(*) FROM audit_log WHERE action = 'speech.transcript_read' AND target_id = '00000000000000e1'`).Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n
		}
		for range 3 {
			owner.do("GET", "/api/speech/recordings/00000000000000e1", nil).want(t, 200, "read")
		}
		if n := reads(); n != 1 {
			t.Fatalf("%d read entries for one person within the window, want 1", n)
		}
		// The same person in another session, from another address, is a read of its own
		other := s.login("olivia", ownerPassword, "192.0.2.20")
		other.do("GET", "/api/speech/recordings/00000000000000e1", nil).want(t, 200, "read in another session")
		if n := reads(); n != 2 {
			t.Fatalf("%d read entries after a read in another session, want 2", n)
		}
		s.clock.Add(10*time.Minute + time.Second)
		owner.do("GET", "/api/speech/recordings/00000000000000e1", nil).want(t, 200, "read after the window")
		if n := reads(); n != 3 {
			t.Fatalf("%d read entries after the window, want 3", n)
		}
	})
}

func TestHealthBeforeProtectingTenThousandTranscripts(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ctx := t.Context()
		const now = "2026-12-05T08:00:00.000Z"
		if _, err := db.Exec(ctx, `WITH RECURSIVE seq(num) AS (SELECT 1 UNION ALL SELECT num + 1 FROM seq WHERE num < 10000)
			INSERT INTO recordings (id, call_id, reason, started_at, created_at, state, encrypted, transcript, transcript_state)
			SELECT 'legacy-' || CAST(num AS TEXT), 'call', 'rule', ?, ?, 'ready', 1, 'invoice', 'done' FROM seq`, now, now); err != nil {
			t.Fatal(err)
		}
		stopHook := db.SetQueryHook(func(_ context.Context, query string) {
			if strings.Contains(query, "UPDATE recordings SET transcript =") {
				t.Fatal("converted a transcript before answering health")
			}
		})
		start := time.Now()
		srv := newServer(t, db, nil)
		srv.client("192.0.2.31").do("GET", "/api/health", nil).want(t, 200, "health")
		stopHook()
		if elapsed := time.Since(start); elapsed > 5*time.Second {
			t.Fatalf("health took %s", elapsed)
		} else {
			t.Logf("health answered after %s", elapsed)
		}
		svc := srv.srv.deps.Speech
		var writes atomic.Int32
		first, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		stopHook = db.SetQueryHook(func(_ context.Context, query string) {
			if strings.Contains(query, "UPDATE recordings SET transcript =") && writes.Add(1) == 501 {
				cancel()
			}
		})
		svc.Run(first)
		stopHook()
		remaining := func() int {
			t.Helper()
			var count int
			if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM recordings WHERE transcript = 'invoice'`).Scan(&count); err != nil {
				t.Fatal(err)
			}
			return count
		}
		if left := remaining(); left == 0 || left == 10000 {
			t.Fatalf("after stopping the worker, %d plain rows remain", left)
		}
		cursor, ok, err := db.GetConfig(ctx, "recording.speech.v1")
		if err != nil || !ok || cursor == "" || cursor == "done" {
			t.Fatalf("no intermediate checkpoint after interruption: %q, %v", cursor, err)
		}
		for _, id := range []string{"legacy-1", "legacy-9999"} {
			result, err := svc.Result(ctx, transcripts.SourceRecording, id)
			if err != nil || result.Text != "invoice" {
				t.Fatalf("read %s: %q, %v", id, result.Text, err)
			}
		}
		hits, total, err := svc.Search(ctx, transcripts.Scope{RecordingCond: "1=1"}, transcripts.SearchQuery{Text: "invoice", Limit: 1})
		if err != nil || total != 10000 || len(hits) != 1 {
			t.Fatalf("search during conversion: %d hits, total %d, %v", len(hits), total, err)
		}
		restart, stop := context.WithTimeout(ctx, 2*time.Minute)
		done := make(chan struct{})
		go func() {
			defer close(done)
			svc.Run(restart)
		}()
		defer func() { stop(); <-done }()
		for {
			value, _, err := db.GetConfig(ctx, "recording.speech.v1")
			if err != nil || restart.Err() != nil {
				t.Fatalf("conversion after restart: %v, %v", err, restart.Err())
			}
			if value == "done" {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if left := remaining(); left != 0 {
			t.Fatalf("%d rows still plain", left)
		}
		_, total, err = svc.Search(ctx, transcripts.Scope{RecordingCond: "1=1"}, transcripts.SearchQuery{Text: "invoice", Limit: 1})
		if err != nil || total != 10000 {
			t.Fatalf("%d readable after restart, %v", total, err)
		}
	})
}

func TestEncryptedTranscriptSearchFollowsTheRecording(t *testing.T) {
	for name, multi := range map[string]bool{"departments": false, "companies": true} {
		t.Run(name, func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) {
				srv := newServer(t, db, nil)
				owner := srv.setup()
				main, sales := defaultDepartment(t, owner), srv.department(owner, "Sales")
				srv.addUser(owner, "mia", sales, "manager")
				srv.addUser(owner, "uma", main, "manager")
				if multi {
					if err := db.SetConfig(t.Context(), access.MultiCompanyKey, "1"); err != nil {
						t.Fatal(err)
					}
				}
				insert := func(id, department, text string) {
					addRecording(t, srv, id, department)
					value, err := srv.srv.deps.Recording.Key().SealSpeech(id, "transcript", text)
					if err != nil {
						t.Fatal(err)
					}
					if _, err := db.Exec(t.Context(), `UPDATE recordings SET encrypted = 1, transcript = ?, transcript_state = 'done' WHERE id = ?`, value, id); err != nil {
						t.Fatal(err)
					}
				}
				const first, second = "00000000000000d1", "00000000000000d2"
				insert(first, sales, "Sales invoice")
				insert(second, main, "Main invoice")
				check := func(person *client, own, other, text string) {
					t.Helper()
					const path = "/api/speech/recordings/"
					person.do("GET", path+other, nil).want(t, 404, "other recording")
					if got := person.do("GET", path+own, nil).want(t, 200, "own recording").data()["text"]; got != text {
						t.Errorf("recording text %v, want %s", got, text)
					}
					hits := person.do("GET", "/api/speech/search?q=invoice", nil).want(t, 200, "search").items()
					if len(hits) != 1 || hits[0].(map[string]any)["source_id"] != own || hits[0].(map[string]any)["snippet"] != text {
						t.Errorf("search for %s: %v", own, hits)
					}
				}
				check(srv.login("mia", "mia-password", "192.0.2.31"), first, second, "Sales invoice")
				check(srv.login("uma", "uma-password", "192.0.2.32"), second, first, "Main invoice")
				if err := db.SetConfig(t.Context(), "recording.speech.v1", "done"); err != nil {
					t.Fatal(err)
				}
				mia := srv.login("mia", "mia-password", "192.0.2.33")
				for _, field := range []string{"segments", "summary", "transcript"} {
					if _, err := db.Exec(t.Context(), `DELETE FROM speech_results WHERE recording_id = ?`, first); err != nil {
						t.Fatal(err)
					}
					query := `UPDATE recordings SET transcript = 'damaged' WHERE id = ?`
					if field != "transcript" {
						query = `INSERT INTO speech_results (recording_id, ` + field + `, created_at, updated_at) VALUES (?, 'damaged', '2026-12-05T08:00:00.000Z', '2026-12-05T08:00:00.000Z')`
					}
					if _, err := db.Exec(t.Context(), query, first); err != nil {
						t.Fatal(err)
					}
					answer := mia.do("GET", "/api/speech/recordings/"+first, nil)
					if answer.status != 409 || answer.code() != "recording_unreadable" {
						t.Errorf("damaged %s: %d %s", field, answer.status, answer.code())
					}
					if hits := mia.do("GET", "/api/speech/search?q=invoice", nil).want(t, 200, "search").items(); len(hits) != 0 {
						t.Errorf("damaged %s still appears in search", field)
					}
				}
			})
		})
	}
}

type repairSummary struct{}

func (repairSummary) Generate(context.Context, speech.GenerateRequest) (string, error) {
	return "new summary", nil
}

func TestUnreadableSpeechRefusesSummaryButAcceptsRepair(t *testing.T) {
	for _, field := range []string{"transcript", "segments", "summary"} {
		t.Run(field, func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) {
				testSpeechRepair(t, db, field)
			})
		})
	}
}

func testSpeechRepair(t *testing.T, db *store.DB, damaged string) {
	ctx := t.Context()
	srv := newServer(t, db, nil)
	owner := srv.setup()
	department := defaultDepartment(t, owner)
	const id = "00000000000000d1"
	const path = "/api/speech/recordings/" + id
	file := addRecording(t, srv, id, department)
	key := srv.srv.deps.Recording.Key()
	audio, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var sealed bytes.Buffer
	if err := key.Encrypt(&sealed, bytes.NewReader(audio), int64(len(audio))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, sealed.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	protect := func(field, value string) string {
		if field == damaged {
			return recording.SpeechPrefix + "damaged"
		}
		stored, err := key.SealSpeech(id, field, value)
		if err != nil {
			t.Fatal(err)
		}
		return stored
	}
	text, segments, summary := protect("transcript", "old"), protect("segments", `[{"text":"old"}]`), protect("summary", "old summary")
	if _, err := db.Exec(ctx, `UPDATE recordings SET encrypted = 1, size_bytes = ?, transcript_state = 'done', transcript = ? WHERE id = ?`, sealed.Len(), text, id); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO speech_results (recording_id, segments, summary, summary_state, created_at, updated_at)
		VALUES (?, ?, ?, 'done', '2026-12-05T08:00:00.000Z', '2026-12-05T08:00:00.000Z')`, id, segments, summary); err != nil {
		t.Fatal(err)
	}
	if err := db.SetConfig(ctx, storage.ProgressSetting, "done"); err != nil {
		t.Fatal(err)
	}
	service := srv.srv.deps.Speech
	service.Registry().Add("test", func(speech.Settings, speech.Role) (speech.Engine, error) {
		return speech.Engine{Name: "test", Text: repairSummary{}, STT: wordsSTT{"repaired"}}, nil
	})
	settings := service.Settings()
	settings.TextGeneration, settings.Transcription = "test", "test"
	settings.SummaryDepartmentIDs = []string{department}
	service.Apply(settings)
	if answer := owner.do("POST", path+"/summarize", nil); answer.status != 409 || answer.code() != "recording_unreadable" {
		t.Errorf("summary: %d %s", answer.status, answer.code())
	}
	var unchanged int
	if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM recordings r JOIN speech_results s ON s.recording_id = r.id
		WHERE r.id = ? AND r.transcript_state = 'done' AND r.transcript = ? AND s.segments = ? AND s.summary = ? AND s.summary_state = 'done'`, id, text, segments, summary).Scan(&unchanged); err != nil {
		t.Fatal(err)
	}
	if pending, _ := service.QueueList(); unchanged != 1 || len(pending) != 0 {
		t.Errorf("refused summary: unchanged rows %d, queued %d", unchanged, len(pending))
	}
	log := owner.do("GET", "/api/audit-log?limit=50", nil).want(t, 200, "audit")
	if strings.Contains(string(log.raw), `"speech.summary_requested"`) {
		t.Error("refused summary was audited as requested")
	}
	answer := owner.do("POST", path+"/transcribe", nil).want(t, 202, "repair").data()
	if answer["transcript_state"] != "pending" || answer["text"] != "" || answer["summary"] != "" || answer["source_id"] != id {
		t.Error("repair response should contain pending state without old text")
	}
	if pending, _ := service.QueueList(); len(pending) != 1 || pending[0].Kind != transcripts.JobTranscript {
		t.Fatalf("repair queue: %+v", pending)
	}
	readyLocalEngine(t, srv, "repaired")
	waitForSpeech(t, "repair", func() bool {
		pending, done := service.QueueList()
		return len(pending) == 0 && len(done) != 0
	})
	result := owner.do("GET", path, nil).want(t, 200, "after repair").data()
	if result["text"] != "repaired" || result["transcript_state"] != "done" || len(result["segments"].([]any)) != 1 {
		t.Error("repair did not restore the transcript and segments")
	}
	if damaged == "summary" {
		if result["summary"] != "" || result["summary_state"] != "none" {
			t.Error("repair left an unreadable summary")
		}
	} else if result["summary"] != "old summary" || result["summary_state"] != "done" {
		t.Error("repair discarded a readable summary")
	}
}

func TestVoicemailTranscriptsFollowTheirBox(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		benID := s.addUser(owner, "ben", main, "user")
		s.addUser(owner, "cleo", main, "user")
		ben := s.login("ben", "ben-password", "192.0.2.185")
		cleo := s.login("cleo", "cleo-password", "192.0.2.186")
		ext := owner.do("POST", "/api/extensions", map[string]any{"number": "202", "name": "Ben", "account_id": benID}).
			want(t, 201, "extension").data()["id"].(string)
		ctx := context.Background()
		now := "2026-12-05T08:00:00.000Z"
		box, err := db.Insert(ctx, `INSERT INTO voicemail_boxes (kind, department_id, extension_id, account_id, created_at, updated_at) VALUES ('extension', ?, ?, ?, ?, ?)`, main, ext, benID, now, now)
		if err != nil {
			t.Fatal(err)
		}
		msg, err := db.Insert(ctx, `INSERT INTO voicemail_messages (box_id, caller_number, received_at, duration_ms, size_bytes, file, transcript, transcript_status)
			VALUES (?, '+493023125044', ?, 3000, 1000, 'voicemail/messages/x.wav', 'Hello Ben, about the invoice.', 'done')`, box, now)
		if err != nil {
			t.Fatal(err)
		}
		path := fmt.Sprintf("/api/speech/voicemail/%d", msg)
		got := ben.do("GET", path, nil).want(t, 200, "own message").data()
		if got["text"] != "Hello Ben, about the invoice." || got["transcript_state"] != "done" || got["summary_state"] != "none" {
			t.Fatalf("message %v", got)
		}
		if a := cleo.do("GET", path, nil); a.status != 404 {
			t.Errorf("someone else reads the transcript: %d", a.status)
		}
		if a := cleo.do("POST", path+"/transcribe", map[string]any{}); a.status != 404 {
			t.Errorf("someone else asks for a transcript: %d", a.status)
		}
		hits := ben.do("GET", "/api/speech/search?q=invoice&source=voicemail", nil).want(t, 200, "search").items()
		if len(hits) != 1 || hits[0].(map[string]any)["box_id"] != fmt.Sprint(box) || hits[0].(map[string]any)["to_number"] != "202" {
			t.Fatalf("hits %v", hits)
		}
		if hits := cleo.do("GET", "/api/speech/search?q=invoice", nil).want(t, 200, "search").items(); len(hits) != 0 {
			t.Fatalf("someone else finds %v", hits)
		}
	})
}
