package provisioning

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/hotdesk"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
	link "github.com/neodeskapp/neopbx/neopbx-server/pbx"
	prov "github.com/neodeskapp/neopbx/neopbx-server/provisioning"
)

// The pace of telling shared phones. A phone that changed hands is told at
// once, one that logged itself in once its call to the dial code is over,
// and again every minute until it fetched its files: it may have been off,
// or the server.
const (
	sharedEvery     = time.Minute
	sharedAfterCall = 6 * time.Second
	// sharedTries is how many NOTIFYs one change gets. A phone that takes
	// them and never fetches is not asked for ever.
	sharedTries = 10
)

// told is how often a phone was told of the change made at.
type told struct {
	at    time.Time
	tries int
}

// runSharedPhones tells a shared phone to fetch its files when a person logs
// in or out at it, so their keys and name come and go with them (#454). No
// window opens for it, as for keys (keysChanged): whoever logs in may not
// open one.
func (h *handlers) runSharedPhones(ctx context.Context) {
	if h.d.Bus == nil || h.d.Store == nil {
		return
	}
	sub := h.d.Bus.SubscribeBuffered(hotdesk.EventChanged, 256)
	defer h.d.Bus.Unsubscribe(sub)
	tick := time.NewTicker(sharedEvery)
	defer tick.Stop()
	later := make(chan int64, 256)
	seen := map[int64]told{}
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			h.tellShared(ctx, seen, 0)
		case device := <-later:
			h.tellShared(ctx, seen, device)
		case ev := <-sub.Ch:
			data := ev.Data
			device, err := strconv.ParseInt(data["device_id"], 10, 64)
			if err != nil {
				continue
			}
			if data["by"] != "phone" {
				h.tellShared(ctx, seen, device)
				continue
			}
			time.AfterFunc(sharedAfterCall, func() {
				select {
				case later <- device:
				case <-ctx.Done():
				}
			})
		}
	}
}

// tellShared tells the phone of a device that changed hands, or with 0
// every shared phone whose last fetched file is older than its last login
// or logout.
func (h *handlers) tellShared(ctx context.Context, seen map[int64]told, device int64) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	// A shared handset's phone is its base
	query, args := `SELECT x.phone_id, h.updated_at FROM hotdesk_devices h
		JOIN (SELECT id AS phone_id, device_id FROM phones UNION ALL SELECT phone_id, device_id FROM phone_handsets) x ON x.device_id = h.device_id
		JOIN phones p ON p.id = x.phone_id WHERE p.last_fetch_at < h.updated_at`, []any{}
	if device != 0 {
		// The row is gone when the phone is not shared anymore
		query, args = `SELECT x.phone_id, h.updated_at FROM (SELECT id AS phone_id, device_id FROM phones
			UNION ALL SELECT phone_id, device_id FROM phone_handsets) x LEFT JOIN hotdesk_devices h ON h.device_id = x.device_id
			WHERE x.device_id = ?`, []any{device}
	}
	rows, err := h.d.Store.Query(ctx, query, args...)
	if err != nil {
		logging.Logf("provisioning", "WARN: the shared phones with an old file: %v", err)
		return
	}
	due := map[int64]time.Time{}
	for rows.Next() {
		var id int64
		var at *httpx.Time
		if err := rows.Scan(&id, &at); err != nil {
			break
		}
		due[id] = time.Time{}
		if at != nil {
			due[id] = at.Time
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		logging.Logf("provisioning", "WARN: the shared phones with an old file: %v", err)
		return
	}
	if device == 0 {
		for id := range seen {
			if _, ok := due[id]; !ok {
				delete(seen, id)
			}
		}
	}
	for id, at := range due {
		t := seen[id]
		if !t.at.Equal(at) || device != 0 {
			t = told{at: at}
		}
		if t.tries >= sharedTries {
			continue
		}
		ph, err := h.svc.Store.Phone(ctx, strconv.FormatInt(id, 10))
		if err != nil {
			continue
		}
		switch err := h.svc.Resync(ctx, ph, false); {
		case err == nil:
			t.tries++
		case errors.Is(err, link.ErrNoContact), errors.Is(err, link.ErrNotRunning), errors.Is(err, prov.ErrNoNotifier):
			// It is off: told again in a minute, for as long as it takes
			continue
		default:
			t.tries = sharedTries
			logging.Logf("provisioning", "WARN: phone %d is not told who is logged in at it: %v", id, err)
		}
		seen[id] = t
		if t.tries != 1 {
			continue
		}
		if err := auditlog.Write(ctx, h.d.Store, auditlog.Actor{Via: auditlog.ViaSystem}, auditlog.Entry{Action: "phone.resynced", TargetType: "phone",
			TargetID: ph.ID, DepartmentID: ph.DepartmentID, Details: named(ph, map[string]any{"mac": prov.FormatMAC(ph.MAC), "reason": "hotdesk_changed"})}); err != nil {
			logging.Logf("provisioning", "ERROR: %v", err)
		}
	}
}

// doorChanged tells the phones on a door station's devices to fetch their
// files, which hold the code on some models (kit.Deps.DoorChanged). It opens
// no window: the address a station is registered from may be anyone's who has
// its login.
func (h *handlers) doorChanged(r *http.Request, extension int64) {
	rows, err := h.d.Store.Query(r.Context(), `SELECT p.id FROM phones p JOIN devices d ON d.id = p.device_id WHERE d.extension_id = ? ORDER BY p.id`, extension)
	if err != nil {
		logging.Logf("provisioning", "WARN: extension %d: its station is not told of its door: %v", extension, err)
		return
	}
	var phones []string
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			phones = append(phones, strconv.FormatInt(id, 10))
		}
	}
	rows.Close()
	for _, id := range phones {
		ph, err := h.svc.Store.Phone(r.Context(), id)
		if err != nil {
			continue
		}
		code := untold(ph, h.svc.Resync(r.Context(), ph, false))
		h.audit(r, "phone.resynced", ph, map[string]any{"mac": prov.FormatMAC(ph.MAC), "reason": "door_changed", "resync": resyncResult(code)})
	}
}
