package chat

import (
	"context"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// The webhook events of the chat (docs/webhooks.md). Only conversations
// with people outside send them: team chat is private between its
// members.
const (
	// WebhookConversationStarted is a new external conversation: an SMS
	// or a website visitor's first message, or an agent who started an
	// SMS conversation.
	WebhookConversationStarted = "chat.conversation_started"
	// WebhookMessageReceived is a message from a person outside, by SMS
	// or from the website.
	WebhookMessageReceived = "chat.message_received"
)

// Who wrote what a webhook event is about.
const (
	SenderContact = "contact" // the person outside, by SMS
	SenderVisitor = "visitor" // a website visitor
	SenderAccount = "account" // an agent who started an SMS conversation
)

// Emitter queues webhook events (webhooks.Service). It drops a type no
// webhook wants at once and never waits for a delivery.
type Emitter interface {
	Emit(ctx context.Context, typ, department string, data any)
}

// WebhookEvent is what a webhook learns of a conversation or a message.
// It never carries a message's text, a file or its name, a person's name,
// address or e-mail: only which conversation, on which channel, who kind
// of sender, an SMS sender's number masked to its last three digits, and
// when.
type WebhookEvent struct {
	ConversationID string `json:"conversation_id"`
	// ConversationKind is external: only conversations with people
	// outside send events.
	ConversationKind string `json:"conversation_kind"`
	// Channel is sms or web (the live chat on a website).
	Channel string `json:"channel"`
	// DepartmentID is the conversation's department.
	DepartmentID string `json:"department_id"`
	// MessageID is the message of chat.message_received.
	MessageID string `json:"message_id,omitempty"`
	// SenderKind is contact (an SMS), visitor (the website) or account
	// (an agent who started an SMS conversation).
	SenderKind string `json:"sender_kind"`
	// Sender is an SMS sender's number with only its last three digits
	// ("...017"); left out for visitors and agents.
	Sender     string     `json:"sender,omitempty"`
	OccurredAt httpx.Time `json:"occurred_at"`
}

// SetWebhooks sets where the chat's webhook events go, after the start
// (the console makes the webhooks after the chat).
func (s *Service) SetWebhooks(e Emitter) { s.o.Webhooks = e }

// hookEvent is a webhook event to queue once the transaction is
// committed.
type hookEvent struct {
	typ string
	ev  WebhookEvent
}

// externalHooks are the events of a message from outside, or of a
// conversation an agent started (message 0): conversation_started for a
// new conversation, message_received for a message. sender is the
// address an SMS came from, masked here.
func externalHooks(c conversationRow, started bool, message int64, kind, sender string, at time.Time) []hookEvent {
	ev := WebhookEvent{ConversationID: idText(c.ID), ConversationKind: c.Kind, Channel: c.Channel,
		DepartmentID: idText(c.DepartmentID.Int64), SenderKind: kind, OccurredAt: httpx.TimeOf(at)}
	if kind == SenderContact && sender != "" {
		ev.Sender = numbering.Mask(sender)
	}
	var out []hookEvent
	if started {
		out = append(out, hookEvent{WebhookConversationStarted, ev})
	}
	if message != 0 {
		ev.MessageID = idText(message)
		out = append(out, hookEvent{WebhookMessageReceived, ev})
	}
	return out
}

// emitHooks queues the events for the webhooks of the conversation's
// department: after the commit, and only queued, so a slow webhook never
// holds up a message.
func (s *Service) emitHooks(ctx context.Context, evs []hookEvent) {
	if s.o.Webhooks == nil {
		return
	}
	for _, e := range evs {
		s.o.Webhooks.Emit(ctx, e.typ, e.ev.DepartmentID, e.ev)
	}
}
