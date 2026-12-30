package meetings

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Somebody who waits in the lobby waits for a person: while nobody who runs
// the meeting is in it, its organiser hears of them in the console and the
// web caller, and in browsers without an open tab (MEET-04).

// Knock is a meeting where people wait to be let in and nobody who runs it
// is there. With nobody waiting it takes the notice back.
type Knock struct {
	MeetingID string `json:"meeting_id"`
	Kind      string `json:"kind"`
	Title     string `json:"title"`
	Link      string `json:"link"`
	// Waiting are the first of those who wait, Count is how many do.
	Waiting []Knocker `json:"waiting"`
	Count   int       `json:"count"`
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
	// knockTellEvery is how often a meeting tells its room and its organiser
	// at most that the lobby changed.
	knockTellEvery = time.Second
	// knockersNamed is how many of those who wait a Knock names.
	knockersNamed = 5
	// maxWaiting is how many can wait at one meeting.
	maxWaiting = 100
	// knockLook is how often RunKnocks looks at the meetings where people wait.
	knockLook = 5 * time.Second
)

// lobbyNews is what a meeting last told of its lobby.
type lobbyNews struct {
	at time.Time
	// due: more happened since, and is told once knockTellEvery is over. came:
	// somebody came among it.
	due, came bool
}

// SetKnocked gives the service who tells an organiser of a knock: push says
// that their browsers without an open tab and their phones hear of it too,
// with nobody waiting that the phones take their notice back. It must not block.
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
// or no longer does: at once, and what follows within knockTellEvery together.
func (s *Service) lobbyChanged(ctx context.Context, m *Meeting, came bool) {
	s.mu.Lock()
	now := s.now()
	for id, n := range s.lobbies {
		if !n.due && now.Sub(n.at) >= knockTellEvery {
			delete(s.lobbies, id)
		}
	}
	n := s.lobbies[m.id]
	if n != nil {
		n.came = n.came || came
		wait := !n.due
		n.due = true
		s.mu.Unlock()
		if wait {
			s.later(knockTellEvery-now.Sub(n.at), func() { s.tellLobby(m.id) })
		}
		return
	}
	s.lobbies[m.id] = &lobbyNews{at: now}
	s.mu.Unlock()
	s.notify(ctx, m, Update{Kind: UpdateLobby})
	s.tellOrganiser(ctx, m, came)
}

// tellLobby tells what came together since the last time.
func (s *Service) tellLobby(meeting int64) {
	s.mu.Lock()
	n := s.lobbies[meeting]
	if n == nil {
		s.mu.Unlock()
		return
	}
	came := n.came
	*n = lobbyNews{at: s.now()}
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	m, err := Get(ctx, s.db, meeting)
	if errors.Is(err, ErrNotFound) {
		return // deleted meanwhile
	}
	if err == nil {
		s.notify(ctx, m, Update{Kind: UpdateLobby})
		err = s.tryOrganiser(ctx, m, came)
	}
	if err == nil {
		return
	}
	s.log.Warn("a meeting's lobby could not be read; it is tried again", "meeting", meeting, "err", err)
	s.lobbyDue(meeting, came)
}

// lobbyDue has what was not told go with the next time.
func (s *Service) lobbyDue(meeting int64, came bool) {
	s.mu.Lock()
	n := s.lobbies[meeting]
	if n == nil {
		n = &lobbyNews{at: s.now()}
		s.lobbies[meeting] = n
	}
	wait := !n.due
	n.due, n.came = true, n.came || came
	s.mu.Unlock()
	if wait {
		s.later(knockTellEvery, func() { s.tellLobby(meeting) })
	}
}

// tellOrganiser says who waits, now or, when that could not be read, in a moment.
func (s *Service) tellOrganiser(ctx context.Context, m *Meeting, came bool) {
	if err := s.tryOrganiser(ctx, m, came); err != nil {
		s.log.Warn("the organiser was not told who waits; it is tried again", "meeting", m.ID, "err", err)
		s.lobbyDue(m.id, came)
	}
}

func (s *Service) tryOrganiser(ctx context.Context, m *Meeting, came bool) error {
	if s.knocked == nil || m.organiserID == 0 {
		return nil
	}
	k, err := s.knock(ctx, m)
	if err != nil {
		return err
	}
	s.knocked(m.organiserID, k, s.knockPush(m.id, k.Count > 0, came))
	return nil
}

// knockPush reports whether a meeting pushes now: when somebody came to wait,
// and once more when nobody waits any longer. A push held back because the
// last one was less than a minute ago follows from RunKnocks.
func (s *Service) knockPush(meetingID int64, waiting, came bool) bool {
	s.mu.Lock()
	told, watched := s.knockTold[meetingID]
	if !waiting {
		delete(s.knockTold, meetingID)
	}
	s.mu.Unlock()
	if !waiting {
		return told
	}
	if !came && (!watched || told) {
		return false
	}
	due := s.knockPushDue(meetingID)
	s.mu.Lock()
	s.knockTold[meetingID] = told || due
	s.mu.Unlock()
	return due
}

// RunKnocks looks after the meetings where people wait: a browser that broke
// off says nothing, and a push may have been held back.
func (s *Service) RunKnocks(ctx context.Context) {
	ticker := time.NewTicker(knockLook)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.lookAtKnocks(ctx)
		}
	}
}

func (s *Service) lookAtKnocks(ctx context.Context) {
	s.mu.Lock()
	ids := slices.Collect(maps.Keys(s.knockTold))
	s.mu.Unlock()
	for _, id := range ids {
		m, err := Get(ctx, s.db, id)
		if errors.Is(err, ErrNotFound) {
			s.mu.Lock()
			delete(s.knockTold, id)
			s.mu.Unlock()
		}
		if err != nil {
			continue
		}
		k, err := s.knock(ctx, m)
		if err != nil || s.knocked == nil {
			continue
		}
		if s.knockPush(id, k.Count > 0, false) {
			s.knocked(m.organiserID, k, true)
		}
	}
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
	list, err := s.atTheDoor(ctx, s.db, m)
	if err != nil {
		return k, err
	}
	k.Count = len(list)
	k.Waiting = append(k.Waiting, list[:min(len(list), knockersNamed)]...)
	return k, nil
}

// atTheDoor are those who wait to be let in and are still there, who came first
// ahead.
func (s *Service) atTheDoor(ctx context.Context, q store.Querier, m *Meeting) ([]Knocker, error) {
	rows, err := q.Query(ctx, `SELECT id, name, via FROM meeting_participants WHERE meeting_id = ? AND session = ? AND state = 'waiting' ORDER BY id`, m.id, m.session)
	if err != nil {
		return nil, fmt.Errorf("read who waits: %w", err)
	}
	defer rows.Close()
	var out []Knocker
	for rows.Next() {
		var id int64
		var k Knocker
		if err := rows.Scan(&id, &k.Name, &k.Via); err != nil {
			return nil, err
		}
		if k.ID = idText(id); s.there(id, k.Via) {
			out = append(out, k)
		}
	}
	return out, rows.Err()
}

// mayWait reports whether one more can wait at the meeting.
func (s *Service) mayWait(ctx context.Context, q store.Querier, m *Meeting) error {
	list, err := s.atTheDoor(ctx, q, m)
	if err == nil && len(list) >= maxWaiting {
		err = ErrLobbyFull
	}
	return err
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
