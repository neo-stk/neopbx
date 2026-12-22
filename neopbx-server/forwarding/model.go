// Package forwarding holds statuses and forwarding rules: the status of
// each extension (available, away, do not disturb and two of the
// person's own), what each status does with a call (how long the devices
// ring, whether the mobile rings too, where a call goes on no answer,
// busy and not registered, for internal and external callers), the
// forwarding exceptions, the status schedule and the dial codes that
// change a status.
//
// It has three parts:
//
//   - the store: the tables, the cached State the engine reads, the
//     status changes with their events and audit entries;
//   - the engine side: the application that rings an extension by its
//     status and rules, and the destination kinds external_number and
//     my_mobile (Register);
//   - the dial codes of the statuses (RegisterFeatures).
//
// docs/forwarding.md describes the model and the API.
package forwarding

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// Status is the status of an extension.
type Status string

// The five statuses. Busy is no status: it shows while a call goes on.
const (
	Available Status = "available"
	Away      Status = "away"
	DND       Status = "dnd"
	Custom1   Status = "custom_1"
	Custom2   Status = "custom_2"
)

// Statuses lists the statuses in the order people see them.
var Statuses = []Status{Available, Away, DND, Custom1, Custom2}

// Valid reports whether s is a status.
func (s Status) Valid() bool { return slices.Contains(Statuses, s) }

// Custom reports whether people may rename the status.
func (s Status) Custom() bool { return s == Custom1 || s == Custom2 }

// Condition is why a call is forwarded by a status rule.
type Condition string

// The conditions of status rules.
const (
	NoAnswer     Condition = "no_answer"
	Busy         Condition = "busy"
	Unregistered Condition = "unregistered"
)

// Conditions lists the conditions.
var Conditions = []Condition{NoAnswer, Busy, Unregistered}

// Caller is the class of the caller a rule is for.
type Caller string

// The caller classes: a call from a device of the server, or from the
// outside world through a trunk.
const (
	Internal Caller = "internal"
	External Caller = "external"
)

// The target kinds this package adds. external_number and my_mobile are
// destinations every feature can use; busy exists only in forwarding
// rules and ends the call as busy.
const (
	KindExternal = "external_number"
	KindMyMobile = "my_mobile"
	KindBusy     = "busy"
)

// Target is where a rule sends a call: a destination {kind, id}. For
// external_number the id is the number in E.164; for my_mobile the
// extension whose mobile number rings; busy has no id.
type Target struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

// Rule is where one condition sends internal and external callers; nil
// means the call is not forwarded and ends with the condition.
type Rule struct {
	Internal *Target `json:"internal"`
	External *Target `json:"external"`
}

// For returns the target for a caller class.
func (r Rule) For(c Caller) *Target {
	if c == External {
		return r.External
	}
	return r.Internal
}

// Rules are the rules of one status.
type Rules struct {
	NoAnswer     Rule `json:"no_answer"`
	Busy         Rule `json:"busy"`
	Unregistered Rule `json:"unregistered"`
}

// For returns the rule of a condition.
func (r Rules) For(c Condition) Rule {
	switch c {
	case Busy:
		return r.Busy
	case Unregistered:
		return r.Unregistered
	}
	return r.NoAnswer
}

// set changes the rule of a condition.
func (r *Rules) set(c Condition, rule Rule) {
	switch c {
	case Busy:
		r.Busy = rule
	case Unregistered:
		r.Unregistered = rule
	default:
		r.NoAnswer = rule
	}
}

// The queue modes of a status: what a change to the status does to the
// extension's queue logins.
const (
	QueuesKeep   = "keep"
	QueuesLogIn  = "log_in"
	QueuesLogOut = "log_out"
)

// QueueModes lists the queue modes.
var QueueModes = []string{QueuesKeep, QueuesLogIn, QueuesLogOut}

// Profile is what one status does with a call.
type Profile struct {
	Status Status `json:"status"`
	// NoAnswerSeconds is how long the devices ring before the call counts
	// as not answered; 0 takes the extension's ring time.
	NoAnswerSeconds int `json:"no_answer_seconds"`
	// RingDevices rings the extension's devices; off sends every call to
	// the no-answer rule at once. Do not disturb never rings them.
	RingDevices bool `json:"ring_devices"`
	// RingMobile rings the extension's mobile number together with its
	// devices.
	RingMobile bool `json:"ring_mobile"`
	// AcceptMultipleCalls rings the devices while the extension is on a
	// call (call waiting); off takes the busy rule then.
	AcceptMultipleCalls bool `json:"accept_multiple_calls"`
	// Push says whether the apps get a push for incoming calls.
	Push bool `json:"push"`
	// IgnoreRingGroupCalls keeps ring group calls away from the
	// extension.
	IgnoreRingGroupCalls bool `json:"ignore_ring_group_calls"`
	// Queues is what a change to this status does to queue logins.
	Queues  string `json:"queues"`
	Forward Rules  `json:"forward"`
}

// DefaultProfile is the profile of a status nobody changed: the devices
// ring for the extension's ring time, calls wait while the extension is
// on a call, and nothing is forwarded. Do not disturb rings nothing and
// logs out of queues; away logs out of queues too.
func DefaultProfile(s Status) Profile {
	p := Profile{Status: s, RingDevices: true, AcceptMultipleCalls: true, Push: true, Queues: QueuesKeep}
	switch s {
	case DND:
		p.RingDevices, p.Push, p.AcceptMultipleCalls, p.Queues = false, false, false, QueuesLogOut
	case Away:
		p.Queues = QueuesLogOut
	}
	return p
}

// Hours limit an exception to some days and times. No days means every
// day; From and To ("HH:MM") empty mean the whole day. To before From
// runs past midnight.
type Hours struct {
	Days []int  `json:"days"`
	From string `json:"from"`
	To   string `json:"to"`
	// When follows the office hours of the extension's department instead
	// of days and times: one of HoursWhen, "" for the days and times.
	When string `json:"when"`
	// SkipHolidays leaves the holidays of those office hours out of the
	// days and times.
	SkipHolidays bool `json:"skip_holidays"`
}

// The office hours an exception can follow. Out of office is every time
// outside the hours and on a holiday, breaks aside.
const (
	WhenOfficeHours = "office_hours"
	WhenOutOfOffice = "out_of_office"
	WhenBreak       = "break"
	WhenHoliday     = "holiday"
)

// HoursWhen lists the values of Hours.When.
var HoursWhen = []string{"", WhenOfficeHours, WhenOutOfOffice, WhenBreak, WhenHoliday}

// Holds reports whether the hours hold: by the state of the department's
// office hours (known false when it has none, or they do not read) and the
// time in the extension's zone. An exception by office hours nobody can
// tell takes no call.
func (h Hours) Holds(state engine.HoursState, known bool, local time.Time) bool {
	switch h.When {
	case WhenOfficeHours:
		return known && state == engine.HoursOpen
	case WhenOutOfOffice:
		return known && (state == engine.HoursClosed || state == engine.HoursHoliday)
	case WhenBreak:
		return known && state == engine.HoursBreak
	case WhenHoliday:
		return known && state == engine.HoursHoliday
	}
	if h.SkipHolidays && known && state == engine.HoursHoliday {
		return false
	}
	return h.Contains(local)
}

// HoursPatch are the hours a create or a change of an exception sends. A
// client from before the office hours leaves when and skip_holidays out: an
// exception that follows the office hours goes on doing so, unless the
// client gives it days or times of its own.
type HoursPatch struct {
	Days         []int   `json:"days"`
	From         string  `json:"from"`
	To           string  `json:"to"`
	When         *string `json:"when"`
	SkipHolidays *bool   `json:"skip_holidays"`
}

// Apply is the hours old become.
func (p HoursPatch) Apply(old Hours) Hours {
	h := Hours{Days: p.Days, From: p.From, To: p.To, When: old.When, SkipHolidays: old.SkipHolidays}
	if len(p.Days) > 0 || p.From != "" || p.To != "" {
		h.When = ""
	}
	if p.When != nil {
		h.When = *p.When
		if h.When != "" {
			h.SkipHolidays = false
		}
	}
	if p.SkipHolidays != nil {
		h.SkipHolidays = *p.SkipHolidays
	}
	return h
}

// HoursStatuses changes an extension's status with the office hours of its
// department: Open when they begin, Break for a break and Closed when they
// end and on holidays. A status somebody sets holds until the next change
// of the hours, and one that ends at a time until then.
type HoursStatuses struct {
	Enabled bool   `json:"enabled"`
	Open    Status `json:"open"`
	Closed  Status `json:"closed"`
	Break   Status `json:"break"`
}

// For is the status of a state of the office hours.
func (h HoursStatuses) For(state engine.HoursState) Status {
	switch state {
	case engine.HoursOpen:
		return h.Open
	case engine.HoursBreak:
		return h.Break
	}
	return h.Closed
}

// Contains reports whether a time (in the extension's zone) lies in the
// hours.
func (h Hours) Contains(t time.Time) bool {
	day := int(t.Weekday())
	if day == 0 {
		day = 7
	}
	if len(h.Days) > 0 && !slices.Contains(h.Days, day) {
		return false
	}
	if h.From == "" && h.To == "" {
		return true
	}
	from, _ := ParseClock(h.From)
	to, _ := ParseClock(h.To)
	m := t.Hour()*60 + t.Minute()
	if from <= to {
		return m >= from && m < to
	}
	return m >= from || m < to
}

// ParseClock reads "HH:MM" as minutes after midnight.
func ParseClock(s string) (int, bool) {
	h, m, ok := strings.Cut(s, ":")
	if !ok || len(h) != 2 || len(m) != 2 {
		return 0, false
	}
	hh, err1 := strconv.Atoi(h)
	mm, err2 := strconv.Atoi(m)
	if err1 != nil || err2 != nil || hh < 0 || hh > 23 || mm < 0 || mm > 59 {
		return 0, false
	}
	return hh*60 + mm, true
}

// FormatClock writes minutes after midnight as "HH:MM".
func FormatClock(m int) string {
	return twoDigits(m/60) + ":" + twoDigits(m%60)
}

func twoDigits(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

// Exception sends calls of some callers, to some numbers, at some hours
// somewhere else before the status rules apply.
type Exception struct {
	ID          int64  `json:"id,string"`
	ExtensionID int64  `json:"extension_id,string"`
	Position    int    `json:"position"`
	Name        string `json:"name"`
	// CallerPattern matches the caller: an outside number in E.164 or an
	// extension number, "anonymous", "*", or digits with a "*" at the
	// start or the end. Empty matches every caller.
	CallerPattern string `json:"caller_pattern"`
	// DID limits the exception to calls to that number (E.164); empty
	// takes every call.
	DID         string `json:"did"`
	Hours       Hours  `json:"hours"`
	Destination Target `json:"destination"`
	// Rebound rings the extension when nobody answers at the destination.
	Rebound   bool       `json:"rebound"`
	CreatedAt httpx.Time `json:"created_at"`
	UpdatedAt httpx.Time `json:"updated_at"`
}

// ScheduleEntry changes the extension's status at a time of the week, in
// the zone of the extension's department.
type ScheduleEntry struct {
	ID          int64      `json:"id,string"`
	ExtensionID int64      `json:"extension_id,string"`
	Days        []int      `json:"days"`
	Time        string     `json:"time"`
	Status      Status     `json:"status"`
	CreatedAt   httpx.Time `json:"created_at"`
}
