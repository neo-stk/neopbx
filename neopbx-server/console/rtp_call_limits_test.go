package console

import (
	"context"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/overview"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store/storetest"
)

// The audio port range and the call limits of trunks and bridges are
// checked against each other (decision P96): a range too small for the
// limits, and a limit past the range, are refused with how many calls the
// range carries; a change that leaves the limit alone is not.
func TestTheAudioPortRangeMustCarryTheCallLimits(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		trunk := func(name string, limit int) map[string]any {
			return map[string]any{"name": name, "template_id": "generic", "transport": "udp", "call_limit": limit,
				"settings": map[string]any{"mode": "address", "host": "192.0.2.10"}}
		}
		// The default range 10082-10999 carries 229 calls
		a := owner.do("POST", "/api/trunks", trunk("Carrier A", 200)).want(t, 201, "a limit the range carries").data()["id"].(string)
		reply := owner.do("POST", "/api/trunks", trunk("Carrier B", 30))
		if reply.status != 400 || reply.code() != "call_limit_past_rtp_range" {
			t.Fatalf("a second limit past the range: %d %s", reply.status, reply.raw)
		}
		owner.do("POST", "/api/trunks", trunk("Carrier B", 29)).want(t, 201, "a second limit that fits")
		owner.do("POST", "/api/trunks", trunk("Carrier C", 0)).want(t, 201, "a trunk without a limit")
		if reply := owner.do("PATCH", "/api/trunks/"+a, map[string]any{"call_limit": 201}); reply.code() != "call_limit_past_rtp_range" {
			t.Errorf("a raised limit past the range: %d %s", reply.status, reply.raw)
		}
		reply = owner.do("PATCH", "/api/settings/network", map[string]any{"rtp_port_end": 10900})
		if reply.status != 400 || reply.code() != "rtp_range_too_small" {
			t.Fatalf("a range too small for 229 calls: %d %s", reply.status, reply.raw)
		}
		owner.do("PATCH", "/api/settings/network", map[string]any{"rtp_port_end": 11999}).want(t, 200, "a larger range")
		owner.do("PATCH", "/api/trunks/"+a, map[string]any{"call_limit": 400}).want(t, 200, "a limit the larger range carries")
	})
}

// A range already too small for the limits is never changed or refused at
// start, and is named under Needs attention; a trunk's change that leaves
// its limit alone still saves (P96).
func TestHomeNamesAnAudioPortRangeTooSmallForTheCallLimits(t *testing.T) {
	db := storetest.Migrated(t)
	ctx := context.Background()
	for k, v := range map[string]string{"rtp.port_start": "10082", "rtp.port_end": "10101"} {
		if err := db.SetConfig(ctx, k, v); err != nil {
			t.Fatal(err)
		}
	}
	s := newServer(t, db, nil)
	owner := s.setup()
	owner.stepUp(ownerPassword)
	h := owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data()
	if row := homeAttentionMap(t, h)[overview.AttentionRTPTooSmall]; row != nil {
		t.Fatalf("a row without call limits: %v", row)
	}
	// A limit set before the rule: the range of 20 ports carries 5 calls
	id := owner.do("POST", "/api/trunks", map[string]any{"name": "Carrier", "template_id": "generic", "transport": "udp",
		"settings": map[string]any{"mode": "address", "host": "192.0.2.10"}}).want(t, 201, "trunk").data()["id"].(string)
	if _, err := db.Exec(ctx, `UPDATE trunks SET call_limit = 30 WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	schema := newSchemaCheck(t)
	h = owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data()
	schema.want(h, "ConsoleHome")
	row := homeAttentionMap(t, h)[overview.AttentionRTPTooSmall]
	details, _ := row["details"].(map[string]any)
	if row == nil || row["href"] != "/admin/settings/network#rtp-group" || details["calls"] != "5" || details["limits"] != "30" {
		t.Fatalf("the row for 5 calls and limits of 30: %v", row)
	}
	owner.do("PATCH", "/api/trunks/"+id, map[string]any{"name": "Carrier (main)"}).want(t, 200, "a change that leaves the limit")
	owner.do("PATCH", "/api/settings/network", map[string]any{"rtp_port_end": 10999}).want(t, 200, "a range that carries the limit")
	if row := homeAttentionMap(t, owner.do("GET", "/api/console/home", nil).want(t, 200, "home after").data())[overview.AttentionRTPTooSmall]; row != nil {
		t.Errorf("the row after the range grew: %v", row)
	}
}

// The Updates page says it too, with both numbers (#1815): an update is
// where an admin looks before a busy day.
func TestTheUpdatesPageNamesAnAudioPortRangeTooSmallForTheCallLimits(t *testing.T) {
	db := storetest.Migrated(t)
	ctx := context.Background()
	for k, v := range map[string]string{"rtp.port_start": "10082", "rtp.port_end": "10101"} {
		if err := db.SetConfig(ctx, k, v); err != nil {
			t.Fatal(err)
		}
	}
	s := newServer(t, db, nil)
	owner := s.setup()
	owner.stepUp(ownerPassword)
	schema := newSchemaCheck(t)
	st := owner.do("GET", "/api/system/updates", nil).want(t, 200, "updates").data()
	schema.want(st, "UpdateStatus")
	if st["audio_ports_short"] != nil {
		t.Fatalf("without call limits: %v", st["audio_ports_short"])
	}
	id := owner.do("POST", "/api/trunks", map[string]any{"name": "Carrier", "template_id": "generic", "transport": "udp",
		"settings": map[string]any{"mode": "address", "host": "192.0.2.10"}}).want(t, 201, "trunk").data()["id"].(string)
	if _, err := db.Exec(ctx, `UPDATE trunks SET call_limit = 30 WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	st = owner.do("GET", "/api/system/updates", nil).want(t, 200, "updates").data()
	schema.want(st, "UpdateStatus")
	short, _ := st["audio_ports_short"].(map[string]any)
	if short == nil || short["calls"] != float64(5) || short["limits"] != float64(30) {
		t.Fatalf("5 calls against limits of 30: %v", st["audio_ports_short"])
	}
}
