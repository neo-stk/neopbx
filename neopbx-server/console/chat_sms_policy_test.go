package console

import (
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

func TestSMSRefusalBeforeCreatingAConversation(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		srv := newServer(t, db, nil)
		owner := srv.setup()
		dept := defaultDepartment(t, owner)
		ctx, now := t.Context(), store.TimeValue(time.Now())
		if err := db.SetConfig(ctx, calling.KeyAreaCode, "30"); err != nil {
			t.Fatal(err)
		}
		var line int64
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			trunk, err := tx.Insert(ctx, `INSERT INTO trunks (name, created_at, updated_at) VALUES ('Test line', ?, ?)`, now, now)
			if err != nil {
				return err
			}
			did, err := tx.Insert(ctx, `INSERT INTO dids (number, trunk_id, department_id, created_at, updated_at) VALUES ('+493023125005', ?, ?, ?, ?)`, trunk, dept, now, now)
			if err != nil {
				return err
			}
			line, err = tx.Insert(ctx, `INSERT INTO chat_sms_numbers (did_id, department_id, created_at, updated_at) VALUES (?, ?, ?, ?)`, did, dept, now, now)
			if err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `INSERT INTO refused_ranges (prefix, created_at) VALUES ('+49302312583', ?)`, now)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		for number, code := range map[string]string{"112": "chat_sms_call_instead", "23125 834": "chat_sms_not_allowed"} {
			reply := owner.do("POST", "/api/chat/conversations", map[string]any{"kind": "external", "number_id": idOf(line), "to": number})
			if reply.status != 400 || reply.code() != code || !strings.Contains(string(reply.raw), "You cannot send a text to this number.") || strings.Contains(string(reply.raw), "Call the emergency number instead.") != (number == "112") {
				t.Errorf("%s: %d %s", code, reply.status, reply.raw)
			}
		}
	})
}
