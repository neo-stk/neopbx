package copies

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// ErrAway: the place a target names does not hold the copies the server
// expects there, as when its drive is away or the target was pointed at
// another server, bucket or folder. A copy that is not found then is not
// gone, and a new one would land beside the others.
var ErrAway = errors.New("does not hold the copies the server expects")

// Place is where a feature keeps copies on a target.
type Place struct {
	TargetID int64
	// Sub is the folder on the target; its first part names the feature. ""
	// is the target's own folder, which holds the Backups.
	Sub string
	// Part tells the places of a feature with more than one on a target
	// apart, "" for the only one or the first.
	Part  string
	Names *regexp.Regexp
	// Expected answers the names of up to HereSample copies that have to be
	// there, the oldest.
	Expected func() ([]string, error)
	// DataDir is the server's data folder, where it keeps its marks on
	// targets (Marks): nothing is removed where another server with its id
	// works.
	DataDir string
}

// Backups is the feature of the target's own folder.
const Backups = "backups"

// key is a key of the place in server_config:
// backup_target.<id>.<feature>.<what>, or .<feature>.<part>.<what>.
func (p Place) key(what string) string {
	feature, _, _ := strings.Cut(p.Sub, "/")
	if feature == "" {
		feature = Backups
	}
	if p.Part != "" {
		feature += "." + p.Part
	}
	return awayPrefix + strconv.FormatInt(p.TargetID, 10) + "." + feature + "." + what
}

// Found is where the copies of a feature were when they were last found on a
// target, "" when nobody looked yet. part is Place.Part.
func Found(ctx context.Context, db *store.DB, targetID int64, feature, part string) (string, error) {
	place, _, err := db.GetConfig(ctx, Place{TargetID: targetID, Sub: feature, Part: part}.key(placeKey))
	return place, err
}

const (
	awayPrefix, awaySuffix = "backup_target.", "away"
	// placeKey holds where the copies are: the target's place
	// (target.Settings.Place) when they were last found there. markedKey
	// holds the same once the folder there has its marker. triedKey holds the
	// place where the first copy was tried and none arrived yet.
	placeKey, markedKey, triedKey = "place", "marked", "tried"
)

// Open opens the place on the target with the settings set. It has to be the
// one with the copies (here), else the error is ErrAway, which Admin home
// names until the place opens again (AwayPlaces).
func (p Place) Open(ctx context.Context, db *store.DB, set target.Settings, o target.Options, now time.Time) (target.Target, error) {
	var t target.Files
	var err error
	if p.Sub == "" {
		t, err = target.OpenBackups(ctx, set, o)
	} else {
		t, err = target.OpenFiles(ctx, set, o, p.Sub, p.Names)
	}
	if err != nil {
		return nil, err
	}
	f := &placed{Files: t, p: p, db: db, now: now, at: set.Place(), kind: set.Kind,
		marks: Marks{DB: db, DataDir: p.DataDir, TargetID: p.TargetID, Settings: set, Options: o, Now: now}}
	here, was, err := f.here(ctx)
	if err == nil {
		err = p.note(ctx, db, here, f.at, was, now)
	}
	if err == nil && !here {
		err = f.away(was)
	}
	if err != nil {
		t.Close()
		return nil, err
	}
	return f, nil
}

// placed is a target opened at the place with its copies. A folder gets its
// marker with the first copy in it, which makes the folder. A run may take
// long, so the marker is looked for with each copy: the drive may go away in
// between.
type placed struct {
	target.Files
	p    Place
	db   *store.DB
	now  time.Time
	at   string // the target's place now
	kind string
	// known: the server remembers that its copies are here. marked: the
	// marker was there, so it has to be.
	known, marked bool
	// tried: no copy ever arrived here, as far as the server knows.
	tried bool
	marks Marks
	// lookedAt is when the server's mark was last looked at, other that a copy
	// found another server's there.
	lookedAt time.Time
	other    bool
}

// here reports whether the place is the one with the copies, else where they
// were last found when that is another place.
//
// Without copies the server expects, any place is, except a folder that had
// the marker and lacks it: its drive is away also when nothing was in it. An
// empty marker is an admin's word that the place is meant to be as it is.
// The server's own marker says so only where the copies were last found: it
// may be left from before the target moved away and back.
//
// Where only a first copy was tried and none arrived, nothing can be missing:
// one that waits for its removal is no proof that the place is another one
// (#2863).
//
// Without a word from a marker the copies themselves say it. Where nobody
// looked before, the oldest and most of the next oldest have to be there: a
// copy that came while the drive was away is never the oldest. Where the
// marker is gone or the target was moved, all of them have to be, as when
// somebody restored or moved the folder.
//
// An object storage has no drive that goes away, and rules for old objects
// may take a marker, so there anything below the prefix will do while the
// target was not moved.
func (f *placed) here(ctx context.Context) (is bool, was string, err error) {
	last, _, err := f.db.GetConfig(ctx, f.p.key(placeKey))
	if err != nil {
		return false, "", err
	}
	marked, _, err := f.db.GetConfig(ctx, f.p.key(markedKey))
	if err != nil {
		return false, "", err
	}
	f.known, f.marked = last == f.at, f.mounts() && marked == f.at
	moved := last != "" && last != f.at
	if moved {
		was = last
	}
	size, marker, err := f.Has(ctx, Marker)
	if err != nil {
		if f.kind == target.KindFolder {
			return false, was, nil // a drive that does not answer
		}
		return false, "", err
	}
	if marker && (size == 0 || !moved) {
		if size == 0 {
			// Its word counts once; a folder that takes no marker keeps it
			if f.Mark(ctx) == nil || !f.known || f.mounts() && !f.marked {
				if err := f.audit(ctx, was); err != nil {
					return false, "", err
				}
			}
		}
		return true, "", f.remember(ctx, f.mounts())
	}
	if f.known && !f.mounts() {
		if holds, err := f.Holds(ctx); err != nil || holds {
			return holds, "", err
		}
	}
	if last == "" {
		tried, _, err := f.db.GetConfig(ctx, f.p.key(triedKey))
		if err != nil {
			return false, "", err
		}
		if f.tried = tried == f.at; f.tried {
			return true, "", nil
		}
	}
	names, err := f.p.Expected()
	if err != nil {
		return false, "", err
	}
	if len(names) == 0 {
		return !f.marked, was, nil
	}
	there := 0
	for i, name := range names {
		_, ok, err := f.Has(ctx, name)
		if err != nil {
			return false, "", err
		}
		if ok {
			there++
		} else if i == 0 || f.marked || moved {
			return false, was, nil
		}
	}
	if 2*there <= len(names) {
		return false, was, nil
	}
	return true, "", f.settle(ctx)
}

// audit notes that an empty marker was found. Nobody signs in to make one, and
// from then on copies that are not there count as removed.
func (f *placed) audit(ctx context.Context, was string) error {
	details := map[string]any{"place": f.at, "folder": f.p.Sub}
	if was != "" {
		details["previous_place"] = was
	}
	return auditlog.Write(ctx, f.db, auditlog.Actor{Via: auditlog.ViaSystem}, auditlog.Entry{Action: "backup.target_starts_empty",
		TargetType: "backup_target", TargetID: strconv.FormatInt(f.p.TargetID, 10), Details: details})
}

// mounts: the place is a folder, whose drive may go away.
func (f *placed) mounts() bool { return f.kind != target.KindS3 }

// settle marks the folder that is there and remembers the place.
func (f *placed) settle(ctx context.Context) error {
	// A folder that takes no marker is there all the same
	return f.remember(ctx, f.mounts() && f.Mark(ctx) == nil)
}

func (f *placed) remember(ctx context.Context, marked bool) error {
	if f.known && f.marked == marked {
		return nil
	}
	err := f.db.InTx(ctx, func(tx *store.Tx) error {
		if err := store.PutConfig(ctx, tx, f.p.key(placeKey), f.at, f.now); err != nil || !marked {
			return err
		}
		return store.PutConfig(ctx, tx, f.p.key(markedKey), f.at, f.now)
	})
	if err == nil {
		f.known, f.marked = true, marked
	}
	return err
}

// gone reports whether the drive went away since the place was opened.
func (f *placed) gone(ctx context.Context) (bool, error) {
	if !f.marked {
		return false, nil
	}
	_, there, err := f.Has(ctx, Marker)
	return !there && err == nil, err
}

// Path names what is below a target's place (target.Settings.Place), each part
// a folder or a file, "" for none.
func Path(place string, below ...string) string {
	for _, b := range below {
		if b != "" {
			place = strings.TrimSuffix(place, "/") + "/" + b
		}
	}
	return place
}

func (f *placed) away(was string) error {
	at := Path(f.at, f.p.Sub)
	if was != "" {
		return fmt.Errorf("the place %s of the backup target %w; they were last in %s", at, ErrAway, Path(was, f.p.Sub))
	}
	return fmt.Errorf("the place %s of the backup target %w, is its drive away?", at, ErrAway)
}

func (f *placed) Put(ctx context.Context, name, path string) error {
	if gone, err := f.gone(ctx); err != nil {
		return err
	} else if gone {
		return f.away("")
	}
	if !f.known && !f.tried {
		if err := store.PutConfig(ctx, f.db, f.p.key(triedKey), f.at, f.now); err != nil {
			return err
		}
		f.tried = true
	}
	// The mark is there before the copy, so who sees the copy sees whose it is.
	// The copy is made whatever the mark says, and a look that fails here is made
	// again before anything is removed
	if f.lookedAt.IsZero() && !f.other {
		if err := f.look(ctx); errors.Is(err, ErrOtherServer) {
			f.other = true
		} else if err != nil && ctx.Err() == nil {
			logging.Logf("backup", "WARN: look for another server's mark on %s: %v", f.at, err)
		}
	}
	if err := f.Files.Put(ctx, name, path); err != nil {
		return err
	}
	if gone, err := f.gone(ctx); err != nil {
		return err
	} else if gone {
		// It landed beside the drive
		_ = f.Files.Delete(ctx, name)
		return f.away("")
	}
	if !f.known || f.mounts() && !f.marked {
		return f.settle(ctx)
	}
	return nil
}

// look looks at the server's mark on the target, at most once a minute.
func (f *placed) look(ctx context.Context) error {
	if !f.lookedAt.IsZero() && time.Since(f.lookedAt) < lookAfter {
		return nil
	}
	if err := f.marks.Look(ctx, true); err != nil {
		return err
	}
	f.lookedAt = time.Now()
	return nil
}

func (f *placed) Delete(ctx context.Context, name string) error {
	if err := f.look(ctx); err != nil {
		return err
	}
	err := f.Files.Delete(ctx, name)
	if errors.Is(err, os.ErrNotExist) {
		if gone, gerr := f.gone(ctx); gerr != nil {
			return gerr
		} else if gone {
			return f.away("")
		}
	}
	return err
}

// awayNote is what server_config keeps of a place without its copies.
type awayNote struct {
	Place string `json:"place"`
	Was   string `json:"was,omitempty"`
	Sub   string `json:"sub"`
}

func (p Place) note(ctx context.Context, db *store.DB, here bool, at, was string, now time.Time) error {
	key := p.key(awaySuffix)
	have, there, err := db.GetConfig(ctx, key)
	if err != nil || here && !there {
		return err
	}
	if here {
		return db.DeleteConfig(ctx, key)
	}
	raw, err := json.Marshal(awayNote{Place: at, Was: was, Sub: p.Sub})
	if err != nil || string(raw) == have {
		return err
	}
	return store.PutConfig(ctx, db, key, string(raw), now)
}

// AwayPlace is a feature's folder on a target that did not hold its copies
// when it was last opened.
type AwayPlace struct {
	TargetID int64
	// Target is the target's name, Feature the folder's: recordings,
	// voicemail, fax, chat-archive or Backups.
	Target, Feature string
	// Place is where the target points, Was where its copies were last
	// found when that is another place, and Folder the feature's folder in
	// both, "" for the backups.
	Place, Was, Folder string
}

// AwayPlaces lists them by target. One somebody turned off is not used.
func AwayPlaces(ctx context.Context, q store.Querier) ([]AwayPlace, error) {
	rows, err := q.Query(ctx, `SELECT t.id, t.name, c.key, c.value FROM server_config c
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
		var key, value string
		if err := rows.Scan(&a.TargetID, &a.Target, &key, &value); err != nil {
			return nil, err
		}
		var n awayNote
		if err := json.Unmarshal([]byte(value), &n); err != nil {
			return nil, fmt.Errorf("%s: %w", key, err)
		}
		a.Feature, a.Place, a.Was, a.Folder = strings.Split(key, ".")[2], n.Place, n.Was, n.Sub
		out = append(out, a)
	}
	return out, rows.Err()
}
