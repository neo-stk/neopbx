package console

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	stdmail "net/mail"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/go-jose/go-jose/v4"
	josejwt "github.com/go-jose/go-jose/v4/jwt"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/mail"
	"github.com/neodeskapp/neopbx/neopbx-server/console/mail/mailtest"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/meetings"
	"github.com/neodeskapp/neopbx/neopbx-server/meetings/fakesfu"
)

// meetingServer is a console whose meetings run against the fake SFU.
func meetingServer(t *testing.T, db *store.DB) (*server, *fakesfu.SFU) {
	t.Helper()
	return meetingServerIn(t, db, t.TempDir())
}

func meetingServerIn(t *testing.T, db *store.DB, dir string) (*server, *fakesfu.SFU) {
	t.Helper()
	f := fakesfu.New()
	t.Cleanup(f.Close)
	s := newServerWith(t, db, nil, func(o *Options) {
		svc, err := meetings.New(meetings.Options{DB: db, Secret: o.Secret,
			Settings: meetings.Settings{On: true, SFUURL: f.URL, Recording: true, RecordingsDir: dir}, Keys: meetings.Keys{Secret: fakesfu.Secret}})
		if err != nil {
			t.Fatal(err)
		}
		svc.SetSFU(&meetings.SFU{URL: f.URL, Key: fakesfu.Key, Secret: fakesfu.Secret})
		o.Meetings = svc
	})
	return s, f
}

func (c *client) withKey(key string) *client {
	cp := *c
	cp.headers = map[string]string{"X-Meeting-Key": key}
	return &cp
}

func TestMeetingsThroughTheAPIFromCreationToTheLobby(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, sfu := meetingServer(t, db)
		owner := s.setup()
		dept := s.department(owner, "Sales")
		s.addUser(owner, "anna", dept, "user")
		anna := s.login("anna", "anna-password", "192.0.2.20")
		created := anna.do("POST", "/api/meetings", map[string]any{"title": "Sales weekly", "lobby": true, "passcode": "482913"})
		if created.status != 201 {
			t.Fatalf("create: %d %s", created.status, created.raw)
		}
		m := created.data()
		link := m["link"].(string)
		if m["passcode"] != "482913" || !strings.HasSuffix(m["url"].(string), "/meet/"+link) {
			t.Fatalf("meeting %v", m)
		}
		// A guest sees what the page needs, never the passcode or the number.
		guest := s.client("198.51.100.7")
		info := guest.do("GET", "/api/meet/"+link, nil)
		if info.status != 200 || info.data()["needs_passcode"] != true || strings.Contains(string(info.raw), "482913") || strings.Contains(string(info.raw), m["number"].(string)) {
			t.Fatalf("public info: %d %s", info.status, info.raw)
		}
		if a := guest.do("POST", "/api/meet/"+link+"/join", map[string]any{"name": "Kai", "passcode": "000000"}); a.status != 403 || a.code() != "meeting_passcode_wrong" {
			t.Fatalf("wrong passcode: %d %s", a.status, a.raw)
		}
		j := guest.do("POST", "/api/meet/"+link+"/join", map[string]any{"name": "Kai", "passcode": "482913"})
		if j.status != 201 || j.data()["connection"] != nil {
			t.Fatalf("guest join: %d %s", j.status, j.raw)
		}
		key := j.data()["key"].(string)
		me := guest.withKey(key).do("GET", "/api/meet/"+link+"/me", nil)
		if me.status != 200 || me.data()["participant"].(map[string]any)["state"] != "waiting" || me.data()["meeting"].(map[string]any)["number"] != "" {
			t.Fatalf("me: %d %s", me.status, me.raw)
		}
		if a := guest.withKey(key).do("POST", "/api/meet/"+link+"/token", nil); a.status != 403 || a.code() != "meeting_not_admitted" {
			t.Fatalf("token while waiting: %d %s", a.status, a.raw)
		}
		// The organiser joins from the meeting page with the session and
		// admits the guest there.
		oj := anna.do("POST", "/api/meet/"+link+"/join", map[string]any{"name": "Anna"})
		conn := oj.data()["connection"].(map[string]any)
		if oj.status != 201 || oj.data()["participant"].(map[string]any)["role"] != "organiser" || !strings.HasSuffix(conn["url"].(string), "/sfu") {
			t.Fatalf("organiser join: %d %s", oj.status, oj.raw)
		}
		okey := oj.data()["key"].(string)
		list := anna.withKey(okey).do("GET", "/api/meet/"+link+"/participants", nil)
		var kaiID string
		for _, it := range list.items() {
			p := it.(map[string]any)
			if p["name"] == "Kai" {
				kaiID = p["id"].(string)
			}
		}
		if kaiID == "" {
			t.Fatalf("the organiser does not see the lobby: %s", list.raw)
		}
		if a := guest.withKey(key).do("POST", "/api/meet/"+link+"/participants/"+kaiID+"/actions", map[string]any{"action": "admit"}); a.status != 403 {
			t.Fatalf("a guest admitted someone: %d %s", a.status, a.raw)
		}
		if a := anna.withKey(okey).do("POST", "/api/meet/"+link+"/participants/"+kaiID+"/actions", map[string]any{"action": "admit"}); a.status != 200 {
			t.Fatalf("admit: %d %s", a.status, a.raw)
		}
		tok := guest.withKey(key).do("POST", "/api/meet/"+link+"/token", nil)
		if tok.status != 200 || tok.data()["token"] == "" {
			t.Fatalf("token after admission: %d %s", tok.status, tok.raw)
		}
		// Chat goes to the room.
		if a := guest.withKey(key).do("POST", "/api/meet/"+link+"/messages", map[string]any{"body": "Hello"}); a.status != 201 {
			t.Fatalf("chat: %d %s", a.status, a.raw)
		}
		if msgs := anna.withKey(okey).do("GET", "/api/meet/"+link+"/messages", nil); len(msgs.items()) != 1 {
			t.Fatalf("messages %s", msgs.raw)
		}
		if len(sfu.Calls("SendData")) == 0 {
			t.Error("nothing was sent into the room")
		}
		// The console shows the meeting live and lets the organiser end it.
		id := m["id"].(string)
		if a := anna.do("POST", "/api/meetings/"+id+"/actions", map[string]any{"action": "end"}); a.status != 200 {
			t.Fatalf("end: %d %s", a.status, a.raw)
		}
		if a := guest.withKey(key).do("GET", "/api/meet/"+link+"/me", nil); a.status != 401 || a.code() != "meeting_key_invalid" {
			t.Fatalf("an old key after the end: %d %s", a.status, a.raw)
		}
	})
}

func TestMeetingsOfOneDepartmentStayHiddenFromAnother(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, _ := meetingServer(t, db)
		owner := s.setup()
		sales, support := s.department(owner, "Sales"), s.department(owner, "Support")
		s.addUser(owner, "anna", sales, "user")
		s.addUser(owner, "otto", support, "manager")
		anna := s.login("anna", "anna-password", "192.0.2.21")
		otto := s.login("otto", "otto-password", "192.0.2.22")
		id := anna.do("POST", "/api/meetings", map[string]any{"title": "Private"}).data()["id"].(string)
		for _, path := range []string{"/api/meetings/" + id, "/api/meetings/" + id + "/participants", "/api/meetings/" + id + "/recordings"} {
			if a := otto.do("GET", path, nil); a.status != 404 {
				t.Errorf("%s for another department: %d %s", path, a.status, a.raw)
			}
		}
		if a := otto.do("PATCH", "/api/meetings/"+id, map[string]any{"title": "Mine now"}); a.status != 404 {
			t.Errorf("patch: %d %s", a.status, a.raw)
		}
		if a := otto.do("GET", "/api/meetings?scope=all", nil); a.data()["total"].(float64) != 0 {
			t.Errorf("list: %s", a.raw)
		}
		if a := otto.do("GET", "/api/meetings/settings", nil); a.status != 403 {
			t.Errorf("settings without server.config: %d", a.status)
		}
	})
}

func TestMeetingRecordingsFollowRecordingRights(t *testing.T) {
	for name, multi := range map[string]bool{"departments": false, "companies": true} {
		t.Run(name, func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) {
				dir := t.TempDir()
				srv, _ := meetingServerIn(t, db, dir)
				owner := srv.setup()
				owner.stepUp(ownerPassword)
				owner.do("POST", "/api/roles", map[string]any{
					"key": "reviewer", "name": "Reviewer", "base_role": "manager", "permissions": []string{"recording.view"},
				}).want(t, 201, "recording access only")
				departments := []string{defaultDepartment(t, owner), srv.department(owner, "Sales")}
				srv.addUser(owner, "anna", departments[0], "group_admin")
				srv.addUser(owner, "otto", departments[1], "manager")
				srv.addUser(owner, "mia", departments[0], "reviewer")
				srv.addUser(owner, "uma", departments[1], "reviewer")
				if multi {
					if err := db.SetConfig(t.Context(), access.MultiCompanyKey, "1"); err != nil {
						t.Fatal(err)
					}
				}
				organisers := []*client{srv.login("anna", "anna-password", "192.0.2.21"), srv.login("otto", "otto-password", "192.0.2.22")}
				readers := []*client{srv.login("mia", "mia-password", "192.0.2.23"), srv.login("uma", "uma-password", "192.0.2.24")}
				for index, organiser := range organisers {
					meeting := organiser.do("POST", "/api/meetings", map[string]any{"title": "Review"}).want(t, 201, "create").data()["id"].(string)
					file := "meeting-" + meeting + ".mp4"
					if err := os.WriteFile(filepath.Join(dir, file), []byte(file), 0600); err != nil {
						t.Fatal(err)
					}
					id, err := db.Insert(t.Context(), `INSERT INTO meeting_recordings (meeting_id, department_id, session, state, file, started_at)
						VALUES (?, ?, 1, 'done', ?, ?)`, meeting, departments[index], file, store.TimeValue(time.Now()))
					if err != nil {
						t.Fatal(err)
					}
					page := "/api/meetings/" + meeting
					list := page + "/recordings"
					recording := "/api/meetings/recordings/" + strconvID(id)
					check := func(label string, person *client, allowed bool) {
						t.Helper()
						rows := person.do("GET", list, nil)
						data := person.do("GET", recording+"/file", nil)
						if !allowed {
							if rows.status != 404 || rows.code() != "meeting_not_found" || data.status != 404 || data.code() != "meeting_recording_not_found" {
								t.Errorf("%s: expected both hidden, list %d %s, file %d %s", label, rows.status, rows.code(), data.status, data.code())
							}
							return
						}
						if rows.status != 200 || rows.data()["total"] != float64(1) || len(rows.items()) != 1 || rows.items()[0].(map[string]any)["id"] != strconvID(id) || data.status != 200 || string(data.raw) != file {
							t.Errorf("%s: want recording %d, list %d %s, file %d %s", label, id, rows.status, rows.raw, data.status, data.raw)
						}
					}
					reader := readers[index]
					reader.do("GET", page, nil).want(t, 404, "recording access does not include meeting details")
					check("recording access", reader, true)
					check("other department", readers[1-index], false)
					check("organiser", organiser, true)
					check("other organiser", organisers[1-index], false)
					reader.headers["Range"] = "bytes=1-"
					reader.do("GET", recording+"/file", nil).want(t, 206, "a range of the file")
					delete(reader.headers, "Range")
					downloads := 0
					for _, e := range owner.do("GET", "/api/audit-log?action=meeting.recording_downloaded", nil).want(t, 200, "audit").items() {
						if e := e.(map[string]any); e["target_id"] == meeting && e["department_id"] == departments[index] {
							downloads++
						}
					}
					if downloads != 2 {
						t.Errorf("%d entries of the downloads by two people, want 2", downloads)
					}
					reader.do("DELETE", recording, nil).want(t, 403, "view without delete")
					token := func(body map[string]any) *client {
						caller := srv.client("192.0.2.25")
						caller.bearer = organiser.do("POST", "/api/tokens", body).want(t, 201, "token").data()["token"].(string)
						return caller
					}
					scoped := token(map[string]any{"name": "meetings", "permissions": []string{"meeting.view"}})
					scoped.do("GET", page, nil).want(t, 200, "meeting details")
					check("meeting access only", scoped, false)
					if index == 1 {
						view := token(map[string]any{"name": "playback", "permissions": []string{"recording.view"}})
						check("recording token", view, true)
						view.do("DELETE", recording, nil).want(t, 403, "organiser token without delete")
					}
					full := token(map[string]any{"name": "full", "full": true})
					check("full token", full, true)
					full.do("DELETE", recording, nil).want(t, 200, "organiser deletes recording")
				}
			})
		})
	}
}

// Who runs a meeting reads why it is not recorded any more, its guests do not,
// and Admin home has a row with the reason (#2962).
func TestWhoRunsAMeetingAndAdminHomeReadWhyItsRecordingFailed(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, _ := meetingServer(t, db)
		owner := s.setup()
		s.addUser(owner, "anna", s.department(owner, "Sales"), "user")
		anna := s.login("anna", "anna-password", "192.0.2.20")
		m := anna.do("POST", "/api/meetings", map[string]any{"title": "Stand-up"}).want(t, 201, "meeting").data()
		page := "/api/meet/" + m["link"].(string)
		organiser := anna.withKey(anna.do("POST", page+"/join", map[string]any{"name": "Anna"}).want(t, 201, "Anna").data()["key"].(string))
		kai := s.client("198.51.100.7")
		guest := kai.withKey(kai.do("POST", page+"/join", map[string]any{"name": "Kai"}).want(t, 201, "Kai").data()["key"].(string))
		reads := func(who string, c *client, want string) {
			t.Helper()
			st := c.do("GET", page+"/me", nil).want(t, 200, who).data()["meeting"].(map[string]any)
			if st["recording"] != false || st["recording_problem"] != want {
				t.Errorf("%s reads %v, want the problem %q", who, st, want)
			}
		}
		reads("the organiser before", organiser, "")
		now := store.TimeValue(time.Now()) // the clock of the meetings
		if _, err := db.Exec(t.Context(), `INSERT INTO meeting_recordings (meeting_id, department_id, session, state, file, error, started_at, ended_at)
			SELECT id, department_id, session, 'failed', 'meeting.mp4', 'not_writable', ?, ? FROM meetings WHERE link = ?`, now, now, m["link"]); err != nil {
			t.Fatal(err)
		}
		reads("the organiser", organiser, "not_writable")
		reads("a guest", guest, "")
		for _, it := range owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data()["attention"].([]any) {
			if it := it.(map[string]any); it["kind"] == "meeting_recordings_failed" {
				if it["count"] != float64(1) || it["details"].(map[string]any)["reason"] != "not_writable" {
					t.Errorf("Admin home has %v", it)
				}
				return
			}
		}
		t.Error("Admin home has no row")
	})
}

func TestTheSFUsEventsMustBeSignedAndKickRemovedParticipants(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		var svc *meetings.Service
		f := fakesfu.New()
		t.Cleanup(f.Close)
		s := newServerWith(t, db, nil, func(o *Options) {
			svc, _ = meetings.New(meetings.Options{DB: db, Secret: o.Secret, Settings: meetings.Settings{On: true, SFUURL: f.URL}, Keys: meetings.Keys{Secret: fakesfu.Secret}})
			svc.SetSFU(&meetings.SFU{URL: f.URL, Key: fakesfu.Key, Secret: fakesfu.Secret})
			o.Meetings = svc
		})
		sfu := f
		owner := s.setup()
		dept := s.department(owner, "Sales")
		s.addUser(owner, "anna", dept, "user")
		anna := s.login("anna", "anna-password", "192.0.2.23")
		m := anna.do("POST", "/api/meetings", map[string]any{"title": "Stand-up"}).data()
		j := s.client("198.51.100.8").do("POST", "/api/meet/"+m["link"].(string)+"/join", map[string]any{"name": "Kai"})
		conn := j.data()["connection"].(map[string]any)
		room, identity := conn["room"].(string), conn["identity"].(string)
		body, _ := json.Marshal(map[string]any{"event": "participant_joined", "room": map[string]any{"name": room},
			"participant": map[string]any{"identity": identity}})
		events := httptest.NewServer(svc.EventsHandler())
		t.Cleanup(events.Close)
		post := func(auth string) int {
			req, _ := http.NewRequest("POST", events.URL+"/sfu-events", strings.NewReader(string(body)))
			req.Header.Set("Authorization", auth)
			req.Header.Set("Content-Type", "application/webhook+json")
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			return res.StatusCode
		}
		if code := post("nonsense"); code != 401 {
			t.Fatalf("unsigned event: %d", code)
		}
		// The organiser removes Kai while the webhook is on its way; when it
		// arrives the SFU is told to drop him.
		pid := j.data()["participant"].(map[string]any)["id"].(string)
		if a := anna.do("POST", "/api/meetings/"+m["id"].(string)+"/participants/"+pid+"/actions", map[string]any{"action": "remove"}); a.status != 200 {
			t.Fatalf("remove: %d %s", a.status, a.raw)
		}
		before := len(sfu.Calls("RemoveParticipant"))
		sfu.Join(room, fakesfu.Participant{Identity: identity})
		sum := sha256.Sum256(body)
		signer, _ := jose.NewSigner(jose.SigningKey{Algorithm: jose.HS256, Key: []byte(fakesfu.Secret)}, nil)
		tok, _ := josejwt.Signed(signer).Claims(map[string]any{"iss": fakesfu.Key, "sha256": base64.StdEncoding.EncodeToString(sum[:]),
			"exp": time.Now().Add(time.Minute).Unix()}).Serialize()
		// LiveKit sends the token without a scheme
		if code := post(tok); code != 204 {
			t.Fatalf("signed event: %d", code)
		}
		if len(sfu.Calls("RemoveParticipant")) != before+1 {
			t.Fatal("the removed participant was not dropped again")
		}
	})
}

func TestTheSFUSocketPassesSignallingToLiveKit(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		// A stand-in for LiveKit's signalling: it echoes and names the token
		// it got.
		up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer c.CloseNow()
			ctx := r.Context()
			_ = c.Write(ctx, websocket.MessageText, []byte("token="+r.URL.Query().Get("access_token")+" path="+r.URL.Path))
			for {
				typ, data, err := c.Read(ctx)
				if err != nil {
					return
				}
				_ = c.Write(ctx, typ, data)
			}
		}))
		t.Cleanup(up.Close)
		s := newServerWith(t, db, nil, func(o *Options) {
			svc, _ := meetings.New(meetings.Options{DB: db, Secret: o.Secret, Settings: meetings.Settings{On: true, SFUURL: up.URL}, Keys: meetings.Keys{Secret: fakesfu.Secret}})
			svc.SetSFU(&meetings.SFU{URL: up.URL, Key: fakesfu.Key, Secret: fakesfu.Secret})
			o.Meetings = svc
		})
		front := httptest.NewServer(s.srv)
		t.Cleanup(front.Close)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		wsURL := "ws" + strings.TrimPrefix(front.URL, "http") + "/sfu/rtc/v1?access_token=abc&sdk=js"
		if _, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(front.URL, "http")+"/sfu/rtc", nil); err == nil {
			t.Fatal("a socket without a token was taken")
		}
		c, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {front.URL}}})
		if err != nil {
			t.Fatal(err)
		}
		defer c.CloseNow()
		_, first, err := c.Read(ctx)
		if err != nil || string(first) != "token=abc path=/rtc/v1" {
			t.Fatalf("first message %q %v", first, err)
		}
		if err := c.Write(ctx, websocket.MessageBinary, []byte{1, 2, 3}); err != nil {
			t.Fatal(err)
		}
		typ, echo, err := c.Read(ctx)
		if err != nil || typ != websocket.MessageBinary || string(echo) != string([]byte{1, 2, 3}) {
			t.Fatalf("echo %v %v %v", typ, echo, err)
		}
	})
}

func TestAnInvitationMailCarriesTheCalendarFile(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		fake := mailtest.Start(t, mailtest.Options{User: "pbx", Password: "relay password"})
		s := newServerWith(t, db, nil, func(o *Options) {
			o.MailTransport = &mail.SMTP{RootCAs: fake.Roots, HelloName: "pbx.test"}
			svc, err := meetings.New(meetings.Options{DB: db, Secret: o.Secret, Settings: meetings.Settings{On: true}})
			if err != nil {
				t.Fatal(err)
			}
			o.Meetings = svc
		})
		owner := s.setup()
		configureMail(t, owner, fake)
		start := time.Now().Add(48 * time.Hour).UTC().Truncate(time.Hour)
		created := owner.do("POST", "/api/meetings", map[string]any{"kind": "scheduled", "title": "Supplier review", "passcode": "551204",
			"starts_at": start.Format(time.RFC3339), "ends_at": start.Add(time.Hour).Format(time.RFC3339),
			"invitees": []map[string]any{{"email": "lena.vogt@vogt.example", "name": "Lena Vogt"}}})
		if created.status != 201 {
			t.Fatalf("create: %d %s", created.status, created.raw)
		}
		m := created.data()
		// Links in mails need the console address, never the request's Host
		if a := owner.do("POST", "/api/meetings/"+m["id"].(string)+"/invitations", nil); a.status != 409 || a.code() != "meeting_invitations_need_address" {
			t.Fatalf("invitations without a console address: %d %s", a.status, a.raw)
		}
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"public_url": "https://pbx.fernhill-it.example"}).want(t, 200, "public url")
		owner.do("POST", "/api/meetings/"+m["id"].(string)+"/invitations", nil).want(t, 200, "send invitations")
		s.deliver()
		got := fake.Wait(t, 1, 5*time.Second)
		msg, err := stdmail.ReadMessage(strings.NewReader(got[0].Data))
		if err != nil {
			t.Fatal(err)
		}
		_, params, _ := mime.ParseMediaType(msg.Header.Get("Content-Type"))
		r := multipart.NewReader(msg.Body, params["boundary"])
		var ics string
		for {
			p, err := r.NextPart()
			if err != nil {
				break
			}
			if ct, _, _ := mime.ParseMediaType(p.Header.Get("Content-Type")); ct == "text/calendar" && p.FileName() == "meeting.ics" {
				raw, _ := io.ReadAll(p)
				data, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(string(raw), "\r\n", ""))
				if err != nil {
					t.Fatal(err)
				}
				ics = string(data)
			}
		}
		unfolded := strings.ReplaceAll(ics, "\r\n ", "")
		for _, want := range []string{"BEGIN:VCALENDAR", "METHOD:REQUEST", "SUMMARY:Supplier review", "DTSTART:" + start.Format("20060102T150405Z"), "URL:https://pbx.fernhill-it.example/meet/" + m["link"].(string), "551204"} {
			if !strings.Contains(unfolded, want) {
				t.Errorf("the attached calendar file lacks %q:\n%s", want, ics)
			}
		}
	})
}
