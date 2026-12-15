package faxprinter

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestWindowsStreamIdentifiesTheJobBeforeRenderAndAtRefusal(t *testing.T) {
	server, jobs := startServer(t, 10<<20)
	dir := t.TempDir()
	file := filepath.Join(dir, "spool", "printout.pdf")
	queue := &fakeSpooler{file: file, content: map[uint32]string{}, submitted: map[uint32]time.Time{}}
	now := time.Now().UTC()
	control := &Control{Manage: true, Setup: &fakeSetup{in: true}, clock: func() time.Time { return now }}
	resume := make(chan struct{})
	release := sync.OnceFunc(func() { close(resume) })
	spool := &Spool{Queue: queue, Jobs: jobs, Dir: filepath.Join(dir, "taken"), File: file, Tick: time.Millisecond,
		Render: func(string, string) ([]string, error) { <-resume; return nil, ErrSpoolTooManyPages }}
	control.AttachSpool(spool)
	if waiting := control.Apply(true, false).Waiting; waiting == nil || waiting.Count != 0 {
		t.Fatalf("empty activation: %+v", waiting)
	}
	jobs.pause(false, false)
	queue.jobs = []uint32{23}
	queue.content[23], queue.submitted[23] = "pdf", now.Add(time.Second)
	now = now.Add(2 * time.Second)
	read, closeStream := openJobStream(t, server)
	defer closeStream()
	read()
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() { spool.Run(stop); close(stopped) }()
	defer func() { release(); close(stop); <-stopped }()
	accepted := read()
	if len(accepted.Jobs) != 1 || accepted.Jobs[0].State != "pending" || accepted.Jobs[0].Offer == nil || *accepted.Jobs[0].Offer || accepted.Jobs[0].Queued == "" || accepted.Jobs[0].ID == "" {
		t.Fatalf("fresh job before rendering: %+v", accepted)
	}
	if listed, pending := jobs.snapshot(); len(listed) != 0 || pending != 1 {
		t.Fatalf("%d listed, %d pending", len(listed), pending)
	}
	release()
	if event := read(); event.Type != "refused" || event.ID != accepted.Jobs[0].ID || event.Reason != "too_many_pages" || len(event.Jobs) != 0 {
		t.Fatalf("wrong refusal: %+v", event)
	}
}

func TestWindowsWaitingCountsAllJobsAndTheExistingFile(t *testing.T) {
	jobs := NewJobs()
	queue := &fakeSpooler{}
	dir := t.TempDir()
	spool := &Spool{Queue: queue, Jobs: jobs, File: filepath.Join(dir, "spool", "printout.pdf")}
	if err := os.Mkdir(filepath.Dir(spool.File), 0o700); err != nil {
		t.Fatal(err)
	}
	control := &Control{Manage: true, Setup: &fakeSetup{in: true}}
	control.AttachSpool(spool)
	if jobs.accepting() {
		t.Error("admitted a file before the startup snapshot")
	}
	if waiting := control.Waiting(); waiting == nil || waiting.Count != 0 {
		t.Errorf("empty startup: %+v", waiting)
	}
	queue.snapshotErr = errors.New("spooler unavailable")
	if waiting := control.Waiting(); waiting != nil {
		t.Errorf("failed lookup reported %+v", waiting)
	}
	queue.snapshotErr = nil
	if err := os.WriteFile(spool.File, []byte("%PDF"), 0600); err != nil {
		t.Fatal(err)
	}
	// A file nobody released is deleted, never a printout: it does not wait
	if waiting := control.Waiting(); waiting == nil || waiting.Count != 0 {
		t.Errorf("a file that was not released: %+v", waiting)
	}
	if err := os.WriteFile(filepath.Join(dir, "released"), []byte(fmt.Sprintf("%d %d", 7, time.Now().UnixNano())), 0600); err != nil {
		t.Fatal(err)
	}
	if waiting := control.Waiting(); waiting == nil || waiting.Count != 1 || waiting.Since == "" {
		t.Errorf("existing file: %+v", waiting)
	}
	if err := os.Remove(spool.File); err != nil {
		t.Fatal(err)
	}
	created := time.Now().Add(-time.Minute).UTC()
	queue.content = map[uint32]string{7: "printing"}
	queue.submitted = map[uint32]time.Time{7: created}
	if waiting := control.Apply(true, false).Waiting; waiting == nil || waiting.Count != 1 || waiting.Since != created.Format("2006-01-02T15:04:05.000Z") {
		t.Errorf("printing, no paused jobs: %+v", waiting)
	}
	control.Leave(false)
	delete(queue.content, 7)
	if waiting := control.Apply(true, false).Waiting; waiting == nil || waiting.Count != 0 {
		t.Errorf("empty re-enable: %+v", waiting)
	}
}

func TestWindowsOffersExistingAndLateJobsButNotTheNextPrint(t *testing.T) {
	dir := t.TempDir()
	jobs := NewJobs()
	file := filepath.Join(dir, "spool", "printout.pdf")
	if err := os.Mkdir(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("%PDF old file"), 0600); err != nil {
		t.Fatal(err)
	}
	// Released by the program before it ended
	if err := os.WriteFile(filepath.Join(dir, "released"), []byte(fmt.Sprintf("%d %d", 6, time.Now().UnixNano())), 0600); err != nil {
		t.Fatal(err)
	}
	before := time.Now().UTC().Truncate(time.Millisecond)
	now := before
	queue := &fakeSpooler{file: file, jobs: []uint32{7, 8}, content: map[uint32]string{7: "old", 8: "cancelled"},
		submitted: map[uint32]time.Time{7: before.Add(time.Second), 8: before}}
	page := pngPage(t, framedPage(1, 1, SpoolDPI, 1))
	spool := &Spool{File: file, Dir: filepath.Join(dir, "taken"), Jobs: jobs, Queue: queue, Tick: time.Millisecond,
		Render: func(pdf, out string) ([]string, error) {
			path := filepath.Join(out, "page.png")
			return []string{path}, os.WriteFile(path, page, 0600)
		}}
	control := &Control{Setup: &fakeSetup{in: true}, Manage: true, clock: func() time.Time { return now }}
	control.AttachSpool(spool)
	control.Waiting()
	if got := control.Apply(true, false); got.State != StateReady {
		t.Fatal(got)
	}
	jobs.pause(false, false)
	now = before.Add(5 * time.Second)
	delete(queue.content, 8)
	queue.content[9], queue.submitted[9] = "new", before.Add(2*time.Second)
	queue.content[10], queue.submitted[10] = "old across activation", before.Add(-time.Second)
	queue.content[11] = "unknown time"
	queue.jobs = []uint32{9, 7, 10, 11}
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() { spool.Run(stop); close(stopped) }()
	defer func() { close(stop); <-stopped }()
	for deadline := time.Now().Add(10 * time.Second); len(jobs.List()) < 5 && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
	}
	list := jobs.List()
	if len(list) != 5 {
		t.Fatalf("got %d printouts", len(list))
	}
	for index, offer := range []bool{true, false, true, true, true} {
		marker := list[index].Delivery
		if marker == nil || marker.OfferOnly != offer || index == 1 && marker.QueuedAt == "" {
			t.Errorf("printout %d: %+v, want offer_only=%t", index, marker, offer)
		}
	}
}

// A file the spooler finished after the program ended waits for sign-in,
// and every print made meanwhile stays held, so none writes over it.
func TestWindowsHoldsNewPrintsWhileAnOldFileWaitsForSignIn(t *testing.T) {
	dir := t.TempDir()
	jobs := NewJobs()
	file := filepath.Join(dir, "spool", "printout.pdf")
	if err := os.Mkdir(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("%PDF old file"), 0600); err != nil {
		t.Fatal(err)
	}
	// Released by the program before it ended
	if err := os.WriteFile(filepath.Join(dir, "released"), []byte(fmt.Sprintf("%d %d", 6, time.Now().UnixNano())), 0600); err != nil {
		t.Fatal(err)
	}
	queue := &fakeSpooler{file: file, content: map[uint32]string{}, submitted: map[uint32]time.Time{}}
	page := pngPage(t, framedPage(1, 1, SpoolDPI, 1))
	spool := &Spool{File: file, Dir: filepath.Join(dir, "taken"), Jobs: jobs, Queue: queue, Tick: time.Millisecond,
		Render: func(pdf, out string) ([]string, error) {
			path := filepath.Join(out, "page.png")
			return []string{path}, os.WriteFile(path, page, 0600)
		}}
	control := &Control{Setup: &fakeSetup{in: true}, Manage: true}
	control.AttachSpool(spool)
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() { spool.Run(stop); close(stopped) }()
	defer func() { close(stop); <-stopped }()
	time.Sleep(300 * time.Millisecond)
	if holds := queue.held(); holds < 10 {
		t.Fatalf("%d holds in 300 ms while the old file waited", holds)
	}
	if listed, pending := jobs.snapshot(); len(listed) != 0 || pending != 0 {
		t.Fatalf("took the file before sign-in: %d listed, %d pending", len(listed), pending)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("the old file went: %v", err)
	}
	if got := control.Apply(true, false); got.State != StateReady {
		t.Fatal(got)
	}
	jobs.pause(false, false)
	for deadline := time.Now().Add(5 * time.Second); len(jobs.List()) == 0 && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
	}
	list := jobs.List()
	if len(list) != 1 || list[0].Delivery == nil || !list[0].Delivery.OfferOnly {
		t.Fatalf("old file after sign-in: %+v", list)
	}
}

// When the spooler cannot be read at sign-in, a job that waited from before
// can carry a later time (the clock went back): every job the program first
// sees after that is an offer, and only a print made after it opens.
func TestWindowsOffersEveryJobUntilTheSpoolerWasRead(t *testing.T) {
	dir := t.TempDir()
	jobs := NewJobs()
	file := filepath.Join(dir, "spool", "printout.pdf")
	before := time.Now().UTC().Truncate(time.Millisecond)
	now := before
	queue := &fakeSpooler{file: file, content: map[uint32]string{}, submitted: map[uint32]time.Time{}, snapshotErr: errors.New("spooler unavailable")}
	page := pngPage(t, framedPage(1, 1, SpoolDPI, 1))
	spool := &Spool{File: file, Dir: filepath.Join(dir, "taken"), Jobs: jobs, Queue: queue, Tick: time.Millisecond,
		Render: func(pdf, out string) ([]string, error) {
			path := filepath.Join(out, "page.png")
			return []string{path}, os.WriteFile(path, page, 0600)
		}}
	control := &Control{Setup: &fakeSetup{in: true}, Manage: true, clock: func() time.Time { return now }}
	control.AttachSpool(spool)
	if got := control.Apply(true, false); got.State != StateReady || got.Waiting != nil {
		t.Fatalf("activation without the spooler: %+v", got)
	}
	jobs.pause(false, false)
	queue.mu.Lock()
	queue.snapshotErr = nil
	queue.content[7], queue.submitted[7] = "waited, clock went back", before.Add(time.Second)
	queue.jobs = []uint32{7}
	queue.mu.Unlock()
	now = before.Add(5 * time.Second)
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() { spool.Run(stop); close(stopped) }()
	defer func() { close(stop); <-stopped }()
	wait := func(n int) []*Printout {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); len(jobs.List()) < n && time.Now().Before(deadline); {
			time.Sleep(5 * time.Millisecond)
		}
		list := jobs.List()
		if len(list) != n {
			t.Fatalf("got %d printouts, want %d", len(list), n)
		}
		return list
	}
	if list := wait(1); list[0].Delivery == nil || !list[0].Delivery.OfferOnly {
		t.Fatalf("job from before the read: %+v", list[0].Delivery)
	}
	queue.mu.Lock()
	queue.content[8], queue.submitted[8] = "new", before.Add(2*time.Second)
	queue.jobs = []uint32{8}
	queue.mu.Unlock()
	if list := wait(2); list[1].Delivery == nil || list[1].Delivery.OfferOnly {
		t.Fatalf("print after the read: %+v", list[1].Delivery)
	}
}
