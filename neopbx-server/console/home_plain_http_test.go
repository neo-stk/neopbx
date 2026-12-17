package console

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/routes/overview"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// With HTTPS on, Admin Home warns while the plain HTTP port still answers
// on the network, where a sign-in goes without TLS; NEOPBX_PLAIN_HOST on
// this machine's own address ends it (#857).
func TestHomeWarnsWhileThePlainPortAnswersOnTheNetworkWithHTTPSOn(t *testing.T) {
	setHealthyDisks(t)
	eachDB(t, func(t *testing.T, db *store.DB) {
		warns := func(env map[string]string) map[string]any {
			t.Helper()
			s := newServer(t, db, env)
			schema := newSchemaCheck(t)
			owner := s.login("olivia", ownerPassword, "192.0.2.10")
			h := owner.do("GET", "/api/console/home", nil).want(t, 200, "home").data()
			schema.want(h, "ConsoleHome")
			return homeAttentionMap(t, h)[overview.AttentionPlainHTTPOpen]
		}
		first := newServer(t, db, nil)
		first.setup()

		item := warns(map[string]string{"NEOPBX_HTTPS": "on", "NEOPBX_HOST": "0.0.0.0", "NEOPBX_PORT": "3376"})
		if item == nil {
			t.Fatal("no warning while the plain port answers on every address")
		}
		if item["severity"] != overview.SeverityWarning || item["details"].(map[string]any)["port"] != "3376" ||
			item["href"] != "/admin/settings/network#certificate-in-use" {
			t.Errorf("the warning: %v", item)
		}
		if warns(map[string]string{"NEOPBX_HTTPS": "on", "NEOPBX_HOST": "192.0.2.5"}) == nil {
			t.Error("no warning while the plain port answers on the machine's network address")
		}
		for what, env := range map[string]map[string]string{
			"the plain port on this machine only": {"NEOPBX_HTTPS": "on", "NEOPBX_HOST": "0.0.0.0", "NEOPBX_PLAIN_HOST": "127.0.0.1"},
			"the plain port on localhost":         {"NEOPBX_HTTPS": "on", "NEOPBX_HOST": "0.0.0.0", "NEOPBX_PLAIN_HOST": "localhost"},
			"IPv6's loopback":                     {"NEOPBX_HTTPS": "on", "NEOPBX_HOST": "::", "NEOPBX_PLAIN_HOST": "::1"},
			"HTTPS off":                           {"NEOPBX_HTTPS": "off", "NEOPBX_HOST": "0.0.0.0"},
		} {
			if warns(env) != nil {
				t.Errorf("a warning with %s", what)
			}
		}
	})
}
