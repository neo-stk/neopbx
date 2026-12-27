// Package calling holds the data of core calling in the store: the number
// space, extensions and their devices, trunks with the departments that
// may use them, DIDs, inbound and outbound rules, blocked numbers, refused
// ranges, the emergency settings and the call journal. It also turns that
// data into what the call engine (engine.Directory, engine.RoutingSource)
// and Asterisk's configuration (a pbx.Part) need. docs/calling.md
// describes the model.
//
// Every list takes the access.Scope of the route's permission, so a
// department role sees only its departments' rows.
package calling

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
)

// Problem is a refusal the routes answer as it is: an HTTP status and a
// stable code. The text people read is the language key
// "api_errors.<code>".
type Problem struct {
	Status int
	Code   string
	// Text is the text's name in api_errors when it is not Code.
	Text string
	// Vars fill the text's placeholders, such as {numbers}.
	Vars map[string]string
}

func (p *Problem) Error() string { return "calling: " + p.Code }

// Is matches a refusal with the same status and code, also one that
// carries Vars.
func (p *Problem) Is(target error) bool {
	t, ok := target.(*Problem)
	return ok && t.Status == p.Status && t.Code == p.Code
}

func invalid(code string) error  { return &Problem{Status: http.StatusBadRequest, Code: code} }
func conflict(code string) error { return &Problem{Status: http.StatusConflict, Code: code} }
func notFound(code string) error { return &Problem{Status: http.StatusNotFound, Code: code} }

// AsProblem returns the Problem in err, if there is one.
func AsProblem(err error) (*Problem, bool) {
	var p *Problem
	ok := errors.As(err, &p)
	return p, ok
}

// The refusals the package gives, by code. Each code has the text
// api_errors.<code> in every language file.
var (
	ErrNumberInvalid      = invalid("number_invalid")
	ErrNumberTaken        = conflict("number_taken")
	ErrNumberOutsideRange = invalid("number_outside_range")
	ErrNameInvalid        = invalid("name_invalid")
	// ErrPromptSetInvalid refuses a prompt set that does not exist, is
	// another company's or is one the account may not see.
	ErrPromptSetInvalid     = &Problem{Status: http.StatusBadRequest, Code: "prompt_set_invalid"}
	ErrExtensionNotFound    = notFound("extension_not_found")
	ErrAccountHasExtension  = conflict("account_has_extension")
	ErrAccountNotInDept     = invalid("account_not_in_department")
	ErrDeviceNotFound       = notFound("device_not_found")
	ErrDeviceKindInvalid    = invalid("device_kind_invalid")
	ErrTransportInvalid     = invalid("transport_invalid")
	ErrPhoneNumberInvalid   = invalid("phone_number_invalid")
	ErrEmergencyRingInvalid = invalid("emergency_ring_invalid")
	ErrLocationTransport    = invalid("emergency_location_transport")
	ErrOutboundCallsInvalid = invalid("outbound_calls_invalid")
	ErrShowNumberInvalid    = invalid("show_number_invalid")
	// ErrForwardedCallerInvalid: not what a forwarded call can show (#3188)
	ErrForwardedCallerInvalid = invalid("forwarded_caller_invalid")
	// ErrForeignNumbersFixedFrom: the line sends its login in From, so no call
	// on it shows another number (#3188)
	ErrForeignNumbersFixedFrom = invalid("foreign_numbers_fixed_from")
	ErrExtensionRingInvalid    = invalid("extension_ring_seconds_invalid")
	// ErrRecordingTranscriptsInvalid: not one of TranscriptChoices (#602)
	ErrRecordingTranscriptsInvalid = invalid("recording_transcripts_invalid")
	// ErrRecordingTranscriptsOn: turning them on needs server.config, as
	// the server's own switch does; ErrStepUp a password proved lately.
	ErrRecordingTranscriptsOn error = &Problem{Status: http.StatusForbidden, Code: "recording_transcripts_on_denied"}
	// The same for the transcripts of voicemail messages (#2843)
	ErrVoicemailTranscriptsInvalid       = invalid("voicemail_transcripts_invalid")
	ErrVoicemailTranscriptsOn      error = &Problem{Status: http.StatusForbidden, Code: "voicemail_transcripts_on_denied"}
	ErrStepUp                      error = &Problem{Status: http.StatusForbidden, Code: "step_up_required"}
	ErrTrunkNotFound                     = notFound("trunk_not_found")
	ErrTrunkNameTaken                    = conflict("trunk_name_taken")
	ErrTrunkInvalid                      = invalid("trunk_invalid")
	ErrTrunkHostIsLocal                  = invalid("trunk_host_is_local")
	// ErrTrunkHostShort: a host in a short form of an IPv4 address (astconf.ShortHosts)
	ErrTrunkHostShort   = invalid("trunk_host_short")
	ErrTrunkIPv6Off     = invalid("trunk_ipv6_off")
	ErrTemplateNotFound = notFound("template_not_found")
	ErrTrunkInUse       = conflict("trunk_in_use")
	// ErrEmergencyLineHidesCallerID: a line that sets the user in From
	// without P-Asserted-Identity cannot carry the emergency caller ID,
	// so it cannot be an emergency line (#921).
	ErrEmergencyLineHidesCallerID = invalid("emergency_line_hides_caller_id")
	ErrDIDNotFound                = notFound("did_not_found")
	ErrDIDTaken                   = conflict("did_taken")
	ErrDestinationInvalid         = invalid("destination_invalid")
	ErrDestinationInUse           = conflict("destination_in_use")
	ErrRuleNotFound               = notFound("rule_not_found")
	ErrRuleInvalid                = invalid("rule_invalid")
	ErrRuleCallerID               = invalid("rule_caller_id_invalid")
	ErrPatternInvalid             = invalid("pattern_invalid")
	ErrBlockNotFound              = notFound("blocked_number_not_found")
	ErrRangeNotFound              = notFound("refused_range_not_found")
	ErrRangeTaken                 = conflict("refused_range_taken")
	ErrDepartmentInvalid          = invalid("department_invalid")
	ErrDepartmentNotFound         = notFound("department_not_found")
	ErrTrunkNotAssigned           = invalid("trunk_not_assigned")
	ErrLimitInvalid               = invalid("limit_invalid")
	ErrCountryUnknown             = invalid("country_unknown")
	ErrCountryNumbersTaken        = conflict("country_numbers_taken")
	// ErrSiteCountryNumbersTaken: a site's own country would make saved
	// internal numbers or dial codes read as its emergency numbers.
	ErrSiteCountryNumbersTaken = conflict("site_country_numbers_taken")
	// ErrNumberEmergency: the number reads as an emergency number behind
	// an outside line of an outbound rule for those who can dial it.
	ErrNumberEmergency = invalid("number_emergency")
	// ErrServerNumbersEmergency: a rule would make a number elsewhere on
	// the server read as an emergency number (P153a).
	ErrServerNumbersEmergency = conflict("rule_server_numbers_emergency")
	// ErrTooManyOutsideLines: the rule would add a different outside line
	// past astconf.MaxOutsideLines.
	ErrTooManyOutsideLines = conflict("outside_lines_full")
	// ErrCountryFeatureCodes: a saved dial code clashes with the new
	// country's emergency numbers.
	ErrCountryFeatureCodes = conflict("country_feature_codes")
	ErrDIDRangeInvalid     = invalid("did_range_invalid")
	ErrOrderStale          = conflict("rule_order_stale")
	ErrScheduleInvalid     = invalid("schedule_invalid")
	ErrShowNameInvalid     = invalid("show_name_invalid")
	ErrDeviceLimit         = conflict("device_limit")
	ErrDeviceNotOwn        = conflict("device_not_own")
)

// ErrTooManyDIDs refuses more than MaxDIDRange numbers in one request.
var ErrTooManyDIDs error = &Problem{Status: http.StatusBadRequest, Code: "too_many_dids", Vars: map[string]string{"max": strconv.Itoa(MaxDIDRange)}}

// Refusals lists every refusal above, so a test can check that each code
// has its text.
var Refusals = []error{
	ErrShowNameInvalid,
	ErrSiteCountryUnknown,
	ErrSiteCountryDepartment,
	ErrSiteCountryNumbersTaken,
	ErrNumberInvalid,
	ErrNumberTaken,
	ErrNumberOutsideRange,
	ErrNameInvalid,
	ErrExtensionNotFound,
	ErrAccountHasExtension,
	ErrAccountNotInDept,
	ErrDeviceNotFound,
	ErrDeviceKindInvalid,
	ErrTransportInvalid,
	ErrPhoneNumberInvalid,
	ErrOutboundCallsInvalid,
	ErrShowNumberInvalid, ErrForwardedCallerInvalid, ErrForeignNumbersFixedFrom,
	ErrExtensionRingInvalid,
	ErrRecordingTranscriptsInvalid,
	ErrRecordingTranscriptsOn,
	ErrVoicemailTranscriptsInvalid,
	ErrVoicemailTranscriptsOn,
	ErrStepUp,
	ErrTrunkNotFound,
	ErrTrunkNameTaken,
	ErrTrunkInvalid,
	ErrTrunkHostIsLocal,
	ErrTrunkHostShort,
	ErrTrunkIPv6Off,
	ErrTemplateNotFound,
	ErrTrunkInUse,
	ErrDIDNotFound,
	ErrDIDTaken,
	ErrTooManyDIDs,
	ErrDestinationInvalid,
	ErrDestinationInUse,
	ErrRuleNotFound,
	ErrRuleInvalid,
	ErrRuleCallerID,
	ErrPatternInvalid,
	ErrBlockNotFound,
	ErrRangeNotFound,
	ErrRangeTaken,
	ErrDepartmentInvalid,
	ErrDepartmentNotFound,
	ErrTrunkNotAssigned,
	ErrLimitInvalid,
	ErrCountryUnknown,
	ErrCountryNumbersTaken,
	ErrDIDRangeInvalid,
	ErrOrderStale,
	ErrScheduleInvalid,
	ErrUsedByAnotherCompany,
	ErrPromptSetInvalid,
}

// Extension is a row of extensions.
type Extension struct {
	ID           int64  `json:"id,string"`
	Number       string `json:"number"`
	DepartmentID int64  `json:"department_id,string"`
	AccountID    *int64 `json:"account_id,string"`
	// AccountName is the linked account's name, "" without one.
	AccountName       string `json:"account_name"`
	Name              string `json:"name"`
	Enabled           bool   `json:"enabled"`
	OutboundCallerID  string `json:"outbound_caller_id"`
	EmergencyCallerID string `json:"emergency_caller_id"`
	OutboundCalls     string `json:"outbound_calls"`
	// ShowNumber says whether its outside calls show its number:
	// ShowDepartment, ShowAlways or ShowNever (#1873).
	ShowNumber  string `json:"show_number"`
	RingSeconds int    `json:"ring_seconds"`
	// ForwardedCaller is what a call it forwards to an outside number shows:
	// ForwardedServer, ForwardedOwn or ForwardedCaller (#3188).
	ForwardedCaller string `json:"forwarded_caller"`
	// HideInPhonebook leaves the extension out of the directories people
	// pick colleagues from (EXT-30). It can be called as before.
	HideInPhonebook bool `json:"hide_in_phonebook"`
	// RecordingMail sends the extension's person a mail about each new
	// recording of their calls (EXT-26).
	RecordingMail bool `json:"recording_mail"`
	// RecordingTranscripts is whether the recordings of its calls get a
	// transcript, one of TranscriptChoices (EXT-28, #602).
	RecordingTranscripts string `json:"recording_transcripts"`
	// VoicemailTranscripts is the same for the messages in its voicemail
	// box, which keeps it (voicemail.SetTranscripts, #2843).
	VoicemailTranscripts string `json:"voicemail_transcripts"`
	// PromptSetID is the prompt set the extension hears and its voicemail
	// box speaks with; "" takes its department's (#231, EXT-24).
	PromptSetID string     `json:"prompt_set_id"`
	Devices     int        `json:"devices"`
	CreatedAt   httpx.Time `json:"created_at"`
	UpdatedAt   httpx.Time `json:"updated_at"`
	// AccountSince is when the person got the extension, nil before it was
	// kept (and without a person). A person's own calls and recordings by
	// extension are those started since then.
	AccountSince *time.Time `json:"-"`
}

// The outbound call classes of an extension (call barring). Emergency
// calls are never barred.
const (
	OutboundAll      = "all"
	OutboundNational = "national"
	OutboundInternal = "internal"
)

// Whether an extension's outside calls show its number. ShowDepartment
// takes its department's default (access.Department.HideNumber). *31#
// and #31# decide for one call, and an emergency call always carries the
// number.
const (
	ShowDepartment = "department"
	ShowAlways     = "always"
	ShowNever      = "never"
)

// HidesNumber says whether an extension with the setting show, in a
// department whose default is departmentHides, hides its number on
// outside calls.
func HidesNumber(show string, departmentHides bool) bool {
	switch show {
	case ShowAlways:
		return false
	case ShowNever:
		return true
	}
	return departmentHides
}

// Device is a row of devices, without its password.
type Device struct {
	ID                  int64       `json:"id,string"`
	ExtensionID         int64       `json:"extension_id,string"`
	DepartmentID        int64       `json:"department_id,string"`
	Name                string      `json:"name"`
	Kind                string      `json:"kind"`
	Transport           string      `json:"transport"`
	Username            string      `json:"sip_username"`
	EmergencyCallerID   string      `json:"emergency_caller_id"`
	Enabled             bool        `json:"enabled"`
	CredentialExpiresAt *httpx.Time `json:"credential_expires_at"`
	// ClientKind is web, desktop or mobile for a device a client of the
	// person made (docs/own-devices.md), "" for one an admin made.
	ClientKind string `json:"client_kind"`
	// LastSeenAt is when the device's client last asked for credentials
	// or opened its socket; nil for a device no client made.
	LastSeenAt *httpx.Time `json:"last_seen_at"`
	CreatedAt  httpx.Time  `json:"created_at"`
	UpdatedAt  httpx.Time  `json:"updated_at"`

	sealed          string
	clientID        string
	appSessionID    string
	loginGeneration int64
	loginChange     string
}

// AppSessionID is the native app session that owns this calling device, "" for none.
func (d Device) AppSessionID() string { return d.appSessionID }

// The device kinds.
const (
	DeviceDeskPhone = "desk_phone"
	DeviceWeb       = "web"
	DeviceApp       = "app"
	DeviceAdapter   = "adapter"
	DeviceSIP       = "sip"
)

// DeviceKinds lists the device kinds.
var DeviceKinds = []string{DeviceDeskPhone, DeviceWeb, DeviceApp, DeviceAdapter, DeviceSIP}

// NumberEntry is a row of the number space.
type NumberEntry struct {
	Number       string     `json:"number"`
	Kind         string     `json:"kind"`
	OwnerID      string     `json:"owner_id"`
	DepartmentID int64      `json:"department_id,string"`
	Name         string     `json:"name"`
	CreatedAt    httpx.Time `json:"created_at"`
}

// Trunk is a row of trunks, without its password. Inputs holds the
// admin's inputs of the template's fields except the password; Settings
// holds the fields of a generic trunk.
type Trunk struct {
	ID          int64           `json:"id,string"`
	Name        string          `json:"name"`
	TemplateID  string          `json:"template_id"`
	Variant     string          `json:"variant"`
	Transport   string          `json:"transport"`
	Enabled     bool            `json:"enabled"`
	Inputs      TrunkInputs     `json:"inputs"`
	Settings    GenericSettings `json:"settings"`
	HasPassword bool            `json:"has_password"`
	MainNumber  string          `json:"main_number"`
	CallLimit   int             `json:"call_limit"`
	Inbound     bool            `json:"inbound"`
	Outbound    bool            `json:"outbound"`
	// ForeignNumbers: the provider lets a call show a number that is not the
	// line's, so forwarded calls may show their caller's (#3188).
	ForeignNumbers     bool         `json:"foreign_numbers"`
	DefaultDestination *Destination `json:"default_destination"`
	// EmergencyLocation sends the caller's location with an emergency call
	// (package onsite). Only a line over TCP or TLS can (TakesLocation).
	EmergencyLocation bool              `json:"emergency_location"`
	Departments       []TrunkDepartment `json:"departments"`
	CreatedAt         httpx.Time        `json:"created_at"`
	UpdatedAt         httpx.Time        `json:"updated_at"`

	sealed string
}

// TrunkInputs are the values an admin types for a template's fields,
// without the password.
type TrunkInputs struct {
	Login     string `json:"login"`
	AuthLogin string `json:"auth_login"`
	Domain    string `json:"domain"`
	Host      string `json:"host"`
	Proxy     string `json:"proxy"`
	// RegistrationUser is what a line saved before its variant took the
	// registration user from the main number registers as (migration 0106,
	// providers.Inputs). Only the migration sets it; a save keeps it.
	RegistrationUser string `json:"registration_user,omitempty"`
	// BulkRegistration says whether a line whose variant signs in for its
	// whole block of numbers (RFC 6140) does so; nil on every other line.
	// A new line does. One saved before Asterisk could keeps signing in
	// for its one number until someone switches it over (#211): the
	// provider may refuse the other form, and the line would be down.
	BulkRegistration *bool `json:"bulk_registration,omitempty"`
	// IPVersion is GenericSettings.IPVersion for a line from a template.
	IPVersion string `json:"ip_version,omitempty"`
}

// GenericSettings describe a trunk made by hand. They are ignored for a
// trunk from a template.
type GenericSettings struct {
	Mode         string   `json:"mode"`
	Host         string   `json:"host"`
	Port         int      `json:"port"`
	Username     string   `json:"username"`
	AuthUsername string   `json:"auth_username"`
	FromUser     string   `json:"from_user"`
	FromDomain   string   `json:"from_domain"`
	Match        []string `json:"match"`
	Codecs       []string `json:"codecs"`
	CallerIDMode string   `json:"caller_id_mode"`
	NumberFormat string   `json:"number_format"`
	DTMF         string   `json:"dtmf_mode"`
	SRTP         bool     `json:"srtp"`
	T38          bool     `json:"t38"`
	// OutboundProxy is a host every request of the trunk goes through,
	// for a provider whose registrar is a SIP domain reached through a
	// proxy; OutboundProxyPort zero leaves the port to DNS.
	OutboundProxy     string `json:"outbound_proxy"`
	OutboundProxyPort int    `json:"outbound_proxy_port"`
	// InboundSource is where the provider puts the number a caller
	// dialled: request_uri (empty), to, or header with InboundHeader
	// naming it (such as P-Called-Party-ID).
	InboundSource string `json:"inbound_source"`
	InboundHeader string `json:"inbound_header"`
	// BulkRegistration signs the line in once for the whole block of
	// numbers behind it (RFC 6140), for a provider that asks for it. A
	// line that does not register ignores it.
	BulkRegistration bool `json:"bulk_registration"`
	// IPVersion is the IP version the line reaches its provider's name
	// over: "ipv4", "ipv6", or "" for the server's choice
	// (astconf.WithTrunkFamilies, #2657).
	IPVersion string `json:"ip_version,omitempty"`
	// SecondServer is the line's second server, nil for none (#213).
	SecondServer *SecondServer `json:"second_server"`
}

// When a line with a second server registers there (SecondServer.Register).
const (
	// RegisterSecondOnFailure registers at the second server only while
	// the first fails, the default.
	RegisterSecondOnFailure = "on_failure"
	// RegisterSecondAlways registers at both servers all the time.
	RegisterSecondAlways = "always"
)

// SecondServer is a line's second server at the same provider, with the
// line's own sign-in: calls from it are the line's, and a line that
// registers signs in there too, always or while the first fails.
type SecondServer struct {
	Host              string `json:"host"`
	Port              int    `json:"port"`
	OutboundProxy     string `json:"outbound_proxy"`
	OutboundProxyPort int    `json:"outbound_proxy_port"`
	// Register is RegisterSecondOnFailure ("" reads as it) or
	// RegisterSecondAlways; a line that does not register ignores it.
	Register string `json:"register"`
}

// TrunkDepartment says that a department may use a trunk, with how many
// calls at once (0 for no limit of its own).
type TrunkDepartment struct {
	DepartmentID int64 `json:"department_id,string"`
	CallLimit    int   `json:"call_limit"`
}

// DID is a row of dids.
type DID struct {
	ID           int64  `json:"id,string"`
	Number       string `json:"number"`
	TrunkID      int64  `json:"trunk_id,string"`
	DepartmentID int64  `json:"department_id,string"`
	Name         string `json:"name"`
	// ShowName puts the number's name before or after the caller's name on
	// the devices that ring for it (#2663): off, before or after.
	ShowName    string       `json:"show_name"`
	Destination *Destination `json:"destination"`
	OfficeHours
	CreatedAt httpx.Time `json:"created_at"`
	UpdatedAt httpx.Time `json:"updated_at"`
}

// OfficeHours sends calls elsewhere while a schedule is not open: closed,
// and on a break or a holiday when those have a destination of their
// own (else the closed one). DIDs, inbound rules and IVR menus have it.
type OfficeHours struct {
	// ScheduleID is the schedule's id; "" for none.
	ScheduleID         string       `json:"schedule_id"`
	ClosedDestination  *Destination `json:"closed_destination"`
	BreakDestination   *Destination `json:"break_destination"`
	HolidayDestination *Destination `json:"holiday_destination"`
}

// InboundRule refines a DID by the caller's number.
type InboundRule struct {
	ID            int64       `json:"id,string"`
	DIDID         int64       `json:"did_id,string"`
	DepartmentID  int64       `json:"department_id,string"`
	Position      int         `json:"position"`
	Name          string      `json:"name"`
	CallerPattern string      `json:"caller_pattern"`
	Destination   Destination `json:"destination"`
	OfficeHours
	CreatedAt httpx.Time `json:"created_at"`
	UpdatedAt httpx.Time `json:"updated_at"`
}

// OutboundRule picks trunks for a dialled number.
type OutboundRule struct {
	ID           int64    `json:"id,string"`
	DepartmentID *int64   `json:"department_id,string"`
	Position     int      `json:"position"`
	Name         string   `json:"name"`
	Prefix       string   `json:"prefix"`
	MinLength    int      `json:"min_length"`
	MaxLength    int      `json:"max_length"`
	Extensions   string   `json:"extensions"`
	StripDigits  int      `json:"strip_digits"`
	Prepend      string   `json:"prepend"`
	TrunkIDs     []string `json:"trunk_ids"`
	// Shows is what the rule's calls show (#346): ShowsExtension,
	// ShowsMain or ShowsNumber with the number (E.164) in CallerID.
	Shows     string     `json:"shows"`
	CallerID  string     `json:"caller_id"`
	CreatedAt httpx.Time `json:"created_at"`
	UpdatedAt httpx.Time `json:"updated_at"`
}

// What the calls of an outbound rule show (OutboundRule.Shows): the
// extension's own number where the line has it, else the line's main
// number; the main number of the line that takes the call; or the rule's
// own number.
const (
	ShowsExtension = "extension"
	ShowsMain      = "main"
	ShowsNumber    = "number"
)

// BlockedNumber is a number or pattern that may not call in, be called,
// or both.
type BlockedNumber struct {
	ID           int64      `json:"id,string"`
	DepartmentID *int64     `json:"department_id,string"`
	Pattern      string     `json:"pattern"`
	Direction    string     `json:"direction"`
	Note         string     `json:"note"`
	CreatedAt    httpx.Time `json:"created_at"`
}

// The directions of a blocked number.
const (
	BlockInbound  = "inbound"
	BlockOutbound = "outbound"
	BlockBoth     = "both"
)

// RefusedRange is a range of numbers no outbound call reaches
// (numbering.ValidRange) or, with Allowed, one whole number calls reach
// although a range holds it.
type RefusedRange struct {
	ID        int64      `json:"id,string"`
	Prefix    string     `json:"prefix"`
	Allowed   bool       `json:"allowed"`
	Note      string     `json:"note"`
	CreatedAt httpx.Time `json:"created_at"`
}

// EmergencySettings are the server's emergency route.
type EmergencySettings struct {
	Country     string                `json:"country"`
	AreaCode    string                `json:"area_code"`
	Numbers     []string              `json:"numbers"`
	TrunkID     string                `json:"trunk_id"`
	CallerID    string                `json:"caller_id"`
	Departments []DepartmentEmergency `json:"departments"`
	// RingSeconds is how long an emergency call rings on one line before
	// it tries the next (#2264): the saved value, else
	// NEOPBX_EMERGENCY_RING_SECONDS.
	RingSeconds int `json:"ring_seconds"`
}

// DepartmentEmergency is a department's own emergency trunk and caller ID;
// empty fields take the server's.
type DepartmentEmergency struct {
	DepartmentID int64  `json:"department_id,string"`
	TrunkID      string `json:"trunk_id"`
	CallerID     string `json:"caller_id"`
}

// What a forwarded call shows on an outside line (#3188): the extension's
// ForwardedCaller, and without ForwardedServer the server's
// (KeyForwardedCaller).
const (
	ForwardedServer = "server"
	ForwardedOwn    = "own"
	ForwardedCaller = "caller"
)
