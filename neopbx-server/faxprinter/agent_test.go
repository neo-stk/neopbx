package faxprinter

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// Without an app, the program at sign-in's mode decides what a print does
// (P145): with "Take printouts while NeoPBX is closed" off it takes the
// print itself, offered and never opened at the app's next start; signed
// out of every phone system the print waits in the queue and nothing opens
// the app; otherwise the print waits and the app is opened. The mode
// outlives the program.
func TestWithoutTheAppTheModeDecidesWhatAPrintDoes(t *testing.T) {
	dir := t.TempDir()
	s, jobs := startServer(t, 10<<20)
	s.Background, s.Dir = true, dir
	s.Control.Manage = true
	s.Quit = func() {}
	var mu sync.Mutex
	woken := 0
	s.Wake = func() { mu.Lock(); woken++; mu.Unlock() }
	wokenNow := func() int {
		time.Sleep(50 * time.Millisecond)
		mu.Lock()
		defer mu.Unlock()
		return woken
	}
	doc := request(opPrintJob, []Attr{aName("job-name", "Letter")}, nil, pwgRaster([]testPage{framedPage(1, 1, 100, 0)}, "sgray_8"))
	print := func() uint16 {
		t.Helper()
		res := post(t, s, "/ipp/print/"+testSecret, doc, nil)
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		m, err := Decode(b)
		if err != nil {
			t.Fatalf("HTTP %d: %v", res.StatusCode, err)
		}
		return m.Code
	}
	setOpenApp := func(open bool) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, fmt.Sprintf("http://127.0.0.1:%d/app/agent/mode", s.Port()), bytes.NewReader([]byte(fmt.Sprintf(`{"open_app":%t}`, open))))
		req.Header.Set("Authorization", "Bearer "+s.AppToken)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusNoContent {
			t.Fatalf("mode: HTTP %d", res.StatusCode)
		}
	}

	// Off: the program takes it, as an offer
	setOpenApp(false)
	if st := print(); st != statusOK {
		t.Fatalf("taken alone: 0x%04x", st)
	}
	for deadline := time.Now().Add(5 * time.Second); len(jobs.List()) == 0 && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
	}
	list := jobs.List()
	if len(list) != 1 || list[0].Delivery == nil || !list[0].Delivery.OfferOnly {
		t.Fatalf("taken alone: %+v", list)
	}
	if n := wokenNow(); n != 0 {
		t.Fatalf("the app was opened %d times with the setting off", n)
	}
	if m := LoadAgentMode(dir); m.OpenApp || m.SignedOut {
		t.Fatalf("the mode was not kept: %+v", m)
	}

	// Signed out: the print waits in the queue, and nothing opens the app
	setOpenApp(true)
	if err := s.setMode(func(m *AgentMode) { m.SignedOut = true }); err != nil {
		t.Fatal(err)
	}
	if st := print(); st != statusServerBusy {
		t.Fatalf("signed out: 0x%04x", st)
	}
	if n := wokenNow(); n != 0 || len(jobs.List()) != 1 {
		t.Fatalf("signed out: woken %d times, %d printouts", n, len(jobs.List()))
	}

	// A program started later knows the mode before any app
	later := &Server{Background: true, Dir: dir}
	if m := later.Mode(); !m.OpenApp || !m.SignedOut {
		t.Fatalf("a later program reads %+v", m)
	}

	// Signed in: the print waits, and the app is opened
	if err := s.setMode(func(m *AgentMode) { m.SignedOut = false }); err != nil {
		t.Fatal(err)
	}
	if st := print(); st != statusServerBusy {
		t.Fatalf("signed in: 0x%04x", st)
	}
	if n := wokenNow(); n != 1 || len(jobs.List()) != 1 {
		t.Fatalf("signed in: woken %d times, %d printouts", n, len(jobs.List()))
	}
}

// The jobs held when a program ended are noted per queue, added up, and
// forgotten once released; the files go with the printer.
func TestHeldJobsAreNotedUntilReleased(t *testing.T) {
	dir := t.TempDir()
	if _, ok := LoadHeldJobs(dir); ok {
		t.Fatal("held jobs in an empty folder")
	}
	if err := SaveHeldJobs(dir, HeldJobs{Queue: "NeoPBX_Fax", IDs: []int32{7, 3}}); err != nil {
		t.Fatal(err)
	}
	if err := SaveHeldJobs(dir, HeldJobs{Queue: "NeoPBX_Fax", IDs: []int32{3, 9}}); err != nil {
		t.Fatal(err)
	}
	h, ok := LoadHeldJobs(dir)
	if !ok || fmt.Sprint(h.IDs) != "[3 7 9]" {
		t.Fatalf("%v %+v", ok, h)
	}
	if fi, err := os.Stat(filepath.Join(dir, heldJobsFile)); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("not the account's only: %v %v", fi, err)
	}
	// Another queue's list replaces it: its jobs are another queue's
	if err := SaveHeldJobs(dir, HeldJobs{Queue: "NeoPBX_Fax_clara", IDs: []int32{1}}); err != nil {
		t.Fatal(err)
	}
	if h, _ := LoadHeldJobs(dir); h.Queue != "NeoPBX_Fax_clara" || fmt.Sprint(h.IDs) != "[1]" {
		t.Fatalf("%+v", h)
	}
	if err := SaveAgentMode(dir, AgentMode{SignedOut: true}); err != nil {
		t.Fatal(err)
	}
	if err := Forget(dir); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{heldJobsFile, agentModeFile} {
		if _, err := os.Stat(filepath.Join(dir, f)); !os.IsNotExist(err) {
			t.Fatalf("%s stayed after Forget", f)
		}
	}
}
