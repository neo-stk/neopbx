package target

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"syscall"
)

// folder is a target folder on the server, such as a mounted network
// drive.
type folder struct {
	dir   string
	names *regexp.Regexp
}

func (f *folder) Put(ctx context.Context, name, path string) (err error) {
	defer func() { err = notAllowed(err) }()
	if !validName(f.names, name) {
		return fmt.Errorf("target: %q is not a name this target takes", name)
	}
	if err := os.MkdirAll(f.dir, 0o700); err != nil {
		return err
	}
	in, err := os.Open(path)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := filepath.Join(f.dir, "."+name+".partial")
	out, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, contextReader{ctx, in}); err != nil {
		out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, filepath.Join(f.dir, name)); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// notAllowed adds what to do to the error of a folder the server's sandbox keeps
// it from writing to (ProtectSystem in the unit of a native install). A drive
// that is mounted read-only gives the same error, and so does its folder while
// the drive is away.
func notAllowed(err error) error {
	if !errors.Is(err, syscall.EROFS) {
		return err
	}
	return fmt.Errorf("%w. Is its drive mounted, and not read-only? A native install writes only to folders it was given: run systemctl edit neopbx-server, add the lines [Service] and ReadWritePaths=- followed by the target's folder, and restart it", err)
}

func (f *folder) List(ctx context.Context) ([]Object, error) {
	entries, err := os.ReadDir(f.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return []Object{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []Object{}
	for _, e := range entries {
		if !e.Type().IsRegular() || !validName(f.names, e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, Object{Name: e.Name(), SizeBytes: info.Size(), ModifiedAt: info.ModTime().UTC()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name > out[j].Name })
	return out, nil
}

func (f *folder) Get(ctx context.Context, name string, w io.Writer) error {
	if !validName(f.names, name) {
		return fmt.Errorf("target: %q is not a name this target takes", name)
	}
	// Whoever writes to the folder may have put a link or a pipe there after
	// List: neither is read, and opening a pipe does not wait for a writer
	in, err := os.OpenFile(filepath.Join(f.dir, name), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	defer in.Close()
	if info, err := in.Stat(); err != nil {
		return err
	} else if !info.Mode().IsRegular() {
		return fmt.Errorf("target: %q is not a file", name)
	}
	_, err = io.Copy(w, contextReader{ctx, in})
	return err
}

func (f *folder) Delete(ctx context.Context, name string) error {
	if !validName(f.names, name) {
		return fmt.Errorf("target: %q is not a name this target takes", name)
	}
	// What a copy that was cut off left goes too
	_ = os.Remove(filepath.Join(f.dir, "."+name+".partial"))
	return os.Remove(filepath.Join(f.dir, name))
}

func (f *folder) Has(_ context.Context, name string) (int64, bool, error) {
	return has(os.Stat(filepath.Join(f.dir, name)))
}

// has reads the answer of a Stat.
func has(info fs.FileInfo, err error) (int64, bool, error) {
	if errors.Is(err, fs.ErrNotExist) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	return info.Size(), true, nil
}

func (f *folder) Mark(context.Context) error {
	path := filepath.Join(f.dir, Marker)
	err := os.WriteFile(path, []byte(markerText), 0o640)
	if errors.Is(err, fs.ErrPermission) && os.Remove(path) == nil {
		// The empty one of an admin who made it as another account
		err = os.WriteFile(path, []byte(markerText), 0o640)
	}
	return err
}

// OpenLine: how a mounted drive is reached is the system's matter.
func (f *folder) OpenLine() bool { return false }

func (f *folder) Holds(context.Context) (bool, error) {
	entries, err := os.ReadDir(f.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return len(entries) > 0, err
}

func (f *folder) Close() error { return nil }

// contextReader stops a copy when its context ends.
type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (c contextReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}
