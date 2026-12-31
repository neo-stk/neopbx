// Package chat is NeoPBX's team chat and the conversations with people
// outside the company that come through message channels (package
// chat/channel, SMS first). docs/chat.md describes the model.
//
// A conversation is one of four kinds:
//
//   - direct: two accounts, one conversation per pair;
//   - group: accounts in chat_members, each with a role (owner, admin,
//     member);
//   - department: everyone with a membership in the department, one per
//     department, made the first time a member lists conversations;
//   - external: a contact (an SMS sender) through a channel. It waits for
//     its destination (an extension, a ring group or a queue) until an
//     agent takes it, then belongs to that agent until it is closed.
//
// Who reads what is decided here (access.go), never in the routes. Team
// conversations are private to their members: no permission lets anyone
// else read them. External conversations follow chat.view (to be offered
// one and take it) and chat.edit (to supervise them) in the
// conversation's department.
package chat

import (
	"errors"
	"net/http"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
)

// The kinds of conversation.
const (
	KindDirect     = "direct"
	KindGroup      = "group"
	KindDepartment = "department"
	KindExternal   = "external"
)

// The states of a conversation. Team conversations are always open; an
// external one is waiting, active (someone took it) or closed.
const (
	StateOpen    = "open"
	StateWaiting = "waiting"
	StateActive  = "active"
	StateClosed  = "closed"
)

// The roles of a group member.
const (
	RoleOwner  = "owner"
	RoleAdmin  = "admin"
	RoleMember = "member"
)

// Who wrote a message.
const (
	AuthorAccount = "account"
	AuthorContact = "contact"
	AuthorSystem  = "system"
)

// The directions and delivery states of a message on an external
// conversation.
const (
	DirectionIn  = "in"
	DirectionOut = "out"

	DeliveryQueued    = "queued"
	DeliverySent      = "sent"
	DeliveryDelivered = "delivered"
	DeliveryFailed    = "failed"

	// deliverySending is a queued message the outbox is handing over. It is
	// stored before the provider hears of it, so nobody changes it any more
	// and no second try starts after a crash. The API answers it as queued.
	deliverySending = "sending"
)

// DeliveryUnknown is the delivery_error of a failed message that may have
// gone out all the same: no answer said so, or the server stopped before it
// came. It is not sent again.
const DeliveryUnknown = "outcome_unknown"

// The destination kinds an external conversation can wait for.
var destinationKinds = []string{calling.KindExtension, "ring_group", "queue"}

// Limits of what people send.
const (
	MaxBodyRunes     = 4000
	MaxTitleRunes    = 80
	MaxGroupMembers  = 200
	MaxAttachments   = 10
	PreviewRunes     = 140
	MaxSearchRunes   = 100
	MaxQuickReply    = 2000
	MaxCategoryRunes = 60
)

// Party is who wrote a message: an account, a contact, or the system.
type Party struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ReplyRef is the message another one answers.
type ReplyRef struct {
	ID         string `json:"id"`
	AuthorName string `json:"author_name"`
	Preview    string `json:"preview"`
	Deleted    bool   `json:"deleted"`
}

// Mention is an account a message names with @username.
type Mention struct {
	AccountID string `json:"account_id"`
	Username  string `json:"username"`
}

// SystemLine is a line the server writes into a conversation ("Ben took
// the conversation"): a code the apps translate as chat.system.<code>,
// with its values.
type SystemLine struct {
	Code string            `json:"code"`
	Vars map[string]string `json:"vars"`
}

// File is an attachment as the API answers it.
type File struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	MediaType string `json:"media_type"`
	SizeBytes int64  `json:"size_bytes"`
	Width     *int   `json:"width"`
	Height    *int   `json:"height"`
	URL       string `json:"url"`
}

// Message is one message as the API and the live events answer it. It
// is the same for everyone who may read it.
type Message struct {
	ID             string      `json:"id"`
	ConversationID string      `json:"conversation_id"`
	Author         Party       `json:"author"`
	Body           string      `json:"body"`
	ReplyTo        *ReplyRef   `json:"reply_to"`
	Attachments    []File      `json:"attachments"`
	Mentions       []Mention   `json:"mentions"`
	System         *SystemLine `json:"system"`
	ClientID       string      `json:"client_id"`
	Direction      string      `json:"direction"`
	Delivery       string      `json:"delivery"`
	DeliveryError  string      `json:"delivery_error"`
	CreatedAt      httpx.Time  `json:"created_at"`
	EditedAt       *httpx.Time `json:"edited_at"`
	Deleted        bool        `json:"deleted"`
	// EditableUntil is when the author can no longer change the text;
	// null when nobody can (a system line, a deleted message, a message a
	// channel already took).
	EditableUntil *httpx.Time `json:"editable_until"`

	authorID int64
	internal int64
}

// AuthorAccountID is the account that wrote the message, 0 for none.
func (m Message) AuthorAccountID() int64 { return m.authorID }

// Person is an account as chat shows it. Extension and ExtensionID are
// empty when the account has no extension.
type Person struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	Name        string `json:"name"`
	Extension   string `json:"extension"`
	ExtensionID string `json:"extension_id"`
}

// Contact is a person outside the company. OptedOut and OptedOutAt are
// the person's opt-out (STOP) of the conversation's number in a
// conversation, and of one of the numbers the contact has conversations on
// in the contacts list: an opt-out belongs to our number and the person's
// (mayText), not to a department.
type Contact struct {
	ID           string      `json:"id"`
	DepartmentID string      `json:"department_id"`
	Channel      string      `json:"channel"`
	Address      string      `json:"address"`
	Name         string      `json:"name"`
	OptedOut     bool        `json:"opted_out"`
	OptedOutAt   *httpx.Time `json:"opted_out_at"`
	CreatedAt    httpx.Time  `json:"created_at"`
	UpdatedAt    httpx.Time  `json:"updated_at"`
}

// Preview is the newest message of a conversation in a list.
type Preview struct {
	ID         string      `json:"id"`
	AuthorName string      `json:"author_name"`
	Text       string      `json:"text"`
	System     *SystemLine `json:"system"`
	Files      int         `json:"files"`
	Deleted    bool        `json:"deleted"`
	CreatedAt  httpx.Time  `json:"created_at"`
}

// Conversation is a conversation as one viewer sees it: the title of a
// direct conversation is the other person's name, the counts and the
// abilities are the viewer's. OfferedTo is the agent a queue offers the
// waiting chat to now (#523), shown to supervisors and to that agent,
// for whom OfferedToMe is set.
type Conversation struct {
	ID              string               `json:"id"`
	Kind            string               `json:"kind"`
	Title           string               `json:"title"`
	DepartmentID    *string              `json:"department_id"`
	State           string               `json:"state"`
	Channel         string               `json:"channel"`
	ChannelAddress  string               `json:"channel_address"`
	Contact         *Contact             `json:"contact"`
	Peer            *Person              `json:"peer"`
	Assignee        *Person              `json:"assignee"`
	OfferedTo       *Person              `json:"offered_to"`
	OfferedToMe     bool                 `json:"offered_to_me"`
	Destination     *calling.Destination `json:"destination"`
	DestinationName string               `json:"destination_name"`
	MemberCount     int                  `json:"member_count"`
	Role            string               `json:"role"`
	Muted           bool                 `json:"muted"`
	LastMessage     *Preview             `json:"last_message"`
	LastMessageAt   *httpx.Time          `json:"last_message_at"`
	UnreadCount     int                  `json:"unread_count"`
	LastReadID      string               `json:"last_read_id"`
	ClosedAt        *httpx.Time          `json:"closed_at"`
	Can             Abilities            `json:"can"`
	CreatedAt       httpx.Time           `json:"created_at"`
	UpdatedAt       httpx.Time           `json:"updated_at"`
	row             conversationRow      `json:"-"`
	access          Access               `json:"-"`
}

// Abilities say what the viewer may do with a conversation. Decline
// hands a chat the queue offers the viewer on to the next agent (#523).
type Abilities struct {
	Write    bool `json:"write"`
	Manage   bool `json:"manage"`
	Take     bool `json:"take"`
	Decline  bool `json:"decline"`
	Transfer bool `json:"transfer"`
	Close    bool `json:"close"`
	Reopen   bool `json:"reopen"`
	Delete   bool `json:"delete"`
	Leave    bool `json:"leave"`
}

// Member is a member of a conversation.
type Member struct {
	Person
	Role       string      `json:"role"`
	Online     bool        `json:"online"`
	LastReadID string      `json:"last_read_id"`
	JoinedAt   *httpx.Time `json:"joined_at"`
}

// QuickReply is a prepared answer for conversations with contacts.
type QuickReply struct {
	ID           string     `json:"id"`
	DepartmentID *string    `json:"department_id"`
	Category     string     `json:"category"`
	Language     string     `json:"language"`
	Title        string     `json:"title"`
	Body         string     `json:"body"`
	CanEdit      bool       `json:"can_edit"`
	CreatedAt    httpx.Time `json:"created_at"`
	UpdatedAt    httpx.Time `json:"updated_at"`
}

// Problem is a refusal with its HTTP status and code; each code has the
// text api_errors.<code> in the language files.
type Problem struct {
	Status int
	Code   string
}

func (p *Problem) Error() string { return "chat: " + p.Code }

// AsProblem returns the Problem in err, if there is one.
func AsProblem(err error) (*Problem, bool) {
	var p *Problem
	ok := errors.As(err, &p)
	return p, ok
}

func problem(status int, code string) *Problem { return &Problem{Status: status, Code: code} }

// The refusals of the package.
var (
	ErrNotFound           = problem(http.StatusNotFound, "chat_conversation_not_found")
	ErrMessageNotFound    = problem(http.StatusNotFound, "chat_message_not_found")
	ErrFileNotFound       = problem(http.StatusNotFound, "chat_file_not_found")
	ErrPersonNotFound     = problem(http.StatusNotFound, "chat_person_not_found")
	ErrQuickReplyNotFound = problem(http.StatusNotFound, "chat_quick_reply_not_found")
	ErrContactNotFound    = problem(http.StatusNotFound, "chat_contact_not_found")
	ErrForbidden          = problem(http.StatusForbidden, "permission_denied")
	ErrKindInvalid        = problem(http.StatusBadRequest, "chat_kind_invalid")
	ErrBodyEmpty          = problem(http.StatusBadRequest, "chat_body_empty")
	ErrBodyTooLong        = problem(http.StatusBadRequest, "chat_body_too_long")
	ErrTitleInvalid       = problem(http.StatusBadRequest, "chat_title_invalid")
	ErrMembersInvalid     = problem(http.StatusBadRequest, "chat_members_invalid")
	ErrTooManyMembers     = problem(http.StatusBadRequest, "chat_too_many_members")
	ErrSelf               = problem(http.StatusBadRequest, "chat_self")
	ErrRoleInvalid        = problem(http.StatusBadRequest, "chat_role_invalid")
	ErrLastOwner          = problem(http.StatusConflict, "chat_last_owner")
	ErrReplyInvalid       = problem(http.StatusBadRequest, "chat_reply_invalid")
	ErrTooManyAttachments = problem(http.StatusBadRequest, "chat_too_many_attachments")
	ErrAttachmentInvalid  = problem(http.StatusBadRequest, "chat_attachment_invalid")
	ErrEditWindow         = problem(http.StatusConflict, "chat_edit_window_over")
	ErrNotEditable        = problem(http.StatusConflict, "chat_message_not_editable")
	ErrClosed             = problem(http.StatusConflict, "chat_conversation_closed")
	ErrNotClosed          = problem(http.StatusConflict, "chat_conversation_open")
	ErrNotExternal        = problem(http.StatusConflict, "chat_not_external")
	ErrTaken              = problem(http.StatusConflict, "chat_conversation_taken")
	ErrDestinationInvalid = problem(http.StatusBadRequest, "chat_destination_invalid")
	ErrTransferTarget     = problem(http.StatusBadRequest, "chat_transfer_target_invalid")
	ErrCrossesCompanies   = problem(http.StatusBadRequest, "chat_crosses_companies")
	ErrSearchInvalid      = problem(http.StatusBadRequest, "chat_search_invalid")
	ErrFileTooLarge       = problem(http.StatusRequestEntityTooLarge, "chat_file_too_large")
	ErrFileType           = problem(http.StatusUnsupportedMediaType, "chat_file_type_refused")
	ErrFileInfected       = problem(http.StatusUnprocessableEntity, "chat_file_infected")
	// ErrFilesAway: the drive with the chat's files is away and would cover a
	// new one once it is back.
	ErrFilesAway           = problem(http.StatusConflict, "chat_drive_away")
	ErrScanFailed          = problem(http.StatusServiceUnavailable, "chat_scan_failed")
	ErrUploadMissing       = problem(http.StatusBadRequest, "chat_upload_missing")
	ErrOptedOut            = problem(http.StatusConflict, "chat_contact_opted_out")
	ErrNoNumber            = problem(http.StatusConflict, "chat_contact_no_number")
	ErrNotReachable        = problem(http.StatusConflict, "chat_contact_not_reachable")
	ErrChannelOff          = problem(http.StatusConflict, "chat_channel_off")
	ErrNumberInvalid       = problem(http.StatusBadRequest, "chat_number_invalid")
	ErrSMSCallInstead      = problem(http.StatusBadRequest, "chat_sms_call_instead")
	ErrSMSNotAllowed       = problem(http.StatusBadRequest, "chat_sms_not_allowed")
	ErrSMSNumberNotFound   = problem(http.StatusNotFound, "chat_sms_number_not_found")
	ErrSMSNumberTaken      = problem(http.StatusConflict, "chat_sms_number_taken")
	ErrDIDNotFound         = problem(http.StatusBadRequest, "chat_did_invalid")
	ErrSettingsInvalid     = problem(http.StatusBadRequest, "chat_settings_invalid")
	ErrQuickReplyInvalid   = problem(http.StatusBadRequest, "chat_quick_reply_invalid")
	ErrExportFormatInvalid = problem(http.StatusBadRequest, "chat_export_format_invalid")
	ErrMailAddressInvalid  = problem(http.StatusBadRequest, "chat_mail_address_invalid")
	ErrMailOff             = problem(http.StatusConflict, "mail_not_configured")
	// ErrScheduleInvalid refuses an SMS number's office hours with the
	// code and words a DID's get.
	ErrScheduleInvalid = problem(http.StatusBadRequest, "schedule_invalid")
)

// ErrArchiveTargetInvalid refuses an archive target that is no backup
// target.
var ErrArchiveTargetInvalid = problem(http.StatusBadRequest, "chat_archive_target_invalid")

// ErrNotOffered refuses to decline a chat the queue does not offer the
// viewer now (#523).
var ErrNotOffered = problem(http.StatusConflict, "chat_not_offered")

// ErrArchiveTargetOff refuses a backup target that is turned off.
var ErrArchiveTargetOff = problem(http.StatusBadRequest, "chat_archive_target_off")

func runes(s string) int { return utf8.RuneCountInString(s) }

// cut shortens s to n runes.
func cut(s string, n int) string {
	if runes(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n-1]) + "…"
}
