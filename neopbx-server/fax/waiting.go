package fax

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// While the drive with the faxes is away, the files of new ones are not written
// below its mount point, where the drive would cover them once it is back, but
// into WaitingDir in the server's data folder (#2888), as call recordings are.
// They are opened, mailed, archived and deleted there like any other, and
// bringBack moves them to the drive once it is back. A fax that waits is one
// with a folder there; its entry names only the token.

// WaitingDir is that folder in the data folder.
const WaitingDir = "fax-waiting"

// keyWaitingError is why the last fax could not be moved to the drive, "" while
// none failed.
const keyWaitingError = "fax.waiting_last_error"

// errNoRoom: the drive with the faxes is away and the server's disk is too full
// for more, by the limits of Storage. A fax being received stays with Asterisk
// and is taken in later.
var errNoRoom = errors.New("fax: the drive with the faxes is away and the server's disk is too full to keep more")

// waitingFolder is the folder of a fax that waits, WaitingDir itself for "".
func (s *Service) waitingFolder(token string) string {
	data := s.o.DataDir
	if data == "" {
		data = s.o.MediaDir
	}
	return filepath.Join(data, WaitingDir, token)
}

// waits reports whether the document of the fax waits for its drive.
func (s *Service) waits(token string) bool {
	_, err := os.Stat(filepath.Join(s.waitingFolder(token), pdfName))
	return err == nil
}

// document is where the PDF of the fax is.
func (s *Service) document(token string) string {
	if s.waits(token) {
		return filepath.Join(s.waitingFolder(token), pdfName)
	}
	return filepath.Join(s.folder(token), pdfName)
}

// waiting are the faxes that wait and have an entry.
func (s *Service) waiting(ctx context.Context) ([]string, error) {
	if s.o.MediaDir == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(s.waitingFolder(""))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() || !reToken.MatchString(e.Name()) {
			continue
		}
		known, err := folders(ctx, s.o.DB, `SELECT file FROM faxes WHERE file = ?`, e.Name())
		if err != nil {
			return nil, err
		}
		out = append(out, known...)
	}
	return out, nil
}

// Waiting answers how many faxes wait to be moved to their drive, and why the
// last one could not be.
func (s *Service) Waiting(ctx context.Context) (n int, why string, err error) {
	list, err := s.waiting(ctx)
	if err != nil || len(list) == 0 {
		return 0, "", err
	}
	why, _, err = s.o.DB.GetConfig(ctx, keyWaitingError)
	return len(list), why, err
}

// bringBack moves the faxes that wait to the drive, once it is there. One that
// cannot be moved stays where it is and holds none of the others back.
func (s *Service) bringBack(ctx context.Context) (moved int, err error) {
	list, err := s.waiting(ctx)
	if err != nil {
		return 0, err
	}
	if len(list) == 0 {
		if s.o.MediaDir != "" {
			_ = os.Remove(s.waitingFolder("")) // only an empty one goes
		}
		return 0, s.o.DB.ClearConfig(ctx, keyWaitingError, s.now())
	}
	_, had, err := s.Waiting(ctx)
	if err != nil {
		return 0, err
	}
	why := ""
	for _, token := range list {
		if away, err := s.FilesAway(ctx); err != nil || away {
			return moved, err
		}
		ok, err := s.moveBack(ctx, token)
		if ctx.Err() != nil {
			return moved, ctx.Err()
		}
		if err != nil {
			why = err.Error()
			logging.Logf("fax", "WARN: the fax %s could not be moved to the drive with the faxes and stays where it is: %v", token, err)
		}
		if ok {
			moved++
		}
	}
	if moved > 0 {
		logging.Logf("fax", "moved %d faxes that came while their drive was away to it", moved)
	}
	if why != had {
		err = store.PutConfig(ctx, s.o.DB, keyWaitingError, why, s.now())
	}
	return moved, err
}

// moveBack moves the files of one fax: they go from the server's disk only when
// the drive has them whole and is still there.
func (s *Service) moveBack(ctx context.Context, token string) (bool, error) {
	s.waitMu.Lock()
	defer s.waitMu.Unlock()
	from, to := s.waitingFolder(token), s.folder(token)
	entries, err := os.ReadDir(from)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil // deleted meanwhile
	}
	if err != nil {
		return false, err
	}
	if err := os.MkdirAll(to, 0o2750); err != nil {
		return false, err
	}
	for _, e := range entries {
		if e.Name() != pdfName && e.Name() != tifName {
			continue
		}
		if err := copies.CopyChecked(ctx, filepath.Join(from, e.Name()), filepath.Join(to, e.Name()), -1); err != nil {
			return false, err
		}
	}
	if away, err := s.FilesAway(ctx); err != nil || away {
		return false, err // it went meanwhile: what was written may be on the empty mount point
	}
	return true, os.RemoveAll(from)
}
