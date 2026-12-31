package sbc

import (
	"net/netip"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// The emergency line of a site's own (docs/sbc.md, "A line of the site's own"):
// a device on the site's network, such as an analogue or mobile adapter, that the
// gateway calls emergency numbers over while the server cannot take the call.

// CanLine in Hello.Can says that the gateway knows such a line. The server sends
// one that does not neither the line nor its password.
const CanLine = "emergency_line"

// CanGiveUp in Hello.Can says that GivenUpHeader on a CANCEL is the gateway's own: it takes
// the header out of what phones send. From a gateway that does not say so the server
// ignores it.
const CanGiveUp = "given_up"

// EmergencyLine is the line as the server pushes it to the gateway, which keeps
// it in its state for when it starts without the server.
type EmergencyLine struct {
	// Address is the device's on the site's network, Port its SIP port over UDP.
	Address string `json:"address"`
	Port    int    `json:"port"`
	// User and Password are the account at the device; without a user it takes
	// calls from the gateway's address.
	User     string `json:"user,omitempty"`
	Password string `json:"password,omitempty"`
	// Calls is how many calls the line takes at once.
	Calls int `json:"calls"`
	// CallerID is the site's emergency caller ID, for a device that can show it.
	CallerID string `json:"caller_id,omitempty"`
	// Forms, Codes and Outside are how the server reads an emergency number at
	// this site (numbering.EmergencyReadingFrom).
	Forms   map[string]string       `json:"forms"`
	Codes   []string                `json:"codes,omitempty"`
	Outside []numbering.OutsideLine `json:"outside,omitempty"`
}

const (
	// MaxLineCalls is how many calls at once a line may be set to.
	MaxLineCalls = 30
	maxLineText  = 64
)

// Validate reports the first field that is out of range, by its JSON name, ""
// when all are fine.
func (l EmergencyLine) Validate() string {
	switch a, err := netip.ParseAddr(l.Address); {
	case err != nil || !OnSite(a) || a.Zone() != "":
		return "address"
	case l.Port < 1 || l.Port > 65535:
		return "port"
	case !lineText(l.User) || l.User == "" && l.Password != "" || strings.ContainsAny(l.User, " <>@:;\""):
		return "user"
	case !lineText(l.Password):
		return "password"
	case l.Calls < 1 || l.Calls > MaxLineCalls:
		return "calls"
	}
	return ""
}

func lineText(s string) bool {
	return len(s) <= maxLineText && !strings.ContainsFunc(s, func(r rune) bool { return r < ' ' || r == 0x7f })
}

// OnSite reports whether an address can be one of a site's own network.
func OnSite(a netip.Addr) bool {
	a = a.Unmap()
	return a.IsPrivate() || a.IsLinkLocalUnicast() || a.IsLoopback()
}

// The states of a line as its gateway sees it.
const (
	LineOK      = "ok"
	LineSilent  = "silent"  // the device does not answer
	LineRefused = "refused" // it refuses the account
)

// LineState is what the last check of the line found.
type LineState struct {
	State string `json:"state"`
	// Status is the SIP status of a refusal.
	Status int `json:"status,omitempty"`
	// At is when it was checked, in Unix seconds.
	At int64 `json:"at"`
}

// The ends of a call over the line.
const (
	LineAnswered  = "answered"
	LineFailed    = "failed"    // the line did not take it, or nobody answered
	LineCancelled = "cancelled" // the caller hung up before an answer
)

// LineCall is an emergency call over the site's own line, told to the server once
// it can be reached. Times are Unix seconds, 0 for never.
type LineCall struct {
	ID string `json:"id"`
	// Now is the gateway's clock as it tells the call. A small machine has no clock
	// that goes on without power, so the server counts the other times from it.
	Now int64 `json:"now"`
	// LANAddress is the phone's address, User the name it called as, which
	// nobody checked.
	LANAddress string `json:"lan_address"`
	User       string `json:"user"`
	Number     string `json:"number"`
	Outcome    string `json:"outcome"`
	Status     int    `json:"status,omitempty"`
	At         int64  `json:"at"`
	AnsweredAt int64  `json:"answered_at,omitempty"`
	EndedAt    int64  `json:"ended_at"`
}

// LineTest is a call to an ordinary number that shows that the line works. The
// server asks for it, and the gateway sends the same one back with its Outcome.
type LineTest struct {
	ID      string `json:"id"`
	Number  string `json:"number"`
	Outcome string `json:"outcome,omitempty"`
	Status  int    `json:"status,omitempty"`
	// Reason says why there was no call: "busy", "no_line" or
	// "emergency_number".
	Reason string `json:"reason,omitempty"`
}

// LineMessage is the body of a line frame. Each has one of its members.
type LineMessage struct {
	State *LineState `json:"state,omitempty"`
	Call  *LineCall  `json:"call,omitempty"`
	// Noted is the id of a call the server has written down.
	Noted string    `json:"noted,omitempty"`
	Test  *LineTest `json:"test,omitempty"`
}
