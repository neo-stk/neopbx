package routeutil

import (
	"net/http"

	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/live"
)

// NamedLine is a line by id and name; both are empty for a line the
// viewer may not see.
type NamedLine struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// LinesThatCannotHide answers the lines a hidden call of the department's
// extensions, or with number set of that extension, never uses, because
// their provider has no way to hide a number (P161a (5)). The extension
// and department sheets name them while hiding is on.
func LinesThatCannotHide(r *http.Request, cs *calling.Store, department int64, number string) ([]NamedLine, error) {
	return namedLines(r, cs, func(routing *engine.Routing) []string { return routing.LinesThatCannotHide(IDText(department), number) })
}

// LinesWithOwnNumberOnly answers, for an extension whose forwarded calls are to
// show their caller, by its own choice or the server's, the lines on which they
// show our number all the same, because the provider takes no other (#3188).
func LinesWithOwnNumberOnly(r *http.Request, cs *calling.Store, x calling.Extension) ([]NamedLine, error) {
	return namedLines(r, cs, func(routing *engine.Routing) []string {
		if !routing.ShowsCaller(engine.Extension{ForwardedCaller: x.ForwardedCaller}) {
			return nil
		}
		return routing.LinesWithOwnNumberOnly(IDText(x.DepartmentID), x.Number)
	})
}

func namedLines(r *http.Request, cs *calling.Store, which func(*engine.Routing) []string) ([]NamedLine, error) {
	if cs == nil {
		return nil, nil
	}
	routing, err := cs.Directory().Routing(r.Context())
	if err != nil {
		return nil, err
	}
	grants := authn.Grants(r)
	var out []NamedLine
	for _, id := range which(routing) {
		line := NamedLine{}
		if t := routing.Trunks[id]; live.AccessToTrunk(t, routing.MultiCompany).VisibleTo(grants, "trunk.view") {
			line = NamedLine{ID: id, Name: t.Name}
		}
		out = append(out, line)
	}
	return out, nil
}
