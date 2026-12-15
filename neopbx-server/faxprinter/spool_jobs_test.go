package faxprinter

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

var errDenied = errors.New("access is denied")

// fakeJobControl stands in for a printer handle that may delete the system's jobs when mayDelete.
type fakeJobControl struct {
	mayDelete bool
	calls     []string
}

func (f *fakeJobControl) ControlJob(id, command uint32) error {
	f.calls = append(f.calls, fmt.Sprintf("%d:%d", id, command))
	if command == jobControlDelete && f.mayDelete {
		return nil
	}
	return errDenied
}

// P146a: a job whose user is the system account is taken out when the
// account may (said once) and never held or counted as the account's; one
// it may not take out holds the spool until it is gone. Every other job,
// whatever its user's name, is the account's own (Entra ID names differ).
func TestTheSystemsJobIsNeverTheAccountsPrintout(t *testing.T) {
	jobs := []SpoolJob{{ID: 7, User: "clara"}, {ID: 8, User: "SYSTEM"}, {ID: 9, User: "AzureAD\\ClaraWeber"}, {ID: 10, User: "Administrator"}}
	for _, mayDelete := range []bool{true, false} {
		f := foreignJobs{system: "SYSTEM"}
		c := &fakeJobControl{mayDelete: mayDelete}
		own, waits := f.sort(c, jobs)
		if len(own) != 3 || own[0].ID != 7 || own[1].ID != 9 || own[2].ID != 10 {
			t.Fatalf("own jobs %+v", own)
		}
		// Looked at again: still one attempt to take it out
		_, waitsAgain := f.sort(c, jobs)
		removed := f.takeRemoved()
		if mayDelete && (removed != 1 || waits || waitsAgain) || !mayDelete && (removed != 0 || !waits || !waitsAgain) || f.takeRemoved() != 0 {
			t.Fatalf("may delete %v: removed %d, waits %v %v", mayDelete, removed, waits, waitsAgain)
		}
		if fmt.Sprint(c.calls) != fmt.Sprintf("[8:%d]", jobControlDelete) {
			t.Fatalf("calls %v", c.calls)
		}
		// Done or gone, it holds nothing up
		if _, waits := f.sort(c, []SpoolJob{{ID: 7}, {ID: 8, User: "system", Status: jobStatusDeleting}}); waits {
			t.Fatal("a job being deleted still holds the spool")
		}
		if _, waits := f.sort(c, []SpoolJob{{ID: 7}}); waits || len(f.ids) != 0 {
			t.Fatalf("a job that left the queue is still known: %v", f.ids)
		}
	}
	// No name for the system account: nothing is taken apart
	if own, waits := (&foreignJobs{}).sort(&fakeJobControl{}, jobs); len(own) != 4 || waits {
		t.Fatalf("%+v %v", own, waits)
	}
}

// A removed print of another account is said once to the app, as a
// refusal that names no document.
func TestARemovedPrintOfAnotherAccountIsSaidOnce(t *testing.T) {
	j := NewJobs()
	events, done := j.Subscribe()
	defer done()
	j.Removed(1)
	e := <-events
	if e.Type != "refused" || e.Reason != "foreign" || e.Name != "" {
		t.Fatalf("%+v", e)
	}
	select {
	case e := <-events:
		t.Fatalf("said twice: %+v", e)
	default:
	}
}

// The spool tells the app of each print of another account its queue took out.
func TestTheSpoolSaysWhatItsQueueTookOut(t *testing.T) {
	dir := t.TempDir()
	jobs := NewJobs()
	events, done := jobs.Subscribe()
	defer done()
	q := &fakeSpooler{submitted: map[uint32]time.Time{}, done: map[uint32]bool{}, printed: map[uint32]bool{}, content: map[uint32]string{}, removed: 2}
	spool := &Spool{File: filepath.Join(dir, "spool", "printout.pdf"), Dir: filepath.Join(dir, "taken"), Jobs: jobs, Tick: time.Millisecond, Queue: q,
		Render: func(string, string) ([]string, error) { return nil, errors.New("nothing to draw") }}
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() { spool.Run(stop); close(stopped) }()
	defer func() { close(stop); <-stopped }()
	seen := 0
	for deadline := time.After(5 * time.Second); seen < 2; {
		select {
		case e := <-events:
			if e.Type == "refused" && e.Reason == "foreign" {
				seen++
			}
		case <-deadline:
			t.Fatalf("said %d of 2", seen)
		}
	}
	select {
	case e := <-events:
		if e.Type == "refused" {
			t.Fatalf("said again: %+v", e)
		}
	case <-time.After(50 * time.Millisecond):
	}
}

// A file in the spool folder that the spool did not release an own job for
// (a print of the system while the folder is there) never becomes a
// printout: it is deleted and said once, also when the queue took the same
// print out as it was written (P149a).
func TestAFileNobodyReleasedIsDeletedAndSaidOnce(t *testing.T) {
	for _, c := range []struct {
		name    string
		removed int
	}{{"written", 0}, {"taken out as it was written", 1}} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			jobs := NewJobs()
			events, done := jobs.Subscribe()
			defer done()
			q := &fakeSpooler{submitted: map[uint32]time.Time{}, done: map[uint32]bool{}, printed: map[uint32]bool{}, content: map[uint32]string{}}
			file := filepath.Join(dir, "spool", "printout.pdf")
			drawn := make(chan string, 4)
			spool := &Spool{File: file, Dir: filepath.Join(dir, "taken"), Jobs: jobs, Tick: time.Millisecond, Queue: q,
				Render: func(pdf, _ string) ([]string, error) { drawn <- pdf; return nil, errors.New("nothing to draw") }}
			stop, stopped := make(chan struct{}), make(chan struct{})
			go func() { spool.Run(stop); close(stopped) }()
			defer func() { close(stop); <-stopped }()
			for deadline := time.Now().Add(5 * time.Second); q.held() == 0; time.Sleep(time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatal("the spool did not start")
				}
			}
			// The folder is there, as while a job is released or after the set-up
			if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
				t.Fatal(err)
			}
			q.mu.Lock()
			q.removed = c.removed
			q.mu.Unlock()
			if err := os.WriteFile(file, []byte("%PDF of the system"), 0o600); err != nil {
				t.Fatal(err)
			}
			said := 0
			for deadline := time.After(5 * time.Second); said == 0; {
				select {
				case e := <-events:
					if e.Type == "refused" && e.Reason == "foreign" {
						said++
					}
				case <-deadline:
					t.Fatal("not said")
				}
			}
			for quiet := time.After(200 * time.Millisecond); ; {
				select {
				case e := <-events:
					if e.Type == "refused" {
						t.Fatalf("said again: %+v", e)
					}
					continue
				case <-quiet:
				}
				break
			}
			if _, err := os.Stat(file); !os.IsNotExist(err) {
				t.Fatalf("the file stayed: %v", err)
			}
			select {
			case pdf := <-drawn:
				t.Fatalf("drawn as a printout: %s", pdf)
			default:
			}
			if list := jobs.List(); len(list) != 0 {
				t.Fatalf("printouts: %d", len(list))
			}
		})
	}
}

// A file left in the spool folder at start is taken only when the program
// released its job before it ended; any other is deleted and said to the
// next app that listens.
func TestAFileLeftAtStartIsTakenOnlyWhenItWasReleased(t *testing.T) {
	for _, released := range []bool{false, true} {
		dir := t.TempDir()
		jobs := NewJobs()
		q := &fakeSpooler{submitted: map[uint32]time.Time{}, done: map[uint32]bool{}, printed: map[uint32]bool{}, content: map[uint32]string{}}
		file := filepath.Join(dir, "spool", "printout.pdf")
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("%PDF left"), 0o600); err != nil {
			t.Fatal(err)
		}
		// A program that marks its releases ran on this folder before
		if err := os.WriteFile(filepath.Join(dir, "release-marks"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if released {
			if err := os.WriteFile(filepath.Join(dir, "released"), []byte(fmt.Sprintf("%d %d", 4, time.Now().UnixNano())), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		drawn := make(chan string, 4)
		spool := &Spool{File: file, Dir: filepath.Join(dir, "taken"), Jobs: jobs, Tick: time.Millisecond, Queue: q,
			Render: func(pdf, _ string) ([]string, error) { drawn <- pdf; return nil, errors.New("nothing to draw") }}
		jobs.pause(false, false)
		stop, stopped := make(chan struct{}), make(chan struct{})
		go func() { spool.Run(stop); close(stopped) }()
		select {
		case <-drawn:
			if !released {
				t.Fatal("a file nobody released was drawn")
			}
		case <-time.After(500 * time.Millisecond):
			if released {
				t.Fatal("the released file was not taken")
			}
		}
		close(stop)
		<-stopped
		if _, err := os.Stat(filepath.Join(dir, "released")); !os.IsNotExist(err) {
			t.Fatalf("released %v: the mark stayed", released)
		}
		// Nobody listened at start: the app that connects next hears of the deleted file
		_, wake, take, end := jobs.subscribe()
		var said int
		select {
		case <-wake:
			events, _ := take()
			for _, e := range events {
				if e.Type == "refused" && e.Reason == "foreign" {
					said++
				}
			}
		case <-time.After(100 * time.Millisecond):
		}
		end()
		if want := map[bool]int{false: 1, true: 0}[released]; said != want {
			t.Fatalf("released %v: said %d times", released, said)
		}
	}
}

// markingSpooler checks at each release that the spool noted the job first.
type markingSpooler struct {
	*fakeSpooler
	mark  string
	marks chan string
}

func (m *markingSpooler) Release(id uint32) error {
	b, _ := os.ReadFile(m.mark)
	m.marks <- string(b)
	return m.fakeSpooler.Release(id)
}

// The spool notes a job, with its id and the time, before it releases it,
// and forgets it once the job's file is taken: a next start can tell the
// account's file from another (P149a).
func TestTheSpoolNotesAJobBeforeItReleasesIt(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "spool", "printout.pdf")
	q := &markingSpooler{
		fakeSpooler: &fakeSpooler{file: file, jobs: []uint32{7}, content: map[uint32]string{7: "%PDF seven"}, submitted: map[uint32]time.Time{}, done: map[uint32]bool{}, printed: map[uint32]bool{}},
		mark:        filepath.Join(dir, "released"),
		marks:       make(chan string, 4),
	}
	drawn := make(chan string, 4)
	jobs := NewJobs()
	jobs.pause(false, false)
	spool := &Spool{File: file, Dir: filepath.Join(dir, "taken"), Jobs: jobs, Tick: time.Millisecond, Queue: q,
		Render: func(pdf, _ string) ([]string, error) { drawn <- pdf; return nil, errors.New("nothing to draw") }}
	before := time.Now()
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() { spool.Run(stop); close(stopped) }()
	defer func() { close(stop); <-stopped }()
	select {
	case m := <-q.marks:
		var id uint32
		var at int64
		if n, _ := fmt.Sscanf(m, "%d %d", &id, &at); n != 2 || id != 7 || time.Unix(0, at).Before(before) {
			t.Fatalf("the mark at the release: %q", m)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("nothing released")
	}
	select {
	case <-drawn:
	case <-time.After(5 * time.Second):
		t.Fatal("the released job's file was not taken")
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if _, err := os.Stat(q.mark); os.IsNotExist(err) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the mark stayed after the file was taken")
		}
	}
}

// A file left in the folder is taken at the next start only when it was
// written while its released job could still land: one written later (a
// print of the system into the folder the ended program left) is deleted.
func TestAFileWrittenLongAfterItsReleaseIsNotTakenAtStart(t *testing.T) {
	for _, c := range []struct {
		name     string
		released time.Duration
		taken    bool
	}{{"a minute after its release", -time.Minute, true}, {"ten minutes after its release", -10 * time.Minute, false}} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			file := filepath.Join(dir, "spool", "printout.pdf")
			if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte("%PDF left"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "release-marks"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			mark := fmt.Sprintf("%d %d", 4, time.Now().Add(c.released).UnixNano())
			if err := os.WriteFile(filepath.Join(dir, "released"), []byte(mark), 0o600); err != nil {
				t.Fatal(err)
			}
			q := &fakeSpooler{submitted: map[uint32]time.Time{}, done: map[uint32]bool{}, printed: map[uint32]bool{}, content: map[uint32]string{}}
			drawn := make(chan string, 4)
			jobs := NewJobs()
			jobs.pause(false, false)
			spool := &Spool{File: file, Dir: filepath.Join(dir, "taken"), Jobs: jobs, Tick: time.Millisecond, Queue: q,
				Render: func(pdf, _ string) ([]string, error) { drawn <- pdf; return nil, errors.New("nothing to draw") }}
			stop, stopped := make(chan struct{}), make(chan struct{})
			go func() { spool.Run(stop); close(stopped) }()
			defer func() { close(stop); <-stopped }()
			select {
			case <-drawn:
				if !c.taken {
					t.Fatal("a file written long after its release was taken")
				}
			case <-time.After(500 * time.Millisecond):
				if c.taken {
					t.Fatal("the released job's file was not taken")
				}
				if _, err := os.Stat(file); !os.IsNotExist(err) {
					t.Fatalf("the file stayed: %v", err)
				}
			}
		})
	}
}

// The first start of a program that marks its releases takes a file an
// earlier version left (it marked nothing), once; from then on an unmarked
// file is never the account's.
func TestTheFirstStartAfterAnUpdateTakesTheEarlierVersionsPrintoutOnce(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "spool", "printout.pdf")
	start := func() bool {
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("%PDF left"), 0o600); err != nil {
			t.Fatal(err)
		}
		q := &fakeSpooler{submitted: map[uint32]time.Time{}, done: map[uint32]bool{}, printed: map[uint32]bool{}, content: map[uint32]string{}}
		drawn := make(chan string, 4)
		jobs := NewJobs()
		jobs.pause(false, false)
		spool := &Spool{File: file, Dir: filepath.Join(dir, "taken"), Jobs: jobs, Tick: time.Millisecond, Queue: q,
			Render: func(pdf, _ string) ([]string, error) { drawn <- pdf; return nil, errors.New("nothing to draw") }}
		stop, stopped := make(chan struct{}), make(chan struct{})
		go func() { spool.Run(stop); close(stopped) }()
		defer func() { close(stop); <-stopped }()
		select {
		case <-drawn:
			return true
		case <-time.After(500 * time.Millisecond):
			return false
		}
	}
	if !start() {
		t.Fatal("the first start did not take the printout the earlier version left")
	}
	if start() {
		t.Fatal("a later start took a file nobody released")
	}
}
