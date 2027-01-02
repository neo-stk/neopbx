// Package channel is the one interface between NeoPBX's chat and the
// ways messages reach people outside the company: SMS now, and later
// WhatsApp, Facebook Messenger and RCS as adapters of the same shape.
//
// A channel adapter does three things:
//
//   - it sends an Outbound message and answers the provider's id for it;
//   - it hands every message that comes in to the Receiver as an Inbound;
//   - it hands every change of a sent message's delivery to the Receiver
//     as a Status.
//
// The chat (package chat) is the Receiver. It keeps the conversations, the
// contacts (an Identity per channel and address), the assignment to
// agents, ring groups and queues, and the opt-outs; an adapter knows none
// of that. docs/chat.md says how a new adapter is added.
package channel

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"
)

// Identity is a person on a channel: the channel's name and the address
// there (an E.164 number for SMS), with the name the channel gave, if any.
type Identity struct {
	Channel string
	Address string
	Name    string
}

// Inbound is a message that came in.
type Inbound struct {
	Channel string
	// To is NeoPBX's own address the message was sent to (for SMS, one of
	// the server's numbers in E.164).
	To   string
	From Identity
	Text string
	// ProviderID is the provider's id of the message, for logs.
	ProviderID string
	At         time.Time
}

// Outbound is a message to send.
type Outbound struct {
	// MessageID is the chat's id of the message.
	MessageID int64
	Channel   string
	// ConversationID is the chat's conversation the message belongs to.
	ConversationID int64
	// AuthorName is the name of the agent who wrote it.
	AuthorName string
	// From is NeoPBX's own address to send from.
	From string
	To   Identity
	Text string
}

// State is how far a sent message got.
type State string

// The delivery states. A provider that reports nothing leaves a message
// at Sent.
const (
	Queued    State = "queued"
	Sent      State = "sent"
	Delivered State = "delivered"
	Failed    State = "failed"
)

// Status is a change of a sent message's delivery, by the provider's id.
type Status struct {
	Channel    string
	ProviderID string
	State      State
	// Reason is the provider's word for a failure.
	Reason string
	At     time.Time
}

// Channel is an adapter that sends messages.
type Channel interface {
	// Name is the channel's name as the API writes it ("sms").
	Name() string
	// Ready reports whether the channel is set up and can send.
	Ready(ctx context.Context) bool
	// Send hands a message to the provider and answers its id. An error
	// wrapped with Permanent will not succeed on a retry. One wrapped with
	// Unknown leaves open whether the provider took the message, so it is
	// not tried again: nobody gets a text twice. Every other error says that
	// the provider did not take it.
	Send(ctx context.Context, m Outbound) (providerID string, err error)
}

// Reacher is a channel that can tell whether a conversation's person can
// still get a message (a website visitor who is still there). The chat
// refuses an answer at once when Reachable is false, instead of queueing
// one that cannot go out.
type Reacher interface {
	Reachable(ctx context.Context, conversationID int64) bool
}

// Closer is a channel that hears when an agent closes or deletes a
// conversation on it, so the person's side can end too.
type Closer interface {
	Closed(ctx context.Context, conversationID int64)
}

// Receiver takes what adapters receive.
type Receiver interface {
	Receive(ctx context.Context, m Inbound) error
	Status(ctx context.Context, s Status) error
}

// permanent marks an error a retry will not fix.
type permanent struct{ err error }

func (p permanent) Error() string { return p.err.Error() }
func (p permanent) Unwrap() error { return p.err }

// Permanent wraps err so IsPermanent reports it: a refused number, a
// message the provider will never take.
func Permanent(err error) error {
	if err == nil {
		return nil
	}
	return permanent{err}
}

// IsPermanent reports whether err was wrapped with Permanent.
func IsPermanent(err error) bool {
	var p permanent
	return errors.As(err, &p)
}

// unknown marks an error after which the message may have gone out.
type unknown struct{ err error }

func (u unknown) Error() string { return u.err.Error() }
func (u unknown) Unwrap() error { return u.err }

// Unknown wraps err so IsUnknown reports it: the message was handed over
// and no answer says what became of it.
func Unknown(err error) error {
	if err == nil {
		return nil
	}
	return unknown{err}
}

// IsUnknown reports whether err was wrapped with Unknown.
func IsUnknown(err error) bool {
	var u unknown
	return errors.As(err, &u)
}

// Registry holds the channels of a server by name.
type Registry struct {
	mu       sync.RWMutex
	channels map[string]Channel
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry { return &Registry{channels: map[string]Channel{}} }

// Add registers a channel; a second one with the same name replaces it.
func (r *Registry) Add(c Channel) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.channels[c.Name()] = c
}

// Get returns the channel of that name.
func (r *Registry) Get(name string) (Channel, bool) {
	if r == nil {
		return nil, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	c, ok := r.channels[name]
	return c, ok
}

// Names lists the registered channels.
func (r *Registry) Names() []string {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, 0, len(r.channels))
	for n := range r.channels {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}
