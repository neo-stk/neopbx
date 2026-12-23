package queues

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// The prompts a queue plays, by their id in the prompt catalogue.
const (
	PromptPosition         = "queue.position"
	PromptPositionNext     = "queue.position_next"
	PromptWaitMinutes      = "queue.wait_minutes"
	PromptWaitUnderMinute  = "queue.wait_less_than_a_minute"
	PromptCallbackOffer    = "queue.callback_offer"
	PromptCallbackBooked   = "queue.callback_registered"
	PromptCallbackAnnounce = "queue.callback_announce"
	// PromptMobileOffer tells an agent on their mobile which queue calls
	// and which key takes the call (#313)
	PromptMobileOffer    = "queue.mobile_offer"
	PromptFull           = "queue.full"
	PromptNoAgents       = "queue.no_agents"
	PromptAgentLoggedIn  = "queue.agent_logged_in"
	PromptAgentLoggedOut = "queue.agent_logged_out"
	// PromptHoursClosed tells an agent that logs in to a queue closed by
	// its office hours why it does not take (#308).
	PromptHoursClosed = "hours.closed"
)

// Prompt is one prompt of the catalogue with its values ("position": 3).
type Prompt struct {
	ID   string
	Vars map[string]int64
	// Key is a keypad key the prompt names ("press 2").
	Key string
	// Department is the queue's, whose prompt set speaks and whose
	// announcements play; "" takes the call's.
	Department string
	// Set is the prompt set of the queue, 0 for its department's.
	Set int64
}

// Announcer plays prompts. The prompt resolver of the prompts part is one
// (its Player); until it is wired in, Tones stands in for it.
type Announcer interface {
	// Play plays the prompts to a leg of the call in a language ("" for
	// the server's) as one playback and returns its id.
	Play(c *engine.Call, leg *engine.Leg, language string, prompts ...Prompt) (asterisk.PlaybackID, error)
}

// Bounded is an Announcer whose playbacks do not end by themselves:
// Asterisk plays a tone until it is stopped. The queue stops each of its
// playbacks after Length, so PlaybackFinished comes as for a sound file.
type Bounded interface {
	Length(prompts ...Prompt) time.Duration
}

// Tones is an Announcer that plays a tone for each prompt instead of
// speech: every prompt id has its own frequency, so a call test can check
// by ear which prompt a caller heard. Unknown ids get 1000 Hz.
type Tones map[string]int

// DefaultTones are the frequencies Tones uses when a test names none. None
// of them is a tone of the phone farm or of the test's music on hold.
var DefaultTones = Tones{
	PromptPosition:         1200,
	PromptPositionNext:     1200,
	PromptWaitMinutes:      1300,
	PromptWaitUnderMinute:  1300,
	PromptCallbackOffer:    1400,
	PromptCallbackBooked:   1450,
	PromptCallbackAnnounce: 1250,
	PromptFull:             1100,
	PromptNoAgents:         1150,
	PromptAgentLoggedIn:    1350,
	PromptAgentLoggedOut:   1050,
	PromptHoursClosed:      1025,
	PromptMobileOffer:      1075,
}

// Media returns the media URIs Tones plays for prompts: one tone of a
// second per prompt ("tone:!1200/1000").
func (t Tones) Media(prompts ...Prompt) []string {
	out := make([]string, 0, len(prompts))
	for _, p := range prompts {
		hz, ok := t[p.ID]
		if !ok {
			hz = 1000
		}
		out = append(out, fmt.Sprintf("tone:!%d/1000", hz))
	}
	return out
}

// Length is how long the tones of the prompts play.
func (t Tones) Length(prompts ...Prompt) time.Duration {
	return time.Duration(len(prompts)) * time.Second
}

// Play plays the tones of the prompts.
func (t Tones) Play(c *engine.Call, leg *engine.Leg, _ string, prompts ...Prompt) (asterisk.PlaybackID, error) {
	if len(prompts) == 0 {
		return "", fmt.Errorf("queues: nothing to play")
	}
	return c.Play(leg, t.Media(prompts...)...)
}

// String lists the tones, for logs.
func (t Tones) String() string {
	keys := make([]string, 0, len(t))
	for k := range t {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		fmt.Fprintf(&b, "%s=%d ", k, t[k])
	}
	return strings.TrimSpace(b.String())
}
