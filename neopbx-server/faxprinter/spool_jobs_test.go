package faxprinter

import (
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

var errDenied = errors.New("access is denied")

// fakeJobControl stands in for a printer handle: the account may manage
// the jobs in mine, and delete the others when mayDelete.
type fakeJobControl struct {
	mine      map[uint32]bool
	mayDelete bool
	calls     []string
}

func (f *fakeJobControl) ControlJob(id, command uint32) error {
	f.calls = append(f.calls, fmt.Sprintf("%d:%d", id, command))
	if f.mine[id] || command == jobControlDelete && f.mayDelete {
		return nil
	}
	return errDenied
}

// P146: a job the account may not pause is another account's. It is taken
// out when the account may (said once), never held or counted as the
// account's, and one it may not take out holds the spool until it is gone.
func TestAJobTheAccountMayNotManageIsAnotherAccountsAndNeverItsPrintout(t *testing.T) {
	jobs := []SpoolJob{{ID: 7}, {ID: 8}, {ID: 9}}
	for _, mayDelete := range []bool{true, false} {
		f := foreignJobs{denied: func(err error) bool { return errors.Is(err, errDenied) }}
		c := &fakeJobControl{mine: map[uint32]bool{7: true, 9: true}, mayDelete: mayDelete}
		for _, j := range jobs {
			if err := f.pause(c, j.ID); err != nil {
				t.Fatalf("pause %d: %v", j.ID, err)
			}
		}
		// Asked again on the next look: still one attempt to take it out
		if err := f.pause(c, 8); err != nil {
			t.Fatal(err)
		}
		own, waits := f.own(jobs)
		if len(own) != 2 || own[0].ID != 7 || own[1].ID != 9 {
			t.Fatalf("own jobs %+v", own)
		}
		removed := f.takeRemoved()
		if mayDelete && removed != 1 || !mayDelete && removed != 0 || f.takeRemoved() != 0 {
			t.Fatalf("may delete %v: removed %d", mayDelete, removed)
		}
		if !waits {
			t.Fatalf("may delete %v: the other account's job no longer counts as waiting while it is listed", mayDelete)
		}
		deletes := 0
		for _, call := range c.calls {
			if call == fmt.Sprintf("8:%d", jobControlDelete) {
				deletes++
			}
		}
		if deletes != 1 {
			t.Fatalf("delete attempts %v", c.calls)
		}
		// Done or gone, it holds nothing up
		if _, waits := f.own([]SpoolJob{{ID: 7}, {ID: 8, Status: jobStatusDeleting}}); waits {
			t.Fatal("a job being deleted still holds the spool")
		}
		if _, waits := f.own([]SpoolJob{{ID: 7}}); waits || len(f.ids) != 0 {
			t.Fatalf("a job that left the queue is still known: %v", f.ids)
		}
	}
	// Any other failure is the queue's, not another account's job
	f := foreignJobs{denied: func(err error) bool { return errors.Is(err, errDenied) }}
	if err := f.pause(failingControl{}, 3); err == nil || len(f.ids) != 0 {
		t.Fatalf("%v %v", err, f.ids)
	}
}

type failingControl struct{}

func (failingControl) ControlJob(uint32, uint32) error { return errors.New("the spooler is away") }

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
