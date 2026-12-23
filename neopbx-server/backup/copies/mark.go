package copies

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
	"github.com/neodeskapp/neopbx/neopbx-server/bridges"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Two servers can have one id: a copy of a whole install for tests, or a backup
// restored on a second machine. They write into the same folders of a target,
// and each takes the other's copies and backups for its own (#2924).
//
// So each leaves a mark in servers/<server id>/ on the target: a random word
// that it replaces with every look: once an hour, before it copies and before it
// removes something. It keeps its last ones in its data folder, which is in no backup.
// A mark that is none of them is another server's. Then this one removes
// nothing there any more, says so on Admin home, and leaves a mark of its own,
// by which the other one notices too. An admin says which of the two goes on
// (TakeOver); the other one stays as it is until an admin says something else
// there. Both still write.
//
// A restore on the same machine keeps the data folder, and with it the marks.
// One on a new machine has none, so it waits for an admin's word.

// ErrOtherServer: another server with the same id works on the target, so this
// one removes nothing there.
var ErrOtherServer = errors.New("another server with the same id uses this backup target; nothing is removed there until an administrator says which one goes on")

const (
	marksDir  = "servers"
	markName  = "mark"
	marksFile = "target-marks.json"
	// keptMarks is how many of its marks a server knows for a place. More
	// than one part of it may look at a target at once, and a target may take
	// a mark whose answer got lost.
	keptMarks = 16
	// lookAfter is how long a look counts while something removes copies.
	lookAfter = time.Minute
	markTime  = time.Minute
)

var markNames = regexp.MustCompile(`^` + markName + `$`)

// marksMu guards marksFile.
var marksMu sync.Mutex

// marked is what a server knows of its marks at one place.
type marked struct {
	Marks []string `json:"marks"`
	// OtherSince is when it found another server's, zero for never or since
	// TakeOver. Told says that its own mark is there since.
	OtherSince time.Time `json:"other_since"`
	Told       bool      `json:"told"`
}

// marksKey names a place of a server: a restore of another server's backup
// gives this one another id.
func marksKey(server, place string) string { return server + " " + place }

func readMarks(dataDir string) (map[string]marked, error) {
	out := map[string]marked{}
	raw, err := os.ReadFile(filepath.Join(dataDir, marksFile))
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	if json.Unmarshal(raw, &out) != nil {
		// Without its marks a server takes the ones on its targets for
		// another's, which is the safe side
		return map[string]marked{}, nil
	}
	return out, nil
}

// changeMarks changes what the server knows, on disk before it returns.
func changeMarks(dataDir, key string, change func(m *marked)) error {
	marksMu.Lock()
	defer marksMu.Unlock()
	all, err := readMarks(dataDir)
	if err != nil {
		return err
	}
	m := all[key]
	change(&m)
	all[key] = m
	raw, err := json.Marshal(all)
	if err != nil {
		return err
	}
	path := filepath.Join(dataDir, marksFile)
	f, err := os.OpenFile(path+".tmp", os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(raw)
	if err := errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

// ownMark reports whether the mark is one this server left, at whatever place:
// two targets can be one place, such as a share as a folder and over SFTP.
// blocked says that it knows the mark only from places where it found another
// server: a target written in another way stays as it was.
func ownMark(all map[string]marked, server, place, mark string) (own, blocked bool) {
	for key, m := range all {
		if !strings.HasPrefix(key, server+" ") || !slices.Contains(m.Marks, mark) {
			continue
		}
		if key == place || m.OtherSince.IsZero() {
			return true, false
		}
		own, blocked = true, true
	}
	return own, blocked
}

// blocked reports whether the server found another one's mark at the place and
// left its own there since. Nothing on the target changes that, so nobody asks
// it again.
func (m Marks) blocked(ctx context.Context) (bool, error) {
	server, err := bridges.ServerID(ctx, m.DB)
	if err != nil {
		return false, err
	}
	marksMu.Lock()
	defer marksMu.Unlock()
	all, err := readMarks(m.DataDir)
	have := all[marksKey(server, m.Settings.Place())]
	return have.Told && !have.OtherSince.IsZero(), err
}

// Marks looks after the server's mark on one target.
type Marks struct {
	DB *store.DB
	// DataDir is the server's data folder.
	DataDir  string
	TargetID int64
	Settings target.Settings
	Options  target.Options
	Now      time.Time
}

func (m Marks) open(ctx context.Context) (target.Files, string, error) {
	if m.DataDir == "" {
		return nil, "", errors.New("the server has no data folder for its marks on backup targets")
	}
	server, err := bridges.ServerID(ctx, m.DB)
	if err != nil {
		return nil, "", err
	}
	t, err := target.OpenFiles(ctx, m.Settings, m.Options, marksDir+"/"+server, markNames)
	if err == nil {
		// Ends a read or a write the target leaves without an answer
		context.AfterFunc(ctx, func() { t.Close() })
	}
	return t, server, err
}

func readMark(ctx context.Context, t target.Files) (mark string, there bool, err error) {
	// A storage does not tell a missing object from a right the key lacks
	if _, there, err := t.Has(ctx, markName); err != nil || !there {
		return "", false, err
	}
	var b bytes.Buffer
	if err := t.Get(ctx, markName, &sized{w: &b, left: 4 << 10}); errors.Is(err, os.ErrNotExist) {
		return "", false, nil
	} else if err != nil {
		return "", false, err
	}
	mark, _, _ = strings.Cut(b.String(), "\n")
	return mark, true, nil
}

// sized ends a read that is longer than a mark.
type sized struct {
	w    *bytes.Buffer
	left int
}

func (s *sized) Write(p []byte) (int, error) {
	if s.left -= len(p); s.left < 0 {
		return 0, errors.New("the file is too long for a mark")
	}
	return s.w.Write(p)
}

// leave writes a new mark. The server knows it before the target has it. seen
// is the one that was there, when it is the server's own: it stays known, or a
// target that takes none any more would soon have one the server forgot.
func (m Marks) leave(ctx context.Context, t target.Target, key, seen string) error {
	next := rand.Text()
	if err := changeMarks(m.DataDir, key, func(have *marked) {
		if seen != "" {
			have.Marks = append(slices.DeleteFunc(have.Marks, func(s string) bool { return s == seen }), seen)
		}
		have.Marks = append(have.Marks, next)
		have.Marks = have.Marks[max(0, len(have.Marks)-keptMarks):]
	}); err != nil {
		return err
	}
	f, err := os.CreateTemp("", "neopbx-mark-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(next + "\nA NeoPBX server tells by this file whether another one with the same id uses this place. Leave it here.\n")
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	return t.Put(ctx, markName, f.Name())
}

// Look reads the mark on the target and leaves a new one; ErrOtherServer when
// another server left it, or did before and no admin said since that this one
// goes on. A target without a mark gets one only with first: where the drive is
// away none is there either.
func (m Marks) Look(ctx context.Context, first bool) error {
	if m.DataDir != "" {
		if is, err := m.blocked(ctx); err != nil {
			return err
		} else if is {
			return ErrOtherServer
		}
	}
	ctx, cancel := context.WithTimeout(ctx, markTime)
	defer cancel()
	t, server, err := m.open(ctx)
	if err != nil {
		return err
	}
	defer t.Close()
	key := marksKey(server, m.Settings.Place())
	seen, there, err := readMark(ctx, t)
	if err != nil {
		return err
	}
	marksMu.Lock()
	all, err := readMarks(m.DataDir)
	marksMu.Unlock()
	if err != nil {
		return err
	}
	own, elsewhere := false, false
	if there {
		own, elsewhere = ownMark(all, server, key, seen)
	}
	other := !all[key].OtherSince.IsZero()
	switch {
	case !there && !first && !other:
		return nil
	case there && (!own || elsewhere) && !other:
		if err := changeMarks(m.DataDir, key, func(have *marked) { have.OtherSince, have.Told = m.Now.UTC(), false }); err != nil {
			return err
		}
		other = true
		if err := auditlog.Write(ctx, m.DB, auditlog.Actor{Via: auditlog.ViaSystem}, auditlog.Entry{Action: "backup.target_other_server",
			TargetType: "backup_target", TargetID: strconv.FormatInt(m.TargetID, 10), Details: map[string]any{"place": m.Settings.Place()}}); err != nil {
			return err
		}
	}
	if !own {
		seen = ""
	}
	if err := m.leave(ctx, t, key, seen); err != nil {
		return fmt.Errorf("leave the server's mark on the target: %w", err)
	}
	if !other {
		return nil
	}
	return errors.Join(changeMarks(m.DataDir, key, func(have *marked) { have.Told = true }), ErrOtherServer)
}

// TakeOver is an admin's word that this server goes on at the target. The other
// one finds its mark there and removes nothing any more.
func (m Marks) TakeOver(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, markTime)
	defer cancel()
	t, server, err := m.open(ctx)
	if err != nil {
		return err
	}
	defer t.Close()
	key := marksKey(server, m.Settings.Place())
	if err := m.leave(ctx, t, key, ""); err != nil {
		return err
	}
	return changeMarks(m.DataDir, key, func(have *marked) { have.OtherSince, have.Told = time.Time{}, false })
}

// OtherServers answers since when another server with the same id uses a place
// (target.Settings.Place), for the places where one does.
func OtherServers(ctx context.Context, db *store.DB, dataDir string) (map[string]time.Time, error) {
	server, err := bridges.ServerID(ctx, db)
	if err != nil {
		return nil, err
	}
	marksMu.Lock()
	defer marksMu.Unlock()
	all, err := readMarks(dataDir)
	if err != nil {
		return nil, err
	}
	out := map[string]time.Time{}
	for key, m := range all {
		if place, ours := strings.CutPrefix(key, server+" "); ours && !m.OtherSince.IsZero() {
			out[place] = m.OtherSince
		}
	}
	return out, nil
}
