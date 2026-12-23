package recording

import (
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/clock"
)

// A recording an earlier version finished after a stop had no end. It gets the
// one its rule or the setting gave it when it was made, at least a week after
// the update, and one that was to be kept for ever stays (#2860).
func TestRecordingsAnEarlierVersionCutOffGetAnEnd(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		h := &harness{t: t, db: db, media: t.TempDir(), clk: clock.NewManual(start)}
		svc, err := New(Options{Store: db, MediaDir: h.media, Now: h.clk.Now})
		if err != nil {
			t.Fatal(err)
		}
		h.svc = svc
		ctx := t.Context()
		day := func(n int) time.Time { return start.AddDate(0, 0, n) }
		audit := func(at time.Time, action, target string, days int) {
			t.Helper()
			if err := h.db.InTx(ctx, func(tx *store.Tx) error {
				return auditlog.Write(ctx, tx, auditlog.Actor{Via: auditlog.ViaSystem}, auditlog.Entry{Action: action, TargetID: target,
					Details: map[string]any{"retention_days": days}})
			}); err != nil {
				t.Fatal(err)
			}
			if _, err := h.db.Exec(ctx, `UPDATE audit_log SET at = ? WHERE id = (SELECT MAX(id) FROM audit_log)`, store.TimeValue(at)); err != nil {
				t.Fatal(err)
			}
		}
		// Kept for ever until 200 days ago, then for 90 days, now for 30. Rule 1
		// kept for 365 days and says 10 now; the rule 2 of 400 days is deleted
		audit(day(-300), "recording.settings_updated", "recording", 0)
		audit(day(-200), "recording.settings_updated", "recording", 90)
		audit(day(-5), "recording.settings_updated", "recording", 30)
		if _, err := h.db.Exec(ctx, `INSERT INTO recording_rules (id, name, applies_to, mode, retention_days, created_at, updated_at) VALUES (1, 'All', 'server', 'always', 10, ?, ?)`,
			store.TimeValue(day(-150)), store.TimeValue(day(-5))); err != nil {
			t.Fatal(err)
		}
		audit(day(-150), "recording_rule.created", "1", 365)
		audit(day(-5), "recording_rule.updated", "1", 10)
		audit(day(-60), "recording_rule.created", "2", 400)
		audit(day(-50), "recording_rule.deleted", "2", 0)

		ten := day(10)
		add := func(id string, at time.Time, reason string, rule any, keep *time.Time) string {
			t.Helper()
			addReady(t, h, id, at, keep)
			if _, err := h.db.Exec(ctx, `UPDATE recordings SET reason = ?, rule_id = ? WHERE id = ?`, reason, rule, id); err != nil {
				t.Fatal(err)
			}
			return id
		}
		want := map[string]time.Time{
			add("0000000000000301", day(-100), ReasonRule, 1, nil):         day(265),
			add("0000000000000302", day(-3), ReasonRule, 1, nil):           day(7),
			add("0000000000000303", day(-160), ReasonFlow, nil, nil):       day(7),
			add("0000000000000304", day(-20), ReasonFlow, nil, nil):        day(70),
			add("0000000000000305", day(-55), ReasonRule, nil, nil):        day(345),
			add("0000000000000306", day(-40), ReasonOnDemand, nil, nil):    day(325),
			add("0000000000000307", day(-250), ReasonOnDemand, nil, nil):   {}, // for ever
			add("0000000000000308", day(-20), ReasonFlowMessage, nil, nil): {},
			add("0000000000000309", day(-20), ReasonRule, 1, &ten):         ten,
		}
		check := func(when string) {
			t.Helper()
			for id, until := range want {
				r, err := Get(ctx, h.db, id)
				if err != nil {
					t.Fatal(err)
				}
				switch {
				case until.IsZero() && r.KeepUntil != nil:
					t.Errorf("%s: %s ends %v, want never", when, id, r.KeepUntil)
				case !until.IsZero() && (r.KeepUntil == nil || r.KeepUntil.Sub(until).Abs() > time.Hour):
					t.Errorf("%s: %s ends %v, want %v", when, id, r.KeepUntil, until)
				}
			}
		}
		if err := h.svc.dateCutOff(ctx); err != nil {
			t.Fatal(err)
		}
		check("after the update")
		// Only once: a later one without an end was meant so
		want[add("0000000000000310", day(-1), ReasonOnDemand, nil, nil)] = time.Time{}
		h.clk.Set(start.AddDate(0, 0, 1))
		if err := h.svc.dateCutOff(ctx); err != nil {
			t.Fatal(err)
		}
		check("at the next start")
		// The log keeps a year: from a time it does not tell of, nobody knows
		// whether recordings were to stay for ever
		if _, err := db.Exec(ctx, `DELETE FROM audit_log WHERE at < ?`, store.TimeValue(day(-190))); err != nil {
			t.Fatal(err)
		}
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			k, err := readKeepHistory(ctx, tx)
			if err != nil {
				return err
			}
			for _, c := range []struct {
				at     time.Time
				reason string
				rule   string
				want   int
			}{{day(-250), ReasonFlow, "", 0}, {day(-160), ReasonFlow, "", 0}, {day(-100), ReasonRule, "1", 365}, {day(-1), ReasonFlow, "", 30}} {
				if got := k.daysAt(c.at, c.reason, c.rule); got != c.want {
					t.Errorf("after the log lost its start, %v by %s: %d days, want %d", c.at, c.reason, got, c.want)
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		var entries int
		if err := h.db.QueryRow(ctx, `SELECT COUNT(*) FROM audit_log WHERE action = 'recording.dated' AND details LIKE '%"count":6%'`).Scan(&entries); err != nil || entries != 1 {
			t.Errorf("%d audit entries with six recordings (%v)", entries, err)
		}
		// Nothing goes in the first week
		h.clk.Set(start.AddDate(0, 0, 6))
		if n, err := h.svc.RunRetention(ctx, nil); n != 0 || err != nil {
			t.Errorf("the retention deleted %d in the first week, %v", n, err)
		}
	})
}
