package console

import (
	"strings"
	"testing"

	"github.com/neo-stk/neopbx/neopbx-server/pbxcli"
)

// Every route of the live route table has a command of the command line
// or is on its excluded list with the reason, and the command table names
// no route the server lacks. The server is built with every optional
// route on (the metrics). pbxcli's TestEveryRouteHasACommandOrAReason
// checks the same against openapi.json; docs/cli.md says how to add a
// command.
func TestEveryRouteHasACommandOrAReasonInTheLiveTable(t *testing.T) {
	h := newHarness(t, nil, Seams{})
	tab, err := pbxcli.Load()
	if err != nil {
		t.Fatal(err)
	}
	var routes []string
	for _, r := range h.srv.Deps().Router.Routes() {
		routes = append(routes, r.Method+" "+r.Path)
	}
	cov := tab.Cover(routes)
	if len(cov.Uncovered) > 0 {
		t.Errorf("%d routes have neither a command nor a reason to leave them out:\n  %s\nAdd a command to pbxcli/commands.json, or the route to its \"excluded\" list with the reason.",
			len(cov.Uncovered), strings.Join(cov.Uncovered, "\n  "))
	}
	if stale := tab.Stale(routes); len(stale) > 0 {
		t.Errorf("pbxcli/commands.json names routes the server does not have:\n  %s", strings.Join(stale, "\n  "))
	}
}
