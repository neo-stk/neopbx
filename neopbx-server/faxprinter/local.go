package faxprinter

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/fax/document"
	"github.com/neodeskapp/neopbx/neopbx-server/fax/paper"
	"github.com/neodeskapp/neopbx/neopbx-server/ipp"
)

// The other direction (docs/fax.md, Through a computer): the app prints the
// faxes its server receives on this computer's printers. The program writes a
// job down before the computer's print system gets it, so a job it is given a
// second time is followed and not printed again.

// LocalPrinter is a printer of this computer.
type LocalPrinter struct {
	// Name is the system's, Label what people see.
	Name  string `json:"name"`
	Label string `json:"label"`
	Model string `json:"model"`
}

// LocalJob is a fax to print.
type LocalJob struct {
	// ID is the server's: its number and a part no other server and no restored
	// one gives again.
	ID       string
	Printer  string
	Copies   int
	TwoSided bool
	// PDF is the fax as the server keeps it.
	PDF []byte
}

// LocalState is how far a job is, as the server takes it: printing, printed,
// failed or unsure, with a reason of the server's list.
type LocalState struct {
	State  string `json:"state"`
	Reason string `json:"reason"`
}

// The states.
const (
	localPrinting = "printing"
	localPrinted  = "printed"
	localFailed   = "failed"
	localUnsure   = "unsure"
)

func (s LocalState) final() bool { return s.State != localPrinting }

// localEntry is a job in the journal. It is there from the moment before the
// print system gets the document.
type localEntry struct {
	Printer string `json:"printer"`
	Name    string `json:"name"`
	// Job is the print system's number, 0 while it is not known.
	Job uint32    `json:"job"`
	At  time.Time `json:"at"`
	// Taken: the print system has the document for certain.
	Taken bool `json:"taken"`
	// Kept: the print system keeps the job once it is printed, so one that is
	// gone was deleted.
	Kept bool `json:"kept,omitempty"`
	// Waits: nothing of it is with the print system. Tries counts how often it
	// was given, also when the program ended over it.
	Waits bool `json:"waits,omitempty"`
	Tries int  `json:"tries,omitempty"`
	// End is how it ended, nil while it goes on.
	End *LocalState `json:"end,omitempty"`
}

// localSystem is the computer's print system.
type localSystem interface {
	Printers(ctx context.Context) ([]LocalPrinter, error)
	// Ready says why a printer takes nothing now, "" when it does.
	Ready(ctx context.Context, printer string) (reason string)
	// Give hands the document over. number runs with the job's number, and
	// whether it is kept, before the document goes. An error with again set
	// printed nothing for certain.
	Give(ctx context.Context, j LocalJob, name string, number func(id uint32, kept bool) error) (again bool, err error)
	// Follow says how a job is that was given, by its number or its name.
	Follow(ctx context.Context, e localEntry) (LocalState, bool, error)
	// Cancel takes a job back that was given; one that is gone is no error.
	// untouched is whether the print system says that it never began with it.
	Cancel(ctx context.Context, e localEntry) (untouched bool, err error)
}

// Local prints for the app. Dir is its folder for the printer. For names the
// phone system and the account there it prints for: each has a journal and a
// computer id of its own, so none hears of another's jobs or printers.
type Local struct {
	Dir    string
	For    string
	system localSystem
	pause  time.Duration
}

// NewLocal is this computer's print system with the journal of one phone system
// and account in dir.
func NewLocal(dir, whom string) *Local {
	return &Local{Dir: dir, For: whom, system: newLocalSystem(), pause: 2 * time.Second}
}

func (l *Local) folder() string {
	// Whatever the name holds, the folder is one below paper
	sum := sha256.Sum256([]byte(l.For))
	return filepath.Join(l.Dir, "paper", hex.EncodeToString(sum[:16]))
}

var reLocalJob = regexp.MustCompile(`^[0-9]{1,19}-[0-9a-f]{12}$`)

func (l *Local) entryFile(id string) string { return filepath.Join(l.folder(), id+".json") }

// writeWhole writes a file so that it is there whole or not at all, also after
// the computer lost its power.
func writeWhole(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".new-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func (l *Local) write(id string, e localEntry) error {
	raw, err := json.Marshal(e)
	if err != nil {
		return err
	}
	return writeWhole(l.entryFile(id), raw)
}

func (l *Local) read(id string) (localEntry, bool, error) {
	var e localEntry
	raw, err := os.ReadFile(l.entryFile(id))
	if errors.Is(err, os.ErrNotExist) {
		return e, false, nil
	}
	if err != nil {
		return e, false, err
	}
	return e, true, json.Unmarshal(raw, &e)
}

// localKeep is how long the journal remembers a job: longer than the server
// offers one.
const localKeep = 60 * 24 * time.Hour

// LocalOffer is this computer as the app reports it.
type LocalOffer struct {
	Computer string         `json:"computer"`
	Name     string         `json:"name"`
	Printers []LocalPrinter `json:"printers"`
	// Held are the jobs in the journal without an end: the print system may
	// still have them.
	Held []string `json:"held"`
}

// Offer lists the printers of this computer and names it. The id lives beside
// the journal: without the journal the computer is a new one, and no job of the
// old one is printed again.
func (l *Local) Offer(ctx context.Context) (LocalOffer, error) {
	o := LocalOffer{Printers: []LocalPrinter{}, Held: []string{}}
	file := filepath.Join(l.folder(), "computer")
	raw, err := os.ReadFile(file)
	id := strings.TrimSpace(string(raw))
	if err != nil || len(id) != 32 {
		b := make([]byte, 16)
		_, _ = rand.Read(b)
		id = hex.EncodeToString(b)
		if err := writeWhole(file, []byte(id+"\n")); err != nil {
			return o, err
		}
	}
	entries, _ := os.ReadDir(l.folder())
	for _, e := range entries {
		if info, err := e.Info(); err == nil && (strings.HasSuffix(e.Name(), ".json") || strings.HasSuffix(e.Name(), ".lock")) && time.Since(info.ModTime()) > localKeep {
			_ = os.Remove(filepath.Join(l.folder(), e.Name()))
			continue
		}
		job, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || !reLocalJob.MatchString(job) {
			continue
		}
		if x, there, err := l.read(job); err == nil && there && x.End == nil {
			o.Held = append(o.Held, job)
		}
	}
	name, _ := os.Hostname()
	o.Computer, o.Name = id, strings.TrimSuffix(name, ".local")
	list, err := l.system.Printers(ctx)
	if list != nil {
		o.Printers = list
	}
	return o, err
}

// Drop takes a job back that the server wants no more: its fax was deleted, or
// is printed elsewhere. The journal keeps its end, so it is never printed here.
// What the print system had may be on paper, unless it says that it never began.
func (l *Local) Drop(ctx context.Context, id string) error {
	if !reLocalJob.MatchString(id) {
		return errors.New("faxprinter: not a job")
	}
	lock, err := l.lock(ctx, id)
	if err != nil {
		return err
	}
	defer lock.Close()
	e, there, err := l.read(id)
	if err != nil || there && e.End != nil {
		return err
	}
	end := LocalState{localFailed, "cancelled_there"}
	if there && !e.Waits {
		untouched, err := l.system.Cancel(ctx, e)
		if err != nil {
			return err
		}
		if !untouched {
			end = LocalState{localUnsure, ""}
		}
		if s, nothing, err := l.system.Follow(ctx, e); err == nil && !nothing && s.State == localPrinted {
			end = s
		}
	}
	e.End = &end
	return l.write(id, e)
}

// lock waits until no other program is at a job: one of an app that ended may
// still be.
func (l *Local) lock(ctx context.Context, id string) (*os.File, error) {
	if err := os.MkdirAll(l.folder(), 0o700); err != nil {
		return nil, err
	}
	for {
		lock, err := lockFile(filepath.Join(l.folder(), id+".lock"))
		if lock != nil || err != nil {
			return lock, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(l.pause):
		}
	}
}

// localTries is how often a fax is given to the print system that refuses it, or
// that ends the program.
const localTries = 3

// offers reports whether this computer offers a printer. The server names only
// what the computer offered; another name could be the printer that sends faxes,
// one that writes files, or one on a computer elsewhere.
func (l *Local) offers(ctx context.Context, printer string) (bool, error) {
	list, err := l.system.Printers(ctx)
	return slices.ContainsFunc(list, func(p LocalPrinter) bool { return p.Name == printer }), err
}

// refusedLocally reports a refusal of this fax and no trouble with the printer.
func refusedLocally(err error) bool {
	var refused *ipp.StatusError
	return errors.As(err, &refused) && !ipp.Later(err) || errors.Is(err, paper.ErrFormat)
}

// Print prints a job, or follows it when the journal has it, and reports each
// change until it ended.
func (l *Local) Print(ctx context.Context, j LocalJob, report func(LocalState)) error {
	if !reLocalJob.MatchString(j.ID) {
		return errors.New("faxprinter: not a job")
	}
	last := LocalState{}
	tell := func(s LocalState) {
		if s != last {
			last = s
			report(s)
		}
	}
	end := func(e localEntry, s LocalState) error {
		e.End = &s
		err := l.write(j.ID, e)
		tell(s)
		return err
	}
	wait := func(d time.Duration) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(d):
			return nil
		}
	}
	lock, err := l.lock(ctx, j.ID)
	if err != nil {
		return err
	}
	defer lock.Close()
	for {
		e, there, err := l.read(j.ID)
		if err != nil {
			return err
		}
		if e.End != nil {
			tell(*e.End)
			return nil
		}
		if !there || e.Waits {
			if e.Tries >= localTries {
				return end(e, LocalState{localFailed, "gave_up"})
			}
			offered, err := l.offers(ctx, j.Printer)
			reason := "stopped"
			if err == nil && !offered {
				reason = "missing"
			} else if err == nil {
				reason = l.system.Ready(ctx, j.Printer)
			}
			if reason != "" {
				tell(LocalState{localPrinting, reason})
				if err := wait(10 * l.pause); err != nil {
					return err
				}
				continue
			}
			e = localEntry{Printer: j.Printer, Name: "NeoPBX fax " + j.ID, At: time.Now().UTC(), Tries: e.Tries + 1}
			if err := l.write(j.ID, e); err != nil {
				return err
			}
			tell(LocalState{localPrinting, ""})
			again, err := l.system.Give(ctx, j, e.Name, func(n uint32, kept bool) error { e.Job, e.Kept = n, kept; return l.write(j.ID, e) })
			switch {
			case err == nil:
				e.Taken = true
				if err := l.write(j.ID, e); err != nil {
					return err
				}
			case errors.Is(err, document.ErrUnsupported), errors.Is(err, document.ErrCorrupt), errors.Is(err, document.ErrTooLarge):
				return end(e, LocalState{localFailed, "no_document"})
			case again:
				// Nothing of it was printed: it starts anew, unless the print
				// system refuses this fax each time, which holds up the next one
				if !refusedLocally(err) {
					e.Tries--
				}
				if err := l.write(j.ID, localEntry{Waits: true, Tries: e.Tries}); err != nil {
					return err
				}
				if e.Tries >= localTries {
					continue
				}
				tell(LocalState{localPrinting, "busy"})
				if err := wait(10 * l.pause); err != nil {
					return err
				}
				continue
			}
		}
		s, nothing, err := l.system.Follow(ctx, e)
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case err != nil:
			tell(LocalState{localPrinting, "stopped"})
		case nothing:
			if err := l.write(j.ID, localEntry{Waits: true, Tries: e.Tries}); err != nil {
				return err
			}
			continue
		case s.final():
			return end(e, s)
		default:
			tell(s)
		}
		if err := wait(l.pause); err != nil {
			return err
		}
	}
}

// localLimits are the server's for a document to print: a fax with its cover.
var localLimits = document.Limits{MaxPages: 400, MaxPagePixels: document.ReceiveLimits.MaxPagePixels}

// localPages are the pages of a job, read one at a time.
func localPages(j LocalJob) (document.Pages, error) {
	return document.OpenPDF(bytes.NewReader(j.PDF), int64(len(j.PDF)), localLimits)
}
