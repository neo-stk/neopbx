package widget

import (
	"context"
	"sync"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
)

// MemoryInbox is an Inbox in memory, for tests: it keeps what it got and
// numbers conversations from 1.
type MemoryInbox struct {
	mu         sync.Mutex
	Deliveries []Delivery
	EndedIDs   []int64
	next       int64
	// Err, when set, is answered by Deliver.
	Err error
	// Nobody makes Staffed answer false: no agent answers.
	Nobody bool
	// Uploads are the files Upload kept, numbered from 1.
	Uploads []FileUpload
	// Full makes Room answer ErrFilesDiskFull.
	Full bool
	// Rules are what FileRules answers.
	Rules FileRules
}

// Deliver keeps the delivery and answers its conversation.
func (m *MemoryInbox) Deliver(_ context.Context, d Delivery) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return 0, m.Err
	}
	if d.ConversationID == 0 {
		m.next++
		d.ConversationID = m.next
	}
	m.Deliveries = append(m.Deliveries, d)
	return d.ConversationID, nil
}

// Staffed answers true unless Nobody is set.
func (m *MemoryInbox) Staffed(context.Context, int64, calling.Destination) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return !m.Nobody
}

// Ended keeps the conversation that ended.
func (m *MemoryInbox) Ended(_ context.Context, conversationID, _ int64, _ string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.EndedIDs = append(m.EndedIDs, conversationID)
	return nil
}

// Upload keeps the file and answers it with its number.
func (m *MemoryInbox) Upload(_ context.Context, u FileUpload) (File, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Uploads = append(m.Uploads, u)
	return File{ID: idText(int64(len(m.Uploads))), Name: u.Name, MediaType: "application/octet-stream", SizeBytes: int64(len(u.Data))}, nil
}

// Room answers ErrFilesDiskFull while Full is set.
func (m *MemoryInbox) Room(context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Full {
		return ErrFilesDiskFull
	}
	return nil
}

// FileRules answers Rules, or the chat's visitor files of 25 MB when it
// is empty.
func (m *MemoryInbox) FileRules(context.Context) (FileRules, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Rules.Types == nil {
		return FileRules{Types: []string{".pdf", ".png", ".txt"}, MaxBytes: 25 << 20}, nil
	}
	return m.Rules, nil
}

// All returns a copy of the deliveries.
func (m *MemoryInbox) All() []Delivery {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Delivery(nil), m.Deliveries...)
}
