// Package supervisor holds what the call centre's live tools keep in the
// store and decide: the supervisors of each queue, who may listen to whom,
// the listen-in settings, the wallboards with their kiosk links, and the
// audit entries of the listen-in sessions (docs/supervisor.md).
package supervisor

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The refusals of the store, as problems the routes answer with the text
// api_errors.<code>.
var (
	ErrWallboardNotFound = &calling.Problem{Status: http.StatusNotFound, Code: "wallboard_not_found"}
	ErrWallboardName     = &calling.Problem{Status: http.StatusBadRequest, Code: "wallboard_name_invalid"}
	ErrWallboardQueues   = &calling.Problem{Status: http.StatusBadRequest, Code: "wallboard_queues_invalid"}
	ErrSupervisorInvalid = &calling.Problem{Status: http.StatusBadRequest, Code: "queue_supervisor_invalid"}
	ErrKioskInvalid      = &calling.Problem{Status: http.StatusUnauthorized, Code: "kiosk_token_invalid"}
	ErrNoExtension       = &calling.Problem{Status: http.StatusConflict, Code: "monitor_no_extension"}
)

// MaxWallboardQueues is the most queues one wallboard shows.
const MaxWallboardQueues = 20

// Supervisor is an extension that supervises a queue.
type Supervisor struct {
	ExtensionID string `json:"extension_id"`
	Number      string `json:"number"`
	Name        string `json:"name"`
}

// Supervisors lists a queue's supervisors by number.
func Supervisors(ctx context.Context, q store.Querier, queueID int64) ([]Supervisor, error) {
	rows, err := q.Query(ctx, `SELECT e.id, e.number, e.name FROM queue_supervisors s
		JOIN extensions e ON e.id = s.extension_id WHERE s.queue_id = ? ORDER BY e.number`, queueID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Supervisor{}
	for rows.Next() {
		var id int64
		var s Supervisor
		if err := rows.Scan(&id, &s.Number, &s.Name); err != nil {
			return nil, err
		}
		s.ExtensionID = strconv.FormatInt(id, 10)
		out = append(out, s)
	}
	return out, rows.Err()
}

// SetSupervisors replaces a queue's supervisors. Each must be an
// extension; in multi-company mode one of the queue's department. It
// reports whether the list changed.
func SetSupervisors(ctx context.Context, tx *store.Tx, queueID, departmentID int64, extensionIDs []int64) (bool, error) {
	multi, err := access.MultiCompany(ctx, tx)
	if err != nil {
		return false, err
	}
	want := map[int64]bool{}
	for _, id := range extensionIDs {
		var dept int64
		err := tx.QueryRow(ctx, `SELECT department_id FROM extensions WHERE id = ?`, id).Scan(&dept)
		if errors.Is(err, sql.ErrNoRows) {
			return false, ErrSupervisorInvalid
		}
		if err != nil {
			return false, err
		}
		if multi && dept != departmentID {
			return false, ErrSupervisorInvalid
		}
		want[id] = true
	}
	have, err := ids(ctx, tx, `SELECT extension_id FROM queue_supervisors WHERE queue_id = ?`, queueID)
	if err != nil {
		return false, err
	}
	same := len(have) == len(want)
	for _, id := range have {
		same = same && want[id]
	}
	if same {
		return false, nil
	}
	if _, err := tx.Exec(ctx, `DELETE FROM queue_supervisors WHERE queue_id = ?`, queueID); err != nil {
		return false, err
	}
	for id := range want {
		if _, err := tx.Exec(ctx, `INSERT INTO queue_supervisors (queue_id, extension_id) VALUES (?, ?)`, queueID, id); err != nil {
			return false, err
		}
	}
	return true, nil
}

// SupervisedQueues lists the queues an extension supervises, in
// multi-company mode those of its company (#766).
func SupervisedQueues(ctx context.Context, q store.Querier, extensionID int64) ([]int64, error) {
	return ids(ctx, q, `SELECT s.queue_id FROM queue_supervisors s JOIN queues x ON x.id = s.queue_id
		WHERE s.extension_id = ? AND `+access.ExtensionInCompanySQL("s.extension_id", "x.department_id")+` ORDER BY s.queue_id`, extensionID)
}

// Supervises reports whether an extension supervises a queue, in
// multi-company mode one of its company (#766).
func Supervises(ctx context.Context, q store.Querier, extensionID, queueID int64) (bool, error) {
	var n int
	err := q.QueryRow(ctx, `SELECT COUNT(*) FROM queue_supervisors s JOIN queues x ON x.id = s.queue_id
		WHERE s.extension_id = ? AND s.queue_id = ? AND `+access.ExtensionInCompanySQL("s.extension_id", "x.department_id"), extensionID, queueID).Scan(&n)
	return n > 0, err
}

// IsAgent reports whether an extension is an agent of a queue, in
// multi-company mode one of its company (#766).
func IsAgent(ctx context.Context, q store.Querier, extensionID, queueID int64) (bool, error) {
	var n int
	err := q.QueryRow(ctx, `SELECT COUNT(*) FROM queue_agents a JOIN queues x ON x.id = a.queue_id
		WHERE a.extension_id = ? AND a.queue_id = ? AND `+access.ExtensionInCompanySQL("a.extension_id", "x.department_id"), extensionID, queueID).Scan(&n)
	return n > 0, err
}

func ids(ctx context.Context, q store.Querier, query string, args ...any) ([]int64, error) {
	rows, err := q.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// The listen-in settings.

// SettingTone is the server_config key of the tone the parties of a call
// hear when someone starts to listen in: "on" or "off" (the default).
const SettingTone = "monitor.tone"

// Settings are the listen-in settings.
type Settings struct {
	Tone bool `json:"tone"`
}

// LoadSettings reads the settings.
func LoadSettings(ctx context.Context, db *store.DB) (Settings, error) {
	v, _, err := db.GetConfig(ctx, SettingTone)
	return Settings{Tone: v == "on"}, err
}

// Wallboards.

// Wallboard is a full-screen board of one or more queues of one
// department. Kiosk is set while a kiosk link exists; KioskHint is the
// start of its token, so people can tell two links apart.
type Wallboard struct {
	ID             int64
	DepartmentID   int64
	Name           string
	QueueIDs       []int64
	Kiosk          bool
	KioskHint      string
	KioskCreatedAt httpx.Time
	CreatedAt      httpx.Time
	UpdatedAt      httpx.Time
}

const wallboardColumns = `id, department_id, name, queue_ids, kiosk_token_hint, kiosk_created_at, created_at, updated_at`

func scanWallboard(sc interface{ Scan(...any) error }, extra ...any) (Wallboard, error) {
	var w Wallboard
	var queues string
	dst := append([]any{&w.ID, &w.DepartmentID, &w.Name, &queues, &w.KioskHint, &w.KioskCreatedAt, &w.CreatedAt, &w.UpdatedAt}, extra...)
	if err := sc.Scan(dst...); err != nil {
		return w, err
	}
	if err := json.Unmarshal([]byte(queues), &w.QueueIDs); err != nil {
		return w, fmt.Errorf("wallboard %d: queue list: %w", w.ID, err)
	}
	w.Kiosk = w.KioskHint != ""
	return w, nil
}

// ListWallboards lists the wallboards of the departments scope reaches,
// by name.
func ListWallboards(ctx context.Context, q store.Querier, scope access.Scope) ([]Wallboard, error) {
	cond, args := scope.SQL("department_id")
	rows, err := q.Query(ctx, `SELECT `+wallboardColumns+` FROM wallboards WHERE `+cond+` ORDER BY name, id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Wallboard{}
	for rows.Next() {
		w, err := scanWallboard(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// GetWallboard reads one wallboard.
func GetWallboard(ctx context.Context, q store.Querier, id int64) (Wallboard, error) {
	w, err := scanWallboard(q.QueryRow(ctx, `SELECT `+wallboardColumns+` FROM wallboards WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return w, ErrWallboardNotFound
	}
	return w, err
}

// checkWallboard checks a wallboard's name and that every queue exists
// and belongs to its department.
func checkWallboard(ctx context.Context, q store.Querier, w Wallboard) error {
	name := strings.TrimSpace(w.Name)
	if name == "" || len([]rune(name)) > 80 || name != w.Name {
		return ErrWallboardName
	}
	if len(w.QueueIDs) == 0 || len(w.QueueIDs) > MaxWallboardQueues {
		return ErrWallboardQueues
	}
	seen := map[int64]bool{}
	for _, id := range w.QueueIDs {
		if seen[id] {
			return ErrWallboardQueues
		}
		seen[id] = true
		var dept int64
		err := q.QueryRow(ctx, `SELECT department_id FROM queues WHERE id = ?`, id).Scan(&dept)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && dept != w.DepartmentID) {
			return ErrWallboardQueues
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// CreateWallboard adds a wallboard and returns its id.
func CreateWallboard(ctx context.Context, tx *store.Tx, w Wallboard, now time.Time) (int64, error) {
	if err := checkWallboard(ctx, tx, w); err != nil {
		return 0, err
	}
	queues, _ := json.Marshal(w.QueueIDs)
	return tx.Insert(ctx, `INSERT INTO wallboards (department_id, name, queue_ids, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		w.DepartmentID, w.Name, string(queues), store.TimeValue(now), store.TimeValue(now))
}

// UpdateWallboard saves a wallboard's name and queues.
func UpdateWallboard(ctx context.Context, tx *store.Tx, w Wallboard, now time.Time) error {
	if err := checkWallboard(ctx, tx, w); err != nil {
		return err
	}
	queues, _ := json.Marshal(w.QueueIDs)
	_, err := tx.Exec(ctx, `UPDATE wallboards SET name = ?, queue_ids = ?, updated_at = ? WHERE id = ?`,
		w.Name, string(queues), store.TimeValue(now), w.ID)
	return err
}

// DeleteWallboard deletes a wallboard and with it its kiosk link.
func DeleteWallboard(ctx context.Context, tx *store.Tx, id int64) error {
	_, err := tx.Exec(ctx, `DELETE FROM wallboards WHERE id = ?`, id)
	return err
}

// KioskPrefix starts every kiosk token.
const KioskPrefix = "npk_"

// NewKioskToken makes a wallboard's kiosk token, replacing the one it
// had, and returns it. Only its SHA-256 is stored.
func NewKioskToken(ctx context.Context, tx *store.Tx, id int64, now time.Time) (string, error) {
	var hint [6]byte
	var secret [20]byte
	if _, err := rand.Read(hint[:]); err != nil {
		return "", err
	}
	if _, err := rand.Read(secret[:]); err != nil {
		return "", err
	}
	h := hex.EncodeToString(hint[:])
	token := KioskPrefix + h + "_" + hex.EncodeToString(secret[:])
	sum := sha256.Sum256([]byte(token))
	_, err := tx.Exec(ctx, `UPDATE wallboards SET kiosk_token_hash = ?, kiosk_token_hint = ?, kiosk_created_at = ?, updated_at = ? WHERE id = ?`,
		hex.EncodeToString(sum[:]), h, store.TimeValue(now), store.TimeValue(now), id)
	return token, err
}

// RevokeKioskToken ends a wallboard's kiosk link. It reports whether
// there was one.
func RevokeKioskToken(ctx context.Context, tx *store.Tx, id int64, now time.Time) (bool, error) {
	res, err := tx.Exec(ctx, `UPDATE wallboards SET kiosk_token_hash = '', kiosk_token_hint = '', kiosk_created_at = NULL, updated_at = ?
		WHERE id = ? AND kiosk_token_hint <> ''`, store.TimeValue(now), id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// WallboardByKiosk finds the wallboard of a kiosk token.
func WallboardByKiosk(ctx context.Context, q store.Querier, token string) (Wallboard, error) {
	rest, ok := strings.CutPrefix(token, KioskPrefix)
	hint, _, ok2 := strings.Cut(rest, "_")
	if !ok || !ok2 || len(hint) != 12 || len(token) > 100 {
		return Wallboard{}, ErrKioskInvalid
	}
	var hash string
	w, err := scanWallboard(q.QueryRow(ctx, `SELECT `+wallboardColumns+`, kiosk_token_hash FROM wallboards WHERE kiosk_token_hint = ?`, hint), &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return Wallboard{}, ErrKioskInvalid
	}
	if err != nil {
		return Wallboard{}, err
	}
	sum := sha256.Sum256([]byte(token))
	if subtle.ConstantTimeCompare([]byte(hex.EncodeToString(sum[:])), []byte(hash)) != 1 {
		return Wallboard{}, ErrKioskInvalid
	}
	return w, nil
}
