package widget

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
)

// A widget's bucket takes WaitingChats new chats at once, then refills
// one every BucketRefill / WaitingChats.
func TestAWidgetsNewChatsComeInABurstThenSlowly(t *testing.T) {
	now := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)
	s := NewService(Options{Now: func() time.Time { return now }})
	w := New()
	w.ID, w.Limits.WaitingChats = "1", 4
	for i := 0; i < 4; i++ {
		if !s.takeBucket(w, false) {
			t.Fatalf("new chat %d of the burst was refused", i+1)
		}
	}
	if s.takeBucket(w, false) {
		t.Error("a fifth new chat at once was let in")
	}
	// Offline messages have a bucket of their own.
	if !s.takeBucket(w, true) {
		t.Error("an offline message was refused after a burst of chats")
	}
	// Another widget has a bucket of its own.
	other := w
	other.ID = "2"
	if !s.takeBucket(other, false) {
		t.Error("another widget's chat was refused")
	}
	now = now.Add(BucketRefill/4 - time.Second)
	if s.takeBucket(w, false) {
		t.Error("a token came back before its time")
	}
	now = now.Add(2 * time.Second)
	if !s.takeBucket(w, false) {
		t.Error("a token did not come back after BucketRefill / WaitingChats")
	}
	if s.takeBucket(w, false) {
		t.Error("two tokens came back")
	}
}

// Widgets of one team share a bucket, each up to its own WaitingChats: a
// small one is refused once the team took that many, and takes none of a
// larger one's room (P127).
func TestASmallWidgetLeavesALargerOneOfItsTeamItsRoom(t *testing.T) {
	now := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)
	s := NewService(Options{Now: func() time.Time { return now }})
	large, small := New(), New()
	large.ID, large.Limits.WaitingChats = "1", 20
	small.ID, small.Limits.WaitingChats = "2", 2
	large.Destination = &calling.Destination{Kind: "ring_group", ID: "1"}
	small.Destination = large.Destination
	if !s.takeBucket(large, false) || !s.takeBucket(small, false) {
		t.Fatal("the first two chats of the team were refused")
	}
	for i := 0; i < 5; i++ {
		if s.takeBucket(small, false) {
			t.Fatal("the small widget took more than its two")
		}
	}
	if !s.bucketEmpty(small) || s.bucketEmpty(large) {
		t.Fatal("want the small widget busy and the large one not")
	}
	n := 0
	for s.takeBucket(large, false) {
		n++
	}
	if n != 18 {
		t.Fatalf("the large widget took %d more chats, want 18", n)
	}
}

// A challenge costs more while chats wait, and one issued cheaper than
// the widget now asks is refused.
func TestAHarderChallengeIsRefusedWithLessWork(t *testing.T) {
	p := NewProofOfWork(4)
	easy, err := p.IssueHarder(7, 0)
	if err != nil {
		t.Fatal(err)
	}
	hard, _ := p.IssueHarder(7, 3)
	if easy.Bits != 4 || hard.Bits != 7 {
		t.Fatalf("bits %d and %d", easy.Bits, hard.Bits)
	}
	if err := p.VerifyHarder(7, easy.Token, SolveProofOfWork(easy.Token, easy.Bits), 2); !errors.Is(err, ErrChallengeFailed) {
		t.Errorf("an easy answer while the widget asks for more: %v", err)
	}
	if err := p.VerifyHarder(7, hard.Token, SolveProofOfWork(hard.Token, hard.Bits), 2); err != nil {
		t.Errorf("a hard answer: %v", err)
	}
	other, _ := p.IssueHarder(7, 0)
	if err := p.Verify(7, other.Token, SolveProofOfWork(other.Token, other.Bits)); err != nil {
		t.Errorf("an easy answer of a quiet widget: %v", err)
	}
}

// Expired answers leave the list at most once a minute, and each token counts
// once.
func TestAnsweredChallengesAreSweptOnceAMinute(t *testing.T) {
	p := NewProofOfWork(0)
	now := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	p.Now = func() time.Time { return now }
	for i := range 50_001 {
		p.used[strconv.Itoa(i)] = now.Add(p.TTL)
	}
	answer := func() string {
		t.Helper()
		c, err := p.Issue(7)
		if err != nil {
			t.Fatal(err)
		}
		if err := p.Verify(7, c.Token, "1"); err != nil {
			t.Fatalf("a first answer: %v", err)
		}
		return c.Token
	}
	answer()
	// A sweep would take this one
	p.used["over"] = now.Add(-time.Second)
	var token string
	for range 1000 {
		token = answer()
	}
	if _, there := p.used["over"]; !there {
		t.Error("the list was swept again within the minute")
	}
	if err := p.Verify(7, token, "1"); !errors.Is(err, ErrChallengeFailed) {
		t.Errorf("a token answered twice: %v", err)
	}
	now = now.Add(time.Minute)
	answer()
	if _, there := p.used["over"]; there {
		t.Error("an expired answer stays after a minute")
	}
}

// staffInbox answers Staffed by destination and counts the questions.
type staffInbox struct {
	MemoryInbox
	mu    sync.Mutex
	asked int
	yes   map[string]bool
}

func (s *staffInbox) Staffed(_ context.Context, _ int64, d calling.Destination) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked++
	return s.yes[d.ID]
}

// The public config asks the chat at most once in staffedTTL per widget,
// and never answers one widget with another's state (#1033).
func TestOnlineIsKeptBrieflyPerWidgetAndDestination(t *testing.T) {
	now := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)
	in := &staffInbox{yes: map[string]bool{"10": true, "20": false}}
	s := NewService(Options{Inbox: in, Now: func() time.Time { return now }})
	a, b := New(), New()
	a.ID, a.DepartmentID, a.Destination = "1", "1", &calling.Destination{Kind: "ring_group", ID: "10"}
	b.ID, b.DepartmentID, b.Destination = "2", "1", &calling.Destination{Kind: "ring_group", ID: "20"}
	ctx := context.Background()
	for i := 0; i < 5; i++ {
		if !s.Online(ctx, a) || s.Online(ctx, b) {
			t.Fatalf("round %d: a %v, b %v", i, s.Online(ctx, a), s.Online(ctx, b))
		}
	}
	if in.asked != 2 {
		t.Errorf("asked %d times, want once per widget", in.asked)
	}
	// A changed destination asks again at once.
	a.Destination = &calling.Destination{Kind: "ring_group", ID: "20"}
	if s.Online(ctx, a) {
		t.Error("widget a answers with its old destination's state")
	}
	now = now.Add(staffedTTL)
	in.yes["20"] = true
	if !s.Online(ctx, b) {
		t.Error("the answer outlived staffedTTL")
	}
}

func TestVisitorsSeeTheAgentAsTheWidgetSays(t *testing.T) {
	l := DefaultLook()
	if l.AgentDisplay != AgentFirstName {
		t.Errorf("a new widget shows %q", l.AgentDisplay)
	}
	if got := l.AgentShown("Ben Schulz", "Ben"); got != "Ben" {
		t.Errorf("first name: %q", got)
	}
	if got := l.AgentShown("Ben Schulz", ""); got != "Ben" {
		t.Errorf("first name of an account without one: %q", got)
	}
	l.AgentDisplay = AgentFullName
	if got := l.AgentShown("Ben Schulz", "Ben"); got != "Ben Schulz" {
		t.Errorf("full name: %q", got)
	}
	l.AgentDisplay, l.AgentName = AgentOneName, "Support"
	if got := l.AgentShown("Ben Schulz", "Ben"); got != "Support" {
		t.Errorf("one name: %q", got)
	}
}

func TestOnlyTheBrowsersShortFormIsKept(t *testing.T) {
	for ua, want := range map[string]string{
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:140.0) Gecko/20100101 Firefox/140.0":                                          "Firefox, Windows",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/604.1": "Safari, iOS",
		"curl/8.5.0":       "",
		"Firefox, Windows": "Firefox, Windows",
		"Linux":            "Linux",
		// Words of the visitor's own, without a slash, are not kept.
		"Call 0800 for a refund": "",
		"Firefox, call me":       "",
	} {
		if got := BrowserName(ua); got != want {
			t.Errorf("%q: %q, want %q", ua, got, want)
		}
	}
}
