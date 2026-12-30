// Package widget is the live chat widget on a company's website
// (docs/live-chat.md): the widgets with their look, texts, office hours,
// destinations and allowed origins; the visitors' sessions with what they
// see of a conversation; the limits and the challenge that keep the public
// endpoints usable under abuse; and the grants of a visitor's call.
//
// The public endpoints face anyone on the internet. What they keep:
//
//   - a request names a widget by its public key and comes from one of the
//     widget's allowed origins (Origin header); others get 403;
//   - a session is a random token of 256 bits; the store keeps only its
//     SHA-256 and the token carries nothing else;
//   - limits per address and widget for new sessions, messages, files and
//     calls, and a proof-of-work challenge before a new session;
//   - texts are stored and handed on as text; nothing a visitor sends is
//     ever written into HTML by the server or the console.
//
// The chat (package chat) keeps the conversations agents work on; the
// channel "web" carries a session's messages there (channel.go).
package widget

import (
	"cmp"
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
)

// ChannelName is the chat channel visitor conversations run on.
const ChannelName = "web"

// Problem is a refusal the routes answer as it is: an HTTP status and a
// stable code. The text people read is "api_errors.<code>".
type Problem struct {
	Status int
	Code   string
}

func (p *Problem) Error() string { return "widget: " + p.Code }

func invalid(code string) error  { return &Problem{Status: http.StatusBadRequest, Code: code} }
func notFound(code string) error { return &Problem{Status: http.StatusNotFound, Code: code} }
func conflict(code string) error { return &Problem{Status: http.StatusConflict, Code: code} }

// The refusals of the package.
var (
	ErrNotFound           = notFound("widget_not_found")
	ErrNameInvalid        = invalid("widget_name_invalid")
	ErrDestinationInvalid = invalid("widget_destination_invalid")
	ErrOriginInvalid      = invalid("widget_origin_invalid")
	ErrLookInvalid        = invalid("widget_look_invalid")
	ErrTextsInvalid       = invalid("widget_texts_invalid")
	ErrPrechatInvalid     = invalid("widget_prechat_invalid")
	ErrLimitsInvalid      = invalid("widget_limits_invalid")
	ErrLanguageInvalid    = invalid("widget_language_invalid")
	ErrMailInvalid        = invalid("widget_mail_invalid")
	ErrChallengeInvalid   = invalid("widget_challenge_invalid")
	ErrScheduleInvalid    = invalid("widget_schedule_invalid")
	ErrBlockInvalid       = invalid("widget_block_invalid")
	ErrBlockExists        = conflict("widget_block_exists")
	ErrBlockNotFound      = notFound("widget_block_not_found")
	ErrBlocked            = &Problem{Status: http.StatusForbidden, Code: "address_blocked"}
	ErrSessionNotFound    = notFound("widget_session_not_found")
	ErrVisitorNotFound    = notFound("widget_visitor_not_found")
	ErrPictureNotFound    = notFound("widget_picture_not_found")
	ErrFieldInvalid       = invalid("widget_field_invalid")
	ErrMessageInvalid     = invalid("widget_message_invalid")
	ErrRatingInvalid      = invalid("widget_rating_invalid")
	ErrSessionEnded       = conflict("widget_session_ended")
	ErrOffline            = conflict("widget_offline")
	ErrCallsOff           = conflict("widget_calls_off")
	ErrCallOver           = conflict("widget_call_over")
	ErrTranscriptOff      = conflict("widget_transcript_off")
	ErrRatingsOff         = conflict("widget_ratings_off")
	ErrChallengeFailed    = &Problem{Status: http.StatusForbidden, Code: "widget_challenge_failed"}
	ErrOriginRefused      = &Problem{Status: http.StatusForbidden, Code: "widget_origin_refused"}
	ErrBusy               = &Problem{Status: http.StatusTooManyRequests, Code: "widget_busy"}
	ErrChatUnavailable    = &Problem{Status: http.StatusServiceUnavailable, Code: "widget_chat_unavailable"}
	ErrRateLimited        = &Problem{Status: http.StatusTooManyRequests, Code: "widget_rate_limited"}
	// ErrFilesInvalid: a message names more than MaxFilesPerMessage
	// files, or a file id that is not one.
	ErrFilesInvalid = invalid("widget_files_invalid")
	// ErrFilesTooMany: the session uploaded MaxFilesPerSession files.
	ErrFilesTooMany = &Problem{Status: http.StatusTooManyRequests, Code: "widget_files_too_many"}
	// ErrFilesRateLimited: more files than FilesPerMinute (the session),
	// FilesPerHourPerAddress (the address) or UploadsAtOnce (the server).
	ErrFilesRateLimited = &Problem{Status: http.StatusTooManyRequests, Code: "widget_files_rate_limited"}
	// ErrFilesOff: the widget takes no files (VisitorFilesMBPerDay 0).
	ErrFilesOff = conflict("widget_files_off")
	// ErrFilesDayFull: the widget's visitors uploaded its
	// VisitorFilesMBPerDay in the last 24 hours.
	ErrFilesDayFull = &Problem{Status: http.StatusTooManyRequests, Code: "widget_files_day_full"}
	// ErrFilesDiskFull: the disk of the chat's files is under the free
	// space it keeps from visitors.
	ErrFilesDiskFull = conflict("widget_files_disk_full")
	// ErrFilesTooSlow: an upload arrived slower than the server reads at
	// least.
	ErrFilesTooSlow = &Problem{Status: http.StatusRequestTimeout, Code: "widget_files_too_slow"}
)

// Refusals lists every refusal of the package, for the check that each
// has a text in the language files.
var Refusals = []error{ErrNotFound, ErrNameInvalid, ErrDestinationInvalid, ErrOriginInvalid, ErrLookInvalid, ErrTextsInvalid, ErrPrechatInvalid, ErrLimitsInvalid, ErrLanguageInvalid, ErrMailInvalid, ErrChallengeInvalid, ErrScheduleInvalid, ErrBlockInvalid, ErrBlockExists, ErrBlockNotFound, ErrBlocked, ErrSessionNotFound, ErrVisitorNotFound, ErrPictureNotFound, ErrFieldInvalid, ErrMessageInvalid, ErrRatingInvalid, ErrSessionEnded, ErrOffline, ErrCallsOff, ErrCallOver, ErrTranscriptOff, ErrRatingsOff, ErrChallengeFailed, ErrOriginRefused, ErrBusy, ErrChatUnavailable, ErrRateLimited, ErrFilesInvalid, ErrFilesTooMany, ErrFilesRateLimited, ErrFilesOff, ErrFilesDayFull, ErrFilesDiskFull, ErrFilesTooSlow, ErrBodyInvalid, ErrBodyTooLarge}

// The refusals of the public routes' bodies.
var (
	ErrBodyInvalid  = invalid("widget_body_invalid")
	ErrBodyTooLarge = &Problem{Status: http.StatusRequestEntityTooLarge, Code: "widget_body_too_large"}
)

// AsProblem returns the Problem in err, if there is one.
func AsProblem(err error) (*Problem, bool) {
	p, ok := err.(*Problem)
	if ok {
		return p, true
	}
	type unwrapper interface{ Unwrap() error }
	for {
		u, ok := err.(unwrapper)
		if !ok {
			return nil, false
		}
		err = u.Unwrap()
		if p, ok := err.(*Problem); ok {
			return p, true
		}
	}
}

// The destination kinds a widget's chat and call can go to.
var destinationKinds = []string{calling.KindExtension, "ring_group", "queue"}

// DestinationKinds lists them.
func DestinationKinds() []string { return slices.Clone(destinationKinds) }

// Languages are the languages of the widget's own texts: the console's 26.
var Languages = []string{"ar", "cs", "da", "de", "en", "es", "fi", "fr", "hi", "hu", "id", "it", "ja", "ko", "nb", "nl",
	"pl", "pt", "ro", "sv", "th", "tr", "uk", "vi", "zh", "zh-TW"}

// IsLanguage reports one of Languages.
func IsLanguage(code string) bool { return slices.Contains(Languages, code) }

// Challenge kinds. ChallengeOff needs nothing before a session;
// ChallengeProofOfWork makes the visitor's browser find a hash (challenge.go).
const (
	ChallengeOff         = "off"
	ChallengeProofOfWork = "proof_of_work"
)

// Field states of the pre-chat form.
const (
	FieldOff      = "off"
	FieldOptional = "optional"
	FieldRequired = "required"
)

// Widget is one widget of a department.
type Widget struct {
	ID              string               `json:"id"`
	DepartmentID    string               `json:"department_id"`
	Name            string               `json:"name"`
	PublicKey       string               `json:"public_key"`
	Enabled         bool                 `json:"enabled"`
	Destination     *calling.Destination `json:"destination"`
	CallEnabled     bool                 `json:"call_enabled"`
	CallDestination *calling.Destination `json:"call_destination"`
	// ScheduleID names the office hours (package schedules); empty is
	// always open.
	ScheduleID string `json:"schedule_id"`
	// Language is the widget's fixed language; empty follows the
	// visitor's browser.
	Language       string   `json:"language"`
	AllowedOrigins []string `json:"allowed_origins"`
	Look           Look     `json:"look"`
	// IconVersion names the widget's own icon, nil while its button shows
	// the speech bubble (SetIcon).
	IconVersion       *string          `json:"icon_version"`
	Texts             map[string]Texts `json:"texts"`
	Prechat           Prechat          `json:"prechat"`
	OfflineForm       bool             `json:"offline_form"`
	OfflineMailTo     string           `json:"offline_mail_to"`
	RatingsEnabled    bool             `json:"ratings_enabled"`
	TranscriptEnabled bool             `json:"transcript_enabled"`
	Challenge         string           `json:"challenge"`
	Limits            Limits           `json:"limits"`
	// VisitorFilesMBPerDay is how many MB of files the widget's visitors
	// may upload in 24 hours together; 0 takes no files.
	VisitorFilesMBPerDay int `json:"visitor_files_mb_per_day"`
	// OfferCallAfterSeconds is how long a visitor's chat waits for an agent
	// before the widget offers a call instead (#516); 0 offers none. It
	// needs the widget's calls on.
	OfferCallAfterSeconds int        `json:"offer_call_after_seconds"`
	CreatedAt             httpx.Time `json:"created_at"`
	UpdatedAt             httpx.Time `json:"updated_at"`
}

// Look is how the widget shows on the page (inventory CHAT-12).
type Look struct {
	// Color is the main colour, #rrggbb.
	Color string `json:"color"`
	// Position is the side of the page: end (right in a left-to-right
	// page) or start.
	Position string `json:"position"`
	// Style is bubble (a round button) or bar (a tab with the title).
	Style string `json:"style"`
	// Theme is light, dark, or auto (the visitor's setting).
	Theme string `json:"theme"`
	// ShowOnMobile shows the widget on narrow screens.
	ShowOnMobile bool `json:"show_on_mobile"`
	// AgentDisplay is what visitors see of the agent who answers: first
	// (the first name, what new widgets show), real (the full name) or
	// default (AgentName for everyone).
	AgentDisplay string `json:"agent_display"`
	// AgentName is the name visitors see with AgentDisplay default.
	AgentName string `json:"agent_name"`
	// AgentPicture is whose profile picture visitors see beside an answer:
	// agreed (agents who agreed to it on their account, what new widgets
	// do), all (every agent's) or off. With one name for everyone the
	// widget shows none.
	AgentPicture string `json:"agent_picture"`
	// Font is system (the visitor's, what new widgets use), website (the one
	// the page has already), serif (the visitor's serif) or ibm_plex_sans,
	// which this server hands out.
	Font string `json:"font"`
	// Animation is how the chat opens: none (what new widgets do), fade or
	// slide. A visitor whose system asks for less motion sees none.
	Animation string `json:"animation"`
}

// The values of a look.
const (
	AgentPictureOff    = "off"
	AgentPictureAgreed = "agreed"
	AgentPictureAll    = "all"

	FontSystem      = "system"
	FontWebsite     = "website"
	FontSerif       = "serif"
	FontIBMPlexSans = "ibm_plex_sans"

	AnimationNone  = "none"
	AnimationFade  = "fade"
	AnimationSlide = "slide"
)

// Texts are a widget's own texts in one language (CHAT-13). Empty fields
// take the widget's built-in texts.
type Texts struct {
	Title           string `json:"title"`
	GreetingOnline  string `json:"greeting_online"`
	GreetingOffline string `json:"greeting_offline"`
	PrivacyNotice   string `json:"privacy_notice"`
}

// Prechat is what the widget asks before a chat: each of name, email and
// phone is off, optional or required.
type Prechat struct {
	Name  string `json:"name"`
	Email string `json:"email"`
	Phone string `json:"phone"`
}

// Limits keep one address or one widget from wearing the server down.
type Limits struct {
	// SessionsPerHour is how many sessions one address may start per
	// hour and widget.
	SessionsPerHour int `json:"sessions_per_hour"`
	// MessagesPerMinute is how many messages one session may send.
	MessagesPerMinute int `json:"messages_per_minute"`
	// CallsPerHour is how many calls one address may start per hour.
	CallsPerHour int `json:"calls_per_hour"`
	// CallsAtOnce is how many visitor calls the widget carries at once.
	CallsAtOnce int `json:"calls_at_once"`
	// MaxCallSeconds ends a visitor's call after this long.
	MaxCallSeconds int `json:"max_call_seconds"`
	// WaitingChats is how many chats nobody answered yet the widget holds
	// at once, offline messages included; over it a new chat is refused as
	// busy. It also sizes the burst of new chats a minute (see Service).
	WaitingChats int `json:"waiting_chats"`
	// AnswerMinutes ends a chat nobody answered after this long.
	AnswerMinutes int `json:"answer_minutes"`
	// ChatsPerDay is how many new chats one address (an IPv6 address by
	// its /64) may start on the widget in a day; over it the widget
	// offers that address its offline form (#1069).
	ChatsPerDay int `json:"chats_per_day"`
	// WidgetChatsPerDay is how many new chats the widget takes in a day
	// from every address together; over it the widget offers everyone
	// its offline form until the day is over.
	WidgetChatsPerDay int `json:"widget_chats_per_day"`
}

// The bounds of the limits.
const (
	MaxSessionsPerHour   = 120
	MaxMessagesPerMinute = 60
	MaxCallsPerHour      = 30
	MaxCallsAtOnce       = 50
	MaxCallSecondsLimit  = 4 * 3600
	MaxWaitingChats      = 500
	MaxAnswerMinutes     = 24 * 60
	MaxChatsPerDay       = 1000
	MaxWidgetChatsPerDay = 10000
	MaxOrigins           = 20
	MaxTextRunes         = 500
	MaxMessageRunes      = 2000
	MaxNameRunes         = 80
	// MaxVisitorFilesMBPerDay bounds VisitorFilesMBPerDay.
	MaxVisitorFilesMBPerDay = 10000
	// DefaultVisitorFilesMBPerDay is VisitorFilesMBPerDay of a new widget.
	DefaultVisitorFilesMBPerDay = 200
	// MinOfferCallAfterSeconds and MaxOfferCallAfterSeconds bound
	// OfferCallAfterSeconds when it is not 0.
	MinOfferCallAfterSeconds = 30
	MaxOfferCallAfterSeconds = 1800
)

// DefaultLimits are the limits of a new widget.
func DefaultLimits() Limits {
	return Limits{SessionsPerHour: 10, MessagesPerMinute: 20, CallsPerHour: 3, CallsAtOnce: 5, MaxCallSeconds: 1800,
		WaitingChats: DefaultWaitingChats, AnswerMinutes: DefaultAnswerMinutes, ChatsPerDay: DefaultChatsPerDay,
		WidgetChatsPerDay: DefaultWidgetChatsPerDay}
}

// The defaults of the limits that keep a flood of chats from the agents.
const (
	DefaultWaitingChats      = 20
	DefaultAnswerMinutes     = 30
	DefaultChatsPerDay       = 10
	DefaultWidgetChatsPerDay = 500
)

// DefaultLook is the look of a new widget.
func DefaultLook() Look {
	return Look{Color: "#1f5fbf", Position: "end", Style: "bubble", Theme: "auto", ShowOnMobile: true, AgentDisplay: AgentFirstName,
		AgentPicture: AgentPictureAgreed, Font: FontSystem, Animation: AnimationNone}
}

// The ways a widget shows the agent who answers.
const (
	AgentFirstName = "first"
	AgentFullName  = "real"
	AgentOneName   = "default"
)

// AgentShown is the name a visitor sees of an agent whose full name and
// first name are full and first.
func (l Look) AgentShown(full, first string) string {
	switch l.AgentDisplay {
	case AgentOneName:
		return l.AgentName
	case AgentFullName:
		return full
	}
	if first != "" {
		return first
	}
	if f := strings.Fields(full); len(f) > 0 {
		return f[0]
	}
	return full
}

// New returns a widget with the defaults of a new one.
func New() Widget {
	return Widget{
		Enabled: true, AllowedOrigins: []string{}, Look: DefaultLook(), Texts: map[string]Texts{},
		Prechat: Prechat{Name: FieldOptional, Email: FieldOptional, Phone: FieldOff}, OfflineForm: true,
		RatingsEnabled: true, TranscriptEnabled: true, Challenge: ChallengeProofOfWork, Limits: DefaultLimits(),
		VisitorFilesMBPerDay: DefaultVisitorFilesMBPerDay,
	}
}

var colorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// mailPattern is a plain check of a mail address: something, @, a dot in
// the domain, no spaces or angle brackets.
var mailPattern = regexp.MustCompile(`^[^\s@<>"]+@[^\s@<>"]+\.[^\s@<>"]+$`)

// ValidMail reports a plausible mail address.
func ValidMail(s string) bool { return len(s) <= 254 && mailPattern.MatchString(s) }

func runes(s string) int { return utf8.RuneCountInString(s) }

// cleanText takes control characters out of a text people typed, keeps
// line breaks and tabs, and trims it.
func cleanText(s string) string {
	s = strings.ToValidUTF8(s, "")
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return r
		case r == '\r':
			return -1
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0):
			return -1
		case r == 0x202a || r == 0x202b || r == 0x202c || r == 0x202d || r == 0x202e || r == 0x2066 || r == 0x2067 || r == 0x2068 || r == 0x2069:
			// Bidirectional overrides would let a visitor turn the text
			// an agent reads around.
			return -1
		}
		return r
	}, s)
	return strings.TrimSpace(s)
}

// oneLine is cleanText for a field of one line.
func oneLine(s string) string {
	return strings.Join(strings.Fields(cleanText(s)), " ")
}

// Check checks a widget's fields; the department and destinations are
// checked against the store in Store.check.
func (w *Widget) Check() error {
	w.Name = oneLine(w.Name)
	if w.Name == "" || runes(w.Name) > MaxNameRunes {
		return ErrNameInvalid
	}
	if w.Language != "" && !IsLanguage(w.Language) {
		return ErrLanguageInvalid
	}
	origins, err := NormalizeOrigins(w.AllowedOrigins)
	if err != nil {
		return err
	}
	w.AllowedOrigins = origins
	l := &w.Look
	// A change that leaves the newer members out keeps their defaults.
	def := DefaultLook()
	l.AgentPicture, l.Font, l.Animation = cmp.Or(l.AgentPicture, def.AgentPicture), cmp.Or(l.Font, def.Font), cmp.Or(l.Animation, def.Animation)
	if !colorPattern.MatchString(l.Color) || !slices.Contains([]string{"end", "start"}, l.Position) ||
		!slices.Contains([]string{"bubble", "bar"}, l.Style) || !slices.Contains([]string{"light", "dark", "auto"}, l.Theme) ||
		!slices.Contains([]string{AgentFirstName, AgentFullName, AgentOneName}, l.AgentDisplay) ||
		!slices.Contains([]string{AgentPictureOff, AgentPictureAgreed, AgentPictureAll}, l.AgentPicture) ||
		!slices.Contains([]string{FontSystem, FontWebsite, FontSerif, FontIBMPlexSans}, l.Font) ||
		!slices.Contains([]string{AnimationNone, AnimationFade, AnimationSlide}, l.Animation) {
		return ErrLookInvalid
	}
	l.Color = strings.ToLower(l.Color)
	l.AgentName = oneLine(l.AgentName)
	if runes(l.AgentName) > MaxNameRunes || (l.AgentDisplay == AgentOneName && l.AgentName == "") {
		return ErrLookInvalid
	}
	if w.Texts == nil {
		w.Texts = map[string]Texts{}
	}
	for lang, t := range w.Texts {
		if !IsLanguage(lang) {
			return ErrTextsInvalid
		}
		t.Title = oneLine(t.Title)
		t.GreetingOnline, t.GreetingOffline, t.PrivacyNotice = cleanText(t.GreetingOnline), cleanText(t.GreetingOffline), cleanText(t.PrivacyNotice)
		if runes(t.Title) > MaxNameRunes || runes(t.GreetingOnline) > MaxTextRunes || runes(t.GreetingOffline) > MaxTextRunes || runes(t.PrivacyNotice) > MaxTextRunes {
			return ErrTextsInvalid
		}
		if t == (Texts{}) {
			delete(w.Texts, lang)
			continue
		}
		w.Texts[lang] = t
	}
	for _, f := range []string{w.Prechat.Name, w.Prechat.Email, w.Prechat.Phone} {
		if !slices.Contains([]string{FieldOff, FieldOptional, FieldRequired}, f) {
			return ErrPrechatInvalid
		}
	}
	w.OfflineMailTo = strings.TrimSpace(w.OfflineMailTo)
	if w.OfflineMailTo != "" && !ValidMail(w.OfflineMailTo) {
		return ErrMailInvalid
	}
	if w.Challenge != ChallengeOff && w.Challenge != ChallengeProofOfWork {
		return ErrChallengeInvalid
	}
	// A change that leaves the newer limits out keeps their defaults.
	if w.Limits.WaitingChats == 0 {
		w.Limits.WaitingChats = DefaultWaitingChats
	}
	if w.Limits.AnswerMinutes == 0 {
		w.Limits.AnswerMinutes = DefaultAnswerMinutes
	}
	if w.Limits.ChatsPerDay == 0 {
		w.Limits.ChatsPerDay = DefaultChatsPerDay
	}
	if w.Limits.WidgetChatsPerDay == 0 {
		w.Limits.WidgetChatsPerDay = DefaultWidgetChatsPerDay
	}
	m := w.Limits
	if m.WaitingChats < 1 || m.WaitingChats > MaxWaitingChats || m.AnswerMinutes < 1 || m.AnswerMinutes > MaxAnswerMinutes ||
		m.ChatsPerDay < 1 || m.ChatsPerDay > MaxChatsPerDay || m.WidgetChatsPerDay < 1 || m.WidgetChatsPerDay > MaxWidgetChatsPerDay {
		return ErrLimitsInvalid
	}
	if m.SessionsPerHour < 1 || m.SessionsPerHour > MaxSessionsPerHour || m.MessagesPerMinute < 1 || m.MessagesPerMinute > MaxMessagesPerMinute ||
		m.CallsPerHour < 1 || m.CallsPerHour > MaxCallsPerHour || m.CallsAtOnce < 1 || m.CallsAtOnce > MaxCallsAtOnce ||
		m.MaxCallSeconds < 60 || m.MaxCallSeconds > MaxCallSecondsLimit {
		return ErrLimitsInvalid
	}
	if w.VisitorFilesMBPerDay < 0 || w.VisitorFilesMBPerDay > MaxVisitorFilesMBPerDay {
		return ErrLimitsInvalid
	}
	for _, d := range []*calling.Destination{w.Destination, w.CallDestination} {
		if d != nil && !slices.Contains(destinationKinds, d.Kind) {
			return ErrDestinationInvalid
		}
	}
	if w.CallEnabled && w.CallDestination == nil {
		return ErrDestinationInvalid
	}
	// The offer of a call is 0 (off) or within its bounds, and only with
	// the widget's calls on.
	if o := w.OfferCallAfterSeconds; o != 0 && (o < MinOfferCallAfterSeconds || o > MaxOfferCallAfterSeconds || !w.CallEnabled) {
		return ErrLimitsInvalid
	}
	return nil
}

// TextsFor returns the widget's texts in a language: the language's
// own, else the widget's fixed language's, else English's, field by field.
func (w *Widget) TextsFor(lang string) Texts {
	out := w.Texts[lang]
	for _, other := range []string{w.Language, "en"} {
		if other == "" || other == lang {
			continue
		}
		o := w.Texts[other]
		if out.Title == "" {
			out.Title = o.Title
		}
		if out.GreetingOnline == "" {
			out.GreetingOnline = o.GreetingOnline
		}
		if out.GreetingOffline == "" {
			out.GreetingOffline = o.GreetingOffline
		}
		if out.PrivacyNotice == "" {
			out.PrivacyNotice = o.PrivacyNotice
		}
	}
	return out
}

func marshal(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}
