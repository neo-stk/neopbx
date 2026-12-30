package widget

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/pictures"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Icon is a widget's own icon on its button (inventory CHAT-12).
type Icon struct {
	Version     string
	ContentType string
	Data        []byte
}

// SetIcon keeps the small square of a picture as the widget's icon.
func SetIcon(ctx context.Context, q store.Querier, widgetID int64, p pictures.Picture, now time.Time) error {
	_, err := q.Exec(ctx, `INSERT INTO chat_widget_icons (widget_id, version, content_type, data, updated_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (widget_id) DO UPDATE SET version = excluded.version, content_type = excluded.content_type,
		data = excluded.data, updated_at = excluded.updated_at`, widgetID, p.Version, p.ContentType, p.Small, store.TimeValue(now))
	return err
}

// RemoveIcon gives the widget its speech bubble back; false when it had it.
func RemoveIcon(ctx context.Context, q store.Querier, widgetID int64) (bool, error) {
	res, err := q.Exec(ctx, `DELETE FROM chat_widget_icons WHERE widget_id = ?`, widgetID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// IconOf reads a widget's icon; false when it has none.
func IconOf(ctx context.Context, q store.Querier, widgetID int64) (Icon, bool, error) {
	var i Icon
	err := q.QueryRow(ctx, `SELECT version, content_type, data FROM chat_widget_icons WHERE widget_id = ?`, widgetID).
		Scan(&i.Version, &i.ContentType, &i.Data)
	if errors.Is(err, sql.ErrNoRows) {
		return i, false, nil
	}
	return i, err == nil, err
}

// agentPictureWhere names the account that wrote a message the visitor
// sees, as far as the widget may show its picture: the agent agreed, or
// the widget shows every agent's.
func (l Look) agentPictureWhere() string {
	if l.AgentDisplay == AgentOneName {
		return ""
	}
	switch l.AgentPicture {
	case AgentPictureAll:
		return `p.version <> ''`
	case AgentPictureAgreed:
		return `p.version <> '' AND a.picture_on_websites = 1`
	}
	return ""
}

const agentPictureFrom = ` FROM chat_widget_messages m JOIN chat_messages c ON c.id = m.chat_message_id
	JOIN accounts a ON a.id = c.author_id JOIN account_pictures p ON p.account_id = a.id
	WHERE m.session_id = ? AND m.direction = 'out' AND `

// addPictures names the picture of the agent of each answer among a
// session's messages, for a widget that shows it.
func (s *Service) addPictures(ctx context.Context, w Widget, sid int64, msgs []Message) error {
	where := w.Look.agentPictureWhere()
	if where == "" {
		return nil
	}
	answers := map[string]int{}
	for i, m := range msgs {
		if m.Direction == DirectionOut {
			answers[m.ID] = i
		}
	}
	if len(answers) == 0 {
		return nil
	}
	first, _ := ParseID(msgs[0].ID)
	rows, err := s.o.DB.Query(ctx, `SELECT m.id, p.version`+agentPictureFrom+where+` AND m.id >= ?`, sid, first)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var version string
		if err := rows.Scan(&id, &version); err != nil {
			return err
		}
		if i, ok := answers[idText(id)]; ok {
			msgs[i].Picture = version
		}
	}
	return rows.Err()
}

// AgentPicture is the small picture a session's messages name, while the
// widget may still show it. The session's own messages are the only way to
// one, so nobody reads the pictures of a company through its widget.
func (s *Service) AgentPicture(ctx context.Context, w Widget, x Session, version string) (Icon, error) {
	where := w.Look.agentPictureWhere()
	if where == "" || version == "" {
		return Icon{}, ErrPictureNotFound
	}
	sid, _ := ParseID(x.ID)
	i := Icon{Version: version}
	err := s.o.DB.QueryRow(ctx, `SELECT p.content_type, p.small`+agentPictureFrom+where+` AND p.version = ? LIMIT 1`, sid, version).
		Scan(&i.ContentType, &i.Data)
	if errors.Is(err, sql.ErrNoRows) {
		return i, ErrPictureNotFound
	}
	return i, err
}
