package faxprinter

import (
	"errors"
	"strings"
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
// the account's own (P146a). Windows' spooler says nothing of a job's
// owner by SID (JOB_INFO_2's security descriptor is NULL, seen on the
// runners), so the rule goes by who may print at all: the printer's
// descriptor lets only the account and the system print. A job whose user
// is the system account (its name looked up from S-1-5-18, not spelled) is
// taken out and said once; it is never held, released, counted or offered
// as the account's. Every other job is the account's own. One the account
// may not take out (a printer whose descriptor is still the one from
// before, until the administrator's step) keeps the spool from releasing
// anything, so it cannot print into the account's spool file, until it is
// gone.
type foreignJobs struct {
	// system is the system account's name as the spooler names a job's user; "" takes none apart
	system string
	// ids are the system's jobs seen, and whether they were taken out
	ids     map[uint32]bool
	removed int
}

// sort is the account's jobs among all, after taking the system's out,
// and whether a job of the system still waits in the queue (not done).
func (f *foreignJobs) sort(c jobControl, all []SpoolJob) (own []SpoolJob, waits bool) {
	own = all[:0:0]
	present := map[uint32]bool{}
	for _, j := range all {
		if f.system == "" || !strings.EqualFold(j.User, f.system) {
			own = append(own, j)
			continue
		}
		present[j.ID] = true
		if f.ids == nil {
			f.ids = map[uint32]bool{}
		}
		if j.Status&jobDone != 0 {
			continue
		}
		gone, seen := f.ids[j.ID]
		if !seen {
			// One attempt: a job the account may not take out stays until its owner or an administrator does
			gone = c.ControlJob(j.ID, jobControlDelete) == nil
			f.ids[j.ID] = gone
			if gone {
				f.removed++
			}
		}
		if !gone {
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
	Printed   uint32    `json:"-"`
	Size      uint32    `json:"size"`
}
