package pbxcli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/neo-stk/neopbx/neopbx-server/openapi"
)

// specOperation is what the coverage tests read of an operation in
// openapi.json.
type specOperation struct {
	Permission string           `json:"x-permission"`
	Security   *json.RawMessage `json:"security"`
	Parameters []struct {
		Name string `json:"name"`
		In   string `json:"in"`
	} `json:"parameters"`
}

// public reports security: [], an operation without a sign-in.
func (o specOperation) public() bool {
	return o.Security != nil && strings.TrimSpace(string(*o.Security)) == "[]"
}

// paged reports an operation that takes limit and offset in its query.
func (o specOperation) paged() bool {
	n := 0
	for _, p := range o.Parameters {
		if p.In == "query" && (p.Name == "limit" || p.Name == "offset") {
			n++
		}
	}
	return n == 2
}

// specRoutes are the server's routes as openapi.json describes them, by
// route ("GET /api/health"). console's TestOpenAPIDescribesEveryRouteAndNothingElse
// keeps the file and the route table equal, and console's
// TestEveryRouteHasACommandOrAReasonInTheLiveTable checks the table too.
func specRoutes(t *testing.T) map[string]specOperation {
	t.Helper()
	var doc struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(openapi.Raw(), &doc); err != nil {
		t.Fatal(err)
	}
	out := map[string]specOperation{}
	for path, item := range doc.Paths {
		for method, raw := range item {
			switch method {
			case "get", "put", "post", "patch", "delete":
			default:
				continue
			}
			var op specOperation
			if err := json.Unmarshal(raw, &op); err != nil {
				t.Fatalf("%s %s: %v", method, path, err)
			}
			out[strings.ToUpper(method)+" "+path] = op
		}
	}
	if len(out) == 0 {
		t.Fatal("openapi.json has no operations")
	}
	return out
}

// Every route of the server has a command or is on the excluded list
// with its reason, and every command and exclusion names a route that
// exists. A new route with neither fails here: add a command to
// commands.json, or the route with its reason to "excluded".
func TestEveryRouteHasACommandOrAReason(t *testing.T) {
	tab := mustLoad(t)
	spec := specRoutes(t)
	var routes []string
	for r := range spec {
		routes = append(routes, r)
	}
	cov := tab.Cover(routes)
	t.Logf("%d routes: %d by a command, %d excluded with a reason", len(routes), cov.Commands, cov.Excluded)
	if len(cov.Uncovered) > 0 {
		t.Errorf("%d routes have neither a command nor a reason to leave them out:\n  %s\nAdd a command to pbxcli/commands.json, or the route to its \"excluded\" list with the reason (docs/cli.md says how).",
			len(cov.Uncovered), strings.Join(cov.Uncovered, "\n  "))
	}
	if stale := tab.Stale(routes); len(stale) > 0 {
		t.Errorf("the command table names routes the server does not have:\n  %s", strings.Join(stale, "\n  "))
	}
	if twice := tab.Twice(); len(twice) > 0 {
		t.Errorf("routes named more than once: %v", twice)
	}
}

// What a command says about its route is what openapi.json says: the
// permission, whether it needs a sign-in, whether it answers a page; and
// a command that deletes is marked destructive, so it asks first.
func TestCommandsFollowTheOpenAPIFile(t *testing.T) {
	spec := specRoutes(t)
	for _, c := range mustLoad(t).Commands {
		op, ok := spec[c.Route]
		if !ok {
			continue // TestEveryRouteHasACommandOrAReason names it
		}
		if c.Permission != op.Permission {
			t.Errorf("%s: permission %q, openapi.json says %q", c.Name, c.Permission, op.Permission)
		}
		if c.Public != op.public() {
			t.Errorf("%s: public %v, openapi.json's security says %v", c.Name, c.Public, op.public())
		}
		if c.List != op.paged() {
			t.Errorf("%s: list %v, but the route takes limit and offset: %v", c.Name, c.List, op.paged())
		}
		if c.Method() == "DELETE" && !c.Destructive {
			t.Errorf("%s deletes but is not marked destructive, so it would not ask first", c.Name)
		}
	}
}

// The checks see a route nothing covers, a command for a route that does
// not exist, and a route named twice.
func TestCoverageNamesNewAndStaleRoutes(t *testing.T) {
	tab := testTable(t)
	cov := tab.Cover([]string{"GET /api/extensions", "POST /api/brand-new/{id}", "GET /api/i18n/strings/{lang}"})
	if cov.Commands != 1 || cov.Excluded != 1 || len(cov.Uncovered) != 1 || cov.Uncovered[0] != "POST /api/brand-new/{id}" {
		t.Errorf("coverage %+v", cov)
	}
	stale := tab.Stale([]string{"GET /api/extensions"})
	if !contains(stale, "extensions get (GET /api/extensions/{id})") || !contains(stale, "excluded GET /api/i18n/strings/{code}") {
		t.Errorf("stale %v", stale)
	}
	twice, _ := Parse([]byte(`{"groups":[{"name":"g","summary":"s"}],"commands":[{"name":"g a","summary":"s.","route":"GET /x/{id}","args":[{"name":"id","help":"h"}]}],"excluded":[{"route":"GET /x/{other}","reason":"r"}]}`))
	if got := twice.Twice(); len(got) != 1 || got[0] != "GET /x/{}" {
		t.Errorf("twice %v", got)
	}
	if k := RouteKey("GET /api/extensions/{id}/"); k != "GET /api/extensions/{}" {
		t.Errorf("RouteKey: %q", k)
	}
	if RouteKey("GET /files/{rest...}") != RouteKey("GET /files/{path...}") {
		t.Error("wildcards differ")
	}
}
