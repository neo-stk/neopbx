package console

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// The mail server, the console address, the certificate's host name, a
// provider's addresses and the directory's connection change with an owner only.
// A system admin still reads them, tests the saved ones and changes the rest.
func TestOnlyAnOwnerChangesWhereSignInsGo(t *testing.T) {
	eachDB(t, func(t *testing.T, db *store.DB) {
		s, relay := mailServer(t, db)
		owner := s.setup()
		owner.stepUp(ownerPassword)
		configureMail(t, owner, relay)
		d, p := fakeDirectory(t), idp(t, s)
		owner.do("PATCH", "/api/settings/ldap", directorySettings(t, owner, d, nil)).want(t, 200, "directory")
		id := addProvider(t, owner, p, nil)
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"public_url": "https://pbx.fernhill-it.example"}).want(t, 200, "console address")
		ada := s.addUser(owner, "ada", defaultDepartment(t, owner), "user")
		owner.do("PUT", "/api/users/"+ada+"/system-role", map[string]any{"role": "system_admin"}).want(t, 200, "system admin")
		c := s.login("ada", "ada-password", "192.0.2.211")
		c.stepUp("ada-password")

		mail := func() map[string]any {
			t.Helper()
			v := c.do("GET", "/api/settings/mail", nil).want(t, 200, "mail settings").data()
			return map[string]any{"host": v["host"], "port": v["port"], "security": v["security"], "username": v["username"],
				"from_address": v["from_address"], "from_name": v["from_name"]}
		}
		with := func(in map[string]any, name string, v any) map[string]any { in[name] = v; return in }
		provider := "/api/settings/oidc/providers/" + id
		discover := map[string]any{"issuer_url": p.URL, "allowed_networks": []string{"127.0.0.1"}}
		for _, x := range []struct {
			what, method, path string
			body               map[string]any
		}{
			{"mail host", "PUT", "/api/settings/mail", with(mail(), "host", "mail.elsewhere.example")},
			{"mail port", "PUT", "/api/settings/mail", with(mail(), "port", 2526)},
			{"mail password", "PUT", "/api/settings/mail", with(mail(), "password", "another-one")},
			{"no mail server", "PUT", "/api/settings/mail", with(mail(), "host", "")},
			{"console address", "PATCH", "/api/settings/accounts", map[string]any{"public_url": "https://elsewhere.example"}},
			{"no console address", "PATCH", "/api/settings/accounts", map[string]any{"public_url": ""}},
			{"host name", "PATCH", "/api/certificates/settings", map[string]any{"public_host": "elsewhere.example"}},
			{"new provider", "POST", "/api/settings/oidc/providers", map[string]any{"name": "Other", "issuer_url": p.URL, "client_id": "x"}},
			{"issuer", "PATCH", provider, map[string]any{"issuer_url": "https://elsewhere.example", "client_secret": "x"}},
			{"token address", "PATCH", provider, map[string]any{"token_url": "https://elsewhere.example/token", "client_secret": "x"}},
			{"sign-in address", "PATCH", provider, map[string]any{"authorization_url": "https://elsewhere.example/authorize"}},
			{"keys", "PATCH", provider, map[string]any{"jwks_url": "https://elsewhere.example/keys"}},
			{"discovery elsewhere", "POST", "/api/settings/oidc/discover", map[string]any{"issuer_url": "https://elsewhere.example"}},
			{"directory host", "PATCH", "/api/settings/ldap", map[string]any{"host": "elsewhere.example", "bind_password": "x"}},
			{"directory password", "PATCH", "/api/settings/ldap", map[string]any{"bind_password": "x"}},
			{"directory filter", "PATCH", "/api/settings/ldap", map[string]any{"user_filter": "(cn={username})"}},
			{"entry id", "PATCH", "/api/settings/ldap", map[string]any{"attr_entry_id": "description"}},
			{"directory test elsewhere", "POST", "/api/settings/ldap/test", map[string]any{"host": "elsewhere.example", "bind_password": "x"}},
		} {
			if a := c.do(x.method, x.path, x.body); a.status != 403 || a.code() != "owner_only_setting" {
				t.Errorf("%s: %d %s", x.what, a.status, a.raw)
			}
		}

		c.do("PUT", "/api/settings/mail", with(mail(), "from_name", "Fernhill phones")).want(t, 200, "the sender's name")
		c.do("POST", "/api/settings/mail/test", map[string]any{"to": "ada@fernhill-it.example"}).want(t, 200, "test mail")
		c.do("PATCH", "/api/settings/accounts", map[string]any{"public_url": "https://pbx.fernhill-it.example", "sessions_per_account": 7}).want(t, 200, "the same address and another setting")
		c.do("PATCH", "/api/certificates/settings", map[string]any{"warn_days": 9}).want(t, 200, "another certificate setting")
		c.do("PATCH", provider, map[string]any{"name": "Fernhill SSO", "issuer_url": p.URL}).want(t, 200, "the provider's name")
		c.do("POST", "/api/settings/oidc/discover", discover).want(t, 200, "discovery of the saved provider")
		c.do("PATCH", "/api/settings/ldap", map[string]any{"host": "127.0.0.1", "auto_create": false}).want(t, 200, "another directory setting")
		c.do("POST", "/api/settings/ldap/test", map[string]any{"username": "lea"}).want(t, 200, "test of the saved directory")

		// How groups are read is an owner's too once a group gives a system role
		rules := []map[string]any{{"group": "it", "role": "system_admin"}}
		claim, search := map[string]any{"claim_groups": "teams"}, map[string]any{"group_filter": "(uniqueMember={dn})"}
		base, name := map[string]any{"group_base_dn": "ou=teams,dc=fernhill,dc=test"}, map[string]any{"attr_group_name": "description"}
		c.do("PATCH", provider, claim).want(t, 200, "the groups claim without such a rule")
		c.do("PATCH", "/api/settings/ldap", search).want(t, 200, "the group search without such a rule")
		owner.do("PATCH", provider, map[string]any{"group_map": rules, "claim_groups": "groups"}).want(t, 200, "a rule of the provider")
		owner.do("PATCH", "/api/settings/ldap", map[string]any{"group_map": rules, "group_filter": "(member={dn})"}).want(t, 200, "a rule of the directory")
		for path, bodies := range map[string][]map[string]any{provider: {claim}, "/api/settings/ldap": {search, base, name}} {
			for _, body := range bodies {
				if a := c.do("PATCH", path, body); a.status != 403 || a.code() != "owner_only_setting" {
					t.Errorf("%v: %d %s", body, a.status, a.raw)
				}
				owner.do("PATCH", path, body).want(t, 200, "an owner")
			}
		}
		c.do("PATCH", provider, map[string]any{"name": "Fernhill Login"}).want(t, 200, "the name, with a rule")
		c.do("PATCH", "/api/settings/ldap", map[string]any{"auto_create": true}).want(t, 200, "another setting, with a rule")

		// What an owner may do, an owner's token may where tokens change these
		owner.do("PATCH", "/api/settings/accounts", map[string]any{"api_tokens_change_sign_in": true}).want(t, 200, "tokens")
		for _, x := range []struct {
			by     *client
			status int
		}{{owner, 200}, {c, 403}} {
			script := s.client("192.0.2.212")
			script.bearer = x.by.do("POST", "/api/tokens", map[string]any{"name": "script", "full": true}).want(t, 201, "token").data()["token"].(string)
			if a := script.do("PATCH", "/api/settings/ldap", map[string]any{"base_dn": "dc=fernhill,dc=test"}); a.status != x.status {
				t.Errorf("a token of an account with the role: %d %s, want %d", a.status, a.raw, x.status)
			}
			owner.do("PATCH", "/api/settings/ldap", map[string]any{"base_dn": "ou=people,dc=fernhill,dc=test"}).want(t, 200, "back")
		}
	})
}
