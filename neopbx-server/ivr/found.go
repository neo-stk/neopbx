package ivr

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/found"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Found lists the uploaded greetings no menu of a restored database has
// (package found). They can only be removed, or uploaded again.
func Found(db *store.DB, r *Recordings) found.Source { return foundFiles{db, r} }

type foundFiles struct {
	db *store.DB
	r  *Recordings
}

func (foundFiles) Kinds() []string { return []string{found.KindMenuGreeting} }

func (f foundFiles) known(ctx context.Context) (map[string]bool, error) {
	menus, _, err := List(ctx, f.db, access.Scope{All: true}, 1000000, 0)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, m := range menus {
		for _, g := range m.Greetings {
			if g.HasRecording {
				out[name(m.ID, g.Language)+".wav"] = true
			}
		}
	}
	return out, nil
}

func (f foundFiles) Find(ctx context.Context, _ found.Gap, _ []found.TargetRef) (out []found.Item, _ []found.NotLooked, err error) {
	known, err := f.known(ctx)
	if err != nil {
		return nil, nil, err
	}
	err = found.Walk(f.r.Dir, time.Now(), false, func(path string, info fs.FileInfo) {
		if file := filepath.Base(path); !known[file] {
			out = append(out, found.Item{ID: found.KindMenuGreeting + ":" + file, Kind: found.KindMenuGreeting, File: GreetingsFolder + "/" + file,
				SizeBytes: info.Size(), MadeAt: httpx.TimeOf(info.ModTime()), OnServer: true})
		}
	})
	return out, nil, err
}

func (foundFiles) Adopt(context.Context, found.Gap, found.Item) error { return found.ErrNoOwner }

func (f foundFiles) Remove(ctx context.Context, it found.Item) error {
	known, err := f.known(ctx)
	if err != nil {
		return err
	}
	file := filepath.Base(it.File)
	if known[file] {
		return found.ErrGone
	}
	if err := os.Remove(filepath.Join(f.r.Dir, file)); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
