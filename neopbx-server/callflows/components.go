package callflows

import (
	"bytes"
	"encoding/json"
	"slices"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// The component types. docs/call-flows.md describes each.
const (
	TypeStart        = "start"
	TypePlay         = "play"
	TypeMenu         = "menu"
	TypeInput        = "input"
	TypeRecord       = "record"
	TypeTransfer     = "transfer"
	TypeDiscord      = "discord"
	TypeDisconnect   = "disconnect"
	TypeCondition    = "condition"
	TypeDateTime     = "date_time"
	TypeOfficeHours  = "office_hours"
	TypeSet          = "set"
	TypeLoop         = "loop"
	TypeHTTP         = "http_request"
	TypeLookup       = "lookup"
	TypeEmail        = "email"
	TypeMakeCall     = "make_call"
	TypeLog          = "log"
	TypeSpeechInput  = "speech_input"
	TypeExtensionGet = "extension_status"
	TypeSetLanguage  = "set_language"
	TypeQueueStatus  = "queue_status"
	TypeAgentLogin   = "agent_login"
	TypeRecordCall   = "record_call"
	TypeSendSMS      = "send_sms"
	TypeChatPost     = "chat_post"
	TypeWebhook      = "webhook_event"
	TypeSubFlow      = "sub_flow"
	TypeGoBack       = "go_back"
	TypeTagCall      = "tag_call"
	TypeShowCallerAs = "show_caller_as"
)

// Item is one thing a component says: a prompt of the catalogue with its
// placeholders filled from expressions, a text spoken by the text to
// speech engine (a template), or a recording a record component made (an
// expression that names it).
type Item struct {
	Prompt    string            `json:"prompt,omitempty"`
	Vars      map[string]string `json:"vars,omitempty"`
	Text      string            `json:"text,omitempty"`
	Recording string            `json:"recording,omitempty"`
}

// The defaults of a recording's check whether the caller said something:
// a soft voice on a mobile (about -40 dBFS) passes -45, line noise (about
// -60) does not; half a second is a short "hello".
const (
	DefaultQuietLevel = -45
	DefaultHeardMS    = 500
)

// discordElse are the ways of a Discord step that another one stands in for
// while they lead nowhere.
var discordElse = map[engine.DiscordEnd]engine.DiscordEnd{engine.DiscordNotAllowed: engine.DiscordUnavailable, engine.DiscordDeclined: engine.DiscordNoAnswer}

// DefaultDiscordAlone is how many seconds a caller stays alone in a Discord
// channel unless the step says otherwise.
const DefaultDiscordAlone = 60

// How a call comes to a Discord channel: it joins at once, or rings there
// until somebody presses Answer, DefaultDiscordRing seconds at most.
const (
	DiscordJoin        = "join"
	DiscordRing        = "ring"
	DefaultDiscordRing = 30
)

// The configs of the components.
type (
	StartConfig struct{}

	PlayConfig struct {
		Prompts []Item `json:"prompts"`
		// Interruptible lets a key stop the playback; the key is kept for
		// the next menu or input.
		Interruptible bool `json:"interruptible"`
	}

	MenuConfig struct {
		Prompts []Item `json:"prompts"`
		// Options are the keys the menu takes; each is an output port.
		Options        []string `json:"options"`
		TimeoutSeconds int      `json:"timeout_seconds"`
		Repeats        int      `json:"repeats"`
		MaxInvalid     int      `json:"max_invalid"`
		// Variable takes the key pressed; "" keeps it nowhere.
		Variable string `json:"variable"`
		// HideKey keeps the key pressed out of the call's record (#2829).
		HideKey bool `json:"hide_key"`
	}

	InputConfig struct {
		Prompts             []Item `json:"prompts"`
		Variable            string `json:"variable"`
		MinDigits           int    `json:"min_digits"`
		MaxDigits           int    `json:"max_digits"`
		StopKey             string `json:"stop_key"`
		TimeoutSeconds      int    `json:"timeout_seconds"`
		DigitTimeoutSeconds int    `json:"digit_timeout_seconds"`
		Repeats             int    `json:"repeats"`
		// Valid is an expression that must be true for the entry to count
		// as valid; "" takes every entry of the right length.
		Valid string `json:"valid"`
	}

	RecordConfig struct {
		Prompts        []Item `json:"prompts"`
		Variable       string `json:"variable"`
		MaxSeconds     int    `json:"max_seconds"`
		SilenceSeconds int    `json:"silence_seconds"`
		Beep           bool   `json:"beep"`
		StopKey        string `json:"stop_key"`
		// QuietLevel (dBFS) and HeardMS decide whether the caller said
		// something: a recording keeps only when at least HeardMS of it is
		// louder than QuietLevel, else the step takes "empty" and the file
		// goes. A document without them takes the defaults.
		QuietLevel int `json:"quiet_level"`
		HeardMS    int `json:"heard_ms"`
	}

	TransferConfig struct {
		// Target is "destination" or "number".
		Target      string               `json:"target"`
		Destination *calling.Destination `json:"destination"`
		// Number is a template that gives an outside number in E.164 or as
		// dialled.
		Number string `json:"number"`
		// Reach is what a number from a template may reach: ReachInternal or
		// ReachOutside; "" is a step from before the setting (reach.go).
		Reach string `json:"reach,omitempty"`
	}

	DiscordConfig struct {
		// ChannelID is the phone system's Discord channel.
		ChannelID string `json:"channel_id"`
		// AloneSeconds is how long the caller stays with nobody from Discord
		// in the channel; 0 is without end.
		AloneSeconds int `json:"alone_seconds"`
		// MaxMinutes is the longest call; 0 leaves it to the channel, whose
		// own longest call holds in any case.
		MaxMinutes int `json:"max_minutes"`
		// Welcome is what the caller hears first: "" as the channel says,
		// "standard", "none" or the key of an announcement.
		Welcome string `json:"welcome"`
		// Waiting is what the caller hears until they enter: "" as the channel
		// says, "music", "ringing" or "none". MusicClass is the music, "" the
		// channel's.
		Waiting    string `json:"waiting"`
		MusicClass string `json:"music_class"`
		// MuteHint says how to mute oneself: "" as the channel says, "on" or
		// "off".
		MuteHint string `json:"mute_hint"`
		// Enter is DiscordJoin or DiscordRing; RingSeconds is how long a call
		// rings.
		Enter       string `json:"enter"`
		RingSeconds int    `json:"ring_seconds"`
		// ChatMessage writes about the call into the channel's chat: "" as the
		// channel says, "on" or "off". A call that rings always has one, as
		// its buttons are there.
		ChatMessage string `json:"chat_message"`
		// What people in the channel hear when the caller joins, leaves and
		// rings: "" as the channel says, "standard", "none" or the key of an
		// announcement.
		SoundJoin  string `json:"sound_join"`
		SoundLeave string `json:"sound_leave"`
		SoundRing  string `json:"sound_ring"`
	}

	DisconnectConfig struct {
		Prompts []Item `json:"prompts"`
	}

	Branch struct {
		ID    string `json:"id"`
		Label string `json:"label"`
		When  string `json:"when"`
	}

	ConditionConfig struct {
		Branches []Branch `json:"branches"`
	}

	TimeRule struct {
		// Days are weekdays, 1 for Monday to 7 for Sunday; empty is every day.
		Days []int  `json:"days"`
		From string `json:"from"`
		To   string `json:"to"`
	}

	DateRange struct {
		From string `json:"from"`
		To   string `json:"to"`
	}

	DateTimeConfig struct {
		Times []TimeRule  `json:"times"`
		Dates []DateRange `json:"dates"`
		// DIDs limit the rule to calls to these numbers (E.164); empty is
		// every call. A call to another number takes "no_match".
		DIDs []string `json:"dids"`
	}

	OfficeHoursConfig struct {
		ScheduleID string `json:"schedule_id"`
	}

	Assignment struct {
		Variable string `json:"variable"`
		Value    string `json:"value"`
	}

	SetConfig struct {
		Assignments []Assignment `json:"assignments"`
	}

	LoopConfig struct {
		Count int `json:"count"`
		// Variable, when set, takes the round: 1 on the first pass.
		Variable string `json:"variable"`
	}

	Header struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	}

	Extract struct {
		Variable string `json:"variable"`
		// Path is a dotted path into the JSON answer: "customer.name",
		// "items.0.id".
		Path string `json:"path"`
	}

	HTTPConfig struct {
		Method       string    `json:"method"`
		URL          string    `json:"url"`
		Headers      []Header  `json:"headers"`
		Body         string    `json:"body"`
		ContentType  string    `json:"content_type"`
		TimeoutMS    int       `json:"timeout_ms"`
		MaxBytes     int       `json:"max_bytes"`
		Status       string    `json:"status_variable"`
		BodyVar      string    `json:"body_variable"`
		Extract      []Extract `json:"extract"`
		WhileWaiting []Item    `json:"while_waiting"`
	}

	LookupConfig struct {
		Provider string `json:"provider"`
		Number   string `json:"number"`
		// NameVariable and CompanyVariable take what the provider found.
		NameVariable    string `json:"name_variable"`
		CompanyVariable string `json:"company_variable"`
		WhileWaiting    []Item `json:"while_waiting"`
	}

	EmailConfig struct {
		To      string `json:"to"`
		Subject string `json:"subject"`
		Body    string `json:"body"`
		// Recording is the variable of the record step whose message goes
		// along as a file; "" sends none (#545).
		Recording string `json:"recording"`
	}

	MakeCallConfig struct {
		ExtensionID string `json:"extension_id"`
		Number      string `json:"number"`
		// When is "now" or "after_call": a callback once the caller hung up.
		When string `json:"when"`
		// Reach is as a transfer's. Without it the caller's own number is
		// called back.
		Reach string `json:"reach,omitempty"`
	}

	LogConfig struct {
		Message string `json:"message"`
	}

	SpeechInputConfig struct {
		Prompts        []Item `json:"prompts"`
		Variable       string `json:"variable"`
		TimeoutSeconds int    `json:"timeout_seconds"`
	}

	SetLanguageConfig struct {
		// Language is the code the call speaks from here ("de", "en"):
		// later prompts, menus and the call's next stops use it.
		Language string `json:"language"`
	}

	RecordCallConfig struct {
		// Record is "yes" (record the call once someone answers) or "no"
		// (record nothing on this call, whatever the rules say).
		Record string `json:"record"`
	}

	AgentLoginConfig struct {
		// Action is "login" or "logout": the calling extension logs in to
		// the queue or out of it, as with the agents' codes *62 and *63.
		Action string `json:"action"`
		// QueueID is the queue; "" is every queue the caller is an agent
		// of.
		QueueID string `json:"queue_id"`
	}

	QueueStatusConfig struct {
		// QueueID is the queue to check.
		QueueID string `json:"queue_id"`
		// WaitingVariable takes how many callers wait; LongestVariable how
		// many seconds the one waiting longest has waited. Both optional.
		WaitingVariable string `json:"waiting_variable"`
		LongestVariable string `json:"longest_variable"`
	}

	SendSMSConfig struct {
		// To is the number to text, a template: the caller by default.
		To   string `json:"to"`
		Text string `json:"text"`
	}

	ChatPostConfig struct {
		// Text is the message for the team chat of the flow's department,
		// a template.
		Text string `json:"text"`
	}

	WebhookConfig struct {
		// Event is the name the webhooks get, such as order_checked.
		Event string `json:"event"`
		// Variables are the flow's variables sent with their values.
		Variables []string `json:"variables"`
	}

	SubFlowConfig struct {
		// FlowID is the flow to run; its published version runs.
		FlowID string `json:"flow_id"`
		// Inputs are this flow's variables whose values the other flow's
		// variables of the same name start with.
		Inputs []string `json:"inputs"`
		// Outputs are this flow's variables that take the values of the
		// other flow's variables of the same name when it goes back.
		Outputs []string `json:"outputs"`
	}

	GoBackConfig struct{}

	TagCallConfig struct {
		// Tag is a word or a few for reports and the call log, such as
		// "order line"; the journal keeps it with the call.
		Tag string `json:"tag"`
	}

	ShowCallerAsConfig struct {
		// Name is what the phones show as the caller from here, a template
		// such as "VIP {{caller.name}}".
		Name string `json:"name"`
	}

	ExtensionStatusConfig struct {
		ExtensionID string `json:"extension_id"`
		// Variable takes the status: offline, idle, ringing, on_call,
		// on_hold.
		Variable string `json:"variable"`
	}
)

// Field describes one setting of a component for the designer's property
// panel and for the JSON Schema.
type Field struct {
	Name string `json:"name"`
	// Kind says what the setting is and how the panel edits it.
	Kind     string   `json:"kind"`
	Required bool     `json:"required"`
	Min      *int     `json:"min"`
	Max      *int     `json:"max"`
	Default  any      `json:"default"`
	Options  []string `json:"options"`
}

// The kinds of fields.
const (
	FieldPrompts     = "prompts"    // a list of Items
	FieldBool        = "boolean"    // true or false
	FieldInteger     = "integer"    // a whole number between Min and Max
	FieldText        = "text"       // plain text
	FieldExpression  = "expression" // one expression of the language
	FieldTemplate    = "template"   // text with {{expressions}}
	FieldSecretTpl   = "secret_template"
	FieldVariable    = "variable"    // the name of one of the flow's variables
	FieldChoice      = "choice"      // one of Options
	FieldKeys        = "keys"        // a list of keys of the keypad
	FieldKey         = "key"         // one key, or "" for none
	FieldDestination = "destination" // {kind, id}
	FieldBranches    = "branches"
	FieldAssignments = "assignments"
	FieldHeaders     = "headers"
	FieldExtracts    = "extracts"
	FieldTimes       = "times"
	FieldDates       = "dates"
	FieldNumbers     = "numbers" // a list of E.164 numbers
	FieldSchedule    = "schedule"
	FieldExtension   = "extension"
	FieldLanguage    = "language"        // a language code, such as de or en-GB
	FieldQueue       = "queue"           // the id of a queue
	FieldDiscord     = "discord_channel" // the id of a Discord channel
	FieldWelcome     = "welcome"         // one of Options or the key of an announcement
	FieldSound       = "sound"           // one of Options or the key of an announcement
	FieldMusic       = "music_class"     // the name of a music class, or "" for none of its own
	FieldVariables   = "variables"       // a list of the flow's variables
	FieldFlow        = "flow"            // the id of another call flow
)

// Port is an output of a component.
type Port struct {
	Name string `json:"name"`
	// Optional ports may lead nowhere: the transfer's "after_call" is
	// taken only when it leads somewhere.
	Optional bool `json:"optional"`
}

// optional reports whether a port of the component may lead nowhere.
func (c *Component) optional(name string) bool {
	for _, p := range c.Ports {
		if p.Name == name {
			return p.Optional
		}
	}
	return false
}

// Component describes one component type.
type Component struct {
	Type string `json:"type"`
	// Category groups the components in the designer's palette: call,
	// logic, tools or phone_system.
	Category string `json:"category"`
	// Ports are the outputs every node of the type has; DynamicPorts says
	// which setting adds more (the keys of a menu, the branches of a
	// condition).
	Ports        []Port  `json:"ports"`
	DynamicPorts string  `json:"dynamic_ports"`
	Fields       []Field `json:"fields"`
	// Terminal components end the flow: the call goes on elsewhere or ends.
	Terminal bool `json:"terminal"`
	// Waits is true for components that wait for the caller, a playback, a
	// timer or a request.
	Waits bool `json:"waits"`

	config func() any
}

func ip(n int) *int { return &n }

func ports(names ...string) []Port {
	out := make([]Port, len(names))
	for i, n := range names {
		out[i] = Port{Name: n}
	}
	return out
}

// Keys are the keys of the keypad, in the order menus list them.
var Keys = []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "0", "*", "#"}

// methods are the HTTP methods a request may use.
var methods = []string{"GET", "POST", "PUT", "PATCH", "DELETE"}

// What a caller of a Discord channel may hear; "" is as the channel says.
var (
	discordWelcomes = []string{"", "standard", engine.DiscordSilent}
	discordWaiting  = []string{"", "music", engine.DiscordRinging, engine.DiscordSilent}
	discordHints    = []string{"", "on", "off"}
	discordEnters   = []string{DiscordJoin, DiscordRing}
)

// Components is the catalogue of component types, in the palette's order.
var Components = []Component{
	{Type: TypeStart, Category: "call", Ports: ports("next"), config: func() any { return &StartConfig{} }},
	{Type: TypePlay, Category: "call", Ports: ports("next"), Waits: true, config: func() any { return &PlayConfig{} },
		Fields: []Field{{Name: "prompts", Kind: FieldPrompts, Required: true}, {Name: "interruptible", Kind: FieldBool, Default: false}}},
	{Type: TypeMenu, Category: "call", Ports: ports("timeout", "invalid"), DynamicPorts: "options", Waits: true,
		config: func() any { return &MenuConfig{} },
		Fields: []Field{{Name: "prompts", Kind: FieldPrompts}, {Name: "options", Kind: FieldKeys, Required: true},
			{Name: "timeout_seconds", Kind: FieldInteger, Min: ip(1), Max: ip(60), Default: 5},
			{Name: "repeats", Kind: FieldInteger, Min: ip(0), Max: ip(5), Default: 2},
			{Name: "max_invalid", Kind: FieldInteger, Min: ip(1), Max: ip(10), Default: 3},
			{Name: "variable", Kind: FieldVariable}, {Name: "hide_key", Kind: FieldBool, Default: false}}},
	{Type: TypeInput, Category: "call", Ports: ports("valid", "invalid", "timeout"), Waits: true,
		config: func() any { return &InputConfig{} },
		Fields: []Field{{Name: "prompts", Kind: FieldPrompts}, {Name: "variable", Kind: FieldVariable, Required: true},
			{Name: "min_digits", Kind: FieldInteger, Min: ip(1), Max: ip(30), Default: 1},
			{Name: "max_digits", Kind: FieldInteger, Min: ip(1), Max: ip(30), Default: 10},
			{Name: "stop_key", Kind: FieldKey, Default: "#"},
			{Name: "timeout_seconds", Kind: FieldInteger, Min: ip(1), Max: ip(60), Default: 5},
			{Name: "digit_timeout_seconds", Kind: FieldInteger, Min: ip(1), Max: ip(30), Default: 3},
			{Name: "repeats", Kind: FieldInteger, Min: ip(0), Max: ip(5), Default: 2},
			{Name: "valid", Kind: FieldExpression}}},
	{Type: TypeRecord, Category: "call", Ports: append(ports("recorded", "empty"), Port{Name: "not_kept", Optional: true}), Waits: true,
		config: func() any { return &RecordConfig{QuietLevel: DefaultQuietLevel, HeardMS: DefaultHeardMS} },
		Fields: []Field{{Name: "prompts", Kind: FieldPrompts}, {Name: "variable", Kind: FieldVariable, Required: true},
			{Name: "max_seconds", Kind: FieldInteger, Min: ip(1), Max: ip(600), Default: 120},
			{Name: "silence_seconds", Kind: FieldInteger, Min: ip(0), Max: ip(60), Default: 5},
			{Name: "beep", Kind: FieldBool, Default: true}, {Name: "stop_key", Kind: FieldKey, Default: "#"},
			{Name: "quiet_level", Kind: FieldInteger, Min: ip(-70), Max: ip(-20), Default: DefaultQuietLevel},
			{Name: "heard_ms", Kind: FieldInteger, Min: ip(100), Max: ip(5000), Default: DefaultHeardMS}}},
	{Type: TypeTransfer, Category: "call", Terminal: true, Ports: []Port{{Name: "after_call", Optional: true}},
		config: func() any { return &TransferConfig{} },
		Fields: []Field{{Name: "target", Kind: FieldChoice, Required: true, Options: []string{"destination", "number"}, Default: "destination"},
			{Name: "destination", Kind: FieldDestination}, {Name: "number", Kind: FieldTemplate},
			{Name: "reach", Kind: FieldChoice, Options: reaches, Default: ReachInternal}}},
	{Type: TypeDiscord, Category: "call", Terminal: true, Waits: true,
		Ports: append(ports(string(engine.DiscordNoAnswer), string(engine.DiscordUnavailable)),
			Port{Name: string(engine.DiscordNotAllowed), Optional: true}, Port{Name: string(engine.DiscordEnded), Optional: true}, Port{Name: string(engine.DiscordTimeUp), Optional: true},
			Port{Name: string(engine.DiscordDeclined), Optional: true}, Port{Name: string(engine.DiscordSentOn), Optional: true}),
		config: func() any {
			return &DiscordConfig{AloneSeconds: DefaultDiscordAlone, Enter: DiscordJoin, RingSeconds: DefaultDiscordRing}
		},
		Fields: []Field{{Name: "channel_id", Kind: FieldDiscord, Required: true},
			{Name: "enter", Kind: FieldChoice, Options: discordEnters, Default: DiscordJoin},
			{Name: "ring_seconds", Kind: FieldInteger, Min: ip(5), Max: ip(300), Default: DefaultDiscordRing},
			{Name: "alone_seconds", Kind: FieldInteger, Min: ip(0), Max: ip(3600), Default: DefaultDiscordAlone},
			{Name: "max_minutes", Kind: FieldInteger, Min: ip(0), Max: ip(1440), Default: 0},
			{Name: "welcome", Kind: FieldWelcome, Options: discordWelcomes},
			{Name: "waiting", Kind: FieldChoice, Options: discordWaiting},
			{Name: "music_class", Kind: FieldMusic},
			{Name: "mute_hint", Kind: FieldChoice, Options: discordHints},
			{Name: "chat_message", Kind: FieldChoice, Options: discordHints},
			{Name: "sound_join", Kind: FieldSound, Options: discordWelcomes},
			{Name: "sound_leave", Kind: FieldSound, Options: discordWelcomes},
			{Name: "sound_ring", Kind: FieldSound, Options: discordWelcomes}}},
	{Type: TypeDisconnect, Category: "call", Terminal: true, Waits: true, config: func() any { return &DisconnectConfig{} },
		Fields: []Field{{Name: "prompts", Kind: FieldPrompts}}},
	{Type: TypeSetLanguage, Category: "call", Ports: ports("next"), config: func() any { return &SetLanguageConfig{} },
		Fields: []Field{{Name: "language", Kind: FieldLanguage, Required: true, Default: "en"}}},
	{Type: TypeSpeechInput, Category: "call", Ports: ports("recognized", "no_match", "error"), Waits: true,
		config: func() any { return &SpeechInputConfig{} },
		Fields: []Field{{Name: "prompts", Kind: FieldPrompts}, {Name: "variable", Kind: FieldVariable, Required: true},
			{Name: "timeout_seconds", Kind: FieldInteger, Min: ip(1), Max: ip(30), Default: 5}}},
	{Type: TypeCondition, Category: "logic", Ports: ports("else"), DynamicPorts: "branches", config: func() any { return &ConditionConfig{} },
		Fields: []Field{{Name: "branches", Kind: FieldBranches, Required: true}}},
	{Type: TypeDateTime, Category: "logic", Ports: ports("match", "no_match"), config: func() any { return &DateTimeConfig{} },
		Fields: []Field{{Name: "times", Kind: FieldTimes}, {Name: "dates", Kind: FieldDates}, {Name: "dids", Kind: FieldNumbers}}},
	{Type: TypeOfficeHours, Category: "logic", Ports: ports("open", "closed", "break", "holiday"),
		config: func() any { return &OfficeHoursConfig{} },
		Fields: []Field{{Name: "schedule_id", Kind: FieldSchedule, Required: true}}},
	{Type: TypeSet, Category: "logic", Ports: ports("next"), config: func() any { return &SetConfig{} },
		Fields: []Field{{Name: "assignments", Kind: FieldAssignments, Required: true}}},
	{Type: TypeLoop, Category: "logic", Ports: ports("repeat", "done"), config: func() any { return &LoopConfig{} },
		Fields: []Field{{Name: "count", Kind: FieldInteger, Required: true, Min: ip(1), Max: ip(100), Default: 3},
			{Name: "variable", Kind: FieldVariable}}},
	{Type: TypeLog, Category: "logic", Ports: ports("next"), config: func() any { return &LogConfig{} },
		Fields: []Field{{Name: "message", Kind: FieldTemplate, Required: true}}},
	{Type: TypeSubFlow, Category: "logic", Ports: ports("done", "error"), Waits: true, config: func() any { return &SubFlowConfig{} },
		Fields: []Field{{Name: "flow_id", Kind: FieldFlow, Required: true}, {Name: "inputs", Kind: FieldVariables},
			{Name: "outputs", Kind: FieldVariables}}},
	{Type: TypeGoBack, Category: "logic", Terminal: true, config: func() any { return &GoBackConfig{} }},
	{Type: TypeHTTP, Category: "tools", Ports: ports("ok", "error"), Waits: true, config: func() any { return &HTTPConfig{} },
		Fields: []Field{{Name: "method", Kind: FieldChoice, Required: true, Options: methods, Default: "GET"},
			{Name: "url", Kind: FieldSecretTpl, Required: true}, {Name: "headers", Kind: FieldHeaders},
			{Name: "body", Kind: FieldSecretTpl}, {Name: "content_type", Kind: FieldText, Default: "application/json"},
			{Name: "timeout_ms", Kind: FieldInteger, Min: ip(100), Max: ip(10000), Default: 3000},
			{Name: "max_bytes", Kind: FieldInteger, Min: ip(1), Max: ip(1 << 20), Default: 65536},
			{Name: "status_variable", Kind: FieldVariable}, {Name: "body_variable", Kind: FieldVariable},
			{Name: "extract", Kind: FieldExtracts}, {Name: "while_waiting", Kind: FieldPrompts}}},
	{Type: TypeLookup, Category: "tools", Ports: ports("found", "not_found"), Waits: true, config: func() any { return &LookupConfig{} },
		Fields: []Field{{Name: "provider", Kind: FieldChoice, Required: true, Default: "phonebook"},
			{Name: "number", Kind: FieldExpression, Default: "caller.number"},
			{Name: "name_variable", Kind: FieldVariable}, {Name: "company_variable", Kind: FieldVariable},
			{Name: "while_waiting", Kind: FieldPrompts}}},
	{Type: TypeEmail, Category: "tools", Ports: ports("sent", "failed"), config: func() any { return &EmailConfig{} },
		Fields: []Field{{Name: "to", Kind: FieldTemplate, Required: true}, {Name: "subject", Kind: FieldTemplate, Required: true},
			{Name: "body", Kind: FieldTemplate, Required: true}, {Name: "recording", Kind: FieldVariable}}},
	{Type: TypeSendSMS, Category: "tools", Ports: ports("sent", "failed"), config: func() any { return &SendSMSConfig{} },
		Fields: []Field{{Name: "to", Kind: FieldTemplate, Required: true, Default: "{{caller.number}}"},
			{Name: "text", Kind: FieldTemplate, Required: true}}},
	{Type: TypeChatPost, Category: "tools", Ports: ports("sent", "failed"), config: func() any { return &ChatPostConfig{} },
		Fields: []Field{{Name: "text", Kind: FieldTemplate, Required: true}}},
	{Type: TypeWebhook, Category: "tools", Ports: ports("next"), config: func() any { return &WebhookConfig{} },
		Fields: []Field{{Name: "event", Kind: FieldText, Required: true}, {Name: "variables", Kind: FieldVariables}}},
	{Type: TypeMakeCall, Category: "phone_system", Ports: ports("next"), config: func() any { return &MakeCallConfig{} },
		Fields: []Field{{Name: "extension_id", Kind: FieldExtension, Required: true}, {Name: "number", Kind: FieldTemplate, Required: true},
			{Name: "when", Kind: FieldChoice, Required: true, Options: []string{"now", "after_call"}, Default: "after_call"},
			{Name: "reach", Kind: FieldChoice, Options: reaches, Default: ReachInternal}}},
	{Type: TypeTagCall, Category: "phone_system", Ports: ports("next"), config: func() any { return &TagCallConfig{} },
		Fields: []Field{{Name: "tag", Kind: FieldText, Required: true}}},
	{Type: TypeShowCallerAs, Category: "phone_system", Ports: ports("next"), config: func() any { return &ShowCallerAsConfig{} },
		Fields: []Field{{Name: "name", Kind: FieldTemplate, Required: true, Default: "{{caller.name}}"}}},
	{Type: TypeRecordCall, Category: "phone_system", Ports: ports("next"), config: func() any { return &RecordCallConfig{} },
		Fields: []Field{{Name: "record", Kind: FieldChoice, Required: true, Options: []string{"yes", "no"}, Default: "yes"}}},
	{Type: TypeQueueStatus, Category: "phone_system", Ports: ports("available", "busy", "nobody", "error"), Waits: true,
		config: func() any { return &QueueStatusConfig{} },
		Fields: []Field{{Name: "queue_id", Kind: FieldQueue, Required: true},
			{Name: "waiting_variable", Kind: FieldVariable}, {Name: "longest_variable", Kind: FieldVariable}}},
	{Type: TypeAgentLogin, Category: "phone_system", Ports: ports("done", "not_agent"), config: func() any { return &AgentLoginConfig{} },
		Fields: []Field{{Name: "action", Kind: FieldChoice, Required: true, Options: []string{"login", "logout"}, Default: "login"},
			{Name: "queue_id", Kind: FieldQueue}}},
	{Type: TypeExtensionGet, Category: "phone_system", Ports: ports("next"), config: func() any { return &ExtensionStatusConfig{} },
		Fields: []Field{{Name: "extension_id", Kind: FieldExtension, Required: true}, {Name: "variable", Kind: FieldVariable, Required: true}}},
}

// ComponentByType returns the component of a type.
func ComponentByType(t string) (*Component, bool) {
	for i := range Components {
		if Components[i].Type == t {
			return &Components[i], true
		}
	}
	return nil, false
}

// decodeConfig reads a node's config into the component's struct,
// refusing members the component does not have.
func decodeConfig(c *Component, raw json.RawMessage) (any, error) {
	cfg := c.config()
	if len(raw) == 0 {
		raw = json.RawMessage(`{}`)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

// PortsOf lists a node's output ports: the component's fixed ones and
// those its settings add. cfg is the decoded config, nil when it did not
// read.
func PortsOf(c *Component, cfg any) []string {
	var out []string
	switch x := cfg.(type) {
	case *MenuConfig:
		for _, k := range Keys {
			if slices.Contains(x.Options, k) {
				out = append(out, k)
			}
		}
	case *ConditionConfig:
		for _, b := range x.Branches {
			out = append(out, b.ID)
		}
	}
	for _, p := range c.Ports {
		out = append(out, p.Name)
	}
	return out
}
