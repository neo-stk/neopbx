package main

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/eventlog"
	"github.com/neodeskapp/neopbx/neopbx-server/onsite"
	"github.com/neodeskapp/neopbx/neopbx-server/sbc"
	"github.com/neodeskapp/neopbx/neopbx-server/sites"
)

// ringsFor is how old an emergency call over a site's own line may be for people's
// phones to ring about it. Later they still get the message and the mail.
const ringsFor = 5 * time.Minute

// siteLineCalled writes down an emergency call a site's gateway placed over the
// site's own line while the server was away (#2868): in the call log, in the event
// log with the phone's address and the name it gave, which nobody checked, and for
// the people on site. The gateway tells a call again until this returns nil.
func siteLineCalled(db *store.DB, tell func(onsite.Notice)) func(context.Context, int64, sbc.LineCall) error {
	journal := calling.NewJournal(db)
	var one sync.Mutex // a gateway may tell a call again before the first is written
	return func(ctx context.Context, siteID int64, c sbc.LineCall) error {
		if len(c.ID) > 64 || c.ID == "" || strings.Trim(c.ID, "0123456789abcdef") != "" {
			return nil // no call this server can keep
		}
		one.Lock()
		defer one.Unlock()
		id := fmt.Sprintf("site%d-%s", siteID, c.ID)
		var had int
		if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM calls WHERE id = ?`, id).Scan(&had); err != nil || had > 0 {
			return err
		}
		site, err := sites.Get(ctx, db, siteID)
		if err != nil {
			return err
		}
		now := time.Now()
		// The gateway's clock may be wrong by years: what counts is how long ago
		// each time was as it told the call
		at := func(unix int64) time.Time {
			if unix <= 0 {
				return time.Time{}
			}
			t := time.Unix(unix, 0)
			if c.Now > 0 {
				t = now.Add(-time.Duration(max(c.Now-unix, 0)) * time.Second)
			}
			if t.Before(now) {
				return t
			}
			return now
		}
		rec := engine.CallRecord{ID: id, Direction: engine.DirectionEmergency, Emergency: true, To: engine.Party{Number: c.Number},
			StartedAt: at(c.At), AnsweredAt: at(c.AnsweredAt), EndedAt: at(c.EndedAt), EndedBy: engine.EndedByCaller}
		code := eventlog.CodeSiteEmergencyCall
		switch c.Outcome {
		case sbc.LineAnswered:
			rec.Outcome = engine.OutcomeAnswered
		case sbc.LineCancelled:
			rec.Outcome = engine.OutcomeCancelled
		default:
			rec.Outcome, rec.EndedBy, code = engine.OutcomeTrunksFailed, engine.EndedBySystem, eventlog.CodeSiteEmergencyCallFailed
		}
		if site.DepartmentID != nil {
			rec.DepartmentID = strconv.FormatInt(*site.DepartmentID, 10)
		}
		notice := onsite.Notice{CallID: id, Number: c.Number, Site: site.ID, SiteName: site.Name, Name: c.User, At: rec.StartedAt,
			Quiet: now.Sub(rec.StartedAt) > ringsFor}
		if device, ok := strings.CutPrefix(c.User, "dev-"); ok {
			// The phone may only have said so, but it is all there is
			var ext, dept int64
			var number, name string
			err := db.QueryRow(ctx, `SELECT e.id, e.number, e.name, e.department_id FROM site_devices sd JOIN devices d ON d.id = sd.device_id
				JOIN extensions e ON e.id = d.extension_id WHERE sd.site_id = ? AND CAST(d.id AS TEXT) = ?`, siteID, device).Scan(&ext, &number, &name, &dept)
			switch {
			case err == nil:
				rec.From = engine.Party{ExtensionID: strconv.FormatInt(ext, 10), Extension: number, Name: name, DeviceID: device, Number: number}
				rec.DepartmentID = strconv.FormatInt(dept, 10)
				notice.ExtensionID, notice.Name = rec.From.ExtensionID, ""
				notice.DeviceID, _ = strconv.ParseInt(device, 10, 64)
			case !errors.Is(err, sql.ErrNoRows):
				return err
			}
		}
		if err := journal.Save(ctx, rec); err != nil {
			return err
		}
		if err := journal.Flush(ctx); err != nil {
			return err
		}
		if err := eventlog.Write(ctx, db, code, map[string]string{"site": site.Name, "number": c.Number, "address": c.LANAddress, "user": cmp.Or(c.User, "?")}, rec.StartedAt); err != nil {
			log.Printf("WARN: sites: note the emergency call %s in the event log: %v", id, err)
		}
		if tell != nil {
			tell(notice)
		}
		return nil
	}
}
