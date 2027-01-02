package console

import (
	"strings"
	"testing"

	"github.com/neo-stk/neopbx/neopbx-server/console/store"
	"github.com/neo-stk/neopbx/neopbx-server/provisioning"
)

// TestAnOldT46GIsToldWhichFirmwareItNeeds: a T46G whose firmware is older
// than the one that fetches without DHE ciphers gets refused over plain
// HTTP, and the phone's answer names the firmware it needs; once it
// fetches with that firmware, the answer names none.
func TestAnOldT46GIsToldWhichFirmwareItNeeds(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, phones := phoneServer(t, db)
		owner := s.setup()
		head := defaultDepartment(t, owner)
		phones.AddDevice(provisioning.Device{ID: "46", DepartmentID: deptID(t, head), Username: "dev-46", Password: "sip-pass-46",
			Name: "Anna Fischer", Extension: "201", Enabled: true})
		owner.stepUp(ownerPassword)
		model := owner.do("GET", "/api/provisioning/models/yealink-t46g", nil).want(t, 200, "the T46G").data()
		if model["min_firmware"] != "28.83.0.136" || model["files"].([]any)[0] != "y000000000028.cfg" {
			t.Fatalf("the T46G in the catalog: %v", model)
		}
		if m := owner.do("GET", "/api/provisioning/models/yealink-t54w", nil).want(t, 200, "the T54W").data(); m["min_firmware"] != nil {
			t.Errorf("the T54W has a minimum: %v", m)
		}
		id := owner.do("POST", "/api/phones", map[string]any{"mac": "00:15:65:aa:bb:46", "model": "yealink-t46g", "device_id": "46"}).
			want(t, 201, "create").data()["id"].(string)
		if got := owner.do("GET", "/api/phones/"+id, nil).want(t, 200, "phone").data(); got["firmware_needed"] != nil {
			t.Errorf("a phone that never fetched: %v", got["firmware_needed"])
		}
		owner.do("PATCH", "/api/provisioning/settings", map[string]any{"base_url": "https://pbx.example/"}).want(t, 200, "settings")
		url := owner.do("GET", "/api/phones/"+id+"/provisioning", nil).want(t, 200, "provisioning").data()["url"].(string)
		path := strings.TrimPrefix(url, "https://pbx.example")

		// Firmware 28.83.0.120 offers only DHE suites over TLS, so it gets
		// nowhere over HTTPS; over plain HTTP it is refused and logged
		phone := s.client("198.51.100.46")
		phone.headers["User-Agent"] = "Yealink SIP-T46G 28.83.0.120 00:15:65:aa:bb:46"
		if got := phone.send("GET", path+"y000000000028.cfg", nil, ""); got.status != 404 {
			t.Fatalf("over plain HTTP: %d", got.status)
		}
		got := owner.do("GET", "/api/phones/"+id, nil).want(t, 200, "phone").data()
		if got["firmware_needed"] != "28.83.0.136" {
			t.Errorf("firmware_needed after an old phone asked: %v", got["firmware_needed"])
		}
		if list := owner.do("GET", "/api/phones", nil).want(t, 200, "list").items(); list[0].(map[string]any)["firmware_needed"] != nil {
			t.Errorf("a list item names the firmware: %v", list[0])
		}

		// Updated, it fetches over HTTPS and is told nothing
		phone.https = true
		phone.headers["User-Agent"] = "Yealink SIP-T46G 28.83.0.136 00:15:65:aa:bb:46"
		file := phone.send("GET", path+"001565aabb46.cfg", nil, "")
		if file.status != 200 || !strings.Contains(string(file.raw), "account.1.password = sip-pass-46") {
			t.Fatalf("the T46G's file: %d %s", file.status, file.raw)
		}
		common := phone.send("GET", path+"y000000000028.cfg", nil, "")
		if common.status != 200 || !strings.Contains(string(common.raw), "static.lang.gui") {
			t.Errorf("the T46G's common file: %d %s", common.status, common.raw)
		}
		if got := owner.do("GET", "/api/phones/"+id, nil).want(t, 200, "phone").data(); got["firmware_needed"] != nil {
			t.Errorf("an updated phone: %v", got["firmware_needed"])
		}
	})
}

// TestTheWholeCatalogueComesInOnePage: the console's pages load the
// catalogue at their start with one request, so a page of models holds
// more than every vendor's models together.
func TestTheWholeCatalogueComesInOnePage(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, _ := phoneServer(t, db)
		owner := s.setup()
		page := owner.do("GET", "/api/provisioning/models?limit=1000", nil).want(t, 200, "models").data()
		if total := page["total"].(float64); total <= 200 || float64(len(page["items"].([]any))) != total {
			t.Errorf("one page of 1000 holds %d of %v models", len(page["items"].([]any)), total)
		}
	})
}
