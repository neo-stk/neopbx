package main

import (
	"bytes"
	"context"
	"path/filepath"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/widget"
)

// The live chat page and its screenshots have a widget that calls, one
// in another department with its own look, and visitors in every state.
func TestTheSeedHasLiveChatWidgetsAndVisitors(t *testing.T) {
	t.Parallel()
	db := storetest.Migrated(t)
	ctx := context.Background()
	if err := mark(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := seed(ctx, db, testSecret, filepath.Join(t.TempDir(), "secrets"), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	all, err := widget.All(ctx, db)
	if err != nil || len(all) != 2 {
		t.Fatalf("%d widgets, %v", len(all), err)
	}
	byName := map[string]widget.Widget{}
	for _, w := range all {
		byName[w.Name] = w
	}
	site, shop := byName["Website"], byName["Shop"]
	if !site.CallEnabled || site.CallDestination == nil || site.CallDestination.Kind != "ring_group" || site.ScheduleID == "" ||
		len(site.AllowedOrigins) != 2 {
		t.Errorf("website widget %+v", site)
	}
	if shop.CallEnabled || shop.DepartmentID == site.DepartmentID || shop.Look.Position != "start" || shop.Language != "de" {
		t.Errorf("shop widget %+v", shop)
	}
	var active, rated, offline int
	if err := db.QueryRow(ctx, `SELECT
		SUM(CASE WHEN ended_at IS NULL THEN 1 ELSE 0 END),
		SUM(CASE WHEN rating = 'good' THEN 1 ELSE 0 END),
		SUM(offline) FROM chat_widget_sessions`).Scan(&active, &rated, &offline); err != nil {
		t.Fatal(err)
	}
	if active != 1 || rated != 1 || offline != 1 {
		t.Errorf("visitors: %d active, %d rated, %d offline", active, rated, offline)
	}
}
