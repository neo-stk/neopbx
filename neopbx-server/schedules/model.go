// Package schedules holds office hours: schedules with weekly hours,
// breaks, holidays of their own and public holiday sets, open days with
// their own hours, a time zone, and an override that opens or closes
// them by hand. A schedule has no number: DIDs, inbound rules, IVR menus
// and later features point at it by id and send calls elsewhere while it
// is not open. A department may mark one schedule as its own office hours.
// docs/office-hours.md describes the model.
package schedules

import (
	"errors"
	"net/http"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/announcements"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// Problem is a refusal the routes answer as it is: an HTTP status and a
// stable code with the text api_errors.<code>.
type Problem struct {
	Status int
	Code   string
}

func (p *Problem) Error() string { return "schedules: " + p.Code }

// AsProblem returns the Problem in err, if there is one.
func AsProblem(err error) (*Problem, bool) {
	var p *Problem
	ok := errors.As(err, &p)
	return p, ok
}

// The refusals of the package.
var (
	ErrNotFound       = &Problem{http.StatusNotFound, "schedule_not_found"}
	ErrNameInvalid    = &Problem{http.StatusBadRequest, "name_invalid"}
	ErrRangeInvalid   = &Problem{http.StatusBadRequest, "schedule_range_invalid"}
	ErrHolidayInvalid = &Problem{http.StatusBadRequest, "schedule_holiday_invalid"}
	ErrOpenDayInvalid = &Problem{http.StatusBadRequest, "schedule_open_day_invalid"}
	// ErrOpenDayTwice refuses two open days that meet on a date; it comes
	// in an OpenDaysMeet, which names them.
	ErrOpenDayTwice    = &Problem{http.StatusBadRequest, "schedule_open_day_twice"}
	ErrSetUnknown      = &Problem{http.StatusBadRequest, "holiday_set_unknown"}
	ErrTimeZoneInvalid = &Problem{http.StatusBadRequest, "time_zone_invalid"}
	ErrCodeInvalid     = &Problem{http.StatusBadRequest, "schedule_code_invalid"}
	ErrCodeTaken       = &Problem{http.StatusConflict, "schedule_code_taken"}
	ErrOverrideInvalid = &Problem{http.StatusBadRequest, "schedule_override_invalid"}
	ErrInUse           = &Problem{http.StatusConflict, "schedule_in_use"}
	// ErrUsedElsewhere refuses to move a schedule to another department
	// in multi-company mode while records of the department it leaves
	// follow it (#384).
	ErrUsedElsewhere = &Problem{http.StatusConflict, "used_by_another_company"}
	ErrDepartment    = &Problem{http.StatusBadRequest, "department_invalid"}
	// ErrAnnouncementInvalid: a holiday plays an announcement that is gone
	// or another company's.
	ErrAnnouncementInvalid = &Problem{http.StatusBadRequest, announcements.ErrInvalid.Code}
	ErrSetNotFound         = &Problem{http.StatusNotFound, "holiday_set_not_found"}
)

// OpenDaysMeet is the refusal of two open days that share a date (midnight
// UTC): ErrOpenDayTwice with their names and the first such date.
type OpenDaysMeet struct {
	Name, Other string
	Date        time.Time
}

func (e *OpenDaysMeet) Error() string { return ErrOpenDayTwice.Error() }
func (e *OpenDaysMeet) Unwrap() error { return ErrOpenDayTwice }

// Refusals lists every refusal, so a test can check each has its text.
var Refusals = []*Problem{ErrNotFound, ErrNameInvalid, ErrRangeInvalid, ErrHolidayInvalid, ErrOpenDayInvalid,
	ErrOpenDayTwice, ErrSetUnknown, ErrTimeZoneInvalid, ErrCodeInvalid, ErrCodeTaken, ErrOverrideInvalid, ErrInUse, ErrDepartment, ErrSetNotFound, ErrUsedElsewhere, ErrAnnouncementInvalid}

// Days are the weekdays in the order a week has them in the console,
// Monday first.
var Days = []string{"monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"}

// dayOf maps a day's name to Go's weekday.
var dayOf = map[string]time.Weekday{
	"monday": time.Monday, "tuesday": time.Tuesday, "wednesday": time.Wednesday, "thursday": time.Thursday,
	"friday": time.Friday, "saturday": time.Saturday, "sunday": time.Sunday,
}

// Range is a stretch of one weekday: from Start to End, both "HH:MM"
// in the schedule's time zone. End may be "24:00". A stretch over
// midnight is two ranges.
type Range struct {
	Day   string `json:"day"`
	Start string `json:"start"`
	End   string `json:"end"`
}

// Holiday is a day or a run of days a schedule is closed: Date, and
// EndDate for more than one day ("" for one), both "YYYY-MM-DD". A
// yearly holiday comes back on the same month and day every year.
type Holiday struct {
	Name    string `json:"name"`
	Date    string `json:"date"`
	EndDate string `json:"end_date"`
	Yearly  bool   `json:"yearly"`
	// Prompt is what an IVR menu plays on the holiday before the call goes
	// where the hours send it: an announcement's key (package
	// announcements) or a prompt of the catalogue; "" plays nothing.
	Prompt string `json:"prompt"`
}

// OpenDay is a day or a run of days with hours of its own, such as one
// Saturday before Christmas. The dates read as a holiday's. On such a day
// Hours alone count: the weekly hours, the breaks and a holiday of the same
// date do not.
type OpenDay struct {
	Name    string `json:"name"`
	Date    string `json:"date"`
	EndDate string `json:"end_date"`
	Yearly  bool   `json:"yearly"`
	// Hours are the open times of each of its days, one at least.
	Hours []DayRange `json:"hours"`
}

// DayRange is a stretch of an open day, from Start to End as in Range.
type DayRange struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

// Override opens or closes a schedule by hand, until a moment or until
// it is taken back.
type Override struct {
	State engine.HoursState `json:"state"`
	// Until ends the override; nil keeps it until it is taken back.
	Until *httpx.Time `json:"until"`
	SetAt httpx.Time  `json:"set_at"`
	// SetBy names who set it: an account's username, or "extension 201"
	// for a feature code.
	SetBy string `json:"set_by"`
}

// Schedule is a row of schedules.
type Schedule struct {
	ID           int64  `json:"id,string"`
	DepartmentID int64  `json:"department_id,string"`
	Name         string `json:"name"`
	// TimeZone is an IANA zone; "" takes the department's, then the
	// server's.
	TimeZone string `json:"time_zone"`
	// DepartmentHours marks the department's own office hours; a
	// department has at most one.
	DepartmentHours bool `json:"department_hours"`
	// Code is the digits after the dial codes of office hours ("" for
	// none): by default *51*<code> opens it, *52*<code> closes it,
	// *53*<code> follows the schedule again (OverrideCodes).
	Code        string     `json:"code"`
	Hours       []Range    `json:"hours"`
	Breaks      []Range    `json:"breaks"`
	Holidays    []Holiday  `json:"holidays"`
	HolidaySets []string   `json:"holiday_sets"`
	OpenDays    []OpenDay  `json:"open_days"`
	Override    *Override  `json:"override"`
	CreatedAt   httpx.Time `json:"created_at"`
	UpdatedAt   httpx.Time `json:"updated_at"`
}

// Use is a record that sends calls by a schedule.
type Use struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
	Name string `json:"name"`
}

// The kinds of Use.
const (
	UseDID         = "did"
	UseInboundRule = "inbound_rule"
	UseIVRMenu     = "ivr_menu"
	// UseLiveChatWidget is a live chat widget that follows the hours
	// (package widget): outside them it shows its offline form.
	UseLiveChatWidget = "live_chat_widget"
	// UseQueue is a call queue whose agents follow the hours (#308):
	// logged out while closed.
	UseQueue = "queue"
	// UseRingGroup is a ring group whose calls go elsewhere outside the
	// hours (#316).
	UseRingGroup = "ring_group"
	// UseSMSNumber is an SMS number whose new conversations go to its
	// closed destination outside the hours (#517).
	UseSMSNumber = "sms_number"
)
