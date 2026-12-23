package music

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/neodeskapp/neopbx/neopbx-server/audio"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
	consolemedia "github.com/neodeskapp/neopbx/neopbx-server/console/media"
)

// filesMarkedKey remembers in server_config that the folder of the music has
// its marker (copies.Here).
const filesMarkedKey = "music.files_marked"

// FilesAway reports whether the uploaded music is not where the server keeps
// it, as on a drive that is not mounted.
func (s *Service) FilesAway(ctx context.Context) (bool, error) {
	here, err := s.filesHere(ctx, false)
	return !here && err == nil, err
}

func (s *Service) filesHere(ctx context.Context, mark bool) (bool, error) {
	if s.Media == nil || s.Media.Dir() == "" {
		return true, nil
	}
	return copies.HereQuery(ctx, s.DB, filesMarkedKey, filepath.Join(s.Media.Dir(), consolemedia.MOHDir), mark, s.now(),
		`SELECT class_id, position, token FROM music_files ORDER BY id LIMIT ?`,
		func(scan func(...any) error) (string, error) {
			var class int64
			var position int
			var token string
			if err := scan(&class, &position, &token); err != nil {
				return "", fmt.Errorf("read the music: %w", err)
			}
			return filepath.Join(s.classDir(class), fileName(position, token)+"."+audio.FormatSLN16), nil
		})
}
