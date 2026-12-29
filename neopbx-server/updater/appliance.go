package updater

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// The actions of a request.
const (
	// ActionInstall installs a version (the default).
	ActionInstall = "install"
	// ActionGoBack puts the version before the last update back, with the
	// database as it was before that update (the VM image only).
	ActionGoBack = "go_back"
)

// The steps of an appliance install, in DATA_DIR/updates/progress.json.
const (
	StepDownload = "download"
	StepCheck    = "check"
	StepBackup   = "backup"
	StepInstall  = "install"
	StepGoBack   = "go_back"
)

// Progress is DATA_DIR/updates/progress.json: what the root unit of the
// VM image does now. It is a file, so the Updates page reads it again
// after the server's own restart.
type Progress struct {
	Action    string    `json:"action"`
	Version   string    `json:"version"`
	Step      string    `json:"step"`
	StartedAt time.Time `json:"started_at"`
	At        time.Time `json:"at"`
}

func progressPath(dataDir string) string { return filepath.Join(UpdatesDir(dataDir), "progress.json") }

// WriteProgress records the step the root unit is at.
func WriteProgress(dataDir string, p Progress) error {
	if err := makeFolder(UpdatesDir(dataDir)); err != nil {
		return err
	}
	return writeJSON(progressPath(dataDir), p)
}

// ApplianceRunLimit is the longest a run of the root unit takes; its unit
// stops it a little later. Progress that started before is of a run that
// was killed or lost its power, and blocks no other request.
const ApplianceRunLimit = 45 * time.Minute

// staleProgress is when a step left behind no longer counts.
const staleProgress = time.Hour

// ReadProgress is the step of a running install, nil when none runs.
func ReadProgress(dataDir string) *Progress {
	var p Progress
	if err := readJSON(progressPath(dataDir), &p); err != nil {
		return nil
	}
	if time.Since(p.StartedAt) > staleProgress {
		return nil
	}
	return &p
}

// UploadDir is where the console keeps an uploaded bundle until the root
// unit takes it.
func UploadDir(dataDir string) string { return filepath.Join(UpdatesDir(dataDir), "upload") }

// ApplianceRun carries out a request of the console on the VM image, as
// root (docs/vm-image.md): it takes the bundle (downloaded from the
// release, or the upload), checks it with the release keys into a folder
// of its own, makes a backup, installs it, and records the outcome by the
// version the installed binary says it is.
type ApplianceRun struct {
	Source  Source
	DataDir string
	// WorkDir is root's own folder for the bundle and its files.
	WorkDir string
	// Version is the running version, Arch the machine's (amd64).
	Version string
	Arch    string
	// Backup makes a backup before an install.
	Backup func(ctx context.Context, version string) error
	// Install installs the files of a checked bundle in dir; the manager
	// it runs puts the old server back when the new one does not answer.
	Install func(ctx context.Context, dir string) error
	// GoBack puts the server before the last update back.
	GoBack func(ctx context.Context) error
	// Installed is the version the installed server binary says it is.
	Installed func(ctx context.Context) string
	// DatabaseBytes is the size of the database files the update copies
	// (the SQLite file and its log), 0 for PostgreSQL.
	DatabaseBytes func() int64
	// Free is the bytes free on the file system that holds a folder, and
	// that file system's id; nil asks the system (statfs).
	Free func(dir string) (free int64, fs uint64, err error)
	Now  func() time.Time
	Logf func(string, ...any)
}

func (a ApplianceRun) now() time.Time {
	if a.Now != nil {
		return a.Now().UTC()
	}
	return time.Now().UTC()
}

func (a ApplianceRun) logf(format string, v ...any) {
	if a.Logf != nil {
		a.Logf(format, v...)
	}
}

// Run carries out req and answers its outcome, which it also writes to
// result.json. Progress is written at each step and removed at the end.
func (a ApplianceRun) Run(ctx context.Context, req Request) (Result, error) {
	started := a.now()
	step := func(s, version string) {
		if err := WriteProgress(a.DataDir, Progress{Action: req.Action, Version: version, Step: s, StartedAt: started, At: a.now()}); err != nil {
			a.logf("WARN: progress: %v", err)
		}
		a.logf("%s %s", s, version)
	}
	defer func() { _ = os.Remove(progressPath(a.DataDir)) }()
	if req.Action == "" {
		req.Action = ActionInstall
	}
	var res Result
	var err error
	switch req.Action {
	case ActionInstall:
		res, err = a.install(ctx, req, step)
	case ActionGoBack:
		step(StepGoBack, "")
		res, err = a.goBack(ctx)
	default:
		err = fmt.Errorf("unknown action %q", req.Action)
		res = Result{From: a.Version, To: req.Version, Outcome: OutcomeFailed}
	}
	res.At = a.now()
	if err != nil {
		res.Error = err.Error()
		if res.Outcome == OutcomeFailed && res.Reason == "" {
			res.Reason = reasonOf(err)
		}
	}
	if werr := WriteResult(a.DataDir, res); werr != nil {
		a.logf("WARN: result: %v", werr)
	}
	return res, err
}

func (a ApplianceRun) install(ctx context.Context, req Request, step func(string, string)) (Result, error) {
	failed := Result{From: a.Version, To: req.Version, Outcome: OutcomeFailed}
	if c, ok := Compare(req.Version, a.Version); ok && c <= 0 {
		return failed, fmt.Errorf("%w: %s, running %s", ErrNotNewer, req.Version, a.Version)
	}
	if err := os.RemoveAll(a.WorkDir); err != nil {
		return failed, err
	}
	if err := os.MkdirAll(a.WorkDir, 0o700); err != nil {
		return failed, err
	}
	defer os.RemoveAll(a.WorkDir)
	bundle := filepath.Join(a.WorkDir, "bundle.tar")
	step(StepDownload, req.Version)
	// Room first for the bundle, its files unpacked and the copies of the
	// database (the backup and the manager's), then again once the bundle
	// is unpacked: a disk that fills on the way stops the update before it
	// changes anything
	upload := filepath.Join(UploadDir(a.DataDir), filepath.Base(req.File))
	size := int64(0)
	if req.File != "" {
		if info, err := os.Lstat(upload); err == nil {
			size = info.Size()
		}
	} else if rel, err := a.Source.Exact(ctx, req.Version); err == nil {
		size = rel.AssetSize(BundleName(req.Version, a.Arch))
	}
	if size <= 0 || size > bundleFileLimit {
		size = bundleFileLimit
	}
	if res, err := a.room(2*size, failed); err != nil {
		return res, err
	}
	if req.File != "" {
		err := copyUpload(upload, bundle)
		_ = os.RemoveAll(UploadDir(a.DataDir))
		if err != nil {
			return failed, fmt.Errorf("the uploaded file: %w", err)
		}
	} else if err := a.download(ctx, req.Version, bundle); err != nil {
		return failed, err
	}
	step(StepCheck, req.Version)
	dir := filepath.Join(a.WorkDir, "files")
	m, err := ExtractBundle(bundle, dir, a.Source.Keys, a.Arch)
	if err != nil {
		return failed, err
	}
	_ = os.Remove(bundle)
	if m.Version != req.Version {
		return failed, fmt.Errorf("%w: asked for %s, the file is %s", ErrBadBundle, req.Version, m.Version)
	}
	if res, err := a.room(0, failed); err != nil {
		return res, err
	}
	step(StepBackup, req.Version)
	if a.Backup != nil {
		if err := a.Backup(ctx, a.Version); err != nil {
			return failed, fmt.Errorf("the backup before the update: %w", err)
		}
	}
	step(StepInstall, req.Version)
	notes := NotesPath(a.WorkDir)
	_ = os.Remove(notes)
	ierr := a.Install(ctx, dir)
	switch got := a.Installed(ctx); got {
	case req.Version:
		res := Result{From: a.Version, To: req.Version, Outcome: OutcomeInstalled}
		if ierr != nil {
			// The new server runs; a later step did not finish (#841)
			res.Reason = ReasonIncomplete
			return res, ierr
		}
		if raw, err := os.ReadFile(notes); err == nil && slices.Contains(strings.Fields(string(raw)), ReasonAsteriskWaits) {
			res.Reason = ReasonAsteriskWaits
		}
		return res, nil
	case a.Version:
		if ierr == nil {
			ierr = errors.New("the new version did not stay installed")
		}
		return Result{From: a.Version, To: req.Version, Outcome: OutcomeRolledBack}, ierr
	default:
		if ierr == nil {
			ierr = fmt.Errorf("the installed server says it is %q", got)
		}
		return failed, ierr
	}
}

// NotesPath is the file the native manager writes its notes on an update
// to (APPLIANCE_UPDATE_NOTES), in the root unit's work folder.
func NotesPath(workDir string) string { return filepath.Join(workDir, "notes") }

// ErrNoSpace is an update the disk has no room for.
var ErrNoSpace = errors.New("not enough free disk space for the update")

// spareBytes is what an update leaves free for the system, its logs and
// the database's growth while the new version migrates it.
const spareBytes int64 = 512 << 20

// room checks that the update's files (work bytes in WorkDir) and two
// copies of the database (in DataDir: the backup and the manager's copy)
// fit, with spareBytes left on each file system. When they do not, it
// answers the failed result with the reason and the numbers.
func (a ApplianceRun) room(work int64, failed Result) (Result, error) {
	free := a.Free
	if free == nil {
		free = statFree
	}
	db := int64(0)
	if a.DatabaseBytes != nil {
		db = a.DatabaseBytes()
	}
	type need struct {
		dir         string
		bytes, have int64
	}
	byFS := map[uint64]*need{}
	var order []uint64
	for _, n := range []need{{dir: a.WorkDir, bytes: work}, {dir: a.DataDir, bytes: 2 * db}} {
		dir := n.dir
		// The work folder is made later; its parent holds it
		for {
			if _, err := os.Stat(dir); err == nil || dir == filepath.Dir(dir) {
				break
			}
			dir = filepath.Dir(dir)
		}
		have, fs, err := free(dir)
		if err != nil {
			return failed, fmt.Errorf("the free disk space of %s: %w", dir, err)
		}
		if byFS[fs] == nil {
			byFS[fs] = &need{dir: dir, have: have}
			order = append(order, fs)
		}
		byFS[fs].bytes += n.bytes
	}
	for _, fs := range order {
		n := byFS[fs]
		if want := n.bytes + spareBytes; n.have < want {
			res := failed
			res.Reason, res.NeedBytes, res.FreeBytes = ReasonNoSpace, want, n.have
			return res, fmt.Errorf("%w: %d bytes free in %s, it needs %d", ErrNoSpace, n.have, n.dir, want)
		}
	}
	return Result{}, nil
}

func (a ApplianceRun) goBack(ctx context.Context) (Result, error) {
	err := a.GoBack(ctx)
	got := a.Installed(ctx)
	if got != "" && got != a.Version {
		return Result{From: a.Version, To: got, Outcome: OutcomeWentBack}, nil
	}
	if err == nil {
		err = errors.New("the version before is not back")
	}
	return Result{From: a.Version, To: got, Outcome: OutcomeFailed}, err
}

// download fetches the release's bundle for this machine. The release's
// manifest is checked first (Exact), the bundle's own signature later.
func (a ApplianceRun) download(ctx context.Context, version, to string) error {
	rel, err := a.Source.Exact(ctx, version)
	if err != nil {
		return err
	}
	address, ok := rel.Asset(BundleName(version, a.Arch))
	if !ok {
		return fmt.Errorf("%w: the release has no %s", ErrNoPlatform, BundleName(version, a.Arch))
	}
	body, err := a.Source.open(ctx, a.Source.bundleClient(), address)
	if err != nil {
		return err
	}
	defer body.Close()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	n, err := io.Copy(out, io.LimitReader(body, bundleFileLimit+1))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("%w: %v", ErrSource, err)
	}
	if n > bundleFileLimit {
		return fmt.Errorf("%w: too large", ErrBadBundle)
	}
	return nil
}

// copyUpload copies the file the server wrote into root's folder. It never
// follows a link: the server's account owns the upload folder.
func copyUpload(from, to string) error {
	in, err := openRegular(filepath.Dir(from), filepath.Base(from))
	if err != nil {
		return fmt.Errorf("%w: %v", ErrBadBundle, err)
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() > bundleFileLimit {
		return fmt.Errorf("%w: not a regular file of a bundle's size", ErrBadBundle)
	}
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// WriteUpload stores an uploaded bundle for the root unit after checking
// it: the console runs it as the server's account, so a file that does
// not check never reaches the root unit. It answers the bundle's manifest
// and the file's name in UploadDir.
func WriteUpload(dataDir string, r io.Reader, keys []ed25519.PublicKey, arch string) (*BundleManifestData, string, error) {
	if len(keys) == 0 {
		return nil, "", ErrNoKey
	}
	if err := makeFolder(UpdatesDir(dataDir)); err != nil {
		return nil, "", err
	}
	dir := UploadDir(dataDir)
	if err := os.RemoveAll(dir); err != nil {
		return nil, "", err
	}
	if err := os.Mkdir(dir, 0o750); err != nil {
		return nil, "", err
	}
	part := filepath.Join(dir, "upload.part")
	out, err := os.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		return nil, "", err
	}
	n, err := io.Copy(out, io.LimitReader(r, bundleFileLimit+1))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	fail := func(err error) (*BundleManifestData, string, error) {
		_ = os.RemoveAll(dir)
		return nil, "", err
	}
	if err != nil {
		return fail(err)
	}
	if n > bundleFileLimit {
		return fail(fmt.Errorf("%w: too large", ErrBadBundle))
	}
	m, err := CheckBundle(part, keys, arch)
	if err != nil {
		return fail(err)
	}
	name := BundleName(m.Version, m.Arch)
	if err := os.Rename(part, filepath.Join(dir, name)); err != nil {
		return fail(err)
	}
	return m, name, nil
}
