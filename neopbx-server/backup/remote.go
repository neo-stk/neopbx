package backup

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"filippo.io/age"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
)

// Restoring a backup that is only on a target. A target is not trusted: it
// may be broken, or somebody else may write to it. So only names of the
// backups' form are asked for, every read ends at a size and a time, the
// manifest is read and checked before the file is fetched, the file is
// fetched under a temporary name into the backup folder, and it has to be
// the one the manifest described. From there the restore is the one of any
// backup in the folder (runRestore).

// What opens a backup.
const (
	// OpensServerKey: this server's secret, or one it keeps from an earlier
	// restore; the backup holds no keys.
	OpensServerKey = "server_key"
	// OpensPassphrase: its passphrase; the backup holds its keys.
	OpensPassphrase = "passphrase"
)

// RemoteBackup is a backup on a target that this server can open.
type RemoteBackup struct {
	Manifest  *Manifest
	SizeBytes int64
	// Opens is OpensServerKey or OpensPassphrase.
	Opens string
	// Signed says the signature is there and right, or the backup is
	// encrypted, so its passphrase vouches for it.
	Signed bool
	// checked says the signature is there and right, which needs the secret
	// the backup was made with.
	checked bool
}

// ConfirmName is what somebody types to restore a backup without a
// signature: its name, or its id when it has none.
func (m *Manifest) ConfirmName() string {
	if name := strings.TrimSpace(m.Name); name != "" {
		return name
	}
	return m.ID
}

// Signed says that something vouches for the backup: its passphrase, or a
// signature with a secret this server has, which a restore checks. One with
// another secret says nothing, as the backup may bring that secret itself.
func Signed(env Env, m *Manifest) bool {
	return m.Encrypted || m.Signature != "" && secretFor(env, m) != ""
}

// Vouched refuses a backup nothing vouches for (ErrUnsigned), and one whose
// signature is wrong or missing. It is for a server that restores by itself,
// where nobody types the backup's name.
func Vouched(env Env, m *Manifest) error {
	if !Signed(env, m) {
		return ErrUnsigned
	}
	return checkSignature(secretFor(env, m), m)
}

// confirmed refuses a backup nothing vouches for, unless somebody typed its
// name.
func (m *Manifest) confirmed(signed bool, typed string) error {
	if !signed && strings.TrimSpace(typed) != m.ConfirmName() {
		return ErrUnsigned
	}
	return nil
}

// Errors of a restore from a target.
var (
	// ErrUnsigned: nothing says that the backup is one of this server's,
	// and the caller did not confirm it by its name.
	ErrUnsigned = errors.New("the backup has no signature")
	// ErrNoSpace: the disk has no room for the backup and its contents.
	ErrNoSpace = errors.New("there is not enough free disk space for this backup")
	// ErrForeign: a backup without keys from a server whose secret this one
	// does not have.
	ErrForeign = errors.New("this server has no key for the backup")
)

// TargetError is a target that could not be reached or read.
type TargetError struct{ Err error }

func (e *TargetError) Error() string { return "the target: " + e.Err.Error() }

// Unwrap gives the cause, such as a target.HostKeyError.
func (e *TargetError) Unwrap() error { return e.Err }

const (
	// listReaders is how many manifests are read at once.
	listReaders = 4
	// headTimeout ends the reading of one manifest in the list.
	headTimeout = 15 * time.Second
	// maxHead is how much of a file is read for its manifest and the start
	// of its payload.
	maxHead = 4 << 20
	// maxRemoteManifest is the largest manifest taken from a target; one of
	// a server has a few kilobytes.
	maxRemoteManifest = 64 << 10
	// signedSearch is how many of a target's newest files are read to find
	// a signed one.
	signedSearch = 20
	// archiveOverhead is more than the archive needs besides the payload:
	// the manifest and the entries' headers.
	archiveOverhead = 4 << 20
	// slowestFetch is the pace a fetch needs on the whole, in bytes a
	// second, after fetchGrace.
	slowestFetch = 128 << 10
	fetchGrace   = 15 * time.Minute
)

// stallTimeout ends a fetch that gets no data for so long; a test lowers
// it.
var stallTimeout = 2 * time.Minute

// readRemote reads a file of a target as a stream. The stream ends with
// ctx, also when the target does not come back.
func readRemote(ctx context.Context, tg target.Target, name string) io.ReadCloser {
	pr, pw := io.Pipe()
	stop := context.AfterFunc(ctx, func() { pw.CloseWithError(context.Cause(ctx)) })
	go func() {
		pw.CloseWithError(tg.Get(ctx, name, pw))
		stop()
	}()
	return pr
}

// openRemote opens a target, and closes it with ctx: that ends a request
// the target leaves without an answer.
func (s *Service) openRemote(ctx context.Context, id int64) (target.Target, TargetRow, func(), error) {
	row, err := s.Target(ctx, id)
	if err != nil {
		return nil, row, nil, err
	}
	tg, err := target.Open(ctx, row.Settings, s.targetOptions)
	if err != nil {
		return nil, row, nil, &TargetError{err}
	}
	var once sync.Once
	end := func() { once.Do(func() { _ = tg.Close() }) }
	stop := context.AfterFunc(ctx, end)
	return tg, row, func() { stop(); end() }, nil
}

// CheckRemote reads the start of a backup on a target as a restore from there
// does, without fetching the file: the manifest, its signature and its
// version, and with a passphrase whether that opens it.
func CheckRemote(ctx context.Context, env Env, tg target.Target, name string, passphrase *string) (*Manifest, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	b, err := (&Service{env: env}).remoteHead(ctx, tg, name, passphrase)
	if err != nil {
		return nil, err
	}
	return b.Manifest, checkVersion(env, b.Manifest)
}

// remoteHead reads and checks the manifest of a file on a target and says
// what opens it. With a passphrase it also checks that the passphrase
// opens the payload, from the payload's first bytes.
func (s *Service) remoteHead(ctx context.Context, tg target.Target, name string, passphrase *string) (*RemoteBackup, error) {
	body := readRemote(ctx, tg, name)
	defer body.Close()
	// readErr is an error of the target, which the tar reader would hide
	var readErr error
	tr := tar.NewReader(io.LimitReader(readerFunc(func(p []byte) (int, error) {
		n, err := body.Read(p)
		if err != nil && !errors.Is(err, io.EOF) {
			readErr = err
		}
		return n, err
	}), maxHead))
	m, raw, err := readManifest(tr)
	if readErr != nil {
		return nil, &TargetError{readErr}
	}
	if err != nil {
		return nil, err
	}
	if len(raw) > maxRemoteManifest {
		return nil, fmt.Errorf("%w: the manifest is too large", ErrNotBackup)
	}
	if FileName(m.ID) != name {
		return nil, fmt.Errorf("%w: it is not the backup its name says", ErrCorrupt)
	}
	secret := secretFor(s.env, m)
	if err := checkSignature(secret, m); err != nil {
		return nil, err
	}
	b := &RemoteBackup{Manifest: m, Opens: OpensServerKey, Signed: Signed(s.env, m),
		checked: secret != "" && m.Signature != ""}
	if !m.Encrypted {
		if secret == "" {
			return nil, ErrForeign
		}
		return b, nil
	}
	b.Opens = OpensPassphrase
	if passphrase == nil {
		return b, nil
	}
	hdr, err := tr.Next()
	if err == nil && hdr.Name == m.Payload.File {
		err = s.checkPassphrase(tr, *passphrase)
	} else if err == nil {
		err = fmt.Errorf("%w: the payload is missing", ErrCorrupt)
	}
	switch {
	case readErr != nil:
		return nil, &TargetError{readErr}
	case err != nil && !errors.Is(err, ErrPassphrase) && !errors.Is(err, ErrCorrupt):
		return nil, fmt.Errorf("%w: %v", ErrCorrupt, err)
	case err != nil:
		return nil, err
	}
	return b, nil
}

type readerFunc func(p []byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

// checkPassphrase reads the start of an encrypted payload with a
// passphrase. One check runs at a time: each takes 256 MB of memory.
func (s *Service) checkPassphrase(r io.Reader, passphrase string) error {
	s.passphraseMu.Lock()
	defer s.passphraseMu.Unlock()
	_, err := decrypt(r, passphrase)
	return err
}

// checkFilePassphrase is checkPassphrase for a backup on the server.
func (s *Service) checkFilePassphrase(path, passphrase string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	tr := tar.NewReader(f)
	m, _, err := readManifest(tr)
	if err != nil {
		return err
	}
	if hdr, err := tr.Next(); err != nil || hdr.Name != m.Payload.File {
		return fmt.Errorf("%w: the payload is missing", ErrCorrupt)
	}
	return s.checkPassphrase(tr, passphrase)
}

// CheckPassphrase refuses a passphrase that does not open the backup on this
// server. One without a passphrase needs none.
func CheckPassphrase(info *Info, passphrase string) error {
	if !info.Manifest.Encrypted {
		return nil
	}
	return (&Service{}).checkFilePassphrase(info.Path, passphrase)
}

// decrypt opens a payload made with Encrypt.
func decrypt(r io.Reader, passphrase string) (io.Reader, error) {
	if passphrase == "" {
		return nil, ErrPassphrase
	}
	id, err := age.NewScryptIdentity(passphrase)
	if err != nil {
		return nil, ErrPassphrase
	}
	// Encrypt's own cost and no more: the file names the cost, and each
	// step up doubles the memory
	id.SetMaxWorkFactor(maxScryptWorkFactor)
	out, err := age.Decrypt(r, id)
	if err != nil {
		var none *age.NoIdentityMatchError
		if errors.As(err, &none) {
			return nil, ErrPassphrase
		}
		return nil, fmt.Errorf("%w: %v", ErrCorrupt, err)
	}
	return out, nil
}

// RemoteList is a part of a target's backups.
type RemoteList struct {
	Items []RemoteBackup
	// LeftOut counts the files of this part that are not in Items: this
	// server has no key for them, or they are damaged.
	LeftOut int
	// Total counts the target's backup files.
	Total int
	// NewestSigned is when the newest backup with a right signature was
	// made, zero for none. It is looked for only when an item is unsigned.
	NewestSigned time.Time
}

// RemoteBackups lists the backups on a target that this server can open,
// newest first: of the target's files from offset on, at most limit.
func (s *Service) RemoteBackups(ctx context.Context, id int64, limit, offset int) (RemoteList, error) {
	out := RemoteList{Items: []RemoteBackup{}}
	tg, _, end, err := s.openRemote(ctx, id)
	if err != nil {
		return out, err
	}
	defer end()
	objs, err := listRemote(ctx, tg)
	if err != nil {
		return out, &TargetError{err}
	}
	out.Total = len(objs)
	part := objs[min(offset, len(objs)):]
	part = part[:min(limit, len(part))]
	unsigned := false
	for _, b := range s.remoteHeads(ctx, tg, part) {
		if b == nil {
			out.LeftOut++
			continue
		}
		out.Items = append(out.Items, *b)
		unsigned = unsigned || !b.Signed
	}
	if unsigned {
		newest := out.Items
		if offset > 0 {
			newest = nil
			for _, b := range s.remoteHeads(ctx, tg, objs[:min(signedSearch, offset)]) {
				if b != nil {
					newest = append(newest, *b)
				}
			}
			newest = append(newest, out.Items...)
		}
		for _, b := range newest {
			if b.checked && b.Manifest.CreatedAt.After(out.NewestSigned) {
				out.NewestSigned = b.Manifest.CreatedAt
			}
		}
	}
	if ctx.Err() != nil {
		return out, &TargetError{context.Cause(ctx)}
	}
	return out, nil
}

// remoteHeads reads the manifests of files on a target, nil for one that
// this server cannot open.
func (s *Service) remoteHeads(ctx context.Context, tg target.Target, objs []target.Object) []*RemoteBackup {
	found := make([]*RemoteBackup, len(objs))
	var wg sync.WaitGroup
	free := make(chan struct{}, listReaders)
	for i, o := range objs {
		free <- struct{}{}
		wg.Go(func() {
			defer func() { <-free }()
			hctx, cancel := context.WithTimeout(ctx, headTimeout)
			defer cancel()
			b, err := s.remoteHead(hctx, tg, o.Name, nil)
			if err != nil {
				if !errors.Is(err, ErrForeign) {
					log.Printf("WARN: backup: %s on the target is left out of the list: %q", o.Name, err.Error())
				}
				return
			}
			b.SizeBytes = o.SizeBytes
			found[i] = b
		})
	}
	wg.Wait()
	return found
}

// listRemote lists a target, each name once, and comes back with ctx also
// when the target does not.
func listRemote(ctx context.Context, tg target.Target) ([]target.Object, error) {
	type answer struct {
		objs []target.Object
		err  error
	}
	got := make(chan answer, 1)
	go func() {
		objs, err := tg.List(ctx)
		got <- answer{objs, err}
	}()
	select {
	case a := <-got:
		return slices.CompactFunc(a.objs, func(x, y target.Object) bool { return x.Name == y.Name }), a.err
	case <-ctx.Done():
		return nil, context.Cause(ctx)
	}
}

// RemoteRestoreRequest is a restore of a backup that is on a target.
type RemoteRestoreRequest struct {
	TargetID int64
	// ID is the backup's id on the target.
	ID         string
	Passphrase string
	// Confirm restores a backup that has no signature: it is the backup's
	// ConfirmName, typed by the person.
	Confirm string
}

// StartRemoteRestore checks a backup on a target, then fetches and
// restores it in the background as StartRestore does. What can be known
// from the file's start is checked before it returns: the manifest, the
// version, the signature, the passphrase and the disk space.
func (s *Service) StartRemoteRestore(ctx context.Context, req RemoteRestoreRequest, actor auditlog.Actor) (*Operation, error) {
	if !ValidID(req.ID) {
		return nil, ErrNotFound
	}
	if err := CheckRestoreTarget(ctx, s.env); err != nil {
		return nil, err
	}
	tg, row, end, err := s.openRemote(ctx, req.TargetID)
	if err != nil {
		return nil, err
	}
	defer end()
	objs, err := listRemote(ctx, tg)
	if err != nil {
		return nil, &TargetError{err}
	}
	there := false
	for _, o := range objs {
		there = there || o.Name == FileName(req.ID)
	}
	if !there {
		return nil, ErrNotFound
	}
	b, err := s.remoteHead(ctx, tg, FileName(req.ID), &req.Passphrase)
	if err != nil {
		return nil, err
	}
	if err := checkVersion(s.env, b.Manifest); err != nil {
		return nil, err
	}
	if err := b.Manifest.confirmed(b.Signed, req.Confirm); err != nil {
		return nil, err
	}
	if err := s.roomFor(b.Manifest); err != nil {
		return nil, err
	}
	op, err := s.begin("restore", "manual", actor)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	op.BackupID, op.TargetID, op.TargetName, op.Unsigned = req.ID, row.ID, row.Name, !b.Signed
	snapshot := *op
	s.mu.Unlock()
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		err := s.runRemoteRestore(s.ctx, op, b.Manifest, req)
		s.finish(context.Background(), op, err)
		if err == nil && s.restart != nil {
			s.restart()
		}
	}()
	return &snapshot, nil
}

func (s *Service) runRemoteRestore(ctx context.Context, op *Operation, m *Manifest, req RemoteRestoreRequest) error {
	s.step(op, "download")
	info, fetched, err := s.fetch(ctx, req.TargetID, m)
	if err != nil {
		return err
	}
	err = s.runRestore(ctx, op, info, RestoreRequest{ID: req.ID, Passphrase: req.Passphrase})
	if err != nil && fetched {
		if dErr := os.Remove(info.Path); dErr != nil {
			log.Printf("WARN: backup: remove the fetched backup: %v", dErr)
		}
	}
	return err
}

// errStalled ends a fetch without data.
var errStalled = errors.New("no more data came")

// fetch copies the backup of m from the target into the backup folder.
// fetched is false when the folder has it already.
func (s *Service) fetch(ctx context.Context, targetID int64, m *Manifest) (info *Info, fetched bool, err error) {
	dir := s.env.Config.BackupDir
	if have, err := Get(dir, m.ID); err == nil {
		if have.Manifest.Payload.SHA256 != m.Payload.SHA256 {
			return nil, false, ErrExists
		}
		return have, false, nil
	}
	size := m.Payload.SizeBytes + archiveOverhead
	ctx, cancelTime := context.WithTimeout(ctx, fetchGrace+time.Duration(size/slowestFetch)*time.Second)
	defer cancelTime()
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	tg, _, end, err := s.openRemote(ctx, targetID)
	if err != nil {
		return nil, false, err
	}
	defer end()
	stall := time.AfterFunc(stallTimeout, func() { cancel(errStalled) })
	defer stall.Stop()
	body := readRemote(ctx, tg, FileName(m.ID))
	defer body.Close()
	var readErr error
	info, err = Import(dir, readerFunc(func(p []byte) (int, error) {
		n, err := body.Read(p)
		if n > 0 {
			stall.Reset(stallTimeout)
		}
		if err != nil && !errors.Is(err, io.EOF) {
			readErr = err
		}
		return n, err
	}), size)
	switch {
	case readErr != nil:
		return nil, false, &TargetError{readErr}
	case errors.Is(err, ErrTooLarge):
		return nil, false, fmt.Errorf("%w: the file is larger than its manifest says", ErrCorrupt)
	case err != nil:
		return nil, false, err
	}
	// The target could have given another file than the one that was checked
	if g := info.Manifest; g.ID != m.ID || g.Payload != m.Payload || g.Signature != m.Signature || g.SecretFingerprint != m.SecretFingerprint {
		_ = os.Remove(info.Path)
		return nil, false, fmt.Errorf("%w: the target gave another file than before", ErrCorrupt)
	}
	return info, true, nil
}

// roomFor refuses a backup over the largest size this server takes, or one
// whose file and contents do not fit on the disks.
func (s *Service) roomFor(m *Manifest) error {
	cfg := s.env.Config
	if m.Payload.SizeBytes > cfg.BackupUploadMaxBytes {
		return ErrTooLarge
	}
	if m.FilesBytes < 0 {
		return fmt.Errorf("%w: the manifest is incomplete", ErrNotBackup)
	}
	backups, data := diskOf(cfg.BackupDir), diskOf(cfg.DataDir)
	if backups == nil || data == nil {
		return nil
	}
	if backups.dev == data.dev {
		// Two comparisons, as the sum of what a manifest claims may overflow
		if data.free < m.Payload.SizeBytes || data.free-m.Payload.SizeBytes < m.FilesBytes {
			return ErrNoSpace
		}
		return nil
	}
	if backups.free < m.Payload.SizeBytes || data.free < m.FilesBytes {
		return ErrNoSpace
	}
	return nil
}

type disk struct {
	dev  uint64
	free int64
}

// diskOf is the file system of a folder, or of its closest parent that
// exists; nil when it cannot be read.
func diskOf(dir string) *disk {
	for {
		var st syscall.Stat_t
		var fs syscall.Statfs_t
		if syscall.Stat(dir, &st) == nil && syscall.Statfs(dir, &fs) == nil {
			return &disk{dev: uint64(st.Dev), free: int64(fs.Bavail) * int64(fs.Bsize)}
		}
		up := filepath.Dir(dir)
		if up == dir || !strings.HasPrefix(dir, "/") {
			return nil
		}
		dir = up
	}
}
