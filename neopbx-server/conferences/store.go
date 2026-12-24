// Package conferences keeps the audio conference rooms in the store and
// gives them to the call engine (engine/conference.go) and the API.
// docs/conferences.md describes the feature.
package conferences

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/refresh"
	"github.com/neodeskapp/neopbx/neopbx-server/pinhash"
)

// Room is a conference room as the API answers it. The PINs are never
// answered, only whether the room has them.
type Room struct {
	ID                    string      `json:"id"`
	DepartmentID          string      `json:"department_id"`
	Number                string      `json:"number"`
	Name                  string      `json:"name"`
	HasParticipantPIN     bool        `json:"has_participant_pin"`
	HasModeratorPIN       bool        `json:"has_moderator_pin"`
	MaxParticipants       int         `json:"max_participants"`
	WaitForModerator      bool        `json:"wait_for_moderator"`
	EndWithModerator      bool        `json:"end_with_moderator"`
	MuteOnJoin            bool        `json:"mute_on_join"`
	Announce              string      `json:"announce"`
	MusicWhenAlone        bool        `json:"music_when_alone"`
	DTMFPassthrough       bool        `json:"dtmf_passthrough"`
	OpensAt               *httpx.Time `json:"opens_at"`
	ClosesAt              *httpx.Time `json:"closes_at"`
	ModeratorExtensionIDs []string    `json:"moderator_extension_ids"`
	// CallList are the people the room calls when it opens, with the rights
	// of CallOutExtensionID's person ("" without a list or an extension).
	CallList           []CallListEntry `json:"call_list"`
	CallOutExtensionID string          `json:"call_out_extension_id"`
	// CallOutProblem is why the list, or a part of it, was not called when
	// the room opened: too_late, account, permission, extension or limit;
	// "" when it was called or the opening is still to come.
	CallOutProblem string `json:"call_out_problem"`
	// Participants is how many people are in the room now; Locked says a
	// moderator locked it.
	Participants int        `json:"participants"`
	Locked       bool       `json:"locked"`
	CreatedAt    httpx.Time `json:"created_at"`
	UpdatedAt    httpx.Time `json:"updated_at"`

	participantPIN, moderatorPIN string
	callOutAccount               int64
	// calledOutFor is the opening time the list was called for last.
	calledOutFor *httpx.Time
}

// Input is what a create or update may set; nil keeps what the room has.
// An empty PIN removes it.
type Input struct {
	DepartmentID          *string          `json:"department_id"`
	Number                *string          `json:"number"`
	Name                  *string          `json:"name"`
	ParticipantPIN        *string          `json:"participant_pin"`
	ModeratorPIN          *string          `json:"moderator_pin"`
	MaxParticipants       *int             `json:"max_participants"`
	WaitForModerator      *bool            `json:"wait_for_moderator"`
	EndWithModerator      *bool            `json:"end_with_moderator"`
	MuteOnJoin            *bool            `json:"mute_on_join"`
	Announce              *string          `json:"announce"`
	MusicWhenAlone        *bool            `json:"music_when_alone"`
	DTMFPassthrough       *bool            `json:"dtmf_passthrough"`
	OpensAt               *string          `json:"opens_at"`
	ClosesAt              *string          `json:"closes_at"`
	ModeratorExtensionIDs *[]string        `json:"moderator_extension_ids"`
	CallList              *[]CallListEntry `json:"call_list"`
}

// Limits.
const (
	MaxParticipantsLimit = 200
	MaxModerators        = 50
)

func problem(status int, code string) error { return &calling.Problem{Status: status, Code: code} }

// The refusals of the package. Each code has the text api_errors.<code>.
var (
	ErrRoomNotFound      = problem(http.StatusNotFound, "conference_room_not_found")
	ErrPINInvalid        = problem(http.StatusBadRequest, "pin_invalid")
	ErrPINSimple         = problem(http.StatusBadRequest, "pin_too_simple")
	ErrPINsEqual         = problem(http.StatusBadRequest, "conference_pins_equal")
	ErrSizeInvalid       = problem(http.StatusBadRequest, "conference_size_invalid")
	ErrAnnounceInvalid   = problem(http.StatusBadRequest, "conference_announce_invalid")
	ErrScheduleInvalid   = problem(http.StatusBadRequest, "conference_schedule_invalid")
	ErrModeratorInvalid  = problem(http.StatusBadRequest, "conference_moderator_invalid")
	ErrNobodyInRoom      = problem(http.StatusConflict, "conference_empty")
	ErrParticipantGone   = problem(http.StatusNotFound, "conference_participant_not_found")
	ErrRoomFull          = problem(http.StatusConflict, "conference_full")
	ErrNoDeviceToInvite  = problem(http.StatusConflict, "conference_no_device")
	ErrSecretUnavailable = errors.New("conferences: no server secret to hash PINs with")
)

// Refusals lists the refusals above that the API answers.
var Refusals = []error{ErrRoomNotFound, ErrPINInvalid, ErrPINSimple, ErrPINsEqual, ErrSizeInvalid, ErrAnnounceInvalid,
	ErrScheduleInvalid, ErrModeratorInvalid, ErrNobodyInRoom, ErrParticipantGone, ErrRoomFull, ErrNoDeviceToInvite}

// Store reads and writes the rooms and keeps what the engine asks for in
// memory until the next write.
type Store struct {
	calls *calling.Store
	db    *store.DB
	now   func() time.Time

	mu     sync.Mutex
	hasher *pinhash.Hasher
	// cache is read again in the background after each change
	// (KeepCurrent), so the engine never waits for the database.
	cache *refresh.Cache[snapshot]
}

// snapshot is what the engine needs: the rooms by id and the server's limit
// of people in any room.
type snapshot struct {
	rooms   map[string]Room
	maxSize int
}

// storeKey is the key of this part's store in calling.Store.Shared.
type storeKey struct{}

// For returns the conference store of a calling store: the same one for
// the routes and the engine.
func For(c *calling.Store) *Store {
	return c.Shared(storeKey{}, func() any {
		s := &Store{calls: c, db: c.DB(), now: time.Now}
		s.cache = refresh.New("conferences", s.read)
		c.OnChange(s.Invalidate)
		return s
	}).(*Store)
}

// UseSecret sets the server secret the PINs are hashed with
// (package pinhash).
func (s *Store) UseSecret(secret string) error {
	h, err := pinhash.New(secret)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.hasher = h
	s.mu.Unlock()
	return nil
}

func (s *Store) pins() (*pinhash.Hasher, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.hasher == nil {
		return nil, ErrSecretUnavailable
	}
	return s.hasher, nil
}

// Invalidate says the tables changed: KeepCurrent reads them again in the
// background, or without it the next question does.
func (s *Store) Invalidate() { s.cache.Invalidate() }

// KeepCurrent keeps the engine's reading current until ctx ends; the server
// runs it as a job.
func (s *Store) KeepCurrent(ctx context.Context) { s.cache.Run(ctx) }

// Behind is since when the engine's reading lacks a change, and why.
func (s *Store) Behind() (since time.Time, err error) { return s.cache.Behind() }

// Changed says a write was committed.
func (s *Store) Changed() { s.calls.Changed() }

func idText(id int64) string { return strconv.FormatInt(id, 10) }

func parseID(v string) (int64, bool) {
	id, err := strconv.ParseInt(v, 10, 64)
	return id, err == nil && id > 0
}

func pinScope(roomID string, moderator bool) string {
	if moderator {
		return "room-moderator:" + roomID
	}
	return "room:" + roomID
}

const roomColumns = `r.id, r.department_id, r.number, r.name, r.participant_pin, r.moderator_pin, r.max_participants,
	r.wait_for_moderator, r.end_with_moderator, r.mute_on_join, r.announce, r.music_when_alone, r.dtmf_passthrough,
	r.opens_at, r.closes_at, r.created_at, r.updated_at, r.call_out_account_id, r.call_out_extension_id, r.called_out_for,
	r.call_out_problem`

func scanRoom(row interface{ Scan(...any) error }) (Room, error) {
	var x Room
	var id, dept int64
	var wait, end, mute, music, dtmf int
	var opens, closes *httpx.Time
	var account, ext sql.NullInt64
	err := row.Scan(&id, &dept, &x.Number, &x.Name, &x.participantPIN, &x.moderatorPIN, &x.MaxParticipants,
		&wait, &end, &mute, &x.Announce, &music, &dtmf, &opens, &closes, &x.CreatedAt, &x.UpdatedAt, &account, &ext, &x.calledOutFor,
		&x.CallOutProblem)
	if x.calledOutFor == nil || !sameTime(x.calledOutFor, opens) {
		// Of an opening before
		x.CallOutProblem = ""
	}
	x.CallList, x.callOutAccount = []CallListEntry{}, account.Int64
	if ext.Valid {
		x.CallOutExtensionID = idText(ext.Int64)
	}
	x.ID, x.DepartmentID = idText(id), idText(dept)
	x.WaitForModerator, x.EndWithModerator, x.MuteOnJoin = wait == 1, end == 1, mute == 1
	x.MusicWhenAlone, x.DTMFPassthrough = music == 1, dtmf == 1
	x.OpensAt, x.ClosesAt = opens, closes
	x.HasParticipantPIN, x.HasModeratorPIN = x.participantPIN != "", x.moderatorPIN != ""
	x.ModeratorExtensionIDs = []string{}
	return x, err
}

// moderators fills the rooms' moderator and call lists.
func moderators(ctx context.Context, q store.Querier, rooms []Room) error {
	if len(rooms) == 0 {
		return nil
	}
	index := map[string]*Room{}
	for i := range rooms {
		index[rooms[i].ID] = &rooms[i]
	}
	rows, err := q.Query(ctx, `SELECT room_id, extension_id FROM conference_moderators ORDER BY room_id, extension_id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var room, ext int64
		if err := rows.Scan(&room, &ext); err != nil {
			return err
		}
		if r := index[idText(room)]; r != nil {
			r.ModeratorExtensionIDs = append(r.ModeratorExtensionIDs, idText(ext))
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	return callLists(ctx, q, index)
}

// List lists the rooms in scope by number.
func List(ctx context.Context, q store.Querier, scope access.Scope, limit, offset int) ([]Room, int, error) {
	cond, args := scope.SQL("r.department_id")
	var total int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM conference_rooms r WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count rooms: %w", err)
	}
	rows, err := q.Query(ctx, `SELECT `+roomColumns+` FROM conference_rooms r WHERE `+cond+
		` ORDER BY length(r.number), r.number LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list rooms: %w", err)
	}
	out := []Room{}
	for rows.Next() {
		x, err := scanRoom(rows)
		if err != nil {
			rows.Close()
			return nil, 0, err
		}
		out = append(out, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return out, total, moderators(ctx, q, out)
}

// Moderated reads a page of the rooms the extension moderates, by number.
// In multi-company mode a room of another company is none of them
// (docs/people.md).
func Moderated(ctx context.Context, q store.Querier, extension int64, limit, offset int) ([]Room, int, error) {
	from := ` FROM conference_rooms r JOIN conference_moderators m ON m.room_id = r.id
		WHERE m.extension_id = ? AND ` + access.ExtensionInCompanySQL("m.extension_id", "r.department_id")
	var total int
	if err := q.QueryRow(ctx, `SELECT COUNT(*)`+from, extension).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count moderated rooms: %w", err)
	}
	rows, err := q.Query(ctx, `SELECT `+roomColumns+from+` ORDER BY length(r.number), r.number LIMIT ? OFFSET ?`, extension, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list moderated rooms: %w", err)
	}
	defer rows.Close()
	out := []Room{}
	for rows.Next() {
		x, err := scanRoom(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, x)
	}
	return out, total, rows.Err()
}

// Get reads one room.
func Get(ctx context.Context, q store.Querier, id int64) (Room, error) {
	x, err := scanRoom(q.QueryRow(ctx, `SELECT `+roomColumns+` FROM conference_rooms r WHERE r.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return x, ErrRoomNotFound
	}
	if err != nil {
		return x, err
	}
	list := []Room{x}
	err = moderators(ctx, q, list)
	return list[0], err
}

// NewRoom is a room with the defaults, for a create.
func NewRoom() Room {
	return Room{MaxParticipants: engine.DefaultConferenceSize, Announce: engine.AnnounceTones, MusicWhenAlone: true, ModeratorExtensionIDs: []string{}, CallList: []CallListEntry{}}
}

// pinChange is a PIN a write sets: nil keeps it, "" removes it.
type pinChange struct{ participant, moderator *string }

// Apply puts an input onto a room and returns the PIN changes, which the
// store hashes when it saves.
func Apply(x *Room, in Input) (pinChange, error) {
	if in.DepartmentID != nil {
		x.DepartmentID = *in.DepartmentID
	}
	if in.Number != nil {
		x.Number = *in.Number
	}
	if in.Name != nil {
		x.Name = *in.Name
	}
	if in.MaxParticipants != nil {
		x.MaxParticipants = *in.MaxParticipants
	}
	if in.WaitForModerator != nil {
		x.WaitForModerator = *in.WaitForModerator
	}
	if in.EndWithModerator != nil {
		x.EndWithModerator = *in.EndWithModerator
	}
	if in.MuteOnJoin != nil {
		x.MuteOnJoin = *in.MuteOnJoin
	}
	if in.Announce != nil {
		x.Announce = *in.Announce
	}
	if in.MusicWhenAlone != nil {
		x.MusicWhenAlone = *in.MusicWhenAlone
	}
	if in.DTMFPassthrough != nil {
		x.DTMFPassthrough = *in.DTMFPassthrough
	}
	for _, f := range []struct {
		in  *string
		out **httpx.Time
	}{{in.OpensAt, &x.OpensAt}, {in.ClosesAt, &x.ClosesAt}} {
		if f.in == nil {
			continue
		}
		if *f.in == "" {
			*f.out = nil
			continue
		}
		t, err := time.Parse(time.RFC3339, *f.in)
		if err != nil {
			return pinChange{}, ErrScheduleInvalid
		}
		v := httpx.TimeOf(t)
		*f.out = &v
	}
	if in.ModeratorExtensionIDs != nil {
		x.ModeratorExtensionIDs = append([]string{}, *in.ModeratorExtensionIDs...)
	}
	if in.CallList != nil {
		x.CallList = append([]CallListEntry{}, *in.CallList...)
		for i := range x.CallList {
			// As it is stored, so Plan sees whether the list changed
			e := &x.CallList[i]
			e.Number, e.Name = strings.TrimSpace(e.Number), strings.TrimSpace(e.Name)
			if e.ExtensionID != "" {
				e.Name = ""
			}
			if e.Role == "" {
				e.Role = string(engine.ConferenceParticipant)
			}
		}
	}
	for _, p := range []*string{in.ParticipantPIN, in.ModeratorPIN} {
		if p == nil || *p == "" {
			continue
		}
		switch err := pinhash.Check(*p); {
		case errors.Is(err, pinhash.ErrSimple):
			return pinChange{}, ErrPINSimple
		case err != nil:
			return pinChange{}, ErrPINInvalid
		}
	}
	if in.ParticipantPIN != nil && in.ModeratorPIN != nil && *in.ParticipantPIN != "" && *in.ParticipantPIN == *in.ModeratorPIN {
		return pinChange{}, ErrPINsEqual
	}
	return pinChange{participant: in.ParticipantPIN, moderator: in.ModeratorPIN}, nil
}

// check checks every field of a room.
func check(ctx context.Context, q store.Querier, x Room, dept int64) error {
	if err := calling.CheckRecordName(x.Name); err != nil {
		return err
	}
	if _, found, err := access.GetDepartment(ctx, q, dept); err != nil {
		return err
	} else if !found {
		return calling.ErrDepartmentInvalid
	}
	if err := calling.CheckInternalNumber(ctx, q, x.Number, dept); err != nil {
		return err
	}
	if x.MaxParticipants < 2 || x.MaxParticipants > MaxParticipantsLimit {
		return ErrSizeInvalid
	}
	switch x.Announce {
	case engine.AnnounceTones, engine.AnnounceNames, engine.AnnounceNone:
	default:
		return ErrAnnounceInvalid
	}
	if x.OpensAt != nil && x.ClosesAt != nil && !x.ClosesAt.Time.After(x.OpensAt.Time) {
		return ErrScheduleInvalid
	}
	if len(x.ModeratorExtensionIDs) > MaxModerators {
		return ErrModeratorInvalid
	}
	multi, err := access.MultiCompany(ctx, q)
	if err != nil {
		return err
	}
	seen := map[int64]bool{}
	for _, v := range x.ModeratorExtensionIDs {
		id, ok := parseID(v)
		if !ok || seen[id] {
			return ErrModeratorInvalid
		}
		seen[id] = true
		ext, err := calling.GetExtension(ctx, q, id)
		if errors.Is(err, calling.ErrExtensionNotFound) {
			return ErrModeratorInvalid
		}
		if err != nil {
			return err
		}
		if multi && ext.DepartmentID != dept {
			return ErrModeratorInvalid
		}
	}
	return checkCallList(ctx, q, x, dept, multi)
}

// checkSize refuses a room larger than the server allows. One that was
// that large before the limit was set may keep its size: the engine lets
// no more people in than the limit.
func checkSize(ctx context.Context, q store.Querier, size, before int) error {
	set, err := GetSettings(ctx, q)
	if err != nil {
		return err
	}
	if size > set.MaxParticipants && size > before {
		return ErrSizeLimited
	}
	return nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func accountArg(id int64) any {
	if id <= 0 {
		return nil
	}
	return id
}

func timeArg(t *httpx.Time) any {
	if t == nil {
		return nil
	}
	return store.TimeValue(t.Time)
}

// hashPINs applies the PIN changes of a write to the room's stored forms.
func (s *Store) hashPINs(x *Room, pc pinChange) error {
	if pc.participant == nil && pc.moderator == nil {
		return nil
	}
	h, err := s.pins()
	if err != nil {
		return err
	}
	if pc.participant != nil {
		x.participantPIN = ""
		if *pc.participant != "" {
			x.participantPIN = h.Hash(pinScope(x.ID, false), *pc.participant)
		}
	}
	if pc.moderator != nil {
		x.moderatorPIN = ""
		if *pc.moderator != "" {
			x.moderatorPIN = h.Hash(pinScope(x.ID, true), *pc.moderator)
		}
	}
	x.HasParticipantPIN, x.HasModeratorPIN = x.participantPIN != "", x.moderatorPIN != ""
	return nil
}

// Create adds a room and takes its number.
func (s *Store) Create(ctx context.Context, tx *store.Tx, x Room, pc pinChange) (int64, error) {
	dept, ok := parseID(x.DepartmentID)
	if !ok {
		return 0, calling.ErrDepartmentInvalid
	}
	if err := check(ctx, tx, x, dept); err != nil {
		return 0, err
	}
	if err := checkSize(ctx, tx, x.MaxParticipants, 0); err != nil {
		return 0, err
	}
	if _, taken, err := calling.Lookup(ctx, tx, x.Number); err != nil {
		return 0, err
	} else if taken {
		return 0, calling.ErrNumberTaken
	}
	now := s.now()
	id, err := tx.Insert(ctx, `INSERT INTO conference_rooms (department_id, number, name, max_participants, wait_for_moderator,
		end_with_moderator, mute_on_join, announce, music_when_alone, dtmf_passthrough, opens_at, closes_at, created_at, updated_at,
		call_out_account_id, call_out_extension_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		dept, x.Number, x.Name, x.MaxParticipants, boolInt(x.WaitForModerator), boolInt(x.EndWithModerator), boolInt(x.MuteOnJoin),
		x.Announce, boolInt(x.MusicWhenAlone), boolInt(x.DTMFPassthrough), timeArg(x.OpensAt), timeArg(x.ClosesAt),
		store.TimeValue(now), store.TimeValue(now), accountArg(x.callOutAccount), nullable(x.CallOutExtensionID))
	if err != nil {
		return 0, err
	}
	x.ID = idText(id)
	if err := s.savePINs(ctx, tx, &x, pc); err != nil {
		return 0, err
	}
	if err := saveModerators(ctx, tx, id, x.ModeratorExtensionIDs); err != nil {
		return 0, err
	}
	if err := saveCallList(ctx, tx, id, x.CallList); err != nil {
		return 0, err
	}
	if err := calling.Reserve(ctx, tx, x.Number, calling.KindConferenceRoom, id, dept, s.now); err != nil {
		return 0, err
	}
	return id, nil
}

func (s *Store) savePINs(ctx context.Context, tx *store.Tx, x *Room, pc pinChange) error {
	if err := s.hashPINs(x, pc); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE conference_rooms SET participant_pin = ?, moderator_pin = ? WHERE id = ?`, x.participantPIN, x.moderatorPIN, x.ID)
	return err
}

func saveModerators(ctx context.Context, tx *store.Tx, room int64, ids []string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM conference_moderators WHERE room_id = ?`, room); err != nil {
		return err
	}
	for _, v := range ids {
		id, _ := parseID(v)
		if _, err := tx.Exec(ctx, `INSERT INTO conference_moderators (room_id, extension_id) VALUES (?, ?)`, room, id); err != nil {
			return err
		}
	}
	return nil
}

// Update saves a room and moves its number with it.
func (s *Store) Update(ctx context.Context, tx *store.Tx, x Room, pc pinChange) error {
	id, ok := parseID(x.ID)
	if !ok {
		return ErrRoomNotFound
	}
	dept, ok := parseID(x.DepartmentID)
	if !ok {
		return calling.ErrDepartmentInvalid
	}
	if err := check(ctx, tx, x, dept); err != nil {
		return err
	}
	var size int
	if err := tx.QueryRow(ctx, `SELECT max_participants FROM conference_rooms WHERE id = ?`, id).Scan(&size); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err := checkSize(ctx, tx, x.MaxParticipants, size); err != nil {
		return err
	}
	if err := calling.Move(ctx, tx, calling.KindConferenceRoom, id, x.Number, dept); err != nil {
		return err
	}
	res, err := tx.Exec(ctx, `UPDATE conference_rooms SET department_id = ?, number = ?, name = ?, max_participants = ?,
		wait_for_moderator = ?, end_with_moderator = ?, mute_on_join = ?, announce = ?, music_when_alone = ?, dtmf_passthrough = ?,
		opens_at = ?, closes_at = ?, updated_at = ?, call_out_account_id = ?, call_out_extension_id = ? WHERE id = ?`,
		dept, x.Number, x.Name, x.MaxParticipants, boolInt(x.WaitForModerator), boolInt(x.EndWithModerator), boolInt(x.MuteOnJoin),
		x.Announce, boolInt(x.MusicWhenAlone), boolInt(x.DTMFPassthrough), timeArg(x.OpensAt), timeArg(x.ClosesAt),
		store.TimeValue(s.now()), accountArg(x.callOutAccount), nullable(x.CallOutExtensionID), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrRoomNotFound
	}
	// The room's recording rules belong to its department, as the room does
	if _, err := tx.Exec(ctx, `UPDATE recording_rules SET department_id = ? WHERE conference_room_id = ?`, dept, id); err != nil {
		return err
	}
	if err := saveCallList(ctx, tx, id, x.CallList); err != nil {
		return err
	}
	if err := s.savePINs(ctx, tx, &x, pc); err != nil {
		return err
	}
	return saveModerators(ctx, tx, id, x.ModeratorExtensionIDs)
}

// Delete removes a room, frees its number and lets go of the references
// to it (DIDs, rules).
func (s *Store) Delete(ctx context.Context, tx *store.Tx, id int64) (calling.Released, error) {
	rel, err := calling.ReleaseDestination(ctx, tx, calling.Destination{Kind: calling.KindConferenceRoom, ID: idText(id)})
	if err != nil {
		return rel, err
	}
	res, err := tx.Exec(ctx, `DELETE FROM conference_rooms WHERE id = ?`, id)
	if err != nil {
		return rel, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return rel, ErrRoomNotFound
	}
	return rel, calling.Release(ctx, tx, calling.KindConferenceRoom, id)
}

// load is the rooms for the engine, from memory.
func (s *Store) load(ctx context.Context) (map[string]Room, error) {
	snap, err := s.cache.Get(ctx)
	return snap.rooms, err
}

func (s *Store) read(ctx context.Context) (snapshot, error) {
	list, _, err := List(ctx, s.db, access.Scope{All: true}, 1_000_000, 0)
	if err != nil {
		return snapshot{}, err
	}
	set, err := GetSettings(ctx, s.db)
	if err != nil {
		return snapshot{}, err
	}
	m := make(map[string]Room, len(list))
	for _, r := range list {
		m[r.ID] = r
	}
	return snapshot{rooms: m, maxSize: set.MaxParticipants}, nil
}

// sizeLimit is the server's limit of people in a room.
func (snap snapshot) sizeLimit() int {
	if snap.maxSize <= 0 {
		return MaxParticipantsLimit
	}
	return snap.maxSize
}

// ConferenceRoom gives the engine a room (engine.ConferenceSource).
func (s *Store) ConferenceRoom(ctx context.Context, id string) (engine.ConferenceRoom, bool, error) {
	snap, err := s.cache.Get(ctx)
	if err != nil {
		return engine.ConferenceRoom{}, false, err
	}
	r, ok := snap.rooms[id]
	if !ok {
		return engine.ConferenceRoom{}, false, nil
	}
	out := engine.ConferenceRoom{
		ID: r.ID, Number: r.Number, Name: r.Name, DepartmentID: r.DepartmentID, MaxParticipants: min(r.MaxParticipants, snap.sizeLimit()),
		AskPIN: r.participantPIN != "" || r.moderatorPIN != "", WaitForModerator: r.WaitForModerator, EndWithModerator: r.EndWithModerator,
		MuteOnJoin: r.MuteOnJoin, Announce: r.Announce, MusicWhenAlone: r.MusicWhenAlone, DTMFPassthrough: r.DTMFPassthrough,
		Moderators: slices.Clone(r.ModeratorExtensionIDs),
	}
	if r.OpensAt != nil {
		out.Opens = r.OpensAt.Time
	}
	if r.ClosesAt != nil {
		out.Closes = r.ClosesAt.Time
	}
	return out, true, nil
}

// CheckPIN says which role a PIN gives in a room (engine.ConferenceSource).
func (s *Store) CheckPIN(roomID, pin string) engine.ConferenceRole {
	rooms, err := s.load(context.Background())
	if err != nil {
		return ""
	}
	r, ok := rooms[roomID]
	if !ok {
		return ""
	}
	h, err := s.pins()
	if err != nil {
		return ""
	}
	switch {
	case h.Match(pinScope(roomID, true), pin, r.moderatorPIN):
		return engine.ConferenceModerator
	case r.participantPIN == "" && pin == "":
		return engine.ConferenceParticipant
	case h.Match(pinScope(roomID, false), pin, r.participantPIN):
		return engine.ConferenceParticipant
	}
	return ""
}
