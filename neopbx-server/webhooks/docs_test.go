package webhooks

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "write the generated parts of docs/webhooks.md")

// DocsFile is the page whose examples come from the real types.
var docsFile = filepath.Join("..", "..", "docs", "webhooks.md")

func indented(v any) string {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		panic(err)
	}
	return string(b)
}

// englishDescriptions reads the catalogue's descriptions from en.json.
func englishDescriptions(t *testing.T) map[string]string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "console", "static", "files", "lang", "en.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Server struct {
			Events map[string]string `json:"events"`
		} `json:"server"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	return doc.Server.Events
}

var groupTitles = map[string]string{
	groupCalls: "Calls", groupDevices: "Devices", groupTrunks: "Trunks", groupPresence: "Presence", groupSystem: "System",
	groupQueues: "Queues", groupSupervision: "Listen in", groupRoutePoints: "Route points", groupVoicemail: "Voicemail", groupRecordings: "Recordings", groupFax: "Fax",
	groupChat: "Chat", groupReports: "Reports", groupAccounts: "Accounts", groupSecurity: "Security", groupAudit: "Audit log", groupWebhooks: "Webhooks",
}

// generatedEvents is the catalogue as the docs show it.
func generatedEvents(t *testing.T) string {
	desc := englishDescriptions(t)
	var b strings.Builder
	group := ""
	for _, et := range Catalogue {
		if et.Group != group {
			group = et.Group
			fmt.Fprintf(&b, "\n### %s\n", groupTitles[group])
		}
		key := strings.NewReplacer(".", "_").Replace(et.Type)
		if desc[key] == "" {
			t.Errorf("en.json has no server.events.%s", key)
		}
		fmt.Fprintf(&b, "\n#### `%s`\n\n%s\n\n```json\n%s\n```\n", et.Type, desc[key], indented(et.Example()))
	}
	return b.String()
}

func generatedPayload() string {
	data, _ := json.Marshal(exampleCall(TypeCallEnded))
	p := Payload{Version: PayloadVersion, DeliveryID: "381",
		Event:  Event{ID: "1520", Type: TypeCallEnded, OccurredAt: TimeOf(exampleTime), DepartmentID: "1", Data: data},
		Server: Server{Name: "Fernhill IT", URL: "https://pbx.example.com"}}
	return "\n```json\n" + indented(p) + "\n```\n"
}

// between replaces or reads the text between <!-- name:begin --> and
// <!-- name:end -->.
func between(doc, name string) (before, inside, after string, ok bool) {
	begin, end := "<!-- "+name+":begin -->", "<!-- "+name+":end -->"
	i, j := strings.Index(doc, begin), strings.Index(doc, end)
	if i < 0 || j < i {
		return "", "", "", false
	}
	return doc[:i+len(begin)], doc[i+len(begin) : j], doc[j:], true
}

// The payload and every event's example in docs/webhooks.md are what the
// types make, so the page cannot drift from what receivers get.
func TestTheDocsShowTheRealPayloads(t *testing.T) {
	raw, err := os.ReadFile(docsFile)
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	for name, want := range map[string]string{"events": generatedEvents(t), "payload": generatedPayload()} {
		before, inside, after, ok := between(doc, name)
		if !ok {
			t.Fatalf("docs/webhooks.md has no %s markers", name)
		}
		if inside == want {
			continue
		}
		if *update {
			doc = before + want + after
			continue
		}
		t.Errorf("the %s part of docs/webhooks.md differs from the types; run go test ./webhooks -run TestTheDocsShowTheRealPayloads -update", name)
	}
	if *update {
		if err := os.WriteFile(docsFile, []byte(doc), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, et := range Catalogue {
		if !strings.Contains(doc, "#### `"+et.Type+"`") {
			t.Errorf("docs/webhooks.md does not describe %s", et.Type)
		}
	}
}
