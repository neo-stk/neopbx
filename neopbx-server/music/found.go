package music

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"

	consolemedia "github.com/neodeskapp/neopbx/neopbx-server/console/media"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/found"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
)

// Found lists the uploaded music a restored database does not know (package
// found). Nothing in the files says their title, so they can only be removed,
// or uploaded again.
func (s *Service) Found() found.Source { return foundFiles{s} }

type foundFiles struct{ s *Service }

func (foundFiles) Kinds() []string { return []string{found.KindMusic} }

// reFile is a file fileName named, in the folder of its class.
var reFile = regexp.MustCompile(`^class-[0-9]{1,18}/[0-9]{3,}-([0-9a-f]{16})\.[a-z0-9]+$`)

func (f foundFiles) dir() string {
	if f.s.Media == nil || f.s.Media.Dir() == "" {
		return ""
	}
	return filepath.Join(f.s.Media.Dir(), consolemedia.MOHDir)
}

func (f foundFiles) known(ctx context.Context) (map[string]bool, error) {
	rows, err := f.s.DB.Query(ctx, `SELECT token FROM music_files`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var token string
		if err := rows.Scan(&token); err != nil {
			return nil, err
		}
		out[token] = true
	}
	return out, rows.Err()
}

// files calls each for the files of the classes' folders with their token.
func (f foundFiles) files(each func(token, rel, path string, info fs.FileInfo)) error {
	dir := f.dir()
	if dir == "" {
		return nil
	}
	return found.Walk(dir, f.s.now(), false, func(path string, info fs.FileInfo) {
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return
		}
		if m := reFile.FindStringSubmatch(filepath.ToSlash(rel)); m != nil {
			each(m[1], filepath.ToSlash(rel), path, info)
		}
	})
}

// Find lists each song once: it is there in every format Asterisk plays.
func (f foundFiles) Find(ctx context.Context, _ found.Gap, _ []found.TargetRef) (out []found.Item, _ []found.NotLooked, err error) {
	known, err := f.known(ctx)
	if err != nil {
		return nil, nil, err
	}
	at := map[string]int{}
	err = f.files(func(token, rel, _ string, info fs.FileInfo) {
		if known[token] {
			return
		}
		i, listed := at[token]
		if !listed {
			i, at[token] = len(out), len(out)
			out = append(out, found.Item{ID: found.KindMusic + ":" + token, Kind: found.KindMusic,
				File: consolemedia.MOHDir + "/" + rel[:len(rel)-len(filepath.Ext(rel))], MadeAt: httpx.TimeOf(info.ModTime()), OnServer: true})
		}
		out[i].SizeBytes += info.Size()
	})
	return out, nil, err
}

func (foundFiles) Adopt(context.Context, found.Gap, found.Item) error { return found.ErrNoOwner }

func (f foundFiles) Remove(ctx context.Context, it found.Item) error {
	known, err := f.known(ctx)
	if err != nil {
		return err
	}
	token := it.ID[len(found.KindMusic)+1:]
	if known[token] {
		return found.ErrGone
	}
	var paths []string
	if err := f.files(func(have, _, path string, _ fs.FileInfo) {
		if have == token {
			paths = append(paths, path)
		}
	}); err != nil {
		return err
	}
	for _, p := range paths {
		if err := os.Remove(p); err != nil {
			return err
		}
		_ = os.Remove(filepath.Dir(p)) // the folder of a class that is gone, once it is empty
	}
	return nil
}
