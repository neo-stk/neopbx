package widget

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/schedules"
)

func idText(id int64) string { return strconv.FormatInt(id, 10) }

// ParseID reads an id of the API.
func ParseID(s string) (int64, bool) {
	id, err := strconv.ParseInt(s, 10, 64)
	return id, err == nil && id > 0
}

// NewPublicKey makes a widget's public key: 18 random bytes, 24
// characters. It names the widget in the embed code; it is not a secret,
// but nobody can guess the key of another widget.
func NewPublicKey() string {
	b := make([]byte, 18)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

const widgetColumns = `id, department_id, name, public_key, enabled, destination_kind, destination_id, call_enabled,
	call_destination_kind, call_destination_id, schedule_id, language, allowed_origins, look, texts, prechat, offline_form,
	offline_mail_to, ratings_enabled, transcript_enabled, challenge, limits, visitor_files_mb_per_day, offer_call_after_seconds,
	(SELECT i.version FROM chat_widget_icons i WHERE i.widget_id = chat_widgets.id), created_at, updated_at`

func optDestination(kind, id string) *calling.Destination {
	if kind == "" && id == "" {
		return nil
	}
	return &calling.Destination{Kind: kind, ID: id}
}

func scanWidget(sc interface{ Scan(...any) error }) (Widget, error) {
	var w Widget
	var id, dept int64
	var enabled, callEnabled, offline, ratings, transcript int
	var dk, di, ck, ci, origins, look, texts, prechat, limits string
	err := sc.Scan(&id, &dept, &w.Name, &w.PublicKey, &enabled, &dk, &di, &callEnabled, &ck, &ci, &w.ScheduleID, &w.Language,
		&origins, &look, &texts, &prechat, &offline, &w.OfflineMailTo, &ratings, &transcript, &w.Challenge, &limits,
		&w.VisitorFilesMBPerDay, &w.OfferCallAfterSeconds, &w.IconVersion, &w.CreatedAt, &w.UpdatedAt)
	if err != nil {
		return w, err
	}
	w.ID, w.DepartmentID = idText(id), idText(dept)
	w.Enabled, w.CallEnabled, w.OfflineForm = enabled != 0, callEnabled != 0, offline != 0
	w.RatingsEnabled, w.TranscriptEnabled = ratings != 0, transcript != 0
	w.Destination, w.CallDestination = optDestination(dk, di), optDestination(ck, ci)
	w.AllowedOrigins, w.Look, w.Texts, w.Limits = []string{}, DefaultLook(), map[string]Texts{}, DefaultLimits()
	_ = json.Unmarshal([]byte(origins), &w.AllowedOrigins)
	_ = json.Unmarshal([]byte(look), &w.Look)
	_ = json.Unmarshal([]byte(texts), &w.Texts)
	_ = json.Unmarshal([]byte(prechat), &w.Prechat)
	_ = json.Unmarshal([]byte(limits), &w.Limits)
	if w.AllowedOrigins == nil {
		w.AllowedOrigins = []string{}
	}
	if w.Texts == nil {
		w.Texts = map[string]Texts{}
	}
	return w, nil
}

// Get reads a widget by id.
func Get(ctx context.Context, q store.Querier, id int64) (Widget, error) {
	w, err := scanWidget(q.QueryRow(ctx, `SELECT `+widgetColumns+` FROM chat_widgets WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return w, ErrNotFound
	}
	return w, err
}

// ByKey reads a widget by its public key.
func ByKey(ctx context.Context, q store.Querier, key string) (Widget, error) {
	if key == "" || len(key) > 64 {
		return Widget{}, ErrNotFound
	}
	w, err := scanWidget(q.QueryRow(ctx, `SELECT `+widgetColumns+` FROM chat_widgets WHERE public_key = ?`, key))
	if errors.Is(err, sql.ErrNoRows) {
		return w, ErrNotFound
	}
	return w, err
}

// Filter narrows a list of widgets.
type Filter struct {
	Search       string
	DepartmentID int64
}

// List reads the widgets of the departments a scope reaches.
func List(ctx context.Context, q store.Querier, scope access.Scope, f Filter, limit, offset int) ([]Widget, int, error) {
	if scope.None() {
		return []Widget{}, 0, nil
	}
	where, args := scope.SQL("department_id")
	if f.DepartmentID != 0 {
		where += ` AND department_id = ?`
		args = append(args, f.DepartmentID)
	}
	if s := strings.TrimSpace(f.Search); s != "" {
		where += ` AND ` + store.LowerFor("name", s) + ` LIKE ? ESCAPE '\'`
		args = append(args, "%"+store.EscapeLike(strings.ToLower(s))+"%")
	}
	var total int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM chat_widgets WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := q.Query(ctx, `SELECT `+widgetColumns+` FROM chat_widgets WHERE `+where+` ORDER BY LOWER(name), id LIMIT ? OFFSET ?`,
		append(args, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Widget{}
	for rows.Next() {
		w, err := scanWidget(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, w)
	}
	return out, total, rows.Err()
}

// All reads every widget, for the configuration of Asterisk.
func All(ctx context.Context, q store.Querier) ([]Widget, error) {
	rows, err := q.Query(ctx, `SELECT `+widgetColumns+` FROM chat_widgets ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Widget
	for rows.Next() {
		w, err := scanWidget(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// check checks a widget against the store: its fields, its destinations
// (they exist, and in multi-company mode lie in its department) and its
// schedule (it exists and belongs to the department or to none).
func check(ctx context.Context, q store.Querier, w *Widget) error {
	if err := w.Check(); err != nil {
		return err
	}
	dept, ok := ParseID(w.DepartmentID)
	if !ok {
		return calling.ErrDepartmentInvalid
	}
	var n int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM departments WHERE id = ?`, dept).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return calling.ErrDepartmentInvalid
	}
	for _, d := range []*calling.Destination{w.Destination, w.CallDestination} {
		if err := calling.CheckDestination(ctx, q, d, dept); err != nil {
			if _, ok := calling.AsProblem(err); ok {
				return ErrDestinationInvalid
			}
			return err
		}
	}
	if w.ScheduleID != "" {
		s, err := schedules.GetText(ctx, q, w.ScheduleID)
		if err != nil {
			return ErrScheduleInvalid
		}
		multi, err := access.MultiCompany(ctx, q)
		if err != nil {
			return err
		}
		if multi && s.DepartmentID != 0 && s.DepartmentID != dept {
			return ErrScheduleInvalid
		}
	}
	return nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func destValues(d *calling.Destination) (string, string) {
	if d == nil {
		return "", ""
	}
	return d.Kind, d.ID
}

// Create checks and stores a new widget and returns its id. The public
// key is made here.
func Create(ctx context.Context, tx *store.Tx, now time.Time, w *Widget) (int64, error) {
	if err := check(ctx, tx, w); err != nil {
		return 0, err
	}
	w.PublicKey = NewPublicKey()
	dept, _ := ParseID(w.DepartmentID)
	dk, di := destValues(w.Destination)
	ck, ci := destValues(w.CallDestination)
	id, err := tx.Insert(ctx, `INSERT INTO chat_widgets (department_id, name, public_key, enabled, destination_kind, destination_id,
		call_enabled, call_destination_kind, call_destination_id, schedule_id, language, allowed_origins, look, texts, prechat,
		offline_form, offline_mail_to, ratings_enabled, transcript_enabled, challenge, limits, visitor_files_mb_per_day, offer_call_after_seconds,
		created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		dept, w.Name, w.PublicKey, boolInt(w.Enabled), dk, di, boolInt(w.CallEnabled), ck, ci, w.ScheduleID, w.Language,
		marshal(w.AllowedOrigins), marshal(w.Look), marshal(w.Texts), marshal(w.Prechat), boolInt(w.OfflineForm), w.OfflineMailTo,
		boolInt(w.RatingsEnabled), boolInt(w.TranscriptEnabled), w.Challenge, marshal(w.Limits), w.VisitorFilesMBPerDay,
		w.OfferCallAfterSeconds, store.TimeValue(now), store.TimeValue(now))
	if err != nil {
		return 0, err
	}
	w.ID = idText(id)
	return id, nil
}

// Update checks and stores a changed widget.
func Update(ctx context.Context, tx *store.Tx, now time.Time, w *Widget) error {
	if err := check(ctx, tx, w); err != nil {
		return err
	}
	id, _ := ParseID(w.ID)
	dept, _ := ParseID(w.DepartmentID)
	dk, di := destValues(w.Destination)
	ck, ci := destValues(w.CallDestination)
	res, err := tx.Exec(ctx, `UPDATE chat_widgets SET department_id = ?, name = ?, enabled = ?, destination_kind = ?, destination_id = ?,
		call_enabled = ?, call_destination_kind = ?, call_destination_id = ?, schedule_id = ?, language = ?, allowed_origins = ?,
		look = ?, texts = ?, prechat = ?, offline_form = ?, offline_mail_to = ?, ratings_enabled = ?,
		transcript_enabled = ?, challenge = ?, limits = ?, visitor_files_mb_per_day = ?, offer_call_after_seconds = ?,
		updated_at = ? WHERE id = ?`,
		dept, w.Name, boolInt(w.Enabled), dk, di, boolInt(w.CallEnabled), ck, ci, w.ScheduleID, w.Language, marshal(w.AllowedOrigins),
		marshal(w.Look), marshal(w.Texts), marshal(w.Prechat), boolInt(w.OfflineForm), w.OfflineMailTo,
		boolInt(w.RatingsEnabled), boolInt(w.TranscriptEnabled), w.Challenge, marshal(w.Limits), w.VisitorFilesMBPerDay, w.OfferCallAfterSeconds,
		store.TimeValue(now), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// NewKey gives a widget a new public key: the old embed code stops
// working at once.
func NewKey(ctx context.Context, tx *store.Tx, now time.Time, id int64) (string, error) {
	key := NewPublicKey()
	res, err := tx.Exec(ctx, `UPDATE chat_widgets SET public_key = ?, updated_at = ? WHERE id = ?`, key, store.TimeValue(now), id)
	if err != nil {
		return "", err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return "", ErrNotFound
	}
	return key, nil
}

// Delete removes a widget with its sessions.
func Delete(ctx context.Context, tx *store.Tx, id int64) error {
	res, err := tx.Exec(ctx, `DELETE FROM chat_widgets WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func init() {
	// A widget whose call destination goes offers no call any more: the
	// column pair is cleared (calling/kinds.go), and a widget with calls on
	// and no destination could not be saved again (#627). Its offer of a
	// call goes with them, since it needs calls on.
	calling.RegisterDestinationRelease(func(ctx context.Context, tx *store.Tx, _ calling.Destination) (calling.Released, error) {
		res, err := tx.Exec(ctx, `UPDATE chat_widgets SET call_enabled = 0, offer_call_after_seconds = 0
			WHERE call_enabled = 1 AND call_destination_kind = ''`)
		if err != nil {
			return calling.Released{}, err
		}
		n, _ := res.RowsAffected()
		return calling.Released{Cleared: int(n)}, nil
	})
}

// OldSessions lists up to limit visitor sessions last seen before
// before, oldest first: the ones PurgeSessions deletes. unless, when not
// "", is a condition on chat_widget_sessions with its arguments that
// keeps a session out of the list (the chat archive's, #519).
func OldSessions(ctx context.Context, q store.Querier, before time.Time, limit int, unless string, args ...any) ([]int64, error) {
	where, all := `last_seen_at < ?`, []any{store.TimeValue(before)}
	if unless != "" {
		where += ` AND NOT (` + unless + `)`
		all = append(all, args...)
	}
	rows, err := q.Query(ctx, `SELECT id FROM chat_widget_sessions WHERE `+where+` ORDER BY last_seen_at, id LIMIT ?`, append(all, limit)...)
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

// PurgeSessions deletes visitor sessions with their messages.
func PurgeSessions(ctx context.Context, q store.Querier, ids []int64) (int, error) {
	n := 0
	for _, id := range ids {
		res, err := q.Exec(ctx, `DELETE FROM chat_widget_sessions WHERE id = ?`, id)
		if err != nil {
			return n, err
		}
		k, _ := res.RowsAffected()
		n += int(k)
	}
	return n, nil
}

// ShortenBrowsers replaces what sessions kept of the browser before only
// its short form was kept (the full User-Agent, or other text) with the
// short form (BrowserName). It answers how many it changed.
func ShortenBrowsers(ctx context.Context, db *store.DB) (int, error) {
	n := 0
	for {
		// A short form is at most 16 characters and has no slash.
		rows, err := db.Query(ctx, `SELECT id, user_agent FROM chat_widget_sessions
			WHERE user_agent LIKE '%/%' OR LENGTH(user_agent) > 16 ORDER BY id LIMIT 200`)
		if err != nil {
			return n, err
		}
		type row struct {
			id int64
			ua string
		}
		var list []row
		for rows.Next() {
			var r row
			if err := rows.Scan(&r.id, &r.ua); err != nil {
				rows.Close()
				return n, err
			}
			list = append(list, r)
		}
		rows.Close()
		if err := rows.Err(); err != nil || len(list) == 0 {
			return n, err
		}
		for _, r := range list {
			if _, err := db.Exec(ctx, `UPDATE chat_widget_sessions SET user_agent = ? WHERE id = ?`, BrowserName(r.ua), r.id); err != nil {
				return n, err
			}
			n++
		}
	}
}
