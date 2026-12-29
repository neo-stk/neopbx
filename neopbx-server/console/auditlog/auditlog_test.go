package auditlog

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

func TestSecretsNeverReachTheLog(t *testing.T) {
	db := storetest.Migrated(t)
	ctx := context.Background()
	err := Write(ctx, db, Actor{ID: 0, Name: "", Via: ViaSession, IP: "192.0.2.1"}, Entry{
		Action: "account.updated", TargetType: "account", TargetID: "7", DepartmentID: 1,
		Details: map[string]any{"new_password": "hunter2hunter2", "nested": map[string]any{"api_token": "npt_x", "name": "Mia"}, "role": "user", "dial_code": "*32", "setup_code": "ABCD-EFGH"},
	})
	if err != nil {
		t.Fatal(err)
	}
	rows, total, err := List(ctx, db, Filter{Action: "account."}, 10, 0)
	if err != nil || total != 1 {
		t.Fatalf("%d %v", total, err)
	}
	var raw string
	_ = db.QueryRow(ctx, `SELECT details FROM audit_log`).Scan(&raw)
	if strings.Contains(raw, "hunter2") || strings.Contains(raw, "npt_x") || strings.Contains(raw, "ABCD") || !strings.Contains(raw, "Mia") || !strings.Contains(raw, "*32") {
		t.Errorf("stored details %s", raw)
	}
	if rows[0].DepartmentID == nil || *rows[0].DepartmentID != "1" || rows[0].ActorID != nil {
		t.Errorf("row %+v", rows[0])
	}
	if _, total, _ := List(ctx, db, Filter{Action: "account"}, 10, 0); total != 0 {
		t.Error("an action without its dot matched a prefix")
	}
	if _, total, _ := List(ctx, db, Filter{ScopeSQL: "department_id IN (?)", ScopeArgs: []any{2}}, 10, 0); total != 0 {
		t.Error("the scope let another department's entry through")
	}
}

// The copies of an entry per department do not push older entries out.
func TestAnAccountInManyDepartmentsSeesAsManyEntries(t *testing.T) {
	db := storetest.Migrated(t)
	ctx := context.Background()
	departments := []int64{1, 2, 3, 4, 5, 6, 7, 8}
	const limit = 5
	for i := range limit {
		if err := WriteForDepartments(ctx, db, Actor{Via: ViaSession}, departments, Entry{Action: fmt.Sprintf("account.change_%d", i%2),
			TargetType: "account", TargetID: "7"}); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := OfAccount(ctx, db, 7, "mia", time.Now().Add(-time.Hour), nil, []string{"account.change_0", "account.change_1"}, limit)
	if err != nil || len(rows) != limit {
		t.Errorf("%d entries, want %d (%v)", len(rows), limit, err)
	}
}
