package faxprinter

import (
	"errors"
	"fmt"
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
