package meetings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/meetingsfence"
)

// TokenTTL is how long a token for the SFU works. A browser needs it only
// to connect; LiveKit hands a connected browser fresh tokens itself.
const TokenTTL = 2 * time.Minute

// The settings of meetings people change (server_config).
const (
	ConfigMaxParticipants  = "meetings.max_participants"
	ConfigRetentionDays    = "meetings.recording_retention_days"
	ConfigDialInNumber     = "meetings.dial_in_number"
	DefaultMaxParticipants = 100
	DefaultRetentionDays   = 90
)

// Dialer places dial-out calls: the call engine's side (dialin.go).
type Dialer interface {
	// CheckDialOut refuses a number the extension may not call.
	CheckDialOut(ctx context.Context, extensionID, number string) error
	// DialOut calls number with the outbound rights of the extension and
	// bridges the answer into the room as participant p.
	DialOut(ctx context.Context, extensionID, number string, m *Meeting, p *Participant) (string, error)
}

// OwnPhoneRinger rings a person's own extension and, once a device
// answers, joins them to a meeting like a caller of its dial-in number
// whose passcode is known: the lobby when it is on, the room otherwise
// (#939).
type OwnPhoneRinger interface {
	RingOwnPhone(ctx context.Context, extensionID string, m *Meeting, join PhoneJoin) error
}

// PhoneJoin is who answers a meeting's call to their own phone.
type PhoneJoin struct {
	AccountID int64
	Role      string
	Name      string
	// KnowsPasscode: invited (the mail carries it), an organiser or
	// co-organiser, or allowed to edit the meeting. Anyone else is asked
	// for the passcode on the phone, as the browser asks.
	KnowsPasscode bool
	// ByInvite: allowed only as an invitee, so the invitation is checked
	// again when the phone answers.
	ByInvite bool
	// Extension is the person's extension, which the passcode attempts
	// count against.
	Extension string
}

// Options build a Service.
type Options struct {
	DB *store.DB
	// Secret is the server secret; the passcodes are sealed with a key made
	// from it.
	Secret   string
	Settings Settings
	Keys     Keys
	Now      func() time.Time
	Log      *slog.Logger
	// DataDir is the server's data folder, where recordings wait while the
	// drive with the others is away (WaitingDir); "" lets none wait. DiskFull
	// reports whether its disk would be full with more bytes; nil is never.
	DataDir  string
	DiskFull func(ctx context.Context, more int64) bool
}

// Service runs meetings: the store, the rules and the link to the SFU.
type Service struct {
	db       *store.DB
	sealer   *auth.Sealer
	settings Settings
	sfu      *SFU
	now      func() time.Time
	log      *slog.Logger
	dataDir  string
	diskFull func(ctx context.Context, more int64) bool
	// waitMu keeps a move of a waiting recording and the removal of its file
	// apart.
	waitMu sync.Mutex
	kicked chan struct{}

	mu sync.Mutex
	// folders are the open folders of the recordings that run, settled those
	// that ended and whose file was found (running.go). mu guards both.
	folders  map[int64]*os.File
	settled  map[int64]bool
	attempts map[string][]time.Time
	// admit holds the count of admitted participants and the change that
	// adds one together, so two joins at once cannot both pass the limit.
	admit  sync.Mutex
	dialer Dialer
	extOf  func(ctx context.Context, accountID int64) (string, error)
	// phoneRings: joins by phone that ring now, by meeting and account,
	// until when (#939).
	phoneRings map[string]time.Time
	// knocked tells an organiser who waits; seen is when a browser in the
	// lobby last asked, knockPushed when a meeting last pushed, knockTold
	// whether the organiser's phones show that somebody waits (knock.go).
	knocked     func(accountID int64, k Knock, push bool)
	seen        map[int64]time.Time
	knockPushed map[int64]time.Time
	// lobbies is what each meeting told of its lobby in the last second
	// (lobbyChanged); later runs something after a while (tests replace it).
	lobbies   map[int64]*lobbyNews
	later     func(d time.Duration, fn func())
	knockTold map[int64]bool
	// asked is when a participant was last asked for their camera.
	asked map[int64]time.Time
	// checks are the self tests of the last minutes by address (selftest.go).
	checks map[string][]time.Time
	// drawn is when each person drew their last lines (mayDrawNow).
	drawn map[int64][]time.Time
	// checkFile, uploads and fileMu are of the chat's files (files.go); fileMu
	// keeps a file on its way in and a sweep apart.
	checkFile FileCheck
	uploads   chan struct{}
	fileMu    sync.RWMutex
	// pages and draws are of what a meeting looks at together (shown.go).
	pages PageDrawer
	draws chan struct{}
	// dialIn: the last answer of DialInState and when it was asked
	dialIn   string
	dialInAt time.Time
	// sipCheck asks LiveKit SIP's SIP port; nil dials it (tests replace it)
	sipCheck func(ctx context.Context) error
	// running says which recording of a meeting runs; nil is recordingNow
	// (tests replace it)
	running func(ctx context.Context, meeting int64) (string, error)
}

// New returns the service.
func New(o Options) (*Service, error) {
	sealer, err := auth.NewSealerFor(o.Secret, keySealPurpose)
	if err != nil {
		return nil, err
	}
	now := o.Now
	if now == nil {
		now = time.Now
	}
	log := o.Log
	if log == nil {
		log = slog.Default()
	}
	s := &Service{db: o.DB, sealer: sealer, settings: o.Settings, now: now, log: log.With("part", "meetings"),
		dataDir: o.DataDir, diskFull: o.DiskFull, kicked: make(chan struct{}, 1), attempts: map[string][]time.Time{},
		seen: map[int64]time.Time{}, knockPushed: map[int64]time.Time{}, knockTold: map[int64]bool{}, asked: map[int64]time.Time{},
		checks: map[string][]time.Time{}, uploads: make(chan struct{}, uploadsAtOnce), draws: make(chan struct{}, drawsAtOnce), drawn: map[int64][]time.Time{}, lobbies: map[int64]*lobbyNews{},
		later: func(d time.Duration, fn func()) { time.AfterFunc(d, fn) }}
	if o.Settings.On {
		s.sfu = &SFU{URL: o.Settings.SFUURL, Key: APIKey, Secret: o.Keys.Secret, Now: now}
	}
	return s, nil
}

// SetSFU replaces the SFU client, for tests.
func (s *Service) SetSFU(sfu *SFU) { s.sfu = sfu }

// SFU is the client of the SFU, nil with meetings off.
func (s *Service) SFU() *SFU { return s.sfu }

// Settings are the process settings.
func (s *Service) Settings() Settings { return s.settings }

// SetDialer connects the call engine for dial-out; extensionOf finds an
// account's extension.
func (s *Service) SetDialer(d Dialer, extensionOf func(ctx context.Context, accountID int64) (string, error)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dialer, s.extOf = d, extensionOf
}

// DB is the store.
func (s *Service) DB() *store.DB { return s.db }

// RoomName is the SFU room of a meeting's session.
func RoomName(meetingID, session int64) string {
	return fmt.Sprintf("neopbx-meeting-%d-%d", meetingID, session)
}

// ParseRoomName reads the meeting and session of a room name.
func ParseRoomName(name string) (meetingID, session int64, ok bool) {
	rest, found := strings.CutPrefix(name, "neopbx-meeting-")
	if !found {
		return 0, 0, false
	}
	a, b, found := strings.Cut(rest, "-")
	if !found {
		return 0, 0, false
	}
	id, err1 := strconv.ParseInt(a, 10, 64)
	sess, err2 := strconv.ParseInt(b, 10, 64)
	return id, sess, err1 == nil && err2 == nil && id > 0 && sess > 0
}

// Viewer is a signed-in account and what it may do.
type Viewer struct {
	AccountID int64
	Grants    *access.Grants
}

// MayView reports whether the viewer sees a meeting: its own, or one of
// a department meeting.view or meeting.edit reaches.
func (v Viewer) MayView(m *Meeting) bool {
	return v.MayEdit(m) || v.own(m, "meeting.view") || v.Grants.HasIn("meeting.view", m.department)
}

// MayEdit reports whether the viewer may change and run a meeting, and see
// its passcode.
func (v Viewer) MayEdit(m *Meeting) bool {
	return v.own(m, "meeting.edit") || v.Grants.HasIn("meeting.edit", m.department)
}

// own reports whether the meeting is the viewer's own and the request may
// act for it with permission p: a scoped API token reaches its person's
// meetings only when its permissions name p (#2104).
func (v Viewer) own(m *Meeting, p string) bool {
	return v.AccountID != 0 && m.organiserID == v.AccountID && v.Grants.ActsForSelfWith(p)
}

// self is the account whose own meetings and invitations the viewer lists,
// 0 for a token whose permissions name neither meeting permission, as
// MayView decides for one meeting.
func (v Viewer) self() int64 {
	if !v.Grants.ActsForSelfWith("meeting.view") && !v.Grants.ActsForSelfWith("meeting.edit") {
		return 0
	}
	return v.AccountID
}

// Scope is the departments whose meetings the viewer lists besides its own.
func (v Viewer) Scope() access.Scope { return v.Grants.Scope("meeting.view") }

// MaxParticipants is the saved limit of people in one meeting.
func (s *Service) MaxParticipants(ctx context.Context) int {
	return s.intSetting(ctx, ConfigMaxParticipants, DefaultMaxParticipants)
}

// RetentionDays is how long recordings are kept, 0 for ever. A setting that
// cannot be read is an error, never the default: ExpireRecordings would
// delete recordings that are to stay.
func (s *Service) RetentionDays(ctx context.Context) (int, error) {
	v, ok, err := s.db.GetConfig(ctx, ConfigRetentionDays)
	if err != nil {
		return 0, err
	}
	if !ok {
		return DefaultRetentionDays, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return 0, ErrRetentionSetting
	}
	return n, nil
}

// ErrRetentionSetting: the saved retention is no number of days.
var ErrRetentionSetting = errors.New("the setting " + ConfigRetentionDays + " is no number of days")

func (s *Service) intSetting(ctx context.Context, key string, def int) int {
	v, ok, err := s.db.GetConfig(ctx, key)
	if err != nil || !ok {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

// DialInNumber is the number shown for dial-in, "" for none.
func (s *Service) DialInNumber(ctx context.Context) string {
	v, _, _ := s.db.GetConfig(ctx, ConfigDialInNumber)
	return v
}

// reveal fills the passcode for someone who may see it.
func (s *Service) reveal(m *Meeting) {
	if m.sealed == "" {
		return
	}
	plain, err := s.sealer.Open(m.sealed)
	if err != nil {
		s.log.Warn("a meeting passcode could not be opened", "meeting", m.ID, "err", err)
		return
	}
	m.Passcode = &plain
}

func (s *Service) seal(m *Meeting, passcode string) error {
	if err := CheckPasscode(passcode); err != nil {
		return err
	}
	if passcode == "" {
		m.sealed = ""
		m.HasPasscode = false
		return nil
	}
	sealed, err := s.sealer.Seal(passcode)
	if err != nil {
		return err
	}
	m.sealed, m.HasPasscode = sealed, true
	return nil
}

// PasscodeOf is a meeting's passcode in plain text, "" for none.
func (s *Service) PasscodeOf(m *Meeting) string {
	if m.sealed == "" {
		return ""
	}
	plain, err := s.sealer.Open(m.sealed)
	if err != nil {
		return "\x00unreadable"
	}
	return plain
}

// departmentFor picks the department a new meeting of the viewer belongs
// to: the one asked for when the viewer is a member there or may edit its
// meetings, else the viewer's first membership, else the default
// department for an account with a system role.
func departmentFor(ctx context.Context, q store.Querier, v Viewer, asked *string) (int64, error) {
	if asked != nil && *asked != "" {
		id, err := strconv.ParseInt(*asked, 10, 64)
		if err != nil || id <= 0 {
			return 0, ErrNoDepartment
		}
		if v.Grants.Member(id) || v.Grants.HasIn("meeting.edit", id) {
			return id, nil
		}
		return 0, ErrNoDepartment
	}
	best := int64(0)
	if v.Grants != nil {
		for d := range v.Grants.Memberships() {
			if best == 0 || d < best {
				best = d
			}
		}
	}
	if best != 0 {
		return best, nil
	}
	if v.Grants != nil && (v.Grants.Owner || v.Grants.SystemRole != "") {
		return access.DefaultDepartment(ctx, q)
	}
	return 0, ErrNoDepartment
}

func auditDetails(m *Meeting) map[string]any {
	return map[string]any{"title": m.Title, "kind": m.Kind}
}

// Create makes a scheduled or ad hoc meeting organised by the viewer.
func (s *Service) Create(ctx context.Context, v Viewer, actor auditlog.Actor, in Input) (*Meeting, error) {
	now := s.now()
	m := &Meeting{Kind: KindInstant, Profile: ProfileMeeting, AllowGuests: true, Rights: Rights{Audio: true, Video: true, ScreenShare: true, Chat: true},
		organiserID: v.AccountID, Invitees: []Invitee{}}
	if err := in.apply(m, true); err != nil {
		return nil, err
	}
	passcode := ""
	if in.Passcode != nil {
		passcode = *in.Passcode
	}
	if err := s.seal(m, passcode); err != nil {
		return nil, err
	}
	var invitees []Invitee
	if in.Invitees != nil {
		var err error
		if invitees, err = checkInvitees(*in.Invitees); err != nil {
			return nil, err
		}
	}
	err := s.db.InTx(ctx, func(tx *store.Tx) error {
		dept, err := departmentFor(ctx, tx, v, in.DepartmentID)
		if err != nil {
			return err
		}
		m.department = dept
		if err := insert(ctx, tx, m, now); err != nil {
			return err
		}
		if err := saveInvitees(ctx, tx, m, invitees); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "meeting.created", TargetType: "meeting", TargetID: m.ID,
			DepartmentID: dept, Details: auditDetails(m)})
	})
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, v, m.id)
}

// PersonalTitle is the stored title of every personal room; pages show
// the owner's name in its place.
const PersonalTitle = "personal"

// EnsurePersonal returns the viewer's personal room, making it first if
// the viewer has none. made says it was made now.
func (s *Service) EnsurePersonal(ctx context.Context, v Viewer, actor auditlog.Actor) (*Meeting, bool, error) {
	if m, err := Personal(ctx, s.db, v.AccountID); err == nil {
		s.reveal(m)
		return m, false, loadInvitees(ctx, s.db, m)
	} else if !errors.Is(err, ErrNotFound) {
		return nil, false, err
	}
	now := s.now()
	m := &Meeting{Kind: KindPersonal, Title: PersonalTitle, Profile: ProfileMeeting, Lobby: true, AllowGuests: true,
		Rights: Rights{Audio: true, Video: true, ScreenShare: true, Chat: true}, organiserID: v.AccountID, Invitees: []Invitee{}}
	err := s.db.InTx(ctx, func(tx *store.Tx) error {
		dept, err := departmentFor(ctx, tx, v, nil)
		if err != nil {
			return err
		}
		m.department = dept
		if err := insert(ctx, tx, m, now); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "meeting.created", TargetType: "meeting", TargetID: m.ID,
			DepartmentID: dept, Details: auditDetails(m)})
	})
	if err != nil {
		return nil, false, err
	}
	m2, err := s.Get(ctx, v, m.id)
	return m2, true, err
}

// Get reads a meeting the viewer sees, with its invitees and, for whoever
// may change it, its passcode.
func (s *Service) Get(ctx context.Context, v Viewer, id int64) (*Meeting, error) {
	m, err := Get(ctx, s.db, id)
	if err != nil {
		return nil, err
	}
	if !v.MayView(m) {
		return nil, ErrNotFound
	}
	if v.MayEdit(m) {
		s.reveal(m)
	}
	return m, loadInvitees(ctx, s.db, m)
}

// List lists meetings for the viewer.
func (s *Service) List(ctx context.Context, v Viewer, f Filter, limit, offset int) ([]*Meeting, int, error) {
	list, total, err := List(ctx, s.db, v.self(), v.Scope(), f, s.now(), limit, offset)
	if err != nil {
		return nil, 0, err
	}
	for _, m := range list {
		if !v.MayView(m) {
			// An invitee's list (#939): the meeting, not who else it invites.
			m.Invitees = []Invitee{}
			continue
		}
		if err := loadInvitees(ctx, s.db, m); err != nil {
			return nil, 0, err
		}
		if v.MayEdit(m) {
			s.reveal(m)
		}
	}
	return list, total, nil
}

// Update changes a meeting the viewer may edit.
func (s *Service) Update(ctx context.Context, v Viewer, actor auditlog.Actor, id int64, in Input) (*Meeting, error) {
	now := s.now()
	var m *Meeting
	err := s.db.InTx(ctx, func(tx *store.Tx) error {
		var err error
		if m, err = Get(ctx, tx, id); err != nil {
			return err
		}
		if !v.MayView(m) {
			return ErrNotFound
		}
		if !v.MayEdit(m) {
			return ErrNotOrganiser
		}
		before := *m
		if m.Kind == KindPersonal {
			// A personal room keeps its kind and is named after its owner.
			if in.Kind != nil && *in.Kind != KindPersonal {
				return ErrKindInvalid
			}
			in.Kind, in.Title = nil, nil
		}
		if err := in.apply(m, false); err != nil {
			return err
		}
		if m.HideNames != before.HideNames && m.Live() {
			// The browsers in the room have the names already, or their places
			return ErrNamesLive
		}
		if in.Passcode != nil {
			if err := s.seal(m, *in.Passcode); err != nil {
				return err
			}
		}
		if in.DepartmentID != nil && *in.DepartmentID != m.DepartmentID {
			dept, err := strconv.ParseInt(*in.DepartmentID, 10, 64)
			if err != nil || (!v.Grants.HasIn("meeting.edit", dept) && !v.Grants.Member(dept)) {
				return ErrNoDepartment
			}
			m.department, m.DepartmentID = dept, *in.DepartmentID
		}
		if err := update(ctx, tx, m, now); err != nil {
			return err
		}
		if in.Invitees != nil {
			list, err := checkInvitees(*in.Invitees)
			if err != nil {
				return err
			}
			if err := saveInvitees(ctx, tx, m, list); err != nil {
				return err
			}
		}
		details := auditDetails(m)
		details["changed"] = changedFields(&before, m, in)
		return auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "meeting.updated", TargetType: "meeting", TargetID: m.ID,
			DepartmentID: m.department, Details: details})
	})
	if err != nil {
		return nil, err
	}
	if m.Live() {
		s.notify(ctx, m, Update{Kind: UpdateMeeting})
	}
	return s.Get(ctx, v, id)
}

// changedFields names what an update changed, for the audit entry.
func changedFields(a, b *Meeting, in Input) []string {
	out := []string{}
	add := func(name string, changed bool) {
		if changed {
			out = append(out, name)
		}
	}
	add("title", a.Title != b.Title)
	add("description", a.Description != b.Description)
	add("profile", a.Profile != b.Profile)
	add("lobby", a.Lobby != b.Lobby)
	add("locked", a.Locked != b.Locked)
	add("wait_for_organiser", a.WaitForOrganiser != b.WaitForOrganiser)
	add("allow_guests", a.AllowGuests != b.AllowGuests)
	add("hide_names", a.HideNames != b.HideNames)
	add("rights", a.Rights != b.Rights)
	add("starts_at", !a.StartsAt.Equal(b.StartsAt.Time))
	add("ends_at", !a.EndsAt.Equal(b.EndsAt.Time))
	add("time_zone", a.TimeZone != b.TimeZone)
	add("passcode", in.Passcode != nil && a.sealed != b.sealed)
	add("invitees", in.Invitees != nil)
	add("department", a.department != b.department)
	return out
}

// Delete removes a meeting with its recordings and their files; a live
// one ends first. A personal room stays, and so does a live meeting while
// a recording of it runs. In a meeting that is not live no recording can
// run, so a row still marked running is one the egress never finished.
func (s *Service) Delete(ctx context.Context, v Viewer, actor auditlog.Actor, id int64) error {
	m, err := Get(ctx, s.db, id)
	if err != nil {
		return err
	}
	if !v.MayView(m) {
		return ErrNotFound
	}
	if !v.MayEdit(m) {
		return ErrNotOrganiser
	}
	if m.Kind == KindPersonal {
		return ErrPersonalKept
	}
	recs, err := Recordings(ctx, s.db, m.id)
	if err != nil {
		return err
	}
	var files []string
	for _, r := range recs {
		if m.Live() && (r.State == RecordingStarting || r.State == RecordingRecording) {
			return ErrRecordingRunning
		}
		files = append(files, r.file)
	}
	if err := s.mayDelete(ctx, files...); err != nil {
		return err
	}
	if m.Live() && s.sfu != nil {
		if err := s.sfu.DeleteRoom(ctx, RoomName(m.id, m.session)); err != nil {
			s.log.Warn("the room of a deleted meeting could not be closed", "meeting", m.ID, "err", err)
		}
	}
	err = s.db.InTx(ctx, func(tx *store.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM meetings WHERE id = ?`, m.id); err != nil {
			return fmt.Errorf("delete meeting: %w", err)
		}
		details := auditDetails(m)
		details["recordings"] = len(recs)
		return auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "meeting.deleted", TargetType: "meeting", TargetID: m.ID,
			DepartmentID: m.department, Details: details})
	})
	if err != nil {
		return err
	}
	s.tellOrganiser(ctx, m, false)
	s.sweepFiles(ctx)
	// The rows went with the meeting; their files must not stay behind,
	// where no retention reaches them.
	for _, r := range recs {
		if err := s.removeRecordingFile(r.file); err != nil {
			s.log.Warn("a recording's file of a deleted meeting could not be removed", "meeting", m.ID, "recording", r.ID, "err", err)
		}
	}
	return nil
}

// Public is what anyone with a meeting's link learns before joining.
type Public struct {
	Title            string     `json:"title"`
	Kind             string     `json:"kind"`
	Organiser        string     `json:"organiser"`
	Profile          string     `json:"profile"`
	NeedsPasscode    bool       `json:"needs_passcode"`
	Lobby            bool       `json:"lobby"`
	Locked           bool       `json:"locked"`
	AllowGuests      bool       `json:"allow_guests"`
	WaitForOrganiser bool       `json:"wait_for_organiser"`
	Live             bool       `json:"live"`
	Closed           bool       `json:"closed"`
	StartsAt         httpx.Time `json:"starts_at"`
	EndsAt           httpx.Time `json:"ends_at"`
	Role             string     `json:"role"`
	Available        bool       `json:"available"`
	// Recording: whoever joins now is recorded.
	Recording bool `json:"recording"`
	// ViewerName is the signed-in person's name, "" for a guest.
	ViewerName string `json:"viewer_name"`
}

// PublicInfo answers a meeting by its link. accountID is the signed-in
// person, 0 for a guest; it decides the role they would join with.
func (s *Service) PublicInfo(ctx context.Context, link string, accountID int64, g *access.Grants, viewerName string) (*Public, error) {
	m, err := ByLink(ctx, s.db, link)
	if err != nil {
		return nil, err
	}
	role, err := s.roleOf(ctx, m, accountID, g)
	if err != nil {
		return nil, err
	}
	organiser := ""
	if m.Organiser != nil {
		organiser = m.Organiser.Name
	}
	recording, err := s.recordingNow(ctx, m.id)
	if err != nil {
		return nil, err
	}
	return &Public{
		Title: m.Title, Kind: m.Kind, Organiser: organiser, Profile: m.Profile,
		NeedsPasscode: m.HasPasscode && role == RoleParticipant, Lobby: m.Lobby, Locked: m.Locked, AllowGuests: m.AllowGuests,
		WaitForOrganiser: m.WaitForOrganiser, Live: m.Live(), Closed: m.Closed(), StartsAt: m.StartsAt, EndsAt: m.EndsAt,
		Role: role, Available: s.sfu != nil, Recording: recording != "", ViewerName: viewerName,
	}, nil
}

// roleOf is the role an account joins a meeting with: the organiser's
// own, co-organiser for an invited co-organiser and for whoever may edit
// the meeting's department, else participant.
func (s *Service) roleOf(ctx context.Context, m *Meeting, accountID int64, g *access.Grants) (string, error) {
	if accountID == 0 {
		return RoleParticipant, nil
	}
	if accountID == m.organiserID {
		return RoleOrganiser, nil
	}
	if g.HasIn("meeting.edit", m.department) {
		return RoleCoOrganiser, nil
	}
	var n int
	if err := s.db.QueryRow(ctx, `SELECT COUNT(*) FROM meeting_invitees WHERE meeting_id = ? AND account_id = ? AND role = 'co_organiser'`,
		m.id, accountID).Scan(&n); err != nil {
		return "", fmt.Errorf("read invitee: %w", err)
	}
	if n > 0 {
		return RoleCoOrganiser, nil
	}
	return RoleParticipant, nil
}

// JoinRequest is someone asking to join a meeting through its link.
type JoinRequest struct {
	Name     string
	Passcode string
	// AccountID is the signed-in person, 0 for a guest; Grants theirs.
	AccountID int64
	Grants    *access.Grants
	IP        string
	// GuestKey is what the browser keeps for the session (guestHash).
	GuestKey string
}

// Joined is the answer to a join: the participant, its key and, once
// admitted, the connection to the SFU.
type Joined struct {
	Participant *Participant
	Key         string
	Connection  *Connection
	Meeting     *Meeting
}

// Connection is what a browser connects to the SFU with.
type Connection struct {
	Token     string     `json:"token"`
	Room      string     `json:"room"`
	Identity  string     `json:"identity"`
	ExpiresAt httpx.Time `json:"expires_at"`
}

// Join adds a person to a meeting through its link. Organisers come in at
// once; the others wait in the lobby when it is on, wait for an organiser
// when the meeting says so, and come in otherwise.
func (s *Service) Join(ctx context.Context, link string, req JoinRequest) (*Joined, error) {
	m, err := ByLink(ctx, s.db, link)
	if err != nil {
		return nil, err
	}
	if s.sfu == nil {
		return nil, ErrSFUOff
	}
	if m.Closed() {
		return nil, ErrClosed
	}
	name := strings.Join(strings.Fields(req.Name), " ")
	if name == "" {
		return nil, ErrNameMissing
	}
	if utf8.RuneCountInString(name) > MaxName {
		return nil, ErrTextTooLong
	}
	role, err := s.roleOf(ctx, m, req.AccountID, req.Grants)
	if err != nil {
		return nil, err
	}
	if role == RoleParticipant {
		if !m.AllowGuests {
			// Only people of the meeting's company may come in.
			same := false
			if req.AccountID != 0 {
				if same, err = access.AccountInCompany(ctx, s.db, req.AccountID, m.department); err != nil {
					return nil, err
				}
			}
			if !same {
				return nil, ErrGuestsNotAllowed
			}
		}
		if m.Locked {
			return nil, ErrLocked
		}
		if m.HasPasscode {
			if !s.allowAttempt(link, req.IP, false) {
				return nil, ErrPasscodeAttempts
			}
			if !sameCode(req.Passcode, s.PasscodeOf(m)) {
				s.allowAttempt(link, req.IP, true)
				return nil, ErrPasscodeWrong
			}
		}
	}
	p := &Participant{Name: name, Role: role, Via: ViaBrowser, accountID: req.AccountID, guestKey: req.GuestKey}
	key, hash := newKey()
	now := s.now()
	s.admit.Lock()
	defer s.admit.Unlock()
	err = s.db.InTx(ctx, func(tx *store.Tx) error {
		if m, err = Get(ctx, tx, m.id); err != nil {
			return err
		}
		state, err := s.entryState(ctx, tx, m, role)
		if err != nil {
			return err
		}
		p.State = state
		if err := insertParticipant(ctx, tx, m, p, hash, now); err != nil {
			return err
		}
		details := map[string]any{"participant_id": p.ID, "name": p.Name, "role": p.Role, "guest": req.AccountID == 0}
		actor := auditlog.Actor{ID: req.AccountID, Name: p.Name, Via: auditlog.ViaSystem, IP: req.IP}
		if state == StateWaiting {
			return auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "meeting.participant_waiting", TargetType: "meeting", TargetID: m.ID,
				DepartmentID: m.department, Details: details})
		}
		return auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "meeting.participant_joined", TargetType: "meeting", TargetID: m.ID,
			DepartmentID: m.department, Details: details})
	})
	if err != nil {
		return nil, err
	}
	out := &Joined{Participant: p, Key: key, Meeting: m}
	if p.State == StateAdmitted {
		if out.Connection, err = s.connect(ctx, m, p); err != nil {
			return out, err
		}
		if p.Organises() {
			s.tellOrganiser(ctx, m, false)
		}
	} else {
		s.heard(p)
		s.lobbyChanged(ctx, m, true)
	}
	return out, nil
}

// entryState is the state a new participant of a role starts in.
func (s *Service) entryState(ctx context.Context, q store.Querier, m *Meeting, role string) (string, error) {
	if role != RoleParticipant {
		return StateAdmitted, nil
	}
	n, err := countAdmitted(ctx, q, m)
	if err != nil {
		return "", err
	}
	if n >= s.MaxParticipants(ctx) {
		return "", ErrFull
	}
	if m.Lobby {
		return StateWaiting, s.mayWait(ctx, q, m)
	}
	if m.WaitForOrganiser {
		present, err := organiserPresent(ctx, q, m)
		if err != nil {
			return "", err
		}
		if !present {
			return StateWaiting, s.mayWait(ctx, q, m)
		}
	}
	return StateAdmitted, nil
}

// ParticipantActor is the audit actor of a participant acting through the
// meeting page.
func ParticipantActor(p *Participant, ip string) auditlog.Actor {
	return auditlog.Actor{ID: p.accountID, Name: p.Name, Via: auditlog.ViaSystem, IP: ip}
}

// grantFor is what a participant may do in the SFU.
func grantFor(m *Meeting, p *Participant) Grant {
	yes, no := true, false
	var sources []string
	if p.Organises() {
		sources = []string{SourceCamera, SourceMicrophone, SourceScreen, SourceScreenAudio}
	} else {
		if m.Rights.Audio {
			sources = append(sources, SourceMicrophone)
		}
		if m.Rights.Video {
			sources = append(sources, SourceCamera)
		}
		if m.Rights.ScreenShare {
			sources = append(sources, SourceScreen, SourceScreenAudio)
		}
	}
	publish := len(sources) > 0
	g := Grant{Room: RoomName(m.id, m.session), RoomJoin: true, CanSubscribe: &yes, CanPublishData: &no, CanUpdateOwnMetadata: &no, CanPublish: &publish}
	if publish {
		g.CanPublishSources = sources
	} else {
		g.CanPublishSources = []string{}
	}
	return g
}

// permissionFor is grantFor in the form UpdateParticipant takes.
func permissionFor(m *Meeting, p *Participant) *Permission {
	g := grantFor(m, p)
	return &Permission{CanPublish: *g.CanPublish, CanSubscribe: true, CanPublishData: false, CanPublishSources: g.CanPublishSources}
}

// Metadata is what the SFU tells every browser about a participant.
type Metadata struct {
	ParticipantID string `json:"participant_id"`
	Role          string `json:"role"`
	Via           string `json:"via"`
}

func attributesOf(p *Participant) map[string]string {
	hand := ""
	if p.HandRaised {
		hand = "1"
	}
	return map[string]string{AttributeParticipant: p.ID, "neopbx.role": p.Role, "neopbx.hand": hand}
}

// openRoom makes the meeting's room in the SFU and marks the meeting live,
// once per session.
func (s *Service) openRoom(ctx context.Context, m *Meeting) error {
	if s.sfu == nil {
		return ErrSFUOff
	}
	if m.Live() {
		return nil
	}
	room := RoomName(m.id, m.session)
	if err := s.sfu.CreateRoom(ctx, room, RoomOptions{MaxParticipants: s.MaxParticipants(ctx) + 5, EmptyTimeout: 300, DepartureTimeout: 20}); err != nil {
		s.log.Warn("the SFU did not open a room", "meeting", m.ID, "err", err)
		return ErrSFUUnavailable
	}
	return startSession(ctx, s.db, m, s.now())
}

// connect opens the meeting's room if needed and makes the participant's
// token.
func (s *Service) connect(ctx context.Context, m *Meeting, p *Participant) (*Connection, error) {
	if err := s.openRoom(ctx, m); err != nil {
		return nil, err
	}
	meta, _ := json.Marshal(Metadata{ParticipantID: p.ID, Role: p.Role, Via: p.Via})
	identity := IdentityPrefix + p.ID
	name, err := s.roomName(ctx, m, p)
	if err != nil {
		return nil, err
	}
	tok, exp, err := s.sfu.Token(TokenRequest{Identity: identity, Name: name, Metadata: string(meta), Attributes: attributesOf(p),
		Grant: grantFor(m, p), TTL: TokenTTL})
	if err != nil {
		return nil, err
	}
	return &Connection{Token: tok, Room: RoomName(m.id, m.session), Identity: identity, ExpiresAt: httpx.TimeOf(exp)}, nil
}

// Attend reads a participant by its key in a meeting reached by link.
func (s *Service) Attend(ctx context.Context, link, key string) (*Meeting, *Participant, error) {
	m, err := ByLink(ctx, s.db, link)
	if err != nil {
		return nil, nil, err
	}
	p, err := ParticipantByKey(ctx, s.db, m, key)
	if err != nil {
		return nil, nil, err
	}
	return m, p, nil
}

// Me brings a participant's own state up to date: one who waits only for
// an organiser comes in once one is there.
func (s *Service) Me(ctx context.Context, m *Meeting, p *Participant) error {
	if p.State == StateWaiting {
		s.heard(p)
	}
	if p.State != StateWaiting || m.Lobby || !m.WaitForOrganiser {
		return nil
	}
	present, err := organiserPresent(ctx, s.db, m)
	if err != nil || !present {
		return err
	}
	s.admit.Lock()
	defer s.admit.Unlock()
	n, err := countAdmitted(ctx, s.db, m)
	if err != nil || n >= s.MaxParticipants(ctx) {
		return err // full: they wait until somebody leaves
	}
	return s.db.InTx(ctx, func(tx *store.Tx) error {
		if waiting, err := stillWaiting(ctx, tx, m, p); err != nil || !waiting {
			return err
		}
		if err := setState(ctx, tx, p, StateAdmitted, s.now()); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, ParticipantActor(p, ""), auditlog.Entry{Action: "meeting.participant_admitted", TargetType: "meeting",
			TargetID: m.ID, DepartmentID: m.department, Details: map[string]any{"participant_id": p.ID, "name": p.Name, "by": "organiser_present"}})
	})
}

// stillWaiting reads p again: while its caller waited for the admit lock, p
// may have been denied or have left.
func stillWaiting(ctx context.Context, tx *store.Tx, m *Meeting, p *Participant) (bool, error) {
	fresh, err := GetParticipant(ctx, tx, m.id, p.id)
	if err != nil {
		return false, err
	}
	*p = *fresh
	return p.State == StateWaiting, nil
}

// Token makes a fresh SFU token for an admitted participant.
func (s *Service) Token(ctx context.Context, m *Meeting, p *Participant) (*Connection, error) {
	if p.State != StateAdmitted {
		return nil, ErrNotAdmitted
	}
	return s.connect(ctx, m, p)
}

// Leave marks a participant as gone.
func (s *Service) Leave(ctx context.Context, m *Meeting, p *Participant, ip string) error {
	if p.State == StateLeft || p.State == StateRemoved || p.State == StateDenied {
		return nil
	}
	wasWaiting := p.State == StateWaiting
	err := s.db.InTx(ctx, func(tx *store.Tx) error {
		if err := setState(ctx, tx, p, StateLeft, s.now()); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, ParticipantActor(p, ip), auditlog.Entry{Action: "meeting.participant_left", TargetType: "meeting",
			TargetID: m.ID, DepartmentID: m.department, Details: map[string]any{"participant_id": p.ID, "name": p.Name}})
	})
	if err != nil {
		return err
	}
	if wasWaiting {
		s.lobbyChanged(ctx, m, false)
		return nil
	}
	if s.sfu != nil && m.Live() {
		if err := s.sfu.RemoveParticipant(ctx, RoomName(m.id, m.session), IdentityPrefix+p.ID); err != nil {
			s.log.Warn("the SFU did not drop a participant who left", "meeting", m.ID, "err", err)
		}
		s.notify(ctx, m, Update{Kind: UpdateParticipants})
	}
	if p.Organises() {
		s.tellOrganiser(ctx, m, false)
	}
	return nil
}

// The actions on a participant and on a meeting.
const (
	ActionAdmit       = "admit"
	ActionDeny        = "deny"
	ActionRemove      = "remove"
	ActionMuteAudio   = "mute_audio"
	ActionMuteVideo   = "mute_video"
	ActionStopScreen  = "stop_screen_share"
	ActionPromote     = "make_co_organiser"
	ActionDemote      = "make_participant"
	ActionLowerHand   = "lower_hand"
	ActionAskCamera   = "ask_camera"
	ActionSpotlight   = "spotlight"
	ActionUnspotlight = "end_spotlight"
	ActionAdmitAll    = "admit_all"
	ActionLock        = "lock"
	ActionUnlock      = "unlock"
	ActionEnd         = "end"
	ActionRecordStart = "start_recording"
	ActionRecordStop  = "stop_recording"
)

// ParticipantActions lists the actions on a participant.
var ParticipantActions = []string{ActionAdmit, ActionDeny, ActionRemove, ActionMuteAudio, ActionMuteVideo, ActionStopScreen, ActionPromote, ActionDemote, ActionLowerHand,
	ActionAskCamera, ActionSpotlight, ActionUnspotlight}

// MeetingActions lists the actions on a meeting by its organisers.
var MeetingActions = []string{ActionAdmitAll, ActionLock, ActionUnlock, ActionEnd, ActionRecordStart, ActionRecordStop}

// ActOnParticipant carries out an organiser's action on a participant of
// the current session. actingID is the participant who acts, 0 for an
// administrator in the console.
func (s *Service) ActOnParticipant(ctx context.Context, m *Meeting, actor auditlog.Actor, actingID, targetID int64, action string) (*Participant, error) {
	p, err := GetParticipant(ctx, s.db, m.id, targetID)
	if err != nil {
		return nil, err
	}
	if p.session != m.session {
		return nil, ErrParticipantNotFound
	}
	room, identity := RoomName(m.id, m.session), IdentityPrefix+p.ID
	now := s.now()
	details := map[string]any{"participant_id": p.ID, "name": p.Name}
	audit := func(tx *store.Tx, e auditlog.Entry) error {
		e.TargetType, e.TargetID, e.DepartmentID, e.Details = "meeting", m.ID, m.department, details
		return auditlog.Write(ctx, tx, actor, e)
	}
	switch action {
	case ActionAdmit:
		if p.State != StateWaiting {
			return p, nil
		}
		s.admit.Lock()
		defer s.admit.Unlock()
		n, err := countAdmitted(ctx, s.db, m)
		if err != nil {
			return nil, err
		}
		if n >= s.MaxParticipants(ctx) {
			return nil, ErrFull
		}
		if err := s.db.InTx(ctx, func(tx *store.Tx) error {
			if waiting, err := stillWaiting(ctx, tx, m, p); err != nil || !waiting {
				return err
			}
			if err := setState(ctx, tx, p, StateAdmitted, now); err != nil {
				return err
			}
			return audit(tx, auditlog.Entry{Action: "meeting.participant_admitted"})
		}); err != nil {
			return nil, err
		}
		s.lobbyChanged(ctx, m, false)
	case ActionDeny:
		if p.State != StateWaiting {
			return p, nil
		}
		if err := s.db.InTx(ctx, func(tx *store.Tx) error {
			if err := setState(ctx, tx, p, StateDenied, now); err != nil {
				return err
			}
			return audit(tx, auditlog.Entry{Action: "meeting.participant_denied"})
		}); err != nil {
			return nil, err
		}
		s.lobbyChanged(ctx, m, false)
	case ActionRemove:
		if p.id == actingID || p.Role == RoleOrganiser {
			return nil, ErrOrganiserKept
		}
		if p.State == StateRemoved || p.State == StateLeft || p.State == StateDenied {
			// The SFU may not have heard of it: whoever is still in the room
			// goes now.
			if p.State == StateDenied || s.sfu == nil || !m.Live() {
				return p, nil
			}
			if err := s.removeFromRoom(ctx, room, p); err != nil {
				return p, err
			}
			if p.InRoom {
				if err := setInRoom(ctx, s.db, m.id, p.id, false); err != nil {
					return p, err
				}
				p.InRoom = false
			}
			s.notify(ctx, m, Update{Kind: UpdateParticipants})
			return p, nil
		}
		wasInRoom := p.InRoom
		if err := s.db.InTx(ctx, func(tx *store.Tx) error {
			if err := setState(ctx, tx, p, StateRemoved, now); err != nil {
				return err
			}
			return audit(tx, auditlog.Entry{Action: "meeting.participant_removed"})
		}); err != nil {
			return nil, err
		}
		if s.sfu != nil && m.Live() {
			if err := s.removeFromRoom(ctx, room, p); err != nil {
				// They are still listed as in the room, so the organisers see it
				// and can try again.
				if wasInRoom {
					if err := setInRoom(context.WithoutCancel(ctx), s.db, m.id, p.id, true); err != nil {
						s.log.Warn("a participant who is still in the room is not listed there", "meeting", m.ID, "err", err)
					}
					p.InRoom = true
				}
				return p, err
			}
		}
		s.notify(ctx, m, Update{Kind: UpdateParticipants})
	case ActionMuteAudio, ActionMuteVideo, ActionStopScreen:
		if p.State != StateAdmitted {
			return nil, ErrNotAdmitted
		}
		src := map[string][]string{ActionMuteAudio: {SourceMicrophone}, ActionMuteVideo: {SourceCamera}, ActionStopScreen: {SourceScreen, SourceScreenAudio}}[action]
		details["sources"] = src
		if err := s.muteSources(ctx, room, p, src); err != nil {
			return nil, err
		}
		if err := s.db.InTx(ctx, func(tx *store.Tx) error {
			switch action {
			case ActionMuteAudio:
				return audit(tx, auditlog.Entry{Action: "meeting.participant_muted"})
			case ActionMuteVideo:
				return audit(tx, auditlog.Entry{Action: "meeting.participant_camera_stopped"})
			default:
				return audit(tx, auditlog.Entry{Action: "meeting.participant_screen_stopped"})
			}
		}); err != nil {
			return nil, err
		}
	case ActionPromote, ActionDemote:
		if p.Via != ViaBrowser || p.Role == RoleOrganiser {
			return nil, ErrActionInvalid
		}
		role := RoleCoOrganiser
		if action == ActionDemote {
			role = RoleParticipant
		}
		if p.Role == role && role == RoleCoOrganiser {
			return p, nil
		}
		if p.Role != role {
			details["role"] = role
			if err := s.db.InTx(ctx, func(tx *store.Tx) error {
				if err := setRole(ctx, tx, p, role); err != nil {
					return err
				}
				if role == RoleCoOrganiser {
					return audit(tx, auditlog.Entry{Action: "meeting.participant_promoted"})
				}
				return audit(tx, auditlog.Entry{Action: "meeting.participant_demoted"})
			}); err != nil {
				return nil, err
			}
			defer s.notify(ctx, m, Update{Kind: UpdateParticipants})
		}
		// A participant again is told to the SFU each time: a right it did not
		// take away is still there.
		if s.sfu != nil && m.Live() && p.State == StateAdmitted {
			if err := s.sfu.UpdateParticipant(ctx, room, identity, permissionFor(m, p), attributesOf(p)); err != nil {
				s.log.Warn("the SFU did not take a new role", "meeting", m.ID, "err", err)
				if role == RoleParticipant {
					return p, ErrSFUUnavailable
				}
			}
			if role == RoleParticipant {
				// Taking a right away stops what it allowed.
				g := grantFor(m, p)
				var stop []string
				for _, src := range []string{SourceCamera, SourceMicrophone, SourceScreen, SourceScreenAudio} {
					if !contains(g.CanPublishSources, src) {
						stop = append(stop, src)
					}
				}
				if len(stop) > 0 {
					if err := s.muteSources(ctx, room, p, stop); err != nil {
						return p, err
					}
				}
			}
		}
	case ActionLowerHand:
		if !p.HandRaised {
			return p, nil
		}
		if err := s.db.InTx(ctx, func(tx *store.Tx) error {
			if err := setHand(ctx, tx, p, false); err != nil {
				return err
			}
			return audit(tx, auditlog.Entry{Action: "meeting.hand_lowered"})
		}); err != nil {
			return nil, err
		}
		s.syncAttributes(ctx, m, p)
	case ActionAskCamera:
		if err := s.askCamera(ctx, m, p, actor.Name); err != nil {
			return nil, err
		}
	case ActionSpotlight, ActionUnspotlight:
		if err := s.spotlight(ctx, m, p, action == ActionSpotlight); err != nil {
			return nil, err
		}
	default:
		return nil, ErrActionInvalid
	}
	return p, nil
}

// askEvery is how often one participant may be asked for their camera.
const askEvery = time.Minute

// askCamera asks a participant to turn their camera on: their page shows who
// asks, and only they turn it on.
func (s *Service) askCamera(ctx context.Context, m *Meeting, p *Participant, by string) error {
	if p.State != StateAdmitted {
		return ErrNotAdmitted
	}
	if p.Via != ViaBrowser || (!p.Organises() && !m.Rights.Video) {
		return ErrActionInvalid
	}
	if s.sfu == nil || !m.Live() {
		return ErrNotLive
	}
	s.mu.Lock()
	now := s.now()
	for id, at := range s.asked {
		if now.Sub(at) >= askEvery {
			delete(s.asked, id)
		}
	}
	_, again := s.asked[p.id]
	if !again {
		s.asked[p.id] = now
	}
	s.mu.Unlock()
	if again {
		return ErrCameraAsked
	}
	data, _ := json.Marshal(Update{Kind: UpdateAskCamera, Name: by})
	if err := s.sfu.SendData(ctx, RoomName(m.id, m.session), UpdateTopic, data, IdentityPrefix+p.ID); err != nil {
		s.log.Warn("a question for the camera did not reach the room", "meeting", m.ID, "err", err)
		s.mu.Lock()
		delete(s.asked, p.id)
		s.mu.Unlock()
		return ErrSFUUnavailable
	}
	return nil
}

// spotlight shows a participant large to everybody, or no longer. One at a
// time: the SFU holds who, so it outlives a restart of the server.
func (s *Service) spotlight(ctx context.Context, m *Meeting, p *Participant, on bool) error {
	if p.State != StateAdmitted {
		return ErrNotAdmitted
	}
	if s.sfu == nil || !m.Live() {
		return ErrNotLive
	}
	room := RoomName(m.id, m.session)
	list, err := s.sfu.ListParticipants(ctx, room)
	if err != nil {
		return ErrSFUUnavailable
	}
	for _, rp := range list {
		want := ""
		if rp.ParticipantID() == p.ID && on {
			want = "1"
		} else if rp.ParticipantID() != p.ID && !on {
			continue
		}
		if rp.Attributes[AttributeSpotlight] == want {
			continue
		}
		if err := s.sfu.UpdateParticipant(ctx, room, rp.Identity, nil, map[string]string{AttributeSpotlight: want}); err != nil {
			s.log.Warn("the SFU did not take a spotlight", "meeting", m.ID, "err", err)
			return ErrSFUUnavailable
		}
	}
	return nil
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// removeFromRoom disconnects a participant from the room, browser or
// caller.
func (s *Service) removeFromRoom(ctx context.Context, room string, p *Participant) error {
	list, err := s.sfu.ListParticipants(ctx, room)
	if err != nil {
		return ErrSFUUnavailable
	}
	for _, rp := range list {
		if rp.ParticipantID() == p.ID {
			if err := s.sfu.RemoveParticipant(ctx, room, rp.Identity); err != nil {
				return ErrSFUUnavailable
			}
		}
	}
	return nil
}

// muteSources mutes the participant's published tracks of the sources.
func (s *Service) muteSources(ctx context.Context, room string, p *Participant, srcs []string) error {
	if s.sfu == nil {
		return ErrSFUOff
	}
	list, err := s.sfu.ListParticipants(ctx, room)
	if err != nil {
		return ErrSFUUnavailable
	}
	for _, rp := range list {
		if rp.ParticipantID() != p.ID {
			continue
		}
		for _, t := range rp.Tracks {
			if contains(srcs, t.Source) && !t.Muted {
				if err := s.sfu.MuteTrack(ctx, room, rp.Identity, t.SID); err != nil {
					return ErrSFUUnavailable
				}
			}
		}
	}
	return nil
}

func (s *Service) syncAttributes(ctx context.Context, m *Meeting, p *Participant) {
	if s.sfu == nil || !m.Live() || p.Via != ViaBrowser {
		return
	}
	if err := s.sfu.UpdateParticipant(ctx, RoomName(m.id, m.session), IdentityPrefix+p.ID, nil, attributesOf(p)); err != nil {
		s.log.Warn("the SFU did not take a participant's attributes", "meeting", m.ID, "err", err)
	}
}

// RaiseHand raises or lowers a participant's own hand.
func (s *Service) RaiseHand(ctx context.Context, m *Meeting, p *Participant, raised bool, ip string) error {
	if p.State != StateAdmitted {
		return ErrNotAdmitted
	}
	if p.HandRaised == raised {
		return nil
	}
	err := s.db.InTx(ctx, func(tx *store.Tx) error {
		if err := setHand(ctx, tx, p, raised); err != nil {
			return err
		}
		details := map[string]any{"participant_id": p.ID, "name": p.Name}
		if raised {
			return auditlog.Write(ctx, tx, ParticipantActor(p, ip), auditlog.Entry{Action: "meeting.hand_raised", TargetType: "meeting", TargetID: m.ID, DepartmentID: m.department, Details: details})
		}
		return auditlog.Write(ctx, tx, ParticipantActor(p, ip), auditlog.Entry{Action: "meeting.hand_lowered", TargetType: "meeting", TargetID: m.ID, DepartmentID: m.department, Details: details})
	})
	if err != nil {
		return err
	}
	s.syncAttributes(ctx, m, p)
	return nil
}

// ActOnMeeting carries out an organiser's action on the meeting.
// startedBy names who starts a recording.
func (s *Service) ActOnMeeting(ctx context.Context, m *Meeting, actor auditlog.Actor, startedBy, action string) (*Meeting, error) {
	now := s.now()
	audit := func(tx *store.Tx, e auditlog.Entry) error {
		e.TargetType, e.TargetID, e.DepartmentID = "meeting", m.ID, m.department
		return auditlog.Write(ctx, tx, actor, e)
	}
	switch action {
	case ActionLock, ActionUnlock:
		locked := action == ActionLock
		if m.Locked == locked {
			return m, nil
		}
		err := s.db.InTx(ctx, func(tx *store.Tx) error {
			if _, err := tx.Exec(ctx, `UPDATE meetings SET locked = ?, updated_at = ? WHERE id = ?`, b2i(locked), store.TimeValue(now), m.id); err != nil {
				return err
			}
			if locked {
				return audit(tx, auditlog.Entry{Action: "meeting.locked"})
			}
			return audit(tx, auditlog.Entry{Action: "meeting.unlocked"})
		})
		if err != nil {
			return nil, err
		}
		m.Locked = locked
		s.notify(ctx, m, Update{Kind: UpdateMeeting})
	case ActionAdmitAll:
		// As many as the participant limit leaves room for, first come first
		// in; the others wait on, and the answer says the meeting is full.
		s.admit.Lock()
		defer s.admit.Unlock()
		limit, waiting := s.MaxParticipants(ctx), 0
		err := s.db.InTx(ctx, func(tx *store.Tx) error {
			admitted, err := countAdmitted(ctx, tx, m)
			if err != nil {
				return err
			}
			res, err := tx.Exec(ctx, `UPDATE meeting_participants SET state = 'admitted', admitted_at = ? WHERE id IN (
				SELECT id FROM meeting_participants WHERE meeting_id = ? AND session = ? AND state = 'waiting' ORDER BY id LIMIT ?)`,
				store.TimeValue(now), m.id, m.session, max(limit-admitted, 0))
			if err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM meeting_participants WHERE meeting_id = ? AND session = ? AND state = 'waiting'`,
				m.id, m.session).Scan(&waiting); err != nil {
				return err
			}
			n, _ := res.RowsAffected()
			if n == 0 && waiting > 0 {
				return ErrFull
			}
			return audit(tx, auditlog.Entry{Action: "meeting.lobby_admitted_all", Details: map[string]any{"count": n}})
		})
		if err != nil {
			return nil, err
		}
		s.lobbyChanged(ctx, m, false)
		if waiting > 0 {
			return nil, ErrFull
		}
	case ActionEnd:
		if !m.Live() {
			return nil, ErrNotLive
		}
		if s.sfu != nil {
			if err := s.sfu.DeleteRoom(ctx, RoomName(m.id, m.session)); err != nil {
				return nil, ErrSFUUnavailable
			}
		}
		if err := s.stopRunningRecording(ctx, m); err != nil {
			s.log.Warn("a recording did not stop with its meeting", "meeting", m.ID, "err", err)
		}
		err := s.db.InTx(ctx, func(tx *store.Tx) error {
			if err := endSession(ctx, tx, m, now); err != nil {
				return err
			}
			return audit(tx, auditlog.Entry{Action: "meeting.ended"})
		})
		if err != nil {
			return nil, err
		}
		s.sweepFiles(ctx)
		s.tellOrganiser(ctx, m, false)
	case ActionRecordStart:
		if _, err := s.StartRecording(ctx, m, actor, startedBy); err != nil {
			return nil, err
		}
	case ActionRecordStop:
		if err := s.StopRecording(ctx, m, actor); err != nil {
			return nil, err
		}
	default:
		return nil, ErrActionInvalid
	}
	return Get(ctx, s.db, m.id)
}

// Chat is where a meeting's chat lives. The meeting's own table serves
// until the chat part takes it over with its conversations.
type Chat interface {
	Post(ctx context.Context, m *Meeting, p *Participant, body string) (Message, error)
	// List is what v sees of it.
	List(ctx context.Context, m *Meeting, v *Participant, after int64, limit int) ([]Message, error)
}

type tableChat struct{ s *Service }

func (c tableChat) Post(ctx context.Context, m *Meeting, p *Participant, body string) (Message, error) {
	return insertMessage(ctx, c.s.db, m, p, body, c.s.now())
}

func (c tableChat) List(ctx context.Context, m *Meeting, v *Participant, after int64, limit int) ([]Message, error) {
	list, err := Messages(ctx, c.s.db, m, after, limit)
	if err != nil {
		return nil, err
	}
	name, err := shown(ctx, c.s.db, m, v)
	if err != nil {
		return nil, err
	}
	for i := range list {
		list[i].Name = name(list[i].ParticipantID, list[i].Name)
	}
	return list, nil
}

// Chat is the meeting chat.
func (s *Service) Chat() Chat { return tableChat{s} }

// PostMessage puts a participant's message into the chat and sends it to
// everybody in the room.
func (s *Service) PostMessage(ctx context.Context, m *Meeting, p *Participant, body string) (Message, error) {
	if p.State != StateAdmitted {
		return Message{}, ErrNotAdmitted
	}
	if !m.Rights.Chat && !p.Organises() {
		return Message{}, ErrChatOff
	}
	body = strings.TrimSpace(body)
	if body == "" || utf8.RuneCountInString(body) > MaxMessage {
		return Message{}, ErrMessageInvalid
	}
	msg, err := s.Chat().Post(ctx, m, p, body)
	if err != nil {
		return Message{}, err
	}
	s.tellMessage(ctx, m, &msg)
	return msg, nil
}

// tellMessage sends a message into the room: where names are hidden without
// it, so that each browser reads it as its person may.
func (s *Service) tellMessage(ctx context.Context, m *Meeting, msg *Message) {
	if m.HideNames {
		msg = nil
	}
	s.notify(ctx, m, Update{Kind: UpdateChat, Message: msg})
}

// The kinds of updates the server sends into a room.
const (
	UpdateLobby = "lobby"
	// UpdateAskCamera goes to one participant only.
	UpdateAskCamera    = "ask_camera"
	UpdateParticipants = "participants"
	UpdateChat         = "chat"
	UpdateQuestions    = "questions"
	UpdatePolls        = "polls"
	UpdateShown        = "shown"
	UpdateStroke       = "stroke"
	UpdateErased       = "erased"
	UpdateMeeting      = "meeting"
	UpdateRecording    = "recording"
)

// UpdateTopic is the data topic of the server's updates in a room.
const UpdateTopic = "neopbx.update"

// Update tells the browsers in a room to read something again.
type Update struct {
	Kind    string   `json:"kind"`
	Message *Message `json:"message,omitempty"`
	// Name is who asks, for ask_camera.
	Name string `json:"name,omitempty"`
	// Shown and Page say what a stroke or an erased one is on.
	Shown  string  `json:"shown,omitempty"`
	Page   int     `json:"page,omitempty"`
	Stroke *Stroke `json:"stroke,omitempty"`
	Erased string  `json:"erased,omitempty"`
}

// notify sends an update into a live meeting's room; nothing happens when
// the SFU is off or the meeting not live.
func (s *Service) notify(ctx context.Context, m *Meeting, u Update) {
	if s.sfu == nil || !m.Live() {
		return
	}
	data, _ := json.Marshal(u)
	if err := s.sfu.SendData(ctx, RoomName(m.id, m.session), UpdateTopic, data); err != nil {
		s.log.Warn("an update did not reach the room", "meeting", m.ID, "kind", u.Kind, "err", err)
	}
}

// HandleEvent applies a webhook event of the SFU.
func (s *Service) HandleEvent(ctx context.Context, ev *Event) error {
	if ev.EgressInfo != nil && strings.HasPrefix(ev.Event, "egress_") {
		return s.egressEvent(ctx, ev.EgressInfo)
	}
	if ev.Room == nil {
		return nil
	}
	meetingID, session, ok := ParseRoomName(ev.Room.Name)
	if !ok {
		return nil
	}
	m, err := Get(ctx, s.db, meetingID)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	switch ev.Event {
	case "participant_joined", "participant_left":
		if ev.Participant == nil {
			return nil
		}
		joined := ev.Event == "participant_joined"
		pid, err := strconv.ParseInt(ev.Participant.ParticipantID(), 10, 64)
		if err != nil {
			return nil
		}
		p, err := GetParticipant(ctx, s.db, m.id, pid)
		if err != nil && !errors.Is(err, ErrParticipantNotFound) {
			return err
		}
		if err != nil || p.session != session || (joined && p.State != StateAdmitted) {
			// Nobody of this session, or someone removed, denied or gone who
			// came back with an old token.
			if joined && s.sfu != nil {
				return s.sfu.RemoveParticipant(ctx, ev.Room.Name, ev.Participant.Identity)
			}
			return nil
		}
		if err := setInRoom(ctx, s.db, m.id, p.id, joined); err != nil {
			return err
		}
		if !joined && p.Via == ViaPhone && p.State == StateAdmitted {
			// A caller who left the room hung up; a browser may come back.
			if err := setState(ctx, s.db, p, StateLeft, s.now()); err != nil {
				return err
			}
		}
		if session == m.session {
			s.notify(ctx, m, Update{Kind: UpdateParticipants})
			if p.Organises() {
				s.tellOrganiser(ctx, m, false)
			}
		}
	case "room_finished":
		if session != m.session || !m.Live() {
			return nil
		}
		if err := s.stopRunningRecording(ctx, m); err != nil {
			s.log.Warn("a recording did not stop with its meeting", "meeting", m.ID, "err", err)
		}
		defer s.sweepFiles(ctx)
		return s.db.InTx(ctx, func(tx *store.Tx) error {
			if err := endSession(ctx, tx, m, s.now()); err != nil {
				return err
			}
			return auditlog.Write(ctx, tx, auditlog.Actor{Via: auditlog.ViaSystem}, auditlog.Entry{Action: "meeting.ended", TargetType: "meeting",
				TargetID: m.ID, DepartmentID: m.department, Details: map[string]any{"reason": "empty"}})
		})
	}
	return nil
}

// Status is the state of the meetings' processes.
type Status struct {
	On     bool   `json:"on"`
	SFU    string `json:"sfu"`
	DialIn bool   `json:"dial_in"`
	// DialInState is DialInState's answer: off, ok, fence_down,
	// sip_unreachable or bus_unreachable
	DialInState string `json:"dial_in_state"`
	Recording   bool   `json:"recording"`
	Live        int    `json:"live_meetings"`
}

// fenced: where the install has a meetings fence, its mark is fresh and
// names LiveKit SIP's RTP ports
func (s *Service) fenced() bool {
	if s.settings.FenceMark == "" {
		return true
	}
	return meetingsfence.Marked(s.settings.FenceMark, s.settings.SIPRTPStart, s.settings.SIPRTPEnd, time.Now())
}

// The answers of DialInState.
const (
	DialInOff            = "off"
	DialInOK             = "ok"
	DialInFenceDown      = "fence_down"
	DialInSIPUnreachable = "sip_unreachable"
	DialInBusUnreachable = "bus_unreachable"
)

// DialInState says whether dial-in by phone works now (#2257): off when
// it is not set up; fence_down when the meetings fence has not written
// its table (the Docker install's, #2407), so LiveKit SIP does not start;
// sip_unreachable when LiveKit SIP takes no connection
// on its SIP port; bus_unreachable when LiveKit cannot answer for SIP,
// which it does over the bus (Valkey), or does not answer at all. The
// answer is kept for ten seconds.
func (s *Service) DialInState(ctx context.Context) string {
	if !s.settings.On || !s.settings.DialIn || s.sfu == nil {
		return DialInOff
	}
	s.mu.Lock()
	if s.dialIn != "" && s.now().Sub(s.dialInAt) < 10*time.Second {
		v := s.dialIn
		s.mu.Unlock()
		return v
	}
	s.mu.Unlock()
	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	state := DialInOK
	check := s.sipCheck
	if check == nil {
		check = func(ctx context.Context) error {
			var d net.Dialer
			c, err := d.DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(s.settings.SIPPort)))
			if err == nil {
				_ = c.Close()
			}
			return err
		}
	}
	if !s.fenced() {
		state = DialInFenceDown
	} else if err := check(cctx); err != nil {
		state = DialInSIPUnreachable
	} else if err := s.sfu.SIPReady(cctx); err != nil {
		state = DialInBusUnreachable
	}
	s.mu.Lock()
	s.dialIn, s.dialInAt = state, s.now()
	s.mu.Unlock()
	return state
}

// Status asks the SFU how it is and counts the live meetings the scope
// reaches.
func (s *Service) Status(ctx context.Context, scope access.Scope) (Status, error) {
	st := Status{On: s.settings.On, DialIn: s.settings.On && s.settings.DialIn, Recording: s.settings.On && s.settings.Recording, SFU: "off", DialInState: DialInOff}
	cond, args := scope.SQL("department_id")
	if err := s.db.QueryRow(ctx, `SELECT COUNT(*) FROM meetings WHERE live_since IS NOT NULL AND `+cond, args...).Scan(&st.Live); err != nil {
		return st, err
	}
	if s.sfu == nil {
		return st, nil
	}
	hctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := s.sfu.Health(hctx); err != nil {
		st.SFU = "unreachable"
	} else {
		st.SFU = "ok"
	}
	st.DialInState = s.DialInState(ctx)
	return st, nil
}
