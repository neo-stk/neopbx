package meetings

import (
	"context"
	"fmt"
	"strconv"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// A meeting may keep its participants' names from each other (MEET-07): who
// runs it sees them, and everybody sees who runs it. The others read "#3", the
// participant's place in the session. The names never reach the other browsers,
// neither from the server nor through the SFU.

// hides reports whether v, the one who looks, does not see the participants'
// names. nil is somebody outside the meeting's page.
func hides(m *Meeting, v *Participant) bool { return m.HideNames && (v == nil || !v.Organises()) }

// placeOf is what the others read for a participant whose name is hidden.
func placeOf(ctx context.Context, q store.Querier, m *Meeting, participantID int64) (string, error) {
	var n int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM meeting_participants WHERE meeting_id = ? AND session = ? AND id <= ?`,
		m.id, m.session, participantID).Scan(&n); err != nil {
		return "", fmt.Errorf("read a participant's place: %w", err)
	}
	return "#" + strconv.Itoa(n), nil
}

// roomName is the name the SFU gives everybody in the room for a participant.
func (s *Service) roomName(ctx context.Context, m *Meeting, p *Participant) (string, error) {
	if !m.HideNames || p.Organises() {
		return p.Name, nil
	}
	return placeOf(ctx, s.db, m, p.id)
}

// shown gives, for one who looks, the name of each participant of the session
// by id: nil when they see the names as they are.
func shown(ctx context.Context, q store.Querier, m *Meeting, v *Participant) (func(participantID *string, name string) string, error) {
	if !hides(m, v) {
		return func(_ *string, name string) string { return name }, nil
	}
	rows, err := q.Query(ctx, `SELECT id, role FROM meeting_participants WHERE meeting_id = ? AND session = ? ORDER BY id`, m.id, m.session)
	if err != nil {
		return nil, fmt.Errorf("read who has which place: %w", err)
	}
	defer rows.Close()
	places := map[string]string{}
	open := map[string]bool{}
	for n := 1; rows.Next(); n++ {
		var id int64
		var role string
		if err := rows.Scan(&id, &role); err != nil {
			return nil, err
		}
		key := idText(id)
		places[key], open[key] = "#"+strconv.Itoa(n), role != RoleParticipant || v != nil && id == v.id
	}
	return func(id *string, name string) string {
		if id == nil {
			return "#"
		}
		if open[*id] {
			return name
		}
		if p := places[*id]; p != "" {
			return p
		}
		return "#"
	}, rows.Err()
}

// ParticipantsFor lists the participants as one of them sees them: who runs
// the meeting sees the lobby, who left and the callers' numbers, the others who
// is in the meeting.
func (s *Service) ParticipantsFor(ctx context.Context, m *Meeting, v *Participant) ([]*Participant, error) {
	list, err := Participants(ctx, s.db, m)
	if err != nil {
		return nil, err
	}
	s.MarkUnheard(list)
	if v.Organises() {
		return list, nil
	}
	name, err := shown(ctx, s.db, m, v)
	if err != nil {
		return nil, err
	}
	in := list[:0]
	for _, p := range list {
		if p.State != StateAdmitted {
			continue
		}
		p.Name, p.PhoneNumber = name(&p.ID, p.Name), ""
		if hides(m, v) && p.id != v.id && !p.Organises() {
			// Their account would name them again
			p.AccountID = nil
		}
		in = append(in, p)
	}
	return in, nil
}
