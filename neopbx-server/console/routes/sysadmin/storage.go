package sysadmin

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/routeutil"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/storage"
)

// StorageReport is GET /api/system/storage.
type StorageReport struct {
	MeasuredAt httpx.Time         `json:"measured_at"`
	Disks      []storage.Disk     `json:"disks"`
	Areas      []StorageArea      `json:"areas"`
	Thresholds storage.Thresholds `json:"thresholds"`
}

// StorageArea is one kind of data with its retention and where that is
// set.
type StorageArea struct {
	Key       string `json:"key"`
	SizeBytes int64  `json:"size_bytes"`
	Rows      int64  `json:"rows"`
	// RetentionDays is null for an area without a retention, 0 when it
	// keeps everything; RetentionCount is the backups' count, null else.
	RetentionDays  *int `json:"retention_days"`
	RetentionCount *int `json:"retention_count"`
	// SettingsPath is the console page that sets the retention, "" for
	// none.
	SettingsPath string `json:"settings_path"`
}

// areaSettings are the console pages of the areas' retention settings.
var areaSettings = map[string]string{
	"recordings":   "/admin/settings/recording#recording-retention",
	"voicemail":    "/admin/incoming-calls/voicemail",
	"fax":          "/admin/settings/mail#fax-retention-days",
	"chat_files":   "/admin/messaging",
	"backups":      "/admin/settings/backup",
	"prompts":      "/admin/incoming-calls/announcements",
	"call_journal": "/admin/settings/server#calling-retention",
	"event_log":    "/admin/settings/logs#logs-more",
}

func (h *handlers) storageAnswer(ctx context.Context, r storage.Report) StorageReport {
	out := StorageReport{MeasuredAt: httpx.TimeOf(r.MeasuredAt), Disks: r.Disks, Thresholds: storage.ReadThresholds(ctx, h.d.Store)}
	if out.Disks == nil {
		out.Disks = []storage.Disk{}
	}
	for _, u := range r.Areas {
		a := StorageArea{Key: u.Key, SizeBytes: u.SizeBytes, Rows: u.Rows, SettingsPath: areaSettings[u.Key]}
		if u.Retention != nil {
			days := u.Retention.Days
			a.RetentionDays = &days
			if u.Key == "backups" {
				n := u.Retention.Count
				a.RetentionCount = &n
			}
		}
		out.Areas = append(out.Areas, a)
	}
	return out
}

func (h *handlers) getStorage(w http.ResponseWriter, r *http.Request) {
	last := h.storage.Last()
	if last == nil {
		rep, err := h.storage.MeasureNow(r.Context())
		if err != nil {
			routeutil.Internal(w, r, "storage", err)
			return
		}
		last = &rep
	} else {
		h.storage.CheckDisks(r.Context())
		last = h.storage.Last()
	}
	kit.OK(w, r, h.storageAnswer(r.Context(), *last))
}

func (h *handlers) measureStorage(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	rep, err := h.storage.MeasureNow(ctx)
	if err != nil {
		routeutil.Internal(w, r, "storage", err)
		return
	}
	kit.OK(w, r, h.storageAnswer(r.Context(), rep))
}

func (h *handlers) getStorageSettings(w http.ResponseWriter, r *http.Request) {
	kit.OK(w, r, storage.ReadThresholds(r.Context(), h.d.Store))
}

func (h *handlers) saveStorageSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Low  *int `json:"low_free_percent"`
		Full *int `json:"full_free_percent"`
	}
	if !kit.Bind(w, r, &in) {
		return
	}
	ctx := r.Context()
	t := storage.ReadThresholds(ctx, h.d.Store)
	if in.Low != nil {
		t.LowFreePercent = *in.Low
	}
	if in.Full != nil {
		t.FullFreePercent = *in.Full
	}
	if t.Check() != nil {
		routeutil.Fail(w, r, http.StatusBadRequest, "api_errors.storage_thresholds_invalid", "storage_thresholds_invalid")
		return
	}
	err := h.d.Store.InTx(ctx, func(tx *store.Tx) error {
		if err := setConfig(ctx, tx, storage.KeyLowFreePercent, strconv.Itoa(t.LowFreePercent)); err != nil {
			return err
		}
		if err := setConfig(ctx, tx, storage.KeyFullFreePercent, strconv.Itoa(t.FullFreePercent)); err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, authn.Actor(r), auditlog.Entry{Action: "settings.storage_changed", TargetType: "settings",
			Details: map[string]any{"low_free_percent": t.LowFreePercent, "full_free_percent": t.FullFreePercent}})
	})
	if err != nil {
		routeutil.Internal(w, r, "storage settings", err)
		return
	}
	h.storage.CheckDisks(ctx)
	kit.OK(w, r, t)
}
