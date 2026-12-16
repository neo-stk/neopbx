package main

import (
	"bytes"
	"context"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/routepoints"
	"github.com/neodeskapp/neopbx/neopbx-server/webhooks"
)

// The pages and screenshots have a webhook that delivers, a paused one,
// a log whose requests carry real signatures, and route points.
func TestTheSeedHasWebhooksAndRoutePoints(t *testing.T) {
	t.Parallel()
	db := storetest.Migrated(t)
	ctx := context.Background()
	if err := mark(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := seed(ctx, db, testSecret, filepath.Join(t.TempDir(), "secrets"), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	hooks, total, err := webhooks.List(ctx, db, 10, 0)
	if err != nil || total != 2 {
		t.Fatalf("%d webhooks, %v", total, err)
	}
	var running, paused webhooks.Webhook
	for _, h := range hooks {
		if h.Enabled {
			running = h
		} else {
			paused = h
		}
	}
	if running.ID == "" || paused.PausedReason != webhooks.PausedFailures || paused.DepartmentID == "" {
		t.Fatalf("webhooks %+v", hooks)
	}
	id, _ := strconv.ParseInt(running.ID, 10, 64)
	log, n, err := webhooks.Deliveries(ctx, db, &access.Grants{Owner: true}, id, "", 50, 0)
	if err != nil || n != 5 {
		t.Fatalf("%d deliveries, %v", n, err)
	}
	states := map[string]int{}
	for _, d := range log {
		states[d.Status]++
		ts, _ := strconv.ParseInt(d.Request.Headers[webhooks.HeaderTimestamp], 10, 64)
		if d.Request.Body == "" || d.Request.Headers[webhooks.HeaderSignature] != webhooks.Sign(secretOf(t, db, running), ts, []byte(d.Request.Body)) {
			t.Errorf("delivery %s does not carry a signature of its body", d.ID)
		}
	}
	if states[webhooks.StatusSucceeded] != 3 || states[webhooks.StatusFailed] != 1 || states[webhooks.StatusPending] != 1 {
		t.Errorf("states %v", states)
	}
	points, _, err := routepoints.List(ctx, db, access.Scope{All: true}, 10, 0)
	if err != nil || len(points) != 2 || points[0].Number != "265" || points[0].Fallback == nil {
		t.Fatalf("route points %+v %v", points, err)
	}
}

// secretOf opens a webhook's secret with the key the server uses.
func secretOf(t *testing.T, db *store.DB, w webhooks.Webhook) string {
	t.Helper()
	var sealed string
	if err := db.QueryRow(context.Background(), `SELECT secret_sealed FROM webhooks WHERE id = ?`, w.ID).Scan(&sealed); err != nil {
		t.Fatal(err)
	}
	sealer, err := auth.NewSealerFor(testSecret, "neopbx webhook secrets")
	if err != nil {
		t.Fatal(err)
	}
	secret, err := sealer.Open(sealed)
	if err != nil {
		t.Fatal(err)
	}
	return secret
}
