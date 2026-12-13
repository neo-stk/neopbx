package console

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/speech"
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
			})
		})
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
