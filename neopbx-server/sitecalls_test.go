package main

import (
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
	"github.com/neodeskapp/neopbx/neopbx-server/onsite"
	"github.com/neodeskapp/neopbx/neopbx-server/reports"
	"github.com/neodeskapp/neopbx/neopbx-server/sbc"
	"github.com/neodeskapp/neopbx/neopbx-server/sites"
)

// A call a site's gateway placed itself is in the call log and the event log once,
// however often the gateway tells it, and the people on site hear of it: from one of
// the site's phones by its name, from any other with the site alone. Phones ring for
// a fresh one only (#2868).
func TestACallOverASitesOwnLineIsWrittenDownOnce(t *testing.T) {
	storetest.EachMigrated(t, func(t *testing.T, db *store.DB) {
		ctx := t.Context()
		calls, err := calling.New(db, "test-only-secret-of-the-server-000")
		if err != nil {
			t.Fatal(err)
		}
		dept, err := access.DefaultDepartment(ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		var site, device int64
		if err := db.InTx(ctx, func(tx *store.Tx) error {
			if site, err = sites.Create(ctx, tx, sites.Site{Name: "Hamburg", Enabled: true}); err != nil {
				return err
			}
			ext, err := calls.CreateExtension(ctx, tx, calling.Extension{Number: "201", Name: "Front desk", DepartmentID: dept, Enabled: true})
			if err != nil {
				return err
			}
			if device, _, err = calls.CreateDevice(ctx, tx, calling.Device{ExtensionID: ext, Name: "Desk", Kind: calling.DeviceDeskPhone, Enabled: true}); err != nil {
				return err
			}
			s, err := sites.Get(ctx, tx, site)
			if err != nil {
				return err
			}
			_, _, err = sites.SetDevices(ctx, tx, s, []int64{device})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		var told []onsite.Notice
		called := siteLineCalled(db, func(n onsite.Notice) { told = append(told, n) })
		now := time.Now()
		fresh := sbc.LineCall{ID: "aa11", LANAddress: "192.168.1.20", User: "dev-" + strconv.FormatInt(device, 10), Number: "112",
			Outcome: sbc.LineAnswered, At: now.Add(-time.Minute).Unix(), AnsweredAt: now.Add(-50 * time.Second).Unix(), EndedAt: now.Add(-10 * time.Second).Unix()}
		old := sbc.LineCall{ID: "bb22", LANAddress: "192.168.1.66", User: "' OR 1=1", Number: "110", Outcome: sbc.LineFailed, Status: 503,
			At: now.Add(-time.Hour).Unix(), EndedAt: now.Add(-59 * time.Minute).Unix()}
		for _, c := range []sbc.LineCall{fresh, fresh, old, fresh, {ID: "../x", Number: "112"}} {
			if err := called(ctx, site, c); err != nil {
				t.Fatal(err)
			}
		}
		type row struct {
			direction, number, outcome, ext string
			emergency                       int
		}
		read := func(id string) (r row) {
			t.Helper()
			if err := db.QueryRow(ctx, `SELECT direction, to_number, outcome, from_number, emergency FROM calls WHERE id = ?`,
				"site"+strconv.FormatInt(site, 10)+"-"+id).Scan(&r.direction, &r.number, &r.outcome, &r.ext, &r.emergency); err != nil {
				t.Fatal(err)
			}
			return r
		}
		if r := read("aa11"); r != (row{"emergency", "112", "answered", "201", 1}) {
			t.Errorf("the call log says %+v", r)
		}
		if r := read("bb22"); r != (row{"emergency", "110", "trunks_failed", "", 1}) {
			t.Errorf("the call log says %+v", r)
		}
		def, _ := reports.Get("calls_by_direction")
		day := time.Date(now.UTC().Year(), now.UTC().Month(), now.UTC().Day(), 0, 0, 0, 0, time.UTC)
		res, err := reports.Run(ctx, db, def, reports.Params{
			FromDay: day.AddDate(0, 0, -1), ToDay: day, Location: time.UTC,
		}, access.Scope{All: true}, 10, 0, now.Add(time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		counts := map[string]int64{}
		for _, r := range res.Rows {
			counts[r["direction"].(string)] = r["calls"].(int64)
		}
		if counts["emergency"] != 2 || counts["outbound"] != 0 {
			t.Errorf("calls_by_direction says %+v", counts)
		}
		var n int
		var details string
		if err := db.QueryRow(ctx, `SELECT COUNT(*), MAX(details) FROM event_log WHERE code LIKE 'site.emergency_call%'`).Scan(&n, &details); err != nil || n != 2 || !strings.Contains(details, "192.168.1.") {
			t.Errorf("%d events, %s, %v", n, details, err)
		}
		// Told many times at once it is still one call, and one word to the people
		var all sync.WaitGroup
		many := sbc.LineCall{ID: "cc33", Number: "112", Outcome: sbc.LineAnswered, At: now.Add(-time.Minute).Unix(), EndedAt: now.Unix()}
		for range 8 {
			all.Go(func() {
				if err := called(ctx, site, many); err != nil {
					t.Error(err)
				}
			})
		}
		all.Wait()
		if len(told) != 3 {
			t.Fatalf("the people on site are told %d times", len(told)-2)
		}
		told = told[:2]
		// A gateway whose clock begins in 1970 says how long ago the call was
		if err := called(ctx, site, sbc.LineCall{ID: "dd44", Number: "112", Outcome: sbc.LineAnswered, Now: 1000, At: 910, AnsweredAt: 915, EndedAt: 940}); err != nil {
			t.Fatal(err)
		}
		var began, ended string
		if err := db.QueryRow(ctx, `SELECT started_at, ended_at FROM calls WHERE id LIKE '%-dd44'`).Scan(&began, &ended); err != nil {
			t.Fatal(err)
		}
		for text, ago := range map[string]time.Duration{began: 90 * time.Second, ended: time.Minute} {
			if at, err := time.Parse(time.RFC3339, text); err != nil || time.Since(at)-ago < -2*time.Second || time.Since(at)-ago > 10*time.Second {
				t.Errorf("a time %s ago is written down as %s, %v", ago, text, err)
			}
		}
		told = told[:2]
		if len(told) != 2 || told[0].DeviceID != device || told[0].Quiet || told[0].Site != site || told[1].DeviceID != 0 || !told[1].Quiet || told[1].SiteName != "Hamburg" {
			t.Errorf("the people on site are told %+v", told)
		}
	})
}
