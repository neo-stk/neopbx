package signinsettings

import (
	"net/http"
	"net/http/httptest"
	"testing"

	pbxmail "github.com/neodeskapp/neopbx/neopbx-server/console/mail"
)

// A handler that changes a sign-in setting on a route that did not
// declare it is refused and changes nothing (decision P151b).
func TestAChangeOnAnUndeclaredRouteIsRefused(t *testing.T) {
	for name, change := range map[string]func(http.ResponseWriter, *http.Request) bool{
		"Change":             Change,
		"ChangeTellingFirst": func(w http.ResponseWriter, r *http.Request) bool { return ChangeTellingFirst(w, r, pbxmail.Settings{}) },
	} {
		w := httptest.NewRecorder()
		if change(w, httptest.NewRequest(http.MethodPatch, "/api/settings/ldap", nil)) {
			t.Errorf("%s went ahead on an undeclared route", name)
		}
		if w.Code != http.StatusInternalServerError {
			t.Errorf("%s on an undeclared route answered %d", name, w.Code)
		}
	}
}
