package meetings

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Polls (MEET-14). Nobody sees who chose what. The server keeps how many chose
// each answer and, until the poll is closed, who has voted, and never the two
// together: no vote has a time, an audit entry or a log line, each vote writes
// the rows of all who voted and of all answers anew, so neither their order nor
// their last change belongs to one of them, and while the poll is open
// everybody, also who runs the meeting, sees only how many have voted.

const (
	PollOpen   = "open"
	PollClosed = "closed"

	PollClose  = "close"
	PollDelete = "delete"

	maxPolls       = 50
	maxPollOptions = 10
	// fewVoters: with fewer people than this a result can say who chose what,
	// and the poll says so.
	fewVoters = 5
)

// Poll is one, as the one who reads it sees it.
type Poll struct {
	ID       string       `json:"id"`
	Question string       `json:"question"`
	Several  bool         `json:"several"`
	State    string       `json:"state"`
	Options  []PollOption `json:"options"`
	// Voters is how many have voted. Voted is whether the one who reads did,
	// false once the poll is closed: nobody knows it then.
	Voters int  `json:"voters"`
	Voted  bool `json:"voted"`
	// Few warns before the vote and beside the result: so few people are there,
	// or voted, that the result can say who chose what.
	Few       bool       `json:"few"`
	CreatedAt httpx.Time `json:"created_at"`
}

// PollOption is an answer to choose. Votes is null while the poll is open, and
// when only one person voted: the result would be their choice.
type PollOption struct {
	Text  string `json:"text"`
	Votes *int   `json:"votes"`
}

// Polls lists the polls of the session, the newest first.
func (s *Service) Polls(ctx context.Context, m *Meeting, v *Participant) ([]Poll, error) {
	if err := v.in(); err != nil {
		return nil, err
	}
	var there int
	if err := s.db.QueryRow(ctx, `SELECT COUNT(*) FROM meeting_participants WHERE meeting_id = ? AND session = ? AND state = 'admitted' AND via = 'browser'`,
		m.id, m.session).Scan(&there); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT id, question, several, state, voters, created_at FROM meeting_polls WHERE meeting_id = ? AND session = ? ORDER BY id DESC`, m.id, m.session)
	if err != nil {
		return nil, fmt.Errorf("list polls: %w", err)
	}
	out, ids := []Poll{}, []int64{}
	for rows.Next() {
		var p Poll
		var id, several int64
		if err := rows.Scan(&id, &p.Question, &several, &p.State, &p.Voters, &p.CreatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		p.ID, p.Several, p.Options = idText(id), several != 0, []PollOption{}
		p.Few = there < fewVoters
		if p.State == PollClosed {
			p.Few = p.Voters > 1 && p.Voters < fewVoters
		}
		out, ids = append(out, p), append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	me, err := selves(ctx, s.db, v)
	if err != nil {
		return nil, err
	}
	for i, id := range ids {
		p := &out[i]
		if p.State == PollOpen {
			var mine int
			if err := s.db.QueryRow(ctx, `SELECT COUNT(*), COALESCE(SUM(CASE WHEN participant_id = ? THEN 1 ELSE 0 END), 0) FROM meeting_poll_voters WHERE poll_id = ?`,
				me[0], id).Scan(&p.Voters, &mine); err != nil {
				return nil, err
			}
			p.Voted = mine > 0
		}
		if p.Options, err = pollOptions(ctx, s.db, id, p.State == PollClosed && p.Voters != 1); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func pollOptions(ctx context.Context, q store.Querier, pollID int64, counts bool) ([]PollOption, error) {
	rows, err := q.Query(ctx, `SELECT text, votes FROM meeting_poll_options WHERE poll_id = ? ORDER BY position`, pollID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PollOption{}
	for rows.Next() {
		var o PollOption
		var votes int
		if err := rows.Scan(&o.Text, &votes); err != nil {
			return nil, err
		}
		if counts {
			o.Votes = &votes
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// StartPoll puts a poll to everybody in the meeting.
func (s *Service) StartPoll(ctx context.Context, m *Meeting, p *Participant, ip, question string, options []string, several bool) error {
	if err := p.in(); err != nil {
		return err
	}
	if !p.Organises() {
		return ErrNotOrganiser
	}
	question = strings.TrimSpace(question)
	kept := []string{}
	for _, o := range options {
		if o = strings.TrimSpace(o); o != "" && !slices.Contains(kept, o) {
			kept = append(kept, o)
		}
	}
	if question == "" || utf8.RuneCountInString(question) > MaxQuestion || len(kept) < 2 || len(kept) > maxPollOptions ||
		slices.ContainsFunc(kept, func(o string) bool { return utf8.RuneCountInString(o) > MaxPollOption }) {
		return ErrPollInvalid
	}
	err := s.db.InTx(ctx, func(tx *store.Tx) error {
		if err := lockMeeting(ctx, tx, m); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM meeting_polls WHERE meeting_id = ? AND session = ?`, m.id, m.session).Scan(&n); err != nil {
			return err
		}
		if n >= maxPolls {
			return ErrPollsLimit
		}
		id, err := tx.Insert(ctx, `INSERT INTO meeting_polls (meeting_id, session, question, several, created_at) VALUES (?, ?, ?, ?, ?)`,
			m.id, m.session, question, b2i(several), store.TimeValue(s.now()))
		if err != nil {
			return err
		}
		for i, o := range kept {
			if _, err := tx.Exec(ctx, `INSERT INTO meeting_poll_options (poll_id, position, text) VALUES (?, ?, ?)`, id, i, o); err != nil {
				return err
			}
		}
		return auditlog.Write(ctx, tx, ParticipantActor(p, ip), auditlog.Entry{Action: "meeting.poll_started", TargetType: "meeting", TargetID: m.ID,
			DepartmentID: m.department, Details: map[string]any{"question": question}})
	})
	if err != nil {
		return err
	}
	s.notify(ctx, m, Update{Kind: UpdatePolls})
	return nil
}

// lockPoll reads a poll of the session's and holds it until the transaction ends.
func lockPoll(ctx context.Context, tx *store.Tx, m *Meeting, id int64) (state string, several bool, err error) {
	var n int64
	err = tx.QueryRow(ctx, `SELECT state, several FROM meeting_polls WHERE id = ? AND meeting_id = ? AND session = ?`+tx.Pick("", " FOR UPDATE"),
		id, m.id, m.session).Scan(&state, &n)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, ErrPollNotFound
	}
	return state, n != 0, err
}

// Vote counts a participant's choice, by the places of the answers. It cannot
// be changed: the server does not know what they chose.
func (s *Service) Vote(ctx context.Context, m *Meeting, p *Participant, id int64, choice []int) error {
	if err := p.in(); err != nil {
		return err
	}
	err := s.db.InTx(ctx, func(tx *store.Tx) error {
		state, several, err := lockPoll(ctx, tx, m, id)
		if err != nil {
			return err
		}
		if state != PollOpen {
			return ErrPollClosed
		}
		me, err := selves(ctx, tx, p)
		if err != nil {
			return err
		}
		var voted int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM meeting_poll_voters WHERE poll_id = ? AND participant_id = ?`, id, me[0]).Scan(&voted); err != nil {
			return err
		}
		if voted > 0 {
			return ErrVoted
		}
		options, err := pollOptions(ctx, tx, id, false)
		if err != nil {
			return err
		}
		chosen := map[int]bool{}
		for _, c := range choice {
			if c < 0 || c >= len(options) {
				return ErrVoteInvalid
			}
			chosen[c] = true
		}
		if len(chosen) == 0 || (len(chosen) > 1 && !several) {
			return ErrVoteInvalid
		}
		// All answers and all who voted are written with each vote (above)
		in := make([]any, 0, len(chosen)+1)
		for c := range chosen {
			in = append(in, c)
		}
		if _, err := tx.Exec(ctx, `UPDATE meeting_poll_options SET votes = votes + CASE WHEN position IN (`+
			strings.TrimSuffix(strings.Repeat("?,", len(chosen)), ",")+`) THEN 1 ELSE 0 END WHERE poll_id = ?`, append(in, id)...); err != nil {
			return err
		}
		return writeVoters(ctx, tx, id, me[0])
	})
	if err != nil {
		return err
	}
	s.notify(ctx, m, Update{Kind: UpdatePolls})
	return nil
}

// writeVoters writes who has voted, with one more, in the order of their ids.
func writeVoters(ctx context.Context, tx *store.Tx, pollID, more int64) error {
	rows, err := tx.Query(ctx, `SELECT participant_id FROM meeting_poll_voters WHERE poll_id = ?`, pollID)
	if err != nil {
		return err
	}
	ids := []int64{more}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	slices.Sort(ids)
	if _, err := tx.Exec(ctx, `DELETE FROM meeting_poll_voters WHERE poll_id = ?`, pollID); err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := tx.Exec(ctx, `INSERT INTO meeting_poll_voters (poll_id, participant_id) VALUES (?, ?)`, pollID, id); err != nil {
			return err
		}
	}
	return nil
}

// closePolls closes the polls of a condition on them. Who voted is needed only
// until then, and deleted.
func closePolls(ctx context.Context, q store.Querier, where string, args ...any) error {
	if _, err := q.Exec(ctx, `UPDATE meeting_polls SET state = 'closed', voters = (SELECT COUNT(*) FROM meeting_poll_voters v WHERE v.poll_id = meeting_polls.id)
		WHERE state = 'open' AND `+where, args...); err != nil {
		return fmt.Errorf("close polls: %w", err)
	}
	if _, err := q.Exec(ctx, `DELETE FROM meeting_poll_voters WHERE poll_id IN (SELECT id FROM meeting_polls WHERE `+where+`)`, args...); err != nil {
		return fmt.Errorf("delete who voted: %w", err)
	}
	return nil
}

// ActOnPoll closes a poll, which shows its result to everybody, or deletes it.
func (s *Service) ActOnPoll(ctx context.Context, m *Meeting, p *Participant, ip string, id int64, action string) error {
	if err := p.in(); err != nil {
		return err
	}
	if !p.Organises() {
		return ErrNotOrganiser
	}
	if action != PollClose && action != PollDelete {
		return ErrActionInvalid
	}
	err := s.db.InTx(ctx, func(tx *store.Tx) error {
		state, _, err := lockPoll(ctx, tx, m, id)
		if err != nil {
			return err
		}
		entry := auditlog.Entry{TargetType: "meeting", TargetID: m.ID, DepartmentID: m.department, Details: map[string]any{"poll_id": idText(id)}}
		if action == PollDelete {
			entry.Action = "meeting.poll_deleted"
			_, err = tx.Exec(ctx, `DELETE FROM meeting_polls WHERE id = ?`, id)
		} else {
			if state == PollClosed {
				return nil
			}
			entry.Action = "meeting.poll_closed"
			err = closePolls(ctx, tx, `id = ?`, id)
		}
		if err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, ParticipantActor(p, ip), entry)
	})
	if err != nil {
		return err
	}
	s.notify(ctx, m, Update{Kind: UpdatePolls})
	return nil
}
