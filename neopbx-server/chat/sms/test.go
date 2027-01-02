package sms

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/chat/channel"
)

// Sent is one message the test provider took.
type Sent struct {
	ID, From, To, Text string
}

// Test is the provider of the test stack and the Go tests. It sends
// nothing: it keeps the last messages it took, answers ids "test-<n>",
// and refuses the number +4930231259999 for good, so a test can see a
// failure. Its webhook takes unsigned JSON:
//
//	{"event": "inbound", "from": "+493023125801", "to": "+493023125001", "text": "Hello"}
//	{"event": "status", "id": "test-1", "state": "delivered"}
type Test struct {
	mu   sync.Mutex
	n    int
	sent []Sent
}

// TestRefused is the number the test provider refuses.
const TestRefused = "+4930231259999"

// NewTest returns an empty test provider.
func NewTest() *Test { return &Test{} }

// Name is "test".
func (t *Test) Name() string { return ProviderTest }

// Send keeps the message.
func (t *Test) Send(_ context.Context, from, to, text string) (string, error) {
	if to == TestRefused {
		return "", channel.Permanent(errors.New("test: number refused"))
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.n++
	id := "test-" + strconv.Itoa(t.n)
	t.sent = append(t.sent, Sent{ID: id, From: from, To: to, Text: text})
	if len(t.sent) > 100 {
		t.sent = t.sent[len(t.sent)-100:]
	}
	return id, nil
}

// Outbox answers the messages the provider took, oldest first.
func (t *Test) Outbox() []Sent {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]Sent(nil), t.sent...)
}

type testEvent struct {
	Event string `json:"event"`
	From  string `json:"from"`
	To    string `json:"to"`
	Text  string `json:"text"`
	ID    string `json:"id"`
	State string `json:"state"`
}

// Webhook reads one event.
func (t *Test) Webhook(_ *http.Request, _ string, body []byte) ([]Event, error) {
	var e testEvent
	if err := json.Unmarshal(body, &e); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	switch e.Event {
	case "inbound":
		return []Event{{Inbound: &channel.Inbound{Channel: Name, To: e.To, From: channel.Identity{Channel: Name, Address: e.From},
			Text: e.Text, At: now}}}, nil
	case "status":
		st := channel.State(e.State)
		if st != channel.Sent && st != channel.Delivered && st != channel.Failed {
			return nil, errors.New("test: unknown state")
		}
		return []Event{{Status: &channel.Status{Channel: Name, ProviderID: e.ID, State: st, At: now}}}, nil
	}
	return nil, errors.New("test: unknown event")
}
