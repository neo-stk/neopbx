package recording

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Copy is where a recording's copy in the archive is.
type Copy struct {
	TargetID string `json:"target_id"`
	// Target is the backup target's name.
	Target string `json:"target"`
	// Place is where it was last found, or where the target points when
	// nobody looked yet (target.Settings.Place): a target may point at
	// another place by now, and its copies stay where they are.
	Place string `json:"place"`
	// File is the copy below the place.
	File string `json:"file"`
}

// String is the copy as somebody confirms it, such as
// sftp://pbx@nas:22/~/backups/recordings/x.wav.
func (c Copy) String() string { return copies.Path(c.Place, c.File) }

// CopyOf names the copy of a recording in the archive; an error when it has
// none.
func (s *Service) CopyOf(ctx context.Context, id string) (Copy, error) {
	row, err := Get(ctx, s.o.Store, id)
	if err != nil {
		return Copy{}, err
	}
	return s.copyOf(ctx, row)
}

func (s *Service) copyOf(ctx context.Context, row Row) (Copy, error) {
	c := Copy{TargetID: row.ArchiveTargetID, File: Dir + "/" + row.ArchiveName}
	id, _ := parseID(row.ArchiveTargetID)
	if row.ArchiveName == "" {
		return c, ErrArchiveCopy
	}
	var settings string
	var set target.Settings
	err := s.o.Store.QueryRow(ctx, `SELECT name, kind, settings FROM backup_targets WHERE id = ?`, id).Scan(&c.Target, &set.Kind, &settings)
	if err != nil {
		return c, err
	}
	dir, _ := splitCopy(row.ArchiveName)
	if c.Place, err = copies.Found(ctx, s.o.Store, id, Dir, dir); err != nil || c.Place != "" {
		return c, err
	}
	kind := set.Kind
	err = json.Unmarshal([]byte(settings), &set)
	set.Kind = kind
	c.Place = set.Place()
	return c, err
}

// Removal deletes recordings one after the other. It asks a target that
// did not answer only once.
type Removal struct {
	s *Service
	// LeaveCopy is the copy (Copy.String) somebody confirmed to leave: its
	// recording is deleted also when that copy cannot be removed. The copy
	// stays on its target, and only Deleted hears of it.
	LeaveCopy string
	// Deleted runs in the transaction that deletes a recording's row, with
	// the copy that stays, if one does. Its error keeps the recording.
	Deleted func(tx *store.Tx, row Row, left *Copy) error

	down map[string]error
}

// NewRemoval begins a run of deletions.
func (s *Service) NewRemoval() *Removal { return &Removal{s: s, down: map[string]error{}} }

// Remove deletes a recording: its copy in the archive, its file on the
// server, its row. The copy goes first: when it cannot, the recording stays as it
// is and the error is ErrArchiveCopy, so nothing lives on that nobody sees.
// While the drive with the file is away nothing goes: ErrFilesAway.
func (s *Service) Remove(ctx context.Context, row Row) error {
	return s.NewRemoval().Remove(ctx, row)
}

// copyStopTime is how long a deletion waits for the copy of its recording
// that is being written to stop. A variable for the tests.
var copyStopTime = 30 * time.Second

// Remove is Service.Remove in this run. A deletion that fails is noted in
// the recording's row, and RunRetention tries again until it is gone.
func (m *Removal) Remove(ctx context.Context, row Row) error {
	err := m.remove(ctx, row.ID)
	if err != nil && !errors.Is(err, ErrRecordingNotFound) && ctx.Err() != context.Canceled {
		if _, nerr := m.s.update(context.WithoutCancel(ctx), `delete_failed_at = ?, delete_error = ? WHERE id = ?`,
			store.TimeValue(m.s.o.Now()), errorText(err), row.ID); nerr != nil {
			m.s.log.Warn("could not note a deletion that failed", "recording", row.ID, "err", nerr)
		}
	}
	return err
}

func (m *Removal) remove(ctx context.Context, id string) error {
	s := m.s
	release, held := s.holdToDelete(ctx, id)
	defer release()
	// As it is now: it may have been archived since the caller read it
	row, err := Get(ctx, s.o.Store, id)
	if err != nil {
		return err
	}
	// Before its copy goes, or that would be the last of it
	if err := s.mayRemoveFile(ctx, row); err != nil {
		return err
	}
	if held != nil {
		held = fmt.Errorf("%w: %w", ErrArchiveCopy, held)
	} else {
		held = m.removeCopy(ctx, row)
	}
	var left *Copy
	if held != nil {
		if m.LeaveCopy == "" {
			return held
		}
		c, err := s.copyOf(ctx, row)
		if err != nil {
			return err
		}
		if c.String() != m.LeaveCopy {
			return held // another copy than the one confirmed
		}
		left = &c
	}
	if row.File != "" {
		// Also of a recording moved to the archive: a server that stopped
		// at that moment left the file here
		for _, file := range bothPlaces(row.File) {
			if err := os.Remove(s.path(file)); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	err = s.o.Store.InTx(ctx, func(tx *store.Tx) error {
		if gone, err := Delete(ctx, tx, row); err != nil {
			return err
		} else if !gone {
			return ErrRecordingNotFound
		}
		if m.Deleted != nil {
			return m.Deleted(tx, row, left)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if port := s.recordings(); port != nil {
		// What Asterisk still has of one whose file was never made or whose
		// tracks stayed, so the next start does not find it (adoptOrphans)
		s.dropTracks(ctx, port, row.Tracks)
	}
	s.CheckStorage(ctx)
	return nil
}

// removeCopy is Service.removeCopy, but asks a target that is down only
// once in this run.
func (m *Removal) removeCopy(ctx context.Context, row Row) error {
	if row.ArchiveName == "" {
		return nil
	}
	if err := m.down[row.ArchiveTargetID]; err != nil {
		return err
	}
	err := m.s.removeCopy(ctx, row)
	if errors.Is(err, errTargetDown) {
		m.down[row.ArchiveTargetID] = err
	}
	return err
}

// removeCopy removes a recording's copy from the archive. One that is not
// there is gone, and so are, for the server, the copies on a target
// somebody deleted, which keeps its files.
func (s *Service) removeCopy(ctx context.Context, row Row) error {
	if row.ArchiveName == "" {
		return nil
	}
	dir, name := splitCopy(row.ArchiveName)
	t, err := s.openArchive(ctx, row.ArchiveTargetID, dir)
	if errors.Is(err, backup.ErrTargetNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("%w: %w: %w", ErrArchiveCopy, errTargetDown, err)
	}
	defer t.Close()
	err = t.Delete(ctx, name)
	if err == nil || errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if ue := (*url.Error)(nil); errors.As(err, &ue) {
		// An S3 target opens without a connection: no answer shows here.
		// A refusal is one file's and says nothing about the others.
		return fmt.Errorf("%w: %w: %w", ErrArchiveCopy, errTargetDown, err)
	}
	return fmt.Errorf("%w: %w", ErrArchiveCopy, err)
}

// errorText is why a deletion failed, as a row keeps it.
func errorText(err error) string {
	r := []rune(strings.TrimPrefix(err.Error(), ErrArchiveCopy.Error()+": "))
	return string(r[:min(len(r), 500)])
}

// holding is a recording whose copy is being written, or that is being
// deleted. Only one of the two happens at a time, so the row that names the
// copy outlives it, whenever the server stops.
type holding struct {
	stop context.CancelFunc // ends the copy; nil for a deletion
	done chan struct{}
}

// holdToDelete takes the recording for its deletion. It ends a copy that is
// being written and waits for it; the error is errCopying when that does
// not end. Call release in any case.
func (s *Service) holdToDelete(ctx context.Context, id string) (release func(), err error) {
	ctx, cancel := context.WithTimeout(ctx, copyStopTime)
	defer cancel()
	for {
		if release, ok := s.hold(id, nil); ok {
			return release, nil
		}
		s.holdMu.Lock()
		h := s.holds[id]
		s.holdMu.Unlock()
		if h == nil {
			continue
		}
		if h.stop != nil {
			h.stop()
		}
		select {
		case <-h.done:
		case <-ctx.Done():
			return func() {}, errCopying
		}
	}
}

// hold takes the recording, for its copy when stop ends one; false while
// somebody else has it. A deletion calls stop and waits for release.
func (s *Service) hold(id string, stop context.CancelFunc) (release func(), ok bool) {
	s.holdMu.Lock()
	defer s.holdMu.Unlock()
	if s.holds[id] != nil {
		return func() {}, false
	}
	h := &holding{stop: stop, done: make(chan struct{})}
	if s.holds == nil {
		s.holds = map[string]*holding{}
	}
	s.holds[id] = h
	return func() {
		s.holdMu.Lock()
		delete(s.holds, id)
		s.holdMu.Unlock()
		close(h.done)
	}, true
}
