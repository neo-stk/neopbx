package backup

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ErrNotFound is the error of a backup id the folder does not have.
var ErrNotFound = errors.New("no such backup")

// ErrExists is the error of an upload whose id the folder has with other
// contents.
var ErrExists = errors.New("a different backup with this id is there already")

// ErrTooLarge is the error of an upload over its limit.
var ErrTooLarge = errors.New("the file is larger than the upload limit")

// List reads the manifests of the backups in dir, newest first. Files
// that are not backups are skipped, and so are the work files of a backup
// being made.
func List(dir string) ([]Info, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return []Info{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []Info{}
	for _, e := range entries {
		name := e.Name()
		if !e.Type().IsRegular() || !strings.HasSuffix(name, ".tar") || !ValidID(strings.TrimSuffix(name, ".tar")) {
			continue
		}
		path := filepath.Join(dir, name)
		m, err := ReadManifest(path)
		if err != nil || FileName(m.ID) != name {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, Info{Manifest: m, Path: path, SizeBytes: info.Size()})
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].Manifest, out[j].Manifest
		if !a.CreatedAt.Equal(b.CreatedAt) {
			return a.CreatedAt.After(b.CreatedAt)
		}
		return a.ID > b.ID
	})
	return out, nil
}

// Get is the backup with id in dir.
func Get(dir, id string) (*Info, error) {
	if !ValidID(id) {
		return nil, ErrNotFound
	}
	path := filepath.Join(dir, FileName(id))
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	m, err := ReadManifest(path)
	if err != nil {
		return nil, err
	}
	if m.ID != id {
		return nil, ErrNotFound
	}
	return &Info{Manifest: m, Path: path, SizeBytes: info.Size()}, nil
}

// Delete removes the backup with id from dir.
func Delete(dir, id string) error {
	if _, err := Get(dir, id); err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(dir, FileName(id))); err != nil {
		return err
	}
	syncDir(dir)
	return nil
}

// Import takes a backup file from r into dir, up to maxBytes: it is
// written under a temporary name, its manifest is read and checked, and
// it is renamed to its id's name. An upload of a backup the folder has
// already (the same id and payload) returns that one; the same id with
// another payload is ErrExists. The payload itself is checked when it is
// restored.
func Import(dir string, r io.Reader, maxBytes int64) (*Info, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.CreateTemp(dir, ".upload-")
	if err != nil {
		return nil, err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	n, err := io.Copy(f, io.LimitReader(r, maxBytes+1))
	if err != nil {
		f.Close()
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return nil, ErrTooLarge
		}
		return nil, fmt.Errorf("receive the file: %w", err)
	}
	if n > maxBytes {
		f.Close()
		return nil, ErrTooLarge
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	m, err := ReadManifest(tmp)
	if err != nil {
		return nil, err
	}
	final := filepath.Join(dir, FileName(m.ID))
	if have, err := Get(dir, m.ID); err == nil {
		if have.Manifest.Payload.SHA256 == m.Payload.SHA256 {
			return have, nil
		}
		return nil, ErrExists
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp, final); err != nil {
		return nil, err
	}
	syncDir(dir)
	return &Info{Manifest: m, Path: final, SizeBytes: n}, nil
}

// KeepNamed removes the backups in dir whose name starts with prefix but
// the newest keep, and answers the ids it removed.
func KeepNamed(dir, prefix string, keep int) ([]string, error) {
	infos, err := List(dir)
	if err != nil {
		return nil, err
	}
	var gone []string
	seen := 0
	for _, in := range infos {
		if !strings.HasPrefix(in.Manifest.Name, prefix) {
			continue
		}
		if seen++; seen <= keep {
			continue
		}
		if err := Delete(dir, in.Manifest.ID); err != nil {
			return gone, err
		}
		gone = append(gone, in.Manifest.ID)
	}
	return gone, nil
}

// Expired lists the backups of kind a retention rule removes: all but the
// newest keepCount (0 keeps any number) and those older than keepAge (0
// keeps them at any age). infos are newest first, as List returns them.
func Expired(infos []Info, kind string, keepCount int, keepAge time.Duration, now time.Time) []Info {
	var out []Info
	seen := 0
	for _, in := range infos {
		if in.Manifest.Kind != kind {
			continue
		}
		seen++
		tooMany := keepCount > 0 && seen > keepCount
		tooOld := keepAge > 0 && now.Sub(in.Manifest.CreatedAt) > keepAge
		if tooMany || tooOld {
			out = append(out, in)
		}
	}
	return out
}
