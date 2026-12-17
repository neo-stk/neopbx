package live

import "github.com/neodeskapp/neopbx/neopbx-server/events"

// The types of the messages of ring group calls and pages (#319).
const (
	TypeRingGroupCall = "ring_group.call"
	TypePagingCall    = "paging_group.call"
)

// RingGroupCall is a call to a ring group after its state changed: which
// members ring now, or who answered.
type RingGroupCall struct {
	RingGroupID  string `json:"ring_group_id"`
	DepartmentID string `json:"department_id"`
	CallID       string `json:"call_id"`
	// State is ringing, answered, no_answer or cancelled.
	State string `json:"state"`
	// Ringing are the extension ids of the members that ring now.
	Ringing    []string `json:"ringing"`
	AnsweredBy string   `json:"answered_by"`
}

// PagingCall is a page after its state changed.
type PagingCall struct {
	PagingGroupID string `json:"paging_group_id"`
	DepartmentID  string `json:"department_id"`
	CallID        string `json:"call_id"`
	// State is dialling while the page goes on; refused, unavailable,
	// no_answer, cancelled or ended once it is over.
	State string `json:"state"`
	// Devices is how many devices were paged, Answered how many listen.
	Devices  int `json:"devices"`
	Answered int `json:"answered"`
}

// PublishRingGroupCall puts a ring group call's change on the bus: people
// with ringgroup.view in the group's department get it.
func PublishRingGroupCall(bus *events.Bus, c RingGroupCall) {
	if c.Ringing == nil {
		c.Ringing = []string{}
	}
	publish(bus, &Message{Type: TypeRingGroupCall, RingGroupCall: &c,
		Audience: Audience{Permission: "ringgroup.view", Department: parseID(c.DepartmentID)}})
}

// PublishPagingCall puts a page's change on the bus: people with
// ringgroup.view in the paging group's department get it.
func PublishPagingCall(bus *events.Bus, c PagingCall) {
	publish(bus, &Message{Type: TypePagingCall, PagingCall: &c,
		Audience: Audience{Permission: "ringgroup.view", Department: parseID(c.DepartmentID)}})
}
