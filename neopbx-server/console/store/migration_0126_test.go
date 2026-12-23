package store_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// An update hands nobody's phonebook to desk phones until an admin turns it
// on, and keeps the settings there are; a new server's phones load it.
func TestMigration0126KeepsThePhonebookOffOnAServerFromBefore(t *testing.T) {
	for name, tc := range map[string]struct {
		account bool
		saved   string
		want    string
	}{
		"new":                    {false, "", ""},
		"updated":                {true, "", `{"phonebook":false}`},
		"updated, with settings": {true, `{"base_url":"https://pbx.example.com"}`, `{"base_url":"https://pbx.example.com"}`},
	} {
		t.Run(name, func(t *testing.T) {
			storetest.Each(t, func(t *testing.T, db *store.DB) {
				ctx := t.Context()
				all, err := store.Migrations(db.Dialect())
				if err != nil {
					t.Fatal(err)
				}
				at := slices.IndexFunc(all, func(m store.Migration) bool { return m.Version == 126 })
				if _, err := db.MigrateWith(ctx, all[:at]); err != nil {
					t.Fatal(err)
				}
				now := store.TimeValue(f0)
				if tc.account {
					if _, err := db.Exec(ctx, `INSERT INTO accounts (username, created_at, updated_at) VALUES ('jana', ?, ?)`, now, now); err != nil {
						t.Fatal(err)
					}
				}
				if tc.saved != "" {
					if err := db.SetConfig(ctx, "provisioning.settings", tc.saved); err != nil {
						t.Fatal(err)
					}
				}
				if _, err := db.MigrateWith(ctx, all[:at+1]); err != nil {
					t.Fatal(err)
				}
				saved, err := db.AllConfig(ctx)
				if err != nil || strings.ReplaceAll(saved["provisioning.settings"], " ", "") != tc.want {
					t.Errorf("the settings are %q, want %q (%v)", saved["provisioning.settings"], tc.want, err)
				}
			})
		})
	}
}
