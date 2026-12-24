package ipp_test

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/ipp"
	"github.com/neodeskapp/neopbx/neopbx-server/ipp/ipptest"
)

func find(t *testing.T, p *ipptest.Printer) (*ipp.Client, ipp.Info) {
	t.Helper()
	a, info, err := ipp.Find(context.Background(), p.Address(), "", "")
	if err != nil {
		t.Fatal(err)
	}
	return &ipp.Client{Address: a}, info
}

func TestThePrinterIsFoundByItsAddressAlone(t *testing.T) {
	for _, secure := range []bool{false, true} {
		p := ipptest.New(t, secure)
		c, info := find(t, p)
		if a := c.Address; a.Path != "/ipp/print" || a.TLS != secure || (a.Pin != "") != secure {
			t.Errorf("TLS %v: %+v", secure, a)
		}
		if info.Model != "Fernhill LaserPage 20" || info.Format() != ipp.FormatPDF || !info.TwoSided || info.Paper(11.69).Name != ipp.A4.Name {
			t.Errorf("it says %+v", info)
		}
	}
}

func TestOnlyAddressesOfPrintersAreTaken(t *testing.T) {
	for _, bad := range []string{"", "169.254.169.254", "ipp://169.254.169.254/latest", "0.0.0.0", "224.0.0.1", "fe80::1", "fd00:ec2::254", "100.100.100.200", "a b", "file:///etc/passwd",
		"ipp://user:word@printer/", "printer?x=1", "printer:70000", "-printer"} {
		if got, err := ipp.Candidates(bad); err == nil {
			t.Errorf("%q gives %v", bad, got)
		}
	}
	list, err := ipp.Candidates("Printer.example.com")
	if err != nil || list[0].URI() != "ipps://printer.example.com:631/ipp/print" {
		t.Errorf("%v %v", list, err)
	}
	if one, err := ipp.Candidates("ipp://10.0.0.7:8631/printers/office"); err != nil || len(one) != 1 || one[0].URI() != "ipp://10.0.0.7:8631/printers/office" {
		t.Errorf("%v %v", one, err)
	}
}

func TestAnotherCertificateIsRefused(t *testing.T) {
	p := ipptest.New(t, true)
	c, _ := find(t, p)
	if _, err := c.Info(context.Background()); err != nil {
		t.Fatalf("the certificate trusted: %v", err)
	}
	c.Address.Pin = strings.Repeat("0", 64)
	p.Set(func(p *ipptest.Printer) { p.Asked = nil })
	if _, err := c.Info(context.Background()); !errors.Is(err, ipp.ErrCertificateChanged) {
		t.Errorf("another certificate: %v", err)
	}
	if len(p.Asked) != 0 {
		t.Error("the printer got a request before its certificate was checked")
	}
}

func TestHostileAnswers(t *testing.T) {
	var elsewhere bool
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { elsewhere = true }))
	defer other.Close()
	for name, tc := range map[string]struct {
		answer func(w http.ResponseWriter, r *http.Request)
		want   error
	}{
		"huge":     {func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(bytes.Repeat([]byte{2}, 5<<20)) }, ipp.ErrNotPrinter},
		"web page": {func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html>hello</html>")) }, ipp.ErrNotPrinter},
		"redirect": {func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, other.URL, http.StatusFound)
		}, ipp.ErrNotPrinter},
		"slow":  {func(_ http.ResponseWriter, r *http.Request) { time.Sleep(400 * time.Millisecond) }, ipp.ErrUnreachable},
		"login": {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnauthorized) }, ipp.ErrLogin},
	} {
		t.Run(name, func(t *testing.T) {
			p := ipptest.New(t, false)
			c, _ := find(t, p)
			c.Wait = 150 * time.Millisecond
			p.Set(func(p *ipptest.Printer) {
				p.Handler = func(w http.ResponseWriter, r *http.Request) bool { tc.answer(w, r); return true }
			})
			if _, err := c.Info(context.Background()); !errors.Is(err, tc.want) {
				t.Errorf("%v, want %v", err, tc.want)
			}
		})
	}
	if elsewhere {
		t.Error("the redirect was followed")
	}
}

func TestTheLoginAnswersThePrinter(t *testing.T) {
	p := ipptest.New(t, false)
	p.Handler = func(w http.ResponseWriter, r *http.Request) bool {
		if _, word, _ := r.BasicAuth(); word == "open" {
			return false
		}
		w.Header().Set("WWW-Authenticate", `Basic realm="printer"`)
		w.WriteHeader(http.StatusUnauthorized)
		return true
	}
	if _, _, err := ipp.Find(context.Background(), p.Address(), "", ""); !errors.Is(err, ipp.ErrLogin) {
		t.Errorf("without a login: %v", err)
	}
	if _, _, err := ipp.Find(context.Background(), p.Address(), "fax", "open"); err != nil {
		t.Errorf("with the login: %v", err)
	}
}

func TestALostAnswerSaysThePrinterMayHaveIt(t *testing.T) {
	p := ipptest.New(t, false)
	c, _ := find(t, p)
	ctx := context.Background()
	job := ipp.Job{Name: "NeoPBX fax 41 a1", Format: ipp.FormatPDF, Media: ipp.A4.Name, Copies: 1, Data: []byte("%PDF")}
	id, err := c.Create(ctx, job)
	if err != nil {
		t.Fatal(err)
	}
	if st, err := c.Status(ctx, id); err != nil || st.State != ipp.StateEmpty {
		t.Errorf("before its document: %+v %v", st, err)
	}
	p.Set(func(p *ipptest.Printer) { p.Lose[ipp.OpSendDocument] = true })
	if err := c.Send(ctx, id, job); !errors.Is(err, ipp.ErrMaybe) {
		t.Errorf("the lost answer: %v", err)
	}
	if st, err := c.Status(ctx, id); err != nil || st.State != ipp.StateDone {
		t.Errorf("the job: %+v %v", st, err)
	}
	if got, ok, err := c.FindJob(ctx, job.Name); err != nil || !ok || got != id {
		t.Errorf("by its name: %d %v %v", got, ok, err)
	}
	// A refusal is an answer: nothing was printed
	p.Set(func(p *ipptest.Printer) { p.Lose, p.Formats = map[uint16]bool{}, []string{ipp.FormatPWG} })
	if _, err := c.Print(ctx, job); errors.Is(err, ipp.ErrMaybe) || !ipp.WrongFormat(err) {
		t.Errorf("PDF refused: %v", err)
	}
	if n := p.Count(); n != 1 {
		t.Errorf("%d printed", n)
	}
}

// CUPS refuses a request that names it by an alias it does not know, and takes
// one that names its address.
func TestAPrinterThatKnowsOnlyItsAddress(t *testing.T) {
	p := ipptest.New(t, false)
	p.Handler = func(w http.ResponseWriter, r *http.Request) bool {
		if strings.HasPrefix(r.Host, "127.0.0.1:") {
			return false
		}
		w.WriteHeader(http.StatusBadRequest)
		return true
	}
	_, port, _ := strings.Cut(p.Address(), ":")
	a, _, err := ipp.Find(context.Background(), "localhost:"+port, "", "")
	if err != nil || a.Host != "localhost" {
		t.Errorf("%+v %v", a, err)
	}
}

func TestClean(t *testing.T) {
	if got := ipp.Clean(" Tray 2\r\n\x1b[31m <b>empty</b>\x00 ", 40); got != "Tray 2 [31m <b>empty</b>" {
		t.Errorf("%q", got)
	}
	if got := ipp.Clean(strings.Repeat("ä", 300), 10); got != strings.Repeat("ä", 10) {
		t.Errorf("%q", got)
	}
}

func FuzzDecode(f *testing.F) {
	f.Add(ipp.Encode(&ipp.Message{Major: 2, Groups: []ipp.Group{{Tag: ipp.TagPrinter, Attrs: []ipp.Attr{ipp.ACol("media-col", []ipp.Attr{ipp.AInt("x", 1)})}}}}))
	f.Fuzz(func(_ *testing.T, raw []byte) { _, _ = ipp.Decode(raw) })
}
