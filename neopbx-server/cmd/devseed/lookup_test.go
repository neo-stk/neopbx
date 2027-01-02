package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/neo-stk/neopbx/neopbx-server/console/store/storetest"
	"github.com/neo-stk/neopbx/neopbx-server/internal/fakeneodesk"
	"github.com/neo-stk/neopbx/neopbx-server/lookup"
)

func TestTheSeedPointsNeoDeskAtTheFakeOne(t *testing.T) {
	ctx := context.Background()
	secrets := t.TempDir()
	token := "fake-neodesk-token-of-the-test"
	if err := os.WriteFile(filepath.Join(secrets, FakeNeoDeskTokenFile), []byte(token), 0o600); err != nil {
		t.Fatal(err)
	}
	nd := fakeneodesk.Start(token, fakeneodesk.People...)
	defer nd.Close()
	t.Setenv(envNeoDeskURL, nd.URL)
	db := storetest.Migrated(t)
	if err := mark(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := seed(ctx, db, testSecret, secrets, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	list, err := lookup.All(ctx, db)
	if err != nil || len(list) != 2 {
		t.Fatalf("providers %+v, %v", list, err)
	}
	if !list[0].Enabled || list[0].BaseURL != nd.URL || list[1].Enabled || !list[1].LogCalls {
		t.Errorf("providers %+v", list)
	}
	svc, err := lookup.New(lookup.Options{DB: db, Secret: testSecret})
	if err != nil {
		t.Fatal(err)
	}
	res := svc.Test(ctx, list[0], "+493023125700")
	if res.Contact == nil || res.Contact.Name != "Nora Vogel" || len(res.Contact.Devices) != 2 {
		t.Fatalf("test %+v", res)
	}
}
