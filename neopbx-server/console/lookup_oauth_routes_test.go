package console

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/fakecrm"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/fakeneodesk"
)

// The OAuth 2 sign-in at a lookup provider and what the web caller searches
// (docs/lookup.md), through the whole pipeline, against a fake CRM.

func crmProvider(c *fakecrm.Server) map[string]any {
	return map[string]any{"name": "CRM", "template": "rest_json", "base_url": c.URL + "/api", "auth_kind": "oauth2",
		"secret": fakecrm.ClientSecret, "allowed_networks": []string{"127.0.0.0/8"},
		"oauth": map[string]any{"grant": "authorization_code", "client_id": fakecrm.ClientID, "authorize_url": c.URL + "/authorize",
			"token_url": c.URL + "/token", "scopes": " contacts.read  contacts.write "}}
}

func oauthOf(t *testing.T, c *client, id string) map[string]any {
	t.Helper()
	return c.do("GET", "/api/lookup/providers/"+id, nil).want(t, 200, "provider").data()["oauth"].(map[string]any)
}

func TestAnAdminSignsInAtALookupProviderWithOAuth2(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		crm := fakecrm.Start(fakecrm.Pia)
		defer crm.Close()
		owner.stepUp(ownerPassword)
		created := owner.do("POST", "/api/lookup/providers", crmProvider(crm)).want(t, 201, "create")
		id := created.data()["id"].(string)
		if o := created.data()["oauth"].(map[string]any); o["state"] != "signed_out" || o["scopes"] != "contacts.read contacts.write" || o["client_auth"] != "basic" {
			t.Fatalf("oauth %v", o)
		}
		attention := func() map[string]any {
			return homeAttentionMap(t, owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data())["lookup_sign_in_needed"]
		}
		if it := attention(); it == nil || it["details"].(map[string]any)["name"] != "CRM" {
			t.Errorf("Admin home before the sign-in: %v", it)
		}
		start := func(c *client) (string, url.Values) {
			t.Helper()
			to := c.do("POST", "/api/lookup/providers/"+id+"/sign-in", nil).want(t, 200, "start").data()["authorize_url"].(string)
			q, _ := url.Parse(to)
			if got := q.Query().Get("redirect_uri"); got != "http://example.com/api/lookup/callback" {
				t.Fatalf("redirect address %q", got)
			}
			return "/api/lookup/callback?", browse(t, to).Query()
		}
		callback, q := start(owner)
		outcome := func(a answer) string {
			t.Helper()
			u, _ := url.Parse(a.want(t, 303, "callback").header.Get("Location"))
			if u.Host != "" || u.Path != "/admin/settings/integrations" || u.Fragment != "caller-lookup" || strings.Contains(u.String(), "code-") {
				t.Errorf("back to %s", u)
			}
			return u.Query().Get("lookup_sign_in")
		}
		// Nobody else can finish it: no session, another admin, a second
		// session of the same person
		admin := s.addUser(owner, "ada", main, "user")
		owner.do("PUT", "/api/users/"+admin+"/system-role", map[string]any{"role": "system_admin"}).want(t, 200, "system admin")
		for name, c := range map[string]*client{"no session": s.client("192.0.2.40"), "another admin": s.login("ada", "ada-password", "192.0.2.41"),
			"another session": s.login("olivia", ownerPassword, "192.0.2.42")} {
			if got := outcome(c.do("GET", callback+q.Encode(), nil)); got != "ended" {
				t.Errorf("%s: %q", name, got)
			}
		}
		if n := len(crm.TokenRequests()); n != 0 {
			t.Fatalf("%d codes were sent to the provider", n)
		}
		if got := outcome(owner.do("GET", callback+q.Encode(), nil)); got != "done" {
			t.Fatalf("the sign-in: %q", got)
		}
		if got := outcome(owner.do("GET", callback+q.Encode(), nil)); got != "ended" {
			t.Errorf("the same answer again: %q", got)
		}
		if o := oauthOf(t, owner, id); o["state"] != "signed_in" || o["signed_in_by"] != "olivia" || o["signed_in_at"] == nil {
			t.Errorf("oauth %v", o)
		}
		if it := attention(); it != nil {
			t.Errorf("Admin home after the sign-in: %v", it)
		}
		res := owner.do("POST", "/api/lookup/providers/"+id+"/test", map[string]any{"number": "030 23125702"}).want(t, 200, "test")
		if res.data()["found"] != true {
			t.Fatalf("test %s", res.raw)
		}
		// No answer, audit entry or stored row shows a secret or a token
		for _, path := range []string{"/api/lookup/providers", "/api/lookup/providers/" + id, "/api/audit-log?limit=100"} {
			if raw := string(owner.do("GET", path, nil).want(t, 200, path).raw); strings.Contains(raw, "made-up") {
				t.Errorf("%s shows a secret: %s", path, raw)
			}
		}
		if strings.Contains(string(res.raw), "made-up") {
			t.Error("the test shows a secret")
		}
		var tokens, secret string
		var audited int
		ctx := context.Background()
		if err := db.QueryRow(ctx, `SELECT o.tokens, p.secret FROM lookup_provider_oauth o JOIN lookup_providers p ON p.id = o.provider_id`).Scan(&tokens, &secret); err != nil ||
			tokens == "" || strings.Contains(tokens+secret, "made-up") {
			t.Errorf("stored in clear or not at all: %v", err)
		}
		if err := db.QueryRow(ctx, `SELECT COUNT(*) FROM audit_log WHERE action = 'lookup_provider.signed_in'`).Scan(&audited); err != nil || audited != 1 {
			t.Errorf("audit entries %d %v", audited, err)
		}
		// The provider says no: the sign-in before stays
		callback, q = start(owner)
		q.Set("error", "access_denied")
		if got := outcome(owner.do("GET", callback+q.Encode(), nil)); got != "sign_in_refused" {
			t.Errorf("the provider said no: %q", got)
		}
		if o := oauthOf(t, owner, id); o["state"] != "signed_in" {
			t.Errorf("after a refused sign-in: %v", o)
		}
		// The secret goes to the token address alone
		if a := owner.do("PATCH", "/api/lookup/providers/"+id, map[string]any{"oauth": map[string]any{"token_url": "http://127.0.0.2:9/token"}}); a.status != 400 || a.code() != "lookup_secret_host" {
			t.Errorf("a new token host: %d %s", a.status, a.raw)
		}
		// Nor does what it gets there go to another host without it
		if a := owner.do("PATCH", "/api/lookup/providers/"+id, map[string]any{"base_url": "http://127.0.0.2:9/api"}); a.status != 400 || a.code() != "lookup_secret_host" {
			t.Errorf("a new address: %d %s", a.status, a.raw)
		}
		// A new name keeps the sign-in, another client ends it
		owner.do("PATCH", "/api/lookup/providers/"+id, map[string]any{"name": "Customers"}).want(t, 200, "rename")
		if o := oauthOf(t, owner, id); o["state"] != "signed_in" {
			t.Errorf("a new name ended the sign-in: %v", o)
		}
		owner.do("PATCH", "/api/lookup/providers/"+id, map[string]any{"oauth": map[string]any{"client_id": "other"}}).want(t, 200, "other client")
		if o := oauthOf(t, owner, id); o["state"] != "signed_out" {
			t.Errorf("another client keeps the sign-in: %v", o)
		}
		// Another kind of sign-in takes neither the secret nor the tokens
		p := owner.do("PATCH", "/api/lookup/providers/"+id, map[string]any{"auth_kind": "bearer"}).want(t, 200, "bearer").data()
		if p["oauth"] != nil || p["secret_set"] != false {
			t.Errorf("after the change to a bearer token: %v", p)
		}
		if a := owner.do("POST", "/api/lookup/providers/"+id+"/sign-in", nil); a.status != 409 || a.code() != "lookup_no_sign_in" {
			t.Errorf("sign-in without OAuth 2: %d %s", a.status, a.raw)
		}
	})
}

func TestTheLookupSignInNeedsTheRightAStepUpAndTheConsoleAddress(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		crm := fakecrm.Start(fakecrm.Pia)
		defer crm.Close()
		owner.stepUp(ownerPassword)
		id := owner.do("POST", "/api/lookup/providers", crmProvider(crm)).want(t, 201, "create").data()["id"].(string)
		s.addUser(owner, "mia", main, "manager")
		mia := s.login("mia", "mia-password", "192.0.2.50")
		fresh := s.login("olivia", ownerPassword, "192.0.2.51")
		for _, x := range []struct {
			c            *client
			method, code string
		}{{mia, "POST", "permission_denied"}, {mia, "DELETE", "permission_denied"}, {fresh, "POST", "step_up_required"}, {fresh, "DELETE", "step_up_required"}} {
			if a := x.c.do(x.method, "/api/lookup/providers/"+id+"/sign-in", nil); a.status != 403 || a.code() != x.code {
				t.Errorf("%s: %d %s, want %s", x.method, a.status, a.raw, x.code)
			}
		}
		if a := mia.do("GET", "/api/lookup/redirect-url", nil); a.status != 403 {
			t.Errorf("a manager reads the redirect address: %d", a.status)
		}
		// An admin who lost the right between the two steps gets nothing
		admin := s.addUser(owner, "ada", main, "user")
		owner.do("PUT", "/api/users/"+admin+"/system-role", map[string]any{"role": "system_admin"}).want(t, 200, "system admin")
		ada := s.login("ada", "ada-password", "192.0.2.52")
		ada.stepUp("ada-password")
		back := browse(t, ada.do("POST", "/api/lookup/providers/"+id+"/sign-in", nil).want(t, 200, "start").data()["authorize_url"].(string))
		owner.do("PUT", "/api/users/"+admin+"/system-role", map[string]any{"role": ""}).want(t, 200, "no system role")
		if a := ada.do("GET", back.Path+"?"+back.RawQuery, nil); !strings.Contains(a.header.Get("Location"), "lookup_sign_in=ended") {
			t.Errorf("without the right: %d %s", a.status, a.header.Get("Location"))
		}
		if o := oauthOf(t, owner, id); o["state"] != "signed_out" {
			t.Errorf("signed in all the same: %v", o)
		}
		// With a console address the provider is only ever told that one
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"public_url": "https://pbx.fernhill-it.example"}).want(t, 200, "console address")
		if got := owner.do("GET", "/api/lookup/redirect-url", nil).want(t, 200, "redirect address").data()["redirect_url"]; got != "https://pbx.fernhill-it.example/api/lookup/callback" {
			t.Errorf("redirect address %v", got)
		}
		if a := owner.do("POST", "/api/lookup/providers/"+id+"/sign-in", nil); a.status != 409 || a.code() != "lookup_sign_in_address" || !strings.Contains(a.errText(), "https://pbx.fernhill-it.example ") {
			t.Errorf("at another address: %d %s", a.status, a.raw)
		}
		for name, change := range map[string]map[string]any{
			"lookup_oauth_client_invalid": {"client_id": ""}, "lookup_oauth_url_invalid": {"token_url": "ftp://x"}, "lookup_oauth_scopes_invalid": {"scopes": "a\"b"},
		} {
			if a := owner.do("PATCH", "/api/lookup/providers/"+id, map[string]any{"oauth": change}); a.status != 400 || a.code() != name {
				t.Errorf("%v: %d %s", change, a.status, a.raw)
			}
		}
	})
}

// The web caller offers the providers of the departments whose phonebook a
// person may see, and in multi-company mode those of their own company.
func TestTheSearchOffersOnlyTheProvidersOfOnesDepartments(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s := newServer(t, db, nil)
		owner := s.setup()
		main := defaultDepartment(t, owner)
		other := s.department(owner, "Company B")
		owner.stepUp(ownerPassword)
		owner.do("POST", "/api/roles", map[string]any{"key": "no_book", "name": "No book", "base_role": "receptionist",
			"permissions": []string{"lookup.search"}}).want(t, 201, "role")
		for user, at := range map[string][2]string{"rita": {main, "receptionist"}, "ben": {other, "receptionist"}, "uma": {main, "user"}, "nob": {main, "no_book"}} {
			s.addUser(owner, user, at[0], at[1])
		}
		crm := fakecrm.Start(fakecrm.Pia)
		defer crm.Close()
		nd := fakeneodesk.Start("nd-token", fakeneodesk.People...)
		defer nd.Close()
		add := func(body map[string]any, name string, departments ...string) string {
			body["name"], body["department_ids"] = name, departments
			return owner.do("POST", "/api/lookup/providers", body).want(t, 201, name).data()["id"].(string)
		}
		own := crmProvider(crm)
		own["oauth"].(map[string]any)["grant"] = "client_credentials"
		aID := add(own, "CRM of A", main)
		bID := add(neoDeskProvider(nd.URL), "NeoDesk of B", other)
		add(neoDeskProvider(nd.URL), "Everybody's")
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"multi_company": true}).want(t, 200, "companies")
		offered := func(name, ip string) []any {
			return s.login(name, name+"-password", ip).do("GET", "/api/lookup/search/providers", nil).want(t, 200, name).items()
		}
		a, b := offered("rita", "192.0.2.61"), offered("ben", "192.0.2.62")
		if len(a) != 1 || a[0].(map[string]any)["id"] != aID || a[0].(map[string]any)["can_add_contact"] != true || len(a[0].(map[string]any)) != 4 {
			t.Errorf("company A is offered %v", a)
		}
		if len(b) != 1 || b[0].(map[string]any)["id"] != bID || b[0].(map[string]any)["can_add_contact"] != false {
			t.Errorf("company B is offered %v", b)
		}
		if n := offered("nob", "192.0.2.63"); len(n) != 0 {
			t.Errorf("without the phonebook: %v", n)
		}
		if x := s.login("uma", "uma-password", "192.0.2.64").do("GET", "/api/lookup/search/providers", nil); x.status != 403 {
			t.Errorf("a plain user: %d %s", x.status, x.raw)
		}
		// The search and the new contact want both rights as well
		nob := s.login("nob", "nob-password", "192.0.2.67")
		if got := nob.do("GET", "/api/lookup/search?q=krause", nil).want(t, 200, "search").items(); len(got) != 0 {
			t.Errorf("without the phonebook: found %v", got)
		}
		if x := nob.do("POST", "/api/lookup/providers/"+aID+"/contacts", map[string]any{"number": "030 23125704", "last_name": "Berg"}); x.status != 404 {
			t.Errorf("without the phonebook: %d %s", x.status, x.raw)
		}
		// What B's people search and add never touches A's provider
		ben, rita := s.login("ben", "ben-password", "192.0.2.65"), s.login("rita", "rita-password", "192.0.2.66")
		if got := ben.do("GET", "/api/lookup/search?q=krause", nil).want(t, 200, "search").items(); len(got) != 0 || crm.Lookups() != 0 {
			t.Errorf("company B finds %v", got)
		}
		body := map[string]any{"number": "030 23125703", "first_name": "Olga", "last_name": "Berg"}
		if x := ben.do("POST", "/api/lookup/providers/"+aID+"/contacts", body); x.status != 404 {
			t.Errorf("company B adds a contact at A's provider: %d %s", x.status, x.raw)
		}
		rita.do("POST", "/api/lookup/providers/"+aID+"/contacts", body).want(t, 201, "add a contact")
		if x := rita.do("POST", "/api/lookup/providers/"+aID+"/contacts", map[string]any{"number": "0800 1110111", "last_name": "Help"}); x.status != 400 || x.code() != "lookup_number_invalid" {
			t.Errorf("a help line as a contact: %d %s", x.status, x.raw)
		}
		found := rita.do("GET", "/api/lookup/search?q=berg", nil).want(t, 200, "search").items()
		if len(found) != 1 || found[0].(map[string]any)["numbers"].([]any)[0] != "+493023125703" {
			t.Errorf("found %v", found)
		}
		crm.AnswerTokens(400, `{"error":"invalid_client"}`)
		crm.EndSessions(true)
		if d := rita.do("GET", "/api/lookup/search?q=krause", nil).want(t, 200, "search").data(); d["failed_provider_ids"].([]any)[0] != aID {
			t.Errorf("a provider that fails: %v", d)
		}
	})
}
