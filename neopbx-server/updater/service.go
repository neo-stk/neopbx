package updater

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

// The kinds of install.
const (
	KindBinary = "binary"
	KindNative = "native"
	KindDocker = "docker"
	// KindAppliance is the VM image (docs/vm-image.md): a native install
	// whose root unit installs the whole appliance.
	KindAppliance = "appliance"
)

// ByRootUnit reports whether a root unit installs what the console asks
// for: the server writes a request and does not touch its binary.
func ByRootUnit(kind string) bool { return kind == KindNative || kind == KindAppliance }

// ResolveKind turns the setting (auto, binary, native, docker, appliance)
// into a kind: auto is docker inside a container, else binary.
func ResolveKind(setting string, inContainer func() bool) string {
	switch setting {
	case KindBinary, KindNative, KindDocker, KindAppliance:
		return setting
	}
	if inContainer != nil && inContainer() {
		return KindDocker
	}
	return KindBinary
}

// InContainer reports whether the process runs in a Docker container.
func InContainer() bool {
	_, err := os.Stat("/.dockerenv")
	return err == nil
}

// The states of the service.
const (
	StateIdle        = "idle"
	StateDownloading = "downloading"
	StateRestarting  = "restarting"
	StateRequested   = "requested"
	// StateInstalling: the VM image's root unit is installing (Progress).
	StateInstalling = "installing"
)

// Errors of an install the routes answer with their own codes.
var (
	ErrNothingNewer  = errors.New("there is no newer release")
	ErrByManager     = errors.New("this install is updated by its manager")
	ErrBusy          = errors.New("an update is already running")
	ErrNotWritable   = errors.New("the binary's folder cannot be written")
	ErrNotNewer      = errors.New("the release is not newer than the running version")
	ErrRequestExists = errors.New("an update is already requested")
	ErrNoPrevious    = errors.New("there is no version before the last update to go back to")
)

// Options configure a Service.
type Options struct {
	Source  Source
	Channel string
	Kind    string
	DataDir string
	// Version is the running version.
	Version string
	// Database is the SQLite database the server copies at an update, ""
	// when it copies none (PostgreSQL, or a manager that makes a backup).
	Database string
	// Exe finds the running binary; nil is os.Executable.
	Exe func() (string, error)
	// Restart asks the process to restart (exit status 3).
	Restart func()
	Now     func() time.Time
	// GOOS and GOARCH name the platform; empty is the running one.
	GOOS, GOARCH string
}

// Service is the updater of a running server.
type Service struct {
	o Options

	mu        sync.Mutex
	state     string
	checkedAt time.Time
	available *Release
	checkErr  error
}

// New makes a service.
func New(o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Exe == nil {
		o.Exe = os.Executable
	}
	if o.GOOS == "" {
		o.GOOS, o.GOARCH = runtime.GOOS, runtime.GOARCH
	}
	if o.Channel == "" {
		o.Channel = ChannelStable
	}
	return &Service{o: o, state: StateIdle}
}

// Status is what the Updates page shows.
type Status struct {
	Version       string
	Kind          string
	Channel       string
	KeyConfigured bool
	State         string
	CheckedAt     time.Time
	Available     *Release
	CheckErr      error
	// Writable says whether the binary's folder takes a swap (kind binary).
	Writable bool
	Last     *Result
	// Requested is the version a native install was asked for and has not
	// installed yet, "" for none.
	Requested string
	// RequestedAction is the action of that request (install, go_back).
	RequestedAction string
	// Progress is the step the root unit is at (VM image or Docker host
	// updater), nil when it runs nothing.
	Progress *Progress
	// Room is the disk space for the copy of the database, nil when the
	// server copies none or it cannot be measured.
	Room *Room
	// DockerHelper reports whether a Docker install's host path unit is
	// active (DATA_DIR/updates/docker-updater.json).
	DockerHelper bool
}

const (
	dockerUpdaterFile     = "docker-updater.json"
	maxDockerUpdaterBytes = 4096
)

// DockerHelperStatus reports whether the host's Docker update path unit
// is installed for dataDir (DATA_DIR/updates/docker-updater.json) and,
// when it is, the previous version Go back would put back. Symlinks and
// oversized or malformed files are ignored.
func DockerHelperStatus(dataDir string) (enabled bool, previousVersion string) {
	if dataDir == "" {
		return false, ""
	}
	file, err := openRegular(UpdatesDir(dataDir), dockerUpdaterFile)
	if err != nil {
		return false, ""
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || info.Size() > maxDockerUpdaterBytes {
		return false, ""
	}
	var status struct {
		Enabled         bool   `json:"enabled"`
		PreviousVersion string `json:"previous_version"`
	}
	if err := json.NewDecoder(&limited{f: file, n: maxDockerUpdaterBytes + 1}).Decode(&status); err != nil {
		return false, ""
	}
	if !status.Enabled {
		return false, ""
	}
	prev := status.PreviousVersion
	if prev != "" && (!versionPattern.MatchString(prev) || strings.Contains(prev, "..")) {
		prev = ""
	}
	return true, prev
}

func (s *Service) byRootUnit() bool {
	if ByRootUnit(s.o.Kind) {
		return true
	}
	if s.o.Kind == KindDocker {
		enabled, _ := DockerHelperStatus(s.o.DataDir)
		return enabled
	}
	return false
}

// Status answers the state without asking the source.
func (s *Service) Status() Status {
	s.mu.Lock()
	st := Status{Version: s.o.Version, Kind: s.o.Kind, Channel: s.o.Channel, KeyConfigured: len(s.o.Source.Keys) > 0,
		State: s.state, CheckedAt: s.checkedAt, Available: s.available, CheckErr: s.checkErr}
	s.mu.Unlock()
	if st.Kind == KindBinary {
		if exe, err := s.o.Exe(); err == nil {
			if p, err := PathsOf(exe); err == nil {
				st.Writable = p.Writable()
			}
		}
	}
	if st.Kind == KindDocker {
		st.DockerHelper, _ = DockerHelperStatus(s.o.DataDir)
	}
	if s.o.Database != "" {
		if room, err := DatabaseRoom(s.o.Database, s.o.DataDir); err == nil {
			st.Room = &room
		}
	}
	st.Last = LastResult(s.o.DataDir)
	if r, err := ReadRequest(s.o.DataDir); err == nil && r.Action != ActionManager {
		st.Requested, st.RequestedAction = r.Version, r.Action
		if st.State == StateIdle {
			st.State = StateRequested
		}
	}
	if s.o.Kind == KindAppliance || st.DockerHelper {
		if p := ReadProgress(s.o.DataDir); p != nil {
			st.Progress = p
			st.State = StateInstalling
		}
	}
	return st
}

// RequestFile asks the VM image's root unit to install an uploaded
// bundle (WriteUpload stored it as file).
func (s *Service) RequestFile(by, version, file string) error {
	if s.o.Kind != KindAppliance {
		return ErrByManager
	}
	return s.request(Request{Version: version, By: by, At: s.o.Now().UTC(), File: file})
}

// RequestGoBack asks the host root unit (VM image or Docker helper) to
// put the version before the last update back.
func (s *Service) RequestGoBack(by string) error {
	switch s.o.Kind {
	case KindAppliance:
		prev := s.Previous()
		if prev == "" {
			return ErrNoPrevious
		}
		return s.request(Request{Version: prev, By: by, At: s.o.Now().UTC(), Action: ActionGoBack})
	case KindDocker:
		enabled, prev := DockerHelperStatus(s.o.DataDir)
		if !enabled {
			return ErrByManager
		}
		if prev == "" {
			return ErrNoPrevious
		}
		return s.request(Request{Version: prev, By: by, At: s.o.Now().UTC(), Action: ActionGoBack})
	default:
		return ErrByManager
	}
}

func (s *Service) request(r Request) error {
	s.mu.Lock()
	busy := s.state != StateIdle
	s.mu.Unlock()
	if busy || ReadProgress(s.o.DataDir) != nil {
		return ErrBusy
	}
	dropManagerRequest(s.o.DataDir)
	return WriteRequest(s.o.DataDir, r)
}

// Previous is the version Go back would put back (VM image or Docker
// with the host update unit), "" for none.
func (s *Service) Previous() string {
	if s.o.Kind == KindDocker {
		enabled, prev := DockerHelperStatus(s.o.DataDir)
		if !enabled {
			return ""
		}
		return prev
	}
	if s.o.Kind != KindAppliance {
		return ""
	}
	last := LastResult(s.o.DataDir)
	if last == nil || last.Outcome != OutcomeInstalled || last.To != s.o.Version || keptDeleted(s.o.DataDir) {
		return ""
	}
	return last.From
}

// Check asks the source for the newest release of the channel.
func (s *Service) Check(ctx context.Context) Status {
	channel := s.channel()
	rel, err := s.o.Source.Newest(ctx, channel, s.o.Version)
	s.mu.Lock()
	// The answer for a channel the server left in between says nothing
	if s.o.Channel == channel {
		s.checkedAt, s.available, s.checkErr = s.o.Now().UTC(), rel, err
	}
	s.mu.Unlock()
	return s.Status()
}

func (s *Service) channel() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.o.Channel
}

// Install installs the newest release: on a binary install it downloads,
// checks, swaps and asks for a restart; on a native install it writes the
// request the root unit carries out. It answers the release it installs.
func (s *Service) Install(ctx context.Context, by string) (*Release, error) {
	byRoot := s.byRootUnit()
	if s.o.Kind == KindDocker && !byRoot {
		return nil, ErrByManager
	}
	if len(s.o.Source.Keys) == 0 {
		return nil, ErrNoKey
	}
	s.mu.Lock()
	if s.state != StateIdle {
		s.mu.Unlock()
		return nil, ErrBusy
	}
	s.state = StateDownloading
	s.mu.Unlock()
	rel, err := s.install(ctx, by, byRoot)
	s.mu.Lock()
	switch {
	case err != nil:
		s.state = StateIdle
	case byRoot:
		s.state = StateIdle
	default:
		s.state = StateRestarting
	}
	if rel != nil {
		s.available = rel
	}
	s.mu.Unlock()
	if err == nil && s.o.Kind == KindBinary && s.o.Restart != nil {
		s.o.Restart()
	}
	return rel, err
}

func (s *Service) install(ctx context.Context, by string, byRoot bool) (*Release, error) {
	dropManagerRequest(s.o.DataDir)
	if _, err := ReadRequest(s.o.DataDir); err == nil {
		return nil, ErrRequestExists
	}
	if (s.o.Kind == KindAppliance || (s.o.Kind == KindDocker && byRoot)) && ReadProgress(s.o.DataDir) != nil {
		return nil, ErrBusy
	}
	if s.o.Database != "" {
		if room, err := DatabaseRoom(s.o.Database, s.o.DataDir); err == nil && room.Short() {
			return nil, room.Err()
		}
	}
	rel, err := s.o.Source.Newest(ctx, s.channel(), s.o.Version)
	if err != nil {
		// A look that failed: the page says so on the next visit too
		s.mu.Lock()
		s.checkedAt, s.checkErr = s.o.Now().UTC(), err
		s.mu.Unlock()
		return nil, err
	}
	if rel == nil {
		return nil, ErrNothingNewer
	}
	if _, err := rel.Manifest.For(s.o.GOOS, s.o.GOARCH); err != nil {
		return rel, err
	}
	if byRoot {
		action := ""
		if s.o.Kind == KindDocker {
			action = ActionInstall
		}
		return rel, WriteRequest(s.o.DataDir, Request{Version: rel.Version, By: by, At: s.o.Now().UTC(), Action: action})
	}
	exe, err := s.o.Exe()
	if err != nil {
		return rel, err
	}
	p, err := PathsOf(exe)
	if err != nil {
		return rel, err
	}
	if !p.Writable() {
		return rel, ErrNotWritable
	}
	stage := filepath.Join(UpdatesDir(s.o.DataDir), rel.Manifest.Version)
	// Swap copies the binary
	defer os.RemoveAll(stage)
	failed := Result{From: s.o.Version, To: rel.Version, Outcome: OutcomeFailed}
	staged, err := s.o.Source.Download(ctx, rel, stage, s.o.GOOS, s.o.GOARCH)
	if err != nil {
		failed.At, failed.Error, failed.Reason = s.o.Now().UTC(), err.Error(), reasonOf(err)
		_ = WriteResult(s.o.DataDir, failed)
		return rel, err
	}
	prev, err := Swap(p, staged)
	if err != nil {
		failed.At, failed.Error = s.o.Now().UTC(), err.Error()
		_ = WriteResult(s.o.DataDir, failed)
		return rel, err
	}
	if err := WriteMarker(p, Marker{From: s.o.Version, To: rel.Version, PrevSHA256: prev, DataDir: s.o.DataDir, At: s.o.Now().UTC()}); err != nil {
		// Without the marker there is no rollback: put the old binary back.
		_ = RollBack(p, prev)
		return rel, fmt.Errorf("write the pending marker: %w", err)
	}
	return rel, nil
}

// Request is DATA_DIR/updates/request.json: the version a native install
// was asked to install by the console.
type Request struct {
	Version string    `json:"version"`
	By      string    `json:"by"`
	At      time.Time `json:"at"`
	// Action is install ("" too), go_back (the VM image and Docker) or
	// manager (a native install, asked by the server itself).
	Action string `json:"action,omitempty"`
	// File is the name of an uploaded bundle in UploadDir (the VM image
	// only); "" downloads the release.
	File string `json:"file,omitempty"`
}

const requestFile = "request.json"

// RequestPath is where the request is written.
func RequestPath(dataDir string) string { return filepath.Join(UpdatesDir(dataDir), requestFile) }

func openFolder(path string) (int, error) {
	return unix.Open(path, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
}

func openRequest(dataDir string, flags int) (*os.File, error) {
	dir, err := openFolder(UpdatesDir(dataDir))
	if err != nil {
		return nil, err
	}
	defer unix.Close(dir)
	fd, err := unix.Openat(dir, requestFile, flags|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0o640)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(fd), RequestPath(dataDir))
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		file.Close()
		return nil, errors.New("the update request must be a regular file")
	}
	return file, nil
}

// WriteRequest writes a request; there may be one at a time.
func WriteRequest(dataDir string, r Request) error {
	if err := makeFolder(UpdatesDir(dataDir)); err != nil {
		return err
	}
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	f, err := openRequest(dataDir, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL)
	if errors.Is(err, fs.ErrExist) {
		return ErrRequestExists
	}
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		_ = CancelRequest(dataDir)
		return err
	}
	return f.Close()
}

// ReadRequest reads the request; fs.ErrNotExist when there is none.
func ReadRequest(dataDir string) (Request, error) {
	var r Request
	file, err := openRequest(dataDir, unix.O_RDONLY)
	if err != nil {
		return r, err
	}
	defer file.Close()
	err = decodeJSON(file, &r)
	if err == nil && r.Action == ActionGoBack {
		return r, nil
	}
	if err == nil && r.Action != "" && r.Action != ActionInstall && r.Action != ActionManager {
		return r, fmt.Errorf("%w: action %q", ErrBadManifest, r.Action)
	}
	if err == nil && !versionPattern.MatchString(r.Version) {
		return r, fmt.Errorf("%w: version %q", ErrBadManifest, r.Version)
	}
	return r, err
}

// CancelRequest removes a request that the root unit has not taken yet.
func CancelRequest(dataDir string) error {
	dir, err := openFolder(UpdatesDir(dataDir))
	if err == nil {
		defer unix.Close(dir)
		err = unix.Unlinkat(dir, requestFile, 0)
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// SetChannel changes the channel the next check and install use.
func (s *Service) SetChannel(channel string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.o.Channel != channel {
		s.o.Channel, s.available, s.checkedAt, s.checkErr = channel, nil, time.Time{}, nil
	}
}
