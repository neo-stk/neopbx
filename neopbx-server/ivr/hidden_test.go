package ivr

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// An extension an admin hides in the phonebook is hidden from dial by name.
func TestTheStoreKnowsWhoIsHiddenInThePhonebook(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		cs, err := calling.New(db, "test-only-server-secret-of-some-length")
		if err != nil {
			t.Fatal(err)
		}
		dept, err := access.DefaultDepartment(ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		var shown, hidden int64
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			if shown, err = cs.CreateExtension(ctx, tx, calling.Extension{Number: "201", DepartmentID: dept, Name: "Anna", Enabled: true}); err != nil {
				return err
			}
			hidden, err = cs.CreateExtension(ctx, tx, calling.Extension{Number: "202", DepartmentID: dept, Name: "Bernd", Enabled: true, HideInPhonebook: true})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		got, err := New(db).Hidden(ctx)
		if err != nil || !got[idText(hidden)] || got[idText(shown)] {
			t.Errorf("hidden %v %v", got, err)
		}
	})
}

// A menu that named another department's prompt set before multi-company
// mode was switched on speaks with the sound packs then.
func TestNoMenuSpeaksWithAnotherCompanysPromptSet(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := context.Background()
		dept, err := access.DefaultDepartment(ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		at := store.TimeValue(time.Now())
		var own, others int64
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			other, err := access.CreateDepartment(ctx, tx, access.Department{Name: "Other", Language: "en", TimeZone: "Europe/Berlin"})
			if err != nil {
				return err
			}
			menu := func(number string, department int64) (id int64) {
				if err == nil {
					id, err = tx.Insert(ctx, `INSERT INTO ivr_menus (number, department_id, name, prompt_set_id, created_at, updated_at)
						VALUES (?, ?, ?, (SELECT id FROM prompt_sets WHERE department_id = ?), ?, ?)`, number, department, number, dept, at, at)
				}
				return id
			}
			own, others = menu("500", dept), menu("501", other)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		for _, multi := range []bool{false, true} {
			if multi {
				if _, err := db.Exec(ctx, `INSERT INTO server_config (key, value, updated_at) VALUES (?, '1', ?)`, access.MultiCompanyKey, at); err != nil {
					t.Fatal(err)
				}
			}
			s := New(db)
			a, err := s.Menu(ctx, own)
			if err != nil || a.PromptSetID == "" {
				t.Errorf("multi %v: its own set %q %v", multi, a.PromptSetID, err)
			}
			b, err := s.Menu(ctx, others)
			if err != nil || (b.PromptSetID == "") != multi {
				t.Errorf("multi %v: the other department's set %q %v", multi, b.PromptSetID, err)
			}
			// The start of a server clears it for good, and only then the menu
			// can be saved (#2802)
			if err := access.RepairPromptSets(ctx, db); err != nil {
				t.Fatal(err)
			}
			for id, want := range map[int64]bool{own: true, others: !multi} {
				var kept bool
				if err := db.QueryRow(ctx, `SELECT prompt_set_id IS NOT NULL FROM ivr_menus WHERE id = ?`, id).Scan(&kept); err != nil || kept != want {
					t.Errorf("multi %v: menu %d keeps its set: %v, want %v (%v)", multi, id, kept, want, err)
				}
			}
			var noted int
			if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM audit_log WHERE action = 'prompt_set.choice_cleared' AND target_type = 'ivr_menu' AND target_id = ?`,
				strconv.FormatInt(others, 10)).Scan(&noted); err != nil || (noted == 1) != multi {
				t.Errorf("multi %v: %d audit entries about the cleared choice (%v)", multi, noted, err)
			}
		}
	})
}
