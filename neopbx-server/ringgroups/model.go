// Package ringgroups holds ring groups, paging groups and intercom: their
// tables in the store, the call engine's applications that run them, and
// the data of how each phone vendor is asked to answer by itself.
// docs/ring-groups.md describes the model and the behaviour.
//
// A ring group and a paging group each take an internal number from the
// number space (calling.Reserve) and are destination kinds of their own
// ("ring_group", "paging_group"), so DIDs, inbound rules and every other
// destination can point at them. Intercom is a dial code: the intercom
// code and an extension's number ("*9" "201") ring that extension's
// devices with the auto-answer headers.
package ringgroups

import (
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
)

// The destination kinds of this package.
const (
	KindRingGroup   = "ring_group"
	KindPagingGroup = "paging_group"
	// KindIntercom is the kind the directory gives a dialled intercom code
	// and extension. It is no destination people can choose.
	KindIntercom = "intercom"
)

func init() {
	for kind, table := range map[string]string{KindRingGroup: "ring_groups", KindPagingGroup: "paging_groups"} {
		calling.RegisterDestinationKind(calling.DestinationKind{Name: kind, Department: departmentOf(table), Departments: calling.DepartmentsIn(table)})
		calling.RegisterNumberNames(kind, table)
	}
}

// The ring strategies.
const (
	// StrategyRingAll rings every member at once for the ring time.
	StrategyRingAll = "ring_all"
	// StrategyHunt rings one member after the other, each for the ring
	// time, starting at a member picked at random.
	StrategyHunt = "hunt"
	// StrategyPrioritisedHunt rings one member after the other in the
	// order of the list, each for the ring time.
	StrategyPrioritisedHunt = "prioritised_hunt"
)

// Strategies lists the ring strategies.
var Strategies = []string{StrategyRingAll, StrategyHunt, StrategyPrioritisedHunt}

// Who may page a paging group.
const (
	SendersEveryone   = "everyone"
	SendersDepartment = "department"
	SendersListed     = "listed"
)

// SenderModes lists the modes of PagingGroup.Senders.
var SenderModes = []string{SendersEveryone, SendersDepartment, SendersListed}

// Who may call whom over intercom.
const (
	IntercomOff        = "off"
	IntercomDepartment = "department"
	IntercomEveryone   = "everyone"
)

// IntercomScopes lists the modes of IntercomSettings.Scope.
var IntercomScopes = []string{IntercomOff, IntercomDepartment, IntercomEveryone}

// Limits of the settings.
const (
	DefaultRingSeconds = 20
	MinRingSeconds     = 5
	MaxRingSeconds     = 600
	MaxMembers         = 100
	DefaultMaxSeconds  = 300
	MaxPageSeconds     = 3600
	// DefaultIntercomCode is the intercom code of a fresh installation.
	// 3CX's *9 starts the voicemail menu's *97; an installation from
	// before #395 keeps *9 (migration 0104).
	DefaultIntercomCode = "*90"
	// FeatureIntercom is intercom's row in the dial code table.
	FeatureIntercom = "intercom"
)

// Member is an extension in a group, in the group's order.
type Member struct {
	ExtensionID  int64  `json:"extension_id,string"`
	Number       string `json:"number"`
	Name         string `json:"name"`
	DepartmentID int64  `json:"department_id,string"`
}

// RingGroup is a row of ring_groups with its members.
type RingGroup struct {
	ID           int64  `json:"id,string"`
	DepartmentID int64  `json:"department_id,string"`
	Number       string `json:"number"`
	Name         string `json:"name"`
	Strategy     string `json:"strategy"`
	// RingSeconds is the whole ring time for ring_all and the time per
	// member for the hunts.
	RingSeconds int `json:"ring_seconds"`
	// NoAnswer is where the call goes when nobody answers; nil ends it.
	NoAnswer *calling.Destination `json:"no_answer_destination"`
	// OfficeHours send the group's calls elsewhere while they are not
	// open, without ringing a member (#316).
	calling.OfficeHours
	Members   []Member   `json:"members"`
	CreatedAt httpx.Time `json:"created_at"`
	UpdatedAt httpx.Time `json:"updated_at"`
}

// PagingGroup is a row of paging_groups with its members and senders.
type PagingGroup struct {
	ID           int64  `json:"id,string"`
	DepartmentID int64  `json:"department_id,string"`
	Number       string `json:"number"`
	Name         string `json:"name"`
	// Senders says who may page the group: everyone, the group's
	// department, or the extensions in SenderList.
	Senders    string   `json:"senders"`
	SenderList []Member `json:"sender_extensions"`
	// IncludeBusy pages devices that are in a call too. A device in an
	// emergency call is never paged.
	IncludeBusy bool       `json:"include_busy"`
	MaxSeconds  int        `json:"max_seconds"`
	Members     []Member   `json:"members"`
	CreatedAt   httpx.Time `json:"created_at"`
	UpdatedAt   httpx.Time `json:"updated_at"`
}

// IntercomSettings are the server's intercom settings.
type IntercomSettings struct {
	// Code is dialled before an extension's number: "*90" and "201"
	// calls 201 over intercom. It is * or # and one to three digits, and
	// a row of the dial code table (#395).
	Code string `json:"code"`
	// Off says the code is switched off in the dial code table.
	Off bool `json:"-"`
	// Scope says who may call whom: off, within a department, everyone.
	Scope string `json:"scope"`
}

// KeyIntercomScope is the server_config key of intercom's scope; its
// code is a row of the dial code table.
const KeyIntercomScope = "paging.intercom_scope"

func problem(status int, code string) error { return &calling.Problem{Status: status, Code: code} }

// The refusals of the package, by code; each has api_errors.<code>.
var (
	ErrRingGroupNotFound    = problem(http.StatusNotFound, "ring_group_not_found")
	ErrPagingGroupNotFound  = problem(http.StatusNotFound, "paging_group_not_found")
	ErrStrategyInvalid      = problem(http.StatusBadRequest, "strategy_invalid")
	ErrRingSecondsInvalid   = problem(http.StatusBadRequest, "ring_seconds_invalid")
	ErrMembersInvalid       = problem(http.StatusBadRequest, "members_invalid")
	ErrSendersInvalid       = problem(http.StatusBadRequest, "senders_invalid")
	ErrMaxSecondsInvalid    = problem(http.StatusBadRequest, "max_seconds_invalid")
	ErrIntercomCodeInvalid  = problem(http.StatusBadRequest, "intercom_code_invalid")
	ErrIntercomScopeInvalid = problem(http.StatusBadRequest, "intercom_scope_invalid")
	ErrDestinationLoop      = problem(http.StatusBadRequest, "destination_loop")
)

// Refusals lists every refusal above.
var Refusals = []error{
	ErrRingGroupNotFound, ErrPagingGroupNotFound, ErrStrategyInvalid, ErrRingSecondsInvalid, ErrMembersInvalid,
	ErrSendersInvalid, ErrMaxSecondsInvalid, ErrIntercomCodeInvalid, ErrIntercomScopeInvalid, ErrDestinationLoop,
}
