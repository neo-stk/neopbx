package chat

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Quick replies (inventory CHAT-07): prepared answers by category and
// language for conversations with contacts. Everyone who takes such
// conversations (chat.view) reads those of their departments and the
// ones for every department; chat.edit in a department changes its
// quick replies, and only a system role those for every department.

const quickReplyColumns = `id, department_id, category, language, title, body, created_at, updated_at`

func scanQuickReply(sc interface{ Scan(...any) error }, v Viewer) (QuickReply, error) {
	var r QuickReply
	var id int64
	var dept sql.NullInt64
	if err := sc.Scan(&id, &dept, &r.Category, &r.Language, &r.Title, &r.Body, &r.CreatedAt, &r.UpdatedAt); err != nil {
		return r, err
	}
	r.ID = idText(id)
	if dept.Valid {
		d := idText(dept.Int64)
		r.DepartmentID = &d
		r.CanEdit = v.Grants.HasIn(PermSupervisor, dept.Int64)
	} else {
		r.CanEdit = v.Grants.HasSystem(PermSupervisor)
	}
	return r, nil
}

// QuickReplyFilter narrows the list.
type QuickReplyFilter struct {
	Category, Language, Search string
}

// QuickReplies lists the quick replies the viewer may use.
func (s *Service) QuickReplies(ctx context.Context, v Viewer, f QuickReplyFilter, limit, offset int) ([]QuickReply, int, error) {
	scope := v.Grants.Scope(PermAgent)
	sc, sa := scope.SQL("department_id")
	cond := `(department_id IS NULL OR ` + sc + `)`
	if scope.None() {
		cond = `1=0`
		sa = nil
	}
	args := sa
	if f.Category != "" {
		cond += ` AND category = ?`
		args = append(args, f.Category)
	}
	if f.Language != "" {
		cond += ` AND language = ?`
		args = append(args, f.Language)
	}
	if q := strings.TrimSpace(f.Search); q != "" {
		like := "%" + store.EscapeLike(strings.ToLower(q)) + "%"
		cond += ` AND (` + store.LowerFor("title", q) + ` LIKE ? ESCAPE '\' OR ` + store.LowerFor("body", q) + ` LIKE ? ESCAPE '\')`
		args = append(args, like, like)
	}
	var total int
	if err := s.o.DB.QueryRow(ctx, `SELECT COUNT(*) FROM chat_quick_replies WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.o.DB.Query(ctx, `SELECT `+quickReplyColumns+` FROM chat_quick_replies WHERE `+cond+
		` ORDER BY LOWER(category), LOWER(title), id LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []QuickReply{}
	for rows.Next() {
		r, err := scanQuickReply(rows, v)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, r)
	}
	return out, total, rows.Err()
}

// QuickReplyInput makes or changes a quick reply.
type QuickReplyInput struct {
	DepartmentID *string `json:"department_id"`
	Category     *string `json:"category"`
	Language     *string `json:"language"`
	Title        *string `json:"title"`
	Body         *string `json:"body"`
}

type quickReplyFields struct {
	dept                          sql.NullInt64
	category, language, title, bd string
}

func (f *quickReplyFields) apply(in QuickReplyInput) error {
	if in.DepartmentID != nil {
		if *in.DepartmentID == "" {
			f.dept = sql.NullInt64{}
		} else {
			id, ok := parseID(*in.DepartmentID)
			if !ok {
				return ErrQuickReplyInvalid
			}
			f.dept = sql.NullInt64{Int64: id, Valid: true}
		}
	}
	if in.Category != nil {
		f.category = strings.TrimSpace(*in.Category)
	}
	if in.Language != nil {
		f.language = strings.TrimSpace(*in.Language)
	}
	if in.Title != nil {
		f.title = strings.TrimSpace(*in.Title)
	}
	if in.Body != nil {
		f.bd = strings.TrimSpace(*in.Body)
	}
	switch {
	case f.title == "" || runes(f.title) > MaxTitleRunes || strings.ContainsAny(f.title, "\r\n"),
		f.bd == "" || runes(f.bd) > MaxQuickReply,
		runes(f.category) > MaxCategoryRunes || strings.ContainsAny(f.category, "\r\n"),
		len(f.language) > 12 || strings.ContainsAny(f.language, " \r\n"):
		return ErrQuickReplyInvalid
	}
	return nil
}

// checkDepartment refuses a department that does not exist.
func (f *quickReplyFields) checkDepartment(ctx context.Context, q store.Querier) error {
	if !f.dept.Valid {
		return nil
	}
	_, found, err := access.GetDepartment(ctx, q, f.dept.Int64)
	if err == nil && !found {
		return ErrQuickReplyInvalid
	}
	return err
}

func (s *Service) mayEditQuickReplies(v Viewer, dept sql.NullInt64) bool {
	if !dept.Valid {
		return v.Grants.HasSystem(PermSupervisor)
	}
	return v.Grants.HasIn(PermSupervisor, dept.Int64)
}

// CreateQuickReply makes a quick reply.
func (s *Service) CreateQuickReply(ctx context.Context, v Viewer, act auditlog.Actor, in QuickReplyInput) (QuickReply, error) {
	var f quickReplyFields
	if err := f.apply(in); err != nil {
		return QuickReply{}, err
	}
	// Without a department, a department role's reply goes into the one
	// department where it holds chat.edit.
	if in.DepartmentID == nil && !v.Grants.HasSystem(PermSupervisor) {
		if sc := v.Grants.Scope(PermSupervisor); len(sc.IDs) == 1 {
			f.dept = sql.NullInt64{Int64: sc.IDs[0], Valid: true}
		}
	}
	if !s.mayEditQuickReplies(v, f.dept) {
		return QuickReply{}, ErrForbidden
	}
	var out QuickReply
	err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		if err := f.checkDepartment(ctx, tx); err != nil {
			return err
		}
		now := store.TimeValue(s.now())
		var dept any
		if f.dept.Valid {
			dept = f.dept.Int64
		}
		id, err := tx.Insert(ctx, `INSERT INTO chat_quick_replies (department_id, category, language, title, body, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, dept, f.category, f.language, f.title, f.bd, now, now)
		if err != nil {
			return err
		}
		if out, err = scanQuickReply(tx.QueryRow(ctx, `SELECT `+quickReplyColumns+` FROM chat_quick_replies WHERE id = ?`, id), v); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, act, auditlog.Entry{Action: "chat.quick_reply_created", TargetType: "chat_quick_reply",
			TargetID: out.ID, DepartmentID: f.dept.Int64, Details: map[string]any{"title": f.title, "category": f.category}})
	})
	return out, err
}

func (s *Service) quickReplyRow(ctx context.Context, q store.Querier, id int64) (quickReplyFields, error) {
	var f quickReplyFields
	err := q.QueryRow(ctx, `SELECT department_id, category, language, title, body FROM chat_quick_replies WHERE id = ?`, id).
		Scan(&f.dept, &f.category, &f.language, &f.title, &f.bd)
	if errors.Is(err, sql.ErrNoRows) {
		return f, ErrQuickReplyNotFound
	}
	return f, err
}

// UpdateQuickReply changes a quick reply.
func (s *Service) UpdateQuickReply(ctx context.Context, v Viewer, act auditlog.Actor, id int64, in QuickReplyInput) (QuickReply, error) {
	var out QuickReply
	err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		f, err := s.quickReplyRow(ctx, tx, id)
		if err != nil {
			return err
		}
		if !s.mayEditQuickReplies(v, f.dept) {
			return ErrQuickReplyNotFound
		}
		if err := f.apply(in); err != nil {
			return err
		}
		if !s.mayEditQuickReplies(v, f.dept) {
			return ErrForbidden
		}
		if err := f.checkDepartment(ctx, tx); err != nil {
			return err
		}
		var dept any
		if f.dept.Valid {
			dept = f.dept.Int64
		}
		if _, err := tx.Exec(ctx, `UPDATE chat_quick_replies SET department_id = ?, category = ?, language = ?, title = ?, body = ?, updated_at = ?
			WHERE id = ?`, dept, f.category, f.language, f.title, f.bd, store.TimeValue(s.now()), id); err != nil {
			return err
		}
		if out, err = scanQuickReply(tx.QueryRow(ctx, `SELECT `+quickReplyColumns+` FROM chat_quick_replies WHERE id = ?`, id), v); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, act, auditlog.Entry{Action: "chat.quick_reply_updated", TargetType: "chat_quick_reply",
			TargetID: out.ID, DepartmentID: f.dept.Int64, Details: map[string]any{"title": f.title, "category": f.category}})
	})
	return out, err
}

// DeleteQuickReply deletes a quick reply.
func (s *Service) DeleteQuickReply(ctx context.Context, v Viewer, act auditlog.Actor, id int64) error {
	return s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		f, err := s.quickReplyRow(ctx, tx, id)
		if err != nil {
			return err
		}
		if !s.mayEditQuickReplies(v, f.dept) {
			return ErrQuickReplyNotFound
		}
		if _, err := tx.Exec(ctx, `DELETE FROM chat_quick_replies WHERE id = ?`, id); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, act, auditlog.Entry{Action: "chat.quick_reply_deleted", TargetType: "chat_quick_reply",
			TargetID: idText(id), DepartmentID: f.dept.Int64, Details: map[string]any{"title": f.title}})
	})
}
