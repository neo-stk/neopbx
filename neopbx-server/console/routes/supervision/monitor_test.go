package supervision

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/kit"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/monitor"
	"github.com/neodeskapp/neopbx/neopbx-server/supervisor"
)

func TestWrappedMonitorRefusalsKeepHiddenCallsPrivate(t *testing.T) {
	handler := handlers{d: &kit.Deps{}}
	request := httptest.NewRequest("POST", "/api/calls/hidden/monitor", nil)
	request.SetPathValue("id", "hidden")
	for _, refusal := range []error{supervisor.ErrNotAllowed, supervisor.ErrEmergency, engine.ErrMonitorRefused,
		engine.ErrNotAnswered, engine.ErrNotParty, engine.ErrNotPossibleForThisCall, engine.ErrFaxCall} {
		reply := httptest.NewRecorder()
		handler.monitorTargetFailed(reply, request, fmt.Errorf("monitor: %w", refusal))
		if reply.Code != 404 || !strings.Contains(reply.Body.String(), `"code":"call_not_found"`) {
			t.Errorf("wrapped %v: got %d %s", refusal, reply.Code, reply.Body.String())
		}
	}
	reply := httptest.NewRecorder()
	handler.monitorTargetFailed(reply, request, fmt.Errorf("monitor: %w", engine.ErrStopped))
	if reply.Code != 409 || !strings.Contains(reply.Body.String(), `"code":"asterisk_off"`) {
		t.Errorf("stopped engine: got %d %s", reply.Code, reply.Body.String())
	}
}

// Another supervisor with call.listen in the call's department sees a
// listen-in session, but only the supervisor who started it may switch
// its mode or end it (#564).
func TestOnlyTheSupervisorWhoStartedASessionMayChangeIt(t *testing.T) {
	s := monitor.Session{CallID: "m1", SupervisorExtensionID: "7", Mode: monitor.Mode("listen"), TargetCallID: "c1", DepartmentID: "3"}
	listener := httptest.NewRequest("PATCH", "/api/monitor/sessions/m1", nil)
	listener = listener.WithContext(authn.WithPrincipal(listener.Context(), &authn.Principal{
		Grants: access.TestGrants(map[int64][]string{3: {"call.listen"}})}))
	stranger := httptest.NewRequest("PATCH", "/api/monitor/sessions/m1", nil)
	stranger = stranger.WithContext(authn.WithPrincipal(stranger.Context(), &authn.Principal{
		Grants: access.TestGrants(map[int64][]string{4: {"call.listen"}})}))

	if !maySee(listener, s, engine.Person{{ExtensionID: "8"}}) {
		t.Error("a supervisor with call.listen in the department does not see the session")
	}
	if maySee(stranger, s, engine.Person{{ExtensionID: "8"}}) {
		t.Error("call.listen in another department sees the session")
	}
	if mayManage(s, engine.Person{{ExtensionID: "8"}}) {
		t.Error("another supervisor may switch or end the session")
	}
	if !mayManage(s, engine.Person{{ExtensionID: "7"}}) {
		t.Error("the supervisor who started the session may not switch or end it")
	}
	if mayManage(s, engine.Person{{ExtensionID: ""}}) {
		t.Error("a person without an extension may switch or end the session")
	}
}
