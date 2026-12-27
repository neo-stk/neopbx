package ipp_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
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
	for _, bad := range []string{"", "169.254.169.254", "ipp://169.254.169.254/latest", "0.0.0.0", "224.0.0.1", "fe80::1", "fd00:ec2::254", "100.100.100.200", "64:ff9b::a9fe:a9fe", "64:ff9b:1:a9fe:a9:fe00::", "a b", "file:///etc/passwd",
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
		"huge": {func(w http.ResponseWriter, r *http.Request) {
			// The request first: a connection closed with some of it unread is
			// reset, now and then before the client read enough of the answer
			_, _ = io.Copy(io.Discard, r.Body)
			_, _ = w.Write(bytes.Repeat([]byte{2}, 5<<20))
		}, ipp.ErrNotPrinter},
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
			if name == "slow" {
				// Only here: a busy machine takes longer to read the huge one
				c.Wait = 150 * time.Millisecond
			}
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
	if _, _, err := ipp.Find(context.Background(), "ipp://"+p.Address(), "fax", "open"); err != nil {
		t.Errorf("with the login: %v", err)
	}
}

// Unencrypted a password goes out only to an address entered as such.
func TestAPasswordGoesOutUnencryptedOnlyWhereSomebodySaidSo(t *testing.T) {
	for _, ask := range []string{`Basic realm="printer"`, `Digest realm="printer", nonce="abc", qop="auth"`} {
		t.Run(strings.Fields(ask)[0], func(t *testing.T) { unencryptedPassword(t, ask) })
	}
}

func unencryptedPassword(t *testing.T, ask string) {
	for name, tc := range map[string]struct {
		secure bool
		scheme string
		want   error
	}{
		"nothing said": {false, "", ipp.ErrPlainLogin},
		"ipp":          {false, "ipp://", nil},
		"http":         {false, "http://", nil},
		"encrypted":    {true, "", nil},
	} {
		t.Run(name, func(t *testing.T) {
			p := ipptest.New(t, tc.secure)
			sent := false
			p.Handler = func(w http.ResponseWriter, r *http.Request) bool {
				if r.Header.Get("Authorization") != "" {
					sent = true
					return false
				}
				w.Header().Set("WWW-Authenticate", ask)
				w.WriteHeader(http.StatusUnauthorized)
				return true
			}
			_, _, err := ipp.Find(context.Background(), tc.scheme+p.Address(), "fax", "open")
			if !errors.Is(err, tc.want) || sent != (tc.want == nil) {
				t.Errorf("%v, sent %v", err, sent)
			}
		})
	}
}

// On the computer itself only CUPS's port is a printer, whatever name leads
// there.
func TestOnlyCUPSAnswersOnTheComputerItself(t *testing.T) {
	p := ipptest.New(t, false)
	ipp.AllowLocalPortsForTest(false)
	defer ipp.AllowLocalPortsForTest(true)
	_, port, _ := strings.Cut(p.Address(), ":")
	hosts := []string{"127.0.0.1", "localhost", "[::1]", "127.0.0.2"}
	if own, err := net.InterfaceAddrs(); err == nil {
		for _, a := range own {
			if ip, err := netip.ParsePrefix(a.String()); err == nil && ip.Addr().Is4() {
				hosts = append(hosts, ip.Addr().String())
			}
		}
	}
	for _, host := range hosts {
		for _, scheme := range []string{"", "ipp://"} {
			if _, _, err := ipp.Find(context.Background(), scheme+host+":"+port, "", ""); !errors.Is(err, ipp.ErrLocalPort) {
				t.Errorf("%s%s: %v", scheme, host, err)
			}
		}
		if _, _, err := ipp.Find(context.Background(), "ipp://"+host+":631/ipp/print", "", ""); errors.Is(err, ipp.ErrLocalPort) {
			t.Errorf("%s: CUPS's port is refused", host)
		}
	}
	if len(p.Asked) != 0 {
		t.Error("something was asked")
	}
}

// A document may take long as long as it moves, and ends when it stands still.
func TestADocumentThatStandsStill(t *testing.T) {
	p := ipptest.New(t, false)
	c, _ := find(t, p)
	c.DocumentWait = 300 * time.Millisecond
	slow := func(pause time.Duration, times int) ipp.Job {
		return ipp.Job{Name: "a", Format: ipp.FormatPDF, Media: ipp.A4.Name, Copies: 1, Write: func(w io.Writer) error {
			for range times {
				if _, err := io.WriteString(w, "%PDF"); err != nil {
					return err
				}
				time.Sleep(pause)
			}
			return nil
		}}
	}
	if _, err := c.Print(context.Background(), slow(40*time.Millisecond, 15)); err != nil || p.Count() != 1 {
		t.Errorf("slow: %v, %d printed", err, p.Count())
	}
	if _, err := c.Print(context.Background(), slow(time.Second, 2)); !errors.Is(err, ipp.ErrMaybe) || !errors.Is(err, ipp.ErrUnreachable) || p.Count() != 1 {
		t.Errorf("standing still: %v, %d printed", err, p.Count())
	}
}

// Of a document that never began to leave nothing can be on paper.
func TestADocumentThatNeverLeft(t *testing.T) {
	p := ipptest.New(t, false)
	c, _ := find(t, p)
	p.Server.Close()
	_, err := c.Print(context.Background(), ipp.Job{Name: "a", Format: ipp.FormatPDF, Media: ipp.A4.Name, Copies: 1,
		Write: func(w io.Writer) error { _, err := io.WriteString(w, "%PDF"); return err }})
	if !errors.Is(err, ipp.ErrUnreachable) || errors.Is(err, ipp.ErrMaybe) {
		t.Error(err)
	}
}

// Some printers take a document only with its size.
func TestAPrinterThatWantsTheSizeFirst(t *testing.T) {
	p := ipptest.New(t, false)
	c, _ := find(t, p)
	refused := 0
	p.Set(func(p *ipptest.Printer) {
		p.Handler = func(w http.ResponseWriter, r *http.Request) bool {
			if r.ContentLength >= 0 {
				return false
			}
			refused++
			w.WriteHeader(http.StatusLengthRequired)
			return true
		}
	})
	text := strings.Repeat("%PDF", 100_000)
	id, err := c.Print(context.Background(), ipp.Job{Name: "a", Format: ipp.FormatPDF, Media: ipp.A4.Name, Copies: 1,
		Write: func(w io.Writer) error { _, err := io.WriteString(w, text); return err }})
	if err != nil || id == 0 || refused != 1 || p.Count() != 1 || string(p.Printed[0]) != text {
		t.Errorf("%d %v, refused %d times, %d printed", id, err, refused, p.Count())
	}
}

// A document that breaks off never looks whole to the printer, which may have
// printed what it got.
func TestADocumentThatCannotBeMade(t *testing.T) {
	p := ipptest.New(t, false)
	c, _ := find(t, p)
	broken := errors.New("broken")
	_, err := c.Print(context.Background(), ipp.Job{Name: "a", Format: ipp.FormatPDF, Media: ipp.A4.Name, Copies: 1,
		Write: func(w io.Writer) error { _, _ = io.WriteString(w, "%PDF"); return broken }})
	if !errors.Is(err, ipp.ErrDocument) || !errors.Is(err, broken) || !errors.Is(err, ipp.ErrMaybe) || p.Count() != 0 {
		t.Errorf("%v, %d printed", err, p.Count())
	}
}

func TestALostAnswerSaysThePrinterMayHaveIt(t *testing.T) {
	p := ipptest.New(t, false)
	c, _ := find(t, p)
	ctx := context.Background()
	job := ipp.Job{Name: "NeoPBX fax 41 a1", Format: ipp.FormatPDF, Media: ipp.A4.Name, Copies: 1, Write: func(w io.Writer) error { _, err := io.WriteString(w, "%PDF"); return err }}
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
