package webhooks

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
)

// received is one request a test receiver got.
type received struct {
	header http.Header
	body   []byte
}

// receiver is a test server that answers with the statuses it is given,
// one per request (the last repeats).
type receiver struct {
	*httptest.Server
	mu       sync.Mutex
	got      []received
	statuses []int
}

func newReceiver(t *testing.T, statuses ...int) *receiver {
	r := &receiver{statuses: statuses}
	r.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		r.mu.Lock()
		r.got = append(r.got, received{req.Header.Clone(), body})
		status := http.StatusOK
		if len(r.statuses) > 0 {
			status = r.statuses[0]
			if len(r.statuses) > 1 {
				r.statuses = r.statuses[1:]
			}
		}
		r.mu.Unlock()
		w.Header().Set("X-Receiver", "test")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(r.Close)
	return r
}

func (r *receiver) requests() []received {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]received(nil), r.got...)
}

// rig is a service on a migrated database with a clock the test moves.
type rig struct {
	t   *testing.T
	db  *store.DB
	s   *Service
	now time.Time
	mu  sync.Mutex
}

func newRig(t *testing.T, db *store.DB) *rig {
	t.Helper()
	sealer, err := auth.NewSealerFor(strings.Repeat("s", 64), "neopbx webhook secrets")
	if err != nil {
		t.Fatal(err)
	}
	r := &rig{t: t, db: db, now: time.Date(2026, 12, 6, 8, 0, 0, 0, time.UTC)}
	r.s = New(Options{DB: db, Sealer: sealer, Now: r.clock, ServerName: func() string { return "Fernhill IT" },
		BaseURL: func() string { return "https://pbx.example.com/" }})
	r.s.jitter = func() float64 { return 0 }
	return r
}

func (r *rig) clock() time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.now
}

func (r *rig) advance(d time.Duration) {
	r.mu.Lock()
	r.now = r.now.Add(d)
	r.mu.Unlock()
}

// create adds a webhook for the receiver; loopback is allowed for it.
func (r *rig) create(name, url string, events []string, dept int64) (Webhook, string) {
	r.t.Helper()
	var w Webhook
	var secret string
	err := r.db.InTx(context.Background(), func(tx *store.Tx) error {
		var err error
		w, secret, err = r.s.Create(context.Background(), tx, owner, Input{Name: name, URL: url, Events: events, DepartmentID: dept,
			AllowedNetworks: []string{"127.0.0.0/8", "::1/128"}, Enabled: true})
		return err
	})
	if err != nil {
		r.t.Fatal(err)
	}
	r.s.Changed()
	return w, secret
}

func (r *rig) step() { r.s.Step(context.Background(), nil, nil) }

func (r *rig) deliveries(w Webhook) []Delivery {
	r.t.Helper()
	list, _, err := Deliveries(context.Background(), r.db, owner, w.id(), "", 100, 0)
	if err != nil {
		r.t.Fatal(err)
	}
	return list
}

func TestADeliveryIsSignedAndLogged(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		r := newRig(t, db)
		recv := newReceiver(t)
		w, secret := r.create("Ticket system", recv.URL+"/hook?key=1", []string{TypeCallAnswered}, 0)
		if !strings.HasPrefix(secret, SecretPrefix) || len(secret) < 40 {
			t.Fatalf("secret %q", secret)
		}
		call := exampleCall(TypeCallAnswered)
		r.s.Emit(context.Background(), TypeCallAnswered, "1", call)
		r.step()
		got := recv.requests()
		if len(got) != 1 {
			t.Fatalf("receiver got %d requests", len(got))
		}
		h := got[0].header
		ts, _ := strconv.ParseInt(h.Get(HeaderTimestamp), 10, 64)
		if ts != r.clock().Unix() || h.Get(HeaderEvent) != TypeCallAnswered || h.Get(HeaderDelivery) == "" {
			t.Fatalf("headers %v", h)
		}
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(h.Get(HeaderTimestamp) + "." + string(got[0].body)))
		if h.Get(HeaderSignature) != "sha256="+hex.EncodeToString(mac.Sum(nil)) {
			t.Fatalf("signature %s is not the HMAC-SHA256 of timestamp.body", h.Get(HeaderSignature))
		}
		if !Verify(secret, h.Get(HeaderSignature), ts, got[0].body, r.clock()) {
			t.Fatal("the signature does not verify with the secret")
		}
		if Verify(secret, h.Get(HeaderSignature), ts, got[0].body, r.clock().Add(6*time.Minute)) {
			t.Fatal("an old timestamp verifies")
		}
		var p Payload
		if err := json.Unmarshal(got[0].body, &p); err != nil {
			t.Fatal(err)
		}
		var back live.Call
		_ = json.Unmarshal(p.Event.Data, &back)
		if p.Version != 1 || p.Event.Type != TypeCallAnswered || back.ID != call.ID || p.Server.URL != "https://pbx.example.com" ||
			p.DeliveryID != h.Get(HeaderDelivery) || p.Event.DepartmentID != "1" {
			t.Fatalf("payload %+v", p)
		}
		list := r.deliveries(w)
		if len(list) != 1 || list[0].Status != StatusSucceeded || list[0].Response == nil || list[0].Response.Status != 200 ||
			list[0].Response.Headers["X-Receiver"] != "test" || list[0].Request.Body != string(got[0].body) ||
			list[0].Request.Headers[HeaderSignature] != h.Get(HeaderSignature) {
			t.Fatalf("delivery log %+v", list)
		}
	})
}

func TestEventsReachOnlyTheWebhooksThatWantThem(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		r := newRig(t, db)
		all := newReceiver(t)
		sales := newReceiver(t)
		other := newReceiver(t)
		r.create("All", all.URL, []string{TypeCallEnded, TypeTrunk}, 0)
		r.create("Sales", sales.URL, []string{TypeCallEnded, TypeTrunk}, 1)
		r.create("Devices", other.URL, []string{TypeDevice}, 0)
		r.s.Emit(context.Background(), TypeCallEnded, "1", exampleCall(TypeCallEnded))
		r.s.Emit(context.Background(), TypeCallEnded, "2", exampleCall(TypeCallEnded))
		r.s.Emit(context.Background(), TypeTrunk, "", map[string]string{"id": "1"})
		r.step()
		if n := len(all.requests()); n != 3 {
			t.Errorf("the webhook of every department got %d events, want 3", n)
		}
		if n := len(sales.requests()); n != 1 {
			t.Errorf("the webhook of department 1 got %d events, want 1", n)
		}
		if n := len(other.requests()); n != 0 {
			t.Errorf("a webhook for devices got %d call events", n)
		}
		var left int
		_ = db.QueryRow(context.Background(), `SELECT COUNT(*) FROM webhook_events WHERE type = ?`, TypeLink).Scan(&left)
		r.s.Emit(context.Background(), TypeLink, "", live.LinkState{})
		_ = db.QueryRow(context.Background(), `SELECT COUNT(*) FROM webhook_events WHERE type = ?`, TypeLink).Scan(&left)
		if left != 0 {
			t.Errorf("an event nobody wants was queued")
		}
	})
}

func TestFailedDeliveriesAreRetriedWithBackoff(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		r := newRig(t, db)
		recv := newReceiver(t, 503, 503, 200)
		w, _ := r.create("Flaky", recv.URL, []string{TypeCallStarted}, 0)
		r.s.Emit(context.Background(), TypeCallStarted, "1", exampleCall(TypeCallStarted))
		r.step()
		d := r.deliveries(w)[0]
		if d.Status != StatusPending || d.Attempts != 1 || d.NextAttemptAt == nil || !d.NextAttemptAt.Equal(r.clock().Add(30*time.Second)) {
			t.Fatalf("after the first failure: %+v", d)
		}
		r.step()
		if n := len(recv.requests()); n != 1 {
			t.Fatalf("tried again before the backoff ended (%d requests)", n)
		}
		r.advance(30 * time.Second)
		r.step()
		d = r.deliveries(w)[0]
		if d.Attempts != 2 || !d.NextAttemptAt.Equal(r.clock().Add(time.Minute)) {
			t.Fatalf("after the second failure: %+v", d)
		}
		r.advance(time.Minute)
		r.step()
		d = r.deliveries(w)[0]
		if d.Status != StatusSucceeded || d.Attempts != 3 {
			t.Fatalf("after the third attempt: %+v", d)
		}
		got, _ := Get(context.Background(), db, w.id())
		if got.Failures != 0 || got.LastSuccessAt == nil {
			t.Fatalf("a success did not end the run of failures: %+v", got)
		}
	})
}

func TestBackoffDoublesUpToSixHours(t *testing.T) {
	want := []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute, 4 * time.Minute}
	for i, w := range want {
		if got := Backoff(i+1, 0); got != w {
			t.Errorf("attempt %d: %v, want %v", i+1, got, w)
		}
	}
	if got := Backoff(30, 0); got != 6*time.Hour {
		t.Errorf("attempt 30: %v", got)
	}
	if got := Backoff(1, 1); got != 36*time.Second {
		t.Errorf("jitter 1: %v", got)
	}
}

func TestAWebhookIsPausedAfterRepeatedFailures(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		r := newRig(t, db)
		recv := newReceiver(t, 500)
		watcher := newReceiver(t)
		w, _ := r.create("Down", recv.URL, []string{TypeCallStarted}, 0)
		r.create("Watcher", watcher.URL, []string{TypeWebhookPaused}, 0)
		for i := 0; i <= DisableAfterFailures; i++ {
			r.s.Emit(context.Background(), TypeCallStarted, "1", exampleCall(TypeCallStarted))
			r.step()
			r.advance(DisableAfterTime / DisableAfterFailures)
		}
		got, _ := Get(context.Background(), db, w.id())
		if got.Enabled || got.PausedReason != PausedFailures {
			t.Fatalf("after %d failures over %v: %+v", DisableAfterFailures, DisableAfterTime, got)
		}
		r.step()
		reqs := watcher.requests()
		if len(reqs) != 1 || !strings.Contains(string(reqs[0].body), `"reason":"failures"`) {
			t.Fatalf("the other webhook got %d webhook.paused events", len(reqs))
		}
		rows, _, _ := auditlog.List(context.Background(), db, auditlog.Filter{Action: "webhook.paused"}, 10, 0)
		if len(rows) != 1 || rows[0].TargetID != w.ID {
			t.Fatalf("audit %+v", rows)
		}
		n := len(recv.requests())
		r.s.Emit(context.Background(), TypeCallStarted, "1", exampleCall(TypeCallStarted))
		r.advance(time.Hour)
		r.step()
		if len(recv.requests()) != n {
			t.Fatal("a paused webhook still gets deliveries")
		}
	})
}

func TestABurstOfFailuresDoesNotPause(t *testing.T) {
	r := newRig(t, storetest.Migrated(t))
	recv := newReceiver(t, 500)
	w, _ := r.create("Burst", recv.URL, []string{TypeCallStarted}, 0)
	for i := 0; i < DisableAfterFailures+5; i++ {
		r.s.Emit(context.Background(), TypeCallStarted, "1", exampleCall(TypeCallStarted))
		r.step()
	}
	got, _ := Get(context.Background(), r.db, w.id())
	if !got.Enabled || got.Failures < DisableAfterFailures {
		t.Fatalf("%+v", got)
	}
}

func TestGoneReceiverPausesAtOnce(t *testing.T) {
	r := newRig(t, storetest.Migrated(t))
	recv := newReceiver(t, http.StatusGone)
	w, _ := r.create("Gone", recv.URL, []string{TypeCallStarted}, 0)
	r.s.Emit(context.Background(), TypeCallStarted, "1", exampleCall(TypeCallStarted))
	r.step()
	got, _ := Get(context.Background(), r.db, w.id())
	if got.Enabled || got.PausedReason != PausedGone {
		t.Fatalf("%+v", got)
	}
	if d := r.deliveries(w)[0]; d.Status != StatusFailed {
		t.Fatalf("delivery %+v", d)
	}
}

func TestPrivateTargetsNeedAnAllowedNetwork(t *testing.T) {
	r := newRig(t, storetest.Migrated(t))
	recv := newReceiver(t)
	var w Webhook
	err := r.db.InTx(context.Background(), func(tx *store.Tx) error {
		var err error
		w, _, err = r.s.Create(context.Background(), tx, owner, Input{Name: "Local", URL: recv.URL, Events: []string{TypeCallStarted}, Enabled: true})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	r.s.Changed()
	r.s.Emit(context.Background(), TypeCallStarted, "1", exampleCall(TypeCallStarted))
	r.step()
	if n := len(recv.requests()); n != 0 {
		t.Fatalf("a loopback receiver was reached without an allowed network (%d requests)", n)
	}
	d := r.deliveries(w)[0]
	if d.Status != StatusFailed || !strings.Contains(d.Error, "not allowed") {
		t.Fatalf("delivery %+v", d)
	}
}

func TestTheTestButtonSendsOnceAndRedeliverQueuesAgain(t *testing.T) {
	r := newRig(t, storetest.Migrated(t))
	recv := newReceiver(t, 500, 200)
	w, _ := r.create("Test", recv.URL, []string{TypeCallStarted}, 0)
	d, err := r.s.Test(context.Background(), owner, w.id(), "clara")
	if err != nil {
		t.Fatal(err)
	}
	if !d.Test || d.Status != StatusFailed || d.Attempts != 1 || d.Response.Status != 500 || d.EventType != TypeWebhookTest {
		t.Fatalf("test delivery %+v", d)
	}
	got, _ := Get(context.Background(), r.db, w.id())
	if got.Failures != 0 {
		t.Fatal("a test counted against the run of failures")
	}
	if _, err := r.s.Redeliver(context.Background(), owner, w.id(), mustID(d.ID)); err != nil {
		t.Fatal(err)
	}
	r.step()
	d, _ = GetDelivery(context.Background(), r.db, owner, w.id(), mustID(d.ID))
	if d.Status != StatusSucceeded || len(recv.requests()) != 2 {
		t.Fatalf("after redeliver %+v", d)
	}
}

// Redeliver answers the delivery as queued, also when the worker sends it
// the moment it is woken (#2219).
func TestRedeliverAnswersTheQueuedDelivery(t *testing.T) {
	r := newRig(t, storetest.Migrated(t))
	recv := newReceiver(t, 500, 200)
	w, _ := r.create("Test", recv.URL, []string{TypeCallStarted}, 0)
	d, err := r.s.Test(context.Background(), owner, w.id(), "clara")
	if err != nil {
		t.Fatal(err)
	}
	r.s.poked = r.step
	got, err := r.s.Redeliver(context.Background(), owner, w.id(), mustID(d.ID))
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != StatusPending || got.Attempts != 0 || got.NextAttemptAt == nil {
		t.Fatalf("redeliver answered %+v", got)
	}
	if d, _ = GetDelivery(context.Background(), r.db, owner, w.id(), mustID(d.ID)); d.Status != StatusSucceeded {
		t.Fatalf("the woken worker did not send it: %+v", d)
	}
}

func TestInputIsChecked(t *testing.T) {
	r := newRig(t, storetest.Migrated(t))
	cases := map[string]struct {
		in   Input
		want error
	}{
		"no name":         {Input{URL: "https://a.example/h", Events: []string{TypeCallStarted}}, ErrName},
		"ftp":             {Input{Name: "x", URL: "ftp://a.example/h", Events: []string{TypeCallStarted}}, ErrURL},
		"user in URL":     {Input{Name: "x", URL: "https://u:p@a.example/h", Events: []string{TypeCallStarted}}, ErrURL},
		"no events":       {Input{Name: "x", URL: "https://a.example/h"}, ErrEvents},
		"unknown event":   {Input{Name: "x", URL: "https://a.example/h", Events: []string{"call.exploded"}}, ErrEvents},
		"test event":      {Input{Name: "x", URL: "https://a.example/h", Events: []string{TypeWebhookTest}}, ErrEvents},
		"bad network":     {Input{Name: "x", URL: "https://a.example/h", Events: []string{TypeCallStarted}, AllowedNetworks: []string{"10.0.0.0/33"}}, ErrNetworks},
		"no such dept":    {Input{Name: "x", URL: "https://a.example/h", Events: []string{TypeCallStarted}, DepartmentID: 999}, ErrDept},
		"long name":       {Input{Name: strings.Repeat("n", 81), URL: "https://a.example/h", Events: []string{TypeCallStarted}}, ErrName},
		"fragment in URL": {Input{Name: "x", URL: "https://a.example/h#x", Events: []string{TypeCallStarted}}, ErrURL},
	}
	for name, c := range cases {
		err := r.db.InTx(context.Background(), func(tx *store.Tx) error {
			_, _, err := r.s.Create(context.Background(), tx, owner, c.in)
			return err
		})
		if err != c.want {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
}

func TestTheAuditFeedStartsAtTheNewestEntry(t *testing.T) {
	r := newRig(t, storetest.Migrated(t))
	recv := newReceiver(t)
	ctx := context.Background()
	write := func(action string) {
		if err := auditlog.Write(ctx, r.db, auditlog.Actor{ID: 0, Via: auditlog.ViaSystem}, auditlog.Entry{Action: action, TargetType: "account", TargetID: "3", DepartmentID: 0}); err != nil {
			t.Fatal(err)
		}
	}
	write("account.created")
	r.create("Security", recv.URL, []string{TypeAccountCreated, TypeSignInFailed, TypeAuditEntry}, 0)
	r.s.FollowAudit(ctx)
	r.step()
	if n := len(recv.requests()); n != 0 {
		t.Fatalf("the history was sent (%d requests)", n)
	}
	write("account.created")
	write("auth.sign_in_failed")
	write("trunk.updated")
	r.s.FollowAudit(ctx)
	r.step()
	types := map[string]int{}
	for _, q := range recv.requests() {
		types[q.header.Get(HeaderEvent)]++
	}
	want := map[string]int{TypeAccountCreated: 1, TypeSignInFailed: 1, TypeAuditEntry: 3}
	for k, v := range want {
		if types[k] != v {
			t.Errorf("%s: %d events, want %d (all: %v)", k, types[k], v, types)
		}
	}
}

func TestAuditActionsMapToTheirTypes(t *testing.T) {
	cases := map[string]string{
		"account.created": TypeAccountCreated, "account.created_at_sign_in": TypeAccountCreated, "account.created_by_directory_sync": TypeAccountCreated,
		"account.directory_synced": TypeAccountUpdated, "account.updated": TypeAccountUpdated,
		"account.second_factor_removed": TypeAccountUpdated, "account.disabled": TypeAccountDisabled, "auth.signed_in": TypeSignInSucceeded,
		"auth.provider_sign_in_failed": TypeSignInFailed, "token.revoked_locally": TypeTokenRevoked, "trunk.updated": "",
		"voicemail.message_received": TypeVoicemailReceived,
	}
	for action, want := range cases {
		if got := AuditType(action); got != want {
			t.Errorf("%s: %q, want %q", action, got, want)
		}
	}
	for _, typ := range []string{TypeAccountCreated, TypeSignInFailed, TypeTokenCreated} {
		if !Subscribable(typ) {
			t.Errorf("%s is not in the catalogue", typ)
		}
	}
}

func mustID(s string) int64 {
	n, _ := strconv.ParseInt(s, 10, 64)
	return n
}

// A stop of the server ends the jobs' reads with a cancelled context;
// that writes no ERROR line (the docker install test fails on unknown
// ones).
func TestAStopWritesNoError(t *testing.T) {
	r := newRig(t, storetest.Migrated(t))
	ctx := context.Background()
	r.s.FollowAudit(ctx) // sets the cursor
	if err := auditlog.Write(ctx, r.db, auditlog.Actor{Via: auditlog.ViaSystem}, auditlog.Entry{Action: "trunk.updated", TargetType: "trunk", TargetID: "1"}); err != nil {
		t.Fatal(err)
	}
	r.s.Emit(ctx, TypeCallEnded, "", map[string]string{"id": "c1"})
	var out strings.Builder
	prev, flags := log.Writer(), log.Flags()
	log.SetOutput(&out)
	t.Cleanup(func() { log.SetOutput(prev); log.SetFlags(flags) })
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	r.s.FollowAudit(stopped)
	r.s.Step(stopped, nil, nil)
	r.s.Prune(stopped)
	if strings.Contains(out.String(), "ERROR") {
		t.Fatalf("a stop logged an error:\n%s", out.String())
	}
}

// owner may read every event: the tests of the delivery itself.
var owner = &access.Grants{Owner: true}

// The outcome of a delivery is saved whatever the receiver answers: its
// log keeps what is text.
func TestAReceiversAnswerIsKeptAsText(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		r := newRig(t, db)
		recv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("o\x00k\xff"))
		}))
		defer recv.Close()
		w, _ := r.create("Binary", recv.URL, []string{TypeCallStarted}, 0)
		r.s.Emit(context.Background(), TypeCallStarted, "1", exampleCall(TypeCallStarted))
		r.step()
		if d := r.deliveries(w)[0]; d.Status != StatusSucceeded || d.Response.Body != "ok" {
			t.Errorf("status %s, body %q", d.Status, d.Response.Body)
		}
	})
}

// A database that does not answer for a moment does not end a delivery: it
// is tried again. Only an event that is really gone fails it for good.
func TestAnUnreadableEventIsTriedAgain(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		r := newRig(t, db)
		rec := newReceiver(t, http.StatusInternalServerError, http.StatusOK)
		w, _ := r.create("CRM", rec.URL, []string{TypeCallEnded}, 0)
		r.s.Emit(ctx, TypeCallEnded, "", map[string]string{"id": "c1"})
		r.step()
		d := r.deliveries(w)[0]
		exec := func(q string) {
			t.Helper()
			if _, err := db.Exec(ctx, q); err != nil {
				t.Fatal(err)
			}
		}
		exec(`ALTER TABLE webhook_events RENAME TO webhook_events_away`)
		r.attempt(mustID(d.ID))
		exec(`ALTER TABLE webhook_events_away RENAME TO webhook_events`)
		if d = r.deliveries(w)[0]; d.Status != StatusPending || d.Attempts != 2 {
			t.Fatalf("after a read that failed: %+v", d)
		}
		r.attempt(mustID(d.ID))
		if d = r.deliveries(w)[0]; d.Status != StatusSucceeded {
			t.Errorf("once the event can be read: %+v", d)
		}
	})
}

// Calls that end together get their records together: none waits for the
// delay of another, or for one the journal has not written.
func TestCallRecordsDoNotWaitForOneAnother(t *testing.T) {
	r := newRig(t, storetest.Migrated(t))
	rec := newReceiver(t)
	r.create("CRM", rec.URL, []string{TypeCallRecord}, 0)
	const calls, delay = 20, 200 * time.Millisecond
	at := r.now
	in := make(chan recordWanted, calls+1)
	in <- recordWanted{callID: "never-written"}
	var recs []engine.CallRecord
	for i := range calls {
		id := "c" + strconv.Itoa(i)
		recs = append(recs, engine.CallRecord{ID: id, Direction: engine.DirectionOutbound, DepartmentID: "1", StartedAt: at, EndedAt: at.Add(time.Second)})
		in <- recordWanted{callID: id}
	}
	if err := r.db.InTx(t.Context(), func(tx *store.Tx) error { return calling.WriteCalls(t.Context(), tx, recs) }); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); r.s.followRecords(ctx, in, delay) }()
	defer func() { cancel(); <-done }()
	end := time.Now().Add(calls * delay / 2)
	for n := 0; n < calls; time.Sleep(10 * time.Millisecond) {
		if err := r.db.QueryRow(t.Context(), `SELECT COUNT(*) FROM webhook_events WHERE type = ?`, TypeCallRecord).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if time.Now().After(end) {
			t.Fatalf("%d of %d records after %s", n, calls, calls*delay/2)
		}
	}
}

// attempt makes an attempt of a delivery now, whenever it is due.
func (r *rig) attempt(id int64) {
	r.t.Helper()
	c := claim{id, r.s.o.Now().Add(lockFor)}
	if _, err := r.s.o.DB.Exec(r.t.Context(), `UPDATE webhook_deliveries SET locked_until = ? WHERE id = ?`, store.TimeValue(c.lock), id); err != nil {
		r.t.Fatal(err)
	}
	r.s.attempt(r.t.Context(), c)
}

// A delayed failure from an old receiver does not overwrite a cancelled
// delivery or disable a webhook that was already pointed at a new address.
func TestLateResponseFromReplacedWebhookDoesNotPauseNewTarget(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		r := newRig(t, db)
		arrived := make(chan struct{})
		release := make(chan struct{})
		oldRecv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			close(arrived)
			<-release
			w.WriteHeader(http.StatusGone)
		}))
		defer oldRecv.Close()
		newRecv := newReceiver(t, http.StatusOK)

		w, _ := r.create("CRM", oldRecv.URL, []string{TypeCallStarted, TypeCallEnded}, 0)
		r.s.Emit(ctx, TypeCallStarted, "1", exampleCall(TypeCallStarted))
		sem := make(chan struct{}, 2)
		var wg sync.WaitGroup
		r.s.Step(ctx, sem, &wg)
		<-arrived

		oldID := r.deliveries(w)[0].ID
		// Point the webhook at the new working receiver while the old 410 is in flight.
		err := db.InTx(ctx, func(tx *store.Tx) error {
			var err error
			w, err = r.s.Update(ctx, tx, owner, w.id(), Input{
				Name: w.Name, URL: newRecv.URL, Events: w.Events,
				AllowedNetworks: w.AllowedNetworks, Enabled: true,
			})
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		r.s.Changed()
		r.s.Emit(ctx, TypeCallEnded, "1", exampleCall(TypeCallEnded))

		close(release)
		wg.Wait()

		got, err := Get(ctx, db, w.id())
		if err != nil {
			t.Fatal(err)
		}
		if !got.Enabled || got.PausedReason != "" || got.Failures != 0 {
			t.Errorf("updated webhook after late 410: enabled=%v reason=%q failures=%d", got.Enabled, got.PausedReason, got.Failures)
		}
		oldDel, err := GetDelivery(ctx, db, owner, w.id(), mustID(oldID))
		if err != nil {
			t.Fatal(err)
		}
		if oldDel.Status != StatusCancelled {
			t.Errorf("cancelled delivery changed to %q", oldDel.Status)
		}

		r.step()
		if n := len(newRecv.requests()); n != 1 {
			t.Errorf("new receiver got %d requests, want 1", n)
		}
	})
}

// An attempt about to begin as the webhook gets a new address sends nothing
// there: the event was meant for the old one.
func TestAnAttemptThatLostItsDeliverySendsNothing(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := t.Context()
		r := newRig(t, db)
		before, after := newReceiver(t, http.StatusOK), newReceiver(t, http.StatusOK)
		w, _ := r.create("CRM", before.URL, []string{TypeCallStarted}, 0)
		r.s.Emit(ctx, TypeCallStarted, "1", exampleCall(TypeCallStarted))
		if _, err := r.s.fanOut(ctx); err != nil {
			t.Fatal(err)
		}
		due, err := r.s.claimDue(ctx, 20)
		if err != nil || len(due) != 1 {
			t.Fatalf("due %v: %v", due, err)
		}
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			_, err := r.s.Update(ctx, tx, owner, w.id(), Input{Name: w.Name, URL: after.URL, Events: w.Events, AllowedNetworks: w.AllowedNetworks, Enabled: true})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		r.s.attempt(ctx, due[0])
		if n, m := len(before.requests()), len(after.requests()); n != 0 || m != 0 {
			t.Errorf("%d requests to the old address and %d to the new one", n, m)
		}
	})
}
