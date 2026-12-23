package recording

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/copies"
	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/bridges"
)

// The copies of a server's recordings are in recordings/<server id>/ of a
// target, so servers that share one keep apart (#2907). An earlier version
// wrote all of them into recordings/ itself, where they stay. Which of those
// are this server's says SharedCopiesFile in its own folder: the server writes
// the names its database has there, so that they are known after a restore too.
// A copy in recordings/ that neither names is nobody's: it is not listed and
// not deleted.
//
// The entry of a recording names its copy as <server id>/<file>, or as <file>
// for one in recordings/.

// SharedCopiesFile lists the server's copies in the folder all servers shared.
const SharedCopiesFile = "copies-in-recordings.txt"

var ownNames = regexp.MustCompile(`^([0-9a-f]{16}\.wav(\.enc)?|` + regexp.QuoteMeta(SharedCopiesFile) + `)$`)

// splitCopy is the folder below recordings/ and the file of a copy.
func splitCopy(name string) (dir, file string) {
	dir, file = path.Split(name)
	return strings.TrimSuffix(dir, "/"), file
}

// ownCopies is the server's folder below recordings/ on a target.
func (s *Service) ownCopies(ctx context.Context) (string, error) {
	id, err := bridges.ServerID(ctx, s.o.Store)
	if err == nil && (id == "" || strings.ContainsAny(id, "/\\.")) {
		err = fmt.Errorf("the server's id %q does not name a folder", id)
	}
	return id, err
}

// openArchive opens the folder dir below recordings/ on the target, "" for
// recordings/ itself.
func (s *Service) openArchive(ctx context.Context, id, dir string) (target.Target, error) {
	set, n, err := s.archiveTarget(ctx, id)
	if err != nil {
		return nil, err
	}
	if dir != "" {
		// The first look at a folder that is not there yet does not tell whether
		// the drive is away; the older copies do
		if err := s.sharedHere(ctx, id, n, dir); err != nil {
			return nil, err
		}
	}
	p := copies.Place{TargetID: n, Sub: path.Join(Dir, dir), Part: dir, Names: fileName, Expected: func() ([]string, error) { return s.copiesOn(ctx, n, dir) }}
	if dir != "" {
		p.Names = ownNames
	}
	return p.Open(ctx, s.o.Store, set, s.o.TargetOptions, s.o.Now())
}

// sharedHere is an error while the target does not hold the server's copies in
// recordings/ and its own folder was never found there.
func (s *Service) sharedHere(ctx context.Context, id string, targetID int64, dir string) error {
	at, err := copies.Found(ctx, s.o.Store, targetID, Dir, dir)
	if err != nil || at != "" {
		return err
	}
	if at, err = copies.Found(ctx, s.o.Store, targetID, Dir, ""); err != nil {
		return err
	}
	old, err := s.copiesOn(ctx, targetID, "")
	if err != nil || at == "" && len(old) == 0 {
		return err
	}
	t, err := s.openArchive(ctx, id, "")
	if err != nil {
		return err
	}
	return t.Close()
}

// copiesOn names the oldest copies in the folder dir on the target.
func (s *Service) copiesOn(ctx context.Context, targetID int64, dir string) ([]string, error) {
	in, args := `archive_name NOT LIKE '%/%'`, []any{targetID, LocationLocal, copies.HereSample}
	if dir != "" {
		in, args = `archive_name LIKE ?`, []any{targetID, LocationLocal, dir + "/%", copies.HereSample}
	}
	out, err := s.copyNames(ctx, `archive_target_id = ? AND archive_name <> '' AND location <> ? AND `+in+` ORDER BY archived_at, id LIMIT ?`, args...)
	for i := range out {
		_, out[i] = splitCopy(out[i])
	}
	return out, err
}

func (s *Service) copyNames(ctx context.Context, where string, args ...any) ([]string, error) {
	rows, err := s.o.Store.Query(ctx, `SELECT archive_name FROM recordings WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

// noteSharedCopies writes SharedCopiesFile on each target that has copies of
// this server in recordings/, once while the server runs and again when the
// target points at another place. Names that are in it stay: a database put
// back does not know them all.
func (s *Service) noteSharedCopies(ctx context.Context) {
	ids, err := s.sharedOn(ctx)
	if err != nil {
		s.log.Warn("could not read which targets have copies of recordings", "err", err)
		return
	}
	for _, id := range ids {
		set, n, err := s.archiveTarget(ctx, id)
		if err == nil && s.sharedNoted[n] != set.Place() {
			if err = s.noteSharedOn(ctx, id, n); err == nil {
				if s.sharedNoted == nil {
					s.sharedNoted = map[int64]string{}
				}
				s.sharedNoted[n] = set.Place()
			}
		}
		if err != nil {
			s.log.Warn("could not note on a target which copies of recordings are this server's; the next run tries again", "target", id, "err", err)
		}
	}
}

// sharedOn are the targets with copies of this server in recordings/.
func (s *Service) sharedOn(ctx context.Context) ([]string, error) {
	rows, err := s.o.Store.Query(ctx, `SELECT DISTINCT archive_target_id FROM recordings WHERE archive_target_id IS NOT NULL AND archive_name <> '' AND archive_name NOT LIKE '%/%'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, idText(id))
	}
	return out, rows.Err()
}

func (s *Service) noteSharedOn(ctx context.Context, id string, targetID int64) error {
	names, err := s.copyNames(ctx, `archive_target_id = ? AND archive_name <> '' AND archive_name NOT LIKE '%/%'`, targetID)
	if err != nil {
		return err
	}
	dir, err := s.ownCopies(ctx)
	if err != nil {
		return err
	}
	t, err := s.openArchive(ctx, id, dir)
	if err != nil {
		return err
	}
	defer t.Close()
	noted, err := sharedCopies(ctx, t)
	if err != nil {
		return err
	}
	n := len(noted)
	for _, name := range names {
		noted[name] = true
	}
	if len(noted) == n {
		return nil
	}
	list := make([]string, 0, len(noted))
	for name := range noted {
		list = append(list, name)
	}
	slices.Sort(list)
	tmp := filepath.Join(s.Dir(), ".tmp")
	if err := os.MkdirAll(tmp, 0o750); err != nil {
		return err
	}
	f, err := os.CreateTemp(tmp, "copies-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(strings.Join(list, "\n") + "\n")
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	return t.Put(ctx, SharedCopiesFile, f.Name())
}

// sharedCopies reads SharedCopiesFile from the server's folder t, none when it
// is not there.
func sharedCopies(ctx context.Context, t target.Target) (map[string]bool, error) {
	out := map[string]bool{}
	list, err := t.List(ctx)
	if err != nil || !slices.ContainsFunc(list, func(o target.Object) bool { return o.Name == SharedCopiesFile }) {
		return out, err
	}
	var b bytes.Buffer
	if err := t.Get(ctx, SharedCopiesFile, &b); err != nil {
		return nil, err
	}
	for lines := bufio.NewScanner(&b); lines.Scan(); {
		if name := strings.TrimSpace(lines.Text()); fileName.MatchString(name) {
			out[name] = true
		}
	}
	return out, nil
}

// copiesOf lists the copies on the target that are this server's, each named as
// an entry names it: those in its folder, and those in recordings/ that
// SharedCopiesFile names or that are of a recording its database has.
func (s *Service) copiesOf(ctx context.Context, id string, known map[string]bool) ([]target.Object, error) {
	dir, err := s.ownCopies(ctx)
	if err != nil {
		return nil, err
	}
	own, err := s.openArchive(ctx, id, dir)
	if err != nil {
		return nil, err
	}
	defer own.Close()
	list, err := own.List(ctx)
	if err != nil {
		return nil, err
	}
	noted, err := sharedCopies(ctx, own)
	if err != nil {
		return nil, err
	}
	var out []target.Object
	for _, o := range list {
		if fileName.MatchString(o.Name) {
			o.Name = path.Join(dir, o.Name)
			out = append(out, o)
		}
	}
	shared, err := s.openArchive(ctx, id, "")
	if err != nil {
		return nil, err
	}
	defer shared.Close()
	if list, err = shared.List(ctx); err != nil {
		return nil, err
	}
	for _, o := range list {
		if noted[o.Name] || known[idOf(o.Name)] {
			out = append(out, o)
		}
	}
	return out, nil
}
