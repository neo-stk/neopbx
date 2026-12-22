// Package presence is BLF and presence: what an extension is doing (its
// line state from the call engine, its status from the status part, whether
// a device is registered), who may see it, the programmable keys of each
// device, call pickup rules, and the message lamps.
//
// It writes its part of Asterisk's configuration (a pbx.Part): one hint
// per extension in its department's hint context, and for each group of
// devices a subscribe context that includes only the departments their
// person may see. While the server runs it sets the device state
// "Stasis:ext-<extension>" (busy for do not disturb) and the custom
// presence "CustomPresence:<extension>" through ARI, and publishes every
// change on the event bus. docs/presence.md describes the model.
package presence

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
)

// Problem is a refusal the routes answer as it is: an HTTP status and a
// stable code. The text people read is the language key
// "api_errors.<code>".
type Problem struct {
	Status int
	Code   string
}

func (p *Problem) Error() string { return "presence: " + p.Code }

// AsProblem returns the Problem in err, if there is one.
func AsProblem(err error) (*Problem, bool) {
	var p *Problem
	ok := errors.As(err, &p)
	return p, ok
}

func invalid(code string) error { return &Problem{Status: http.StatusBadRequest, Code: code} }

// The refusals of the package. Each code has the text api_errors.<code>
// in every language file.
var (
	ErrKeysTooMany      = invalid("keys_too_many")
	ErrKeyKindInvalid   = invalid("key_kind_invalid")
	ErrKeyLabelInvalid  = invalid("key_label_invalid")
	ErrKeyValueInvalid  = invalid("key_value_invalid")
	ErrKeyLineInvalid   = invalid("key_line_invalid")
	ErrKeyTargetMissing = invalid("key_target_missing")
	ErrKeyTargetHidden  = invalid("key_target_hidden")
	ErrPickupInvalid    = invalid("pickup_rule_invalid")
	ErrShareInvalid     = invalid("presence_share_invalid")
	ErrShareCompanies   = invalid("presence_share_multi_company")
)

// Refusals lists every refusal above, so a test can check that each code
// has its text.
var Refusals = []error{
	ErrKeysTooMany, ErrKeyKindInvalid, ErrKeyLabelInvalid, ErrKeyValueInvalid, ErrKeyLineInvalid,
	ErrKeyTargetMissing, ErrKeyTargetHidden, ErrPickupInvalid, ErrShareInvalid, ErrShareCompanies,
}

// KeyKind is what a programmable key does.
type KeyKind string

// The key kinds. blf and intercom keys point at an extension; the others
// hold a value.
const (
	// KeyLine is a line key: Line is the account.
	KeyLine KeyKind = "line"
	// KeyBLF shows an extension's state and calls it, or picks up a call
	// that rings there.
	KeyBLF KeyKind = "blf"
	// KeySpeedDial dials Value: an internal number, an outside number or a
	// dial code.
	KeySpeedDial KeyKind = "speed_dial"
	// KeyIntercom calls an extension so that it answers by itself.
	KeyIntercom KeyKind = "intercom"
	// KeyPark parks the call in the shared parking slot Value.
	KeyPark KeyKind = "park"
	// KeyQueueLogin logs the agent in and out of the queue Value, or of
	// every queue when Value is empty.
	KeyQueueLogin KeyKind = "queue_login"
	// KeyBridge shows the state of an extension of another server and calls
	// it: Value is the number as dialled here, with the bridge's prefix
	// (#445).
	KeyBridge KeyKind = "bridge"
	// KeyStatus sets the person's status to Value.
	KeyStatus KeyKind = "status"
	// KeyVoicemail dials the voicemail.
	KeyVoicemail KeyKind = "voicemail"
	// KeyDTMF sends Value as tones during a call, such as a door opener
	// code.
	KeyDTMF KeyKind = "dtmf"
	// KeyNone leaves the key empty.
	KeyNone KeyKind = "none"
)

// KeyKinds lists the kinds in the order the console offers them.
var KeyKinds = []KeyKind{KeyBLF, KeyBridge, KeySpeedDial, KeyLine, KeyIntercom, KeyPark, KeyQueueLogin, KeyStatus, KeyVoicemail, KeyDTMF, KeyNone}

// PickupCode starts a pickup: followed by an extension's number it picks
// up the call ringing there, alone it picks up the call that rang longest
// at an extension the caller may pick up (engine.Pickup).
const PickupCode = "*20*"

// MaxKeys is the most keys a device can have: a phone's own keys and its
// expansion modules.
const MaxKeys = 200

// Key is one programmable key of a device. Position counts from 1: the
// phone's own keys first, then its expansion modules.
type Key struct {
	Position int     `json:"position"`
	Kind     KeyKind `json:"kind"`
	Label    string  `json:"label"`
	// ExtensionID is the target of blf and intercom keys.
	ExtensionID *int64 `json:"extension_id,string"`
	// Number and Name describe the target extension in answers; they are
	// not stored.
	Number string `json:"number"`
	Name   string `json:"name"`
	Value  string `json:"value"`
	Line   int    `json:"line"`
}

// The pickup rules of a department.
const (
	// PickupDepartment: every extension of the department, and people
	// with call.control there, may pick up its calls.
	PickupDepartment = "department"
	// PickupPermission: only people with call.control in the department.
	PickupPermission = "permission"
)

// Rules are a department's presence settings.
type Rules struct {
	DepartmentID int64 `json:"department_id,string"`
	// Pickup is PickupDepartment or PickupPermission.
	Pickup string `json:"pickup"`
	// SharedWith are the departments whose people also see this
	// department's presence. Not used in multi-company mode.
	SharedWith IDs `json:"shared_with"`
}

// IDs is a list of ids that the API writes as strings.
type IDs []int64

// MarshalJSON writes the ids as strings.
func (l IDs) MarshalJSON() ([]byte, error) {
	out := make([]string, len(l))
	for i, id := range l {
		out[i] = strconv.FormatInt(id, 10)
	}
	return json.Marshal(out)
}
