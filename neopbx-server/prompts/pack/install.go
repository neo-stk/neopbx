package pack

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Peek reads the folder name, <name>-<version>, from the start of an
// archive without unpacking it.
func Peek(r io.Reader) (string, error) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrArchive, err)
	}
	h, err := tar.NewReader(gz).Next()
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrArchive, err)
	}
	name, _, _ := strings.Cut(strings.TrimSuffix(h.Name, "/"), "/")
	if name == "" {
		return "", ErrArchive
	}
	return name, nil
}

// Installed is a pack unpacked in a folder.
type Installed struct {
	Manifest *Manifest
	// Dir is the pack's folder: <sounds dir>/<name>-<version>.
	Dir string
}

// Path is a sound's file without its extension, the way Asterisk wants it
// in a media reference.
func (p *Installed) Path(id string) string {
	return filepath.Join(p.Dir, p.Manifest.SoundDir(), filepath.FromSlash(FileName(id)))
}

// Install unpacks an archive into dir/<name>-<version>, through a
// temporary folder that is renamed when every file is written, so a
// stopped install leaves nothing a reader would take. A pack that is
// there already is left alone. Folders get mode 0750 and files 0640, so
// Asterisk reads them through the group of dir.
func Install(archive []byte, dir string) (*Installed, bool, error) {
	m, files, err := Read(bytes.NewReader(archive))
	if err != nil {
		return nil, false, err
	}
	final := filepath.Join(dir, m.Dir())
	if b, err := os.ReadFile(filepath.Join(final, "manifest.json")); err == nil {
		if have, err := ParseManifest(b); err == nil && have.Version == m.Version {
			return &Installed{Manifest: have, Dir: final}, false, nil
		}
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, false, err
	}
	tmp, err := tempFolder(dir)
	if err != nil {
		return nil, false, err
	}
	defer os.RemoveAll(tmp)
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		target := filepath.Join(tmp, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
			return nil, false, err
		}
		if err := os.WriteFile(target, files[p], 0o640); err != nil {
			return nil, false, err
		}
	}
	if err := os.RemoveAll(final); err != nil {
		return nil, false, err
	}
	if err := os.Rename(tmp, final); err != nil {
		return nil, false, err
	}
	return &Installed{Manifest: m, Dir: final}, true, nil
}

// chmod is os.Chmod; a test refuses the setgid bit as the native unit does.
var chmod = os.Chmod

// tempFolder makes a new folder in dir that Asterisk can read. The media
// folder is setgid with Asterisk's group, and a folder made in it gets the
// group and the bit from it. Setting the bit by chmod is refused under the
// native unit's RestrictSUIDSGID (#3065), and a chmod without it clears it,
// so the folder is made with its mode and changed only where a umask or a
// file system left another.
func tempFolder(dir string) (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	tmp := filepath.Join(dir, ".install-"+hex.EncodeToString(b[:]))
	if err := os.Mkdir(tmp, 0o750); err != nil {
		return "", err
	}
	want := os.FileMode(0o750)
	if st, err := os.Stat(dir); err == nil {
		want |= st.Mode() & os.ModeSetgid
	}
	st, err := os.Stat(tmp)
	if err == nil && st.Mode()&(os.ModePerm|os.ModeSetgid) != want {
		err = chmod(tmp, want)
	}
	if err != nil {
		os.RemoveAll(tmp)
		return "", err
	}
	return tmp, nil
}

// Missing names the archives of from whose pack is not installed in dir:
// what Sync could not install.
func Missing(from, dir string) []string {
	entries, _ := os.ReadDir(from)
	var out []string
	for _, e := range entries {
		name, isPack := strings.CutSuffix(e.Name(), ".tar.gz")
		if e.IsDir() || !isPack {
			continue
		}
		folder, err := peekFile(filepath.Join(from, e.Name()))
		if err == nil {
			_, err = os.Stat(filepath.Join(dir, folder, "manifest.json"))
		}
		if err != nil {
			out = append(out, name)
		}
	}
	return out
}

// List reads the packs installed in dir. A folder whose manifest does not
// read is reported in the error and left out; the others are listed.
func List(dir string) ([]*Installed, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []*Installed
	var errs []error
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name(), "manifest.json"))
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", e.Name(), err))
			continue
		}
		m, err := ParseManifest(b)
		if err != nil || m.Dir() != e.Name() {
			errs = append(errs, fmt.Errorf("%s: %v", e.Name(), err))
			continue
		}
		out = append(out, &Installed{Manifest: m, Dir: filepath.Join(dir, e.Name())})
	}
	return out, errors.Join(errs...)
}

// Sync installs every archive (*.tar.gz) of from into dir and removes the
// other versions of the same packs from dir. Packs in dir that no archive
// names stay. It returns the packs installed now.
func Sync(from, dir string) ([]*Installed, error) {
	entries, err := os.ReadDir(from)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	keep := map[string]string{} // name -> folder of the version to keep
	var done []*Installed
	var errs []error
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".tar.gz") {
			continue
		}
		path := filepath.Join(from, e.Name())
		folder, err := peekFile(path)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", e.Name(), err))
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, folder, "manifest.json")); err != nil {
			b, err := os.ReadFile(path)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			p, fresh, err := Install(b, dir)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", e.Name(), err))
				continue
			}
			if fresh {
				done = append(done, p)
			}
		}
		i := strings.LastIndex(folder, "-")
		if i > 0 {
			keep[folder[:i]] = folder
		}
	}
	// A folder whose manifest does not read is not this sync's business;
	// List reports it to whoever lists the packs.
	installed, _ := List(dir)
	for _, p := range installed {
		if want, ok := keep[p.Manifest.Name]; ok && want != filepath.Base(p.Dir) {
			if err := os.RemoveAll(p.Dir); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return done, errors.Join(errs...)
}

func peekFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	return Peek(f)
}
