package apievents

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/console/httpx"
	"github.com/neo-stk/neopbx/neopbx-server/live"
	"github.com/neo-stk/neopbx/neopbx-server/routepoints"
	"github.com/neo-stk/neopbx/neopbx-server/webhooks"
)

var update = flag.Bool("update", false, "write the generated part of docs/call-control.md")

var docsFile = filepath.Join("..", "..", "..", "docs", "call-control.md")

func pretty(t *testing.T, frame []byte) string {
	t.Helper()
	var out bytes.Buffer
	if err := json.Indent(&out, frame, "", "  "); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func example(t *testing.T, typ string) any {
	t.Helper()
	et, ok := webhooks.TypeOf(typ)
	if !ok {
		t.Fatalf("no %s in the catalogue", typ)
	}
	return et.Example()
}

// generated is the socket part of docs/call-control.md: a call's frame and
// a route point's frame, as FromLive and FromOffer make them.
func generated(t *testing.T) string {
	at := httpx.TimeOf(time.Date(2026, 12, 5, 9, 14, 3, 120_000_000, time.UTC))
	call := example(t, webhooks.TypeCallAnswered).(live.Call)
	callFrame := FromLive(&live.Message{Type: live.TypeCallAnswered, At: at, Call: &call})
	offer := example(t, webhooks.TypeRoutePointOffered).(webhooks.RoutePointCall)
	offerFrame := FromOffer(&routepoints.Offer{At: at, Call: offer, Department: 2})
	return "\n```json\n" + pretty(t, callFrame.frame) + "\n```\n\n```json\n" + pretty(t, offerFrame.frame) + "\n```\n"
}

// The frames in docs/call-control.md are what the socket sends.
func TestTheDocsShowTheRealFrames(t *testing.T) {
	raw, err := os.ReadFile(docsFile)
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	begin, end := "<!-- socket:begin -->", "<!-- socket:end -->"
	i, j := strings.Index(doc, begin), strings.Index(doc, end)
	if i < 0 || j < i {
		t.Fatal("docs/call-control.md has no socket markers")
	}
	want := generated(t)
	if doc[i+len(begin):j] == want {
		return
	}
	if !*update {
		t.Fatal("the frames in docs/call-control.md differ from the code; run go test ./console/apievents -run TestTheDocsShowTheRealFrames -update")
	}
	doc = doc[:i+len(begin)] + want + doc[j:]
	if err := os.WriteFile(docsFile, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A frame carries the event's type, time, department and data, and a
// route point's call goes to call.control in the route point's
// department.
func TestFramesAreEventsWithTheirAudience(t *testing.T) {
	call := example(t, webhooks.TypeCallEnded).(live.Call)
	it := FromLive(&live.Message{Type: live.TypeCallEnded, At: httpx.TimeOf(time.Now()), Call: &call,
		Audience: live.Audience{Permission: "call.view", Department: 1}})
	var f Frame
	if err := json.Unmarshal(it.frame, &f); err != nil || f.Type != live.TypeCallEnded || f.DepartmentID == nil || *f.DepartmentID != "1" {
		t.Fatalf("frame %s", it.frame)
	}
	if it.audience.Permission != "call.view" {
		t.Errorf("audience %+v", it.audience)
	}
	o := FromOffer(&routepoints.Offer{Call: example(t, webhooks.TypeRoutePointOffered).(webhooks.RoutePointCall), Department: 4})
	if o.audience.Permission != "call.control" || o.audience.Department != 4 || !bytes.Contains(o.frame, []byte(`"department_id":"4"`)) {
		t.Errorf("offer %s %+v", o.frame, o.audience)
	}
}
