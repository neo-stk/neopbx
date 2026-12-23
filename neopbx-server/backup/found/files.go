package found

import (
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
	"time"
)

// Walk calls each for the files (or, with folders, the folders) below dir
// that are older than MinAge, but for those in hidden folders, where files are
// written or wait for a restore. A dir that is not there has none.
func Walk(dir string, now time.Time, folders bool, each func(path string, info fs.FileInfo)) error {
	return filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if path != dir && d.IsDir() && strings.HasPrefix(d.Name(), ".") {
			return filepath.SkipDir
		}
		if path == dir || d.IsDir() != folders {
			return nil
		}
		if info, err := d.Info(); err == nil && now.Sub(info.ModTime()) >= MinAge && (folders || info.Mode().IsRegular()) {
			each(path, info)
		}
		if folders {
			return filepath.SkipDir
		}
		return nil
	})
}

// Size is what a file or a folder takes.
func Size(path string) (total int64) {
	_ = filepath.WalkDir(path, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total
}
