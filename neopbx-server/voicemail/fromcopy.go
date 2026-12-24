package voicemail

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// onPhone is the file of a message where Asterisk reads it, after it was put
// back from the archive when it was gone. It is os.ErrNotExist for one that
// waits for its drive (WaitingDir) or cannot be put back.
func (s *Service) onPhone(ctx context.Context, m Message) (string, error) {
	// It may have moved to its drive since the caller's list was read
	m, err := GetMessage(ctx, s.o.DB, m.ID)
	if err != nil {
		return "", err
	}
	if strings.HasPrefix(m.file, WaitingDir+"/") {
		return "", fmt.Errorf("it waits for its drive: %w", os.ErrNotExist)
	}
	p, err := s.mediaPath(m.file)
	if err != nil {
		return "", err
	}
	f, err := s.ReadMessageFile(ctx, m)
	if err != nil {
		return "", err
	}
	f.Close()
	_, err = os.Stat(p) // not when the copy was only read, as the drive is away
	return m.file, err
}

// fromCopy opens a message whose file is gone from the server, as after a
// restore without the voicemail, from its copy in the archive (#2903). The
// copy's name has to have the mailbox's id and the file's name, and the copy
// the size and the hash of the message. The file is put back at p, unless its
// drive is away.
func (s *Service) fromCopy(ctx context.Context, m Message, p string) (*os.File, error) {
	data, err := archive.ReadBack(ctx, s.o.DB, s.archiveTargets(), m.ID, m.SizeBytes, func(name string) bool {
		_, box, ok := copyName(name)
		return ok && box == m.BoxID && token(name) == token(m.file)
	})
	if errors.Is(err, os.ErrNotExist) {
		// Moved after the backup this message comes from: its copy has the
		// name of the other mailbox, and gets this one's again (FollowMoves)
		if data, err = archive.ReadRenamed(ctx, s.o.DB, s.archiveTargets(), m.ID, m.SizeBytes, s.o.Now(), func(name string) bool {
			return token(name) == token(m.file)
		}); err == nil {
			s.Moved()
		}
	}
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			logging.Logf("voicemail", "WARN: the file of message %d is gone and its copy could not be read: %v", m.ID, err)
		}
		return nil, os.ErrNotExist
	}
	if away, err := s.FilesAway(ctx); err != nil {
		return nil, err
	} else if !away {
		if f, err := s.putBack(ctx, m, p, data); err == nil {
			return f, nil
		} else if errors.Is(err, ErrMessageNotFound) {
			return nil, os.ErrNotExist
		}
	}
	// It plays all the same; the next time it is read again
	f, err := os.CreateTemp("", "neopbx-voicemail-*")
	if err != nil {
		return nil, err
	}
	_ = os.Remove(f.Name()) // open until its reader closes it
	_, err = f.Write(data)
	if err == nil {
		_, err = f.Seek(0, 0)
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// putBack writes the file of a message that is still there and opens it.
func (s *Service) putBack(ctx context.Context, m Message, p string, data []byte) (*os.File, error) {
	s.waitMu.Lock()
	defer s.waitMu.Unlock()
	if f, err := os.Open(p); err == nil {
		return f, nil // somebody else was faster
	}
	// A deletion removes the file under the same lock after its row
	if now, err := GetMessage(ctx, s.o.DB, m.ID); err != nil {
		return nil, err
	} else if now.file != m.file {
		return nil, errors.New("the message moved")
	}
	if err := s.writeFile(m.file, data); err != nil {
		logging.Logf("voicemail", "WARN: the file of message %d could not be put back into %s: %v", m.ID, filepath.Dir(p), err)
		return nil, err
	}
	return os.Open(p)
}
