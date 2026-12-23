package chat

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/found"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// FoundFiles lists the chat's files a restored database does not know
// (package found). Their messages are gone, so they can only be removed.
func FoundFiles(db *store.DB, dir string) found.Source { return foundFiles{db, dir} }

type foundFiles struct {
	db  *store.DB
	dir string
}

var reFileToken = regexp.MustCompile(`^[0-9A-Za-z_-]{16,}$`)

func (foundFiles) Kinds() []string { return []string{found.KindChatFile} }

func (f foundFiles) Find(ctx context.Context, _ found.Gap, _ []found.TargetRef) (out []found.Item, _ []found.NotLooked, err error) {
	if f.dir == "" {
		return nil, nil, nil
	}
	tokens, err := fileTokens(ctx, f.db, `SELECT token FROM chat_files`)
	if err != nil {
		return nil, nil, err
	}
	known := make(map[string]bool, len(tokens))
	for _, t := range tokens {
		known[t] = true
	}
	err = found.Walk(f.dir, time.Now(), false, func(path string, info fs.FileInfo) {
		name := filepath.Base(path)
		if reFileToken.MatchString(name) && !known[name] {
			out = append(out, found.Item{ID: found.KindChatFile + ":" + name, Kind: found.KindChatFile, File: FilesFolder + "/" + name[:2] + "/" + name,
				SizeBytes: info.Size(), MadeAt: httpx.TimeOf(info.ModTime()), OnServer: true})
		}
	})
	return out, nil, err
}

func (foundFiles) Adopt(context.Context, found.Gap, found.Item) error { return found.ErrNoOwner }

func (f foundFiles) Remove(ctx context.Context, it found.Item) error {
	name := filepath.Base(it.File)
	if tokens, err := fileTokens(ctx, f.db, `SELECT token FROM chat_files WHERE token = ?`, name); err != nil {
		return err
	} else if len(tokens) > 0 {
		return found.ErrGone
	}
	return os.Remove(filepath.Join(f.dir, name[:2], name))
}
