package sipws

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/console/session"
)

func TestWebCallerRequiresThePersonsOwnSession(t *testing.T) {
	router := kit.NewRouter()
	Register(&kit.Deps{Router: router}, &authn.Service{}, Options{Devices: NewMemoryDevices(nil)})
	for _, test := range []struct {
		admin  *authn.Account
		status int
		code   string
	}{
		{nil, http.StatusConflict, "no_extension"},
		{&authn.Account{ID: 1}, http.StatusForbidden, "not_while_impersonating"},
	} {
		principal := &authn.Principal{Account: authn.Account{ID: 2}, Session: &session.Session{}, Impersonator: test.admin}
		request := httptest.NewRequest(http.MethodPost, "/api/webcaller/credentials", nil)
		request = kit.Begin(request, httpx.TrustProxy{}, nil)
		kit.SetIdentity(request, &kit.Identity{UserID: principal.Account.ID})
		reply := httptest.NewRecorder()
		router.Serve(reply, request.WithContext(authn.WithPrincipal(request.Context(), principal)))
		var result struct{ Code string }
		if err := json.Unmarshal(reply.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if reply.Code != test.status || result.Code != test.code {
			t.Errorf("want %d %s, got %d %s", test.status, test.code, reply.Code, result.Code)
		}
	}
}
