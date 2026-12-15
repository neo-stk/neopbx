package notifications

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/webpush"
)

// A fax that arrived goes to the browsers of the people the fax service
// names, as a "fax" push that names the fax and nothing about its sender.
func TestAFaxThatArrivedIsPushedToBrowsersWithoutItsSender(t *testing.T) {
	n := &Notifier{web: &webpush.Service{}, chat: make(chan browserNotice, 4)}
	on := true
	var mu sync.Mutex
	n.browsersOn = func(context.Context) bool {
		mu.Lock()
		defer mu.Unlock()
		return on
	}
	got := make(chan browserNotice, 1)
	n.sendBrowsers = func(_ context.Context, accounts []int64, m webpush.Message) (int, int, error) {
		got <- browserNotice{accounts: accounts, message: m}
		return len(accounts), 0, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go n.Run(ctx)

	at := time.Date(2026, 12, 12, 9, 30, 0, 0, time.UTC)
	n.FaxReceived([]int64{7, 9}, 41, at)
	select {
	case b := <-got:
		if !slices.Equal(b.accounts, []int64{7, 9}) {
			t.Fatalf("pushed to %v, want the box's readers 7 and 9", b.accounts)
		}
		raw, err := json.Marshal(b.message)
		if err != nil {
			t.Fatal(err)
		}
		want := `{"type":"fax","at":"2026-12-12T09:30:00.000Z","fax_id":"41"}`
		if string(raw) != want {
			t.Fatalf("pushed %s, want %s", raw, want)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no push for the fax that arrived")
	}

	// Nobody to tell: nothing goes
	n.FaxReceived(nil, 42, at)
	select {
	case b := <-got:
		t.Fatalf("pushed %+v for a fax nobody reads", b)
	case <-time.After(200 * time.Millisecond):
	}

	// The server's switch for browser pushes off: no fax push and no chat push
	mu.Lock()
	on = false
	mu.Unlock()
	n.FaxReceived([]int64{7}, 43, at)
	n.Chat(nil, []int64{7}, "5", at)
	select {
	case b := <-got:
		t.Fatalf("pushed %+v with browser pushes switched off", b)
	case <-time.After(200 * time.Millisecond):
	}
}

// A new voicemail message goes to the browsers of the box's people, also
// with no tab open, as a "voicemail" push that names the message and no
// caller (#1531).
func TestANewVoicemailIsPushedToTheBoxsPeoplesBrowsers(t *testing.T) {
	n := &Notifier{web: &webpush.Service{}, chat: make(chan browserNotice, 4)}
	n.browsersOn = func(context.Context) bool { return true }
	n.boxReaders = func(_ context.Context, box int64) ([]int64, error) {
		if box == 12 {
			return []int64{3, 4}, nil
		}
		return nil, nil
	}
	got := make(chan browserNotice, 1)
	n.sendBrowsers = func(_ context.Context, accounts []int64, m webpush.Message) (int, int, error) {
		got <- browserNotice{accounts: accounts, message: m}
		return len(accounts), 0, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go n.Run(ctx)

	at := time.Date(2026, 12, 15, 8, 0, 0, 0, time.UTC)
	n.Voicemail(12, 77, at)
	select {
	case b := <-got:
		raw, _ := json.Marshal(b.message)
		if !slices.Equal(b.accounts, []int64{3, 4}) || string(raw) != `{"type":"voicemail","at":"2026-12-15T08:00:00.000Z","message_id":"77"}` {
			t.Fatalf("pushed %s to %v", raw, b.accounts)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no push for the new message")
	}
	// A box nobody reads: nothing goes
	n.Voicemail(13, 78, at)
	select {
	case b := <-got:
		t.Fatalf("pushed %+v for a box nobody reads", b)
	case <-time.After(200 * time.Millisecond):
	}
}
