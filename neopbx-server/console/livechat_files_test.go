package console

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/livechat"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/widget"
)

// A visitor's files in the live chat (#616): the public upload route, the
// files of a message, and what the agents open of them.

// formPart is one part of a visitor's upload form: a field, or a file
// when name is set.
type formPart struct {
	field, name string
	data        []byte
}

// form posts a multipart form as the widget's FormData does: no custom
// header, the page's Origin, no cookie.
func (c *client) form(path string, parts ...formPart) answer {
	c.t.Helper()
	return c.formSized(path, true, parts...)
}

// formSized is form; unsized sends it without its length, as a chunked
// body would come.
func (c *client) formSized(path string, sized bool, parts ...formPart) answer {
	c.t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for _, p := range parts {
		if p.name == "" {
			_ = mw.WriteField(p.field, string(p.data))
			continue
		}
		fw, err := mw.CreateFormFile(p.field, p.name)
		if err != nil {
			c.t.Fatal(err)
		}
		_, _ = fw.Write(p.data)
	}
	_ = mw.Close()
	r := httptest.NewRequest("POST", path, &body)
	r.RemoteAddr = net.JoinHostPort(c.ip, "40000")
	r.Header.Set("Content-Type", mw.FormDataContentType())
	if !sized {
		r.ContentLength = -1
	}
	for k, v := range c.headers {
		r.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	c.s.srv.ServeHTTP(rec, r)
	res := rec.Result()
	out := answer{status: res.StatusCode, header: res.Header, raw: rec.Body.Bytes()}
	_ = json.Unmarshal(out.raw, &out.body)
	return out
}

func tokenPart(token string) formPart { return formPart{field: "token", data: []byte(token)} }

func filePart(name string, data []byte) formPart {
	return formPart{field: "file", name: name, data: data}
}

func smallPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 3, 2))
	img.Set(1, 1, color.RGBA{G: 180, A: 255})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// liveChatFiles is a server whose widget reaches Ben's extension, with
// Ulf of another department who reads none of its chats.
type liveChatFiles struct {
	*liveChat
	ben, ulf *client
	key      string
}

func newLiveChatFiles(t *testing.T, db *store.DB) *liveChatFiles {
	t.Helper()
	lc := newLiveChatWithChat(t, db)
	head := defaultDepartment(t, lc.owner)
	sales := lc.department(lc.owner, "Sales")
	benID := lc.addUser(lc.owner, "ben", head, "user")
	lc.addUser(lc.owner, "ulf", sales, "user")
	ext := lc.owner.do("POST", "/api/extensions", map[string]any{"number": "205", "name": "Ben", "department_id": head, "account_id": benID}).
		want(t, 201, "ben's extension").data()["id"].(string)
	_, key := lc.widget(t, map[string]any{"destination": map[string]any{"kind": "extension", "id": ext}})
	// A disk with room, whatever the machine's.
	lc.srv.Chat().SetDiskSpace(func(string) (int64, int64, error) { return 100 << 30, 50 << 30, nil })
	return &liveChatFiles{liveChat: lc, key: key, ben: lc.login("ben", "ben-password", "192.0.2.181"), ulf: lc.login("ulf", "ulf-password", "192.0.2.182")}
}

func (lf *liveChatFiles) upload(v *client, token, name string, data []byte) answer {
	return v.form("/widget/v1/w/"+lf.key+"/files", tokenPart(token), filePart(name, data))
}

// A visitor uploads a picture and a text file and sends them; the agent of
// the conversation opens them like team chat files, nobody else does, and
// nobody opens them before the message took them.
func TestLiveChatVisitorFilesReachTheAgentsOfTheConversation(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		lf := newLiveChatFiles(t, db)
		v := lf.visitor("198.51.100.61")
		token := lf.session(t, v, lf.key, map[string]any{"name": "Pia"})
		up := lf.upload(v, token, "screenshot.png", smallPNG(t))
		pic := up.want(t, 201, "the picture").data()
		if pic["name"] != "screenshot.png" || pic["media_type"] != "image/png" || pic["size_bytes"] == float64(0) || len(pic) != 4 {
			t.Errorf("the upload's answer %v", pic)
		}
		if got := up.header.Get("Access-Control-Allow-Origin"); got != sitePage {
			t.Errorf("the page cannot read the answer: %q", got)
		}
		notes := lf.upload(v, token, "notes.txt", []byte("The router in room 4 blinks red.")).want(t, 201, "the text file").data()
		for _, id := range []string{pic["id"].(string), notes["id"].(string)} {
			for name, who := range map[string]*client{"ben": lf.ben, "ulf": lf.ulf, "olivia": lf.owner} {
				if a := who.do("GET", "/api/chat/files/"+id, nil); a.status != 404 {
					t.Errorf("%s opens an unsent visitor file: %d", name, a.status)
				}
			}
		}
		// A message of files alone.
		m := v.plain("POST", "/widget/v1/w/"+lf.key+"/messages", map[string]any{"token": token, "files": []string{pic["id"].(string), notes["id"].(string)}}).
			want(t, 201, "the message of files").data()
		// The visitor's copy names the files with their sizes, nothing
		// that opens them, here and in the poll.
		wantFiles := fmt.Sprintf(`[{"name":"screenshot.png","size_bytes":%d},{"name":"notes.txt","size_bytes":32}]`, len(smallPNG(t)))
		if got, _ := json.Marshal(m["files"]); m["text"] != "" || m["direction"] != "in" || string(got) != wantFiles {
			t.Errorf("the visitor's copy of the message %v", m)
		}
		poll := v.plain("POST", "/widget/v1/w/"+lf.key+"/poll", map[string]any{"token": token, "after_id": ""}).want(t, 200, "the poll").data()
		msgs, _ := poll["messages"].([]any)
		if len(msgs) == 0 {
			t.Fatalf("the poll %v", poll)
		}
		if got, _ := json.Marshal(msgs[len(msgs)-1].(map[string]any)["files"]); string(got) != wantFiles {
			t.Errorf("the poll's copy of the message: %s", got)
		}
		convs := lf.ben.do("GET", "/api/chat/conversations?show=mine", nil).want(t, 200, "ben's chats").items()
		if len(convs) != 1 {
			t.Fatalf("ben's conversations %v", convs)
		}
		conv := convs[0].(map[string]any)["id"].(string)
		page := lf.ben.do("GET", "/api/chat/conversations/"+conv+"/messages", nil).want(t, 200, "messages").items()
		last := page[len(page)-1].(map[string]any)
		if files, _ := last["attachments"].([]any); len(files) != 2 || last["direction"] != "in" {
			t.Errorf("the visitor's message for ben %v", last)
		}
		a := lf.ben.do("GET", "/api/chat/files/"+pic["id"].(string), nil).want(t, 200, "ben opens the picture")
		if !strings.HasPrefix(a.header.Get("Content-Disposition"), "inline") || a.header.Get("Content-Type") != "image/png" {
			t.Errorf("the picture's headers %v", a.header)
		}
		a = lf.ben.do("GET", "/api/chat/files/"+notes["id"].(string), nil).want(t, 200, "ben opens the text file")
		if !strings.HasPrefix(a.header.Get("Content-Disposition"), "attachment") || string(a.raw) != "The router in room 4 blinks red." {
			t.Errorf("the text file %v %q", a.header, a.raw)
		}
		if a.header.Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(a.header.Get("Content-Security-Policy"), "sandbox") {
			t.Errorf("a visitor's file is served without nosniff and the sandbox: %v", a.header)
		}
		if a := lf.ulf.do("GET", "/api/chat/files/"+pic["id"].(string), nil); a.status != 404 {
			t.Errorf("ulf, who does not read the conversation, opens the picture: %d", a.status)
		}
		// A file goes into one message, of its own session only.
		if a := v.plain("POST", "/widget/v1/w/"+lf.key+"/messages", map[string]any{"token": token, "text": "Again", "files": []string{pic["id"].(string)}}); a.status != 404 ||
			a.code() != "chat_file_not_found" {
			t.Errorf("the same file twice: %d %s", a.status, a.raw)
		}
		other := lf.visitor("198.51.100.62")
		otherToken := lf.session(t, other, lf.key, map[string]any{"name": "Ola"})
		mine := lf.upload(v, token, "second.txt", []byte("Second file")).want(t, 201, "pia's next file").data()["id"].(string)
		if a := other.plain("POST", "/widget/v1/w/"+lf.key+"/messages", map[string]any{"token": otherToken, "text": "Mine now", "files": []string{mine}}); a.status != 404 ||
			a.code() != "chat_file_not_found" {
			t.Errorf("another session sends pia's file: %d %s", a.status, a.raw)
		}
		if a := lf.ben.do("GET", "/api/chat/files/"+mine, nil); a.status != 404 {
			t.Errorf("ben opens the file another session tried to send: %d", a.status)
		}
		var uploaded int
		if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM audit_log WHERE action = 'chat.file_uploaded' AND via = 'system' AND actor_name LIKE 'session-%'`).
			Scan(&uploaded); err != nil || uploaded != 3 {
			t.Errorf("audit entries of the visitor's uploads: %d %v", uploaded, err)
		}
	})
}

// What the upload route refuses: no session, other sites, blocked
// addresses, other bodies, more than one file, files the chat does not
// take, files over the chat's size, ended chats, and messages with too
// many files.
func TestLiveChatVisitorUploadsAreRefused(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		lf := newLiveChatFiles(t, db)
		path := "/widget/v1/w/" + lf.key + "/files"
		v := lf.visitor("198.51.100.63")
		token := lf.session(t, v, lf.key, map[string]any{"name": "Pia"})
		pic := smallPNG(t)
		cases := []struct {
			what   string
			a      answer
			status int
			code   string
		}{
			{"a guessed token", lf.upload(v, strings.Repeat("A", len(token)), "a.png", pic), 404, "widget_session_not_found"},
			{"no token", v.form(path, filePart("a.png", pic)), 400, "widget_body_invalid"},
			// A browser's form says its length; one without it gets no upload slot
			{"no length", v.formSized(path, false, tokenPart(token), filePart("a.png", pic)), 400, "widget_body_invalid"},
			{"the file before the token", v.form(path, filePart("a.png", pic), tokenPart(token)), 400, "widget_body_invalid"},
			{"two files", v.form(path, tokenPart(token), filePart("a.png", pic), filePart("b.png", pic)), 400, "widget_body_invalid"},
			{"a field for the file", v.form(path, tokenPart(token), formPart{field: "file", data: pic}), 400, "widget_body_invalid"},
			{"JSON", v.plain("POST", path, map[string]any{"token": token}), 415, "widget_body_invalid"},
			{"an SVG", lf.upload(v, token, "logo.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)), 415, "chat_file_type_refused"},
			{"HTML", lf.upload(v, token, "page.html", []byte("<html><script>alert(1)</script></html>")), 415, "chat_file_type_refused"},
			{"HTML named as a picture", lf.upload(v, token, "fake.png", []byte("<html><script>alert(1)</script></html>")), 415, "chat_file_type_refused"},
			{"an unknown widget", v.form("/widget/v1/w/"+strings.Repeat("x", 24)+"/files", tokenPart(token), filePart("a.png", pic)), 404, "widget_not_found"},
		}
		for _, c := range cases {
			if c.a.status != c.status || c.a.code() != c.code {
				t.Errorf("%s: %d %s, want %d %s", c.what, c.a.status, c.a.raw, c.status, c.code)
			}
		}
		stranger := lf.client("198.51.100.64")
		stranger.headers["Origin"] = "https://evil.example"
		if a := lf.upload(stranger, token, "a.png", pic); a.status != 403 || a.code() != "widget_origin_refused" {
			t.Errorf("another site: %d %s", a.status, a.raw)
		}
		// Refused files count towards the minute's files too.
		lf.clock.Add(time.Minute)
		// The chat's file size counts, before the body is read.
		if _, err := db.Exec(t.Context(), `INSERT INTO server_config (key, value, updated_at) VALUES ('chat.max_file_bytes', '4096', ?)`,
			store.TimeValue(time.Now())); err != nil {
			t.Fatal(err)
		}
		if a := lf.upload(v, token, "big.txt", bytes.Repeat([]byte("Order 4711 is packed.\n"), 2000)); a.status != 413 || a.code() != "widget_body_too_large" {
			t.Errorf("a file over the chat's size: %d %s", a.status, a.raw)
		}
		if a := lf.upload(v, token, "over.txt", bytes.Repeat([]byte("a"), 4097)); a.status != 413 || a.code() != "widget_body_too_large" {
			t.Errorf("a file one byte over the chat's size: %d %s", a.status, a.raw)
		}
		if a := lf.upload(v, token, "fits.txt", bytes.Repeat([]byte("a"), 4096)); a.status != 201 {
			t.Errorf("a file of the chat's size: %d %s", a.status, a.raw)
		}
		// A message takes at most five files, each a file id.
		if a := v.plain("POST", "/widget/v1/w/"+lf.key+"/messages", map[string]any{"token": token, "text": "Six", "files": []string{"1", "2", "3", "4", "5", "6"}}); a.status != 400 ||
			a.code() != "widget_files_invalid" {
			t.Errorf("six files: %d %s", a.status, a.raw)
		}
		if a := v.plain("POST", "/widget/v1/w/"+lf.key+"/messages", map[string]any{"token": token, "files": []string{"../1"}}); a.status != 400 ||
			a.code() != "widget_files_invalid" {
			t.Errorf("a file id that is none: %d %s", a.status, a.raw)
		}
		// A blocked address is refused before anything else.
		head := defaultDepartment(t, lf.owner)
		if _, err := db.Exec(t.Context(), `INSERT INTO chat_widget_blocks (department_id, address, created_at) VALUES (?, '198.51.100.63', ?)`,
			head, store.TimeValue(lf.clock.Now())); err != nil {
			t.Fatal(err)
		}
		if a := lf.upload(v, token, "a.png", pic); a.status != 403 || a.code() != "address_blocked" {
			t.Errorf("a blocked address: %d %s", a.status, a.raw)
		}
		if _, err := db.Exec(t.Context(), `DELETE FROM chat_widget_blocks`); err != nil {
			t.Fatal(err)
		}
		// An ended chat takes no files.
		v.plain("POST", "/widget/v1/w/"+lf.key+"/end", map[string]any{"token": token}).want(t, 200, "end")
		if a := lf.upload(v, token, "a.png", pic); a.status != 409 || a.code() != "widget_session_ended" {
			t.Errorf("an ended chat: %d %s", a.status, a.raw)
		}
	})
}

// A session uploads at most FilesPerMinute files a minute and
// MaxFilesPerSession in all; an address at most FilesPerHourPerAddress an
// hour across its sessions.
func TestLiveChatVisitorFilesKeepTheirLimits(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		lf := newLiveChatFiles(t, db)
		v := lf.visitor("198.51.100.65")
		text := []byte("Serial number 4711")
		fill := func(token string, n int, what string) {
			t.Helper()
			for i := 0; i < n; i++ {
				lf.upload(v, token, "notes.txt", text).want(t, 201, what)
			}
		}
		first := lf.session(t, v, lf.key, map[string]any{"name": "Pia"})
		fill(first, widget.FilesPerMinute, "the first minute")
		if a := lf.upload(v, first, "notes.txt", text); a.status != 429 || a.code() != "widget_files_rate_limited" {
			t.Errorf("a file over the minute's: %d %s", a.status, a.raw)
		}
		lf.clock.Add(time.Minute)
		fill(first, widget.MaxFilesPerSession-widget.FilesPerMinute, "the second minute")
		lf.clock.Add(time.Minute)
		if a := lf.upload(v, first, "notes.txt", text); a.status != 429 || a.code() != "widget_files_too_many" {
			t.Errorf("a file over the session's: %d %s", a.status, a.raw)
		}
		// Two more sessions of the address fill its hour.
		for i := 0; i < widget.FilesPerHourPerAddress/widget.MaxFilesPerSession-1; i++ {
			token := lf.session(t, v, lf.key, map[string]any{"name": "Pia"})
			fill(token, widget.FilesPerMinute, "another session")
			lf.clock.Add(time.Minute)
			fill(token, widget.MaxFilesPerSession-widget.FilesPerMinute, "another session's second minute")
		}
		last := lf.session(t, v, lf.key, map[string]any{"name": "Pia"})
		if a := lf.upload(v, last, "notes.txt", text); a.status != 429 || a.code() != "widget_files_rate_limited" {
			t.Errorf("a file over the address's hour: %d %s", a.status, a.raw)
		}
		// Another address is not held up.
		w := lf.visitor("198.51.100.66")
		lf.upload(w, lf.session(t, w, lf.key, map[string]any{"name": "Ola"}), "notes.txt", text).want(t, 201, "another address")
		var n int
		if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM chat_files WHERE widget_session_id IS NOT NULL`).Scan(&n); err != nil || n != widget.FilesPerHourPerAddress+1 {
			t.Errorf("%d visitor files kept, %v", n, err)
		}
	})
}

// countedBody counts what the server reads of a body.
type countedBody struct {
	r io.Reader
	n int64
}

func (c *countedBody) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

// tokenWithHeaders is an upload whose token part carries pad bytes of
// header lines before the token.
func tokenWithHeaders(token string, pad int) (string, []byte) {
	const boundary = "fernhillboundary"
	var b bytes.Buffer
	b.WriteString("--" + boundary + "\r\nContent-Disposition: form-data; name=\"token\"\r\n")
	line := "X-Pad: " + strings.Repeat("a", 990) + "\r\n"
	for b.Len() < pad {
		b.WriteString(line)
	}
	b.WriteString("\r\n" + token + "\r\n--" + boundary + "\r\nContent-Disposition: form-data; name=\"file\"; filename=\"notes.txt\"\r\n\r\n")
	b.WriteString("Serial number 4711\r\n--" + boundary + "--\r\n")
	return "multipart/form-data; boundary=" + boundary, b.Bytes()
}

// Until the token's session is accepted an upload may send only a few KB
// in a few seconds: a token part with long headers is refused unread, and
// a sender that stalls before the token is cut off.
func TestLiveChatVisitorUploadsSendTheirTokenFirstAndFast(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		lf := newLiveChatFiles(t, db)
		path := "/widget/v1/w/" + lf.key + "/files"
		v := lf.visitor("198.51.100.67")
		token := lf.session(t, v, lf.key, map[string]any{"name": "Pia"})
		seen := func() string {
			var at string
			if err := db.QueryRow(t.Context(), `SELECT last_seen_at FROM chat_widget_sessions`).Scan(&at); err != nil {
				t.Fatal(err)
			}
			return at
		}
		before := seen()
		lf.clock.Add(time.Minute)
		ctype, raw := tokenWithHeaders(token, 600<<10)
		body := &countedBody{r: bytes.NewReader(raw)}
		r := httptest.NewRequest("POST", path, body)
		r.ContentLength = int64(len(raw))
		r.RemoteAddr = net.JoinHostPort(v.ip, "40000")
		r.Header.Set("Content-Type", ctype)
		r.Header.Set("Origin", sitePage)
		rec := httptest.NewRecorder()
		lf.srv.ServeHTTP(rec, r)
		if rec.Code != 413 || !strings.Contains(rec.Body.String(), "widget_body_too_large") {
			t.Errorf("a token part with 600 KB of headers: %d %s", rec.Code, rec.Body.String())
		}
		if body.n > 16<<10 {
			t.Errorf("the server read %d bytes before the token", body.n)
		}
		if after := seen(); after != before {
			t.Errorf("the refused upload touched the session: %s, then %s", before, after)
		}
		// Short headers pass, and no slot was kept.
		ctype, raw = tokenWithHeaders(token, 0)
		r = httptest.NewRequest("POST", path, bytes.NewReader(raw))
		r.RemoteAddr = net.JoinHostPort(v.ip, "40000")
		r.Header.Set("Content-Type", ctype)
		r.Header.Set("Origin", sitePage)
		rec = httptest.NewRecorder()
		lf.srv.ServeHTTP(rec, r)
		if rec.Code != 201 {
			t.Errorf("the upload after it: %d %s", rec.Code, rec.Body.String())
		}

		// A sender that stalls before its token, on a real connection.
		old := livechat.TokenWait
		livechat.TokenWait = 300 * time.Millisecond
		t.Cleanup(func() { livechat.TokenWait = old })
		ts := httptest.NewServer(lf.srv)
		t.Cleanup(ts.Close)
		conn, err := net.Dial("tcp", ts.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		start := time.Now()
		_, _ = fmt.Fprintf(conn, "POST %s HTTP/1.1\r\nHost: pbx.fernhill.example\r\nOrigin: %s\r\nContent-Type: multipart/form-data; boundary=b\r\nContent-Length: 1000000\r\n\r\n--b\r\nContent-Disposition: form-data; name=\"token\"\r\n",
			path, sitePage)
		_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
		status, err := bufio.NewReader(conn).ReadString('\n')
		if took := time.Since(start); err != nil || !strings.Contains(status, "408") || took > 5*time.Second {
			t.Errorf("a sender that stalls before its token: %q %v after %v", status, err, took)
		}
	})
}

// The widget's "Files from visitors per day": 200 MB for a new widget,
// 0 to 10000, 0 takes no files, and the widget's visitors upload no more
// than it in 24 hours together.
func TestLiveChatWidgetsLimitTheFilesOfTheirVisitorsADay(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		lf := newLiveChatFiles(t, db)
		list := lf.owner.do("GET", "/api/live-chat/widgets", nil).want(t, 200, "widgets").items()
		id := list[0].(map[string]any)["id"].(string)
		if got := list[0].(map[string]any)["visitor_files_mb_per_day"]; got != float64(200) {
			t.Errorf("a new widget takes %v MB a day", got)
		}
		for _, bad := range []any{-1, 10001} {
			if a := lf.owner.do("PATCH", "/api/live-chat/widgets/"+id, map[string]any{"visitor_files_mb_per_day": bad}); a.code() != "widget_limits_invalid" {
				t.Errorf("%v MB a day: %d %s", bad, a.status, a.raw)
			}
		}
		v := lf.visitor("198.51.100.68")
		// The widget's script learns which files it may offer.
		files, _ := json.Marshal(v.do("GET", "/widget/v1/w/"+lf.key+"/config", nil).want(t, 200, "config").data()["files"])
		if want := `{"enabled":true,"max_bytes":26214400,"max_per_message":5,"types":[".pdf",".png",".jpg",".jpeg",".gif",".webp",".txt",".csv",".docx",".xlsx",".pptx",".odt",".ods",".odp"]}`; string(files) != want {
			t.Errorf("the files of the config: %s", files)
		}
		lf.owner.do("PATCH", "/api/live-chat/widgets/"+id, map[string]any{"visitor_files_mb_per_day": 0}).want(t, 200, "no files")
		files, _ = json.Marshal(v.do("GET", "/widget/v1/w/"+lf.key+"/config", nil).want(t, 200, "config").data()["files"])
		if string(files) != `{"enabled":false,"max_bytes":0,"max_per_message":0,"types":[]}` {
			t.Errorf("the files of the config of a widget without files: %s", files)
		}
		token := lf.session(t, v, lf.key, map[string]any{"name": "Pia"})
		big := bytes.Repeat([]byte("Order 4711 is packed.\n"), 30_000) // 660 KB
		if a := lf.upload(v, token, "notes.txt", big); a.status != 409 || a.code() != "widget_files_off" {
			t.Errorf("a widget without files: %d %s", a.status, a.raw)
		}
		w := lf.owner.do("PATCH", "/api/live-chat/widgets/"+id, map[string]any{"visitor_files_mb_per_day": 1}).want(t, 200, "1 MB").data()
		if w["visitor_files_mb_per_day"] != float64(1) {
			t.Errorf("the widget after the change %v", w["visitor_files_mb_per_day"])
		}
		lf.upload(v, token, "notes.txt", big).want(t, 201, "the first 660 KB")
		other := lf.visitor("198.51.100.69")
		if a := lf.upload(other, lf.session(t, other, lf.key, map[string]any{"name": "Ola"}), "notes.txt", big); a.status != 429 || a.code() != "widget_files_day_full" {
			t.Errorf("another visitor's 660 KB on the same day: %d %s", a.status, a.raw)
		}
		lf.upload(v, token, "small.txt", []byte("Serial number 4711")).want(t, 201, "a small file within the day")
	})
}
