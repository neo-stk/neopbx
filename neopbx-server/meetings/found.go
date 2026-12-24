package meetings

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/found"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Found lists the recordings a restored database does not know (package
// found). A file's name has its meeting's id and when it began, so it goes
// back to a meeting the backup has. Who started it is not known any more.
func (s *Service) Found() found.Source { return foundRecordings{s} }

type foundRecordings struct{ s *Service }

func (foundRecordings) Kinds() []string { return []string{found.KindMeetingRecording} }

// reRecording is the name recordingFile made.
var reRecording = regexp.MustCompile(`^meeting-([0-9]{1,18})-[0-9]{1,18}-([0-9]{8}T[0-9]{6}Z)\.mp4$`)

func (f foundRecordings) Find(ctx context.Context, g found.Gap, _ []found.TargetRef) (out []found.Item, not []found.NotLooked, err error) {
	s := f.s
	if s.settings.RecordingsDir == "" {
		return nil, nil, nil
	}
	// Those that ended while the drive was away wait on another one, and are all
	// that can be looked at while it is
	dirs := []string{s.settings.RecordingsDir}
	if away, err := s.FilesAway(ctx); err != nil {
		return nil, []found.NotLooked{{Kind: found.KindMeetingRecording}}, err
	} else if away {
		dirs, not = nil, append(not, found.NotLooked{Kind: found.KindMeetingRecording})
	}
	if s.dataDir != "" {
		dirs = append(dirs, s.waitingPath(""))
	}
	if dir := s.awayPath(""); dir != "" {
		dirs = append(dirs, dir)
	}
	listed := map[string]bool{}
	for _, dir := range dirs {
		var names []string
		infos := map[string]fs.FileInfo{}
		if err := found.Walk(dir, s.now(), false, func(path string, info fs.FileInfo) {
			if name := filepath.Base(path); reRecording.MatchString(name) && filepath.Dir(path) == filepath.Clean(dir) {
				names, infos[name] = append(names, name), info
			}
		}); err != nil {
			return nil, nil, err
		}
		for _, name := range names {
			if known, err := f.known(ctx, s.db, name); err != nil {
				return nil, nil, err
			} else if known || listed[name] {
				continue
			}
			listed[name] = true
			it := found.Item{ID: found.KindMeetingRecording + ":" + name, Kind: found.KindMeetingRecording, File: name,
				SizeBytes: infos[name].Size(), MadeAt: httpx.TimeOf(began(name, infos[name].ModTime())), OnServer: true}
			if m, err := f.meeting(ctx, s.db, g, name); err == nil {
				it.CanAdopt, it.Into = true, m.Title
			} else if !errors.Is(err, found.ErrNoOwner) {
				return nil, nil, err
			}
			out = append(out, it)
		}
	}
	return out, not, nil
}

// began is when the recording started, by its name.
func began(name string, or time.Time) time.Time {
	if m := reRecording.FindStringSubmatch(name); m != nil {
		if at, err := time.Parse("20060102T150405Z", m[2]); err == nil {
			return at
		}
	}
	return or
}

func (f foundRecordings) known(ctx context.Context, q store.Querier, name string) (bool, error) {
	var n int
	err := q.QueryRow(ctx, `SELECT COUNT(*) FROM meeting_recordings WHERE file = ?`, name).Scan(&n)
	return n > 0, err
}

// meeting is the meeting a recording goes back to: one from before the restored
// database, as a later one may have the id of one that was lost.
func (f foundRecordings) meeting(ctx context.Context, q store.Querier, g found.Gap, name string) (*Meeting, error) {
	parts := reRecording.FindStringSubmatch(name)
	if parts == nil {
		return nil, found.ErrNoOwner
	}
	id, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return nil, found.ErrNoOwner
	}
	m, err := Get(ctx, q, id)
	if errors.Is(err, ErrNotFound) || err == nil && m.CreatedAt.After(g.Before()) {
		return nil, found.ErrNoOwner
	}
	return m, err
}

func (f foundRecordings) Adopt(ctx context.Context, g found.Gap, it found.Item) error {
	s := f.s
	file, err := os.Open(s.recordingPath(it.File))
	if errors.Is(err, os.ErrNotExist) {
		return found.ErrGone
	}
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	// An MP4 file begins with its type; one the egress did not finish may not
	head := make([]byte, 8)
	if _, err := io.ReadFull(file, head); err != nil || string(head[4:]) != "ftyp" {
		return found.ErrUnreadable
	}
	return s.db.InTx(ctx, func(tx *store.Tx) error {
		if known, err := f.known(ctx, tx, it.File); err != nil {
			return err
		} else if known {
			return found.ErrGone
		}
		m, err := f.meeting(ctx, tx, g, it.File)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO meeting_recordings (meeting_id, department_id, session, state, file, size_bytes, started_at, ended_at) VALUES (?, ?, 0, ?, ?, ?, ?, ?)`,
			m.id, m.department, RecordingDone, it.File, info.Size(), store.TimeValue(it.MadeAt.Time), store.TimeValue(info.ModTime()))
		return err
	})
}

func (f foundRecordings) Remove(ctx context.Context, it found.Item) error {
	if known, err := f.known(ctx, f.s.db, it.File); err != nil {
		return err
	} else if known {
		return found.ErrGone
	}
	return f.s.removeRecordingFile(it.File)
}
