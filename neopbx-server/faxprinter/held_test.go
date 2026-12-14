package faxprinter

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// The number of printouts the program holds goes with every change: up when
// one is accepted, not again when it is listed, down when the app lets it
// go, and to zero when the person discards what waits.
func TestJobsKeepTheNumberOfPrintoutsTheyHold(t *testing.T) {
	dir := t.TempDir()
	resume := make(chan struct{})
	jobs := newJobs(func(doc Document) (*Printout, error) { <-resume; return Convert(doc) })
	var mu sync.Mutex
	var seen []int
	if lost := jobs.KeepHeld(dir, nil); lost != 0 {
		t.Fatalf("lost %d in a new folder", lost)
	}
	saved := jobs.OnHeld
	jobs.OnHeld = func(n int) { mu.Lock(); seen = append(seen, n); mu.Unlock(); saved(n) }
	held := func() string { b, _ := os.ReadFile(filepath.Join(dir, "held")); return string(b) }
	waitHeld := func(want string) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); held() != want && time.Now().Before(deadline); {
			time.Sleep(5 * time.Millisecond)
		}
		if held() != want {
			t.Fatalf("held %q, want %q", held(), want)
		}
	}
	page := pwgRaster([]testPage{framedPage(1, 1, 100, 0)}, "sgray_8")
	// Accepted and still converting counts already
	jobs.Add(Document{Format: "image/pwg-raster", Data: page, Delivery: &Delivery{}})
	waitHeld("1\n")
	resume <- struct{}{}
	jobs.Add(Document{Format: "image/pwg-raster", Data: page, Delivery: &Delivery{}})
	resume <- struct{}{}
	for deadline := time.Now().Add(5 * time.Second); len(jobs.List()) < 2 && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
	}
	waitHeld("2\n")
	jobs.Delete(jobs.List()[0].ID)
	waitHeld("1\n")
	// The app goes away without a decision: the next program reports it
	if lost := newJobs(Convert).KeepHeld(dir, nil); lost != 1 {
		t.Fatalf("the next start lost %d, want 1", lost)
	}
	if held() != "0\n" {
		t.Fatalf("after the report: %q", held())
	}
	jobs.KeepHeld(dir, nil)
	waitHeld("1\n")
	jobs.quit("pause")
	jobs.quit("discard")
	waitHeld("0\n")
	mu.Lock()
	defer mu.Unlock()
	if len(seen) == 0 || seen[0] != 1 {
		t.Fatalf("changes told: %v", seen)
	}
}

func TestTheLostNumberIsReadOnceAndGoesWithThePrinter(t *testing.T) {
	dir := t.TempDir()
	if err := SaveHeld(dir, 3); err != nil {
		t.Fatal(err)
	}
	if n := TakeLost(dir); n != 3 {
		t.Fatalf("lost %d", n)
	}
	if n := TakeLost(dir); n != 0 {
		t.Fatalf("lost %d the second time", n)
	}
	if err := os.WriteFile(filepath.Join(dir, "held"), []byte("not a number"), 0o600); err != nil {
		t.Fatal(err)
	}
	if n := TakeLost(dir); n != 0 {
		t.Fatalf("lost %d from a broken file", n)
	}
	if err := SaveHeld(dir, 2); err != nil {
		t.Fatal(err)
	}
	if err := Forget(dir); err != nil {
		t.Fatal(err)
	}
	if n := TakeLost(dir); n != 0 {
		t.Fatalf("lost %d after the printer was removed", n)
	}
}
