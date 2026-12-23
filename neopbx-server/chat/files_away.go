package chat

import (
	"context"
	"path/filepath"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// filesMarkedKey remembers in server_config that the folder of the chat's
// files has its marker (copies.Here).
const filesMarkedKey = "chat.files_marked"

// FilesAway reports whether the chat's files are not where the server keeps
// them, in dir, as on a drive that is not mounted.
func FilesAway(ctx context.Context, db *store.DB, dir string, now time.Time) (bool, error) {
	here, err := filesHere(ctx, db, dir, false, now)
	return !here && err == nil, err
}

func filesHere(ctx context.Context, db *store.DB, dir string, mark bool, now time.Time) (bool, error) {
	if dir == "" {
		return true, nil
	}
	return copies.HereQuery(ctx, db, filesMarkedKey, dir, mark, now, `SELECT token FROM chat_files WHERE token <> '' ORDER BY id LIMIT ?`,
		func(scan func(...any) error) (string, error) {
			var token string
			err := scan(&token)
			if len(token) < 2 {
				return filepath.Join(dir, token), err
			}
			return filepath.Join(dir, token[:2], token), err
		})
}
