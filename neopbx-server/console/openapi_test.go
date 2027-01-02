package console

import (
	"encoding/json"
	"io"
	"testing"

	"github.com/neo-stk/neopbx/neopbx-server/openapi"
)

// Every route of the server has its operation in openapi.json, with the
// permission its guard asks for, and every operation has a route. The
// server is built with every optional route on (the metrics).
func TestOpenAPIDescribesEveryRouteAndNothingElse(t *testing.T) {
	h := newHarness(t, nil, Seams{})
	ops, err := openapi.Operations()
	if err != nil {
		t.Fatal(err)
	}
	inSpec := map[string]openapi.Operation{}
	for _, op := range ops {
		inSpec[op.Method+" "+op.Path] = op
	}
	for _, route := range h.srv.Deps().Router.Routes() {
		key := route.Method + " " + route.Path
		op, ok := inSpec[key]
		if !ok {
			t.Errorf("route %s has no operation in openapi/openapi.json", key)
			continue
		}
		want := ""
		if len(route.Permissions) > 0 {
			want = route.Permissions[0]
		}
		if op.Permission != want {
			t.Errorf("%s: x-permission %q, the route asks for %q", key, op.Permission, want)
		}
		delete(inSpec, key)
	}
	for key := range inSpec {
		t.Errorf("openapi/openapi.json describes %s, which no route has", key)
	}
}

func TestOpenAPIIsServedWithTheVersion(t *testing.T) {
	h := newHarness(t, nil, Seams{})
	res := h.do("GET", "/api/openapi.json", "", nil)
	b, _ := io.ReadAll(res.Body)
	var doc struct {
		OpenAPI string `json:"openapi"`
		Info    struct {
			Version string `json:"version"`
		} `json:"info"`
	}
	if err := json.Unmarshal(b, &doc); err != nil || res.StatusCode != 200 {
		t.Fatalf("%d %v", res.StatusCode, err)
	}
	if doc.OpenAPI != "3.1.0" || doc.Info.Version != "9.9.9" {
		t.Errorf("openapi %q version %q", doc.OpenAPI, doc.Info.Version)
	}
}
