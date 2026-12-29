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
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// While the drive with the messages is away, new ones are not written below
// its mount point, where the drive would cover them once it is back, but into
// WaitingDir in the server's data folder (#2888), as call recordings are. They
// are heard in the console and the apps, archived and deleted there like any
// other; Asterisk does not read that folder, so on the phone they play once
// bringBack has moved them to the drive.

// WaitingDir is that folder in the data folder.
const WaitingDir = "voicemail-waiting"

// keyWaitingError is why the last message could not be moved to the drive, ""
// while none failed.
const keyWaitingError = "voicemail.waiting_last_error"

func (s *Service) dataDir() string {
	if s.o.DataDir == "" {
		return s.o.MediaDir
	}
	return s.o.DataDir
}

// newFile names the file of a new message of the box.
func (s *Service) newFile(ctx context.Context, boxID int64) (string, error) {
	away, err := s.FilesAway(ctx)
	if err != nil {
		return "", err
	}
	dir := MessagesFolder
	if away {
		dir = WaitingDir
	}
	return dir + "/" + idText(boxID) + "/" + randomToken(12) + ".wav", nil
}

// noRoom reports whether a message with more bytes has to wait for its drive on
// a disk that would be full with it, by the limits of Storage.
func (s *Service) noRoom(ctx context.Context, more int64) (bool, error) {
	if s.o.DiskFull == nil {
		return false, nil
	}
	away, err := s.FilesAway(ctx)
	return away && err == nil && s.o.DiskFull(ctx, more), err
}

// bothPlaces is the file of a message and where a move that a stop of the
// server cut short may have left a second one.
func bothPlaces(file string) []string {
	if rest, ok := strings.CutPrefix(file, WaitingDir+"/"); ok {
		return []string{file, MessagesFolder + "/" + rest}
	}
	if rest, ok := strings.CutPrefix(file, MessagesFolder+"/"); ok {
		return []string{file, WaitingDir + "/" + rest}
	}
	return []string{file}
}

// Waiting answers how many messages and greetings wait to be moved to their
// drive, and why the last one could not be.
func (s *Service) Waiting(ctx context.Context) (n int, why string, err error) {
	greetings, err := s.waitingGreetings(ctx)
	if err != nil {
		return 0, "", err
	}
	n, why, err = s.waitingMessages(ctx)
	if n += len(greetings); why == "" && err == nil && len(greetings) > 0 {
		why, _, err = s.o.DB.GetConfig(ctx, keyGreetingsWaitingError)
	}
	return n, why, err
}

func (s *Service) waitingMessages(ctx context.Context) (n int, why string, err error) {
	if err = s.o.DB.QueryRow(ctx, `SELECT COUNT(*) FROM voicemail_messages WHERE file LIKE ?`, WaitingDir+"/%").Scan(&n); err != nil || n == 0 {
		return 0, "", err
	}
	why, _, err = s.o.DB.GetConfig(ctx, keyWaitingError)
	return n, why, err
}

type waitingFile struct {
	id, size int64
	file     string
}

// bringBack moves the messages that wait to the drive, once it is there. One
// that cannot be moved stays where it is and holds none of the others back.
func (s *Service) bringBack(ctx context.Context) (moved int, err error) {
	n, had, err := s.waitingMessages(ctx)
	if err != nil {
		return 0, err
	}
	if n == 0 {
		return 0, s.o.DB.ClearConfig(ctx, keyWaitingError, s.o.Now())
	}
	why := ""
	for after := int64(0); ; {
		list, err := s.waitingFiles(ctx, after)
		if err != nil {
			return moved, err
		}
		if len(list) == 0 {
			break
		}
		for _, w := range list {
			after = w.id
			if away, err := s.FilesAway(ctx); err != nil || away {
				return moved, err
			}
			ok, err := s.moveBack(ctx, w)
			if ctx.Err() != nil {
				return moved, ctx.Err()
			}
			if err != nil {
				why = err.Error()
				logging.Logf("voicemail", "WARN: message %d could not be moved to the drive with the messages and stays where it is: %v", w.id, err)
			}
			if ok {
				moved++
			}
		}
	}
	if moved > 0 {
		logging.Logf("voicemail", "moved %d messages that came while their drive was away to it", moved)
		s.Changed()
	}
	if why != had {
		err = store.PutConfig(ctx, s.o.DB, keyWaitingError, why, s.o.Now())
	}
	return moved, err
}

func (s *Service) waitingFiles(ctx context.Context, after int64) ([]waitingFile, error) {
	rows, err := s.o.DB.Query(ctx, `SELECT id, size_bytes, file FROM voicemail_messages WHERE file LIKE ? AND id > ? ORDER BY id LIMIT 200`, WaitingDir+"/%", after)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []waitingFile
	for rows.Next() {
		var w waitingFile
		if err := rows.Scan(&w.id, &w.size, &w.file); err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// moveBack moves one message: its file goes from the server's disk only when
// the drive has it whole and is still there.
func (s *Service) moveBack(ctx context.Context, w waitingFile) (bool, error) {
	s.waitMu.Lock()
	defer s.waitMu.Unlock()
	file := bothPlaces(w.file)[1]
	from, err := s.mediaPath(w.file)
	if err != nil {
		return false, err
	}
	to, err := s.mediaPath(file)
	if err != nil {
		return false, err
	}
	moved := false
	if _, err := os.Stat(from); errors.Is(err, fs.ErrNotExist) {
		// It was moved after the backup this database is from
		if info, serr := os.Stat(to); serr != nil || info.Size() != w.size {
			return false, err
		}
		moved = true
	}
	if !moved {
		if err := mkdir(filepath.Dir(to)); err != nil {
			return false, err
		}
		if err := copies.CopyChecked(ctx, from, to, w.size); err != nil {
			return false, err
		}
		if away, err := s.FilesAway(ctx); err != nil || away {
			return false, err // it went meanwhile: what was written may be on the empty mount point
		}
	}
	res, err := s.o.DB.Exec(ctx, `UPDATE voicemail_messages SET file = ? WHERE id = ? AND file = ?`, file, w.id, w.file)
	if err != nil {
		return false, err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		if err == nil {
			_ = os.Remove(to) // deleted meanwhile
		}
		return false, err
	}
	if err := os.Remove(from); err != nil && !errors.Is(err, fs.ErrNotExist) {
		logging.Logf("voicemail", "WARN: removing %s after it was moved: %v", w.file, err)
	}
	return true, nil
}

// cleanWaiting removes what a stop of the server left in the folder: files
// older than an hour that no message names, and those whose message has its
// file on the drive.
func (s *Service) cleanWaiting(ctx context.Context) error {
	root := filepath.Join(s.dataDir(), WaitingDir)
	if _, err := os.Stat(root); err != nil {
		return nil
	}
	names, err := s.namedFiles(ctx)
	if err != nil {
		return err
	}
	old := s.o.Now().Add(-time.Hour)
	var dirs []string
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			dirs = append(dirs, p)
			return ctx.Err()
		}
		info, err := d.Info()
		if err != nil || info.ModTime().After(old) {
			return nil
		}
		below, _ := filepath.Rel(root, p)
		file := WaitingDir + "/" + filepath.ToSlash(below)
		if names[file] {
			return nil
		}
		if drive := bothPlaces(file)[1]; names[drive] {
			there, err := s.mediaPath(drive)
			if err != nil {
				return nil
			}
			if have, err := os.Stat(there); err != nil || have.Size() != info.Size() {
				return nil
			}
		}
		return os.Remove(p)
	})
	for i := len(dirs) - 1; i >= 0 && err == nil; i-- {
		_ = os.Remove(dirs[i]) // only an empty one goes
	}
	return err
}
