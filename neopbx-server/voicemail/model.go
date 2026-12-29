// Package voicemail is NeoPBX's own voicemail: boxes for extensions and
// shared boxes with a number of their own, the engine applications that
// take a message and run the dial-in menu, greetings, messages with their
// files in the media folder and their metadata in the store, the message
// lamp, delivery by mail, retention and quotas. docs/voicemail.md
// describes the model.
//
// The engine side never waits for the database in its loop: it reads the
// boxes from a snapshot and hands every write and every read of messages
// to Call.Background.
package voicemail

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
)

// The destination kinds this package adds. A "voicemail" destination is a
// box (its id), and the caller leaves a message there; a
// "voicemail_menu" destination is the dial-in menu, which asks for the
// box and the PIN (its id is empty, or a box to log in to).
const (
	KindVoicemail = "voicemail"
	KindMenu      = "voicemail_menu"
)

// NumberKind is the kind of a shared box's number in the number space.
const NumberKind = KindVoicemail

// SegmentKind is the call journal's segment while a caller leaves a
// message or someone listens in the menu.
const SegmentKind = "voicemail"

// The kinds of box.
const (
	BoxExtension = "extension"
	BoxShared    = "shared"
)

// The kinds of greeting.
const (
	GreetingUnavailable = "unavailable"
	GreetingBusy        = "busy"
	GreetingTemporary   = "temporary"
	GreetingName        = "name"
)

// GreetingKinds are the kinds of greeting in the order the console shows
// them.
var GreetingKinds = []string{GreetingUnavailable, GreetingBusy, GreetingTemporary, GreetingName}

// The ways a box sends its messages by mail.
const (
	// DeliveryNone sends no mail.
	DeliveryNone = "none"
	// DeliveryNotify sends a mail with a link to the message.
	DeliveryNotify = "notify"
	// DeliveryAttach sends the recording along.
	DeliveryAttach = "attach"
	// DeliveryAttachDelete sends the recording along and deletes the
	// message once the mail is queued.
	DeliveryAttachDelete = "attach_delete"
)

// Deliveries lists the ways in order.
var Deliveries = []string{DeliveryNone, DeliveryNotify, DeliveryAttach, DeliveryAttachDelete}

// Why the caller reached the box; it picks the greeting.
const (
	ReasonUnavailable = "unavailable"
	ReasonBusy        = "busy"
	// ReasonDirect is a caller who dialled the box itself (a shared
	// box's number, the leave-a-message code).
	ReasonDirect = "direct"
)

// Box is a voicemail box.
type Box struct {
	ID           int64  `json:"id,string"`
	Kind         string `json:"kind"`
	DepartmentID int64  `json:"department_id,string"`
	AccountID    int64  `json:"-"`
	// ExtensionID is the extension of a box of kind extension.
	ExtensionID *int64 `json:"extension_id,string"`
	// Number is the extension's number or the shared box's own number.
	Number  string `json:"number"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
	// TakeUnanswered takes the calls of the box's extension that nobody
	// answered and no forwarding rule took.
	TakeUnanswered bool `json:"take_unanswered"`
	// PINSet says whether the box has a PIN; the PIN itself is never
	// answered.
	PINSet bool `json:"pin_set"`
	// LockedUntil is the end of a lockout after wrong PINs.
	LockedUntil *httpx.Time `json:"locked_until"`
	// SkipPINOwnDevice lets the extension's own devices into the menu
	// without the PIN.
	SkipPINOwnDevice bool `json:"skip_pin_own_device"`
	// PlayCallerID and PlayReceivedAt say the caller's number and when
	// the message came before it plays in the menu.
	PlayCallerID   bool `json:"play_caller_id"`
	PlayReceivedAt bool `json:"play_received_at"`
	// Language is the language of what the box says; "" follows the
	// department and the server.
	Language string `json:"language"`
	// TemporaryGreeting plays the temporary greeting instead of the
	// others while it is on; TemporaryUntil ends it.
	TemporaryGreeting bool        `json:"temporary_greeting"`
	TemporaryUntil    *httpx.Time `json:"temporary_until"`
	// Delivery is how messages go out by mail; MailAddress is where to,
	// "" for the address of the extension's account.
	Delivery    string `json:"delivery"`
	MailAddress string `json:"mail_address"`
	// Operator is where a caller goes who presses 0 during the greeting;
	// empty for nowhere.
	Operator calling.Destination `json:"operator"`
	// MaxMessages is how many messages the box keeps; 0 takes the
	// server's setting.
	MaxMessages int `json:"max_messages"`
	// DialOut lets the dial-in menu call any number with the rights of the
	// box's extension. Off by default: whoever knows the PIN can then make
	// the server place outside calls.
	DialOut bool `json:"dial_out"`
	// Transcripts is whether its messages get a transcript: server, on or
	// off (calling.TranscriptChoices, #2843).
	Transcripts string `json:"transcripts"`
	// Members are the extensions that listen to a shared box and see its
	// lamp.
	Members []string `json:"members"`
	// Listeners are the members the box counts now: in multi-company mode
	// those of the box's company (access.ExtensionInCompanySQL). The
	// others keep their row and get nothing from the box (#766).
	Listeners []string `json:"-"`
	// Counts and what is recorded.
	NewMessages   int `json:"new_messages"`
	TotalMessages int `json:"total_messages"`
	// MessagesRevision names the messages TotalMessages counts, only in the
	// answer a deletion is confirmed with (MessagesRevision).
	MessagesRevision string     `json:"messages_revision,omitempty"`
	SizeBytes        int64      `json:"size_bytes"`
	Greetings        []string   `json:"greetings"`
	CreatedAt        httpx.Time `json:"created_at"`
	UpdatedAt        httpx.Time `json:"updated_at"`

	pinHash  string
	failures int
}

// Message is one voicemail message.
type Message struct {
	ID    int64 `json:"id,string"`
	BoxID int64 `json:"box_id,string"`
	// CallID is the call that left it, "" for a forwarded copy.
	CallID string `json:"call_id"`
	// CallerNumber is E.164 for an outside caller, the extension number
	// for an internal one, "" for a hidden number.
	CallerNumber      string      `json:"caller_number"`
	CallerName        string      `json:"caller_name"`
	CallerExtensionID *int64      `json:"caller_extension_id,string"`
	ReceivedAt        httpx.Time  `json:"received_at"`
	DurationMS        int64       `json:"duration_ms"`
	SizeBytes         int64       `json:"size_bytes"`
	Heard             bool        `json:"heard"`
	HeardAt           *httpx.Time `json:"heard_at"`
	// ForwardedFromBoxID names the box a forwarded copy came from.
	ForwardedFromBoxID *int64 `json:"forwarded_from_box_id,string"`
	// Transcript is the text of the message once the speech part made
	// one; TranscriptStatus is "", "pending", "done" or "failed".
	Transcript       string `json:"transcript"`
	TranscriptStatus string `json:"transcript_status"`
	// NoTranscript: the message never gets a transcript, whoever asks.
	NoTranscript bool `json:"-"`
	// TranscriptAuto: a setting queued the waiting transcript, nobody
	// asked for it.
	TranscriptAuto bool `json:"-"`

	// file is the recording's path in the media folder, relative.
	file string
	// mailWaits is set on a new message whose mail waits for its
	// transcript.
	mailWaits bool
}

// Greeting is a recorded greeting of a box.
type Greeting struct {
	BoxID      int64      `json:"box_id,string"`
	Kind       string     `json:"kind"`
	Source     string     `json:"source"`
	DurationMS int64      `json:"duration_ms"`
	CreatedAt  httpx.Time `json:"created_at"`

	folder, original string
}

// The sources of a greeting: a file, a microphone in the console or the
// phone app, or a call.
const (
	SourceUpload     = "upload"
	SourceMicrophone = "microphone"
	SourcePhone      = "phone"
)

// Settings are the server's voicemail settings, saved as JSON in
// server_config under SettingsKey.
type Settings struct {
	// MaxMessageSeconds ends a recording; MinMessageSeconds discards a
	// shorter one; SilenceSeconds ends a recording after that much
	// silence (0 never).
	MaxMessageSeconds int `json:"max_message_seconds"`
	MinMessageSeconds int `json:"min_message_seconds"`
	SilenceSeconds    int `json:"silence_seconds"`
	// MaxMessages is how many messages a box keeps unless it says
	// otherwise.
	MaxMessages int `json:"max_messages"`
	// PINMinLength, PINMaxFailures and PINLockoutSeconds are the PIN
	// rules.
	PINMinLength      int `json:"pin_min_length"`
	PINMaxFailures    int `json:"pin_max_failures"`
	PINLockoutSeconds int `json:"pin_lockout_seconds"`
	// RetentionDays deletes messages older than that; 0 keeps them.
	RetentionDays int `json:"retention_days"`
	// QuotaBytes limits all voicemail together; 0 is no limit. At
	// WarnPercent of it the admins get a mail once.
	QuotaBytes  int64 `json:"quota_bytes"`
	WarnPercent int   `json:"warn_percent"`
	// Callback lets the menu call a message's caller back from the phones
	// of the box's own extension.
	Callback bool `json:"callback"`
	// CallbackOutside lets it call back also when the menu was reached
	// from outside or from another extension's phone: with that
	// extension's rights, else the box's. Off by default, because a
	// caller who knows a PIN could make the server call the number a
	// message came from.
	CallbackOutside bool `json:"callback_outside"`
	// AttachMaxBytes is the largest recording a mail carries; a larger
	// one goes as a link.
	AttachMaxBytes int64 `json:"attach_max_bytes"`
	// DefaultDelivery is the delivery of a new box.
	DefaultDelivery string `json:"default_delivery"`
	// ArchiveTargetID is the backup target messages are copied to, "" for
	// none, once they are ArchiveAfterDays old (0 at the next run).
	// ArchiveKeep leaves the copies there when RetentionDays deletes the
	// messages; else they go with them.
	ArchiveTargetID  string `json:"archive_target_id"`
	ArchiveAfterDays int    `json:"archive_after_days"`
	ArchiveKeep      bool   `json:"archive_keep"`
}

// SettingsKey is the server_config key of the settings.
const SettingsKey = "voicemail.settings"

// DefaultSettings are the settings of a server that saved none.
func DefaultSettings() Settings {
	return Settings{
		MaxMessageSeconds: 180, MinMessageSeconds: 2, SilenceSeconds: 5, MaxMessages: 100,
		PINMinLength: 4, PINMaxFailures: 5, PINLockoutSeconds: 900,
		RetentionDays: 0, QuotaBytes: 0, WarnPercent: 80, Callback: false, CallbackOutside: false,
		AttachMaxBytes: 10 << 20, DefaultDelivery: DeliveryNotify,
	}
}

// Check returns the settings when every field is in its range.
func (s Settings) Check() (Settings, error) {
	switch {
	case s.MaxMessageSeconds < 10 || s.MaxMessageSeconds > 3600:
		return s, invalid("voicemail_max_length_invalid")
	case s.MinMessageSeconds < 0 || s.MinMessageSeconds > 30 || s.MinMessageSeconds >= s.MaxMessageSeconds:
		return s, invalid("voicemail_min_length_invalid")
	case s.SilenceSeconds < 0 || s.SilenceSeconds > 60:
		return s, invalid("voicemail_silence_invalid")
	case s.MaxMessages < 1 || s.MaxMessages > 10000:
		return s, ErrMaxMessages
	case s.PINMinLength < 4 || s.PINMinLength > MaxPINLength:
		return s, invalid("voicemail_pin_rules_invalid")
	case s.PINMaxFailures < 1 || s.PINMaxFailures > 20:
		return s, invalid("voicemail_pin_rules_invalid")
	case s.PINLockoutSeconds < 60 || s.PINLockoutSeconds > 86400:
		return s, invalid("voicemail_pin_rules_invalid")
	case s.RetentionDays < 0 || s.RetentionDays > 3650:
		return s, invalid("voicemail_retention_invalid")
	case s.QuotaBytes < 0:
		return s, invalid("voicemail_quota_invalid")
	case s.WarnPercent < 1 || s.WarnPercent > 100:
		return s, invalid("voicemail_quota_invalid")
	case s.AttachMaxBytes < 0 || s.AttachMaxBytes > 25<<20:
		return s, invalid("voicemail_attach_size_invalid")
	case !validDelivery(s.DefaultDelivery):
		return s, ErrDelivery
	case s.ArchiveAfterDays < 0 || s.ArchiveAfterDays > 3650:
		return s, invalid("voicemail_archive_days_invalid")
	case s.ArchiveTargetID != "":
		if _, ok := parseID(s.ArchiveTargetID); !ok {
			return s, ErrArchiveTarget
		}
	}
	return s, nil
}

func validDelivery(d string) bool {
	for _, x := range Deliveries {
		if x == d {
			return true
		}
	}
	return false
}

func validGreeting(k string) bool {
	for _, x := range GreetingKinds {
		if x == k {
			return true
		}
	}
	return false
}

// Problem is a refusal with its HTTP status and stable code. Each code has
// the text api_errors.<code> in every language file.
type Problem struct {
	Status int
	Code   string
}

func (p *Problem) Error() string { return "voicemail: " + p.Code }

// AsProblem returns the Problem in err, if there is one.
func AsProblem(err error) (*Problem, bool) {
	var p *Problem
	ok := errors.As(err, &p)
	return p, ok
}

func invalid(code string) error { return &Problem{Status: http.StatusBadRequest, Code: code} }

// The refusals of the package.
var (
	ErrBoxNotFound      = &Problem{Status: http.StatusNotFound, Code: "voicemail_box_not_found"}
	ErrMessageNotFound  = &Problem{Status: http.StatusNotFound, Code: "voicemail_message_not_found"}
	ErrGreetingNotFound = &Problem{Status: http.StatusNotFound, Code: "voicemail_greeting_not_found"}
	ErrNoBox            = &Problem{Status: http.StatusNotFound, Code: "voicemail_no_box"}
	ErrGreetingKind     = invalid("voicemail_greeting_kind_invalid")
	ErrDelivery         = invalid("voicemail_delivery_invalid")
	ErrMailAddress      = invalid("voicemail_mail_address_invalid")
	ErrName             = invalid("voicemail_name_invalid")
	ErrLanguage         = invalid("voicemail_language_invalid")
	ErrMaxMessages      = invalid("voicemail_max_messages_invalid")
	ErrMember           = invalid("voicemail_member_invalid")
	ErrPINLength        = invalid("voicemail_pin_length_invalid")
	ErrPINDigits        = invalid("voicemail_pin_digits_invalid")
	ErrPINTrivial       = invalid("voicemail_pin_too_simple")
	ErrDialOutShared    = invalid("voicemail_dial_out_shared")
	// ErrTranscriptsOwn: the owner of a box alone only turns its
	// transcripts off.
	ErrTranscriptsOwn = &Problem{Status: http.StatusForbidden, Code: "voicemail_transcripts_own_denied"}
	ErrArchiveTarget  = invalid("voicemail_archive_target_invalid")
	// ErrGreetingsAway: the drive with the greetings is away and would cover a
	// new one once it is back.
	ErrGreetingsAway     = &Problem{Status: http.StatusConflict, Code: "voicemail_greeting_drive_away"}
	ErrTargetBox         = invalid("voicemail_target_invalid")
	ErrTemporaryUntil    = invalid("voicemail_temporary_until_invalid")
	ErrRecordingFormat   = invalid("voicemail_recording_format")
	ErrRecordingSilent   = invalid("voicemail_recording_silent")
	ErrRecordingTooLong  = invalid("voicemail_recording_too_long")
	ErrBoxFull           = &Problem{Status: http.StatusConflict, Code: "voicemail_box_full"}
	ErrPersonalBoxDelete = &Problem{Status: http.StatusConflict, Code: "voicemail_box_personal"}
	ErrNoExtension       = &Problem{Status: http.StatusConflict, Code: "voicemail_no_extension"}
)

// cleanName trims a shared box's name; it must have 1 to 80 characters.
func cleanName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 80 || strings.ContainsAny(name, "\r\n\t") {
		return "", ErrName
	}
	return name, nil
}

// temporaryActive reports whether the temporary greeting plays at t.
func (b Box) temporaryActive(t time.Time) bool {
	if !b.TemporaryGreeting || !b.hasGreeting(GreetingTemporary) {
		return false
	}
	return b.TemporaryUntil == nil || t.Before(b.TemporaryUntil.Time)
}

func (b Box) hasGreeting(kind string) bool {
	for _, g := range b.Greetings {
		if g == kind {
			return true
		}
	}
	return false
}
