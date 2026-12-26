// Package music manages music on hold (docs/media.md): the classes of the
// music packs, the classes admins fill with their own files, how each
// class plays (shuffled or in order), and the class each department's
// extensions play when they hold a call. The server's default class is
// the call handling setting calling.music_on_hold_class.
//
// An upload is converted in Go by package audio, like a prompt: silence
// trimmed, set to -24 LUFS like the music packs, and written in every
// format Asterisk plays into moh/class-<id> of the media folder. Asterisk
// plays a class from its folder; files are named <position>-<token>, so a
// class that plays in order plays them by position.
//
// Other parts that play a class of their own (a queue, a parking lot)
// check its name with Exists and register a Use, so a class they play
// cannot be deleted.
package music

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/audio"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	consolemedia "github.com/neodeskapp/neopbx/neopbx-server/console/media"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts/pack"
)

// The play orders of a class.
const (
	SortRandom = "random"
	SortAlpha  = "alpha"
)

// The sources of a class.
const (
	SourcePack   = "pack"
	SourceUpload = "upload"
)

// Levels of music on hold: under the prompts, like the music packs.
const (
	LUFS        = -24
	CeilingDBFS = -3
)

// Limits of a class.
const (
	MaxFiles      = 50
	MaxTitle      = 120
	MaxUploadSize = consolemedia.MaxUploadBytes
)

// Class is a music on hold class as the API answers it.
type Class struct {
	Name   string `json:"name"`
	Source string `json:"source"`
	Sort   string `json:"sort"`
	// Files counts the class's files, DurationMS their length together.
	Files      int    `json:"files"`
	DurationMS int64  `json:"duration_ms"`
	Pack       string `json:"pack"`
	// InUse names what plays the class: "default", "department:<id>" and
	// what other parts registered.
	InUse     []string    `json:"in_use"`
	CreatedAt *httpx.Time `json:"created_at"`
	UpdatedAt *httpx.Time `json:"updated_at"`

	id  int64
	dir string
}

// File is a file of an uploaded class.
type File struct {
	ID         int64      `json:"id,string"`
	Position   int        `json:"position"`
	Title      string     `json:"title"`
	DurationMS int64      `json:"duration_ms"`
	SizeBytes  int64      `json:"size_bytes"`
	CreatedAt  httpx.Time `json:"created_at"`

	token string
}

// Problem is a refusal with its HTTP status and code; each code has the
// text api_errors.<code> in every language file.
type Problem = calling.Problem

func invalid(code string) error { return &Problem{Status: http.StatusBadRequest, Code: code} }

// The refusals.
var (
	ErrNotFound     = &Problem{Status: http.StatusNotFound, Code: "music_class_not_found"}
	ErrFileNotFound = &Problem{Status: http.StatusNotFound, Code: "music_file_not_found"}
	ErrName         = invalid("music_class_name_invalid")
	ErrNameTaken    = &Problem{Status: http.StatusConflict, Code: "music_class_name_taken"}
	ErrSort         = invalid("music_sort_invalid")
	ErrPack         = &Problem{Status: http.StatusConflict, Code: "music_class_pack"}
	ErrInUse        = &Problem{Status: http.StatusConflict, Code: "music_class_in_use"}
	ErrTooMany      = &Problem{Status: http.StatusConflict, Code: "music_class_full"}
	ErrOrder        = invalid("music_order_invalid")
	ErrTitle        = invalid("music_title_invalid")
	ErrUnavailable  = &Problem{Status: http.StatusServiceUnavailable, Code: "music_media_unavailable"}
	// ErrFilesAway: the drive with the uploaded music is away and would cover
	// a new file once it is back.
	ErrFilesAway = &Problem{Status: http.StatusConflict, Code: "music_drive_away"}
)

// Refusals lists every refusal, for the test that each has its text.
var Refusals = []error{ErrNotFound, ErrFileNotFound, ErrName, ErrNameTaken, ErrSort, ErrPack, ErrInUse, ErrTooMany, ErrOrder,
	ErrTitle, ErrUnavailable, ErrFilesAway}

var reName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,39}$`)

// Use names what plays a class, for the classes another part plays: it
// returns a label per place the class is played ("queue:12"), none when
// it plays it nowhere.
type Use func(ctx context.Context, q store.Querier, class string) ([]string, error)

var (
	usesMu sync.Mutex
	uses   []Use
)

// RegisterUse adds a part's places that play classes. Register in an init
// function.
func RegisterUse(u Use) {
	usesMu.Lock()
	defer usesMu.Unlock()
	uses = append(uses, u)
}

// Service manages the classes over the store and the media folder.
type Service struct {
	DB    *store.DB
	Media *consolemedia.Service
	now   func() time.Time
	// rename is os.Rename; a test fails it on purpose.
	rename func(from, to string) error
}

// New returns the service.
func New(db *store.DB, m *consolemedia.Service) *Service {
	return &Service{DB: db, Media: m, now: time.Now, rename: os.Rename}
}

func (s *Service) classDir(id int64) string {
	return filepath.Join(s.Media.Dir(), consolemedia.MOHDir, fmt.Sprintf("class-%d", id))
}

// packClasses are the classes of the music packs: "default" plays the
// default pack (or the chime the server writes when there is none), and
// every other music pack is a class named after it without "music-".
func (s *Service) packClasses() []Class {
	out := []Class{{Name: "default", Source: SourcePack, Sort: SortRandom, Pack: consolemedia.DefaultMusic, dir: s.Media.MusicOnHoldDir()}}
	var packs []*pack.Installed
	if lib := s.Media.Library(); lib != nil {
		packs = lib.Music()
	}
	for _, p := range packs {
		if p.Manifest.Name == consolemedia.DefaultMusic {
			continue
		}
		name := strings.TrimPrefix(p.Manifest.Name, "music-")
		if !reName.MatchString(name) {
			continue
		}
		out = append(out, Class{Name: name, Source: SourcePack, Sort: SortRandom, Pack: p.Manifest.Name,
			dir: filepath.Join(p.Dir, p.Manifest.SoundDir())})
	}
	for i := range out {
		out[i].Files, out[i].DurationMS = countFolder(out[i].dir)
	}
	return out
}

// countFolder counts the sounds of a folder by their 16 kHz files, and
// their length.
func countFolder(dir string) (int, int64) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, 0
	}
	n, ms := 0, int64(0)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), "."+audio.FormatSLN16) {
			n++
			if info, err := e.Info(); err == nil {
				ms += info.Size() * 1000 / 32000
			}
		}
	}
	return n, ms
}

func scanClass(sc interface{ Scan(...any) error }) (Class, error) {
	var c Class
	var created, updated httpx.Time
	var files int
	var duration int64
	err := sc.Scan(&c.id, &c.Name, &c.Sort, &created, &updated, &files, &duration)
	c.Source, c.Files, c.DurationMS = SourceUpload, files, duration
	c.CreatedAt, c.UpdatedAt = &created, &updated
	return c, err
}

const classQuery = `SELECT c.id, c.name, c.sort, c.created_at, c.updated_at,
	(SELECT COUNT(*) FROM music_files f WHERE f.class_id = c.id),
	(SELECT COALESCE(SUM(f.duration_ms), 0) FROM music_files f WHERE f.class_id = c.id)
	FROM music_classes c`

func (s *Service) uploaded(ctx context.Context, q store.Querier) ([]Class, error) {
	rows, err := q.Query(ctx, classQuery+` ORDER BY c.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Class
	for rows.Next() {
		c, err := scanClass(rows)
		if err != nil {
			return nil, err
		}
		c.dir = s.classDir(c.id)
		out = append(out, c)
	}
	return out, rows.Err()
}

// Classes lists every class, the packs' first, each with where it plays.
func (s *Service) Classes(ctx context.Context) ([]Class, error) {
	up, err := s.uploaded(ctx, s.DB)
	if err != nil {
		return nil, err
	}
	all := append(s.packClasses(), up...)
	for i := range all {
		if all[i].InUse, err = inUse(ctx, s.DB, all[i].Name); err != nil {
			return nil, err
		}
	}
	return all, nil
}

// Exists reports whether a class of that name exists: a pack's or an
// uploaded one. It is what another part checks a class name with.
func (s *Service) Exists(ctx context.Context, q store.Querier, name string) (bool, error) {
	for _, c := range s.packClasses() {
		if c.Name == name {
			return true, nil
		}
	}
	var n int
	err := q.QueryRow(ctx, `SELECT COUNT(*) FROM music_classes WHERE name = ?`, name).Scan(&n)
	return n > 0, err
}

// ErrUnknownClass refuses a class that a queue, a parking slot or the
// call handling names and that does not exist: it would play the default
// class without a word (#2297).
var ErrUnknownClass = &Problem{Status: http.StatusBadRequest, Code: "music_class_not_found"}

// CheckClass refuses a class name that is neither "" (the default) nor a
// class that exists. A name that is no class name at all is left to the
// part's own check, which says so; without a media folder (no music) every
// name passes, as before.
func CheckClass(ctx context.Context, db *store.DB, m *consolemedia.Service, q store.Querier, name string) error {
	if name == "" || m == nil || !reName.MatchString(name) {
		return nil
	}
	ok, err := New(db, m).Exists(ctx, q, name)
	if err != nil {
		return err
	}
	if !ok {
		return ErrUnknownClass
	}
	return nil
}

// Class reads one class with its files (none for a pack's).
func (s *Service) Class(ctx context.Context, name string) (Class, []File, error) {
	for _, c := range s.packClasses() {
		if c.Name == name {
			use, err := inUse(ctx, s.DB, name)
			c.InUse = use
			return c, []File{}, err
		}
	}
	c, err := scanClass(s.DB.QueryRow(ctx, classQuery+` WHERE c.name = ?`, name))
	if errors.Is(err, sql.ErrNoRows) {
		return c, nil, ErrNotFound
	}
	if err != nil {
		return c, nil, err
	}
	c.dir = s.classDir(c.id)
	if c.InUse, err = inUse(ctx, s.DB, name); err != nil {
		return c, nil, err
	}
	files, err := s.files(ctx, s.DB, c.id)
	return c, files, err
}

func (s *Service) files(ctx context.Context, q store.Querier, classID int64) ([]File, error) {
	rows, err := q.Query(ctx, `SELECT id, position, title, token, duration_ms, size_bytes, created_at FROM music_files
		WHERE class_id = ? ORDER BY position, id`, classID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []File{}
	for rows.Next() {
		var f File
		if err := rows.Scan(&f.ID, &f.Position, &f.Title, &f.token, &f.DurationMS, &f.SizeBytes, &f.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// inUse names what plays a class.
func inUse(ctx context.Context, q store.Querier, name string) ([]string, error) {
	out := []string{}
	var def string
	err := q.QueryRow(ctx, `SELECT value FROM server_config WHERE key = ?`, calling.KeyMusicClass).Scan(&def)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if def == name || (def == "" && name == "default") {
		out = append(out, "default")
	}
	rows, err := q.Query(ctx, `SELECT department_id FROM department_music WHERE class = ? ORDER BY department_id`, name)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, fmt.Sprintf("department:%d", id))
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	usesMu.Lock()
	more := slices.Clone(uses)
	usesMu.Unlock()
	for _, u := range more {
		labels, err := u(ctx, q, name)
		if err != nil {
			return nil, err
		}
		out = append(out, labels...)
	}
	return out, nil
}

// CreateClass makes an empty class.
func (s *Service) CreateClass(ctx context.Context, tx *store.Tx, name, sort string) error {
	if sort == "" {
		sort = SortRandom
	}
	if !reName.MatchString(name) || name == "general" || strings.HasPrefix(name, "class-") {
		return ErrName
	}
	if sort != SortRandom && sort != SortAlpha {
		return ErrSort
	}
	if exists, err := s.Exists(ctx, tx, name); err != nil {
		return err
	} else if exists {
		return ErrNameTaken
	}
	now := store.TimeValue(s.now())
	_, err := tx.Insert(ctx, `INSERT INTO music_classes (name, sort, created_at, updated_at) VALUES (?, ?, ?, ?)`, name, sort, now, now)
	return err
}

func (s *Service) classID(ctx context.Context, q store.Querier, name string) (int64, error) {
	for _, c := range s.packClasses() {
		if c.Name == name {
			return 0, ErrPack
		}
	}
	var id int64
	err := q.QueryRow(ctx, `SELECT id FROM music_classes WHERE name = ?`, name).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	return id, err
}

// SetSort changes how a class plays.
func (s *Service) SetSort(ctx context.Context, tx *store.Tx, name, sort string) error {
	if sort != SortRandom && sort != SortAlpha {
		return ErrSort
	}
	id, err := s.classID(ctx, tx, name)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE music_classes SET sort = ?, updated_at = ? WHERE id = ?`, sort, store.TimeValue(s.now()), id)
	return err
}

// DeleteClass deletes a class nobody plays. The caller removes its folder
// with RemoveFolder after the commit.
func (s *Service) DeleteClass(ctx context.Context, tx *store.Tx, name string) (int64, error) {
	id, err := s.classID(ctx, tx, name)
	if err != nil {
		return 0, err
	}
	use, err := inUse(ctx, tx, name)
	if err != nil {
		return 0, err
	}
	if len(use) > 0 {
		return 0, ErrInUse
	}
	_, err = tx.Exec(ctx, `DELETE FROM music_classes WHERE id = ?`, id)
	return id, err
}

// RemoveFolder removes a deleted class's files.
func (s *Service) RemoveFolder(id int64) error { return os.RemoveAll(s.classDir(id)) }

// Convert reads an upload, WAV or MP3 by its content, trims the silence
// at both ends, sets it to the music packs' loudness and encodes every
// format Asterisk plays. It waits for any other upload's conversion, as
// the prompts' does (consolemedia.OneConversion), until ctx ends.
func Convert(ctx context.Context, data []byte) (audio.Encoded, error) {
	if !audio.IsWAV(data) && !audio.IsMP3(data) {
		return audio.Encoded{}, consolemedia.ErrUploadFormat
	}
	done, err := consolemedia.OneConversion(ctx)
	if err != nil {
		return audio.Encoded{}, err
	}
	defer done()
	sig, err := audio.Read(data, consolemedia.MaxUploadDuration)
	switch {
	case errors.Is(err, audio.ErrTooLong):
		return audio.Encoded{}, consolemedia.ErrUploadLong
	case errors.Is(err, audio.ErrEmpty):
		return audio.Encoded{}, consolemedia.ErrUploadSilent
	case err != nil:
		return audio.Encoded{}, fmt.Errorf("%w: %v", consolemedia.ErrUploadFormat, err)
	}
	sig = audio.Trim(sig, -55, 50, 150)
	if sig.DurationMS() < 500 {
		return audio.Encoded{}, consolemedia.ErrUploadSilent
	}
	return audio.Encode(audio.Normalize(sig, LUFS, CeilingDBFS)), nil
}

func fileName(position int, token string) string { return fmt.Sprintf("%03d-%s", position, token) }

// AddFile converts an upload and adds it at the end of a class.
func (s *Service) AddFile(ctx context.Context, name, title string, data []byte, write func(tx *store.Tx, f File) error) (File, error) {
	title = strings.TrimSpace(title)
	if title == "" || utf8.RuneCountInString(title) > MaxTitle || strings.ContainsAny(title, "\r\n\t") {
		return File{}, ErrTitle
	}
	id, err := s.classID(ctx, s.DB, name)
	if err != nil {
		return File{}, err
	}
	if here, err := s.filesHere(ctx, true); err != nil {
		return File{}, err
	} else if !here {
		return File{}, ErrFilesAway
	}
	enc, err := Convert(ctx, data)
	if err != nil {
		return File{}, err
	}
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return File{}, err
	}
	f := File{Title: title, token: hex.EncodeToString(b[:]), DurationMS: enc.DurationMS, CreatedAt: httpx.TimeOf(s.now())}
	for _, d := range enc.Files {
		f.SizeBytes += int64(len(d))
	}
	dir := s.classDir(id)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return File{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	_ = os.Chmod(dir, 0o750|os.ModeSetgid)
	var written []string
	err = s.DB.InTx(ctx, func(tx *store.Tx) error {
		var n, last int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*), COALESCE(MAX(position), 0) FROM music_files WHERE class_id = ?`, id).Scan(&n, &last); err != nil {
			return err
		}
		if n >= MaxFiles {
			return ErrTooMany
		}
		f.Position = last + 1
		if f.ID, err = tx.Insert(ctx, `INSERT INTO music_files (class_id, position, title, token, duration_ms, size_bytes, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, id, f.Position, f.Title, f.token, f.DurationMS, f.SizeBytes, store.TimeValue(s.now())); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE music_classes SET updated_at = ? WHERE id = ?`, store.TimeValue(s.now()), id); err != nil {
			return err
		}
		for _, format := range audio.Formats {
			path := filepath.Join(dir, fileName(f.Position, f.token)+"."+format)
			if err := os.WriteFile(path, enc.Files[format], 0o640); err != nil {
				return fmt.Errorf("%w: %v", ErrUnavailable, err)
			}
			written = append(written, path)
		}
		return write(tx, f)
	})
	if err != nil {
		for _, p := range written {
			_ = os.Remove(p)
		}
		return File{}, err
	}
	return f, nil
}

// DeleteFile removes a file of a class.
func (s *Service) DeleteFile(ctx context.Context, tx *store.Tx, name string, fileID int64) (File, error) {
	id, err := s.classID(ctx, tx, name)
	if err != nil {
		return File{}, err
	}
	files, err := s.files(ctx, tx, id)
	if err != nil {
		return File{}, err
	}
	i := slices.IndexFunc(files, func(f File) bool { return f.ID == fileID })
	if i < 0 {
		return File{}, ErrFileNotFound
	}
	if _, err := tx.Exec(ctx, `DELETE FROM music_files WHERE id = ?`, fileID); err != nil {
		return File{}, err
	}
	return files[i], nil
}

// RemoveFiles removes a deleted file's sounds after the commit.
func (s *Service) RemoveFiles(name string, f File) {
	id, err := s.classID(context.Background(), s.DB, name)
	if err != nil {
		return
	}
	for _, format := range audio.Formats {
		_ = os.Remove(filepath.Join(s.classDir(id), fileName(f.Position, f.token)+"."+format))
	}
}

// Reorder puts a class's files in the order of ids, which must name each
// file once. The files are renamed on disk so Asterisk plays them in that
// order.
func (s *Service) Reorder(ctx context.Context, name string, ids []int64, write func(tx *store.Tx) error) error {
	id, err := s.classID(ctx, s.DB, name)
	if err != nil {
		return err
	}
	// The renames done so far, undone in reverse when the reorder fails
	// half way or its commit does, so no file is left under a temporary
	// name Asterisk skips, or under a position the database doesn't have
	// (#474).
	var done [][2]string
	err = s.DB.InTx(ctx, func(tx *store.Tx) error {
		files, err := s.files(ctx, tx, id)
		if err != nil {
			return err
		}
		if len(ids) != len(files) {
			return ErrOrder
		}
		byID := map[int64]File{}
		for _, f := range files {
			byID[f.ID] = f
		}
		seen := map[int64]bool{}
		for _, fid := range ids {
			if _, ok := byID[fid]; !ok || seen[fid] {
				return ErrOrder
			}
			seen[fid] = true
		}
		dir := s.classDir(id)
		// Two steps, so a new name never meets an old one: every file to a
		// temporary name, then to its new position.
		type move struct{ from, tmp, to string }
		var moves []move
		for pos, fid := range ids {
			f := byID[fid]
			for _, format := range audio.Formats {
				moves = append(moves, move{
					from: filepath.Join(dir, fileName(f.Position, f.token)+"."+format),
					tmp:  filepath.Join(dir, ".move-"+f.token+"."+format),
					to:   filepath.Join(dir, fileName(pos+1, f.token)+"."+format),
				})
			}
			if _, err := tx.Exec(ctx, `UPDATE music_files SET position = ? WHERE id = ?`, pos+1, fid); err != nil {
				return err
			}
		}
		if err := write(tx); err != nil {
			return err
		}
		step := func(from, to string) error {
			err := s.rename(from, to)
			switch {
			case err == nil:
				done = append(done, [2]string{from, to})
			case !errors.Is(err, os.ErrNotExist):
				return fmt.Errorf("%w: %v", ErrUnavailable, err)
			}
			return nil
		}
		for _, m := range moves {
			if err := step(m.from, m.tmp); err != nil {
				return err
			}
		}
		for _, m := range moves {
			if err := step(m.tmp, m.to); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		for i := len(done) - 1; i >= 0; i-- {
			if uerr := s.rename(done[i][1], done[i][0]); uerr != nil {
				slog.Warn("music on hold: a file of a failed reorder could not get its name back", "file", done[i][0], "err", uerr)
			}
		}
	}
	return err
}

// Listen returns a file as a 16 kHz WAV.
func (s *Service) Listen(ctx context.Context, name string, fileID int64) ([]byte, error) {
	id, err := s.classID(ctx, s.DB, name)
	if err != nil {
		return nil, err
	}
	files, err := s.files(ctx, s.DB, id)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(files, func(f File) bool { return f.ID == fileID })
	if i < 0 {
		return nil, ErrFileNotFound
	}
	raw, err := os.ReadFile(filepath.Join(s.classDir(id), fileName(files[i].Position, files[i].token)+"."+audio.FormatSLN16))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	return audio.WAVFromPCM(16000, audio.ReadSLN(raw)), nil
}

// DepartmentClass is the class a department's extensions play; "" for the
// server's default.
type DepartmentClass struct {
	DepartmentID int64  `json:"department_id,string"`
	Name         string `json:"name"`
	Class        string `json:"class"`
}

// DepartmentClasses lists every department with its class.
func DepartmentClasses(ctx context.Context, q store.Querier) ([]DepartmentClass, error) {
	rows, err := q.Query(ctx, `SELECT d.id, d.name, COALESCE(m.class, '') FROM departments d
		LEFT JOIN department_music m ON m.department_id = d.id ORDER BY lower(d.name), d.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DepartmentClass{}
	for rows.Next() {
		var d DepartmentClass
		if err := rows.Scan(&d.DepartmentID, &d.Name, &d.Class); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// SetDepartmentClass sets the class of a department's extensions; ""
// returns them to the server's default.
func (s *Service) SetDepartmentClass(ctx context.Context, tx *store.Tx, department int64, class string) error {
	if class == "" {
		_, err := tx.Exec(ctx, `DELETE FROM department_music WHERE department_id = ?`, department)
		return err
	}
	if ok, err := s.Exists(ctx, tx, class); err != nil {
		return err
	} else if !ok {
		return ErrNotFound
	}
	_, err := tx.Exec(ctx, `INSERT INTO department_music (department_id, class, updated_at) VALUES (?, ?, ?)
		ON CONFLICT (department_id) DO UPDATE SET class = excluded.class, updated_at = excluded.updated_at`,
		department, class, store.TimeValue(s.now()))
	return err
}

// revision names the files of a folder: a change of files changes it.
func revision(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	var names []string
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), ".") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	sum := sha256.Sum256([]byte(strings.Join(names, "\n")))
	return hex.EncodeToString(sum[:8])
}
