package media

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/found"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"

	"time"
)

// Found lists the recordings of prompts and announcements a restored
// database does not know (package found). Nothing in them says which prompt
// they belong to, so they can only be removed, or uploaded again.
func (s *Service) Found() found.Source { return foundFiles{s} }

type foundFiles struct{ s *Service }

func (foundFiles) Kinds() []string { return []string{found.KindPrompt} }

func (f foundFiles) Find(ctx context.Context, _ found.Gap, _ []found.TargetRef) (out []found.Item, _ []found.NotLooked, err error) {
	if f.s.dir == "" {
		return nil, nil, nil
	}
	known, err := f.s.named(ctx)
	if err != nil {
		return nil, nil, err
	}
	err = found.Walk(filepath.Join(f.s.dir, CustomDir), time.Now(), true, func(path string, info fs.FileInfo) {
		if name := filepath.Base(path); !known[name] {
			out = append(out, found.Item{ID: found.KindPrompt + ":" + name, Kind: found.KindPrompt, File: CustomDir + "/" + name,
				SizeBytes: found.Size(path), MadeAt: httpx.TimeOf(info.ModTime()), OnServer: true})
		}
	})
	return out, nil, err
}

func (foundFiles) Adopt(context.Context, found.Gap, found.Item) error { return found.ErrNoOwner }

func (f foundFiles) Remove(ctx context.Context, it found.Item) error {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()
	known, err := f.s.named(ctx)
	if err != nil {
		return err
	}
	if name := filepath.Base(it.File); known[name] {
		return found.ErrGone
	}
	return os.RemoveAll(filepath.Join(f.s.dir, filepath.FromSlash(it.File)))
}
