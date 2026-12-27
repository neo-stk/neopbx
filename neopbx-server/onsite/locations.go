package onsite

import (
	"context"
	"database/sql"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// Locations are the locations emergency calls go out with, by device, kept in
// memory: an emergency call waits for no database. What was last read stays
// while the database does not answer.
type Locations struct {
	DB   *store.DB
	now  atomic.Pointer[map[string]string]
	kick chan struct{}
}

// locationsEvery is how often the locations are read again without a change
// made here: another server of a pair may have made one.
const locationsEvery = time.Minute

func NewLocations(db *store.DB) *Locations {
	return &Locations{DB: db, kick: make(chan struct{}, 1)}
}

// Of is the location of a device as Asterisk takes it
// (Location.CivicAddress), "" for none. It never waits.
func (l *Locations) Of(deviceID string) string {
	if m := l.now.Load(); m != nil {
		return (*m)[deviceID]
	}
	return ""
}

// Changed has the locations read again soon.
func (l *Locations) Changed() {
	select {
	case l.kick <- struct{}{}:
	default:
	}
}

// Read reads the locations now.
func (l *Locations) Read(ctx context.Context) error {
	places, err := Read(ctx, l.DB)
	if err != nil {
		return err
	}
	rows, err := l.DB.Query(ctx, `SELECT d.id, d.kind, sd.site_id FROM devices d LEFT JOIN site_devices sd ON sd.device_id = d.id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id int64
		var kind string
		var site sql.NullInt64
		if err := rows.Scan(&id, &kind, &site); err != nil {
			return err
		}
		if a := places.Where(id, site.Int64, roams(kind)).CivicAddress(); a != "" {
			out[strconv.FormatInt(id, 10)] = a
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	l.now.Store(&out)
	return nil
}

// KeepCurrent keeps the locations current until ctx ends; the server runs it as
// a job.
func (l *Locations) KeepCurrent(ctx context.Context) {
	t := time.NewTicker(locationsEvery)
	defer t.Stop()
	for failed := false; ; {
		if err := l.Read(ctx); err != nil && ctx.Err() == nil {
			if !failed {
				logging.Logf("onsite", "WARN: the locations of the phones could not be read; emergency calls go out with the last known ones: %v", err)
			}
			failed = true
		} else {
			failed = false
		}
		select {
		case <-ctx.Done():
			return
		case <-l.kick:
		case <-t.C:
		}
	}
}

// roams reports whether a device goes where its person goes: an app or a
// browser.
func roams(kind string) bool { return kind == calling.DeviceApp || kind == calling.DeviceWeb }
