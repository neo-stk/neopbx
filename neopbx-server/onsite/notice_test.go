package onsite

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

type told struct {
	mu   sync.Mutex
	got  []string
	last Notice
}

func (r *told) way(name string, err error) func(context.Context, string, Notice) error {
	return func(_ context.Context, to string, n Notice) error {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.got, r.last = append(r.got, name+" "+to), n
		return err
	}
}

func (r *told) sorted() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Sorted(slices.Values(r.got))
}

func TestThePeopleOfThePlaceAreToldEachByEveryWay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &told{}
		p := Places{Main: Place{Location: office(), Extensions: []string{"4", "7"}, Addresses: []string{"front.desk@fernhill.example"}},
			Sites: map[int64]Place{5: {Extensions: []string{"9"}}}}
		var broken error
		n := &Notifier{Places: func(context.Context) (Places, error) { return p, broken },
			// One way that hangs and one that fails hold up nobody
			Ways: Ways{Call: func(ctx context.Context, to string, n Notice) error {
				r.way("call", nil)(ctx, to, n)
				<-ctx.Done()
				return ctx.Err()
			}, Message: func(ctx context.Context, people []string, n Notice) error {
				return r.way("message", errors.New("no chat"))(ctx, strings.Join(people, "+"), n)
			}, Mail: r.way("mail", nil)}}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go n.Run(ctx)
		n.Tell(Notice{CallID: "c1", Number: "911", ExtensionID: "7", DeviceID: 1})
		synctest.Wait()
		if got := r.sorted(); !slices.Equal(got, []string{"call 4", "mail front.desk@fernhill.example", "message 4"}) {
			t.Fatalf("told %v", got)
		}
		if r.last.Location != office() {
			t.Errorf("the notice says %+v", r.last.Location)
		}
		// The database is away: the last people known are told
		broken = errors.New("no database")
		n.Tell(Notice{CallID: "c2", Number: "911", ExtensionID: "1", Site: 5})
		synctest.Wait()
		if got := r.sorted(); !slices.Contains(got, "message 9") || slices.Contains(got, "message 7") {
			t.Errorf("told %v", got)
		}
	})
}

// The engine's loop calls Tell before it dials the emergency service.
func TestTellNeverWaits(t *testing.T) {
	n := &Notifier{Places: func(ctx context.Context) (Places, error) { <-ctx.Done(); return Places{}, ctx.Err() }}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range waiting * 3 {
			n.Tell(Notice{CallID: "c", Number: "911"})
		}
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Tell waited")
	}
}
