// Package meetings holds NeoPBX's video meetings (docs/meetings.md): the
// meetings and their participants in the store, the rules of the lobby,
// roles and rights, the tokens and the configuration of the SFU
// (LiveKit), invitations as iCalendar files, and the call engine's side
// of dial-in and dial-out.
//
// The server decides everything; the SFU only carries media. A browser
// gets an SFU token only after the server admitted its participant, and
// the token carries exactly the rights the participant's role and the
// meeting's profile allow.
package meetings

import (
	"errors"
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
)

// The kinds of meetings.
const (
	// KindPersonal is a person's own room: always there, one per account.
	KindPersonal = "personal"
	// KindScheduled has a start and an end and invitees.
	KindScheduled = "scheduled"
	// KindInstant is started now; it closes for good when it ends.
	KindInstant = "instant"
)

// The profiles of a meeting (MEET-07).
const (
	// ProfileMeeting lets participants speak, show video and share their
	// screen as the meeting's rights say.
	ProfileMeeting = "meeting"
	// ProfileWebinar lets only the organisers speak and share; the others
	// watch and chat.
	ProfileWebinar = "webinar"
)

// The roles in a meeting.
const (
	RoleOrganiser   = "organiser"
	RoleCoOrganiser = "co_organiser"
	RoleParticipant = "participant"
)

// The states of a participant.
const (
	StateWaiting  = "waiting"
	StateAdmitted = "admitted"
	StateDenied   = "denied"
	StateRemoved  = "removed"
	StateLeft     = "left"
)

// How a participant takes part.
const (
	ViaBrowser = "browser"
	ViaPhone   = "phone"
)

// Limits of the texts people type.
const (
	MaxTitle       = 200
	MaxDescription = 4000
	MaxName        = 80
	MaxMessage     = 2000
	MaxQuestion    = 500
	MaxPollOption  = 200
	MaxInvitees    = 200
	// PasscodeMin and PasscodeMax bound a passcode: digits only, so a
	// caller can type it on a phone.
	PasscodeMin = 4
	PasscodeMax = 10
	// NumberDigits is the length of a meeting number.
	NumberDigits = 9
)

// Rights are what participants (not organisers) may send in a meeting.
type Rights struct {
	Audio       bool `json:"audio"`
	Video       bool `json:"video"`
	ScreenShare bool `json:"screen_share"`
	Chat        bool `json:"chat"`
}

// Person names an account.
type Person struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Invitee is someone a meeting invites by mail.
type Invitee struct {
	Email     string     `json:"email"`
	Name      string     `json:"name"`
	AccountID *string    `json:"account_id"`
	Role      string     `json:"role"`
	InvitedAt httpx.Time `json:"invited_at"`
}

// Meeting is a meeting as the API answers it.
type Meeting struct {
	ID               string  `json:"id"`
	DepartmentID     string  `json:"department_id"`
	Organiser        *Person `json:"organiser"`
	Kind             string  `json:"kind"`
	Title            string  `json:"title"`
	Description      string  `json:"description"`
	Link             string  `json:"link"`
	URL              string  `json:"url"`
	Number           string  `json:"number"`
	HasPasscode      bool    `json:"has_passcode"`
	Passcode         *string `json:"passcode"`
	Profile          string  `json:"profile"`
	Lobby            bool    `json:"lobby"`
	Locked           bool    `json:"locked"`
	WaitForOrganiser bool    `json:"wait_for_organiser"`
	AllowGuests      bool    `json:"allow_guests"`
	// HideNames keeps the participants' names from each other (names.go).
	HideNames bool       `json:"hide_names"`
	Rights    Rights     `json:"rights"`
	StartsAt  httpx.Time `json:"starts_at"`
	EndsAt    httpx.Time `json:"ends_at"`
	TimeZone  string     `json:"time_zone"`
	LiveSince httpx.Time `json:"live_since"`
	EndedAt   httpx.Time `json:"ended_at"`
	Invitees  []Invitee  `json:"invitees"`
	CreatedAt httpx.Time `json:"created_at"`
	UpdatedAt httpx.Time `json:"updated_at"`

	id          int64
	department  int64
	organiserID int64
	session     int64
	sealed      string
}

// RowID is the meeting's id in the store.
func (m *Meeting) RowID() int64 { return m.id }

// Department is the meeting's department.
func (m *Meeting) Department() int64 { return m.department }

// OrganiserID is the organiser's account, 0 when the account is gone.
func (m *Meeting) OrganiserID() int64 { return m.organiserID }

// Session is the meeting's current session.
func (m *Meeting) Session() int64 { return m.session }

// Live reports whether the meeting is being held now.
func (m *Meeting) Live() bool { return !m.LiveSince.IsZero() }

// Closed reports whether an ad hoc meeting ended for good.
func (m *Meeting) Closed() bool { return m.Kind == KindInstant && !m.EndedAt.IsZero() }

// Participant is one person in one session of a meeting.
type Participant struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Role        string  `json:"role"`
	State       string  `json:"state"`
	Via         string  `json:"via"`
	AccountID   *string `json:"account_id"`
	PhoneNumber string  `json:"phone_number"`
	HandRaised  bool    `json:"hand_raised"`
	InRoom      bool    `json:"in_room"`
	// RecordingUnheard: a caller who stays muted, as they have not heard yet
	// that the meeting is recorded (MarkUnheard).
	RecordingUnheard bool       `json:"recording_unheard"`
	CreatedAt        httpx.Time `json:"created_at"`
	AdmittedAt       httpx.Time `json:"admitted_at"`
	LeftAt           httpx.Time `json:"left_at"`

	id        int64
	meetingID int64
	session   int64
	accountID int64
	guestKey  string // what their browser sent as they joined
	// place is what stands for the name of a caller whose name the others do
	// not see, '' while they see it.
	place string
}

// RowID is the participant's id in the store.
func (p *Participant) RowID() int64 { return p.id }

// Account is the participant's account, 0 for a guest or a caller.
func (p *Participant) Account() int64 { return p.accountID }

// Organises reports whether the participant may run the meeting.
func (p *Participant) Organises() bool {
	return p.Role == RoleOrganiser || p.Role == RoleCoOrganiser
}

// Message is one chat message of a meeting.
type Message struct {
	ID            string  `json:"id"`
	ParticipantID *string `json:"participant_id"`
	Name          string  `json:"name"`
	Body          string  `json:"body"`
	// File is what was sent with the message, or instead of a text (files.go).
	File      *File      `json:"file"`
	CreatedAt httpx.Time `json:"created_at"`
}

// Recording is one recording of a meeting.
type Recording struct {
	ID         string     `json:"id"`
	MeetingID  string     `json:"meeting_id"`
	State      string     `json:"state"`
	SizeBytes  int64      `json:"size_bytes"`
	DurationMs int64      `json:"duration_ms"`
	StartedBy  string     `json:"started_by"`
	Error      string     `json:"error"`
	StartedAt  httpx.Time `json:"started_at"`
	EndedAt    httpx.Time `json:"ended_at"`

	id         int64
	meetingID  int64
	department int64
	egressID   string
	file       string
}

// File is the recording's file name in the recordings folder, "" until
// the egress wrote it.
func (r *Recording) File() string { return r.file }

// Department is the recording's department.
func (r *Recording) Department() int64 { return r.department }

// The states of a recording.
const (
	RecordingStarting  = "starting"
	RecordingRecording = "recording"
	RecordingDone      = "done"
	RecordingFailed    = "failed"
)

// Problem is a refusal with its HTTP status and code; each code has the
// text api_errors.<code> in every language file.
type Problem struct {
	Status int
	Code   string
}

func (p *Problem) Error() string { return "meetings: " + p.Code }

// AsProblem returns the Problem in err, if there is one.
func AsProblem(err error) (*Problem, bool) {
	var p *Problem
	ok := errors.As(err, &p)
	return p, ok
}

func invalid(code string) *Problem { return &Problem{Status: http.StatusBadRequest, Code: code} }

// The refusals of the package.
var (
	ErrNotFound            = &Problem{Status: http.StatusNotFound, Code: "meeting_not_found"}
	ErrParticipantNotFound = &Problem{Status: http.StatusNotFound, Code: "meeting_participant_not_found"}
	ErrRecordingNotFound   = &Problem{Status: http.StatusNotFound, Code: "meeting_recording_not_found"}
	ErrTitleMissing        = invalid("meeting_title_missing")
	ErrTextTooLong         = invalid("meeting_text_too_long")
	ErrKindInvalid         = invalid("meeting_kind_invalid")
	ErrProfileInvalid      = invalid("meeting_profile_invalid")
	ErrTimesInvalid        = invalid("meeting_times_invalid")
	ErrTimeZoneInvalid     = invalid("meeting_time_zone_invalid")
	ErrPasscodeInvalid     = invalid("meeting_passcode_invalid")
	ErrInviteeInvalid      = invalid("meeting_invitee_invalid")
	ErrNameMissing         = invalid("meeting_name_missing")
	ErrMessageInvalid      = invalid("meeting_message_invalid")
	ErrActionInvalid       = invalid("meeting_action_invalid")
	ErrNoDepartment        = &Problem{Status: http.StatusConflict, Code: "meeting_no_department"}
	ErrPasscodeWrong       = &Problem{Status: http.StatusForbidden, Code: "meeting_passcode_wrong"}
	ErrPasscodeAttempts    = &Problem{Status: http.StatusTooManyRequests, Code: "meeting_passcode_attempts"}
	ErrGuestsNotAllowed    = &Problem{Status: http.StatusForbidden, Code: "meeting_guests_not_allowed"}
	ErrLocked              = &Problem{Status: http.StatusForbidden, Code: "meeting_locked"}
	ErrClosed              = &Problem{Status: http.StatusGone, Code: "meeting_closed"}
	ErrLobbyFull           = &Problem{Status: http.StatusConflict, Code: "meeting_lobby_full"}
	ErrFull                = &Problem{Status: http.StatusConflict, Code: "meeting_full"}
	ErrKeyInvalid          = &Problem{Status: http.StatusUnauthorized, Code: "meeting_key_invalid"}
	ErrNotAdmitted         = &Problem{Status: http.StatusForbidden, Code: "meeting_not_admitted"}
	ErrNotOrganiser        = &Problem{Status: http.StatusForbidden, Code: "meeting_not_organiser"}
	ErrChatOff             = &Problem{Status: http.StatusForbidden, Code: "meeting_chat_off"}
	ErrPersonalKept        = &Problem{Status: http.StatusConflict, Code: "meeting_personal_kept"}
	ErrOrganiserKept       = &Problem{Status: http.StatusConflict, Code: "meeting_organiser_kept"}
	ErrSFUOff              = &Problem{Status: http.StatusServiceUnavailable, Code: "meetings_off"}
	ErrSFUUnavailable      = &Problem{Status: http.StatusServiceUnavailable, Code: "meetings_sfu_unavailable"}
	ErrRecordingOff        = &Problem{Status: http.StatusConflict, Code: "meeting_recording_off"}
	ErrRecordingRunning    = &Problem{Status: http.StatusConflict, Code: "meeting_recording_running"}
	ErrRecordingNotRunning = &Problem{Status: http.StatusConflict, Code: "meeting_recording_not_running"}
	// ErrFilesAway: a recording is not deleted while the drive with them is
	// away. Its file would come back with the drive, and nothing would name it.
	ErrFilesAway = &Problem{Status: http.StatusConflict, Code: "meeting_files_away"}
	// ErrNoRoom: the drive with the recordings is away, and the server's own
	// disk is too full for one that waits for it.
	// ErrCallersUntold: a recording did not start, as a caller by phone could
	// neither be told nor be kept out of it.
	ErrCallersUntold = &Problem{Status: http.StatusConflict, Code: "meeting_recording_callers_untold"}
	ErrNoRoom        = &Problem{Status: http.StatusConflict, Code: "meeting_recording_no_room"}
	// ErrCheckLimit: too many self tests from an address, or at once
	ErrCheckLimit = &Problem{Status: http.StatusTooManyRequests, Code: "meeting_check_limit"}
	// ErrCameraAsked: somebody asked them within the last minute
	ErrCameraAsked      = &Problem{Status: http.StatusTooManyRequests, Code: "meeting_camera_asked"}
	ErrNamesLive        = &Problem{Status: http.StatusConflict, Code: "meeting_names_live"}
	ErrQuestionInvalid  = invalid("meeting_question_invalid")
	ErrQuestionNotFound = &Problem{Status: http.StatusNotFound, Code: "meeting_question_not_found"}
	ErrQuestionsLimit   = &Problem{Status: http.StatusTooManyRequests, Code: "meeting_questions_limit"}
	ErrPollInvalid      = invalid("meeting_poll_invalid")
	ErrPollNotFound     = &Problem{Status: http.StatusNotFound, Code: "meeting_poll_not_found"}
	ErrPollClosed       = &Problem{Status: http.StatusConflict, Code: "meeting_poll_closed"}
	ErrPollsLimit       = &Problem{Status: http.StatusConflict, Code: "meeting_polls_limit"}
	ErrVoted            = &Problem{Status: http.StatusConflict, Code: "meeting_poll_voted"}
	ErrVoteInvalid      = invalid("meeting_vote_invalid")
	ErrFileMissing      = invalid("chat_upload_missing")
	ErrFileType         = &Problem{Status: http.StatusUnsupportedMediaType, Code: "chat_file_type_refused"}
	ErrFileTooLarge     = &Problem{Status: http.StatusRequestEntityTooLarge, Code: "chat_file_too_large"}
	ErrFileInfected     = &Problem{Status: http.StatusUnprocessableEntity, Code: "chat_file_infected"}
	ErrFileUnchecked    = &Problem{Status: http.StatusServiceUnavailable, Code: "chat_scan_failed"}
	ErrFilesFull        = &Problem{Status: http.StatusConflict, Code: "meeting_files_full"}
	ErrFileNotFound     = &Problem{Status: http.StatusNotFound, Code: "chat_file_not_found"}
	ErrShowOff          = &Problem{Status: http.StatusForbidden, Code: "meeting_show_off"}
	ErrShowBusy         = &Problem{Status: http.StatusConflict, Code: "meeting_show_busy"}
	ErrNothingShown     = &Problem{Status: http.StatusNotFound, Code: "meeting_nothing_shown"}
	ErrShowKind         = &Problem{Status: http.StatusUnsupportedMediaType, Code: "meeting_show_kind"}
	ErrShowUnreadable   = &Problem{Status: http.StatusUnprocessableEntity, Code: "meeting_show_unreadable"}
	ErrShowPages        = &Problem{Status: http.StatusUnprocessableEntity, Code: "meeting_show_pages"}
	ErrNoPDF            = &Problem{Status: http.StatusConflict, Code: "meeting_show_no_pdf"}
	ErrPageNotFound     = &Problem{Status: http.StatusNotFound, Code: "meeting_page_not_found"}
	ErrStrokeInvalid    = invalid("meeting_stroke_invalid")
	ErrShowSize         = &Problem{Status: http.StatusUnprocessableEntity, Code: "avatar_size"}
	ErrStrokesShare     = &Problem{Status: http.StatusConflict, Code: "meeting_strokes_share"}
	ErrStrokesFast      = &Problem{Status: http.StatusTooManyRequests, Code: "meeting_strokes_fast"}
	ErrStrokesFull      = &Problem{Status: http.StatusConflict, Code: "meeting_strokes_full"}
	ErrNotLive          = &Problem{Status: http.StatusConflict, Code: "meeting_not_live"}
	ErrDialOutOff       = &Problem{Status: http.StatusConflict, Code: "meeting_dial_out_off"}
	ErrDialOutRefused   = &Problem{Status: http.StatusForbidden, Code: "meeting_dial_out_refused"}
	// ErrNoPhoneOnline: none of the person's own phones is online to ring.
	ErrNoPhoneOnline = &Problem{Status: http.StatusConflict, Code: "meeting_no_phone_online"}
	// ErrPhoneJoinBusy: the person's phone rings for the meeting already, or
	// they are in it by phone.
	ErrPhoneJoinBusy = &Problem{Status: http.StatusConflict, Code: "meeting_phone_join_busy"}
	ErrNumberInvalid = invalid("meeting_number_invalid")
	ErrMailOff       = &Problem{Status: http.StatusConflict, Code: "meeting_mail_off"}
	ErrNoInvitees    = &Problem{Status: http.StatusConflict, Code: "meeting_no_invitees"}
	// ErrInvitationsNeedAddress refuses invitations by mail while no
	// console address is set: their links are never built from a request.
	ErrInvitationsNeedAddress = &Problem{Status: http.StatusConflict, Code: "meeting_invitations_need_address"}
)
