package meetings

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Questions to who runs the meeting (MEET-13). In a meeting everybody sees
// them and can ask for the same answer. In a webinar a participant sees their
// own and the answered ones. One an organiser dismissed only its author and
// the organisers see.

const (
	QuestionOpen      = "open"
	QuestionAnswered  = "answered"
	QuestionDismissed = "dismissed"

	QuestionVote    = "vote"
	QuestionUnvote  = "unvote"
	QuestionAnswer  = "answer"
	QuestionDismiss = "dismiss"
	QuestionReopen  = "reopen"
	// QuestionDelete takes it away for everybody: the author theirs, who runs
	// the meeting any.
	QuestionDelete = "delete"

	// maxOpenQuestions is how many unanswered ones a participant may have.
	maxOpenQuestions = 10
)

// Question is one, as the one who reads it sees it.
type Question struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Mine      bool       `json:"mine"`
	Body      string     `json:"body"`
	State     string     `json:"state"`
	Answer    string     `json:"answer"`
	Votes     int        `json:"votes"`
	Voted     bool       `json:"voted"`
	CreatedAt httpx.Time `json:"created_at"`
}

// in checks that a participant is in the meeting.
func (p *Participant) in() error {
	if p.State != StateAdmitted {
		return ErrNotAdmitted
	}
	return nil
}

// Questions lists those of the session that v sees: the open ones first, those
// most people ask for ahead.
func (s *Service) Questions(ctx context.Context, m *Meeting, v *Participant) ([]Question, error) {
	if err := v.in(); err != nil {
		return nil, err
	}
	name, err := shown(ctx, s.db, m, v)
	if err != nil {
		return nil, err
	}
	me, err := selves(ctx, s.db, v)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT q.id, q.participant_id, q.name, q.body, q.state, q.answer, q.created_at,
		(SELECT COUNT(*) FROM meeting_question_votes v WHERE v.question_id = q.id),
		(SELECT COUNT(*) FROM meeting_question_votes v WHERE v.question_id = q.id AND v.participant_id = ?)
		FROM meeting_questions q WHERE q.meeting_id = ? AND q.session = ?
		ORDER BY CASE q.state WHEN 'open' THEN 0 WHEN 'answered' THEN 1 ELSE 2 END, 8 DESC, q.id`, me[0], m.id, m.session)
	if err != nil {
		return nil, fmt.Errorf("list questions: %w", err)
	}
	defer rows.Close()
	out := []Question{}
	for rows.Next() {
		var q Question
		var id int64
		var asker sql.NullInt64
		var voted int
		if err := rows.Scan(&id, &asker, &q.Name, &q.Body, &q.State, &q.Answer, &q.CreatedAt, &q.Votes, &voted); err != nil {
			return nil, fmt.Errorf("read question: %w", err)
		}
		q.ID, q.Mine, q.Voted = idText(id), asker.Valid && slices.Contains(me, asker.Int64), voted > 0
		if !v.Organises() && !q.Mine && (q.State == QuestionDismissed || q.State == QuestionOpen && m.Profile == ProfileWebinar) {
			continue
		}
		q.Name = name(idPtr(asker), q.Name)
		out = append(out, q)
	}
	return out, rows.Err()
}

// Ask puts a participant's question.
func (s *Service) Ask(ctx context.Context, m *Meeting, p *Participant, body string) error {
	if err := p.in(); err != nil {
		return err
	}
	body = strings.TrimSpace(body)
	if body == "" || utf8.RuneCountInString(body) > MaxQuestion {
		return ErrQuestionInvalid
	}
	err := s.db.InTx(ctx, func(tx *store.Tx) error {
		if err := lockMeeting(ctx, tx, m); err != nil {
			return err
		}
		me, err := selves(ctx, tx, p)
		if err != nil {
			return err
		}
		args := []any{m.id, m.session}
		for _, id := range me {
			args = append(args, id)
		}
		var open int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM meeting_questions WHERE meeting_id = ? AND session = ? AND state = 'open' AND participant_id IN (`+
			strings.TrimSuffix(strings.Repeat("?,", len(me)), ",")+`)`, args...).Scan(&open); err != nil {
			return err
		}
		if open >= maxOpenQuestions {
			return ErrQuestionsLimit
		}
		_, err = tx.Insert(ctx, `INSERT INTO meeting_questions (meeting_id, session, participant_id, name, body, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
			m.id, m.session, p.id, p.Name, body, store.TimeValue(s.now()))
		return err
	})
	if err != nil {
		return err
	}
	s.notify(ctx, m, Update{Kind: UpdateQuestions})
	return nil
}

// lockMeeting holds the meeting's row until the transaction ends, so that
// what it counts stays true. A new session is not the one p is in.
func lockMeeting(ctx context.Context, tx *store.Tx, m *Meeting) error {
	var session int64
	if err := tx.QueryRow(ctx, `SELECT session FROM meetings WHERE id = ?`+tx.Pick("", " FOR UPDATE"), m.id).Scan(&session); err != nil {
		return fmt.Errorf("lock meeting: %w", err)
	}
	if session != m.session {
		return ErrNotLive
	}
	return nil
}

// ActOnQuestion votes for a question, takes one's own back, or as an organiser
// answers, dismisses, deletes or opens it again. An answer may be empty: it was given aloud.
func (s *Service) ActOnQuestion(ctx context.Context, m *Meeting, p *Participant, id int64, action, answer string) error {
	list, err := s.Questions(ctx, m, p)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(list, func(q Question) bool { return q.ID == idText(id) })
	if i < 0 {
		return ErrQuestionNotFound
	}
	q := list[i]
	switch action {
	case QuestionVote, QuestionUnvote:
		if q.Mine || q.State != QuestionOpen {
			return ErrActionInvalid
		}
		if q.Voted == (action == QuestionVote) {
			return nil
		}
		var me []int64
		if me, err = selves(ctx, s.db, p); err != nil {
			return err
		}
		if action == QuestionVote {
			_, err = s.db.Exec(ctx, `INSERT INTO meeting_question_votes (question_id, participant_id) VALUES (?, ?) ON CONFLICT DO NOTHING`, id, me[0])
		} else {
			_, err = s.db.Exec(ctx, `DELETE FROM meeting_question_votes WHERE question_id = ? AND participant_id = ?`, id, me[0])
		}
	case QuestionDelete:
		if !q.Mine && !p.Organises() {
			return ErrNotOrganiser
		}
		_, err = s.db.Exec(ctx, `DELETE FROM meeting_questions WHERE id = ?`, id)
	case QuestionAnswer, QuestionDismiss, QuestionReopen:
		if !p.Organises() {
			return ErrNotOrganiser
		}
		answer = strings.TrimSpace(answer)
		if utf8.RuneCountInString(answer) > MaxMessage {
			return ErrMessageInvalid
		}
		state := map[string]string{QuestionAnswer: QuestionAnswered, QuestionDismiss: QuestionDismissed, QuestionReopen: QuestionOpen}[action]
		if action != QuestionAnswer {
			answer = q.Answer
		}
		_, err = s.db.Exec(ctx, `UPDATE meeting_questions SET state = ?, answer = ? WHERE id = ?`, state, answer, id)
	default:
		return ErrActionInvalid
	}
	if err != nil {
		return fmt.Errorf("act on question: %w", err)
	}
	s.notify(ctx, m, Update{Kind: UpdateQuestions})
	return nil
}
