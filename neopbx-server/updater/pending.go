package updater

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"golang.org/x/sys/unix"
)

// ExitRestart is the exit status that asks the supervisor to start the
// process again.
const ExitRestart = 3

// MaxStarts is how many starts a new binary gets to become ready; the
// next one puts the previous binary back.
const MaxStarts = 3

// Marker is <binary>.update-pending.json: a swapped binary that has not
// become ready yet.
type Marker struct {
	From       string    `json:"from"`
	To         string    `json:"to"`
	PrevSHA256 string    `json:"prev_sha256"`
	Starts     int       `json:"starts"`
	DataDir    string    `json:"data_dir"`
	At         time.Time `json:"at"`
}

// The outcomes of an install.
const (
	OutcomeInstalled  = "installed"
	OutcomeRolledBack = "rolled_back"
	OutcomeFailed     = "failed"
	// OutcomeWentBack: the VM image went back to the version before, as
	// an admin asked.
	OutcomeWentBack = "went_back"
)

// Result is the outcome of the last install, DATA_DIR/updates/result.json.
type Result struct {
	From    string    `json:"from"`
	To      string    `json:"to"`
	Outcome string    `json:"outcome"`
	At      time.Time `json:"at"`
	// Error is the reason of a failure, in English for the log; the
	// console shows the outcome in the reader's language.
	Error string `json:"error,omitempty"`
	// Reason is what the console words besides the outcome (ReasonNoSpace
	// and the others below), "" for nothing; NeedBytes and
	// FreeBytes go with ReasonNoSpace.
	Reason    string `json:"reason,omitempty"`
	NeedBytes int64  `json:"need_bytes,omitempty"`
	FreeBytes int64  `json:"free_bytes,omitempty"`
}

// The reasons the console words.
const (
	// ReasonNoSpace is an update the disk had no room for; nothing changed.
	ReasonNoSpace = "no_space"
	// ReasonIncomplete is an installed server whose update failed in a
	// later step (Asterisk, the link to it, the VM image's own files).
	ReasonIncomplete = "incomplete"
	// ReasonAsteriskWaits is an installed update whose new Asterisk build
	// waits: calls were up, so the build before keeps running.
	ReasonAsteriskWaits = "asterisk_waits"
	// ReasonSourceFailed is a release source that did not answer.
	ReasonSourceFailed = "source_failed"
	// ReasonBadRelease is a release whose files or signature do not check.
	ReasonBadRelease = "bad_release"
)

// reasonOf is the reason the console words for an update err stopped before
// it changed anything.
func reasonOf(err error) string {
	switch {
	case errors.Is(err, ErrSource):
		return ReasonSourceFailed
	case errors.Is(err, ErrBadSignature), errors.Is(err, ErrBadManifest), errors.Is(err, ErrBadBinary), errors.Is(err, ErrBadBundle):
		return ReasonBadRelease
	}
	return ""
}

// WriteMarker writes the marker beside the binary.
func WriteMarker(p Paths, m Marker) error { return writeJSON(p.Pending, m) }

// ReadMarker reads the marker; fs.ErrNotExist when there is none.
func ReadMarker(p Paths) (Marker, error) {
	var m Marker
	err := readJSON(p.Pending, &m)
	return m, err
}

// WriteResult records an outcome in the data folder.
func WriteResult(dataDir string, r Result) error {
	if err := makeFolder(UpdatesDir(dataDir)); err != nil {
		return err
	}
	return writeJSON(filepath.Join(UpdatesDir(dataDir), "result.json"), r)
}

// LastResult is the outcome of the last install, nil when there is none.
func LastResult(dataDir string) *Result {
	var r Result
	if err := readJSON(filepath.Join(UpdatesDir(dataDir), "result.json"), &r); err != nil {
		return nil
	}
	return &r
}

// Startup is what StartupCheck found.
type Startup struct {
	// RolledBack means the previous binary is back in place: the process
	// must end with ExitRestart before it opens anything.
	RolledBack bool
	// Pending is the update waiting for this start to become ready.
	Pending *Marker
	paths   Paths
}

// StartupCheck runs first when the server starts. When a swapped binary
// waits to become ready it counts this start; the start after MaxStarts
// puts the previous binary back and records the outcome. It never stops
// a start for its own trouble: what it cannot read it logs and leaves.
// putBack, when not nil, first puts the database from before the update back
// if the new version's is in place already; a cut in between leaves the new
// binary, whose next start comes here again.
func StartupCheck(exe string, logf func(string, ...any), now time.Time, putBack func(Marker) error) Startup {
	p, err := PathsOf(exe)
	if err != nil {
		return Startup{}
	}
	m, err := ReadMarker(p)
	if errors.Is(err, fs.ErrNotExist) {
		return Startup{paths: p}
	}
	if err != nil {
		logf("WARN: update: the pending marker %s does not read, removed: %v", p.Pending, err)
		_ = os.Remove(p.Pending)
		return Startup{paths: p}
	}
	m.Starts++
	if m.Starts <= MaxStarts {
		if err := WriteMarker(p, m); err != nil {
			logf("WARN: update: count the start in %s: %v", p.Pending, err)
		}
		logf("Update to %s: start %d of %d", m.To, m.Starts, MaxStarts)
		return Startup{Pending: &m, paths: p}
	}
	res := Result{From: m.From, To: m.To, Outcome: OutcomeRolledBack, At: now.UTC(),
		Error: "the new binary did not become ready in " + strconv.Itoa(MaxStarts) + " starts"}
	if putBack != nil {
		if err := putBack(m); err != nil {
			logf("ERROR: update: the database from before %s cannot be put back: %v", m.To, err)
		}
	}
	if err := RollBack(p, m.PrevSHA256); err != nil {
		logf("ERROR: update: %s did not start and the previous binary cannot be put back: %v", m.To, err)
		res.Outcome, res.Error = OutcomeFailed, res.Error+"; the previous binary could not be put back: "+err.Error()
		_ = os.Remove(p.Pending)
		if m.DataDir != "" {
			_ = WriteResult(m.DataDir, res)
		}
		return Startup{paths: p}
	}
	_ = os.Remove(p.Pending)
	if m.DataDir != "" {
		_ = WriteResult(m.DataDir, res)
	}
	logf("ERROR: update: %s did not start %d times; %s is back in place", m.To, MaxStarts, m.From)
	return Startup{RolledBack: true, paths: p}
}

// Ready ends a pending update once the server listens and its database is
// migrated: the marker goes and the outcome is recorded. It answers the
// marker it ended, nil when there was none.
func (s Startup) Ready(now time.Time) *Marker {
	if s.Pending == nil {
		return nil
	}
	_ = os.Remove(s.paths.Pending)
	s.paths.Settled()
	if s.Pending.DataDir != "" {
		_ = WriteResult(s.Pending.DataDir, Result{From: s.Pending.From, To: s.Pending.To, Outcome: OutcomeInstalled, At: now.UTC()})
	}
	return s.Pending
}

// writeJSON writes v to path through a new file beside it. The update
// service of a native install runs as root and writes into the data
// folder, which the server's account owns: the new file is made with
// O_EXCL, so a link put there is never followed, and it gets the folder's
// owner, so the server can read it.
func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	dir, err := openFolder(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer unix.Close(dir)
	name := filepath.Base(path)
	tmp := name + ".tmp"
	_ = unix.Unlinkat(dir, tmp, 0)
	fd, err := unix.Openat(dir, tmp, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC, 0o640)
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(fd), path+".tmp")
	_, err = f.Write(data)
	if err == nil {
		err = giveFolderOwner(f, filepath.Dir(path))
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = unix.Renameat(dir, tmp, dir, name)
	}
	if err != nil {
		_ = unix.Unlinkat(dir, tmp, 0)
	}
	return err
}

// makeFolder makes a folder of the data folder, owned like its parent
// when root makes it.
func makeFolder(dir string) error {
	if info, err := os.Lstat(dir); err == nil {
		if !info.IsDir() {
			return errors.New("the updates folder must be a directory, not a file or link")
		}
		return nil
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	fd, err := openFolder(dir)
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(fd), dir)
	defer f.Close()
	return giveFolderOwner(f, filepath.Dir(dir))
}

func readJSON(path string, v any) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return decodeJSON(f, v)
}

func decodeJSON(file *os.File, value any) error {
	return json.NewDecoder(&limited{f: file, n: 64 << 10}).Decode(value)
}

type limited struct {
	f *os.File
	n int64
}

func (l *limited) Read(p []byte) (int, error) {
	if l.n <= 0 {
		return 0, errors.New("file too large")
	}
	if int64(len(p)) > l.n {
		p = p[:l.n]
	}
	n, err := l.f.Read(p)
	l.n -= int64(n)
	return n, err
}
