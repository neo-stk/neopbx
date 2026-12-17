package updater

import (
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
)

// OSSettings are the update window's settings.
type OSSettings struct {
	// WindowStart is the hour, 0 to 23 in the VM's time zone, the
	// window starts at; it lasts an hour.
	WindowStart int `json:"window_start"`
	// Restart lets the VM restart in the window when an update needs it.
	Restart bool `json:"restart"`
}

// DefaultOSSettings are the image's: 03:00, restart allowed.
var DefaultOSSettings = OSSettings{WindowStart: 3, Restart: true}

// ErrOSSettings is a window outside 0 to 23.
var ErrOSSettings = errors.New("the window starts at a full hour from 0 to 23")

// Check refuses settings the root unit would not write.
func (s OSSettings) Check() error {
	if s.WindowStart < 0 || s.WindowStart > 23 {
		return ErrOSSettings
	}
	return nil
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
	At       time.Time `json:"at"`
	Settings OSSettings `json:"settings"`
	// Waiting are the updates the package lists offer
	Waiting []OSPackage `json:"waiting"`
	// LastRun is when unattended-upgrades last ran; nil for never
	LastRun *time.Time `json:"last_run"`
	// RestartNeeded is an installed update that takes effect at the next
	// start; RestartPackages names them
	RestartNeeded   bool     `json:"restart_needed"`
	RestartPackages []string `json:"restart_packages"`
	ClockSynced     bool     `json:"clock_synced"`
	JournalBytes    int64    `json:"journal_bytes"`
	// Error is what the root timer could not read, in English
	Error string `json:"error,omitempty"`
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

// WriteOSStatus records what the root timer saw.
func WriteOSStatus(dataDir string, s OSStatus) error {
	if err := makeFolder(UpdatesDir(dataDir)); err != nil {
		return err
	}
	return writeJSON(filepath.Join(UpdatesDir(dataDir), osStatusFile), s)
}

// ReadOSStatus is what the root timer saw last; nil before it ran.
func ReadOSStatus(dataDir string) *OSStatus {
	var s OSStatus
	if err := readJSON(filepath.Join(UpdatesDir(dataDir), osStatusFile), &s); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return &OSStatus{Error: fmt.Sprintf("the status file does not read: %v", err)}
	}
	return &s
}
