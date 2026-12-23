package webhooks

import "testing"

// Every group of the catalogue has a rule for its data (decision P130):
// a new group must say which permission its events need.
func TestEveryEventGroupNamesThePermissionOverItsData(t *testing.T) {
	free := map[string]bool{groupSystem: true, groupWebhooks: true}
	for _, e := range Catalogue {
		if got := ViewPermission(e.Type); got == "" && !free[e.Group] {
			t.Errorf("%s (%s) needs no permission", e.Type, e.Group)
		}
	}
	for typ, want := range map[string]string{TypeFaxReceived: "fax.view", TypeCallRecord: "call.view", TypeRoutePointOffered: "call.view",
		TypeRecordingReady: "recording.view", TypeSignInFailed: "audit.view", TypeReportSent: "report.schedule", TypeSupervisionStarted: "call.listen",
		TypeChatConversationStarted: "chat.edit", TypeChatMessageReceived: "chat.edit", TypeLink: "", "no.such": ""} {
		if got := ViewPermission(typ); got != want {
			t.Errorf("%s: %q, want %q", typ, got, want)
		}
	}
}
