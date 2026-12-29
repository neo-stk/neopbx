package voicemail

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
	"github.com/neodeskapp/neopbx/neopbx-server/console/media"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// While the drive with the greetings is away, one uploaded in the console is
// refused (ErrGreetingsAway): whoever sends it reads why and does it again.
// One spoken on the phone cannot be, so it waits in GreetingsWaitingDir in the
// server's data folder and moves to the drive once that is back (#2917). It
// plays in the console meanwhile; Asterisk does not read that folder, so callers
// hear the standard greeting until then.

// GreetingsWaitingDir is that folder in the data folder.
const GreetingsWaitingDir = "voicemail-greetings-waiting"

const (
	greetingsFolder = Folder + "/greetings"
	// greetingsMarkedKey remembers in server_config that the folder has its
	// marker (copies.Here).
	greetingsMarkedKey = "voicemail.greetings_marked"
	// keyGreetingsWaitingError is why the last greeting could not be moved, ""
	// while none failed.
	keyGreetingsWaitingError = "voicemail.greetings_waiting_last_error"
)

// GreetingsFolder is the folder of the greetings in the media folder.
const GreetingsFolder = greetingsFolder

// isWaitingGreeting reports a greeting that waits for its drive.
func isWaitingGreeting(folder string) bool { return strings.HasPrefix(folder, GreetingsWaitingDir+"/") }

// GreetingsAway reports whether the greetings are not where the server keeps
// them, as on a drive that is not mounted.
func (s *Service) GreetingsAway(ctx context.Context) (bool, error) {
	here, err := s.greetingsHere(ctx, false)
	return !here && err == nil, err
}

func (s *Service) greetingsHere(ctx context.Context, mark bool) (bool, error) {
	return copies.HereQuery(ctx, s.o.DB, greetingsMarkedKey, filepath.Join(s.o.MediaDir, greetingsFolder), mark, s.o.Now(),
		`SELECT folder FROM voicemail_greetings WHERE folder NOT LIKE '`+GreetingsWaitingDir+`/%' ORDER BY created_at, folder LIMIT ?`,
		func(scan func(...any) error) (string, error) {
			var folder string
			err := scan(&folder)
			return filepath.Join(s.o.MediaDir, filepath.FromSlash(folder)), err
		})
}

// waitingGreeting writes one that waits, unless the server's own disk is full
// by the limits of Storage.
func (s *Service) waitingGreeting(ctx context.Context, c media.Converted, original []byte) (string, error) {
	if s.o.DiskFull != nil {
		size := int64(len(original))
		for _, data := range c.Encoded.Files {
			size += int64(len(data))
		}
		if s.o.DiskFull(ctx, size) {
			return "", errors.New("the drive with the greetings is away, and the server's own disk is too full for one that waits for it")
		}
	}
	return s.writeGreeting(GreetingsWaitingDir, c, original)
}

func (s *Service) waitingGreetings(ctx context.Context) ([]string, error) {
	rows, err := s.o.DB.Query(ctx, `SELECT folder FROM voicemail_greetings WHERE folder LIKE ? ORDER BY created_at, folder`, GreetingsWaitingDir+"/%")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var f string
		if err := rows.Scan(&f); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// bringGreetingsBack moves the greetings that wait to the drive, once it is
// there. One that cannot be moved stays and holds none of the others back.
func (s *Service) bringGreetingsBack(ctx context.Context) error {
	list, err := s.waitingGreetings(ctx)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		return s.o.DB.ClearConfig(ctx, keyGreetingsWaitingError, s.o.Now())
	}
	why, moved := "", 0
	for _, folder := range list {
		if away, err := s.GreetingsAway(ctx); err != nil || away {
			return err
		}
		ok, err := s.moveGreeting(ctx, folder)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			why = err.Error()
			logging.Logf("voicemail", "WARN: a greeting could not be moved to its drive and stays where it is: %v", err)
		}
		if ok {
			moved++
		}
	}
	if moved > 0 {
		logging.Logf("voicemail", "moved %d greetings recorded while their drive was away to it", moved)
		s.Changed()
	}
	had, _, err := s.o.DB.GetConfig(ctx, keyGreetingsWaitingError)
	if err == nil && had != why {
		err = store.PutConfig(ctx, s.o.DB, keyGreetingsWaitingError, why, s.o.Now())
	}
	return err
}

// moveGreeting moves one: its files go from the server's disk only when the
// drive has them whole and is still there.
func (s *Service) moveGreeting(ctx context.Context, folder string) (bool, error) {
	to := greetingsFolder + strings.TrimPrefix(folder, GreetingsWaitingDir)
	from, err := s.mediaPath(folder)
	if err != nil {
		return false, err
	}
	dst, err := s.mediaPath(to)
	if err != nil {
		return false, err
	}
	files, err := os.ReadDir(from)
	if err != nil {
		return false, err
	}
	if err := mkdir(dst); err != nil {
		return false, err
	}
	for _, f := range files {
		if err := copies.CopyChecked(ctx, filepath.Join(from, f.Name()), filepath.Join(dst, f.Name()), -1); err != nil {
			return false, err
		}
	}
	if away, err := s.GreetingsAway(ctx); err != nil || away {
		return false, err // it went meanwhile
	}
	res, err := s.o.DB.Exec(ctx, `UPDATE voicemail_greetings SET folder = ? WHERE folder = ?`, to, folder)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		s.removeFile(to) // replaced or deleted meanwhile
	}
	if err == nil {
		s.removeFile(folder)
	}
	return n > 0, err
}

// cleanGreetings removes what a stop of the server left in the folder: those
// older than an hour that no box names.
func (s *Service) cleanGreetings(ctx context.Context) error {
	root := filepath.Join(s.dataDir(), GreetingsWaitingDir)
	entries, err := os.ReadDir(root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	names, err := s.namedFiles(ctx)
	if err != nil {
		return err
	}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || names[GreetingsWaitingDir+"/"+e.Name()] || s.o.Now().Sub(info.ModTime()) < time.Hour {
			continue
		}
		if err := os.RemoveAll(filepath.Join(root, e.Name())); err != nil {
			return err
		}
	}
	_ = os.Remove(root) // only an empty one goes
	return nil
}
