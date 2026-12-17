package astconf

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"
	"time"
)

// PendingFile is the file next to the configuration in which Apply keeps
// what it still owes Asterisk: reloads that failed or never ran, and a
// restart for files Asterisk reads only at start. A later Apply, also one
// of a restarted server, reloads what is owed even when no file changed,
// and reports the owed restart until Asterisk has started after the files.
// Asterisk never reads it: no include names it.
const PendingFile = ".neopbx-pending"

// Pending is what Apply still owes Asterisk.
type Pending struct {
	// Reload lists the modules whose reload is owed, in reload order.
	Reload []string `json:"reload"`
	// Held lists the owed reloads the Reloader held back on purpose
	// (ErrReloadHeld): the server, also a new one after a restart, knows
	// they wait for a reason and not for a failure (P154e).
	Held []string `json:"held,omitempty"`
	// RestartFiles lists the files read only at start that changed since
	// Asterisk last started. A restart is owed while it is not empty.
	RestartFiles []string `json:"restart_files"`
	// WrittenAt is when Apply last finished putting files in place while
	// something was owed, RFC 3339 UTC. Asterisk read all of them if it
	// started after it, so the owed reloads are done then.
	WrittenAt time.Time `json:"written_at"`
	// RestartWrittenAt is when Apply last finished putting a file in place
	// that needs a restart. A start after it ends the owed restart. A file
	// written before this field existed has none; WrittenAt counts then.
	RestartWrittenAt time.Time `json:"restart_written_at"`
}

// Empty reports whether nothing is owed.
func (p Pending) Empty() bool { return len(p.Reload) == 0 && len(p.RestartFiles) == 0 }

// unfinished is the time the state file names while Apply puts files in
// place. No start of Asterisk is after it, so a start in that moment,
// which may have read some old files, ends nothing that is owed (#127).
// Apply writes the real time once every file is in place.
var unfinished = time.Date(9999, 12, 31, 23, 59, 59, 999e6, time.UTC)

// restartAt returns the time after which a start ends the owed restart.
func (p Pending) restartAt() time.Time {
	if p.RestartWrittenAt.IsZero() {
		return p.WrittenAt
	}
	return p.RestartWrittenAt
}

// errCorruptPending marks a state file that does not read. Apply then owes
// every reload and a restart, because it cannot tell what was missed.
var errCorruptPending = errors.New("astconf: the pending file does not read")

func readPending(fsys fileSystem, dir string) (Pending, error) {
	b, err := fsys.ReadFile(filepath.Join(dir, PendingFile))
	if errors.Is(err, fs.ErrNotExist) {
		return Pending{}, nil
	}
	if err != nil {
		return Pending{}, fmt.Errorf("astconf: read %s: %w", PendingFile, err)
	}
	var p Pending
	if err := json.Unmarshal(b, &p); err != nil {
		return Pending{}, errCorruptPending
	}
	for _, m := range append(append([]string(nil), p.Reload...), p.Held...) {
		if !reloadable[m] {
			return Pending{}, errCorruptPending
		}
	}
	for _, f := range p.RestartFiles {
		if !canOweRestart(f) {
			return Pending{}, errCorruptPending
		}
	}
	return p, nil
}

// owedForCorrupt is what a state file that does not read stands for.
func owedForCorrupt() Pending {
	p := Pending{Reload: append([]string(nil), reloadOrder...)}
	for name := range fileOwners {
		if canOweRestart(name) {
			p.RestartFiles = append(p.RestartFiles, name)
		}
	}
	sort.Strings(p.RestartFiles)
	return p
}

var reloadable = func() map[string]bool {
	m := map[string]bool{}
	for _, name := range reloadOrder {
		m[name] = true
	}
	return m
}()

// writePending replaces the state file, or removes it when nothing is owed.
// It writes next to the target, flushes, renames and syncs the folder, like
// the configuration files.
func writePending(fsys fileSystem, dir string, p Pending) error {
	target := filepath.Join(dir, PendingFile)
	if p.Empty() {
		if err := fsys.Remove(target); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("astconf: remove %s: %w", PendingFile, err)
		}
		return nil
	}
	p.WrittenAt = p.WrittenAt.UTC().Truncate(time.Millisecond)
	restartAt := ""
	if len(p.RestartFiles) > 0 {
		restartAt = p.restartAt().UTC().Truncate(time.Millisecond).Format("2006-01-02T15:04:05.000Z")
	}
	b, err := json.Marshal(struct {
		Reload           []string `json:"reload"`
		Held             []string `json:"held,omitempty"`
		RestartFiles     []string `json:"restart_files"`
		WrittenAt        string   `json:"written_at"`
		RestartWrittenAt string   `json:"restart_written_at,omitempty"`
	}{nonNil(p.Reload), p.Held, nonNil(p.RestartFiles), p.WrittenAt.Format("2006-01-02T15:04:05.000Z"), restartAt})
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, PendingFile+tmpSuffix)
	_ = fsys.Remove(tmp)
	if err := fsys.WriteFileSync(tmp, append(b, '\n'), FilePerm); err != nil {
		_ = fsys.Remove(tmp)
		return fmt.Errorf("astconf: write %s: %w", PendingFile, err)
	}
	if err := fsys.Rename(tmp, target); err != nil {
		_ = fsys.Remove(tmp)
		return fmt.Errorf("astconf: replace %s: %w", PendingFile, err)
	}
	return fsys.SyncDir(dir)
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// ReadPending returns what Apply still owes the Asterisk that reads dir.
// A state file that does not read counts as owing every reload and a
// restart, like Apply takes it.
func ReadPending(dir string) (Pending, error) {
	p, err := readPending(osFS{}, dir)
	if errors.Is(err, errCorruptPending) {
		return owedForCorrupt(), nil
	}
	return p, err
}

// AsteriskStarted tells the configuration folder when the running Asterisk
// started. When that is after the files that are owed were put in place,
// Asterisk read every one of them at its start: nothing is owed any more
// and the state file is removed. It returns what is still owed. The server
// calls it whenever it learns Asterisk's start time, for example after it
// restarted Asterisk or connected to ARI.
func AsteriskStarted(dir string, startedAt time.Time) (Pending, error) {
	return asteriskStarted(osFS{}, dir, startedAt)
}

func asteriskStarted(fsys fileSystem, dir string, startedAt time.Time) (Pending, error) {
	p, err := readPending(fsys, dir)
	corrupt := errors.Is(err, errCorruptPending)
	if err != nil && !corrupt {
		return p, err
	}
	if corrupt {
		// Nothing tells when the files were written; only a start after
		// now proves they were read, so everything is owed from now on.
		p = owedForCorrupt()
		p.WrittenAt = time.Now()
		return p, writePending(fsys, dir, p)
	}
	if p.Empty() {
		return p, nil
	}
	// The reloads and the restart each end with a start after the files
	// they are owed for were in place.
	left := p
	if startedAt.After(p.WrittenAt) {
		left.Reload, left.Held = nil, nil
	}
	if startedAt.After(p.restartAt()) {
		left.RestartFiles = nil
		left.RestartWrittenAt = time.Time{}
	}
	if samePending(left, p) {
		return p, nil
	}
	if left.Empty() {
		left = Pending{}
	}
	if err := writePending(fsys, dir, left); err != nil {
		return p, err
	}
	return left, nil
}
