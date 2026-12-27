package backup

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"golang.org/x/sys/unix"
)

// Files are empty files, open for reading and writing: the payload, which is
// of no use afterwards, and the archive.
type Files struct{ Payload, Archive *os.File }

const (
	payloadName = "payload"
	// archiveName is a new archive's name until Place.
	archiveName = "archive.tar"
)

// NewFiles makes the two files in the open, empty folder work. The caller
// closes them.
func NewFiles(work *os.File) (*Files, error) {
	payload, err := newFile(work, payloadName)
	if err != nil {
		return nil, err
	}
	archive, err := newFile(work, archiveName)
	if err != nil {
		payload.Close()
		return nil, err
	}
	return &Files{Payload: payload, Archive: archive}, nil
}

func newFile(dir *os.File, name string) (*os.File, error) {
	path := filepath.Join(dir.Name(), name)
	fd, err := unix.Openat(int(dir.Fd()), name, unix.O_RDWR|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600)
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: path, Err: err}
	}
	return os.NewFile(uintptr(fd), path), nil
}

// Place gives the finished archive in work its name in dir, an open folder
// on the same disk, unless dir has a file of that name.
func (f *Files) Place(work, dir *os.File) (*Info, error) {
	info, err := f.Archive.Stat()
	if err != nil {
		return nil, err
	}
	m, err := manifestFrom(io.NewSectionReader(f.Archive, 0, info.Size()))
	if err != nil {
		return nil, err
	}
	name := FileName(m.ID)
	if err := renameNew(work, archiveName, dir, name); err != nil {
		return nil, err
	}
	// The name is on the disk too, before anybody relies on it
	_ = dir.Sync()
	return &Info{Manifest: m, Path: filepath.Join(dir.Name(), name), SizeBytes: info.Size()}, nil
}

// Check reads the finished archive once more: it is m's, and its payload is
// the one m names.
func (f *Files) Check(m *Manifest) error {
	info, err := f.Archive.Stat()
	if err != nil {
		return err
	}
	tr := tar.NewReader(io.NewSectionReader(f.Archive, 0, info.Size()))
	now, _, err := readManifest(tr)
	if err != nil {
		return err
	}
	was, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if is, err := json.Marshal(now); err != nil || !bytes.Equal(is, was) {
		return errors.New("its manifest is another one")
	}
	hdr, err := tr.Next()
	if err != nil {
		return err
	}
	sum := sha256.New()
	n, err := io.Copy(sum, tr)
	if err != nil {
		return err
	}
	if hdr.Name != m.Payload.File || n != m.Payload.SizeBytes || hex.EncodeToString(sum.Sum(nil)) != m.Payload.SHA256 {
		return errors.New("its contents are not the ones the manifest names")
	}
	if _, err := tr.Next(); err != io.EOF {
		return errors.New("something follows its contents")
	}
	return nil
}

// renameNew moves a file and never replaces one.
func renameNew(from *os.File, old string, to *os.File, name string) error {
	a, b := int(from.Fd()), int(to.Fd())
	err := unix.Renameat2(a, old, b, name, unix.RENAME_NOREPLACE)
	if errors.Is(err, unix.EINVAL) || errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.EOPNOTSUPP) {
		// Not on every network folder: a second name for the file does the same, and where there is none
		// either, a look before
		if err = unix.Linkat(a, old, b, name, 0); err == nil {
			err = unix.Unlinkat(a, old, 0)
		} else if !errors.Is(err, unix.EEXIST) {
			var st unix.Stat_t
			if unix.Fstatat(b, name, &st, unix.AT_SYMLINK_NOFOLLOW) == nil {
				err = unix.EEXIST
			} else {
				err = unix.Renameat(a, old, b, name)
			}
		}
	}
	if errors.Is(err, unix.EEXIST) {
		return fmt.Errorf("%s is there already: %w", filepath.Join(to.Name(), name), fs.ErrExist)
	}
	if err != nil {
		return &fs.PathError{Op: "rename", Path: filepath.Join(to.Name(), name), Err: err}
	}
	return nil
}

// WorkPrefix starts the name of a backup's work folder; digits follow.
const WorkPrefix = ".work-"

var workPattern = regexp.MustCompile(`^\.work-[0-9]+$`)

// staleAfter is how long nothing may have changed in a work folder before it
// counts as left behind. A backup writes into it all the time.
const staleAfter = 12 * time.Hour

// RemoveStaleWork takes away the work folders that backups left in dir which
// were cut off, as by a kill or a power failure.
func RemoveStaleWork(dir string, now time.Time) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() || !workPattern.MatchString(e.Name()) {
			continue
		}
		path := filepath.Join(dir, e.Name())
		if last, err := lastChange(path); err == nil && now.Sub(last) > staleAfter {
			_ = os.RemoveAll(path)
		}
	}
}

func lastChange(work string) (time.Time, error) {
	info, err := os.Lstat(work)
	if err != nil {
		return time.Time{}, err
	}
	last := info.ModTime()
	inside, err := os.ReadDir(work)
	if err != nil {
		return time.Time{}, err
	}
	for _, e := range inside {
		if info, err := e.Info(); err == nil && info.ModTime().After(last) {
			last = info.ModTime()
		}
	}
	return last, nil
}
