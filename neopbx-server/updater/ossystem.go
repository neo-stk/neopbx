package updater

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

// The VM image's own system (docs/vm-image.md, #818): Debian's security
// updates install by themselves in a window each night. A root timer writes
// what the system says into DATA_DIR/updates/os-status.json for the
// console; the console writes the window and whether the VM may restart by
// itself into os-request.json, which the root unit carries out, as it does
// for updates and SSH. The root unit checks the request again.
const (
	osStatusFile  = "os-status.json"
	osRequestFile = "os-request.json"
	// MaxOSWaiting is how many waiting updates the status names
	MaxOSWaiting = 300
)

// OSSettings are the update window's settings.
type OSSettings struct {
	// WindowStart is the hour, 0 to 23 in the VM's time zone, the
	// window starts at. Security updates start in its first hour.
	WindowStart int `json:"window_start"`
	// WindowHours is how long the window lasts, 1 to MaxOSWindowHours: a
	// restart an update needs waits in it until no call is up.
	WindowHours int `json:"window_hours"`
	// Restart lets the VM restart in the window when an update needs it.
	Restart bool `json:"restart"`
}

// MaxOSWindowHours is the longest window.
const MaxOSWindowHours = 8

// DefaultOSSettings are the image's: 03:00 to 06:00, restart allowed.
var DefaultOSSettings = OSSettings{WindowStart: 3, WindowHours: 3, Restart: true}

// ErrOSSettings is a window that does not start at an hour from 0 to 23 or
// does not last 1 to 8 hours.
var ErrOSSettings = errors.New("the window starts at a full hour from 0 to 23 and lasts 1 to 8 hours")

// Check refuses settings the root unit would not write.
func (s OSSettings) Check() error {
	if s.WindowStart < 0 || s.WindowStart > 23 || s.WindowHours < 1 || s.WindowHours > MaxOSWindowHours {
		return ErrOSSettings
	}
	return nil
}

// InWindow reports whether t, in the VM's time zone, is in the window; a
// window may run past midnight.
func (s OSSettings) InWindow(t time.Time) bool {
	return (t.Hour()-s.WindowStart+24)%24 < s.WindowHours
}

// OSRequest is what the console asked for.
type OSRequest struct {
	OSSettings
	By string    `json:"by"`
	At time.Time `json:"at"`
}

// OSPackage is an update that waits.
type OSPackage struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	// Security is an update from Debian's security archive, which the
	// window installs; the others wait for a new image
	Security bool `json:"security"`
	// Since is when the status first saw it waiting
	Since time.Time `json:"since"`
}

// OSStatus is what the root timer saw last.
type OSStatus struct {
	At       time.Time  `json:"at"`
	Settings OSSettings `json:"settings"`
	// Updates and SecurityUpdates count the updates the package lists
	// offer; SecuritySince is when the oldest waiting security update was
	// first seen, nil when none waits
	Updates         int        `json:"updates"`
	SecurityUpdates int        `json:"security_updates"`
	SecuritySince   *time.Time `json:"security_since"`
	// Waiting are the updates themselves, security updates first and the
	// oldest first, at most MaxOSWaiting of them: an image left alone for
	// long has hundreds
	Waiting []OSPackage `json:"waiting"`
	// LastRun is when unattended-upgrades last ran; nil for never
	LastRun *time.Time `json:"last_run"`
	// RestartNeeded is an installed update that takes effect at the next
	// start; RestartPackages names them, RestartSince is since when
	RestartNeeded   bool       `json:"restart_needed"`
	RestartPackages []string   `json:"restart_packages"`
	RestartSince    *time.Time `json:"restart_since"`
	// RestartHold is why the restart unit last let the window pass without
	// the restart; nil when no restart waits or it never held one
	RestartHold *OSRestartHold `json:"restart_hold"`
	// LastRestart is the restart unit's last restart, nil for none
	LastRestart  *OSRestart `json:"last_restart"`
	ClockSynced  bool       `json:"clock_synced"`
	JournalBytes int64      `json:"journal_bytes"`
	// Error is what the root timer could not read, in English
	Error string `json:"error,omitempty"`
}

// openRegular opens name in dir for reading the way root must open what
// the server's account could have written: the folder without following a
// link, the file without following one and without blocking (a FIFO), and
// only a regular file.
func openRegular(dir, name string) (*os.File, error) {
	fd, err := openFolder(dir)
	if err != nil {
		return nil, err
	}
	defer unix.Close(fd)
	ffd, err := unix.Openat(fd, name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(ffd), filepath.Join(dir, name))
	if info, err := file.Stat(); err != nil || !info.Mode().IsRegular() {
		file.Close()
		return nil, fmt.Errorf("%s must be a regular file", name)
	}
	return file, nil
}

// readJSONIn reads name in dir through openRegular, at most 64 KiB.
func readJSONIn(dir, name string, v any) error {
	file, err := openRegular(dir, name)
	if err != nil {
		return err
	}
	defer file.Close()
	return decodeJSON(file, v)
}

// WriteOSRequest writes a request; a newer one replaces one the root unit
// has not taken yet.
func WriteOSRequest(dataDir string, r OSRequest) error {
	if err := r.Check(); err != nil {
		return err
	}
	if err := makeFolder(UpdatesDir(dataDir)); err != nil {
		return err
	}
	return writeJSON(filepath.Join(UpdatesDir(dataDir), osRequestFile), r)
}

// OSRequestWaits reports whether the root unit has a request to take.
func OSRequestWaits(dataDir string) bool {
	_, err := os.Lstat(filepath.Join(UpdatesDir(dataDir), osRequestFile))
	return err == nil
}

// TakeOSRequest reads the request and removes it, so it is taken once;
// its settings are checked again. fs.ErrNotExist when there is none.
func TakeOSRequest(dataDir string) (OSRequest, error) {
	var r OSRequest
	dir, err := openFolder(UpdatesDir(dataDir))
	if err != nil {
		return r, err
	}
	defer unix.Close(dir)
	fd, err := unix.Openat(dir, osRequestFile, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if err != nil {
		return r, err
	}
	file := os.NewFile(uintptr(fd), osRequestFile)
	defer file.Close()
	_ = unix.Unlinkat(dir, osRequestFile, 0)
	if info, err := file.Stat(); err != nil || !info.Mode().IsRegular() {
		return r, errors.New("the system settings request must be a regular file")
	}
	if err := decodeJSON(file, &r); err != nil {
		return r, err
	}
	return r, r.Check()
}

// WriteOSStatus writes the console's copy of what the root timer saw.
func WriteOSStatus(dataDir string, s OSStatus) error {
	if err := makeFolder(UpdatesDir(dataDir)); err != nil {
		return err
	}
	return writeJSON(filepath.Join(UpdatesDir(dataDir), osStatusFile), s)
}

// WriteOSStatusIn writes os-status.json into dir, root's own folder,
// readable by root alone.
func WriteOSStatusIn(dir string, s OSStatus) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return writeJSON(filepath.Join(dir, osStatusFile), s)
}

// Record reads the system's state and writes it twice: into ownDir, root's
// own folder, and into the console's copy in dataDir. Since when each
// update waits carries over from the copy in ownDir. The server's account
// owns the console's copy and can rewrite it, so root never reads that one:
// a rewritten copy shows on the console page until the next run at most and
// never reaches root's own state.
func (a OSAccess) Record(ctx context.Context, ownDir, dataDir string) (OSStatus, error) {
	st := a.Status(ctx, ReadOSStatusIn(ownDir))
	if st.RestartNeeded {
		st.RestartHold = readOSRestartHold(ownDir)
	}
	st.LastRestart = readOSRestartLast(ownDir)
	if err := WriteOSStatusIn(ownDir, st); err != nil {
		return st, fmt.Errorf("keep the system's state: %w", err)
	}
	if err := WriteOSStatus(dataDir, st); err != nil {
		return st, fmt.Errorf("record the system's state: %w", err)
	}
	return st, nil
}

// ReadOSStatus is the copy for the console of what the root timer saw
// last; nil before it ran. Root never reads it: its own copy is in its own
// folder (ReadOSStatusIn).
func ReadOSStatus(dataDir string) *OSStatus {
	return ReadOSStatusIn(UpdatesDir(dataDir))
}

// ReadOSStatusIn reads os-status.json in dir; nil when there is none.
func ReadOSStatusIn(dir string) *OSStatus {
	var s OSStatus
	if err := readJSONIn(dir, osStatusFile, &s); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return &OSStatus{Error: fmt.Sprintf("the status file does not read: %v", err)}
	}
	return &s
}
