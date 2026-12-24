// Package ivr is the digital receptionist: IVR menus with a number in the
// number space, a greeting per language (a prompt or an uploaded
// recording), options per key, direct dialling of extensions, timeouts,
// wrong keys, nested menus and office hours. The menu itself is an
// engine application entered through the destination kind "ivr_menu".
// docs/ivr.md describes it.
package ivr

import (
	"errors"
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/announcements"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
)

// Kind is the destination kind of a menu, and its kind in the number
// space.
const Kind = "ivr_menu"

// Problem is a refusal the routes answer as it is.
type Problem struct {
	Status int
	Code   string
}

func (p *Problem) Error() string { return "ivr: " + p.Code }

// AsProblem returns the Problem in err, if there is one.
func AsProblem(err error) (*Problem, bool) {
	var p *Problem
	ok := errors.As(err, &p)
	return p, ok
}

// The refusals of the package.
var (
	ErrNotFound         = &Problem{http.StatusNotFound, "ivr_menu_not_found"}
	ErrOptionInvalid    = &Problem{http.StatusBadRequest, "ivr_option_invalid"}
	ErrGreetingInvalid  = &Problem{http.StatusBadRequest, "ivr_greeting_invalid"}
	ErrLanguageInvalid  = &Problem{http.StatusBadRequest, "ivr_language_invalid"}
	ErrSettingsInvalid  = &Problem{http.StatusBadRequest, "ivr_settings_invalid"}
	ErrPromptSetInvalid = &Problem{http.StatusBadRequest, "ivr_prompt_set_invalid"}
	// ErrAnnouncementInvalid: a greeting or an option plays an announcement
	// that is gone or another company's.
	ErrAnnouncementInvalid = &Problem{http.StatusBadRequest, announcements.ErrInvalid.Code}
	ErrLoop                = &Problem{http.StatusBadRequest, "ivr_loop"}
	ErrAudioInvalid        = &Problem{http.StatusBadRequest, "audio_invalid"}
	ErrAudioTooLarge       = &Problem{http.StatusRequestEntityTooLarge, "audio_too_large"}
	ErrRecordingMissing    = &Problem{http.StatusNotFound, "recording_not_found"}
	// ErrFilesAway refuses an upload while the drive with the greetings is
	// away: the drive would cover it once it is back.
	ErrFilesAway = &Problem{http.StatusConflict, "prompt_drive_away"}
)

// Refusals lists every refusal, so a test can check each has its text.
var Refusals = []*Problem{ErrNotFound, ErrOptionInvalid, ErrGreetingInvalid, ErrLanguageInvalid, ErrSettingsInvalid,
	ErrLoop, ErrAudioInvalid, ErrAudioTooLarge, ErrRecordingMissing, ErrFilesAway, ErrPromptSetInvalid, ErrAnnouncementInvalid}

// The actions of an option.
const (
	// ActionDestination sends the call to the option's destination.
	ActionDestination = "destination"
	// ActionRepeat plays the menu again.
	ActionRepeat = "repeat"
	// ActionEndCall says goodbye and hangs up.
	ActionEndCall = "end_call"
	// ActionBack goes back to the menu the caller came from.
	ActionBack = "back"
	// ActionLanguage sets the caller's language and plays the menu again
	// in it, or sends the call to the option's destination when it has
	// one.
	ActionLanguage = "language"
	// ActionDialByName lets the caller spell the name of the person they
	// want on the keypad (byname.go).
	ActionDialByName = "dial_by_name"
)

// Actions lists the actions of an option.
var Actions = []string{ActionDestination, ActionRepeat, ActionEndCall, ActionBack, ActionLanguage, ActionDialByName}

// Keys are the keys an option can take.
var Keys = []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "0", "*", "#"}

// Option is what a key does.
type Option struct {
	Key         string               `json:"key"`
	Action      string               `json:"action"`
	Destination *calling.Destination `json:"destination"`
	// Language is the language an ActionLanguage option sets.
	Language string `json:"language"`
	// Prompt is what the spoken menu says for the option ("For sales,
	// press 1."), a prompt key such as ivr.option_sales; "" says nothing.
	Prompt string `json:"prompt"`
}

// Greeting is what the menu plays in a language ("" for every language
// without a greeting of its own): a prompt followed by what the options
// say, or a recording an admin uploaded, which replaces both.
type Greeting struct {
	Language     string `json:"language"`
	Prompt       string `json:"prompt"`
	HasRecording bool   `json:"has_recording"`
}

// LanguageRule picks the language for callers whose number matches
// (numbering.Match), before any key is pressed.
type LanguageRule struct {
	CallerPattern string `json:"caller_pattern"`
	Language      string `json:"language"`
}

// Menu is a row of ivr_menus.
type Menu struct {
	ID           int64  `json:"id,string"`
	Number       string `json:"number"`
	DepartmentID int64  `json:"department_id,string"`
	Name         string `json:"name"`
	// Language is the menu's language for callers no rule and no key
	// gave one; "" takes the department's.
	Language string `json:"language"`
	// PromptSetID is the prompt set the menu speaks with; "" takes the
	// sound packs.
	PromptSetID   string         `json:"prompt_set_id"`
	Greetings     []Greeting     `json:"greetings"`
	Options       []Option       `json:"options"`
	LanguageRules []LanguageRule `json:"language_rules"`
	// DirectDial lets callers dial an extension during the menu.
	DirectDial bool `json:"direct_dial"`
	// TimeoutSeconds is how long the menu waits for a key after the
	// greeting.
	TimeoutSeconds int `json:"timeout_seconds"`
	// Repeats is how often the greeting plays again when no key comes,
	// before the timeout destination takes the call.
	Repeats int `json:"repeats"`
	// MaxInvalid is how many wrong keys the menu takes before the
	// invalid destination takes the call.
	MaxInvalid int `json:"max_invalid"`
	// TimeoutDestination and InvalidDestination take the call when no
	// key or only wrong keys came; nil says goodbye and hangs up.
	TimeoutDestination *calling.Destination `json:"timeout_destination"`
	InvalidDestination *calling.Destination `json:"invalid_destination"`
	calling.OfficeHours
	CreatedAt httpx.Time `json:"created_at"`
	UpdatedAt httpx.Time `json:"updated_at"`
}

// The limits of a menu's settings.
const (
	DefaultTimeoutSeconds = 5
	DefaultRepeats        = 2
	DefaultMaxInvalid     = 3
	// MaxVisits is how many menus one call may enter. A call that enters
	// more ends: callers who press nothing must not go round for ever.
	MaxVisits = 20
)
