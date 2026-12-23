package console

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/failover"
	"github.com/neodeskapp/neopbx/neopbx-server/metrics"
)

// While a standby cannot fetch or check the active server's backup, its Admin
// home and its metrics say so, until a sync works again (#2815).
func TestAStandbySaysThatItsSyncFails(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServerWith(t, db, nil, func(o *Options) { o.Metrics = metrics.New(metrics.Settings{}) })
		owner := s.setup()
		owner.stepUp(ownerPassword)
		says := func(what, reason, metric string) {
			t.Helper()
			item := homeAttentionMap(t, owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data())["standby_sync_failed"]
			if reason == "" && item != nil || reason != "" && (item == nil || item["details"].(map[string]any)["error"] != reason) {
				t.Errorf("%s: Admin home says %v, want %q", what, item, reason)
			}
			var buf strings.Builder
			if err := s.srv.Deps().Metrics.WritePrometheus(&buf); err != nil || !strings.Contains(buf.String(), "\nneopbx_standby_sync_ok "+metric+"\n") {
				t.Errorf("%s: the metrics lack neopbx_standby_sync_ok %s, %v", what, metric, err)
			}
		}
		says("an active server", "", "NaN")
		tgt := owner.do("POST", "/api/backup-targets", map[string]any{"name": "Shared", "kind": "folder", "path": filepath.Join(t.TempDir(), "shared")}).
			want(t, 201, "target").data()
		body := map[string]any{"role": "standby", "active_url": "https://pbx.fernhill-it.example", "target_id": tgt["id"]}
		owner.do("PUT", "/api/system/standby", body).want(t, 200, "save")
		says("before the first sync", "", "NaN")
		owner.do("POST", "/api/system/standby/sync", nil).want(t, 409, "a sync without a backup")
		says("after a sync that failed", "the target has no backup of the active server", "0")
		raw, err := json.Marshal(failover.State{SyncTried: time.Now()})
		if err == nil {
			err = store.PutConfig(t.Context(), db, failover.StateKey, string(raw), time.Now())
		}
		if err != nil {
			t.Fatal(err)
		}
		says("after a sync that worked", "", "1")
	})
}
