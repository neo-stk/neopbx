package failover

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/backup"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// The backup service reads the standby's target from these settings to
// refuse its change without the sign-in settings check (decision P151d):
// the row and its fields must be the ones written here.
func TestTheBackupServiceReadsTheStandbysTargetFromTheseSettings(t *testing.T) {
	if backup.StandbySettingsKey != SettingsKey {
		t.Fatalf("backup reads %q, the settings are %q", backup.StandbySettingsKey, SettingsKey)
	}
	db := storetest.Migrated(t)
	set := Defaults()
	set.Role, set.ActiveURL, set.TargetID, set.AutoTakeOver = RoleStandby, "https://pbx.fernhill-it.example", 7, true
	if err := Save(t.Context(), db, set, time.Now()); err != nil {
		t.Fatal(err)
	}
	if !backup.StandbyTarget(t.Context(), db, 7) || backup.StandbyTarget(t.Context(), db, 8) {
		t.Fatal("the backup service does not find the standby's target in the saved settings")
	}
	set.AutoTakeOver = false
	if err := Save(t.Context(), db, set, time.Now()); err != nil {
		t.Fatal(err)
	}
	if backup.StandbyTarget(t.Context(), db, 7) {
		t.Fatal("a standby without automatic take-over counts as restoring by itself")
	}
}
