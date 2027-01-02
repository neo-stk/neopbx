package console

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/auth"
	"github.com/neo-stk/neopbx/neopbx-server/console/store"
	"github.com/neo-stk/neopbx/neopbx-server/webpush"
)

// pushServer is a push service that counts what it takes.
func pushServer(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var pushes atomic.Int32
	svc := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pushes.Add(1)
		w.WriteHeader(http.StatusCreated)
	}))
	t.Cleanup(svc.Close)
	return svc, &pushes
}

func withPush(t *testing.T, db *store.DB, svc *httptest.Server, out **webpush.Service) func(o *Options) {
	return func(o *Options) {
		sealer, err := auth.NewSealerFor("a-test-secret-of-length", "neopbx web push key")
		if err != nil {
			t.Fatal(err)
		}
		o.Push = webpush.New(webpush.Options{DB: db, Sealer: sealer, Client: svc.Client(), Now: o.Now,
			AllowEndpoint: func(u string) bool { return strings.HasPrefix(u, svc.URL+"/") }})
		if out != nil {
			*out = o.Push
		}
	}
}

// A browser's push subscription goes with the session that made it: after
// a sign-out the browser gets no more of that person's calls (#464).
func TestAPushSubscriptionEndsWithItsSession(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		svc, pushes := pushServer(t)
		var push *webpush.Service
		s := newServerWith(t, db, nil, withPush(t, db, svc, &push))
		owner := s.setup()
		ben := s.addUser(owner, "ben", defaultDepartment(t, owner), "user")
		b := s.login("ben", "ben-password", "192.0.2.193")
		b.do("POST", "/api/webcaller/push/subscriptions", browserSubscription(svc.URL+"/shared-pc")).want(t, 201, "subscribe")
		// Ben's phone keeps its own session and subscription.
		phone := s.login("ben", "ben-password", "192.0.2.194")
		phone.do("POST", "/api/webcaller/push/subscriptions", browserSubscription(svc.URL+"/phone")).want(t, 201, "subscribe the phone")

		b.do("POST", "/api/auth/logout", nil).want(t, 200, "sign out")
		var n int
		if err := db.QueryRow(t.Context(), `SELECT COUNT(*) FROM push_subscriptions WHERE endpoint = ?`, svc.URL+"/shared-pc").Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatal("the signed-out browser's subscription is still there")
		}
		phone.do("POST", "/api/webcaller/push/test", nil).want(t, 200, "test push")
		if got := pushes.Load(); got != 1 {
			t.Fatalf("%d pushes, want 1 to the phone only", got)
		}
		// A session past its end gets nothing, even before the housekeeping
		// removed it.
		if _, err := db.Exec(t.Context(), `UPDATE sessions SET expires_at = ?`, store.TimeValue(s.clock.Now().Add(-time.Minute))); err != nil {
			t.Fatal(err)
		}
		id, _ := strconv.ParseInt(ben, 10, 64)
		sent, _, err := push.SendTo(t.Context(), []int64{id}, webpush.Message{Type: "test"})
		if err != nil || sent != 0 || pushes.Load() != 1 {
			t.Fatalf("after the session's end: sent %d (%v), the service got %d", sent, err, pushes.Load())
		}
	})
}

// The test push is limited per person (#465).
func TestTheTestPushIsLimitedPerPerson(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		svc, pushes := pushServer(t)
		s := newServerWith(t, db, nil, withPush(t, db, svc, nil))
		owner := s.setup()
		s.addUser(owner, "ben", defaultDepartment(t, owner), "user")
		b := s.login("ben", "ben-password", "192.0.2.195")
		b.do("POST", "/api/webcaller/push/subscriptions", browserSubscription(svc.URL+"/ben")).want(t, 201, "subscribe")
		for i := 0; i < 3; i++ {
			if got := b.do("POST", "/api/webcaller/push/test", nil).want(t, 200, "test push").data(); got["sent"] != float64(1) {
				t.Fatalf("test push %d: %v", i, got)
			}
		}
		a := b.do("POST", "/api/webcaller/push/test", nil)
		if a.status != 429 || a.code() != "push_test_rate_limited" || a.header.Get("Retry-After") == "" {
			t.Fatalf("fourth test push: %d %s", a.status, a.raw)
		}
		if got := pushes.Load(); got != 3 {
			t.Fatalf("%d pushes went out, want 3", got)
		}
		// Another person has a limit of their own.
		owner.do("POST", "/api/webcaller/push/test", nil).want(t, 200, "the owner's test push")
	})
}
