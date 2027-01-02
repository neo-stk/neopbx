package webhooks

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"io"
	"math/rand/v2"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/ssrfguard"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/cleantext"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// Retries, backoff and pausing.
const (
	// MaxAttempts is how often a delivery is tried before it fails.
	MaxAttempts = 12
	backoffBase = 30 * time.Second
	backoffCap  = 6 * time.Hour
	lockFor     = 2 * time.Minute
	// KeepDeliveries is how long the delivery log keeps a delivery that
	// ended.
	KeepDeliveries = 30 * 24 * time.Hour
	// A webhook is paused after DisableAfterFailures failed attempts in a
	// row that span at least DisableAfterTime: a burst of failures in a
	// minute doesn't pause it, a receiver that is down for a day does.
	DisableAfterFailures = 20
	DisableAfterTime     = 6 * time.Hour
	// RequestTimeout is how long one attempt may take.
	RequestTimeout = 15 * time.Second
	// ExcerptBytes is how much of an answer the delivery log keeps.
	ExcerptBytes = 4096
	// MaxBodyBytes is the largest payload a delivery sends; a larger
	// event fails without an attempt.
	MaxBodyBytes = 1 << 20
)

// The request headers of a delivery.
const (
	HeaderEvent     = "X-NeoPBX-Event"
	HeaderDelivery  = "X-NeoPBX-Delivery"
	HeaderTimestamp = "X-NeoPBX-Timestamp"
	HeaderSignature = "X-NeoPBX-Signature"
	userAgent       = "NeoPBX-Webhooks/1"
)

// Backoff is the wait after the attempt-th failed attempt (1 for the
// first): 30 s doubled each time, at most 6 hours, with jitter in [-1, 1]
// moving it by up to 20 % so deliveries that failed together don't come
// back together.
func Backoff(attempt int, jitter float64) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	d := backoffBase
	for i := 1; i < attempt && d < backoffCap; i++ {
		d *= 2
	}
	d = min(d, backoffCap)
	return d + time.Duration(float64(d)*0.2*jitter)
}

// Options configure a Service.
type Options struct {
	DB *store.DB
	// Sealer seals the signing secrets.
	Sealer *auth.Sealer
	// BaseURL is the console's address, "" when none is set.
	BaseURL func() string
	// ServerName names the server in the payload.
	ServerName func() string
	Now        func() time.Time
	// Client is the HTTP client for a webhook's allowed networks; nil is
	// ssrfguard's.
	Client func(allowed []netip.Prefix) *http.Client
	// Workers is how many deliveries run at once (default 4).
	Workers int
	// Poll is how often the queue is looked at without a nudge (default
	// 5 s).
	Poll time.Duration
}

// Service keeps the webhooks: Emit queues events, Run delivers them.
type Service struct {
	makers makers
	o      Options
	nudge  chan struct{}
	jitter func() float64
	// poked, when set (tests), runs after every nudge of the worker.
	poked func()

	// scores gives the mood scores of calls (SetScores)
	scores atomic.Pointer[Scores]

	mu     sync.RWMutex
	wanted map[string]bool
	loaded time.Time
}

// New makes the service.
func New(o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Workers <= 0 {
		o.Workers = 4
	}
	if o.Poll <= 0 {
		o.Poll = 5 * time.Second
	}
	if o.BaseURL == nil {
		o.BaseURL = func() string { return "" }
	}
	if o.ServerName == nil {
		o.ServerName = func() string { return "NeoPBX" }
	}
	if o.Client == nil {
		o.Client = func(allowed []netip.Prefix) *http.Client {
			c := ssrfguard.Policy{Allowed: allowed}.HTTPClient(RequestTimeout)
			// a redirect would send the signed body elsewhere
			c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
			return c
		}
	}
	return &Service{o: o, nudge: make(chan struct{}, 1), jitter: func() float64 { return rand.Float64()*2 - 1 }}
}

// DB is the service's store.
func (s *Service) DB() *store.DB {
	if s == nil {
		return nil
	}
	return s.o.DB
}

func (s *Service) poke() {
	select {
	case s.nudge <- struct{}{}:
	default:
	}
	if s.poked != nil {
		s.poked()
	}
}

// Changed reads again which event types the webhooks want, after a write.
func (s *Service) Changed() {
	if s == nil {
		return
	}
	s.makers.forget()
	s.mu.Lock()
	s.loaded = time.Time{}
	s.mu.Unlock()
}

// wants reports whether an enabled webhook subscribed to a type. It reads
// the webhooks again after Changed and once a minute.
func (s *Service) wants(ctx context.Context, typ string) bool {
	s.mu.RLock()
	fresh := !s.loaded.IsZero() && s.o.Now().Sub(s.loaded) < time.Minute
	w := s.wanted[typ]
	s.mu.RUnlock()
	if fresh {
		return w
	}
	list, err := enabledRows(ctx, s.o.DB)
	if err != nil {
		return true // the fan-out decides then
	}
	m := map[string]bool{}
	for _, h := range list {
		for _, e := range h.Events {
			m[e] = true
		}
	}
	s.mu.Lock()
	s.wanted, s.loaded = m, s.o.Now()
	s.mu.Unlock()
	return m[typ]
}

// Emit queues an event of a type with its data for the webhooks that want
// it. department is the event's department id, "" for the whole server.
// An event nobody subscribed to is dropped at once. A nil service does
// nothing.
func (s *Service) Emit(ctx context.Context, typ, department string, data any) {
	if s == nil || s.o.DB == nil {
		return
	}
	ctx = context.WithoutCancel(ctx)
	if !s.wants(ctx, typ) {
		return
	}
	if _, err := s.emit(ctx, typ, department, data, 0); err != nil {
		logging.Logf("webhooks", "ERROR: queue the event %s: %v", typ, err)
	}
}

func (s *Service) emit(ctx context.Context, typ, department string, data any, state int) (int64, error) {
	body, err := json.Marshal(data)
	if err != nil {
		return 0, err
	}
	now := s.o.Now()
	id, err := s.o.DB.Insert(ctx, `INSERT INTO webhook_events (type, occurred_at, department_id, body, state, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`, typ, store.TimeValue(now), department, string(body), state, store.TimeValue(now))
	if err != nil {
		return 0, err
	}
	s.poke()
	return id, nil
}

// Create adds a webhook with a new secret, which it returns once. g, the
// grants of whoever sets it up, must read every event it carries in its
// department (MayRead), or it answers ErrEventsNotAllowed.
func (s *Service) Create(ctx context.Context, tx *store.Tx, g *access.Grants, in Input) (Webhook, string, error) {
	if s.o.Sealer == nil {
		return Webhook{}, "", ErrNoSealer
	}
	if err := in.check(ctx, tx); err != nil {
		return Webhook{}, "", refusalFirst(g, in, err)
	}
	if !mayAll(g, in.Events, in.DepartmentID) {
		return Webhook{}, "", ErrEventsNotAllowed
	}
	if in.SendSentiment && !MayReadScores(g, in.DepartmentID) {
		return Webhook{}, "", ErrScoresNotAllowed
	}
	secret := NewSecret()
	sealed, err := s.o.Sealer.Seal(secret)
	if err != nil {
		return Webhook{}, "", err
	}
	now := store.TimeValue(s.o.Now())
	id, err := tx.Insert(ctx, `INSERT INTO webhooks (name, url, events, department_id, allowed_networks, enabled, secret_sealed,
		created_at, updated_at, send_sentiment, presence_by) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		in.Name, in.URL, jsonText(in.Events), nullID(in.DepartmentID), jsonText(in.AllowedNetworks), boolInt(in.Enabled), sealed, now, now, boolInt(in.SendSentiment), nullID(presenceBy(g, in, 0)))
	if err != nil {
		return Webhook{}, "", err
	}
	w, err := Get(ctx, tx, id)
	return w, secret, err
}

// Update saves a webhook. Switching it on again clears its run of
// failures and the reason it was paused. Changing where its deliveries go
// (address, networks, department) or switching it on needs g, the grants
// of whoever changes it, to read the events it carried in the department
// it was in and the ones it carries in the department it goes to
// (P151a, P151b); otherwise the events added. Else it answers
// ErrEventsNotAllowed and changes nothing.
func (s *Service) Update(ctx context.Context, tx *store.Tx, g *access.Grants, id int64, in Input) (Webhook, error) {
	old, err := Get(ctx, tx, id)
	if err != nil {
		return old, err
	}
	if err := in.check(ctx, tx); err != nil {
		return old, refusalFirst(g, in, err)
	}
	where := in.URL != old.URL || !slices.Equal(in.AllowedNetworks, old.AllowedNetworks) ||
		in.DepartmentID != old.Department() || (in.Enabled && !old.Enabled)
	if where && !mayAll(g, old.Events, old.Department()) {
		return old, ErrEventsNotAllowed
	}
	check := in.Events
	if !where {
		check = nil
		for _, typ := range in.Events {
			if !slices.Contains(old.Events, typ) {
				check = append(check, typ)
			}
		}
	}
	if !mayAll(g, check, in.DepartmentID) {
		return old, ErrEventsNotAllowed
	}
	// The mood scores go by their own permission in the same way: whoever
	// turns them on, sends them somewhere else or adds the event that
	// carries them reads them everywhere the webhook reaches
	more := where || !old.SendSentiment || slices.Contains(check, TypeCallRecord)
	if where && old.SendSentiment && !MayReadScores(g, old.Department()) || more && in.SendSentiment && !MayReadScores(g, in.DepartmentID) {
		return old, ErrScoresNotAllowed
	}
	reset := ""
	if in.Enabled && (!old.Enabled || in.URL != old.URL || !slices.Equal(in.AllowedNetworks, old.AllowedNetworks)) {
		reset = `, failures = 0, failing_since = NULL, disabled_reason = ''`
	}
	if _, err := tx.Exec(ctx, `UPDATE webhooks SET name = ?, url = ?, events = ?, department_id = ?, allowed_networks = ?, enabled = ?,
		send_sentiment = ?, presence_by = ?, updated_at = ?`+reset+` WHERE id = ?`, in.Name, in.URL, jsonText(in.Events), nullID(in.DepartmentID), jsonText(in.AllowedNetworks),
		boolInt(in.Enabled), boolInt(in.SendSentiment), nullID(presenceBy(g, in, old.presenceBy)), store.TimeValue(s.o.Now()), id); err != nil {
		return old, err
	}
	if !in.Enabled {
		if err := s.cancelPending(ctx, tx, id); err != nil {
			return old, err
		}
	} else if in.URL != old.URL || !slices.Equal(in.AllowedNetworks, old.AllowedNetworks) || in.DepartmentID != old.Department() {
		// What waits for a retry was meant for the old receiver: it never
		// goes to a new one (decision P151a)
		if err := s.cancelPending(ctx, tx, id); err != nil {
			return old, err
		}
	} else if err := s.cancelPendingNotIn(ctx, tx, id, in.Events); err != nil {
		return old, err
	}
	return Get(ctx, tx, id)
}

// cancelPendingNotIn cancels the waiting deliveries of event types the
// webhook no longer carries; a test delivery stays.
func (s *Service) cancelPendingNotIn(ctx context.Context, q store.Querier, id int64, events []string) error {
	args := []any{store.TimeValue(s.o.Now()), id, TypeWebhookTest}
	cond := ""
	if len(events) > 0 {
		cond = ` AND event_type NOT IN (` + strings.TrimSuffix(strings.Repeat("?,", len(events)), ",") + `)`
		for _, e := range events {
			args = append(args, e)
		}
	}
	_, err := q.Exec(ctx, `UPDATE webhook_deliveries SET status = 'cancelled', locked_until = NULL, updated_at = ?
		WHERE webhook_id = ? AND status = 'pending' AND event_type <> ?`+cond, args...)
	return err
}

// Delete removes a webhook with its delivery log.
func (s *Service) Delete(ctx context.Context, tx *store.Tx, id int64) (Webhook, error) {
	w, err := Get(ctx, tx, id)
	if err != nil {
		return w, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM webhook_deliveries WHERE webhook_id = ?`, id); err != nil {
		return w, err
	}
	_, err = tx.Exec(ctx, `DELETE FROM webhooks WHERE id = ?`, id)
	return w, err
}

// RotateSecret gives a webhook a new secret and returns it once. The old
// one stops working at once. A new secret lets its holder take the events
// as the receiver: g must read all of them (P151), or it answers
// ErrEventsNotAllowed.
func (s *Service) RotateSecret(ctx context.Context, tx *store.Tx, g *access.Grants, id int64) (Webhook, string, error) {
	w, err := Get(ctx, tx, id)
	if err != nil {
		return w, "", err
	}
	if !mayAll(g, w.Events, w.Department()) {
		return w, "", ErrEventsNotAllowed
	}
	if w.SendSentiment && !MayReadScores(g, w.Department()) {
		return w, "", ErrScoresNotAllowed
	}
	if s.o.Sealer == nil {
		return w, "", ErrNoSealer
	}
	secret := NewSecret()
	sealed, err := s.o.Sealer.Seal(secret)
	if err != nil {
		return w, "", err
	}
	_, err = tx.Exec(ctx, `UPDATE webhooks SET secret_sealed = ?, updated_at = ? WHERE id = ?`, sealed, store.TimeValue(s.o.Now()), id)
	return w, secret, err
}

func (s *Service) cancelPending(ctx context.Context, q store.Querier, id int64) error {
	_, err := q.Exec(ctx, `UPDATE webhook_deliveries SET status = 'cancelled', locked_until = NULL, updated_at = ?
		WHERE webhook_id = ? AND status = 'pending'`, store.TimeValue(s.o.Now()), id)
	return err
}

// Run hands out and delivers events until ctx ends.
func (s *Service) Run(ctx context.Context) {
	tick := time.NewTicker(s.o.Poll)
	defer tick.Stop()
	prune := time.NewTicker(time.Hour)
	defer prune.Stop()
	sem := make(chan struct{}, s.o.Workers)
	var wg sync.WaitGroup
	defer wg.Wait()
	s.Prune(ctx)
	for {
		s.Step(ctx, sem, &wg)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-s.nudge:
		case <-prune.C:
			s.Prune(ctx)
		}
	}
}

// Step hands out the new events and starts the deliveries that are due.
// Tests call it with a nil sem to run everything before it returns.
func (s *Service) Step(ctx context.Context, sem chan struct{}, wg *sync.WaitGroup) {
	for {
		n, err := s.fanOut(ctx)
		if err != nil {
			if ctx.Err() == nil {
				logging.Logf("webhooks", "ERROR: hand out events: %v", err)
			}
			break
		}
		if n == 0 {
			break
		}
	}
	due, err := s.claimDue(ctx, 20)
	if err != nil {
		if ctx.Err() == nil {
			logging.Logf("webhooks", "ERROR: read the due deliveries: %v", err)
		}
		return
	}
	for _, c := range due {
		if sem == nil {
			s.attempt(ctx, c)
			continue
		}
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			return
		}
		wg.Add(1)
		go func(c claim) {
			defer wg.Done()
			defer func() { <-sem }()
			s.attempt(ctx, c)
		}(c)
	}
	if len(due) == 20 {
		s.poke()
	}
}

// storedEvent is a row of webhook_events.
type storedEvent struct {
	id   int64
	ev   Event
	body string
}

func loadEvent(ctx context.Context, q store.Querier, id int64) (storedEvent, error) {
	var e storedEvent
	err := q.QueryRow(ctx, `SELECT id, type, occurred_at, department_id, body FROM webhook_events WHERE id = ?`, id).
		Scan(&e.id, &e.ev.Type, &e.ev.OccurredAt, &e.ev.DepartmentID, &e.body)
	e.ev.ID = strconv.FormatInt(e.id, 10)
	e.ev.Data = json.RawMessage(e.body)
	return e, err
}

// department is the event's department as a number, 0 for an event of the
// whole server.
func (ev Event) department() int64 {
	id, _ := ParseID(ev.DepartmentID)
	return id
}

// fanOut hands up to 50 new events to the webhooks that want them.
func (s *Service) fanOut(ctx context.Context) (int, error) {
	rows, err := s.o.DB.Query(ctx, `SELECT id FROM webhook_events WHERE state = 0 ORDER BY id LIMIT 50`)
	if err != nil {
		return 0, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if len(ids) == 0 {
		return 0, nil
	}
	hooks, err := enabledRows(ctx, s.o.DB)
	if err != nil {
		return 0, err
	}
	now := store.TimeValue(s.o.Now())
	for _, id := range ids {
		e, err := loadEvent(ctx, s.o.DB, id)
		if err != nil {
			return 0, err
		}
		n := 0
		for _, w := range hooks {
			if ok, err := s.takes(ctx, w, e.ev.Type, e.ev.department()); err != nil {
				return 0, err
			} else if !ok {
				continue
			}
			if _, err := s.o.DB.Exec(ctx, `INSERT INTO webhook_deliveries (webhook_id, event_id, event_type, status, next_attempt_at,
				created_at, updated_at) VALUES (?, ?, ?, 'pending', ?, ?, ?) ON CONFLICT DO NOTHING`,
				w.id(), id, e.ev.Type, now, now, now); err != nil {
				return 0, err
			}
			n++
		}
		q := `UPDATE webhook_events SET state = 1 WHERE id = ?`
		if n == 0 {
			q = `DELETE FROM webhook_events WHERE id = ?`
		}
		if _, err := s.o.DB.Exec(ctx, q, id); err != nil {
			return 0, err
		}
	}
	return len(ids), nil
}

// claim is a delivery one attempt holds, by the lock it wrote. The attempt
// changes the delivery only as long as that lock stands: not one that was
// cancelled meanwhile, sent again by hand, or taken over by a later attempt.
type claim struct {
	id   int64
	lock time.Time
}

// held is the condition of a claim in an UPDATE or SELECT, with its values.
func (c claim) held() (string, []any) {
	return ` WHERE id = ? AND status = 'pending' AND locked_until = ?`, []any{c.id, store.TimeValue(c.lock)}
}

// claimDue locks up to n due deliveries.
func (s *Service) claimDue(ctx context.Context, n int) ([]claim, error) {
	now := s.o.Now()
	rows, err := s.o.DB.Query(ctx, `SELECT id FROM webhook_deliveries WHERE status = 'pending' AND next_attempt_at <= ?
		AND (locked_until IS NULL OR locked_until < ?) ORDER BY next_attempt_at, id LIMIT ?`, store.TimeValue(now), store.TimeValue(now), n)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	lock := now.Add(lockFor)
	var out []claim
	for _, id := range ids {
		res, err := s.o.DB.Exec(ctx, `UPDATE webhook_deliveries SET locked_until = ? WHERE id = ? AND status = 'pending'
			AND (locked_until IS NULL OR locked_until < ?)`, store.TimeValue(lock), id, store.TimeValue(now))
		if err != nil {
			return nil, err
		}
		if c, _ := res.RowsAffected(); c == 1 {
			out = append(out, claim{id: id, lock: lock})
		}
	}
	return out, nil
}

// attemptResult is the outcome of one attempt.
type attemptResult struct {
	ok         bool
	final      bool
	gone       bool
	retryAfter time.Duration
	reqHeaders map[string]string
	body       string
	status     int
	respHeader map[string]string
	respBody   string
	err        string
	duration   time.Duration
	// scoreDept is the department of the recording whose score was sent.
	scoreDept int64
}

// attempt makes one attempt of a delivery and records it.
func (s *Service) attempt(ctx context.Context, c claim) {
	id := c.id
	held, args := c.held()
	var webhookID, eventID int64
	var attempts int
	if err := s.o.DB.QueryRow(ctx, `SELECT webhook_id FROM webhook_deliveries WHERE id = ?`, id).Scan(&webhookID); err != nil {
		return
	}
	w, err := Get(ctx, s.o.DB, webhookID)
	// After the webhook was read: a change of its address cancels what waits,
	// so what is still held goes to the address it was meant for
	if err := s.o.DB.QueryRow(ctx, `SELECT event_id, attempts FROM webhook_deliveries`+held, args...).Scan(&eventID, &attempts); err != nil {
		return
	}
	var a attemptResult
	switch {
	case errors.Is(err, ErrNotFound):
		a = attemptResult{err: "the webhook was deleted", final: true}
	case err != nil:
		a = attemptResult{err: "the webhook cannot be read"}
	case !w.Enabled:
		a = attemptResult{err: "the webhook is switched off", final: true}
	default:
		e, err := loadEvent(ctx, s.o.DB, eventID)
		takes := true
		if err == nil && e.ev.Type != TypeWebhookTest {
			var terr error
			if takes, terr = s.takes(ctx, w, e.ev.Type, e.ev.department()); terr != nil {
				a = attemptResult{err: "the webhook cannot be read"}
				break
			}
		}
		switch {
		case errors.Is(err, sql.ErrNoRows):
			a = attemptResult{err: "the event is gone", final: true}
		case err != nil:
			a = attemptResult{err: "the event cannot be read"}
			w = Webhook{} // no failure of its receiver
		case !takes:
			// The webhook stopped carrying the event's type or reaching its
			// department since the delivery was queued (P151a, P151b)
			a = attemptResult{err: "the webhook no longer carries this event", final: true}
		default:
			ev, dept, wait := s.withScore(ctx, w, e.ev, attempts)
			if wait {
				s.holdBack(ctx, c)
				return
			}
			a = s.send(ctx, w, id, ev)
			if dept != 0 {
				s.forget(&a, id, e.ev)
				a.scoreDept = dept
			}
		}
	}
	if ctx.Err() != nil && !a.ok {
		// shutting down: leave it for the next start
		_, _ = s.o.DB.Exec(context.WithoutCancel(ctx), `UPDATE webhook_deliveries SET locked_until = NULL`+held, args...)
		return
	}
	ctx = context.WithoutCancel(ctx)
	if s.record(ctx, c, attempts+1, a, false) && w.ID != "" {
		s.countOutcome(ctx, w, a)
	}
}

// payload is the body of an event's delivery.
func (s *Service) payload(deliveryID int64, ev Event) Payload {
	return Payload{Version: PayloadVersion, DeliveryID: strconv.FormatInt(deliveryID, 10), Event: ev,
		Server: Server{Name: s.o.ServerName(), URL: strings.TrimSuffix(s.o.BaseURL(), "/")}}
}

// send makes one request of an event to a webhook.
func (s *Service) send(ctx context.Context, w Webhook, deliveryID int64, ev Event) attemptResult {
	secret, err := s.o.Sealer.Open(w.sealed)
	if err != nil {
		return attemptResult{err: "the webhook's secret cannot be opened"}
	}
	p := s.payload(deliveryID, ev)
	body, err := json.Marshal(p)
	if err != nil {
		return attemptResult{err: "the event cannot be encoded", final: true}
	}
	if len(body) > MaxBodyBytes {
		return attemptResult{err: "the event is larger than 1 MB", final: true}
	}
	ts := s.o.Now().Unix()
	headers := map[string]string{
		"Content-Type":  "application/json",
		"User-Agent":    userAgent,
		HeaderEvent:     ev.Type,
		HeaderDelivery:  p.DeliveryID,
		HeaderTimestamp: strconv.FormatInt(ts, 10),
		HeaderSignature: Sign(secret, ts, body),
	}
	a := attemptResult{reqHeaders: headers, body: string(body)}
	if _, err := ssrfguard.CheckURL(w.URL, true); err != nil {
		a.err, a.final = "the address is not an http or https URL", true
		return a
	}
	ctx, cancel := context.WithTimeout(ctx, RequestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.URL, bytes.NewReader(body))
	if err != nil {
		a.err, a.final = "the request cannot be made", true
		return a
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	start := time.Now()
	resp, err := s.o.Client(w.networks).Do(req)
	a.duration = time.Since(start)
	if err != nil {
		a.err = cleanError(err)
		a.final = errors.Is(err, ssrfguard.ErrBlocked)
		return a
	}
	defer resp.Body.Close()
	excerpt, _ := io.ReadAll(io.LimitReader(resp.Body, ExcerptBytes))
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	a.status, a.respBody = resp.StatusCode, string(excerpt)
	a.respHeader = map[string]string{}
	for k, v := range resp.Header {
		if len(a.respHeader) >= 30 {
			break
		}
		a.respHeader[k] = cleantext.Cut(strings.Join(v, ", "), 300)
	}
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		a.ok = true
	case resp.StatusCode == http.StatusGone:
		a.gone, a.final = true, true
		a.err = "the receiver answered 410 Gone"
	case resp.StatusCode >= 300 && resp.StatusCode < 400:
		a.err = "the receiver answered with a redirect, which is not followed"
	default:
		a.err = "the receiver answered " + strconv.Itoa(resp.StatusCode)
		a.retryAfter = retryAfter(resp.Header.Get("Retry-After"), s.o.Now())
	}
	return a
}

// cleanError is a request error without the address, which can hold a
// token in its query.
func cleanError(err error) string {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "no answer within 15 seconds"
	case errors.Is(err, ssrfguard.ErrBlocked):
		return "the address is not allowed: " + err.Error()
	}
	return err.Error()
}

func retryAfter(v string, now time.Time) time.Duration {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	if secs, err := strconv.Atoi(v); err == nil && secs > 0 {
		return time.Duration(secs) * time.Second
	}
	if at, err := http.ParseTime(v); err == nil && at.After(now) {
		return at.Sub(now)
	}
	return 0
}

// record writes an attempt's outcome and reports whether the attempt still
// held the delivery. test deliveries are tried once.
func (s *Service) record(ctx context.Context, c claim, attempts int, a attemptResult, test bool) bool {
	now := s.o.Now()
	status := StatusPending
	next := now
	switch {
	case a.ok:
		status = StatusSucceeded
	case a.final || test || attempts >= MaxAttempts:
		status = StatusFailed
	default:
		wait := Backoff(attempts, s.jitter())
		if a.retryAfter > wait {
			wait = min(a.retryAfter, backoffCap)
		}
		next = now.Add(wait)
	}
	if a.reqHeaders == nil {
		a.reqHeaders = map[string]string{}
	}
	if a.respHeader == nil {
		a.respHeader = map[string]string{}
	}
	held, args := c.held()
	res, err := s.o.DB.Exec(ctx, `UPDATE webhook_deliveries SET status = ?, attempts = ?, next_attempt_at = ?, locked_until = NULL,
		request_headers = ?, request_body = ?, response_status = ?, response_headers = ?, response_body = ?, error = ?, duration_ms = ?,
		sentiment_department_id = ?, updated_at = ?`+held, append([]any{status, attempts, store.TimeValue(next), jsonText(a.reqHeaders), a.body, a.status,
		jsonText(a.respHeader), cleantext.Cut(a.respBody, ExcerptBytes), cleantext.Cut(a.err, 500), a.duration.Milliseconds(), a.scoreDept, store.TimeValue(now)}, args...)...)
	if err != nil {
		logging.Logf("webhooks", "ERROR: record delivery %d: %v", c.id, err)
		return false
	}
	n, _ := res.RowsAffected()
	return n == 1
}

// countOutcome keeps a webhook's run of failures and pauses it when the
// run is long enough, or at once when its receiver answered 410 Gone.
func (s *Service) countOutcome(ctx context.Context, w Webhook, a attemptResult) {
	now := store.TimeValue(s.o.Now())
	id := w.id()
	if a.ok {
		_, _ = s.o.DB.Exec(ctx, `UPDATE webhooks SET failures = 0, failing_since = NULL, last_success_at = ? WHERE id = ? AND url = ?`,
			now, id, w.URL)
		return
	}
	res, err := s.o.DB.Exec(ctx, `UPDATE webhooks SET failures = failures + 1, last_failure_at = ?,
		failing_since = COALESCE(failing_since, ?) WHERE id = ? AND enabled = 1 AND url = ?`,
		now, now, id, w.URL)
	if err != nil {
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return
	}
	if a.gone {
		s.pause(ctx, w, PausedGone)
		return
	}
	cur, err := Get(ctx, s.o.DB, id)
	if err != nil || !cur.Enabled || cur.FailingSince == nil || cur.URL != w.URL {
		return
	}
	if cur.Failures >= DisableAfterFailures && s.o.Now().Sub(cur.FailingSince.Time) >= DisableAfterTime {
		s.pause(ctx, w, PausedFailures)
	}
}

// pause switches a webhook off because it kept failing or its receiver is
// gone, cancels what waits for it, writes the audit entry and tells the
// other webhooks.
func (s *Service) pause(ctx context.Context, target Webhook, reason string) {
	id := target.id()
	var w Webhook
	err := s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		res, err := tx.Exec(ctx, `UPDATE webhooks SET enabled = 0, disabled_reason = ?, updated_at = ?
			WHERE id = ? AND enabled = 1 AND url = ?`,
			reason, store.TimeValue(s.o.Now()), id, target.URL)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return errNothing
		}
		if err := s.cancelPending(ctx, tx, id); err != nil {
			return err
		}
		if w, err = Get(ctx, tx, id); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, auditlog.Actor{Via: auditlog.ViaSystem}, auditlog.Entry{Action: "webhook.paused",
			TargetType: "webhook", TargetID: w.ID, Details: map[string]any{"name": w.Name, "reason": reason}})
	})
	if err != nil {
		if !errors.Is(err, errNothing) {
			logging.Logf("webhooks", "ERROR: pause webhook %d: %v", id, err)
		}
		return
	}
	logging.Logf("webhooks", "Webhook %s (%s) paused: %s", w.ID, w.Name, reason)
	s.Changed()
	s.Emit(ctx, TypeWebhookPaused, w.DepartmentID, WebhookPaused{WebhookID: w.ID, Name: w.Name, Reason: reason})
}

var errNothing = errors.New("nothing to do")

// Redeliver queues a delivery again, due now, as if it were new, and
// answers it as queued: pending, no attempts, due now. It sends the
// delivery's event again: only for g that may read it, by its type and the
// department it came from (P151b), or it answers ErrEventsNotAllowed. The
// webhook sends it only while it still reaches the event (Reaches).
func (s *Service) Redeliver(ctx context.Context, g *access.Grants, webhookID, id int64) (Delivery, error) {
	d, err := getDelivery(ctx, s.o.DB, webhookID, id)
	if err != nil {
		return Delivery{}, err
	}
	if !MayRead(g, d.EventType, d.eventDepartment) {
		return forReader(g, d), ErrEventsNotAllowed
	}
	// Sending it again sends the call's score, when the webhook does
	if w, err := Get(ctx, s.o.DB, webhookID); err != nil {
		return Delivery{}, err
	} else if d.EventType == TypeCallRecord && (w.SendSentiment && !MayReadScores(g, w.Department()) ||
		d.scoreDepartment != 0 && !MayReadScores(g, d.scoreDepartment)) {
		return forReader(g, d), ErrScoresNotAllowed
	}
	now := store.TimeValue(s.o.Now())
	if _, err := s.o.DB.Exec(ctx, `UPDATE webhook_deliveries SET status = 'pending', attempts = 0, next_attempt_at = ?,
		locked_until = NULL, updated_at = ? WHERE id = ?`, now, now, id); err != nil {
		return Delivery{}, err
	}
	// Read for the reader before the worker is woken, which may send it at
	// once.
	queued, err := GetDelivery(ctx, s.o.DB, g, webhookID, id)
	if err != nil {
		return Delivery{}, err
	}
	s.poke()
	return queued, nil
}

// Test sends a webhook.test event to one webhook at once, whether it is
// switched on or not, records it in the delivery log and returns the
// delivery. It does not count against the webhook's run of failures.
func (s *Service) Test(ctx context.Context, g *access.Grants, webhookID int64, by string) (Delivery, error) {
	w, err := Get(ctx, s.o.DB, webhookID)
	if err != nil {
		return Delivery{}, err
	}
	data := TestData{Message: "This is a test delivery of the webhook " + w.Name + ".", SentBy: by}
	eventID, err := s.emit(ctx, TypeWebhookTest, w.DepartmentID, data, 1)
	if err != nil {
		return Delivery{}, err
	}
	at := s.o.Now()
	now, lock := store.TimeValue(at), at.Add(lockFor)
	id, err := s.o.DB.Insert(ctx, `INSERT INTO webhook_deliveries (webhook_id, event_id, event_type, status, test, next_attempt_at,
		locked_until, created_at, updated_at) VALUES (?, ?, ?, 'pending', 1, ?, ?, ?, ?)`,
		webhookID, eventID, TypeWebhookTest, now, store.TimeValue(lock), now, now)
	if err != nil {
		return Delivery{}, err
	}
	e, err := loadEvent(ctx, s.o.DB, eventID)
	if err != nil {
		return Delivery{}, err
	}
	a := s.send(ctx, w, id, e.ev)
	s.record(context.WithoutCancel(ctx), claim{id, lock}, 1, a, true)
	return GetDelivery(ctx, s.o.DB, g, webhookID, id)
}

// Prune deletes deliveries that ended more than KeepDeliveries ago and the
// events nothing points at any more.
func (s *Service) Prune(ctx context.Context) {
	cut := store.TimeValue(s.o.Now().Add(-KeepDeliveries))
	if _, err := s.o.DB.Exec(ctx, `DELETE FROM webhook_deliveries WHERE status <> 'pending' AND updated_at < ?`, cut); err != nil {
		if ctx.Err() == nil {
			logging.Logf("webhooks", "ERROR: prune deliveries: %v", err)
		}
		return
	}
	if _, err := s.o.DB.Exec(ctx, `DELETE FROM webhook_events WHERE state = 1 AND created_at < ?
		AND NOT EXISTS (SELECT 1 FROM webhook_deliveries d WHERE d.event_id = webhook_events.id)`, cut); err != nil && ctx.Err() == nil {
		logging.Logf("webhooks", "ERROR: prune events: %v", err)
	}
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// refusalFirst answers a department that does not exist as a refusal to
// whoever may not read the events in it: only who may read them learns
// whether the department exists (ErrDept).
func refusalFirst(g *access.Grants, in Input, err error) error {
	if errors.Is(err, ErrDept) && !mayAll(g, in.Events, in.DepartmentID) {
		return ErrEventsNotAllowed
	}
	return err
}
