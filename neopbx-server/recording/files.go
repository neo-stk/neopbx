package recording

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
)

// ErrFilesAway: a recording is not deleted, because the folder of the
// recordings does not hold them, as while its drive is not mounted. The file
// would come back with the drive, and nothing would name it (#2792).
var ErrFilesAway = errors.New("recording: the drive with the recordings is away")

// filesMarkedKey remembers in server_config that the folder of the
// recordings has its marker (copies.Here).
const filesMarkedKey = "recording.files_marked"

// FilesAway reports whether the recordings are not where the server keeps
// them, as on a drive that is not mounted.
func (s *Service) FilesAway(ctx context.Context) (bool, error) {
	here, err := s.filesHere(ctx, false)
	return !here && err == nil, err
}

func (s *Service) filesHere(ctx context.Context, mark bool) (bool, error) {
	return copies.Here(ctx, s.o.Store, filesMarkedKey, s.Dir(), mark, s.o.Now(), func() ([]string, error) {
		rows, err := s.o.Store.Query(ctx, `SELECT file FROM recordings WHERE file <> '' AND file NOT LIKE ? AND state = ? AND location <> ? ORDER BY started_at, id LIMIT ?`,
			WaitingDir+"/%", StateReady, LocationArchive, copies.HereSample)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var files []string
		for rows.Next() {
			var f string
			if err := rows.Scan(&f); err != nil {
				return nil, err
			}
			files = append(files, s.path(f))
		}
		return files, rows.Err()
	})
}

// path is where the file of a recording is on the server: in the media folder,
// or in the data folder while it waits for its drive (WaitingDir).
func (s *Service) path(file string) string {
	file = filepath.Clean("/" + file)
	if file == "/"+WaitingDir || strings.HasPrefix(file, "/"+WaitingDir+"/") {
		return filepath.Join(s.o.DataDir, file)
	}
	return filepath.Join(s.o.MediaDir, file)
}

// mayRemoveFile is ErrFilesAway for a recording whose file is not there only
// because its drive is away or does not answer.
func (s *Service) mayRemoveFile(ctx context.Context, row Row) error {
	if row.File == "" || row.Location == LocationArchive {
		return nil
	}
	_, err := os.Stat(s.path(row.File))
	if err == nil {
		return nil
	}
	if away, aerr := s.FilesAway(ctx); aerr != nil {
		return aerr
	} else if away {
		return ErrFilesAway
	}
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// fileThere reports whether the file local of a recording is on the server.
// failed is why it is not, nil while its drive is away and it only waits.
func (s *Service) fileThere(ctx context.Context, local string) (there bool, failed, err error) {
	_, serr := os.Stat(local)
	if serr == nil {
		return true, nil, nil
	}
	if away, err := s.FilesAway(ctx); away || err != nil {
		return false, nil, err
	}
	if errors.Is(serr, os.ErrNotExist) {
		serr = errors.New("the file of the recording is missing on the server")
	}
	return false, serr, nil
}
