package live

import "github.com/neodeskapp/neopbx/neopbx-server/events"

// TypeQueueMissedHandled says that someone handled an abandoned call on a
// queue's follow-up list (#309), so the other lists drop it.
const TypeQueueMissedHandled = "queue.missed_handled"

// QueueMissed is the follow-up entry that was handled.
type QueueMissed struct {
	CallID  string `json:"call_id"`
	QueueID string `json:"queue_id"`
}

// PublishQueueMissedHandled reaches whoever sees the queue's follow-up
// list: queue.view in its department, and its agents and supervisors by
// their extensions.
func PublishQueueMissedHandled(bus *events.Bus, qm QueueMissed, departmentID string, extensions []string) {
	publish(bus, &Message{Type: TypeQueueMissedHandled, QueueMissed: &qm,
		Audience: Audience{Permission: "queue.view", Department: parseID(departmentID), Extensions: extensions}})
}
