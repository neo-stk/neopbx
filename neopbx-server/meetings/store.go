package meetings

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base32"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"net/mail"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// InviteeInput is an invitee as people give it.
type InviteeInput struct {
	Email string `json:"email"`
	Name  string `json:"name"`
	Role  string `json:"role"`
}

// Input is a meeting as people give it. A nil field keeps the current
// value (or the default on creation).
type Input struct {
	Kind             *string         `json:"kind"`
	Title            *string         `json:"title"`
	Description      *string         `json:"description"`
	Profile          *string         `json:"profile"`
	Lobby            *bool           `json:"lobby"`
	Locked           *bool           `json:"locked"`
	WaitForOrganiser *bool           `json:"wait_for_organiser"`
	AllowGuests      *bool           `json:"allow_guests"`
	HideNames        *bool           `json:"hide_names"`
	Rights           *Rights         `json:"rights"`
	StartsAt         *httpx.Time     `json:"starts_at"`
	EndsAt           *httpx.Time     `json:"ends_at"`
	TimeZone         *string         `json:"time_zone"`
	Passcode         *string         `json:"passcode"`
	Invitees         *[]InviteeInput `json:"invitees"`
	DepartmentID     *string         `json:"department_id"`
}

// apply checks in and puts it onto m. creating says m holds the defaults
// of a new meeting.
func (in Input) apply(m *Meeting, creating bool) error {
	if in.Kind != nil {
		if !creating {
			if *in.Kind != m.Kind {
				return ErrKindInvalid
			}
		} else if *in.Kind != KindScheduled && *in.Kind != KindInstant {
			return ErrKindInvalid
		}
		m.Kind = *in.Kind
	}
	if in.Title != nil {
		m.Title = strings.TrimSpace(*in.Title)
	}
	if m.Title == "" {
		return ErrTitleMissing
	}
	if utf8.RuneCountInString(m.Title) > MaxTitle {
		return ErrTextTooLong
	}
	if in.Description != nil {
		m.Description = strings.TrimSpace(*in.Description)
		if utf8.RuneCountInString(m.Description) > MaxDescription {
			return ErrTextTooLong
		}
	}
	if in.Profile != nil {
		if *in.Profile != ProfileMeeting && *in.Profile != ProfileWebinar {
			return ErrProfileInvalid
		}
		if creating && in.Rights == nil && *in.Profile == ProfileWebinar {
			// A webinar's participants watch and chat unless told otherwise.
			m.Rights = Rights{Chat: true}
		}
		m.Profile = *in.Profile
	}
	setBool(&m.Lobby, in.Lobby)
	setBool(&m.Locked, in.Locked)
	setBool(&m.WaitForOrganiser, in.WaitForOrganiser)
	setBool(&m.AllowGuests, in.AllowGuests)
	setBool(&m.HideNames, in.HideNames)
	if in.Rights != nil {
		m.Rights = *in.Rights
	}
	if in.TimeZone != nil {
		tz := strings.TrimSpace(*in.TimeZone)
		if tz != "" {
			if _, err := time.LoadLocation(tz); err != nil || tz == "Local" {
				return ErrTimeZoneInvalid
			}
		}
		m.TimeZone = tz
	}
	if in.StartsAt != nil {
		m.StartsAt = *in.StartsAt
	}
	if in.EndsAt != nil {
		m.EndsAt = *in.EndsAt
	}
	switch m.Kind {
	case KindScheduled:
		if m.StartsAt.IsZero() || m.EndsAt.IsZero() || !m.EndsAt.After(m.StartsAt.Time) || m.EndsAt.Sub(m.StartsAt.Time) > 31*24*time.Hour {
			return ErrTimesInvalid
		}
	default:
		if (in.StartsAt != nil && !in.StartsAt.IsZero()) || (in.EndsAt != nil && !in.EndsAt.IsZero()) {
			return ErrTimesInvalid
		}
	}
	return nil
}

func setBool(dst *bool, v *bool) {
	if v != nil {
		*dst = *v
	}
}

// CheckPasscode refuses a passcode that is not 4 to 10 digits; "" is no
// passcode.
func CheckPasscode(p string) error {
	if p == "" {
		return nil
	}
	if len(p) < PasscodeMin || len(p) > PasscodeMax {
		return ErrPasscodeInvalid
	}
	for _, r := range p {
		if r < '0' || r > '9' {
			return ErrPasscodeInvalid
		}
	}
	return nil
}

// checkInvitees reads invitees as people give them: a valid address,
// a name of at most MaxName characters, a known role, no address twice.
func checkInvitees(in []InviteeInput) ([]Invitee, error) {
	if len(in) > MaxInvitees {
		return nil, ErrInviteeInvalid
	}
	seen := map[string]bool{}
	out := make([]Invitee, 0, len(in))
	for _, i := range in {
		email := strings.ToLower(strings.TrimSpace(i.Email))
		a, err := mail.ParseAddress(email)
		if err != nil || a.Address != email || seen[email] {
			return nil, ErrInviteeInvalid
		}
		seen[email] = true
		name := strings.TrimSpace(i.Name)
		if utf8.RuneCountInString(name) > MaxName || strings.ContainsAny(name, "\r\n") {
			return nil, ErrInviteeInvalid
		}
		role := i.Role
		if role == "" {
			role = RoleParticipant
		}
		if role != RoleParticipant && role != RoleCoOrganiser {
			return nil, ErrInviteeInvalid
		}
		out = append(out, Invitee{Email: email, Name: name, Role: role})
	}
	return out, nil
}

// newLink is an unguessable id for a meeting's address: 128 random bits
// as 26 lower case letters and digits.
func newLink() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))
}

// newNumber is a random meeting number of NumberDigits digits that does
// not start with 0.
func newNumber() string {
	max := new(big.Int).Exp(big.NewInt(10), big.NewInt(NumberDigits-1), nil)
	n, err := rand.Int(rand.Reader, new(big.Int).Mul(max, big.NewInt(9)))
	if err != nil {
		panic(err)
	}
	return n.Add(n, max).String()
}

// NewPasscode is a random passcode of six digits.
func NewPasscode() string {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		panic(err)
	}
	return fmt.Sprintf("%06d", n.Int64())
}

// newKey is a participant's key and the hash the store keeps of it.
func newKey() (key, hash string) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	key = hex.EncodeToString(b)
	return key, HashKey(key)
}

// HashKey is the store's form of a participant's key.
func HashKey(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

func tv(t httpx.Time) any {
	if t.IsZero() {
		return nil
	}
	return store.TimeValue(t.Time)
}

func idText(id int64) string { return strconv.FormatInt(id, 10) }

func idPtr(v sql.NullInt64) *string {
	if !v.Valid {
		return nil
	}
	s := idText(v.Int64)
	return &s
}

const meetingColumns = `m.id, m.department_id, m.organiser_id, TRIM(COALESCE(a.first_name, '') || ' ' || COALESCE(a.last_name, '')), COALESCE(a.username, ''), m.kind, m.title,
	m.description, m.link, m.number, m.passcode, m.profile, m.lobby, m.locked, m.wait_for_organiser, m.allow_guests, m.hide_names,
	m.allow_audio, m.allow_video, m.allow_screen_share, m.allow_chat, m.starts_at, m.ends_at, m.time_zone, m.session,
	m.live_since, m.ended_at, m.created_at, m.updated_at`

const meetingFrom = ` FROM meetings m LEFT JOIN accounts a ON a.id = m.organiser_id`

func scanMeeting(s interface{ Scan(...any) error }) (*Meeting, error) {
	var m Meeting
	var organiser sql.NullInt64
	var display, username string
	var lobby, locked, wait, guests, hidden, audio, video, screen, chat int64
	err := s.Scan(&m.id, &m.department, &organiser, &display, &username, &m.Kind, &m.Title, &m.Description, &m.Link,
		&m.Number, &m.sealed, &m.Profile, &lobby, &locked, &wait, &guests, &hidden, &audio, &video, &screen, &chat,
		&m.StartsAt, &m.EndsAt, &m.TimeZone, &m.session, &m.LiveSince, &m.EndedAt, &m.CreatedAt, &m.UpdatedAt)
	if err != nil {
		return nil, err
	}
	m.ID, m.DepartmentID = idText(m.id), idText(m.department)
	if organiser.Valid {
		m.organiserID = organiser.Int64
		name := display
		if name == "" {
			name = username
		}
		m.Organiser = &Person{ID: idText(organiser.Int64), Name: name}
	}
	m.Lobby, m.Locked, m.WaitForOrganiser, m.AllowGuests, m.HideNames = lobby != 0, locked != 0, wait != 0, guests != 0, hidden != 0
	m.Rights = Rights{Audio: audio != 0, Video: video != 0, ScreenShare: screen != 0, Chat: chat != 0}
	m.HasPasscode = m.sealed != ""
	m.Invitees = []Invitee{}
	return &m, nil
}

func b2i(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// Get reads one meeting by its id, without permission checks.
func Get(ctx context.Context, q store.Querier, id int64) (*Meeting, error) {
	m, err := scanMeeting(q.QueryRow(ctx, `SELECT `+meetingColumns+meetingFrom+` WHERE m.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read meeting: %w", err)
	}
	return m, nil
}

// ByLink reads one meeting by the id in its address.
func ByLink(ctx context.Context, q store.Querier, link string) (*Meeting, error) {
	if link == "" || len(link) > 64 {
		return nil, ErrNotFound
	}
	m, err := scanMeeting(q.QueryRow(ctx, `SELECT `+meetingColumns+meetingFrom+` WHERE m.link = ?`, link))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read meeting: %w", err)
	}
	return m, nil
}

// ByNumber reads the meeting with a meeting number in a department.
func ByNumber(ctx context.Context, q store.Querier, department int64, number string) (*Meeting, error) {
	m, err := scanMeeting(q.QueryRow(ctx, `SELECT `+meetingColumns+meetingFrom+` WHERE m.number = ? AND m.department_id = ?`, number, department))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read meeting: %w", err)
	}
	return m, nil
}

// Personal reads an account's personal room, ErrNotFound when it has none.
func Personal(ctx context.Context, q store.Querier, accountID int64) (*Meeting, error) {
	m, err := scanMeeting(q.QueryRow(ctx, `SELECT `+meetingColumns+meetingFrom+` WHERE m.organiser_id = ? AND m.kind = 'personal'`, accountID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read meeting: %w", err)
	}
	return m, nil
}

// Filter narrows a list of meetings.
type Filter struct {
	// Mine lists only the meetings the account organises.
	Mine bool
	// Invited lists only the meetings the account is invited to (#939).
	Invited bool
	// Kind is personal, scheduled, instant or "".
	Kind string
	// Search matches the title and the meeting number.
	Search string
	// Upcoming lists scheduled meetings that have not ended, and the
	// others that are not closed.
	Upcoming bool
}

// List lists the meetings an account organises and, unless f.Mine, those
// of the departments the scope reaches, newest first.
func List(ctx context.Context, q store.Querier, accountID int64, scope access.Scope, f Filter, now time.Time, limit, offset int) ([]*Meeting, int, error) {
	cond, args := scope.SQL("m.department_id")
	where := `(m.organiser_id = ? OR ` + cond + `)`
	args = append([]any{accountID}, args...)
	if f.Mine {
		where, args = `m.organiser_id = ?`, []any{accountID}
	}
	if f.Invited {
		where, args = `m.id IN (SELECT meeting_id FROM meeting_invitees WHERE account_id = ?)`, []any{accountID}
	}
	switch f.Kind {
	case "":
	case KindPersonal, KindScheduled, KindInstant:
		where += ` AND m.kind = ?`
		args = append(args, f.Kind)
	default:
		return nil, 0, ErrKindInvalid
	}
	if s := strings.TrimSpace(f.Search); s != "" {
		like := "%" + store.EscapeLike(strings.ToLower(s)) + "%"
		where += ` AND (` + store.LowerFor("m.title", s) + ` LIKE ? ESCAPE '\' OR m.number LIKE ? ESCAPE '\')`
		args = append(args, like, like)
	}
	if f.Upcoming {
		where += ` AND ((m.kind = 'scheduled' AND m.ends_at > ?) OR m.kind = 'personal' OR (m.kind = 'instant' AND m.ended_at IS NULL))`
		args = append(args, store.TimeValue(now))
	}
	var total int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM meetings m WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count meetings: %w", err)
	}
	order := ` ORDER BY CASE m.kind WHEN 'personal' THEN 0 ELSE 1 END, COALESCE(m.starts_at, m.created_at) DESC, m.id DESC`
	if f.Upcoming {
		order = ` ORDER BY CASE m.kind WHEN 'personal' THEN 0 ELSE 1 END, COALESCE(m.starts_at, m.created_at), m.id`
	}
	rows, err := q.Query(ctx, `SELECT `+meetingColumns+meetingFrom+` WHERE `+where+order+` LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list meetings: %w", err)
	}
	defer rows.Close()
	out := []*Meeting{}
	for rows.Next() {
		m, err := scanMeeting(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("read meeting: %w", err)
		}
		out = append(out, m)
	}
	return out, total, rows.Err()
}

// loadInvitees fills m.Invitees.
func loadInvitees(ctx context.Context, q store.Querier, m *Meeting) error {
	rows, err := q.Query(ctx, `SELECT email, name, account_id, role, invited_at FROM meeting_invitees WHERE meeting_id = ? ORDER BY email`, m.id)
	if err != nil {
		return fmt.Errorf("read invitees: %w", err)
	}
	defer rows.Close()
	m.Invitees = []Invitee{}
	for rows.Next() {
		var i Invitee
		var account sql.NullInt64
		if err := rows.Scan(&i.Email, &i.Name, &account, &i.Role, &i.InvitedAt); err != nil {
			return fmt.Errorf("read invitee: %w", err)
		}
		i.AccountID = idPtr(account)
		m.Invitees = append(m.Invitees, i)
	}
	return rows.Err()
}

// insert stores a new meeting with a fresh link and number.
func insert(ctx context.Context, tx *store.Tx, m *Meeting, now time.Time) error {
	var organiser any
	if m.organiserID != 0 {
		organiser = m.organiserID
	}
	for attempt := 0; ; attempt++ {
		m.Link, m.Number = newLink(), newNumber()
		var taken int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM meetings WHERE number = ? OR link = ?`, m.Number, m.Link).Scan(&taken); err != nil {
			return fmt.Errorf("check meeting number: %w", err)
		}
		if taken == 0 {
			break
		}
		if attempt > 20 {
			return errors.New("meetings: no free meeting number")
		}
	}
	id, err := tx.Insert(ctx, `INSERT INTO meetings (department_id, organiser_id, kind, title, description, link, number, passcode,
		profile, lobby, locked, wait_for_organiser, allow_guests, hide_names, allow_audio, allow_video, allow_screen_share, allow_chat,
		starts_at, ends_at, time_zone, session, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?)`,
		m.department, organiser, m.Kind, m.Title, m.Description, m.Link, m.Number, m.sealed, m.Profile, b2i(m.Lobby),
		b2i(m.Locked), b2i(m.WaitForOrganiser), b2i(m.AllowGuests), b2i(m.HideNames), b2i(m.Rights.Audio), b2i(m.Rights.Video),
		b2i(m.Rights.ScreenShare), b2i(m.Rights.Chat), tv(m.StartsAt), tv(m.EndsAt), m.TimeZone, store.TimeValue(now), store.TimeValue(now))
	if err != nil {
		return fmt.Errorf("insert meeting: %w", err)
	}
	m.id, m.ID = id, idText(id)
	return nil
}

// update writes m's settings back.
func update(ctx context.Context, tx *store.Tx, m *Meeting, now time.Time) error {
	_, err := tx.Exec(ctx, `UPDATE meetings SET title = ?, description = ?, passcode = ?, profile = ?, lobby = ?, locked = ?,
		wait_for_organiser = ?, allow_guests = ?, hide_names = ?, allow_audio = ?, allow_video = ?, allow_screen_share = ?, allow_chat = ?,
		starts_at = ?, ends_at = ?, time_zone = ?, department_id = ?, updated_at = ? WHERE id = ?`,
		m.Title, m.Description, m.sealed, m.Profile, b2i(m.Lobby), b2i(m.Locked), b2i(m.WaitForOrganiser), b2i(m.AllowGuests), b2i(m.HideNames),
		b2i(m.Rights.Audio), b2i(m.Rights.Video), b2i(m.Rights.ScreenShare), b2i(m.Rights.Chat), tv(m.StartsAt), tv(m.EndsAt),
		m.TimeZone, m.department, store.TimeValue(now), m.id)
	if err != nil {
		return fmt.Errorf("update meeting: %w", err)
	}
	return nil
}

// saveInvitees replaces the invitees, keeping when each was last invited,
// and links each address to the account with that mail address.
func saveInvitees(ctx context.Context, tx *store.Tx, m *Meeting, list []Invitee) error {
	old := map[string]httpx.Time{}
	if err := loadInvitees(ctx, tx, m); err != nil {
		return err
	}
	for _, i := range m.Invitees {
		old[i.Email] = i.InvitedAt
	}
	if _, err := tx.Exec(ctx, `DELETE FROM meeting_invitees WHERE meeting_id = ?`, m.id); err != nil {
		return fmt.Errorf("replace invitees: %w", err)
	}
	// In multi-company mode an address names only an account of the
	// meeting's company: the answer would otherwise tell an organiser which
	// addresses have accounts in other companies, and an invited
	// co-organiser of another company would join as one.
	multi, err := access.MultiCompany(ctx, tx)
	if err != nil {
		return err
	}
	find := `SELECT id FROM accounts WHERE lower(email) = ? ORDER BY id LIMIT 1`
	if multi {
		find = `SELECT a.id FROM accounts a WHERE lower(a.email) = ?
			AND EXISTS (SELECT 1 FROM memberships ms WHERE ms.account_id = a.id AND ms.department_id = ?) ORDER BY a.id LIMIT 1`
	}
	for _, i := range list {
		var account sql.NullInt64
		args := []any{i.Email}
		if multi {
			args = append(args, m.department)
		}
		err := tx.QueryRow(ctx, find, args...).Scan(&account)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("find invitee account: %w", err)
		}
		var acc any
		if account.Valid {
			acc = account.Int64
		}
		if _, err := tx.Exec(ctx, `INSERT INTO meeting_invitees (meeting_id, email, name, account_id, role, invited_at) VALUES (?, ?, ?, ?, ?, ?)`,
			m.id, i.Email, i.Name, acc, i.Role, tv(old[i.Email])); err != nil {
			return fmt.Errorf("insert invitee: %w", err)
		}
	}
	return loadInvitees(ctx, tx, m)
}

// MarkInvited notes when the invitees got their invitation.
func MarkInvited(ctx context.Context, q store.Querier, meetingID int64, emails []string, now time.Time) error {
	for _, e := range emails {
		if _, err := q.Exec(ctx, `UPDATE meeting_invitees SET invited_at = ? WHERE meeting_id = ? AND email = ?`, store.TimeValue(now), meetingID, e); err != nil {
			return fmt.Errorf("mark invited: %w", err)
		}
	}
	return nil
}

const participantColumns = `id, meeting_id, session, account_id, name, role, state, via, phone_number, hand_raised, in_room, created_at, admitted_at, left_at`

func scanParticipant(s interface{ Scan(...any) error }) (*Participant, error) {
	var p Participant
	var account sql.NullInt64
	var hand, inRoom int64
	if err := s.Scan(&p.id, &p.meetingID, &p.session, &account, &p.Name, &p.Role, &p.State, &p.Via, &p.PhoneNumber, &hand, &inRoom,
		&p.CreatedAt, &p.AdmittedAt, &p.LeftAt); err != nil {
		return nil, err
	}
	p.ID, p.AccountID, p.HandRaised, p.InRoom = idText(p.id), idPtr(account), hand != 0, inRoom != 0
	if account.Valid {
		p.accountID = account.Int64
	}
	return &p, nil
}

// GetParticipant reads one participant of a meeting.
func GetParticipant(ctx context.Context, q store.Querier, meetingID, id int64) (*Participant, error) {
	p, err := scanParticipant(q.QueryRow(ctx, `SELECT `+participantColumns+` FROM meeting_participants WHERE id = ? AND meeting_id = ?`, id, meetingID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrParticipantNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read participant: %w", err)
	}
	return p, nil
}

// ParticipantByKey reads the participant a key belongs to in a meeting's
// current session.
func ParticipantByKey(ctx context.Context, q store.Querier, m *Meeting, key string) (*Participant, error) {
	if len(key) != 64 {
		return nil, ErrKeyInvalid
	}
	p, err := scanParticipant(q.QueryRow(ctx, `SELECT `+participantColumns+` FROM meeting_participants WHERE key_hash = ? AND meeting_id = ? AND session = ?`,
		HashKey(key), m.id, m.session))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrKeyInvalid
	}
	if err != nil {
		return nil, fmt.Errorf("read participant: %w", err)
	}
	return p, nil
}

// Participants lists the participants of a meeting's current session:
// waiting first, then those in the meeting, then the rest, each by name.
func Participants(ctx context.Context, q store.Querier, m *Meeting) ([]*Participant, error) {
	rows, err := q.Query(ctx, `SELECT `+participantColumns+` FROM meeting_participants WHERE meeting_id = ? AND session = ?
		ORDER BY CASE state WHEN 'waiting' THEN 0 WHEN 'admitted' THEN 1 ELSE 2 END, lower(name), id`, m.id, m.session)
	if err != nil {
		return nil, fmt.Errorf("list participants: %w", err)
	}
	defer rows.Close()
	out := []*Participant{}
	for rows.Next() {
		p, err := scanParticipant(rows)
		if err != nil {
			return nil, fmt.Errorf("read participant: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// countAdmitted counts the participants admitted in the current session.
func countAdmitted(ctx context.Context, q store.Querier, m *Meeting) (int, error) {
	var n int
	err := q.QueryRow(ctx, `SELECT COUNT(*) FROM meeting_participants WHERE meeting_id = ? AND session = ? AND state = 'admitted'`, m.id, m.session).Scan(&n)
	return n, err
}

// organiserPresent reports whether an organiser or co-organiser is
// admitted in the current session.
func organiserPresent(ctx context.Context, q store.Querier, m *Meeting) (bool, error) {
	var n int
	err := q.QueryRow(ctx, `SELECT COUNT(*) FROM meeting_participants WHERE meeting_id = ? AND session = ? AND state = 'admitted'
		AND role IN ('organiser', 'co_organiser')`, m.id, m.session).Scan(&n)
	return n > 0, err
}

func insertParticipant(ctx context.Context, q store.Querier, m *Meeting, p *Participant, keyHash string, now time.Time) error {
	var account any
	if p.accountID != 0 {
		account = p.accountID
	}
	p.CreatedAt = httpx.TimeOf(now)
	if p.State == StateAdmitted {
		p.AdmittedAt = p.CreatedAt
	}
	id, err := q.Insert(ctx, `INSERT INTO meeting_participants (meeting_id, session, account_id, name, role, state, via, phone_number, key_hash,
		guest_key, created_at, admitted_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.id, m.session, account, p.Name, p.Role, p.State, p.Via, p.PhoneNumber, keyHash, guestHash(m, p.guestKey), store.TimeValue(now), tv(p.AdmittedAt))
	if err != nil {
		return fmt.Errorf("insert participant: %w", err)
	}
	p.id, p.ID, p.meetingID, p.session = id, idText(id), m.id, m.session
	p.AccountID = nil
	if p.accountID != 0 {
		s := idText(p.accountID)
		p.AccountID = &s
	}
	return nil
}

// setState changes a participant's state.
func setState(ctx context.Context, q store.Querier, p *Participant, state string, now time.Time) error {
	var err error
	switch state {
	case StateAdmitted:
		_, err = q.Exec(ctx, `UPDATE meeting_participants SET state = ?, admitted_at = ? WHERE id = ?`, state, store.TimeValue(now), p.id)
		p.AdmittedAt = httpx.TimeOf(now)
	case StateLeft, StateRemoved, StateDenied:
		_, err = q.Exec(ctx, `UPDATE meeting_participants SET state = ?, left_at = ?, in_room = 0, hand_raised = 0 WHERE id = ?`, state, store.TimeValue(now), p.id)
		p.LeftAt, p.InRoom, p.HandRaised = httpx.TimeOf(now), false, false
	default:
		_, err = q.Exec(ctx, `UPDATE meeting_participants SET state = ? WHERE id = ?`, state, p.id)
	}
	if err != nil {
		return fmt.Errorf("set participant state: %w", err)
	}
	p.State = state
	return nil
}

func setRole(ctx context.Context, q store.Querier, p *Participant, role string) error {
	if _, err := q.Exec(ctx, `UPDATE meeting_participants SET role = ? WHERE id = ?`, role, p.id); err != nil {
		return fmt.Errorf("set participant role: %w", err)
	}
	p.Role = role
	return nil
}

func setHand(ctx context.Context, q store.Querier, p *Participant, raised bool) error {
	if _, err := q.Exec(ctx, `UPDATE meeting_participants SET hand_raised = ? WHERE id = ?`, b2i(raised), p.id); err != nil {
		return fmt.Errorf("set hand: %w", err)
	}
	p.HandRaised = raised
	return nil
}

func setInRoom(ctx context.Context, q store.Querier, meetingID, participantID int64, in bool) error {
	_, err := q.Exec(ctx, `UPDATE meeting_participants SET in_room = ? WHERE id = ? AND meeting_id = ?`, b2i(in), participantID, meetingID)
	return err
}

// startSession marks the meeting live.
func startSession(ctx context.Context, q store.Querier, m *Meeting, now time.Time) error {
	if _, err := q.Exec(ctx, `UPDATE meetings SET live_since = ?, ended_at = NULL WHERE id = ? AND live_since IS NULL`, store.TimeValue(now), m.id); err != nil {
		return fmt.Errorf("start meeting: %w", err)
	}
	m.LiveSince, m.EndedAt = httpx.TimeOf(now), httpx.Time{}
	return nil
}

// endSession closes the current session: everybody leaves, the session
// counts up and the meeting is no longer live.
func endSession(ctx context.Context, q store.Querier, m *Meeting, now time.Time) error {
	if _, err := q.Exec(ctx, `UPDATE meeting_participants SET state = CASE WHEN state = 'waiting' THEN 'denied' ELSE state END, in_room = 0,
		hand_raised = 0, left_at = COALESCE(left_at, ?) WHERE meeting_id = ? AND session = ?`, store.TimeValue(now), m.id, m.session); err != nil {
		return fmt.Errorf("end participants: %w", err)
	}
	if _, err := q.Exec(ctx, `UPDATE meeting_participants SET state = 'left' WHERE meeting_id = ? AND session = ? AND state = 'admitted'`, m.id, m.session); err != nil {
		return fmt.Errorf("end participants: %w", err)
	}
	if _, err := q.Exec(ctx, `DELETE FROM meeting_files WHERE meeting_id = ? AND session = ?`, m.id, m.session); err != nil {
		return fmt.Errorf("end files: %w", err)
	}
	if err := closePolls(ctx, q, `meeting_id = ? AND session = ?`, m.id, m.session); err != nil {
		return err
	}
	for _, table := range talkTables {
		if _, err := q.Exec(ctx, `UPDATE `+table+` SET ended_at = ? WHERE meeting_id = ? AND session = ?`, store.TimeValue(now), m.id, m.session); err != nil {
			return fmt.Errorf("end %s: %w", table, err)
		}
	}
	if _, err := q.Exec(ctx, `DELETE FROM meeting_shown WHERE meeting_id = ?`, m.id); err != nil {
		return fmt.Errorf("end what is shown: %w", err)
	}
	if _, err := q.Exec(ctx, `UPDATE meetings SET live_since = NULL, ended_at = ?, session = session + 1, locked = 0 WHERE id = ?`, store.TimeValue(now), m.id); err != nil {
		return fmt.Errorf("end meeting: %w", err)
	}
	m.LiveSince, m.EndedAt, m.Locked = httpx.Time{}, httpx.TimeOf(now), false
	m.session++
	return nil
}

func insertMessage(ctx context.Context, q store.Querier, m *Meeting, p *Participant, body string, now time.Time) (Message, error) {
	id, err := q.Insert(ctx, `INSERT INTO meeting_messages (meeting_id, session, participant_id, name, body, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		m.id, m.session, p.id, p.Name, body, store.TimeValue(now))
	if err != nil {
		return Message{}, fmt.Errorf("insert message: %w", err)
	}
	pid := p.ID
	return Message{ID: idText(id), ParticipantID: &pid, Name: p.Name, Body: body, CreatedAt: httpx.TimeOf(now)}, nil
}

// Messages lists the chat of the current session after a message id,
// oldest first.
func Messages(ctx context.Context, q store.Querier, m *Meeting, after int64, limit int) ([]Message, error) {
	rows, err := q.Query(ctx, `SELECT x.id, x.participant_id, x.name, x.body, x.created_at, f.id, f.name, f.media_type, f.size_bytes
		FROM meeting_messages x LEFT JOIN meeting_files f ON f.message_id = x.id WHERE x.meeting_id = ? AND x.session = ? AND x.id > ?
		ORDER BY x.id LIMIT ?`, m.id, m.session, after, limit)
	if err != nil {
		return nil, fmt.Errorf("list messages: %w", err)
	}
	defer rows.Close()
	out := []Message{}
	for rows.Next() {
		var msg Message
		var id int64
		var participant sql.NullInt64
		var file, size sql.NullInt64
		var fileName, mediaType sql.NullString
		if err := rows.Scan(&id, &participant, &msg.Name, &msg.Body, &msg.CreatedAt, &file, &fileName, &mediaType, &size); err != nil {
			return nil, fmt.Errorf("read message: %w", err)
		}
		msg.ID, msg.ParticipantID = idText(id), idPtr(participant)
		if file.Valid {
			msg.File = &File{ID: idText(file.Int64), Name: fileName.String, MediaType: mediaType.String, SizeBytes: size.Int64}
		}
		out = append(out, msg)
	}
	return out, rows.Err()
}

const recordingColumns = `id, meeting_id, department_id, egress_id, state, file, size_bytes, duration_ms, started_by, error, started_at, ended_at`

func scanRecording(s interface{ Scan(...any) error }) (*Recording, error) {
	var r Recording
	if err := s.Scan(&r.id, &r.meetingID, &r.department, &r.egressID, &r.State, &r.file, &r.SizeBytes, &r.DurationMs, &r.StartedBy, &r.Error,
		&r.StartedAt, &r.EndedAt); err != nil {
		return nil, err
	}
	r.ID, r.MeetingID = idText(r.id), idText(r.meetingID)
	return &r, nil
}

// Recordings lists a meeting's recordings, newest first.
func Recordings(ctx context.Context, q store.Querier, meetingID int64) ([]*Recording, error) {
	rows, err := q.Query(ctx, `SELECT `+recordingColumns+` FROM meeting_recordings WHERE meeting_id = ? ORDER BY id DESC`, meetingID)
	if err != nil {
		return nil, fmt.Errorf("list recordings: %w", err)
	}
	defer rows.Close()
	out := []*Recording{}
	for rows.Next() {
		r, err := scanRecording(rows)
		if err != nil {
			return nil, fmt.Errorf("read recording: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// GetRecording reads one recording.
func GetRecording(ctx context.Context, q store.Querier, id int64) (*Recording, error) {
	r, err := scanRecording(q.QueryRow(ctx, `SELECT `+recordingColumns+` FROM meeting_recordings WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrRecordingNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read recording: %w", err)
	}
	return r, nil
}

// runningRecordings are the recordings of a meeting that have not ended:
// one, or more only where an older version began several at once.
func runningRecordings(ctx context.Context, q store.Querier, meetingID int64) ([]*Recording, error) {
	return queryRecordings(ctx, q, `meeting_id = ? AND state IN ('starting', 'recording')`, meetingID)
}

// queryRecordings lists the recordings where matches, the oldest first.
func queryRecordings(ctx context.Context, q store.Querier, where string, args ...any) ([]*Recording, error) {
	rows, err := q.Query(ctx, `SELECT `+recordingColumns+` FROM meeting_recordings WHERE `+where+` ORDER BY id`, args...)
	if err != nil {
		return nil, fmt.Errorf("read recordings: %w", err)
	}
	defer rows.Close()
	var out []*Recording
	for rows.Next() {
		r, err := scanRecording(rows)
		if err != nil {
			return nil, fmt.Errorf("read recording: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
