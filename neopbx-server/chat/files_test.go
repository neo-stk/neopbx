package chat

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"log"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/console/ssrfguard"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

func pngOf(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{R: 200, A: 255})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestTypeOfTakesOnlyFilesWhoseContentMatchesTheirName(t *testing.T) {
	pic := pngOf(t, 3, 2)
	zipHead := []byte("PK\x03\x04\x14\x00\x06\x00rest of an office file")
	cases := []struct {
		name string
		data []byte
		want string
	}{
		{"photo.PNG", pic, "image/png"},
		{"notes.txt", []byte("Hello, Grüße"), "text/plain; charset=utf-8"},
		{"list.csv", []byte("a;b\n1;2\n"), "text/csv; charset=utf-8"},
		{"offer.docx", zipHead, "application/vnd.openxmlformats-officedocument.wordprocessingml.document"},
		{"old.doc", append(append([]byte{}, oleMagic...), 1, 2, 3), "application/msword"},
		{"manual.pdf", []byte("%PDF-1.7\n..."), "application/pdf"},
	}
	for _, c := range cases {
		got, err := TypeOf(c.name, c.data)
		if err != nil || got != c.want {
			t.Errorf("%s: %q %v, want %q", c.name, got, err, c.want)
		}
	}
	for name, data := range map[string][]byte{
		"logo.svg":     []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`),
		"page.html":    []byte("<html><script>alert(1)</script></html>"),
		"fake.png":     []byte("<html>not a picture</html>"),
		"tool.exe":     []byte("MZ\x90\x00"),
		"binary.txt":   {0, 1, 2, 3, 0xff},
		"empty.pdf":    {},
		"script.docx":  []byte("#!/bin/sh\nrm -rf /\n"),
		"no extension": pic,
	} {
		if _, err := TypeOf(name, data); !errors.Is(err, ErrFileType) {
			t.Errorf("%s was taken: %v", name, err)
		}
	}
}

type fakeScanner struct {
	infected bool
	err      error
}

func (f fakeScanner) Scan(context.Context, []byte) (bool, string, error) {
	return f.infected, "Eicar-Test-Signature", f.err
}

func TestUploadsAreCheckedKeptAndOnlyTheirReadersOpenThem(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newWorld(t, db)
		ada, ben, carl := w.account("ada", w.main, "user"), w.account("ben", w.main, "user"), w.account("carl", w.main, "user")
		av, bv, cv := w.viewer(ada), w.viewer(ben), w.viewer(carl)
		f := must(w.s.Upload(w.ctx, av, act, "../../etc/photo.png", pngOf(t, 4, 3)))
		if f.Name != "photo.png" || f.MediaType != "image/png" || f.Width == nil || *f.Width != 4 || *f.Height != 3 {
			t.Errorf("the upload %+v", f)
		}
		// Before a message takes it, only its uploader opens it.
		if _, err := w.s.ReadFile(w.ctx, bv, mustID(f.ID)); !errors.Is(err, ErrFileNotFound) {
			t.Errorf("ben opens ada's upload: %v", err)
		}
		c, _, _ := w.s.Create(w.ctx, av, act, CreateInput{Kind: KindDirect, AccountID: idText(ben)})
		m := must(w.s.Send(w.ctx, av, act, mustID(c.ID), SendInput{FileIDs: []string{f.ID}}))
		if len(m.Attachments) != 1 || m.Attachments[0].URL != "/api/chat/files/"+f.ID {
			t.Errorf("the message's files %+v", m.Attachments)
		}
		if got := must(w.s.ReadFile(w.ctx, bv, mustID(f.ID))); got.MediaType != "image/png" || len(got.Data) == 0 {
			t.Errorf("ben opens the file: %+v", got.MediaType)
		}
		if _, err := w.s.ReadFile(w.ctx, cv, mustID(f.ID)); !errors.Is(err, ErrFileNotFound) {
			t.Errorf("carl opens it: %v", err)
		}
		// A file goes into one message only, and only its uploader sends it.
		if _, err := w.s.Send(w.ctx, av, act, mustID(c.ID), SendInput{FileIDs: []string{f.ID}}); !errors.Is(err, ErrAttachmentInvalid) {
			t.Errorf("the same file twice: %v", err)
		}
		other := must(w.s.Upload(w.ctx, bv, act, "b.txt", []byte("hello")))
		if _, err := w.s.Send(w.ctx, av, act, mustID(c.ID), SendInput{FileIDs: []string{other.ID}}); !errors.Is(err, ErrAttachmentInvalid) {
			t.Errorf("someone else's upload: %v", err)
		}
		// Size, type and the scanner.
		w.tx(func(tx *store.Tx) error {
			st := DefaultSettings()
			st.MaxFileBytes = 2048
			return WriteSettings(w.ctx, tx, st, w.clock.now())
		})
		if _, err := w.s.Upload(w.ctx, av, act, "big.txt", bytes.Repeat([]byte("a"), 2049)); !errors.Is(err, ErrFileTooLarge) {
			t.Errorf("a file above the limit: %v", err)
		}
		w.s.o.Scanner = fakeScanner{infected: true}
		if _, err := w.s.Upload(w.ctx, av, act, "eicar.txt", []byte("X5O!P%@AP")); !errors.Is(err, ErrFileInfected) {
			t.Errorf("an infected file: %v", err)
		}
		w.s.o.Scanner = fakeScanner{err: errors.New("clamd is down")}
		if _, err := w.s.Upload(w.ctx, av, act, "a.txt", []byte("fine")); !errors.Is(err, ErrScanFailed) {
			t.Errorf("a scanner that fails: %v", err)
		}
		w.s.o.Scanner = fakeScanner{}
		clean := must(w.s.Upload(w.ctx, av, act, "a.txt", []byte("fine")))
		var scan string
		if err := db.QueryRow(w.ctx, `SELECT scan FROM chat_files WHERE id = ?`, mustID(clean.ID)).Scan(&scan); err != nil || scan != "clean" {
			t.Errorf("the scan of a clean file: %q %v", scan, err)
		}
		// Unused uploads are swept after a day, with their file.
		var token string
		if err := db.QueryRow(w.ctx, `SELECT token FROM chat_files WHERE id = ?`, mustID(clean.ID)).Scan(&token); err != nil {
			t.Fatal(err)
		}
		w.clock.add(UnusedFileAge + time.Minute)
		if n := must(w.s.SweepFiles(w.ctx)); n != 2 {
			t.Errorf("swept %d, want the two unused uploads", n)
		}
		if _, err := os.Stat(w.s.filePath(token)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("the swept file is still there: %v", err)
		}
		if _, err := w.s.ReadFile(w.ctx, bv, mustID(f.ID)); err != nil {
			t.Errorf("the sent file was swept: %v", err)
		}
		// Deleting the message removes its file.
		must(w.s.DeleteMessage(w.ctx, av, act, mustID(m.ID)))
		if _, err := w.s.ReadFile(w.ctx, av, mustID(f.ID)); !errors.Is(err, ErrFileNotFound) {
			t.Errorf("the file of a deleted message: %v", err)
		}
	})
}

// fakeClamd answers one PING or INSTREAM per connection like clamd does:
// FOUND when the stream holds the EICAR marker.
func fakeClamd(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				cmd := make([]byte, 6)
				if _, err := io.ReadFull(c, cmd); err != nil {
					return
				}
				if string(cmd) == "zPING\x00" {
					_, _ = c.Write([]byte("PONG\x00"))
					return
				}
				rest := make([]byte, 4)
				if _, err := io.ReadFull(c, rest); err != nil || string(cmd)+string(rest) != "zINSTREAM\x00" {
					return
				}
				var data []byte
				for {
					size := make([]byte, 4)
					if _, err := io.ReadFull(c, size); err != nil {
						return
					}
					n := binary.BigEndian.Uint32(size)
					if n == 0 {
						break
					}
					chunk := make([]byte, n)
					if _, err := io.ReadFull(c, chunk); err != nil {
						return
					}
					data = append(data, chunk...)
				}
				if bytes.Contains(data, []byte("EICAR")) {
					_, _ = c.Write([]byte("stream: Eicar-Signature FOUND\x00"))
					return
				}
				_, _ = c.Write([]byte("stream: OK\x00"))
			}(conn)
		}
	}()
	return l.Addr().String()
}

func TestClamdSpeaksINSTREAM(t *testing.T) {
	c := Clamd{Address: fakeClamd(t), Timeout: 5 * time.Second}
	infected, sig, err := c.Scan(context.Background(), append(bytes.Repeat([]byte("x"), 200<<10), []byte("EICAR")...))
	if err != nil || !infected || sig != "Eicar-Signature" {
		t.Errorf("an infected stream across chunks: %v %q %v", infected, sig, err)
	}
	infected, _, err = c.Scan(context.Background(), []byte("hello"))
	if err != nil || infected {
		t.Errorf("a clean stream: %v %v", infected, err)
	}
	if _, _, err := (Clamd{Address: "127.0.0.1:1"}).Scan(context.Background(), []byte("x")); err == nil {
		t.Error("a clamd that is not there answered")
	}
}

// A file goes to a clamd: a program that answers its PING, at an address one
// can have.
func TestAFileGoesOnlyToAClamd(t *testing.T) {
	// Another program: it takes what it gets and answers something else
	listen := func(network, address string) (string, func() []byte) {
		t.Helper()
		l, err := net.Listen(network, address)
		if err != nil {
			t.Fatal(err)
		}
		var mu sync.Mutex
		var got []byte
		t.Cleanup(func() { l.Close() })
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				b := make([]byte, 4096)
				n, _ := c.Read(b)
				mu.Lock()
				got = append(got, b[:n]...)
				mu.Unlock()
				_, _ = c.Write([]byte("What?\x00"))
				c.Close()
			}
		}()
		return l.Addr().String(), func() []byte {
			mu.Lock()
			defer mu.Unlock()
			return got
		}
	}
	file := []byte("%PDF-1.7 the file")
	other, got := listen("tcp", "127.0.0.1:0")
	if _, _, err := (Clamd{Address: other, Timeout: 5 * time.Second}).Scan(t.Context(), file); err == nil {
		t.Error("a program that is no clamd checked the file")
	}
	if string(got()) != "zPING\x00" {
		t.Errorf("a program that is no clamd got %q, want the PING", got())
	}
	for _, address := range []string{"169.254.169.254:80", "[fe80::1]:3310", "0.0.0.0:3310", "224.0.0.1:3310", "100.100.100.200:80"} {
		if _, _, err := (Clamd{Address: address, Timeout: 5 * time.Second}).Scan(t.Context(), file); !errors.Is(err, ssrfguard.ErrBlocked) {
			t.Errorf("%s: %v", address, err)
		}
	}
	for _, address := range []string{"10.1.2.3:3310", "192.168.10.4:3310", "172.18.0.2:3310", "[::1]:3310", "[fd12::4]:3310", "203.0.113.4:3310"} {
		if err := (ssrfguard.Policy{Allowed: clamdNetworks}).Check(netip.MustParseAddrPort(address).Addr()); err != nil {
			t.Errorf("a clamd at %s: %v", address, err)
		}
	}
	if runtime.GOOS == "windows" {
		return
	}
	own := filepath.Join(t.TempDir(), "other.sock")
	_, gotOwn := listen("unix", own)
	link := filepath.Join(t.TempDir(), "clamd.sock")
	if err := os.Symlink(own, link); err != nil {
		t.Fatal(err)
	}
	for _, address := range []string{own, link} {
		c := Clamd{Address: address, Timeout: 5 * time.Second, NotSockets: []string{"/run/not-there", own}}
		if _, _, err := c.Scan(t.Context(), file); err == nil || !strings.Contains(err.Error(), "not clamd's socket") {
			t.Errorf("%s: %v", address, err)
		}
	}
	if len(gotOwn()) != 0 {
		t.Errorf("the socket of another program got %q", gotOwn())
	}
}

func TestWebPSizeReadsTheCanvas(t *testing.T) {
	b := make([]byte, 30)
	copy(b, "RIFF\x00\x00\x00\x00WEBPVP8X")
	// canvas 640 x 480, stored minus one in 24 bits each
	b[24], b[25], b[26] = 0x7f, 0x02, 0
	b[27], b[28], b[29] = 0xdf, 0x01, 0
	w, h := webpSize(b)
	if w == nil || *w != 640 || *h != 480 {
		t.Errorf("the size %v %v", w, h)
	}
	// 512 x 256: the low bytes are full
	b[24], b[25] = 0xff, 0x01
	b[27], b[28] = 0xff, 0
	if w, h := webpSize(b); w == nil || *w != 512 || *h != 256 {
		t.Errorf("the size %d %d, want 512 x 256", *w, *h)
	}
}

// webSession makes a live chat widget of the main department with one
// visitor session and answers the session.
func (w *webWorld) webSession(key string) int64 {
	w.t.Helper()
	var sid int64
	w.tx(func(tx *store.Tx) error {
		now := store.TimeValue(w.clock.now())
		wid, err := tx.Insert(w.ctx, `INSERT INTO chat_widgets (department_id, name, public_key, created_at, updated_at) VALUES (?, 'Fernhill IT', ?, ?, ?)`,
			w.main, key, now, now)
		if err != nil {
			return err
		}
		sid, err = tx.Insert(w.ctx, `INSERT INTO chat_widget_sessions (widget_id, token_hash, address, created_at, last_seen_at) VALUES (?, ?, '198.51.100.7', ?, ?)`,
			wid, "hash-"+key, now, now)
		return err
	})
	return sid
}

// A website visitor's file passes the team chat's checks, belongs to the
// visitor's session, and goes into a message of that session only once;
// the agents who read the conversation open it, nobody before.
func TestVisitorUploadsPassTheChatsChecksAndOnlyTheirSessionSendsThem(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newWebWorld(t, db)
		bv, dv, mv := w.viewer(w.ben), w.viewer(w.dan), w.viewer(w.mia)
		pia, ola := w.webSession("pia"), w.webSession("ola")
		f := must(w.s.UploadWeb(w.ctx, pia, w.main, "C:\\Users\\pia\\screenshot.png", pngOf(t, 5, 4)))
		if f.Name != "screenshot.png" || f.MediaType != "image/png" || f.SizeBytes == 0 {
			t.Errorf("the visitor's upload %+v", f)
		}
		var uploader, session any
		if err := db.QueryRow(w.ctx, `SELECT uploader_id, widget_session_id FROM chat_files WHERE id = ?`, mustID(f.ID)).Scan(&uploader, &session); err != nil ||
			uploader != nil || session == nil {
			t.Errorf("the upload's owner: account %v, session %v, %v", uploader, session, err)
		}
		// The team chat's checks: type by content, no SVG, the size, malware.
		for name, data := range map[string][]byte{
			"logo.svg":  []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`),
			"page.html": []byte("<html><script>alert(1)</script></html>"),
			"fake.png":  []byte("<html>not a picture</html>"),
		} {
			_, err := w.s.UploadWeb(w.ctx, pia, w.main, name, data)
			wantErr(t, name, err, ErrFileType)
		}
		// Visitors' own list: no Office formats with macros, which the
		// team chat takes.
		_, err := w.s.UploadWeb(w.ctx, pia, w.main, "offer.doc", append(append([]byte{}, oleMagic...), 1, 2, 3))
		wantErr(t, "a visitor's .doc", err, ErrFileType)
		w.tx(func(tx *store.Tx) error {
			st := DefaultSettings()
			st.MaxFileBytes = 2048
			return WriteSettings(w.ctx, tx, st, w.clock.now())
		})
		_, err = w.s.UploadWeb(w.ctx, pia, w.main, "big.txt", bytes.Repeat([]byte("a"), 2049))
		wantErr(t, "a file above the limit", err, ErrFileTooLarge)
		w.s.o.Scanner = fakeScanner{infected: true}
		_, err = w.s.UploadWeb(w.ctx, pia, w.main, "eicar.txt", []byte("X5O!P%@AP"))
		wantErr(t, "an infected file", err, ErrFileInfected)
		w.s.o.Scanner = nil
		var refused, uploaded int
		if err := db.QueryRow(w.ctx, `SELECT COUNT(*) FROM audit_log WHERE action = 'chat.file_refused' AND actor_name = ? AND department_id = ?`,
			"session-"+idText(pia), w.main).Scan(&refused); err != nil || refused != 1 {
			t.Errorf("audit entries of the refused file: %d %v", refused, err)
		}
		if err := db.QueryRow(w.ctx, `SELECT COUNT(*) FROM audit_log WHERE action = 'chat.file_uploaded' AND actor_name = ? AND target_id = ?`,
			"session-"+idText(pia), f.ID).Scan(&uploaded); err != nil || uploaded != 1 {
			t.Errorf("audit entries of the upload: %d %v", uploaded, err)
		}
		// Before a message takes it, nobody opens it, the agents included.
		for name, v := range map[string]Viewer{"ben": bv, "mia": mv} {
			if _, err := w.s.ReadFile(w.ctx, v, mustID(f.ID)); !errors.Is(err, ErrFileNotFound) {
				t.Errorf("%s opens the unsent upload: %v", name, err)
			}
		}
		// Another session cannot send it: the whole message is refused.
		_, err = w.s.ReceiveWeb(w.ctx, WebMessage{SessionID: ola, DepartmentID: w.main, Destination: w.rg(w.ringGroup), Title: "Website",
			Text: "Look at this", Files: []int64{mustID(f.ID)}})
		wantErr(t, "another session's file", err, ErrFileNotFound)
		var msgs int
		if err := db.QueryRow(w.ctx, `SELECT COUNT(*) FROM chat_messages`).Scan(&msgs); err != nil || msgs != 0 {
			t.Errorf("the refused message left %d messages, %v", msgs, err)
		}
		// Neither can an agent in the team chat.
		team, _, _ := w.s.Create(w.ctx, bv, act, CreateInput{Kind: KindDirect, AccountID: idText(w.carl)})
		_, err = w.s.Send(w.ctx, bv, act, mustID(team.ID), SendInput{FileIDs: []string{f.ID}})
		wantErr(t, "an agent sends the visitor's file", err, ErrAttachmentInvalid)
		// Pia sends it with no text; the agents of the conversation open it.
		id := w.visitor(WebMessage{SessionID: pia, DepartmentID: w.main, Destination: w.rg(w.ringGroup), Title: "Website", VisitorName: "Pia",
			Files: []int64{mustID(f.ID)}})
		page := must(w.s.Messages(w.ctx, bv, id, 0, 0, 50))
		if len(page.Items) != 1 || len(page.Items[0].Attachments) != 1 || page.Items[0].Attachments[0].URL != "/api/chat/files/"+f.ID {
			t.Errorf("the visitor's message %+v", page.Items)
		}
		for name, v := range map[string]Viewer{"ben": bv, "mia": mv} {
			if got, err := w.s.ReadFile(w.ctx, v, mustID(f.ID)); err != nil || got.MediaType != "image/png" || len(got.Data) == 0 {
				t.Errorf("%s opens the sent file: %v", name, err)
			}
		}
		if _, err := w.s.ReadFile(w.ctx, dv, mustID(f.ID)); !errors.Is(err, ErrFileNotFound) {
			t.Errorf("dan, who does not read the conversation, opens it: %v", err)
		}
		// A file goes into one message only.
		_, err = w.s.ReceiveWeb(w.ctx, WebMessage{ConversationID: id, SessionID: pia, DepartmentID: w.main, Destination: w.rg(w.ringGroup),
			Title: "Website", Text: "Again", Files: []int64{mustID(f.ID)}})
		wantErr(t, "the same file twice", err, ErrFileNotFound)
		// A message without text and files is refused.
		_, err = w.s.ReceiveWeb(w.ctx, WebMessage{ConversationID: id, SessionID: pia, DepartmentID: w.main, Destination: w.rg(w.ringGroup), Title: "Website"})
		wantErr(t, "an empty message", err, ErrBodyEmpty)
		// An upload no message took is swept after a day with its file; the
		// sent one stays.
		unsent := must(w.s.UploadWeb(w.ctx, pia, w.main, "notes.txt", []byte("Router serial 4711")))
		var token string
		if err := db.QueryRow(w.ctx, `SELECT token FROM chat_files WHERE id = ?`, mustID(unsent.ID)).Scan(&token); err != nil {
			t.Fatal(err)
		}
		w.clock.add(UnusedFileAge + time.Minute)
		if n := must(w.s.SweepFiles(w.ctx)); n != 1 {
			t.Errorf("swept %d, want the unsent visitor upload", n)
		}
		if _, err := os.Stat(w.s.filePath(token)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("the swept visitor file is still there: %v", err)
		}
		if _, err := w.s.ReadFile(w.ctx, bv, mustID(f.ID)); err != nil {
			t.Errorf("the sent visitor file was swept: %v", err)
		}
		// When the session goes, the sent file stays with its message.
		if _, err := db.Exec(w.ctx, `DELETE FROM chat_widget_sessions WHERE id = ?`, pia); err != nil {
			t.Fatal(err)
		}
		if _, err := w.s.ReadFile(w.ctx, bv, mustID(f.ID)); err != nil {
			t.Errorf("the sent file after the session went: %v", err)
		}
	})
}

// The team chat takes exactly its list; website visitors take a stricter
// one, without the Office formats that carry macros.
func TestVisitorsSendFewerKindsOfFilesThanTheTeam(t *testing.T) {
	team := []string{".pdf", ".png", ".jpg", ".jpeg", ".gif", ".webp", ".txt", ".log", ".csv", ".docx", ".xlsx", ".pptx", ".odt", ".ods", ".odp",
		".doc", ".xls", ".ppt"}
	if got := AllowedExtensions(); !slices.Equal(got, team) {
		t.Errorf("the team chat takes %v, want %v", got, team)
	}
	visitors := []string{".pdf", ".png", ".jpg", ".jpeg", ".gif", ".webp", ".txt", ".csv", ".docx", ".xlsx", ".pptx", ".odt", ".ods", ".odp"}
	if got := VisitorFiles.Extensions(); !slices.Equal(got, visitors) {
		t.Errorf("visitors send %v, want %v", got, visitors)
	}
	zipHead := []byte("PK\x03\x04\x14\x00\x06\x00rest of an office file")
	oleFile := append(append([]byte{}, oleMagic...), 1, 2, 3)
	for name, data := range map[string][]byte{
		"offer.doc": oleFile, "sheet.xls": oleFile, "slides.ppt": oleFile,
		"offer.docm": zipHead, "sheet.xlsm": zipHead, "slides.pptm": zipHead, "offer.dotm": zipHead, "sheet.xltm": zipHead,
		"slides.potm": zipHead, "show.ppsm": zipHead, "files.zip": zipHead, "tool.exe": []byte("MZ\x90\x00"),
		"run.sh": []byte("#!/bin/sh\n"), "page.html": []byte("<html></html>"), "logo.svg": []byte("<svg></svg>"), "server.log": []byte("started"),
	} {
		if _, err := VisitorFiles.TypeOf(name, data); !errors.Is(err, ErrFileType) {
			t.Errorf("a visitor's %s was taken: %v", name, err)
		}
	}
	for name, data := range map[string][]byte{"offer.docx": zipHead, "list.csv": []byte("a;b\n"), "notes.txt": []byte("Hello"), "scan.pdf": []byte("%PDF-1.7\n")} {
		if _, err := VisitorFiles.TypeOf(name, data); err != nil {
			t.Errorf("a visitor's %s: %v", name, err)
		}
	}
	if _, err := TypeOf("old.doc", oleFile); err != nil {
		t.Errorf("the team chat's .doc: %v", err)
	}
}

// A file name keeps no invalid UTF-8, control characters or format
// characters that turn the text around.
func TestFileNamesLoseDirectionOverridesAndInvalidBytes(t *testing.T) {
	for in, want := range map[string]string{
		"photo‮gnp.doc":          "photognp.doc",
		"a⁦b⁩c‎؜.txt":            "abc.txt",
		"zero​width.txt":         "zerowidth.txt",
		"bad\xff\xfebytes.txt":   "badbytes.txt",
		"tab\tand\u0085next.txt": "tabandnext.txt",
		"Grüße.txt":              "Grüße.txt",
	} {
		if got := cleanName(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	if got := cleanName(strings.Repeat("ä", 200) + ".pdf"); utf8.RuneCountInString(got) != 104 || !strings.HasSuffix(got, ".pdf") {
		t.Errorf("a long name: %d runes", utf8.RuneCountInString(got))
	}
	// A long ending is cut too, and never to one that is allowed
	for _, stem := range []int{1, 98, 110} {
		in := strings.Repeat("a", stem) + ".pdf" + strings.Repeat("x", 130)
		got := cleanName(in)
		if n := utf8.RuneCountInString(got); n > 120 || strings.ContainsRune(got, 0) {
			t.Errorf("a long ending after %d letters: %q", stem, got)
		}
		if _, err := VisitorFiles.TypeOf(got, []byte("%PDF-1.7\n")); !errors.Is(err, ErrFileType) {
			t.Errorf("a long ending after %d letters: %v", stem, err)
		}
	}
}

// A long name is shortened in front of its ending, counted in the UTF-16
// units of the apps, and a name kept before is answered the same way.
func TestLongFileNamesKeepTheirEnding(t *testing.T) {
	units := func(s string) int { return len(utf16.Encode([]rune(s))) }
	fits := strings.Repeat("a", 116) + ".pdf"
	if got := cleanName(fits); got != fits {
		t.Errorf("a name that fits: %q", got)
	}
	long := []string{strings.Repeat("ä", 117) + ".pdf", strings.Repeat("📄", 100) + ".pdf"}
	for _, in := range long {
		got := cleanName(in)
		if units(got) > 120 || !utf8.ValidString(got) || !strings.HasSuffix(got, ".pdf") || !strings.HasPrefix(in, strings.TrimSuffix(got, ".pdf")) {
			t.Errorf("%q: %q with %d units", in, got, units(got))
		}
	}
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newWorld(t, db)
		ada, ben := w.account("ada", w.main, "user"), w.account("ben", w.main, "user")
		f := must(w.s.Upload(w.ctx, w.viewer(ada), act, "photo.png", pngOf(t, 4, 3)))
		c, _, _ := w.s.Create(w.ctx, w.viewer(ada), act, CreateInput{Kind: KindDirect, AccountID: idText(ben)})
		m := must(w.s.Send(w.ctx, w.viewer(ada), act, mustID(c.ID), SendInput{FileIDs: []string{f.ID}}))
		w.tx(func(tx *store.Tx) error {
			_, err := tx.Exec(w.ctx, `UPDATE chat_files SET name = ? WHERE id = ?`, strings.Repeat("📄", 100)+".png", mustID(f.ID))
			return err
		})
		want := strings.Repeat("📄", 50) + ".png"
		if files := must(filesOf(w.ctx, db, mustID(m.ID))); len(files) != 1 || files[0].Name != want {
			t.Errorf("the message's file: %+v", files)
		}
		if got := must(w.s.ReadFile(w.ctx, w.viewer(ben), mustID(f.ID))); got.Name != want {
			t.Errorf("the file: %q", got.Name)
		}
	})
}

// Website visitors' uploads stop while the disk of the chat's files has
// less free space than 10 % of its size or 5 GB, whichever is smaller; the
// log says so once an hour.
func TestVisitorFilesNeedRoomOnTheDisk(t *testing.T) {
	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(old) })
	now := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	var total, free int64
	s := New(Options{FilesDir: t.TempDir(), Now: func() time.Time { return now },
		DiskSpace: func(string) (int64, int64, error) { return total, free, nil }})
	const gb = int64(1) << 30
	for _, c := range []struct {
		total, free int64
		room        bool
	}{
		// A large disk keeps 5 GB
		{397 * gb, 27 * gb, true},
		{100 * gb, 6 * gb, true},
		{100 * gb, 4 * gb, false},
		// A small one its tenth
		{20 * gb, 3 * gb, true},
		{20 * gb, 1 * gb, false},
	} {
		total, free = c.total, c.free
		if got := s.VisitorRoom(); got != c.room {
			t.Errorf("%d GB free of %d: room %v", c.free/gb, c.total/gb, got)
		}
	}
	now = now.Add(30 * time.Minute)
	s.VisitorRoom()
	if n := strings.Count(buf.String(), "files from website visitors are refused"); n != 1 {
		t.Errorf("the log says it %d times within the hour:\n%s", n, buf.String())
	}
	now = now.Add(time.Hour)
	s.VisitorRoom()
	if n := strings.Count(buf.String(), "files from website visitors are refused"); n != 2 {
		t.Errorf("the log says it %d times after the hour", n)
	}
}

// A visitor's unsent upload is swept after 30 minutes; the team chat's
// keeps its day.
func TestVisitorUploadsAreSweptAfterHalfAnHour(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newWebWorld(t, db)
		pia := w.webSession("pia")
		visitor := must(w.s.UploadWeb(w.ctx, pia, w.main, "notes.txt", []byte("Router serial 4711")))
		team := must(w.s.Upload(w.ctx, w.viewer(w.ben), act, "draft.txt", []byte("Draft")))
		w.clock.add(UnusedVisitorFileAge - time.Minute)
		if n := must(w.s.SweepFiles(w.ctx)); n != 0 {
			t.Errorf("swept %d before half an hour", n)
		}
		w.clock.add(2 * time.Minute)
		if n := must(w.s.SweepFiles(w.ctx)); n != 1 {
			t.Errorf("swept %d after half an hour, want the visitor's", n)
		}
		var left []string
		rows, err := db.Query(w.ctx, `SELECT id FROM chat_files ORDER BY id`)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var id int64
			_ = rows.Scan(&id)
			left = append(left, idText(id))
		}
		rows.Close()
		if !slices.Equal(left, []string{team.ID}) || visitor.ID == team.ID {
			t.Errorf("left %v, want the team chat's %s", left, team.ID)
		}
	})
}

// The meetings show a file's name to everybody in them: never the folder it
// came from, nor signs that make it read as something else.
func TestAForeignFileKeepsOnlyTheLastPartOfItsName(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		w := newWorld(t, db)
		for sent, want := range map[string]string{`C:\Users\kai\Clients\offer.txt`: "offer.txt", "/home/kai/offer.txt": "offer.txt",
			"../offer.txt": "offer.txt", "off\u202eer.txt": "offer.txt", "off\ner.txt": "offer.txt"} {
			got, _, err := w.s.CheckForeign(w.ctx, sent, []byte("hello"))
			if err != nil || got != want {
				t.Errorf("%q is kept as %q, %v", sent, got, err)
			}
		}
	})
}
