// Package announcements holds the announcements admins record under a name
// of their own ("Stocktaking") and pick wherever a prompt is picked: a
// queue's intro and comfort prompts, the prompts of an IVR menu and of a
// call flow, and what a menu plays on a holiday. An announcement belongs to
// a department and has a recording per language; the recording of the
// language "" plays for every other one. docs/prompts.md describes them.
//
// Records name an announcement as they name a prompt of the catalogue, by
// a key: "announcement.<id>" (Key). The recordings are folders of the media
// folder (console/media), which loads them into the prompt library.
package announcements

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts"
)

// Problem is a refusal the routes answer as it is.
type Problem struct {
	Status int
	Code   string
}

func (p *Problem) Error() string { return "announcements: " + p.Code }

// AsProblem returns the Problem in err, if there is one.
func AsProblem(err error) (*Problem, bool) {
	var p *Problem
	ok := errors.As(err, &p)
	return p, ok
}

// The refusals of the package.
var (
	ErrNotFound          = &Problem{http.StatusNotFound, "announcement_not_found"}
	ErrName              = &Problem{http.StatusBadRequest, "announcement_name_invalid"}
	ErrNameTaken         = &Problem{http.StatusConflict, "announcement_name_taken"}
	ErrLanguage          = &Problem{http.StatusBadRequest, "announcement_language_invalid"}
	ErrInUse             = &Problem{http.StatusConflict, "announcement_in_use"}
	ErrRecordingNotFound = &Problem{http.StatusNotFound, "announcement_recording_not_found"}
	// ErrInvalid refuses a record that names an announcement that does not
	// exist or, in multi-company mode, is another company's.
	ErrInvalid = &Problem{http.StatusBadRequest, "announcement_invalid"}
)

// Refusals lists every refusal, so a test can check each has its text.
var Refusals = []*Problem{ErrNotFound, ErrName, ErrNameTaken, ErrLanguage, ErrInUse, ErrRecordingNotFound, ErrInvalid}

// MaxName is the longest name, in characters.
const MaxName = 60

// Recording is an announcement's recording in one language.
type Recording struct {
	Language      string     `json:"language"`
	Folder        string     `json:"-"`
	OriginalName  string     `json:"original_name"`
	OriginalType  string     `json:"original_type"`
	OriginalBytes int64      `json:"original_bytes"`
	DurationMS    int64      `json:"duration_ms"`
	UploadedAt    httpx.Time `json:"uploaded_at"`
}

// Announcement is a row of announcements with its recordings.
type Announcement struct {
	ID           int64       `json:"id,string"`
	Key          string      `json:"key"`
	Name         string      `json:"name"`
	DepartmentID int64       `json:"department_id,string"`
	Recordings   []Recording `json:"recordings"`
	CreatedAt    httpx.Time  `json:"created_at"`
	UpdatedAt    httpx.Time  `json:"updated_at"`
}

// Key is how records name an announcement.
func Key(id int64) string { return prompts.AnnouncementKey(strconv.FormatInt(id, 10)) }

// ParseKey returns the id a key names; false for a prompt of the catalogue.
func ParseKey(key string) (int64, bool) {
	text, ok := prompts.AnnouncementID(key)
	if !ok {
		return 0, false
	}
	id, err := strconv.ParseInt(text, 10, 64)
	return id, err == nil && id > 0
}

var reLanguage = regexp.MustCompile(`^[a-z]{2}$`)

// ValidLanguage reports whether a recording may be of a language: a two
// letter code, or "" for every other language.
func ValidLanguage(l string) bool { return l == "" || reLanguage.MatchString(l) }

func cleanName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > MaxName || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return "", ErrName
	}
	return name, nil
}

const columns = `a.id, a.name, a.department_id, a.created_at, a.updated_at`

func scan(sc interface{ Scan(...any) error }) (Announcement, error) {
	a := Announcement{Recordings: []Recording{}}
	err := sc.Scan(&a.ID, &a.Name, &a.DepartmentID, &a.CreatedAt, &a.UpdatedAt)
	a.Key = Key(a.ID)
	return a, err
}

// List lists the announcements in scope by name, with the total.
func List(ctx context.Context, q store.Querier, scope access.Scope, limit, offset int) ([]Announcement, int, error) {
	cond, args := scope.SQL("a.department_id")
	var total int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM announcements a WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := q.Query(ctx, `SELECT `+columns+` FROM announcements a WHERE `+cond+` ORDER BY lower(a.name), a.id LIMIT ? OFFSET ?`,
		append(args, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Announcement{}
	at := map[int64]int{}
	for rows.Next() {
		a, err := scan(rows)
		if err != nil {
			return nil, 0, err
		}
		at[a.ID] = len(out)
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	rows.Close()
	if len(out) == 0 {
		return out, total, nil
	}
	err = recordings(ctx, q, 0, func(id int64, r Recording) {
		if i, ok := at[id]; ok {
			out[i].Recordings = append(out[i].Recordings, r)
		}
	})
	return out, total, err
}

// Get reads one announcement.
func Get(ctx context.Context, q store.Querier, id int64) (Announcement, error) {
	a, err := scan(q.QueryRow(ctx, `SELECT `+columns+` FROM announcements a WHERE a.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return a, ErrNotFound
	}
	if err != nil {
		return a, err
	}
	err = recordings(ctx, q, id, func(_ int64, r Recording) { a.Recordings = append(a.Recordings, r) })
	return a, err
}

// recordings gives each the recordings of one announcement, or of all (0).
func recordings(ctx context.Context, q store.Querier, id int64, each func(id int64, r Recording)) error {
	query := `SELECT announcement_id, language, folder, original_name, original_type, original_bytes, duration_ms, created_at
		FROM announcement_recordings`
	var args []any
	if id != 0 {
		query += ` WHERE announcement_id = ?`
		args = append(args, id)
	}
	rows, err := q.Query(ctx, query+` ORDER BY announcement_id, language`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var of int64
		var r Recording
		if err := rows.Scan(&of, &r.Language, &r.Folder, &r.OriginalName, &r.OriginalType, &r.OriginalBytes, &r.DurationMS,
			&r.UploadedAt); err != nil {
			return err
		}
		each(of, r)
	}
	return rows.Err()
}

func nameTaken(ctx context.Context, q store.Querier, department int64, name string, except int64) error {
	var n int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM announcements WHERE department_id = ? AND lower(name) = lower(?) AND id <> ?`,
		department, name, except).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return ErrNameTaken
	}
	return nil
}

// Create adds an announcement without a recording to a department.
func Create(ctx context.Context, tx *store.Tx, department int64, name string, now time.Time) (int64, error) {
	name, err := cleanName(name)
	if err != nil {
		return 0, err
	}
	if err := nameTaken(ctx, tx, department, name, 0); err != nil {
		return 0, err
	}
	at := store.TimeValue(now)
	return tx.Insert(ctx, `INSERT INTO announcements (department_id, name, created_at, updated_at) VALUES (?, ?, ?, ?)`,
		department, name, at, at)
}

// Rename gives an announcement a new name; what plays it keeps it.
func Rename(ctx context.Context, tx *store.Tx, a Announcement, name string, now time.Time) error {
	name, err := cleanName(name)
	if err != nil {
		return err
	}
	if err := nameTaken(ctx, tx, a.DepartmentID, name, a.ID); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE announcements SET name = ?, updated_at = ? WHERE id = ?`, name, store.TimeValue(now), a.ID)
	return err
}

// Delete deletes an announcement nothing plays and returns its recordings'
// folders for the caller to remove after the commit.
func Delete(ctx context.Context, tx *store.Tx, a Announcement) ([]string, error) {
	// The parts take the locks of their own first (call flows the one of
	// publishing), as a record that takes the announcement does
	if _, err := Uses(ctx, tx); err != nil {
		return nil, err
	}
	if err := lock(ctx, tx, a.ID); err != nil {
		return nil, err
	}
	uses, err := Uses(ctx, tx)
	if err != nil {
		return nil, err
	}
	if len(uses[a.Key]) > 0 {
		return nil, ErrInUse
	}
	var folders []string
	if err := recordings(ctx, tx, a.ID, func(_ int64, r Recording) { folders = append(folders, r.Folder) }); err != nil {
		return nil, err
	}
	_, err = tx.Exec(ctx, `DELETE FROM announcements WHERE id = ?`, a.ID)
	return folders, err
}

// lock keeps two changes of one announcement one after the other: a record
// that takes it (Check) and its delete, two uploads of one language.
// SQLite has one writer.
func lock(ctx context.Context, tx *store.Tx, id int64) error {
	if tx.Dialect() != store.Postgres {
		return nil
	}
	_, err := tx.Exec(ctx, `SELECT id FROM announcements WHERE id = ? FOR UPDATE`, id)
	return err
}

// PutRecording stores a recording's row in place of the earlier one of its
// language and returns that one's folder ("" for none) for the caller to
// remove after the commit.
func PutRecording(ctx context.Context, tx *store.Tx, id int64, r Recording, by int64, now time.Time) (string, error) {
	if !ValidLanguage(r.Language) {
		return "", ErrLanguage
	}
	if err := lock(ctx, tx, id); err != nil {
		return "", err
	}
	old, err := DeleteRecording(ctx, tx, id, r.Language, now)
	if err != nil && !errors.Is(err, ErrRecordingNotFound) {
		return "", err
	}
	var uploader any
	if by > 0 {
		uploader = by
	}
	_, err = tx.Insert(ctx, `INSERT INTO announcement_recordings (announcement_id, language, folder, original_name, original_type,
		original_bytes, duration_ms, uploaded_by, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, r.Language, r.Folder, r.OriginalName, r.OriginalType, r.OriginalBytes, r.DurationMS, uploader, store.TimeValue(now))
	if err != nil {
		return "", err
	}
	return old.Folder, touch(ctx, tx, id, now)
}

// DeleteRecording removes the recording of a language and returns it.
func DeleteRecording(ctx context.Context, tx *store.Tx, id int64, language string, now time.Time) (Recording, error) {
	a, err := Get(ctx, tx, id)
	if err != nil {
		return Recording{}, err
	}
	i := slices.IndexFunc(a.Recordings, func(r Recording) bool { return r.Language == language })
	if i < 0 {
		return Recording{}, ErrRecordingNotFound
	}
	if _, err := tx.Exec(ctx, `DELETE FROM announcement_recordings WHERE announcement_id = ? AND language = ?`, id, language); err != nil {
		return Recording{}, err
	}
	return a.Recordings[i], touch(ctx, tx, id, now)
}

func touch(ctx context.Context, tx *store.Tx, id int64, now time.Time) error {
	_, err := tx.Exec(ctx, `UPDATE announcements SET updated_at = ? WHERE id = ?`, store.TimeValue(now), id)
	return err
}

// Check refuses the keys a record of a department may not name: an
// announcement that is gone or, in multi-company mode, another company's.
// A key of the catalogue passes: the record's own check looks at it.
func Check(ctx context.Context, q store.Querier, department int64, keys ...string) error {
	multi, known := false, false
	for _, key := range keys {
		if _, ok := prompts.AnnouncementID(key); !ok {
			continue
		}
		id, ok := ParseKey(key)
		if !ok {
			return ErrInvalid
		}
		if tx, ok := q.(*store.Tx); ok {
			if err := lock(ctx, tx, id); err != nil {
				return err
			}
		}
		var dept int64
		err := q.QueryRow(ctx, `SELECT department_id FROM announcements WHERE id = ?`, id).Scan(&dept)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrInvalid
		}
		if err != nil {
			return err
		}
		if !known {
			if multi, err = access.MultiCompany(ctx, q); err != nil {
				return err
			}
			known = true
		}
		if multi && dept != department {
			return ErrInvalid
		}
	}
	return nil
}

// Use is a record that plays an announcement.
type Use struct {
	// Kind is the record's kind: "queue", "ivr_menu", "call_flow",
	// "schedule".
	Kind         string `json:"kind"`
	ID           string `json:"id"`
	Name         string `json:"name"`
	DepartmentID int64  `json:"department_id,string"`
}

// UseFunc lists what of one part plays announcements, by key.
type UseFunc func(ctx context.Context, q store.Querier, add func(key string, u Use)) error

var parts struct {
	sync.Mutex
	list []UseFunc
}

// RegisterUse adds a part whose records play announcements. Call it from
// an init function.
func RegisterUse(f UseFunc) {
	parts.Lock()
	defer parts.Unlock()
	parts.list = append(parts.list, f)
}

// Uses lists what plays each announcement, by its key. A record that names
// one twice is listed once.
func Uses(ctx context.Context, q store.Querier) (map[string][]Use, error) {
	parts.Lock()
	list := slices.Clone(parts.list)
	parts.Unlock()
	out := map[string][]Use{}
	for _, f := range list {
		err := f(ctx, q, func(key string, u Use) {
			if _, ok := prompts.AnnouncementID(key); ok && !slices.Contains(out[key], u) {
				out[key] = append(out[key], u)
			}
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}
