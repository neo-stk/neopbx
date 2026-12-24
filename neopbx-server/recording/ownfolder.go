package recording

import (
	"context"
	"fmt"
	"path"
	"regexp"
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
// The entry of a recording names its copy as <server id>/<copy>, or as <file>
// for one in recordings/.

// SharedCopiesFile lists the server's copies whose name has no code (copyName):
// those in the folder all servers shared, and the first ones in its own. Each
// line names one as its entry does, with its size and its SHA-256, or only its
// name when an earlier version wrote it. The first line signs the others with
// the server's secret: others may write to the target, and a name somebody
// added would make another server's copy one of this server's, to take back or
// to delete.
const SharedCopiesFile = "copies-in-recordings.txt"

var ownNames = regexp.MustCompile(`^([0-9a-f]{16}(-[0-9a-f]{64})?\.wav(\.enc)?|` + regexp.QuoteMeta(SharedCopiesFile) + `)$`)

// withoutCode picks the recordings with a copy whose name has no code.
const withoutCode = `archive_target_id IS NOT NULL AND archive_name <> '' AND archive_name NOT LIKE '%-%'`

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
	p := copies.Place{TargetID: n, Sub: path.Join(Dir, dir), Part: dir, Names: copyNames, DataDir: s.o.DataDir, Expected: func() ([]string, error) { return s.copiesOn(ctx, n, dir) }}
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
	list, err := s.copiesWhere(ctx, `archive_target_id = ? AND archive_name <> '' AND location <> ? AND `+in+` ORDER BY archived_at, id LIMIT ?`, args...)
	var out []string
	for _, c := range list {
		_, file := splitCopy(c.name)
		out = append(out, file)
	}
	return out, err
}

type namedCopy struct {
	name string
	proof
}

func (s *Service) copiesWhere(ctx context.Context, where string, args ...any) ([]namedCopy, error) {
	rows, err := s.o.Store.Query(ctx, `SELECT archive_name, size_bytes, sha256 FROM recordings WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []namedCopy
	for rows.Next() {
		var c namedCopy
		if err := rows.Scan(&c.name, &c.Size, &c.Sum); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// noteSharedCopies writes SharedCopiesFile on each target that has copies of
// this server without the code in their name, once while the server runs and
// again when the target points at another place. Names that are in it stay: a
// database put back does not know them all.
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

// sharedOn are the targets with such copies.
func (s *Service) sharedOn(ctx context.Context) ([]string, error) {
	rows, err := s.o.Store.Query(ctx, `SELECT DISTINCT archive_target_id FROM recordings WHERE `+withoutCode)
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
	have, err := s.copiesWhere(ctx, `archive_target_id = ? AND `+withoutCode, targetID)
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
	noted, err := s.sharedCopies(ctx, t, dir)
	if err != nil {
		return err
	}
	changed := false
	for _, c := range have {
		if old, there := noted[c.name]; !there || old != c.proof {
			noted[c.name], changed = c.proof, true
		}
	}
	if !changed {
		return nil
	}
	return s.sharedList(dir).Write(ctx, t, noted)
}

// sharedList is SharedCopiesFile of the server dir.
func (s *Service) sharedList(dir string) copies.SignedList {
	return copies.SignedList{File: SharedCopiesFile, Sign: func(lines []string) string { return s.signCopies(dir, lines) }}
}

// signCopies signs the sorted lines in SharedCopiesFile of the server dir.
func (s *Service) signCopies(dir string, lines []string) string {
	return "signature " + s.mac("neopbx recording copies key v1", dir, strings.Join(lines, "\n"), "")
}

// sharedCopies reads SharedCopiesFile from the folder t of the server dir, none
// when it is not there or not as the server wrote it.
func (s *Service) sharedCopies(ctx context.Context, t target.Target, dir string) (map[string]proof, error) {
	return s.sharedList(dir).Read(ctx, t)
}

// ownCopy is a copy of this server, named as an entry names it. provable says
// that it can be told from another file without an entry: its name has the code,
// or SharedCopiesFile its size and SHA-256.
type ownCopy struct {
	target.Object
	provable bool
}

// copiesOf lists the copies on the target that are this server's: those in its
// folder, and those in recordings/ that SharedCopiesFile names or that are of a
// recording its database has.
func (s *Service) copiesOf(ctx context.Context, id string, known map[string]bool) ([]ownCopy, error) {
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
	noted, err := s.sharedCopies(ctx, own, dir)
	if err != nil {
		return nil, err
	}
	var out []ownCopy
	for _, o := range list {
		if copyNames.MatchString(o.Name) {
			_, code := localName(o.Name)
			o.Name = path.Join(dir, o.Name)
			out = append(out, ownCopy{o, code || noted[o.Name].Size > 0})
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
		if p, there := noted[o.Name]; there || known[idOf(o.Name)] {
			out = append(out, ownCopy{o, p.Size > 0})
		}
	}
	return out, nil
}

// archived reports whether the copy name (as an entry names it) on the target
// was made by this server of a file with this size and SHA-256.
func (s *Service) archived(ctx context.Context, id, name string, p proof) (bool, error) {
	server, err := s.ownCopies(ctx)
	if err != nil {
		return false, err
	}
	dir, file := splitCopy(name)
	if _, code := localName(file); code {
		return dir == server && s.named(server, file, p), nil
	}
	own, err := s.openArchive(ctx, id, server)
	if err != nil {
		return false, err
	}
	defer own.Close()
	noted, err := s.sharedCopies(ctx, own, server)
	return err == nil && noted[name].Is(p.Size, p.Sum), err
}
