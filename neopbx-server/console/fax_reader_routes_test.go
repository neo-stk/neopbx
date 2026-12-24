package console

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image/png"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/fax/document"
)

// The routes of the web caller's fax reader and sender, in two
// departments: a page of a fax as a picture, the preview before sending,
// marking a fax unread and forwarding it by mail. Each answers 404 to a
// person who may not read the fax, and the preview and forwarding refuse
// an API token without fax.send.

// pageDrawer stands in for poppler: a small gray page, counting how many
// pages it drew and how many at once.
type pageDrawer struct {
	drawn, now, most atomic.Int32
	hold             time.Duration
	// before, when set, runs before a page of that width is drawn
	before func(width int)
}

func (p *pageDrawer) Rasterize(ctx context.Context, pdf []byte, dpi, maxPages int, maxInches float64, each func(*document.Gray) error) error {
	if bytes.Contains(pdf, []byte("broken")) {
		return document.ErrCorrupt
	}
	return each(&document.Gray{Width: 10, Height: 14, Pix: bytes.Repeat([]byte{255}, 140)})
}

func (p *pageDrawer) RasterizePage(ctx context.Context, pdf []byte, page, width int, maxInches float64) (*document.Gray, error) {
	n := p.now.Add(1)
	defer p.now.Add(-1)
	for {
		most := p.most.Load()
		if n <= most || p.most.CompareAndSwap(most, n) {
			break
		}
	}
	p.drawn.Add(1)
	if p.before != nil {
		p.before(width)
	}
	time.Sleep(p.hold)
	return &document.Gray{Width: width, Height: width * 138 / 100, Pix: bytes.Repeat([]byte{200}, width*width*138/100)}, nil
}

// routeChecker stands in for the phone system's routing (fax.Checker):
// 03023125951 is barred for every extension, 03023125952 has no route.
type routeChecker struct{}

func (routeChecker) SendFax(ctx context.Context, req engine.FaxSendRequest) (string, error) {
	return "", engine.ErrStopped
}

func (routeChecker) CheckFax(ctx context.Context, extensionID, number string) error {
	switch number {
	case "03023125951":
		return &engine.FaxRefusedError{Kind: engine.DecideBarred}
	case "03023125952":
		return &engine.FaxRefusedError{Kind: engine.DecideNoRoute}
	}
	return nil
}

// faxForm posts a multipart form with several files to a fax route.
func (c *client) faxForm(path string, fields map[string]string, files ...[]byte) answer {
	c.t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	for i, f := range files {
		fw, _ := mw.CreateFormFile("file", fmt.Sprintf("page-%d.png", i+1))
		_, _ = fw.Write(f)
	}
	_ = mw.Close()
	r := httptest.NewRequest("POST", path, &body)
	r.RemoteAddr = c.ip + ":40000"
	r.Header.Set("Content-Type", mw.FormDataContentType())
	if c.bearer != "" {
		r.Header.Set("Authorization", "Bearer "+c.bearer)
	} else {
		tok := c.token()
		for _, ck := range c.cookies {
			r.AddCookie(ck)
		}
		r.Header.Set("X-CSRF-Token", tok)
	}
	rec := httptest.NewRecorder()
	c.s.srv.ServeHTTP(rec, r)
	res := rec.Result()
	raw, _ := io.ReadAll(res.Body)
	out := answer{status: res.StatusCode, header: res.Header, raw: raw}
	_ = json.Unmarshal(raw, &out.body)
	return out
}

// faxWorld is two departments with a box each and a fax in each box.
type faxWorld struct {
	s                      *server
	owner, ben, tina, vera *client
	benBox, salesBox       string
	sales, tinaID          string
	// salesFax arrived in the sales box from ben; benFax in ben's box from tina
	salesFax, benFax string
	drawer           *pageDrawer
}

func newFaxWorld(t *testing.T, s *server) *faxWorld {
	w := &faxWorld{s: s, drawer: &pageDrawer{}}
	s.srv.Deps().Fax.SetRasterizer(w.drawer)
	owner := s.setup()
	owner.stepUp(ownerPassword)
	w.owner = owner
	main := defaultDepartment(t, owner)
	sales := s.department(owner, "Sales")
	owner.do("POST", "/api/roles", map[string]any{"key": "fax_reader", "name": "Fax reader", "base_role": "receptionist",
		"permissions": []string{"fax.view", "token.create"}}).want(t, 201, "a role that sees faxes but sends none")
	ben := s.addUser(owner, "ben", main, "user")
	tina := s.addUser(owner, "tina", sales, "user")
	w.sales, w.tinaID = sales, tina
	vera := s.addUser(owner, "vera", sales, "fax_reader")
	benExt := owner.do("POST", "/api/extensions", map[string]any{"number": "201", "name": "Ben", "account_id": ben}).want(t, 201, "ben's extension").data()["id"].(string)
	owner.do("POST", "/api/extensions", map[string]any{"number": "401", "name": "Tina", "account_id": tina, "department_id": sales}).want(t, 201, "tina's extension")
	owner.do("POST", "/api/extensions", map[string]any{"number": "402", "name": "Vera", "account_id": vera, "department_id": sales}).want(t, 201, "vera's extension")
	w.benBox = owner.do("POST", "/api/fax/boxes", map[string]any{"name": "Ben's fax", "kind": "user", "extension_id": benExt, "number": "887",
		"fax_number": "+493023125021"}).want(t, 201, "ben's box").data()["id"].(string)
	w.salesBox = owner.do("POST", "/api/fax/boxes", map[string]any{"name": "Sales fax", "kind": "department", "department_id": sales, "number": "888",
		"fax_number": "+493023125022"}).want(t, 201, "sales box").data()["id"].(string)
	w.ben = s.login("ben", "ben-password", "192.0.2.201")
	w.tina = s.login("tina", "tina-password", "192.0.2.202")
	w.vera = s.login("vera", "vera-password", "192.0.2.203")
	// Faxes to the internal number of a box arrive at once
	w.ben.sendFax(map[string]string{"box_id": w.benBox, "number": "888", "cover": "true", "note": "Offer"}, faxPNG()).want(t, 201, "ben to sales")
	w.tina.sendFax(map[string]string{"box_id": w.salesBox, "number": "887"}, faxPNG()).want(t, 201, "tina to ben")
	w.salesFax = w.received(t, w.tina)
	w.benFax = w.received(t, w.ben)
	return w
}

// received is the id of the one fax a person's boxes received.
func (w *faxWorld) received(t *testing.T, c *client) string {
	t.Helper()
	items := c.do("GET", "/api/faxes?direction=in", nil).want(t, 200, "inbox").items()
	if len(items) != 1 {
		t.Fatalf("inbox %v", items)
	}
	return items[0].(map[string]any)["id"].(string)
}

// token makes an API token of a person.
func (w *faxWorld) token(t *testing.T, by *client, ip string, body map[string]any) *client {
	t.Helper()
	c := w.s.client(ip)
	c.bearer = by.do("POST", "/api/tokens", body).want(t, 201, "a token").data()["token"].(string)
	return c
}

func TestFaxPagesArePicturesForWhoReadsTheFax(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_MEDIA_DIR": t.TempDir(), "NEOPBX_ASTERISK_SPOOL_DIR": t.TempDir()})
		w := newFaxWorld(t, s)
		page := "/api/faxes/" + w.salesFax + "/pages/"
		for _, c := range []struct {
			name   string
			who    *client
			status int
		}{
			{"tina, who reads the sales box", w.tina, 200},
			{"vera, whose fax.view reaches sales", w.vera, 200},
			{"ben, of another department", w.ben, 404},
		} {
			a := c.who.do("GET", page+"1?width=320", nil)
			if a.status != c.status {
				t.Errorf("%s: %d %s", c.name, a.status, a.raw)
				continue
			}
			if a.status == 200 {
				img, err := png.Decode(bytes.NewReader(a.raw))
				if err != nil || a.header.Get("Content-Type") != "image/png" || img.Bounds().Dx() != 320 {
					t.Errorf("%s: not a page picture 320 wide: %v %s", c.name, err, a.header.Get("Content-Type"))
				}
				// A shared browser keeps no copy for the next person, as for the PDF
				if cc := a.header.Get("Cache-Control"); !strings.Contains(cc, "no-store") {
					t.Errorf("%s: Cache-Control %q keeps the page in the browser", c.name, cc)
				}
			}
		}
		// The cover and the page: page 2 is there, 3 is not
		w.tina.do("GET", page+"2", nil).want(t, 200, "page 2")
		if a := w.tina.do("GET", page+"3", nil); a.status != 404 || a.code() != "fax_no_document" {
			t.Errorf("a page the fax does not have: %d %s", a.status, a.raw)
		}
		for _, bad := range []string{"1?width=50", "1?width=5000", "1?width=wide"} {
			if a := w.tina.do("GET", page+bad, nil); a.status != 400 {
				t.Errorf("%s: %d", bad, a.status)
			}
		}
		// A width between steps is drawn at the next step, once
		before := w.drawer.drawn.Load()
		w.tina.do("GET", page+"1?width=250", nil).want(t, 200, "between steps")
		w.tina.do("GET", page+"1?width=300", nil).want(t, 200, "between steps again")
		if got := w.drawer.drawn.Load() - before; got != 0 {
			t.Errorf("%d pages drawn again for widths the cache has (320)", got)
		}
		// Looking at pages does not read the fax; the PDF does
		if got := w.tina.do("GET", "/api/faxes/"+w.salesFax, nil).want(t, 200, "fax").data(); got["read_at"] != nil {
			t.Errorf("page pictures marked the fax read: %v", got["read_at"])
		}
		w.tina.do("GET", "/api/faxes/"+w.salesFax+"/document", nil).want(t, 200, "document")
		if got := w.tina.do("GET", "/api/faxes/"+w.salesFax, nil).want(t, 200, "fax").data(); got["read_at"] == nil {
			t.Error("the PDF did not mark the fax read")
		}
	})
}

// A reader that asks for many pages at once starts at most two drawings at
// a time.
func TestFaxPagesAreDrawnAFewAtATime(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_MEDIA_DIR": t.TempDir(), "NEOPBX_ASTERISK_SPOOL_DIR": t.TempDir()})
		w := newFaxWorld(t, s)
		w.drawer.hold = 60 * time.Millisecond
		var wg sync.WaitGroup
		var failed atomic.Int32
		readers := make([]*client, 8)
		for i := range readers {
			readers[i] = s.login("tina", "tina-password", fmt.Sprintf("192.0.2.%d", 210+i))
		}
		for i := range 8 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				c := readers[i]
				// Each width is its own picture, so none comes from the cache
				widths := []int{160, 320, 640, 1200}
				if a := c.do("GET", fmt.Sprintf("/api/faxes/%s/pages/%d?width=%d", w.salesFax, 1+i%2, widths[i/2]), nil); a.status != 200 {
					failed.Add(1)
				}
			}()
		}
		wg.Wait()
		if failed.Load() != 0 {
			t.Fatalf("%d pages failed", failed.Load())
		}
		if most := w.drawer.most.Load(); most > 2 || most < 1 {
			t.Errorf("%d pages drawn at once, want at most 2", most)
		}
	})
}

func TestFaxPreviewRefusesWhatSendingWouldAndStoresNothing(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_MEDIA_DIR": t.TempDir(), "NEOPBX_ASTERISK_SPOOL_DIR": t.TempDir()})
		w := newFaxWorld(t, s)
		count := func() int {
			var n int
			_ = db.QueryRow(t.Context(), `SELECT COUNT(*) FROM faxes`).Scan(&n)
			return n
		}
		before := count()
		got := w.tina.faxForm("/api/faxes/preview", map[string]string{"box_id": w.salesBox, "number": "030 23125950", "cover": "true", "width": "320"},
			faxPNG(), faxPNG()).want(t, 200, "preview").data()
		images, _ := got["images"].([]any)
		if got["pages"] != float64(3) || len(images) != 3 || got["width"] != float64(320) {
			t.Fatalf("a cover and two files: %v pages, %d images", got["pages"], len(images))
		}
		if first, _ := images[0].(string); !strings.HasPrefix(first, "data:image/png;base64,") {
			t.Errorf("a page is not a PNG data URL: %.40s", first)
		}
		if n := count(); n != before {
			t.Errorf("the preview stored %d faxes", n-before)
		}

		// Who may preview: who may send from the box
		if a := w.ben.faxForm("/api/faxes/preview", map[string]string{"box_id": w.salesBox, "number": "03023125950"}, faxPNG()); a.status != 404 {
			t.Errorf("ben previews from the sales box: %d %s", a.status, a.raw)
		}
		reader := w.token(t, w.vera, "192.0.2.204", map[string]any{"name": "reader", "permissions": []string{"fax.view"}})
		if a := reader.faxForm("/api/faxes/preview", map[string]string{"box_id": w.salesBox, "number": "03023125950"}, faxPNG()); a.status != 403 {
			t.Errorf("a token without fax.send previews: %d %s", a.status, a.raw)
		}
		vera := w.token(t, w.vera, "192.0.2.205", map[string]any{"name": "vera", "full": true})
		vera.faxForm("/api/faxes/preview", map[string]string{"box_id": w.salesBox, "number": "03023125950"}, faxPNG()).want(t, 200, "a full token of vera, who reads the sales box")

		// The refusals, before anything is dialled
		s.srv.Deps().Fax.Attach(routeChecker{})
		for _, c := range []struct{ number, code string }{
			{"112", "fax_recipient_emergency"},
			{"116111", "fax_recipient_help_line"},
			{"888", "fax_recipient_own_box"},
			{"401", "fax_recipient_internal"},
			{"03023125951", "fax_number_not_allowed"},
			{"03023125952", "fax_number_unreachable"},
		} {
			a := w.tina.faxForm("/api/faxes/preview", map[string]string{"box_id": w.salesBox, "number": c.number}, faxPNG())
			if a.status != 422 || a.code() != c.code {
				t.Errorf("preview to %s: %d %s, want %s", c.number, a.status, a.raw, c.code)
			}
			// Sending refuses the same
			if a := w.tina.sendFax(map[string]string{"box_id": w.salesBox, "number": c.number}, faxPNG()); a.status != 422 || a.code() != c.code {
				t.Errorf("send to %s: %d %s, want %s", c.number, a.status, a.raw, c.code)
			}
		}
		if a := w.tina.faxForm("/api/faxes/preview", map[string]string{"box_id": w.salesBox, "number": "03023125950"}, []byte("plain text")); a.status != 415 || a.code() != "fax_upload_unsupported" {
			t.Errorf("a text file: %d %s", a.status, a.raw)
		}
		if a := w.tina.faxForm("/api/faxes/preview", map[string]string{"box_id": w.salesBox, "number": "03023125950"}, []byte("%PDF-1.4 broken")); a.status != 422 || a.code() != "fax_upload_corrupt" {
			t.Errorf("an unreadable PDF: %d %s", a.status, a.raw)
		}
		if a := w.tina.faxForm("/api/faxes/preview", map[string]string{"box_id": w.salesBox, "number": "03023125950", "width": "9000"}, faxPNG()); a.status != 400 {
			t.Errorf("a width out of range: %d %s", a.status, a.raw)
		}
		if n := count(); n != before {
			t.Errorf("the refusals stored %d faxes", n-before)
		}
		// Several files go out as one fax
		sent := w.tina.faxForm("/api/faxes", map[string]string{"box_id": w.salesBox, "number": "03023125950"}, faxPNG(), faxPNG(), faxPNG()).want(t, 201, "three files").data()
		if sent["pages"] != float64(3) {
			t.Errorf("three files sent as %v pages", sent["pages"])
		}
	})
}

// In multi-company mode another company's numbers answer like a number
// this one does not know: its extension the same as its fax box, so the
// refusal tells nothing about what the other company has.
func TestFaxRefusalsKeepOtherCompaniesNumbersHidden(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_MEDIA_DIR": t.TempDir(), "NEOPBX_ASTERISK_SPOOL_DIR": t.TempDir()})
		w := newFaxWorld(t, s)
		if err := db.SetConfig(context.Background(), access.MultiCompanyKey, "1"); err != nil {
			t.Fatal(err)
		}
		for _, c := range []struct{ number, code string }{
			{"887", "fax_recipient_invalid"}, // ben's box, of the other company
			{"201", "fax_recipient_invalid"}, // ben's extension, of the other company
			{"401", "fax_recipient_internal"},
		} {
			a := w.tina.faxForm("/api/faxes/preview", map[string]string{"box_id": w.salesBox, "number": c.number}, faxPNG())
			if a.status != 422 || a.code() != c.code {
				t.Errorf("preview to %s: %d %s, want %s", c.number, a.status, a.raw, c.code)
			}
		}
	})
}

func TestFaxUnreadAndForwardForWhoReadsTheFax(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, fake := mailServer(t, db)
		w := newFaxWorld(t, s)
		unread := "/api/faxes/" + w.salesFax + "/unread"
		w.tina.do("POST", "/api/faxes/"+w.salesFax+"/read", nil).want(t, 200, "read")
		if a := w.ben.do("POST", unread, nil); a.status != 404 {
			t.Errorf("ben marks a sales fax unread: %d", a.status)
		}
		if got := w.tina.do("POST", unread, nil).want(t, 200, "unread").data(); got["read_at"] != nil {
			t.Errorf("still read: %v", got)
		}
		w.vera.do("POST", "/api/faxes/"+w.salesFax+"/read", nil).want(t, 200, "vera reads it")
		if got := w.vera.do("POST", unread, nil).want(t, 200, "vera, whose fax.view reaches sales").data(); got["read_at"] != nil {
			t.Errorf("still read: %v", got)
		}

		forward := "/api/faxes/" + w.salesFax + "/forward"
		if a := w.tina.do("POST", forward, map[string]any{"to": []string{"orders@supplies.example"}}); a.status != 409 || a.code() != "mail_not_configured" {
			t.Errorf("forward without mail settings: %d %s", a.status, a.raw)
		}
		configureMail(t, w.owner, fake)
		if a := w.ben.do("POST", forward, map[string]any{"to": []string{"ben@example.com"}}); a.status != 404 {
			t.Errorf("ben forwards a sales fax: %d %s", a.status, a.raw)
		}
		reader := w.token(t, w.vera, "192.0.2.206", map[string]any{"name": "reader", "permissions": []string{"fax.view"}})
		if a := reader.do("POST", forward, map[string]any{"to": []string{"out@example.com"}}); a.status != 403 {
			t.Errorf("a token without fax.send forwards: %d %s", a.status, a.raw)
		}
		for _, bad := range [][]string{nil, {"not an address"}, {"a@example.com", "b@example.com", "c@example.com", "d@example.com", "e@example.com", "f@example.com"}} {
			if a := w.tina.do("POST", forward, map[string]any{"to": bad}); a.status != 422 || a.code() != "fax_forward_invalid" {
				t.Errorf("forward to %v: %d %s", bad, a.status, a.raw)
			}
		}
		got := w.tina.do("POST", forward, map[string]any{"to": []string{"orders@supplies.example", "ORDERS@supplies.example", "anna@example.com"}}).
			want(t, 200, "forward").data()
		if to, _ := got["to"].([]any); len(to) != 2 {
			t.Errorf("forwarded to %v, want each address once", got["to"])
		}
		w.vera.do("POST", forward, map[string]any{"to": []string{"vera@example.com"}}).want(t, 200, "vera, whose fax.view reaches sales")
		s.deliver()
		mails := fake.Mails()
		if len(mails) != 3 {
			t.Fatalf("%d mails", len(mails))
		}
		for _, m := range mails {
			if !strings.Contains(m.Data, "application/pdf") || !strings.Contains(m.Data, "fax-") {
				t.Errorf("a forward to %v carries no PDF", m.To)
			}
		}
		if !strings.Contains(mails[0].Data, "tina forwarded this fax to you") {
			t.Errorf("the mail does not name who forwarded it: %.400s", mails[0].Data)
		}
		var audits int
		_ = db.QueryRow(t.Context(), `SELECT COUNT(*) FROM audit_log WHERE action = 'fax.forwarded'`).Scan(&audits)
		if audits != 2 {
			t.Errorf("%d audit entries for 2 forwards", audits)
		}
		// An admin signed in as tina forwards nothing in her name
		w.owner.do("POST", "/api/impersonation/start", map[string]string{"user_id": w.tinaID, "reason": "support"}).want(t, 200, "sign in as tina")
		if a := w.owner.do("POST", forward, map[string]any{"to": []string{"out@example.com"}}); a.status != 403 || a.code() != "not_while_impersonating" {
			t.Errorf("forward signed in as tina: %d %s", a.status, a.raw)
		}
		w.owner.do("POST", "/api/impersonation/stop", nil).want(t, 200, "stop")
		// At most 20 forwards an hour
		for i := 1; i < 20; i++ {
			w.tina.do("POST", forward, map[string]any{"to": []string{"orders@supplies.example"}}).want(t, 200, "forward within the limit")
		}
		a := w.tina.do("POST", forward, map[string]any{"to": []string{"orders@supplies.example"}})
		if a.status != 429 || a.code() != "fax_forward_limited" || a.header.Get("Retry-After") == "" {
			t.Errorf("the 21st forward: %d %s, Retry-After %q", a.status, a.raw, a.header.Get("Retry-After"))
		}
	})
}

// Fax events reach whoever may read the fax, on the console's events
// socket: the box's readers, fax.edit in its department and fax.view
// there for every box but a person's own (decision P107), and nobody of
// another department.
func TestFaxLiveEventsReachTheBoxsReaders(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		ls := newLiveServer(t, db, map[string]string{"NEOPBX_MEDIA_DIR": t.TempDir(), "NEOPBX_ASTERISK_SPOOL_DIR": t.TempDir()})
		w := newFaxWorld(t, ls.server)
		tinaSock, _ := ls.dial(w.tina)
		veraSock, _ := ls.dial(w.vera)
		benSock, _ := ls.dial(w.ben)
		is := func(box, event string) func(ev map[string]any) bool {
			return func(ev map[string]any) bool {
				f, _ := ev["fax"].(map[string]any)
				return ev["type"] == "fax.changed" && f != nil && f["box_id"] == box && f["event"] == event
			}
		}
		w.ben.sendFax(map[string]string{"box_id": w.benBox, "number": "888"}, faxPNG()).want(t, 201, "ben to sales")
		if waitLiveEvent(t, tinaSock, 3*time.Second, is(w.salesBox, "received")) == nil {
			t.Error("tina, who reads the sales box, got no fax.changed")
		}
		if waitLiveEvent(t, veraSock, 3*time.Second, is(w.salesBox, "received")) == nil {
			t.Error("vera, whose fax.view reaches sales, got no fax.changed")
		}
		assertNoLiveEvent(t, benSock, 500*time.Millisecond, is(w.salesBox, "received"), "ben, of another department")
		// Reading and marking unread tell the box's other readers too
		w.tina.do("POST", "/api/faxes/"+w.salesFax+"/read", nil).want(t, 200, "read")
		if waitLiveEvent(t, veraSock, 3*time.Second, is(w.salesBox, "read")) == nil {
			t.Error("vera got no fax.changed for the read fax")
		}
		w.tina.do("POST", "/api/faxes/"+w.salesFax+"/unread", nil).want(t, 200, "unread")
		if waitLiveEvent(t, veraSock, 3*time.Second, is(w.salesBox, "unread")) == nil {
			t.Error("vera got no fax.changed for the unread fax")
		}
		assertNoLiveEvent(t, benSock, 500*time.Millisecond, is(w.salesBox, "unread"), "ben, of another department")

		// Ben's own box: ben, and fax.edit in his department, but not
		// fax.view, in his department or another one (decision P107: vic
		// sees the main department's box, not ben's; vera sales')
		ls.addUser(w.owner, "vic", defaultDepartment(t, w.owner), "fax_reader")
		vic := ls.login("vic", "vic-password", "192.0.2.207")
		vicSock, _ := ls.dial(vic)
		ownerSock, _ := ls.dial(w.owner)
		w.tina.sendFax(map[string]string{"box_id": w.salesBox, "number": "887"}, faxPNG()).want(t, 201, "tina to ben")
		ev := waitLiveEvent(t, benSock, 3*time.Second, is(w.benBox, "received"))
		if ev == nil {
			t.Fatal("ben got no fax.changed for his own box")
		}
		if waitLiveEvent(t, ownerSock, 3*time.Second, is(w.benBox, "received")) == nil {
			t.Error("the owner, whose fax.edit reaches ben's department, got no fax.changed")
		}
		assertNoLiveEvent(t, vicSock, 500*time.Millisecond, is(w.benBox, "received"), "vic, whose fax.view reaches ben's department but not his own box")
		assertNoLiveEvent(t, veraSock, 500*time.Millisecond, is(w.benBox, "received"), "vera, whose fax.view reaches only sales")
		if a := vic.do("GET", "/api/faxes/"+ev["fax"].(map[string]any)["id"].(string), nil); a.status != 404 {
			t.Errorf("vic reads ben's fax over HTTP: %d", a.status)
		}

		// A team's box: who gets its events is exactly who may read the
		// fax over HTTP, also after a member left the box while the socket
		// stays open
		team := w.owner.do("POST", "/api/fax/boxes", map[string]any{"name": "Team fax", "kind": "shared", "department_id": w.sales,
			"number": "889", "member_ids": []string{w.tinaID}}).want(t, 201, "team box").data()["id"].(string)
		socks := []struct {
			name string
			c    *client
			sock *sock
		}{{"tina", w.tina, tinaSock}, {"vera", w.vera, veraSock}, {"ben", w.ben, benSock}}
		sameAsHTTP := func(step string) {
			t.Helper()
			ev := waitLiveEvent(t, ownerSock, 3*time.Second, is(team, "received"))
			if ev == nil {
				t.Fatalf("%s: the owner got no fax.changed", step)
			}
			id := ev["fax"].(map[string]any)["id"].(string)
			for _, p := range socks {
				reads := p.c.do("GET", "/api/faxes/"+id, nil).status == 200
				got := waitLiveEvent(t, p.sock, 700*time.Millisecond, is(team, "received")) != nil
				if got != reads {
					t.Errorf("%s: %s got the event %v, reads the fax over HTTP %v", step, p.name, got, reads)
				}
			}
		}
		w.ben.sendFax(map[string]string{"box_id": w.benBox, "number": "889"}, faxPNG()).want(t, 201, "ben to the team")
		sameAsHTTP("tina a member")
		w.owner.do("PATCH", "/api/fax/boxes/"+team, map[string]any{"member_ids": []string{}}).want(t, 200, "tina leaves the team box")
		w.ben.sendFax(map[string]string{"box_id": w.benBox, "number": "889"}, faxPNG()).want(t, 201, "ben to the team again")
		sameAsHTTP("tina no longer a member")
	})
}

// mine=true lists only the boxes one reads oneself and their faxes, as
// the web caller's Fax tab shows them, without what fax.view and fax.edit
// reach.
func TestFaxListsOfOnesOwnBoxes(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, map[string]string{"NEOPBX_MEDIA_DIR": t.TempDir(), "NEOPBX_ASTERISK_SPOOL_DIR": t.TempDir()})
		w := newFaxWorld(t, s)
		s.addUser(w.owner, "vic", defaultDepartment(t, w.owner), "fax_reader")
		vic := s.login("vic", "vic-password", "192.0.2.208")
		// Head office is the main department's own box, which vic reads as
		// a member; ben's own box neither fax.view (decision P107) nor
		// mine=true reaches; fax.edit reaches it, but not with mine=true.
		for _, c := range []struct {
			name, path, want string
			who              *client
		}{
			{"vic's boxes, by fax.view", "/api/fax/boxes", "Head office", vic},
			{"vic's own boxes", "/api/fax/boxes?mine=true", "Head office", vic},
			{"tina's own boxes", "/api/fax/boxes?mine=true", "Sales fax, tina", w.tina},
			{"vera's own boxes, as a member of sales", "/api/fax/boxes?mine=true", "Sales fax, vera", w.vera},
			{"the owner's boxes, by fax.edit", "/api/fax/boxes?kind=user", "Ben's fax, tina, vera", w.owner},
			{"the owner's own boxes", "/api/fax/boxes?mine=true", "Head office", w.owner},
		} {
			if got := namesOf(c.who.do("GET", c.path, nil).want(t, 200, c.name).items()); got != c.want {
				t.Errorf("%s: %q, want %q", c.name, got, c.want)
			}
		}
		has := func(items []any, id string) bool {
			for _, it := range items {
				if it.(map[string]any)["id"] == id {
					return true
				}
			}
			return false
		}
		if has(vic.do("GET", "/api/faxes", nil).want(t, 200, "vic's faxes").items(), w.benFax) {
			t.Error("vic's fax.view lists a fax of ben's own box")
		}
		if !has(w.owner.do("GET", "/api/faxes", nil).want(t, 200, "the owner's faxes").items(), w.benFax) {
			t.Error("the owner's fax.edit does not list ben's fax")
		}
		if has(w.owner.do("GET", "/api/faxes?mine=true", nil).want(t, 200, "the owner's own faxes").items(), w.benFax) {
			t.Error("mine=true lists a fax the owner reaches only by fax.edit")
		}
		if items := w.tina.do("GET", "/api/faxes?mine=true&direction=in", nil).want(t, 200, "tina's own faxes").items(); len(items) != 1 {
			t.Errorf("tina's own received faxes: %d", len(items))
		}
		for _, path := range []string{"/api/fax/boxes?mine=yes", "/api/faxes?mine=1"} {
			if a := w.tina.do("GET", path, nil); a.status != 400 || a.code() != "filter_invalid" {
				t.Errorf("%s: %d %s", path, a.status, a.raw)
			}
		}
	})
}
