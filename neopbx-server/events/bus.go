// Package events is the server's in-process publish-subscribe bus. Parts
// publish what happened (a setting changed, a call started) and others
// subscribe: the live push to browsers, webhooks, the metrics.
//
// Publish never blocks. A subscriber whose buffer is full misses the
// event, which is counted and logged.
package events

import (
	"encoding/json"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
)

// Type names the kind of an event, in lower case with underscores:
// "settings_changed", "call_started".
type Type string

// TypeSettingsChanged says saved settings changed; Data "what" names
// which (SettingsConfig and the others below), so a part that caches them
// reads them again.
const TypeSettingsChanged Type = "settings_changed"

// What a TypeSettingsChanged event names in its "what".
const (
	SettingsConfig = "config" // server_config and the environment (reload)
	SettingsI18n   = "i18n"   // a language file
	// SettingsAccounts: the sign-in settings (allow list, sessions)
	SettingsAccounts = "accounts"
)

// TypeAccessChanged says who belongs where changed: a membership, a
// system role, what a role may do, whether an account is active, an extension's
// person or multi-company mode (#766). What keeps an account's grants, its
// extension or a company's view drops it: the event sockets, the presence
// world, the voicemail lamps and the conversations agents hold.
const TypeAccessChanged Type = "access_changed"

// Event is one notification.
type Event struct {
	Type Type `json:"type"`
	// At is when it was published, set by Publish.
	At httpx.Time `json:"at"`
	// Data are the event's details; the type documents its keys.
	// Subscribers must not change the map.
	Data map[string]string `json:"data,omitempty"`
	// Payload carries details that are more than strings, such as a live
	// call (package live). The type documents what it holds. Subscribers
	// must not change it.
	Payload any `json:"payload,omitempty"`
}

// Subscriber receives events on Ch until it is unsubscribed.
type Subscriber struct {
	Ch chan Event
	// Filter is the one type it gets, "" for every type.
	Filter Type
	id     int64
}

// DefaultBuffer is how many events a subscriber's channel holds.
const DefaultBuffer = 64

// Bus delivers published events to its subscribers. The zero value is
// not usable; use NewBus.
type Bus struct {
	mu          sync.RWMutex
	subscribers map[int64]*Subscriber
	nextID      int64
	now         func() time.Time

	published, dropped atomic.Int64
}

// NewBus returns a bus without subscribers.
func NewBus() *Bus {
	return &Bus{subscribers: map[int64]*Subscriber{}, now: time.Now}
}

// Subscribe adds a subscriber with room for DefaultBuffer events. filter
// "" gets every type. Call Unsubscribe when done.
func (b *Bus) Subscribe(filter Type) *Subscriber {
	return b.SubscribeBuffered(filter, DefaultBuffer)
}

// SubscribeBuffered is Subscribe with room for n events, for a subscriber
// that must not miss events in a burst.
func (b *Bus) SubscribeBuffered(filter Type, n int) *Subscriber {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.nextID++
	sub := &Subscriber{Ch: make(chan Event, n), Filter: filter, id: b.nextID}
	b.subscribers[sub.id] = sub
	return sub
}

// Unsubscribe removes a subscriber and closes its channel. A second call
// does nothing.
func (b *Bus) Unsubscribe(sub *Subscriber) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.subscribers[sub.id]; ok {
		delete(b.subscribers, sub.id)
		close(sub.Ch)
	}
}

// Publish stamps the event with the time and hands it to every subscriber
// whose filter fits. A nil bus does nothing.
func (b *Bus) Publish(evt Event) {
	if b == nil {
		return
	}
	evt.At = httpx.TimeOf(b.now())
	b.published.Add(1)
	b.mu.RLock()
	defer b.mu.RUnlock()
	for _, sub := range b.subscribers {
		if sub.Filter != "" && sub.Filter != evt.Type {
			continue
		}
		select {
		case sub.Ch <- evt:
		default:
			b.dropped.Add(1)
			log.Printf("[events] WARN: dropped event %s for slow subscriber %d", evt.Type, sub.id)
		}
	}
}

// SettingsChanged publishes that the settings what names changed.
func (b *Bus) SettingsChanged(what string) {
	b.Publish(Event{Type: TypeSettingsChanged, Data: map[string]string{"what": what}})
}

// AccessChanged publishes TypeAccessChanged.
func (b *Bus) AccessChanged() {
	b.Publish(Event{Type: TypeAccessChanged})
}

// Count is the number of subscribers.
func (b *Bus) Count() int {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return len(b.subscribers)
}

// Published is the number of events published, for the metrics.
func (b *Bus) Published() int64 { return b.published.Load() }

// Dropped is the number of events a slow subscriber missed, counted once
// per subscriber, for the metrics.
func (b *Bus) Dropped() int64 { return b.dropped.Load() }

// Marshal is the event as JSON.
func Marshal(evt Event) []byte {
	data, _ := json.Marshal(evt)
	return data
}
