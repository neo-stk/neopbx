package target

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"
)

// remote is a file server that is spoken to with single commands: an SMB share
// or an FTP server. Names have slashes and start where the account starts. A
// file or folder that is not there is fs.ErrNotExist.
type remote interface {
	info(name string) (entry, error)
	list(dir string) ([]entry, error)
	mkdir(name string) error
	put(name string, in io.Reader) error
	get(name string, w io.Writer) error
	// rename puts a file in the place of another one, also over it.
	rename(from, to string) error
	// remove deletes a file or an empty folder.
	remove(name string) error
	// openLine: the files can be read on the way
	openLine() bool
	close() error
}

// entry is a file or folder on a remote. size is -1 when the server does not
// say it.
type entry struct {
	name string
	size int64
	at   time.Time
	file bool
}

// remoteTarget is a folder on a remote.
type remoteTarget struct {
	r     remote
	dir   string
	names *regexp.Regexp
	*guard
}

// openRemote is the folder a target's settings name. A path from the root and
// one from where the account starts are the same on a share.
func openRemote(r remote, g *guard, folder string) *remoteTarget {
	if folder == "" {
		folder = "."
	}
	return &remoteTarget{r: r, dir: path.Clean(folder), guard: g}
}

// do runs what speaks to the server, and ends it with ctx or when the server
// falls silent. A panic is an answer that the protocol's library did not expect:
// it ends this connection and nothing else.
func (t *remoteTarget) do(ctx context.Context, grace time.Duration, fn func() error) (err error) {
	defer t.endAfter(ctx, grace)()
	defer func() {
		if p := recover(); p != nil {
			t.guard.conn.Close()
			err = fmt.Errorf("target: the server sent an answer that does not read (%v)", p)
		}
		if err != nil && ctx.Err() != nil {
			err = ctx.Err()
		}
	}()
	return fn()
}

func (t *remoteTarget) takes(name string) error {
	if !validName(t.names, name) {
		return fmt.Errorf("target: %q is not a name this target takes", name)
	}
	return nil
}

func (t *remoteTarget) partial(name string) string { return path.Join(t.dir, "."+name+".partial") }

func (t *remoteTarget) Put(ctx context.Context, name, local string) error {
	if err := t.takes(name); err != nil {
		return err
	}
	in, err := os.Open(local)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	return t.do(ctx, t.grace, func() error {
		if err := t.makeDir(); err != nil {
			return err
		}
		tmp := t.partial(name)
		err := t.r.put(tmp, contextReader{ctx, in})
		if err == nil {
			err = whole(t.r, tmp, info.Size())
		}
		if err == nil {
			err = t.r.rename(tmp, path.Join(t.dir, name))
		}
		if err != nil {
			_ = t.r.remove(tmp)
		}
		return err
	})
}

// whole refuses a file of another size than was sent: a server that lost the
// connection for the data may take it for the end of the file.
func whole(r remote, name string, size int64) error {
	e, err := r.info(name)
	if err == nil && e.size >= 0 && e.size != size {
		err = fmt.Errorf("target: %d of %d bytes arrived", e.size, size)
	}
	return err
}

// makeDir makes the target's folder with those above it.
func (t *remoteTarget) makeDir() error {
	var missing []string
	for d := t.dir; d != "." && d != "/"; d = path.Dir(d) {
		_, err := t.r.info(d)
		if err == nil {
			break
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		missing = append(missing, d)
	}
	for i := len(missing) - 1; i >= 0; i-- {
		if err := t.r.mkdir(missing[i]); err != nil {
			// Another one may have made it meanwhile
			if _, there := t.r.info(missing[i]); there != nil {
				return err
			}
		}
	}
	return nil
}

func (t *remoteTarget) entries(ctx context.Context) (list []entry, err error) {
	err = t.do(ctx, 0, func() (err error) {
		list, err = t.r.list(t.dir)
		if errors.Is(err, fs.ErrNotExist) {
			list, err = nil, nil
		}
		return err
	})
	return list, err
}

func (t *remoteTarget) List(ctx context.Context) ([]Object, error) {
	list, err := t.entries(ctx)
	if err != nil {
		return nil, err
	}
	out := []Object{}
	for _, e := range list {
		if e.file && validName(t.names, e.name) {
			out = append(out, Object{Name: e.name, SizeBytes: max(0, e.size), ModifiedAt: e.at.UTC()})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name > out[j].Name })
	return out, nil
}

func (t *remoteTarget) Get(ctx context.Context, name string, w io.Writer) error {
	if err := t.takes(name); err != nil {
		return err
	}
	return t.do(ctx, t.grace, func() error {
		name := path.Join(t.dir, name)
		e, err := t.r.info(name)
		if err != nil {
			return err
		}
		out := &counter{w: taker{w, t.guard}}
		if err := t.r.get(name, out); err != nil {
			return err
		}
		if e.size >= 0 && out.n != e.size {
			return fmt.Errorf("target: %d of %d bytes arrived: %w", out.n, e.size, io.ErrUnexpectedEOF)
		}
		return nil
	})
}

type counter struct {
	w io.Writer
	n int64
}

func (c *counter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

func (t *remoteTarget) Delete(ctx context.Context, name string) error {
	if err := t.takes(name); err != nil {
		return err
	}
	return t.do(ctx, 0, func() error {
		// What a copy that was cut off left goes too
		_ = t.r.remove(t.partial(name))
		return t.r.remove(path.Join(t.dir, name))
	})
}

func (t *remoteTarget) Has(ctx context.Context, name string) (size int64, there bool, err error) {
	err = t.do(ctx, 0, func() error {
		e, err := t.r.info(path.Join(t.dir, name))
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		size, there = max(0, e.size), err == nil
		return err
	})
	return size, there && err == nil, err
}

func (t *remoteTarget) Mark(ctx context.Context) error {
	return t.do(ctx, 0, func() error {
		name := path.Join(t.dir, Marker)
		err := t.r.put(name, strings.NewReader(markerText))
		if errors.Is(err, fs.ErrPermission) && t.r.remove(name) == nil {
			// The empty one of an admin who made it as another account
			err = t.r.put(name, strings.NewReader(markerText))
		}
		return err
	})
}

func (t *remoteTarget) OpenLine() bool { return t.r.openLine() }

func (t *remoteTarget) Holds(ctx context.Context) (bool, error) {
	list, err := t.entries(ctx)
	return len(list) > 0, err
}

func (t *remoteTarget) Try(ctx context.Context) error {
	return t.do(ctx, 0, func() error { return tryWrite(tryRemote{t.r}, t.dir) })
}

type tryRemote struct{ remote }

func (r tryRemote) stat(name string) error {
	if name == "." || name == "/" {
		return nil
	}
	_, err := r.info(name)
	return err
}

func (r tryRemote) write(name, text string) error { return r.put(name, strings.NewReader(text)) }

func (t *remoteTarget) Close() error { return t.r.close() }
