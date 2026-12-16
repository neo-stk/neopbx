package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/routepoints"
	"github.com/neodeskapp/neopbx/neopbx-server/webhooks"
)

// seededDelivery is a delivery the webhooks step writes into the log.
type seededDelivery struct {
	event    string
	status   string
	ago      time.Duration
	attempts int
	answer   int
	body     string
	err      string
}

// seedWebhooks gives Fernhill IT a webhook for its ticket system that
// delivers (subscribed to events a server without Asterisk does not make,
// so the test stack's answers stay the same), and one for the support wallboard that the server paused
// after failures, each with a delivery log; and two route points.
func seedWebhooks(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	sealer, err := auth.NewSealerFor(s.serverSecret, "neopbx webhook secrets")
	if err != nil {
		return "", err
	}
	svc := webhooks.New(webhooks.Options{Sealer: sealer, Now: func() time.Time { return s.now }, ServerName: func() string { return "Fernhill IT" }})
	tickets, ticketSecret, err := svc.Create(ctx, tx, &access.Grants{Owner: true}, webhooks.Input{Name: "Ticket system", URL: "https://tickets.fernhill.example/neopbx/hooks",
		Events: []string{webhooks.TypeCallRecord, webhooks.TypeCallEnded, webhooks.TypeRoutePointOffered}, Enabled: true})
	if err != nil {
		return "", fmt.Errorf("ticket system: %w", err)
	}
	wall, wallSecret, err := svc.Create(ctx, tx, &access.Grants{Owner: true}, webhooks.Input{Name: "Support wallboard", URL: "http://10.20.0.15:8080/neopbx",
		Events: []string{webhooks.TypeQueueChanged, webhooks.TypeCallStarted, webhooks.TypeCallEnded}, DepartmentID: s.departments["Support"],
		AllowedNetworks: []string{"10.20.0.0/16"}, Enabled: true})
	if err != nil {
		return "", fmt.Errorf("wallboard: %w", err)
	}
	gone := `<html><body><h1>502 Bad Gateway</h1></body></html>`
	logs := []struct {
		hook   webhooks.Webhook
		secret string
		list   []seededDelivery
	}{
		{tickets, ticketSecret, []seededDelivery{
			{webhooks.TypeCallRecord, webhooks.StatusSucceeded, 3 * time.Hour, 1, 200, `{"ok":true,"ticket":"FIT-2041"}`, ""},
			{webhooks.TypeCallEnded, webhooks.StatusSucceeded, 3 * time.Hour, 1, 204, "", ""},
			{webhooks.TypeSignInFailed, webhooks.StatusFailed, 2 * time.Hour, webhooks.MaxAttempts, 500, `{"error":"database is locked"}`, "the receiver answered 500"},
			{webhooks.TypeCallRecord, webhooks.StatusPending, 20 * time.Minute, 2, 503, `{"error":"maintenance"}`, "the receiver answered 503"},
			{webhooks.TypeWebhookTest, webhooks.StatusSucceeded, 10 * time.Minute, 1, 200, `{"ok":true}`, ""},
		}},
		{wall, wallSecret, []seededDelivery{
			{webhooks.TypeQueueChanged, webhooks.StatusFailed, 7 * time.Hour, webhooks.MaxAttempts, 502, gone, "the receiver answered 502"},
			{webhooks.TypeCallStarted, webhooks.StatusFailed, 6 * time.Hour, webhooks.MaxAttempts, 0, "", "dial tcp 10.20.0.15:8080: connect: connection refused"},
			{webhooks.TypeCallEnded, webhooks.StatusCancelled, 5 * time.Hour, 3, 0, "", "dial tcp 10.20.0.15:8080: connect: connection refused"},
		}},
	}
	count := 0
	for _, l := range logs {
		for _, d := range l.list {
			if err := seedDelivery(ctx, tx, s, l.hook, l.secret, d); err != nil {
				return "", err
			}
			count++
		}
	}
	at := func(d time.Duration) any { return store.TimeValue(s.now.Add(-d)) }
	if _, err := tx.Exec(ctx, `UPDATE webhooks SET last_success_at = ?, last_failure_at = ?, failures = 1, failing_since = ? WHERE id = ?`,
		at(10*time.Minute), at(20*time.Minute), at(20*time.Minute), tickets.ID); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `UPDATE webhooks SET enabled = 0, disabled_reason = 'failures', failures = 23, failing_since = ?, last_failure_at = ?,
		last_success_at = ? WHERE id = ?`, at(7*time.Hour), at(50*time.Minute), at(30*time.Hour), wall.ID); err != nil {
		return "", err
	}
	points := []routepoints.Input{
		{DepartmentID: s.departments["Fernhill IT"], Number: "265", Name: "Hotline router", TimeoutSeconds: 8,
			Fallback: &calling.Destination{Kind: calling.KindExtension, ID: strconv.FormatInt(s.extensions["202"], 10)}},
		{DepartmentID: s.departments["Support"], Number: "266", Name: "Order status line", TimeoutSeconds: 15},
	}
	for _, p := range points {
		if _, err := routepoints.Create(ctx, tx, p, s.now); err != nil {
			return "", fmt.Errorf("route point %s: %w", p.Number, err)
		}
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.webhooks_seeded", TargetType: "webhook",
		Details: map[string]any{"webhooks": 2, "deliveries": count, "route_points": len(points)}}); err != nil {
		return "", err
	}
	return fmt.Sprintf("2 webhooks with %d deliveries, 2 route points", count), nil
}

// seedDelivery writes one event and its delivery with the request as the
// server would have sent it.
func seedDelivery(ctx context.Context, tx *store.Tx, s *seeder, w webhooks.Webhook, secret string, d seededDelivery) error {
	t, ok := webhooks.TypeOf(d.event)
	if !ok {
		return fmt.Errorf("no event type %s", d.event)
	}
	data, err := json.Marshal(t.Example())
	if err != nil {
		return err
	}
	when := s.now.Add(-d.ago)
	eventID, err := tx.Insert(ctx, `INSERT INTO webhook_events (type, occurred_at, department_id, body, state, created_at) VALUES (?, ?, ?, ?, 1, ?)`,
		d.event, store.TimeValue(when), w.DepartmentID, string(data), store.TimeValue(when))
	if err != nil {
		return err
	}
	// a delivery that waits is tried next in six hours, so a server that
	// starts on the seed does not try it at once
	next := when.Add(time.Duration(d.attempts) * time.Minute)
	if d.status == webhooks.StatusPending {
		next = s.now.Add(6 * time.Hour)
	}
	test := 0
	if d.event == webhooks.TypeWebhookTest {
		test = 1
	}
	id, err := tx.Insert(ctx, `INSERT INTO webhook_deliveries (webhook_id, event_id, event_type, status, test, attempts, next_attempt_at,
		created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, w.ID, eventID, d.event, d.status, test, d.attempts,
		store.TimeValue(next), store.TimeValue(when), store.TimeValue(when.Add(time.Duration(d.attempts)*time.Minute)))
	if err != nil {
		return err
	}
	ev := webhooks.Event{ID: strconv.FormatInt(eventID, 10), Type: d.event, OccurredAt: webhooks.TimeOf(when), DepartmentID: w.DepartmentID, Data: data}
	body, _ := json.Marshal(webhooks.Payload{Version: webhooks.PayloadVersion, DeliveryID: strconv.FormatInt(id, 10), Event: ev,
		Server: webhooks.Server{Name: "Fernhill IT", URL: "https://pbx.fernhill.example"}})
	ts := when.Unix()
	headers := map[string]string{"Content-Type": "application/json", "User-Agent": "NeoPBX-Webhooks/1", webhooks.HeaderEvent: d.event,
		webhooks.HeaderDelivery: strconv.FormatInt(id, 10), webhooks.HeaderTimestamp: strconv.FormatInt(ts, 10),
		webhooks.HeaderSignature: webhooks.Sign(secret, ts, body)}
	respHeaders := map[string]string{}
	if d.answer != 0 {
		respHeaders["Content-Type"] = "application/json"
	}
	reqHeaders, _ := json.Marshal(headers)
	rh, _ := json.Marshal(respHeaders)
	_, err = tx.Exec(ctx, `UPDATE webhook_deliveries SET request_headers = ?, request_body = ?, response_status = ?, response_headers = ?,
		response_body = ?, error = ?, duration_ms = ? WHERE id = ?`, string(reqHeaders), string(body), d.answer, string(rh), d.body, d.err, 40+id*7, id)
	return err
}
