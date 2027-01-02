package target

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"syscall"
)

// TestFile is the file Try writes and deletes again. It has one name, so what a
// target does not let the server delete stays once and not with each try.
const TestFile = ".neopbx-test"

const testText = "NeoPBX wrote this file to test the backup target. It may be deleted.\n"

var (
	// ErrNotTried: nothing was written, as the file could not be deleted again.
	ErrNotTried = errors.New("the target does not let the server delete files, so no test file was written")
	// ErrStays: the server may write and not delete.
	ErrStays = errors.New("the target took the test file " + TestFile + " and does not let the server delete it")
)

// tryFS is what Try needs of a folder, on this machine or an SFTP server.
type tryFS interface {
	stat(name string) error
	mkdir(name string) error
	// write makes a new file and does not follow a link.
	write(name, text string) error
	remove(name string) error
}

// tryWrite writes the test file into the folder dir and deletes it again, with
// the folders it had to make for it: those may be where a drive belongs.
func tryWrite(f tryFS, dir string) error {
	var missing []string
	for d := dir; errors.Is(f.stat(d), fs.ErrNotExist); d = path.Dir(d) {
		missing = append(missing, d)
		if path.Dir(d) == d {
			break
		}
	}
	for i := len(missing) - 1; i >= 0; i-- {
		if err := f.mkdir(missing[i]); err != nil {
			return err
		}
		defer func() { _ = f.remove(missing[i]) }()
	}
	name := path.Join(dir, TestFile)
	// refused says whether a delete that failed is a right the server lacks: the
	// file is still there and the target still answers
	refused := func(err error) bool { return !errors.Is(err, syscall.EROFS) && f.stat(name) == nil }
	if f.stat(name) == nil {
		if err := f.remove(name); err != nil && refused(err) {
			return ErrNotTried
		} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	if err := f.write(name, testText); err != nil {
		_ = f.remove(name)
		return err
	}
	if err := f.remove(name); err != nil && refused(err) {
		return ErrStays
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func (f *folder) Try(context.Context) error {
	return notAllowed(tryWrite(localFS{}, filepath.Clean(f.dir)))
}

type localFS struct{}

func (localFS) stat(name string) error   { _, err := os.Lstat(name); return err }
func (localFS) mkdir(name string) error  { return os.Mkdir(name, 0o700) }
func (localFS) remove(name string) error { return os.Remove(name) }

func (localFS) write(name, text string) error {
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(text)
	return errors.Join(err, f.Sync(), f.Close())
}

func (t *sftpTarget) Try(ctx context.Context) error {
	defer t.endWith(ctx)()
	err := tryWrite(remoteFS{t}, path.Clean(t.dir))
	if err != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

type remoteFS struct{ t *sftpTarget }

func (r remoteFS) stat(name string) error   { _, err := r.t.client.Lstat(name); return err }
func (r remoteFS) mkdir(name string) error  { return r.t.client.Mkdir(name) }
func (r remoteFS) remove(name string) error { return r.t.client.Remove(name) }

func (r remoteFS) write(name, text string) error {
	f, err := r.t.client.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
	if err != nil {
		return err
	}
	_, err = f.Write([]byte(text))
	return errors.Join(err, f.Close())
}

// Try deletes first: a storage says no to a key without that right also when
// there is no such object.
func (t *s3Target) Try(ctx context.Context) error {
	remove := func() error {
		resp, err := t.do(ctx, http.MethodDelete, t.objectURL(t.key(TestFile), nil), nil, 0, emptyHash)
		if err != nil {
			return err
		}
		return resp.Body.Close()
	}
	refused := func(err error) bool {
		var e *S3Error
		return errors.As(err, &e) && e.Status == http.StatusForbidden
	}
	if err := remove(); refused(err) {
		return ErrNotTried
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := t.putText(ctx, TestFile, testText); err != nil {
		return err
	}
	if err := remove(); refused(err) {
		return ErrStays
	} else if err != nil {
		return err
	}
	return nil
}
