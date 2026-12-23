package copies

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Marker is the file that says a folder is the one the server's files are in.
// Without it a folder may be the empty mount point of a drive that is away,
// where a new file made the folder again. An admin whose files are lost for
// good puts an empty one there.
const Marker = target.Marker

// HereSample is how many of the oldest files Here looks for in a folder
// without the marker.
const HereSample = 100

// Here reports whether dir is the folder with the server's files and not the
// place of a drive that is away (#2763). The marker in it says so. Without
// one it is that folder when the database expects no file there yet, or when
// the oldest file it expects and most of the next oldest are there. A file
// that came while the drive was away is never the oldest, however many of
// them there are. Once the server marked the
// folder, which server_config key remembers, a folder without the marker has
// to hold all of them, as one restored from a backup does, and is not that
// folder when there are none (#2816). mark writes the marker and the key. oldest is only asked without a marker and answers the
// paths of up to HereSample files.
func Here(ctx context.Context, db *store.DB, key, dir string, mark bool, now time.Time, oldest func() ([]string, error)) (bool, error) {
	path := filepath.Join(dir, Marker)
	_, marked, err := db.GetConfig(ctx, key)
	if err != nil {
		return false, err
	}
	remember := func() error {
		if !mark || marked {
			return nil
		}
		return db.InTx(ctx, func(tx *store.Tx) error { return store.PutConfig(ctx, tx, key, "1", now) })
	}
	if _, err := os.Stat(path); err == nil {
		return true, remember()
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, nil // a drive that does not answer
	}
	files, err := oldest()
	if err != nil {
		return false, err
	}
	if marked && len(files) == 0 {
		return false, nil
	}
	there, oldestThere := 0, false
	for i, f := range files {
		if _, err := os.Stat(f); err == nil {
			there++
			oldestThere = oldestThere || i == 0
		}
	}
	if there < len(files) && (marked || !oldestThere || 2*there <= len(files)) {
		return false, nil
	}
	if !mark {
		return true, nil
	}
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return true, nil // the first file makes it
	}
	if err := os.WriteFile(path, []byte("NeoPBX keeps files here. Leave this one: without it the server takes the drive for missing.\n"), 0o640); err != nil {
		return true, err
	}
	return true, remember()
}

// HereQuery is Here for files that query names, the oldest first: it has one
// column or more, takes HereSample as its last argument, and path makes a file
// of a row.
func HereQuery(ctx context.Context, db *store.DB, key, dir string, mark bool, now time.Time, query string, path func(scan func(...any) error) (string, error)) (bool, error) {
	return Here(ctx, db, key, dir, mark, now, func() ([]string, error) {
		rows, err := db.Query(ctx, query, HereSample)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var files []string
		for rows.Next() {
			f, err := path(rows.Scan)
			if err != nil {
				return nil, err
			}
			files = append(files, f)
		}
		return files, rows.Err()
	})
}
