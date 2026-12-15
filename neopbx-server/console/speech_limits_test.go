package console

import (
	"context"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/speech"
)

type speechSummary struct{}

func (speechSummary) Generate(context.Context, speech.GenerateRequest) (string, error) {
	return "Send the invoice.", nil
}

func TestManualSpeechRequestsShareAnAccountLimit(t *testing.T) {
	for name, multi := range map[string]bool{"departments": false, "companies": true} {
		t.Run(name, func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) { testManualSpeechLimit(t, db, multi) })
		})
	}
}

func testManualSpeechLimit(t *testing.T, db *store.DB, multi bool) {
	srv := newServer(t, db, nil)
	owner := srv.setup()
	main, sales := defaultDepartment(t, owner), srv.department(owner, "Sales")
	type reader struct {
		person, token      *client
		recording, message string
	}
	add := func(name, department, number, recording string) reader {
		account := srv.addUser(owner, name, department, "manager")
		owner.do("POST", "/api/extensions", map[string]any{"number": number, "name": name, "account_id": account, "department_id": department}).want(t, 201, "extension")
		person := srv.login(name, name+"-password", "192.0.2.20")
		token := srv.client("192.0.2.21")
		token.bearer = person.do("POST", "/api/tokens", map[string]any{"name": "review", "permissions": []string{"recording.view", "voicemail.view"}}).want(t, 201, "token").data()["token"].(string)
		box := person.do("GET", "/api/voicemail/my-boxes", nil).want(t, 200, "box").items()[0].(map[string]any)
		message := leaveMessage(t, srv, box["id"].(string), "+493023125017")
		addRecording(t, srv, recording, department)
		return reader{person, token, "/api/speech/recordings/" + recording, "/api/speech/voicemail/" + message}
	}
	readers := []reader{add("mia", main, "201", "00000000000000d1"), add("uma", sales, "301", "00000000000000d2")}
	if multi {
		if err := db.SetConfig(t.Context(), access.MultiCompanyKey, "1"); err != nil {
			t.Fatal(err)
		}
	}
	service := srv.srv.deps.Speech
	service.Registry().Add("test", func(speech.Settings, speech.Role) (speech.Engine, error) {
		return speech.Engine{Name: "test", Text: speechSummary{}}, nil
	})
	settings := service.Settings()
	settings.TextGeneration = "test"
	settings.SummaryDepartmentIDs = []string{main, sales}
	service.Apply(settings)
	readyLocalEngine(t, srv, "Please send the invoice.")
	request := func(person *client, path string) {
		t.Helper()
		person.do("POST", path, nil).want(t, 202, path)
		waitForSpeech(t, path, func() bool {
			pending, done := service.QueueList()
			if len(pending) != 0 || len(done) == 0 {
				return false
			}
			if !done[0].OK {
				t.Fatalf("%s: %+v", path, done[0])
			}
			return true
		})
	}
	refused := func(person *client, path, retry string) {
		t.Helper()
		answer := person.do("POST", path, nil)
		if answer.status != 429 || answer.code() != "speech_rate_limited" || answer.header.Get("Retry-After") != retry {
			t.Errorf("%s: got %d %s, retry %q, want 429 speech_rate_limited, retry %s", path, answer.status, answer.code(), answer.header.Get("Retry-After"), retry)
		}
		if answer.body["error"] != "You have requested several transcripts or summaries. Wait a few minutes and try again." {
			t.Errorf("%s: missing retry advice: %v", path, answer.body["error"])
		}
	}
	for index, current := range readers {
		other := readers[1-index]
		// A request that queues nothing costs nothing: a summary of a
		// message without a transcript is refused, again and again
		for range 7 {
			if a := current.person.do("POST", current.message+"/summarize", nil); a.status != 409 || a.code() != "speech_no_transcript" {
				t.Fatalf("summary without a transcript: %d %s", a.status, a.raw)
			}
		}
		current.person.do("POST", other.message+"/transcribe", nil).want(t, 404, "hidden message")
		current.token.do("POST", other.recording+"/summarize", nil).want(t, 404, "hidden recording")
		request(current.person, current.recording+"/transcribe")
		request(current.token, current.recording+"/summarize")
		request(current.token, current.message+"/transcribe")
		request(current.person, current.message+"/summarize")
		request(current.person, current.recording+"/transcribe")
		for _, source := range []string{current.recording, current.message} {
			refused(current.token, source+"/transcribe", "300")
			refused(current.person, source+"/summarize", "300")
			current.person.do("GET", source, nil).want(t, 200, "reading still works")
		}
		current.token.do("POST", other.message+"/summarize", nil).want(t, 404, "hidden message after limit")
		current.person.do("POST", other.recording+"/transcribe", nil).want(t, 404, "hidden recording after limit")
	}
	var requests int
	if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM audit_log WHERE action IN ('speech.transcript_requested', 'speech.summary_requested')`).Scan(&requests); err != nil {
		t.Fatal(err)
	}
	if pending, done := service.QueueList(); requests != 10 || len(pending) != 0 || len(done) != 10 {
		t.Errorf("want ten requests and completed jobs, got %d audited, %d pending, %d done", requests, len(pending), len(done))
	}
	srv.clock.Add(5*time.Minute - time.Second)
	refused(readers[0].person, readers[0].message+"/transcribe", "1")
	srv.clock.Add(time.Second)
	request(readers[0].token, readers[0].message+"/transcribe")
}
