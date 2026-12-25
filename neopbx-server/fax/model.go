// Package fax is NeoPBX's fax server (docs/fax.md): fax boxes of users,
// departments and teams, faxes received on DIDs and internal numbers and
// turned into PDF, faxes sent from uploads through the outbound rules with
// retries, delivery by mail and in the console, fax detection on voice
// numbers, retention and the pbx.Part that turns on the dialplan helpers.
//
// The pages themselves are package fax/document; the calls are the call
// engine's (engine.FaxReceive, Call.ListenForFax, Engine.SendFax).
package fax

import (
	"errors"
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
)

// The kinds of fax box: who reads it.
const (
	KindUser       = "user"
	KindDepartment = "department"
	KindShared     = "shared"
)

// The directions and states of a fax.
const (
	DirectionIn  = "in"
	DirectionOut = "out"

	StatusReceiving = "receiving"
	// StatusConnecting is a fax received whose call was answered and
	// whose first page has not begun: the row keeps its box and its call
	// for a restart, and nobody sees it. It becomes receiving when the
	// first page begins, and goes when the call ends without one, so a
	// call that only sounded like a fax leaves no failed fax (docs/fax.md,
	// A call that is no fax).
	StatusConnecting = "connecting"
	StatusReceived   = "received"
	StatusQueued     = "queued"
	StatusSending    = "sending"
	StatusSent       = "sent"
	StatusFailed     = "failed"
	StatusCancelled  = "cancelled"
)

// NumberKind is the kind of a fax box's internal number in the number
// space, and the destination kind of a fax box.
const NumberKind = "fax"

// Box is a fax box.
type Box struct {
	ID           int64  `json:"id,string"`
	DepartmentID int64  `json:"department_id,string"`
	Name         string `json:"name"`
	Kind         string `json:"kind"`
	// ExtensionID is the extension of the box's owner now, for a user's
	// box; null when the owner has none (they read it, they cannot send
	// from it).
	ExtensionID *int64 `json:"extension_id,string"`
	// UserID is the person a user's box belongs to (decision P108): the
	// box stays theirs when the extension changes hands.
	UserID *int64 `json:"user_id,string"`
	// Number is the box's internal number, "" for none.
	Number string `json:"number"`
	// FaxNumber is the outside number of the box (E.164).
	FaxNumber string `json:"fax_number"`
	// StationID is the number sent as the box's own, "" for FaxNumber.
	StationID string `json:"station_id"`
	// Header is printed at the top of each page sent.
	Header string `json:"header"`
	// MailTo are addresses that get each received fax as a PDF.
	MailTo []string `json:"mail_to"`
	// MailMembers mails the people who read the box too.
	MailMembers bool `json:"mail_members"`
	// MemberIDs are the accounts that read a shared box.
	MemberIDs []string `json:"member_ids"`
	// PrinterID is the printer the box's received faxes are printed on,
	// null for none; PrinterName its name.
	PrinterID   *int64 `json:"printer_id,string"`
	PrinterName string `json:"printer_name"`
	// Automatic marks the box the server made for a person or a
	// department (EnsureBoxes). It goes with them: it cannot be deleted
	// or given to someone else, and its name follows theirs until it is
	// given one of its own.
	Automatic bool `json:"automatic"`
	// Unread counts the received faxes nobody opened yet.
	Unread    int        `json:"unread"`
	CreatedAt httpx.Time `json:"created_at"`
	UpdatedAt httpx.Time `json:"updated_at"`
	// Allowed is what the request may do with the box and its faxes, set
	// by the routes from the same checks they run (nil inside the server).
	Allowed *Allowed `json:"allowed,omitempty"`

	// stored is the name as saved: "" for a box whose name follows its
	// person or department.
	stored string
}

// Rename gives the box a name of its own; "" lets the name of an
// automatic box follow its person or department again.
func (b *Box) Rename(name string) {
	b.Name = name
	b.stored = name
}

// Fax is one fax received or sent.
type Fax struct {
	ID              int64      `json:"id,string"`
	BoxID           int64      `json:"box_id,string"`
	BoxName         string     `json:"box_name"`
	DepartmentID    int64      `json:"department_id,string"`
	Direction       string     `json:"direction"`
	Status          string     `json:"status"`
	RemoteNumber    string     `json:"remote_number"`
	RemoteName      string     `json:"remote_name"`
	RemoteStationID string     `json:"remote_station_id"`
	Subject         string     `json:"subject"`
	Pages           int        `json:"pages"`
	RateBPS         int        `json:"rate_bps"`
	ECM             bool       `json:"ecm"`
	T38             bool       `json:"t38"`
	Error           string     `json:"error"`
	Detail          string     `json:"detail"`
	CallID          string     `json:"call_id"`
	FileBytes       int64      `json:"file_bytes"`
	HasDocument     bool       `json:"has_document"`
	Cover           bool       `json:"cover"`
	Attempts        int        `json:"attempts"`
	MaxAttempts     int        `json:"max_attempts"`
	NextAttemptAt   httpx.Time `json:"next_attempt_at"`
	SentBy          *int64     `json:"sent_by,string"`
	ReadAt          httpx.Time `json:"read_at"`
	CreatedAt       httpx.Time `json:"created_at"`
	StartedAt       httpx.Time `json:"started_at"`
	FinishedAt      httpx.Time `json:"finished_at"`

	// Stage is how far the fax got (progress.go): queued, retry_wait,
	// dialling, connected, sending, receiving, done, failed, cancelled.
	// Pages is the fax's page count (a sent fax's document, the pages a
	// received one brought); PagesDone went over the line whole, Page is
	// the page going over now (0 when none does). Error is the reason it
	// failed or waits for a retry, from the fixed list of progress.go, and
	// Detail Asterisk's own word for it.
	Stage     string `json:"stage"`
	PagesDone int    `json:"pages_done"`
	Page      int    `json:"page"`
	// How far the page going over is when the answer or message is made:
	// PageElapsedMS of PageEstimateMS, and LeftMS until the whole fax is
	// over, an estimate for a sent fax (docs/fax.md, Movement within a
	// page). 0 while nothing goes over or it is not known.
	PageElapsedMS  int64 `json:"page_elapsed_ms"`
	PageEstimateMS int64 `json:"page_estimate_ms"`
	LeftMS         int64 `json:"left_ms"`

	// Print is the newest print of the fax, null when it was never to be
	// printed.
	Print *Print `json:"print"`

	// Retryable says whether Send again (POST /api/faxes/{id}/retry)
	// would go through for the request that read the fax, from the same
	// checks the route runs (#1576). The console's routes set it; it is
	// absent where nobody asks (events, webhooks).
	Retryable *bool `json:"retryable,omitempty"`
	// ErrorText is the reason in error as a sentence in the reader's
	// language, the one the console and the delivery report show (#1558).
	// The console's routes set it; it is absent where nobody asks and for
	// a fax without a reason.
	ErrorText string `json:"error_text,omitempty"`

	file string
}

// Detection is a DID that listens for fax machines.
type Detection struct {
	DIDID        int64      `json:"did_id,string"`
	DIDNumber    string     `json:"did_number"`
	DepartmentID int64      `json:"department_id,string"`
	BoxID        int64      `json:"box_id,string"`
	BoxName      string     `json:"box_name"`
	UpdatedAt    httpx.Time `json:"updated_at"`
	LastCalls
}

// LastCalls says what the last inbound calls of a line were for, so the
// console can say when a number or line with detection got none of them:
// Count is how many were looked at (at most LastCallsLimit), Matched how
// many were for the number (for a line: for any entered number, which the
// line's detection leaves to the number) and Unmatched how many were for
// no entered number (for a line: the calls it listens to).
type LastCalls struct {
	Count     int `json:"last_calls"`
	Matched   int `json:"last_calls_matched"`
	Unmatched int `json:"last_calls_unmatched"`
}

// LastCallsLimit is how many of a line's last calls LastCalls looks at.
const LastCallsLimit = 20

// LineDetection is a trunk whose calls for a number no DID of it knows
// listen for fax machines.
type LineDetection struct {
	TrunkID   int64  `json:"trunk_id,string"`
	TrunkName string `json:"trunk_name"`
	// DepartmentID is the box's department.
	DepartmentID int64      `json:"department_id,string"`
	BoxID        int64      `json:"box_id,string"`
	BoxName      string     `json:"box_name"`
	UpdatedAt    httpx.Time `json:"updated_at"`
	LastCalls
}

// Problem is a refusal with the HTTP status and the code of the answer.
// The text is the language key api_errors.<code>.
type Problem struct {
	Status int
	Code   string
}

func (p *Problem) Error() string { return "fax: " + p.Code }

// AsProblem finds a Problem in err.
func AsProblem(err error) (*Problem, bool) {
	var p *Problem
	ok := errors.As(err, &p)
	return p, ok
}

func problem(status int, code string) *Problem { return &Problem{Status: status, Code: code} }

// The refusals of the package.
var (
	ErrBoxNotFound       = problem(http.StatusNotFound, "fax_box_not_found")
	ErrFaxNotFound       = problem(http.StatusNotFound, "fax_not_found")
	ErrBoxInvalid        = problem(http.StatusUnprocessableEntity, "fax_box_invalid")
	ErrKindInvalid       = problem(http.StatusUnprocessableEntity, "fax_kind_invalid")
	ErrExtensionInvalid  = problem(http.StatusUnprocessableEntity, "fax_extension_invalid")
	ErrMembersInvalid    = problem(http.StatusUnprocessableEntity, "fax_members_invalid")
	ErrNumberInvalid     = problem(http.StatusUnprocessableEntity, "fax_number_invalid")
	ErrStationIDInvalid  = problem(http.StatusUnprocessableEntity, "fax_station_id_invalid")
	ErrMailInvalid       = problem(http.StatusUnprocessableEntity, "fax_mail_invalid")
	ErrRecipientInvalid  = problem(http.StatusUnprocessableEntity, "fax_recipient_invalid")
	ErrUploadMissing     = problem(http.StatusUnprocessableEntity, "fax_upload_missing")
	ErrUploadTooLarge    = problem(http.StatusRequestEntityTooLarge, "fax_upload_too_large")
	ErrUploadTooManyPage = problem(http.StatusUnprocessableEntity, "fax_upload_too_many_pages")
	ErrUploadUnsupported = problem(http.StatusUnsupportedMediaType, "fax_upload_unsupported")
	ErrUploadCorrupt     = problem(http.StatusUnprocessableEntity, "fax_upload_corrupt")
	ErrPDFUnsupported    = problem(http.StatusUnprocessableEntity, "fax_pdf_unsupported")
	ErrNoExtension       = problem(http.StatusConflict, "fax_no_extension")
	// ErrSenderLeft refuses sending a fax again whose sender can no
	// longer send it (no extension, disabled, lost the box), when someone
	// else asks; the sender themselves gets ErrNoExtension.
	ErrSenderLeft      = problem(http.StatusConflict, "fax_sender_left")
	ErrNotRetryable    = problem(http.StatusConflict, "fax_not_retryable")
	ErrNotCancellable  = problem(http.StatusConflict, "fax_not_cancellable")
	ErrSettingsInvalid = problem(http.StatusUnprocessableEntity, "fax_settings_invalid")
	ErrArchiveTarget   = problem(http.StatusUnprocessableEntity, "fax_archive_target_invalid")
	ErrNoDocument      = problem(http.StatusNotFound, "fax_no_document")
	ErrBoxInUse        = problem(http.StatusConflict, "fax_box_in_use")
	// ErrBoxAutomatic refuses deleting a box the server made for a person
	// or a department, or giving it to someone else.
	ErrBoxAutomatic = problem(http.StatusConflict, "fax_box_automatic")
	// ErrNoDirectNumber answers a person's fax switch when no entered
	// number leads straight to their extension.
	ErrNoDirectNumber = problem(http.StatusConflict, "fax_no_direct_number")
	// ErrNumbersNotCovered refuses a person's fax switch to an account
	// whose number.edit misses the department of one of their numbers.
	ErrNumbersNotCovered = problem(http.StatusForbidden, "fax_numbers_not_covered")
	// ErrBusy answers an upload that found the converters busy for too
	// long; ErrRateLimited a person who sent too many faxes in a row.
	ErrBusy        = problem(http.StatusServiceUnavailable, "fax_busy")
	ErrRateLimited = problem(http.StatusTooManyRequests, "fax_rate_limited")
	ErrDIDNotFound = problem(http.StatusNotFound, "did_not_found")
	// ErrLineNotCovered refuses a change of a line's detection to an
	// account whose number.edit misses a department of the line.
	ErrLineNotCovered = problem(http.StatusForbidden, "fax_line_not_covered")

	ErrMailSettingsInvalid  = problem(http.StatusUnprocessableEntity, "fax_mail_settings_invalid")
	ErrMailProofRequired    = problem(http.StatusUnprocessableEntity, "fax_mail_proof_required")
	ErrMailPasswordRequired = problem(http.StatusUnprocessableEntity, "fax_mail_password_required")
	ErrMailOff              = problem(http.StatusConflict, "fax_mail_off")
	ErrMailConnect          = problem(http.StatusBadGateway, "fax_mail_connect_failed")
	ErrMailLogin            = problem(http.StatusBadGateway, "fax_mail_login_failed")
	ErrMailFolder           = problem(http.StatusBadGateway, "fax_mail_folder_missing")
	// ErrMailSkipped is the last reading's error when a mail failed
	// mailTries times and was set aside.
	ErrMailSkipped = problem(http.StatusBadGateway, "fax_mail_skipped")
)

// Allowed is what a request may do with a box and its faxes. It is set
// only on boxes the request sees, so it says nothing about other boxes.
type Allowed struct {
	// Read: see the box and its faxes, their pages and PDFs.
	Read bool `json:"read"`
	// Send faxes from the box: the request may send from it, and from a
	// person's own box only with an extension.
	Send bool `json:"send"`
	// Retry a failed or cancelled fax of the box, Cancel one in the queue.
	Retry  bool `json:"retry"`
	Cancel bool `json:"cancel"`
	// Delete faxes of the box.
	Delete bool `json:"delete"`
	// Mark received faxes of the box read and unread.
	Unread bool `json:"unread"`
	// Forward faxes of the box by mail.
	Forward bool `json:"forward"`
	// Print faxes of the box on its printer.
	Print bool `json:"print"`
	// PickPrinter: print a fax of the box on another printer the box may use;
	// false while there is only one.
	PickPrinter bool `json:"pick_printer"`
	// Edit the box: change it, and delete it unless it is automatic.
	Edit bool `json:"edit"`
}
