package copies

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// ErrAway: the folder of a target on the server, such as a network drive,
// does not hold the copies the server expects there. A copy that is not
// found then is not gone, and a new one would land beside the drive.
var ErrAway = errors.New("does not hold the copies the server expects, is its drive away?")

// Place is where a feature keeps copies on a target.
type Place struct {
	TargetID int64
	// Sub is the folder on the target; its first part names the feature.
	Sub   string
	Names *regexp.Regexp
	// Expected answers the names of up to HereSample copies that have to be
	// there, the oldest.
	Expected func() ([]string, error)
}

// key is a key of the place in server_config: backup_target.<id>.<feature>.<what>.
func (p Place) key(what string) string {
	feature, _, _ := strings.Cut(p.Sub, "/")
	return awayPrefix + strconv.FormatInt(p.TargetID, 10) + "." + feature + "." + what
}

const awayPrefix, awaySuffix = "backup_target.", "away"

// Open opens the place on the target with the settings set. A folder on
// this server has to be the one with the copies (Here), else the error is
// ErrAway, which Admin home names until the place opens again (AwayPlaces).
func (p Place) Open(ctx context.Context, db *store.DB, set target.Settings, o target.Options, now time.Time) (target.Target, error) {
	here := true
	var mark func(context.Context)
	dir := strings.TrimRight(set.Path, "/") + "/" + p.Sub
	if set.Kind == target.KindFolder {
		// Another path is another folder, with a mark of its own
		sum := sha256.Sum256([]byte(dir))
		key := p.key("marked." + hex.EncodeToString(sum[:6]))
		mark = func(ctx context.Context) {
			// It is the folder: a copy just went into it
			_, _ = Here(ctx, db, key, dir, true, now, func() ([]string, error) { return nil, nil })
		}
		var err error
		here, err = Here(ctx, db, key, dir, true, now, func() ([]string, error) {
			names, err := p.Expected()
			for i, n := range names {
				names[i] = filepath.Join(dir, n)
			}
			return names, err
		})
		// A folder that takes no marker is there all the same
		if err != nil && !here {
			return nil, err
		}
	}
	if err := p.note(ctx, db, !here, now); err != nil {
		return nil, err
	}
	if !here {
		return nil, awayError(dir)
	}
	t, err := target.OpenFiles(ctx, set, o, p.Sub, p.Names)
	if err != nil || mark == nil {
		return t, err
	}
	f := &folderOf{Target: t, dir: dir, mark: mark}
	f.marked = f.hasMarker()
	return f, nil
}

func awayError(dir string) error {
	return fmt.Errorf("the folder %s of the backup target %w", dir, ErrAway)
}

// folderOf is a folder that gets its marker with the first copy in it, which
// makes the folder. A run may take long, so the marker is looked for with
// each copy: the drive may go away in between.
type folderOf struct {
	target.Target
	dir    string
	marked bool // the marker was there, so it has to be
	mark   func(context.Context)
}

func (f *folderOf) hasMarker() bool {
	_, err := os.Stat(filepath.Join(f.dir, Marker))
	return err == nil
}

func (f *folderOf) away() bool { return f.marked && !f.hasMarker() }

func (f *folderOf) Put(ctx context.Context, name, path string) error {
	if f.away() {
		return awayError(f.dir)
	}
	if err := f.Target.Put(ctx, name, path); err != nil {
		return err
	}
	if f.away() {
		// It landed beside the drive
		_ = f.Target.Delete(ctx, name)
		return awayError(f.dir)
	}
	if !f.marked {
		f.mark(ctx)
		f.marked = f.hasMarker()
	}
	return nil
}

func (f *folderOf) Delete(ctx context.Context, name string) error {
	err := f.Target.Delete(ctx, name)
	if errors.Is(err, os.ErrNotExist) && f.away() {
		return awayError(f.dir)
	}
	return err
}

func (p Place) note(ctx context.Context, db *store.DB, away bool, now time.Time) error {
	_, was, err := db.GetConfig(ctx, p.key(awaySuffix))
	if err != nil || was == away {
		return err
	}
	if !away {
		return db.DeleteConfig(ctx, p.key(awaySuffix))
	}
	return store.PutConfig(ctx, db, p.key(awaySuffix), "1", now)
}

// AwayPlace is a feature's folder on a target that did not hold its copies
// when it was last opened.
type AwayPlace struct {
	TargetID int64
	// Target is the target's name, Feature the folder's: recordings,
	// voicemail or fax.
	Target, Feature string
}

// AwayPlaces lists them by target. One somebody turned off is not used.
func AwayPlaces(ctx context.Context, q store.Querier) ([]AwayPlace, error) {
	rows, err := q.Query(ctx, `SELECT t.id, t.name, c.key FROM server_config c
		JOIN backup_targets t ON c.key LIKE '`+awayPrefix+`' || t.id || '.%.`+awaySuffix+`'
		WHERE t.enabled = 1
		ORDER BY t.name, c.key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AwayPlace
	for rows.Next() {
		var a AwayPlace
		var key string
		if err := rows.Scan(&a.TargetID, &a.Target, &key); err != nil {
			return nil, err
		}
		a.Feature = strings.Split(key, ".")[2]
		out = append(out, a)
	}
	return out, rows.Err()
}
