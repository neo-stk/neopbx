package meetings

import (
	"errors"
	"fmt"
	"testing"
)

func TestASelfTestHasARoomOfItsOwnAndALimit(t *testing.T) {
	w := newWorld(t)
	anna := w.person("anna", w.department("Sales"), "user")
	m := w.instant(anna, Input{Passcode: str("482913")})
	c, err := w.svc.StartCheck(w.ctx, m.Link, "203.0.113.5")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, ok := ParseRoomName(c.Send.Room); ok || c.Send.Room != c.Receive.Room || !w.sfu.HasRoom(c.Send.Room) {
		t.Fatalf("rooms %q and %q", c.Send.Room, c.Receive.Room)
	}
	if got := sourcesOf(t, c.Send.Token); len(got) != 2 {
		t.Errorf("sends %v", got)
	}
	if got := sourcesOf(t, c.Receive.Token); len(got) != 0 {
		t.Errorf("the receiving side sends %v", got)
	}
	for range checksPerAddress - 1 {
		if _, err := w.svc.StartCheck(w.ctx, m.Link, "203.0.113.5"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := w.svc.StartCheck(w.ctx, m.Link, "203.0.113.5"); !errors.Is(err, ErrCheckLimit) {
		t.Fatalf("one address without end: %v", err)
	}
	for i := range checksAtOnce - checksPerAddress {
		if _, err := w.svc.StartCheck(w.ctx, m.Link, fmt.Sprintf("198.51.100.%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := w.svc.StartCheck(w.ctx, m.Link, "192.0.2.1"); !errors.Is(err, ErrCheckLimit) {
		t.Fatalf("many at once: %v", err)
	}
	w.now = w.now.Add(checkLasts)
	if _, err := w.svc.StartCheck(w.ctx, m.Link, "192.0.2.1"); err != nil {
		t.Fatalf("once the others are over: %v", err)
	}
}
