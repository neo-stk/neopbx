package fax

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// A top speed of an earlier version that no modem held a fax to counts as the
// one the fax ran at, and the other settings stay (#3035).
func TestAnEarlierTopSpeedIsTheOneFaxesRanAt(t *testing.T) {
	db := storetest.Migrated(t)
	for saved, want := range map[string]int{"2400": 4800, "4800": 4800, "7200": 9600, "12000": 14400} {
		if err := store.PutConfig(t.Context(), db, SettingsKey, `{"min_rate_bps":2400,"max_rate_bps":`+saved+`,"attempts":7}`, time.Now()); err != nil {
			t.Fatal(err)
		}
		if set, err := LoadSettings(t.Context(), db); err != nil || set.MaxRateBPS != want || set.Attempts != 7 {
			t.Errorf("%s: %d bit/s, %d attempts, %v; want %d and 7", saved, set.MaxRateBPS, set.Attempts, err, want)
		}
	}
}

// One saved field that is not good any more takes none of the others along:
// a server that keeps its faxes for good would start to delete them.
func TestABadSettingLeavesTheOthers(t *testing.T) {
	db := storetest.Migrated(t)
	if err := store.PutConfig(t.Context(), db, SettingsKey, `{"retention_days":0,"archive_target_id":"nas","forward":"domains",
		"forward_domains":["example.com"],"max_pages":"many","attempts":7}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	set, err := LoadSettings(t.Context(), db)
	if err != nil || set.RetentionDays != 0 || set.ArchiveTargetID != "" || !set.ForwardAllowed("a@example.com") || set.ForwardAllowed("a@example.org") ||
		set.MaxPages != DefaultSettings().MaxPages || set.Attempts != 7 || set.DetectNewNumbers != DetectOff {
		t.Errorf("%+v, %v", set, err)
	}
	// These two do not fall back to a default that deletes or allows more
	if err := store.PutConfig(t.Context(), db, SettingsKey, `{"retention_days":9999,"forward":"domains",
		"forward_domains":["example.com","bad domain"],"attempts":7}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	set, err = LoadSettings(t.Context(), db)
	if err != nil || set.RetentionDays != 0 || set.Forward != ForwardOff || set.Attempts != 7 {
		t.Errorf("%+v, %v", set, err)
	}
}
