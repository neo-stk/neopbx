package recording

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/found"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Found lists the recordings a restored database does not know (package
// found): files on the server and this server's copies in the archive
// (copiesOf). It also lists the copy of a recording the database takes to be on
// the server, whose file is not there any more, as after a move to the archive
// since the backup. An entry names the call when the journal still does
// (orphan).
func (s *Service) Found() found.Source { return foundRecordings{s} }

type foundRecordings struct{ s *Service }

func (foundRecordings) Kinds() []string { return []string{found.KindRecording} }

// idOf is the id in the name of a recording's file or of its copy.
func idOf(name string) string {
	file, _ := localName(filepath.Base(name))
	id, _, _ := strings.Cut(file, ".")
	return id
}

func (f foundRecordings) Find(ctx context.Context, g found.Gap, targets []found.TargetRef) (out []found.Item, not []found.NotLooked, err error) {
	s := f.s
	away, err := s.FilesAway(ctx)
	if err != nil {
		return nil, []found.NotLooked{{Kind: found.KindRecording}}, err
	}
	// Of each recording the database knows: whether a copy of it that turns
	// up is one it does not know of and needs
	known := map[string]bool{}
	rows, err := s.o.Store.Query(ctx, `SELECT id, file FROM recordings`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	files := map[string]string{}
	for rows.Next() {
		var id, file string
		if err := rows.Scan(&id, &file); err != nil {
			return nil, nil, err
		}
		known[id], files[id] = true, file
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	rows.Close()
	items := map[string]*found.Item{}
	var order []string
	add := func(it found.Item) *found.Item {
		id := idOf(it.File)
		if items[id] == nil {
			it.ID, it.Kind, it.CanAdopt = found.KindRecording+":"+id, found.KindRecording, true
			items[id] = &it
			order = append(order, id)
		}
		return items[id]
	}
	// Those made while the drive was away wait on another one (WaitingDir),
	// and are all that can be looked at while it is
	dirs := []string{Dir, WaitingDir}
	if away {
		dirs, targets = dirs[1:], nil
		not = append(not, found.NotLooked{Kind: found.KindRecording})
	}
	for _, dir := range dirs {
		root := s.path(dir)
		if err := found.Walk(root, s.o.Now(), false, func(path string, info fs.FileInfo) {
			if name := filepath.Base(path); !fileName.MatchString(name) || known[idOf(name)] {
				return
			}
			rel, _ := filepath.Rel(root, path)
			add(found.Item{File: dir + "/" + filepath.ToSlash(rel), SizeBytes: info.Size(), MadeAt: httpx.TimeOf(info.ModTime()), OnServer: true})
		}); err != nil {
			return nil, nil, err
		}
	}
	for _, t := range targets {
		list, err := s.copiesOf(ctx, strconv.FormatInt(t.ID, 10), known)
		if err != nil {
			not = append(not, found.NotLooked{Kind: found.KindRecording, Target: t.Name})
			continue
		}
		for _, o := range list {
			id := idOf(o.Name)
			at := o.ModifiedAt
			if at.IsZero() {
				// The target does not say when: from the lost time at the earliest
				at = g.Before()
			} else if !at.After(g.From) {
				continue
			}
			if known[id] && !s.lostItsFile(ctx, id, files[id]) {
				continue
			}
			_, file := splitCopy(o.Name)
			it := add(found.Item{File: file, SizeBytes: o.SizeBytes, MadeAt: httpx.TimeOf(at)})
			if !it.AddCopy(t, o.Name, o.SizeBytes, o.provable) || it.OnServer {
				continue
			}
			if it.File = file; !known[id] {
				it.CanAdopt, it.Reason = o.provable, ""
				if !o.provable {
					it.Reason = found.ReasonUnproven
				}
			}
		}
	}
	for _, id := range order {
		out = append(out, *items[id])
	}
	return out, not, nil
}

// lostItsFile reports whether the database takes the recording's file to be
// on the server, where it is not, and knows no copy.
func (s *Service) lostItsFile(ctx context.Context, id, file string) bool {
	if file == "" {
		return false
	}
	for _, file := range bothPlaces(file) {
		if _, err := os.Stat(s.path(file)); !errors.Is(err, os.ErrNotExist) {
			return false
		}
	}
	row, err := Get(ctx, s.o.Store, id)
	return err == nil && row.State == StateReady && row.Location == LocationLocal && row.ArchiveName == ""
}

func (f foundRecordings) Adopt(ctx context.Context, g found.Gap, it found.Item) error {
	s := f.s
	id := idOf(it.File)
	targetID, copied := it.Copied()
	row, err := Get(ctx, s.o.Store, id)
	if err == nil {
		if it.OnServer || !copied || !s.lostItsFile(ctx, id, row.File) {
			return found.ErrGone
		}
		tmp, p, err := f.fetch(ctx, it)
		if err != nil {
			return err
		}
		os.Remove(tmp)
		if !p.Is(row.SizeBytes, row.SHA256) {
			return found.ErrChanged
		}
		_, err = s.update(ctx, `location = ?, archive_target_id = ?, archive_name = ?, archived_at = ? WHERE id = ?`, LocationArchive, targetID, it.Copy, store.TimeValue(s.o.Now()), id)
		return err
	} else if !errors.Is(err, ErrRecordingNotFound) {
		return err
	}
	local := s.path(it.File)
	if !it.OnServer {
		tmp, _, err := f.fetch(ctx, it)
		if err != nil {
			return err
		}
		defer os.Remove(tmp)
		local = tmp
	}
	encrypted := strings.HasSuffix(it.File, encryptedEx)
	info, sum, size, err := s.readFile(local, encrypted)
	if err != nil {
		return err
	}
	whole := false
	if copied {
		// Others may write to the target: the copy counts only when it is what
		// this server made
		if whole, err = s.archived(ctx, it.TargetID, it.Copy, proof{Size: size, Sum: sum}); err != nil {
			return err
		} else if !whole && !it.OnServer {
			return found.ErrChanged
		}
	}
	duration := info.DataBytes * 1000 / int64(info.Rate*2*info.Channels)
	m, inJournal, err := s.orphan(ctx, id, nil)
	if err != nil {
		return err
	}
	m.Stereo = info.Channels == 2
	if !inJournal {
		m.At = it.MadeAt.Add(-time.Duration(duration) * time.Millisecond)
		// Nobody can say whether it was an emergency call, or whether
		// somebody objected
		m.NoTranscript = true
	}
	keep := s.keepUntil(m)
	if !keep.IsZero() && keep.Before(g.Until) {
		keep = g.Until
	}
	location, file := LocationLocal, it.File
	var archive, name, archivedAt any = nil, "", nil
	if copied {
		// One that is another file goes when the recording is archived again
		archive, name = targetID, it.Copy
	}
	if whole {
		location, archivedAt = LocationBoth, store.TimeValue(s.o.Now())
	}
	if !it.OnServer {
		location = LocationArchive
		file = filepath.ToSlash(filepath.Join(Dir, m.At.UTC().Format("2006"), m.At.UTC().Format("01"), filepath.Base(it.File)))
	}
	return s.o.Store.InTx(ctx, func(tx *store.Tx) error {
		if _, err := Get(ctx, tx, id); err == nil {
			return found.ErrGone
		} else if !errors.Is(err, ErrRecordingNotFound) {
			return err
		}
		if err := insert(ctx, tx, m, keep, s.o.Now()); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE recordings SET state = ?, file = ?, size_bytes = ?, sha256 = ?, channels = ?, encrypted = ?, duration_ms = ?,
			ended_at = ?, location = ?, archive_target_id = ?, archive_name = ?, archived_at = ? WHERE id = ?`,
			StateReady, file, size, sum, info.Channels, boolInt(encrypted), duration, store.TimeValue(m.At.Add(time.Duration(duration)*time.Millisecond)),
			location, archive, name, archivedAt, id)
		return err
	})
}

// fetch copies an item's copy into a temporary file and answers what it is.
func (f foundRecordings) fetch(ctx context.Context, it found.Item) (path string, p proof, err error) {
	from, name := splitCopy(it.Copy)
	t, err := f.s.openArchive(ctx, it.TargetID, from)
	if err != nil {
		return "", p, err
	}
	defer t.Close()
	dir := filepath.Join(f.s.Dir(), ".tmp")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", p, err
	}
	tmp, err := os.CreateTemp(dir, "found-*")
	if err != nil {
		return "", p, err
	}
	p, err = getCopy(ctx, t, name, it.SizeBytes, tmp)
	err = errors.Join(err, tmp.Close())
	if err != nil {
		os.Remove(tmp.Name())
		if errors.Is(err, os.ErrNotExist) {
			err = found.ErrGone
		} else if errors.Is(err, ErrCopyChanged) {
			err = found.ErrChanged
		}
		return "", p, err
	}
	return tmp.Name(), p, nil
}

// readFile reads what a recording's file says of itself: its audio, the
// SHA-256 and the size of what is on disk. One that does not open with this
// server's secret is found.ErrUnreadable.
func (s *Service) readFile(path string, encrypted bool) (info wavInfo, sum string, size int64, err error) {
	in, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return info, "", 0, found.ErrGone
	}
	if err != nil {
		return info, "", 0, err
	}
	defer in.Close()
	h := sha256.New()
	if size, err = io.Copy(h, in); err != nil {
		return info, "", 0, err
	}
	var plain io.ReadSeeker = in
	if encrypted {
		if s.key == nil {
			return info, "", 0, found.ErrUnreadable
		}
		if plain, err = s.key.OpenReader(in); err != nil {
			return info, "", 0, found.ErrUnreadable
		}
	}
	if _, err := plain.Seek(0, io.SeekStart); err != nil {
		return info, "", 0, err
	}
	if info, err = readWAVHeader(plain); err != nil {
		return info, "", 0, found.ErrUnreadable
	}
	return info, hex.EncodeToString(h.Sum(nil)), size, nil
}

func (f foundRecordings) Remove(ctx context.Context, it found.Item) error {
	s := f.s
	// The copy of a recording that has an entry is taken back, never removed
	// here: it may be the only one
	if _, err := Get(ctx, s.o.Store, idOf(it.File)); err == nil {
		return found.ErrHasEntry
	} else if !errors.Is(err, ErrRecordingNotFound) {
		return err
	}
	if it.OnServer {
		if err := s.mayRemoveFile(ctx, Row{File: it.File}); err != nil {
			return err
		}
	}
	if _, ok := it.Copied(); ok {
		if err := s.removeCopy(ctx, Row{ArchiveTargetID: it.TargetID, ArchiveName: it.Copy}); err != nil {
			return err
		}
	}
	if !it.OnServer {
		return nil
	}
	for _, file := range bothPlaces(it.File) {
		if err := os.Remove(s.path(file)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}
