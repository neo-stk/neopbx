package meetings

import (
	"context"
	"fmt"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Somebody who waits in the lobby waits for a person: while nobody who runs
// the meeting is in it, its organiser hears of them in the console and the
// web caller, and in browsers without an open tab (MEET-04).

// Knock is a meeting where people wait to be let in and nobody who runs it
// is there. With nobody waiting it takes the notice back.
type Knock struct {
	MeetingID string    `json:"meeting_id"`
	Kind      string    `json:"kind"`
	Title     string    `json:"title"`
	Link      string    `json:"link"`
	Waiting   []Knocker `json:"waiting"`
}

// Knocker is one who waits.
type Knocker struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Via  string `json:"via"`
}

const (
	// knockPushEvery is how often one meeting pushes at most: a guest who
	// joins and leaves again and again does not ring the organiser's
	// computers each time.
	knockPushEvery = time.Minute
	// knockerSilent is how long a browser in the lobby may say nothing before
	// it counts as gone. It asks every two seconds, in a hidden tab once a
	// minute.
	knockerSilent = 90 * time.Second
	// organiserComing is how long an organiser who was let in may take to
	// reach the room.
	organiserComing = time.Minute
)

// SetKnocked gives the service who tells an organiser of a knock: push says
// that their browsers without an open tab hear of it too. It must not block.
func (s *Service) SetKnocked(fn func(accountID int64, k Knock, push bool)) { s.knocked = fn }

// heard notes that a browser in the lobby is still there.
func (s *Service) heard(p *Participant) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seen[p.id] = s.now()
}

// there reports whether whoever waits is still there: a caller until their
// call ends, a browser while it asks.
func (s *Service) there(id int64, via string) bool {
	if via == ViaPhone {
		return true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.now().Sub(s.seen[id]) < knockerSilent
}

// lobbyChanged tells the room and the organiser that somebody waits (came)
// or no longer does.
func (s *Service) lobbyChanged(ctx context.Context, m *Meeting, came bool) {
	s.notify(ctx, m, Update{Kind: UpdateLobby})
	s.tellOrganiser(ctx, m, came)
}

func (s *Service) tellOrganiser(ctx context.Context, m *Meeting, came bool) {
	if s.knocked == nil || m.organiserID == 0 {
		return
	}
	k, err := s.knock(ctx, m)
	if err != nil {
		s.log.Warn("the organiser was not told who waits", "meeting", m.ID, "err", err)
		return
	}
	s.knocked(m.organiserID, k, came && len(k.Waiting) > 0 && s.knockPushDue(m.id))
}

// knockPushDue reports whether a meeting may push now, and notes that it does.
func (s *Service) knockPushDue(meetingID int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for id, at := range s.knockPushed {
		if now.Sub(at) >= knockPushEvery {
			delete(s.knockPushed, id)
		}
	}
	for id, at := range s.seen {
		if now.Sub(at) >= knockerSilent {
			delete(s.seen, id)
		}
	}
	if _, ok := s.knockPushed[meetingID]; ok {
		return false
	}
	s.knockPushed[meetingID] = now
	return true
}

// knock reads who waits in a meeting: nobody once somebody who runs it is in it.
func (s *Service) knock(ctx context.Context, m *Meeting) (Knock, error) {
	k := Knock{MeetingID: m.ID, Kind: m.Kind, Title: m.Title, Link: m.Link, Waiting: []Knocker{}}
	var running int
	if err := s.db.QueryRow(ctx, `SELECT COUNT(*) FROM meeting_participants WHERE meeting_id = ? AND session = ? AND state = 'admitted'
		AND role IN ('organiser', 'co_organiser') AND (in_room = 1 OR admitted_at > ?)`,
		m.id, m.session, store.TimeValue(s.now().Add(-organiserComing))).Scan(&running); err != nil || running > 0 {
		return k, err
	}
	list, err := Participants(ctx, s.db, m)
	if err != nil {
		return k, err
	}
	for _, p := range list {
		if p.State == StateWaiting && s.there(p.id, p.Via) {
			k.Waiting = append(k.Waiting, Knocker{ID: p.ID, Name: p.Name, Via: p.Via})
		}
	}
	return k, nil
}

// Knocks lists the viewer's own meetings where people wait and nobody who
// runs the meeting is in it. Who waits is for whoever may let them in.
func (s *Service) Knocks(ctx context.Context, v Viewer) ([]Knock, error) {
	out := []Knock{}
	rows, err := s.db.Query(ctx, `SELECT id FROM meetings WHERE organiser_id = ? AND id IN (
		SELECT p.meeting_id FROM meeting_participants p JOIN meetings m ON m.id = p.meeting_id AND m.session = p.session WHERE p.state = 'waiting')
		ORDER BY id`, v.AccountID)
	if err != nil {
		return nil, fmt.Errorf("read who waits: %w", err)
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, id := range ids {
		m, err := Get(ctx, s.db, id)
		if err != nil {
			return nil, err
		}
		if !v.MayEdit(m) {
			continue
		}
		k, err := s.knock(ctx, m)
		if err != nil {
			return nil, err
		}
		if len(k.Waiting) > 0 {
			out = append(out, k)
		}
	}
	return out, nil
}
