//go:build windows

package faxprinter

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The Windows print spooler's own interface (winspool.drv), for what
// PowerShell's print cmdlets cannot do with an account's own rights: pause
// and resume the account's jobs, and delete its printer.

var (
	winspool          = windows.NewLazySystemDLL("winspool.drv")
	procOpenPrinter   = winspool.NewProc("OpenPrinterW")
	procClosePrinter  = winspool.NewProc("ClosePrinter")
	procDeletePrinter = winspool.NewProc("DeletePrinter")
	procEnumJobs      = winspool.NewProc("EnumJobsW")
	procSetJob        = winspool.NewProc("SetJobW")
)

// The access rights of a printer handle.
const (
	printerAccessUse = 0x8
	accessDelete     = 0x10000
)

type printerDefaults struct {
	Datatype      *uint16
	DevMode       uintptr
	DesiredAccess uint32
}

// jobInfo2 is JOB_INFO_2W.
type jobInfo2 struct {
	JobID              uint32
	PrinterName        *uint16
	MachineName        *uint16
	UserName           *uint16
	Document           *uint16
	NotifyName         *uint16
	Datatype           *uint16
	PrintProcessor     *uint16
	Parameters         *uint16
	DriverName         *uint16
	DevMode            uintptr
	StatusText         *uint16
	SecurityDescriptor uintptr
	Status             uint32
	Priority           uint32
	Position           uint32
	StartTime          uint32
	UntilTime          uint32
	TotalPages         uint32
	Size               uint32
	Submitted          windows.Systemtime
	Time               uint32
	PagesPrinted       uint32
}

// spoolPrinter is an open printer handle.
type spoolPrinter struct{ h windows.Handle }

func openSpoolPrinter(name string, access uint32) (*spoolPrinter, error) {
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	d := printerDefaults{DesiredAccess: access}
	var h windows.Handle
	r, _, e := procOpenPrinter.Call(uintptr(unsafe.Pointer(n)), uintptr(unsafe.Pointer(&h)), uintptr(unsafe.Pointer(&d)))
	if r == 0 {
		return nil, fmt.Errorf("faxprinter: open %q: %w", name, e)
	}
	return &spoolPrinter{h}, nil
}

func (p *spoolPrinter) Close() { procClosePrinter.Call(uintptr(p.h)) }

// call runs a winspool function that fills a buffer it sizes itself.
func sized(f func(buf *byte, size uint32, needed *uint32) (uintptr, error)) ([]byte, error) {
	var needed uint32
	buf := make([]byte, 4096)
	for range 4 {
		r, err := f(&buf[0], uint32(len(buf)), &needed)
		if r != 0 {
			return buf, nil
		}
		if !errors.Is(err, windows.ERROR_INSUFFICIENT_BUFFER) {
			return nil, err
		}
		buf = make([]byte, needed+256)
	}
	return nil, errors.New("faxprinter: the spooler's answer keeps growing")
}

// Jobs lists the printer's jobs in the order they print.
func (p *spoolPrinter) Jobs() ([]SpoolJob, error) {
	var count uint32
	buf, err := sized(func(b *byte, size uint32, needed *uint32) (uintptr, error) {
		r, _, e := procEnumJobs.Call(uintptr(p.h), 0, 0xFFFF, 2, uintptr(unsafe.Pointer(b)), uintptr(size), uintptr(unsafe.Pointer(needed)), uintptr(unsafe.Pointer(&count)))
		return r, e
	})
	if err != nil {
		return nil, fmt.Errorf("faxprinter: the jobs: %w", err)
	}
	infos := unsafe.Slice((*jobInfo2)(unsafe.Pointer(&buf[0])), count)
	out := make([]SpoolJob, 0, count)
	for _, j := range infos {
		stamp := j.Submitted
		var submitted time.Time
		if stamp.Year != 0 {
			submitted = time.Date(int(stamp.Year), time.Month(stamp.Month), int(stamp.Day), int(stamp.Hour), int(stamp.Minute), int(stamp.Second), int(stamp.Milliseconds)*int(time.Millisecond), time.UTC)
		}
		out = append(out, SpoolJob{ID: j.JobID, Submitted: submitted, Document: windows.UTF16PtrToString(j.Document), User: windows.UTF16PtrToString(j.UserName),
			Status: j.Status, StartTime: j.StartTime, UntilTime: j.UntilTime, Position: j.Position, Pages: j.TotalPages, Printed: j.PagesPrinted, Size: j.Size})
	}
	return out, nil
}

// ControlJob pauses, resumes or restarts a job.
func (p *spoolPrinter) ControlJob(id, command uint32) error {
	r, _, e := procSetJob.Call(uintptr(p.h), uintptr(id), 0, 0, uintptr(command))
	if r == 0 {
		return fmt.Errorf("faxprinter: job %d: %w", id, e)
	}
	return nil
}

func (printer *spoolPrinter) checkAccount(account string) error {
	sid, err := windows.StringToSid(account)
	if err != nil {
		return err
	}
	descriptor, err := windows.GetSecurityInfo(printer.h, windows.SE_PRINTER, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	acl, _, err := descriptor.DACL()
	if err != nil {
		return err
	}
	const required = printerAccessUse | accessDelete
	if acl != nil {
		for index := uint32(0); index < uint32(acl.AceCount); index++ {
			var entry *windows.ACCESS_ALLOWED_ACE
			if err := windows.GetAce(acl, index, &entry); err != nil {
				return err
			}
			if entry.Header.AceType == windows.ACCESS_ALLOWED_ACE_TYPE && entry.Header.AceFlags&windows.INHERIT_ONLY_ACE == 0 &&
				entry.Mask&required == required && sid.Equals((*windows.SID)(unsafe.Pointer(&entry.SidStart))) {
				return nil
			}
		}
	}
	// Not the account's to delete with its own rights (a printer from before others may print to): the
	// administrator's step removes it (P146b (4))
	return fmt.Errorf("%w: the printer does not belong to this account", ErrNeedsAdmin)
}

func deletePrinter(name, account string) error {
	p, err := openSpoolPrinter(name, accessDelete|windows.READ_CONTROL)
	if err != nil {
		if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			return ErrNeedsAdmin
		}
		return err
	}
	defer p.Close()
	if err := p.checkAccount(account); err != nil {
		return err
	}
	if r, _, e := procDeletePrinter.Call(uintptr(p.h)); r == 0 {
		if errors.Is(e, windows.ERROR_ACCESS_DENIED) {
			return ErrNeedsAdmin
		}
		return fmt.Errorf("faxprinter: delete %q: %w", name, e)
	}
	return nil
}

// WindowsQueue is the spooler's queue of the account's printer for the
// spool. The account may pause and resume its own jobs: each job is paused
// as it comes (Hold), and the spool resumes one at a time. A job printed
// while the program is not running finds no spool folder, waits in the
// spooler with an error, and is restarted once the program runs.
func WindowsQueue(printer func() string) SpoolQueue {
	return &winQueue{printer: printer, restarted: map[uint32]time.Time{}, foreign: foreignJobs{system: systemAccountName()}}
}

// systemAccountName is the local system account's name as Windows names
// it here (S-1-5-18; "SYSTEM", or a translated name).
// A lookup that fails falls back to Windows' English name: a job of the
// system never counts as the account's for want of a name.
func systemAccountName() string {
	sid, err := windows.StringToSid("S-1-5-18")
	if err != nil {
		return "SYSTEM"
	}
	name, _, _, err := sid.LookupAccount("")
	if err != nil || name == "" {
		return "SYSTEM"
	}
	return name
}

type winQueue struct {
	printer   func() string
	restarted map[uint32]time.Time
	// foreign are the system's jobs (P146a), blocked while one of them waits
	foreign foreignJobs
	blocked bool
}

// jobs are the account's own jobs in the queue, in the order they print.
func (q *winQueue) jobs() (*spoolPrinter, []SpoolJob, error) {
	p, err := openSpoolPrinter(q.printer(), printerAccessUse)
	if err != nil {
		return nil, nil, err
	}
	jobs, err := p.Jobs()
	if err != nil {
		p.Close()
		return nil, nil, err
	}
	jobs, q.blocked = q.foreign.sort(p, jobs)
	sort.Slice(jobs, func(a, b int) bool { return jobs[a].Position < jobs[b].Position })
	return p, jobs, nil
}

func (q *winQueue) Removed() int { return q.foreign.takeRemoved() }

func (q *winQueue) Document(id uint32) string {
	printer, jobs, err := q.jobs()
	if err != nil {
		return ""
	}
	defer printer.Close()
	for _, job := range jobs {
		if job.ID == id {
			return job.Document
		}
	}
	return ""
}

func (q *winQueue) Snapshot() (map[uint32]time.Time, error) {
	printer, jobs, err := q.jobs()
	if err != nil {
		return nil, err
	}
	defer printer.Close()
	entries := make(map[uint32]time.Time)
	for _, job := range jobs {
		if job.Status&jobDone == 0 {
			entries[job.ID] = job.Submitted
		}
	}
	return entries, nil
}

// HoldAll pauses every job, also one the spooler failed to write while the
// program was away (it shows as printing, with an error).
func (q *winQueue) HoldAll() error {
	p, jobs, err := q.jobs()
	if err != nil {
		return err
	}
	defer p.Close()
	for _, j := range jobs {
		if j.Status&(jobStatusPaused|jobDone) != 0 {
			continue
		}
		if err := p.ControlJob(j.ID, jobControlPause); err != nil {
			return err
		}
	}
	return nil
}

// Hold pauses every job that came since, but the one released and one
// that is being written.
func (q *winQueue) Hold(except uint32) error {
	p, jobs, err := q.jobs()
	if err != nil {
		return err
	}
	defer p.Close()
	for _, j := range jobs {
		// A job that found no spool folder shows as printing with an error: it writes nothing, and is held too
		writing := j.Status&jobStatusPrinting != 0 && j.Status&jobStatusError == 0
		if j.ID == except || writing || j.Status&(jobStatusPaused|jobDone) != 0 {
			continue
		}
		if err := p.ControlJob(j.ID, jobControlPause); err != nil {
			return err
		}
	}
	return nil
}

// Waiting lists the paused jobs in order, or none while a job prints: one
// that failed while the program was away is restarted now.
func (q *winQueue) Waiting() ([]uint32, error) {
	p, jobs, err := q.jobs()
	if err != nil {
		return nil, err
	}
	defer p.Close()
	var out []uint32
	for _, j := range jobs {
		switch {
		case j.Status&jobDone != 0:
		case j.Status&jobStatusPrinting != 0 && j.Status&jobStatusPaused == 0:
			if j.Status&jobStatusError != 0 && time.Since(q.restarted[j.ID]) > 10*time.Second {
				q.restarted[j.ID] = time.Now()
				_ = p.ControlJob(j.ID, jobControlRestart)
			}
			return nil, nil
		case j.Status&jobStatusPaused != 0:
			out = append(out, j.ID)
		}
	}
	return out, nil
}

// Release resumes a job, and restarts one that failed while it was away.
func (q *winQueue) Release(id uint32) error {
	p, jobs, err := q.jobs()
	if err != nil {
		return err
	}
	defer p.Close()
	// Nothing prints into the account's file while another's print could follow it there
	if q.blocked {
		return errAnotherAccountsPrint
	}
	if err := p.ControlJob(id, jobControlResume); err != nil {
		return err
	}
	for _, j := range jobs {
		if j.ID == id && j.Status&jobStatusError != 0 {
			return p.ControlJob(id, jobControlRestart)
		}
	}
	return nil
}

// Done deletes a job whose printout the spool took: the spooler may keep a
// restarted job a while, and it must not print again.
func (q *winQueue) Done(id uint32) error {
	p, err := openSpoolPrinter(q.printer(), printerAccessUse)
	if err != nil {
		return err
	}
	defer p.Close()
	if err := p.ControlJob(id, jobControlDelete); err != nil && !errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return err
	}
	return nil
}

// Printed reports whether the spooler is done with a job: gone from the
// queue, or marked printed or complete and no longer printing.
func (q *winQueue) Printed(id uint32) (bool, error) {
	p, jobs, err := q.jobs()
	if err != nil {
		return false, err
	}
	defer p.Close()
	for _, j := range jobs {
		if j.ID == id {
			return j.Status&jobStatusPrinting == 0 && j.Status&(jobStatusPrinted|jobStatusComplete|jobStatusDeleted) != 0, nil
		}
	}
	return true, nil
}

func (q *winQueue) Has(id uint32) (bool, error) {
	p, jobs, err := q.jobs()
	if err != nil {
		return false, err
	}
	defer p.Close()
	for _, j := range jobs {
		if j.ID == id && j.Status&jobStatusDeleted == 0 {
			return true, nil
		}
	}
	return false, nil
}

// printerDescriptor is a printer's access list as SDDL, by its name: the
// account may read its own printer's (P146a, RC). Each entry is written
// with its full SID (aceSDDL): Windows' own SDDL writes the computer's
// Administrator as LA.
func printerDescriptor(name string) (string, error) {
	sd, err := windows.GetNamedSecurityInfo(name, windows.SE_PRINTER, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return "", err
	}
	// The owner may change the access list whatever it says (P146c (4))
	owner, _, err := sd.Owner()
	if err != nil {
		return "", err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return "", err
	}
	if dacl == nil {
		// No access list at all: everyone may do everything
		return "", errors.New("faxprinter: the printer has no access list")
	}
	var b strings.Builder
	if owner != nil {
		b.WriteString("O:" + owner.String())
	}
	b.WriteString("D:")
	for i := uint32(0); i < uint32(dacl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(dacl, i, &ace); err != nil {
			return "", err
		}
		sid := ""
		if ace.Header.AceType <= 1 {
			sid = (*windows.SID)(unsafe.Pointer(&ace.SidStart)).String()
		}
		b.WriteString(aceSDDL(ace.Header.AceType, ace.Header.AceFlags, uint32(ace.Mask), sid))
	}
	return b.String(), nil
}

// runsElevated reports a program with an administrator's full rights (an
// elevated process, or one where UAC is off): its steps need no prompt. A
// token filtered from an elevated one (the Administrators group for deny
// only) still says it is elevated, so the group itself must be enabled.
func runsElevated() bool {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return false
	}
	admins, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		return false
	}
	member, err := windows.Token(0).IsMember(admins)
	return err == nil && member
}
