package ivr

import (
	"context"
	"path/filepath"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// filesMarkedKey remembers in server_config that the folder of the greetings
// has its marker (copies.Here).
const filesMarkedKey = "ivr.greetings_marked"

// GreetingsAway reports whether the uploaded greetings are not where the
// server keeps them, in dir, as on a drive that is not mounted.
func GreetingsAway(ctx context.Context, db *store.DB, dir string, now time.Time) (bool, error) {
	here, err := GreetingsHere(ctx, db, dir, false, now)
	return !here && err == nil, err
}

// GreetingsHere is the opposite; mark notes that they are there. A folder that
// never had the marker is there whatever it holds: a backup from before it had
// the greetings brings menus without their files (#2948).
func GreetingsHere(ctx context.Context, db *store.DB, dir string, mark bool, now time.Time) (bool, error) {
	if dir == "" {
		return true, nil
	}
	return copies.Here(ctx, db, filesMarkedKey, dir, mark, now, func() ([]string, error) {
		if _, marked, err := db.GetConfig(ctx, filesMarkedKey); err != nil || !marked {
			return nil, err
		}
		known, err := uploaded(ctx, db)
		var files []string
		for file := range known {
			if len(files) < copies.HereSample {
				files = append(files, filepath.Join(dir, file))
			}
		}
		return files, err
	})
}

// uploaded are the files of the greetings the menus have.
func uploaded(ctx context.Context, db *store.DB) (map[string]bool, error) {
	menus, _, err := List(ctx, db, access.Scope{All: true}, 1000000, 0)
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
