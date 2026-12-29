package faxprinter

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/fax/document"
)

// testSecret has the form of a printer secret and says what it is
var testSecret = strings.Repeat("fax-test-", 5)

func request(op uint16, operation []Attr, job []Attr, data []byte) []byte {
	groups := []Group{{Tag: tagOperation, Attrs: append([]Attr{aCharset("attributes-charset", "utf-8"), aLang("attributes-natural-language", "en"),
		aURI("printer-uri", "ipp://127.0.0.1/ipp/print"), aName("requesting-user-name", "clara")}, operation...)}}
	if len(job) > 0 {
		groups = append(groups, Group{Tag: tagJob, Attrs: job})
	}
	return Encode(&Message{Major: 2, Code: op, RequestID: 7, Groups: groups, Data: data})
}

type docs struct {
	mu   sync.Mutex
	list []Document
}

func (d *docs) add(x Document) { d.mu.Lock(); d.list = append(d.list, x); d.mu.Unlock() }

func testPrinter(d *docs, maxBytes int64) *Printer {
	return NewPrinter(PrinterOptions{Info: PrinterName, UUID: "urn:uuid:00000000-0000-4000-8000-000000000001", MaxBytes: maxBytes,
		IconURI: func(n int) string { return fmt.Sprintf("http://127.0.0.1:1/icon-%d.png", n) }, OnDocument: d.add})
}

var ctx = RequestContext{PrinterURI: "ipp://127.0.0.1:1/ipp/print", User: "clara", Authorized: true}

func decoded(t *testing.T, b []byte) *Message {
	t.Helper()
	m, err := Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestIPPMessagesRoundTripAndHostileOnesAreRefused(t *testing.T) {
	when := time.Date(2026, 12, 10, 8, 30, 15, 300_000_000, time.UTC)
	m := &Message{Major: 2, Code: 2, RequestID: 42, Groups: []Group{{Tag: tagOperation, Attrs: []Attr{
		aCharset("attributes-charset", "utf-8"), aInt("copies", 1, 2), aBool("last-document", true),
		aRes("printer-resolution", Resolution{X: 300, Y: 300, Units: 3}), aRange("copies-supported", Range{Lower: 1, Upper: 9}), aDate("date", when),
		aCol("media-col", []Attr{aCol("media-size", []Attr{aInt("x-dimension", 21000), aInt("y-dimension", 29700)}), aKw("media-source", "auto")}),
		aNoValue("nothing"),
	}}}, Data: []byte("DOC")}
	back := decoded(t, Encode(m))
	if back.RequestID != 42 || string(back.Data) != "DOC" || !reflect.DeepEqual(back.Groups, m.Groups) {
		t.Fatalf("round trip:\n%#v\n%#v", back.Groups, m.Groups)
	}
	good := request(opGetPrinterAttributes, nil, nil, nil)
	if _, err := Decode(good[:len(good)-3]); !errors.Is(err, ErrParse) {
		t.Errorf("a message that ends early: %v", err)
	}
	deep := aCol("a", []Attr{})
	cur := &deep
	for i := 0; i < 12; i++ {
		next := aCol("m", []Attr{})
		cur.Values[0] = []Attr{next}
		cur = &cur.Values[0].([]Attr)[0]
	}
	if _, err := Decode(Encode(&Message{Major: 2, Code: 11, RequestID: 1, Groups: []Group{{Tag: tagOperation, Attrs: []Attr{deep}}}})); err == nil || !strings.Contains(err.Error(), "deep") {
		t.Errorf("nested too deep: %v", err)
	}
	many := make([]Attr, 5000)
	for i := range many {
		many[i] = aInt(fmt.Sprintf("a%d", i), 1)
	}
	if _, err := Decode(Encode(&Message{Major: 2, Code: 11, RequestID: 1, Groups: []Group{{Tag: tagOperation, Attrs: many}}})); err == nil || !strings.Contains(err.Error(), "too many") {
		t.Errorf("too many attributes: %v", err)
	}
}

func TestThePrinterSaysItIsAnIPPEverywherePrinterOfFaxPages(t *testing.T) {
	a := decoded(t, testPrinter(&docs{}, 1<<20).Handle(request(opGetPrinterAttributes, nil, nil, nil), ctx))
	if a.Code != statusOK {
		t.Fatalf("status 0x%x", a.Code)
	}
	want := map[string][]any{
		"ipp-features-supported":      {"ipp-everywhere"},
		"document-format-supported":   {"application/octet-stream", "image/jpeg", "image/pwg-raster", "image/urf"},
		"media-supported":             {MediaA4, MediaLetter},
		"printer-info":                {"NeoPBX Fax"},
		"media-left-margin-supported": {int32(Margin)},
		"printer-is-accepting-jobs":   {true},
	}
	for n, v := range want {
		if got := a.Find(tagPrinter, n); got == nil || !reflect.DeepEqual(got.Values, v) {
			t.Errorf("%s: %v", n, got)
		}
	}
}

func TestALongJobNameIsCutBetweenCharacters(t *testing.T) {
	p := testPrinter(&docs{}, 1<<20)
	a := decoded(t, p.Handle(request(opCreateJob, []Attr{aName("job-name", strings.Repeat("ü", 200))}, nil, nil), ctx))
	id := toInt32(a.Find(tagJob, "job-id").First())
	got := decoded(t, p.Handle(request(opGetJobAttributes, []Attr{aInt("job-id", id)}, nil, nil), ctx))
	if name := got.Find(tagJob, "job-name").Str(); name != strings.Repeat("ü", 127) {
		t.Errorf("the name is %q", name)
	}
}

func TestAPrintoutReachesTheAppPlainAndCompressed(t *testing.T) {
	d := &docs{}
	p := testPrinter(d, 50<<20)
	doc := pwgRaster([]testPage{framedPage(1, 1, 100, 0)}, "sgray_8")
	a := decoded(t, p.Handle(request(opPrintJob, []Attr{aName("job-name", "Letter.odt"), aMime("document-format", "image/pwg-raster")},
		[]Attr{aKw("media", MediaLetter)}, doc), ctx))
	if a.Code != statusOK {
		t.Fatalf("Print-Job: 0x%x", a.Code)
	}
	var gz bytes.Buffer
	z := gzip.NewWriter(&gz)
	_, _ = z.Write(doc)
	_ = z.Close()
	decoded(t, p.Handle(request(opPrintJob, []Attr{aKw("compression", "gzip")}, nil, gz.Bytes()), ctx))
	created := decoded(t, p.Handle(request(opCreateJob, nil, nil, nil), ctx))
	id := toInt32(created.Find(tagJob, "job-id").First())
	var fl bytes.Buffer
	fw, _ := flate.NewWriter(&fl, 5)
	_, _ = fw.Write(doc)
	_ = fw.Close()
	sent := decoded(t, p.Handle(request(opSendDocument, []Attr{aInt("job-id", id), aBool("last-document", true), aKw("compression", "deflate")}, nil, fl.Bytes()), ctx))
	if sent.Code != statusOK || len(d.list) != 3 {
		t.Fatalf("Send-Document 0x%x, %d documents", sent.Code, len(d.list))
	}
	if d.list[0].Name != "Letter.odt" || d.list[0].Media != MediaLetter || d.list[0].Format != "image/pwg-raster" {
		t.Errorf("the first document: %+v", d.list[0].Name)
	}
	for i, x := range d.list {
		if !bytes.Equal(x.Data, doc) {
			t.Errorf("document %d differs", i+1)
		}
	}
}

func TestThePrinterRefusesJobsWithoutTheSecretAndDocumentsOverTheLimit(t *testing.T) {
	d := &docs{}
	p := testPrinter(d, 1000)
	doc := pwgRaster([]testPage{framedPage(1, 1, 100, 0)}, "sgray_8")
	cases := []struct {
		name string
		req  []byte
		ctx  RequestContext
		want uint16
	}{
		{"no secret", request(opPrintJob, nil, nil, doc), RequestContext{PrinterURI: ctx.PrinterURI, User: "clara"}, statusNotAuthorized},
		{"too large", request(opPrintJob, nil, nil, make([]byte, 5000)), ctx, statusTooLarge},
		{"a gzip that grows past the limit", func() []byte {
			var b bytes.Buffer
			z := gzip.NewWriter(&b)
			_, _ = z.Write(make([]byte, 10<<20))
			_ = z.Close()
			return request(opPrintJob, []Attr{aKw("compression", "gzip")}, nil, b.Bytes())
		}(), ctx, statusTooLarge},
		{"a PDF", request(opPrintJob, []Attr{aMime("document-format", "application/pdf")}, nil, []byte("%PDF-1.7")), ctx, statusFormatNotSupported},
		{"no document", request(opPrintJob, nil, nil, []byte("hello")), ctx, statusFormatError},
	}
	for _, c := range cases {
		if got := decoded(t, p.Handle(c.req, c.ctx)).Code; got != c.want {
			t.Errorf("%s: 0x%x, want 0x%x", c.name, got, c.want)
		}
	}
	if got := decoded(t, p.Handle(request(opGetPrinterAttributes, nil, nil, nil), RequestContext{PrinterURI: ctx.PrinterURI})).Code; got != statusOK {
		t.Errorf("what the printer is, without the secret: 0x%x", got)
	}
	if len(d.list) != 0 {
		t.Errorf("%d documents came through", len(d.list))
	}
}

func TestBadRequestsAreAnsweredAsRFC8011Asks(t *testing.T) {
	p := testPrinter(&docs{}, 1<<20)
	zeroID := request(opGetPrinterAttributes, nil, nil, nil)
	zeroID[4], zeroID[5], zeroID[6], zeroID[7] = 0, 0, 0, 0
	v0 := request(opGetPrinterAttributes, nil, nil, nil)
	v0[0] = 0
	noCharset := Encode(&Message{Major: 2, Code: opGetPrinterAttributes, RequestID: 1, Groups: []Group{{Tag: tagOperation, Attrs: []Attr{aLang("attributes-natural-language", "en")}}}})
	for name, c := range map[string]struct {
		req  []byte
		want uint16
	}{
		"request-id 0": {zeroID, statusBadRequest}, "version 0": {v0, statusVersionNotSupported},
		"no charset": {noCharset, statusBadRequest}, "Print-URI": {request(0x0003, nil, nil, nil), statusOperationNotSupported},
		"nonsense": {[]byte("nonsense!"), statusBadRequest},
	} {
		if got := decoded(t, p.Handle(c.req, ctx)).Code; got != c.want {
			t.Errorf("%s: 0x%x, want 0x%x", name, got, c.want)
		}
	}
}

func TestJobsAreCancelledOnlyWhileOpenAndListedToTheirOwner(t *testing.T) {
	p := testPrinter(&docs{}, 1<<20)
	id := toInt32(decoded(t, p.Handle(request(opCreateJob, nil, nil, nil), ctx)).Find(tagJob, "job-id").First())
	if got := decoded(t, p.Handle(request(opCancelJob, []Attr{aInt("job-id", id)}, nil, nil), ctx)).Code; got != statusOK {
		t.Fatalf("cancel: 0x%x", got)
	}
	if got := decoded(t, p.Handle(request(opCancelJob, []Attr{aInt("job-id", id)}, nil, nil), ctx)).Code; got != statusNotPossible {
		t.Fatalf("cancel again: 0x%x", got)
	}
	mine := decoded(t, p.Handle(request(opGetJobs, []Attr{aKw("which-jobs", "all"), aBool("my-jobs", true)}, nil, nil), ctx))
	if n := len(mine.Groups) - 1; n != 1 {
		t.Fatalf("%d of my jobs", n)
	}
	other := decoded(t, request(opGetJobs, []Attr{aKw("which-jobs", "all"), aBool("my-jobs", true)}, nil, nil))
	other.Groups[0].Attrs[3] = aName("requesting-user-name", "someone")
	if n := len(decoded(t, p.Handle(Encode(other), ctx)).Groups) - 1; n != 0 {
		t.Fatalf("someone sees %d jobs", n)
	}
}

// ---- the loopback server and the app's channel

func startServer(t *testing.T, maxBody int64) (*Server, *Jobs) {
	t.Helper()
	return startServerWithJobs(t, maxBody, NewJobs())
}

func startServerWithJobs(t *testing.T, maxBody int64, jobs *Jobs) (*Server, *Jobs) {
	t.Helper()
	s := &Server{Jobs: jobs, Secret: testSecret, AppToken: "app-token-for-the-tests-0123456789abcdef", User: "clara", MaxBody: maxBody,
		Control: &Control{Manage: false}}
	s.Printer = NewPrinter(PrinterOptions{Info: PrinterName, UUID: "urn:uuid:00000000-0000-4000-8000-000000000001", MaxBytes: maxBody,
		IconURI: func(n int) string { return "http://127.0.0.1/icon.png" }, OnDocument: jobs.Add})
	if _, err := s.Listen(0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s, jobs
}

func post(t *testing.T, s *Server, path string, body []byte, h map[string]string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, fmt.Sprintf("http://127.0.0.1:%d%s", s.Port(), path), bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/ipp")
	for k, v := range h {
		if k == "Host" {
			req.Host = v
		} else {
			req.Header.Set(k, v)
		}
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { res.Body.Close() })
	return res
}

func app(t *testing.T, s *Server, method, path string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(method, fmt.Sprintf("http://127.0.0.1:%d/app%s", s.Port(), path), nil)
	req.Header.Set("Authorization", "Bearer "+s.AppToken)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { res.Body.Close() })
	return res
}

func TestPrintoutListKeepsAcceptanceTimeAcrossSignIn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		started := make(chan struct{})
		resume := make(chan struct{})
		jobs := newJobs(func(doc Document) (*Printout, error) {
			if doc.Name == "first" {
				close(started)
				<-resume
			}
			return Convert(doc)
		})
		data := pwgRaster([]testPage{framedPage(1, 1, 100, 0)}, "sgray_8")
		jobs.Add(Document{Name: "first", Format: "image/pwg-raster", Data: data})
		<-started
		time.Sleep(time.Minute)
		accepted := time.Now()
		jobs.Add(Document{Name: "second", Format: "image/pwg-raster", Data: data})
		time.Sleep(time.Minute)
		signedIn := time.Now()
		close(resume)
		close(jobs.converts)
		synctest.Wait()
		server := &Server{Jobs: jobs, AppToken: testSecret}
		request := httptest.NewRequest(http.MethodGet, "/app/printouts", nil)
		request.Header.Set("Authorization", "Bearer "+server.AppToken)
		response := httptest.NewRecorder()
		server.app(response, request)
		var list []struct {
			Name     string    `json:"name"`
			Received time.Time `json:"received_at"`
		}
		if err := json.NewDecoder(response.Body).Decode(&list); err != nil || len(list) != 2 || list[1].Name != "second" {
			t.Fatalf("printouts: %+v, %v", list, err)
		}
		if got := list[1].Received; !got.Equal(accepted) || !got.Before(signedIn) {
			t.Fatalf("second received_at = %v, accepted %v before sign-in %v", got, accepted, signedIn)
		}
	})
}

func TestPauseReportsConversionsUntilTheyAreListed(t *testing.T) {
	for _, state := range []string{StateKept, StateOff} {
		t.Run(state, func(t *testing.T) {
			resume := make(chan struct{})
			release := sync.OnceFunc(func() { close(resume) })
			defer release()
			server, jobs := startServerWithJobs(t, 10<<20, newJobs(func(doc Document) (*Printout, error) {
				<-resume
				return Convert(doc)
			}))
			server.Control.Setup = &fakeSetup{in: true, mayRemove: state == StateOff}
			server.Control.Manage = true
			server.Control.set(Status{State: StateReady})
			events, done := jobs.Subscribe()
			defer done()
			document := request(opPrintJob, nil, nil, pwgRaster([]testPage{framedPage(1, 1, 100, 0)}, "sgray_8"))
			for range 2 {
				response := post(t, server, "/ipp/print/"+testSecret, document, nil)
				body, err := io.ReadAll(response.Body)
				if err != nil || response.StatusCode != 200 || decoded(t, body).Code != statusOK {
					t.Fatal("document was not accepted")
				}
			}
			response := post(t, server, "/app/printer", fmt.Appendf(nil, `{"want":false,"keep":%t}`, state == StateKept), map[string]string{"Authorization": "Bearer " + server.AppToken})
			var status struct {
				State   string
				Pending int
			}
			if err := json.NewDecoder(response.Body).Decode(&status); err != nil || status.State != state || status.Pending != 2 {
				t.Fatalf("pause: %+v, %v", status, err)
			}
			check := func(pending string, listed int) {
				t.Helper()
				reply := app(t, server, http.MethodGet, "/printouts")
				var list []printoutView
				if err := json.NewDecoder(reply.Body).Decode(&list); err != nil || len(list) != listed || reply.Header.Get("X-NeoPBX-Pending") != pending {
					t.Fatalf("pending %q, list %+v, %v", reply.Header.Get("X-NeoPBX-Pending"), list, err)
				}
			}
			check("2", 0)
			jobs.pause(false, false)
			release()
			for range 2 {
				select {
				case <-events:
				case <-time.After(5 * time.Second):
					t.Fatal("no printout")
				}
			}
			check("0", 2)
			for _, printout := range jobs.List() {
				if printout.Delivery == nil || !printout.Delivery.OfferOnly {
					t.Error("an earlier conversion looks fresh after resuming")
				}
			}
		})
	}
}

func TestQuitCountsAnIncomingBodyAndResumeLeavesPrinterInstalled(t *testing.T) {
	server, jobs := startServer(t, 10<<20)
	setup := &fakeSetup{in: true, mayRemove: true}
	server.Control.Setup, server.Control.Manage = setup, true
	server.Control.set(Status{State: StateReady})
	path := "/ipp/print/" + testSecret
	document := request(opPrintJob, nil, nil, pwgRaster([]testPage{framedPage(1, 1, 100, 0)}, "sgray_8"))
	reader, writer := io.Pipe()
	defer writer.Close()
	req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("http://127.0.0.1:%d%s", server.Port(), path), reader)
	req.Header.Set("Content-Type", "application/ipp")
	answer := httptest.NewRecorder()
	finished := make(chan struct{})
	go func() { server.ServeHTTP(answer, req); reader.Close(); close(finished) }()
	if _, err := writer.Write(document[:5]); err != nil {
		t.Fatal(err)
	}
	quit := func(action string, pending, listed int) {
		t.Helper()
		response := post(t, server, "/app/quit", fmt.Appendf(nil, `{"action":%q}`, action), map[string]string{"Authorization": "Bearer " + server.AppToken})
		var counts struct{ Pending, Listed int }
		if err := json.NewDecoder(response.Body).Decode(&counts); err != nil || counts.Pending != pending || counts.Listed != listed || !setup.in {
			t.Fatalf("%s: %+v, installed %t, %v", action, counts, setup.in, err)
		}
	}
	quit("pause", 1, 0)
	if got := post(t, server, path, document, nil).StatusCode; got != 503 {
		t.Fatalf("new request during quit: %d", got)
	}
	events, done := jobs.Subscribe()
	defer done()
	if _, err := writer.Write(document[5:]); err != nil {
		t.Fatal(err)
	}
	writer.Close()
	<-finished
	select {
	case <-events:
	case <-time.After(5 * time.Second):
		t.Fatal("accepted document lost")
	}
	quit("resume", 0, 1)
	if got := post(t, server, path, document, nil).StatusCode; got != 200 {
		t.Fatalf("new request after cancellation: %d", got)
	}
}

func TestPauseMarksListedPrintoutsWithoutAClientRead(t *testing.T) {
	for _, state := range []string{StateKept, StateOff} {
		t.Run(state, func(t *testing.T) {
			server, jobs := startServer(t, 10<<20)
			server.Control.Setup = &fakeSetup{in: true, mayRemove: state == StateOff}
			server.Control.Manage = true
			server.Control.set(Status{State: StateReady})
			const queued = "2026-12-10T11:00:00Z"
			original := &Printout{ID: "listed", Delivery: &Delivery{QueuedAt: queued}}
			jobs.put(original)
			jobs.put(&Printout{ID: "unmarked"})
			apply := func(body, expected string) {
				t.Helper()
				reply := post(t, server, "/app/printer", []byte(body), map[string]string{"Authorization": "Bearer " + server.AppToken})
				var status Status
				if err := json.NewDecoder(reply.Body).Decode(&status); err != nil || status.State != expected {
					t.Fatalf("apply: %+v, %v", status, err)
				}
			}
			apply(fmt.Sprintf(`{"want":false,"keep":%t}`, state == StateKept), state)
			apply(`{"want":true}`, StateReady)
			list := jobs.List()
			if len(list) != 2 || list[0].Delivery == nil || !list[0].Delivery.OfferOnly || list[0].Delivery.QueuedAt != queued || list[1].Delivery == nil || !list[1].Delivery.OfferOnly {
				t.Fatal("an earlier page was lost or looks fresh after sign-in")
			}
			if original.Delivery.OfferOnly {
				t.Error("pause mutated an earlier snapshot")
			}
		})
	}
}

func TestEOFWaitsForADecisionOnAcceptedWork(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		resume := make(chan struct{})
		jobs := newJobs(func(doc Document) (*Printout, error) { <-resume; return Convert(doc) })
		defer close(jobs.converts)
		jobs.Add(Document{Format: "image/pwg-raster", Data: pwgRaster([]testPage{framedPage(1, 1, 100, 0)}, "sgray_8")})
		jobs.quit("pause")
		ended := false
		go func() { jobs.WaitForDecision(); ended = true }()
		synctest.Wait()
		if ended {
			t.Error("exited during conversion")
		}
		close(resume)
		synctest.Wait()
		if ended || len(jobs.List()) != 1 {
			t.Error("exited with a held page")
		}
		jobs.quit("discard")
		synctest.Wait()
		if !ended {
			t.Error("still running after discard")
		}
	})
}

func TestTheServerListensOnLoopbackAndTakesPrintoutsOnlyWithTheSecret(t *testing.T) {
	s, jobs := startServer(t, 10<<20)
	addr := s.ln.Addr().(*net.TCPAddr)
	if !addr.IP.IsLoopback() {
		t.Fatalf("listens on %v", addr)
	}
	ev, done := jobs.Subscribe()
	defer done()
	doc := request(opPrintJob, []Attr{aName("job-name", "Offer")}, nil, pwgRaster([]testPage{framedPage(8.27, 11.69, 100, 0)}, "sgray_8"))
	if res := post(t, s, "/ipp/print/"+testSecret, doc, nil); res.StatusCode != 200 {
		t.Fatalf("with the secret in the path: %d", res.StatusCode)
	}
	basic := "Basic " + base64.StdEncoding.EncodeToString([]byte("fax:"+testSecret))
	if res := post(t, s, "/ipp/print", doc, map[string]string{"Authorization": basic}); res.StatusCode != 200 {
		t.Fatalf("with the secret as the password: %d", res.StatusCode)
	}
	res := post(t, s, "/ipp/print", doc, nil)
	if res.StatusCode != 401 || !strings.HasPrefix(res.Header.Get("WWW-Authenticate"), "Basic") {
		t.Fatalf("without the secret: %d %q", res.StatusCode, res.Header.Get("WWW-Authenticate"))
	}
	wrong := "Basic " + base64.StdEncoding.EncodeToString([]byte("fax:wrong"))
	if res := post(t, s, "/ipp/print", doc, map[string]string{"Authorization": wrong}); res.StatusCode != 401 {
		t.Fatalf("a wrong password: %d", res.StatusCode)
	}
	if res := post(t, s, "/ipp/print/"+testSecret[:len(testSecret)-1]+"x", doc, nil); res.StatusCode != 404 {
		t.Fatalf("a wrong secret in the path: %d", res.StatusCode)
	}
	if res := post(t, s, "/ipp/print/"+testSecret, request(opGetPrinterAttributes, nil, nil, nil), map[string]string{"Host": "evil.example"}); res.StatusCode != 400 {
		t.Fatalf("another host name: %d", res.StatusCode)
	}
	for i := 0; i < 2; i++ {
		select {
		case e := <-ev:
			if e.Type != "printouts" {
				t.Fatalf("event %+v", e)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("no printout")
		}
	}
	if n := len(jobs.List()); n != 2 {
		t.Fatalf("%d printouts", n)
	}
}

func TestFailedSetupDoesNotReplaceTheSavedQueueSecret(t *testing.T) {
	queues, socket := startCUPSD(t)
	queues.queues["NeoPBX_Fax"] = map[string]string{"requesting-user-name-allowed": "clara", "device-uri": "ipp://fax:" + testSecret + "@127.0.0.1:23456/ipp/print", "job-hold-until-default": "indefinite"}
	delete(queues.admins, "clara")
	server, _ := startServer(t, 10<<20)
	server.SetSecret("")
	server.takeSecretChange()
	control := server.Control
	control.Manage = true
	control.Setup = adminsOf(queues, socket)
	control.Reg = Registration{User: "clara", Port: 23456, Queue: "NeoPBX_Fax"}
	control.Fresh = NewSecret
	control.SetSecret = server.SetSecret
	apply := func(want bool, state string, changed bool) {
		t.Helper()
		body := []byte(fmt.Sprintf(`{"want":%t}`, want))
		response := post(t, server, "/app/printer", body, map[string]string{"Authorization": "Bearer " + server.AppToken})
		var answer struct {
			State         string
			Secret        string
			SecretChanged bool `json:"secret_changed"`
		}
		if err := json.NewDecoder(response.Body).Decode(&answer); err != nil {
			t.Fatal(err)
		}
		if answer.State != state || answer.SecretChanged != changed || (answer.Secret != "") != (changed && want) {
			t.Fatalf("got %s, secret_changed=%t, has secret=%t", answer.State, answer.SecretChanged, answer.Secret != "")
		}
		if changed && (answer.Secret != server.secret() || answer.Secret != control.Reg.Secret) {
			t.Fatal("the printer and the app have different secrets")
		}
	}
	apply(true, StateNeedsAdmin, false)
	apply(true, StateNeedsAdmin, false)
	queues.mu.Lock()
	queues.admins["clara"] = true
	queues.mu.Unlock()
	apply(true, StateReady, true)
	apply(true, StateReady, false)
	apply(false, StateOff, true)
}

func TestUnavailableCUPSPreservesRegistrationUntilRemoval(t *testing.T) {
	for _, keep := range []bool{true, false} {
		t.Run(fmt.Sprintf("keep=%t", keep), func(t *testing.T) {
			queues, socket := startCUPSD(t)
			queues.queues["NeoPBX_Fax"] = map[string]string{"requesting-user-name-allowed": "clara", "job-hold-until-default": "indefinite"}
			server, _ := startServer(t, 10<<20)
			registered := true
			cups := adminsOf(queues, "")
			cups.Dir = t.TempDir()
			t.Setenv("CUPS_SERVER", filepath.Join(cups.Dir, "missing.sock"))
			server.Control.Setup = cups
			server.Control.Manage = true
			server.Control.Reg = Registration{User: "clara", Port: 23456, Queue: "NeoPBX_Fax", Secret: testSecret}
			server.Control.OnRegistered = func(in bool, _ string) error { registered = in; return nil }
			server.Control.SetSecret = server.SetSecret
			remove := func(want string, changed bool) {
				t.Helper()
				body := []byte(fmt.Sprintf(`{"want":false,"admin":%t,"keep":%t}`, !keep, keep))
				response := post(t, server, "/app/printer", body, map[string]string{"Authorization": "Bearer " + server.AppToken})
				var reply struct {
					State         string
					SecretChanged bool `json:"secret_changed"`
					Waiting       *Waiting
				}
				if err := json.NewDecoder(response.Body).Decode(&reply); err != nil || reply.State != want || reply.SecretChanged != changed || registered != !changed || (server.secret() == testSecret) != !changed {
					t.Fatalf("removal: %+v, registered=%t, want %s, changed=%t", reply, registered, want, changed)
				}
				if !changed && reply.Waiting != nil {
					t.Fatal("an unavailable queue reported a known count")
				}
			}
			remove(StateStuck, false)
			t.Setenv("CUPS_SERVER", socket)
			remove(StateOff, true)
		})
	}
}

func TestPrinterReportsEmptyAndWaitingQueuesOnReturnFromKept(t *testing.T) {
	queues, socket := startCUPSD(t)
	delete(queues.admins, "clara")
	queues.queues["NeoPBX_Fax"] = map[string]string{"requesting-user-name-allowed": "clara", "device-uri": "ipp://127.0.0.1:23456/ipp/print", "job-hold-until-default": "indefinite"}
	server, _ := startServer(t, 10<<20)
	server.Control.Setup = adminsOf(queues, socket)
	server.Control.Manage = true
	server.Control.Reg = Registration{User: "clara", Port: 23456, Queue: "NeoPBX_Fax", Secret: testSecret}
	for _, count := range []int{0, 2} {
		// Signing out counts the queue too (a queue with prints waiting stays): before the hook below
		queues.mu.Lock()
		queues.before = nil
		queues.mu.Unlock()
		if status := server.Control.Leave(false); status.State != StateKept {
			t.Fatal(status)
		}
		queues.mu.Lock()
		queues.jobs = map[string][]int32{"NeoPBX_Fax": []int32{1796900000, 1796800000}[:count]}
		queues.before = func(operation uint16) int {
			if operation == opGetJobs && server.Control.Status().State != StateKept {
				t.Error("counted after accepting deliveries")
			}
			return 0
		}
		queues.mu.Unlock()
		response := post(t, server, "/app/printer", []byte(`{"want":true}`), map[string]string{"Authorization": "Bearer " + server.AppToken})
		var reply struct {
			State   string
			Waiting *struct {
				Count *int
				Since string
			}
		}
		if err := json.NewDecoder(response.Body).Decode(&reply); err != nil || reply.State != StateReady || reply.Waiting == nil || reply.Waiting.Count == nil || *reply.Waiting.Count != count {
			t.Fatalf("missing queue count %d on resume: %+v", count, reply)
		}
		if count > 0 && reply.Waiting.Since != "2026-12-09T07:06:40.000Z" {
			t.Fatalf("oldest job: %s", reply.Waiting.Since)
		}
	}
}

func TestActivationCountsAfterQueueChecksAndBeforeDelivery(t *testing.T) {
	for _, previous := range []string{StateOff, StateKept, StateStuck, StateNoSpooler} {
		t.Run(previous, func(t *testing.T) {
			queues, socket := startCUPSD(t)
			queues.queues["NeoPBX_Fax"] = map[string]string{"requesting-user-name-allowed": "clara", "device-uri": "ipp://127.0.0.1:23456/ipp/print", "job-hold-until-default": "indefinite"}
			server, _ := startServer(t, 10<<20)
			server.Control.Setup = adminsOf(queues, socket)
			server.Control.Manage = true
			server.Control.Reg = Registration{User: "clara", Port: 23456, Queue: "NeoPBX_Fax", Secret: testSecret}
			server.Control.set(Status{State: previous})
			counting := make(chan struct{})
			resume := make(chan struct{})
			var once sync.Once
			lookups := 0
			queues.before = func(operation uint16) int {
				if operation == cupsGetPrinters {
					lookups++
					if lookups == 3 {
						queues.jobs = map[string][]int32{"NeoPBX_Fax": {1796800000}}
					}
				}
				if operation == opGetJobs {
					once.Do(func() { close(counting); <-resume })
				}
				return 0
			}
			result := make(chan Status, 1)
			go func() {
				request := httptest.NewRequest(http.MethodPost, "/app/printer", strings.NewReader(`{"want":true}`))
				request.Header.Set("Authorization", "Bearer "+server.AppToken)
				response := httptest.NewRecorder()
				server.app(response, request)
				var reply Status
				if err := json.Unmarshal(response.Body.Bytes(), &reply); err != nil {
					t.Error(err)
				}
				result <- reply
			}()
			select {
			case <-counting:
			case <-time.After(3 * time.Second):
				close(resume)
				t.Fatal("no activation count")
			}
			document := request(opPrintJob, nil, nil, pwgRaster([]testPage{framedPage(1, 1, 100, 0)}, "sgray_8"))
			response := post(t, server, "/ipp/print/"+testSecret, document, nil)
			close(resume)
			if response.StatusCode != http.StatusServiceUnavailable {
				t.Errorf("accepted a job during activation: %d", response.StatusCode)
			}
			reply := <-result
			if reply.State != StateReady || reply.Waiting == nil || reply.Waiting.Count != 1 {
				t.Fatalf("job crossing activation: %s, %+v", reply.State, reply.Waiting)
			}
		})
	}
}

func TestActivationRechecksAJobAttemptedDuringAnEmptyCount(t *testing.T) {
	queues, socket := startCUPSD(t)
	queues.queues["NeoPBX_Fax"] = map[string]string{"requesting-user-name-allowed": "clara", "device-uri": "ipp://127.0.0.1:23456/ipp/print", "job-hold-until-default": "indefinite"}
	server, _ := startServer(t, 10<<20)
	server.Control.Setup = adminsOf(queues, socket)
	server.Control.Manage = true
	server.Control.Reg = Registration{User: "clara", Port: 23456, Queue: "NeoPBX_Fax", Secret: testSecret}
	document := request(opPrintJob, nil, nil, pwgRaster([]testPage{framedPage(1, 1, 100, 0)}, "sgray_8"))
	if response := post(t, server, "/ipp/print/"+testSecret, document, nil); response.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("accepted a job before hello: %d", response.StatusCode)
	}
	counted := make(chan struct{})
	resume := make(chan struct{})
	queues.afterCount = func() {
		queues.afterCount = nil
		queues.jobs = map[string][]int32{"NeoPBX_Fax": {1796800000}}
		close(counted)
		<-resume
	}
	result := make(chan Status, 1)
	go func() { result <- server.Control.Apply(true, false) }()
	select {
	case <-counted:
	case <-time.After(3 * time.Second):
		close(resume)
		t.Fatal("no activation count")
	}
	response := post(t, server, "/ipp/print/"+testSecret, document, nil)
	close(resume)
	reply := <-result
	if response.StatusCode != http.StatusServiceUnavailable || reply.State != StateReady || reply.Waiting == nil || reply.Waiting.Count != 1 {
		t.Fatalf("job crossing an empty count: HTTP %d, %s, %+v", response.StatusCode, reply.State, reply.Waiting)
	}
}

func TestFailedActivationCountStaysUnknown(t *testing.T) {
	queues, socket := startCUPSD(t)
	queues.queues["NeoPBX_Fax"] = map[string]string{"requesting-user-name-allowed": "clara", "device-uri": "ipp://127.0.0.1:23456/ipp/print", "job-hold-until-default": "indefinite"}
	server, _ := startServer(t, 10<<20)
	server.Control.Setup = adminsOf(queues, socket)
	server.Control.Manage = true
	server.Control.Reg = Registration{User: "clara", Port: 23456, Queue: "NeoPBX_Fax", Secret: testSecret}
	server.Control.set(Status{State: StateKept})
	queues.before = func(operation uint16) int {
		if operation == opGetJobs && server.Control.Status().State != StateReady {
			return http.StatusServiceUnavailable
		}
		return 0
	}
	response := post(t, server, "/app/printer", []byte(`{"want":true}`), map[string]string{"Authorization": "Bearer " + server.AppToken})
	var reply Status
	if err := json.NewDecoder(response.Body).Decode(&reply); err != nil || reply.State != StateReady || reply.Waiting != nil {
		t.Fatalf("failed count replaced after activation: %+v, %v", reply.Waiting, err)
	}
}

func TestJobQueuedAcrossActivationWithoutDeliveryAttempt(t *testing.T) {
	for _, initial := range []int32{jobPending, 4} {
		t.Run(map[int32]string{jobPending: "ordinary", 4: "held"}[initial], func(t *testing.T) {
			queues, socket := startCUPSD(t)
			queues.queues["NeoPBX_Fax"] = map[string]string{"requesting-user-name-allowed": "clara", "device-uri": "ipp://127.0.0.1:23456/ipp/print", "job-hold-until-default": "indefinite"}
			server, jobs := startServer(t, 10<<20)
			server.Control.Setup = adminsOf(queues, socket)
			server.Control.Manage = true
			server.Control.Reg = Registration{User: "clara", Port: 23456, Queue: "NeoPBX_Fax", Secret: testSecret}
			server.Control.set(Status{State: StateKept})
			var created int32
			queues.afterCount = func() {
				queues.afterCount = nil
				created = int32(time.Now().Unix())
				queues.jobs = map[string][]int32{"NeoPBX_Fax": {created}}
				queues.states = []int32{initial}
			}
			reply := server.Control.Apply(true, false)
			if reply.State != StateReady || reply.Waiting == nil || reply.Waiting.Count != 0 || server.Control.Waiting().Count != 1 {
				t.Fatal("expected the job to arrive after the empty snapshot")
			}
			queues.mu.Lock()
			queues.states[0] = jobProcessing
			queues.mu.Unlock()
			changes, done := jobs.Subscribe()
			defer done()
			document := request(opPrintJob, nil, nil, pwgRaster([]testPage{framedPage(1, 1, 100, 0)}, "sgray_8"))
			if response := post(t, server, "/ipp/print/"+testSecret, document, nil); response.StatusCode != http.StatusOK {
				t.Fatal(response.StatusCode)
			}
			select {
			case <-changes:
			case <-time.After(5 * time.Second):
				t.Fatal("no printout")
			}
			var list []struct {
				OfferOnly bool   `json:"offer_only"`
				QueuedAt  string `json:"queued_at"`
			}
			if err := json.NewDecoder(app(t, server, http.MethodGet, "/printouts").Body).Decode(&list); err != nil || len(list) != 1 || !list[0].OfferOnly || list[0].QueuedAt != time.Unix(int64(created), 0).UTC().Format("2006-01-02T15:04:05.000Z") {
				t.Errorf("job missed by the count: %+v, %v", list, err)
			}
		})
	}
}

func TestWaitingJobIDSurvivesClockRollback(t *testing.T) {
	for _, snapshot := range []string{"hello", "activation", "later", "delivery"} {
		t.Run(snapshot, func(t *testing.T) {
			queues, socket := startCUPSD(t)
			queues.queues["NeoPBX_Fax"] = map[string]string{"requesting-user-name-allowed": "clara", "device-uri": "ipp://127.0.0.1:23456/ipp/print", "job-hold-until-default": "indefinite"}
			now := time.Unix(1796800000, 0)
			control := Control{Manage: true, Setup: adminsOf(queues, socket), clock: func() time.Time { return now },
				Reg: Registration{User: "clara", Port: 23456, Queue: "NeoPBX_Fax", Secret: testSecret}}
			setJob := func(id, state int32) {
				queues.mu.Lock()
				defer queues.mu.Unlock()
				queues.jobs = map[string][]int32{"NeoPBX_Fax": {1796800002}}
				queues.states, queues.jobIDs = []int32{state}, []int32{id}
			}
			if snapshot == "hello" || snapshot == "activation" {
				setJob(71, 4)
			}
			if snapshot == "hello" {
				if waiting := control.Waiting(); waiting == nil || waiting.Count != 1 {
					t.Fatal(waiting)
				}
				queues.mu.Lock()
				queues.jobs = nil
				queues.mu.Unlock()
			}
			if status := control.Apply(true, false); status.State != StateReady {
				t.Fatal(status)
			}
			if snapshot == "later" {
				setJob(71, 4)
				control.Waiting()
			}
			if snapshot == "delivery" {
				setJob(71, jobProcessing)
				if !control.delivery().OfferOnly {
					t.Fatal("future job treated as fresh")
				}
			}
			now = now.Add(3 * time.Second)
			setJob(72, jobProcessing)
			if got := control.delivery(); got.OfferOnly {
				t.Fatalf("fresh job: %+v", got)
			}
			setJob(71, jobProcessing)
			if got := control.delivery(); !got.OfferOnly || got.QueuedAt == "" {
				t.Fatalf("held job: %+v", got)
			}
		})
	}
}

func TestAgentOffersJobsCreatedWhileTheAppWasAway(t *testing.T) {
	queues, socket := startCUPSD(t)
	queues.queues["NeoPBX_Fax"] = map[string]string{"requesting-user-name-allowed": "clara", "device-uri": "ipp://127.0.0.1:23456/ipp/print", "job-hold-until-default": "indefinite"}
	server, _ := startServer(t, 10<<20)
	server.Background = true
	server.Control.Setup = adminsOf(queues, socket)
	server.Control.Manage = true
	server.Control.Reg = Registration{User: "clara", Port: 23456, Queue: "NeoPBX_Fax", Secret: testSecret}
	server.Control.set(Status{State: StateReady})
	server.Control.activatedAt = time.Now().Add(-time.Hour)
	queues.jobs = map[string][]int32{"NeoPBX_Fax": {int32(time.Now().Add(-time.Minute).Unix())}}
	queues.states = []int32{jobProcessing}
	response := post(t, server, "/app/printer", []byte(`{"want":true}`), map[string]string{"Authorization": "Bearer " + server.AppToken})
	var status Status
	if err := json.NewDecoder(response.Body).Decode(&status); err != nil || status.State != StateReady {
		t.Fatalf("resume: %+v, %v", status, err)
	}
	if delivery := server.Control.delivery(); delivery == nil || !delivery.OfferOnly || delivery.QueuedAt == "" {
		t.Fatalf("waiting job on reconnect: %+v", delivery)
	}
}

// CUPS gives a job number out again (#1651): a new job under the number of
// one taken as waiting is fresh, and the program keeps only so many numbers
// in mind.
func TestAReusedJobNumberIsANewJob(t *testing.T) {
	queues, socket := startCUPSD(t)
	queues.queues["NeoPBX_Fax"] = map[string]string{"requesting-user-name-allowed": "clara", "device-uri": "ipp://127.0.0.1:23456/ipp/print", "job-hold-until-default": "indefinite"}
	now := time.Unix(1796800010, 0)
	control := Control{Manage: true, Setup: adminsOf(queues, socket), clock: func() time.Time { return now },
		Reg: Registration{User: "clara", Port: 23456, Queue: "NeoPBX_Fax", Secret: testSecret}}
	setJob := func(id, created, state int32) {
		queues.mu.Lock()
		defer queues.mu.Unlock()
		queues.jobs = map[string][]int32{"NeoPBX_Fax": {created}}
		queues.states, queues.jobIDs = []int32{state}, []int32{id}
	}
	// Job 71 waits, held, while the printer is not ready: it is one to offer
	setJob(71, 1796800000, 4) // held
	control.Waiting()
	if status := control.Apply(true, false); status.State != StateReady {
		t.Fatal(status)
	}
	// It went; CUPS's queue is empty, and a new print gets the number 71 again
	queues.mu.Lock()
	queues.jobs = nil
	queues.mu.Unlock()
	control.Waiting()
	now = now.Add(5 * time.Second)
	setJob(71, 1796800012, jobProcessing)
	if got := control.delivery(); got.OfferOnly {
		t.Fatalf("the new job 71 is offered as the old one: %+v", got)
	}
	// The old job itself, held all along, is still one to offer
	setJob(71, 1796800000, jobProcessing)
	if got := control.delivery(); !got.OfferOnly {
		t.Fatalf("the old job 71 opens: %+v", got)
	}
	for id := int32(1000); id < 1000+3*offerMax; id++ {
		control.markOffer(id, 1796800000+id)
	}
	if n := len(control.offerIDs); n > offerMax {
		t.Fatalf("%d job numbers kept", n)
	}
	if _, kept := control.offerIDs[1000+3*offerMax-1]; !kept {
		t.Fatal("the newest note went")
	}
}

func TestWaitingDeliverySurvivesAJobArrivingOutOfOrder(t *testing.T) {
	queues, socket := startCUPSD(t)
	queues.queues["NeoPBX_Fax"] = map[string]string{"requesting-user-name-allowed": "clara", "device-uri": "ipp://127.0.0.1:23456/ipp/print", "job-hold-until-default": "indefinite"}
	queues.jobs = map[string][]int32{"NeoPBX_Fax": {1796800000}}
	server, jobs := startServer(t, 10<<20)
	now := time.Unix(1796800010, 0)
	server.Control.clock = func() time.Time { return now }
	server.Control.Setup = adminsOf(queues, socket)
	server.Control.Manage = true
	server.Control.Reg = Registration{User: "clara", Port: 23456, Queue: "NeoPBX_Fax", Secret: testSecret}
	if got := server.Control.Apply(true, false); got.State != StateReady {
		t.Fatal(got.State)
	}
	changes, done := jobs.Subscribe()
	defer done()
	now = now.Add(5 * time.Second)
	fresh := int32(now.Unix() - 1)
	for index, delivery := range []struct {
		times, states []int32
		offer         bool
	}{
		{[]int32{1796800000, fresh}, []int32{4, jobProcessing}, false},
		{[]int32{1796800000}, []int32{jobProcessing}, true},
		{[]int32{fresh}, []int32{jobProcessing}, false},
		{[]int32{fresh + 10}, []int32{jobProcessing}, true},
		{[]int32{0}, []int32{jobProcessing}, true},
		{[]int32{fresh}, []int32{jobPending}, true},
		{[]int32{fresh, fresh}, []int32{jobProcessing, jobProcessing}, true},
		{nil, nil, true},
	} {
		queues.mu.Lock()
		queues.jobs["NeoPBX_Fax"] = delivery.times
		queues.jobIDs = nil
		if len(delivery.times) == 1 && delivery.times[0] != 1796800000 {
			queues.jobIDs = []int32{int32(index + 2)}
		}
		queues.states = delivery.states
		queues.mu.Unlock()
		document := request(opPrintJob, nil, nil, pwgRaster([]testPage{framedPage(1, 1, 100, 0)}, "sgray_8"))
		if response := post(t, server, "/ipp/print/"+testSecret, document, nil); response.StatusCode != http.StatusOK {
			t.Fatal(response.StatusCode)
		}
		select {
		case <-changes:
		case <-time.After(5 * time.Second):
			t.Fatal("no printout")
		}
		var list []struct {
			OfferOnly *bool `json:"offer_only"`
		}
		if err := json.NewDecoder(app(t, server, http.MethodGet, "/printouts").Body).Decode(&list); err != nil || len(list) != index+1 || list[index].OfferOnly == nil || *list[index].OfferOnly != delivery.offer {
			t.Errorf("delivery %d: %+v, %v", index, list, err)
		}
	}
}

func (jobs *Jobs) put(printout *Printout) {
	jobs.mu.Lock()
	defer jobs.mu.Unlock()
	jobs.putLocked(printout)
}

func TestKeptQueueWaitsWhileTheAppStillHoldsPrintouts(t *testing.T) {
	server, _ := startServer(t, 10<<20)
	held, err := Convert(Document{Name: "Held", Format: "image/pwg-raster", Data: pwgRaster([]testPage{framedPage(8.27, 11.69, 100, 1)}, "sgray_8")})
	if err != nil {
		t.Fatal(err)
	}
	server.Jobs.put(held)
	server.Control.Setup = &fakeSetup{in: true}
	server.Control.Manage = true
	if status := server.Control.Leave(false); status.State != StateKept {
		t.Fatal(status)
	}
	path := "/ipp/print/" + testSecret
	document := request(opPrintJob, nil, nil, pwgRaster([]testPage{framedPage(1, 1, 100, 0)}, "sgray_8"))
	if response := post(t, server, path, document, nil); response.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("signed out: got %d instead of asking the spooler to retry", response.StatusCode)
	}
	var list []printoutView
	if err := json.NewDecoder(app(t, server, http.MethodGet, "/printouts").Body).Decode(&list); err != nil || len(list) != 1 || list[0].ID != held.ID || list[0].Pages != 1 {
		t.Fatalf("held printouts: %+v", list)
	}
	if data, err := io.ReadAll(app(t, server, http.MethodGet, "/printouts/"+held.ID+"/fax.tif").Body); err != nil || len(data) == 0 || !bytes.Equal(data, held.tiff) {
		t.Fatal("the held page changed at sign-out")
	}
	server.Control.Apply(true, false)
	if response := post(t, server, path, document, nil); response.StatusCode != http.StatusOK {
		t.Fatalf("signed back in: %d", response.StatusCode)
	}
}

func TestTheAppsChannelNeedsItsTokenAndHandsOutPagesTIFFJoinAndDelete(t *testing.T) {
	s, jobs := startServer(t, 10<<20)
	for _, n := range []int{0, 1} {
		p, err := Convert(Document{Name: fmt.Sprintf("Doc %d", n), Format: "image/pwg-raster", Data: pwgRaster([]testPage{framedPage(8.27, 11.69, 100, n)}, "sgray_8")})
		if err != nil {
			t.Fatal(err)
		}
		jobs.put(p)
	}
	req, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/app/printouts", s.Port()), nil)
	if res, _ := http.DefaultClient.Do(req); res.StatusCode != 401 {
		t.Fatalf("without the token: %d", res.StatusCode)
	}
	var list []printoutView
	_ = json.NewDecoder(app(t, s, "GET", "/printouts").Body).Decode(&list)
	if len(list) != 2 || list[0].Pages != 1 || list[0].Bytes == 0 {
		t.Fatalf("printouts %+v", list)
	}
	if res := app(t, s, "GET", "/printouts/"+list[0].ID+"/pages/1.png"); res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("a page: %d", res.StatusCode)
	}
	tif, _ := io.ReadAll(app(t, s, "GET", "/printouts/"+list[0].ID+"/fax.tif").Body)
	if !bytes.HasPrefix(tif, []byte("II*\x00")) || len(tif) != list[0].Bytes {
		t.Fatalf("the TIFF: %d bytes, %d listed", len(tif), list[0].Bytes)
	}
	if res := app(t, s, "POST", "/printouts/"+list[0].ID+"/join?max_pages=1"); res.StatusCode != 409 {
		t.Fatalf("a join past the limit: %d", res.StatusCode)
	}
	if res := app(t, s, "POST", "/printouts/"+list[0].ID+"/join?max_pages=50"); res.StatusCode != 200 {
		t.Fatalf("a join: %d", res.StatusCode)
	}
	if got := jobs.List(); len(got) != 1 || len(got[0].Pages) != 2 {
		t.Fatalf("after the join: %d printouts", len(got))
	}
	if res := app(t, s, "DELETE", "/printouts/"+list[0].ID); res.StatusCode != 204 || len(jobs.List()) != 0 {
		t.Fatalf("delete: %d", res.StatusCode)
	}
}

func TestTooManyWaitingPagesAreRefused(t *testing.T) {
	jobs := NewJobs()
	ev, done := jobs.Subscribe()
	defer done()
	jobs.put(&Printout{ID: "a", Pages: make([]*document.Page, MaxWaitingPages-1)})
	<-ev
	jobs.put(&Printout{ID: "b", Pages: make([]*document.Page, 2)})
	if e := <-ev; e.Type != "refused" || e.Reason != "full" {
		t.Fatalf("event %+v", e)
	}
	if len(jobs.List()) != 1 {
		t.Fatal("the second printout was taken")
	}
}

// ---- the printer's own settings

func TestTheStateIsTheAccountsOnlyAndBrokenPartsAreReplaced(t *testing.T) {
	dir := t.TempDir()
	first, err := LoadState(dir)
	if err != nil {
		t.Fatal(err)
	}
	// The secret comes only when the printer goes into the system (Control.Fresh)
	if first.Port < portLow || first.Port >= portHigh || !uuidRE.MatchString(first.UUID) {
		t.Fatalf("%+v", first)
	}
	if again, _ := LoadState(dir); again != first {
		t.Fatal("the state changed")
	}
	if runtime.GOOS != "windows" {
		if fi, _ := os.Stat(filepath.Join(dir, "state.json")); fi.Mode().Perm() != 0o600 {
			t.Fatalf("mode %v", fi.Mode().Perm())
		}
	}
	// A secret from an earlier version is not kept: the app holds it now
	_ = os.WriteFile(filepath.Join(dir, "state.json"), []byte(`{"secret":"`+testSecret+`","port":80,"uuid":"`+first.UUID+`"}`), 0o600)
	fixed, _ := LoadState(dir)
	if raw, _ := os.ReadFile(filepath.Join(dir, "state.json")); bytes.Contains(raw, []byte(testSecret)) || fixed.Port == 80 || fixed.UUID != first.UUID {
		t.Fatalf("%+v", fixed)
	}
}

// Uninstalling forgets the secret and a waiting Windows printout, and
// leaves the rest of the folder alone.
func TestForgettingThePrinterTakesItsSecretAndSpool(t *testing.T) {
	dir := t.TempDir()
	if HasState(dir) {
		t.Fatal("a state before the printer ran")
	}
	if _, err := LoadState(dir); err != nil {
		t.Fatal(err)
	}
	spool := SpoolFile(dir)
	if err := os.MkdirAll(filepath.Dir(spool), 0o700); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(dir, "other.txt")
	for _, f := range []string{spool, other} {
		if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if !HasState(dir) {
		t.Fatal("no state after the printer ran")
	}
	if err := Forget(dir); err != nil {
		t.Fatal(err)
	}
	if HasState(dir) {
		t.Error("the secret is still there")
	}
	if _, err := os.Stat(filepath.Dir(spool)); !os.IsNotExist(err) {
		t.Errorf("the spool is still there: %v", err)
	}
	if _, err := os.Stat(other); err != nil {
		t.Errorf("another file went too: %v", err)
	}
}

func TestNewSecretsHaveNoCaseToLoseAndNeverShowInTheLog(t *testing.T) {
	s := NewSecret()
	if !SecretOK(s) || s != strings.ToLower(s) || len(s) < 50 {
		t.Fatalf("%q", s)
	}
	if got := redact("printer-uri=ipp://127.0.0.1:1/ipp/print/"+strings.ToUpper(s), s); strings.Contains(strings.ToLower(got), s) {
		t.Fatalf("the secret shows: %s", got)
	}
}

// Running at sign-in (P94): with no app to show a printout, the printer
// takes none. The job is answered busy and stays in the system's queue,
// and the app is opened, once a minute at most; with the app there, the
// printer takes printouts again.
func TestSignInAgentRefusesToQuitWhileHoldingPages(t *testing.T) {
	server, jobs := startServer(t, 10<<20)
	server.Background = true
	quit := make(chan struct{}, 2)
	server.Quit = func() { quit <- struct{}{} }
	jobs.put(&Printout{ID: "held"})
	if got := app(t, server, http.MethodPost, "/agent/quit").StatusCode; got != http.StatusConflict || len(quit) != 0 {
		t.Fatalf("quit with pages: %d", got)
	}
	jobs.Delete("held")
	work := jobs.begin()
	if work == nil {
		t.Fatal("the agent stopped taking jobs after a refused quit")
	}
	if got := app(t, server, http.MethodPost, "/agent/quit").StatusCode; got != http.StatusConflict || len(quit) != 0 {
		t.Fatalf("quit during conversion: %d", got)
	}
	jobs.finish(work, nil, "", "")
	if got := app(t, server, http.MethodPost, "/agent/quit").StatusCode; got != http.StatusNoContent || len(quit) != 1 {
		t.Fatalf("quit after discard: %d", got)
	}
}

func TestWithoutTheAppThePrinterTakesNoPrintoutAndOpensTheApp(t *testing.T) {
	s, jobs := startServer(t, 10<<20)
	s.Background = true
	s.Control.Manage = true
	var mu sync.Mutex
	woken := 0
	s.Wake = func() { mu.Lock(); woken++; mu.Unlock() }
	doc := request(opPrintJob, []Attr{aName("job-name", "Offer")}, nil, pwgRaster([]testPage{framedPage(1, 1, 100, 0)}, "sgray_8"))
	status := func(res *http.Response) uint16 {
		b, _ := io.ReadAll(res.Body)
		m, err := Decode(b)
		if err != nil {
			t.Fatal(err)
		}
		return m.Code
	}
	for range 2 {
		if st := status(post(t, s, "/ipp/print/"+testSecret, doc, nil)); st != statusServerBusy {
			t.Fatalf("no app: 0x%04x", st)
		}
	}
	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	if woken != 1 || len(jobs.List()) != 0 {
		t.Fatalf("woken %d times, %d printouts", woken, len(jobs.List()))
	}
	mu.Unlock()
	// The app follows the events
	s.Control.set(Status{State: StateReady})
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, "GET", fmt.Sprintf("http://127.0.0.1:%d/app/events", s.Port()), nil)
	req.Header.Set("Authorization", "Bearer "+s.AppToken)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if st := status(post(t, s, "/ipp/print/"+testSecret, doc, nil)); st != statusOK {
		t.Fatalf("with the app: 0x%04x", st)
	}
	cancel()
	res.Body.Close()
	for deadline := time.Now().Add(2 * time.Second); s.AppConnected() && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
	}
	if st := status(post(t, s, "/ipp/print/"+testSecret, doc, nil)); st != statusServerBusy {
		t.Fatalf("after the app went: 0x%04x", st)
	}
}

// Any local program can reach the printer's loopback port, another
// account's too: without the queue's secret its print is refused and never
// opens the app.
func TestAPrintWithoutTheSecretNeverOpensTheApp(t *testing.T) {
	s, jobs := startServer(t, 10<<20)
	s.Background = true
	s.Control.Manage = true
	var mu sync.Mutex
	woken := 0
	s.Wake = func() { mu.Lock(); woken++; mu.Unlock() }
	doc := request(opPrintJob, []Attr{aName("job-name", "Stranger")}, nil, pwgRaster([]testPage{framedPage(1, 1, 100, 0)}, "sgray_8"))
	for _, path := range []string{"/ipp/print", "/ipp/print/" + strings.Repeat("x", len(testSecret))} {
		res := post(t, s, path, doc, nil)
		_, _ = io.ReadAll(res.Body)
		res.Body.Close()
	}
	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if woken != 0 || len(jobs.List()) != 0 {
		t.Fatalf("without the secret: woken %d times, %d printouts", woken, len(jobs.List()))
	}
}

// Without an app, CUPS's backend is held at Validate-Job, which it repeats
// every ten seconds while it keeps the job: only with the queue's secret,
// and that request opens the app.
func TestWithoutTheAppValidateJobWaitsForTheApp(t *testing.T) {
	s, _ := startServer(t, 10<<20)
	s.Background = true
	s.Control.Manage = true
	var mu sync.Mutex
	woken := 0
	s.Wake = func() { mu.Lock(); woken++; mu.Unlock() }
	validate := request(opValidateJob, []Attr{aName("job-name", "Offer")}, nil, nil)
	answer := func(res *http.Response) uint16 {
		t.Helper()
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		m, err := Decode(b)
		if err != nil {
			t.Fatalf("HTTP %d: %v", res.StatusCode, err)
		}
		return m.Code
	}
	// Without the secret CUPS is asked for it and nothing opens
	if res := post(t, s, "/ipp/print", validate, nil); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("without the secret: HTTP %d", res.StatusCode)
	}
	if st := answer(post(t, s, "/ipp/print/"+testSecret, validate, nil)); st != statusServerBusy {
		t.Fatalf("no app: 0x%04x", st)
	}
	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	if woken != 1 {
		t.Fatalf("woken %d times", woken)
	}
	mu.Unlock()
	// The app follows the events: the backend goes on to the job
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", fmt.Sprintf("http://127.0.0.1:%d/app/events", s.Port()), nil)
	req.Header.Set("Authorization", "Bearer "+s.AppToken)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	for deadline := time.Now().Add(2 * time.Second); !s.AppConnected() && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
	}
	if st := answer(post(t, s, "/ipp/print", validate, nil)); st != statusOK {
		t.Fatalf("with the app: 0x%04x", st)
	}
}

// Refused requests come from any program of the computer: the log names
// their kind only, never a text the client chose, and a few a minute.
func TestRefusedRequestsLogNoClientTextAndFewAMinute(t *testing.T) {
	s, _ := startServer(t, 10<<20)
	var mu sync.Mutex
	var lines []string
	s.Log = func(line string) { mu.Lock(); lines = append(lines, line); mu.Unlock() }
	agent := "client-" + strings.Repeat("x", 60<<10)
	doc := request(opPrintJob, []Attr{aName("job-name", "Stranger")}, nil, nil)
	for range 20 {
		req, _ := http.NewRequest(http.MethodPost, fmt.Sprintf("http://127.0.0.1:%d/ipp/print", s.Port()), bytes.NewReader(doc))
		req.Header.Set("Content-Type", "application/ipp")
		req.Header.Set("User-Agent", agent)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, res.Body)
		res.Body.Close()
	}
	mu.Lock()
	if len(lines) != refusedPerMinute {
		t.Fatalf("%d refusals logged of 20", len(lines))
	}
	for _, line := range lines {
		if strings.Contains(line, "client-") || len(line) > 200 {
			t.Fatalf("the client's text in the log: %.120q", line)
		}
	}
	// A minute later the next one says how many were left out
	s.refusedMu.Lock()
	s.refusedSince = time.Now().Add(-2 * time.Minute)
	s.refusedMu.Unlock()
	mu.Unlock()
	res := post(t, s, "/ipp/print", doc, nil)
	res.Body.Close()
	mu.Lock()
	defer mu.Unlock()
	if last := lines[len(lines)-1]; !strings.Contains(last, "(and 15 more refused before)") {
		t.Fatalf("the next minute: %q", last)
	}
}

// The uninstaller removes the app: the program at sign-in ends with the
// printouts it holds, and their count is not a loss to report later.
func TestUninstallingEndsTheProgramAtSignInWithItsPrintouts(t *testing.T) {
	dir := t.TempDir()
	server, jobs := startServer(t, 10<<20)
	server.Background = true
	jobs.KeepHeld(dir, nil)
	quit := make(chan struct{}, 2)
	server.Quit = func() { quit <- struct{}{} }
	jobs.put(&Printout{ID: "held"})
	if got := app(t, server, http.MethodPost, "/agent/quit?discard=1").StatusCode; got != http.StatusNoContent || len(quit) != 1 {
		t.Fatalf("quit with discard: %d, quit %d", got, len(quit))
	}
	if lost := TakeLost(dir); lost != 0 {
		t.Fatalf("the discarded printouts count as %d lost", lost)
	}
}

// #1766: a refused request's path, content type and Host header are the
// client's text too: none of them reaches the log, also with --debug.
func TestRefusedRequestsLogNoPathContentTypeOrHost(t *testing.T) {
	for _, debug := range []bool{false, true} {
		s, _ := startServer(t, 10<<20)
		s.Debug = debug
		var mu sync.Mutex
		var lines []string
		s.Log = func(line string) { mu.Lock(); lines = append(lines, line); mu.Unlock() }
		doc := request(opPrintJob, []Attr{aName("job-name", "Stranger")}, nil, nil)
		for _, r := range []struct{ path, contentType, host string }{
			{"/ipp/print/../evil-path-marker", "application/ipp", ""},
			{"/ipp/print", "text/evil-type-marker", ""},
			{"/ipp/print", "application/ipp", "evil-host-marker.example:631"},
		} {
			req, _ := http.NewRequest(http.MethodPost, fmt.Sprintf("http://127.0.0.1:%d%s", s.Port(), r.path), bytes.NewReader(doc))
			req.Header.Set("Content-Type", r.contentType)
			if r.host != "" {
				req.Host = r.host
			}
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			_, _ = io.Copy(io.Discard, res.Body)
			res.Body.Close()
		}
		mu.Lock()
		if len(lines) == 0 {
			t.Fatalf("debug %v: nothing was logged", debug)
		}
		for _, line := range lines {
			if strings.Contains(line, "evil") {
				t.Fatalf("debug %v: the client's text in the log: %q", debug, line)
			}
		}
		mu.Unlock()
	}
}

// #1766: the app's POST /app/lost clears the program's count, so it is said once.
func TestTheLostCountIsClearedOnceTheAppTookIt(t *testing.T) {
	s, _ := startServer(t, 10<<20)
	s.Background = true
	s.Lost.Store(3)
	call := func(method, path string) map[string]any {
		t.Helper()
		req, _ := http.NewRequest(method, fmt.Sprintf("http://127.0.0.1:%d/app%s", s.Port(), path), nil)
		req.Header.Set("Authorization", "Bearer "+s.AppToken)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var v map[string]any
		_ = json.NewDecoder(res.Body).Decode(&v)
		return v
	}
	if got := call(http.MethodGet, "/printer")["lost"]; got != float64(3) {
		t.Fatalf("lost before: %v", got)
	}
	call(http.MethodPost, "/lost")
	if got, ok := call(http.MethodGet, "/printer")["lost"]; ok {
		t.Fatalf("lost after the app took it: %v", got)
	}
}
