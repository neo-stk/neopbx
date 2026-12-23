package console

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/fakecrm"
)

// Whoever sees a website visitor sees the contact the lookup providers of
// the widget's department have for the address they gave (#2842), and nobody
// else does; a provider of another department or company is not asked.
func TestLiveChatAVisitorsAddressFindsTheirContact(t *testing.T) {
	for _, companies := range []bool{false, true} {
		t.Run(map[bool]string{false: "departments", true: "companies"}[companies], func(t *testing.T) {
			eachDB(t, func(t *testing.T, db *store.DB) { visitorsContact(t, db, companies) })
		})
	}
}

func visitorsContact(t *testing.T, db *store.DB, companies bool) {
	lc := newLiveChatWithChat(t, db)
	lc.owner.stepUp(ownerPassword)
	head := defaultDepartment(t, lc.owner)
	sales := lc.department(lc.owner, "Sales")
	if companies {
		lc.owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true}).want(t, 200, "companies")
	}
	crm := fakecrm.Start(fakecrm.Pia)
	defer crm.Close()
	provider := crmProvider(crm)
	provider["department_ids"] = []string{sales}
	provider["oauth"].(map[string]any)["grant"] = "client_credentials"
	id := lc.owner.do("POST", "/api/lookup/providers", provider).want(t, 201, "provider").data()["id"].(string)

	benID := lc.addUser(lc.owner, "ben", head, "user")
	lc.addUser(lc.owner, "ulf", sales, "user")
	ext := lc.owner.do("POST", "/api/extensions", map[string]any{"number": "205", "name": "Ben", "department_id": head, "account_id": benID}).
		want(t, 201, "ben's extension").data()["id"].(string)
	ben, ulf := lc.login("ben", "ben-password", "192.0.2.181"), lc.login("ulf", "ulf-password", "192.0.2.182")
	_, key := lc.widget(t, map[string]any{"destination": map[string]any{"kind": "extension", "id": ext}, "prechat": map[string]any{
		"name": "optional", "email": "optional", "phone": "off"}})
	chat := func(ip, email string) string {
		t.Helper()
		lc.session(t, lc.visitor(ip), key, map[string]any{"name": "Pia", "email": email, "text": "Hello"})
		return ben.do("GET", "/api/chat/conversations?show=mine", nil).want(t, 200, "ben's chats").items()[0].(map[string]any)["id"].(string)
	}
	contact := func(conversation string) any {
		t.Helper()
		return ben.do("GET", "/api/live-chat/conversations/"+conversation+"/contact", nil).want(t, 200, "contact").data()["contact"]
	}
	known := chat("198.51.100.40", fakecrm.Pia.Email)
	if c := contact(known); c != nil || crm.Lookups() != 0 {
		t.Fatalf("a provider of Sales is asked for the head office: %v, %d requests", c, crm.Lookups())
	}
	lc.owner.do("PATCH", "/api/lookup/providers/"+id, map[string]any{"department_ids": []string{head}}).want(t, 200, "into the head office")
	c, _ := contact(known).(map[string]any)
	if c == nil || c["name"] != fakecrm.Pia.FirstName+" "+fakecrm.Pia.LastName || c["provider_name"] != "CRM" {
		t.Fatalf("contact %v", c)
	}
	if a := ulf.do("GET", "/api/live-chat/conversations/"+known+"/contact", nil); a.status != 404 {
		t.Errorf("another department reads the visitor's contact: %d %s", a.status, a.raw)
	}
	asked := crm.Lookups()
	if c := contact(chat("198.51.100.41", "")); c != nil || crm.Lookups() != asked {
		t.Errorf("a visitor without an address: %v, %d requests", c, crm.Lookups()-asked)
	}
	test := func(body map[string]any) answer {
		return lc.owner.do("POST", "/api/lookup/providers/"+id+"/test", body)
	}
	if got := test(map[string]any{"email": fakecrm.Pia.Email}).want(t, 200, "test").data(); got["found"] != true || got["email"] != fakecrm.Pia.Email || got["number"] != "" {
		t.Errorf("the test with an address: %v", got)
	}
	if a := test(map[string]any{"email": "nobody"}); a.status != 400 || a.code() != "email_invalid" {
		t.Errorf("a test with no address: %d %s", a.status, a.raw)
	}
}
