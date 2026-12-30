package meetings

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Files in a meeting's chat (MEET-12). Everybody who may write may send one;
// the kinds are the ones website visitors may send (chat.VisitorFiles), checked
// for malware as the chat's are. They are there for the meeting: when its
// session ends they are deleted, and no backup holds them.

const (
	// FilesDir is their folder in the data folder.
	FilesDir = "meeting-files"
	// MaxFile is the largest file, maxSessionFiles all of a session together.
	MaxFile         = 32 << 20
	maxSessionFiles = 512 << 20
	// uploadsAtOnce holds what files on their way take of the memory.
	uploadsAtOnce = 4
)

// File is a file in the chat, as its message carries it.
type File struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	MediaType string `json:"media_type"`
	SizeBytes int64  `json:"size_bytes"`
}

// FileCheck decides whether a file may be sent: it gives the name and media
// type to keep it by, or one of ErrFileType, ErrFileInfected and
// ErrFileUnchecked.
type FileCheck func(ctx context.Context, name string, data []byte) (keptName, mediaType string, err error)

// SetFileCheck gives the service the chat's check. Without one no file is taken.
func (s *Service) SetFileCheck(fn FileCheck) { s.checkFile = fn }

func (s *Service) filePath(token string) string { return filepath.Join(s.dataDir, FilesDir, token) }

// MayWrite reports why a participant may not write in the chat now, nil if they may.
func (s *Service) MayWrite(m *Meeting, p *Participant) error {
	if err := p.in(); err != nil {
		return err
	}
	if !m.Rights.Chat && !p.Organises() {
		return ErrChatOff
	}
	return nil
}

// UploadSlot waits for its turn to read a file into memory and gives the end of it.
func (s *Service) UploadSlot(ctx context.Context) (func(), error) {
	select {
	case s.uploads <- struct{}{}:
		return func() { <-s.uploads }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// SendFile puts a file into the chat and tells everybody in the room.
func (s *Service) SendFile(ctx context.Context, m *Meeting, p *Participant, ip, name string, data []byte) (Message, error) {
	if err := s.MayWrite(m, p); err != nil {
		return Message{}, err
	}
	if len(data) == 0 {
		return Message{}, ErrFileMissing
	}
	if len(data) > MaxFile {
		return Message{}, ErrFileTooLarge
	}
	if s.checkFile == nil || s.dataDir == "" {
		return Message{}, ErrFileUnchecked
	}
	name, mediaType, err := s.checkFile(ctx, name, data)
	if err != nil {
		return Message{}, err
	}
	if s.diskFull != nil && s.diskFull(ctx, int64(len(data))) {
		return Message{}, ErrFilesFull
	}
	// A sweep in between would take the file without its row
	s.fileMu.RLock()
	defer s.fileMu.RUnlock()
	_, token := newKey()
	path := s.filePath(token)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return Message{}, err
	}
	if err := os.WriteFile(path, data, 0o640); err != nil {
		_ = os.Remove(path)
		return Message{}, fmt.Errorf("keep a meeting's file: %w", err)
	}
	var msg Message
	err = s.db.InTx(ctx, func(tx *store.Tx) error {
		if err := lockMeeting(ctx, tx, m); err != nil {
			return err
		}
		used, err := usedSpace(ctx, tx, m)
		if err != nil {
			return err
		}
		if used+int64(len(data)) > maxSessionFiles {
			return ErrFilesFull
		}
		if msg, err = insertMessage(ctx, tx, m, p, "", s.now()); err != nil {
			return err
		}
		message, err := strconv.ParseInt(msg.ID, 10, 64)
		if err != nil {
			return err
		}
		id, err := tx.Insert(ctx, `INSERT INTO meeting_files (token, meeting_id, session, message_id, name, media_type, size_bytes, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			token, m.id, m.session, message, name, mediaType, len(data), store.TimeValue(s.now()))
		if err != nil {
			return err
		}
		msg.File = &File{ID: idText(id), Name: name, MediaType: mediaType, SizeBytes: int64(len(data))}
		return auditlog.Write(ctx, tx, ParticipantActor(p, ip), auditlog.Entry{Action: "meeting.file_sent", TargetType: "meeting", TargetID: m.ID,
			DepartmentID: m.department, Details: map[string]any{"name": name, "media_type": mediaType, "size_bytes": len(data)}})
	})
	if err != nil {
		_ = os.Remove(path)
		return Message{}, err
	}
	s.tellMessage(ctx, m, &msg)
	return msg, nil
}

// usedSpace is what the session's files take: those in the chat, and what is
// shown with the pictures of its pages.
func usedSpace(ctx context.Context, q store.Querier, m *Meeting) (int64, error) {
	var used int64
	err := q.QueryRow(ctx, `SELECT (SELECT COALESCE(SUM(size_bytes), 0) FROM meeting_files WHERE meeting_id = ? AND session = ?)
		+ (SELECT COALESCE(SUM(file_bytes + page_bytes), 0) FROM meeting_shown WHERE meeting_id = ? AND session = ?)`, m.id, m.session, m.id, m.session).Scan(&used)
	return used, err
}

// OpenFile opens a file of the session for somebody in the meeting.
func (s *Service) OpenFile(ctx context.Context, m *Meeting, p *Participant, id int64) (*File, io.ReadSeekCloser, error) {
	if err := p.in(); err != nil {
		return nil, nil, err
	}
	f := &File{ID: idText(id)}
	var token string
	err := s.db.QueryRow(ctx, `SELECT token, name, media_type, size_bytes FROM meeting_files WHERE id = ? AND meeting_id = ? AND session = ?`,
		id, m.id, m.session).Scan(&token, &f.Name, &f.MediaType, &f.SizeBytes)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, ErrFileNotFound
	}
	if err != nil {
		return nil, nil, fmt.Errorf("read a meeting's file: %w", err)
	}
	data, err := os.Open(s.filePath(token))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, ErrFileNotFound
	}
	return f, data, err
}

// SweepFiles deletes the files whose session has ended: their rows went with
// it. A server that stopped in between does it at its next start.
func (s *Service) SweepFiles(ctx context.Context) error {
	if s.dataDir == "" {
		return nil
	}
	s.fileMu.Lock()
	defer s.fileMu.Unlock()
	entries, err := os.ReadDir(filepath.Join(s.dataDir, FilesDir))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		// The pictures of a document's pages are named after it (pagePath)
		token, _, _ := strings.Cut(e.Name(), "-")
		var n int
		if err := s.db.QueryRow(ctx, `SELECT (SELECT COUNT(*) FROM meeting_files WHERE token = ?) + (SELECT COUNT(*) FROM meeting_shown WHERE token = ?)`,
			token, token).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			continue
		}
		if err := os.Remove(s.filePath(e.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func (s *Service) sweepFiles(ctx context.Context) {
	if err := s.SweepFiles(context.WithoutCancel(ctx)); err != nil {
		s.log.Warn("files of an ended meeting were not deleted", "err", err)
	}
}
