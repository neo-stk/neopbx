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

// Without an app the program at sign-in takes no print (P149): it waits in
// the queue, offered at the app's next start. The mode decides only whether
// the app is opened: with "Open NeoPBX when something is printed" off, or
// signed out of every phone system, nothing opens it. The mode outlives
// the program.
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

	// Off: the print waits in the queue, where a log-out does not lose it, and nothing opens the app
	setOpenApp(false)
	if st := print(); st != statusServerBusy {
		t.Fatalf("setting off: 0x%04x", st)
	}
	if n := wokenNow(); n != 0 || len(jobs.List()) != 0 {
		t.Fatalf("setting off: woken %d times, %d printouts taken", n, len(jobs.List()))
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
	if n := wokenNow(); n != 0 || len(jobs.List()) != 0 {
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
	if n := wokenNow(); n != 1 || len(jobs.List()) != 0 {
		t.Fatalf("signed in: woken %d times, %d printouts", n, len(jobs.List()))
	}
}

// The mode goes with the printer.
func TestTheModeGoesWithThePrinter(t *testing.T) {
	dir := t.TempDir()
	if err := SaveAgentMode(dir, AgentMode{SignedOut: true}); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(filepath.Join(dir, agentModeFile)); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("not the account's only: %v %v", fi, err)
	}
	if err := Forget(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, agentModeFile)); !os.IsNotExist(err) {
		t.Fatal("the mode stayed after Forget")
	}
}

// The app's "Keep the fax preview ready" reaches the renderer and is kept
// for the program's next start at sign-in.
func TestThePreviewSettingReachesTheRendererAndIsKept(t *testing.T) {
	dir := t.TempDir()
	s, _ := startServer(t, 10<<20)
	s.Background, s.Dir = true, dir
	var got []bool
	s.Preview = func(ready bool) { got = append(got, ready) }
	set := func(body string) int {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, fmt.Sprintf("http://127.0.0.1:%d/app/preview", s.Port()), bytes.NewReader([]byte(body)))
		req.Header.Set("Authorization", "Bearer "+s.AppToken)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if code := set(`{"ready":false}`); code != http.StatusNoContent {
		t.Fatalf("off: HTTP %d", code)
	}
	if !LoadAgentMode(dir).PreviewOff || !LoadAgentMode(dir).OpenApp {
		t.Errorf("kept mode after off: %+v", LoadAgentMode(dir))
	}
	if code := set(`{"ready":true}`); code != http.StatusNoContent {
		t.Fatalf("on: HTTP %d", code)
	}
	if LoadAgentMode(dir).PreviewOff {
		t.Error("the setting stayed off")
	}
	if code := set(`{}`); code != http.StatusBadRequest {
		t.Errorf("without ready: HTTP %d", code)
	}
	if len(got) != 2 || got[0] || !got[1] {
		t.Errorf("the renderer heard %v", got)
	}
}
