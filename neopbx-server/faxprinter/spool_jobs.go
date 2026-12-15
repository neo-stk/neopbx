package faxprinter

import (
	"errors"
	"time"
)

// The commands of SetJob without a structure.
const (
	jobControlPause   = 1
	jobControlResume  = 2
	jobControlRestart = 4
	jobControlDelete  = 5
)

// The job states the queue needs.
const (
	jobStatusPaused   = 0x1
	jobStatusError    = 0x2
	jobStatusDeleting = 0x4
	jobStatusPrinting = 0x10
	jobStatusPrinted  = 0x80
	jobStatusDeleted  = 0x100
	jobStatusComplete = 0x1000
	// done is a job that will not print again
	jobDone = jobStatusDeleting | jobStatusPrinted | jobStatusDeleted | jobStatusComplete
)

// errAnotherAccountsPrint holds the spool while a print of another account
// waits in the queue and the account may not take it out.
var errAnotherAccountsPrint = errors.New("faxprinter: a print of another account waits in the queue")

// jobControl is a printer handle's SetJob.
type jobControl interface {
	ControlJob(id, command uint32) error
}

// foreignJobs keeps apart the jobs of the account's printer that are not
// the account's own (P146). Windows' spooler says nothing of a job's owner
// by SID (JOB_INFO_2's security descriptor is NULL, seen on the runners),
// but it checks it: the printer's descriptor lets only the account print,
// and on a printer still on the earlier descriptor the account may manage
// only the jobs it printed itself. So a job the account may not pause is
// another account's (an administrator's, the system's). It is taken out
// when the account may, and said once; it is never held, released,
// counted or offered as the account's. One the account may not take out
// keeps the spool from releasing anything, so it cannot print into the
// account's spool file, until it is gone (an administrator's step gives the
// printer the descriptor that lets the account remove it).
type foreignJobs struct {
	ids     map[uint32]bool
	removed int
	// denied tells an access refusal from other failures
	denied func(error) bool
}

// pause pauses a job; a job the account may not pause is another's.
func (f *foreignJobs) pause(c jobControl, id uint32) error {
	err := c.ControlJob(id, jobControlPause)
	if err == nil || !f.denied(err) {
		return err
	}
	if f.ids == nil {
		f.ids = map[uint32]bool{}
	}
	if !f.ids[id] {
		f.ids[id] = true
		if c.ControlJob(id, jobControlDelete) == nil {
			f.removed++
		}
	}
	return nil
}

// own is the account's jobs among all, and whether a job of another
// account still waits in the queue (not done).
func (f *foreignJobs) own(all []SpoolJob) (own []SpoolJob, waits bool) {
	own = all[:0:0]
	present := map[uint32]bool{}
	for _, j := range all {
		if !f.ids[j.ID] {
			own = append(own, j)
			continue
		}
		present[j.ID] = true
		if j.Status&jobDone == 0 {
			waits = true
		}
	}
	// Gone from the queue: forgotten
	for id := range f.ids {
		if !present[id] {
			delete(f.ids, id)
		}
	}
	return own, waits
}

// takeRemoved is how many it took out since it was last asked.
func (f *foreignJobs) takeRemoved() int {
	n := f.removed
	f.removed = 0
	return n
}

// SpoolJob is a job in a printer's queue.
type SpoolJob struct {
	Submitted time.Time `json:"-"`
	ID        uint32    `json:"id"`
	Document  string    `json:"document"`
	User      string    `json:"user"`
	Status    uint32    `json:"status"`
	StartTime uint32    `json:"start"`
	UntilTime uint32    `json:"until"`
	Position  uint32    `json:"position"`
	Pages     uint32    `json:"pages"`
	Size      uint32    `json:"size"`
}
