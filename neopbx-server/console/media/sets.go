package media

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Set is a prompt set as the API answers it.
type Set struct {
	ID           int64  `json:"id,string"`
	Name         string `json:"name"`
	DepartmentID int64  `json:"department_id,string"`
	IsDefault    bool   `json:"is_default"`
	// PlaysUnnamed: whatever names no prompt set plays this one. It is the
	// default set, and in multi-company mode none.
	PlaysUnnamed bool       `json:"plays_unnamed"`
	Recordings   int64      `json:"recordings"`
	CreatedAt    httpx.Time `json:"created_at"`
	UpdatedAt    httpx.Time `json:"updated_at"`
}

// MaxSetName is the longest name of a prompt set, in characters.
const MaxSetName = 60

// Errors of the set functions.
var (
	ErrSetNotFound  = errors.New("media: no such prompt set")
	ErrSetName      = errors.New("media: the name is empty or too long")
	ErrSetNameTaken = errors.New("media: the department has a set of that name")
	ErrSetDefault   = errors.New("media: the default set cannot be deleted")
)

// CleanSetName trims a name and checks its length.
func CleanSetName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > MaxSetName || strings.ContainsAny(name, "\r\n\t") {
		return "", ErrSetName
	}
	return name, nil
}

const setColumns = `s.id, s.name, s.department_id, s.is_default, s.created_at, s.updated_at,
	(SELECT COUNT(*) FROM prompt_recordings r WHERE r.set_id = s.id)`

func scanSet(sc interface{ Scan(...any) error }, multiCompany bool) (Set, error) {
	var s Set
	var def int64
	if err := sc.Scan(&s.ID, &s.Name, &s.DepartmentID, &def, &s.CreatedAt, &s.UpdatedAt, &s.Recordings); err != nil {
		return s, err
	}
	s.IsDefault = def == 1
	s.PlaysUnnamed = s.IsDefault && !multiCompany
	return s, nil
}

func idText(id int64) string { return strconv.FormatInt(id, 10) }

// ListSets lists the sets whose department the condition reaches (cond is
// an SQL condition on s.department_id with its arguments), default first,
// then by name.
func ListSets(ctx context.Context, q store.Querier, cond string, args []any, limit, offset int) ([]Set, int, error) {
	var total int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM prompt_sets s WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	multi, err := access.MultiCompany(ctx, q)
	if err != nil {
		return nil, 0, err
	}
	rows, err := q.Query(ctx, `SELECT `+setColumns+` FROM prompt_sets s WHERE `+cond+
		` ORDER BY s.is_default DESC, lower(s.name), s.id LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Set{}
	for rows.Next() {
		s, err := scanSet(rows, multi)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, s)
	}
	return out, total, rows.Err()
}

// Use is a record that speaks with a set because it names it.
type Use struct {
	// Kind is "department", "extension", "queue" or "ivr_menu".
	Kind         string `json:"kind"`
	ID           string `json:"id"`
	Name         string `json:"name"`
	DepartmentID int64  `json:"department_id,string"`
}

// SetUses lists what names each set, by the set's id.
func SetUses(ctx context.Context, q store.Querier) (map[int64][]Use, error) {
	rows, err := q.Query(ctx, `SELECT prompt_set_id, 0 AS sort, 'department' AS kind, id, name, id AS department_id FROM departments WHERE prompt_set_id IS NOT NULL
		UNION ALL SELECT prompt_set_id, 1, 'queue', id, name, department_id FROM queues WHERE prompt_set_id IS NOT NULL
		UNION ALL SELECT prompt_set_id, 2, 'ivr_menu', id, name, department_id FROM ivr_menus WHERE prompt_set_id IS NOT NULL
		UNION ALL SELECT prompt_set_id, 3, 'extension', id, number, department_id FROM extensions WHERE prompt_set_id IS NOT NULL
		ORDER BY 2, 5, 4`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][]Use{}
	for rows.Next() {
		var set, id int64
		var sort int
		var u Use
		if err := rows.Scan(&set, &sort, &u.Kind, &id, &u.Name, &u.DepartmentID); err != nil {
			return nil, err
		}
		u.ID = idText(id)
		out[set] = append(out[set], u)
	}
	return out, rows.Err()
}

// GetSet reads a set.
func GetSet(ctx context.Context, q store.Querier, id int64) (Set, error) {
	multi, err := access.MultiCompany(ctx, q)
	if err != nil {
		return Set{}, err
	}
	s, err := scanSet(q.QueryRow(ctx, `SELECT `+setColumns+` FROM prompt_sets s WHERE s.id = ?`, id), multi)
	if errors.Is(err, sql.ErrNoRows) {
		return s, ErrSetNotFound
	}
	return s, err
}

// DefaultSet is the id of the default set, 0 when there is none.
func DefaultSet(ctx context.Context, q store.Querier) (int64, error) {
	var id int64
	err := q.QueryRow(ctx, `SELECT id FROM prompt_sets WHERE is_default = 1`).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

func nameTaken(ctx context.Context, q store.Querier, department int64, name string, except int64) (bool, error) {
	var n int
	err := q.QueryRow(ctx, `SELECT COUNT(*) FROM prompt_sets WHERE department_id = ? AND lower(name) = lower(?) AND id <> ?`,
		department, name, except).Scan(&n)
	return n > 0, err
}

// CreateSet adds a set to a department.
func CreateSet(ctx context.Context, tx *store.Tx, department int64, name string, now time.Time) (int64, error) {
	name, err := CleanSetName(name)
	if err != nil {
		return 0, err
	}
	if taken, err := nameTaken(ctx, tx, department, name, 0); err != nil {
		return 0, err
	} else if taken {
		return 0, ErrSetNameTaken
	}
	return tx.Insert(ctx, `INSERT INTO prompt_sets (department_id, name, is_default, created_at, updated_at) VALUES (?, ?, 0, ?, ?)`,
		department, name, store.TimeValue(now), store.TimeValue(now))
}

// RenameSet gives a set a new name.
func RenameSet(ctx context.Context, tx *store.Tx, s Set, name string, now time.Time) error {
	name, err := CleanSetName(name)
	if err != nil {
		return err
	}
	if taken, err := nameTaken(ctx, tx, s.DepartmentID, name, s.ID); err != nil {
		return err
	} else if taken {
		return ErrSetNameTaken
	}
	_, err = tx.Exec(ctx, `UPDATE prompt_sets SET name = ?, updated_at = ? WHERE id = ?`, name, store.TimeValue(now), s.ID)
	return err
}

// DeleteSet deletes a set and its recordings' rows, and returns the
// recordings' folders for the caller to remove after the commit.
func DeleteSet(ctx context.Context, tx *store.Tx, s Set) ([]string, error) {
	if s.IsDefault {
		return nil, ErrSetDefault
	}
	rows, err := tx.Query(ctx, `SELECT folder FROM prompt_recordings WHERE set_id = ?`, s.ID)
	if err != nil {
		return nil, err
	}
	var folders []string
	for rows.Next() {
		var f string
		if err := rows.Scan(&f); err != nil {
			rows.Close()
			return nil, err
		}
		folders = append(folders, f)
	}
	rows.Close()
	if _, err := tx.Exec(ctx, `DELETE FROM prompt_recordings WHERE set_id = ?`, s.ID); err != nil {
		return nil, err
	}
	_, err = tx.Exec(ctx, `DELETE FROM prompt_sets WHERE id = ?`, s.ID)
	return folders, err
}

// DepartmentFolders returns the folders of every recording in the
// department's sets, which go with the department; the caller removes
// them after the commit.
func DepartmentFolders(ctx context.Context, q store.Querier, department int64) ([]string, error) {
	rows, err := q.Query(ctx, `SELECT r.folder FROM prompt_recordings r JOIN prompt_sets s ON s.id = r.set_id
		WHERE s.department_id = ?`, department)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var folders []string
	for rows.Next() {
		var f string
		if err := rows.Scan(&f); err != nil {
			return nil, err
		}
		folders = append(folders, f)
	}
	return folders, rows.Err()
}

// Recording is an uploaded recording as the API answers it.
type Recording struct {
	ID            int64      `json:"id,string"`
	Language      string     `json:"-"`
	SoundID       string     `json:"-"`
	Folder        string     `json:"-"`
	OriginalName  string     `json:"original_name"`
	OriginalType  string     `json:"original_type"`
	OriginalBytes int64      `json:"original_bytes"`
	DurationMS    int64      `json:"duration_ms"`
	UploadedBy    *string    `json:"uploaded_by"`
	UploadedAt    httpx.Time `json:"uploaded_at"`
}

// ErrRecordingNotFound says the set has no recording of that sound.
var ErrRecordingNotFound = errors.New("media: no such recording")

// Recordings reads a set's recordings in a language, by sound id.
func Recordings(ctx context.Context, q store.Querier, set int64, lang string) (map[string]Recording, error) {
	rows, err := q.Query(ctx, `SELECT id, language, sound_id, folder, original_name, original_type, original_bytes,
		duration_ms, uploaded_by, created_at FROM prompt_recordings WHERE set_id = ? AND language = ?`, set, lang)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]Recording{}
	for rows.Next() {
		r, err := scanRecording(rows)
		if err != nil {
			return nil, err
		}
		out[r.SoundID] = r
	}
	return out, rows.Err()
}

func scanRecording(sc interface{ Scan(...any) error }) (Recording, error) {
	var r Recording
	var by sql.NullInt64
	if err := sc.Scan(&r.ID, &r.Language, &r.SoundID, &r.Folder, &r.OriginalName, &r.OriginalType, &r.OriginalBytes,
		&r.DurationMS, &by, &r.UploadedAt); err != nil {
		return r, err
	}
	if by.Valid {
		s := idText(by.Int64)
		r.UploadedBy = &s
	}
	return r, nil
}

// GetRecording reads one recording.
func GetRecording(ctx context.Context, q store.Querier, set int64, lang, sound string) (Recording, error) {
	r, err := scanRecording(q.QueryRow(ctx, `SELECT id, language, sound_id, folder, original_name, original_type,
		original_bytes, duration_ms, uploaded_by, created_at FROM prompt_recordings WHERE set_id = ? AND language = ? AND sound_id = ?`,
		set, lang, sound))
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrRecordingNotFound
	}
	return r, err
}

// PutRecording stores a recording's row in place of the set's earlier one
// for the sound, and returns the earlier one's folder ("" for none) for
// the caller to remove after the commit.
//
// Two uploads to one set at once are one after the other: the set's row
// is locked first (PostgreSQL; SQLite has one writer), so the later one
// finds and replaces the earlier one's row (#260).
func PutRecording(ctx context.Context, tx *store.Tx, set int64, r Recording, by int64, now time.Time) (int64, string, error) {
	if tx.Dialect() == store.Postgres {
		if _, err := tx.Exec(ctx, `SELECT id FROM prompt_sets WHERE id = ? FOR UPDATE`, set); err != nil {
			return 0, "", err
		}
	}
	old, err := GetRecording(ctx, tx, set, r.Language, r.SoundID)
	switch {
	case errors.Is(err, ErrRecordingNotFound):
		old.Folder = ""
	case err != nil:
		return 0, "", err
	default:
		if _, err := tx.Exec(ctx, `DELETE FROM prompt_recordings WHERE id = ?`, old.ID); err != nil {
			return 0, "", err
		}
	}
	var uploader any
	if by > 0 {
		uploader = by
	}
	id, err := tx.Insert(ctx, `INSERT INTO prompt_recordings (set_id, language, sound_id, folder, original_name, original_type,
		original_bytes, duration_ms, uploaded_by, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		set, r.Language, r.SoundID, r.Folder, r.OriginalName, r.OriginalType, r.OriginalBytes, r.DurationMS, uploader, store.TimeValue(now))
	if err == nil {
		_, err = tx.Exec(ctx, `UPDATE prompt_sets SET updated_at = ? WHERE id = ?`, store.TimeValue(now), set)
	}
	return id, old.Folder, err
}

// DeleteRecording removes a recording's row and returns its folder.
func DeleteRecording(ctx context.Context, tx *store.Tx, set int64, lang, sound string, now time.Time) (Recording, error) {
	r, err := GetRecording(ctx, tx, set, lang, sound)
	if err != nil {
		return r, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM prompt_recordings WHERE id = ?`, r.ID); err != nil {
		return r, err
	}
	_, err = tx.Exec(ctx, `UPDATE prompt_sets SET updated_at = ? WHERE id = ?`, store.TimeValue(now), set)
	return r, err
}
