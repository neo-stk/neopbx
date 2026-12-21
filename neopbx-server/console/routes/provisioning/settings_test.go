package provisioning

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// Phones play the tones of the server's country (an Austrian server's
// phones get Austrian tones) until an admin picks another country for them.
func TestPhoneTonesFollowTheServersCountry(t *testing.T) {
	ctx := context.Background()
	db := storetest.Migrated(t)
	d := &kit.Deps{Store: db}
	set, err := loadSettings(ctx, d)
	if err != nil || set.Country != "DE" {
		t.Fatalf("a new server: %q %v", set.Country, err)
	}
	if err := db.SetConfig(ctx, calling.KeyCountry, "AT"); err != nil {
		t.Fatal(err)
	}
	if set, err = loadSettings(ctx, d); err != nil || set.Country != "AT" {
		t.Fatalf("an Austrian server: %q %v", set.Country, err)
	}
	saved := savedOf(set)
	saved.Country = "CH"
	raw, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SetConfig(ctx, keySettings, string(raw)); err != nil {
		t.Fatal(err)
	}
	if set, err = loadSettings(ctx, d); err != nil || set.Country != "CH" {
		t.Fatalf("an admin's choice: %q %v", set.Country, err)
	}
}
